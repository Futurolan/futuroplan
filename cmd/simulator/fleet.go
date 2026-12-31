package main

import (
	"encoding/csv"
	"fmt"
	"io"
	"maps"
	"math/rand/v2"
	"net/netip"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

type device struct {
	name, kind, role, vendor, model string
	tier                            tier
	ip                              netip.Addr // not valid when unknown
	uplinks                         []*device
	links                           []*device // both ways
	known                           bool      // its links were typed in the application
	root                            bool      // typed too: the server is connected to it

	// Changed by the scenarios.
	off      bool
	bootedAt time.Time // silent until then
	loss     int       // percentage of lost packets
	mute     bool      // answers to ping, but not to SNMP
	load     int       // percentage of use of its links, 0 for the usual one

	mac       string // empty: made from the name
	startedAt time.Time
	ports     []*port
	seats     map[string]string // the port facing each neighbour, by name
	objects   []object          // the answers to SNMP
	builtAt   time.Time
}

// fleet is the simulated network.
type fleet struct {
	mu      sync.Mutex
	devices []*device
	byIP    map[netip.Addr][]*device // several when an address was typed twice
	byName  map[string]*device
	roots   []*device // where the monitoring server is connected
	now     func() time.Time
	percent func() int // random, from 0 to 99
	// community is the only one accepted, empty for any.
	community string
	// typed are the cables told by the application. One that is deleted there
	// stays plugged here: only LLDP can tell.
	typed  map[[2]string][]typedCable
	forget bool // when it tells them again
	// moved gives, by name, what some devices were plugged on instead.
	moved map[string]string
}

func newFleet() *fleet {
	return &fleet{now: time.Now, percent: func() int { return rand.IntN(100) }} // #nosec G404 -- not a secret
}

// fictional is a network of 500 devices with the naming and proportions of a
// real one. SIM_HALVES=2 doubles it, for the load test: the second half is
// numbered from 501, on its own subnets.
func fictional() *fleet {
	halves, err := strconv.Atoi(os.Getenv("SIM_HALVES"))
	if err != nil {
		halves = 1
	}
	return fictionalOf(min(max(halves, 1), 2))
}

func fictionalOf(halves int) *fleet {
	var devices []*device
	half := 0
	series := func(count, first int, format, kind, role string, t tier, vendor, model string, subnet int) {
		first, subnet = first+500*half, subnet+100*half
		for i := range count {
			// 200 addresses per /24, away from .0 and .255.
			host := 1 + i%200
			devices = append(devices, &device{
				name: fmt.Sprintf(format, first+i), kind: kind, role: role, tier: t, vendor: vendor, model: model,
				ip: netip.AddrFrom4([4]byte{10, 213, byte(subnet + i/200), byte(host)}), // #nosec G115 -- small constants
			})
			if kind == "borne wifi" {
				n := len(devices) - 1
				devices[n].mac = fmt.Sprintf("02:00:00:00:%02x:%02x", n>>8, n&0xff) // locally administered: fictional
			}
		}
	}
	for ; half < halves; half++ {
		series(2, 1, "sw-6400qr-%03d", "switch", "cœur", core, "Arista", "6400QR", 1)
		series(16, 1, "sw-6400sr-distri-%03d", "switch", "distribution", distribution, "Arista", "6400SR", 2)
		series(290, 1, "sw-5200tx-%03d", "switch", "accès", access, "Arista", "5200TX", 3)
		series(4, 451, "sw-5200tx-srv-%03d", "switch", "serveurs", servers, "Arista", "5200TX", 5)
		series(20, 1, "sw-4100x-poe-%03d", "switch", "accès PoE", accessPoE, "Cisco", "4100X", 6)
		series(10, 101, "sw-2000-poe-%03d", "switch", "accès PoE", accessPoE, "Cisco", "2000", 7)
		series(125, 1, "BORNE-%03d", "borne wifi", "", powered, "Aruba", "AP-305", 10)
		series(2, 1, "EventWLC-%02d", "contrôleur wifi", "", central, "Aruba", "9004", 11)
		series(29, 1, "TV-%03d", "TV", "", other, "Samsung", "QE55", 20)
		series(1, 1, "fw-nord-%02d", "firewall", "", central, "Fortinet", "60F", 30)
		series(1, 1, "fw-sud-%02d", "firewall", "", central, "Fortinet", "60F", 31)
	}
	f := newFleet()
	f.community = fictionalCommunity
	f.replace(devices, nil)
	return f
}

// replace changes the devices. Those already known, by name, stay as the
// scenarios left them. typed are the links of the application.
func (f *fleet) replace(devices []*device, typed []typedCable) {
	f.mu.Lock()
	defer f.mu.Unlock()
	byIP, byName := map[netip.Addr][]*device{}, map[string]*device{}
	for _, d := range devices {
		key := strings.ToLower(d.name)
		if old := f.byName[key]; old != nil {
			d.off, d.bootedAt, d.loss, d.mute, d.load, d.startedAt = old.off, old.bootedAt, old.loss, old.mute, old.load, old.startedAt
		} else if d.startedAt.IsZero() {
			// Some time ago, always the same for the same device.
			d.startedAt = f.now().Add(-time.Hour - time.Duration(hash(d.name)%uint64(72*time.Hour))) // #nosec G115 -- small
		}
		byName[key] = d
		if d.ip.IsValid() {
			byIP[d.ip] = append(byIP[d.ip], d)
		}
	}
	var pairs [][2]*device
	var cables []*cable
	covered := map[[2]*device]bool{}
	for _, c := range typed {
		if a, b := byName[strings.ToLower(c.A)], byName[strings.ToLower(c.B)]; a != nil && b != nil {
			pairs = append(pairs, [2]*device{a, b})
			cables = append(cables, &cable{a, b, c.PortA, c.PortB})
			covered[[2]*device{a, b}], covered[[2]*device{b, a}] = true, true
		}
	}
	before := f.byName
	f.devices, f.byIP, f.byName, f.roots = devices, byIP, byName, wire(devices, pairs)
	for _, d := range devices {
		for _, n := range d.links {
			if pair := [2]*device{d, n}; !covered[pair] {
				cables = append(cables, &cable{a: d, b: n})
				covered[pair], covered[[2]*device{n, d}] = true, true
			}
		}
	}
	f.plug(cables, before)
}

// follow takes the devices and the links of the application.
func (f *fleet) follow(devices []*device, typed []typedCable) {
	f.mu.Lock()
	told := map[[2]string][]typedCable{}
	for _, c := range typed {
		told[c.pair()] = append(told[c.pair()], c)
	}
	if f.typed == nil || f.forget {
		f.forget = false
		f.typed = map[[2]string][]typedCable{}
	}
	maps.Copy(f.typed, told)
	list := f.cables(devices)
	f.mu.Unlock()
	f.replace(devices, list)
}

func (c typedCable) pair() [2]string {
	a, b := strings.ToLower(c.A), strings.ToLower(c.B)
	return [2]string{min(a, b), max(a, b)}
}

// cables lists those told, and those moved. Must be called with mu held.
func (f *fleet) cables(devices []*device) (out []typedCable) {
	rank := map[string]int{}
	for _, d := range devices {
		rank[strings.ToLower(d.name)] = ranks[d.tier]
	}
	for _, pair := range slices.SortedFunc(maps.Keys(f.typed), func(a, b [2]string) int { return slices.Compare(a[:], b[:]) }) {
		left := func(a, b string) bool { return f.moved[a] != "" && rank[b] < rank[a] }
		if !left(pair[0], pair[1]) && !left(pair[1], pair[0]) {
			out = append(out, f.typed[pair]...)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(f.moved)) {
		out = append(out, typedCable{A: name, B: f.moved[name]})
	}
	return out
}

// rewire plugs a device on another one, instead of what is above it.
func (f *fleet) rewire(name, to string) error {
	f.mu.Lock()
	a, b := f.byName[strings.ToLower(name)], f.byName[strings.ToLower(to)]
	var err error
	switch {
	case a == nil:
		err = fmt.Errorf("équipement inconnu : %q", name)
	case b == nil:
		err = fmt.Errorf("équipement inconnu : %q", to)
	case ranks[b.tier] >= ranks[a.tier]:
		err = fmt.Errorf("%s ne peut pas être au-dessus de %s", b.name, a.name)
	}
	if err != nil {
		f.mu.Unlock()
		return err
	}
	if f.moved == nil {
		f.moved = map[string]string{}
	}
	f.moved[strings.ToLower(name)] = strings.ToLower(to)
	f.mu.Unlock()
	f.again()
	return nil
}

// again connects the same devices after a change of the cables.
func (f *fleet) again() {
	f.mu.Lock()
	devices := make([]*device, len(f.devices))
	for i, d := range f.devices {
		n := *d
		n.links, n.uplinks, n.known = nil, nil, false
		devices[i] = &n
	}
	list := f.cables(devices)
	f.mu.Unlock()
	f.replace(devices, list)
}

func (d *device) running(now time.Time) bool { return !d.off && !now.Before(d.bootedAt) }

// reachable returns the running devices with a working path to the server.
func (f *fleet) reachable() map[*device]bool {
	now := f.now()
	seen := map[*device]bool{}
	var queue []*device
	visit := func(list []*device) {
		for _, d := range list {
			if !seen[d] && d.running(now) {
				seen[d] = true
				queue = append(queue, d)
			}
		}
	}
	visit(f.roots)
	for len(queue) > 0 {
		d := queue[0]
		queue = queue[1:]
		visit(d.links)
	}
	return seen
}

func (f *fleet) has(ip netip.Addr) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.byIP[ip] != nil
}

// answers tells whether one ping sent to this address gets a reply.
func (f *fleet) answers(ip netip.Addr) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	found := f.byIP[ip]
	if found == nil {
		return false
	}
	up := f.reachable()
	for _, d := range found {
		if up[d] && f.percent() >= d.loss {
			return true
		}
	}
	return false
}

