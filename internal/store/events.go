package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/Futurolan/futuroplan/internal/inventory"
)

// Event is one edition of the LAN party.
type Event struct {
	ID        int64     `json:"id"`
	Name      string    `json:"name"`
	Mode      string    `json:"mode"`
	Active    bool      `json:"active"`
	CreatedAt time.Time `json:"createdAt"`
	Placed    int       `json:"placed"`
	Plans     int       `json:"plans"`
	Period
}

// Period is the production of an event, when an outage matters most. Both ends
// are set, or none.
type Period struct {
	Start *time.Time `json:"productionStart"`
	End   *time.Time `json:"productionEnd"`
}

func (p Period) seconds() (start, end any) {
	if p.Start == nil || p.End == nil {
		return nil, nil
	}
	return p.Start.Unix(), p.End.Unix()
}

// ErrNoEvent is returned when a change needs an active event.
var ErrNoEvent = inventory.Refuse("Aucun événement n'est actif.")

func activeEvent(ctx context.Context, q queryer) (id int64, err error) {
	err = q.QueryRowContext(ctx, "SELECT id FROM event WHERE active = 1").Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNoEvent
	}
	return id, err
}

// eventOf returns the event a person works on: the one they are looking at, or
// the active one.
func eventOf(ctx context.Context, q queryer, by Actor) (id int64, err error) {
	if by.Event == 0 {
		return activeEvent(ctx, q)
	}
	err = q.QueryRowContext(ctx, "SELECT id FROM event WHERE id = ?", by.Event).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, inventory.Refuse("Cet événement n'existe plus.")
	}
	return id, err
}

func (s *Store) events(ctx context.Context, q rowsQueryer) ([]Event, error) {
	rows, err := q.QueryContext(ctx, `SELECT id, name, mode, active, created_at, production_start, production_end,
		(SELECT COUNT(plan_id) FROM deployment WHERE event_id = event.id),
		(SELECT COUNT(*) FROM plan WHERE event_id = event.id)
		FROM event ORDER BY id DESC`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []Event{}
	for rows.Next() {
		var e Event
		var created int64
		var start, end sql.NullInt64
		if err := rows.Scan(&e.ID, &e.Name, &e.Mode, &e.Active, &created, &start, &end, &e.Placed, &e.Plans); err != nil {
			return nil, err
		}
		e.CreatedAt = time.Unix(created, 0).UTC()
		if start.Valid && end.Valid {
			from, to := time.Unix(start.Int64, 0).UTC(), time.Unix(end.Int64, 0).UTC()
			e.Period = Period{&from, &to}
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// NewEvent describes an event to create, possibly from a previous one.
type NewEvent struct {
	Name      string `json:"name"`
	From      int64  `json:"from"`
	Plans     bool   `json:"plans"`
	Positions bool   `json:"positions"`
	Links     bool   `json:"links"`
	Period    Period `json:"-"`
	// Blank is added when the event would have no plan, so that devices can be
	// placed at once. By is its author.
	Blank PlanSource `json:"-"`
	By    Actor      `json:"-"`
}

// CreateEvent adds an event. The first one becomes active.
func (s *Store) CreateEvent(ctx context.Context, n NewEvent) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		start, end := n.Period.seconds()
		res, err := tx.ExecContext(ctx, `INSERT INTO event (name, active, created_at, production_start, production_end)
			VALUES (?, NOT EXISTS (SELECT 1 FROM event WHERE active = 1), ?, ?, ?)`, n.Name, time.Now().Unix(), start, end)
		if isUnique(err) {
			return errEventName
		}
		if err != nil {
			return err
		}
		id, err := res.LastInsertId()
		if err != nil {
			return err
		}
		if n.From != 0 {
			if err := copyEvent(ctx, tx, n, id); err != nil {
				return err
			}
		}
		var planned bool
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM plan WHERE event_id = ?)", id).Scan(&planned); err != nil {
			return err
		}
		if planned || n.Blank.Files == "" {
			return nil
		}
		plan, err := insertPlan(ctx, tx, id, BlankName)
		if err != nil {
			return err
		}
		return insertVersion(ctx, tx, n.By, plan, n.Blank)
	})
}

var errEventName = inventory.Refuse("Un événement porte déjà ce nom.")

