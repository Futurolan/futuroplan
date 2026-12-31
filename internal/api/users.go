package api

import (
	"errors"
	"net/http"
	"strconv"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Futurolan/futuroplan/internal/store"
)

type userJSON struct {
	ID          int64      `json:"id"`
	Username    string     `json:"username"`
	Role        store.Role `json:"role"`
	Disabled    bool       `json:"disabled"`
	CreatedAt   time.Time  `json:"createdAt"`
	LastLoginAt *time.Time `json:"lastLoginAt"`
}

func toJSON(u store.User) userJSON { return userJSON(u) }

func validUsername(name string) bool {
	if n := utf8.RuneCountInString(name); n < 2 || n > 32 {
		return false
	}
	for _, c := range name {
		if !unicode.IsLetter(c) && !unicode.IsDigit(c) && c != '.' && c != '-' && c != '_' {
			return false
		}
	}
	return true
}

// userError translates the errors of the store on accounts.
func userError(err error) error {
	switch {
	case errors.Is(err, store.ErrNotFound):
		return &apiError{http.StatusNotFound, "Ce compte n'existe plus."}
	case errors.Is(err, store.ErrUsernameTaken):
		return &apiError{http.StatusConflict, "Cet identifiant est déjà pris."}
	case errors.Is(err, store.ErrLastAdmin):
		return &apiError{http.StatusConflict, "Il doit rester au moins un administrateur actif."}
	}
	return err
}

var errUnknownRole = badRequest("Rôle inconnu.")

func (s *server) listUsers(w http.ResponseWriter, r *http.Request) error {
	users, err := s.Store.Users(r.Context())
	if err != nil {
		return err
	}
	out := make([]userJSON, len(users))
	for i, u := range users {
		out[i] = toJSON(u)
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}

func (s *server) createUser(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Username, Password string
		Role               store.Role
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	if !in.Role.Valid() {
		return errUnknownRole
	}
	hash, err := s.newCredentials(r.Context(), &in.Username, in.Password)
	if err != nil {
		return err
	}
	u, err := s.Store.CreateUser(r.Context(), in.Username, hash, in.Role)
	if err != nil {
		return userError(err)
	}
	writeJSON(w, http.StatusCreated, toJSON(u))
	return nil
}

func pathID(r *http.Request) (int64, error) { return pathNumber(r, "id") }

func pathNumber(r *http.Request, name string) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue(name), 10, 64)
	if err != nil {
		return 0, &apiError{http.StatusNotFound, "Adresse inconnue."}
	}
	return id, nil
}

func (s *server) updateUser(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	var in struct {
		Role     store.Role
		Disabled *bool
	}
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	if !in.Role.Valid() || in.Disabled == nil {
		return errUnknownRole
	}
	u, err := s.Store.UpdateUser(r.Context(), id, in.Role, *in.Disabled)
	if err != nil {
		return userError(err)
	}
	writeJSON(w, http.StatusOK, toJSON(u))
	return nil
}

func (s *server) resetPassword(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	var in struct{ Password string }
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	var keep []byte
	if me := currentUser(r); me.ID == id {
		keep = me.tokenHash
	}
	return s.storePassword(w, r, id, in.Password, keep)
}

func (s *server) changeOwnPassword(w http.ResponseWriter, r *http.Request) error {
	var in struct{ Current, Password string }
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	me := currentUser(r)
	done, err := s.attempt(r, me.Username)
	if err != nil {
		return err
	}
	_, hash, err := s.Store.UserByName(r.Context(), me.Username)
	if err != nil {
		return userError(err)
	}
	ok, err := verifyPassword(r.Context(), in.Current, hash)
	if err != nil {
		return err
	}
	if !ok {
		return &apiError{http.StatusForbidden, "Mot de passe actuel incorrect."}
	}
	done()
	return s.storePassword(w, r, me.ID, in.Password, me.tokenHash)
}

func (s *server) storePassword(w http.ResponseWriter, r *http.Request, id int64, password string, keep []byte) error {
	if err := checkNewPassword(password); err != nil {
		return err
	}
	hash, err := HashPassword(r.Context(), password)
	if err != nil {
		return err
	}
	if err := s.Store.SetPassword(r.Context(), id, hash, keep); err != nil {
		return userError(err)
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
