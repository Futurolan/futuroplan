package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/Futurolan/futuroplan/internal/inventory"
)

// Plan is one or several halls of an event.
type Plan struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	// VersionID is the version shown to everyone, 0 until the first is ready.
	VersionID int64         `json:"versionId"`
	Crop      *Crop         `json:"crop"`
	Versions  []PlanVersion `json:"versions"` // newest first
}

// Crop is the useful area of a plan, in units.
type Crop struct {
	X0 float64 `json:"x0"`
	Y0 float64 `json:"y0"`
	X1 float64 `json:"x1"`
	Y1 float64 `json:"y1"`
}

// PlanSource is an imported page.
type PlanSource struct {
	Files    string `json:"files"`
	FileName string `json:"fileName"`
	Kind     string `json:"kind"`
	Page     int    `json:"page"`
}

// A blank plan has no file: BlankPage is the page of its version, that no import
// can have. BlankName is its first name.
const (
	BlankPage = 0
	BlankName = "Plan vide"
)

// PlanImage describes the result of a conversion.
type PlanImage struct {
	Width   float64 `json:"width"`
	Height  float64 `json:"height"`
	Scale   float64 `json:"scale"`
	MaxZoom int     `json:"maxZoom"`
}

// PlanVersion is one imported file of a plan.
type PlanVersion struct {
	ID     int64 `json:"id"`
	PlanID int64 `json:"-"`
	PlanSource
	Status string `json:"status"`
	PlanImage
	Published bool      `json:"published"`
	CreatedAt time.Time `json:"createdAt"`
	CreatedBy string    `json:"createdBy"`
}

