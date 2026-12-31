package main

import (
	"cmp"
	"encoding/binary"
	"fmt"
	"hash/fnv"
	"math"
	"net/netip"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/Futurolan/futuroplan/internal/inventory"
)

// Every device but the simplest ones also answers to SNMP, with the tables that
// a real one of its maker would have.

const (
	fictionalCommunity = "public"
	// treeLife avoids building the tables of a device again for each request of
	// the same reading.
	treeLife = time.Second
	// answerMost keeps an answer in one packet.
	answerMost = 1400
)

// cable is one link between two devices, with its ports when they were typed.
type cable struct {
	a, b         *device
	portA, portB string
}

// port is an interface of a simulated device.
type port struct {
	index, lldp uint32
	name, long  string // Gi1/0/1 and GigabitEthernet1/0/1
	kind        uint64 // ifType
	speed       uint64 // Mb/s
	uplink      bool

	cable *cable
	far   *device
	// Bytes, since the device started.
	in, out float64
	at      time.Time
}

func hash(s string) uint64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte(strings.ToLower(s)))
	return h.Sum64()
}

// address is the MAC of the device: that of the inventory, or a fictional one.
func (d *device) address() []byte {
	if d.mac != "" {
		out := make([]byte, 0, 6)
		for p := range strings.SplitSeq(d.mac, ":") {
			var b byte
			_, _ = fmt.Sscanf(p, "%02x", &b)
			out = append(out, b)
		}
		return out
	}
	h := hash(d.name)
	return []byte{2, 1, byte(h >> 24), byte(h >> 16), byte(h >> 8), byte(h)} // #nosec G115 -- 8 bits each
}

func (d *device) cisco() bool {
	return strings.Contains(strings.ToLower(d.vendor+" "+d.model), "cisco") || d.vendor == "" && d.tier == accessPoE
}

func (d *device) speaksSNMP() bool { return d.tier != other && !d.mute }

// speaksLLDP: neither the TV, nor the cameras, nor the firewalls.
func (d *device) speaksLLDP() bool {
	return d.tier != other && !strings.Contains(d.kind, "camera") && !strings.Contains(d.kind, "firewall")
}

// ports lists the interfaces of the device, without what they are connected to.
func (d *device) newPorts() (out []*port) {
	add := func(count int, format, long string, index, lldp uint32, speed uint64, uplink bool) {
		for i := range uint32(count) { // #nosec G115 -- small constants
			out = append(out, &port{index: index + i, lldp: lldp + i, name: fmt.Sprintf(format, i+1), long: fmt.Sprintf(long, i+1), kind: 6, speed: speed, uplink: uplink})
		}
	}
	switch {
	case d.tier == powered || d.tier == other:
		add(1, "eth%d", "eth%d", 1, 1, 1000, false)
		out[0].name, out[0].long = "eth0", "eth0"
	case d.tier == central:
		add(4, "ix%d", "ix%d", 1, 1, 10_000, false)
	case d.cisco():
		// As on a real one, the numbers of LLDP are not those of the interfaces.
		add(48, "Gi1/0/%d", "GigabitEthernet1/0/%d", 10101, 1, 1000, false)
		add(2, "Te1/0/%d", "TenGigabitEthernet1/0/%d", 10149, 49, 10_000, true)
	case d.tier == core:
		add(36, "Ethernet%d/1", "Ethernet%d/1", 1001, 1001, 40_000, false)
	default:
		add(48, "Ethernet%d", "Ethernet%d", 1, 1, 10_000, false)
		add(6, "Ethernet%d", "Ethernet%d", 49001, 49001, 40_000, true)
		for i, p := range out[48:] {
			p.name = fmt.Sprintf("Ethernet%d/1", 49+i)
			p.long, p.index = p.name, uint32(49001+1000*i) // #nosec G115 -- small constants
			p.lldp = p.index
		}
	}
	return out
}

