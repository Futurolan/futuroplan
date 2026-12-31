package collector

import (
	"context"
	"errors"
	"log/slog"
	"net/netip"
	"slices"
	"sync"
	"time"

	"github.com/Futurolan/futuroplan/internal/state"
)

// Source is where the devices to check come from, and where the history goes.
// The monitoring goes on without it when it fails.
type Source interface {
	Fleet(ctx context.Context) (state.Fleet, error)
	Record(ctx context.Context, changes []state.Change) error
}

const (
	// timeout is how long a device has to answer.
	timeout = 2 * time.Second
	// warmUp spreads the first checks, and thus all the following ones.
	warmUp = 3 * time.Second
	// maxUnsaved bounds the history kept in memory while the disk is full.
	maxUnsaved = 20_000
)

// Monitor checks each device at its own pace, so that a slow one never delays
// the others, and keeps the current states in memory.
type Monitor struct {
	source Source
	pinger Pinger
	// changed is called when Status would give something else.
	changed func()
	refresh chan struct{}
	save    chan struct{}
	retry   time.Duration

	mu       sync.Mutex
	revision int64
	eventID  int64
	loaded   bool
	devices  map[int64]*device
	unsaved  []state.Change
	dropped  int // from unsaved, for lack of room
	storing  bool

	// The cabling, and what it tells.
	links    *state.Links
	pairs    [][2]int64
	roots    []int64
	patience time.Duration
	alerts   []state.Alert
	traffic  *Traffic
}

type device struct {
	target   state.Target
	tracker  state.Tracker
	verdict  state.Verdict // when it is silent
	recorded state.State
	// queued tells that the first answer was given to the history, and stored
	// when the database had it for sure.
	queued  bool
	stored  time.Time
	stop    context.CancelFunc
	shown   Device
	reason  string // why the last check could not be made
	latency time.Duration
	checked time.Time
}

// Device is the state of a device, as shown.
type Device struct {
	State state.State `json:"state"`
	Since *time.Time  `json:"since"`
	// Seen is false when it never answered since it joined the event.
	Seen bool `json:"seen"`
	// Reason tells why it cannot be checked.
	Reason string `json:"reason,omitempty"`
	// Overdue: placed, never seen, although what it is linked to has been up
	// for a while. To be checked on site.
	Overdue bool `json:"overdue,omitempty"`
}

func (d Device) equal(o Device) bool {
	if (d.Since == nil) != (o.Since == nil) || d.Since != nil && !d.Since.Equal(*o.Since) {
		return false
	}
	return d.State == o.State && d.Seen == o.Seen && d.Reason == o.Reason && d.Overdue == o.Overdue
}

// Status is the state of the active event.
type Status struct {
	Revision int64 `json:"revision"`
	EventID  int64 `json:"eventId"`
	// Ready is false until the devices to check are known.
	Ready bool `json:"ready"`
	// Storing is false when the history cannot be written.
	Storing bool             `json:"storing"`
	Devices map[int64]Device `json:"devices"`
	// Alerts groups the outages, the latest first.
	Alerts []state.Alert `json:"alerts"`
	// Traffic is nil until it is read.
	Traffic *Traffic `json:"traffic,omitempty"`
}

// Details are the figures of the last check of a device.
type Details struct {
	CheckedAt *time.Time `json:"checkedAt"`
	// Latency is in milliseconds, nil without an answer to the last check.
	Latency *float64 `json:"latency"`
	// SNMP is nil for a device that is only checked by ping.
	SNMP *SNMPDetails `json:"snmp"`
}

// New returns a monitor. It does nothing until Run.
func New(source Source, pinger Pinger, changed func()) *Monitor {
	return &Monitor{
		source: source, pinger: pinger, changed: changed,
		refresh: make(chan struct{}, 1), save: make(chan struct{}, 1), retry: 5 * time.Second,
		// Starts from the time, so that a restart always looks like a change.
		revision: time.Now().UnixMilli(),
		devices:  map[int64]*device{}, storing: true,
		links: state.NewLinks(nil, nil), patience: state.DefaultPatience, alerts: []state.Alert{},
	}
}

func signal(c chan struct{}) {
	select {
	case c <- struct{}{}:
	default: // already asked
	}
}

