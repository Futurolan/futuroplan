package api

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Futurolan/futuroplan/internal/collector"
	"github.com/Futurolan/futuroplan/internal/mirror"
	"github.com/Futurolan/futuroplan/internal/store"
)

// where tells what the online instance does with a route. Those not listed are
// refused: they belong to the local instance.
type where int

const (
	refusedOnline where = iota
	// here: answered from the copy of the data.
	here
	// relayed: sent to the local instance, the only one that writes.
	relayed
)

// online classifies the routes, for the online instance. A route that touches
// the accounts, the settings or a secret must never be relayed: a stranger who
// takes the online server over must not get further than the map.
var online = map[string]where{
	"GET /api/health":     here,
	"GET /api/about":      here,
	"GET /api/session":    here,
	"POST /api/session":   here,
	"DELETE /api/session": here,

	"GET /api/live":    here,
	"GET /api/state":   here,
	"GET /api/status":  here,
	"GET /api/outages": here,
	"GET /api/tiles/{files}/{render}/{z}/{y}/{x}": here,
	"GET /api/operations":                         here,
	"GET /api/devices/{id}/history":               here,
	"GET /api/devices/{id}/monitoring":            here, // see deviceMonitoring
	"GET /api/push":                               here,
	"PUT /api/push/subscription":                  here,
	"DELETE /api/push/subscription":               here,
	"PUT /api/push/preferences":                   here,
	"POST /api/push/test":                         here,
	"POST " + mirror.UpdatePath:                   here,
	"POST " + mirror.FilesPath + "{files}":        here,
	"GET " + mirror.RequestsPath:                  here,
	"GET " + mirror.RequestsPath + "/{id}":        here,
	"POST " + mirror.RequestsPath + "/{id}":       here,

	"POST /api/operations/{id}/undo": relayed,
	"PUT /api/events/{id}/mode":      relayed,
	"POST /api/devices":              relayed,
	"POST /api/devices/series":       relayed,
	"POST /api/devices/bulk":         relayed,
	"PATCH /api/devices/{id}":        relayed,
	"PUT /api/devices/{id}/place":    relayed,
	"POST /api/devices/{id}/replace": relayed,
	"PUT /api/devices/{id}/rules":    relayed,
	"PUT /api/devices/{id}/root":     relayed,
	"POST /api/links":                relayed,
	"PATCH /api/links/{id}":          relayed,
	"DELETE /api/links/{id}":         relayed,

	// Only the local instance knows them.
	"GET /api/links/{id}/traffic": relayed,
	"GET /api/discovery":          relayed,
	"POST /api/discovery/scan":    relayed,
	"POST /api/discovery/accept":  relayed,

	// The screens are only linked to the local instance, which knows their
	// codes and whether they are on.
	"GET /api/displays":         relayed,
	"POST /api/displays":        relayed,
	"PATCH /api/displays/{id}":  relayed,
	"DELETE /api/displays/{id}": relayed,
}

// askedLive is answered here, but with figures that only the local instance has.
const askedLive = "GET /api/devices/{id}/monitoring"

var (
	errLocalOnly  = &apiError{http.StatusConflict, "Cette action se fait sur l'instance locale."}
	errLocalTV    = &apiError{http.StatusConflict, "Une TV se branche sur l'instance locale : ouvre /tv à l'adresse de celle-ci. Elle s'associe ensuite depuis l'une ou l'autre."}
	errOnlineOnly = &apiError{http.StatusConflict, "Cette fonction n'existe que sur l'instance en ligne."}
)

// whereItRuns replaces what a route does on the online instance. The role is
// checked first in every case.
func (s *server) whereItRuns(rt route) route {
	if s.mirror == nil {
		return rt
	}
	switch online[rt.pattern] {
	case relayed:
		rt.handle = s.relay
	case refusedOnline:
		err := errLocalOnly
		if rt.pattern == "GET /api/tv" {
			err = errLocalTV
		}
		rt.handle = func(http.ResponseWriter, *http.Request) error { return err }
		if rt.min == display {
			rt.min = public // no screen has a token here
		}
	}
	return rt
}

