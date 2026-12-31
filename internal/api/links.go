package api

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"slices"

	"github.com/Futurolan/futuroplan/internal/inventory"
	"github.com/Futurolan/futuroplan/internal/store"
)

func (s *server) addLinks(w http.ResponseWriter, r *http.Request) error {
	var in struct{ Links []inventory.Cable }
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	op, err := s.Store.AddLinks(r.Context(), actor(r), in.Links)
	return s.changed(w, op, err)
}

func (s *server) setLinkPorts(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	var in inventory.Cable
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	op, err := s.Store.SetLinkPorts(r.Context(), actor(r), id, in)
	return s.changed(w, op, err)
}

func (s *server) deleteLink(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	k, err := s.Store.DiscoveryKnowledge(r.Context())
	if err != nil && !errors.Is(err, store.ErrNoEvent) {
		return err
	}
	gone := slices.ContainsFunc(s.Surveyor.Discover(k).Lost, func(l inventory.LostLink) bool { return l.LinkID == id && l.Moved })
	op, err := s.Store.DeleteLink(r.Context(), actor(r), id, gone)
	return s.changed(w, op, err)
}

func (s *server) setRoot(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	var in struct{ Root bool }
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	op, err := s.Store.SetRoot(r.Context(), actor(r), id, in.Root)
	return s.changed(w, op, err)
}

func (s *server) setPatience(w http.ResponseWriter, r *http.Request) error {
	var in struct{ Minutes int }
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	return s.changed(w, 0, s.Store.SetPatience(r.Context(), in.Minutes))
}

type linksRequest struct {
	Text    string
	Columns map[string]string // nil to guess them
	Check   string            // what the person saw, to apply exactly that
}

type linksJSON struct {
	inventory.LinkImport
	Check string `json:"check"`
}

func (in linksRequest) plan(t inventory.Table, devices []inventory.Device, links []inventory.Link) (linksJSON, error) {
	out := linksJSON{LinkImport: inventory.PlanLinks(t, in.Columns, devices, links)}
	// The writes tell apart two devices that exchanged their names.
	data, err := json.Marshal([]any{out.Lines, out.Writes()})
	sum := sha256.Sum256(data)
	out.Check = hex.EncodeToString(sum[:])
	return out, err
}

func readLinks(w http.ResponseWriter, r *http.Request) (in linksRequest, t inventory.Table, err error) {
	if err = readLargeJSON(w, r, &in, 4<<20); err != nil {
		return in, t, err
	}
	t, err = inventory.ParseCSV(in.Text)
	return in, t, err
}

func (s *server) previewLinks(w http.ResponseWriter, r *http.Request) error {
	in, t, err := readLinks(w, r)
	if err != nil {
		return err
	}
	devices, links, err := s.Store.LinkKnowledge(r.Context(), actor(r))
	if err != nil {
		return err
	}
	out, err := in.plan(t, devices, links)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}

func (s *server) importLinks(w http.ResponseWriter, r *http.Request) error {
	in, t, err := readLinks(w, r)
	if err != nil {
		return err
	}
	op, err := s.Store.ImportLinks(r.Context(), actor(r), func(devices []inventory.Device, links []inventory.Link) (inventory.LinkImport, error) {
		out, err := in.plan(t, devices, links)
		if err == nil && out.Check != in.Check {
			err = inventory.Refuse("Les liens ont changé depuis l'aperçu. Vérifie le nouvel aperçu, puis recommence.")
		}
		return out.LinkImport, err
	})
	return s.changed(w, op, err)
}
