package api

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/Futurolan/futuroplan/internal/store"
	"github.com/Futurolan/futuroplan/migrations"
)

type client struct {
	t      *testing.T
	h      http.Handler
	cookie *http.Cookie
	header map[string]string
	tls    bool
}

func (c *client) do(method, path string, body any) (int, map[string]any) {
	c.t.Helper()
	code, raw := c.raw(method, path, body)
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return code, out
}

func (c *client) raw(method, path string, body any) (int, []byte) {
	c.t.Helper()
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			c.t.Fatal(err)
		}
		r = strings.NewReader(string(b))
	}
	req := httptest.NewRequest(method, path, r)
	req.Header.Set("Content-Type", "application/json")
	for k, v := range c.header {
		req.Header.Set(k, v)
	}
	if c.tls {
		req.TLS = &tls.ConnectionState{}
	}
	if c.cookie != nil {
		req.AddCookie(c.cookie)
	}
	rec := httptest.NewRecorder()
	c.h.ServeHTTP(rec, req)
	for _, k := range rec.Result().Cookies() {
		if k.Name == cookieName || k.Name == displayCookie {
			c.cookie = k
		}
	}
	return rec.Code, rec.Body.Bytes()
}

type obj = map[string]any

const password = "correct horse"

func newTest(t *testing.T) (*server, *store.Store) {
	t.Helper()
	dir := t.TempDir()
	db, err := store.Open(context.Background(), dir, migrations.FS)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	s, err := newServer(Config{
		Store: db, DataDir: dir, Assets: fstest.MapFS{"index.html": {Data: []byte("app")}},
		TrustedProxies: []netip.Prefix{netip.MustParsePrefix("10.9.0.0/24")},
	})
	if err != nil {
		t.Fatal(err)
	}
	return s, db
}

// signIn creates an account of each role and signs them in.
func signIn(t *testing.T, s *server, db *store.Store) map[store.Role]*client {
	t.Helper()
	hash, err := HashPassword(context.Background(), password)
	if err != nil {
		t.Fatal(err)
	}
	out := map[store.Role]*client{"": {t: t, h: s.handler()}}
	for _, role := range []store.Role{store.Administrator, store.Editor, store.Viewer} {
		if _, err := db.CreateUser(context.Background(), string(role), hash, role); err != nil {
			t.Fatal(err)
		}
		c := &client{t: t, h: s.handler()}
		if code, body := c.do("POST", "/api/session", obj{"username": role, "password": password}); code != 200 {
			t.Fatalf("login %s: %d %v", role, code, body)
		}
		out[role] = c
	}
	return out
}

// Every route is tried with every role: a new route is covered without
// touching this test.
func TestRolesOnEveryRoute(t *testing.T) {
	s, db := newTest(t)
	reached := false
	for i := range s.routes {
		if s.routes[i].min != public {
			s.routes[i].handle = func(w http.ResponseWriter, _ *http.Request) error {
				reached = true
				w.WriteHeader(http.StatusTeapot)
				return nil
			}
		}
	}
	s.routes = append(s.routes, route{"POST /api/editor-only", store.Editor, s.routes[len(s.routes)-1].handle})
	clients := signIn(t, s, db)
	screens := 0
	for _, rt := range s.routes {
		if rt.min == public {
			continue
		}
		if rt.min == display {
			screens++
		}
		method, path, _ := strings.Cut(rt.pattern, " ")
		path = regexp.MustCompile(`{\w+}`).ReplaceAllString(path, "1")
		for role, c := range clients {
			want := http.StatusTeapot
			if role == "" || rt.min == display {
				want = http.StatusUnauthorized
			} else if !role.Includes(rt.min) {
				want = http.StatusForbidden
			}
			if rt.min == peer {
				want = http.StatusNotFound // only online, see mirror_test.go
			}
			reached = false
			code, _ := c.do(method, path, obj{})
			if code != want || reached != (want == http.StatusTeapot) {
				t.Errorf("%s as %q: got %d, want %d", rt.pattern, role, code, want)
			}
		}
	}
	if screens != 4 {
		t.Errorf("%d routes for the screens", screens)
	}
}