// The local end.

// applyRequest runs the changes made online through the same handlers as the
// others, for the account that made them.
func (s *server) applyRequest() func(context.Context, mirror.Request) mirror.Answer {
	mux := http.NewServeMux()
	for _, rt := range s.routes {
		if online[rt.pattern] != relayed && rt.pattern != askedLive {
			continue
		}
		mux.HandleFunc(rt.pattern, func(w http.ResponseWriter, r *http.Request) {
			err := error(nil)
			if !currentUser(r).Role.Includes(rt.min) {
				err = &apiError{http.StatusForbidden, "Ton rôle ne permet pas cette action."}
			} else {
				err = rt.handle(w, r)
			}
			if err != nil {
				writeError(w, r, err)
			}
		})
	}
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) { writeError(w, r, errLocalOnly) })
	return func(ctx context.Context, in mirror.Request) (out mirror.Answer) {
		// The HTTP server does the same: a bug must not stop the monitoring.
		defer func() {
			if p := recover(); p != nil {
				slog.Error("change made online", "panic", p, "stack", string(debug.Stack()))
				out = mirror.Answer{Code: http.StatusInternalServerError, Body: json.RawMessage(`{"error":"Erreur interne de l'instance locale."}`)}
			}
		}()
		w := &recorder{header: http.Header{}, code: http.StatusOK}
		r, err := http.NewRequestWithContext(ctx, in.Method, "http://online"+in.Path, bytes.NewReader(in.Body))
		if err != nil {
			return mirror.Answer{Code: http.StatusBadRequest, Body: json.RawMessage(`{"error":"Requête invalide."}`)}
		}
		r.Header.Set("Content-Type", "application/json")
		u, err := s.Store.UserByID(ctx, in.UserID)
		if err == nil && (u.Disabled || u.Username != in.Username) || errors.Is(err, store.ErrNotFound) {
			err = &apiError{http.StatusForbidden, "Ce compte ne permet plus de modifier."}
		}
		if err != nil {
			writeError(w, r, err)
		} else {
			mux.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), contextKey{}, signedIn{User: u})))
		}
		out = mirror.Answer{Code: w.code, Body: bytes.TrimSpace(w.body.Bytes())}
		if !json.Valid(out.Body) {
			out.Body = json.RawMessage("null")
		}
		return out
	}
}

// recorder keeps the answer of a handler.
type recorder struct {
	header http.Header
	body   bytes.Buffer
	code   int
}

func (w *recorder) Header() http.Header         { return w.header }
func (w *recorder) Write(b []byte) (int, error) { return w.body.Write(b) }
func (w *recorder) WriteHeader(code int)        { w.code = code }

func (s *server) getLink(w http.ResponseWriter, _ *http.Request) error {
	writeJSON(w, http.StatusOK, s.link.Info())
	return nil
}

func (s *server) connectLink(w http.ResponseWriter, r *http.Request) error {
	var in struct{ URL, Key string }
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	if err := s.link.Connect(r.Context(), in.URL, in.Key); err != nil {
		return err
	}
	return s.getLink(w, r)
}

func (s *server) disconnectLink(w http.ResponseWriter, r *http.Request) error {
	if err := s.link.Disconnect(); err != nil {
		return err
	}
	return s.getLink(w, r)
}

// The online end.

type mirrorJSON struct {
	// Linked is false until the first data arrive: there is no account yet.
	Linked bool `json:"linked"`
}

const (
	// staleAfter is how long the local instance can be silent before its data
	// are no longer shown as current: three missed signs of life.
	staleAfter = 3*mirror.Heartbeat + 5*time.Second
	// takeTime and answerTime are for a change to be taken, then applied.
	// Together, they stay under the patience of the page (web/src/api.ts).
	takeTime   = 5 * time.Second
	answerTime = 8 * time.Second

	maxUpdate   = 64 << 20  // compressed
	maxExpanded = 512 << 20 // once read
	maxPlan     = 1 << 30
	maxWaiting  = 100
)

