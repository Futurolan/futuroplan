package state

import (
	"slices"
	"time"
)

// Access is what the cabling tells about a silent device.
type Access int

// The possible situations of a silent device.
const (
	// Alone: it is linked to nothing that leads to the server, so the cabling
	// tells nothing.
	Alone Access = iota
	// Works: something it is linked to answers after it went silent.
	Works
	// Cut: every known path to the server goes through a silent device.
	Cut
	// Doubtful: something on its way may be failing too. The next checks tell.
	Doubtful
)

// Links is the cabling of the event.
type Links struct {
	near  map[int64][]int64
	roots map[int64]bool
	// rooted are the devices with a known path to a root, working or not.
	rooted map[int64]bool
}

// NewLinks builds the cabling. Each pair is a link between two devices. Loops
// and redundant links are fine. roots are where the server is connected.
func NewLinks(pairs [][2]int64, roots []int64) *Links {
	l := &Links{near: map[int64][]int64{}, roots: map[int64]bool{}, rooted: map[int64]bool{}}
	for _, p := range pairs {
		if !slices.Contains(l.near[p[0]], p[1]) {
			l.near[p[0]] = append(l.near[p[0]], p[1])
			l.near[p[1]] = append(l.near[p[1]], p[0])
		}
	}
	for _, r := range roots {
		l.roots[r], l.rooted[r] = true, true
	}
	for queue := slices.Clone(roots); len(queue) > 0; queue = queue[1:] {
		for _, n := range l.near[queue[0]] {
			if !l.rooted[n] {
				l.rooted[n] = true
				queue = append(queue, n)
			}
		}
	}
	return l
}

// Roots returns where the server is connected.
func (l *Links) Roots() []int64 {
	out := make([]int64, 0, len(l.roots))
	for r := range l.roots {
		out = append(out, r)
	}
	slices.Sort(out)
	return out
}

// Node is what is known of a device on the way to another one.
type Node struct {
	// Silent: it does not answer any more, for sure.
	Silent bool
	// Up: it answers, or did a few checks ago.
	Up bool
	// Unsure: it did answer, but nothing has confirmed it since a restart.
	Unsure bool
	// Mute: it has no address or is not monitored, so nothing will ever be known.
	Mute bool
	// Answered is its last answer, zero when it missed the last check.
	Answered time.Time
	// Since is when it started to answer.
	Since time.Time
}

// Access tells whether the network reaches a device that is silent since a
// date. A device that neither answers nor is silent (never seen, or without
// address) proves nothing: the search goes on behind it.
func (l *Links) Access(id int64, since time.Time, node func(int64) Node) Access {
	if !l.rooted[id] || l.roots[id] {
		return Alone
	}
	doubt := false
	seen := map[int64]bool{id: true}
	for queue := []int64{id}; len(queue) > 0; queue = queue[1:] {
		for _, n := range l.near[queue[0]] {
			if seen[n] {
				continue
			}
			seen[n] = true
			switch v := node(n); {
			case v.Silent:
			case v.Answered.After(since):
				return Works
			case v.Up, v.Unsure:
				doubt = true
			case l.roots[n]:
				return Works
			default:
				queue = append(queue, n)
			}
		}
	}
	if doubt {
		return Doubtful
	}
	return Cut
}

// Expected tells whether a device that never answered should by now: what it is
// linked to has been up for long enough. When nothing is known about that,
// nobody can tell what it waits for, so it should.
func (l *Links) Expected(id int64, now time.Time, patience time.Duration, node func(int64) Node) bool {
	known := false
	seen := map[int64]bool{id: true}
	for queue := []int64{id}; len(queue) > 0; queue = queue[1:] {
		for _, n := range l.near[queue[0]] {
			if seen[n] {
				continue
			}
			seen[n] = true
			v := node(n)
			if v.Up && now.Sub(v.Since) >= patience {
				return true
			}
			if v.Mute {
				queue = append(queue, n)
			} else {
				known = true
			}
		}
	}
	return !known
}

const (
	// settle is how long a doubt lasts at most, before an outage is told
	// anyway. With the default rules, the next checks end it sooner.
	settle = 15 * time.Second
	// DefaultPatience is the time left to a device to start once what it is
	// linked to is up.
	DefaultPatience = 5 * time.Minute
)

// Verdict tells whether a silent device is itself down, or only unreachable.
// The zero value is for a device that answers.
type Verdict struct {
	State State // Down or Unreachable, empty when not decided yet
	Since time.Time
	// proven: it went silent while its access worked. It stays down, even if
	// its access is cut later: someone still has to look at it.
	proven bool
	asked  time.Time // first time the question was asked
	back   time.Time // when the access of an unreachable device came back
}

