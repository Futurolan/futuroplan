package collector

import (
	"cmp"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/Futurolan/futuroplan/internal/inventory"
)

// Value is one object read by SNMP. Only one of the fields has a meaning,
// depending on the object.
type Value struct {
	OID    string // without a dot at the start
	Number uint64
	Text   []byte
	// Ref is the value of an object that designates another one.
	Ref string
}

// Session asks one device. It only reads: nothing here can change a device.
type Session interface {
	// Get leaves out the objects that the device does not have.
	Get(oids ...string) ([]Value, error)
	Walk(root string) ([]Value, error)
	Close()
}

// Dialer starts a session. Everything stops with ctx.
type Dialer func(ctx context.Context, to netip.Addr, community string) (Session, error)

// The objects read, all from standard MIBs.
const (
	// SNMPv2-MIB (RFC 3418)
	sysDescr    = "1.3.6.1.2.1.1.1.0"
	sysObjectID = "1.3.6.1.2.1.1.2.0"
	sysUpTime   = "1.3.6.1.2.1.1.3.0"
	sysName     = "1.3.6.1.2.1.1.5.0"

	// IF-MIB (RFC 2863)
	ifDescr       = "1.3.6.1.2.1.2.2.1.2"
	ifType        = "1.3.6.1.2.1.2.2.1.3"
	ifPhysAddress = "1.3.6.1.2.1.2.2.1.6"
	ifAdminStatus = "1.3.6.1.2.1.2.2.1.7"
	ifOperStatus  = "1.3.6.1.2.1.2.2.1.8"
	ifName        = "1.3.6.1.2.1.31.1.1.1.1"
	ifHCInOctets  = "1.3.6.1.2.1.31.1.1.1.6"
	ifHCOutOctets = "1.3.6.1.2.1.31.1.1.1.10"
	ifHighSpeed   = "1.3.6.1.2.1.31.1.1.1.15"
	ifAlias       = "1.3.6.1.2.1.31.1.1.1.18"

	// BRIDGE-MIB (RFC 4188)
	dot1dBaseBridgeAddress = "1.3.6.1.2.1.17.1.1.0"

	// ENTITY-MIB (RFC 6933)
	entPhysicalClass     = "1.3.6.1.2.1.47.1.1.1.1.5"
	entPhysicalSerialNum = "1.3.6.1.2.1.47.1.1.1.1.11"
	entPhysicalMfgName   = "1.3.6.1.2.1.47.1.1.1.1.12"
	entPhysicalModelName = "1.3.6.1.2.1.47.1.1.1.1.13"

	// LLDP-MIB (IEEE 802.1AB)
	lldpLocChassisIDSubtype = "1.0.8802.1.1.2.1.3.1.0"
	lldpLocChassisID        = "1.0.8802.1.1.2.1.3.2.0"
	lldpLocPortEntry        = "1.0.8802.1.1.2.1.3.7.1"
	lldpRemEntry            = "1.0.8802.1.1.2.1.4.1.1"
)

const (
	ethernet = 6 // ifType
	chassis  = 3 // entPhysicalClass
	// LLDP subtypes of identifiers.
	chassisMAC = 4
	portMAC    = 3
	portName   = 5
)

// vendors are the makers known by their IANA enterprise number.
var vendors = map[string]string{"9": "Cisco", "11": "HP", "6486": "Alcatel-Lucent", "14823": "Aruba", "30065": "Arista"}

// Port is an interface of a device.
type Port struct {
	index       int
	kind        int
	mac         string
	description string // ifDescr, when it is not the name

	Name  string `json:"name"`
	Alias string `json:"alias"` // what the administrator of the switch wrote
	// Enabled is false when it was shut down in the configuration.
	Enabled bool `json:"enabled"`
	Up      bool `json:"up"`
	// Speed is in Mb/s, 0 when unknown.
	Speed int64 `json:"speed"`
}

