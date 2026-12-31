package store

import (
	"context"
	"database/sql"
	"fmt"
	"io/fs"
	"log/slog"
	"strconv"
	"strings"
)

// migrate applies the missing migrations. The schema version is kept in the
// database header (user_version), changed in the same transaction as the schema.
func (s *Store) migrate(ctx context.Context, files fs.FS) error {
	names, err := fs.Glob(files, "*.sql") // sorted
	if err != nil {
		return err
	}
	for i, name := range names {
		if n, err := strconv.Atoi(strings.SplitN(name, "_", 2)[0]); err != nil || n != i+1 {
			return fmt.Errorf("unexpected migration file %q at position %d", name, i+1)
		}
	}
	var version int
	if err := s.write.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	if version > len(names) {
		return fmt.Errorf("the database (schema %d) was written by a newer FuturoPLAN (this one knows %d): install the newer version", version, len(names))
	}
	if version == len(names) {
		return nil
	}
	if version > 0 {
		if err := s.Backup(ctx, BackupMigration); err != nil {
			return fmt.Errorf("copy before migration: %w", err)
		}
	}
	for i := version; i < len(names); i++ {
		script, err := fs.ReadFile(files, names[i])
		if err != nil {
			return err
		}
		err = s.tx(ctx, func(tx *sql.Tx) error {
			if _, err := tx.ExecContext(ctx, string(script)); err != nil {
				return err
			}
			_, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", i+1))
			return err
		})
		if err != nil {
			return fmt.Errorf("%s: %w", names[i], err)
		}
		slog.Info("migration applied", "name", names[i])
	}
	return nil
}
