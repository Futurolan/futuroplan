package inventory

import (
	"slices"
	"strings"
	"testing"
)

func TestAddresses(t *testing.T) {
	for _, in := range []string{"AA:bb:CC:dd:ee:0f", "aabb.ccdd.ee0f", "AA-BB-CC-DD-EE-0F", " aabbccddee0f "} {
		if got, err := ParseMAC(in); err != nil || got != "aa:bb:cc:dd:ee:0f" {
			t.Errorf("%q: %q %v", in, got, err)
		}
	}
	for _, in := range []string{"aa:bb", "zz:bb:cc:dd:ee:ff", "00:00:00:00:00:00"} {
		if _, err := ParseMAC(in); err == nil {
			t.Errorf("%q accepted", in)
		}
	}
	for in, want := range map[string]string{" 10.0.0.1 ": "10.0.0.1", "": "", "::ffff:10.0.0.1": "10.0.0.1"} {
		if got, err := ParseIP(in); err != nil || got != want {
			t.Errorf("%q: %q %v", in, got, err)
		}
	}
	for _, in := range []string{"10.0.0", "10.0.0.256", "10.0.0.1/24", "0.0.0.0", "sw-1"} {
		if _, err := ParseIP(in); err == nil {
			t.Errorf("%q accepted", in)
		}
	}
}

func TestSeries(t *testing.T) {
	got, err := Series("sw-4100x-poe-", 9, 11, 3)
	if err != nil || strings.Join(got, " ") != "sw-4100x-poe-009 sw-4100x-poe-010 sw-4100x-poe-011" {
		t.Errorf("%v %v", got, err)
	}
	for _, c := range [][3]int{{2, 1, 3}, {1, 501, 3}, {1, 2, 0}, {-1, 2, 3}} {
		if _, err := Series("sw-", c[0], c[1], c[2]); err == nil {
			t.Errorf("%v accepted", c)
		}
	}
}

func fixture() Known {
	return Known{
		Types: map[string]string{"switch": "Switch", "ap": "Borne wifi", "controller": "Contrôleur wifi", "firewall": "Firewall", "tv": "TV", "other": "Autre"},
		Roles: map[int64]string{1: "Cœur", 2: "Distribution", 3: "Accès", 4: "Accès PoE", 5: "Serveurs"},
		Devices: []Device{
			{ID: 1, Fields: Fields{Name: "sw-5200tx-001", Type: "switch", RoleID: 5, Model: "5200TX", IP: "10.0.0.1"}},
			{ID: 2, Fields: Fields{Name: "BORNE-001", Type: "ap", MAC: "aa:aa:aa:aa:aa:01", IP: "10.0.1.1"}},
			{ID: 3, Fields: Fields{Name: "BORNE-002", Type: "ap", MAC: "aa:aa:aa:aa:aa:02"}},
			{ID: 4, Fields: Fields{Name: "TV-001", Type: "tv"}},
			{ID: 5, Fields: Fields{Name: "TV-OLD", Type: "tv"}, Archived: true},
		},
	}
}

func plan(t *testing.T, k Known, text string, m Mapping, accepted ...int) Import {
	t.Helper()
	table, err := ParseCSV(text)
	if err != nil {
		t.Fatal(err)
	}
	yes := map[int]bool{}
	for _, l := range accepted {
		yes[l] = true
	}
	return k.Plan(table, m, yes)
}

