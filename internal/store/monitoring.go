package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/netip"
	"time"

	"github.com/Futurolan/futuroplan/internal/inventory"
	"github.com/Futurolan/futuroplan/internal/state"
)

// Rules tell how devices are checked. In those of a device, 0 stands for the
// default value.
type Rules struct {
	Interval  int `json:"interval"` // seconds
	Failures  int `json:"failures"`
	Successes int `json:"successes"`
}

// DefaultRules apply until an administrator changes them.
var DefaultRules = Rules{Interval: 10, Failures: 3, Successes: 2}

// Check refuses the values that make no sense. zero tells whether 0 is allowed.
func (r Rules) Check(zero bool) error {
	for _, v := range []struct {
		value, least, most int
		message            string
	}{
		{r.Interval, 2, 300, "L'intervalle va de 2 à 300 secondes."},
		{r.Failures, 1, 20, "Le nombre d'échecs va de 1 à 20."},
		{r.Successes, 1, 20, "Le nombre de réponses va de 1 à 20."},
	} {
		if (v.value < v.least || v.value > v.most) && (!zero || v.value != 0) {
			return inventory.Refuse("%s", v.message)
		}
	}
	return nil
}

func (r Rules) or(d Rules) Rules {
	pick := func(v, fallback int) int {
		if v == 0 {
			return fallback
		}
		return v
	}
	return Rules{pick(r.Interval, d.Interval), pick(r.Failures, d.Failures), pick(r.Successes, d.Successes)}
}

const rulesSetting = "monitoring"

func defaultRules(ctx context.Context, q queryer) (Rules, error) {
	var v string
	err := q.QueryRowContext(ctx, "SELECT value FROM setting WHERE name = ?", rulesSetting).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return DefaultRules, nil
	}
	if err != nil {
		return DefaultRules, err
	}
	var r Rules
	err = json.Unmarshal([]byte(v), &r)
	return r.or(DefaultRules), err
}

// SetDefaultRules changes how the devices without rules of their own are checked.
func (s *Store) SetDefaultRules(ctx context.Context, r Rules) error {
	if err := r.Check(false); err != nil {
		return err
	}
	v, err := json.Marshal(r)
	if err != nil {
		return err
	}
	return s.tx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "INSERT INTO setting VALUES (?1, ?2) ON CONFLICT (name) DO UPDATE SET value = ?2", rulesSetting, string(v))
		return err
	})
}

// SetDeviceRules changes how one device is checked.
func (s *Store) SetDeviceRules(ctx context.Context, by Actor, id int64, r Rules) (int64, error) {
	if err := r.Check(true); err != nil {
		return 0, err
	}
	return s.recordEvent(ctx, by, func(tx *sql.Tx, _ int64) (string, error) {
		d, err := readDevice(ctx, tx, id)
		if err != nil {
			return "", err
		}
		return "Réglages de supervision de " + d.Name, execOne(ctx, tx,
			"UPDATE device SET ping_interval = NULLIF(?, 0), ping_failures = NULLIF(?, 0), ping_successes = NULLIF(?, 0) WHERE id = ?",
			r.Interval, r.Failures, r.Successes, id)
	})
}

// SetMode moves the active event to the setup or live.
func (s *Store) SetMode(ctx context.Context, by Actor, id int64, live bool) (int64, error) {
	return s.record(ctx, by, id, Editor, func(tx *sql.Tx) (string, error) {
		var active, now bool
		err := tx.QueryRowContext(ctx, "SELECT active, mode = 'live' FROM event WHERE id = ?", id).Scan(&active, &now)
		if errors.Is(err, sql.ErrNoRows) {
			return "", ErrNotFound
		}
		if err != nil {
			return "", err
		}
		if !active {
			return "", inventory.Refuse("Seul l'événement actif est supervisé : active-le d'abord.")
		}
		if live == now {
			return "", nil
		}
		if live {
			_, err = tx.ExecContext(ctx, "UPDATE event SET mode = 'live', live_at = ? WHERE id = ?", time.Now().Unix(), id)
			return "Passage en exploitation", err
		}
		_, err = tx.ExecContext(ctx, "UPDATE event SET mode = 'setup', live_at = NULL WHERE id = ?", id)
		return "Retour en montage", err
	})
}

func date(v sql.NullInt64) time.Time {
	if !v.Valid {
		return time.Time{}
	}
	return time.Unix(v.Int64, 0)
}

