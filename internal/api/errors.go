package api

import (
	"encoding/json"
	"errors"
	"log/slog"
	"mime"
	"net/http"

	"github.com/Futurolan/futuroplan/internal/inventory"
	"github.com/Futurolan/futuroplan/internal/store"
)

// apiError is an error shown to the user, in French.
type apiError struct {
	code    int
	message string
}

func (e *apiError) Error() string { return e.message }

func badRequest(message string) error { return &apiError{http.StatusBadRequest, message} }

func writeError(w http.ResponseWriter, r *http.Request, err error) {
	var e *apiError
	var refusal *inventory.Refusal
	switch {
	case errors.As(err, &e):
	case errors.As(err, &refusal):
		e = &apiError{http.StatusConflict, refusal.Message}
	case errors.Is(err, store.ErrNotFound):
		e = &apiError{http.StatusNotFound, "Cet élément n'existe plus."}
	default:
		if r.Context().Err() == nil {
			slog.Error("request failed", "method", r.Method, "path", r.URL.Path, "error", err)
		}
		e = &apiError{http.StatusInternalServerError, "Erreur du serveur. L'opération n'a pas été enregistrée."}
	}
	writeJSON(w, e.code, map[string]string{"error": e.message})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		slog.Debug("write response", "error", err)
	}
}

func readJSON(w http.ResponseWriter, r *http.Request, v any) error {
	return readLargeJSON(w, r, v, 64<<10)
}

func readLargeJSON(w http.ResponseWriter, r *http.Request, v any, limit int64) error {
	if t, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || t != "application/json" {
		return &apiError{http.StatusUnsupportedMediaType, "Format de requête non pris en charge."}
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return badRequest("Requête invalide.")
	}
	return nil
}
