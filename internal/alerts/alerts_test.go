package alerts

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Futurolan/futuroplan/internal/collector"
	"github.com/Futurolan/futuroplan/internal/state"
	"github.com/Futurolan/futuroplan/internal/store"
)

type site struct {
	t   *testing.T
	m   Memory
	in  Input
	got []string // titles, since the last check
}

func newSite(t *testing.T) *site {
	now := time.Date(2028, 3, 25, 12, 0, 0, 0, time.UTC)
	s := &site{t: t, in: Input{Now: now, Contact: now,
		Status: collector.Status{Ready: true, EventID: 1, Devices: map[int64]collector.Device{}},
		Event:  store.Watched{EventID: 1, Live: true, Timezone: "Europe/Paris", Devices: map[int64]store.WatchedDevice{}}}}
	for id := int64(1); id <= 9; id++ {
		s.in.Status.Devices[id] = collector.Device{State: state.Up}
		s.in.Event.Devices[id] = store.WatchedDevice{Name: "sw-" + string(rune('0'+id)), Type: "switch", PlanID: 1}
	}
	s.wait(10 * time.Second)
	s.expect()
	return s
}

func (s *site) set(id int64, st state.State, behind ...int64) {
	var list []state.Alert
	for _, a := range s.in.Status.Alerts {
		if a.DeviceID != id {
			list = append(list, a)
		}
	}
	if st == state.Down {
		list = append(list, state.Alert{DeviceID: id, Since: s.in.Now, Behind: behind})
	}
	s.in.Status.Alerts = list
	if id != 0 {
		s.in.Status.Devices[id] = collector.Device{State: st}
	}
}

// wait lets the time pass, a second at a time. The site gives news meanwhile.
func (s *site) wait(d time.Duration) {
	for range int(d.Seconds()) {
		s.in.Now = s.in.Now.Add(time.Second)
		if !s.in.Stale {
			s.in.Contact = s.in.Now
		}
		for _, n := range s.m.Look(s.in) {
			for _, m := range n.Messages(func(int64) bool { return true }) {
				s.got = append(s.got, m.Title+" | "+m.Body)
			}
		}
	}
}

func (s *site) expect(want ...string) {
	s.t.Helper()
	if strings.Join(s.got, "\n") != strings.Join(want, "\n") {
		s.t.Errorf("got:\n%s\nwant:\n%s", strings.Join(s.got, "\n"), strings.Join(want, "\n"))
	}
	s.got = nil
}

func TestOutageAndReturn(t *testing.T) {
	s := newSite(t)
	s.set(1, state.Down, 2, 3)
	s.wait(time.Minute)
	s.expect("sw-1 en panne | 2 équipements injoignables. Depuis 13:00.")
	s.wait(time.Hour)
	s.expect() // no reminder out of the production
	s.set(1, state.Up)
	s.wait(time.Minute)
	s.expect("sw-1 rétabli | Panne de 1 h 01.")
}

func TestManyAtOnce(t *testing.T) {
	s := newSite(t)
	s.set(1, state.Down)
	s.wait(time.Second)
	for id := int64(2); id <= 6; id++ {
		s.set(id, state.Down)
	}
	s.wait(time.Minute)
	s.expect("6 pannes | sw-1, sw-2, sw-3, sw-4, sw-5, et 1 de plus.")
	for id := int64(1); id <= 6; id++ {
		s.set(id, state.Up)
	}
	s.wait(time.Minute)
	s.expect("6 équipements rétablis | sw-1, sw-2, sw-3, sw-4, sw-5, et 1 de plus.")
}

func TestShortOutageIsNotTold(t *testing.T) {
	s := newSite(t)
	s.set(1, state.Down)
	s.wait(2 * time.Second)
	s.set(1, state.Up)
	s.wait(time.Minute)
	s.expect()
}

func TestSetAsideIsNotARecovery(t *testing.T) {
	s := newSite(t)
	s.set(1, state.Down)
	s.wait(time.Minute)
	s.got = nil
	s.set(1, state.Maintenance)
	s.wait(time.Minute)
	s.expect()
	s.set(1, state.Down)
	s.wait(time.Minute)
	s.expect("sw-1 en panne | Depuis 13:02.")
	delete(s.in.Status.Devices, 1) // left the event
	s.in.Status.Alerts = nil
	s.wait(time.Minute)
	s.expect()
}

