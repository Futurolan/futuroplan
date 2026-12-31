// Package state decides the state of a device from the answers to the checks
// and from the event. It is the heart of the application: no input or output
// here, so that every case can be tested.
package state

import (
	"net/netip"
	"time"
)

// State is what the interface shows about a device.
type State string

// The states, explained in docs/SPEC.md, section 4.
const (
	Up   State = "up"
	Down State = "down"
	// Unreachable: silent, and every known path to it is cut by another device.
	Unreachable State = "unreachable"
	Pending     State = "pending"
	Unknown     State = "unknown"
	Maintenance State = "maintenance"
	// Gone only exists in the history: the device left the event.
	Gone State = "gone"
)

// Rules tell how a device is checked.
type Rules struct {
	Interval  time.Duration
	Failures  int // in a row, before down
	Successes int // in a row, before up again
}

// Late is the age from which the last check no longer says anything: the
// checks are interrupted.
func (r Rules) Late() time.Duration { return 2*r.Interval + 5*time.Second }

// Context is what people decided about a device.
type Context struct {
	Address netip.Addr // not valid when unknown
	Placed  time.Time  // zero when not on a plan
	Live    time.Time  // when the event went live, zero during the setup
	// Maintenance is the start of the maintenance, zero without.
	Maintenance time.Time
}

// Target is a device to check.
type Target struct {
	DeviceID, DeploymentID int64
	Rules                  Rules
	Context                Context
	// What was stored before a restart. FirstSeen is zero for a device that
	// never answered.
	FirstSeen time.Time
	WasDown   bool
	// WasCut tells that it was only unreachable, when WasDown.
	WasCut   bool
	Since    time.Time // of the last up, down or unreachable
	Recorded State     // last one in the history, empty if none
}

// Fleet is everything to check: the devices of the active event.
type Fleet struct {
	EventID int64
	Targets []Target
	// Pairs are the devices linked together, Roots those next to the server,
	// even when they are not monitored.
	Pairs [][2]int64
	Roots []int64
	// Patience is the time left to a device to start once its access works.
	Patience time.Duration
}

// Change is a line of the history.
type Change struct {
	EventID, DeviceID, DeploymentID int64
	At                              time.Time
	State                           State
	FirstSeen                       time.Time
}

// Tracker follows the answers of one device. The zero value is not usable.
type Tracker struct {
	firstSeen time.Time
	down      bool
	since     time.Time // of up or down
	// confirmed is false after a restart or an interruption, until a check
	// tells whether the last known state still holds.
	confirmed bool
	checked   time.Time // last check, or start of the tracking
	failures  int
	successes int
	streak    time.Time // first of the failures or successes in a row
	answered  time.Time // last answer
}

// NewTracker takes over from what is known of a target.
func NewTracker(t Target, now time.Time) Tracker {
	return Tracker{firstSeen: t.FirstSeen, down: t.WasDown, since: t.Since, checked: now}
}

// FirstSeen is the date of the first answer, zero if there was none.
func (t *Tracker) FirstSeen() time.Time { return t.firstSeen }

// Doubt keeps the last known state, but asks for a new confirmation: the
// address changed for example.
func (t *Tracker) Doubt(now time.Time) {
	t.confirmed, t.failures, t.successes, t.checked = false, 0, 0, now
}

// Check takes a result into account. A check that could not be sent is not a
// result: it says nothing about the device.
func (t *Tracker) Check(at time.Time, answered bool, r Rules) {
	if at.Sub(t.checked) > r.Late() {
		t.Doubt(at) // what happened meanwhile is unknown
	}
	t.checked = at
	if answered {
		t.answered = at
		if t.successes == 0 {
			t.streak = at
		}
		t.successes, t.failures = t.successes+1, 0
	} else {
		if t.failures == 0 {
			t.streak = at
		}
		t.failures, t.successes = t.failures+1, 0
	}
	switch {
	case t.firstSeen.IsZero():
		// The very first answer is enough.
		if answered {
			t.firstSeen, t.since, t.down, t.confirmed = at, at, false, true
		}
	case answered != t.down:
		t.confirmed = true // as before
	case answered && t.successes >= r.Successes, !answered && t.failures >= r.Failures:
		t.down, t.since, t.confirmed = !answered, t.streak, true
	}
}

// State returns what to show, and since when. The date is zero when it means
// nothing.
func (t *Tracker) State(c Context, r Rules, now time.Time) (State, time.Time) {
	switch {
	case !c.Maintenance.IsZero():
		return Maintenance, c.Maintenance
	case !c.Address.IsValid():
		return Unknown, time.Time{}
	case now.Sub(t.checked) > r.Late():
		return Unknown, t.checked
	case t.firstSeen.IsZero():
		// During the setup, a device is often there before its network and its
		// power. Once the event is live, a device on the plan must answer.
		if !c.Live.IsZero() && !c.Placed.IsZero() && t.failures >= r.Failures {
			if c.Placed.After(c.Live) {
				return Down, c.Placed
			}
			return Down, c.Live
		}
		return Pending, time.Time{}
	case !t.confirmed:
		return Unknown, t.checked
	case t.down:
		return Down, t.since
	}
	return Up, t.since
}

// Real returns the state whatever the maintenance. Down only means silent here:
// the cabling then tells whether the device is unreachable.
func (t *Tracker) Real(c Context, r Rules, now time.Time) (State, time.Time) {
	c.Maintenance = time.Time{}
	return t.State(c, r, now)
}

// Node describes the device for those behind it.
func (t *Tracker) Node(c Context, r Rules, now time.Time) Node {
	s, since := t.Real(c, r, now)
	n := Node{Silent: s == Down, Up: s == Up, Since: since, Mute: !c.Address.IsValid()}
	n.Unsure = s == Unknown && !n.Mute && !t.firstSeen.IsZero()
	if t.failures == 0 && s == Up {
		n.Answered = t.answered
	}
	return n
}

// Record tells whether a state must be added to the history, after the last
// one recorded. An uncertain state is not an event.
func Record(last, now State) bool {
	waiting := func(s State) bool { return s == "" || s == Pending || s == Gone }
	return now != Unknown && now != last && (!waiting(last) || !waiting(now))
}
