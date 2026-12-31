package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"hash/maphash"
	"slices"
	"strings"
	"time"
)

// The local instance sends its data to the online one, which only reads it.
// Nothing leaves unless it is listed here.

type replicaTable struct {
	name    string
	key     []string
	columns []string // those sent, the key first
	// kept are the columns that never leave, on purpose.
	kept  []string
	where string
	// grows is for the tables whose rows are only added: those already sent are
	// not read again.
	grows bool
}

// replicaTables lists what is sent, parents first.
//
// A secret must never be added, nor the before and after of the operations,
// which hold whole rows.
var replicaTables = []replicaTable{
	{name: "setting", key: []string{"name"}, columns: []string{"name", "value"}, where: "name IN ('timezone', 'monitoring', 'patience')"},
	{name: "user", key: []string{"id"}, columns: []string{"id", "username", "password_hash", "role", "disabled", "created_at"}, kept: []string{"last_login_at"}},
	{name: "device_type", key: []string{"key"}, columns: []string{"key", "name", "icon", "position"}},
	{name: "device_role", key: []string{"id"}, columns: []string{"id", "name", "icon", "position"}},
	{name: "device", key: []string{"id"}, columns: []string{"id", "name", "type", "role_id", "vendor", "model", "mac", "ip", "archived", "created_at",
		"ping_interval", "ping_failures", "ping_successes"}},
	{name: "event", key: []string{"id"}, columns: []string{"id", "name", "mode", "active", "created_at", "production_start", "production_end", "live_at"}},
	{name: "plan", key: []string{"id"}, columns: []string{"id", "event_id", "name", "position", "version_id", "crop_x0", "crop_y0", "crop_x1", "crop_y1"}},
	{name: "plan_version", key: []string{"id"}, columns: []string{"id", "plan_id", "files", "file_name", "kind", "page", "status", "width", "height", "scale",
		"max_zoom", "published", "created_at", "created_by"}},
	{name: "deployment", key: []string{"id"}, columns: []string{"id", "event_id", "device_id", "ip", "plan_id", "x", "y", "placed_at", "placed_by",
		"first_seen_at", "maintenance_at", "maintenance_by", "root"}},
	{name: "link", key: []string{"id"}, columns: []string{"id", "event_id", "device_a", "port_a", "device_b", "port_b", "origin", "created_at", "created_by"}},
	{name: "operation", key: []string{"id"}, columns: []string{"id", "at", "username", "label", "undo_role", "undone"}},
	// For a link, the other device is only in the row itself.
	{name: "operation_change", key: []string{"operation_id", "table_name", "row_id"}, columns: []string{"operation_id", "table_name", "row_id", "device_id", "after"},
		kept: []string{"before"}, grows: true},
	{name: "state_change", key: []string{"id"}, columns: []string{"id", "event_id", "device_id", "at", "state"}, grows: true},
}

// replicaExpressions replace a column by what may be sent of it.
var replicaExpressions = map[string]string{
	"operation_change.after": "CASE table_name WHEN 'link' THEN COALESCE(after, before) END",
}

// TableChange is what changed in a table.
type TableChange struct {
	Table   string              `json:"table"`
	Columns []string            `json:"columns"`
	Rows    [][]json.RawMessage `json:"rows"`
	// Gone holds the keys of the deleted rows.
	Gone [][]json.RawMessage `json:"gone,omitempty"`
}

// ReplicaCursor remembers what the online instance already has. The zero value
// is for one that has nothing.
type ReplicaCursor struct {
	seed maphash.Seed
	rows map[string]map[string]uint64 // hash of each row, by table and key
	last map[string]int64             // of the tables that grow
}