func copyEvent(ctx context.Context, tx *sql.Tx, n NewEvent, id int64) error {
	var exists bool
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM event WHERE id = ?)", n.From).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return ErrNotFound
	}
	// The usual address is the reference from one edition to the next.
	if _, err := tx.ExecContext(ctx, `INSERT INTO deployment (event_id, device_id, ip)
		SELECT ?, device_id, device.ip FROM deployment JOIN device ON device.id = device_id
		WHERE event_id = ? AND NOT archived`, id, n.From); err != nil {
		return err
	}
	if n.Links {
		if _, err := tx.ExecContext(ctx, `INSERT INTO link (event_id, device_a, port_a, device_b, port_b, origin, created_at, created_by)
			SELECT ?1, device_a, port_a, device_b, port_b, origin, created_at, created_by FROM link WHERE event_id = ?2
			AND device_a IN (SELECT device_id FROM deployment WHERE event_id = ?1) AND device_b IN (SELECT device_id FROM deployment WHERE event_id = ?1)
			ORDER BY id`, id, n.From); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE deployment SET root = 1 WHERE event_id = ?
			AND device_id IN (SELECT device_id FROM deployment WHERE event_id = ? AND root)`, id, n.From); err != nil {
			return err
		}
	}
	if !n.Plans {
		return nil
	}
	var plans []int64
	if err := each(ctx, tx, "SELECT id FROM plan WHERE event_id = ? AND version_id IS NOT NULL ORDER BY position, id", func(scan func(...any) error) error {
		var p int64
		defer func() { plans = append(plans, p) }()
		return scan(&p)
	}, n.From); err != nil {
		return err
	}
	for _, from := range plans {
		var to, version int64
		if err := tx.QueryRowContext(ctx, `INSERT INTO plan (event_id, name, position, crop_x0, crop_y0, crop_x1, crop_y1)
			SELECT ?, name, position, crop_x0, crop_y0, crop_x1, crop_y1 FROM plan WHERE id = ? RETURNING id`, id, from).Scan(&to); err != nil {
			return err
		}
		if err := tx.QueryRowContext(ctx, `INSERT INTO plan_version (plan_id, files, file_name, kind, page, status, width, height, scale, max_zoom, published, created_at, created_by)
			SELECT ?, files, file_name, kind, page, status, width, height, scale, max_zoom, published, created_at, created_by
			FROM plan_version WHERE id = (SELECT version_id FROM plan WHERE id = ?) RETURNING id`, to, from).Scan(&version); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE plan SET version_id = ? WHERE id = ?", version, to); err != nil {
			return err
		}
		if !n.Positions {
			continue
		}
		if _, err := tx.ExecContext(ctx, `UPDATE deployment SET plan_id = ?1, x = old.x, y = old.y, placed_at = old.placed_at, placed_by = old.placed_by
			FROM deployment AS old WHERE old.plan_id = ?2 AND old.device_id = deployment.device_id AND deployment.event_id = ?3`, to, from, id); err != nil {
			return err
		}
	}
	return nil
}

// UpdateEvent changes the name and the production period of an event.
func (s *Store) UpdateEvent(ctx context.Context, id int64, name string, p Period) error {
	start, end := p.seconds()
	err := s.execOne(ctx, "UPDATE event SET name = ?, production_start = ?, production_end = ? WHERE id = ?", name, start, end, id)
	if isUnique(err) {
		return errEventName
	}
	return err
}

// ActivateEvent chooses the event that is monitored, and shown unless a
// person looks at another one.
func (s *Store) ActivateEvent(ctx context.Context, id int64) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "UPDATE event SET active = 0 WHERE active = 1"); err != nil {
			return err
		}
		return execOne(ctx, tx, "UPDATE event SET active = 1 WHERE id = ?", id)
	})
}

// DeleteEvent removes an event, its plans and its positions. The inventory stays.
func (s *Store) DeleteEvent(ctx context.Context, by Actor, id int64) (int64, error) {
	if err := s.Backup(ctx, BackupDelete); err != nil {
		return 0, err
	}
	return s.record(ctx, by, id, Administrator, func(tx *sql.Tx) (string, error) {
		var name string
		var active bool
		err := tx.QueryRowContext(ctx, "SELECT name, active FROM event WHERE id = ?", id).Scan(&name, &active)
		if errors.Is(err, sql.ErrNoRows) {
			return "", ErrNotFound
		}
		if err != nil {
			return "", err
		}
		if active {
			return "", inventory.Refuse("L'événement actif ne peut pas être supprimé. Active d'abord un autre événement.")
		}
		for _, q := range []string{
			"DELETE FROM link WHERE event_id = ?",
			"DELETE FROM deployment WHERE event_id = ?",
			"DELETE FROM plan_version WHERE plan_id IN (SELECT id FROM plan WHERE event_id = ?)",
			"DELETE FROM plan WHERE event_id = ?",
			"DELETE FROM event WHERE id = ?",
		} {
			if _, err := tx.ExecContext(ctx, q, id); err != nil {
				return "", err
			}
		}
		return "Suppression de l'événement " + name, nil
	})
}

type execer interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

// execOne runs a change that must touch a row.
func execOne(ctx context.Context, tx execer, query string, args ...any) error {
	res, err := tx.ExecContext(ctx, query, args...)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return errors.Join(err, ErrNotFound)
	}
	return nil
}

func (s *Store) execOne(ctx context.Context, query string, args ...any) error {
	return s.tx(ctx, func(tx *sql.Tx) error { return execOne(ctx, tx, query, args...) })
}
