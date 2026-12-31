package store

import (
	"syscall"
	"time"
)

// Health tells whether data can be stored safely.
type Health struct {
	LastBackup   *time.Time
	BackupFailed bool
	// DiskFree is the part of the disk still available, from 0 to 1.
	DiskFree float64
}

// Health returns the state of the storage, without touching the database.
func (s *Store) Health() (Health, error) {
	s.mu.Lock()
	h := Health{BackupFailed: s.backupErr != nil}
	if !s.lastBackup.IsZero() {
		at := s.lastBackup
		h.LastBackup = &at
	}
	s.mu.Unlock()
	var fs syscall.Statfs_t
	if err := syscall.Statfs(s.dir, &fs); err != nil {
		return h, err
	}
	if fs.Blocks > 0 {
		h.DiskFree = float64(fs.Bavail) / float64(fs.Blocks)
	}
	return h, nil
}
