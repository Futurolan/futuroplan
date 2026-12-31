package main

import (
	"io"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Futurolan/futuroplan/internal/store"
	"github.com/Futurolan/futuroplan/migrations"
)

func e(name, kind, icon, ip string, root bool) entry {
	return entry{Name: name, Type: kind, Icon: icon, IP: ip, Root: root}
}

func answering(f *fleet, name string) bool { return f.answers(f.byName[name].ip) }

func TestInventoryWithoutCore(t *testing.T) {
	f := newFleet()
	list := []entry{
		e("distri-1", "switch", "distribution", "10.0.0.1", false),
		e("distri-2", "switch", "distribution", "10.0.0.2", false),
		e("poe-1", "switch", "access-poe", "10.0.1.1", false),
		e("poe-2", "switch", "access-poe", "10.0.1.2", false),
		e("ap-1", "ap", "", "192.168.1.1", false),
		e("ap-2", "ap", "", "192.168.1.2", false),
		e("ap-3", "ap", "", "", false),
	}
	f.replace(devicesOf(list), nil)
	if len(f.roots) != 2 || len(f.byIP) != 6 {
		t.Fatalf("%d roots, %d addresses", len(f.roots), len(f.byIP))
	}
	must(t, f.power("distri-2", false))
	for name, want := range map[string]bool{"distri-1": true, "poe-1": true, "ap-1": true, "distri-2": false, "poe-2": false, "ap-2": false} {
		if answering(f, name) != want {
			t.Errorf("%s answers: %v", name, !want)
		}
	}
	// A change of the inventory keeps the outages and the cabling.
	list[4].IP = "192.168.1.9"
	f.replace(devicesOf(append(list, e("ap-4", "ap", "", "192.168.1.4", false))), nil)
	if !answering(f, "ap-1") || answering(f, "ap-2") || answering(f, "ap-4") {
		t.Error("the outage was lost")
	}
	if f.answers(netip.MustParseAddr("192.168.1.1")) {
		t.Error("the previous address still answers")
	}
}

func TestTypedLinks(t *testing.T) {
	f := newFleet()
	list := []entry{
		e("core", "switch", "core", "10.0.0.1", false),
		e("distri-1", "switch", "distribution", "10.0.0.2", false),
		e("distri-2", "switch", "distribution", "10.0.0.3", false),
		e("sw-1", "switch", "access", "10.0.1.1", false),
		e("sw-2", "switch", "access", "10.0.1.2", false),
		e("sw-3", "switch", "access", "10.0.1.3", false),
	}
	silentWithout := func(name string) []string {
		t.Helper()
		must(t, f.reset())
		if s := f.silent(); len(s) != 0 {
			t.Fatalf("silent without any outage: %v", s)
		}
		must(t, f.power(name, false))
		return slices.Sorted(maps.Keys(f.silent()))
	}
	// sw-1 is on the other distribution switch than supposed. sw-3 follows sw-2,
	// whose own way to the server was not typed.
	links := []typedCable{{A: "sw-1", B: "DISTRI-2"}, {A: "sw-2", B: "sw-3"}, {A: "sw-1", B: "unknown"}}
	f.replace(devicesOf(list), links)
	if s := silentWithout("distri-2"); !slices.Equal(s, []string{"distri-2", "sw-1", "sw-2", "sw-3"}) {
		t.Error(s)
	}
	if s := silentWithout("distri-1"); !slices.Equal(s, []string{"distri-1"}) {
		t.Error(s)
	}
	// The server is where it was said to be, and nowhere else.
	list[2].Root = true
	f.replace(devicesOf(list), links)
	if s := silentWithout("core"); slices.Contains(s, "sw-1") || slices.Contains(s, "distri-2") {
		t.Error(s)
	}
	// Nobody said how the core reaches distri-2: it answers by itself.
	if len(f.roots) != 2 || f.roots[0].name != "distri-2" {
		t.Errorf("%d roots", len(f.roots))
	}
}

