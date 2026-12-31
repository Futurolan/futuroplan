package collector

import (
	"slices"
	"testing"
	"time"

	"github.com/Futurolan/futuroplan/internal/state"
)

// tree has a server switch (1), two distributions (2 and 3), 40 access switches
// (10 to 49) behind the first one, and an access point (110 to 149) behind each.
func tree() *world {
	w := newWorld(149)
	w.fleet.Targets = slices.DeleteFunc(w.fleet.Targets, func(t state.Target) bool {
		return t.DeviceID > 3 && t.DeviceID < 10 || t.DeviceID > 49 && t.DeviceID < 110
	})
	w.fleet.Roots = []int64{1}
	w.fleet.Pairs = [][2]int64{{1, 2}, {1, 3}}
	for i := int64(10); i < 50; i++ {
		w.fleet.Pairs = append(w.fleet.Pairs, [2]int64{2, i}, [2]int64{i, 100 + i})
	}
	return w
}

// cut makes devices silent, or answer again.
func (w *world) cut(silent bool, from, to int) {
	w.set(func() {
		for i := from; i <= to; i++ {
			w.silent[address(i)] = silent
		}
	})
}

// follow waits, and calls fn every tenth of a second.
func follow(seconds int, fn func(Status), m *Monitor) {
	for range seconds * 10 {
		time.Sleep(100 * time.Millisecond)
		fn(m.Status())
	}
}

// The end of phase 3, as written in the specification: losing a distribution
// switch is one alert, at any moment and whatever the order of the checks.
func TestDistributionLossIsOneAlert(t *testing.T) {
	for shift := range 10 {
		w := tree()
		run(t, w, func(m *Monitor) {
			wait(10 + shift)
			single := func(s Status) {
				t.Helper()
				if len(s.Alerts) > 1 || len(s.Alerts) == 1 && s.Alerts[0].DeviceID != 2 {
					t.Fatalf("shift %d: %+v", shift, s.Alerts)
				}
			}
			w.cut(true, 2, 2)
			w.cut(true, 10, 49)
			w.cut(true, 110, 149)
			follow(34, single, m)
			s := m.Status()
			if len(s.Alerts) != 1 || len(s.Alerts[0].Behind) != 80 {
				t.Fatalf("shift %d: %+v", shift, s.Alerts)
			}
			want(t, m, 2, state.Down)
			want(t, m, 10, state.Unreachable)
			want(t, m, 149, state.Unreachable)
			want(t, m, 3, state.Up)
			revision := m.Revision()
			wait(60)
			if m.Revision() != revision {
				t.Error("the pages are disturbed although nothing changes")
			}
			// The switches come back first, the access points two minutes later.
			w.cut(false, 2, 2)
			follow(30, single, m)
			w.cut(false, 10, 49)
			follow(120, single, m)
			if s := m.Status(); len(s.Alerts) != 0 {
				t.Fatalf("shift %d: %+v", shift, s.Alerts)
			}
			want(t, m, 110, state.Unreachable)
			// All but one.
			w.cut(false, 111, 149)
			wait(120)
			want(t, m, 110, state.Unreachable)
			want(t, m, 111, state.Up)
			wait(120)
			want(t, m, 110, state.Down)
		})
		const u, d, x = state.Up, state.Down, state.Unreachable
		for id, want := range map[int64][]state.State{2: {u, d, u}, 10: {u, x, u}, 149: {u, x, u}, 110: {u, x, d}} {
			if got := w.states(id); !slices.Equal(got, want) {
				t.Errorf("shift %d, history of %d: %v, want %v", shift, id, got, want)
			}
		}
	}
}

func TestBlind(t *testing.T) {
	w := tree()
	run(t, w, func(m *Monitor) {
		wait(12)
		w.cut(true, 1, 149)
		follow(45, func(s Status) {
			if len(s.Alerts) > 1 {
				t.Fatalf("%+v", s.Alerts)
			}
		}, m)
		if s := m.Status(); len(s.Alerts) != 1 || s.Alerts[0].DeviceID != 0 || len(s.Alerts[0].Behind) != 83 {
			t.Fatalf("%+v", s.Alerts)
		}
		w.cut(false, 1, 149)
		wait(25)
		if s := m.Status(); len(s.Alerts) != 0 {
			t.Fatalf("%+v", s.Alerts)
		}
	})
}

