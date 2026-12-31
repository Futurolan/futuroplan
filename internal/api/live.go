package api

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Futurolan/futuroplan/internal/store"
)

// hub tells the open pages that something changed. They then read the state
// again: a message lost on a poor wifi cannot leave a page out of date.
type hub struct {
	mu       sync.Mutex
	revision int64
	pages    map[chan struct{}]bool
	closed   chan struct{}
	once     sync.Once
	// changed is called after each change of the data.
	changed func()
	// woken is called when the data or the states changed.
	woken func()
}

func newHub() *hub {
	// Starts from the time, so that a restart always looks like a change.
	return &hub{revision: time.Now().UnixMilli(), pages: map[chan struct{}]bool{}, closed: make(chan struct{}), changed: func() {}, woken: func() {}}
}

// Changed must be called after the change is stored.
func (h *hub) Changed() {
	h.mu.Lock()
	h.revision++
	h.mu.Unlock()
	h.changed()
	h.wake()
}

// wake makes the pages compare what they show with the current revisions.
func (h *hub) wake() {
	h.woken()
	h.mu.Lock()
	defer h.mu.Unlock()
	for p := range h.pages {
		select {
		case p <- struct{}{}:
		default: // already told
		}
	}
}

func (h *hub) current() int64 {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.revision
}

func (h *hub) subscribe() (page chan struct{}, leave func()) {
	page = make(chan struct{}, 1)
	h.mu.Lock()
	h.pages[page] = true
	h.mu.Unlock()
	return page, func() {
		h.mu.Lock()
		delete(h.pages, page)
		h.mu.Unlock()
	}
}

// close ends the open connections, for a quick stop.
func (h *hub) close() { h.once.Do(func() { close(h.closed) }) }

// heartbeat lets the page notice a dead connection.
const heartbeat = 10 * time.Second

// gather is the least time between two messages: when a distribution switch
// starts, dozens of devices change together.
const gather = 250 * time.Millisecond

func (s *server) live(w http.ResponseWriter, r *http.Request) error {
	rc := http.NewResponseController(w)
	// The limits of the server are meant for ordinary requests.
	if err := rc.SetReadDeadline(time.Time{}); err != nil && !errors.Is(err, http.ErrNotSupported) {
		return err
	}
	page, leave := s.hub.subscribe()
	defer leave()
	screen, isScreen := currentDisplay(r)
	if isScreen {
		defer s.pairings.connected(screen.ID)()
	}
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Accel-Buffering", "no")
	send := func() error {
		if err := rc.SetWriteDeadline(time.Now().Add(heartbeat)); err != nil && !errors.Is(err, http.ErrNotSupported) {
			return err
		}
		if _, err := fmt.Fprintf(w, "data: %d %d\n\n", s.hub.current(), s.Monitor.Revision()); err != nil {
			return err
		}
		return rc.Flush()
	}
	tick := time.NewTicker(heartbeat)
	defer tick.Stop()
	for {
		if err := send(); err != nil {
			return nil //nolint:nilerr // the page is gone
		}
		select {
		case <-r.Context().Done():
			return nil
		case <-s.hub.closed:
			return nil
		case <-page:
			select {
			case <-r.Context().Done():
				return nil
			case <-time.After(gather):
			}
			select {
			case <-page: // told by the next message
			default:
			}
		case <-tick.C:
			// The account may have been disabled meanwhile, or the screen revoked.
			var err error
			if isScreen {
				_, _, err = s.pairedDisplay(r)
			} else {
				_, err = s.authenticate(w, r)
			}
			if errors.Is(err, store.ErrNotFound) {
				return nil
			}
		}
	}
}

type versionJSON struct {
	store.PlanVersion
	Step string `json:"step"`
}

type planJSON struct {
	store.Plan
	Versions []versionJSON `json:"versions"`
}

