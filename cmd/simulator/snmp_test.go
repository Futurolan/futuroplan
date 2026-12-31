package main

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"io"
	"maps"
	"net"
	"net/netip"
	"slices"
	"testing"
	"time"

	"github.com/Futurolan/futuroplan/internal/collector"
	"github.com/Futurolan/futuroplan/internal/inventory"
	"github.com/Futurolan/futuroplan/internal/store"
)

func TestBER(t *testing.T) {
	// Encodings given by X.690 and RFC 3416 examples of values.
	for want, got := range map[string][]byte{
		"06072b060102010101":     berOf(oid{1, 3, 6, 1, 2, 1, 1, 1}),
		"06062a864886f70d":       berOf(oid{1, 2, 840, 113549}),
		"020100":                 berNumber(berInteger, 0),
		"02020080":               berNumber(berInteger, 128),
		"460900ffffffffffffffff": berNumber(berCounter64, 1<<64-1),
	} {
		if hex.EncodeToString(got) != want {
			t.Errorf("%x, want %s", got, want)
		}
	}
	for _, o := range []oid{{1, 3, 6, 1, 2, 1, 31, 1, 1, 1, 6, 49001}, {1, 0, 8802, 1, 1, 2}, {1, 3, 4294967295}} {
		content, rest, err := expect(berOf(o), berOID)
		if err != nil || len(rest) != 0 {
			t.Fatal(err)
		}
		if back, err := parseOID(content); o[2] < 1<<31 && (err != nil || back.compare(o) != 0) {
			t.Errorf("%v became %v: %v", o, back, err)
		}
	}
}

func FuzzRequest(f *testing.F) {
	f.Add(wrap(berSequence, berNumber(berInteger, 1), wrap(berOctets, []byte("public")),
		wrap(pduGet, berNumber(berInteger, 7), berNumber(berInteger, 0), berNumber(berInteger, 0),
			wrap(berSequence, wrap(berSequence, berOf(oid{1, 3, 6, 1, 2, 1, 1, 1, 0}), []byte{berNull, 0})))))
	network := fictional()
	to := network.devices[0].ip
	f.Fuzz(func(_ *testing.T, b []byte) { network.snmp(to, b) })
}

// listen gives the device a real socket, and returns its port.
func listen(t *testing.T, f *fleet, ip netip.Addr) netip.AddrPort {
	c, err := net.ListenUDP("udp", net.UDPAddrFromAddrPort(netip.MustParseAddrPort("127.0.0.1:0")))
	must(t, err)
	t.Cleanup(func() { _ = c.Close() })
	go func() {
		buf := make([]byte, 65536)
		for {
			n, from, err := c.ReadFromUDPAddrPort(buf)
			if err != nil {
				return
			}
			if out := f.snmp(ip, buf[:n]); out != nil {
				if len(out) > 1472 {
					t.Errorf("answer of %d bytes: it would be cut into fragments", len(out))
				}
				_, _ = c.WriteToUDPAddrPort(out, from)
			}
		}
	}()
	return c.LocalAddr().(*net.UDPAddr).AddrPort()
}

type source struct{ survey store.Survey }

func (s source) Survey(context.Context) (store.Survey, error)             { return s.survey, nil }
func (source) RecordTraffic(context.Context, []store.TrafficSample) error { return nil }

