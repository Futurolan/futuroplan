package collector

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Futurolan/futuroplan/internal/inventory"
	"github.com/Futurolan/futuroplan/internal/store"
)

// agent is a fake device: its objects, by OID.
type agent struct {
	mu      sync.Mutex
	objects map[string]Value
	fail    error
	dials   int
}

func (a *agent) set(oid string, v Value) {
	a.mu.Lock()
	defer a.mu.Unlock()
	v.OID = oid
	a.objects[oid] = v
}

func (a *agent) Get(oids ...string) (out []Value, err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, o := range oids {
		if v, ok := a.objects[o]; ok {
			out = append(out, v)
		}
	}
	return out, a.fail
}

func (a *agent) Walk(root string) (out []Value, err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for o, v := range a.objects {
		if strings.HasPrefix(o, root+".") {
			out = append(out, v)
		}
	}
	return out, a.fail
}

func (*agent) Close() {}

func text(s string) Value   { return Value{Text: []byte(s)} }
func number(n uint64) Value { return Value{Number: n} }

const mac1, mac2 = "\x02\x00\x00\x00\x00\x01", "\x02\x00\x00\x00\x00\x02"

// cisco looks like a 4100X: the numbers of LLDP are not those of the interfaces.
func cisco() *agent {
	a := &agent{objects: map[string]Value{}}
	a.set(sysDescr, text("Cisco IOS\r\nSoftware"))
	a.set(sysObjectID, Value{Ref: "1.3.6.1.4.1.9.1.1208"})
	a.set(sysUpTime, number(360000))
	a.set(sysName, text("sw-1.lan"))
	port := func(index, name, long string, kind uint64) {
		a.set(ifDescr+"."+index, text(long))
		a.set(ifName+"."+index, text(name))
		a.set(ifType+"."+index, number(kind))
		a.set(ifAdminStatus+"."+index, number(1))
		a.set(ifOperStatus+"."+index, number(1))
		a.set(ifHighSpeed+"."+index, number(1000))
		a.set(ifHCInOctets+"."+index, number(0))
		a.set(ifHCOutOctets+"."+index, number(0))
	}
	port("1", "Vl1", "Vlan1", 53)
	port("10101", "Gi1/0/1", "GigabitEthernet1/0/1", 6)
	port("10102", "Gi1/0/2", "GigabitEthernet1/0/2", 6)
	a.set(dot1dBaseBridgeAddress, text(mac1))
	a.set(entPhysicalClass+".1", number(11)) // a stack, not a chassis
	a.set(entPhysicalClass+".1001", number(3))
	a.set(entPhysicalClass+".2001", number(3))
	a.set(entPhysicalModelName+".1001", text("WS-C4100X-48 "))
	a.set(entPhysicalSerialNum+".1001", text("FOC1"))
	a.set(entPhysicalMfgName+".1001", text("Cisco Systems, Inc."))
	a.set(entPhysicalModelName+".2001", text("another"))
	a.set(lldpLocChassisIDSubtype, number(4))
	a.set(lldpLocChassisID, text(mac1))
	a.set(lldpLocPortEntry+".2.2", number(5))
	a.set(lldpLocPortEntry+".3.2", text("Gi1/0/2"))
	a.set(lldpLocPortEntry+".4.2", text("GigabitEthernet1/0/2"))
	neighbour := func(key string, chassisType uint64, chassis string, portType uint64, port, desc, name string) {
		a.set(lldpRemEntry+".4."+key, number(chassisType))
		a.set(lldpRemEntry+".5."+key, text(chassis))
		a.set(lldpRemEntry+".6."+key, number(portType))
		a.set(lldpRemEntry+".7."+key, text(port))
		a.set(lldpRemEntry+".8."+key, text(desc))
		a.set(lldpRemEntry+".9."+key, text(name))
	}
	neighbour("0.2.1", 4, mac2, 5, "Ethernet3", "whatever", "sw-2")
	neighbour("500.2.7", 4, mac2, 3, mac2, "eth0", "ap")
	neighbour("9.44.1", 7, "local", 7, "12", strings.Repeat("x", 50), "bad\x00name")
	return a
}

