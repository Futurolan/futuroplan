package collector

import (
	"context"
	"errors"
	"log/slog"
	"net/netip"
	"slices"
	"sync"
	"time"

	"github.com/Futurolan/futuroplan/internal/inventory"
	"github.com/Futurolan/futuroplan/internal/store"
)

// SurveySource gives the devices to ask by SNMP, and keeps the traffic.
type SurveySource interface {
	Survey(ctx context.Context) (store.Survey, error)
	RecordTraffic(ctx context.Context, list []store.TrafficSample) error
}

const (
	// pollEvery is the time between two readings of the traffic, and also
	// between two publications.
	pollEvery = 30 * time.Second
	// surveyEvery is for all the rest: ports, neighbours.
	surveyEvery = 5 * time.Minute
	// foundAfter groups what is read together, foundWithin is the longest wait.
	foundAfter  = 5 * time.Second
	foundWithin = 30 * time.Second
	// surveyAgain is after a failure.
	surveyAgain = 2 * time.Minute
	// settle lets a device that has just answered finish its start.
	settle = 10 * time.Second
	// surveyTime bounds a complete reading.
	surveyTime = 45 * time.Second
	// surveyors is how many devices are read at the same time.
	surveyors = 16
	// rateLife is how long a rate is shown without a newer one.
	rateLife = 80 * time.Second
	// bucket is the step of the history of the traffic.
	bucket = 5 * time.Minute
)

// Rate is the traffic of a link, in bits per second.
type Rate struct {
	// AB goes from the first device of the link to the second one.
	AB int64 `json:"ab"`
	BA int64 `json:"ba"`
	// Speed is the capacity in Mb/s, 0 when unknown.
	Speed int64 `json:"speed"`
	// By is the device that was read: when one end stops answering by SNMP,
	// the other one goes on.
	By int64 `json:"by"`
}

// Traffic is that of all the links where it can be read.
type Traffic struct {
	At    time.Time      `json:"at"`
	Links map[int64]Rate `json:"links"`
}

// SNMPDetails is what is known of a device by SNMP.
type SNMPDetails struct {
	// Error tells why the last reading failed. Reading is then older.
	Error   string   `json:"error,omitempty"`
	Reading *Reading `json:"reading"`
}

// Surveyor reads the devices by SNMP, beside the pings and without ever
// delaying them. It never changes the state of a device.
type Surveyor struct {
	source SurveySource
	dial   Dialer
	// answers tells whether a device answers to ping: the others are left alone.
	answers func(id int64) bool
	publish func(*Traffic)
	// Found is called when there is something new to compare, never twice at a
	// time. It must be set before Run.
	Found   func(context.Context)
	refresh chan struct{}
	slots   chan struct{}

	mu       sync.Mutex
	plan     store.Survey
	devices  map[int64]*surveyed
	buckets  map[int64]*average
	bucketAt time.Time
	fresh    bool      // something changed since the last call of Found
	freshAt  time.Time // when it began
}

type surveyed struct {
	target  store.SurveyTarget
	ctx     context.Context // ends when the target changes
	stop    context.CancelFunc
	busy    bool
	up      bool
	next    time.Time // complete reading
	poll    time.Time // traffic
	reading *Reading
	err     string
	meters  map[int]*meter
}

type average struct {
	n              int64
	ab, ba         int64
	peakAB, peakBA int64
}

// NewSurveyor returns a surveyor. It does nothing until Run.
func NewSurveyor(source SurveySource, dial Dialer, answers func(int64) bool, publish func(*Traffic)) *Surveyor {
	return &Surveyor{source: source, dial: dial, answers: answers, publish: publish,
		refresh: make(chan struct{}, 1), slots: make(chan struct{}, surveyors),
		devices: map[int64]*surveyed{}, buckets: map[int64]*average{}}
}

// Refresh must be called when the devices, the links or the communities may
// have changed.
func (s *Surveyor) Refresh() { signal(s.refresh) }

// ReadAll asks for a complete reading of every device now.
func (s *Surveyor) ReadAll() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, d := range s.devices {
		d.next = time.Time{}
	}
}

