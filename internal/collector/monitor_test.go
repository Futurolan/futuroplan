package collector

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"sync"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Futurolan/futuroplan/internal/state"
)

// world is a fake network and a fake database. The tests run on the fake clock
// of synctest: hours pass at once.
type world struct {
	mu      sync.Mutex
	fleet   state.Fleet
	failing error // of the database
	silent  map[netip.Addr]bool
	broken  map[netip.Addr]error
	history []state.Change
	pings   map[netip.Addr]int
}

func (w *world) Fleet(context.Context) (state.Fleet, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	f := w.fleet
	f.Targets = slices.Clone(f.Targets)
	return f, w.failing
}

func (w *world) Record(_ context.Context, list []state.Change) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.failing != nil {
		return w.failing
	}
	for _, c := range list {
		if c.State != "" {
			w.history = append(w.history, c)
		}
		for i := range w.fleet.Targets {
			if t := &w.fleet.Targets[i]; t.DeploymentID == c.DeploymentID && t.FirstSeen.IsZero() {
				t.FirstSeen = c.FirstSeen
			}
		}
	}
	return nil
}

func (w *world) Ping(ctx context.Context, to netip.Addr, timeout time.Duration) (time.Duration, error) {
	w.mu.Lock()
	w.pings[to]++
	silent, err := w.silent[to], w.broken[to]
	w.mu.Unlock()
	if err != nil {
		return 0, err
	}
	if silent {
		select {
		case <-ctx.Done():
			return 0, ctx.Err()
		case <-time.After(timeout):
			return 0, ErrSilent
		}
	}
	return time.Millisecond, nil
}

func (w *world) set(fn func()) {
	w.mu.Lock()
	defer w.mu.Unlock()
	fn()
}

func (w *world) count(i int) int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.pings[address(i)]
}

func (w *world) states(device int64) (out []state.State) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, c := range w.history {
		if c.DeviceID == device {
			out = append(out, c.State)
		}
	}
	return out
}

func address(i int) netip.Addr { return netip.AddrFrom4([4]byte{10, 0, byte(i >> 8), byte(i)}) }

func newWorld(devices int) *world {
	w := &world{fleet: state.Fleet{EventID: 1}, silent: map[netip.Addr]bool{}, broken: map[netip.Addr]error{}, pings: map[netip.Addr]int{}}
	for i := 1; i <= devices; i++ {
		w.fleet.Targets = append(w.fleet.Targets, state.Target{
			DeviceID: int64(i), DeploymentID: int64(100 + i),
			Rules:   state.Rules{Interval: 10 * time.Second, Failures: 3, Successes: 2},
			Context: state.Context{Address: address(i)},
		})
	}
	return w
}

// run starts a monitor in a bubble where time is simulated.
func run(t *testing.T, w *world, fn func(m *Monitor)) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		m := New(w, w, func() {})
		done := make(chan struct{})
		go func() { defer close(done); m.Run(ctx) }()
		wait(1)
		fn(m)
		cancel()
		<-done
	})
}

func wait(seconds int) {
	time.Sleep(time.Duration(seconds)*time.Second + time.Millisecond)
	synctest.Wait()
}

func want(t *testing.T, m *Monitor, id int64, s state.State) {
	t.Helper()
	if got := m.Status().Devices[id].State; got != s {
		t.Fatalf("device %d is %q, want %q", id, got, s)
	}
}

func TestOutageAndReturn(t *testing.T) {
	w := newWorld(1000)
	run(t, w, func(m *Monitor) {
		wait(10)
		for id, d := range m.Status().Devices {
			if d.State != state.Up || !d.Seen {
				t.Fatalf("device %d: %+v", id, d)
			}
		}
		if d := m.Details(7); d.Latency == nil || *d.Latency != 1 || d.CheckedAt == nil {
			t.Errorf("details: %+v", d)
		}
		revision := m.Revision()
		wait(100)
		if m.Revision() != revision {
			t.Error("the pages are disturbed although nothing changes")
		}
		cut := time.Now()
		w.set(func() { w.silent[address(7)] = true })
		wait(35)
		want(t, m, 7, state.Down)
		want(t, m, 8, state.Up)
		if since := m.Status().Devices[7].Since; since.Before(cut) || since.Sub(cut) > 13*time.Second {
			t.Errorf("down since %v, cut at %v", since, cut)
		}
		w.set(func() { w.silent[address(7)] = false })
		wait(21)
		want(t, m, 7, state.Up)
	})
	if got := w.states(7); !slices.Equal(got, []state.State{state.Up, state.Down, state.Up}) {
		t.Errorf("history: %v", got)
	}
}