// After a restart of the local instance, everything is unknown for a while.
func TestRestartOfTheLocalInstance(t *testing.T) {
	s := newSite(t)
	s.set(1, state.Down)
	s.wait(time.Minute)
	s.got = nil
	s.in.Status.Ready = false
	s.wait(5 * time.Second)
	s.in.Status.Ready = true
	s.set(1, state.Unknown)
	s.wait(20 * time.Second)
	s.set(1, state.Down)
	s.wait(time.Minute)
	s.expect()
	s.set(1, state.Unknown)
	s.wait(20 * time.Second)
	s.set(1, state.Up)
	s.wait(time.Minute)
	s.expect("sw-1 rétabli | Panne de 1 min.")
}

func TestBlind(t *testing.T) {
	s := newSite(t)
	s.set(1, state.Down)
	s.wait(time.Minute)
	s.got = nil
	before := s.in.Status.Alerts
	s.in.Status.Alerts = nil
	s.set(0, state.Down, 1, 2, 3)
	s.wait(time.Minute)
	s.expect("Supervision aveugle | Les équipements raccordés au serveur ne répondent plus. Depuis 13:01.")
	s.in.Status.Alerts = before
	s.wait(time.Minute)
	s.expect("La supervision fonctionne à nouveau | Coupée pendant 1 min.")
}

func TestSetupIsSilent(t *testing.T) {
	s := newSite(t)
	s.in.Event.Live = false
	s.set(1, state.Down)
	s.set(2, state.Down)
	s.wait(time.Hour)
	s.in.Stale = true
	s.wait(time.Hour)
	s.in.Stale = false
	s.wait(time.Minute)
	s.expect()
	// Going live tells what is wrong, once.
	s.in.Event.Live = true
	s.wait(time.Minute)
	s.expect("2 pannes | sw-1, sw-2.")
}

func TestSilentSite(t *testing.T) {
	s := newSite(t)
	s.set(1, state.Down)
	s.wait(time.Minute)
	s.got = nil
	s.in.Stale = true
	s.wait(2 * time.Minute)
	s.expect()
	s.wait(time.Hour)
	s.expect("Le site ne répond plus | Plus de nouvelles de l'instance locale depuis 13:01. Internet, l'électricité ou le serveur est peut-être coupé sur place.")
	// Meanwhile, one was repaired and two others failed.
	s.in.Stale = false
	s.set(1, state.Up)
	s.set(2, state.Down)
	s.set(3, state.Down, 4, 5)
	s.wait(time.Hour)
	s.expect("Le site répond à nouveau | 2 pannes en cours : sw-3 (+2), sw-2.")
	s.set(2, state.Up)
	s.wait(time.Minute)
	s.expect("sw-2 rétabli | Panne de 1 h 00.")
}

// A silence too short to be told still gives a single message at the end.
func TestShortSilence(t *testing.T) {
	s := newSite(t)
	s.in.Stale = true
	s.wait(2 * time.Minute)
	s.in.Stale = false
	s.set(2, state.Down)
	s.set(3, state.Down)
	s.wait(time.Minute)
	s.expect("2 pannes | sw-2, sw-3.")
}

func TestProduction(t *testing.T) {
	s := newSite(t)
	start, end := s.in.Now, s.in.Now.Add(time.Hour)
	s.in.Event.Period = store.Period{Start: &start, End: &end}
	s.set(1, state.Down, 2)
	s.wait(30 * time.Minute)
	s.expect("PRODUCTION · sw-1 en panne | 1 équipement injoignable. Depuis 13:00.",
		"PRODUCTION · sw-1 toujours en panne | 1 équipement injoignable. Depuis 13:00.")
	s.set(1, state.Up)
	s.wait(time.Minute)
	s.expect("sw-1 rétabli | Panne de 30 min.")
}

func TestOnlyWhatIsWanted(t *testing.T) {
	n := News{Kind: Down, Timezone: "Europe/Paris", Outages: []Outage{{DeviceID: 1, Name: "sw-1", Behind: []int64{2}}, {DeviceID: 3, Name: "cam-3"}, {DeviceID: 4, Name: "cam-4"}, {DeviceID: 5, Name: "cam-5"}}}
	got := n.Messages(func(id int64) bool { return id == 2 })
	if len(got) != 1 || got[0].Title != "sw-1 en panne" || got[0].URL != "/?device=1" {
		t.Errorf("got %+v", got)
	}
	if got := n.Messages(func(int64) bool { return false }); len(got) != 0 {
		t.Errorf("got %+v", got)
	}
}

