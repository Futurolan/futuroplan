package state

import (
	"net/netip"
	"testing"
	"time"
)

var (
	start = time.Date(2028, 3, 24, 8, 0, 0, 0, time.UTC)
	rules = Rules{Interval: 10 * time.Second, Failures: 3, Successes: 2}
	known = Context{Address: netip.MustParseAddr("10.0.0.1")}
)

func at(seconds int) time.Time { return start.Add(time.Duration(seconds) * time.Second) }

// play sends one check every 10 seconds: + is an answer, - a silence, a dot a
// check that could not be made. It returns the state after each of them.
func play(t *Tracker, c Context, from int, checks string) (states []State, last time.Time) {
	for i, r := range checks {
		now := at(from + 10*i)
		if r != '.' {
			t.Check(now, r == '+', rules)
		}
		s, since := t.State(c, rules, now)
		states, last = append(states, s), since
	}
	return states, last
}

func TestStates(t *testing.T) {
	live := known
	live.Live = at(-100)
	placedLive := live
	placedLive.Placed = at(-50)
	placedSetup := known
	placedSetup.Placed = at(-50)
	placedBeforeLive := placedLive
	placedBeforeLive.Placed = at(-500)
	maintenance := placedLive
	maintenance.Maintenance = at(-30)
	noAddress := placedLive
	noAddress.Address = netip.Addr{}

	never := Target{}
	wasUp := Target{FirstSeen: at(-9000), Since: at(-8000), Recorded: Up}
	wasDown := Target{FirstSeen: at(-9000), Since: at(-8000), WasDown: true, Recorded: Down}

	const u, d, p, q, m = Up, Down, Pending, Unknown, Maintenance
	for _, c := range []struct {
		name    string
		target  Target
		context Context
		checks  string
		want    []State
		since   time.Time
	}{
		{"never seen", never, known, "----", []State{p, p, p, p}, time.Time{}},
		{"first answer is enough", never, known, "--+", []State{p, p, u}, at(20)},
		{"lost packets are not an outage", never, known, "+--+--+", []State{u, u, u, u, u, u, u}, at(0)},
		{"down after three silences, dated from the first", never, known, "+---", []State{u, u, u, d}, at(10)},
		{"up after two answers, dated from the first", never, known, "+---+-++", []State{u, u, u, d, d, d, d, u}, at(60)},
		{"seen then lost during the setup is down too", never, placedSetup, "+---", []State{u, u, u, d}, at(10)},

		{"setup: placed and never seen waits", never, placedSetup, "-----", []State{p, p, p, p, p}, time.Time{}},
		{"live: placed and never seen is down", never, placedLive, "----", []State{p, p, d, d}, at(-50)},
		{"live: placed before going live", never, placedBeforeLive, "---", []State{p, p, d}, at(-100)},
		{"live: never seen, then up at once", never, placedLive, "---+", []State{p, p, d, u}, at(30)},
		{"live: not placed waits", never, live, "----", []State{p, p, p, p}, time.Time{}},

		{"restart: still up, same date", wasUp, known, "+", []State{u}, at(-8000)},
		{"restart: uncertain until the silence is confirmed", wasUp, known, "---", []State{q, q, d}, at(0)},
		{"restart: one lost packet", wasUp, known, "-+", []State{q, u}, at(-8000)},
		{"restart: still down, same date", wasDown, known, "-", []State{d}, at(-8000)},
		{"restart: back meanwhile", wasDown, known, "++", []State{q, u}, at(0)},

		{"maintenance hides everything", never, maintenance, "+---", []State{m, m, m, m}, at(-30)},
		{"without address", wasUp, noAddress, "..", []State{q, q}, time.Time{}},

		{"checks interrupted", never, known, "+...", []State{u, u, u, q}, at(0)},
		{"checks interrupted, never seen", never, known, "-...", []State{p, p, p, q}, at(0)},
		{"after an interruption, silences count from zero", never, known, "+--.....---", []State{u, u, u, u, u, q, q, q, q, q, d}, at(80)},
		{"after an interruption, still up", never, known, "+.....+", []State{u, u, u, q, q, q, u}, at(0)},
		{"no check at all since the start", wasUp, known, "....", []State{q, q, q, q}, at(0)},
	} {
		t.Run(c.name, func(t *testing.T) {
			tr := NewTracker(c.target, at(0))
			got, since := play(&tr, c.context, 0, c.checks)
			for i := range c.want {
				if got[i] != c.want[i] {
					t.Fatalf("%s: got %v, want %v", c.checks, got, c.want)
				}
			}
			if !since.Equal(c.since) {
				t.Errorf("since %v, want %v", since, c.since)
			}
		})
	}
}

