package store

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/Futurolan/futuroplan/internal/inventory"
)

// Actor is the person who makes a change.
type Actor struct {
	Name string
	Role Role
	// Event is the one the person is looking at, 0 for the active one.
	Event int64
}

// Operation is something a person did.
type Operation struct {
	ID       int64     `json:"id"`
	At       time.Time `json:"at"`
	Username string    `json:"username"`
	Label    string    `json:"label"`
	Undone   bool      `json:"undone"`
	// CanUndo depends on the role of the person who asks.
	CanUndo bool `json:"canUndo"`
}

const undoPeriod = 30 * 24 * time.Hour

// tracked lists the tables whose changes are recorded, parents first. A single
// event is compared at a time.
var tracked = []struct{ name, where string }{
	{"event", "id = ?1"},
	{"device", "?1 = ?1"},
	{"plan", "event_id = ?1"},
	{"plan_version", "plan_id IN (SELECT id FROM plan WHERE event_id = ?1)"},
	{"deployment", "event_id = ?1"},
	{"link", "event_id = ?1"},
}

// row is a database row, with its values in JSON.
type row map[string]json.RawMessage

func (r row) equal(o row, column string) bool { return bytes.Equal(r[column], o[column]) }

func (r row) int(column string) int64 {
	var v int64
	_ = json.Unmarshal(r[column], &v) // NULL gives 0
	return v
}

func (r row) text(column string) (v string) {
	_ = json.Unmarshal(r[column], &v) // NULL gives an empty text
	return v
}

type rowKey struct {
	table string
	id    int64
}

type rowsQueryer interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func snapshot(ctx context.Context, q rowsQueryer, eventID int64) (map[rowKey]row, error) {
	out := map[rowKey]row{}
	for _, t := range tracked {
		if err := readRows(ctx, q, "SELECT * FROM "+t.name+" WHERE "+t.where, eventID, func(r row) {
			out[rowKey{t.name, r.int("id")}] = r
		}); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func readRows(ctx context.Context, q rowsQueryer, query string, arg any, each func(row)) error {
	rows, err := q.QueryContext(ctx, query, arg)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	columns, err := rows.Columns()
	if err != nil {
		return err
	}
	values := make([]any, len(columns))
	targets := make([]any, len(columns))
	for i := range values {
		targets[i] = &values[i]
	}
	for rows.Next() {
		if err := rows.Scan(targets...); err != nil {
			return err
		}
		r := row{}
		for i, c := range columns {
			if r[c], err = json.Marshal(values[i]); err != nil {
				return err
			}
		}
		each(r)
	}
	return rows.Err()
}

// record runs a change and keeps the rows before and after it, for the history
// and to undo it. fn returns the sentence shown to people. undoRole is empty
// when undoing makes no sense. The result is 0 when nothing changed.
func (s *Store) record(ctx context.Context, by Actor, eventID int64, undoRole Role, fn func(*sql.Tx) (string, error)) (id int64, err error) {
	err = s.tx(ctx, func(tx *sql.Tx) error {
		id, err = recordTx(ctx, tx, by, eventID, undoRole, fn)
		return err
	})
	return id, err
}

func recordTx(ctx context.Context, tx *sql.Tx, by Actor, eventID int64, undoRole Role, fn func(*sql.Tx) (string, error)) (int64, error) {
	before, err := snapshot(ctx, tx, eventID)
	if err != nil {
		return 0, err
	}
	label, err := fn(tx)
	if err != nil {
		return 0, err
	}
	if label, err = nameEvent(ctx, tx, label, eventID); err != nil {
		return 0, err
	}
	after, err := snapshot(ctx, tx, eventID)
	if err != nil {
		return 0, err
	}
	type change struct {
		rowKey
		before, after row
	}
	var changes []change
	for k, a := range after {
		b := before[k]
		same := b != nil
		for c := range a {
			same = same && a.equal(b, c)
		}
		if !same {
			changes = append(changes, change{k, b, a})
		}
	}
	for k, b := range before {
		if after[k] == nil {
			changes = append(changes, change{k, b, nil})
		}
	}
	if len(changes) == 0 {
		return 0, nil
	}
	res, err := tx.ExecContext(ctx, "INSERT INTO operation (at, username, label, undo_role) VALUES (?, ?, ?, NULLIF(?, ''))",
		time.Now().Unix(), by.Name, label, undoRole)
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}
	for _, c := range changes {
		var device any
		for _, r := range []row{c.after, c.before} {
			if r == nil || device != nil {
				continue
			}
			switch c.table {
			case "device":
				device = c.id
			case "deployment":
				device = r.int("device_id")
			case "link":
				device = r.int("device_a") // device_b has its own index
			}
		}
		text := func(r row) (any, error) {
			if r == nil {
				return nil, nil
			}
			b, err := json.Marshal(r)
			return string(b), err
		}
		b, err1 := text(c.before)
		a, err2 := text(c.after)
		if err := errors.Join(err1, err2); err != nil {
			return 0, err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO operation_change VALUES (?, ?, ?, ?, ?, ?)", id, c.table, c.id, device, b, a); err != nil {
			return 0, err
		}
	}
	return id, nil
}

// nameEvent adds the name of the event to a label when it is not the active one.
func nameEvent(ctx context.Context, tx *sql.Tx, label string, eventID int64) (string, error) {
	var name string
	err := tx.QueryRowContext(ctx, "SELECT name FROM event WHERE id = ? AND active = 0", eventID).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return label, nil
	}
	if suffix := " (" + name + ")"; !strings.HasSuffix(label, suffix) {
		label += suffix
	}
	return label, err
}