// Values kept in the database, for a restart.
const (
	keptStatus  = "status"
	keptContact = "contact"
	keptAlerts  = "alerts"
)

// receiver is what the online instance knows of the local one. It gives the
// states in place of the monitoring.
type receiver struct {
	key     string
	now     func() time.Time
	changed func() // the states did

	mu       sync.Mutex
	instance string
	status   collector.Status
	revision int64
	contact  time.Time // last update, zero before the first one
	stale    bool
	waiting  map[string]*relayedRequest
	untold   []string // of those waiting
	arrived  chan struct{}

	// Pieces being received, one content at a time.
	receiving sync.Mutex
	update    pieces
	plan      pieces
}

type relayedRequest struct {
	mirror.Request
	taken  chan struct{}
	isGone bool // taken, or given up
	answer chan mirror.Answer
}

// receive prepares the online instance.
func (s *server) receive() error {
	ctx := context.Background()
	key, err := s.Store.LinkKey(false)
	if err != nil {
		return err
	}
	m := &receiver{key: key, now: time.Now, changed: s.hub.wake, stale: true, waiting: map[string]*relayedRequest{}, arrived: make(chan struct{}, 1),
		revision: time.Now().UnixMilli()}
	if m.instance, err = s.Store.MirroredInstance(ctx); err != nil {
		return err
	}
	// What was known stays visible after a restart, as something old.
	status, err := s.Store.MirrorValue(ctx, keptStatus)
	if err != nil {
		return err
	}
	if status != "" {
		if err := json.Unmarshal([]byte(status), &m.status); err != nil {
			slog.Warn("read the last known states", "error", err)
		}
	}
	contact, err := s.Store.MirrorValue(ctx, keptContact)
	if err != nil {
		return err
	}
	if at, err := strconv.ParseInt(contact, 10, 64); err == nil {
		m.contact = time.Unix(at, 0)
	}
	s.Plans.Tidy()
	s.mirror, s.Monitor = m, m
	s.push, err = newPusher(s)
	return err
}

func (m *receiver) linked() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.instance != ""
}

// Status implements monitoring.
func (m *receiver) Status() collector.Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := m.status
	out.Revision = m.revision
	return out
}

// Revision implements monitoring.
func (m *receiver) Revision() int64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.revision
}

// Details implements monitoring: only the local instance knows them.
func (m *receiver) Details(int64) collector.Details { return collector.Details{} }

// Refresh implements monitoring.
func (m *receiver) Refresh() {}

// Run implements monitoring: it notices when the local instance goes silent.
func (m *receiver) Run(ctx context.Context) {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			m.check()
		}
	}
}

func (m *receiver) check() {
	m.mu.Lock()
	went := !m.stale && m.now().Sub(m.contact) > staleAfter
	if went {
		m.stale = true
		m.revision++
	}
	m.mu.Unlock()
	if went {
		slog.Warn("the local instance is silent")
		m.changed()
	}
}

// silence tells whether the data are old, and the date of the last contact.
func (m *receiver) silence() (stale bool, contact time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.stale, m.contact
}

// frozenSince is nil when the states are current.
func (s *server) frozenSince() *time.Time {
	if s.mirror == nil {
		return nil
	}
	stale, at := s.mirror.silence()
	if !stale {
		return nil
	}
	at = at.UTC()
	return &at
}

// guardPeer lets the local instance in.
func (s *server) guardPeer(rt route) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		err := s.checkPeer(r)
		if err == nil {
			err = rt.handle(w, r)
		}
		if err != nil {
			writeError(w, r, err)
		}
	})
}