// Changes returns what differs from the cursor, and the cursor to use once the
// online instance has it. All is read at one instant.
func (s *Store) Changes(ctx context.Context, from *ReplicaCursor) (out []TableChange, to *ReplicaCursor, err error) {
	to = &ReplicaCursor{seed: maphash.MakeSeed(), rows: map[string]map[string]uint64{}, last: map[string]int64{}}
	if from == nil {
		from = &ReplicaCursor{}
	} else {
		to.seed = from.seed
	}
	tx, err := s.read.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = tx.Rollback() }()
	for _, t := range replicaTables {
		c := TableChange{Table: t.name, Columns: t.columns}
		selected := slices.Clone(t.columns)
		for i, name := range selected {
			if e := replicaExpressions[t.name+"."+name]; e != "" {
				selected[i] = e + " AS " + name
			}
		}
		where, arg := "?1 = ?1", int64(0)
		if t.where != "" {
			where += " AND " + t.where
		}
		if t.grows {
			arg = from.last[t.name]
			to.last[t.name] = arg
			where += " AND " + t.key[0] + " > ?1"
		}
		seen := map[string]uint64{}
		query := "SELECT " + strings.Join(selected, ", ") + " FROM " + t.name + " WHERE " + where + " ORDER BY " + strings.Join(t.key, ", ")
		if err := readRows(ctx, tx, query, arg, func(r row) {
			values := make([]json.RawMessage, len(t.columns))
			for i, name := range t.columns {
				values[i] = r[name]
			}
			if t.grows {
				to.last[t.name] = max(to.last[t.name], r.int(t.key[0]))
				c.Rows = append(c.Rows, values)
				return
			}
			var h maphash.Hash
			h.SetSeed(to.seed)
			for _, v := range values {
				_, _ = h.Write(v)
				_ = h.WriteByte(0) // never in JSON
			}
			key, sum := string(r[t.key[0]]), h.Sum64()
			seen[key] = sum
			if old, known := from.rows[t.name][key]; !known || old != sum {
				c.Rows = append(c.Rows, values)
			}
		}); err != nil {
			return nil, nil, fmt.Errorf("read %s: %w", t.name, err)
		}
		if !t.grows {
			to.rows[t.name] = seen
			for key := range from.rows[t.name] {
				if _, there := seen[key]; !there {
					c.Gone = append(c.Gone, []json.RawMessage{json.RawMessage(key)})
				}
			}
		}
		if len(c.Rows)+len(c.Gone) > 0 {
			out = append(out, c)
		}
	}
	return out, to, nil
}

// ReplicaSchema is the last migration that changed what is sent. The online
// instance must know it, and only it: an update of the local instance that
// changes nothing for the other does not have to wait for it.
const ReplicaSchema = 8

// Schema is the version of the database format.
func (s *Store) Schema(ctx context.Context) (v int, err error) {
	err = s.read.QueryRowContext(ctx, "PRAGMA user_version").Scan(&v)
	return v, err
}

// Replica is one update of the online instance.
type Replica struct {
	// Instance identifies the local installation.
	Instance string `json:"instance"`
	// Base is the update that this one completes, empty when it holds everything.
	Base string `json:"base"`
	ID   string `json:"id"`
	// Tables is empty for a mere sign of life.
	Tables []TableChange `json:"tables"`
}

// Errors on the updates of the online instance.
var (
	// ErrReplicaBase asks for everything: the previous update is not here.
	ErrReplicaBase = errors.New("the previous update is missing")
	// ErrReplicaNewer means that the local instance is more recent.
	ErrReplicaNewer = errors.New("this instance is older than the one that writes to it")
)

// MirrorValue reads what the online instance keeps about the local one.
func (s *Store) MirrorValue(ctx context.Context, name string) (string, error) {
	return mirrorValue(ctx, s.read, name)
}

func mirrorValue(ctx context.Context, q queryer, name string) (v string, err error) {
	err = q.QueryRowContext(ctx, "SELECT value FROM mirror WHERE name = ?", name).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return v, err
}

// MirroredInstance identifies the local installation, empty before the first
// update.
func (s *Store) MirroredInstance(ctx context.Context) (string, error) {
	return s.MirrorValue(ctx, mirrorInstance)
}

func setMirrorValue(ctx context.Context, tx *sql.Tx, name, value string) error {
	_, err := tx.ExecContext(ctx, "INSERT INTO mirror VALUES (?1, ?2) ON CONFLICT (name) DO UPDATE SET value = ?2", name, value)
	return err
}

// SetMirrorValue replaces it.
func (s *Store) SetMirrorValue(ctx context.Context, name, value string) error {
	return s.tx(ctx, func(tx *sql.Tx) error { return setMirrorValue(ctx, tx, name, value) })
}