func decode(t *testing.T, text string) []byte {
	t.Helper()
	b, err := b64.DecodeString(text)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// The example of RFC 8291, appendix A.
func TestEncryptionOfTheStandard(t *testing.T) {
	private, err := ecdh.P256().NewPrivateKey(decode(t, "yfWPiYE-n46HLnH0KqZOF1fJJU3MYrct3AELtAQ-oRw"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := encrypt([]byte("When I grow up, I want to be a watermelon"), Subscription{
		Key:  decode(t, "BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4"),
		Auth: decode(t, "BTBZMqHH6r4Tts7J_aSIgg"),
	}, private, decode(t, "DGv6ra1nlYgDCS1FRnbzlw"))
	if err != nil {
		t.Fatal(err)
	}
	want := append(decode(t, "DGv6ra1nlYgDCS1FRnbzlwAAEABBBP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27mlmlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A8"),
		decode(t, "8pfeW0KbunFT06SuDKoJH9Ql87S1QUrdirN6GcG7sFz1y1sqLgVi1VhjVkHsUoEsbI_0LpXMuGvnzQ")...)
	if !bytes.Equal(got, want) {
		t.Errorf("got  %x\nwant %x", got, want)
	}
}

func browser(t *testing.T, endpoint string) Subscription {
	t.Helper()
	k, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return Subscription{Endpoint: endpoint, Key: k.PublicKey().Bytes(), Auth: make([]byte, 16)}
}

func TestSend(t *testing.T) {
	var header http.Header
	code := http.StatusCreated
	service := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		header = r.Header
		w.WriteHeader(code)
	}))
	defer service.Close()
	key, err := NewKey()
	if err != nil {
		t.Fatal(err)
	}
	s, err := NewSender(key, "https://plan.example.org")
	if err != nil {
		t.Fatal(err)
	}
	to := browser(t, service.URL+"/x")
	if err := s.Send(context.Background(), to, Message{Title: "a", Tag: "device-1", urgent: true}); err != nil {
		t.Fatal(err)
	}
	if n := len(header.Get("Topic")); n == 0 || n > 32 || header.Get("Urgency") != "high" || header.Get("TTL") != "3600" {
		t.Errorf("got %v", header)
	}
	// The signature is the one of the announced key.
	token, public, _ := strings.Cut(strings.TrimPrefix(header.Get("Authorization"), "vapid t="), ", k=")
	point := decode(t, public)
	i := strings.LastIndex(token, ".")
	sum, signature := sha256.Sum256([]byte(token[:i])), decode(t, token[i+1:])
	k, err := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), point)
	if err != nil {
		t.Fatal(err)
	}
	if !ecdsa.Verify(k, sum[:], new(big.Int).SetBytes(signature[:32]), new(big.Int).SetBytes(signature[32:])) {
		t.Error("wrong signature")
	}
	if claims := string(decode(t, strings.Split(token, ".")[1])); !strings.Contains(claims, `"aud":"`+service.URL+`"`) || !strings.Contains(claims, `"sub":"https://plan.example.org"`) {
		t.Errorf("claims %s", claims)
	}
	code = http.StatusGone
	if err := s.Send(context.Background(), to, Message{}); !errors.Is(err, ErrGone) {
		t.Errorf("got %v", err)
	}
}

func TestOnlyKnownPushServices(t *testing.T) {
	for endpoint, ok := range map[string]bool{
		"https://fcm.googleapis.com/fcm/send/x":                true,
		"https://updates.push.services.mozilla.com/wpush/v2/x": true,
		"https://web.push.apple.com/x":                         true,
		"https://wns2-par02p.notify.windows.com/w/?token=x":    true,
		"http://fcm.googleapis.com/x":                          false,
		"https://fcm.googleapis.com:8443/x":                    false,
		"https://10.0.0.1/x":                                   false,
		"https://googleapis.com.example.org/x":                 false,
		"https://user@fcm.googleapis.com/x":                    false,
	} {
		if err := browser(t, endpoint).Check(); (err == nil) != ok {
			t.Errorf("%s: %v", endpoint, err)
		}
	}
}
