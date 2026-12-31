package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/Futurolan/futuroplan/internal/inventory"
	"github.com/Futurolan/futuroplan/internal/state"
)

func queryLinks(ctx context.Context, q rowsQueryer, eventID int64) ([]inventory.Link, error) {
	out := []inventory.Link{}
	err := each(ctx, q, "SELECT id, device_a, port_a, device_b, port_b, origin FROM link WHERE event_id = ? ORDER BY id", func(scan func(...any) error) error {
		var l inventory.Link
		defer func() { out = append(out, l) }()
		return scan(&l.ID, &l.A.DeviceID, &l.A.Port, &l.B.DeviceID, &l.B.Port, &l.Origin)
	}, eventID)
	return out, err
}

func insertLink(ctx context.Context, tx *sql.Tx, by Actor, eventID int64, c inventory.Cable, origin string) error {
	if err := c.Clean(); err != nil {
		return err
	}
	if origin == inventory.OriginManual {
		if err := acceptLink(ctx, tx, eventID, c); err != nil {
			return err
		}
	}
	if err := engage(ctx, tx, eventID, c.A.DeviceID, c.B.DeviceID); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO link (event_id, device_a, port_a, device_b, port_b, origin, created_at, created_by)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, eventID, c.A.DeviceID, c.A.Port, c.B.DeviceID, c.B.Port, origin, time.Now().Unix(), by.Name)
	return linkError(err)
}

func linkError(err error) error {
	switch {
	case isUnique(err):
		return errKnownLink
	case isConstraint(err):
		return inventory.Refuse("Un des deux équipements est archivé ou n'existe plus.")
	}
	return err
}

var errKnownLink = inventory.Refuse("Ce lien existe déjà.")

func (s *Store) linkLabel(ctx context.Context, tx *sql.Tx, c inventory.Cable) (string, error) {
	a, err := readDevice(ctx, tx, c.A.DeviceID)
	if err != nil {
		return "", err
	}
	b, err := readDevice(ctx, tx, c.B.DeviceID)
	return a.Name + " – " + b.Name, err
}

// AddLinks connects devices of the event. Among several, those already
// connected are left alone.
func (s *Store) AddLinks(ctx context.Context, by Actor, list []inventory.Cable) (int64, error) {
	if len(list) == 0 {
		return 0, inventory.Refuse("Aucun lien à créer.")
	}
	return s.recordEvent(ctx, by, func(tx *sql.Tx, eventID int64) (string, error) {
		known, err := queryLinks(ctx, tx, eventID)
		if err != nil {
			return "", err
		}
		linked := map[[2]int64]bool{}
		for _, l := range known {
			linked[[2]int64{l.A.DeviceID, l.B.DeviceID}] = true
		}
		for _, c := range list {
			if err := c.Clean(); err != nil {
				return "", err
			}
			if len(list) > 1 && linked[[2]int64{c.A.DeviceID, c.B.DeviceID}] {
				continue
			}
			if c.A.Port+c.B.Port == "" && linked[[2]int64{c.A.DeviceID, c.B.DeviceID}] {
				return "", errKnownLink // a second cable is told by its ports
			}
			if err := insertLink(ctx, tx, by, eventID, c, inventory.OriginManual); err != nil {
				return "", err
			}
		}
		if len(list) > 1 {
			return fmt.Sprintf("Ajout de liens : %d équipements", len(list)), nil
		}
		name, err := s.linkLabel(ctx, tx, list[0])
		return "Lien ajouté : " + name, err
	})
}

// eventLink reads a link of the event the person works on.
func eventLink(ctx context.Context, tx *sql.Tx, eventID, id int64) (c inventory.Cable, err error) {
	err = tx.QueryRowContext(ctx, "SELECT device_a, port_a, device_b, port_b FROM link WHERE id = ? AND event_id = ?", id, eventID).
		Scan(&c.A.DeviceID, &c.A.Port, &c.B.DeviceID, &c.B.Port)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return c, err
}

// SetLinkPorts changes the ports of a link. ports are those of both devices.
func (s *Store) SetLinkPorts(ctx context.Context, by Actor, id int64, ports inventory.Cable) (int64, error) {
	if err := ports.Clean(); err != nil {
		return 0, err
	}
	return s.recordEvent(ctx, by, func(tx *sql.Tx, eventID int64) (string, error) {
		c, err := eventLink(ctx, tx, eventID, id)
		if err != nil {
			return "", err
		}
		if c.A.DeviceID != ports.A.DeviceID || c.B.DeviceID != ports.B.DeviceID {
			return "", inventory.Refuse("Ce lien ne relie plus ces équipements.")
		}
		if err := setPorts(ctx, tx, id, ports); err != nil {
			return "", err
		}
		name, err := s.linkLabel(ctx, tx, c)
		return "Ports du lien " + name, err
	})
}