func (s *server) checkPeer(r *http.Request) error {
	if s.mirror == nil {
		return &apiError{http.StatusNotFound, "Cette adresse est celle d'une instance locale, pas de l'instance en ligne."}
	}
	key, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if subtle.ConstantTimeCompare([]byte(key), []byte(s.mirror.key)) != 1 {
		return &apiError{http.StatusUnauthorized, "Clé de liaison refusée par l'instance en ligne."}
	}
	id := r.Header.Get(mirror.InstanceHeader)
	if id == "" || len(id) > 100 {
		return badRequest("Installation inconnue.")
	}
	s.mirror.mu.Lock()
	defer s.mirror.mu.Unlock()
	// A test installation given the same key must not replace the real one.
	if id != s.mirror.instance && !s.mirror.stale {
		return &apiError{http.StatusConflict, "Une autre installation est déjà reliée à cette instance en ligne. Retire d'abord sa liaison."}
	}
	return nil
}

// pieces gathers a content cut into several requests.
type pieces struct {
	id   string
	next int
	size int64
}

// piece checks that a request brings the next piece. first and last tell its
// position.
func (p *pieces) piece(r *http.Request) (first, last bool, err error) {
	q := r.URL.Query()
	part, err1 := strconv.Atoi(q.Get("part"))
	parts, err2 := strconv.Atoi(q.Get("parts"))
	if err1 != nil || err2 != nil || part < 1 || part > parts {
		return false, false, badRequest("Envoi invalide.")
	}
	if part == 1 {
		*p = pieces{id: q.Get("id")}
	}
	if q.Get("id") != p.id || part != p.next+1 {
		return false, false, badRequest("Envoi interrompu, il recommence.")
	}
	p.next = part
	return part == 1, part == parts, nil
}

// store adds the body of a request to a content.
func (p *pieces) store(w http.ResponseWriter, r *http.Request, to io.Writer, limit int64) error {
	n, err := io.Copy(to, http.MaxBytesReader(w, r.Body, mirror.PieceSize))
	if p.size += n; p.size > limit {
		return &apiError{http.StatusRequestEntityTooLarge, "Envoi trop gros."}
	}
	return err
}

func (s *server) receiveUpdate(w http.ResponseWriter, r *http.Request) error {
	m := s.mirror
	m.receiving.Lock()
	defer m.receiving.Unlock()
	first, last, err := m.update.piece(r)
	if err != nil {
		return err
	}
	if first {
		s.updateBody.Reset()
	}
	if err := m.update.store(w, r, &s.updateBody, maxUpdate); err != nil {
		return err
	}
	if !last {
		writeJSON(w, http.StatusOK, struct{}{})
		return nil
	}
	defer func() { s.updateBody = bytes.Buffer{} }() // the first one is large
	z, err := gzip.NewReader(&s.updateBody)
	if err != nil {
		return badRequest("Envoi illisible.")
	}
	var u mirror.Update
	if err := json.NewDecoder(io.LimitReader(z, maxExpanded)).Decode(&u); err != nil {
		return badRequest("Envoi illisible.")
	}
	if u.Instance != r.Header.Get(mirror.InstanceHeader) || u.Instance == "" || u.ID == "" {
		return badRequest("Envoi invalide.")
	}
	schema, err := s.Store.Schema(r.Context())
	if err != nil {
		return err
	}
	if u.Schema > schema {
		return errOlder(s.Version, u.Version)
	}
	values := map[string]string{keptContact: strconv.FormatInt(m.now().Unix(), 10)}
	if u.Status != nil {
		text, err := json.Marshal(u.Status)
		if err != nil {
			return err
		}
		values[keptStatus] = string(text)
	}
	err = s.Store.ApplyReplica(r.Context(), u.Replica, values)
	if errors.Is(err, store.ErrReplicaBase) {
		writeJSON(w, http.StatusConflict, mirror.Refusal{Error: "Tout doit être renvoyé.", Reset: true})
		return nil
	}
	if errors.Is(err, store.ErrReplicaNewer) {
		return errOlder(s.Version, u.Version)
	}
	if err != nil {
		return err
	}
	m.mu.Lock()
	back := m.stale
	m.instance, m.contact, m.stale = u.Instance, m.now(), false
	if u.Status != nil {
		m.status = *u.Status
	}
	if back || u.Status != nil {
		m.revision++
	}
	m.mu.Unlock()
	if back {
		slog.Info("linked to the local instance", "version", u.Version)
	}
	if len(u.Tables) > 0 {
		s.hub.Changed()
	} else if back || u.Status != nil {
		s.hub.wake()
	}
	shown, err := s.Store.PlanFilesShown(r.Context())
	if err != nil {
		return err
	}
	answer := mirror.UpdateAnswer{Missing: []string{}}
	for _, files := range shown {
		if !s.Plans.Has(files) {
			answer.Missing = append(answer.Missing, files)
		}
	}
	writeJSON(w, http.StatusOK, answer)
	return nil
}