// Refresh must be called when the devices to check may have changed.
func (m *Monitor) Refresh() { signal(m.refresh) }

// Revision changes with the status.
func (m *Monitor) Revision() int64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.revision
}

// Status returns the state of every device.
func (m *Monitor) Status() Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := Status{Revision: m.revision, EventID: m.eventID, Ready: m.loaded, Storing: m.storing, Devices: make(map[int64]Device, len(m.devices)), Alerts: m.alerts, Traffic: m.traffic}
	for id, d := range m.devices {
		out.Devices[id] = d.shown
	}
	return out
}

// Answers tells whether a device answered to the last pings.
func (m *Monitor) Answers(id int64) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	d := m.devices[id]
	return d != nil && (d.latency > 0 || d.shown.State == state.Up)
}

// SetTraffic replaces the traffic given with the states.
func (m *Monitor) SetTraffic(t *Traffic) {
	m.update(func(time.Time) {
		// Nothing to say, as before: the pages are left alone.
		if len(t.Links) == 0 && (m.traffic == nil || len(m.traffic.Links) == 0) {
			return
		}
		m.traffic = t
		m.revision++
	})
}

// Details returns the last check of a device of the active event.
func (m *Monitor) Details(id int64) Details {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out Details
	d := m.devices[id]
	if d == nil || d.checked.IsZero() {
		return out
	}
	at := d.checked.UTC()
	out.CheckedAt = &at
	if d.latency > 0 {
		ms := float64(d.latency.Microseconds()) / 1000
		out.Latency = &ms
	}
	return out
}

// Run checks the devices until ctx ends.
func (m *Monitor) Run(ctx context.Context) {
	var wg sync.WaitGroup
	wg.Go(func() { m.writeHistory(ctx) })
	wg.Go(func() { m.watchClock(ctx) })
	defer wg.Wait()
	for {
		again := make(<-chan time.Time)
		asked := time.Now()
		fleet, err := m.source.Fleet(ctx)
		if err == nil {
			m.apply(ctx, fleet, asked, time.Now())
		} else if ctx.Err() == nil {
			// What is already known goes on being checked.
			slog.Error("read the devices to check", "error", err)
			again = time.After(m.retry)
		}
		select {
		case <-ctx.Done():
			return
		case <-m.refresh:
		case <-again:
		}
	}
}

// watchClock notices the checks that stopped coming.
func (m *Monitor) watchClock(ctx context.Context) {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			m.update(func(now time.Time) {
				for _, d := range m.devices {
					m.evaluate(d, now)
				}
				m.group(now)
			})
		}
	}
}

// update changes the state under the lock, then tells it if the result differs.
func (m *Monitor) update(fn func(now time.Time)) {
	m.mu.Lock()
	before := m.revision
	now := time.Now()
	fn(now)
	if m.revision != before {
		m.group(now)
	}
	changed := m.revision != before
	m.mu.Unlock()
	if changed {
		m.changed()
	}
}

// node describes a device for those behind it.
func (m *Monitor) node(now time.Time) func(int64) state.Node {
	return func(id int64) state.Node {
		d := m.devices[id]
		if d == nil {
			// A spare: linked in advance, but not there yet. Next to the server, it
			// is there, and nothing more will be known.
			return state.Node{Mute: slices.Contains(m.roots, id)}
		}
		return d.tracker.Node(d.target.Context, d.target.Rules, now)
	}
}

// group works out the alerts again. It never replaces the list in place: it may
// have been given to a page.
func (m *Monitor) group(now time.Time) {
	faults := map[int64]state.Fault{}
	var answered time.Time
	neutral := map[int64]bool{}
	for id, d := range m.devices {
		n := d.tracker.Node(d.target.Context, d.target.Rules, now)
		switch {
		case n.Silent:
			f := state.Fault{State: d.verdict.State, Since: d.verdict.Since, Silent: n.Since}
			if !d.target.Context.Maintenance.IsZero() {
				f.State = state.Maintenance
			}
			if f.State != "" {
				faults[id] = f
			}
		case n.Unsure:
			answered = now // too early to say that nothing answers
		case !n.Up:
			neutral[id] = true
		}
		if n.Answered.After(answered) {
			answered = n.Answered
		}
	}
	alerts := m.links.Alerts(faults, func(id int64) bool { return neutral[id] || m.devices[id] == nil }, answered)
	for i := range alerts {
		alerts[i].Since = alerts[i].Since.UTC()
	}
	same := slices.EqualFunc(alerts, m.alerts, func(a, b state.Alert) bool {
		return a.DeviceID == b.DeviceID && a.Since.Equal(b.Since) && slices.Equal(a.Behind, b.Behind)
	})
	if !same {
		m.alerts = alerts
		m.revision++
	}
}