// Names of the values kept by ApplyReplica.
const (
	mirrorInstance = "instance"
	mirrorUpdate   = "update"
)

// ApplyReplica makes the data equal to that of the local instance, all or
// nothing, and keeps the given mirror values with it.
func (s *Store) ApplyReplica(ctx context.Context, r Replica, values map[string]string) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		instance, err := mirrorValue(ctx, tx, mirrorInstance)
		if err != nil {
			return err
		}
		if r.Base != "" {
			last, err := mirrorValue(ctx, tx, mirrorUpdate)
			if err != nil {
				return err
			}
			if last != r.Base || instance != r.Instance {
				return ErrReplicaBase
			}
		}
		// The rows are replaced in any order.
		if _, err := tx.ExecContext(ctx, "PRAGMA defer_foreign_keys = ON"); err != nil {
			return err
		}
		if r.Base == "" {
			if err := clearReplica(ctx, tx, r, instance != r.Instance); err != nil {
				return err
			}
		}
		for _, c := range r.Tables {
			if err := applyTable(ctx, tx, c); err != nil {
				return fmt.Errorf("replace %s: %w", c.Table, err)
			}
		}
		for name, value := range values {
			if err := setMirrorValue(ctx, tx, name, value); err != nil {
				return err
			}
		}
		return errors.Join(setMirrorValue(ctx, tx, mirrorInstance, r.Instance), setMirrorValue(ctx, tx, mirrorUpdate, r.ID))
	})
}

// clearReplica empties the tables before a complete update. The accounts that
// stay keep their sessions, unless they are those of another installation.
func clearReplica(ctx context.Context, tx *sql.Tx, r Replica, other bool) error {
	for _, t := range slices.Backward(replicaTables) {
		if t.name == "user" && !other {
			continue
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM "+t.name); err != nil { // #nosec G202 -- constant
			return err
		}
	}
	if other {
		return nil
	}
	keep := map[int64]bool{}
	for _, c := range r.Tables {
		for _, values := range c.Rows {
			if i := slices.Index(c.Columns, "id"); c.Table == "user" && i >= 0 && i < len(values) {
				if id, ok := sqlValue(values[i]).(int64); ok {
					keep[id] = true
				}
			}
		}
	}
	var gone []int64
	if err := each(ctx, tx, "SELECT id FROM user", func(scan func(...any) error) error {
		var id int64
		err := scan(&id)
		if !keep[id] {
			gone = append(gone, id)
		}
		return err
	}); err != nil {
		return err
	}
	for _, id := range gone {
		if _, err := tx.ExecContext(ctx, "DELETE FROM user WHERE id = ?", id); err != nil {
			return err
		}
	}
	return nil
}

func applyTable(ctx context.Context, tx *sql.Tx, c TableChange) error {
	i := slices.IndexFunc(replicaTables, func(t replicaTable) bool { return t.name == c.Table })
	if i < 0 {
		return ErrReplicaNewer
	}
	t := replicaTables[i]
	if len(c.Columns) < len(t.key) || !slices.Equal(c.Columns[:len(t.key)], t.key) {
		return errors.New("unexpected columns")
	}
	for _, name := range c.Columns {
		// The names go into the request: only known ones are accepted.
		if !slices.Contains(t.columns, name) {
			return ErrReplicaNewer
		}
	}
	match := strings.Join(t.key, " = ? AND ") + " = ?"
	remove := "DELETE FROM " + t.name + " WHERE " + match
	// All the old rows go first: two devices may have exchanged their names.
	for _, key := range c.Gone {
		if err := applyRow(ctx, tx, remove, key, len(t.key)); err != nil {
			return err
		}
	}
	insert := "INSERT INTO " + t.name + " (" + strings.Join(c.Columns, ", ") + ") VALUES (?" + strings.Repeat(", ?", len(c.Columns)-1) + ")"
	if t.name == "user" {
		// Replacing the row would sign the person out.
		sets := make([]string, len(c.Columns))
		for i, name := range c.Columns {
			sets[i] = name + " = excluded." + name
		}
		insert += " ON CONFLICT (id) DO UPDATE SET " + strings.Join(sets, ", ")
	}
	for _, values := range c.Rows {
		if len(values) != len(c.Columns) {
			return errors.New("unexpected number of values")
		}
		if t.name == "user" {
			if err := signOutChanged(ctx, tx, c.Columns, values); err != nil {
				return err
			}
		} else if err := applyRow(ctx, tx, remove, values[:len(t.key)], len(t.key)); err != nil {
			return err
		}
	}
	for _, values := range c.Rows {
		if err := applyRow(ctx, tx, insert, values, len(c.Columns)); err != nil {
			return err
		}
	}
	return nil
}