func errOlder(mine, other string) error {
	return &apiError{http.StatusConflict, "L'instance en ligne (" + mine + ") est plus ancienne que l'instance locale (" + other + ") : mets-la à jour."}
}

func (s *server) receivePlan(w http.ResponseWriter, r *http.Request) error {
	m := s.mirror
	m.receiving.Lock()
	defer m.receiving.Unlock()
	first, last, err := m.plan.piece(r)
	if err != nil {
		return err
	}
	if first {
		s.dropPlanFile()
		if s.planFile, err = s.Plans.Receiver(); err != nil {
			return err
		}
	}
	if s.planFile == nil {
		return badRequest("Envoi interrompu, il recommence.")
	}
	if err := m.plan.store(w, r, s.planFile, maxPlan); err != nil {
		return err
	}
	if last {
		defer s.dropPlanFile()
		if _, err := s.planFile.Seek(0, io.SeekStart); err != nil {
			return err
		}
		if err := s.Plans.Unpack(r.PathValue("files"), s.planFile); err != nil {
			return err
		}
		s.hub.Changed()
	}
	writeJSON(w, http.StatusOK, struct{}{})
	return nil
}

func (s *server) dropPlanFile() {
	if s.planFile != nil {
		_ = s.planFile.Close() // already removed from the disk
		s.planFile = nil
	}
}

// showReceivedPlans keeps the previous version of a plan on screen until the
// tiles of the new one are here.
func (s *server) showReceivedPlans(list []store.Plan, steps map[string]string) {
	for i := range list {
		p := &list[i]
		current := p.VersionID
		shown := int64(0)
		for j := range p.Versions {
			v := &p.Versions[j]
			has := v.Status == "ready" && s.Plans.Has(v.Files)
			if v.ID == current && !has {
				v.Status = "converting"
				steps[v.Files] = "Envoi du plan depuis l'instance locale"
			}
			if has && v.Published && (shown == 0 || v.ID == current) {
				shown = v.ID
			}
		}
		p.VersionID = shown
	}
}

// ask sends a request to the local instance and waits for its answer.
func (m *receiver) ask(ctx context.Context, in mirror.Request) (mirror.Answer, error) {
	id := newToken()
	q := &relayedRequest{Request: in, taken: make(chan struct{}), answer: make(chan mirror.Answer, 1)}
	m.mu.Lock()
	if m.stale {
		m.mu.Unlock()
		return mirror.Answer{}, errNoLocal
	}
	if len(m.waiting) >= maxWaiting {
		m.mu.Unlock()
		return mirror.Answer{}, errNoLocal
	}
	m.waiting[id] = q
	m.untold = append(m.untold, id)
	m.mu.Unlock()
	select {
	case m.arrived <- struct{}{}:
	default:
	}
	defer func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		delete(m.waiting, id)
	}()
	timer := time.NewTimer(takeTime)
	defer timer.Stop()
	select {
	case <-q.taken:
	case <-timer.C:
	case <-ctx.Done():
	}
	m.mu.Lock()
	taken := q.isGone
	q.isGone = true // too late from now on
	m.mu.Unlock()
	if !taken {
		return mirror.Answer{}, errNoLocal
	}
	timer.Reset(answerTime)
	select {
	case a := <-q.answer:
		return a, nil
	case <-timer.C:
		return mirror.Answer{}, errNoAnswer
	case <-ctx.Done():
		return mirror.Answer{}, ctx.Err()
	}
}