func TestImport(t *testing.T) {
	text := "\ufeffNom;Type;Marque;Modèle;Adresse MAC;IP\r\n" +
		"sw-5200tx-001;Access Switch;Arista;;;10.0.0.99\r\n" + // 2: update, the empty model stays
		" sw-4100x-poe-001 ;PoE Access Switch;Cisco;4100X;;10.0.2.1\r\n" + // 3: add
		"borne-001;Borne;;;AAAA.AAAA.AA01;10.0.1.1\r\n" + // 4: same, whatever the case
		"\r\n" +
		"BORNE-002;Borne;;;aa:aa:aa:aa:aa:99;\r\n" + // 6: replaced hardware
		"BORNE-003;Borne;;;aa:aa:aa:aa:aa:01;\r\n" + // 7: MAC of a device also in the file
		"BORNE-004;Borne;;;oops;\r\n" + // 8
		"BORNE-004;Borne;;;;\r\n" + // 9: duplicate
		";Borne;;;;\r\n" + // 10
		"xyz-1;;;;;10.0.2.1\r\n" // 11: unknown type
	im := plan(t, fixture(), text, Mapping{})
	if im.Mapping.Types["Access Switch"] != (Kind{"switch", 3}) || im.Mapping.Types["PoE Access Switch"] != (Kind{"switch", 4}) {
		t.Errorf("types: %+v", im.Mapping.Types)
	}
	want := map[int]string{2: Update, 3: Add, 4: Unchanged, 6: Update, 7: Invalid, 8: Invalid, 9: Invalid, 10: Invalid, 11: Invalid}
	for _, l := range im.Lines {
		if l.Action != want[l.Line] {
			t.Errorf("line %d: %s %v, want %s", l.Line, l.Action, l.Messages, want[l.Line])
		}
	}
	if !slices.Equal(im.Missing, []string{"TV-001"}) {
		t.Errorf("missing: %v", im.Missing)
	}
	w := im.Writes()
	if len(w) != 2 {
		t.Fatalf("writes without any answer: %+v", w)
	}
	if w[0].Model != "5200TX" || w[0].Vendor != "Arista" || w[0].IP != "10.0.0.99" || w[0].ID != 1 {
		t.Errorf("update: %+v", w[0])
	}
	im = plan(t, fixture(), text, im.Mapping, 6)
	if w := im.Writes(); len(w) != 3 || !w[2].NewHardware || w[2].MAC != "aa:aa:aa:aa:aa:99" {
		t.Errorf("accepted replacement: %+v", w)
	}
}

func TestImportRename(t *testing.T) {
	text := "name,mac\nBORNE-099,aa:aa:aa:aa:aa:01\n"
	im := plan(t, fixture(), text, Mapping{})
	if l := im.Lines[0]; l.Question != Renamed || len(im.Writes()) != 0 || len(im.Present()) != 0 {
		t.Fatalf("not asked: %+v", l)
	}
	w := plan(t, fixture(), text, Mapping{}, 2).Writes()
	if len(w) != 1 || w[0].ID != 2 || w[0].Name != "BORNE-099" || w[0].IP != "10.0.1.1" {
		t.Fatalf("rename: %+v", w)
	}
}

func TestImportChoicesAreKept(t *testing.T) {
	k := fixture()
	m := Mapping{
		Columns:  map[string]string{"name": "Hôte", "ip": "", "vendor": "Disparue"},
		Types:    map[string]Kind{"Access Switch": {"switch", 5}},
		Prefixes: map[string]string{"sw": "other"},
	}
	im := plan(t, k, "Hôte,Type,IP\na-1,Access Switch,10.0.0.1\nsw-9,,\nbox-9,,\n", m)
	got := im.Mapping
	if got.Columns["name"] != "Hôte" || got.Columns["ip"] != "" || got.Columns["vendor"] != "" || got.Columns["type"] != "Type" {
		t.Errorf("columns: %v", got.Columns)
	}
	if got.Types["Access Switch"].RoleID != 5 || got.Prefixes["sw"] != "other" || got.Prefixes["box"] != "" {
		t.Errorf("values: %+v", got)
	}
	if im.Lines[0].device.IP != "" || im.Lines[2].Action != Invalid {
		t.Errorf("lines: %+v", im.Lines)
	}
}

func TestImportSharedIP(t *testing.T) {
	im := plan(t, fixture(), "name,type,ip\nsw-a-1,switch,10.0.1.1\nsw-a-2,switch,10.9.9.9\nsw-a-3,switch,10.9.9.9\n", Mapping{})
	for i, owner := range []string{"BORNE-001", "sw-a-3", "sw-a-2"} {
		if m := strings.Join(im.Lines[i].Messages, " "); !strings.Contains(m, owner) {
			t.Errorf("line %d: %q does not name %s", i, m, owner)
		}
	}
}

func TestCSVErrors(t *testing.T) {
	for name, text := range map[string]string{"empty": "", "header only": "name,ip\n", "latin-1": "name\nCo\xe9ur\n"} {
		if _, err := ParseCSV(text); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
}