// An associated screen reaches its own routes, and no other.
func TestScreenOnEveryRoute(t *testing.T) {
	s, db := newTest(t)
	for i := range s.routes {
		if s.routes[i].min != public {
			s.routes[i].handle = func(w http.ResponseWriter, _ *http.Request) error {
				w.WriteHeader(http.StatusTeapot)
				return nil
			}
		}
	}
	tv := &client{t: t, h: s.handler()}
	tv.want(200, "GET", "/api/tv", nil)
	if err := db.AddDisplay(context.Background(), store.Actor{}, "TV", hashToken(tv.cookie.Value), store.DisplaySettings{Theme: "auto", Seconds: 20}); err != nil {
		t.Fatal(err)
	}
	for _, rt := range s.routes {
		if rt.min == public {
			continue
		}
		want := http.StatusUnauthorized
		switch rt.min {
		case display:
			want = http.StatusTeapot
		case peer:
			want = http.StatusNotFound
		}
		method, path, _ := strings.Cut(rt.pattern, " ")
		if code, _ := tv.do(method, regexp.MustCompile(`{\w+}`).ReplaceAllString(path, "1"), obj{}); code != want {
			t.Errorf("%s: got %d, want %d", rt.pattern, code, want)
		}
	}
}

func TestPublicRoutes(t *testing.T) {
	s, _ := newTest(t)
	var got []string
	for _, rt := range s.routes {
		if rt.min == public {
			got = append(got, rt.pattern)
		}
	}
	want := "GET /api/health,GET /api/session,POST /api/session,DELETE /api/session,POST /api/setup,GET /api/tv"
	if strings.Join(got, ",") != want {
		t.Errorf("public routes changed: %v", got)
	}
	defer func() {
		if recover() == nil {
			t.Error("a route without role is accepted")
		}
	}()
	s.guard(route{pattern: "GET /api/oops"})
}

func TestSetup(t *testing.T) {
	s, db := newTest(t)
	code, err := db.SetupCode(context.Background(), false)
	if err != nil {
		t.Fatal(err)
	}
	c := &client{t: t, h: s.handler()}
	if _, body := c.do("GET", "/api/session", nil); body["setupRequired"] != true || body["user"] != nil || body["notices"] != nil {
		t.Fatalf("first visit: %v", body)
	}
	if got, _ := c.do("POST", "/api/setup", obj{"code": "AAAA-AAAA", "username": "root", "password": password}); got != 403 {
		t.Fatalf("wrong code: %d", got)
	}
	if got, _ := c.do("POST", "/api/setup", obj{"code": code, "username": "root", "password": "short"}); got != 400 {
		t.Fatalf("short password: %d", got)
	}
	got, body := c.do("POST", "/api/setup", obj{"code": strings.ToLower(code), "username": " root ", "password": password})
	if got != 200 || body["user"].(obj)["role"] != "administrator" || body["user"].(obj)["username"] != "root" {
		t.Fatalf("setup: %d %v", got, body)
	}
	if got, _ := c.do("GET", "/api/users", nil); got != 200 {
		t.Fatalf("not signed in after setup: %d", got)
	}
	if got, _ := c.do("POST", "/api/setup", obj{"code": code, "username": "evil", "password": password}); got != 409 {
		t.Fatalf("setup twice: %d", got)
	}
}

func TestLoginErrors(t *testing.T) {
	s, db := newTest(t)
	clients := signIn(t, s, db)
	now := time.Now()
	s.now = func() time.Time { return now }
	c := clients[""]
	try := func(user, pass string) (int, any) {
		code, body := c.do("POST", "/api/session", obj{"username": user, "password": pass})
		return code, body["error"]
	}
	badPass, m1 := try("viewer", "nope")
	badUser, m2 := try("nobody", "nope")
	if badPass != 401 || badUser != 401 || m1 != m2 {
		t.Fatalf("the answer tells which names exist: %v %v", m1, m2)
	}
	for range 4 {
		try("viewer", "nope")
	}
	if code, msg := try("Viewer", password); code != 429 {
		t.Fatalf("no limit: %d %v", code, msg)
	}
	if code, _ := try("editor", password); code != 200 {
		t.Fatalf("another account is blocked: %d", code)
	}
	now = now.Add(31 * time.Second)
	if code, _ := try("viewer", password); code != 200 {
		t.Fatalf("still blocked: %d", code)
	}
}

