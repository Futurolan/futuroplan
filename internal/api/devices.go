package api

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math"
	"net/http"

	"github.com/Futurolan/futuroplan/internal/inventory"
	"github.com/Futurolan/futuroplan/internal/store"
)

type devicesCreated struct {
	IDs       []int64 `json:"ids"`
	Operation int64   `json:"operation"`
}

func (s *server) createDevices(w http.ResponseWriter, r *http.Request, list []inventory.Fields) error {
	for i := range list {
		if err := list[i].Clean(); err != nil {
			return err
		}
	}
	ids, op, err := s.Store.CreateDevices(r.Context(), actor(r), list)
	if err != nil {
		return err
	}
	s.hub.Changed()
	writeJSON(w, http.StatusCreated, devicesCreated{ids, op})
	return nil
}

func (s *server) createDevice(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		inventory.Fields
		Engage bool // ignored, still sent by an older online instance
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	return s.createDevices(w, r, []inventory.Fields{in.Fields})
}

func (s *server) createSeries(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		inventory.Fields
		First, Last, Digits int
		Engage              bool // see createDevice
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	// The name is the start of the names. Addresses are never deduced.
	names, err := inventory.Series(in.Name, in.First, in.Last, in.Digits)
	if err != nil {
		return err
	}
	list := make([]inventory.Fields, len(names))
	for i, n := range names {
		list[i] = in.Fields
		list[i].Name, list[i].MAC, list[i].IP = n, "", ""
	}
	return s.createDevices(w, r, list)
}

func (s *server) updateDevice(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	var in struct {
		inventory.Fields
		// EventIP is the address in the event, nil to leave it alone.
		EventIP *string
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	if err := in.Clean(); err != nil {
		return err
	}
	if in.EventIP != nil {
		if *in.EventIP, err = inventory.ParseIP(*in.EventIP); err != nil {
			return err
		}
	}
	op, err := s.Store.UpdateDevice(r.Context(), actor(r), id, in.Fields, in.EventIP)
	return s.changed(w, op, err)
}

func (s *server) bulk(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Action string
		IDs    []int64
		RoleID int64
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	if len(in.IDs) == 0 {
		return badRequest("Aucun équipement sélectionné.")
	}
	op, err := s.Store.Bulk(r.Context(), actor(r), in.Action, in.IDs, in.RoleID)
	return s.changed(w, op, err)
}

func (s *server) placeDevice(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	var in struct {
		EventID  int64
		From, To *store.Place
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	for _, p := range []*store.Place{in.From, in.To} {
		if p == nil {
			continue
		}
		if math.Abs(p.X) > 1e6 || math.Abs(p.Y) > 1e6 {
			return badRequest("Position invalide.")
		}
		// A hundredth of a unit is about a millimetre on site.
		p.X, p.Y = math.Round(p.X*100)/100, math.Round(p.Y*100)/100
	}
	op, err := s.Store.PlaceDevice(r.Context(), actor(r), in.EventID, id, in.From, in.To)
	return s.changed(w, op, err)
}

func (s *server) replaceDevice(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	var in struct {
		DeviceID int64 // the new one
		Archive  bool
		IP       string
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	if in.IP, err = inventory.ParseIP(in.IP); err != nil {
		return err
	}
	op, err := s.Store.ReplaceDevice(r.Context(), actor(r), id, in.DeviceID, in.IP, in.Archive)
	return s.changed(w, op, err)
}

type importRequest struct {
	Text     string
	Mapping  *inventory.Mapping // nil: the one of the last import
	Accepted []int              // lines whose question got a yes
	// EventIPs also gives their address in the file to the devices already placed.
	EventIPs bool
	Check    string // what the person saw, to apply exactly that
}

type importJSON struct {
	inventory.Import
	Check string `json:"check"`
}

func (in importRequest) plan(t inventory.Table, k inventory.Known) (importJSON, error) {
	accepted := map[int]bool{}
	for _, l := range in.Accepted {
		accepted[l] = true
	}
	out := importJSON{Import: k.Plan(t, *in.Mapping, accepted)}
	data, err := json.Marshal(out.Lines)
	sum := sha256.Sum256(data)
	out.Check = hex.EncodeToString(sum[:])
	return out, err
}

func (s *server) readImport(w http.ResponseWriter, r *http.Request) (in importRequest, t inventory.Table, err error) {
	if err = readLargeJSON(w, r, &in, 4<<20); err != nil {
		return in, t, err
	}
	if in.Mapping == nil {
		m, err := s.Store.ImportMapping(r.Context())
		if err != nil {
			return in, t, err
		}
		in.Mapping = &m
	}
	t, err = inventory.ParseCSV(in.Text)
	return in, t, err
}

func (s *server) previewImport(w http.ResponseWriter, r *http.Request) error {
	in, t, err := s.readImport(w, r)
	if err != nil {
		return err
	}
	k, err := s.Store.Known(r.Context())
	if err != nil {
		return err
	}
	out, err := in.plan(t, k)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}

func (s *server) applyImport(w http.ResponseWriter, r *http.Request) error {
	in, t, err := s.readImport(w, r)
	if err != nil {
		return err
	}
	op, err := s.Store.ApplyImport(r.Context(), actor(r), in.EventIPs, func(k inventory.Known) (inventory.Import, error) {
		out, err := in.plan(t, k)
		if err == nil && out.Check != in.Check {
			err = inventory.Refuse("L'inventaire a changé depuis l'aperçu. Vérifie le nouvel aperçu, puis recommence.")
		}
		return out.Import, err
	})
	return s.changed(w, op, err)
}