func queryPlans(ctx context.Context, q rowsQueryer, eventID int64) ([]Plan, error) {
	rows, err := q.QueryContext(ctx, `SELECT id, name, COALESCE(version_id, 0), crop_x0, crop_y0, crop_x1, crop_y1
		FROM plan WHERE event_id = ? ORDER BY position, id`, eventID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	plans := []Plan{}
	index := map[int64]int{}
	for rows.Next() {
		p := Plan{Versions: []PlanVersion{}}
		var c [4]sql.NullFloat64
		if err := rows.Scan(&p.ID, &p.Name, &p.VersionID, &c[0], &c[1], &c[2], &c[3]); err != nil {
			return nil, err
		}
		if c[0].Valid {
			p.Crop = &Crop{c[0].Float64, c[1].Float64, c[2].Float64, c[3].Float64}
		}
		index[p.ID] = len(plans)
		plans = append(plans, p)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	versions, err := queryVersions(ctx, q, "plan_id IN (SELECT id FROM plan WHERE event_id = ?)", eventID)
	if err != nil {
		return nil, err
	}
	for _, v := range versions {
		if i, ok := index[v.PlanID]; ok {
			plans[i].Versions = append(plans[i].Versions, v)
		}
	}
	return plans, nil
}

func queryVersions(ctx context.Context, q rowsQueryer, where string, args ...any) ([]PlanVersion, error) {
	rows, err := q.QueryContext(ctx, `SELECT id, plan_id, files, file_name, kind, page, status, width, height, scale, max_zoom, published, created_at, created_by
		FROM plan_version WHERE `+where+" ORDER BY id DESC", args...) // #nosec G202 -- constant conditions
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []PlanVersion
	for rows.Next() {
		var v PlanVersion
		var created int64
		if err := rows.Scan(&v.ID, &v.PlanID, &v.Files, &v.FileName, &v.Kind, &v.Page, &v.Status,
			&v.Width, &v.Height, &v.Scale, &v.MaxZoom, &v.Published, &created, &v.CreatedBy); err != nil {
			return nil, err
		}
		v.CreatedAt = time.Unix(created, 0).UTC()
		out = append(out, v)
	}
	return out, rows.Err()
}

func insertVersion(ctx context.Context, tx *sql.Tx, by Actor, planID int64, src PlanSource) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO plan_version (plan_id, files, file_name, kind, page, status, created_at, created_by)
		VALUES (?, ?, ?, ?, ?, 'converting', ?, ?)`, planID, src.Files, src.FileName, src.Kind, src.Page, time.Now().Unix(), by.Name)
	return err
}

// AddPlan adds a plan to the event of the actor. It appears once converted.
func (s *Store) AddPlan(ctx context.Context, by Actor, name string, src PlanSource) error {
	eventID, err := eventOf(ctx, s.read, by)
	if err != nil {
		return err
	}
	_, err = s.record(ctx, by, eventID, "", func(tx *sql.Tx) (string, error) {
		if src.Page != BlankPage {
			if err := dropUnusedBlank(ctx, tx, eventID); err != nil {
				return "", err
			}
		}
		id, err := insertPlan(ctx, tx, eventID, name)
		if err != nil {
			return "", err
		}
		return "Ajout du plan " + name, insertVersion(ctx, tx, by, id, src)
	})
	return err
}

func insertPlan(ctx context.Context, tx *sql.Tx, eventID int64, name string) (id int64, err error) {
	err = tx.QueryRowContext(ctx, `INSERT INTO plan (event_id, name, position)
			SELECT ?1, ?2, 1 + COALESCE(MAX(position), 0) FROM plan WHERE event_id = ?1 RETURNING id`, eventID, name).Scan(&id)
	return id, err
}

// dropUnusedBlank removes the blank plan that an event starts with, when the
// first real one arrives. It stays as soon as someone used it: a device on it,
// another name, another plan beside it.
func dropUnusedBlank(ctx context.Context, tx *sql.Tx, eventID int64) error {
	var id int64
	err := tx.QueryRowContext(ctx, `SELECT id FROM plan WHERE event_id = ?1 AND name = ?2 AND crop_x0 IS NULL
		AND NOT EXISTS (SELECT 1 FROM plan AS other WHERE other.event_id = ?1 AND other.id <> plan.id)
		AND NOT EXISTS (SELECT 1 FROM plan_version WHERE plan_id = plan.id AND page <> ?3)
		AND NOT EXISTS (SELECT 1 FROM deployment WHERE plan_id = plan.id)`, eventID, BlankName, BlankPage).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM plan_version WHERE plan_id = ?", id); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "DELETE FROM plan WHERE id = ?", id)
	return err
}

func planInfo(ctx context.Context, q queryer, id int64) (eventID int64, name string, versionID int64, err error) {
	err = q.QueryRowContext(ctx, "SELECT event_id, name, COALESCE(version_id, 0) FROM plan WHERE id = ?", id).Scan(&eventID, &name, &versionID)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return eventID, name, versionID, err
}

// AddVersion imports a new file for a plan. The current version stays shown
// until PublishVersion.
func (s *Store) AddVersion(ctx context.Context, by Actor, planID int64, src PlanSource) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if _, _, _, err := planInfo(ctx, tx, planID); err != nil {
			return err
		}
		// Points and pixels are different units: positions would be wrong. On a
		// blank plan they have no scale: any file can follow it.
		var other bool
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM plan_version WHERE plan_id = ? AND published = 1 AND kind <> ? AND page <> ?)",
			planID, src.Kind, BlankPage).Scan(&other); err != nil {
			return err
		}
		if other && src.Kind == "image" {
			return inventory.Refuse("Ce plan vient d'un PDF : il ne peut être remplacé que par un PDF, sinon les équipements seraient décalés.")
		}
		if other {
			return inventory.Refuse("Ce plan vient d'une image : il ne peut être remplacé que par une image de même échelle, sinon les équipements seraient décalés.")
		}
		return insertVersion(ctx, tx, by, planID, src)
	})
}

// VersionsToConvert returns the versions whose conversion is not finished.
func (s *Store) VersionsToConvert(ctx context.Context) ([]PlanVersion, error) {
	return queryVersions(ctx, s.read, "status = 'converting'")
}

// FinishVersion stores the result of a conversion, nil when it failed. The
// first version of a plan is shown at once.
func (s *Store) FinishVersion(ctx context.Context, id int64, image *PlanImage) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if image == nil {
			return execOne(ctx, tx, "UPDATE plan_version SET status = 'failed' WHERE id = ?", id)
		}
		if err := execOne(ctx, tx, "UPDATE plan_version SET status = 'ready', width = ?, height = ?, scale = ?, max_zoom = ? WHERE id = ?",
			image.Width, image.Height, image.Scale, image.MaxZoom, id); err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, "UPDATE plan SET version_id = ?1 WHERE version_id IS NULL AND id = (SELECT plan_id FROM plan_version WHERE id = ?1)", id)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n == 0 {
			return err
		}
		_, err = tx.ExecContext(ctx, "UPDATE plan_version SET published = 1 WHERE id = ?", id)
		return err
	})
}

// PublishVersion shows a version to everyone: a new one, or a previous one.
// Positions are never touched.
func (s *Store) PublishVersion(ctx context.Context, by Actor, planID, versionID int64) (int64, error) {
	eventID, name, _, err := planInfo(ctx, s.read, planID)
	if err != nil {
		return 0, err
	}
	return s.record(ctx, by, eventID, Editor, func(tx *sql.Tx) (string, error) {
		var file, status string
		var published bool
		err := tx.QueryRowContext(ctx, "SELECT file_name, status, published FROM plan_version WHERE id = ? AND plan_id = ?", versionID, planID).
			Scan(&file, &status, &published)
		if errors.Is(err, sql.ErrNoRows) {
			return "", ErrNotFound
		}
		if err != nil {
			return "", err
		}
		if status != "ready" {
			return "", inventory.Refuse("Cette version du plan n'est pas prête.")
		}
		if _, err := tx.ExecContext(ctx, "UPDATE plan_version SET published = 1 WHERE id = ?", versionID); err != nil {
			return "", err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE plan SET version_id = ? WHERE id = ?", versionID, planID); err != nil {
			return "", err
		}
		if published {
			return "Plan " + name + " : retour à " + file, nil
		}
		return "Plan " + name + " remplacé par " + file, nil
	})
}

// DiscardVersion removes a version never shown, and the plan itself when it
// has nothing else. The result is the directory to delete.
func (s *Store) DiscardVersion(ctx context.Context, planID, versionID int64) (files string, err error) {
	err = s.tx(ctx, func(tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx, "DELETE FROM plan_version WHERE id = ? AND plan_id = ? AND published = 0 RETURNING files", versionID, planID).Scan(&files)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "DELETE FROM plan WHERE id = ?1 AND version_id IS NULL AND NOT EXISTS (SELECT 1 FROM plan_version WHERE plan_id = ?1)", planID)
		return err
	})
	return files, err
}

// UpdatePlan changes the name and the useful area of a plan.
func (s *Store) UpdatePlan(ctx context.Context, by Actor, planID int64, name string, crop *Crop) (int64, error) {
	eventID, _, _, err := planInfo(ctx, s.read, planID)
	if err != nil {
		return 0, err
	}
	var c [4]any
	if crop != nil {
		c = [4]any{crop.X0, crop.Y0, crop.X1, crop.Y1}
	}
	return s.record(ctx, by, eventID, Editor, func(tx *sql.Tx) (string, error) {
		return "Modification du plan " + name, execOne(ctx, tx,
			"UPDATE plan SET name = ?, crop_x0 = ?, crop_y0 = ?, crop_x1 = ?, crop_y1 = ? WHERE id = ?", name, c[0], c[1], c[2], c[3], planID)
	})
}

// OrderPlans changes the order of the tabs.
func (s *Store) OrderPlans(ctx context.Context, ids []int64) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		for i, id := range ids {
			if err := execOne(ctx, tx, "UPDATE plan SET position = ? WHERE id = ?", i+1, id); err != nil {
				return err
			}
		}
		return nil
	})
}

// DeletePlan removes a plan. Its devices are spares again.
func (s *Store) DeletePlan(ctx context.Context, by Actor, planID int64) (int64, error) {
	eventID, name, _, err := planInfo(ctx, s.read, planID)
	if err != nil {
		return 0, err
	}
	if err := s.Backup(ctx, BackupDelete); err != nil {
		return 0, err
	}
	return s.record(ctx, by, eventID, Administrator, func(tx *sql.Tx) (string, error) {
		if err := unplace(ctx, tx, "plan_id = ?", planID); err != nil {
			return "", err
		}
		for _, q := range []string{
			"DELETE FROM plan_version WHERE plan_id = ?",
			"DELETE FROM plan WHERE id = ?",
		} {
			if _, err := tx.ExecContext(ctx, q, planID); err != nil {
				return "", err
			}
		}
		return "Suppression du plan " + name, nil
	})
}

// PlanFilesInUse returns the directories needed by a plan, or by a deletion
// that can still be undone.
func (s *Store) PlanFilesInUse(ctx context.Context) (map[string]bool, error) {
	rows, err := s.read.QueryContext(ctx, `SELECT files FROM plan_version
		UNION SELECT json_extract(before, '$.files') FROM operation_change JOIN operation ON operation.id = operation_id
		WHERE table_name = 'plan_version' AND before IS NOT NULL AND at > ?`, time.Now().Add(-undoPeriod).Unix())
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := map[string]bool{}
	for rows.Next() {
		var f string
		if err := rows.Scan(&f); err != nil {
			return nil, err
		}
		out[f] = true
	}
	return out, rows.Err()
}