// getState sends everything the interface shows.
func (s *server) getState(w http.ResponseWriter, r *http.Request) error {
	// Read first: a change made meanwhile makes the page ask again.
	revision := s.hub.current()
	st, err := s.Store.State(r.Context(), eventParam(r))
	if err != nil {
		return err
	}
	s.writeState(w, r, revision, st)
	return nil
}

// displayState is getState for an associated screen.
func (s *server) displayState(w http.ResponseWriter, r *http.Request) error {
	revision := s.hub.current()
	d, _ := currentDisplay(r)
	st, err := s.Store.DisplayState(r.Context(), d.Settings)
	if err != nil {
		return err
	}
	s.writeState(w, r, revision, st)
	return nil
}

func (s *server) writeState(w http.ResponseWriter, r *http.Request, revision int64, st store.State) {
	steps := s.Plans.Steps()
	if s.mirror != nil {
		s.showReceivedPlans(st.Plans, steps)
	}
	out := struct {
		Revision int64 `json:"revision"`
		store.State
		Plans []planJSON `json:"plans"`
	}{revision, st, make([]planJSON, len(st.Plans))}
	for i, p := range st.Plans {
		out.Plans[i] = planJSON{p, make([]versionJSON, len(p.Versions))}
		for j, v := range p.Versions {
			out.Plans[i].Versions[j] = versionJSON{v, steps[v.Files]}
		}
	}
	writeCompressed(w, r, out)
}

// writeCompressed is for the large answers, read by phones.
func writeCompressed(w http.ResponseWriter, r *http.Request, out any) {
	if !strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		writeJSON(w, http.StatusOK, out)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "application/json; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("Content-Encoding", "gzip")
	z := gzip.NewWriter(w)
	if err := errors.Join(json.NewEncoder(z).Encode(out), z.Close()); err != nil {
		slog.Debug("write response", "error", err)
	}
}

func (s *server) listOperations(w http.ResponseWriter, r *http.Request) error {
	return s.writeOperations(w, r, 0)
}

func (s *server) deviceHistory(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	return s.writeOperations(w, r, id)
}

func (s *server) writeOperations(w http.ResponseWriter, r *http.Request, device int64) error {
	list, err := s.Store.Operations(r.Context(), device, currentUser(r).Role)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, list)
	return nil
}

func (s *server) undo(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	skipped, err := s.Store.Undo(r.Context(), actor(r), id)
	if err != nil {
		return err
	}
	s.hub.Changed()
	writeJSON(w, http.StatusOK, map[string]int{"skipped": skipped})
	return nil
}

func actor(r *http.Request) store.Actor {
	u := currentUser(r)
	return store.Actor{Name: u.Username, Role: u.Role, Event: eventParam(r)}
}

// eventParam is the event the page shows, 0 for the active one.
func eventParam(r *http.Request) int64 {
	v := r.URL.Query().Get("event")
	if v == "" {
		return 0
	}
	id, err := strconv.ParseInt(v, 10, 64)
	if err != nil || id < 1 {
		return -1 // never the active one by mistake
	}
	return id
}

// changed answers a request that modified something. operation is what the
// person may undo, 0 when there is nothing.
func (s *server) changed(w http.ResponseWriter, operation int64, err error) error {
	if err != nil {
		return err
	}
	s.hub.Changed()
	writeJSON(w, http.StatusOK, map[string]int64{"operation": operation})
	return nil
}

// Run does the background work of the API until ctx ends.
func (a *API) Run(ctx context.Context) {
	var wg sync.WaitGroup
	wg.Go(func() { a.server.Monitor.Run(ctx) })
	if a.server.mirror == nil {
		wg.Go(func() { a.server.link.Run(ctx) })
		wg.Go(func() { a.server.Surveyor.Run(ctx) })
		wg.Go(func() { a.server.Plans.Run(ctx) })
	} else {
		wg.Go(func() { a.server.push.run(ctx) })
	}
	wg.Wait()
}
