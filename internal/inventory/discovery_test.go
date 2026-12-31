package inventory

import (
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestSamePort(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"Gi1/0/1", "GigabitEthernet1/0/1", true}, {"Et7", "Ethernet7", true}, {"49/1", "Ethernet49/1", true}, {"gi 1/0/1", "Gi1/0/1", true},
		{"Gi1/0/1", "Gi1/0/11", false}, {"Gi1/0/1", "Te1/0/1", false}, {"", "Gi1", false}, {"", "", true}, {"mgmt", "Mgmt", true},
	} {
		if SamePort(c.a, c.b) != c.want || SamePort(c.b, c.a) != c.want {
			t.Errorf("%s and %s", c.a, c.b)
		}
	}
}

func TestDiscover(t *testing.T) {
	member := func(id int64, name, mac string, inUse bool) Member {
		return Member{Device{ID: id, Fields: Fields{Name: name, MAC: mac}}, inUse}
	}
	members := []Member{
		member(1, "sw-1", "02:00:00:00:00:01", true), member(2, "sw-2", "", true), member(3, "AP-3", "02:00:00:00:00:03", true),
		member(4, "sw-4", "", false), member(5, "sw-5", "02:00:00:00:00:05", true),
	}
	identities := []Identity{
		{DeviceID: 1, Name: "sw-1.lan", MAC: "02:00:00:00:00:01", Vendor: "Cisco"},
		{DeviceID: 2, Name: "SW-2", MAC: "02:00:00:00:00:02"},
		{DeviceID: 5, Name: "sw-5", MAC: "02:00:00:00:00:55"},
	}
	sightings := []Sighting{
		{DeviceID: 1, Port: "Gi1/0/1", Name: "sw-2", FarPort: "Ethernet1"},
		{DeviceID: 2, Port: "Ethernet1", Name: "sw-1.lan", FarPort: "Gi1/0/1"}, // the same cable
		{DeviceID: 1, Port: "Gi1/0/2", Name: "SW-2", FarPort: "Ethernet2"},     // a second one
		{DeviceID: 1, Port: "Gi1/0/3", MAC: "02:00:00:00:00:03", FarPort: "eth0"},
		{DeviceID: 1, Port: "Gi1/0/4", Name: "sw-4"},
		{DeviceID: 1, Port: "Gi1/0/5", Name: "phone", Description: "a phone"},
		{DeviceID: 5, Port: "1", Name: "sw-1", FarPort: "Gi1/0/9"},
	}
	links := []Link{
		{ID: 10, Cable: cable(1, "", 3, "")},
		{ID: 11, Cable: cable(1, "Gi1/0/8", 5, "1")},
	}
	got := Discover(Network{Members: members, Links: links}, identities, sightings)
	want := []Cable{cable(1, "Gi1/0/1", 2, "Ethernet1"), cable(1, "Gi1/0/2", 2, "Ethernet2"), cable(1, "Gi1/0/3", 3, "eth0")}
	var cables []Cable
	for _, l := range got.Links {
		cables = append(cables, l.Cable)
		if (l.LinkID == 10) != (l.B.DeviceID == 3) {
			t.Errorf("%+v", l)
		}
	}
	if !reflect.DeepEqual(cables, want) {
		t.Errorf("%+v", cables)
	}
	var fields []string
	for _, f := range got.Fields {
		fields = append(fields, f.Key)
	}
	slices.Sort(fields)
	if !slices.Equal(fields, []string{"1:vendor:Cisco", "2:mac:02:00:00:00:00:02"}) {
		t.Errorf("%q", fields)
	}
	if len(got.Strangers) != 2 || got.Strangers[0].KnownID != 4 || got.Strangers[1].Name != "phone" {
		t.Errorf("%+v", got.Strangers)
	}
	// The MAC of sw-5, and its link typed on another port.
	if len(got.Differences) != 2 || !strings.Contains(got.Differences[0].Message+got.Differences[1].Message, "Gi1/0/8") {
		t.Errorf("%+v", got.Differences)
	}

	// Accepted, nothing remains; and the order of the readings changes nothing.
	slices.Reverse(sightings)
	slices.Reverse(identities)
	if again := Discover(Network{Members: members, Links: links}, identities, sightings); !reflect.DeepEqual(got, again) {
		t.Errorf("%+v", again)
	}
	links = append(links, Link{ID: 12, Cable: want[0]}, Link{ID: 13, Cable: want[1]})
	links[0].Cable = want[2]
	if again := Discover(Network{Members: members, Links: links}, identities, sightings); len(again.Links) != 0 {
		t.Errorf("%+v", again.Links)
	}
}