// The device next to the server is on no plan: it is not monitored, but the
// cabling still starts from it.
func TestUnplacedRoot(t *testing.T) {
	w := tree()
	w.fleet.Targets = slices.DeleteFunc(w.fleet.Targets, func(t state.Target) bool { return t.DeviceID == 1 })
	w.fleet.Patience = time.Minute
	w.fleet.Targets[1].Context.Placed = time.Unix(1_700_000_000, 0)
	w.cut(true, 3, 3) // never seen
	run(t, w, func(m *Monitor) {
		wait(90)
		if s := m.Status(); w.count(1) != 0 || len(s.Devices) != 82 || !s.Devices[3].Overdue {
			t.Fatalf("%d checks, %d devices, %+v", w.count(1), len(s.Devices), s.Devices[3])
		}
		w.cut(false, 3, 3)
		wait(20)
		w.cut(true, 2, 2)
		w.cut(true, 10, 149)
		wait(60)
		if s := m.Status(); len(s.Alerts) != 1 || s.Alerts[0].DeviceID != 2 || len(s.Alerts[0].Behind) != 80 {
			t.Fatalf("%+v", s.Alerts)
		}
		// Everything is lost: what is linked to it is told down, never hidden.
		w.cut(true, 3, 3)
		wait(60)
		if s := m.Status(); len(s.Alerts) != 2 || s.Devices[3].State != state.Down {
			t.Fatalf("%+v", s.Alerts)
		}
	})
}

func TestRestartDuringACut(t *testing.T) {
	w := tree()
	old := time.Date(1999, 12, 31, 0, 0, 0, 0, time.UTC)
	for i := range w.fleet.Targets {
		g := &w.fleet.Targets[i]
		g.FirstSeen, g.Since, g.Recorded = old, old, state.Up
		switch {
		case g.DeviceID == 2 || g.DeviceID == 149: // the second one was already broken
			g.WasDown, g.Recorded = true, state.Down
		case g.DeviceID >= 10:
			g.WasDown, g.WasCut, g.Recorded = true, true, state.Unreachable
		}
	}
	w.cut(true, 2, 2)
	w.cut(true, 10, 149)
	run(t, w, func(m *Monitor) {
		follow(400, func(s Status) {
			if len(s.Alerts) > 2 {
				t.Fatalf("%+v", s.Alerts)
			}
		}, m)
		s := m.Status()
		if len(s.Alerts) != 2 || s.Alerts[0].DeviceID+s.Alerts[1].DeviceID != 151 || !s.Alerts[0].Since.Equal(old) {
			t.Errorf("%+v", s.Alerts)
		}
	})
	if len(w.history) != 0 {
		t.Errorf("history: %+v", w.history)
	}
}

func TestOverdue(t *testing.T) {
	w := tree()
	w.cut(true, 2, 149)
	for i := range w.fleet.Targets {
		w.fleet.Targets[i].Context.Placed = time.Date(1999, 12, 31, 0, 0, 0, 0, time.UTC)
	}
	w.fleet.Patience = 2 * time.Minute
	overdue := func(m *Monitor) (out []int64) {
		for id, d := range m.Status().Devices {
			if d.Overdue {
				out = append(out, id)
			}
		}
		slices.Sort(out)
		return out
	}
	run(t, w, func(m *Monitor) {
		wait(60)
		if got := overdue(m); len(got) != 0 {
			t.Errorf("too early: %v", got)
		}
		wait(65) // the server switch has been up for two minutes
		if got := overdue(m); !slices.Equal(got, []int64{2, 3}) {
			t.Errorf("%v", got)
		}
		w.cut(false, 2, 11)
		wait(20)
		if got := overdue(m); !slices.Equal(got, []int64{3}) && len(got) != 0 {
			t.Errorf("%v", got)
		}
		wait(125)
		if got := overdue(m); len(got) != 40 || got[0] != 12 || got[38] != 110 || got[39] != 111 {
			t.Errorf("%v", got)
		}
	})
}

// Links entered during an outage explain it at once.
func TestLinksEnteredDuringAnOutage(t *testing.T) {
	w := tree()
	pairs := w.fleet.Pairs
	w.fleet.Pairs = nil
	run(t, w, func(m *Monitor) {
		wait(12)
		w.cut(true, 2, 2)
		w.cut(true, 10, 149)
		wait(35)
		if s := m.Status(); len(s.Alerts) != 81 {
			t.Fatalf("%d alerts", len(s.Alerts))
		}
		w.set(func() { w.fleet.Pairs = pairs })
		m.Refresh()
		wait(2)
		if s := m.Status(); len(s.Alerts) != 1 || len(s.Alerts[0].Behind) != 80 {
			t.Fatalf("%+v", s.Alerts)
		}
	})
}