// plug gives a port to each cable. Those typed in the application win, then
// those that the same cable had before, so that nothing moves without a reason.
func (f *fleet) plug(cables []*cable, before map[string]*device) {
	for _, d := range f.devices {
		d.ports = d.newPorts()
		if old := before[strings.ToLower(d.name)]; old != nil && len(old.ports) > 0 {
			d.seats = old.seats
			for _, p := range d.ports {
				if q := old.find(p.name); q != nil {
					p.in, p.out, p.at = q.in, q.out, q.at
				}
			}
		}
		if d.seats == nil {
			d.seats = map[string]string{}
		}
	}
	seat := func(c *cable, d, far *device, p *port) {
		p.cable, p.far = c, far
		d.seats[strings.ToLower(far.name)] = p.name
	}
	ends := func(fn func(c *cable, d, far *device, typed string)) {
		for _, c := range cables {
			fn(c, c.a, c.b, c.portA)
			fn(c, c.b, c.a, c.portB)
		}
	}
	ends(func(c *cable, d, far *device, typed string) {
		if typed == "" {
			return
		}
		p := d.find(typed)
		if p == nil { // a name that this model does not have
			n := uint32(90_000 + len(d.ports)) // #nosec G115 -- small
			p = &port{index: n, lldp: n, name: typed, long: typed, kind: 6, speed: 1000}
			d.ports = append(d.ports, p)
		}
		if p.far == nil {
			seat(c, d, far, p)
		}
	})
	plugged := func(c *cable, d *device) bool {
		return slices.ContainsFunc(d.ports, func(p *port) bool { return p.cable == c })
	}
	ends(func(c *cable, d, far *device, typed string) {
		if p := d.find(d.seats[strings.ToLower(far.name)]); typed == "" && p != nil && p.far == nil && !plugged(c, d) {
			seat(c, d, far, p)
		}
	})
	ends(func(c *cable, d, far *device, typed string) {
		if typed != "" || plugged(c, d) {
			return
		}
		up := ranks[far.tier] < ranks[d.tier]
		for _, wanted := range []bool{up, !up} {
			for _, p := range d.ports {
				if p.far == nil && p.uplink == wanted {
					seat(c, d, far, p)
					return
				}
			}
		}
	})
}

func (d *device) find(name string) *port {
	if name == "" {
		return nil
	}
	for _, p := range d.ports {
		if strings.EqualFold(p.name, name) {
			return p
		}
	}
	for _, p := range d.ports {
		if inventory.SamePort(p.name, name) || inventory.SamePort(p.long, name) {
			return p
		}
	}
	return nil
}

// load is the part of a link that is used, from a to b then from b to a.
func (c *cable) load(now time.Time) (ab, ba float64) {
	if forced := max(c.a.load, c.b.load); forced > 0 {
		return float64(forced) / 100, float64(forced) / 200
	}
	h := hash(c.a.name + " " + c.b.name)
	// A few percent, going slowly up and down.
	wave := 1 + 0.6*math.Sin(2*math.Pi*float64(now.Unix()%3600)/3600+float64(h%628)/100)
	big := (0.03 + float64(h%100)/600) * wave
	small := big * (0.1 + float64(h>>8%100)/300)
	if ranks[c.a.tier] > ranks[c.b.tier] { // much more goes down than up
		return small, big
	}
	return big, small
}

// negotiated is the speed of the slowest end, that both of them announce.
func (p *port) negotiated() uint64 {
	speed := p.speed
	if p.far != nil {
		for _, q := range p.far.ports {
			if q.cable == p.cable {
				speed = min(speed, q.speed)
			}
		}
	}
	return speed
}

// flow makes the counters advance until now.
func (p *port) flow(d *device, now time.Time) {
	from := p.at
	if from.Before(d.startedAt) {
		p.in, p.out, from = 0, 0, d.startedAt
	}
	p.at = now
	if p.far == nil || !p.far.running(now) || now.Before(from) {
		return
	}
	bytes := float64(p.negotiated()) * 1e6 / 8 * now.Sub(from).Seconds()
	ab, ba := p.cable.load(now)
	if p.cable.a != d {
		ab, ba = ba, ab
	}
	p.out += ab * bytes
	p.in += ba * bytes
}

type object struct {
	oid   oid
	value []byte
}