// Run reads the devices until ctx ends.
func (s *Surveyor) Run(ctx context.Context) {
	var wg sync.WaitGroup
	defer wg.Wait()
	s.Refresh()
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	shown := time.Now()
	for {
		select {
		case <-ctx.Done():
			return
		case <-s.refresh:
			plan, err := s.source.Survey(ctx)
			if err != nil {
				if ctx.Err() == nil {
					slog.Error("read the devices to ask by SNMP", "error", err)
					time.AfterFunc(5*time.Second, s.Refresh)
				}
				continue
			}
			s.apply(ctx, plan)
		case <-tick.C:
			now := time.Now()
			s.launch(&wg, now)
			if now.Sub(shown) >= pollEvery {
				shown = now
				s.show(ctx, now)
			}
			if s.Found != nil && s.settled(now) {
				s.Found(ctx)
			}
		}
	}
}

// changed must be called with mu held.
func (s *Surveyor) changed(now time.Time) {
	if !s.fresh {
		s.fresh, s.freshAt = true, now
	}
}

// settled tells whether there is something new to compare. The first readings
// are left to end, so that they make one operation in the history, but a slow
// device does not hold the others for long.
func (s *Surveyor) settled(now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.fresh {
		return false
	}
	waited := now.Sub(s.freshAt)
	for _, d := range s.devices {
		if d.up && d.reading == nil && d.err == "" && waited < foundWithin {
			return false
		}
	}
	if waited < foundAfter {
		return false
	}
	s.fresh = false
	return true
}

func (s *Surveyor) apply(ctx context.Context, plan store.Survey) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.plan.EventID != plan.EventID {
		s.buckets = map[int64]*average{}
	}
	s.plan = plan
	s.changed(time.Now())
	wanted := map[int64]bool{}
	for _, t := range plan.Targets {
		wanted[t.DeviceID] = true
		d := s.devices[t.DeviceID]
		if d != nil && d.target == t {
			continue
		}
		if d != nil {
			d.stop()
		}
		d = &surveyed{target: t, meters: map[int]*meter{}}
		d.ctx, d.stop = context.WithCancel(ctx) // #nosec G118 -- called when the device leaves or changes
		s.devices[t.DeviceID] = d
	}
	for id, d := range s.devices {
		if !wanted[id] {
			d.stop()
			delete(s.devices, id)
		}
	}
}

// launch starts the readings that are due, as many as there is room for.
func (s *Surveyor) launch(wg *sync.WaitGroup, now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var due []*surveyed
	for id, d := range s.devices {
		up := s.answers(id)
		if up && !d.up && d.reading != nil {
			d.next = now.Add(settle) // it may have restarted, or changed place
		}
		d.up = up
		if !up || d.busy || now.Before(d.next) && (d.err != "" || d.reading == nil || now.Before(d.poll)) {
			continue
		}
		due = append(due, d)
	}
	// The longest wait first: nobody is forgotten when there are many.
	slices.SortFunc(due, func(a, b *surveyed) int { return a.next.Compare(b.next) })
	if len(due) == 0 {
		return
	}
	measured := s.measured()
	for _, d := range due {
		complete := !now.Before(d.next)
		ports := measured[d.target.DeviceID]
		if !complete && len(ports) == 0 {
			d.poll = now.Add(pollEvery)
			continue
		}
		select {
		case s.slots <- struct{}{}:
		default:
			return
		}
		d.busy = true
		wg.Go(func() {
			defer func() { <-s.slots }()
			s.read(d, complete, ports)
		})
	}
}