var (
	errNoLocal  = &apiError{http.StatusServiceUnavailable, "L'instance locale est injoignable. Rien n'a été modifié."}
	errNoAnswer = &apiError{http.StatusGatewayTimeout, "L'instance locale n'a pas répondu à temps. La modification a peut-être été faite : vérifie avant de recommencer."}
)

func request(r *http.Request, body []byte) mirror.Request {
	u := currentUser(r)
	return mirror.Request{Method: r.Method, Path: r.URL.RequestURI(), Body: body, UserID: u.ID, Username: u.Username}
}

func writeAnswer(w http.ResponseWriter, a mirror.Answer) {
	if a.Code < 200 || a.Code > 599 {
		a.Code = http.StatusBadGateway
	}
	writeJSON(w, a.Code, a.Body)
}

// relay lets the local instance make a change.
func (s *server) relay(w http.ResponseWriter, r *http.Request) error {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 256<<10))
	if err != nil {
		return badRequest("Requête invalide.")
	}
	a, err := s.mirror.ask(r.Context(), request(r, body))
	if err != nil {
		return err
	}
	writeAnswer(w, a)
	return nil
}

// giveRequests answers as soon as someone makes a change, or after a while.
func (s *server) giveRequests(w http.ResponseWriter, r *http.Request) error {
	m := s.mirror
	if r.URL.Query().Get("wait") == "0" {
		writeJSON(w, http.StatusOK, mirror.Waiting{IDs: []string{}})
		return nil
	}
	if err := http.NewResponseController(w).SetReadDeadline(time.Now().Add(2 * mirror.PollTime)); err != nil && !errors.Is(err, http.ErrNotSupported) {
		return err
	}
	timer := time.NewTimer(mirror.PollTime)
	defer timer.Stop()
	for {
		m.mu.Lock()
		ids := m.untold
		m.untold = nil
		m.mu.Unlock()
		if len(ids) > 0 {
			writeJSON(w, http.StatusOK, mirror.Waiting{IDs: ids})
			return nil
		}
		select {
		case <-m.arrived:
		case <-timer.C:
			writeJSON(w, http.StatusOK, mirror.Waiting{IDs: []string{}})
			return nil
		case <-s.hub.closed:
			return errNoLocal
		case <-r.Context().Done():
			return nil
		}
	}
}

func (s *server) giveRequest(w http.ResponseWriter, r *http.Request) error {
	m := s.mirror
	m.mu.Lock()
	q := m.waiting[r.PathValue("id")]
	if q == nil || q.isGone {
		m.mu.Unlock()
		return &apiError{http.StatusGone, "Demande abandonnée."}
	}
	q.isGone = true
	close(q.taken)
	m.mu.Unlock()
	writeJSON(w, http.StatusOK, q.Request)
	return nil
}

func (s *server) receiveAnswer(w http.ResponseWriter, r *http.Request) error {
	var a mirror.Answer
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&a); err != nil {
		return badRequest("Réponse illisible.")
	}
	m := s.mirror
	m.mu.Lock()
	q := m.waiting[r.PathValue("id")]
	m.mu.Unlock()
	if q != nil {
		select {
		case q.answer <- a:
		default: // already answered
		}
	}
	writeJSON(w, http.StatusOK, struct{}{})
	return nil
}

// incoming is where the pieces go.
type incoming struct {
	updateBody bytes.Buffer
	planFile   *os.File
}