func setPorts(ctx context.Context, tx *sql.Tx, id int64, c inventory.Cable) error {
	// Checked by someone: it is no longer only a discovery.
	return linkError(execOne(ctx, tx, "UPDATE link SET port_a = ?, port_b = ?, origin = ? WHERE id = ?", c.A.Port, c.B.Port, inventory.OriginManual, id))
}

// refuseLink remembers that someone does not want a link, and accepts it again.
func refuseLink(ctx context.Context, tx *sql.Tx, eventID int64, c inventory.Cable) error {
	_, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO refused_link (event_id, device_a, port_a, device_b, port_b) VALUES (?, ?, ?, ?, ?)",
		eventID, c.A.DeviceID, c.A.Port, c.B.DeviceID, c.B.Port)
	return err
}

func acceptLink(ctx context.Context, tx *sql.Tx, eventID int64, c inventory.Cable) error {
	_, err := tx.ExecContext(ctx, "DELETE FROM refused_link WHERE event_id = ? AND device_a = ? AND device_b = ?", eventID, c.A.DeviceID, c.B.DeviceID)
	return err
}

func queryRefused(ctx context.Context, q rowsQueryer, eventID int64) (out []inventory.Cable, err error) {
	err = each(ctx, q, "SELECT device_a, port_a, device_b, port_b FROM refused_link WHERE event_id = ?", func(scan func(...any) error) error {
		var c inventory.Cable
		defer func() { out = append(out, c) }()
		return scan(&c.A.DeviceID, &c.A.Port, &c.B.DeviceID, &c.B.Port)
	}, eventID)
	return out, err
}

// DeleteLink removes a link. LLDP does not create it again, unless gone tells
// that the cable is known to be elsewhere: it may come back one day.
func (s *Store) DeleteLink(ctx context.Context, by Actor, id int64, gone bool) (int64, error) {
	return s.recordEvent(ctx, by, func(tx *sql.Tx, eventID int64) (string, error) {
		c, err := eventLink(ctx, tx, eventID, id)
		if err != nil {
			return "", err
		}
		if err := execOne(ctx, tx, "DELETE FROM link WHERE id = ?", id); err != nil {
			return "", err
		}
		if !gone {
			if err := refuseLink(ctx, tx, eventID, c); err != nil {
				return "", err
			}
		}
		name, err := s.linkLabel(ctx, tx, c)
		return "Lien supprimé : " + name, err
	})
}

// withdraw removes all that an event knows of a device, with its links.
func withdraw(ctx context.Context, tx *sql.Tx, eventID, id int64) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM link WHERE event_id = ?1 AND (device_a = ?2 OR device_b = ?2)", eventID, id); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, "DELETE FROM deployment WHERE event_id = ? AND device_id = ?", eventID, id)
	return err
}

// moveLinks gives the links of a device to the one that takes its place. They
// are created again rather than changed, so that undoing can remove the new
// device first.
func moveLinks(ctx context.Context, tx *sql.Tx, by Actor, eventID, from, to int64) error {
	links, err := queryLinks(ctx, tx, eventID)
	if err != nil {
		return err
	}
	for _, l := range links {
		c := l.Cable
		switch from {
		case c.A.DeviceID:
			c.A.DeviceID = to
		case c.B.DeviceID:
			c.B.DeviceID = to
		default:
			continue
		}
		if err := execOne(ctx, tx, "DELETE FROM link WHERE id = ?", l.ID); err != nil {
			return err
		}
		if c.A.DeviceID == c.B.DeviceID {
			continue // both were linked together
		}
		if err := insertLink(ctx, tx, by, eventID, c, l.Origin); err != nil && !errors.Is(err, errKnownLink) {
			return err
		}
	}
	return nil
}

// eventDevices returns those that can be linked: all but the archived ones, unless
// the event used them.
func eventDevices(ctx context.Context, q rowsQueryer, eventID int64) (out []inventory.Device, err error) {
	all, err := queryDevices(ctx, q, eventID)
	for _, d := range all {
		if d.Deployment != nil || !d.Archived {
			out = append(out, d.Device)
		}
	}
	return out, err
}

