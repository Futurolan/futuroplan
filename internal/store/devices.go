package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Futurolan/futuroplan/internal/inventory"
)

// Deployment is what an event adds to a device. The whole inventory is available
// to every event: a device without a deployment, or not placed, is a spare.
type Deployment struct {
	// IP is the usual address until the device is placed.
	IP       string     `json:"ip"`
	PlanID   int64      `json:"planId"` // 0 when not placed
	X        float64    `json:"x"`
	Y        float64    `json:"y"`
	PlacedAt *time.Time `json:"placedAt"`
	PlacedBy string     `json:"placedBy"`
	// Maintenance is when it was set aside, nil when it is not.
	MaintenanceAt *time.Time `json:"maintenanceAt"`
	MaintenanceBy string     `json:"maintenanceBy"`
	// Root tells that the server is connected to it.
	Root bool `json:"root"`
}

// Device is a line of the inventory, with its part in the event shown.
type Device struct {
	inventory.Device
	Rules Rules `json:"rules"`
	// OwnCommunity tells that it has its own SNMP community, never which one.
	OwnCommunity bool        `json:"ownCommunity"`
	Deployment   *Deployment `json:"deployment"`
}

// InUse tells whether the event relies on the device, which is then monitored.
// The others are spares.
func (d Device) InUse() bool {
	return d.Deployment != nil && d.Deployment.PlanID != 0
}

// DeviceType is a category of equipment. The list is fixed.
type DeviceType struct {
	Key  string `json:"key"`
	Name string `json:"name"`
	Icon string `json:"icon"`
}

// DeviceRole is managed by the administrator.
type DeviceRole struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Icon string `json:"icon"`
}

// State is all that the interface shows, read at one instant. The plans and the
// deployments are those of one event.
type State struct {
	EventID int64        `json:"eventId"`
	Events  []Event      `json:"events"`
	Plans   []Plan       `json:"plans"`
	Devices []Device     `json:"devices"`
	Types   []DeviceType `json:"types"`
	Roles   []DeviceRole `json:"roles"`
	// Rules are the default ones.
	Rules Rules `json:"rules"`
	// Links are those of the event shown.
	Links []inventory.Link `json:"links"`
	// Patience is in minutes, see SetPatience.
	Patience int          `json:"patience"`
	SNMP     SNMPSettings `json:"snmp"`
}

// State reads the inventory and an event: the active one if eventID is 0 or no
// longer exists.
func (s *Store) State(ctx context.Context, eventID int64) (st State, err error) {
	tx, err := s.read.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return st, err
	}
	defer func() { _ = tx.Rollback() }()
	if st.Events, err = s.events(ctx, tx); err != nil {
		return st, err
	}
	for _, e := range st.Events {
		if e.ID == eventID || e.Active && st.EventID == 0 {
			st.EventID = e.ID
		}
	}
	eventID = st.EventID
	if st.Plans, err = queryPlans(ctx, tx, eventID); err != nil {
		return st, err
	}
	if st.Devices, err = queryDevices(ctx, tx, eventID); err != nil {
		return st, err
	}
	if st.Rules, err = defaultRules(ctx, tx); err != nil {
		return st, err
	}
	if st.Links, err = queryLinks(ctx, tx, eventID); err != nil {
		return st, err
	}
	wait, err := patience(ctx, tx)
	if err != nil {
		return st, err
	}
	st.Patience = int(wait.Minutes())
	common, _, lost, err := s.communities(ctx, tx)
	if err != nil {
		return st, err
	}
	st.SNMP = SNMPSettings{Default: common != "", Lost: lost}
	st.Types, st.Roles, err = queryKinds(ctx, tx)
	return st, err
}

// eventAddress is the address of a device in an event: the usual one until it is
// placed, then the one it had at that moment, or that someone typed since.
const eventAddress = "CASE WHEN plan_id IS NULL THEN COALESCE(device.ip, deployment.ip) ELSE deployment.ip END"

