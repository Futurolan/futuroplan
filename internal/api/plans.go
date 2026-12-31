package api

import (
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Futurolan/futuroplan/internal/plans"
	"github.com/Futurolan/futuroplan/internal/store"
)

func cleanName(name string) (string, error) {
	name = strings.Join(strings.Fields(name), " ")
	if n := utf8.RuneCountInString(name); n < 1 || n > 60 {
		return "", badRequest("Le nom doit contenir 1 à 60 caractères.")
	}
	return name, nil
}

func (s *server) createEvent(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		store.NewEvent
		period
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	var err error
	if in.Name, err = cleanName(in.Name); err != nil {
		return err
	}
	if in.Period, err = s.readPeriod(r, in.period); err != nil {
		return err
	}
	in.Blank, in.By = plans.Blank(), actor(r)
	if err := s.Store.CreateEvent(r.Context(), in.NewEvent); err != nil {
		return err
	}
	s.Plans.Wake()
	return s.changed(w, 0, nil)
}

// period holds local dates, as typed (2028-03-25T10:00), empty for none.
type period struct {
	Start string `json:"productionStart"`
	End   string `json:"productionEnd"`
}

const localTime = "2006-01-02T15:04"

// readPeriod reads the dates in the time zone of the application, never in the
// one of the browser.
func (s *server) readPeriod(r *http.Request, in period) (p store.Period, err error) {
	if in.Start == "" && in.End == "" {
		return p, nil
	}
	if in.Start == "" || in.End == "" {
		return p, badRequest("Indique le début et la fin de la production, ou aucun des deux.")
	}
	name, err := s.Store.Timezone(r.Context())
	if err != nil {
		return p, err
	}
	zone, err := time.LoadLocation(name)
	if err != nil {
		return p, err
	}
	var at [2]time.Time
	for i, text := range []string{in.Start, in.End} {
		if at[i], err = time.ParseInLocation(localTime, text, zone); err != nil {
			return p, badRequest("Date invalide.")
		}
		if at[i].Format(localTime) != text {
			return p, badRequest("Cette heure n'existe pas : l'heure change cette nuit-là.")
		}
	}
	if !at[1].After(at[0]) {
		return p, badRequest("La fin de la production doit être après son début.")
	}
	return store.Period{Start: &at[0], End: &at[1]}, nil
}

func (s *server) updateEvent(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	var in struct {
		Name string
		period
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	name, err := cleanName(in.Name)
	if err != nil {
		return err
	}
	p, err := s.readPeriod(r, in.period)
	if err != nil {
		return err
	}
	return s.changed(w, 0, s.Store.UpdateEvent(r.Context(), id, name, p))
}

func (s *server) activateEvent(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	return s.changed(w, 0, s.Store.ActivateEvent(r.Context(), id))
}

func (s *server) deleteEvent(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	op, err := s.Store.DeleteEvent(r.Context(), actor(r), id)
	return s.changed(w, op, err)
}

const maxPlanFile = 100 << 20

// upload receives the file of a plan, as the body of the request.
func (s *server) upload(w http.ResponseWriter, r *http.Request) error {
	if r.ContentLength > maxPlanFile {
		return &apiError{http.StatusRequestEntityTooLarge, "Fichier trop gros : 100 Mo au plus."}
	}
	// The usual limit is too short for a large file on a slow wifi.
	if err := http.NewResponseController(w).SetReadDeadline(time.Now().Add(10 * time.Minute)); err != nil && !errors.Is(err, http.ErrNotSupported) {
		return err
	}
	u, err := s.Plans.Receive(r.Context(), http.MaxBytesReader(w, r.Body, maxPlanFile))
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		return &apiError{http.StatusRequestEntityTooLarge, "Fichier trop gros : 100 Mo au plus."}
	}
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, u)
	return nil
}

func (s *server) thumbnail(w http.ResponseWriter, r *http.Request) error {
	page, err := pathID(r)
	if err != nil {
		return err
	}
	name, err := s.Plans.Thumbnail(r.Context(), r.PathValue("token"), int(page))
	if err != nil {
		return err
	}
	return serveFile(w, r, name, "image/png")
}

func (s *server) tile(w http.ResponseWriter, r *http.Request) error {
	name := s.Plans.Tile(r.PathValue("files"), r.PathValue("render"), r.PathValue("z"), r.PathValue("y"), r.PathValue("x"))
	return serveFile(w, r, name, "image/webp")
}

// serveFile sends a file that never changes under the same address.
func serveFile(w http.ResponseWriter, r *http.Request, name, contentType string) error {
	f, err := os.Open(name) // #nosec G304 G703 -- built by the plan library from checked parts
	if errors.Is(err, fs.ErrNotExist) {
		return &apiError{http.StatusNotFound, "Image absente."}
	}
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
	http.ServeContent(w, r, "", time.Time{}, f)
	return nil
}

