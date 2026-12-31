package api

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/Futurolan/futuroplan/internal/store"
)

const (
	displayCookie   = "futuroplan_display"
	displayLifetime = 365 * 24 * time.Hour
	// pairingLifetime is how long a code can be used.
	pairingLifetime = 5 * time.Minute
	// maxPairings and maxPairingsPerAddress bound what strangers can store.
	maxPairings           = 100
	maxPairingsPerAddress = 10
)

// pairing is a screen that shows a code and waits to be accepted.
type pairing struct {
	tokenHash string
	address   string
	expires   time.Time
}

// pairings are the screens waiting, by code, and the number of open
// connections of those associated. All of it is lost by a restart: the screens
// ask for another code.
type pairings struct {
	now    func() time.Time
	mu     sync.Mutex
	list   map[string]*pairing
	online map[int64]int
}

var errTooManyScreens = &apiError{http.StatusTooManyRequests, "Trop de TV attendent une association. Réessaie dans quelques minutes."}

// code returns the code of a screen, a new one when the last has expired.
func (p *pairings) code(tokenHash []byte, address string) (string, time.Time, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	now, same := p.now(), 0
	for code, w := range p.list {
		switch {
		case !w.expires.After(now):
			delete(p.list, code)
		case w.tokenHash == string(tokenHash):
			return code, w.expires, nil
		case w.address == address:
			same++
		}
	}
	if len(p.list) >= maxPairings || same >= maxPairingsPerAddress {
		return "", now, errTooManyScreens
	}
	for {
		n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
		if err != nil {
			return "", now, err
		}
		code := fmt.Sprintf("%06d", n)
		if p.list[code] == nil {
			w := &pairing{string(tokenHash), address, now.Add(pairingLifetime)}
			p.list[code] = w
			return code, w.expires, nil
		}
	}
}

// find returns the screen that shows a code.
func (p *pairings) find(code string) (tokenHash []byte, ok bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	w := p.list[code]
	if w == nil || !w.expires.After(p.now()) {
		return nil, false
	}
	return []byte(w.tokenHash), true
}

func (p *pairings) forget(code string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.list, code)
}

func (p *pairings) connected(id int64) (leave func()) {
	add := func(n int) {
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.online[id] += n; p.online[id] == 0 {
			delete(p.online, id)
		}
	}
	add(1)
	return func() { add(-1) }
}

func (p *pairings) isOnline(id int64) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.online[id] > 0
}

type displayKey struct{}

// currentDisplay is the associated screen making the request.
func currentDisplay(r *http.Request) (store.Display, bool) {
	d, ok := r.Context().Value(displayKey{}).(store.Display)
	return d, ok
}

// pairedDisplay returns the screen of the cookie, or store.ErrNotFound.
func (s *server) pairedDisplay(r *http.Request) (store.Display, string, error) {
	c, err := r.Cookie(displayCookie)
	if err != nil || len(c.Value) > 100 {
		return store.Display{}, "", store.ErrNotFound
	}
	d, err := s.Store.DisplayByToken(r.Context(), hashToken(c.Value))
	return d, c.Value, err
}

func (s *server) guardDisplay(rt route) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		d, _, err := s.pairedDisplay(r)
		if errors.Is(err, store.ErrNotFound) {
			err = &apiError{http.StatusUnauthorized, "Cette TV n'est plus associée."}
		}
		if err == nil {
			err = rt.handle(w, r.WithContext(context.WithValue(r.Context(), displayKey{}, d)))
		}
		if err != nil {
			writeError(w, r, err)
		}
	})
}

type tvDisplay struct {
	Name     string                `json:"name"`
	Settings store.DisplaySettings `json:"settings"`
}

// getTV tells a screen what to show: a code until someone accepts it, then its
// settings. It is read again after each change.
func (s *server) getTV(w http.ResponseWriter, r *http.Request) error {
	out := struct {
		// Version lets a screen that nobody touches load the new interface.
		Version  string     `json:"version"`
		Timezone string     `json:"timezone"`
		Display  *tvDisplay `json:"display"`
		Code     string     `json:"code"`
		// Seconds the code can still be used.
		Seconds int `json:"seconds"`
		// Linked tells that the code can also be typed on the online instance.
		Linked bool `json:"linked"`
	}{Version: s.Version, Linked: s.link != nil && s.link.Info().URL != ""}
	var err error
	if out.Timezone, err = s.Store.Timezone(r.Context()); err != nil {
		return err
	}
	d, token, err := s.pairedDisplay(r)
	switch {
	case err == nil:
		out.Display = &tvDisplay{d.Name, d.Settings}
	case !errors.Is(err, store.ErrNotFound):
		return err
	default:
		c, err := r.Cookie(displayCookie)
		if err == nil && len(c.Value) <= 100 {
			token = c.Value
		} else {
			token = newToken()
		}
		var expires time.Time
		if out.Code, expires, err = s.pairings.code(hashToken(token), s.clientAddress(r)); err != nil {
			return err
		}
		out.Seconds = int(expires.Sub(s.now()).Seconds())
	}
	s.setNamedCookie(w, r, displayCookie, token, displayLifetime)
	writeJSON(w, http.StatusOK, out)
	return nil
}

type displayJSON struct {
	store.Display
	Online bool `json:"online"`
}

func (s *server) listDisplays(w http.ResponseWriter, r *http.Request) error {
	list, err := s.Store.Displays(r.Context())
	if err != nil {
		return err
	}
	out := make([]displayJSON, len(list))
	for i, d := range list {
		out[i] = displayJSON{d, s.pairings.isOnline(d.ID)}
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}

func (s *server) addDisplay(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Code, Name string
		Settings   store.DisplaySettings
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	name, err := cleanName(in.Name)
	if err != nil {
		return err
	}
	if err := in.Settings.Check(); err != nil {
		return err
	}
	// By account too: the requests made online all come from the same address.
	done, err := s.attempt(r, "|tv|"+currentUser(r).Username)
	if err != nil {
		return err
	}
	code := strings.Join(strings.Fields(in.Code), "")
	token, ok := s.pairings.find(code)
	if !ok {
		return badRequest("Code inconnu ou expiré. Vérifie celui qu'affiche la TV.")
	}
	done()
	if err := s.Store.AddDisplay(r.Context(), actor(r), name, token, in.Settings); err != nil {
		return err
	}
	s.pairings.forget(code)
	return s.changed(w, 0, nil)
}

func (s *server) updateDisplay(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	var in struct {
		Name     string
		Settings store.DisplaySettings
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	name, err := cleanName(in.Name)
	if err != nil {
		return err
	}
	return s.changed(w, 0, s.Store.UpdateDisplay(r.Context(), id, name, in.Settings))
}

func (s *server) deleteDisplay(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	return s.changed(w, 0, s.Store.DeleteDisplay(r.Context(), id))
}
