package mirror

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Futurolan/futuroplan/internal/collector"
	"github.com/Futurolan/futuroplan/internal/inventory"
	"github.com/Futurolan/futuroplan/internal/store"
)

// settingsFile is beside the database and not inside: a copy of the data must
// not write to the online instance in the name of the original.
const settingsFile = "online.json"

type settings struct {
	URL string `json:"url"`
	Key string `json:"key"`
	// Instance identifies this installation. It stays when the link is removed.
	Instance string `json:"instance"`
}

// Client is the local end of the link.
type Client struct {
	Store   *store.Store
	Dir     string
	Version string
	Status  func() collector.Status
	// Pack returns the tiles of a plan.
	Pack func(files string) (*os.File, error)
	// Handle applies a change made online.
	Handle func(context.Context, Request) Answer

	http    http.Client
	wake    chan struct{}
	missing chan []string

	mu        sync.Mutex
	settings  settings
	restart   context.CancelFunc
	connected bool
	lastAt    time.Time
	problem   string
	plans     int // still to be sent

	// What the online instance has. Held during an update.
	updating sync.Mutex
	cursor   *store.ReplicaCursor
	base     string
	revision int64
}

// Open reads the settings.
func (c *Client) Open() error {
	c.wake, c.missing = make(chan struct{}, 1), make(chan []string, 1)
	c.http.Timeout = time.Minute
	// The key must never go to another address.
	c.http.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	data, err := os.ReadFile(filepath.Join(c.Dir, settingsFile)) // #nosec G304 -- internal path
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return json.Unmarshal(data, &c.settings)
}

// Info is what an administrator sees of the link, without the key.
type Info struct {
	URL string `json:"url"` // empty without a link
	// Connected tells that the last exchange went well.
	Connected bool       `json:"connected"`
	LastAt    *time.Time `json:"lastAt"`
	Problem   string     `json:"problem"`
	// Plans is how many remain to be sent.
	Plans int `json:"plans"`
}

// Info returns the state of the link.
func (c *Client) Info() Info {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := Info{URL: c.settings.URL, Connected: c.connected, Problem: c.problem, Plans: c.plans}
	if !c.lastAt.IsZero() {
		at := c.lastAt.UTC()
		out.LastAt = &at
	}
	return out
}

// cleanURL accepts HTTPS, and plain HTTP only where it stays private.
func cleanURL(text string) (string, error) {
	text = strings.TrimSpace(text)
	if !strings.Contains(text, "://") {
		text = "https://" + text
	}
	u, err := url.Parse(text)
	if err != nil || u.Hostname() == "" || u.User != nil || strings.Trim(u.Path, "/") != "" || u.RawQuery != "" || u.Fragment != "" {
		return "", inventory.Refuse("Adresse invalide. Exemple : https://futuroplan.exemple.fr")
	}
	host := u.Hostname()
	ip, err := netip.ParseAddr(host)
	private := err == nil && (ip.IsPrivate() || ip.IsLoopback()) || err != nil && !strings.Contains(host, ".")
	if u.Scheme != "https" && (u.Scheme != "http" || !private) {
		return "", inventory.Refuse("L'adresse doit commencer par https:// : les comptes et la clé y circulent.")
	}
	return u.Scheme + "://" + u.Host, nil
}

// Connect sets the online instance, after a first exchange with it. An empty
// key keeps the present one.
func (c *Client) Connect(ctx context.Context, address, key string) error {
	address, err := cleanURL(address)
	if err != nil {
		return err
	}
	c.mu.Lock()
	next := c.settings
	c.mu.Unlock()
	next.URL = address
	if key = strings.TrimSpace(key); key != "" {
		next.Key = key
	}
	if next.Key == "" {
		return inventory.Refuse("Indique la clé de liaison.")
	}
	if next.Instance == "" {
		next.Instance = newID()
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := c.call(ctx, next, http.MethodGet, RequestsPath+"?wait=0", nil, &Waiting{}); err != nil {
		return inventory.Refuse("%s", explain(err))
	}
	return c.save(next)
}

// Disconnect removes the link.
func (c *Client) Disconnect() error {
	c.mu.Lock()
	next := settings{Instance: c.settings.Instance}
	c.mu.Unlock()
	return c.save(next)
}

func (c *Client) save(next settings) error {
	data, err := json.Marshal(next)
	if err != nil {
		return err
	}
	if err := store.WriteFileAtomic(filepath.Join(c.Dir, settingsFile), data); err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.settings = next
	c.connected, c.problem, c.lastAt, c.plans = false, "", time.Time{}, 0
	if c.restart != nil {
		c.restart()
	}
	return nil
}

func newID() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b) // never fails
	return hex.EncodeToString(b)
}

