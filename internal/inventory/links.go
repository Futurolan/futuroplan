package inventory

import (
	"cmp"
	"slices"
	"strings"
	"unicode/utf8"
)

// End is one side of a cable.
type End struct {
	DeviceID int64  `json:"deviceId"`
	Port     string `json:"port"` // empty when unknown
}

// Cable connects two devices. Their order means nothing.
type Cable struct {
	A End `json:"a"`
	B End `json:"b"`
}

// Clean checks a cable and puts its ends in the order they are stored.
func (c *Cable) Clean() error {
	if c.A.DeviceID == c.B.DeviceID {
		return Refuse("Un équipement ne peut pas être relié à lui-même.")
	}
	for _, p := range []*string{&c.A.Port, &c.B.Port} {
		*p = tidy(*p)
		if utf8.RuneCountInString(*p) > 40 {
			return Refuse("Nom de port trop long : %s…", string([]rune(*p)[:30]))
		}
	}
	if c.A.DeviceID > c.B.DeviceID {
		c.A, c.B = c.B, c.A
	}
	return nil
}

// Same tells whether two clean cables are the same one.
func (c Cable) Same(o Cable) bool {
	return c.pair() == o.pair() && strings.EqualFold(c.A.Port, o.A.Port) && strings.EqualFold(c.B.Port, o.B.Port)
}

func (c Cable) pair() [2]int64 { return [2]int64{c.A.DeviceID, c.B.DeviceID} }

// completes tells whether c only adds ports to those known of the same cable.
func (c Cable) completes(o Cable) bool {
	fits := func(new, old string) bool { return old == "" || strings.EqualFold(new, old) }
	return c.pair() == o.pair() && fits(c.A.Port, o.A.Port) && fits(c.B.Port, o.B.Port)
}

// Origins of a link. One that LLDP created becomes manual once someone changes it.
const (
	OriginManual = "manual"
	OriginLLDP   = "lldp"
)

// Link is a cable of an event.
type Link struct {
	ID int64 `json:"id"`
	Cable
	Origin string `json:"origin"`
}

// LinkColumns are the columns of a file of links, the first match being the
// default choice.
var LinkColumns = []string{"a", "portA", "b", "portB"}

var linkWords = map[string][]string{
	"a":     {"a", "equipement a", "device a", "source", "equipement", "device", "nom", "name", "hostname", "de", "from", "switch"},
	"portA": {"port a", "source port", "port source", "port", "interface", "port local", "local port"},
	"b":     {"b", "equipement b", "device b", "destination", "voisin", "neighbor", "neighbour", "relie a", "uplink", "amont", "vers", "to", "remote", "remote device"},
	"portB": {"port b", "destination port", "port destination", "port voisin", "port distant", "remote port", "neighbor port", "port uplink", "port amont", "uplink port"},
}

// LinkLine is what an import of links does with one line of the file.
type LinkLine struct {
	Line    int    `json:"line"`
	Text    string `json:"text"`
	Action  string `json:"action"`
	Message string `json:"message"`

	id    int64 // of the link to update
	cable Cable
}

// LinkImport is the complete effect of a file of links.
type LinkImport struct {
	Header  []string          `json:"header"`
	Columns map[string]string `json:"columns"`
	Lines   []LinkLine        `json:"lines"`
}

// Writes returns the links to create (no identifier) and to complete.
func (im LinkImport) Writes() (out []Link) {
	for _, l := range im.Lines {
		if l.Action == Add || l.Action == Update {
			out = append(out, Link{ID: l.id, Cable: l.cable})
		}
	}
	return out
}

// PlanLinks works out what a file of links would change. It never removes
// anything. devices are those of the event, by name. columns gives the header
// of each column, nil to guess them.
func PlanLinks(t Table, columns map[string]string, devices []Device, links []Link) LinkImport {
	im := LinkImport{Header: t.Header, Columns: map[string]string{}, Lines: []LinkLine{}}
	index := map[string]int{"": -1}
	for i, h := range t.Header {
		if _, ok := index[h]; !ok {
			index[h] = i
		}
	}
	taken := map[string]bool{}
	for _, c := range LinkColumns {
		if h, ok := columns[c]; ok {
			if _, there := index[h]; there {
				im.Columns[c] = h
				taken[h] = true
			}
		}
	}
	for _, c := range LinkColumns {
		if _, chosen := im.Columns[c]; chosen {
			continue
		}
		im.Columns[c] = ""
		for _, w := range linkWords[c] {
			i := slices.IndexFunc(t.Header, func(h string) bool { return fold(h) == w && !taken[h] })
			if i >= 0 {
				im.Columns[c] = t.Header[i]
				taken[t.Header[i]] = true
				break
			}
		}
	}
	byName := map[string]Device{}
	for _, d := range devices {
		byName[strings.ToLower(d.Name)] = d
	}
	known := slices.Clone(links)
	for _, r := range t.Rows {
		get := func(c string) string { return r.cell(index[im.Columns[c]]) }
		l := LinkLine{Line: r.Line, Action: Invalid}
		a, b := get("a"), get("b")
		l.Text = cmp.Or(a, "?") + " – " + cmp.Or(b, "?")
		l.plan(byName, a, get("portA"), b, get("portB"), &known)
		im.Lines = append(im.Lines, l)
	}
	return im
}

func (l *LinkLine) plan(byName map[string]Device, a, portA, b, portB string, known *[]Link) {
	switch {
	case a == "":
		l.Message = "Le premier équipement manque."
		return
	case b == "":
		// Usual in an inventory: this device is connected to nothing.
		l.Action, l.Message = Unchanged, "Relié à rien."
		return
	}
	ends := [2]End{{Port: portA}, {Port: portB}}
	for i, name := range []string{a, b} {
		d, ok := byName[strings.ToLower(name)]
		if !ok {
			l.Message = name + " n'est pas dans l'inventaire."
			return
		}
		ends[i].DeviceID = d.ID
	}
	l.cable = Cable{ends[0], ends[1]}
	if err := l.cable.Clean(); err != nil {
		l.Message = err.Error()
		return
	}
	for i, k := range *known {
		switch {
		case k.Same(l.cable), k.completes(l.cable):
			l.Action = Unchanged // already known, maybe with more details
			return
		case l.cable.completes(k.Cable):
			l.id, l.Action, l.Message = k.ID, Update, "Ports ajoutés."
			if k.ID == 0 {
				l.Action, l.Message = Invalid, "Ce lien est déjà plus haut dans le fichier, sans ses ports."
				return
			}
			(*known)[i].Cable = l.cable
			return
		}
	}
	l.Action = Add
	*known = append(*known, Link{Cable: l.cable})
}