// Restored is the verdict stored before a restart.
func Restored(s State, since time.Time) Verdict {
	if s != Down && s != Unreachable {
		return Verdict{}
	}
	return Verdict{State: s, Since: since, proven: s == Down}
}

// Decide updates the verdict on a device that is silent since a date.
func (v *Verdict) Decide(a Access, since, now time.Time, patience time.Duration) {
	if v.asked.IsZero() {
		v.asked = now
	}
	switch v.State {
	case Unreachable:
		switch {
		case a == Alone:
			v.State, v.Since, v.proven = Down, now, true
		case a == Cut:
			v.back = time.Time{}
		case a == Doubtful:
		case v.back.IsZero():
			// A switch is back: what it feeds needs time to start.
			v.back = now
		case now.Sub(v.back) >= patience:
			v.State, v.Since, v.proven = Down, now, true
		}
	case Down:
		if !v.proven && a == Cut {
			v.State, v.Since = Unreachable, now
		} else if a == Works {
			v.proven = true
		}
	default:
		switch {
		case a == Cut:
			v.State, v.Since = Unreachable, since
		case a != Doubtful:
			v.State, v.Since, v.proven = Down, since, true
		case now.Sub(v.asked) >= settle:
			v.State, v.Since = Down, since
		}
	}
}

// Rejudge forgets the proof: the cabling changed.
func (v *Verdict) Rejudge() { v.proven = false }

// Alert is one thing to look at: a device that is down, with what it cuts.
type Alert struct {
	// DeviceID is 0 when the server itself is cut from the network.
	DeviceID int64     `json:"deviceId"`
	Since    time.Time `json:"since"`
	// Behind are the devices unreachable because of it.
	Behind []int64 `json:"behind"`
}

// Fault is a silent device, as Alerts needs it.
type Fault struct {
	State State // Down, Unreachable, or Maintenance
	Since time.Time
	// Silent is when it stopped answering.
	Silent time.Time
}

// Alerts groups the outages: one for each device down, the latest first, with
// the devices it cuts. When several are to blame, the last one counts: until
// then, another path worked. through tells which other devices prove nothing,
// answered is the last answer of any device.
func (l *Links) Alerts(faults map[int64]Fault, through func(int64) bool, answered time.Time) []Alert {
	if a, blind := l.blind(faults, answered); blind {
		return []Alert{a}
	}
	alerts := map[int64]*Alert{}
	ids := make([]int64, 0, len(faults))
	for id, f := range faults {
		ids = append(ids, id)
		if f.State == Down {
			alerts[id] = &Alert{DeviceID: id, Since: f.Since, Behind: []int64{}}
		}
	}
	slices.Sort(ids)
	seen := map[int64]bool{}
	for _, id := range ids {
		if faults[id].State != Unreachable || seen[id] {
			continue
		}
		// Everything unreachable together has the same causes, around it.
		seen[id] = true
		var group []int64
		var cause *Alert
		var latest time.Time
		for queue := []int64{id}; len(queue) > 0; queue = queue[1:] {
			if faults[queue[0]].State == Unreachable {
				group = append(group, queue[0])
			}
			for _, n := range l.near[queue[0]] {
				f, silent := faults[n]
				if seen[n] {
					continue
				}
				if f.State == Unreachable || !silent && through(n) {
					seen[n] = true
					queue = append(queue, n)
				} else if a := alerts[n]; a != nil && (cause == nil || f.Silent.After(latest) || f.Silent.Equal(latest) && n < cause.DeviceID) {
					cause, latest = a, f.Silent
				}
			}
		}
		if cause != nil {
			cause.Behind = append(cause.Behind, group...)
		}
	}
	out := make([]Alert, 0, len(alerts))
	for _, a := range alerts {
		slices.Sort(a.Behind)
		out = append(out, *a)
	}
	slices.SortFunc(out, func(a, b Alert) int {
		if c := b.Since.Compare(a.Since); c != 0 {
			return c
		}
		return int(a.DeviceID - b.DeviceID)
	})
	return out
}

// blind tells whether the server is cut from the network: none of its roots
// answers, nor anything else since then.
func (l *Links) blind(faults map[int64]Fault, answered time.Time) (Alert, bool) {
	a := Alert{Behind: []int64{}}
	for r := range l.roots {
		f, silent := faults[r]
		if !silent || f.State == Maintenance {
			return a, false
		}
		if f.Silent.After(a.Since) {
			a.Since = f.Silent
		}
	}
	if len(l.roots) == 0 || answered.After(a.Since) {
		return a, false
	}
	for id, f := range faults {
		if f.State == Maintenance {
			continue
		}
		a.Behind = append(a.Behind, id)
	}
	slices.Sort(a.Behind)
	return a, true
}