func TestAddressLimit(t *testing.T) {
	now := time.Now()
	l := newLimiter(3, func() time.Time { return now })
	for i := range 3 {
		if w := l.begin("a"); w != 0 {
			t.Fatalf("attempt %d refused", i)
		}
	}
	for _, want := range []time.Duration{30 * time.Second, time.Minute, 2 * time.Minute, 4 * time.Minute, 5 * time.Minute, 5 * time.Minute} {
		if w := l.begin("a"); w != want {
			t.Fatalf("wait %v, want %v", w, want)
		}
		now = now.Add(want)
		if w := l.begin("a"); w != 0 {
			t.Fatalf("refused after the wait: %v", w)
		}
	}
	for range 5 { // legitimate attempts are not counted
		if l.begin("b") != 0 {
			t.Fatal("legitimate attempt refused")
		}
		l.forgive("b")
	}
	now = now.Add(forgetAfter + time.Second)
	for range 3 {
		if l.begin("a") != 0 {
			t.Fatal("old failures not forgotten")
		}
	}
}

func TestCookieFollowsProtocol(t *testing.T) {
	s, db := newTest(t)
	signIn(t, s, db)
	for name, tc := range map[string]struct {
		tls    bool
		remote string
		proto  string
		want   bool
	}{
		"plain HTTP":        {remote: "10.0.0.5:1"},
		"direct HTTPS":      {tls: true, remote: "10.0.0.5:1", want: true},
		"HTTPS proxy":       {remote: "10.9.0.2:1", proto: "https", want: true},
		"proxy over HTTP":   {remote: "10.9.0.2:1", proto: "http"},
		"untrusted headers": {remote: "10.0.0.5:1", proto: "https"},
	} {
		h := s.handler()
		c := &client{t: t, tls: tc.tls, header: map[string]string{"X-Forwarded-Proto": tc.proto},
			h: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { r.RemoteAddr = tc.remote; h.ServeHTTP(w, r) })}
		if code, _ := c.do("POST", "/api/session", obj{"username": "viewer", "password": password}); code != 200 {
			t.Fatal(code)
		}
		if c.cookie.Secure != tc.want || !c.cookie.HttpOnly || c.cookie.SameSite != http.SameSiteLaxMode {
			t.Errorf("%s: %+v", name, c.cookie)
		}
	}
}

func TestClientAddress(t *testing.T) {
	s, _ := newTest(t)
	for _, tc := range [][3]string{
		{"10.0.0.5:1", "1.2.3.4", "10.0.0.5"},
		{"10.9.0.2:1", "6.6.6.6, 1.2.3.4", "1.2.3.4"},
		{"10.9.0.2:1", "", "10.9.0.2"},
	} {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = tc[0]
		r.Header.Set("X-Forwarded-For", tc[1])
		if got := s.clientAddress(r); got != tc[2] {
			t.Errorf("%v: got %s", tc, got)
		}
	}
}

func TestOtherSitesAreRefused(t *testing.T) {
	s, db := newTest(t)
	c := signIn(t, s, db)[store.Administrator]
	body := obj{"username": "x1", "password": password, "role": "administrator"}
	// Over plain HTTP, browsers send Origin but not Sec-Fetch-Site.
	c.header = map[string]string{"Origin": "http://evil.example"}
	if code, _ := c.do("POST", "/api/users", body); code != 403 {
		t.Errorf("another origin: %d", code)
	}
	c.header = map[string]string{"Origin": "http://example.com"} // host of httptest
	if code, _ := c.do("POST", "/api/users", body); code != 201 {
		t.Errorf("same origin: %d", code)
	}
	c.header = map[string]string{"Content-Type": "text/plain"}
	if code, _ := c.do("POST", "/api/users", body); code != 415 {
		t.Errorf("form content type: %d", code)
	}
}

