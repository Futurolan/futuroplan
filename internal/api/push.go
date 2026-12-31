package api

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Futurolan/futuroplan/internal/alerts"
	"github.com/Futurolan/futuroplan/internal/store"
)

// pusher tells people about the outages, from the online instance.
type pusher struct {
	s      *server
	sender *alerts.Sender
	memory alerts.Memory
	// slots bounds what is sent at once.
	slots chan struct{}
	send  func(context.Context, alerts.Subscription, alerts.Message) error
}

// pushKeyFile identifies this server to the push services.
const pushKeyFile = "push-key"

func newPusher(s *server) (*pusher, error) {
	path := filepath.Join(s.DataDir, pushKeyFile)
	key, err := os.ReadFile(path) // #nosec G304 -- internal path
	if errors.Is(err, os.ErrNotExist) {
		if key, err = alerts.NewKey(); err == nil {
			err = store.WriteFileAtomic(path, key)
		}
	}
	if err != nil {
		return nil, err
	}
	p := &pusher{s: s, slots: make(chan struct{}, 8)}
	if p.sender, err = alerts.NewSender(key, s.OnlineURL); err != nil {
		return nil, err
	}
	p.send = p.sender.Send
	text, err := s.Store.MirrorValue(context.Background(), keptAlerts)
	if err != nil {
		return nil, err
	}
	if text != "" {
		if err := json.Unmarshal([]byte(text), &p.memory); err != nil {
			slog.Warn("read what was already notified", "error", err)
		}
	}
	return p, nil
}

func (p *pusher) run(ctx context.Context) {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	failed := false
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		err := p.look(ctx, p.s.now())
		if err != nil && !failed && ctx.Err() == nil {
			slog.Error("look for the outages to notify", "error", err)
		}
		failed = err != nil
	}
}

// look tells what is new since the last time.
func (p *pusher) look(ctx context.Context, now time.Time) error {
	if !p.s.mirror.linked() {
		return nil
	}
	in := alerts.Input{Now: now}
	in.Stale, in.Contact = p.s.mirror.silence()
	in.Status = p.s.mirror.Status()
	var err error
	if in.Event, err = p.s.Store.Watched(ctx); err != nil {
		return err
	}
	before, err := json.Marshal(p.memory)
	if err != nil {
		return err
	}
	news := p.memory.Look(in)
	after, err := json.Marshal(p.memory)
	if err != nil {
		return err
	}
	if len(news) > 0 {
		list, err := p.s.Store.PushSubscriptions(ctx, nil)
		if err != nil {
			slog.Error("read who to notify", "error", err)
		}
		for _, to := range list {
			if u := to.Preferences.MutedUntil; u != nil && now.Before(*u) {
				continue
			}
			for _, n := range news {
				for _, m := range n.Messages(wanted(to.Preferences, in.Event)) {
					p.deliver(ctx, to, m)
				}
			}
		}
	}
	if string(before) == string(after) {
		return nil
	}
	return p.s.Store.SetMirrorValue(ctx, keptAlerts, string(after))
}

// wanted applies the choices of a person. A device that is not placed only
// depends on its type.
func wanted(p store.PushPreferences, w store.Watched) func(int64) bool {
	return func(id int64) bool {
		d := w.Devices[id]
		return !slices.Contains(p.MutedTypes, d.Type) && !slices.Contains(p.MutedPlans, d.PlanID)
	}
}

// deliver sends a message without waiting for it.
func (p *pusher) deliver(ctx context.Context, to store.PushSubscription, m alerts.Message) {
	go func() {
		select {
		case p.slots <- struct{}{}:
			defer func() { <-p.slots }()
		case <-ctx.Done():
			return
		}
		if err := p.sendNow(ctx, to, m); err != nil && ctx.Err() == nil {
			// The address identifies a phone: it stays out of the logs.
			slog.Warn("notification not sent", "subscription", to.ID, "error", withoutAddress(err))
		}
	}()
}

