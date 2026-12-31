package api

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/Futurolan/futuroplan/internal/store"
)

const (
	cookieName      = "futuroplan_session"
	sessionLifetime = 30 * 24 * time.Hour
)

func hashToken(token string) []byte {
	h := sha256.Sum256([]byte(token))
	return h[:]
}

func newToken() string {
	raw := make([]byte, 32)
	_, _ = rand.Read(raw) // never fails
	return base64.RawURLEncoding.EncodeToString(raw)
}

// authenticate returns the user of the session cookie, or store.ErrNotFound.
func (s *server) authenticate(w http.ResponseWriter, r *http.Request) (signedIn, error) {
	c, err := r.Cookie(cookieName)
	if err != nil {
		return signedIn{}, store.ErrNotFound
	}
	hash := hashToken(c.Value)
	now := s.now()
	u, expires, err := s.Store.SessionUser(r.Context(), hash, now)
	if err != nil {
		return signedIn{}, err
	}
	// Someone who uses the application stays signed in. One write every few
	// days is enough, and a failure must not sign the user out.
	if expires.Sub(now) < sessionLifetime*3/4 {
		if err := s.Store.ExtendSession(r.Context(), hash, now.Add(sessionLifetime)); err != nil {
			slog.Warn("extend session", "error", err)
		} else {
			s.setCookie(w, r, c.Value, sessionLifetime)
		}
	}
	return signedIn{u, hash}, nil
}

func (s *server) setCookie(w http.ResponseWriter, r *http.Request, value string, life time.Duration) {
	s.setNamedCookie(w, r, cookieName, value, life)
}

func (s *server) setNamedCookie(w http.ResponseWriter, r *http.Request, name, value string, life time.Duration) {
	maxAge := int(life.Seconds())
	if life <= 0 {
		maxAge = -1
	}
	http.SetCookie(w, &http.Cookie{ // #nosec G124 -- Secure is conditional, see below
		Name: name, Value: value, Path: "/", MaxAge: maxAge,
		HttpOnly: true, SameSite: http.SameSiteLaxMode,
		// Follows the protocol: a Secure cookie is refused over plain HTTP,
		// which is the access by IP address.
		Secure: s.isHTTPS(r),
	})
}

// fromProxy tells whether the request was forwarded by a trusted proxy. The
// headers of anyone else are ignored.
func (s *server) fromProxy(r *http.Request) (netip.Addr, bool) {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return netip.Addr{}, false
	}
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return netip.Addr{}, false
	}
	addr = addr.Unmap()
	for _, p := range s.TrustedProxies {
		if p.Contains(addr) {
			return addr, true
		}
	}
	return addr, false
}

func (s *server) isHTTPS(r *http.Request) bool {
	if r.TLS != nil || strings.HasPrefix(s.OnlineURL, "https:") {
		return true
	}
	_, trusted := s.fromProxy(r)
	return trusted && strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}

func (s *server) clientAddress(r *http.Request) string {
	addr, trusted := s.fromProxy(r)
	if trusted {
		// The last entry is the one written by our proxy.
		list := strings.Split(r.Header.Get("X-Forwarded-For"), ",")
		if a, err := netip.ParseAddr(strings.TrimSpace(list[len(list)-1])); err == nil {
			addr = a.Unmap()
		}
	}
	return addr.String()
}

// attempt applies the limits on guessing. done must be called on success.
func (s *server) attempt(r *http.Request, account string) (done func(), err error) {
	addr := s.clientAddress(r)
	key := addr + "|" + strings.ToLower(account)
	wait := s.byAccount.begin(key)
	if wait == 0 {
		wait = s.byAddress.begin(addr)
	}
	if wait > 0 {
		return nil, &apiError{http.StatusTooManyRequests,
			fmt.Sprintf("Trop d'essais. Réessaie dans %d secondes.", int(math.Ceil(wait.Seconds())))}
	}
	return func() { s.byAccount.success(key); s.byAddress.forgive(addr) }, nil
}

func (s *server) startSession(w http.ResponseWriter, r *http.Request, u store.User) error {
	token := newToken()
	now := s.now()
	if err := s.Store.CreateSession(r.Context(), hashToken(token), u.ID, now, now.Add(sessionLifetime)); err != nil {
		return err
	}
	s.setCookie(w, r, token, sessionLifetime)
	return s.writeSession(w, r, &u)
}

type noticesJSON struct {
	Recovery     *store.Recovery `json:"recovery"`
	BackupFailed bool            `json:"backupFailed"`
	DiskLow      bool            `json:"diskLow"`
}

// lowDisk is the free part of the disk under which users are warned.
const lowDisk = 0.10

