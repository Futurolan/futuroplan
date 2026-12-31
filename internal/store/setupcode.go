package store

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// The setup code is a file next to the database: the installation script and
// the command line read it without going through the running server.
const setupCodeFile = "setup-code"

// No character that can be mistaken for another one (0/O, 1/I/L, U/V).
const setupAlphabet = "23456789ABCDEFGHJKMNPQRSTVWXYZ"

// SetupCode returns the code needed to create the first administrator. It is
// created if missing, and replaced if renew is set. The result is
// ErrAdminExists once there is an administrator.
func (s *Store) SetupCode(ctx context.Context, renew bool) (string, error) {
	exists, err := s.AdminExists(ctx)
	if err != nil {
		return "", err
	}
	if exists {
		return "", ErrAdminExists
	}
	path := filepath.Join(s.dir, setupCodeFile)
	if !renew {
		data, err := os.ReadFile(path) // #nosec G304 -- internal path
		if err == nil && len(data) > 0 {
			return strings.TrimSpace(string(data)), nil
		}
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
	}
	code := RandomCode(4) + "-" + RandomCode(4)
	return code, WriteFileAtomic(path, []byte(code+"\n"))
}

// CheckSetupCode compares a typed code, whatever its case and separators.
func (s *Store) CheckSetupCode(ctx context.Context, typed string) (bool, error) {
	code, err := s.SetupCode(ctx, false)
	if err != nil {
		return false, err
	}
	clean := func(v string) []byte {
		return []byte(strings.NewReplacer("-", "", " ", "").Replace(strings.ToUpper(v)))
	}
	return subtle.ConstantTimeCompare(clean(typed), clean(code)) == 1, nil
}

// RemoveSetupCode deletes the used code.
func (s *Store) RemoveSetupCode() error {
	err := os.Remove(filepath.Join(s.dir, setupCodeFile))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// RandomCode returns n random characters that are easy to read aloud.
func RandomCode(n int) string {
	out := make([]byte, 0, n)
	buf := make([]byte, 1)
	for len(out) < n {
		_, _ = rand.Read(buf) // never fails
		// Reject the tail, which would favour some characters.
		if limit := 256 - 256%len(setupAlphabet); int(buf[0]) < limit {
			out = append(out, setupAlphabet[int(buf[0])%len(setupAlphabet)])
		}
	}
	return string(out)
}

// linkKeyFile is beside the database, like the setup code.
const linkKeyFile = "link-key"

// LinkKey returns the key that the local instance needs to write to this
// online one. It is created if missing, and replaced if renew is set.
func (s *Store) LinkKey(renew bool) (string, error) {
	path := filepath.Join(s.dir, linkKeyFile)
	if !renew {
		data, err := os.ReadFile(path) // #nosec G304 -- internal path
		if err == nil && len(strings.TrimSpace(string(data))) > 0 {
			return strings.TrimSpace(string(data)), nil
		}
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
	}
	// Copied and pasted: easy to select, not to read aloud. About 155 bits.
	key := RandomCode(32)
	return key, WriteFileAtomic(path, []byte(key+"\n"))
}

// OpenBeside opens the database of an instance that may be running, for the
// command line. It neither creates, checks nor migrates it.
func OpenBeside(ctx context.Context, dir string) (*Store, error) {
	path := filepath.Join(dir, dbName)
	if _, err := os.Stat(path); err != nil {
		return nil, err
	}
	s := &Store{dir: dir, savedAt: -1}
	var err error
	if s.write, err = sql.Open("sqlite", dsn(path, "rw")+"&_txlock=immediate"); err != nil {
		return nil, err
	}
	s.write.SetMaxOpenConns(1)
	if s.read, err = sql.Open("sqlite", dsn(path, "rw")+"&_pragma=query_only(1)"); err == nil {
		err = s.read.PingContext(ctx)
	}
	if err != nil {
		_ = s.Close()
		return nil, err
	}
	return s, nil
}
