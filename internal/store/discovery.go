package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/Futurolan/futuroplan/internal/inventory"
)

func members(devices []Device) []inventory.Member {
	out := make([]inventory.Member, 0, len(devices))
	for _, d := range devices {
		if !d.Archived || d.InUse() {
			out = append(out, inventory.Member{Device: d.Device, InUse: d.InUse()})
		}
	}
	return out
}

func network(ctx context.Context, q rowsQueryer, eventID int64) (k inventory.Network, err error) {
	devices, err := queryDevices(ctx, q, eventID)
	if err != nil {
		return k, err
	}
	k.Members = members(devices)
	if k.Links, err = queryLinks(ctx, q, eventID); err != nil {
		return k, err
	}
	k.Refused, err = queryRefused(ctx, q, eventID)
	return k, err
}

// DiscoveryKnowledge returns what the discoveries are compared with: the
// inventory, and the links of the active event.
func (s *Store) DiscoveryKnowledge(ctx context.Context) (k inventory.Network, err error) {
	eventID, err := eventOf(ctx, s.read, Actor{})
	if err != nil {
		return k, err
	}
	return network(ctx, s.read, eventID)
}

func applyLinks(ctx context.Context, tx *sql.Tx, by Actor, eventID int64, links []inventory.ProposedLink) error {
	for _, l := range links {
		var err error
		if l.LinkID != 0 {
			// The origin stays: when someone typed this link, only its ports were missing.
			err = linkError(execOne(ctx, tx, "UPDATE link SET port_a = ?, port_b = ? WHERE id = ?", l.A.Port, l.B.Port, l.LinkID))
		} else if err = insertLink(ctx, tx, by, eventID, l.Cable, inventory.OriginLLDP); err == nil && !l.Auto {
			err = acceptLink(ctx, tx, eventID, l.Cable)
		}
		if err != nil && !errors.Is(err, errKnownLink) {
			return err
		}
	}
	return nil
}

// robot signs what LLDP creates.
var robot = Actor{Name: "LLDP", Role: Editor}

// FollowLLDP stores the links that LLDP shows, worked out by choose. The result
// is 0 when nothing changed.
func (s *Store) FollowLLDP(ctx context.Context, choose func(inventory.Network) []inventory.ProposedLink) (int64, error) {
	k, err := s.DiscoveryKnowledge(ctx)
	if errors.Is(err, ErrNoEvent) {
		return 0, nil
	}
	if err != nil || len(choose(k)) == 0 { // most of the time: nothing to write
		return 0, err
	}
	return s.recordEvent(ctx, robot, func(tx *sql.Tx, eventID int64) (string, error) {
		k, err := network(ctx, tx, eventID) // it may have changed meanwhile
		if err != nil {
			return "", err
		}
		links := choose(k)
		added := 0
		for _, l := range links {
			if l.LinkID == 0 {
				added++
			}
		}
		label := fmt.Sprintf("Liens vus par LLDP : %d ajoutés, %d mis à jour", added, len(links)-added)
		if len(links) == 1 {
			name, err := s.linkLabel(ctx, tx, links[0].Cable)
			if err != nil {
				return "", err
			}
			label = map[bool]string{true: "Lien vu par LLDP : ", false: "Ports vus par LLDP : "}[added == 1] + name
		}
		return label, applyLinks(ctx, tx, robot, eventID, links)
	})
}

// AcceptDiscovery stores the links and the values that someone accepted, worked
// out again by choose on the current data. What was typed is never replaced.
func (s *Store) AcceptDiscovery(ctx context.Context, by Actor, choose func(inventory.Network) ([]inventory.ProposedLink, []inventory.ProposedField)) (int64, error) {
	return s.recordEvent(ctx, by, func(tx *sql.Tx, eventID int64) (string, error) {
		k, err := network(ctx, tx, eventID)
		if err != nil {
			return "", err
		}
		links, fields := choose(k)
		if len(links)+len(fields) == 0 {
			return "", inventory.Refuse("Ces propositions ne sont plus d'actualité.")
		}
		if err := applyLinks(ctx, tx, by, eventID, links); err != nil {
			return "", err
		}
		for _, f := range fields {
			d, err := readDevice(ctx, tx, f.DeviceID)
			if err != nil {
				return "", err
			}
			target := map[string]*string{"mac": &d.MAC, "vendor": &d.Vendor, "model": &d.Model}[f.Field]
			if target == nil || *target != "" {
				continue
			}
			*target = f.Value
			if err := d.Clean(); err != nil {
				return "", err
			}
			if err := updateDevice(ctx, tx, d.ID, d.Fields); err != nil {
				return "", err
			}
		}
		return fmt.Sprintf("Découverte acceptée : %d liens, %d informations", len(links), len(fields)), nil
	})
}
