package api

import (
	"net/http"
	"time"
)

func (s *server) about(w http.ResponseWriter, _ *http.Request) error {
	writeJSON(w, http.StatusOK, map[string]string{"version": s.Version})
	return nil
}

func (s *server) getSystem(w http.ResponseWriter, r *http.Request) error {
	h, err := s.Store.Health()
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, struct {
		Version    string     `json:"version"`
		Now        time.Time  `json:"now"`
		LastBackup *time.Time `json:"lastBackup"`
		DiskFree   float64    `json:"diskFree"`
	}{s.Version, s.now().UTC(), h.LastBackup, h.DiskFree})
	return nil
}

func (s *server) setTimezone(w http.ResponseWriter, r *http.Request) error {
	var in struct{ Timezone string }
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	// "" and "Local" are valid for Go, but depend on the server.
	if _, err := time.LoadLocation(in.Timezone); err != nil || in.Timezone == "" || in.Timezone == "Local" {
		return badRequest("Fuseau horaire inconnu.")
	}
	if err := s.Store.SetTimezone(r.Context(), in.Timezone); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *server) acknowledgeRecovery(w http.ResponseWriter, _ *http.Request) error {
	if err := s.Store.AcknowledgeRecovery(); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
