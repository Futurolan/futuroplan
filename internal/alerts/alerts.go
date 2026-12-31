// Package alerts decides what to tell people about the outages, and sends it to
// their phones. The decisions are pure logic, so that every case can be tested.
package alerts

import (
	"slices"
	"time"

	"github.com/Futurolan/futuroplan/internal/collector"
	"github.com/Futurolan/futuroplan/internal/state"
	"github.com/Futurolan/futuroplan/internal/store"
)

const (
	// gather is how long an alert waits for those of the same moment.
	gather = 4 * time.Second
	// silentAfter is the silence of the site worth waking people up.
	silentAfter = 3 * time.Minute
	// remindAfter is for an outage that lasts during the production.
	remindAfter = 10 * time.Minute
	// catchUp is how long everything found after a silence, or after going
	// live, belongs to the same summary.
	catchUp = 30 * time.Second
)

// Input is what is known at one instant.
type Input struct {
	Now time.Time
	// Stale tells that the local instance is silent since Contact.
	Stale   bool
	Contact time.Time
	Status  collector.Status
	Event   store.Watched
}

func (in Input) production() bool {
	p := in.Event.Period
	return p.Start != nil && p.End != nil && !in.Now.Before(*p.Start) && in.Now.Before(*p.End)
}

// Outage is an alert already seen.
type Outage struct {
	DeviceID int64     `json:"deviceId"` // 0: the server is cut from the network
	Name     string    `json:"name"`
	Since    time.Time `json:"since"`
	Behind   []int64   `json:"behind"`
	Seen     time.Time `json:"seen"`
	Told     time.Time `json:"told"`     // zero when not told yet
	Reminded bool      `json:"reminded"` // once is enough
	Back     time.Time `json:"back"`     // zero while it lasts
}

// Memory is what was already told. It is kept across a restart.
type Memory struct {
	EventID int64             `json:"eventId"`
	Live    bool              `json:"live"`
	Outages map[int64]*Outage `json:"outages"`
	// Away: the site was silent at the last look.
	Away bool `json:"away"`
	// Until is the end of the catch-up that follows.
	Until time.Time `json:"until"`
	// Silence is the last contact before a silence that was told.
	Silence time.Time `json:"silence"`
}

// Kind is what a piece of news is about.
type Kind string

// The kinds of news.
const (
	Down     Kind = "down"
	Up       Kind = "up"
	Reminder Kind = "reminder"
	// Silent: nothing comes from the site any more.
	Silent Kind = "silent"
	// Heard: the site is back, with the outages that last.
	Heard Kind = "heard"
)

// News is something to tell. Each person gets the part they want.
type News struct {
	Kind       Kind
	Outages    []Outage
	At         time.Time // now
	Since      time.Time // of a silence
	Production bool
	// Summary asks for a single message, however few the outages are.
	Summary  bool
	Timezone string
}