func TestMaintenanceEndsOnTheRealState(t *testing.T) {
	tr := NewTracker(Target{}, at(0))
	c := known
	c.Maintenance = at(5)
	play(&tr, c, 0, "+---")
	if s, since := tr.State(known, rules, at(30)); s != Down || !since.Equal(at(10)) {
		t.Errorf("%v since %v", s, since)
	}
}

func TestNewAddressMustBeConfirmed(t *testing.T) {
	tr := NewTracker(Target{}, at(0))
	play(&tr, known, 0, "+")
	tr.Doubt(at(5))
	got, _ := play(&tr, known, 10, "---+")
	for i, want := range []State{Unknown, Unknown, Down, Down} {
		if got[i] != want {
			t.Fatalf("got %v", got)
		}
	}
	if !tr.FirstSeen().Equal(at(0)) {
		t.Error("the first answer was forgotten")
	}
}

// With the default rules, an outage must be known less than 40 seconds after
// it, whatever the moment it happens between two checks.
func TestDelay(t *testing.T) {
	const timeout = 2 * time.Second
	worst := rules.Interval*time.Duration(rules.Failures) + timeout
	if worst > 35*time.Second {
		t.Errorf("%v", worst)
	}
}

func TestRecord(t *testing.T) {
	for _, c := range []struct {
		last, now State
		want      bool
	}{
		{"", Pending, false}, {"", Up, true}, {"", Down, true}, {"", Maintenance, true}, {"", Unknown, false},
		{Up, Up, false}, {Up, Down, true}, {Up, Unknown, false}, {Up, Maintenance, true}, {Up, Pending, true},
		{Down, Up, true}, {Down, Down, false}, {Down, Pending, true}, {Down, Gone, true},
		{Gone, Pending, false}, {Gone, Up, true}, {Pending, Up, true}, {Pending, Gone, false},
		{Maintenance, Up, true}, {Maintenance, Unknown, false}, {Maintenance, Pending, true},
		{Up, Unreachable, true}, {"", Unreachable, true}, {Unreachable, Up, true}, {Unreachable, Down, true}, {Unreachable, Unreachable, false},
	} {
		if got := Record(c.last, c.now); got != c.want {
			t.Errorf("%q then %q: %v", c.last, c.now, got)
		}
	}
}

func TestNode(t *testing.T) {
	tr := NewTracker(Target{}, at(0))
	c := known
	c.Maintenance = at(1) // it still tells something to those behind it
	want := func(second int, n Node) {
		t.Helper()
		if got := tr.Node(c, rules, at(second)); got != n {
			t.Errorf("at %d: %+v, want %+v", second, got, n)
		}
	}
	want(0, Node{})
	play(&tr, c, 0, "+")
	want(0, Node{Up: true, Answered: at(0), Since: at(0)})
	play(&tr, c, 10, "-")
	want(10, Node{Up: true, Since: at(0)})
	play(&tr, c, 20, "--")
	want(30, Node{Silent: true, Since: at(10)})
	tr = NewTracker(Target{FirstSeen: at(-50), Since: at(-50)}, at(0))
	want(0, Node{Unsure: true, Since: at(0)})
	if n := tr.Node(Context{}, rules, at(0)); n != (Node{Mute: true}) {
		t.Errorf("%+v", n)
	}
}