func applyRow(ctx context.Context, tx *sql.Tx, query string, values []json.RawMessage, n int) error {
	if len(values) != n {
		return errors.New("unexpected number of values")
	}
	args := make([]any, n)
	for i, v := range values {
		args[i] = sqlValue(v)
	}
	_, err := tx.ExecContext(ctx, query, args...)
	return err
}

// signOutChanged ends the sessions of an account whose password changed, or
// that was disabled. An identifier given to someone else starts from nothing.
func signOutChanged(ctx context.Context, tx *sql.Tx, columns []string, values []json.RawMessage) error {
	get := func(name string) any {
		if i := slices.Index(columns, name); i >= 0 {
			return sqlValue(values[i])
		}
		return nil
	}
	id := get("id")
	if _, err := tx.ExecContext(ctx, "DELETE FROM user WHERE id = ? AND username <> ?", id, get("username")); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, "DELETE FROM session WHERE user_id = ?1 AND (?2 = 1 OR (SELECT password_hash FROM user WHERE id = ?1) <> ?3)",
		id, get("disabled"), get("password_hash"))
	return err
}

// UserByID returns an account.
func (s *Store) UserByID(ctx context.Context, id int64) (User, error) {
	return scanUser(s.read.QueryRowContext(ctx, "SELECT "+userColumns+" FROM user WHERE id = ?", id).Scan)
}

// PlanFilesShown returns the directories of the plans on screen, those of the
// active event first.
func (s *Store) PlanFilesShown(ctx context.Context) ([]string, error) {
	var out []string
	err := each(ctx, s.read, `SELECT files FROM plan JOIN plan_version ON plan_version.id = version_id JOIN event ON event.id = event_id
		ORDER BY active DESC, event.id DESC, plan.position, plan.id`, func(scan func(...any) error) error {
		var f string
		err := scan(&f)
		if !slices.Contains(out, f) {
			out = append(out, f)
		}
		return err
	})
	return out, err
}

// Watched is what the notifications need to know about the active event.
type Watched struct {
	EventID  int64
	Live     bool
	Period   Period
	Timezone string
	Devices  map[int64]WatchedDevice
}

// WatchedDevice is a device of the active event.
type WatchedDevice struct {
	Name, Type string
	PlanID     int64 // 0 when not placed
}

// Watched reads the active event. EventID is 0 when there is none.
func (s *Store) Watched(ctx context.Context) (w Watched, err error) {
	w.Devices = map[int64]WatchedDevice{}
	if w.Timezone, err = s.Timezone(ctx); err != nil {
		return w, err
	}
	var start, end sql.NullInt64
	err = s.read.QueryRowContext(ctx, "SELECT id, mode = 'live', production_start, production_end FROM event WHERE active = 1").Scan(&w.EventID, &w.Live, &start, &end)
	if errors.Is(err, sql.ErrNoRows) {
		return w, nil
	}
	if err != nil {
		return w, err
	}
	if start.Valid && end.Valid {
		from, to := time.Unix(start.Int64, 0).UTC(), time.Unix(end.Int64, 0).UTC()
		w.Period = Period{&from, &to}
	}
	err = each(ctx, s.read, "SELECT device.id, name, type, COALESCE(plan_id, 0) FROM deployment JOIN device ON device.id = device_id WHERE event_id = ? AND plan_id IS NOT NULL",
		func(scan func(...any) error) error {
			var id int64
			var d WatchedDevice
			err := scan(&id, &d.Name, &d.Type, &d.PlanID)
			w.Devices[id] = d
			return err
		}, w.EventID)
	return w, err
}