// Wake tells that something changed.
func (c *Client) Wake() {
	select {
	case c.wake <- struct{}{}:
	default: // already told
	}
}

// Run keeps the online instance up to date until ctx ends.
func (c *Client) Run(ctx context.Context) {
	for ctx.Err() == nil {
		c.mu.Lock()
		s := c.settings
		work, cancel := context.WithCancel(ctx)
		c.restart = cancel
		c.mu.Unlock()
		if s.URL != "" {
			c.updating.Lock()
			c.cursor, c.base = nil, ""
			c.updating.Unlock()
			var wg sync.WaitGroup
			wg.Go(func() { c.sendUpdates(work, s) })
			wg.Go(func() { c.sendPlans(work, s) })
			wg.Go(func() { c.takeRequests(work, s) })
			wg.Wait()
		}
		<-work.Done()
		cancel()
	}
}

const (
	// gather is the least time between two updates.
	gather = time.Second
	// longestWait is between two attempts while the Internet is away.
	longestWait = time.Minute
)

// pause waits, longer after each failure. It returns false once ctx ends.
func pause(ctx context.Context, failures int) bool {
	d := longestWait
	if failures < 6 {
		d = min(d, 2*time.Second<<failures)
	}
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}

func (c *Client) sendUpdates(ctx context.Context, s settings) {
	beat := time.NewTimer(0)
	defer beat.Stop()
	for failures := 0; ; {
		err := c.update(ctx, s)
		if ctx.Err() != nil {
			return
		}
		c.report(err)
		if err != nil {
			if !pause(ctx, failures) {
				return
			}
			failures++
			continue
		}
		failures = 0
		beat.Reset(Heartbeat)
		select {
		case <-ctx.Done():
			return
		case <-beat.C:
		case <-c.wake:
			select {
			case <-ctx.Done():
				return
			case <-time.After(gather):
			}
		}
	}
}

// report keeps the result for the administrator. Without the Internet, which
// is usual, one line in the logs is enough.
func (c *Client) report(err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	before := c.problem
	if err == nil {
		if !c.connected {
			slog.Info("linked to the online instance")
		}
		c.connected, c.problem, c.lastAt = true, "", time.Now()
		return
	}
	c.connected, c.problem = false, explain(err)
	if c.problem != before {
		slog.Warn("the online instance is not up to date", "error", err)
	}
}

// update sends what changed since the last one.
func (c *Client) update(ctx context.Context, s settings) error {
	c.updating.Lock()
	defer c.updating.Unlock()
	err := c.updateOnce(ctx, s)
	var r *refused
	if errors.As(err, &r) && r.Reset {
		c.cursor, c.base = nil, ""
		err = c.updateOnce(ctx, s)
	}
	return err
}

// updateOnce must be called with updating held.
func (c *Client) updateOnce(ctx context.Context, s settings) error {
	// Read before the data: a device is always known before its state.
	status := c.Status()
	tables, cursor, err := c.Store.Changes(ctx, c.cursor)
	if err != nil {
		return err
	}
	u := Update{Replica: store.Replica{Instance: s.Instance, Base: c.base, ID: newID(), Tables: tables}, Schema: store.ReplicaSchema, Version: c.Version}
	if c.base == "" || status.Revision != c.revision {
		u.Status = &status
	}
	var body bytes.Buffer
	z := gzip.NewWriter(&body)
	if err := errors.Join(json.NewEncoder(z).Encode(u), z.Close()); err != nil {
		return err
	}
	var answer UpdateAnswer
	if err := c.sendPieces(ctx, s, UpdatePath, u.ID, bytes.NewReader(body.Bytes()), int64(body.Len()), &answer); err != nil {
		return err
	}
	c.cursor, c.base, c.revision = cursor, u.ID, status.Revision
	select {
	case <-c.missing: // an older list
	default:
	}
	c.missing <- answer.Missing // the only writer
	return nil
}

// sendPieces cuts a content into requests that any proxy accepts. The last one
// gets the answer.
func (c *Client) sendPieces(ctx context.Context, s settings, path, id string, r io.ReaderAt, size int64, answer any) error {
	parts := max(1, (size+PieceSize-1)/PieceSize)
	for i := range parts {
		q := url.Values{"id": {id}, "part": {strconv.FormatInt(i+1, 10)}, "parts": {strconv.FormatInt(parts, 10)}}
		piece := io.NewSectionReader(r, i*PieceSize, min(PieceSize, size-i*PieceSize))
		var to any
		if i == parts-1 {
			to = answer
		}
		if err := c.call(ctx, s, http.MethodPost, path+"?"+q.Encode(), piece, to); err != nil {
			return err
		}
	}
	return nil
}

