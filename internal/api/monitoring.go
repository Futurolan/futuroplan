package api

import (
	"context"
	"net/http"
	"time"

	"github.com/Futurolan/futuroplan/internal/collector"
	"github.com/Futurolan/futuroplan/internal/store"
)

// getStatus sends the state of every device of the active event. It only reads
// the memory of the monitoring.
func (s *server) getStatus(w http.ResponseWriter, r *http.Request) error {
	writeCompressed(w, r, struct {
		collector.Status
		// Now lets the page measure durations whatever its own clock says.
		Now int64 `json:"now"`
		// FrozenSince is when the local instance went silent, on the online
		// one: nothing here is current any more.
		FrozenSince *time.Time `json:"frozenSince"`
	}{s.Monitor.Status(), s.now().UnixMilli(), s.frozenSince()})
	return nil
}

func (s *server) deviceMonitoring(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	if s.mirror != nil {
		// The figures of the last check are not copied, they change all the time.
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()
		if a, err := s.mirror.ask(ctx, request(r, nil)); err == nil && a.Code == http.StatusOK {
			writeAnswer(w, a)
			return nil
		}
	}
	changes, err := s.Store.StateChanges(r.Context(), eventParam(r), id)
	if err != nil {
		return err
	}
	details := s.Monitor.Details(id)
	if s.Surveyor != nil {
		details.SNMP = s.Surveyor.Details(id)
	}
	writeJSON(w, http.StatusOK, struct {
		collector.Details
		Changes []store.StateChange `json:"changes"`
	}{details, changes})
	return nil
}

func (s *server) listOutages(w http.ResponseWriter, r *http.Request) error {
	list, err := s.Store.Outages(r.Context(), eventParam(r))
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, list)
	return nil
}

func (s *server) setMode(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	var in struct{ Mode string }
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	if in.Mode != "setup" && in.Mode != "live" {
		return badRequest("Mode inconnu.")
	}
	op, err := s.Store.SetMode(r.Context(), actor(r), id, in.Mode == "live")
	return s.changed(w, op, err)
}

func (s *server) setDefaultRules(w http.ResponseWriter, r *http.Request) error {
	var in store.Rules
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	return s.changed(w, 0, s.Store.SetDefaultRules(r.Context(), in))
}

func (s *server) setDeviceRules(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	var in store.Rules
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	op, err := s.Store.SetDeviceRules(r.Context(), actor(r), id, in)
	return s.changed(w, op, err)
}