func TestRead(t *testing.T) {
	now := time.Now()
	r, err := read(cisco(), 5, now)
	if err != nil {
		t.Fatal(err)
	}
	if r.Name != "sw-1.lan" || r.Description != "Cisco IOS Software" || r.Vendor != "Cisco" || r.Model != "WS-C4100X-48" ||
		r.Serial != "FOC1" || r.MAC != "02:00:00:00:00:01" || !r.LLDP || !r.StartedAt.Equal(now.Add(-time.Hour)) || len(r.Ports) != 3 {
		t.Errorf("%+v", r)
	}
	if p := r.Ports[1]; p.Name != "Gi1/0/1" || !p.Up || !p.Enabled || p.Speed != 1000 {
		t.Errorf("%+v", p)
	}
	want := []inventory.Sighting{
		{DeviceID: 5, Port: "Gi1/0/2", Name: "sw-2", MAC: "02:00:00:00:00:02", FarPort: "Ethernet3"},
		{DeviceID: 5, Port: "", Name: "badname"},
		{DeviceID: 5, Port: "Gi1/0/2", Name: "ap", MAC: "02:00:00:00:00:02", FarPort: "eth0"},
	}
	for _, w := range want {
		if !slices.Contains(r.sightings, w) {
			t.Errorf("no %+v in %+v", w, r.sightings)
		}
	}
	for name, want := range map[string]string{"gi1/0/1": "Gi1/0/1", "GigabitEthernet1/0/2": "Gi1/0/2", "1/0/2": "Gi1/0/2", "1": "", "Te1/0/1": "", "": "", "Vlan1": "Vl1"} {
		got := ""
		if p := r.port(name); p != nil {
			got = p.Name
		}
		if got != want {
			t.Errorf("port %q: %q, want %q", name, got, want)
		}
	}
	if _, err := read(&agent{objects: map[string]Value{}}, 5, now); !errors.Is(err, errNotSNMP) {
		t.Error(err)
	}
}

func TestMeter(t *testing.T) {
	at, up := time.Now(), time.Hour
	var m meter
	step := func(after time.Duration, c counters) {
		at, up = at.Add(after), up+after
		m.add(at, up, c, 1000)
	}
	step(0, counters{1000, 1000})
	if !m.rated.IsZero() {
		t.Error("a rate after one reading")
	}
	step(10*time.Second, counters{1000 + 1_250_000, 1000})
	if m.in != 1_000_000 || m.out != 0 || !m.rated.Equal(at) {
		t.Errorf("%+v", m)
	}
	for name, change := range map[string]func(){
		"counters set back to zero": func() { step(10*time.Second, counters{5, 5}) },
		"restart":                   func() { up = 0; step(10*time.Second, counters{9e9, 9e9}) },
		"impossible jump":           func() { step(10*time.Second, counters{1 << 60, 1 << 60}) },
		"long silence":              func() { step(time.Hour, counters{1 << 60, 1 << 60}) },
	} {
		m = meter{}
		step(0, counters{1e9, 1e9})
		step(10*time.Second, counters{1e9 + 10, 1e9})
		last := m.rated
		if change(); m.rated.Equal(at) {
			t.Errorf("%s: %+v, rated at %v before", name, m, last)
		}
	}
}

// lab is a network of fake devices, at 10.0.0.<id>.
type lab struct {
	found   func(context.Context)
	mu      sync.Mutex
	survey  store.Survey
	agents  map[int64]*agent
	samples []store.TrafficSample
	shown   *Traffic
	silent  map[int64]bool
}

func (l *lab) Survey(context.Context) (store.Survey, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.survey, nil
}

func (l *lab) RecordTraffic(_ context.Context, list []store.TrafficSample) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.samples = append(l.samples, list...)
	return nil
}

func (l *lab) dial(ctx context.Context, to netip.Addr, _ string) (Session, error) {
	l.mu.Lock()
	a := l.agents[int64(to.As4()[3])]
	l.mu.Unlock()
	if a == nil { // never answers
		<-ctx.Done()
		return nil, ctx.Err()
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.dials++
	return a, a.fail
}

func newLab(devices int64) *lab {
	l := &lab{agents: map[int64]*agent{}, silent: map[int64]bool{}, survey: store.Survey{EventID: 1}}
	for i := int64(1); i <= devices; i++ {
		d := store.Device{ID: i}
		d.Name = "sw-" + string(rune('0'+i))
		l.survey.Devices = append(l.survey.Devices, d)
		l.survey.Targets = append(l.survey.Targets, store.SurveyTarget{DeviceID: i, Address: netip.AddrFrom4([4]byte{10, 0, 0, byte(i)}), Community: "c"})
	}
	return l
}

func (l *lab) run(t *testing.T, fn func(*Surveyor)) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		s := NewSurveyor(l, l.dial, func(id int64) bool { l.mu.Lock(); defer l.mu.Unlock(); return !l.silent[id] },
			func(x *Traffic) { l.mu.Lock(); defer l.mu.Unlock(); l.shown = x })
		s.Found = l.found
		done := make(chan struct{})
		go func() { defer close(done); s.Run(ctx) }()
		fn(s)
		cancel()
		<-done
	})
}

func (l *lab) rate(link int64) (Rate, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.shown == nil {
		return Rate{}, false
	}
	r, ok := l.shown.Links[link]
	return r, ok
}

// The first readings make one comparison, and nothing new makes none.
func TestFound(t *testing.T) {
	l := newLab(3)
	l.agents[1], l.agents[2], l.agents[3] = cisco(), cisco(), cisco()
	var calls atomic.Int32
	l.found = func(context.Context) { calls.Add(1) }
	l.run(t, func(s *Surveyor) {
		time.Sleep(time.Minute)
		if n := calls.Load(); n != 1 {
			t.Errorf("%d after the first readings", n)
		}
		time.Sleep(2 * time.Minute)
		if n := calls.Load(); n != 1 {
			t.Errorf("%d with nothing new", n)
		}
		s.Refresh()
		time.Sleep(10 * time.Second)
		if n := calls.Load(); n != 2 {
			t.Errorf("%d after a change", n)
		}
	})
}

