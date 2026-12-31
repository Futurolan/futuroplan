package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

// PushPreferences are what a person does not want to be told.
type PushPreferences struct {
	MutedTypes []string   `json:"mutedTypes"`
	MutedPlans []int64    `json:"mutedPlans"`
	MutedUntil *time.Time `json:"mutedUntil"`
}

// PushSubscription is a browser that accepts notifications, with what its
// owner wants.
type PushSubscription struct {
	ID          int64
	Endpoint    string
	Key, Auth   []byte
	Preferences PushPreferences
}

// Subscribe registers the browser of a session, in place of what it had.
func (s *Store) Subscribe(ctx context.Context, session []byte, endpoint string, key, auth []byte) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		// The same browser may come back with another account.
		if _, err := tx.ExecContext(ctx, "DELETE FROM push_subscription WHERE session = ? OR endpoint = ?", session, endpoint); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "INSERT INTO push_subscription (session, endpoint, key, auth, created_at) VALUES (?, ?, ?, ?, ?)",
			session, endpoint, key, auth, time.Now().Unix())
		return err
	})
}

// Unsubscribe forgets the browser of a session.
func (s *Store) Unsubscribe(ctx context.Context, session []byte) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "DELETE FROM push_subscription WHERE session = ?", session)
		return err
	})
}

// RemoveSubscription forgets a browser that no longer accepts anything.
func (s *Store) RemoveSubscription(ctx context.Context, id int64) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "DELETE FROM push_subscription WHERE id = ?", id)
		return err
	})
}

func scanPreferences(types, plans string, until sql.NullInt64) (p PushPreferences, err error) {
	if until.Valid {
		at := time.Unix(until.Int64, 0).UTC()
		p.MutedUntil = &at
	}
	return p, errors.Join(json.Unmarshal([]byte(types), &p.MutedTypes), json.Unmarshal([]byte(plans), &p.MutedPlans))
}

// PushPreferences returns those of a person.
func (s *Store) PushPreferences(ctx context.Context, userID int64) (PushPreferences, error) {
	types, plans, until := "[]", "[]", sql.NullInt64{}
	err := s.read.QueryRowContext(ctx, "SELECT muted_types, muted_plans, muted_until FROM push_preference WHERE user_id = ?", userID).Scan(&types, &plans, &until)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return PushPreferences{}, err
	}
	return scanPreferences(types, plans, until)
}

// SetPushPreferences replaces them.
func (s *Store) SetPushPreferences(ctx context.Context, userID int64, p PushPreferences) error {
	if p.MutedTypes == nil {
		p.MutedTypes = []string{}
	}
	if p.MutedPlans == nil {
		p.MutedPlans = []int64{}
	}
	types, err1 := json.Marshal(p.MutedTypes)
	plans, err2 := json.Marshal(p.MutedPlans)
	if err := errors.Join(err1, err2); err != nil {
		return err
	}
	var until any
	if p.MutedUntil != nil {
		until = p.MutedUntil.Unix()
	}
	return s.tx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO push_preference VALUES (?1, ?2, ?3, ?4)
			ON CONFLICT (user_id) DO UPDATE SET muted_types = ?2, muted_plans = ?3, muted_until = ?4`, userID, string(types), string(plans), until)
		return err
	})
}

// PushSubscriptions returns those of the active accounts, or only the one of a
// session.
func (s *Store) PushSubscriptions(ctx context.Context, session []byte) ([]PushSubscription, error) {
	var out []PushSubscription
	err := each(ctx, s.read, `SELECT push_subscription.id, endpoint, key, auth, COALESCE(muted_types, '[]'), COALESCE(muted_plans, '[]'), muted_until
		FROM push_subscription JOIN session ON token_hash = session JOIN user ON user.id = session.user_id
		LEFT JOIN push_preference ON push_preference.user_id = user.id
		WHERE NOT disabled AND expires_at > ?1 AND (?2 IS NULL OR session = ?2)`, func(scan func(...any) error) error {
		var p PushSubscription
		var types, plans string
		var until sql.NullInt64
		if err := scan(&p.ID, &p.Endpoint, &p.Key, &p.Auth, &types, &plans, &until); err != nil {
			return err
		}
		var err error
		p.Preferences, err = scanPreferences(types, plans, until)
		out = append(out, p)
		return err
	}, time.Now().Unix(), session)
	return out, err
}