func TestSilentDevicesDoNotDelayTheOthers(t *testing.T) {
	w := newWorld(1000)
	for i := 1; i <= 999; i++ {
		w.silent[address(i)] = true
	}
	run(t, w, func(m *Monitor) {
		wait(600)
		want(t, m, 1000, state.Up)
		if n := w.count(1000); n < 59 || n > 62 {
			t.Errorf("%d checks in 10 minutes", n)
		}
		if n := w.count(1); n < 59 || n > 62 {
			t.Errorf("%d checks of a silent one in 10 minutes", n)
		}
	})
}

func TestMonitoringGoesOnWithoutTheDatabase(t *testing.T) {
	w := newWorld(2)
	run(t, w, func(m *Monitor) {
		wait(10)
		w.set(func() { w.failing = errors.New("disk full"); w.silent[address(1)] = true })
		m.Refresh()
		wait(40)
		want(t, m, 1, state.Down)
		if s := m.Status(); s.Storing || !s.Ready {
			t.Errorf("the failure is not shown: %+v", s)
		}
		w.set(func() { w.failing = nil })
		wait(10)
		if !m.Status().Storing {
			t.Error("the failure is still shown")
		}
	})
	if got := w.states(1); !slices.Equal(got, []state.State{state.Up, state.Down}) {
		t.Errorf("history: %v", got)
	}
}

func TestCheckThatCannotBeSent(t *testing.T) {
	w := newWorld(1)
	run(t, w, func(m *Monitor) {
		wait(10)
		w.set(func() { w.broken[address(1)] = syscall.ENETUNREACH })
		wait(40)
		d := m.Status().Devices[1]
		if d.State != state.Unknown || d.Reason == "" {
			t.Errorf("%+v", d)
		}
		w.set(func() { delete(w.broken, address(1)) })
		wait(10)
		if d := m.Status().Devices[1]; d.State != state.Up || d.Reason != "" {
			t.Errorf("%+v", d)
		}
	})
	if got := w.states(1); !slices.Equal(got, []state.State{state.Up}) {
		t.Errorf("history: %v", got)
	}
}

func TestRestart(t *testing.T) {
	w := newWorld(3)
	old := time.Date(1999, 12, 31, 0, 0, 0, 0, time.UTC) // synctest starts in 2000
	for i := range w.fleet.Targets {
		w.fleet.Targets[i].FirstSeen, w.fleet.Targets[i].Since, w.fleet.Targets[i].Recorded = old, old, state.Up
	}
	w.fleet.Targets[1].WasDown, w.fleet.Targets[1].Recorded = true, state.Down
	w.silent[address(2)], w.silent[address(3)] = true, true
	w.silent[address(1)] = true
	run(t, w, func(m *Monitor) {
		want(t, m, 1, state.Unknown)
		w.set(func() { w.silent[address(1)] = false })
		wait(14)
		want(t, m, 1, state.Up)
		want(t, m, 2, state.Down)
		want(t, m, 3, state.Unknown)
		if s := m.Status().Devices[2]; !s.Since.Equal(old) {
			t.Errorf("the outage started again: %v", s.Since)
		}
		wait(20)
		want(t, m, 3, state.Down)
	})
	if len(w.states(1)) != 0 || len(w.states(2)) != 0 || len(w.states(3)) != 1 {
		t.Errorf("history: %+v", w.history)
	}
}

