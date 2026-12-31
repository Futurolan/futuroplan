package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"
)

const recoveryFile = "recovery.json"

// Recovery describes an automatic return to an internal copy.
type Recovery struct {
	// At is when the damage was found.
	At time.Time `json:"at"`
	// BackupAt is the time of the copy now in use, nil when there was none and
	// the application started again from an empty database.
	BackupAt *time.Time `json:"backupAt"`
	// Damaged is where the damaged files were kept, relative to the data directory.
	Damaged string `json:"damaged"`
}

// recoverIfDamaged checks the database and replaces a damaged one with the
// latest healthy copy. It can be interrupted at any point and run again.
func recoverIfDamaged(ctx context.Context, dir string, now time.Time) error {
	path := filepath.Join(dir, dbName)
	backups, err := listBackups(dir)
	if err != nil {
		return err
	}
	info, err := os.Stat(path)
	switch {
	case errors.Is(err, os.ErrNotExist) || (err == nil && info.Size() == 0):
		if len(backups) == 0 {
			return nil // first start
		}
		slog.Error("the database is missing but copies exist")
	case err != nil:
		return err
	default:
		err := integrity(ctx, dsn(path, "rw"))
		if err == nil {
			return nil
		}
		if !errors.Is(err, errDamaged) && !isCorrupt(err) {
			// Permissions, disk error...: not a reason to discard the file.
			return err
		}
		slog.Error("the database is damaged", "error", err)
	}

	rec := Recovery{At: now.UTC(), Damaged: filepath.Join("damaged", now.UTC().Format(backupLayout))}
	var source string
	for _, b := range backups {
		if err := checkCopy(ctx, b.path); err != nil {
			slog.Error("unusable copy", "path", b.path, "error", err)
			continue
		}
		source, rec.BackupAt = b.path, &b.at
		break
	}
	// Written first, so that a recovery is reported even if interrupted.
	data, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	if err := WriteFileAtomic(filepath.Join(dir, recoveryFile), data); err != nil {
		return err
	}
	kept := filepath.Join(dir, rec.Damaged)
	if err := os.MkdirAll(kept, 0o700); err != nil {
		return err
	}
	for _, suffix := range []string{"", "-wal", "-shm"} {
		err := os.Rename(path+suffix, filepath.Join(kept, dbName+suffix))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	if err := errors.Join(syncDir(kept), syncDir(dir)); err != nil {
		return err
	}
	if source == "" {
		slog.Error("no healthy copy: starting from an empty database", "damaged", kept)
		return nil
	}
	if err := copyFileAtomic(source, path); err != nil {
		return fmt.Errorf("restore copy: %w", err)
	}
	slog.Warn("database restored from a copy", "copy", source, "damaged", kept)
	return nil
}

// LastRecovery returns the last automatic recovery not yet acknowledged, or nil.
func (s *Store) LastRecovery() (*Recovery, error) {
	data, err := os.ReadFile(filepath.Join(s.dir, recoveryFile))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var r Recovery
	if err := json.Unmarshal(data, &r); err != nil {
		return nil, err
	}
	return &r, nil
}

// AcknowledgeRecovery removes the notice. The damaged files are kept.
func (s *Store) AcknowledgeRecovery() error {
	err := os.Remove(filepath.Join(s.dir, recoveryFile))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return errors.Join(err, syncDir(s.dir))
}
