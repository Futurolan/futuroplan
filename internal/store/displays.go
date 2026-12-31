package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/Futurolan/futuroplan/internal/inventory"
)

// DisplaySettings are what a screen shows.
type DisplaySettings struct {
	Theme string `json:"theme"` // auto, light or dark
	// Plans are shown in turn, all those of the event when empty.
	Plans []int64 `json:"plans"`
	// Seconds is how long each plan stays.
	Seconds int  `json:"seconds"`
	Links   bool `json:"links"`
	// IPs is off unless asked: the public may see the screen.
	IPs bool `json:"ips"`
	// Separate shows every device, even if some overlap, instead of grouping them.
	Separate bool `json:"separate"`
}

// Check refuses the values that make no sense.
func (d DisplaySettings) Check() error {
	switch {
	case !slices.Contains([]string{"auto", "light", "dark"}, d.Theme):
		return inventory.Refuse("Thème inconnu.")
	case d.Seconds < 5 || d.Seconds > 600:
		return inventory.Refuse("Chaque plan reste de 5 à 600 secondes.")
	case len(d.Plans) > 100:
		return inventory.Refuse("Trop de plans.")
	}
	return nil
}

// Display is a screen that shows the plans without anyone signed in.
type Display struct {
	ID        int64           `json:"id"`
	Name      string          `json:"name"`
	Settings  DisplaySettings `json:"settings"`
	CreatedAt time.Time       `json:"createdAt"`
	CreatedBy string          `json:"createdBy"`
}

const displayColumns = "id, name, settings, created_at, created_by"

func scanDisplay(scan func(...any) error) (d Display, err error) {
	var settings string
	var created int64
	if err := scan(&d.ID, &d.Name, &settings, &created, &d.CreatedBy); err != nil {
		return d, err
	}
	d.CreatedAt = time.Unix(created, 0).UTC()
	err = json.Unmarshal([]byte(settings), &d.Settings)
	if d.Settings.Plans == nil {
		d.Settings.Plans = []int64{}
	}
	return d, err
}

// Displays returns all of them, by name.
func (s *Store) Displays(ctx context.Context) ([]Display, error) {
	out := []Display{}
	err := each(ctx, s.read, "SELECT "+displayColumns+" FROM display ORDER BY name", func(scan func(...any) error) error {
		d, err := scanDisplay(scan)
		out = append(out, d)
		return err
	})
	return out, err
}

// DisplayByToken returns the screen that holds a token, or ErrNotFound.
func (s *Store) DisplayByToken(ctx context.Context, tokenHash []byte) (Display, error) {
	d, err := scanDisplay(s.read.QueryRowContext(ctx, "SELECT "+displayColumns+" FROM display WHERE token_hash = ?", tokenHash).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return d, err
}

var errDisplayName = inventory.Refuse("Une TV porte déjà ce nom.")

func settingsText(d DisplaySettings) (string, error) {
	if err := d.Check(); err != nil {
		return "", err
	}
	v, err := json.Marshal(d)
	return string(v), err
}

// AddDisplay accepts a screen.
func (s *Store) AddDisplay(ctx context.Context, by Actor, name string, tokenHash []byte, d DisplaySettings) error {
	v, err := settingsText(d)
	if err != nil {
		return err
	}
	err = s.execOne(ctx, "INSERT INTO display (name, token_hash, settings, created_at, created_by) VALUES (?, ?, ?, ?, ?)",
		name, tokenHash, v, time.Now().Unix(), by.Name)
	if isUnique(err) {
		return errDisplayName
	}
	return err
}

// UpdateDisplay changes what a screen shows.
func (s *Store) UpdateDisplay(ctx context.Context, id int64, name string, d DisplaySettings) error {
	v, err := settingsText(d)
	if err != nil {
		return err
	}
	err = s.execOne(ctx, "UPDATE display SET name = ?, settings = ? WHERE id = ?", name, v, id)
	if isUnique(err) {
		return errDisplayName
	}
	return err
}

// DeleteDisplay revokes a screen: its token no longer opens anything.
func (s *Store) DeleteDisplay(ctx context.Context, id int64) error {
	return s.execOne(ctx, "DELETE FROM display WHERE id = ?", id)
}

// DisplayState is the state as a screen may see it: the active event only, and
// nothing that it does not show.
func (s *Store) DisplayState(ctx context.Context, d DisplaySettings) (State, error) {
	st, err := s.State(ctx, 0)
	if err != nil {
		return st, err
	}
	st.Events = slices.DeleteFunc(st.Events, func(e Event) bool { return e.ID != st.EventID })
	st.Devices = slices.DeleteFunc(st.Devices, func(d Device) bool { return !d.InUse() })
	for i := range st.Devices {
		v := &st.Devices[i]
		v.MAC, v.IP, v.Vendor = "", "", ""
		v.Deployment.PlacedBy, v.Deployment.MaintenanceBy = "", ""
		if !d.IPs {
			v.Deployment.IP = ""
		}
	}
	for i := range st.Plans {
		p := &st.Plans[i]
		p.Versions = slices.DeleteFunc(p.Versions, func(v PlanVersion) bool { return v.ID != p.VersionID })
	}
	if !d.Links {
		st.Links = []inventory.Link{}
	}
	return st, nil
}