func TestFleetChanges(t *testing.T) {
	w := newWorld(4)
	run(t, w, func(m *Monitor) {
		wait(15)
		change := func(fn func()) { w.set(fn); m.Refresh(); wait(1) }
		// Maintenance, then back on the real state.
		change(func() { w.fleet.Targets[0].Context.Maintenance = time.Now(); w.silent[address(1)] = true })
		want(t, m, 1, state.Maintenance)
		wait(40)
		change(func() { w.fleet.Targets[0].Context.Maintenance = time.Time{} })
		want(t, m, 1, state.Down)
		// Another address: asked at once.
		change(func() { w.fleet.Targets[0].Context.Address = address(200) })
		wait(12)
		want(t, m, 1, state.Up)
		n := w.count(1)
		wait(30)
		if w.count(1) != n {
			t.Error("the old address is still checked")
		}
		// Replaced: its first answer is erased.
		change(func() { w.fleet.Targets[1].FirstSeen = time.Time{}; w.silent[address(2)] = true })
		want(t, m, 2, state.Pending)
		// Without address, then gone.
		change(func() { w.fleet.Targets[2].Context.Address = netip.Addr{} })
		if d := m.Status().Devices[3]; d.State != state.Unknown || d.Reason == "" {
			t.Errorf("%+v", d)
		}
		change(func() { w.fleet.Targets = w.fleet.Targets[:3] })
		if _, there := m.Status().Devices[4]; there {
			t.Error("a device that left is still shown")
		}
		n = w.count(4)
		wait(30)
		if w.count(4) != n {
			t.Error("a device that left is still checked")
		}
		// Another event: nothing is written about the devices of the first one.
		change(func() { w.fleet = state.Fleet{EventID: 2} })
		if s := m.Status(); s.EventID != 2 || len(s.Devices) != 0 {
			t.Errorf("%+v", s)
		}
	})
	const u, d, p = state.Up, state.Down, state.Pending
	for id, want := range map[int64][]state.State{1: {u, state.Maintenance, d, u}, 2: {u, p}, 3: {u}, 4: {u, state.Gone}} {
		if got := w.states(id); !slices.Equal(got, want) {
			t.Errorf("history of %d: %v, want %v", id, got, want)
		}
	}
}

// A page opened during the setup must not see a device go back and forth when
// placements are stored while the first answers come.
func TestFirstAnswerDuringRefresh(t *testing.T) {
	w := newWorld(300)
	run(t, w, func(m *Monitor) {
		for range 300 {
			m.Refresh()
			time.Sleep(20 * time.Millisecond)
		}
	})
	for i := int64(1); i <= 300; i++ {
		if got := w.states(i); !slices.Equal(got, []state.State{state.Up}) {
			t.Fatalf("history of %d: %v", i, got)
		}
	}
}

// Device 1 is next to the server, device 3 behind a spare: 2 is linked to both,
// but not placed, thus not checked.
func TestLinkedThroughASpare(t *testing.T) {
	w := newWorld(3)
	w.fleet.Targets = []state.Target{w.fleet.Targets[0], w.fleet.Targets[2]}
	w.fleet.Targets[1].Context.Placed = time.Unix(1_700_000_000, 0)
	w.fleet.Pairs, w.fleet.Roots, w.fleet.Patience = [][2]int64{{1, 2}, {2, 3}}, []int64{1}, time.Minute
	w.silent[address(3)] = true
	run(t, w, func(m *Monitor) {
		wait(120)
		want(t, m, 3, state.Pending)
		if s := m.Status(); s.Devices[3].Overdue || len(s.Devices) != 2 || len(s.Alerts) != 0 || w.count(2) != 0 {
			t.Errorf("%+v", s)
		}
		w.set(func() { delete(w.silent, address(3)) })
		wait(15)
		want(t, m, 3, state.Up)

		// The spare never hides an outage.
		w.set(func() { w.silent[address(3)] = true })
		wait(60)
		want(t, m, 3, state.Down)
		w.set(func() { delete(w.silent, address(3)) })
		wait(30)

		// Nor the one that causes the others.
		w.set(func() { w.silent[address(1)], w.silent[address(3)] = true, true })
		wait(60)
		want(t, m, 3, state.Unreachable)
		if a := m.Status().Alerts; len(a) != 1 || len(a[0].Behind) == 0 {
			t.Errorf("%+v", a)
		}
	})
}
