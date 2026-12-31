// Package store gives access to the SQLite database and protects it: durable
// writes, internal copies, automatic recovery.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

const dbName = "futuroplan.db"

// ErrNotFound is returned when a requested row does not exist.
var ErrNotFound = errors.New("not found")

// Store is the database of one FuturoPLAN instance.
type Store struct {
	dir  string
	lock *os.File
	// write has a single connection: SQLite allows one writer at a time, and
	// waiting in Go is fairer than waiting on a file lock.
	write *sql.DB
	read  *sql.DB
	// traffic is nil when its file cannot be used.
	traffic *sql.DB

	mu         sync.Mutex // protects the fields below, and serialises copies
	savedAt    int64      // total_changes() at the last copy
	lastBackup time.Time
	backupErr  error
}

// Open opens the database of a data directory, creating, recovering and
// migrating it as needed.
func Open(ctx context.Context, dir string, migrations fs.FS) (*Store, error) {
	if err := os.MkdirAll(filepath.Join(dir, backupDir), 0o700); err != nil {
		return nil, err
	}
	s := &Store{dir: dir, savedAt: -1}
	if err := s.acquire(); err != nil {
		return nil, err
	}
	if err := s.open(ctx, migrations); err != nil {
		_ = s.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) open(ctx context.Context, migrations fs.FS) error {
	if err := recoverIfDamaged(ctx, s.dir, time.Now()); err != nil {
		return fmt.Errorf("check database: %w", err)
	}
	var err error
	path := filepath.Join(s.dir, dbName)
	if s.write, err = sql.Open("sqlite", dsn(path, "rwc")+"&_txlock=immediate"); err != nil {
		return err
	}
	s.write.SetMaxOpenConns(1)
	// Never recycled: total_changes() belongs to the connection.
	s.write.SetConnMaxLifetime(0)
	s.write.SetConnMaxIdleTime(0)
	if err := s.migrate(ctx, migrations); err != nil {
		return fmt.Errorf("migrate database: %w", err)
	}
	if s.read, err = sql.Open("sqlite", dsn(path, "rwc")+"&_pragma=query_only(1)"); err != nil {
		return err
	}
	s.read.SetMaxOpenConns(4)
	if list, err := listBackups(s.dir); err == nil && len(list) > 0 {
		s.lastBackup = list[0].at
	}
	s.openTraffic(ctx)
	return s.read.PingContext(ctx)
}

// acquire refuses a second process on the same data: recovery moves files,
// which must never happen under a running instance.
func (s *Store) acquire() error {
	f, err := os.OpenFile(filepath.Join(s.dir, "lock"), os.O_CREATE|os.O_RDWR, 0o600) // #nosec G304 -- internal path
	if err != nil {
		return err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil { // #nosec G115 -- a descriptor fits an int
		_ = f.Close()
		return fmt.Errorf("data directory %s is used by another process: %w", s.dir, err)
	}
	s.lock = f
	return nil
}

// Close releases the database.
func (s *Store) Close() error {
	var errs []error
	if s.read != nil {
		errs = append(errs, s.read.Close())
	}
	if s.traffic != nil {
		errs = append(errs, s.traffic.Close())
	}
	if s.write != nil {
		errs = append(errs, s.write.Close())
	}
	if s.lock != nil {
		errs = append(errs, s.lock.Close())
	}
	return errors.Join(errs...)
}

// tx runs fn in a write transaction.
func (s *Store) tx(ctx context.Context, fn func(*sql.Tx) error) error {
	tx, err := s.write.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		if rerr := tx.Rollback(); rerr != nil && !errors.Is(rerr, sql.ErrTxDone) {
			slog.Error("rollback", "error", rerr)
		}
		return err
	}
	return tx.Commit()
}

func dsn(path, mode string) string {
	q := url.Values{"mode": {mode}, "_pragma": {
		"busy_timeout(5000)", "journal_mode(WAL)", "synchronous(FULL)", "foreign_keys(1)",
	}}
	return (&url.URL{Scheme: "file", OmitHost: true, Path: path, RawQuery: q.Encode()}).String()
}

// sqliteCode returns the primary SQLite result code of an error, or 0.
func sqliteCode(err error) int {
	var e *sqlite.Error
	if errors.As(err, &e) {
		return e.Code() & 0xff
	}
	return 0
}

func isUnique(err error) bool {
	var e *sqlite.Error
	return errors.As(err, &e) && e.Code() == sqlite3.SQLITE_CONSTRAINT_UNIQUE
}

func isConstraint(err error) bool { return sqliteCode(err) == sqlite3.SQLITE_CONSTRAINT }

func isCorrupt(err error) bool {
	c := sqliteCode(err)
	return c == sqlite3.SQLITE_CORRUPT || c == sqlite3.SQLITE_NOTADB
}