// writeSession sends what the interface needs to start.
func (s *server) writeSession(w http.ResponseWriter, r *http.Request, u *store.User) error {
	out := struct {
		User          *userJSON    `json:"user"`
		SetupRequired bool         `json:"setupRequired"`
		Timezone      string       `json:"timezone"`
		Notices       *noticesJSON `json:"notices"`
		// Mirror is only there on the online instance.
		Mirror *mirrorJSON `json:"mirror"`
		// OnlineURL is where the notifications come from, for the local one.
		OnlineURL string `json:"onlineUrl"`
	}{}
	var err error
	if out.Timezone, err = s.Store.Timezone(r.Context()); err != nil {
		return err
	}
	if s.mirror != nil {
		out.Mirror = &mirrorJSON{Linked: s.mirror.linked()}
	}
	switch {
	case u == nil && s.mirror != nil: // the accounts come from the local instance
	case u == nil:
		exists, err := s.Store.AdminExists(r.Context())
		if err != nil {
			return err
		}
		out.SetupRequired = !exists
	default:
		j := toJSON(*u)
		out.User = &j
		out.Notices = s.notices()
		if s.link != nil {
			out.OnlineURL = s.link.Info().URL
		}
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}

func (s *server) notices() *noticesJSON {
	n := &noticesJSON{}
	h, err := s.Store.Health()
	if err != nil {
		slog.Error("read disk usage", "error", err)
	} else {
		n.DiskLow = h.DiskFree < lowDisk
	}
	n.BackupFailed = h.BackupFailed
	if n.Recovery, err = s.Store.LastRecovery(); err != nil {
		slog.Error("read recovery notice", "error", err)
	}
	return n
}

func (s *server) getSession(w http.ResponseWriter, r *http.Request) error {
	u, err := s.authenticate(w, r)
	if errors.Is(err, store.ErrNotFound) {
		return s.writeSession(w, r, nil)
	}
	if err != nil {
		return err
	}
	return s.writeSession(w, r, &u.User)
}

// unknownUserHash makes the answer for an unknown name as slow as for a known one.
const unknownUserHash = "$argon2id$v=19$m=19456,t=2,p=1$AAAAAAAAAAAAAAAAAAAAAA$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"

func (s *server) login(w http.ResponseWriter, r *http.Request) error {
	var in struct{ Username, Password string }
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	in.Username = strings.TrimSpace(in.Username)
	done, err := s.attempt(r, in.Username)
	if err != nil {
		return err
	}
	u, hash, err := s.Store.UserByName(r.Context(), in.Username)
	if errors.Is(err, store.ErrNotFound) {
		hash = unknownUserHash
	} else if err != nil {
		return err
	}
	ok, err := verifyPassword(r.Context(), in.Password, hash)
	if err != nil {
		return err
	}
	if !ok || u.ID == 0 {
		return &apiError{http.StatusUnauthorized, "Identifiant ou mot de passe incorrect."}
	}
	done()
	if u.Disabled {
		return &apiError{http.StatusForbidden, "Ce compte est désactivé. Demande à un administrateur."}
	}
	return s.startSession(w, r, u)
}

func (s *server) logout(w http.ResponseWriter, r *http.Request) error {
	if c, err := r.Cookie(cookieName); err == nil {
		if err := s.Store.DeleteSession(r.Context(), hashToken(c.Value)); err != nil {
			return err
		}
	}
	s.setCookie(w, r, "", 0)
	w.WriteHeader(http.StatusNoContent)
	return nil
}

var errAlreadySetUp = &apiError{http.StatusConflict, "Un administrateur existe déjà. Connecte-toi."}

// setup creates the first administrator, with the code shown at installation.
func (s *server) setup(w http.ResponseWriter, r *http.Request) error {
	var in struct{ Code, Username, Password string }
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	done, err := s.attempt(r, "|setup")
	if err != nil {
		return err
	}
	ok, err := s.Store.CheckSetupCode(r.Context(), in.Code)
	if errors.Is(err, store.ErrAdminExists) {
		return errAlreadySetUp
	}
	if err != nil {
		return err
	}
	if !ok {
		return &apiError{http.StatusForbidden, "Code d'installation incorrect."}
	}
	done()
	hash, err := s.newCredentials(r.Context(), &in.Username, in.Password)
	if err != nil {
		return err
	}
	u, err := s.Store.CreateFirstAdmin(r.Context(), in.Username, hash)
	if errors.Is(err, store.ErrAdminExists) {
		return errAlreadySetUp
	}
	if err != nil {
		return userError(err)
	}
	if err := s.Store.RemoveSetupCode(); err != nil {
		slog.Warn("remove setup code", "error", err) // useless from now on
	}
	return s.startSession(w, r, u)
}

// newCredentials checks and cleans a new account, and hashes its password.
func (s *server) newCredentials(ctx context.Context, username *string, password string) (string, error) {
	*username = strings.TrimSpace(*username)
	if !validUsername(*username) {
		return "", badRequest("L'identifiant doit contenir 2 à 32 caractères : lettres, chiffres, point, tiret ou souligné.")
	}
	if err := checkNewPassword(password); err != nil {
		return "", err
	}
	return HashPassword(ctx, password)
}
