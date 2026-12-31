package store

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"time"
)

// The traffic has its own file: it is large, it changes all the time, and
// losing it does not matter. The internal copies do not hold it.
const (
	trafficName = "traffic.db"
	// trafficKept is how long the history of the traffic is kept, and
	// trafficTight how long when the disk is nearly full.
	trafficKept  = 7 * 24 * time.Hour
	trafficTight = 12 * time.Hour
	lowDisk      = 0.1
)

const trafficSchema = `CREATE TABLE IF NOT EXISTS traffic_sample (
	link_id INTEGER NOT NULL,
	at      INTEGER NOT NULL,
	ab      INTEGER NOT NULL,
	ba      INTEGER NOT NULL,
	peak_ab INTEGER NOT NULL,
	peak_ba INTEGER NOT NULL,
	PRIMARY KEY (link_id, at)
) STRICT, WITHOUT ROWID;
CREATE INDEX IF NOT EXISTS traffic_sample_at ON traffic_sample (at);`

// openTraffic never prevents the application from starting.
func (s *Store) openTraffic(ctx context.Context) {
	path := filepath.Join(s.dir, trafficName)
	open := func() (*sql.DB, error) {
		db, err := sql.Open("sqlite", dsn(path, "rwc")+"&_pragma=auto_vacuum(FULL)&_pragma=synchronous(NORMAL)")
		if err != nil {
			return nil, err
		}
		db.SetMaxOpenConns(1)
		var result string
		if err = db.QueryRowContext(ctx, "PRAGMA quick_check(1)").Scan(&result); err == nil && result != "ok" {
			err = errDamaged
		}
		if err == nil {
			_, err = db.ExecContext(ctx, trafficSchema)
		}
		if err != nil {
			return nil, errors.Join(err, db.Close())
		}
		return db, nil
	}
	db, err := open()
	if err != nil && (errors.Is(err, errDamaged) || isCorrupt(err)) {
		slog.Warn("the history of the traffic is damaged: starting again without it", "error", err)
		for _, suffix := range []string{"", "-wal", "-shm"} {
			_ = os.Remove(path + suffix)
		}
		db, err = open()
	}
	if err != nil {
		slog.Error("no history of the traffic", "error", err)
		return
	}
	s.traffic = db
}

// TrafficSample is the traffic of a link over a few minutes, in bits per
// second: the average and the highest value of each direction.
type TrafficSample struct {
	LinkID int64     `json:"-"`
	At     time.Time `json:"at"`
	AB     int64     `json:"ab"`
	BA     int64     `json:"ba"`
	PeakAB int64     `json:"peakAB"`
	PeakBA int64     `json:"peakBA"`
}

// RecordTraffic completes the history of the traffic, and forgets the oldest.
func (s *Store) RecordTraffic(ctx context.Context, list []TrafficSample) error {
	if s.traffic == nil {
		return nil
	}
	kept := trafficKept
	if h, err := s.Health(); err == nil && h.DiskFree < lowDisk {
		kept = trafficTight
	}
	tx, err := s.traffic.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, "DELETE FROM traffic_sample WHERE at < ?", time.Now().Add(-kept).Unix()); err != nil {
		return err
	}
	for _, v := range list {
		if _, err := tx.ExecContext(ctx, "INSERT OR REPLACE INTO traffic_sample VALUES (?, ?, ?, ?, ?, ?)",
			v.LinkID, v.At.Unix(), v.AB, v.BA, v.PeakAB, v.PeakBA); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Traffic returns the history of a link, grouped by step.
func (s *Store) Traffic(ctx context.Context, link int64, from time.Time, step time.Duration) ([]TrafficSample, error) {
	out := []TrafficSample{}
	if s.traffic == nil {
		return out, nil
	}
	seconds := int64(step.Seconds())
	err := each(ctx, s.traffic, `SELECT at / ?3 * ?3, CAST(AVG(ab) AS INTEGER), CAST(AVG(ba) AS INTEGER), MAX(peak_ab), MAX(peak_ba)
		FROM traffic_sample WHERE link_id = ?1 AND at >= ?2 GROUP BY 1 ORDER BY 1`, func(scan func(...any) error) error {
		v := TrafficSample{LinkID: link}
		var at int64
		err := scan(&at, &v.AB, &v.BA, &v.PeakAB, &v.PeakBA)
		v.At = time.Unix(at, 0).UTC()
		out = append(out, v)
		return err
	}, link, from.Unix(), seconds)
	return out, err
}
