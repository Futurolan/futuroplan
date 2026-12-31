package inventory

import (
	"sort"
	"strings"
)

// FieldNames are the fields a column can feed.
var FieldNames = []string{"name", "type", "role", "vendor", "model", "mac", "ip"}

// Kind is what a value of the type column means. That column may hold a role
// too: "Access Switch" is a switch with the access role.
type Kind struct {
	Type   string `json:"type"`
	RoleID int64  `json:"roleId"`
}

// Mapping tells how to read a file. It is remembered for the next import.
type Mapping struct {
	// Columns gives the header of each field, empty when absent.
	Columns map[string]string `json:"columns"`
	// Types and Roles translate the values of these columns.
	Types map[string]Kind  `json:"types"`
	Roles map[string]int64 `json:"roles"`
	// Prefixes gives the type of the devices without one, from their name.
	Prefixes map[string]string `json:"prefixes"`
}

// Known is what the application already has.
type Known struct {
	Devices []Device
	Types   map[string]string // name by key
	Roles   map[int64]string  // name by identifier
}

// Actions of an import on a line.
const (
	Add       = "add"
	Update    = "update"
	Unchanged = "same"
	Invalid   = "error"
)

// Questions that need a yes before the line is applied.
const (
	Replaced = "replaced" // same name, other MAC address
	Renamed  = "renamed"  // same MAC address, other name
)

// Change is one modified field.
type Change struct {
	Field  string `json:"field"`
	Before string `json:"before"`
	After  string `json:"after"`
}

// Line is what the import does with one line of the file.
type Line struct {
	Line     int      `json:"line"`
	Name     string   `json:"name"`
	Action   string   `json:"action"`
	Question string   `json:"question"`
	Accepted bool     `json:"accepted"`
	Changes  []Change `json:"changes"`
	Messages []string `json:"messages"`

	device Device
}

// Write is a device to create (no identifier) or to update.
type Write struct {
	Device
	// NewHardware is set when the same name now designates another machine.
	NewHardware bool
}

// Import is the complete effect of a file.
type Import struct {
	Header  []string `json:"header"`
	Mapping Mapping  `json:"mapping"`
	Lines   []Line   `json:"lines"`
	// Missing are the devices of the inventory absent from the file.
	Missing []string `json:"missing"`
}

func fold(s string) string {
	return strings.NewReplacer("à", "a", "é", "e", "è", "e", "ê", "e", "ô", "o", "œ", "oe", "_", " ", "-", " ").Replace(strings.ToLower(tidy(s)))
}

// Prefix is the start of a name, up to its first digit or separator.
func Prefix(name string) string {
	end := strings.IndexFunc(name, func(r rune) bool { return strings.ContainsRune("-_. 0123456789", r) })
	if end >= 0 {
		name = name[:end]
	}
	return strings.ToLower(name)
}

var columnWords = map[string][]string{
	"name":   {"name", "nom", "hostname", "equipement", "device"},
	"type":   {"type", "categorie", "category"},
	"role":   {"role", "fonction"},
	"vendor": {"vendor", "marque", "constructeur", "fabricant", "brand", "manufacturer"},
	"model":  {"model", "modele"},
	"mac":    {"mac", "adresse mac", "mac address", "@mac"},
	"ip":     {"ip", "adresse ip", "ip address", "ipv4", "@ip", "management ip", "ip management"},
}

var typeWords = []struct{ word, key string }{
	{"camera", "camera"}, {"ipcam", "camera"},
	{"controleur", "controller"}, {"controller", "controller"}, {"wlc", "controller"},
	{"borne", "ap"}, {"access point", "ap"}, {"wifi", "ap"},
	{"firewall", "firewall"}, {"fw", "firewall"}, {"pfsense", "firewall"}, {"tnsr", "firewall"}, {"routeur", "firewall"}, {"router", "firewall"},
	{"tv", "tv"}, {"ecran", "tv"},
	{"switch", "switch"}, {"sw", "switch"},
	{"cam", "camera"},
}

var roleWords = []struct{ word, role string }{
	{"poe", "acces poe"}, {"distri", "distribution"}, {"core", "coeur"}, {"coeur", "coeur"},
	{"serv", "serveurs"}, {"srv", "serveurs"}, {"access", "acces"}, {"acces", "acces"},
}

func (k Known) guessType(value string) string {
	v := fold(value)
	for key, name := range k.Types {
		if v == fold(name) || v == key {
			return key
		}
	}
	for _, w := range typeWords {
		if _, ok := k.Types[w.key]; ok && v != "" && strings.Contains(v, w.word) {
			return w.key
		}
	}
	return ""
}

func (k Known) roleNamed(name string) int64 {
	for id, n := range k.Roles {
		if fold(n) == name {
			return id
		}
	}
	return 0
}