// tree lists all that the device can answer, in order. Must be called with the
// mutex of the fleet held.
func (d *device) tree(now time.Time) []object {
	if d.objects != nil && now.Sub(d.builtAt) < treeLife && !now.Before(d.builtAt) {
		return d.objects
	}
	var out []object
	add := func(value []byte, root oid, index ...uint32) {
		out = append(out, object{append(slices.Clone(root), index...), value})
	}
	text := func(s string) []byte { return wrap(berOctets, []byte(s)) }
	number := func(v uint64) []byte { return berNumber(berInteger, v) }

	enterprise, maker, software := uint32(30065), "Arista", "Arista Networks EOS version 4.28.3M running on an Arista Networks DCS-"+d.model
	switch {
	case d.cisco():
		enterprise, maker, software = 9, "Cisco", "Cisco IOS Software, C4100X Software (C4100X-UNIVERSAL-M), Version 15.2(7)E7"
	case d.tier == central, d.tier == powered:
		enterprise, maker, software = 8072, cmp.Or(d.vendor, "Generic"), "Linux "+d.name
	}
	add(text(software), oid{1, 3, 6, 1, 2, 1, 1, 1, 0})
	add(berOf(oid{1, 3, 6, 1, 4, 1, enterprise, 1, 1}), oid{1, 3, 6, 1, 2, 1, 1, 2, 0})
	add(berNumber(berTicks, uint64(now.Sub(d.startedAt).Milliseconds()/10)&math.MaxUint32), oid{1, 3, 6, 1, 2, 1, 1, 3, 0}) // #nosec G115 -- positive
	add(text(d.name+".lan.example"), oid{1, 3, 6, 1, 2, 1, 1, 5, 0})
	add(wrap(berOctets, d.address()), oid{1, 3, 6, 1, 2, 1, 17, 1, 1, 0})

	ifEntry, ifXEntry := oid{1, 3, 6, 1, 2, 1, 2, 2, 1}, oid{1, 3, 6, 1, 2, 1, 31, 1, 1, 1}
	all := d.ports
	if d.tier == core || d.tier == distribution || d.tier == access || d.tier == servers || d.tier == accessPoE {
		all = append(slices.Clone(all), &port{index: 999_001, name: "Vlan1", long: "Vlan1", kind: 53, speed: 1000})
	}
	for i, p := range all {
		p.flow(d, now)
		up := uint64(2)
		if p.kind != 6 || p.far != nil && p.far.running(now) {
			up = 1
		}
		mac := d.address()
		mac[4], mac[5] = mac[4]^0x80, mac[5]+byte(i+1) // #nosec G115 -- small
		alias := ""
		if p.uplink && p.far != nil {
			alias = "vers " + p.far.name
		}
		add(text(p.long), ifEntry, 2, p.index)
		add(number(p.kind), ifEntry, 3, p.index)
		add(wrap(berOctets, mac), ifEntry, 6, p.index)
		add(number(1), ifEntry, 7, p.index)
		add(number(up), ifEntry, 8, p.index)
		add(text(p.name), ifXEntry, 1, p.index)
		add(berNumber(berCounter64, uint64(p.in)), ifXEntry, 6, p.index)
		add(berNumber(berCounter64, uint64(p.out)), ifXEntry, 10, p.index)
		add(berNumber(berGauge, p.negotiated()), ifXEntry, 15, p.index)
		add(text(alias), ifXEntry, 18, p.index)
	}

	entity := oid{1, 3, 6, 1, 2, 1, 47, 1, 1, 1, 1}
	add(number(3), entity, 5, 1)
	add(text(fmt.Sprintf("SIM%08d", hash(d.name)%1e8)), entity, 11, 1)
	add(text(maker), entity, 12, 1)
	add(text(cmp.Or(d.model, "simulé")), entity, 13, 1)

	if d.speaksLLDP() {
		local, remote := oid{1, 0, 8802, 1, 1, 2, 1, 3}, oid{1, 0, 8802, 1, 1, 2, 1, 4, 1, 1}
		add(number(4), local, 1, 0)
		add(wrap(berOctets, d.address()), local, 2, 0)
		for _, p := range d.ports {
			add(number(5), local, 7, 1, 2, p.lldp)
			add(text(p.name), local, 7, 1, 3, p.lldp)
			add(text(p.long), local, 7, 1, 4, p.lldp)
			if p.far == nil || !p.far.speaksLLDP() || !p.far.running(now) {
				continue
			}
			for _, q := range p.far.ports {
				if q.cable != p.cable {
					continue
				}
				row := []uint32{0, p.lldp, 1}
				put := func(column uint32, value []byte) { add(value, remote, append([]uint32{column}, row...)...) }
				put(4, number(4))
				put(5, wrap(berOctets, p.far.address()))
				if p.far.tier == powered { // as Aruba does
					put(6, number(3))
					put(7, wrap(berOctets, p.far.address()))
				} else {
					put(6, number(5))
					put(7, text(q.name))
				}
				put(8, text(q.long))
				put(9, text(p.far.name))
				put(10, text(strings.TrimSpace(p.far.vendor+" "+p.far.model)))
			}
		}
	}
	slices.SortFunc(out, func(a, b object) int { return a.oid.compare(b.oid) })
	d.objects, d.builtAt = out, now
	return out
}

