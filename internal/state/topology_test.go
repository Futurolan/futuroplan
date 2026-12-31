package state

import (
	"fmt"
	"slices"
	"testing"
	"time"
)

// A small network, by number:
//
//	1, 2      servers, where the monitoring is connected
//	10, 11    core, linked to each other and to both servers
//	20, 21    distribution, each linked to both cores
//	30, 31    access behind 20; 32 behind 20 and 21
//	40, 41    access points behind 30; 42 behind 32
//	50 - 51   linked together only
//	60        without any link
func network() *Links {
	return NewLinks([][2]int64{
		{1, 10}, {1, 11}, {2, 10}, {2, 11}, {10, 11},
		{10, 20}, {11, 20}, {10, 21}, {11, 21},
		{20, 30}, {20, 31}, {20, 32}, {21, 32}, {20, 32},
		{30, 40}, {30, 41}, {32, 42}, {50, 51},
	}, []int64{1, 2})
}

var everyone = []int64{1, 2, 10, 11, 20, 21, 30, 31, 32, 40, 41, 42, 50, 51, 60}

// nodes gives a node for each device: up and answering unless told otherwise.
func nodes(special map[int64]Node) func(int64) Node {
	return func(id int64) Node {
		if n, ok := special[id]; ok {
			return n
		}
		return Node{Up: true, Answered: at(100), Since: at(-9000)}
	}
}

func silent(ids ...int64) map[int64]Node {
	out := map[int64]Node{}
	for _, id := range ids {
		out[id] = Node{Silent: true}
	}
	return out
}

func with(m map[int64]Node, n Node, ids ...int64) map[int64]Node {
	for _, id := range ids {
		m[id] = n
	}
	return m
}