func (k Known) guessRole(value string) int64 {
	v := fold(value)
	if id := k.roleNamed(v); id != 0 {
		return id
	}
	for _, w := range roleWords {
		if strings.Contains(v, w.word) {
			if id := k.roleNamed(w.role); id != 0 {
				return id
			}
		}
	}
	return 0
}

// Complete keeps the choices of m that still make sense for this file, and
// guesses the others.
func (k Known) Complete(t Table, m Mapping) Mapping {
	out := Mapping{Columns: map[string]string{}, Types: map[string]Kind{}, Roles: map[string]int64{}, Prefixes: map[string]string{}}
	index := map[string]int{}
	for i, h := range t.Header {
		if _, ok := index[h]; !ok && h != "" {
			index[h] = i
		}
	}
	taken := map[string]bool{}
	for _, f := range FieldNames {
		header, chosen := m.Columns[f]
		if _, ok := index[header]; chosen && (ok || header == "") {
			out.Columns[f] = header
			taken[header] = true
		}
	}
	for _, f := range FieldNames {
		if _, done := out.Columns[f]; done {
			continue
		}
		out.Columns[f] = ""
		for _, h := range t.Header {
			if h == "" || taken[h] {
				continue
			}
			for _, w := range columnWords[f] {
				if fold(h) == w && out.Columns[f] == "" {
					out.Columns[f] = h
					taken[h] = true
				}
			}
		}
	}

	column := func(f string) int {
		if i, ok := index[out.Columns[f]]; ok {
			return i
		}
		return -1
	}
	for _, r := range t.Rows {
		if v := r.cell(column("type")); v != "" {
			kind, ok := m.Types[v]
			_, known := k.Types[kind.Type]
			if !ok || !known && kind.Type != "" {
				kind = Kind{Type: k.guessType(v)}
				if kind.Type == "switch" {
					kind.RoleID = k.guessRole(v)
				}
			}
			if _, known := k.Roles[kind.RoleID]; !known {
				kind.RoleID = 0
			}
			out.Types[v] = kind
		} else if name := r.cell(column("name")); name != "" {
			p := Prefix(name)
			key, ok := m.Prefixes[p]
			if _, known := k.Types[key]; !ok || !known {
				key = k.guessType(p)
			}
			out.Prefixes[p] = key
		}
		if v := r.cell(column("role")); v != "" {
			id, ok := m.Roles[v]
			if _, known := k.Roles[id]; !ok || !known && id != 0 {
				id = k.guessRole(v)
			}
			out.Roles[v] = id
		}
	}
	return out
}

// Plan works out what the file would change. accepted holds the numbers of the
// lines whose question got a yes. Nothing is ever deleted or emptied.
func (k Known) Plan(t Table, m Mapping, accepted map[int]bool) Import {
	m = k.Complete(t, m)
	out := Import{Header: t.Header, Mapping: m, Lines: []Line{}, Missing: []string{}}
	column := map[string]int{}
	for _, f := range FieldNames {
		column[f] = -1
		for i, h := range t.Header {
			if h != "" && h == m.Columns[f] {
				column[f] = i
				break
			}
		}
	}

	byName, byMAC := map[string]*Device{}, map[string]*Device{}
	for i := range k.Devices {
		d := &k.Devices[i]
		byName[strings.ToLower(d.Name)] = d
		if d.MAC != "" {
			byMAC[d.MAC] = d
		}
	}
	inFile, macInFile := map[string]int{}, map[string]int{}
	for _, r := range t.Rows {
		if n := strings.ToLower(r.cell(column["name"])); n != "" && inFile[n] == 0 {
			inFile[n] = r.Line
		}
	}

	matched := map[int64]bool{}
	for _, r := range t.Rows {
		l := Line{Line: r.Line, Name: r.cell(column["name"]), Changes: []Change{}, Messages: []string{}}
		fail := func(message string) {
			l.Action = Invalid
			l.Messages = append(l.Messages, message)
		}
		k.planLine(&l, r, column, m, byName, byMAC, inFile, macInFile, accepted[r.Line], fail)
		if l.device.ID != 0 {
			matched[l.device.ID] = true
		} else if d := byName[strings.ToLower(l.Name)]; d != nil {
			matched[d.ID] = true // refused line, but present in the file
		}
		out.Lines = append(out.Lines, l)
	}
	for _, d := range k.Devices {
		if !matched[d.ID] && !d.Archived {
			out.Missing = append(out.Missing, d.Name)
		}
	}
	sort.Strings(out.Missing)
	k.warnSharedIPs(out.Lines)
	return out
}