// Reading is what a device said by SNMP.
type Reading struct {
	At          time.Time `json:"at"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	StartedAt   time.Time `json:"startedAt"`
	Vendor      string    `json:"vendor"`
	Model       string    `json:"model"`
	Serial      string    `json:"serial"`
	MAC         string    `json:"mac"`
	Ports       []Port    `json:"ports"`
	// LLDP is false when the device tells nothing about LLDP.
	LLDP      bool `json:"lldp"`
	sightings []inventory.Sighting
}

// system is what every device answers.
type system struct {
	name, description, enterprise string
	uptime                        time.Duration
}

// clean makes a text from a device fit to be shown.
func clean(b []byte) string {
	s := strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return ' '
		}
		if !unicode.IsPrint(r) {
			return -1
		}
		return r
	}, strings.ToValidUTF8(string(b), ""))
	return strings.Join(strings.Fields(s), " ")
}

func macText(b []byte) string {
	if len(b) != 6 {
		return ""
	}
	s, err := inventory.ParseMAC(hex.EncodeToString(b))
	if err != nil {
		return "" // zeros
	}
	return s
}

var errNotSNMP = errors.New("nothing of a system in the answer")

func readSystem(s Session) (out system, err error) {
	list, err := s.Get(sysDescr, sysObjectID, sysUpTime, sysName)
	if err != nil {
		return out, err
	}
	if len(list) == 0 {
		return out, errNotSNMP
	}
	for _, v := range list {
		switch v.OID {
		case sysDescr:
			out.description = clean(v.Text)
		case sysName:
			out.name = clean(v.Text)
		case sysUpTime:
			out.uptime = time.Duration(v.Number) * 10 * time.Millisecond // #nosec G115 -- 32 bits
		case sysObjectID:
			if rest, ok := strings.CutPrefix(v.Ref, "1.3.6.1.4.1."); ok {
				out.enterprise, _, _ = strings.Cut(rest, ".")
			}
		}
	}
	return out, nil
}

// column reads a column of a table, by index.
func column(s Session, root string) (map[string]Value, error) {
	list, err := s.Walk(root)
	if err != nil {
		return nil, err
	}
	out := make(map[string]Value, len(list))
	for _, v := range list {
		if i, ok := strings.CutPrefix(v.OID, root+"."); ok {
			out[i] = v
		}
	}
	return out, nil
}

func columns(s Session, roots ...string) (map[string]map[string]Value, error) {
	out := map[string]map[string]Value{}
	for _, r := range roots {
		c, err := column(s, r)
		if err != nil {
			return nil, err
		}
		out[r] = c
	}
	return out, nil
}

// read asks a device all that is useful. device is its identifier.
func read(s Session, device int64, now time.Time) (*Reading, error) {
	sys, err := readSystem(s)
	if err != nil {
		return nil, err
	}
	out := &Reading{At: now.UTC(), Name: sys.name, Description: sys.description, StartedAt: now.Add(-sys.uptime).UTC(), Vendor: vendors[sys.enterprise]}
	if out.Ports, err = readPorts(s); err != nil {
		return nil, err
	}
	if err := out.readChassis(s); err != nil {
		return nil, err
	}
	return out, out.readNeighbours(s, device)
}

func readPorts(s Session) ([]Port, error) {
	t, err := columns(s, ifDescr, ifType, ifPhysAddress, ifAdminStatus, ifOperStatus, ifName, ifHighSpeed, ifAlias)
	if err != nil {
		return nil, err
	}
	out := []Port{}
	for i, v := range t[ifDescr] {
		index, err := strconv.Atoi(i)
		if err != nil {
			continue
		}
		description := clean(v.Text)
		out = append(out, Port{
			index: index, kind: int(t[ifType][i].Number), mac: macText(t[ifPhysAddress][i].Text), description: description, // #nosec G115 -- small
			Name: cmp.Or(clean(t[ifName][i].Text), description), Alias: clean(t[ifAlias][i].Text),
			Enabled: t[ifAdminStatus][i].Number == 1, Up: t[ifOperStatus][i].Number == 1, Speed: int64(t[ifHighSpeed][i].Number), // #nosec G115 -- 32 bits
		})
	}
	slices.SortFunc(out, func(a, b Port) int { return a.index - b.index })
	return out, nil
}

func (r *Reading) readChassis(s Session) error {
	list, err := s.Get(dot1dBaseBridgeAddress)
	if err != nil {
		return err
	}
	for _, v := range list {
		r.MAC = macText(v.Text)
	}
	classes, err := column(s, entPhysicalClass)
	if err != nil {
		return err
	}
	// The first chassis: the others are those of a stack.
	best := 0
	for i, v := range classes {
		if n, err := strconv.Atoi(i); err == nil && v.Number == chassis && (best == 0 || n < best) {
			best = n
		}
	}
	if best == 0 {
		return nil
	}
	suffix := "." + strconv.Itoa(best)
	if list, err = s.Get(entPhysicalSerialNum+suffix, entPhysicalMfgName+suffix, entPhysicalModelName+suffix); err != nil {
		return err
	}
	for _, v := range list {
		switch text := clean(v.Text); strings.TrimSuffix(v.OID, suffix) {
		case entPhysicalSerialNum:
			r.Serial = text
		case entPhysicalMfgName:
			r.Vendor = cmp.Or(r.Vendor, text)
		case entPhysicalModelName:
			r.Model = text
		}
	}
	return nil
}

// port finds an interface by any of its names. It gives up when several fit.
func (r *Reading) port(name string) *Port {
	if name == "" {
		return nil
	}
	for i := range r.Ports {
		if p := &r.Ports[i]; strings.EqualFold(p.Name, name) || strings.EqualFold(p.description, name) {
			return p
		}
	}
	var found *Port
	for i := range r.Ports {
		p := &r.Ports[i]
		if !inventory.SamePort(p.Name, name) && !inventory.SamePort(p.description, name) {
			continue
		}
		// A number alone means a front port, not a VLAN nor the management.
		if unicode.IsDigit([]rune(name)[0]) && (p.kind != ethernet || strings.HasPrefix(strings.ToLower(p.Name), "m")) {
			continue
		}
		if found != nil {
			return nil
		}
		found = p
	}
	return found
}

type farEnd struct {
	port                                string // local number, then replaced by its name
	chassisType, portType               uint64
	chassis, portID, portDesc, name, id []byte
}

func (r *Reading) readNeighbours(s Session, device int64) error {
	list, err := s.Get(lldpLocChassisIDSubtype, lldpLocChassisID)
	if err != nil {
		return err
	}
	r.LLDP = len(list) > 0
	if len(list) == 2 && list[0].Number == chassisMAC {
		r.MAC = cmp.Or(r.MAC, macText(list[1].Text))
	}
	local, err := s.Walk(lldpLocPortEntry)
	if err != nil {
		return err
	}
	// The numbers of LLDP are not always those of the interfaces.
	type own struct {
		kind     uint64
		id, desc []byte
	}
	owns := map[string]own{}
	for _, v := range local {
		col, num, ok := strings.Cut(strings.TrimPrefix(v.OID, lldpLocPortEntry+"."), ".")
		if !ok {
			continue
		}
		o := owns[num]
		switch col {
		case "2":
			o.kind = v.Number
		case "3":
			o.id = v.Text
		case "4":
			o.desc = v.Text
		}
		owns[num] = o
	}
	nameOf := func(num string) string {
		o, ok := owns[num]
		if !ok {
			return ""
		}
		id := clean(o.id)
		if o.kind == portMAC {
			id = ""
			// Useful only when each port has its own address.
			mac, n := macText(o.id), 0
			for _, p := range r.Ports {
				if p.mac == mac && mac != "" {
					id = p.Name
					n++
				}
			}
			if n != 1 {
				id = ""
			}
		}
		for _, name := range []string{id, clean(o.desc)} {
			if p := r.port(name); p != nil {
				return p.Name
			}
		}
		if o.kind == portName {
			return id
		}
		return cmp.Or(clean(o.desc), id)
	}

	remote, err := s.Walk(lldpRemEntry)
	if err != nil {
		return err
	}
	ends := map[string]farEnd{}
	for _, v := range remote {
		// column.timeMark.localPortNum.index
		part := strings.Split(strings.TrimPrefix(v.OID, lldpRemEntry+"."), ".")
		if len(part) != 4 {
			continue
		}
		key := part[1] + "." + part[2] + "." + part[3]
		e := ends[key]
		e.port = part[2]
		switch part[0] {
		case "4":
			e.chassisType = v.Number
		case "5":
			e.chassis = v.Text
		case "6":
			e.portType = v.Number
		case "7":
			e.portID = v.Text
		case "8":
			e.portDesc = v.Text
		case "9":
			e.name = v.Text
		case "10":
			e.id = v.Text
		}
		ends[key] = e
	}
	for _, key := range slices.Sorted(maps.Keys(ends)) {
		e := ends[key]
		g := inventory.Sighting{DeviceID: device, Port: nameOf(e.port), Name: clean(e.name), Description: shorten(clean(e.id))}
		if e.chassisType == chassisMAC {
			g.MAC = macText(e.chassis)
		}
		switch e.portType {
		case portName:
			g.FarPort = clean(e.portID)
		case portMAC:
			g.FarPort = clean(e.portDesc)
		default:
			g.FarPort = cmp.Or(clean(e.portDesc), clean(e.portID))
		}
		if len([]rune(g.FarPort)) > 40 {
			g.FarPort = "" // a sentence, not the name of a port
		}
		r.sightings = append(r.sightings, g)
	}
	return nil
}

func shorten(s string) string {
	if r := []rune(s); len(r) > 120 {
		return string(r[:120]) + "…"
	}
	return s
}

// counters is one reading of the traffic of a port, seen from its device.
type counters struct{ in, out uint64 }

// readCounters reads the 64-bit counters of some ports, with the uptime.
func readCounters(s Session, ports []int) (time.Duration, map[int]counters, error) {
	oids := []string{sysUpTime}
	for _, p := range ports {
		oids = append(oids, fmt.Sprintf("%s.%d", ifHCInOctets, p), fmt.Sprintf("%s.%d", ifHCOutOctets, p))
	}
	uptime, seen := time.Duration(0), false
	in, out := map[int]uint64{}, map[int]uint64{}
	for part := range slices.Chunk(oids, 31) {
		list, err := s.Get(part...)
		if err != nil {
			return 0, nil, err
		}
		for _, v := range list {
			if v.OID == sysUpTime {
				uptime, seen = time.Duration(v.Number)*10*time.Millisecond, true // #nosec G115 -- 32 bits
				continue
			}
			i := strings.LastIndexByte(v.OID, '.')
			index, err := strconv.Atoi(v.OID[i+1:])
			if err != nil {
				continue
			}
			switch v.OID[:i] {
			case ifHCInOctets:
				in[index] = v.Number
			case ifHCOutOctets:
				out[index] = v.Number
			}
		}
	}
	if !seen {
		return 0, nil, errNotSNMP
	}
	found := map[int]counters{}
	for i, v := range in {
		if o, ok := out[i]; ok {
			found[i] = counters{v, o}
		}
	}
	return uptime, found, nil
}

// meter turns the counters of a port into a rate.
type meter struct {
	last   counters
	uptime time.Duration
	at     time.Time // zero before the first reading
	// Rates in bits per second, valid when rated is set.
	in, out int64
	rated   time.Time
}

// add takes a new reading. A restart, counters set back to zero or a long
// silence start again from nothing: no rate is better than a false peak.
func (m *meter) add(now time.Time, uptime time.Duration, c counters, speed int64) {
	before := *m
	*m = meter{last: c, uptime: uptime, at: now}
	elapsed := now.Sub(before.at)
	if before.at.IsZero() || uptime < before.uptime || c.in < before.last.in || c.out < before.last.out ||
		elapsed < time.Second || elapsed > 5*pollEvery {
		return
	}
	rate := func(new, old uint64) float64 { return float64(new-old) * 8 / elapsed.Seconds() }
	in, out := rate(c.in, before.last.in), rate(c.out, before.last.out)
	// Impossible, even with counters that the device refreshes now and then.
	if most := 2 * float64(speed) * 1e6; speed > 0 && (in > most || out > most) || in > 1e13 || out > 1e13 {
		return
	}
	m.in, m.out, m.rated = int64(in), int64(out), now
}