// The application reads the simulated devices with its own library, and finds
// their cables again.
func TestApplicationReadsTheFleet(t *testing.T) {
	f := newFleet()
	f.community = "secret"
	list := []entry{
		{Name: "distri", Type: "switch", Icon: "distribution", IP: "10.0.0.1", Vendor: "Arista", Model: "6400SR"},
		{Name: "sw-5200tx-001", Type: "switch", Icon: "access", IP: "10.0.0.2", Vendor: "Arista", Model: "5200TX"},
		{Name: "sw-4100x-poe-001", Type: "switch", Icon: "access-poe", IP: "10.0.0.3"},
		{Name: "ap", Type: "ap", IP: "10.0.0.4", MAC: "02:00:00:00:00:09"},
		{Name: "new", Type: "ap", IP: "10.0.0.6"},
		{Name: "fw", Type: "firewall", IP: "10.0.0.5"},
	}
	f.replace(devicesOf(list), []typedCable{{A: "sw-5200tx-001", PortA: "Et7", B: "distri"}})
	must(t, f.silenceSNMP("fw", true))

	var survey store.Survey
	survey.EventID = 1
	ports := map[netip.Addr]netip.AddrPort{}
	var members []inventory.Member
	id := map[string]int64{}
	for i, x := range list {
		d := store.Device{ID: int64(i + 1)}
		d.Name, d.Type = x.Name, x.Type
		id[x.Name] = d.ID
		survey.Devices = append(survey.Devices, d)
		if x.Name != "new" {
			members = append(members, inventory.Member{Device: d.Device, InUse: true})
			members[len(members)-1].ID = d.ID
		}
		if x.Type != "ap" {
			ip := netip.MustParseAddr(x.IP)
			ports[ip] = listen(t, f, ip)
			survey.Targets = append(survey.Targets, store.SurveyTarget{DeviceID: d.ID, Address: ip, Community: "secret"})
		}
	}
	dial := func(ctx context.Context, to netip.Addr, community string) (collector.Session, error) {
		return collector.DialSNMPPort(ctx, ports[to], community)
	}
	s := collector.NewSurveyor(source{survey}, dial, func(int64) bool { return true }, func(*collector.Traffic) {})
	go s.Run(t.Context())
	var got collector.Discovery
	for range 150 {
		if got = s.Discover(inventory.Network{Members: members}); got.Waiting == 0 && got.Asked == 4 {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if got.Read != 3 || len(got.Failing) != 1 || got.Failing[0].DeviceID != id["fw"] {
		t.Fatalf("%+v", got)
	}
	var cables []string
	name := func(i int64) string { return list[i-1].Name }
	for _, l := range got.Links {
		cables = append(cables, name(l.A.DeviceID)+" "+l.A.Port+" - "+name(l.B.DeviceID)+" "+l.B.Port)
	}
	slices.Sort(cables)
	want := []string{
		"distri Ethernet1 - sw-5200tx-001 Ethernet7",
		"distri Ethernet2 - sw-4100x-poe-001 Te1/0/1",
		"sw-4100x-poe-001 Gi1/0/1 - ap eth0",
	}
	if !slices.Equal(cables, want) {
		t.Errorf("%q", cables)
	}
	if len(got.Strangers) != 1 || got.Strangers[0].Name != "new" || got.Strangers[0].Port != "Gi1/0/2" {
		t.Errorf("%+v", got.Strangers)
	}
	d := s.Details(id["sw-4100x-poe-001"])
	if d == nil || d.Reading == nil || d.Reading.Vendor != "Cisco" || len(d.Reading.Ports) != 51 || !d.Reading.LLDP {
		t.Errorf("%+v", d)
	}

	addr := netip.MustParseAddr(list[0].IP)
	if a, err := s.Test(t.Context(), addr, "secret"); err != nil || a.Name != "distri.lan.example" {
		t.Error(a, err)
	}
	if _, err := s.Test(t.Context(), addr, "wrong"); err == nil {
		t.Error("a wrong community is accepted")
	}
}

func TestCounters(t *testing.T) {
	f := newFleet()
	now := time.Now()
	f.now = func() time.Time { return now }
	f.replace(devicesOf([]entry{{Name: "a", Type: "switch", Icon: "distribution", IP: "10.0.0.1"}, {Name: "b", Type: "switch", Icon: "access", IP: "10.0.0.2"}}), nil)
	must(t, f.use("b", 80))
	b := f.byName["b"]
	var p *port
	read := func() float64 {
		b.tree(now)
		for _, q := range b.ports {
			if q.far != nil {
				p = q
			}
		}
		return p.in + p.out
	}
	first := read()
	now = now.Add(10 * time.Second)
	// 80 % of 10 Gb/s one way, 40 % the other way.
	if got := read() - first; got < 1.499e10 || got > 1.501e10 {
		t.Errorf("%g bytes", got)
	}
	last := read()
	must(t, f.power("a", false))
	now = now.Add(10 * time.Second)
	if read() != last {
		t.Error("traffic on a dead link")
	}
	must(t, f.reset())
	must(t, f.reboot("b", time.Second))
	now = now.Add(2 * time.Second)
	if read() >= last {
		t.Error("the counters survive a restart")
	}
}

func TestPortsStay(t *testing.T) {
	f := newFleet()
	list := []entry{{Name: "d", Type: "switch", Icon: "distribution", IP: "10.0.0.1"}, {Name: "a", Type: "switch", IP: "10.0.0.2"}, {Name: "b", Type: "switch", IP: "10.0.0.3"}}
	facing := func(name string) string {
		for _, p := range f.byName["d"].ports {
			if p.far != nil && p.far.name == name {
				return p.name
			}
		}
		return ""
	}
	f.replace(devicesOf(list), nil)
	a, b := facing("a"), facing("b")
	if a == "" || b == "" || a == b {
		t.Fatal(a, b)
	}
	f.replace(devicesOf(list), []typedCable{{A: "b", B: "d", PortB: b}})
	if facing("a") != a || facing("b") != b {
		t.Errorf("%s and %s became %s and %s", a, b, facing("a"), facing("b"))
	}
	f.replace(devicesOf(list[:2]), nil)
	f.replace(devicesOf([]entry{list[2], list[0], list[1]}), nil)
	if facing("a") != a {
		t.Error("a moved")
	}
}

func TestSNMPFrame(t *testing.T) {
	f := fictional()
	r := &responder{exists: f.has, answers: f.answers, snmp: f.snmp}
	to := f.devices[0].ip.As4()
	request := wrap(berSequence, berNumber(berInteger, 1), wrap(berOctets, []byte("public")),
		wrap(pduNext, berNumber(berInteger, 7), berNumber(berInteger, 0), berNumber(berInteger, 0),
			wrap(berSequence, wrap(berSequence, berOf(oid{1, 3, 6}), []byte{berNull, 0}))))
	in := make([]byte, 14+28+len(request))
	binary.BigEndian.PutUint16(in[12:], etherIPv4)
	ip := in[14:]
	ip[0], ip[8], ip[9] = 0x45, 64, 17
	binary.BigEndian.PutUint16(ip[2:], uint16(len(ip)))
	copy(ip[12:], []byte{10, 213, 255, 2})
	copy(ip[16:], to[:])
	binary.BigEndian.PutUint16(ip[20:], 40000)
	binary.BigEndian.PutUint16(ip[22:], 161)
	binary.BigEndian.PutUint16(ip[24:], uint16(8+len(request)))
	copy(ip[28:], request)
	out := r.reply(in)
	if out == nil {
		t.Fatal("no answer")
	}
	o := out[14:]
	if checksum(o[:20]) != 0 || string(o[12:16]) != string(to[:]) || binary.BigEndian.Uint16(o[20:]) != 161 || binary.BigEndian.Uint16(o[22:]) != 40000 {
		t.Errorf("% x", o[:28])
	}
	pseudo := append(append([]byte{}, o[12:20]...), 0, 17, o[24], o[25])
	if checksum(append(pseudo, o[20:]...)) != 0 {
		t.Error("wrong UDP checksum")
	}
	ip[23]++ // another port
	if r.reply(in) != nil {
		t.Error("another service answers")
	}
}

// The cables are those of the network: deleting a link does not unplug it.
func TestRewire(t *testing.T) {
	list := []entry{{Name: "d1", Type: "switch", Icon: "distribution", IP: "10.0.0.1"}, {Name: "d2", Type: "switch", Icon: "distribution", IP: "10.0.0.2"},
		{Name: "a", Type: "switch", Icon: "access", IP: "10.0.0.3"}}
	f := newFleet()
	above := func() (far, port string) {
		for _, p := range f.byName["a"].ports {
			if p.far != nil {
				far, port = far+p.far.name, port+p.name
			}
		}
		return far, port
	}
	f.follow(devicesOf(list), []typedCable{{A: "a", B: "d1"}})
	f.follow(devicesOf(list), nil) // the link is deleted
	far, port := above()
	if far != "d1" {
		t.Fatal(far)
	}
	must(t, f.execute(io.Discard, []string{"cable", "a", "d2"}))
	f.follow(devicesOf(list), []typedCable{{A: "a", B: "d1"}})
	if now, same := above(); now != "d2" || same != port {
		t.Error(now, same, port)
	}
	if f.rewire("d1", "a") == nil || f.rewire("x", "a") == nil {
		t.Error("impossible cable accepted")
	}
	must(t, f.reset())
	f.follow(devicesOf(list), []typedCable{{A: "a", B: "d1"}})
	if now, _ := above(); now != "d1" {
		t.Error(now)
	}
}

// Plugging one device elsewhere changes nothing for the others.
func TestRewireAlone(t *testing.T) {
	f := fictional()
	wires := func() map[string]string {
		out := map[string]string{}
		for _, d := range f.devices {
			for _, p := range d.ports {
				if p.far != nil && d.name != "BORNE-121" && p.far.name != "BORNE-121" {
					out[d.name+" "+p.name] = p.far.name
				}
			}
		}
		return out
	}
	before := wires()
	to := ""
	for _, d := range f.devices {
		if d.tier == accessPoE && !slices.Contains(f.byName["borne-121"].links, d) {
			to = d.name
		}
	}
	must(t, f.rewire("BORNE-121", to))
	after := wires()
	for port, far := range before {
		if after[port] != far {
			t.Errorf("%s: %s, then %q", port, far, after[port])
		}
	}
	must(t, f.reset())
	if !maps.Equal(before, wires()) {
		t.Error("not back to normal")
	}
}