// snmp answers one request, or returns nil as a device does when it refuses.
func (f *fleet) snmp(to netip.Addr, request []byte) []byte {
	community, kind, id, first, second, asked, err := parseRequest(request)
	if err != nil {
		return nil
	}
	if !f.answers(to) {
		return nil
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.community != "" && f.community != community {
		return nil
	}
	now := f.now()
	var d *device
	for _, x := range f.byIP[to] {
		if x.running(now) && x.speaksSNMP() {
			d = x
			break
		}
	}
	if d == nil {
		return nil
	}
	tree := d.tree(now)
	var out []byte
	put := func(o oid, value []byte) bool {
		b := wrap(berSequence, berOf(o), value)
		if len(out) > 0 && len(out)+len(b) > answerMost-len(community)-60 {
			return false
		}
		out = append(out, b...)
		return true
	}
	next := func(o oid) (oid, []byte) {
		i, found := slices.BinarySearchFunc(tree, o, func(x object, o oid) int { return x.oid.compare(o) })
		if found {
			i++
		}
		if i == len(tree) {
			return o, []byte{endOfMibView, 0}
		}
		return tree[i].oid, tree[i].value
	}
	status := uint64(0)
	switch kind {
	case pduGet:
		for _, o := range asked {
			value := []byte{noSuchObject, 0}
			if i, found := slices.BinarySearchFunc(tree, o, func(x object, o oid) int { return x.oid.compare(o) }); found {
				value = tree[i].value
			}
			if !put(o, value) {
				out, status = nil, 1 // tooBig
				break
			}
		}
	case pduNext:
		for _, o := range asked {
			put(next(o))
		}
	case pduBulk:
		first = min(max(first, 0), len(asked))
		for _, o := range asked[:first] {
			put(next(o))
		}
		asked = asked[first:]
		full := false
		for range min(max(second, 0), 200) {
			for i := range asked {
				o, value := next(asked[i])
				if full = full || !put(o, value); full {
					break
				}
				asked[i] = o
			}
			if full || len(asked) == 0 {
				break
			}
		}
	default:
		return nil // a device answers an error to a change: nobody must ask for one here
	}
	return wrap(berSequence, berNumber(berInteger, 1), wrap(berOctets, []byte(community)),
		wrap(pduResponse, wrap(berInteger, id), berNumber(berInteger, status), berNumber(berInteger, 0), wrap(berSequence, out)))
}

func parseRequest(b []byte) (community string, kind byte, id []byte, first, second int, asked []oid, err error) {
	fail := func(e error) (string, byte, []byte, int, int, []oid, error) { return "", 0, nil, 0, 0, nil, e }
	b, _, err = expect(b, berSequence)
	if err != nil {
		return fail(err)
	}
	version, b, err := expect(b, berInteger)
	if err != nil || len(version) != 1 || version[0] != 1 {
		return fail(errBER) // v2c only
	}
	name, b, err := expect(b, berOctets)
	if err != nil {
		return fail(err)
	}
	kind, b, _, err = element(b)
	if err != nil {
		return fail(err)
	}
	if id, b, err = expect(b, berInteger); err != nil {
		return fail(err)
	}
	for _, to := range []*int{&first, &second} {
		var v []byte
		if v, b, err = expect(b, berInteger); err != nil {
			return fail(err)
		}
		if *to, err = integer(v); err != nil {
			return fail(err)
		}
	}
	list, _, err := expect(b, berSequence)
	if err != nil {
		return fail(err)
	}
	for len(list) > 0 {
		var item []byte
		if item, list, err = expect(list, berSequence); err != nil {
			return fail(err)
		}
		if item, _, err = expect(item, berOID); err != nil {
			return fail(err)
		}
		o, err := parseOID(item)
		if err != nil {
			return fail(err)
		}
		asked = append(asked, o)
	}
	return string(name), kind, id, first, second, asked, nil
}

// replySNMP answers a request received in a raw frame.
func (r *responder) replySNMP(in []byte) []byte {
	ip := in[14:]
	header, total := int(ip[0]&0x0f)*4, int(binary.BigEndian.Uint16(ip[2:]))
	if r.snmp == nil || total < header+8 {
		return nil
	}
	udp := ip[header:total]
	size := int(binary.BigEndian.Uint16(udp[4:]))
	if binary.BigEndian.Uint16(udp[2:]) != 161 || size < 8 || size > len(udp) {
		return nil
	}
	answer := r.snmp(netip.AddrFrom4([4]byte(ip[16:20])), udp[8:size])
	if answer == nil {
		return nil
	}
	out, body := r.packet(in, syscall.IPPROTO_UDP, 8+len(answer))
	copy(body, udp[2:4])
	copy(body[2:], udp[:2])
	binary.BigEndian.PutUint16(body[4:], uint16(len(body))) // #nosec G115 -- at most one packet
	copy(body[8:], answer)
	// The checksum also covers the addresses, the protocol and the size.
	pseudo := append(append([]byte{}, out[26:34]...), 0, syscall.IPPROTO_UDP, body[4], body[5])
	sum := checksum(append(pseudo, body...))
	if sum == 0 {
		sum = 0xffff
	}
	binary.BigEndian.PutUint16(body[6:], sum)
	return out
}
