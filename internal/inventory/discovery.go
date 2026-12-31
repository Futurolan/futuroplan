package inventory

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"unicode"
)

// What the devices say of themselves (SNMP) and of their neighbours (LLDP) is
// compared here with the inventory and with the known links. Nothing is
// applied from here. Only the links marked Auto may be stored without asking:
// what someone typed is never changed.

// Identity is what a device says of itself.
type Identity struct {
	DeviceID int64
	Name     string
	// MAC is the address of the device as a whole, Others those of its ports.
	MAC           string
	Others        []string
	Vendor, Model string
	// LLDP tells that it lists its neighbours: one that it does not see is absent.
	LLDP bool
}

// Sighting is a neighbour seen by a device on one of its ports.
type Sighting struct {
	DeviceID int64
	Port     string
	// What the neighbour says of itself. All may be empty.
	Name, MAC, FarPort, Description string
}

// Member is a device of the inventory, in use in the event or spare.
type Member struct {
	Device
	InUse bool
}

// ProposedLink is a cable that LLDP shows, and that the event does not have.
type ProposedLink struct {
	// Key stays the same as long as the proposal does.
	Key string `json:"key"`
	// LinkID is the link that it completes with its ports, 0 for a new one.
	LinkID int64 `json:"linkId"`
	Cable
	// Auto is set when nobody typed anything about it.
	Auto bool `json:"-"`
}

// LostLink is a known link that LLDP does not confirm. It stays: a failure
// must not erase the cable that explains it.
type LostLink struct {
	LinkID   int64  `json:"linkId"`
	DeviceID int64  `json:"deviceId"`
	Message  string `json:"message"`
	// Moved is set when one of its ports leads elsewhere.
	Moved bool `json:"moved"`
}

// Network is what the discoveries are compared with.
type Network struct {
	Members []Member
	Links   []Link
	// Refused are the cables that someone deleted.
	Refused []Cable
}

// ProposedField completes the inventory.
type ProposedField struct {
	Key      string `json:"key"`
	DeviceID int64  `json:"deviceId"`
	Field    string `json:"field"` // mac, vendor or model
	Value    string `json:"value"`
}

// Stranger is a neighbour that is not placed in the event, or not in the inventory.
type Stranger struct {
	DeviceID    int64  `json:"deviceId"` // the one that sees it
	Port        string `json:"port"`
	Name        string `json:"name"`
	MAC         string `json:"mac"`
	Description string `json:"description"`
	// KnownID is set when it is in the inventory, but not in the event.
	KnownID int64 `json:"knownId"`
}

// Difference is something to check on site. It is never corrected from here.
type Difference struct {
	DeviceID int64  `json:"deviceId"`
	Message  string `json:"message"`
}

// Discovery is the result of a comparison.
type Discovery struct {
	Links []ProposedLink `json:"links"`
	// Refused were deleted by someone, and are still seen.
	Refused     []ProposedLink  `json:"refused"`
	Lost        []LostLink      `json:"lost"`
	Fields      []ProposedField `json:"fields"`
	Strangers   []Stranger      `json:"strangers"`
	Differences []Difference    `json:"differences"`
}

// splitPort separates the letters that start the name of a port from the rest.
func splitPort(s string) (kind, number string) {
	s = strings.ToLower(strings.Join(strings.Fields(s), ""))
	i := strings.IndexFunc(s, unicode.IsDigit)
	if i < 0 {
		return s, ""
	}
	return s[:i], s[i:]
}

// SamePort tells whether two names mean the same port, such as Gi1/0/1 and
// GigabitEthernet1/0/1. A number alone fits any kind of port.
func SamePort(a, b string) bool {
	ka, na := splitPort(a)
	kb, nb := splitPort(b)
	if na == "" || nb == "" {
		return ka == kb && na == nb
	}
	return na == nb && (strings.HasPrefix(ka, kb) || strings.HasPrefix(kb, ka))
}

