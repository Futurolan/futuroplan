package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite" // the driver

	"github.com/Futurolan/futuroplan/internal/store"
	"github.com/Futurolan/futuroplan/migrations"
)

// A trial runs the application on a copy of a real installation, whose devices
// seem to be there. The installation itself is only read.

const (
	inventoryPath = "/inventory"
	databaseName  = "futuroplan.db"
	trialPrefix   = "SIMULATION · "
)

// entry is one device of the active event.
type entry struct {
	Name string `json:"name"`
	Type string `json:"type"`
	Icon string `json:"icon"` // of its role: unlike its name, it says what the role is
	IP   string `json:"ip"`
	Root bool   `json:"root"` // the server is connected to it

	MAC    string `json:"mac"`
	Vendor string `json:"vendor"`
	Model  string `json:"model"`
}

// typedCable is a link typed in the application, with its ports if known.
type typedCable struct{ A, PortA, B, PortB string }

// typedNetwork is what the simulator follows: the active event.
type typedNetwork struct {
	Devices []entry      `json:"devices"`
	Links   []typedCable `json:"links"`
}

func (e entry) tier() tier {
	switch e.Type {
	case "switch":
		switch e.Icon {
		case "core":
			return core
		case "distribution":
			return distribution
		case "servers":
			return servers
		case "access-poe":
			return accessPoE
		}
		return access
	case "ap", "camera":
		return powered
	case "controller", "firewall":
		return central
	}
	return other
}

func devicesOf(list []entry) []*device {
	out := make([]*device, len(list))
	for i, e := range list {
		out[i] = &device{name: e.Name, kind: e.Type, tier: e.tier(), root: e.Root, mac: e.MAC, vendor: e.Vendor, model: e.Model}
		if ip, err := netip.ParseAddr(e.IP); err == nil && ip.Is4() {
			out[i].ip = ip
		}
	}
	return out
}

func openDatabase(path, mode string) (*sql.DB, error) {
	q := url.Values{"mode": {mode}, "_pragma": {"busy_timeout(5000)"}}
	return sql.Open("sqlite", (&url.URL{Scheme: "file", OmitHost: true, Path: path, RawQuery: q.Encode()}).String())
}

// prepare copies the data of an installation, from its last internal copy: it
// is verified, and reading it cannot disturb the running application. The link
// with the online instance is not copied: nothing simulated must reach it.
func prepare(ctx context.Context, w io.Writer, from, to string) error {
	target := filepath.Join(to, databaseName)
	if _, err := os.Stat(target); err == nil {
		_, _ = fmt.Fprintln(w, "Copie déjà en place : elle est reprise telle quelle.")
		return nil
	}
	// Their names begin with their date.
	copies, err := filepath.Glob(filepath.Join(from, "backups", "futuroplan-*.db"))
	if err != nil {
		return err
	}
	if len(copies) == 0 {
		return errors.New("aucune copie interne dans l'installation : la première est faite 15 minutes après un changement")
	}
	last := copies[len(copies)-1]
	info, err := os.Stat(last)
	if err != nil {
		return err
	}
	for _, dir := range []string{"plans", "uploads"} {
		if err := os.RemoveAll(filepath.Join(to, dir)); err != nil { // left by an interrupted copy
			return err
		}
		err := os.CopyFS(filepath.Join(to, dir), os.DirFS(filepath.Join(from, dir)))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	data, err := os.ReadFile(last) // #nosec G304 -- internal path
	if err != nil {
		return err
	}
	tmp := target + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil { // #nosec G703 -- internal path
		return err
	}
	if err := rename(ctx, tmp); err != nil {
		return err
	}
	if err := os.Rename(tmp, target); err != nil {
		return err
	}
	if err := setCommunity(ctx, to); err != nil {
		return errors.Join(err, os.Remove(target)) // the next start copies again
	}
	_, _ = fmt.Fprintf(w, "Installation copiée, dans son état d'il y a %d min.\n", int(time.Since(info.ModTime()).Minutes()))
	return nil
}

// setCommunity gives the copy a community of its own, so that the simulated
// devices are read at once. They accept any.
func setCommunity(ctx context.Context, dir string) (err error) {
	s, err := store.Open(ctx, dir, migrations.FS)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, s.Close()) }()
	return s.SetDefaultCommunity(ctx, fictionalCommunity)
}

// rename marks every event, so that nobody takes the trial for the real thing.
func rename(ctx context.Context, path string) (err error) {
	db, err := openDatabase(path, "rw")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, db.Close()) }()
	if _, err = db.ExecContext(ctx, "UPDATE event SET name = ? || name", trialPrefix); err != nil {
		return err
	}
	// The real communities have nothing to do here.
	if _, err = db.ExecContext(ctx, "DELETE FROM setting WHERE name = 'snmp-community'"); err != nil {
		return err
	}
	var known bool // the installation may be older
	if err = db.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM sqlite_schema WHERE name = 'snmp_community')").Scan(&known); err == nil && known {
		_, err = db.ExecContext(ctx, "DELETE FROM snmp_community")
	}
	return err
}

// follow gives the devices of the active event to the simulator, again and
// again: a device added or changed in the trial answers at once.
func follow(ctx context.Context, dir string) error {
	db, err := openDatabase(filepath.Join(dir, databaseName), "ro")
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()
	for failed := false; ; {
		err := func() error {
			list, err := readNetwork(ctx, db)
			if err != nil {
				return err
			}
			body, err := json.Marshal(list)
			if err != nil {
				return err
			}
			_, err = post(ctx, inventoryPath, body)
			return err
		}()
		if err != nil && !failed {
			slog.Error("inventory not followed", "error", err)
		}
		failed = err != nil
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(2 * time.Second):
		}
	}
}

// readNetwork leaves out the links found by LLDP: they come from the simulated
// cables, which must not depend on them.
func readNetwork(ctx context.Context, db *sql.DB) (n typedNetwork, err error) {
	if n.Devices, err = readInventory(ctx, db); err != nil {
		return n, err
	}
	rows, err := db.QueryContext(ctx, `SELECT a.name, port_a, b.name, port_b FROM link JOIN event ON event.id = event_id AND active
		JOIN device a ON a.id = device_a JOIN device b ON b.id = device_b WHERE origin = 'manual' ORDER BY link.id`)
	if err != nil {
		return n, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var l typedCable
		if err := rows.Scan(&l.A, &l.PortA, &l.B, &l.PortB); err != nil {
			return n, err
		}
		n.Links = append(n.Links, l)
	}
	return n, rows.Err()
}

func readInventory(ctx context.Context, db *sql.DB) ([]entry, error) {
	rows, err := db.QueryContext(ctx, `SELECT device.name, type, COALESCE(device_role.icon, ''), COALESCE(CASE WHEN plan_id IS NULL THEN COALESCE(device.ip, deployment.ip) ELSE deployment.ip END, ''), COALESCE(root, 0), COALESCE(mac, ''), vendor, model
		FROM device JOIN event ON active LEFT JOIN deployment ON event_id = event.id AND device_id = device.id
		LEFT JOIN device_role ON device_role.id = role_id WHERE NOT archived OR plan_id IS NOT NULL
		ORDER BY device.name`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	list := []entry{}
	for rows.Next() {
		var e entry
		if err := rows.Scan(&e.Name, &e.Type, &e.Icon, &e.IP, &e.Root, &e.MAC, &e.Vendor, &e.Model); err != nil {
			return nil, err
		}
		list = append(list, e)
	}
	return list, rows.Err()
}