func TestAccess(t *testing.T) {
	missed := Node{Up: true, Since: at(-9000)}
	before := Node{Up: true, Since: at(-9000), Answered: at(40)}
	never, unsure := Node{}, Node{Unsure: true}
	for _, c := range []struct {
		name  string
		nodes map[int64]Node
		id    int64
		want  Access
	}{
		{"alone in its trouble", silent(40), 40, Works},
		{"its switch is down", silent(40, 30), 40, Cut},
		{"everything above is down", silent(1, 2, 10, 11, 20, 30, 40), 40, Cut},
		{"redundant links: one left", silent(20, 32), 32, Works},
		{"redundant links: none left", silent(20, 21, 32, 42), 32, Cut},
		{"a loop with nothing alive", silent(everyone...), 20, Cut},
		{"the switch itself, its access points cut", silent(30, 40, 41), 30, Works},
		{"the distribution, everything behind cut", silent(20, 30, 31, 40, 41), 20, Works},
		{"a root", silent(1), 1, Alone},
		{"without link", silent(60), 60, Alone},
		{"links that lead nowhere", silent(50), 50, Alone},
		{"the switch missed its last check", with(silent(40), missed, 30), 40, Doubtful},
		{"the switch answered, but before", with(silent(40), before, 30), 40, Doubtful},
		{"the switch is not confirmed since a restart", with(silent(40), unsure, 30), 40, Doubtful},
		{"never seen switch, working above", with(silent(40), never, 30), 40, Works},
		{"never seen switch, nothing above", with(silent(40, 20), never, 30), 40, Works}, // 41 answers through it
		{"never seen switch, all silent around", with(silent(40, 41, 20), never, 30), 40, Cut},
		{"nothing known up to the root", with(silent(40, 41, 30, 31, 32), never, 20, 10, 11, 1, 2, 21), 31, Works},
	} {
		if got := network().Access(c.id, at(50), nodes(c.nodes)); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

func TestExpected(t *testing.T) {
	l := network()
	recent := Node{Up: true, Since: at(-100)}
	old := Node{Up: true, Since: at(-300)}
	for _, c := range []struct {
		name  string
		nodes map[int64]Node
		id    int64
		want  bool
	}{
		{"its switch is up for long", map[int64]Node{30: old}, 40, true},
		{"its switch has just started", map[int64]Node{30: recent}, 40, false},
		{"its switch is not there", map[int64]Node{30: {}}, 40, false},
		{"its switch is down", silent(30), 40, false},
		{"one of its two switches", map[int64]Node{20: {}, 21: old, 42: {}}, 32, true},
		{"without link", nil, 60, true},
		{"behind a switch without address", map[int64]Node{30: {Mute: true}, 41: {}, 20: old}, 40, true},
		{"behind a switch without address, itself waiting", map[int64]Node{30: {Mute: true}, 41: {}, 20: {}}, 40, false},
		{"only linked to one without address", map[int64]Node{51: {Mute: true}}, 50, true},
	} {
		if got := l.Expected(c.id, at(0), DefaultPatience, nodes(c.nodes)); got != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
	}
}

func TestVerdict(t *testing.T) {
	const a, w, c, d = Alone, Works, Cut, Doubtful
	proven := func(since time.Time) Verdict { return Restored(Down, since) }
	for _, k := range []struct {
		name  string
		start Verdict
		asked []Access // one every 10 s, from 30
		want  []State
		since time.Time // of the last one
	}{
		{"its own outage", Verdict{}, []Access{w, w}, []State{Down, Down}, at(5)},
		{"no cabling", Verdict{}, []Access{a}, []State{Down}, at(5)},
		{"cut", Verdict{}, []Access{c, c}, []State{Unreachable, Unreachable}, at(5)},
		{"cut, known a little later", Verdict{}, []Access{d, c}, []State{"", Unreachable}, at(5)},
		{"alive after all", Verdict{}, []Access{d, w}, []State{"", Down}, at(5)},
		{"a doubt does not last", Verdict{}, []Access{d, d, d}, []State{"", "", Down}, at(5)},
		{"a doubt that lasted, then the truth", Verdict{}, []Access{d, d, d, c}, []State{"", "", Down, Unreachable}, at(60)},
		{"its own outage, then its switch fails", Verdict{}, []Access{w, c, c}, []State{Down, Down, Down}, at(5)},
		{"the same after a restart", proven(at(-500)), []Access{c}, []State{Down}, at(-500)},
		{"cut before a restart", Restored(Unreachable, at(-500)), []Access{d, c}, []State{Unreachable, Unreachable}, at(-500)},
		{"the link is removed", Verdict{}, []Access{c, a}, []State{Unreachable, Down}, at(40)},
	} {
		v := k.start
		for i, x := range k.asked {
			v.Decide(x, at(5), at(30+10*i), DefaultPatience)
			if v.State != k.want[i] {
				t.Errorf("%s, step %d: %q, want %q", k.name, i, v.State, k.want[i])
			}
		}
		if !v.Since.Equal(k.since) {
			t.Errorf("%s: since %v, want %v", k.name, v.Since, k.since)
		}
	}
	if Restored(Up, at(0)) != (Verdict{}) {
		t.Error("a verdict on a device that answers")
	}
}

// When a switch is back, what it feeds has time to start before being called
// down.
func TestReturnOfTheAccess(t *testing.T) {
	v := Verdict{}
	step := func(second int, a Access, want State) {
		t.Helper()
		v.Decide(a, at(0), at(second), 5*time.Minute)
		if v.State != want {
			t.Fatalf("at %d: %q, want %q", second, v.State, want)
		}
	}
	step(30, Cut, Unreachable)
	step(100, Works, Unreachable)
	step(200, Doubtful, Unreachable) // a lost packet does not start again from zero
	step(390, Works, Unreachable)
	step(395, Cut, Unreachable) // gone again
	step(500, Works, Unreachable)
	step(799, Works, Unreachable)
	step(800, Works, Down)
	if !v.Since.Equal(at(800)) {
		t.Errorf("since %v", v.Since)
	}
	step(900, Cut, Down)
	v.Rejudge() // the cabling changed
	step(901, Cut, Unreachable)
}

func TestAlerts(t *testing.T) {
	down := func(s int) Fault { return Fault{Down, at(s), at(s)} }
	cut := Fault{Unreachable, at(12), at(12)}
	aside := Fault{Maintenance, at(0), at(10)}
	nobody := func(int64) bool { return false }
	for _, c := range []struct {
		name     string
		faults   map[int64]Fault
		through  func(int64) bool
		answered int
		want     string
	}{
		{"nothing", nil, nobody, 100, "[]"},
		{"isolated", map[int64]Fault{40: down(10)}, nobody, 100, "[40:[]]"},
		{"a distribution switch: a single alert", map[int64]Fault{20: down(10), 30: cut, 31: cut, 40: cut, 41: cut}, nobody, 100, "[20:[30 31 40 41]]"},
		{"two outages, the latest first", map[int64]Fault{20: down(10), 30: cut, 40: cut, 42: down(50)}, nobody, 100, "[42:[] 20:[30 40]]"},
		{"both distributions: the last one cut 32", map[int64]Fault{20: down(10), 21: down(40), 30: cut, 32: cut, 42: cut}, nobody, 100, "[21:[32 42] 20:[30]]"},
		{"both at once: counted once", map[int64]Fault{20: down(10), 21: down(10), 32: cut, 42: cut}, nobody, 100, "[20:[32 42] 21:[]]"},
		{"through a device without address", map[int64]Fault{20: down(10), 40: cut, 41: cut}, func(id int64) bool { return id == 30 }, 100, "[20:[40 41]]"},
		{"behind a maintenance: no alert", map[int64]Fault{20: aside, 30: cut, 40: cut}, nobody, 100, "[]"},
		{"the switch is back, not the others yet", map[int64]Fault{30: cut, 40: cut}, nobody, 100, "[]"},
		{"no root left: blind", map[int64]Fault{1: down(10), 2: down(15), 10: cut, 20: aside, 42: cut}, nobody, 14, "[0:[1 2 10 42]]"},
		{"no root answers, but others do", map[int64]Fault{1: down(10), 2: down(15)}, nobody, 16, "[2:[] 1:[]]"},
		{"one root left", map[int64]Fault{1: down(10), 40: cut}, nobody, 5, "[1:[]]"},
	} {
		got := []string{}
		for _, a := range network().Alerts(c.faults, c.through, at(c.answered)) {
			got = append(got, fmt.Sprintf("%d:%v", a.DeviceID, a.Behind))
		}
		if fmt.Sprint(got) != c.want {
			t.Errorf("%s: %v, want %s", c.name, got, c.want)
		}
	}
	if a := NewLinks(nil, nil).Alerts(map[int64]Fault{1: down(1)}, nobody, at(0)); len(a) != 1 || a[0].DeviceID != 1 {
		t.Errorf("without any link: %v", a)
	}
}

// Whatever fails at once, on every pair and triple of devices: a cut device has
// no path left, and a device with a path left is never called cut.
func TestAccessAgainstAllPaths(t *testing.T) {
	l := network()
	check := func(failed ...int64) {
		// What answers: a path to a root through devices that work.
		alive := map[int64]bool{}
		var visit func(int64)
		visit = func(id int64) {
			if alive[id] || slices.Contains(failed, id) {
				return
			}
			alive[id] = true
			for _, n := range l.near[id] {
				visit(n)
			}
		}
		visit(1)
		visit(2)
		state := map[int64]Node{}
		for _, id := range everyone {
			if !alive[id] {
				state[id] = Node{Silent: true}
			}
		}
		for id := range state {
			got := l.Access(id, at(50), nodes(state))
			if id >= 50 || id <= 2 {
				if got != Alone {
					t.Errorf("%v failed, %d: %v", failed, id, got)
				}
				continue
			}
			path := slices.ContainsFunc(l.near[id], func(n int64) bool { return alive[n] })
			if want := map[bool]Access{true: Works, false: Cut}[path]; got != want {
				t.Errorf("%v failed, %d: %v, want %v", failed, id, got, want)
			}
			if !slices.Contains(failed, id) && got != Cut {
				t.Errorf("%v failed: %d is accused", failed, id)
			}
		}
	}
	for i, a := range everyone {
		check(a)
		for j, b := range everyone[:i] {
			check(a, b)
			for _, c := range everyone[:j] {
				check(a, b, c)
			}
		}
	}
}