func TestFictionalCables(t *testing.T) {
	f := fictional()
	var out strings.Builder
	must(t, f.writeCables(&out))
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	links := []typedCable{}
	for _, l := range lines[1:] {
		a, b, _ := strings.Cut(l, ",")
		links = append(links, typedCable{A: a, B: b})
	}
	// Typed, they give the same network.
	typed := fictional()
	typed.replace(typed.devices, nil)
	fresh := fictional().devices
	for _, d := range fresh {
		d.links, d.uplinks = nil, nil
	}
	typed.replace(fresh, links)
	for _, name := range []string{"sw-6400sr-distri-003", "sw-6400qr-001", "sw-5200tx-010"} {
		must(t, f.power(name, false))
		must(t, typed.power(name, false))
		if a, b := f.silent(), typed.silent(); !maps.Equal(a, b) || len(a) == 0 {
			t.Errorf("%s: %d and %d silent", name, len(a), len(b))
		}
		must(t, f.reset())
		must(t, typed.reset())
	}
}

func TestLoneDevices(t *testing.T) {
	f := newFleet()
	f.replace(devicesOf([]entry{e("TV", "tv", "", "10.0.0.1", false), e("srv", "switch", "servers", "10.0.0.2", false)}), nil)
	if !answering(f, "tv") || !answering(f, "srv") {
		t.Error("a device without any upper tier is silent")
	}
}

func TestSeries(t *testing.T) {
	f := fictional()
	must(t, f.power("borne-00*", false))
	if s := f.silent(); len(s) != 9 {
		t.Fatalf("%d silent, want 9", len(s))
	}
	if f.power("nope-*", false) == nil || f.power("[", false) == nil {
		t.Error("wrong pattern accepted")
	}
}

func TestForward(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "hello") }))
	defer srv.Close()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	must(t, err)
	defer func() { _ = l.Close() }()
	go func() { _ = forward(t.Context(), l, srv.Listener.Addr().String()) }()
	res, err := http.Get("http://" + l.Addr().String())
	must(t, err)
	body, err := io.ReadAll(res.Body)
	must(t, err)
	must(t, res.Body.Close())
	if string(body) != "hello" {
		t.Errorf("%q", body)
	}
}

func TestPrepare(t *testing.T) {
	ctx, from, to := t.Context(), t.TempDir(), t.TempDir()
	if prepare(ctx, io.Discard, from, to) == nil {
		t.Fatal("nothing to copy, but no error")
	}
	s, err := store.Open(ctx, from, migrations.FS)
	must(t, err)
	must(t, s.CreateEvent(ctx, store.NewEvent{Name: "LAN"}))
	must(t, s.Backup(ctx, store.BackupAuto))
	time.Sleep(2 * time.Millisecond) // the name of a copy is its date
	must(t, s.CreateEvent(ctx, store.NewEvent{Name: "Other"}))
	must(t, s.Backup(ctx, store.BackupAuto))
	must(t, os.MkdirAll(filepath.Join(from, "plans", "a"), 0o700))
	must(t, os.WriteFile(filepath.Join(from, "plans", "a", "tile"), []byte("x"), 0o600))
	must(t, s.SetDefaultCommunity(ctx, "real-secret"))
	must(t, s.Backup(ctx, store.BackupAuto))
	must(t, os.WriteFile(filepath.Join(from, "online.json"), []byte("{}"), 0o600))

	must(t, prepare(ctx, io.Discard, from, to))
	must(t, prepare(ctx, io.Discard, from, to)) // keeps what is there
	if _, err := os.Stat(filepath.Join(to, "plans", "a", "tile")); err != nil {
		t.Error(err)
	}
	if _, err := os.Stat(filepath.Join(to, "online.json")); !os.IsNotExist(err) {
		t.Error("the copy would be linked to the online instance", err)
	}
	trial, err := store.Open(ctx, to, migrations.FS)
	must(t, err)
	if v, err := trial.Community(ctx, 0); err != nil || v != fictionalCommunity {
		t.Error("wrong community", err)
	}
	must(t, trial.Close())
	db, err := openDatabase(filepath.Join(to, databaseName), "ro")
	must(t, err)
	defer func() { _ = db.Close() }()
	var names string
	must(t, db.QueryRowContext(ctx, "SELECT group_concat(name, '|') FROM (SELECT name FROM event ORDER BY id)").Scan(&names))
	if names != trialPrefix+"LAN|"+trialPrefix+"Other" {
		t.Error(names)
	}
	if n, err := readNetwork(ctx, db); err != nil || len(n.Devices) != 0 || len(n.Links) != 0 {
		t.Error(n, err)
	}
	must(t, s.Close())
}
