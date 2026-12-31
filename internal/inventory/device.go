// Package inventory holds the rules on devices that need no database: checking
// and cleaning the values, and working out what a CSV import would change.
package inventory

import (
	"fmt"
	"net/netip"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Refusal is an error explained to the user, in French.
type Refusal struct{ Message string }

func (r *Refusal) Error() string { return r.Message }

// Refuse builds a Refusal.
func Refuse(format string, args ...any) error {
	return &Refusal{fmt.Sprintf(format, args...)}
}

// Fields are the values of a device that people type or import. An empty text
// or a zero role means unknown.
type Fields struct {
	Name   string `json:"name"`
	Type   string `json:"type"`
	RoleID int64  `json:"roleId"`
	Vendor string `json:"vendor"`
	Model  string `json:"model"`
	MAC    string `json:"mac"`
	IP     string `json:"ip"`
}

// Device is a line of the permanent inventory.
type Device struct {
	ID int64 `json:"id"`
	Fields
	Archived bool `json:"archived"`
}

// Clean normalises the fields, or tells what is wrong with them.
func (f *Fields) Clean() error {
	for _, v := range []*string{&f.Name, &f.Type, &f.Vendor, &f.Model} {
		*v = tidy(*v)
		if utf8.RuneCountInString(*v) > 80 {
			return Refuse("Texte trop long : %s…", string([]rune(*v)[:30]))
		}
	}
	if f.Name == "" {
		return Refuse("Le nom est obligatoire.")
	}
	if f.Type == "" {
		return Refuse("Le type de %s est obligatoire.", f.Name)
	}
	var err error
	if f.MAC, err = ParseMAC(f.MAC); err != nil {
		return err
	}
	f.IP, err = ParseIP(f.IP)
	return err
}

// tidy removes superfluous spaces and invisible characters.
func tidy(s string) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return ' '
		case !unicode.IsPrint(r):
			return -1
		}
		return r
	}, s)
	return strings.Join(strings.Fields(s), " ")
}

// ParseMAC accepts the usual ways to write a MAC address and returns
// aa:bb:cc:dd:ee:ff, or an empty text.
func ParseMAC(s string) (string, error) {
	s = tidy(s)
	if s == "" {
		return "", nil
	}
	hex := strings.ToLower(strings.NewReplacer(":", "", "-", "", ".", "", " ", "").Replace(s))
	valid := len(hex) == 12 && hex != "000000000000" && hex != "ffffffffffff"
	for _, c := range hex {
		valid = valid && strings.ContainsRune("0123456789abcdef", c)
	}
	if !valid {
		return "", Refuse("Adresse MAC invalide : %s", s)
	}
	var parts []string
	for i := 0; i < 12; i += 2 {
		parts = append(parts, hex[i:i+2])
	}
	return strings.Join(parts, ":"), nil
}

// ParseIP returns the usual form of an IP address, or an empty text.
func ParseIP(s string) (string, error) {
	s = tidy(s)
	if s == "" {
		return "", nil
	}
	a, err := netip.ParseAddr(s)
	if err != nil || a.Zone() != "" || a.IsUnspecified() || a.IsMulticast() {
		return "", Refuse("Adresse IP invalide : %s", s)
	}
	return a.Unmap().String(), nil
}

// Series returns the names prefix001, prefix002...
func Series(prefix string, first, last, digits int) ([]string, error) {
	prefix = tidy(prefix)
	switch {
	case prefix == "":
		return nil, Refuse("Le début du nom est obligatoire.")
	case first < 0 || last < first:
		return nil, Refuse("Le dernier numéro doit être supérieur ou égal au premier.")
	case last-first >= 500:
		return nil, Refuse("Une série est limitée à 500 équipements.")
	case digits < 1 || digits > 6:
		return nil, Refuse("Le nombre de chiffres va de 1 à 6.")
	}
	var out []string
	for i := first; i <= last; i++ {
		out = append(out, fmt.Sprintf("%s%0*d", prefix, digits, i))
	}
	return out, nil
}
