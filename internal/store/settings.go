package store

import (
	"context"
	"database/sql"
	"errors"
)

// DefaultTimezone applies until an administrator chooses another one.
const DefaultTimezone = "Europe/Paris"

// Timezone returns the time zone in which all dates are shown.
func (s *Store) Timezone(ctx context.Context) (string, error) {
	var v string
	err := s.read.QueryRowContext(ctx, "SELECT value FROM setting WHERE name = 'timezone'").Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return DefaultTimezone, nil
	}
	return v, err
}

// SetTimezone changes the time zone. The caller checks that it exists.
func (s *Store) SetTimezone(ctx context.Context, name string) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx,
			"INSERT INTO setting VALUES ('timezone', ?1) ON CONFLICT (name) DO UPDATE SET value = ?1", name)
		return err
	})
}
