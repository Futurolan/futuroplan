package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// Role is what a user may do. Each role includes the rights of the previous one.
type Role string

// Roles, from the least to the most powerful.
const (
	Viewer        Role = "viewer"
	Editor        Role = "editor"
	Administrator Role = "administrator"
)

// Valid tells whether the role exists.
func (r Role) Valid() bool { return r.rank() > 0 }

// Includes tells whether r has at least the rights of min.
func (r Role) Includes(min Role) bool { return min.Valid() && r.rank() >= min.rank() }

func (r Role) rank() int {
	switch r {
	case Viewer:
		return 1
	case Editor:
		return 2
	case Administrator:
		return 3
	}
	return 0
}

// User is a local account.
type User struct {
	ID          int64
	Username    string
	Role        Role
	Disabled    bool
	CreatedAt   time.Time
	LastLoginAt *time.Time
}

// Errors on accounts.
var (
	ErrUsernameTaken = errors.New("this username already exists")
	ErrAdminExists   = errors.New("an administrator already exists")
	ErrLastAdmin     = errors.New("the last active administrator must stay")
)

const userColumns = "user.id, username, role, disabled, user.created_at, last_login_at"

func scanUser(scan func(...any) error, extra ...any) (User, error) {
	var u User
	var created int64
	var login sql.NullInt64
	err := scan(append([]any{&u.ID, &u.Username, &u.Role, &u.Disabled, &created, &login}, extra...)...)
	if errors.Is(err, sql.ErrNoRows) {
		return u, ErrNotFound
	}
	u.CreatedAt = time.Unix(created, 0).UTC()
	if login.Valid {
		at := time.Unix(login.Int64, 0).UTC()
		u.LastLoginAt = &at
	}
	return u, err
}

type queryer interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func adminExists(ctx context.Context, q queryer) (exists bool, err error) {
	err = q.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM user WHERE role = 'administrator')").Scan(&exists)
	return exists, err
}

// AdminExists tells whether the first administrator was created.
func (s *Store) AdminExists(ctx context.Context) (bool, error) {
	return adminExists(ctx, s.read)
}

// CreateFirstAdmin creates an administrator, only if there is none.
func (s *Store) CreateFirstAdmin(ctx context.Context, username, hash string) (u User, err error) {
	err = s.tx(ctx, func(tx *sql.Tx) error {
		exists, err := adminExists(ctx, tx)
		if err != nil {
			return err
		}
		if exists {
			return ErrAdminExists
		}
		u, err = insertUser(ctx, tx, username, hash, Administrator)
		return err
	})
	return u, err
}

// CreateUser adds an account.
func (s *Store) CreateUser(ctx context.Context, username, hash string, role Role) (u User, err error) {
	err = s.tx(ctx, func(tx *sql.Tx) error {
		u, err = insertUser(ctx, tx, username, hash, role)
		return err
	})
	return u, err
}

func insertUser(ctx context.Context, tx *sql.Tx, username, hash string, role Role) (User, error) {
	u, err := scanUser(tx.QueryRowContext(ctx,
		"INSERT INTO user (username, password_hash, role, created_at) VALUES (?, ?, ?, ?) RETURNING "+userColumns,
		username, hash, role, time.Now().Unix()).Scan)
	if isUnique(err) {
		return u, ErrUsernameTaken
	}
	return u, err
}

// Users lists the accounts by name.
func (s *Store) Users(ctx context.Context) ([]User, error) {
	rows, err := s.read.QueryContext(ctx, "SELECT "+userColumns+" FROM user ORDER BY username")
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	users := []User{}
	for rows.Next() {
		u, err := scanUser(rows.Scan)
		if err != nil {
			return nil, err
		}
		users = append(users, u)
	}
	return users, rows.Err()
}

// UserByName returns an account and its password hash.
func (s *Store) UserByName(ctx context.Context, username string) (u User, hash string, err error) {
	u, err = scanUser(s.read.QueryRowContext(ctx,
		"SELECT "+userColumns+", password_hash FROM user WHERE username = ?", username).Scan, &hash)
	return u, hash, err
}

// UpdateUser changes the role of an account and whether it is disabled. A
// disabled account is signed out everywhere.
func (s *Store) UpdateUser(ctx context.Context, id int64, role Role, disabled bool) (u User, err error) {
	err = s.tx(ctx, func(tx *sql.Tx) error {
		u, err = scanUser(tx.QueryRowContext(ctx,
			"UPDATE user SET role = ?, disabled = ? WHERE id = ? RETURNING "+userColumns, role, disabled, id).Scan)
		if err != nil {
			return err
		}
		var active bool
		if err := tx.QueryRowContext(ctx,
			"SELECT EXISTS (SELECT 1 FROM user WHERE role = 'administrator' AND NOT disabled)").Scan(&active); err != nil {
			return err
		}
		if !active {
			return ErrLastAdmin
		}
		if disabled {
			_, err = tx.ExecContext(ctx, "DELETE FROM session WHERE user_id = ?", id)
		}
		return err
	})
	return u, err
}

// SetPassword changes a password and signs the account out everywhere, except
// from the session keep (nil for none).
func (s *Store) SetPassword(ctx context.Context, id int64, hash string, keep []byte) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, "UPDATE user SET password_hash = ? WHERE id = ?", hash, id)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n == 0 {
			return errors.Join(err, ErrNotFound)
		}
		if keep == nil {
			keep = []byte{}
		}
		_, err = tx.ExecContext(ctx, "DELETE FROM session WHERE user_id = ? AND token_hash <> ?", id, keep)
		return err
	})
}

// CreateSession signs a user in. Only the hash of the token is stored.
func (s *Store) CreateSession(ctx context.Context, tokenHash []byte, userID int64, now, expires time.Time) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "DELETE FROM session WHERE expires_at <= ?", now.Unix()); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO session VALUES (?, ?, ?, ?)",
			tokenHash, userID, now.Unix(), expires.Unix()); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "UPDATE user SET last_login_at = ? WHERE id = ?", now.Unix(), userID)
		return err
	})
}

// SessionUser returns the active account of a valid session, and its expiry.
func (s *Store) SessionUser(ctx context.Context, tokenHash []byte, now time.Time) (User, time.Time, error) {
	var expires int64
	u, err := scanUser(s.read.QueryRowContext(ctx, "SELECT "+userColumns+`, expires_at
		FROM session JOIN user ON user.id = user_id
		WHERE token_hash = ? AND expires_at > ? AND NOT disabled`, tokenHash, now.Unix()).Scan, &expires)
	return u, time.Unix(expires, 0).UTC(), err
}

// ExtendSession postpones the expiry of a session.
func (s *Store) ExtendSession(ctx context.Context, tokenHash []byte, expires time.Time) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "UPDATE session SET expires_at = ? WHERE token_hash = ?", expires.Unix(), tokenHash)
		return err
	})
}

// DeleteSession signs out.
func (s *Store) DeleteSession(ctx context.Context, tokenHash []byte) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "DELETE FROM session WHERE token_hash = ?", tokenHash)
		return err
	})
}