// Two addresses swapped: what they say must not be written on the wrong device.
func TestSwappedAddresses(t *testing.T) {
	members := []Member{{Device{ID: 1, Fields: Fields{Name: "a"}}, true}, {Device{ID: 2, Fields: Fields{Name: "b"}}, true}, {Device{ID: 3, Fields: Fields{Name: "c"}}, true}}
	got := Discover(Network{Members: members}, []Identity{{DeviceID: 1, Name: "b", MAC: "02:00:00:00:00:02"}}, []Sighting{{DeviceID: 1, Port: "1", Name: "c"}})
	if len(got.Links) != 0 || len(got.Fields) != 0 || len(got.Differences) != 1 {
		t.Errorf("%+v", got)
	}
}

// What LLDP may store without asking, and what it only tells.
func TestAutomaticLinks(t *testing.T) {
	var members []Member
	for i, name := range []string{"sw-1", "sw-2", "sw-3", "sw-4"} {
		members = append(members, Member{Device{ID: int64(i + 1), Fields: Fields{Name: name}}, true})
	}
	link := func(origin string, c Cable) []Link { return []Link{{ID: 9, Cable: c, Origin: origin}} }
	seen := cable(1, "1", 2, "2")
	for _, c := range []struct {
		name    string
		links   []Link
		refused []Cable
		// silent does not answer by SNMP.
		silent                     int64
		stored                     string // LinkID and cable
		offered, back, lost, moved int
		differences                int
	}{
		{name: "nothing known", stored: "0:1:1:2:2"},
		{name: "already known", links: link(OriginLLDP, seen)},
		{name: "typed without ports", links: link(OriginManual, cable(1, "", 2, "")), offered: 1},
		{name: "typed on other ports", links: link(OriginManual, cable(1, "8", 2, "2")), differences: 1},
		{name: "typed to another device on the same port", links: link(OriginManual, cable(1, "1", 3, "")), lost: 1, moved: 1},
		{name: "typed to another device on another port", links: link(OriginManual, cable(1, "7", 3, "")), stored: "0:1:1:2:2", lost: 1},
		{name: "found without a port", links: link(OriginLLDP, cable(1, "1", 2, "")), stored: "9:1:1:2:2"},
		{name: "found, then moved to another port", links: link(OriginLLDP, cable(1, "8", 2, "2")), stored: "9:1:1:2:2"},
		{name: "found, then moved to another device", links: link(OriginLLDP, cable(1, "1", 3, "2")), stored: "0:1:1:2:2", lost: 1, moved: 1},
		{name: "deleted", refused: []Cable{seen}, back: 1},
		{name: "deleted, typed without ports", refused: []Cable{cable(1, "", 2, "")}, back: 1},
		{name: "deleted on another port", refused: []Cable{cable(1, "5", 2, "5")}, stored: "0:1:1:2:2"},
		{name: "no longer seen", links: append(link(OriginLLDP, cable(3, "1", 4, "1")), Link{ID: 8, Cable: seen, Origin: OriginLLDP}), lost: 1},
		{name: "no longer seen, because of a failure", links: append(link(OriginLLDP, cable(3, "1", 4, "1")), Link{ID: 8, Cable: seen, Origin: OriginLLDP}), silent: 4},
	} {
		t.Run(c.name, func(t *testing.T) {
			var identities []Identity
			for _, m := range members {
				if m.ID != c.silent {
					identities = append(identities, Identity{DeviceID: m.ID, Name: m.Name, LLDP: true})
				}
			}
			d := Discover(Network{members, c.links, c.refused}, identities, []Sighting{{DeviceID: 1, Port: "1", Name: "sw-2", FarPort: "2"}, {DeviceID: 2, Port: "2", Name: "sw-1", FarPort: "1"}})
			stored, offered, moved := "", 0, 0
			for _, l := range d.Links {
				if l.Auto {
					stored += l.Key
				} else {
					offered++
				}
			}
			for _, l := range d.Lost {
				if l.Moved {
					moved++
				}
			}
			if stored != c.stored || offered != c.offered || len(d.Refused) != c.back || len(d.Lost) != c.lost || moved != c.moved || len(d.Differences) != c.differences {
				t.Errorf("%+v", d)
			}
		})
	}
}
