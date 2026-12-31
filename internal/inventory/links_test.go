package inventory

import (
	"strings"
	"testing"
)

func cable(a int64, pa string, b int64, pb string) Cable { return Cable{End{a, pa}, End{b, pb}} }

func TestCable(t *testing.T) {
	c := cable(9, " Gi1/0/1 ", 3, "Et2")
	if err := c.Clean(); err != nil || c != cable(3, "Et2", 9, "Gi1/0/1") {
		t.Errorf("%+v %v", c, err)
	}
	if !c.Same(cable(3, "et2", 9, "gi1/0/1")) || c.Same(cable(3, "", 9, "")) {
		t.Error("comparison")
	}
	self := cable(3, "", 3, "")
	long := cable(1, strings.Repeat("x", 41), 2, "")
	if self.Clean() == nil || long.Clean() == nil {
		t.Error("accepted")
	}
}

func TestPlanLinks(t *testing.T) {
	devices := []Device{{ID: 1, Fields: Fields{Name: "sw-distri-1"}}, {ID: 2, Fields: Fields{Name: "sw-2"}}, {ID: 3, Fields: Fields{Name: "BORNE-003"}}, {ID: 4, Fields: Fields{Name: "sw-4"}}}
	links := []Link{{ID: 50, Cable: cable(1, "", 2, "")}, {ID: 51, Cable: cable(1, "Et4", 4, "Et48")}}
	table, err := ParseCSV("Nom;Port;Relié à;Port distant\n" +
		"SW-2;Et48;sw-distri-1;Et2\n" + // ports of a known link
		"borne-003;;sw-2;Gi3\n" + // new
		"sw-2;Gi3;BORNE-003;\n" + // the same one, the other way round
		"sw-4;;sw-distri-1;\n" + // known, with more details
		"sw-4;Et47;sw-distri-1;Et5\n" + // a second cable
		"sw-4;;;\n" +
		"nope;;sw-2;\n" +
		"sw-2;;sw-2;\n" +
		";;sw-2;\n")
	if err != nil {
		t.Fatal(err)
	}
	im := PlanLinks(table, nil, devices, links)
	if c := im.Columns; c["a"] != "Nom" || c["portA"] != "Port" || c["b"] != "Relié à" || c["portB"] != "Port distant" {
		t.Fatalf("%v", c)
	}
	var got []string
	for _, l := range im.Lines {
		got = append(got, l.Action)
	}
	if want := "update add same same add same error error error"; strings.Join(got, " ") != want {
		t.Errorf("got  %v\nwant %s", got, want)
	}
	w := im.Writes()
	if len(w) != 3 || w[0].ID != 50 || w[0].Cable != cable(1, "Et2", 2, "Et48") || w[1].ID != 0 || w[1].Cable != cable(2, "Gi3", 3, "") {
		t.Errorf("%+v", w)
	}
	// The choice of the person wins, an empty one included.
	im = PlanLinks(table, map[string]string{"a": "Nom", "portA": "", "b": "Relié à", "portB": ""}, devices, links)
	if im.Columns["portA"] != "" || im.Lines[0].Action != Unchanged {
		t.Errorf("%+v", im.Lines[0])
	}
}