// apply changes some devices: one name, a pattern such as "BORNE-*", or "all".
func (f *fleet) apply(name string, change func(*device)) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	pattern := strings.ToLower(name)
	if pattern == "all" {
		pattern = "*"
	}
	if d := f.byName[pattern]; d != nil {
		change(d)
		return nil
	}
	found := false
	for key, d := range f.byName {
		ok, err := path.Match(pattern, key)
		if err != nil {
			return fmt.Errorf("nom invalide : %q", name)
		}
		if ok {
			change(d)
			found = true
		}
	}
	if !found && pattern != "*" {
		return fmt.Errorf("équipement inconnu : %q", name)
	}
	return nil
}

func (f *fleet) power(name string, on bool) error {
	now := f.now()
	return f.apply(name, func(d *device) {
		if on && !d.running(now) {
			d.startedAt = now
		}
		d.off, d.bootedAt = !on, time.Time{}
	})
}

func (f *fleet) reboot(name string, duration time.Duration) error {
	until := f.now().Add(duration)
	return f.apply(name, func(d *device) { d.off, d.bootedAt, d.startedAt = false, until, until })
}

func (f *fleet) lose(name string, percent int) error {
	if percent < 0 || percent > 100 {
		return fmt.Errorf("pourcentage invalide : %d", percent)
	}
	return f.apply(name, func(d *device) { d.loss = percent })
}