type planFile struct {
	Upload   string `json:"upload"`
	FileName string `json:"fileName"`
	Page     int    `json:"page"`
}

func (s *server) take(r *http.Request, f planFile) (store.PlanSource, error) {
	src, err := s.Plans.Take(r.Context(), f.Upload, f.Page)
	name := path.Base(strings.ReplaceAll(strings.ToValidUTF8(f.FileName, ""), "\\", "/"))
	if rs := []rune(name); len(rs) > 100 {
		name = string(rs[:100])
	}
	src.FileName = name
	return src, err
}

func (s *server) createPlan(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		planFile
		Name string `json:"name"`
		// Blank asks for an empty plan instead of a page of a file.
		Blank bool `json:"blank"`
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	name, err := cleanName(in.Name)
	if err != nil {
		return err
	}
	src := plans.Blank()
	if !in.Blank {
		if src, err = s.take(r, in.planFile); err != nil {
			return err
		}
	}
	if err := s.Store.AddPlan(r.Context(), actor(r), name, src); err != nil {
		s.Plans.Remove(src.Files)
		return err
	}
	s.Plans.Wake()
	return s.changed(w, 0, nil)
}

func (s *server) addVersion(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	var in planFile
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	src, err := s.take(r, in)
	if err != nil {
		return err
	}
	if err := s.Store.AddVersion(r.Context(), actor(r), id, src); err != nil {
		s.Plans.Remove(src.Files)
		return err
	}
	s.Plans.Wake()
	return s.changed(w, 0, nil)
}

func versionIDs(r *http.Request) (plan, version int64, err error) {
	if plan, err = pathID(r); err != nil {
		return 0, 0, err
	}
	version, err = pathNumber(r, "version")
	return plan, version, err
}

func (s *server) publishVersion(w http.ResponseWriter, r *http.Request) error {
	plan, version, err := versionIDs(r)
	if err != nil {
		return err
	}
	op, err := s.Store.PublishVersion(r.Context(), actor(r), plan, version)
	return s.changed(w, op, err)
}

func (s *server) discardVersion(w http.ResponseWriter, r *http.Request) error {
	plan, version, err := versionIDs(r)
	if err != nil {
		return err
	}
	files, err := s.Store.DiscardVersion(r.Context(), plan, version)
	if err == nil {
		s.Plans.Remove(files)
	}
	return s.changed(w, 0, err)
}

func (s *server) updatePlan(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	var in struct {
		Name string
		Crop *store.Crop
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	name, err := cleanName(in.Name)
	if err != nil {
		return err
	}
	if c := in.Crop; c != nil && (c.X1-c.X0 < 10 || c.Y1-c.Y0 < 10) {
		return badRequest("Le cadre est trop petit.")
	}
	op, err := s.Store.UpdatePlan(r.Context(), actor(r), id, name, in.Crop)
	return s.changed(w, op, err)
}

func (s *server) orderPlans(w http.ResponseWriter, r *http.Request) error {
	var in struct{ IDs []int64 }
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	return s.changed(w, 0, s.Store.OrderPlans(r.Context(), in.IDs))
}

func (s *server) deletePlan(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	op, err := s.Store.DeletePlan(r.Context(), actor(r), id)
	return s.changed(w, op, err)
}

// icons is the library embedded in the interface (web/src/icons.ts).
var icons = []string{"core", "distribution", "access", "access-poe", "servers", "ap", "controller", "firewall", "tv", "camera", "generic"}

func checkIcon(icon string) error {
	if !slices.Contains(icons, icon) {
		return badRequest("Icône inconnue.")
	}
	return nil
}

func (s *server) setTypeIcon(w http.ResponseWriter, r *http.Request) error {
	var in struct{ Icon string }
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	if err := checkIcon(in.Icon); err != nil {
		return err
	}
	return s.changed(w, 0, s.Store.SetTypeIcon(r.Context(), r.PathValue("key"), in.Icon))
}

func (s *server) createRole(w http.ResponseWriter, r *http.Request) error { return s.saveRole(w, r, 0) }

func (s *server) updateRole(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	return s.saveRole(w, r, id)
}

func (s *server) saveRole(w http.ResponseWriter, r *http.Request, id int64) error {
	var in struct{ Name, Icon string }
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	name, err := cleanName(in.Name)
	if err != nil {
		return err
	}
	if err := checkIcon(in.Icon); err != nil {
		return err
	}
	return s.changed(w, 0, s.Store.SaveRole(r.Context(), store.DeviceRole{ID: id, Name: name, Icon: in.Icon}))
}

func (s *server) deleteRole(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	return s.changed(w, 0, s.Store.DeleteRole(r.Context(), id))
}