func linkKnowledge(ctx context.Context, q rowsQueryer, eventID int64) ([]inventory.Device, []inventory.Link, error) {
	devices, err := eventDevices(ctx, q, eventID)
	if err != nil {
		return nil, nil, err
	}
	links, err := queryLinks(ctx, q, eventID)
	return devices, links, err
}

// LinkKnowledge returns what an import of links is compared with: the devices
// and the links of the event.
func (s *Store) LinkKnowledge(ctx context.Context, by Actor) ([]inventory.Device, []inventory.Link, error) {
	eventID, err := eventOf(ctx, s.read, by)
	if err != nil {
		return nil, nil, err
	}
	return linkKnowledge(ctx, s.read, eventID)
}

// ImportLinks stores an import of links, worked out again by plan on the
// current data.
func (s *Store) ImportLinks(ctx context.Context, by Actor, plan func([]inventory.Device, []inventory.Link) (inventory.LinkImport, error)) (int64, error) {
	if err := s.Backup(ctx, BackupImport); err != nil {
		return 0, err
	}
	return s.recordEvent(ctx, by, func(tx *sql.Tx, eventID int64) (string, error) {
		devices, links, err := linkKnowledge(ctx, tx, eventID)
		if err != nil {
			return "", err
		}
		im, err := plan(devices, links)
		if err != nil {
			return "", err
		}
		added, updated := 0, 0
		for _, l := range im.Writes() {
			if l.ID == 0 {
				err = insertLink(ctx, tx, by, eventID, l.Cable, inventory.OriginManual)
				added++
			} else {
				err = setPorts(ctx, tx, l.ID, l.Cable)
				updated++
			}
			if err != nil {
				return "", err
			}
		}
		return fmt.Sprintf("Import de liens : %d ajoutés, %d complétés", added, updated), nil
	})
}

// SetRoot tells whether the server is connected to a device. It has one cable:
// it must be told as removed from a device before being on another one.
func (s *Store) SetRoot(ctx context.Context, by Actor, id int64, root bool) (int64, error) {
	eventID, err := eventOf(ctx, s.read, by)
	if err != nil {
		return 0, err
	}
	return s.record(ctx, by, eventID, Administrator, func(tx *sql.Tx) (string, error) {
		d, err := readDevice(ctx, tx, id)
		if err != nil {
			return "", err
		}
		if root {
			var other string
			err := tx.QueryRowContext(ctx, `SELECT device.name FROM deployment JOIN device ON device.id = device_id
				WHERE event_id = ? AND root AND device_id <> ? LIMIT 1`, eventID, id).Scan(&other)
			if err == nil {
				return "", inventory.Refuse("Le serveur est déjà raccordé à %s. Décoche-le d'abord dans sa fiche.", other)
			}
			if !errors.Is(err, sql.ErrNoRows) {
				return "", err
			}
		}
		if root {
			if err := engage(ctx, tx, eventID, id); err != nil {
				return "", err
			}
		}
		err = execOne(ctx, tx, "UPDATE deployment SET root = ? WHERE event_id = ? AND device_id = ?", root, eventID, id)
		if errors.Is(err, ErrNotFound) {
			return "", inventory.Refuse("%s ne sert pas dans cet événement.", d.Name)
		}
		if root {
			return d.Name + " : raccordé au serveur", err
		}
		return d.Name + " : n'est plus raccordé au serveur", err
	})
}

const patienceSetting = "patience"

// patience is stored in minutes.
func patience(ctx context.Context, q queryer) (time.Duration, error) {
	var v string
	err := q.QueryRowContext(ctx, "SELECT value FROM setting WHERE name = ?", patienceSetting).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return state.DefaultPatience, nil
	}
	if err != nil {
		return 0, err
	}
	var minutes int
	err = json.Unmarshal([]byte(v), &minutes)
	return time.Duration(minutes) * time.Minute, err
}

// SetPatience changes the time left to a device to start, once what it is
// linked to is up.
func (s *Store) SetPatience(ctx context.Context, minutes int) error {
	if minutes < 1 || minutes > 60 {
		return inventory.Refuse("Le délai va de 1 à 60 minutes.")
	}
	return s.tx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "INSERT INTO setting VALUES (?1, ?2) ON CONFLICT (name) DO UPDATE SET value = ?2", patienceSetting, fmt.Sprint(minutes))
		return err
	})
}
