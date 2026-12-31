package main

import (
	"strings"
	"testing"
	"time"
)

func (f *fleet) silent() map[string]bool {
	out := map[string]bool{}
	for _, d := range f.devices {
		if !f.answers(d.ip) {
			out[d.name] = true
		}
	}
	return out
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestFleet(t *testing.T) {
	for halves := 1; halves <= 2; halves++ {
		f := fictionalOf(halves)
		if n := 500 * halves; len(f.devices) != n || len(f.byIP) != n || len(f.byName) != n {
			t.Fatalf("%d devices, %d addresses, %d names", len(f.devices), len(f.byIP), len(f.byName))
		}
		for _, d := range f.devices {
			if !fictionalNetwork.Contains(d.ip) || d.ip.As4()[2] == 255 || len(d.links) == 0 {
				t.Errorf("%s: %s, %d links", d.name, d.ip, len(d.links))
			}
		}
		if s := f.silent(); len(s) != 0 {
			t.Fatalf("silent at start: %v", s)
		}
	}
}

func TestIsolatedFailure(t *testing.T) {
	f := fictional()
	must(t, f.power("BORNE-007", false))
	if s := f.silent(); len(s) != 1 || !s["BORNE-007"] {
		t.Fatalf("%v", s)
	}
	must(t, f.power("borne-007", true))
	if s := f.silent(); len(s) != 0 {
		t.Fatalf("%v", s)
	}
	if f.power("nope", false) == nil {
		t.Fatal("unknown device accepted")
	}
}

func TestDistributionLossSilencesWhatIsBehind(t *testing.T) {
	f := fictional()
	const name = "sw-6400sr-distri-003"
	// Expected: the switch, its access switches, and what they connect.
	want := map[string]bool{name: true}
	for _, a := range f.byName[name].links {
		if a.role == "cœur" {
			continue
		}
		want[a.name] = true
		for _, leaf := range a.links {
			if leaf.kind != "switch" {
				want[leaf.name] = true
			}
		}
	}
	must(t, f.power(name, false))
	got := f.silent()
	if len(got) != len(want) || len(got) < 20 {
		t.Fatalf("%d silent, want %d", len(got), len(want))
	}
	for n := range want {
		if !got[n] {
			t.Errorf("%s still answers", n)
		}
	}
}

func TestRedundancy(t *testing.T) {
	f := fictional()
	must(t, f.power("sw-6400qr-001", false))
	if s := f.silent(); len(s) != 1 {
		t.Fatalf("losing one core silences %d devices", len(s))
	}
	must(t, f.power("sw-6400qr-002", false))
	if s := f.silent(); len(s) != 496 { // only the server switches remain
		t.Fatalf("losing both cores silences %d devices", len(s))
	}
}

func TestReboot(t *testing.T) {
	f := fictional()
	now := time.Now()
	f.now = func() time.Time { return now }
	must(t, f.reboot("sw-5200tx-010", time.Minute))
	d := f.byName["sw-5200tx-010"]
	if f.answers(d.ip) {
		t.Fatal("answers while restarting")
	}
	now = now.Add(time.Minute)
	if !f.answers(d.ip) {
		t.Fatal("silent after the restart")
	}
}

func TestPacketLoss(t *testing.T) {
	f := fictional()
	n := 0
	f.percent = func() int { n++; return n % 100 }
	must(t, f.lose("TV-001", 30))
	d := f.byName["tv-001"]
	lost := 0
	for range 100 {
		if !f.answers(d.ip) {
			lost++
		}
	}
	if lost != 30 || f.lose("TV-001", 101) == nil {
		t.Fatalf("%d lost, want 30", lost)
	}
}

func TestResetAndCSV(t *testing.T) {
	f := fictional()
	must(t, f.power("all", false))
	if s := f.silent(); len(s) != 500 {
		t.Fatal(len(s))
	}
	must(t, f.reset())
	if s := f.silent(); len(s) != 0 {
		t.Fatal(len(s))
	}
	var out strings.Builder
	must(t, f.writeCSV(&out))
	if lines := strings.Count(out.String(), "\n"); lines != 501 {
		t.Fatalf("%d lines", lines)
	}
}