func TestTrafficOfALink(t *testing.T) {
	l := newLab(2)
	l.agents[1], l.agents[2] = cisco(), cisco()
	// Without a port, LLDP tells where it is: sw-1 sees sw-2 on its port 2.
	l.survey.Links = []inventory.Link{{ID: 7, Cable: inventory.Cable{A: inventory.End{DeviceID: 1}, B: inventory.End{DeviceID: 2}}}}
	l.run(t, func(s *Surveyor) {
		start := time.Now()
		stop := make(chan struct{})
		go func() { // 80 Mb/s out, 8 Mb/s in
			for {
				select {
				case <-stop:
					return
				case <-time.After(100 * time.Millisecond):
					n := uint64(time.Since(start).Milliseconds())
					l.agents[1].set(ifHCOutOctets+".10102", number(n*10_000))
					l.agents[1].set(ifHCInOctets+".10102", number(n*1000))
				}
			}
		}()
		time.Sleep(3 * time.Minute)
		near := func(got, want int64) bool { return got > want*98/100 && got < want*102/100 }
		if r, ok := l.rate(7); !ok || !near(r.AB, 80_000_000) || !near(r.BA, 8_000_000) || r.Speed != 1000 {
			t.Errorf("%+v", r)
		}
		time.Sleep(12 * time.Minute)
		l.mu.Lock()
		if len(l.samples) < 2 || !near(l.samples[1].AB, 80_000_000) || !near(l.samples[1].PeakBA, 8_000_000) || l.samples[1].LinkID != 7 {
			t.Errorf("%+v", l.samples)
		}
		l.mu.Unlock()
		// The rate goes away with the answers: an old one never passes for current.
		l.agents[1].mu.Lock()
		l.agents[1].fail = errors.New("timeout, community c")
		l.agents[1].mu.Unlock()
		time.Sleep(3 * time.Minute)
		if r, ok := l.rate(7); ok {
			t.Errorf("still %+v", r)
		}
		d := s.Details(1)
		if d.Error == "" || strings.Contains(d.Error, "community c") || d.Reading == nil {
			t.Errorf("%+v", d)
		}
		close(stop)
		synctest.Wait()
		time.Sleep(time.Second)
	})
}

// When the device that was read stops answering, the other end goes on.
func TestTrafficFromTheOtherEnd(t *testing.T) {
	l := newLab(2)
	l.agents[1], l.agents[2] = cisco(), cisco()
	l.survey.Links = []inventory.Link{{ID: 7, Cable: inventory.Cable{A: inventory.End{DeviceID: 1, Port: "Gi1/0/2"}, B: inventory.End{DeviceID: 2, Port: "Gi1/0/2"}}}}
	l.run(t, func(*Surveyor) {
		time.Sleep(3 * time.Minute)
		if r, ok := l.rate(7); !ok || r.By != 1 {
			t.Errorf("%+v", r)
		}
		for i := int64(1); i <= 2; i++ {
			l.agents[i].mu.Lock()
			l.agents[i].fail = errors.New("timeout")
			l.agents[i].mu.Unlock()
			time.Sleep(4 * time.Minute)
			if r, ok := l.rate(7); ok != (i == 1) || ok && r.By != 2 {
				t.Errorf("%d silent: %+v", i, r)
			}
		}
	})
}

// A device that never answers delays nobody, and one that is down is left alone.
func TestSlowDevices(t *testing.T) {
	l := newLab(9)
	l.agents[9] = cisco()
	l.agents[8] = cisco()
	l.silent[8] = true
	l.run(t, func(s *Surveyor) {
		time.Sleep(3 * time.Second)
		if d := s.Details(9); d == nil || d.Reading == nil {
			t.Errorf("%+v", d)
		}
		if l.agents[8].dials != 0 {
			t.Error("a silent device is asked")
		}
		time.Sleep(time.Minute)
		if d := s.Details(1); d.Error == "" {
			t.Errorf("%+v", d)
		}
		got := s.Discover(inventory.Network{})
		if got.Asked != 9 || got.Read != 1 || got.Waiting != 1 || len(got.Failing) != 7 {
			t.Errorf("%+v", got)
		}
		// Back, it is read soon after.
		l.mu.Lock()
		l.silent[8] = false
		l.mu.Unlock()
		time.Sleep(30 * time.Second)
		if d := s.Details(8); d.Reading == nil {
			t.Errorf("%+v", d)
		}
		// Gone from the event.
		l.mu.Lock()
		l.survey.Targets = l.survey.Targets[:3]
		l.mu.Unlock()
		s.Refresh()
		time.Sleep(time.Second)
		if s.Details(9) != nil {
			t.Error("still there")
		}
	})
}