// evaluate works out what to show about a device, and completes the history.
func (m *Monitor) evaluate(d *device, now time.Time) {
	c := d.target.Context
	s, since := d.tracker.Real(c, d.target.Rules, now)
	overdue := false
	switch s {
	case state.Down:
		id := d.target.DeviceID
		d.verdict.Decide(m.links.Access(id, since, m.node(now)), since, now, m.patience)
		if s, since = d.verdict.State, d.verdict.Since; s == "" && c.Maintenance.IsZero() {
			return // a few more seconds: what it depends on may be failing too
		}
	case state.Unknown: // what was known may still hold
	case state.Pending:
		overdue = c.Maintenance.IsZero() && !c.Placed.IsZero() && m.links.Expected(d.target.DeviceID, now, m.patience, m.node(now))
		d.verdict = state.Verdict{}
	default:
		d.verdict = state.Verdict{}
	}
	if !c.Maintenance.IsZero() {
		s, since = state.Maintenance, c.Maintenance
	}
	shown := Device{State: s, Seen: !d.tracker.FirstSeen().IsZero(), Reason: d.reason, Overdue: overdue}
	if !since.IsZero() {
		at := since.UTC()
		shown.Since = &at
	}
	if !c.Address.IsValid() {
		shown.Reason = "Sans adresse IP, il ne peut pas être supervisé."
	}
	if !shown.equal(d.shown) {
		d.shown = shown
		m.revision++
	}
	if state.Record(d.recorded, s) {
		at := now
		// Dated from the start of the outage, not from its detection. A state
		// found at the end of a maintenance is dated from this end.
		if !since.IsZero() && d.recorded != state.Maintenance {
			at = since
		}
		d.recorded = s
		m.record(d, s, at)
	} else if shown.Seen && !d.queued {
		m.record(d, "", now) // only the first answer
	}
}

func (m *Monitor) record(d *device, s state.State, at time.Time) {
	if len(m.unsaved) >= maxUnsaved {
		m.unsaved = m.unsaved[1:]
		m.dropped++
	}
	d.queued = !d.tracker.FirstSeen().IsZero()
	m.unsaved = append(m.unsaved, state.Change{
		EventID: m.eventID, DeviceID: d.target.DeviceID, DeploymentID: d.target.DeploymentID,
		At: at, State: s, FirstSeen: d.tracker.FirstSeen(),
	})
	signal(m.save)
}

// apply starts, changes and stops the checks to match the fleet, as it was in
// the database when asked.
func (m *Monitor) apply(ctx context.Context, fleet state.Fleet, asked, now time.Time) {
	m.update(func(time.Time) {
		if !m.loaded || m.eventID != fleet.EventID {
			m.revision++
		}
		sameEvent := m.eventID == fleet.EventID
		m.loaded, m.eventID = true, fleet.EventID
		if !slices.Equal(m.pairs, fleet.Pairs) || !slices.Equal(m.roots, fleet.Roots) {
			m.pairs, m.roots = fleet.Pairs, fleet.Roots
			m.links = state.NewLinks(fleet.Pairs, fleet.Roots)
			for _, d := range m.devices {
				d.verdict.Rejudge()
			}
		}
		if fleet.Patience > 0 {
			m.patience = fleet.Patience
		}
		wanted := map[int64]bool{}
		started := 0
		for _, t := range fleet.Targets {
			wanted[t.DeviceID] = true
			d := m.devices[t.DeviceID]
			if d != nil && (!sameEvent || d.restarts(t, asked)) {
				if sameEvent {
					t.Recorded = d.recorded // more recent than the database
				}
				d.stop()
				d = nil
			}
			if d == nil {
				d = &device{target: t, tracker: state.NewTracker(t, now), recorded: t.Recorded, shown: Device{State: state.Unknown}}
				if t.WasDown {
					was := state.Down
					if t.WasCut {
						was = state.Unreachable
					}
					d.verdict = state.Restored(was, t.Since)
				}
				if !t.FirstSeen.IsZero() {
					d.queued, d.stored = true, now
				}
				m.devices[t.DeviceID] = d
				m.start(ctx, d, warmUp*time.Duration(started)/time.Duration(len(fleet.Targets)))
				started++
				m.revision++
			} else {
				old := d.target
				d.target = t
				moved := old.Context.Address != t.Context.Address
				if moved {
					d.tracker.Doubt(now)
					d.verdict = state.Verdict{}
					d.latency, d.checked, d.reason = 0, time.Time{}, ""
				}
				if moved || old.Rules.Interval != t.Rules.Interval {
					d.stop()
					m.start(ctx, d, 0)
				}
			}
		}
		// Once all are known: each one may depend on the others.
		for id := range wanted {
			m.evaluate(m.devices[id], now)
		}
		for id, d := range m.devices {
			if wanted[id] {
				continue
			}
			d.stop()
			delete(m.devices, id)
			m.revision++
			if sameEvent && state.Record(d.recorded, state.Gone) {
				m.record(d, state.Gone, now)
			}
		}
	})
}