func (k Known) planLine(l *Line, r Row, column map[string]int, m Mapping, byName, byMAC map[string]*Device,
	inFile, macInFile map[string]int, accepted bool, fail func(string)) {
	in := Fields{Name: l.Name, Vendor: r.cell(column["vendor"]), Model: r.cell(column["model"]),
		MAC: r.cell(column["mac"]), IP: r.cell(column["ip"])}
	if in.Name == "" {
		fail("Nom absent.")
		return
	}
	if first := inFile[strings.ToLower(in.Name)]; first != r.Line {
		fail("Nom déjà présent dans le fichier.")
		return
	}
	if v := r.cell(column["type"]); v != "" {
		in.Type, in.RoleID = m.Types[v].Type, m.Types[v].RoleID
	} else {
		in.Type = m.Prefixes[Prefix(in.Name)]
	}
	if v := r.cell(column["role"]); v != "" && m.Roles[v] != 0 {
		in.RoleID = m.Roles[v]
	}

	before := byName[strings.ToLower(in.Name)]
	if before != nil {
		in.Name = before.Name // a difference of case is not a new name
	}
	noType := in.Type == ""
	if noType {
		in.Type = "?" // checked below
	}
	if err := in.Clean(); err != nil {
		fail(err.Error())
		return
	}
	if noType {
		in.Type = ""
	}
	if in.MAC != "" {
		if macInFile[in.MAC] != 0 {
			fail("Adresse MAC déjà présente dans le fichier.")
			return
		}
		macInFile[in.MAC] = r.Line
		if owner := byMAC[in.MAC]; owner != nil && owner != before {
			if before != nil || inFile[strings.ToLower(owner.Name)] != 0 {
				fail("Adresse MAC déjà utilisée par " + owner.Name + ".")
				return
			}
			before = owner
			l.Question = Renamed
		} else if before != nil && before.MAC != "" && before.MAC != in.MAC {
			l.Question = Replaced
		}
	}
	l.Accepted = l.Question != "" && accepted

	if before == nil {
		if in.Type == "" {
			fail("Type inconnu : choisis-le plus haut.")
			return
		}
		l.Action = Add
		l.device = Device{Fields: in}
		l.Changes = k.diff(Fields{}, in)
		return
	}
	merged := merge(before.Fields, in)
	l.device = *before
	l.device.Fields = merged
	l.Changes = k.diff(before.Fields, merged)
	l.Action = Update
	if len(l.Changes) == 0 {
		l.Action = Unchanged
	}
	if before.Archived {
		l.Messages = append(l.Messages, "Archivé dans l'inventaire : il le reste.")
	}
}

// merge applies the imported values. An empty one never erases anything.
func merge(old, in Fields) Fields {
	out := in
	for _, p := range [][2]*string{{&out.Name, &old.Name}, {&out.Type, &old.Type}, {&out.Vendor, &old.Vendor},
		{&out.Model, &old.Model}, {&out.MAC, &old.MAC}, {&out.IP, &old.IP}} {
		if *p[0] == "" {
			*p[0] = *p[1]
		}
	}
	if out.RoleID == 0 {
		out.RoleID = old.RoleID
	}
	return out
}

func (k Known) diff(a, b Fields) []Change {
	out := []Change{}
	add := func(field, before, after string) {
		if before != after {
			out = append(out, Change{field, before, after})
		}
	}
	add("name", a.Name, b.Name)
	add("type", k.Types[a.Type], k.Types[b.Type])
	add("role", k.Roles[a.RoleID], k.Roles[b.RoleID])
	add("vendor", a.Vendor, b.Vendor)
	add("model", a.Model, b.Model)
	add("mac", a.MAC, b.MAC)
	add("ip", a.IP, b.IP)
	return out
}

// applies tells whether the line is written.
func (l Line) applies() bool {
	return (l.Action == Add || l.Action == Update) && (l.Question == "" || l.Accepted)
}

func (k Known) warnSharedIPs(lines []Line) {
	owners := map[string][]string{}
	written := map[int64]bool{}
	for _, l := range lines {
		if l.applies() {
			written[l.device.ID] = true
			if l.device.IP != "" {
				owners[l.device.IP] = append(owners[l.device.IP], l.device.Name)
			}
		}
	}
	for _, d := range k.Devices {
		if d.IP != "" && !d.Archived && !written[d.ID] {
			owners[d.IP] = append(owners[d.IP], d.Name)
		}
	}
	for i := range lines {
		l := &lines[i]
		if l.Action == Invalid || l.device.IP == "" {
			continue
		}
		for _, n := range owners[l.device.IP] {
			if n != l.device.Name {
				l.Messages = append(l.Messages, "Adresse IP "+l.device.IP+" aussi utilisée par "+n+".")
				break
			}
		}
	}
}

// Writes returns the devices to store.
func (i Import) Writes() []Write {
	var out []Write
	for _, l := range i.Lines {
		if l.applies() {
			out = append(out, Write{l.device, l.Question == Replaced})
		}
	}
	return out
}

// Present returns the devices already in the inventory that the file names and
// that are not refused, whether they change or not.
func (i Import) Present() []int64 {
	var out []int64
	for _, l := range i.Lines {
		if l.device.ID != 0 && l.Action != Invalid && (l.Question == "" || l.Accepted) {
			out = append(out, l.device.ID)
		}
	}
	return out
}