const operationColumns = "id, at, username, label, undone, COALESCE(undo_role, '')"

func scanOperation(scan func(...any) error, by Role, now time.Time) (Operation, error) {
	var o Operation
	var at int64
	var role Role
	err := scan(&o.ID, &at, &o.Username, &o.Label, &o.Undone, &role)
	o.At = time.Unix(at, 0).UTC()
	o.CanUndo = by.Includes(role) && !o.Undone && now.Sub(o.At) < undoPeriod
	return o, err
}

// Operations returns the latest ones, about one device unless deviceID is 0.
func (s *Store) Operations(ctx context.Context, deviceID int64, by Role) ([]Operation, error) {
	rows, err := s.read.QueryContext(ctx, "SELECT "+operationColumns+` FROM operation
		WHERE ?1 = 0 OR id IN (SELECT operation_id FROM operation_change WHERE device_id = ?1)
			OR id IN (SELECT operation_id FROM operation_change WHERE table_name = 'link' AND json_extract(COALESCE(after, before), '$.device_b') = ?1)
		ORDER BY id DESC LIMIT 100`, deviceID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []Operation{}
	for rows.Next() {
		o, err := scanOperation(rows.Scan, by, time.Now())
		if err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

// together lists the columns that only make sense as a whole.
var together = map[string]string{"plan_id": "place", "x": "place", "y": "place", "placed_at": "place", "placed_by": "place",
	"maintenance_at": "maintenance", "maintenance_by": "maintenance",
	"mode": "mode", "live_at": "mode",
	"port_a": "ports", "port_b": "ports", "origin": "ports"}

// automatic lists the columns that the monitoring writes. They never prevent
// from undoing what a person did.
var automatic = map[string]bool{"first_seen_at": true}

// Undo gives back their previous values to the rows changed by an operation.
// What was changed again since then is left alone, and counted in skipped.
func (s *Store) Undo(ctx context.Context, by Actor, id int64) (skipped int, err error) {
	err = s.tx(ctx, func(tx *sql.Tx) error {
		op, err := scanOperation(tx.QueryRowContext(ctx, "SELECT "+operationColumns+" FROM operation WHERE id = ?", id).Scan, by.Role, time.Now())
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if op.Undone {
			return inventory.Refuse("Cette action a déjà été annulée.")
		}
		if !op.CanUndo {
			return inventory.Refuse("Cette action ne peut pas être annulée.")
		}
		changes, eventID, err := readChanges(ctx, tx, id)
		if err != nil {
			return err
		}
		newID, err := recordTx(ctx, tx, by, eventID, "", func(tx *sql.Tx) (string, error) {
			if skipped, err = revert(ctx, tx, changes); err == nil {
				err = settleLinks(ctx, tx, eventID, changes)
			}
			return "Annulation : " + op.Label, err
		})
		if err != nil {
			return err
		}
		if newID == 0 {
			return inventory.Refuse("Rien n'a été annulé : ces données ont été modifiées depuis.")
		}
		_, err = tx.ExecContext(ctx, "UPDATE operation SET undone = 1 WHERE id = ?", id)
		return err
	})
	return skipped, err
}

// settleLinks keeps the refused links in step with what was undone: a link that
// LLDP created must not come back, one that was deleted may. When both are there,
// a device was replaced: nobody refused anything.
func settleLinks(ctx context.Context, tx *sql.Tx, eventID int64, changes []storedChange) error {
	replaced := slices.ContainsFunc(changes, func(c storedChange) bool { return c.table == "link" && c.after == nil })
	for _, c := range changes {
		if c.table != "link" || (c.before == nil) == (c.after == nil) {
			continue
		}
		r := c.before
		if r == nil {
			r = c.after
		}
		l := inventory.Cable{A: inventory.End{DeviceID: r.int("device_a"), Port: r.text("port_a")}, B: inventory.End{DeviceID: r.int("device_b"), Port: r.text("port_b")}}
		var err error
		if c.before != nil {
			err = acceptLink(ctx, tx, eventID, l)
		} else if !replaced && r.text("origin") == inventory.OriginLLDP {
			err = refuseLink(ctx, tx, eventID, l)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

type storedChange struct {
	rowKey
	before, after row
}

func readChanges(ctx context.Context, tx *sql.Tx, id int64) (out []storedChange, eventID int64, err error) {
	rows, err := tx.QueryContext(ctx, "SELECT table_name, row_id, before, after FROM operation_change WHERE operation_id = ?", id)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var c storedChange
		var before, after sql.NullString
		if err := rows.Scan(&c.table, &c.id, &before, &after); err != nil {
			return nil, 0, err
		}
		for _, p := range []struct {
			text sql.NullString
			to   *row
		}{{before, &c.before}, {after, &c.after}} {
			if !p.text.Valid {
				continue
			}
			if err := json.Unmarshal([]byte(p.text.String), p.to); err != nil {
				return nil, 0, err
			}
			if e := p.to.int("event_id"); e != 0 {
				eventID = e
			} else if c.table == "event" {
				eventID = c.id
			}
		}
		out = append(out, c)
	}
	return out, eventID, rows.Err()
}

func revert(ctx context.Context, tx *sql.Tx, changes []storedChange) (skipped int, err error) {
	rank := map[string]int{}
	for i, t := range tracked {
		rank[t.name] = i
	}
	// Created rows are removed children first, then deleted rows come back
	// parents first, then values are restored.
	order := func(c storedChange) int {
		switch {
		case c.before == nil:
			return -rank[c.table]
		case c.after == nil:
			return 10 + rank[c.table]
		}
		return 20 + rank[c.table]
	}
	sort.SliceStable(changes, func(i, j int) bool { return order(changes[i]) < order(changes[j]) })
	for _, c := range changes {
		if _, ok := rank[c.table]; !ok {
			return 0, fmt.Errorf("unexpected table %q in the history", c.table)
		}
		complete, err := revertRow(ctx, tx, c)
		if isConstraint(err) {
			complete, err = false, nil // the row is used, or its place is taken
		}
		if err != nil {
			return 0, err
		}
		if !complete {
			skipped++
		}
	}
	return skipped, nil
}

// spare is what a deployment comes back to when undoing its creation. The row
// stays, because the device may have been linked since then.
func spare(r row) row {
	out := maps.Clone(r)
	for _, column := range []string{"plan_id", "x", "y", "placed_at", "placed_by", "first_seen_at", "maintenance_at", "maintenance_by"} {
		out[column] = json.RawMessage("null")
	}
	out["root"] = json.RawMessage("0")
	return out
}

// revertRow tells whether the row is completely back to its previous state.
// The names of the columns come from the database itself.
func revertRow(ctx context.Context, tx *sql.Tx, c storedChange) (bool, error) {
	if c.after == nil {
		var columns, marks []string
		var args []any
		for name, v := range c.before {
			columns, marks, args = append(columns, name), append(marks, "?"), append(args, sqlValue(v))
		}
		_, err := tx.ExecContext(ctx, "INSERT INTO "+c.table+" ("+strings.Join(columns, ", ")+") VALUES ("+strings.Join(marks, ", ")+")", args...) // #nosec G202 -- see above
		return true, err
	}
	var current row
	if err := readRows(ctx, tx, "SELECT * FROM "+c.table+" WHERE id = ?", c.id, func(r row) { current = r }); err != nil {
		return false, err
	}
	if current == nil {
		return false, nil
	}
	group := func(column string) string {
		if g, ok := together[column]; ok {
			return g
		}
		return column
	}
	if c.before == nil && c.table == "deployment" {
		c.before = spare(c.after)
	}
	touched := map[string]bool{} // groups modified since the operation
	for name := range c.after {
		if !current.equal(c.after, name) && !automatic[name] {
			touched[group(name)] = true
		}
	}
	if c.before == nil {
		if len(touched) > 0 {
			return false, nil
		}
		if c.table == "device" {
			if err := forgetUnused(ctx, tx, c.id); err != nil {
				return false, err
			}
		}
		_, err := tx.ExecContext(ctx, "DELETE FROM "+c.table+" WHERE id = ?", c.id) // #nosec G202 -- see above
		return true, err
	}
	complete := true
	var sets []string
	var args []any
	for name, v := range c.before {
		if v == nil || c.after.equal(c.before, name) {
			continue
		}
		if automatic[name] && !current.equal(c.after, name) {
			continue // answered since then
		}
		if touched[group(name)] {
			complete = false
			continue
		}
		sets, args = append(sets, name+" = ?"), append(args, sqlValue(v))
	}
	if len(sets) == 0 {
		return complete, nil
	}
	_, err := tx.ExecContext(ctx, "UPDATE "+c.table+" SET "+strings.Join(sets, ", ")+" WHERE id = ?", append(args, c.id)...) // #nosec G202 -- see above
	return complete, err
}

func sqlValue(raw json.RawMessage) any {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil
	}
	if n, ok := v.(json.Number); ok {
		if i, err := n.Int64(); err == nil {
			return i
		}
		f, _ := n.Float64()
		return f
	}
	return v
}