// read asks one device, then keeps the result unless it changed meanwhile.
func (s *Surveyor) read(d *surveyed, complete bool, ports []int) {
	ctx, cancel := context.WithTimeout(d.ctx, surveyTime)
	defer cancel()
	var reading *Reading
	var uptime time.Duration
	var found map[int]counters
	var at time.Time
	link, err := s.dial(ctx, d.target.Address, d.target.Community)
	if err == nil {
		defer link.Close()
		if len(ports) > 0 {
			uptime, found, err = readCounters(link, ports)
			at = time.Now()
		}
		if err == nil && complete {
			reading, err = read(link, d.target.DeviceID, time.Now())
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	d.busy = false
	if d.ctx.Err() != nil {
		return
	}
	now := time.Now()
	for i, c := range found {
		if d.meters[i] == nil {
			d.meters[i] = &meter{}
		}
		d.meters[i].add(at, uptime, c, d.speed(i))
	}
	d.poll = now.Add(pollEvery)
	switch {
	case err != nil:
		d.err = explainSNMP(err)
		d.next = now.Add(surveyAgain)
	case complete:
		if d.reading == nil {
			d.poll = now.Add(time.Second) // its ports are only known now
		}
		d.err, d.reading = "", reading
		s.changed(now)
		d.next = now.Add(surveyEvery)
	}
}

func (d *surveyed) speed(index int) int64 {
	if d.reading != nil {
		for _, p := range d.reading.Ports {
			if p.index == index {
				return p.Speed
			}
		}
	}
	return 0
}

// side is where the traffic of a link can be read.
type side struct {
	device int64
	port   int
}

// sides finds the port of a link on each of its devices: the one typed, or the
// one where LLDP sees the other device. Must be called with mu held.
func (s *Surveyor) sides(l inventory.Link, parallel bool) (out []side) {
	for _, e := range [][2]inventory.End{{l.A, l.B}, {l.B, l.A}} {
		near, far := e[0], e[1]
		d := s.devices[near.DeviceID]
		if d == nil || d.reading == nil {
			continue
		}
		p := d.reading.port(near.Port)
		if near.Port == "" && !parallel {
			p = s.facing(d.reading, far.DeviceID)
		}
		if p != nil {
			out = append(out, side{near.DeviceID, p.index})
		}
	}
	return out
}

// facing is the only port where a device sees another one.
func (s *Surveyor) facing(r *Reading, far int64) *Port {
	var other *store.Device
	for i := range s.plan.Devices {
		if s.plan.Devices[i].ID == far {
			other = &s.plan.Devices[i]
		}
	}
	if other == nil {
		return nil
	}
	mac := other.MAC
	if d := s.devices[far]; d != nil && d.reading != nil && d.reading.MAC != "" {
		mac = d.reading.MAC
	}
	name := ""
	for _, g := range r.sightings {
		if !inventory.SameName(g.Name, other.Name) && (mac == "" || g.MAC != mac) {
			continue
		}
		if name != "" && name != g.Port {
			return nil
		}
		name = g.Port
	}
	return r.port(name)
}

func (s *Surveyor) located() map[int64][]side {
	pairs := map[[2]int64]int{}
	for _, l := range s.plan.Links {
		pairs[[2]int64{l.A.DeviceID, l.B.DeviceID}]++
	}
	out := map[int64][]side{}
	for _, l := range s.plan.Links {
		out[l.ID] = s.sides(l, pairs[[2]int64{l.A.DeviceID, l.B.DeviceID}] > 1)
	}
	return out
}

// measured lists the ports to read on each device: one side is enough.
func (s *Surveyor) measured() map[int64][]int {
	out := map[int64][]int{}
	for _, list := range s.located() {
		for _, x := range list {
			if d := s.devices[x.device]; d.err == "" && !slices.Contains(out[x.device], x.port) {
				out[x.device] = append(out[x.device], x.port)
				break
			}
		}
	}
	return out
}

// show publishes the rates, and completes the history.
func (s *Surveyor) show(ctx context.Context, now time.Time) {
	s.mu.Lock()
	out := &Traffic{At: now.UTC(), Links: map[int64]Rate{}}
	located := s.located()
	for _, l := range s.plan.Links {
		for _, x := range located[l.ID] {
			d := s.devices[x.device]
			m := d.meters[x.port]
			if m == nil || m.rated.IsZero() || now.Sub(m.rated) > rateLife {
				continue
			}
			r := Rate{AB: m.out, BA: m.in, Speed: d.speed(x.port), By: x.device}
			if x.device == l.B.DeviceID {
				r.AB, r.BA = r.BA, r.AB
			}
			out.Links[l.ID] = r
			a := s.buckets[l.ID]
			if a == nil {
				a = &average{}
				s.buckets[l.ID] = a
			}
			a.n++
			a.ab, a.ba = a.ab+r.AB, a.ba+r.BA
			a.peakAB, a.peakBA = max(a.peakAB, r.AB), max(a.peakBA, r.BA)
			break
		}
	}
	var samples []store.TrafficSample
	if at := now.Truncate(bucket); !at.Equal(s.bucketAt) {
		for id, a := range s.buckets {
			samples = append(samples, store.TrafficSample{LinkID: id, At: s.bucketAt, AB: a.ab / a.n, BA: a.ba / a.n, PeakAB: a.peakAB, PeakBA: a.peakBA})
		}
		if s.bucketAt.IsZero() {
			samples = nil // the very first reading: it belongs to the bucket that starts
		} else {
			s.buckets = map[int64]*average{}
		}
		s.bucketAt = at
	}
	s.mu.Unlock()
	if len(samples) > 0 {
		if err := s.source.RecordTraffic(ctx, samples); err != nil && ctx.Err() == nil {
			slog.Error("write the traffic", "error", err)
		}
	}
	s.publish(out)
}

// Details returns what is known of a device, nil when it is not asked by SNMP.
func (s *Surveyor) Details(id int64) *SNMPDetails {
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.devices[id]
	if d == nil {
		return nil
	}
	return &SNMPDetails{Error: d.err, Reading: d.reading} // a reading never changes
}

// Discovery is what the last readings give.
type Discovery struct {
	inventory.Discovery
	EventID int64 `json:"eventId"`
	// Asked is the number of devices to read, Read those that answered.
	Asked int `json:"asked"`
	Read  int `json:"read"`
	// Waiting have not been asked yet, or do not answer to ping.
	Waiting int `json:"waiting"`
	// Failing answer to ping, but not by SNMP.
	Failing []SNMPFailure `json:"failing"`
	// NoLLDP answer, but tell nothing about LLDP.
	NoLLDP []int64 `json:"noLldp"`
	// Oldest is the date of the oldest reading used.
	Oldest *time.Time `json:"oldest"`
}

// SNMPFailure is a device that could not be read.
type SNMPFailure struct {
	DeviceID int64  `json:"deviceId"`
	Error    string `json:"error"`
}

// heard gathers what the devices said.
func (s *Surveyor) heard() (out Discovery, identities []inventory.Identity, sightings []inventory.Sighting) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out = Discovery{EventID: s.plan.EventID, Asked: len(s.devices), Failing: []SNMPFailure{}, NoLLDP: []int64{}}
	for id, d := range s.devices {
		switch {
		case !d.up || d.err == "" && d.reading == nil:
			out.Waiting++
			continue // what it said before may be over
		case d.err != "":
			out.Failing = append(out.Failing, SNMPFailure{id, d.err})
			continue
		}
		r := d.reading
		out.Read++
		if out.Oldest == nil || r.At.Before(*out.Oldest) {
			out.Oldest = &r.At
		}
		if !r.LLDP {
			out.NoLLDP = append(out.NoLLDP, id)
		}
		i := inventory.Identity{DeviceID: id, Name: r.Name, MAC: r.MAC, Vendor: r.Vendor, Model: r.Model, LLDP: r.LLDP}
		for _, p := range r.Ports {
			if p.mac != "" {
				i.Others = append(i.Others, p.mac)
			}
		}
		identities = append(identities, i)
		sightings = append(sightings, r.sightings...)
	}
	slices.SortFunc(out.Failing, func(a, b SNMPFailure) int { return int(a.DeviceID - b.DeviceID) })
	slices.Sort(out.NoLLDP)
	return out, identities, sightings
}

// Discover compares what the devices say with the inventory and the links,
// both read just now.
func (s *Surveyor) Discover(k inventory.Network) Discovery {
	out, identities, sightings := s.heard()
	out.Discovery = inventory.Discover(k, identities, sightings)
	return out
}

// SNMPAnswer is the result of a test.
type SNMPAnswer struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

// Test asks a device its name, once.
func (s *Surveyor) Test(ctx context.Context, to netip.Addr, community string) (out SNMPAnswer, err error) {
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	var sys system
	link, err := s.dial(ctx, to, community)
	if err == nil {
		defer link.Close()
		sys, err = readSystem(link)
	}
	if err != nil {
		if errors.Is(ctx.Err(), context.Canceled) {
			return out, ctx.Err()
		}
		return out, inventory.Refuse("%s", explainSNMP(err))
	}
	return SNMPAnswer{sys.name, sys.description}, nil
}