func samePorts(a, b Cable) bool {
	return a.pair() == b.pair() && SamePort(a.A.Port, b.A.Port) && SamePort(a.B.Port, b.B.Port)
}

// compatible also accepts the ports that are not known.
func compatible(a, b Cable) bool {
	fits := func(x, y string) bool { return x == "" || y == "" || SamePort(x, y) }
	return a.pair() == b.pair() && fits(a.A.Port, b.A.Port) && fits(a.B.Port, b.B.Port)
}

func shortName(s string) string {
	s, _, _ = strings.Cut(tidy(s), ".") // without the domain
	return strings.ToLower(s)
}

// people recognises the devices.
type people struct {
	byID   map[int64]Member
	byName map[string]int64
	byMAC  map[string]int64
}

func (p people) named(name string) int64 {
	if id := p.byName[strings.ToLower(tidy(name))]; id != 0 {
		return id
	}
	return p.byName[shortName(name)]
}

func (p people) recognise(name, mac string) int64 { return cmp.Or(p.named(name), p.byMAC[mac]) }

// Discover compares what was read with what is known. The result does not
// depend on the order of what was read.
func Discover(k Network, identities []Identity, sightings []Sighting) Discovery {
	out := Discovery{Links: []ProposedLink{}, Refused: []ProposedLink{}, Lost: []LostLink{}, Fields: []ProposedField{}, Strangers: []Stranger{}, Differences: []Difference{}}
	p := people{byID: map[int64]Member{}, byName: map[string]int64{}, byMAC: map[string]int64{}}
	for _, m := range k.Members {
		p.byID[m.ID] = m
		p.byName[strings.ToLower(m.Name)] = m.ID
		if m.MAC != "" {
			p.byMAC[m.MAC] = m.ID
		}
	}
	identities, sightings = slices.Clone(identities), slices.Clone(sightings)
	slices.SortFunc(identities, func(a, b Identity) int { return cmp.Compare(a.DeviceID, b.DeviceID) })
	slices.SortFunc(sightings, func(a, b Sighting) int {
		return cmp.Or(cmp.Compare(a.DeviceID, b.DeviceID), strings.Compare(a.Port, b.Port), strings.Compare(a.Name, b.Name),
			strings.Compare(a.MAC, b.MAC), strings.Compare(a.FarPort, b.FarPort))
	})

	differ := func(id int64, format string, args ...any) {
		d := Difference{id, fmt.Sprintf(format, args...)}
		if !slices.Contains(out.Differences, d) {
			out.Differences = append(out.Differences, d)
		}
	}
	// Addresses claimed for a device, to propose them when they are not known.
	claims := map[int64][]string{}
	claim := func(id int64, mac string) {
		if mac != "" && !slices.Contains(claims[id], mac) {
			claims[id] = append(claims[id], mac)
		}
	}
	field := func(id int64, name, value string) {
		out.Fields = append(out.Fields, ProposedField{fmt.Sprintf("%d:%s:%s", id, name, value), id, name, value})
	}
	spoken := map[int64]Identity{}
	for _, i := range identities {
		m, ok := p.byID[i.DeviceID]
		if !ok {
			continue
		}
		if other := p.named(i.Name); other != 0 && other != i.DeviceID {
			// Its readings may be those of the other one: they prove nothing.
			differ(i.DeviceID, "Son adresse IP répond sous le nom %s.", p.byID[other].Name)
			continue
		}
		spoken[i.DeviceID] = i
		claim(i.DeviceID, i.MAC)
		if p.byMAC[i.MAC] == 0 && i.MAC != "" {
			p.byMAC[i.MAC] = i.DeviceID
		}
		if m.Vendor == "" && i.Vendor != "" {
			field(m.ID, "vendor", i.Vendor)
		}
		if m.Model == "" && i.Model != "" {
			field(m.ID, "model", i.Model)
		}
	}

	var cables []Cable
	for _, s := range sightings {
		if spoken[s.DeviceID].DeviceID == 0 || !p.byID[s.DeviceID].InUse {
			continue
		}
		far := p.recognise(s.Name, s.MAC)
		if far == s.DeviceID {
			continue // a loop, or its own port
		}
		if far == 0 || !p.byID[far].InUse {
			out.Strangers = append(out.Strangers, Stranger{s.DeviceID, s.Port, s.Name, s.MAC, s.Description, far})
			continue
		}
		// What a device says of itself by SNMP comes first.
		if spoken[far].MAC == "" {
			claim(far, s.MAC)
		}
		c := Cable{End{s.DeviceID, tidy(s.Port)}, End{far, tidy(s.FarPort)}}
		if c.Clean() != nil {
			continue
		}
		// Most cables are seen from both ends.
		known := slices.IndexFunc(cables, func(o Cable) bool { return compatible(c, o) })
		if known < 0 {
			cables = append(cables, c)
			continue
		}
		o := &cables[known]
		o.A.Port, o.B.Port = cmp.Or(o.A.Port, c.A.Port), cmp.Or(o.B.Port, c.B.Port)
	}

	for _, id := range slices.Sorted(keys(claims)) {
		m, list := p.byID[id], claims[id]
		switch {
		case m.MAC == "":
			// Several values, or that of another device: nobody can choose from here.
			if len(list) == 1 && p.byMAC[list[0]] == id || len(list) == 1 && p.byMAC[list[0]] == 0 {
				field(id, "mac", list[0])
			}
		case !slices.Contains(list, m.MAC) && !slices.Contains(spoken[id].Others, m.MAC):
			differ(id, "Il annonce l'adresse MAC %s, l'inventaire indique %s.", list[0], m.MAC)
		}
	}
	out.compareLinks(p, k, cables, differ, func(id int64) bool { return spoken[id].LLDP })
	return out
}