func (c *Client) sendPlans(ctx context.Context, s settings) {
	failed := map[string]time.Time{}
	for {
		var list []string
		select {
		case <-ctx.Done():
			return
		case list = <-c.missing:
		}
		c.setPlans(len(list))
		// One, then the list is asked again: another may be on screen now.
		for _, files := range list {
			if time.Since(failed[files]) < longestWait {
				continue
			}
			if err := c.sendPlan(ctx, s, files); err != nil && ctx.Err() == nil {
				failed[files] = time.Now()
				slog.Warn("plan not sent to the online instance", "files", files, "error", err)
				continue
			}
			c.setPlans(len(list) - 1)
			c.Wake()
			break
		}
	}
}

func (c *Client) setPlans(n int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.plans = n
}

func (c *Client) sendPlan(ctx context.Context, s settings, files string) error {
	f, err := c.Pack(files)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	return c.sendPieces(ctx, s, FilesPath+files, newID(), f, info.Size(), nil)
}

// takeRequests applies the changes made online, a few at a time.
func (c *Client) takeRequests(ctx context.Context, s settings) {
	slots := make(chan struct{}, 4)
	var wg sync.WaitGroup
	defer wg.Wait()
	for failures := 0; ctx.Err() == nil; {
		var list Waiting
		if err := c.call(ctx, s, http.MethodGet, RequestsPath, nil, &list); err != nil {
			if !pause(ctx, failures) {
				return
			}
			failures++
			continue
		}
		failures = 0
		for _, id := range list.IDs {
			select {
			case <-ctx.Done():
				return
			case slots <- struct{}{}:
			}
			wg.Go(func() {
				defer func() { <-slots }()
				if err := c.applyRequest(ctx, s, id); err != nil && ctx.Err() == nil {
					slog.Warn("change made online", "error", err)
				}
			})
		}
	}
}

func (c *Client) applyRequest(ctx context.Context, s settings, id string) error {
	var in Request
	// The online instance gives it once, and only while someone waits for it:
	// a change is never applied after its author was told that it failed.
	if err := c.call(ctx, s, http.MethodGet, RequestsPath+"/"+id, nil, &in); err != nil {
		return err
	}
	out := c.Handle(ctx, in)
	// The page reads the data again as soon as it has the answer.
	if in.Method != http.MethodGet {
		if err := c.update(ctx, s); err != nil {
			c.Wake()
		}
	}
	body, err := json.Marshal(out)
	if err != nil {
		return err
	}
	return c.call(ctx, s, http.MethodPost, RequestsPath+"/"+id, bytes.NewReader(body), nil)
}

// refused is an answer of the online instance that is not a success.
type refused struct {
	Refusal
	code int
}

func (r *refused) Error() string { return fmt.Sprintf("answer %d: %s", r.code, r.Refusal.Error) }

func (c *Client) call(ctx context.Context, s settings, method, path string, body io.Reader, answer any) error {
	req, err := http.NewRequestWithContext(ctx, method, s.URL+path, body)
	if err != nil {
		return err
	}
	if p, ok := body.(*io.SectionReader); ok {
		req.ContentLength = p.Size()
	}
	req.Header.Set("Authorization", "Bearer "+s.Key)
	req.Header.Set(InstanceHeader, s.Instance)
	req.Header.Set("User-Agent", "FuturoPLAN")
	if body != nil {
		req.Header.Set("Content-Type", "application/octet-stream")
	}
	res, err := c.http.Do(req) // #nosec G704 -- the address is chosen by the administrator
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return err
	}
	if res.StatusCode >= 300 {
		out := &refused{code: res.StatusCode}
		_ = json.Unmarshal(data, &out.Refusal) // empty when a proxy answers
		return out
	}
	if answer == nil {
		return nil
	}
	return json.Unmarshal(data, answer)
}

// explain tells an administrator what is wrong, in French.
func explain(err error) string {
	var r *refused
	var dns *net.DNSError
	var syntax *json.SyntaxError
	switch {
	case errors.As(err, &r) && r.Refusal.Error != "":
		return r.Refusal.Error
	case errors.As(err, &r) && r.code >= 300 && r.code < 400:
		return "Cette adresse renvoie vers une autre. Indique directement l'adresse finale."
	case errors.As(err, &r):
		return fmt.Sprintf("L'instance en ligne ou son reverse proxy a répondu par une erreur %d.", r.code)
	case errors.As(err, &syntax):
		return "Cette adresse ne répond pas comme une instance FuturoPLAN en ligne."
	case errors.As(err, &dns):
		return "Nom introuvable : pas d'accès à Internet, ou adresse erronée."
	case strings.Contains(err.Error(), "certificate"):
		return "Le certificat de l'instance en ligne n'est pas reconnu."
	}
	return "Instance en ligne injoignable : pas d'accès à Internet, ou serveur arrêté."
}