func TestAccountsManagement(t *testing.T) {
	s, db := newTest(t)
	c := signIn(t, s, db)
	admin, viewer := c[store.Administrator], c[store.Viewer]
	id := func(name string) string {
		u, _, err := db.UserByName(context.Background(), name)
		if err != nil {
			t.Fatal(err)
		}
		return "/api/users/" + string(rune('0'+u.ID))
	}
	if code, raw := admin.raw("GET", "/api/users", nil); code != 200 || strings.Contains(string(raw), "argon2") {
		t.Fatalf("list: %d %s", code, raw)
	}
	// A new role applies to the open session.
	if code, _ := admin.do("PATCH", id("viewer"), obj{"role": "administrator", "disabled": false}); code != 200 {
		t.Fatal(code)
	}
	if code, _ := viewer.do("GET", "/api/users", nil); code != 200 {
		t.Fatalf("promotion: %d", code)
	}
	admin.do("PATCH", id("viewer"), obj{"role": "viewer", "disabled": false})
	if code, _ := viewer.do("GET", "/api/users", nil); code != 403 {
		t.Fatalf("demotion: %d", code)
	}
	if code, _ := admin.do("PATCH", id("administrator"), obj{"role": "viewer", "disabled": false}); code != 409 {
		t.Fatalf("last administrator: %d", code)
	}
	if code, _ := admin.do("POST", "/api/users", obj{"username": "VIEWER", "password": password, "role": "viewer"}); code != 409 {
		t.Fatalf("duplicate: %d", code)
	}
	if code, _ := admin.do("POST", "/api/users", obj{"username": "bob", "password": password, "role": "root"}); code != 400 {
		t.Fatalf("unknown role: %d", code)
	}
	// Own password.
	if code, _ := viewer.do("PUT", "/api/me/password", obj{"current": "wrong", "password": "new password"}); code != 403 {
		t.Fatalf("wrong current password: %d", code)
	}
	if code, _ := viewer.do("PUT", "/api/me/password", obj{"current": password, "password": "new password"}); code != 204 {
		t.Fatalf("change password: %d", code)
	}
	if _, body := viewer.do("GET", "/api/session", nil); body["user"] == nil {
		t.Fatal("signed out by own password change")
	}
	// Reset by an administrator, then disabled.
	if code, _ := admin.do("PUT", id("viewer")+"/password", obj{"password": "reset password"}); code != 204 {
		t.Fatal(code)
	}
	if _, body := viewer.do("GET", "/api/session", nil); body["user"] != nil {
		t.Fatal("still signed in after a reset")
	}
	admin.do("PATCH", id("viewer"), obj{"role": "viewer", "disabled": true})
	if code, _ := viewer.do("POST", "/api/session", obj{"username": "viewer", "password": "reset password"}); code != 403 {
		t.Fatalf("disabled account: %d", code)
	}
	// Sign out.
	old := *admin.cookie
	if code, _ := admin.do("DELETE", "/api/session", nil); code != 204 || admin.cookie.MaxAge != -1 {
		t.Fatal("sign out")
	}
	admin.cookie = &old
	if code, _ := admin.do("GET", "/api/users", nil); code != 401 {
		t.Fatalf("session usable after sign out: %d", code)
	}
}

func TestSessionLifetime(t *testing.T) {
	s, db := newTest(t)
	c := signIn(t, s, db)[store.Viewer]
	start := time.Now()
	now := start
	s.now = func() time.Time { return now }
	signed := func() bool { _, b := c.do("GET", "/api/session", nil); return b["user"] != nil }
	for range 4 { // used every 20 days: stays signed in
		now = now.Add(20 * 24 * time.Hour)
		if !signed() {
			t.Fatalf("signed out after %v", now.Sub(start))
		}
	}
	now = now.Add(31 * 24 * time.Hour)
	if signed() {
		t.Fatal("the session never ends")
	}
}

func TestTimezone(t *testing.T) {
	s, db := newTest(t)
	c := signIn(t, s, db)[store.Administrator]
	zone := func() any { _, b := c.do("GET", "/api/session", nil); return b["timezone"] }
	if zone() != "Europe/Paris" {
		t.Fatal(zone())
	}
	for _, bad := range []string{"", "Local", "Mars/Olympus", "../etc/passwd"} {
		if code, _ := c.do("PUT", "/api/settings/timezone", obj{"timezone": bad}); code != 400 {
			t.Errorf("%q: %d", bad, code)
		}
	}
	if code, _ := c.do("PUT", "/api/settings/timezone", obj{"timezone": "America/Cayenne"}); code != 204 || zone() != "America/Cayenne" {
		t.Error("not saved")
	}
}

func TestUnknownAPIPath(t *testing.T) {
	s, _ := newTest(t)
	c := &client{t: t, h: s.handler()}
	if code, body := c.do("GET", "/api/nope", nil); code != 404 || body["error"] == nil {
		t.Errorf("%d %v", code, body)
	}
	if code, raw := c.raw("GET", "/comptes", nil); code != 200 || string(raw) != "app" {
		t.Errorf("%d %s", code, raw)
	}
}