// restarts tells whether a device must be followed again from the start: it
// left the event and came back, or its first answer was erased because it takes
// the place of another one, or this erasure was undone.
func (d *device) restarts(t state.Target, asked time.Time) bool {
	if d.target.DeploymentID != t.DeploymentID {
		return true
	}
	if t.FirstSeen.IsZero() {
		return !d.stored.IsZero() && d.stored.Before(asked)
	}
	return d.tracker.FirstSeen().IsZero()
}

func (m *Monitor) start(ctx context.Context, d *device, delay time.Duration) {
	if !d.target.Context.Address.IsValid() {
		d.stop = func() {}
		return
	}
	ctx, d.stop = context.WithCancel(ctx) // #nosec G118 -- called when the device leaves or changes
	go m.watch(ctx, d, d.target.Context.Address, d.target.Rules.Interval, delay)
}

// watch checks one device until ctx ends.
func (m *Monitor) watch(ctx context.Context, d *device, to netip.Addr, interval, delay time.Duration) {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		start := time.Now()
		latency, err := m.pinger.Ping(ctx, to, min(timeout, interval))
		m.update(func(now time.Time) {
			if ctx.Err() != nil {
				return // the device changed meanwhile: this result is about the past
			}
			d.reason, d.latency = "", 0
			if err != nil && !errors.Is(err, ErrSilent) {
				d.reason = explain(err)
			} else {
				d.tracker.Check(now, err == nil, d.target.Rules)
				d.checked, d.latency = now, latency
			}
			m.evaluate(d, now)
		})
		timer.Reset(max(0, interval-time.Since(start)))
	}
}

// writeHistory stores the changes as they come, and keeps them when it fails.
func (m *Monitor) writeHistory(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			// One last try: the database is closed after Run.
			last, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
			defer cancel()
			m.flush(last)
			return
		case <-m.save:
		}
		for !m.flush(ctx) && ctx.Err() == nil {
			select {
			case <-ctx.Done():
			case <-time.After(m.retry):
			}
		}
	}
}

func (m *Monitor) flush(ctx context.Context) bool {
	m.mu.Lock()
	changes := slices.Clone(m.unsaved)
	dropped := m.dropped
	m.mu.Unlock()
	if len(changes) == 0 {
		return true
	}
	err := m.source.Record(ctx, changes)
	if err != nil && ctx.Err() == nil {
		slog.Error("write the history", "changes", len(changes), "error", err)
	}
	m.update(func(now time.Time) {
		if err == nil {
			// Without those dropped meanwhile, which were the oldest.
			m.unsaved = m.unsaved[max(0, len(changes)-(m.dropped-dropped)):]
			for _, c := range changes {
				if d := m.devices[c.DeviceID]; d != nil && d.target.DeploymentID == c.DeploymentID && d.stored.IsZero() && !c.FirstSeen.IsZero() {
					d.stored = now
				}
			}
		}
		if m.storing != (err == nil) {
			m.storing = err == nil
			m.revision++
		}
	})
	return err == nil
}