// Fleet returns what must be checked: the devices placed in the active event,
// and the one next to the server. The others are spares.
func (s *Store) Fleet(ctx context.Context) (f state.Fleet, err error) {
	tx, err := s.read.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return f, err
	}
	defer func() { _ = tx.Rollback() }()
	var liveAt sql.NullInt64
	err = tx.QueryRowContext(ctx, "SELECT id, live_at FROM event WHERE active = 1").Scan(&f.EventID, &liveAt)
	if errors.Is(err, sql.ErrNoRows) {
		return f, nil
	}
	if err != nil {
		return f, err
	}
	defaults, err := defaultRules(ctx, tx)
	if err != nil {
		return f, err
	}
	if f.Patience, err = patience(ctx, tx); err != nil {
		return f, err
	}
	if err = each(ctx, tx, "SELECT DISTINCT device_a, device_b FROM link WHERE event_id = ? ORDER BY 1, 2", func(scan func(...any) error) error {
		var p [2]int64
		defer func() { f.Pairs = append(f.Pairs, p) }()
		return scan(&p[0], &p[1])
	}, f.EventID); err != nil {
		return f, err
	}
	// The way to the server is known even when the device next to it is not placed.
	if err = each(ctx, tx, "SELECT device_id FROM deployment WHERE event_id = ? AND root ORDER BY 1", func(scan func(...any) error) error {
		var id int64
		defer func() { f.Roots = append(f.Roots, id) }()
		return scan(&id)
	}, f.EventID); err != nil {
		return f, err
	}
	err = each(ctx, tx, `SELECT deployment.id, device.id, COALESCE(`+eventAddress+`, ''), placed_at, maintenance_at, first_seen_at,
		COALESCE(ping_interval, 0), COALESCE(ping_failures, 0), COALESCE(ping_successes, 0),
		COALESCE(last.state, ''), COALESCE(seen.state <> 'up', 0), COALESCE(seen.state = 'unreachable', 0), seen.at
		FROM deployment JOIN device ON device.id = deployment.device_id
		LEFT JOIN state_change AS last ON last.id = (SELECT MAX(id) FROM state_change AS c WHERE c.event_id = deployment.event_id AND c.device_id = device.id)
		LEFT JOIN state_change AS seen ON seen.id = (SELECT MAX(id) FROM state_change AS c WHERE c.event_id = deployment.event_id AND c.device_id = device.id
			AND c.state IN ('up', 'down', 'unreachable'))
		WHERE deployment.event_id = ? AND plan_id IS NOT NULL ORDER BY device.id`, func(scan func(...any) error) error {
		t := state.Target{Context: state.Context{Live: date(liveAt)}}
		var ip string
		var placed, maintenance, first, since sql.NullInt64
		var r Rules
		if err := scan(&t.DeploymentID, &t.DeviceID, &ip, &placed, &maintenance, &first,
			&r.Interval, &r.Failures, &r.Successes, &t.Recorded, &t.WasDown, &t.WasCut, &since); err != nil {
			return err
		}
		r = r.or(defaults)
		t.Rules = state.Rules{Interval: time.Duration(r.Interval) * time.Second, Failures: r.Failures, Successes: r.Successes}
		t.Context.Address, _ = netip.ParseAddr(ip) // not valid when unknown
		t.Context.Placed, t.Context.Maintenance = date(placed), date(maintenance)
		t.FirstSeen, t.Since = date(first), date(since)
		if t.FirstSeen.IsZero() {
			t.WasDown, t.WasCut, t.Since = false, false, time.Time{} // those of a device it replaced, or of a previous stay
		} else if t.Since.IsZero() || t.Since.Before(t.FirstSeen) {
			t.WasDown, t.WasCut, t.Since = false, false, t.FirstSeen
		}
		f.Targets = append(f.Targets, t)
		return nil
	}, f.EventID)
	return f, err
}

// Record completes the history of the states, all or nothing.
func (s *Store) Record(ctx context.Context, changes []state.Change) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		for _, c := range changes {
			if c.State != "" {
				// The device may have been deleted meanwhile.
				if _, err := tx.ExecContext(ctx, `INSERT INTO state_change (event_id, device_id, at, state)
					SELECT ?, id, ?, ? FROM device WHERE id = ?`, c.EventID, c.At.Unix(), c.State, c.DeviceID); err != nil {
					return err
				}
			}
			if !c.FirstSeen.IsZero() {
				if _, err := tx.ExecContext(ctx, "UPDATE deployment SET first_seen_at = ? WHERE id = ? AND first_seen_at IS NULL",
					c.FirstSeen.Unix(), c.DeploymentID); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

// StateChange is a line of the history of a device.
type StateChange struct {
	At    time.Time   `json:"at"`
	State state.State `json:"state"`
}

// StateChanges returns the latest changes of a device in an event (0 for the
// active one), the last one first.
func (s *Store) StateChanges(ctx context.Context, eventID, deviceID int64) ([]StateChange, error) {
	out := []StateChange{}
	err := each(ctx, s.read, `SELECT at, state FROM state_change
		WHERE event_id = COALESCE(NULLIF(?, 0), (SELECT id FROM event WHERE active = 1)) AND device_id = ? ORDER BY id DESC LIMIT 50`,
		func(scan func(...any) error) error {
			var at int64
			var c StateChange
			err := scan(&at, &c.State)
			c.At = time.Unix(at, 0).UTC()
			out = append(out, c)
			return err
		}, eventID, deviceID)
	return out, err
}

// Outage is a period when a device was down.
type Outage struct {
	ID       int64      `json:"id"`
	DeviceID int64      `json:"deviceId"`
	Name     string     `json:"name"`
	Start    time.Time  `json:"start"`
	End      *time.Time `json:"end"` // nil when nothing is known after it
	// Then is the state that ended it.
	Then state.State `json:"then"`
}

// Outages returns the latest outages of an event, 0 for the active one.
func (s *Store) Outages(ctx context.Context, eventID int64) ([]Outage, error) {
	out := []Outage{}
	err := each(ctx, s.read, `SELECT c.id, c.device_id, device.name, c.at, next.at, COALESCE(next.state, '')
		FROM state_change AS c JOIN device ON device.id = c.device_id
		LEFT JOIN state_change AS next ON next.id = (SELECT MIN(id) FROM state_change AS n
			WHERE n.event_id = c.event_id AND n.device_id = c.device_id AND n.id > c.id)
		WHERE c.event_id = COALESCE(NULLIF(?, 0), (SELECT id FROM event WHERE active = 1)) AND c.state = 'down'
		ORDER BY c.id DESC LIMIT 300`, func(scan func(...any) error) error {
		var o Outage
		var start int64
		var end sql.NullInt64
		err := scan(&o.ID, &o.DeviceID, &o.Name, &start, &end, &o.Then)
		o.Start = time.Unix(start, 0).UTC()
		if end.Valid {
			at := time.Unix(end.Int64, 0).UTC()
			o.End = &at
		}
		out = append(out, o)
		return err
	}, eventID)
	return out, err
}