func withoutAddress(err error) string {
	var u interface{ Unwrap() error }
	if text := err.Error(); !strings.Contains(text, "https://") {
		return text
	}
	if errors.As(err, &u) && u.Unwrap() != nil {
		return u.Unwrap().Error()
	}
	return "network error"
}

func (p *pusher) sendNow(ctx context.Context, to store.PushSubscription, m alerts.Message) error {
	err := p.send(ctx, alerts.Subscription{Endpoint: to.Endpoint, Key: to.Key, Auth: to.Auth}, m)
	if errors.Is(err, alerts.ErrGone) {
		return errors.Join(err, p.s.Store.RemoveSubscription(ctx, to.ID))
	}
	return err
}

func (s *server) getPush(w http.ResponseWriter, r *http.Request) error {
	if s.push == nil {
		return errOnlineOnly
	}
	me := currentUser(r)
	list, err := s.Store.PushSubscriptions(r.Context(), me.tokenHash)
	if err != nil {
		return err
	}
	p, err := s.Store.PushPreferences(r.Context(), me.ID)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, struct {
		// Key is what the browser needs to subscribe.
		Key string `json:"key"`
		// Subscribed tells about this browser.
		Subscribed  bool                  `json:"subscribed"`
		Preferences store.PushPreferences `json:"preferences"`
	}{s.push.sender.PublicKey(), len(list) > 0, p})
	return nil
}

func (s *server) subscribe(w http.ResponseWriter, r *http.Request) error {
	if s.push == nil {
		return errOnlineOnly
	}
	// In the format of the browsers.
	var in struct {
		Endpoint       string
		ExpirationTime any
		Keys           struct{ P256dh, Auth string }
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	key, err1 := base64.RawURLEncoding.DecodeString(strings.TrimRight(in.Keys.P256dh, "="))
	auth, err2 := base64.RawURLEncoding.DecodeString(strings.TrimRight(in.Keys.Auth, "="))
	if err := errors.Join(err1, err2, alerts.Subscription{Endpoint: in.Endpoint, Key: key, Auth: auth}.Check()); err != nil {
		slog.Warn("subscription refused", "error", err)
		return badRequest("Ce navigateur utilise un service de notifications inconnu.")
	}
	if err := s.Store.Subscribe(r.Context(), currentUser(r).tokenHash, in.Endpoint, key, auth); err != nil {
		return err
	}
	return s.getPush(w, r)
}

func (s *server) unsubscribe(w http.ResponseWriter, r *http.Request) error {
	if s.push == nil {
		return errOnlineOnly
	}
	if err := s.Store.Unsubscribe(r.Context(), currentUser(r).tokenHash); err != nil {
		return err
	}
	return s.getPush(w, r)
}

func (s *server) setPushPreferences(w http.ResponseWriter, r *http.Request) error {
	if s.push == nil {
		return errOnlineOnly
	}
	var in store.PushPreferences
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	if err := s.Store.SetPushPreferences(r.Context(), currentUser(r).ID, in); err != nil {
		return err
	}
	return s.getPush(w, r)
}

func (s *server) testPush(w http.ResponseWriter, r *http.Request) error {
	if s.push == nil {
		return errOnlineOnly
	}
	list, err := s.Store.PushSubscriptions(r.Context(), currentUser(r).tokenHash)
	if err != nil {
		return err
	}
	if len(list) == 0 {
		return badRequest("Les notifications ne sont pas activées sur cet appareil.")
	}
	err = s.push.sendNow(r.Context(), list[0], alerts.Message{Title: "FuturoPLAN", Body: "Les notifications fonctionnent sur cet appareil.", Tag: "test", URL: "/notifications"})
	if err != nil {
		slog.Warn("test notification", "error", withoutAddress(err))
		return &apiError{http.StatusBadGateway, "Le service de notifications du navigateur a refusé l'envoi. Désactive puis réactive les notifications."}
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