func queryDevices(ctx context.Context, q rowsQueryer, eventID int64) ([]Device, error) {
	rows, err := q.QueryContext(ctx, `SELECT device.id, name, type, COALESCE(role_id, 0), vendor, model, COALESCE(mac, ''), COALESCE(device.ip, ''), archived,
		COALESCE(ping_interval, 0), COALESCE(ping_failures, 0), COALESCE(ping_successes, 0), maintenance_at, COALESCE(maintenance_by, ''),
		deployment.id IS NOT NULL, COALESCE(`+eventAddress+`, ''), COALESCE(plan_id, 0), COALESCE(x, 0), COALESCE(y, 0), placed_at, COALESCE(placed_by, ''), COALESCE(root, 0),
		EXISTS (SELECT 1 FROM snmp_community AS c WHERE c.device_id = device.id)
		FROM device LEFT JOIN deployment ON device_id = device.id AND event_id = ? ORDER BY name`, eventID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []Device{}
	for rows.Next() {
		var d Device
		var p Deployment
		var deployed bool
		var placed, maintenance sql.NullInt64
		if err := rows.Scan(&d.ID, &d.Name, &d.Type, &d.RoleID, &d.Vendor, &d.Model, &d.MAC, &d.IP, &d.Archived,
			&d.Rules.Interval, &d.Rules.Failures, &d.Rules.Successes, &maintenance, &p.MaintenanceBy,
			&deployed, &p.IP, &p.PlanID, &p.X, &p.Y, &placed, &p.PlacedBy, &p.Root, &d.OwnCommunity); err != nil {
			return nil, err
		}
		if placed.Valid {
			at := time.Unix(placed.Int64, 0).UTC()
			p.PlacedAt = &at
		}
		if maintenance.Valid {
			at := time.Unix(maintenance.Int64, 0).UTC()
			p.MaintenanceAt = &at
		}
		if deployed {
			d.Deployment = &p
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func queryKinds(ctx context.Context, q rowsQueryer) (types []DeviceType, roles []DeviceRole, err error) {
	err = each(ctx, q, "SELECT key, name, icon FROM device_type ORDER BY position", func(scan func(...any) error) error {
		var t DeviceType
		defer func() { types = append(types, t) }()
		return scan(&t.Key, &t.Name, &t.Icon)
	})
	if err != nil {
		return nil, nil, err
	}
	roles = []DeviceRole{}
	err = each(ctx, q, "SELECT id, name, icon FROM device_role ORDER BY position, id", func(scan func(...any) error) error {
		var r DeviceRole
		defer func() { roles = append(roles, r) }()
		return scan(&r.ID, &r.Name, &r.Icon)
	})
	return types, roles, err
}

func each(ctx context.Context, q rowsQueryer, query string, fn func(scan func(...any) error) error, args ...any) error {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		if err := fn(rows.Scan); err != nil {
			return err
		}
	}
	return rows.Err()
}

// recordEvent records a change on the inventory, and on the event of the actor if
// there is one (eventID is 0 otherwise).
func (s *Store) recordEvent(ctx context.Context, by Actor, fn func(tx *sql.Tx, eventID int64) (string, error)) (int64, error) {
	eventID, err := eventOf(ctx, s.read, by)
	if err != nil && !errors.Is(err, ErrNoEvent) {
		return 0, err
	}
	return s.record(ctx, by, eventID, Editor, func(tx *sql.Tx) (string, error) { return fn(tx, eventID) })
}

func deviceError(err error, f inventory.Fields) error {
	if !isUnique(err) {
		if isConstraint(err) {
			return inventory.Refuse("Type ou rôle inconnu.")
		}
		return err
	}
	if strings.Contains(err.Error(), "device.mac") {
		return inventory.Refuse("L'adresse MAC %s est déjà utilisée par un autre équipement.", f.MAC)
	}
	return inventory.Refuse("Un équipement s'appelle déjà %s.", f.Name)
}

func insertDevice(ctx context.Context, tx *sql.Tx, f inventory.Fields) (id int64, err error) {
	err = tx.QueryRowContext(ctx, `INSERT INTO device (name, type, role_id, vendor, model, mac, ip, created_at)
		VALUES (?, ?, NULLIF(?, 0), ?, ?, NULLIF(?, ''), NULLIF(?, ''), ?) RETURNING id`,
		f.Name, f.Type, f.RoleID, f.Vendor, f.Model, f.MAC, f.IP, time.Now().Unix()).Scan(&id)
	return id, deviceError(err, f)
}

func updateDevice(ctx context.Context, tx *sql.Tx, id int64, f inventory.Fields) error {
	return deviceError(execOne(ctx, tx, `UPDATE device SET name = ?, type = ?, role_id = NULLIF(?, 0), vendor = ?, model = ?,
		mac = NULLIF(?, ''), ip = NULLIF(?, '') WHERE id = ?`,
		f.Name, f.Type, f.RoleID, f.Vendor, f.Model, f.MAC, f.IP, id), f)
}

func readDevice(ctx context.Context, q queryer, id int64) (d inventory.Device, err error) {
	d.ID = id
	err = q.QueryRowContext(ctx, `SELECT name, type, COALESCE(role_id, 0), vendor, model, COALESCE(mac, ''), COALESCE(ip, ''), archived
		FROM device WHERE id = ?`, id).Scan(&d.Name, &d.Type, &d.RoleID, &d.Vendor, &d.Model, &d.MAC, &d.IP, &d.Archived)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return d, err
}

// engage gives devices a row in an event, to place or link them. Those that have
// one do not change.
func engage(ctx context.Context, tx *sql.Tx, eventID int64, ids ...int64) error {
	if eventID == 0 {
		return ErrNoEvent
	}
	for _, id := range ids {
		if _, err := tx.ExecContext(ctx, `INSERT INTO deployment (event_id, device_id, ip)
			SELECT ?, id, ip FROM device WHERE id = ? AND NOT archived ON CONFLICT DO NOTHING`, eventID, id); err != nil {
			return err
		}
	}
	return nil
}

// CreateDevices adds devices to the inventory.
func (s *Store) CreateDevices(ctx context.Context, by Actor, list []inventory.Fields) (ids []int64, operation int64, err error) {
	operation, err = s.recordEvent(ctx, by, func(tx *sql.Tx, _ int64) (string, error) {
		ids = nil
		for _, f := range list {
			id, err := insertDevice(ctx, tx, f)
			if err != nil {
				return "", err
			}
			ids = append(ids, id)
		}
		label := "Création de " + list[0].Name
		if len(list) > 1 {
			label = fmt.Sprintf("Création de %d équipements, de %s à %s", len(list), list[0].Name, list[len(list)-1].Name)
		}
		return label, nil
	})
	return ids, operation, err
}

// UpdateDevice changes a device. eventIP, when not nil, is its address in the
// event, which the usual address never changes by itself.
func (s *Store) UpdateDevice(ctx context.Context, by Actor, id int64, f inventory.Fields, eventIP *string) (int64, error) {
	return s.recordEvent(ctx, by, func(tx *sql.Tx, eventID int64) (string, error) {
		if err := updateDevice(ctx, tx, id, f); err != nil {
			return "", err
		}
		if eventIP != nil {
			if _, err := tx.ExecContext(ctx, "UPDATE deployment SET ip = NULLIF(?, '') WHERE event_id = ? AND device_id = ?", *eventIP, eventID, id); err != nil {
				return "", err
			}
		}
		return "Modification de " + f.Name, nil
	})
}

// Bulk actions on devices.
const (
	// BulkWithdraw removes devices from the plans.
	BulkWithdraw = "withdraw"
	BulkArchive  = "archive"
	BulkRestore  = "restore"
	BulkDelete   = "delete"
	BulkRole     = "role"
	// Maintenance sets devices aside, service puts them back.
	BulkMaintenance = "maintenance"
	BulkService     = "service"
)

// Bulk applies one action to several devices.
func (s *Store) Bulk(ctx context.Context, by Actor, action string, ids []int64, roleID int64) (int64, error) {
	labels := map[string]string{
		BulkWithdraw: "Retrait du plan", BulkArchive: "Archivage",
		BulkRestore: "Sortie des archives", BulkDelete: "Suppression", BulkRole: "Changement de rôle",
		BulkMaintenance: "Mise en maintenance", BulkService: "Fin de maintenance",
	}
	if labels[action] == "" {
		return 0, inventory.Refuse("Action inconnue.")
	}
	if action == BulkArchive {
		by.Event = 0
	}
	return s.recordEvent(ctx, by, func(tx *sql.Tx, eventID int64) (string, error) {
		var last string
		for _, id := range ids {
			d, err := readDevice(ctx, tx, id)
			if err != nil {
				return "", err
			}
			last = d.Name
			switch action {
			case BulkWithdraw:
				err = unplace(ctx, tx, "event_id = ? AND device_id = ?", eventID, id)
			case BulkArchive:
				// Out of order: withdrawn from the event in progress. The past ones keep it.
				if err = withdraw(ctx, tx, eventID, id); err == nil {
					_, err = tx.ExecContext(ctx, "UPDATE device SET archived = 1 WHERE id = ?", id)
				}
			case BulkRestore:
				_, err = tx.ExecContext(ctx, "UPDATE device SET archived = 0 WHERE id = ?", id)
			case BulkDelete:
				if err = forgetUnused(ctx, tx, id); err != nil {
					return "", err
				}
				if _, err = tx.ExecContext(ctx, "DELETE FROM device WHERE id = ?", id); isConstraint(err) {
					return "", inventory.Refuse("%s a déjà servi dans un événement : archive-le au lieu de le supprimer.", d.Name)
				}
			case BulkMaintenance:
				_, err = tx.ExecContext(ctx, `UPDATE deployment SET maintenance_at = ?, maintenance_by = ?
					WHERE event_id = ? AND device_id = ? AND maintenance_at IS NULL AND plan_id IS NOT NULL`, time.Now().Unix(), by.Name, eventID, id)
			case BulkService:
				_, err = tx.ExecContext(ctx, "UPDATE deployment SET maintenance_at = NULL, maintenance_by = NULL WHERE event_id = ? AND device_id = ?", eventID, id)
			case BulkRole:
				d.RoleID = roleID
				err = updateDevice(ctx, tx, id, d.Fields)
			}
			if err != nil {
				return "", err
			}
		}
		if len(ids) == 1 {
			return labels[action] + " : " + last, nil
		}
		return fmt.Sprintf("%s : %d équipements", labels[action], len(ids)), nil
	})
}

// Place is a position on a plan.
type Place struct {
	PlanID int64   `json:"planId"`
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
}

// PlaceDevice puts a device on a plan of an event, or removes it when to is nil.
// from is the position the person was looking at: if someone changed it
// meanwhile, nothing is written. Sending the same request twice is harmless.
func (s *Store) PlaceDevice(ctx context.Context, by Actor, eventID, id int64, from, to *Place) (int64, error) {
	by.Event = eventID
	return s.recordEvent(ctx, by, func(tx *sql.Tx, eventID int64) (string, error) {
		d, err := readDevice(ctx, tx, id)
		if err != nil {
			return "", err
		}
		if d.Archived {
			return "", inventory.Refuse("%s est archivé.", d.Name)
		}
		var now *Place
		var who string
		var p Place
		err = tx.QueryRowContext(ctx, `SELECT plan_id, x, y, COALESCE(placed_by, '') FROM deployment
			WHERE event_id = ? AND device_id = ? AND plan_id IS NOT NULL`, eventID, id).Scan(&p.PlanID, &p.X, &p.Y, &who)
		if err == nil {
			now = &p
		} else if !errors.Is(err, sql.ErrNoRows) {
			return "", err
		}
		if samePlace(now, to) {
			return "", nil
		}
		if !samePlace(now, from) {
			if now == nil {
				return "", inventory.Refuse("%s a été retiré du plan entre-temps.", d.Name)
			}
			return "", inventory.Refuse("%s a été placé entre-temps par %s. Regarde sa position avant de le déplacer.", d.Name, who)
		}
		if to == nil {
			return d.Name + " retiré du plan", unplace(ctx, tx, "event_id = ? AND device_id = ?", eventID, id)
		}
		var plan string
		err = tx.QueryRowContext(ctx, "SELECT name FROM plan WHERE id = ? AND event_id = ?", to.PlanID, eventID).Scan(&plan)
		if errors.Is(err, sql.ErrNoRows) {
			return "", inventory.Refuse("Ce plan n'existe plus.")
		}
		if err != nil {
			return "", err
		}
		if err := engage(ctx, tx, eventID, id); err != nil {
			return "", err
		}
		if now == nil {
			// A spare starts afresh, with the address it has today.
			if _, err := tx.ExecContext(ctx, `UPDATE deployment SET ip = COALESCE((SELECT ip FROM device WHERE id = device_id), ip),
				first_seen_at = NULL, maintenance_at = NULL, maintenance_by = NULL WHERE event_id = ? AND device_id = ?`, eventID, id); err != nil {
				return "", err
			}
		}
		_, err = tx.ExecContext(ctx, `UPDATE deployment SET plan_id = ?, x = ?, y = ?, placed_at = ?, placed_by = ?
			WHERE event_id = ? AND device_id = ?`, to.PlanID, to.X, to.Y, time.Now().Unix(), by.Name, eventID, id)
		if now != nil {
			return d.Name + " déplacé sur " + plan, err
		}
		return d.Name + " placé sur " + plan, err
	})
}

// unplace removes from their plan the devices of the rows chosen by where: they
// are spares again, not monitored any more. The server stays connected to its one.
func unplace(ctx context.Context, tx *sql.Tx, where string, args ...any) error {
	// #nosec G202 -- where is always a constant
	_, err := tx.ExecContext(ctx, `UPDATE deployment SET plan_id = NULL, x = NULL, y = NULL, placed_at = NULL, placed_by = NULL,
		first_seen_at = NULL, maintenance_at = NULL, maintenance_by = NULL WHERE plan_id IS NOT NULL AND `+where, args...)
	return err
}

// forgetUnused removes the rows of a device in the events where it is only a
// spare without links: nobody knows about them, so they must not prevent anything.
func forgetUnused(ctx context.Context, tx *sql.Tx, id int64) error {
	_, err := tx.ExecContext(ctx, `DELETE FROM deployment WHERE device_id = ? AND plan_id IS NULL AND NOT root
		AND NOT EXISTS (SELECT 1 FROM link WHERE link.event_id = deployment.event_id AND deployment.device_id IN (device_a, device_b))`, id)
	return err
}

func samePlace(a, b *Place) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// ReplaceDevice puts another device of the inventory in the place of id. The
// new one keeps its own address: ip is only used when it has none.
func (s *Store) ReplaceDevice(ctx context.Context, by Actor, id, newID int64, ip string, archive bool) (int64, error) {
	return s.recordEvent(ctx, by, func(tx *sql.Tx, eventID int64) (string, error) {
		old, err := readDevice(ctx, tx, id)
		if err != nil {
			return "", err
		}
		next, err := readDevice(ctx, tx, newID)
		if err != nil {
			return "", err
		}
		if id == newID || next.Archived {
			return "", inventory.Refuse("Choisis un autre équipement, non archivé.")
		}
		if archive {
			var elsewhere bool
			if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM deployment JOIN event ON event.id = event_id
				WHERE active = 1 AND event_id <> ? AND device_id = ?)`, eventID, id).Scan(&elsewhere); err != nil {
				return "", err
			}
			if elsewhere {
				return "", inventory.Refuse("%s sert encore dans l'événement actif : il ne peut pas être archivé d'ici.", old.Name)
			}
		}
		var plan sql.NullInt64
		var x, y sql.NullFloat64
		var root bool
		err = tx.QueryRowContext(ctx, "SELECT plan_id, x, y, root FROM deployment WHERE event_id = ? AND device_id = ?", eventID, id).Scan(&plan, &x, &y, &root)
		if errors.Is(err, sql.ErrNoRows) {
			return "", errNotPlaced(old.Name)
		}
		if err != nil {
			return "", err
		}
		if !plan.Valid {
			return "", errNotPlaced(old.Name)
		}
		if err := engage(ctx, tx, eventID, newID); err != nil {
			return "", err
		}
		var taken bool
		var known string
		if err := tx.QueryRowContext(ctx, "SELECT plan_id IS NOT NULL, COALESCE(ip, '') FROM deployment WHERE event_id = ? AND device_id = ?",
			eventID, newID).Scan(&taken, &known); err != nil {
			return "", err
		}
		if taken {
			return "", inventory.Refuse("%s est déjà placé sur un plan.", next.Name)
		}
		if next.IP != "" {
			known = next.IP
		}
		if known == "" {
			if ip == "" {
				return "", inventory.Refuse("L'adresse IP de %s est inconnue : saisis-la.", next.Name)
			}
			known, next.IP = ip, ip
			if err := updateDevice(ctx, tx, newID, next.Fields); err != nil {
				return "", err
			}
		}
		if err := moveLinks(ctx, tx, by, eventID, id, newID); err != nil {
			return "", err
		}
		if err := withdraw(ctx, tx, eventID, id); err != nil {
			return "", err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE deployment SET ip = ?, plan_id = ?, x = ?, y = ?, placed_at = ?, placed_by = ?, first_seen_at = NULL, root = MAX(root, ?)
			WHERE event_id = ? AND device_id = ?`, known, plan, x, y, time.Now().Unix(), by.Name, root, eventID, newID); err != nil {
			return "", err
		}
		if archive {
			if _, err := tx.ExecContext(ctx, "UPDATE device SET archived = 1 WHERE id = ?", id); err != nil {
				return "", err
			}
		}
		return old.Name + " remplacé par " + next.Name, nil
	})
}

func errNotPlaced(name string) error {
	return inventory.Refuse("%s n'est pas placé : il n'y a rien à remplacer.", name)
}

const importMappingSetting = "import-mapping"

// ImportMapping returns the choices of the last import.
func (s *Store) ImportMapping(ctx context.Context) (m inventory.Mapping, err error) {
	var v string
	err = s.read.QueryRowContext(ctx, "SELECT value FROM setting WHERE name = ?", importMappingSetting).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return m, nil
	}
	if err != nil {
		return m, err
	}
	return m, json.Unmarshal([]byte(v), &m)
}

// Known returns what an import is compared with.
func (s *Store) Known(ctx context.Context) (inventory.Known, error) { return known(ctx, s.read) }

func known(ctx context.Context, q rowsQueryer) (k inventory.Known, err error) {
	devices, err := queryDevices(ctx, q, 0)
	if err != nil {
		return k, err
	}
	for _, d := range devices {
		k.Devices = append(k.Devices, d.Device)
	}
	types, roles, err := queryKinds(ctx, q)
	k.Types, k.Roles = map[string]string{}, map[int64]string{}
	for _, t := range types {
		k.Types[t.Key] = t.Name
	}
	for _, r := range roles {
		k.Roles[r.ID] = r.Name
	}
	return k, err
}

// ApplyImport stores an import, worked out again by plan on the current data.
// With addresses, the devices of the file that are placed in the event take there
// their address in the file.
func (s *Store) ApplyImport(ctx context.Context, by Actor, addresses bool, plan func(inventory.Known) (inventory.Import, error)) (int64, error) {
	if err := s.Backup(ctx, BackupImport); err != nil {
		return 0, err
	}
	return s.recordEvent(ctx, by, func(tx *sql.Tx, eventID int64) (string, error) {
		k, err := known(ctx, tx)
		if err != nil {
			return "", err
		}
		im, err := plan(k)
		if err != nil {
			return "", err
		}
		added, updated := 0, 0
		for _, w := range im.Writes() {
			if w.ID == 0 {
				if _, err := insertDevice(ctx, tx, w.Fields); err != nil {
					return "", err
				}
				added++
				continue
			}
			if err := updateDevice(ctx, tx, w.ID, w.Fields); err != nil {
				return "", err
			}
			if w.NewHardware {
				if _, err := tx.ExecContext(ctx, "UPDATE deployment SET first_seen_at = NULL WHERE event_id = ? AND device_id = ?", eventID, w.ID); err != nil {
					return "", err
				}
			}
			updated++
		}
		if addresses {
			for _, id := range im.Present() {
				if _, err := tx.ExecContext(ctx, `UPDATE deployment SET ip = device.ip FROM device
					WHERE device.id = device_id AND device.ip IS NOT NULL AND event_id = ? AND device_id = ?`, eventID, id); err != nil {
					return "", err
				}
			}
		}
		m, err := json.Marshal(im.Mapping)
		if err != nil {
			return "", err
		}
		_, err = tx.ExecContext(ctx, "INSERT INTO setting VALUES (?1, ?2) ON CONFLICT (name) DO UPDATE SET value = ?2", importMappingSetting, string(m))
		return fmt.Sprintf("Import CSV : %d ajoutés, %d modifiés", added, updated), err
	})
}

// SetTypeIcon changes the icon of a type.
func (s *Store) SetTypeIcon(ctx context.Context, key, icon string) error {
	return s.execOne(ctx, "UPDATE device_type SET icon = ? WHERE key = ?", icon, key)
}

// SaveRole creates a role (identifier 0) or changes it.
func (s *Store) SaveRole(ctx context.Context, r DeviceRole) error {
	var err error
	if r.ID == 0 {
		err = s.execOne(ctx, "INSERT INTO device_role (name, icon, position) SELECT ?, ?, 1 + COALESCE(MAX(position), 0) FROM device_role", r.Name, r.Icon)
	} else {
		err = s.execOne(ctx, "UPDATE device_role SET name = ?, icon = ? WHERE id = ?", r.Name, r.Icon, r.ID)
	}
	if isUnique(err) {
		return inventory.Refuse("Un rôle porte déjà ce nom.")
	}
	return err
}

// DeleteRole removes a role that no device uses.
func (s *Store) DeleteRole(ctx context.Context, id int64) error {
	err := s.execOne(ctx, "DELETE FROM device_role WHERE id = ?", id)
	if isConstraint(err) {
		return inventory.Refuse("Ce rôle est utilisé par des équipements : donne-leur d'abord un autre rôle.")
	}
	return err
}
