package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"modernc.org/sqlite"
)

const (
	backupDir      = "backups"
	backupInterval = 15 * time.Minute
	backupLayout   = "20060102T150405.000Z"
	maxBackupBytes = 1 << 30
)

// BackupKind says why a copy was made.
type BackupKind string

// Kinds of copies.
const (
	BackupAuto      BackupKind = "auto"
	BackupMigration BackupKind = "migration"
	BackupImport    BackupKind = "import"
	BackupDelete    BackupKind = "delete"
)

type backupFile struct {
	path string
	kind BackupKind
	at   time.Time
	size int64
}

// Backup makes a verified copy of the database on the same disk.
func (s *Store) Backup(ctx context.Context, kind BackupKind) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.backup(ctx, kind, time.Now())
}

// backup must be called with mu held.
func (s *Store) backup(ctx context.Context, kind BackupKind, now time.Time) error {
	changes, err := s.copyTo(ctx, kind, now)
	s.backupErr = err
	if err != nil {
		return err
	}
	s.savedAt = changes
	s.lastBackup = now
	if err := pruneBackups(s.dir, now); err != nil {
		slog.Warn("remove old copies", "error", err)
	}
	return nil
}

func (s *Store) copyTo(ctx context.Context, kind BackupKind, now time.Time) (changes int64, err error) {
	name := fmt.Sprintf("futuroplan-%s-%s.db", now.UTC().Format(backupLayout), kind)
	path := filepath.Join(s.dir, backupDir, name)
	tmp := path + ".tmp"
	defer func() {
		if err != nil {
			_ = os.Remove(tmp)
		}
	}()

	conn, err := s.write.Conn(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { _ = conn.Close() }()
	if err := conn.QueryRowContext(ctx, "SELECT total_changes()").Scan(&changes); err != nil {
		return 0, err
	}
	err = conn.Raw(func(c any) error {
		src, ok := c.(interface {
			NewBackup(string) (*sqlite.Backup, error)
		})
		if !ok {
			return errors.New("the SQLite driver has no backup function")
		}
		b, err := src.NewBackup((&url.URL{Scheme: "file", OmitHost: true, Path: tmp}).String())
		if err != nil {
			return err
		}
		_, err = b.Step(-1)
		return errors.Join(err, b.Finish())
	})
	if err != nil {
		return 0, err
	}
	if err := checkCopy(ctx, tmp); err != nil {
		return 0, fmt.Errorf("verify copy: %w", err)
	}
	f, err := os.OpenFile(tmp, os.O_RDWR, 0o600) // #nosec G304 -- internal path
	if err != nil {
		return 0, err
	}
	return changes, publish(f, tmp, path, errors.Join(f.Chmod(0o600), f.Sync()))
}

// RunBackups makes a copy every 15 minutes when data changed, until ctx ends.
func (s *Store) RunBackups(ctx context.Context) {
	tick := time.NewTicker(backupInterval)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			if err := s.backupIfChanged(ctx, time.Now()); err != nil && ctx.Err() == nil {
				slog.Error("internal copy failed", "error", err)
			}
		}
	}
}

func (s *Store) backupIfChanged(ctx context.Context, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var changes int64
	if err := s.write.QueryRowContext(ctx, "SELECT total_changes()").Scan(&changes); err != nil {
		s.backupErr = err
		return err
	}
	if changes == s.savedAt && s.backupErr == nil {
		return nil
	}
	return s.backup(ctx, BackupAuto, now)
}

// checkCopy verifies a closed database file without creating files next to it.
func checkCopy(ctx context.Context, path string) error {
	u := url.URL{Scheme: "file", OmitHost: true, Path: path, RawQuery: "mode=ro&immutable=1"}
	return integrity(ctx, u.String())
}

var errDamaged = errors.New("integrity check failed")

func integrity(ctx context.Context, dsn string) error {
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()
	var result string
	if err := db.QueryRowContext(ctx, "PRAGMA integrity_check(1)").Scan(&result); err != nil {
		return err
	}
	if result != "ok" {
		return fmt.Errorf("%w: %s", errDamaged, result)
	}
	return nil
}

// listBackups returns the copies, newest first.
func listBackups(dir string) ([]backupFile, error) {
	entries, err := os.ReadDir(filepath.Join(dir, backupDir))
	if err != nil {
		return nil, err
	}
	var list []backupFile
	for _, e := range entries {
		base, ok := strings.CutSuffix(strings.TrimPrefix(e.Name(), "futuroplan-"), ".db")
		stamp, kind, ok2 := strings.Cut(base, "-")
		at, err := time.Parse(backupLayout, stamp)
		if !ok || !ok2 || err != nil {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		list = append(list, backupFile{filepath.Join(dir, backupDir, e.Name()), BackupKind(kind), at, info.Size()})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].at.After(list[j].at) })
	return list, nil
}

// pruneBackups limits the copies in number and in size.
func pruneBackups(dir string, now time.Time) error {
	list, err := listBackups(dir)
	if err != nil {
		return err
	}
	var errs []error
	for _, b := range obsolete(list, now) {
		errs = append(errs, os.Remove(b.path))
	}
	// Leftovers of an interrupted copy.
	tmp, _ := filepath.Glob(filepath.Join(dir, backupDir, "*.tmp"))
	for _, t := range tmp {
		errs = append(errs, os.Remove(t))
	}
	return errors.Join(errs...)
}

// obsolete picks the copies to delete: all are kept for 2 hours, then one per
// hour for a day, then one per day for a month. Copies made before a migration,
// an import or a deletion are kept, up to 5 of each kind. The two newest copies always stay.
func obsolete(list []backupFile, now time.Time) []backupFile {
	var out []backupFile
	slots := map[string]bool{}
	special := map[BackupKind]int{}
	var total int64
	for i, b := range list {
		keep := true
		age := now.Sub(b.at)
		switch {
		case b.kind != BackupAuto:
			special[b.kind]++
			keep = special[b.kind] <= 5
		case age <= 2*time.Hour:
		case age <= 24*time.Hour:
			slot := b.at.Format("2006010215")
			keep = !slots[slot]
			slots[slot] = true
		case age <= 30*24*time.Hour:
			slot := b.at.Format("20060102")
			keep = !slots[slot]
			slots[slot] = true
		default:
			keep = false
		}
		if i >= 2 && (!keep || total+b.size > maxBackupBytes) {
			out = append(out, b)
			continue
		}
		total += b.size
	}
	return out
}