func keys[V any](m map[int64]V) func(func(int64) bool) {
	return func(yield func(int64) bool) {
		for k := range m {
			if !yield(k) {
				return
			}
		}
	}
}

// compareLinks sorts the cables seen. lists tells whether a device lists its
// neighbours.
func (out *Discovery) compareLinks(p people, k Network, cables []Cable, differ func(int64, string, ...any), lists func(int64) bool) {
	used := map[int64]bool{} // links that match a cable
	var left []Cable
	take := func(fits func(Link) bool) *Link {
		for i, l := range k.Links {
			if !used[l.ID] && fits(l) {
				used[l.ID] = true
				return &k.Links[i]
			}
		}
		return nil
	}
	propose := func(id int64, c Cable, auto bool) ProposedLink { return ProposedLink{linkKey(id, c), id, c, auto} }
	// The exact matches first: they must not be taken by a link without ports.
	for _, c := range cables {
		if take(func(l Link) bool { return samePorts(l.Cable, c) }) == nil {
			left = append(left, c)
		}
	}
	var others []Cable
	for _, c := range left {
		l := take(func(l Link) bool { return compatible(l.Cable, c) })
		if l == nil {
			others = append(others, c)
			continue
		}
		// What someone typed stays as it is.
		done := l.Cable
		done.A.Port, done.B.Port = cmp.Or(done.A.Port, c.A.Port), cmp.Or(done.B.Port, c.B.Port)
		if done != l.Cable {
			out.Links = append(out.Links, propose(l.ID, done, l.Origin == OriginLLDP))
		}
	}
	defer func() {
		slices.SortFunc(out.Links, func(a, b ProposedLink) int { return compareCables(a.Cable, b.Cable) })
	}()
	lost := func(l Link, id int64, moved bool, format string, args ...any) {
		if !used[l.ID] {
			used[l.ID] = true
			out.Lost = append(out.Lost, LostLink{l.ID, id, fmt.Sprintf(format, args...), moved})
		}
	}
	elsewhere := func(l Link, port string, near, far int64) {
		lost(l, near, true, "%s sur %s : LLDP y voit %s, le lien enregistré mène à %s.", port, p.byID[near].Name, p.byID[far].Name, p.byID[l.other(near)].Name)
	}
	for _, c := range others {
		if slices.ContainsFunc(k.Refused, func(r Cable) bool { return compatible(r, c) }) {
			out.Refused = append(out.Refused, propose(0, c, false))
			continue
		}
		// The same devices on other ports: it may be the same cable.
		if l := take(func(l Link) bool { return l.pair() == c.pair() && !confirmed(l.Cable, cables) }); l != nil {
			if l.Origin == OriginLLDP {
				out.Links = append(out.Links, propose(l.ID, c, true))
				continue
			}
			a, b := p.byID[c.A.DeviceID], p.byID[c.B.DeviceID]
			differ(c.A.DeviceID, "Lien avec %s : LLDP voit %s, le lien enregistré indique %s.", b.Name, portsText(a, b, c), portsText(a, b, l.Cable))
			continue
		}
		// A port that someone gave to another cable: they decide.
		free := true
		for _, l := range k.Links {
			if port, near, far := shared(l.Cable, c); port != "" && l.Origin != OriginLLDP && !confirmed(l.Cable, cables) {
				elsewhere(l, port, near, far)
				free = false
			}
		}
		if free {
			out.Links = append(out.Links, propose(0, c, true))
		}
	}
	for _, l := range k.Links {
		for _, c := range cables {
			if port, near, far := shared(l.Cable, c); port != "" {
				elsewhere(l, port, near, far)
			}
		}
		if lists(l.A.DeviceID) && lists(l.B.DeviceID) {
			lost(l, l.A.DeviceID, false, "%s – %s : LLDP ne voit pas ce lien, alors que les deux répondent.", p.byID[l.A.DeviceID].Name, p.byID[l.B.DeviceID].Name)
		}
	}
}