// Look compares the present with what was already told.
func (m *Memory) Look(in Input) []News {
	if m.Outages == nil {
		m.Outages = map[int64]*Outage{}
	}
	news := func(k Kind, list []Outage) News {
		return News{Kind: k, Outages: list, At: in.Now, Production: in.production(), Timezone: in.Event.Timezone}
	}
	if in.Stale {
		// During the setup, the Internet comes and goes: this is not an alert.
		if m.Live && in.Event.Live && m.Silence.IsZero() && !in.Contact.IsZero() && in.Now.Sub(in.Contact) >= silentAfter {
			m.Silence = in.Contact
			n := news(Silent, nil)
			n.Since = in.Contact
			return []News{n}
		}
		m.Away = true
		return nil
	}
	if !in.Status.Ready || in.Status.EventID != in.Event.EventID {
		return nil // the local instance has just started
	}
	if m.EventID != in.Event.EventID || !in.Event.Live {
		m.Outages = map[int64]*Outage{}
	}
	starting := in.Event.Live && (!m.Live || m.EventID != in.Event.EventID)
	m.EventID, m.Live = in.Event.EventID, in.Event.Live
	if !m.Live {
		m.Away, m.Silence = false, time.Time{}
		return nil
	}
	m.follow(in)

	if !m.Silence.IsZero() {
		// One summary instead of all that was missed.
		n := news(Heard, nil)
		n.Since, n.Summary = m.Silence, true
		for id, o := range m.Outages {
			if o.Back.IsZero() {
				o.Told, o.Reminded = in.Now, false
				n.Outages = append(n.Outages, *o)
			} else {
				delete(m.Outages, id)
			}
		}
		sortOutages(n.Outages)
		m.Away, m.Silence = false, time.Time{}
		return []News{n}
	}

	var out []News
	if m.Away || starting {
		m.Away, m.Until = false, in.Now.Add(catchUp)
	}
	if list := m.due(func(o *Outage) time.Time {
		if o.Back.IsZero() && o.Told.IsZero() {
			return o.Seen
		}
		return time.Time{}
	}, in.Now, gather, func(o *Outage) { o.Told = in.Now }); len(list) > 0 {
		n := news(Down, list)
		n.Summary = in.Now.Before(m.Until) && len(list) > 1
		out = append(out, n)
	}
	if list := m.due(func(o *Outage) time.Time { return o.Back }, in.Now, gather, func(o *Outage) { delete(m.Outages, o.DeviceID) }); len(list) > 0 {
		out = append(out, news(Up, list))
	}
	if in.production() {
		if list := m.due(func(o *Outage) time.Time {
			if o.Reminded || !o.Back.IsZero() {
				return time.Time{}
			}
			return o.Told
		}, in.Now, remindAfter, func(o *Outage) { o.Reminded = true }); len(list) > 0 {
			out = append(out, news(Reminder, list))
		}
	}
	return out
}

// follow updates the outages from the present states.
func (m *Memory) follow(in Input) {
	present := map[int64]bool{}
	for _, a := range in.Status.Alerts {
		present[a.DeviceID] = true
		o := m.Outages[a.DeviceID]
		if o == nil {
			o = &Outage{DeviceID: a.DeviceID, Seen: in.Now}
			m.Outages[a.DeviceID] = o
		}
		o.Name, o.Since, o.Back = in.Event.Devices[a.DeviceID].Name, a.Since, time.Time{}
		for _, id := range a.Behind {
			if !slices.Contains(o.Behind, id) {
				o.Behind = append(o.Behind, id)
			}
		}
	}
	blind := present[0]
	for id, o := range m.Outages {
		if present[id] || !o.Back.IsZero() {
			continue
		}
		d, there := in.Status.Devices[id]
		over := id == 0 || there && d.State == state.Up
		switch {
		case !over && there && (d.State == state.Unknown || d.State == state.Down || blind):
			// Not confirmed yet after a restart, or hidden by a larger outage.
		case !over || o.Told.IsZero():
			delete(m.Outages, id) // removed, in maintenance..., or never told
		default:
			o.Back = in.Now
		}
	}
}

// due returns the outages to tell: all those waiting, once the first one has
// waited long enough.
func (m *Memory) due(since func(*Outage) time.Time, now time.Time, wait time.Duration, told func(*Outage)) []Outage {
	ready := false
	var list []*Outage
	for _, o := range m.Outages {
		at := since(o)
		if at.IsZero() {
			continue
		}
		waited := now.Sub(at) >= wait
		ready = ready || waited
		// Reminders come at different times: those not due yet stay.
		if waited || wait == gather {
			list = append(list, o)
		}
	}
	if !ready {
		return nil
	}
	out := make([]Outage, 0, len(list))
	for _, o := range list {
		out = append(out, *o)
		told(o)
	}
	sortOutages(out)
	return out
}

// sortOutages puts the largest first.
func sortOutages(list []Outage) {
	slices.SortFunc(list, func(a, b Outage) int {
		if n := len(b.Behind) - len(a.Behind); n != 0 {
			return n
		}
		return int(a.DeviceID - b.DeviceID)
	})
}