// use sets the traffic of all the links of a device, 0 for the usual one.
func (f *fleet) use(name string, percent int) error {
	if percent < 0 || percent > 100 {
		return fmt.Errorf("pourcentage invalide : %d", percent)
	}
	return f.apply(name, func(d *device) { d.load = percent })
}

func (f *fleet) silenceSNMP(name string, silent bool) error {
	return f.apply(name, func(d *device) { d.mute = silent })
}

func (f *fleet) reset() error {
	f.mu.Lock()
	rewired := len(f.moved) > 0
	f.moved, f.forget = nil, true
	f.mu.Unlock()
	if rewired {
		f.again()
	}
	now := f.now()
	return f.apply("all", func(d *device) {
		if !d.running(now) {
			d.startedAt = now
		}
		d.off, d.bootedAt, d.loss, d.mute, d.load = false, time.Time{}, 0, false, 0
	})
}

// status describes what is not normal.
func (f *fleet) status(w io.Writer) {
	f.mu.Lock()
	defer f.mu.Unlock()
	now := f.now()
	up := f.reachable()
	behind, noAddress := 0, 0
	for _, d := range f.devices {
		if !d.ip.IsValid() {
			noAddress++
		}
		switch {
		case d.off:
			_, _ = fmt.Fprintf(w, "%-24s éteint\n", d.name)
		case !d.running(now):
			_, _ = fmt.Fprintf(w, "%-24s redémarre, encore %d s\n", d.name, int(d.bootedAt.Sub(now).Seconds())+1)
		case !up[d]:
			behind++
		case d.loss > 0:
			_, _ = fmt.Fprintf(w, "%-24s perd %d %% des paquets\n", d.name, d.loss)
		}
		if d.mute {
			_, _ = fmt.Fprintf(w, "%-24s ne répond pas en SNMP\n", d.name)
		}
		if d.load > 0 {
			_, _ = fmt.Fprintf(w, "%-24s liens chargés à %d %%\n", d.name, d.load)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(f.moved)) {
		_, _ = fmt.Fprintf(w, "%-24s rebranché sur %s\n", name, f.moved[name])
	}
	_, _ = fmt.Fprintf(w, "%d équipements : %d joignables, %d muets car leur amont est coupé\n", len(f.devices), len(up), behind)
	if noAddress > 0 {
		_, _ = fmt.Fprintf(w, "dont %d sans adresse IPv4, qui ne répondent donc jamais\n", noAddress)
	}
}

// writeLinks tells what each device is connected to.
func (f *fleet) writeLinks(w io.Writer) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, d := range f.devices {
		var names []string
		if slices.Contains(f.roots, d) {
			names = append(names, "(directement relié au serveur)")
		}
		// Those above it only, unless its links were typed.
		near := d.uplinks
		if d.known {
			near = d.links
		}
		for _, u := range near {
			names = append(names, u.name)
		}
		if d.known {
			names[len(names)-1] += " (liens saisis)"
		}
		_, _ = fmt.Fprintf(w, "%-24s → %s\n", d.name, strings.Join(names, ", "))
	}
}

// writeCables lists the links, in the format of their import.
func (f *fleet) writeCables(w io.Writer) error {
	out := csv.NewWriter(w)
	if err := out.Write([]string{"equipement", "relie a"}); err != nil {
		return err
	}
	written := map[*device]bool{}
	for _, d := range f.devices {
		written[d] = true
		for _, n := range d.links {
			if !written[n] {
				if err := out.Write([]string{n.name, d.name}); err != nil {
					return err
				}
			}
		}
	}
	out.Flush()
	return out.Error()
}

// writeCSV lists the fleet in the format of the inventory import.
func (f *fleet) writeCSV(w io.Writer) error {
	out := csv.NewWriter(w)
	if err := out.Write([]string{"name", "type", "role", "vendor", "model", "mac", "ip"}); err != nil {
		return err
	}
	for _, d := range f.devices {
		if err := out.Write([]string{d.name, d.kind, d.role, d.vendor, d.model, d.mac, d.ip.String()}); err != nil {
			return err
		}
	}
	out.Flush()
	return out.Error()
}
