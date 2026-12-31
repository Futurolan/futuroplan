package store

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/Futurolan/futuroplan/migrations"
)

func open(t *testing.T, dir string) *Store {
	t.Helper()
	s, err := Open(context.Background(), dir, migrations.FS)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func put(t *testing.T, s *Store, name, value string) {
	t.Helper()
	err := s.tx(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec("INSERT INTO setting VALUES (?1, ?2) ON CONFLICT DO UPDATE SET value = ?2", name, value)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

func get(t *testing.T, s *Store, name string) string {
	t.Helper()
	var v string
	if err := s.read.QueryRow("SELECT value FROM setting WHERE name = ?", name).Scan(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

func backups(t *testing.T, dir string) []backupFile {
	t.Helper()
	l, err := listBackups(dir)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func TestDurabilitySettings(t *testing.T) {
	s := open(t, filepath.Join(t.TempDir(), "with space & é?"))
	for pragma, want := range map[string]string{"journal_mode": "wal", "synchronous": "2", "foreign_keys": "1", "busy_timeout": "5000"} {
		for name, db := range map[string]*sql.DB{"write": s.write, "read": s.read} {
			var got string
			if err := db.QueryRow("PRAGMA " + pragma).Scan(&got); err != nil || got != want {
				t.Errorf("%s %s = %q (%v), want %q", name, pragma, got, err, want)
			}
		}
	}
	if _, err := s.read.Exec("DELETE FROM setting"); err == nil {
		t.Error("the read pool accepts writes")
	}
}

func TestSecondInstanceIsRefused(t *testing.T) {
	dir := t.TempDir()
	open(t, dir)
	if _, err := Open(context.Background(), dir, migrations.FS); err == nil {
		t.Fatal("two instances share the same data")
	}
}

func TestBackupOnlyWhenChanged(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	ctx := context.Background()
	now := time.Now()
	put(t, s, "k", "1")
	for i := range 3 {
		if err := s.backupIfChanged(ctx, now.Add(time.Duration(i)*time.Second)); err != nil {
			t.Fatal(err)
		}
	}
	if n := len(backups(t, dir)); n != 1 {
		t.Fatalf("%d copies without change, want 1", n)
	}
	put(t, s, "k", "2")
	if err := s.backupIfChanged(ctx, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if n := len(backups(t, dir)); n != 2 {
		t.Fatalf("%d copies after a change, want 2", n)
	}
	files, _ := os.ReadDir(filepath.Join(dir, backupDir))
	if len(files) != 2 {
		t.Fatalf("unexpected files next to the copies: %v", files)
	}
}

func damage(t *testing.T, path string) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	// Everything after the header page.
	if _, err := f.WriteAt([]byte(strings.Repeat("\xff", int(info.Size())-4096)), 4096); err != nil {
		t.Fatal(err)
	}
}

func TestRecovery(t *testing.T) {
	ctx := context.Background()
	for name, breakIt := range map[string]func(t *testing.T, path string){
		"damaged pages": damage,
		"not a database": func(t *testing.T, path string) {
			if err := os.WriteFile(path, []byte(strings.Repeat("garbage ", 2000)), 0o600); err != nil {
				t.Fatal(err)
			}
		},
		"missing": func(t *testing.T, path string) {
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
		},
		"empty": func(t *testing.T, path string) {
			if err := os.Truncate(path, 0); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			s := open(t, dir)
			t0 := time.Now().Add(-time.Hour)
			for i, v := range []string{"old", "good", "bad copy"} {
				put(t, s, "k", v)
				if err := s.backupIfChanged(ctx, t0.Add(time.Duration(i)*time.Minute)); err != nil {
					t.Fatal(err)
				}
			}
			_ = s.Close()
			damage(t, backups(t, dir)[0].path)
			breakIt(t, filepath.Join(dir, dbName))

			s = open(t, dir)
			if v := get(t, s, "k"); v != "good" {
				t.Errorf("value %q, want the latest healthy copy", v)
			}
			r, err := s.LastRecovery()
			if err != nil || r == nil || r.BackupAt == nil {
				t.Fatalf("recovery not reported: %+v, %v", r, err)
			}
			if want := t0.Add(time.Minute).UTC().Truncate(time.Millisecond); !r.BackupAt.Equal(want) {
				t.Errorf("copy of %v, want %v", r.BackupAt, want)
			}
			if name != "missing" {
				if _, err := os.Stat(filepath.Join(dir, r.Damaged, dbName)); err != nil {
					t.Errorf("damaged file not kept: %v", err)
				}
			}
			if err := s.AcknowledgeRecovery(); err != nil {
				t.Fatal(err)
			}
			if r, _ := s.LastRecovery(); r != nil {
				t.Error("notice still there")
			}
		})
	}
}

func TestDamagedWithoutCopy(t *testing.T) {
	dir := t.TempDir()
	_ = open(t, dir).Close()
	damage(t, filepath.Join(dir, dbName))
	s := open(t, dir)
	if r, err := s.LastRecovery(); err != nil || r == nil || r.BackupAt != nil {
		t.Fatalf("got %+v, %v", r, err)
	}
}

// A process killed right after a commit must not lose it: the change is only
// in the WAL file at that point.
func TestCommittedDataSurvivesAKill(t *testing.T) {
	dir, after := t.TempDir(), t.TempDir()
	s := open(t, dir)
	put(t, s, "k", "v")
	for _, suffix := range []string{"", "-wal"} {
		if err := copyFileAtomic(filepath.Join(dir, dbName+suffix), filepath.Join(after, dbName+suffix)); err != nil {
			t.Fatal(err)
		}
	}
	if v := get(t, open(t, after), "k"); v != "v" {
		t.Fatalf("got %q", v)
	}
}

func TestMigrations(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	v1 := fstest.MapFS{"0001_a.sql": {Data: []byte("CREATE TABLE a (x INTEGER); INSERT INTO a VALUES (1);")}}
	s, err := Open(ctx, dir, v1)
	if err != nil {
		t.Fatal(err)
	}
	_ = s.Close()
	if n := len(backups(t, dir)); n != 0 {
		t.Fatalf("%d copies of a new database", n)
	}

	// A failing migration changes nothing, and a copy was made first.
	bad := fstest.MapFS{"0001_a.sql": v1["0001_a.sql"], "0002_b.sql": {Data: []byte("DELETE FROM a; CREATE TABLE a (y);")}}
	if _, err := Open(ctx, dir, bad); err == nil {
		t.Fatal("the failing migration was accepted")
	}
	l := backups(t, dir)
	if len(l) != 1 || l[0].kind != BackupMigration {
		t.Fatalf("copies: %+v", l)
	}

	good := fstest.MapFS{"0001_a.sql": v1["0001_a.sql"], "0002_b.sql": {Data: []byte("CREATE TABLE b (y INTEGER);")}}
	s, err = Open(ctx, dir, good)
	if err != nil {
		t.Fatal(err)
	}
	var n, version int
	if err := s.read.QueryRow("SELECT (SELECT count(*) FROM a), (SELECT user_version FROM pragma_user_version)").Scan(&n, &version); err != nil || n != 1 || version != 2 {
		t.Fatalf("rows %d, version %d, %v", n, version, err)
	}
	_ = s.Close()
	if _, err := Open(ctx, dir, v1); err == nil {
		t.Fatal("an older version opened a newer database")
	}
}

func TestObsoleteBackups(t *testing.T) {
	now := time.Date(2028, 3, 27, 12, 0, 0, 0, time.UTC)
	var list []backupFile
	for at := now; now.Sub(at) < 40*24*time.Hour; at = at.Add(-backupInterval) {
		list = append(list, backupFile{path: fmt.Sprint(at), kind: BackupAuto, at: at, size: 1 << 20})
	}
	kept := len(list) - len(obsolete(list, now))
	if kept < 9+22+29 || kept > 9+23+31 {
		t.Errorf("%d copies kept", kept)
	}
	for i := range list {
		list[i].size = maxBackupBytes
	}
	if kept := len(list) - len(obsolete(list, now)); kept != 2 {
		t.Errorf("%d huge copies kept, want 2", kept)
	}
}