func compareCables(a, b Cable) int {
	end := func(x, y End) int {
		return cmp.Or(cmp.Compare(x.DeviceID, y.DeviceID), strings.Compare(x.Port, y.Port))
	}
	return cmp.Or(end(a.A, b.A), end(a.B, b.B))
}

func (c Cable) other(id int64) int64 {
	if c.A.DeviceID == id {
		return c.B.DeviceID
	}
	return c.A.DeviceID
}

// shared finds a port that two cables between different devices both use: its
// name, its device, and where the second cable leads.
func shared(a, b Cable) (port string, near, far int64) {
	if a.pair() == b.pair() {
		return "", 0, 0
	}
	for _, x := range []End{a.A, a.B} {
		for _, y := range []End{b.A, b.B} {
			if x.Port != "" && y.Port != "" && x.DeviceID == y.DeviceID && SamePort(x.Port, y.Port) {
				return y.Port, y.DeviceID, b.other(y.DeviceID)
			}
		}
	}
	return "", 0, 0
}

func confirmed(c Cable, seen []Cable) bool {
	return slices.ContainsFunc(seen, func(o Cable) bool { return samePorts(c, o) })
}

func portsText(a, b Member, c Cable) string {
	text := func(m Member, port string) string { return cmp.Or(port, "port inconnu") + " sur " + m.Name }
	return text(a, c.A.Port) + " et " + text(b, c.B.Port)
}

func linkKey(id int64, c Cable) string {
	return fmt.Sprintf("%d:%d:%s:%d:%s", id, c.A.DeviceID, c.A.Port, c.B.DeviceID, c.B.Port)
}

// SameName tells whether a name given by the network is that of a device: the
// domain and the case do not matter.
func SameName(told, name string) bool {
	return told != "" && (strings.EqualFold(tidy(told), name) || shortName(told) == strings.ToLower(name))
}
