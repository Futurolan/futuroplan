package api

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/Futurolan/futuroplan/internal/alerts"
	"github.com/Futurolan/futuroplan/internal/collector"
	"github.com/Futurolan/futuroplan/internal/mirror"
	"github.com/Futurolan/futuroplan/internal/state"
	"github.com/Futurolan/futuroplan/internal/store"
	"github.com/Futurolan/futuroplan/migrations"
)

// newOnline returns an online instance.
func newOnline(t *testing.T) (*server, *store.Store) {
	t.Helper()
	dir := t.TempDir()
	db, err := store.Open(context.Background(), dir, migrations.FS)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	s, err := newServer(Config{Store: db, DataDir: dir, Assets: fstest.MapFS{"index.html": {Data: []byte("app")}}, OnlineURL: "https://plan.example.org"})
	if err != nil {
		t.Fatal(err)
	}
	return s, db
}

// background runs something until the end of the test.
func background(t *testing.T, run func(context.Context)) (stop func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); run(ctx) }()
	stop = sync.OnceFunc(func() { cancel(); <-done })
	t.Cleanup(stop)
	return stop
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for range 300 {
		if ok() {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("never happened: %s", what)
}

func signInAs(t *testing.T, s *server, role store.Role) *client {
	t.Helper()
	c := &client{t: t, h: s.handler()}
	c.want(200, "POST", "/api/session", obj{"username": role, "password": password})
	return c
}

func TestOnlineRoutesExist(t *testing.T) {
	s, _ := newTest(t)
	known := map[string]store.Role{}
	for _, rt := range s.routes {
		known[rt.pattern] = rt.min
	}
	for pattern, w := range online {
		min, ok := known[pattern]
		if !ok {
			t.Errorf("%s does not exist", pattern)
		}
		reading := strings.HasPrefix(pattern, "GET ") && min == store.Viewer
		if w == relayed && (min != store.Editor && min != store.Administrator && !reading || strings.Contains(pattern, "user") || strings.Contains(pattern, "settings") || strings.Contains(pattern, "password") || strings.Contains(pattern, "communit") || strings.Contains(pattern, "snmp")) {
			t.Errorf("%s must not be relayed", pattern)
		}
	}
}

// Without the key of the link, nothing gets in.
func TestPeerRoutes(t *testing.T) {
	s, _ := newOnline(t)
	for _, rt := range s.routes {
		if rt.min != peer {
			continue
		}
		method, path, _ := strings.Cut(rt.pattern, " ")
		path = regexp.MustCompile(`{\w+}`).ReplaceAllString(path, "1")
		for _, key := range []string{"", "Bearer ", "Bearer wrong"} {
			c := &client{t: t, h: s.handler(), header: map[string]string{"Authorization": key, mirror.InstanceHeader: "a"}}
			c.want(401, method, path, obj{})
		}
	}
}

// Before the first data, nobody can take the online instance over.
func TestOnlineWithoutData(t *testing.T) {
	s, _ := newOnline(t)
	c := &client{t: t, h: s.handler()}
	out := c.want(200, "GET", "/api/session", nil)
	if m, _ := out["mirror"].(obj); m == nil || m["linked"] != false {
		t.Errorf("%v", out)
	}
	c.want(409, "POST", "/api/setup", obj{"code": "x", "username": "me", "password": password})
	c.want(401, "GET", "/api/state", nil)
	c.want(401, "GET", "/api/about", nil)
}

func TestTwoInstances(t *testing.T) {
	local, localDB := newTest(t)
	remote, remoteDB := newOnline(t)
	var down sync.Map // simulates the loss of the Internet
	handler := remote.handler()
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, cut := down.Load("cut"); cut {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		handler.ServeHTTP(w, r)
	}))
	t.Cleanup(web.Close)
	t.Cleanup(remote.hub.close)

	clients := signIn(t, local, localDB)
	admin, edith := clients[store.Administrator], clients[store.Editor]
	admin.want(200, "POST", "/api/events", obj{"name": "LAN"})
	background(t, local.Plans.Run)
	background(t, local.Monitor.Run)
	stopLink := background(t, local.link.Run)
	background(t, remote.Monitor.Run)

	// The key is asked, and checked before it is kept.
	key, err := remoteDB.LinkKey(false)
	if err != nil {
		t.Fatal(err)
	}
	edith.want(403, "PUT", "/api/online", obj{"url": web.URL, "key": key})
	admin.want(409, "PUT", "/api/online", obj{"url": web.URL, "key": "wrong"})
	admin.want(409, "PUT", "/api/online", obj{"url": "http://plan.example.org", "key": key})
	if out := admin.want(200, "GET", "/api/online", nil); out["url"] != "" {
		t.Fatalf("%v", out)
	}
	if out := admin.want(200, "PUT", "/api/online", obj{"url": web.URL, "key": key}); strings.Contains(fmt.Sprint(out), key) {
		t.Error("the key comes back")
	}
	eventually(t, "link", func() bool { return admin.want(200, "GET", "/api/online", nil)["connected"] == true })

	// The accounts are the same.
	online := signInAs(t, remote, store.Editor)
	viewer := signInAs(t, remote, store.Viewer)
	boss := signInAs(t, remote, store.Administrator)

	// The plans follow, tiles included: the blank one of the event, then a real one.
	var files string
	var planID int64
	follows := func(name, tile string) {
		t.Helper()
		eventually(t, name+" online", func() bool {
			list, _ := viewer.want(200, "GET", "/api/state", nil)["plans"].([]any)
			if len(list) != 1 || list[0].(obj)["name"] != name {
				return false
			}
			plan := list[0].(obj)
			version := plan["versions"].([]any)[0].(obj)
			files, _ = version["files"].(string)
			planID = id(plan["id"])
			return version["status"] == "ready" && plan["versionId"] == version["id"]
		})
		eventually(t, name+" tiles", func() bool {
			code, body := viewer.raw("GET", fmt.Sprintf("/api/tiles/%s/dark/%s", files, tile), nil)
			return code == 200 && strings.HasPrefix(string(body), "RIFF")
		})
	}
	follows("Plan vide", "3/2/3")
	online.want(409, "POST", "/api/plans", obj{"blank": true, "name": "Autre"}) // local only, like any plan
	up := sendFile(edith, "../../testdata/plans/halls-v1.pdf")
	edith.want(200, "POST", "/api/plans", obj{"upload": up["token"], "fileName": "halls.pdf", "page": 1, "name": "Halls"})
	follows("Halls", "5/3/4")
	eventually(t, "no plan left", func() bool { return admin.want(200, "GET", "/api/online", nil)["plans"] == 0.0 })

	// Changes made online are written by the local instance, then read back at
	// once.
	// An older online instance still asks to engage the device.
	made := online.want(201, "POST", "/api/devices", obj{"name": "sw-a-001", "type": "switch", "engage": true})
	device := id(made["ids"].([]any)[0])
	other := id(online.want(201, "POST", "/api/devices", obj{"name": "sw-b-001", "type": "switch"})["ids"].([]any)[0])
	placement := func(c *client) obj {
		t.Helper()
		for _, d := range c.want(200, "GET", "/api/state", nil)["devices"].([]any) {
			if d := d.(obj); id(d["id"]) == device {
				out, _ := d["deployment"].(obj)
				return out
			}
		}
		return nil
	}
	path := fmt.Sprintf("/api/devices/%d/place", device)
	place := obj{"eventId": 1, "from": nil, "to": obj{"planId": planID, "x": 10, "y": 5}}
	viewer.want(403, "PUT", path, place)
	op := online.want(200, "PUT", path, place)["operation"]
	for name, c := range map[string]*client{"online": online, "local": edith} {
		if d := placement(c); d["x"] != 10.0 || d["placedBy"] != "editor" {
			t.Errorf("%s: %v", name, d)
		}
	}
	// A conflict is told as on the local instance.
	online.want(409, "PUT", path, obj{"eventId": 1, "from": nil, "to": obj{"planId": planID, "x": 20, "y": 5}})
	end := func(device int64) obj { return obj{"deviceId": device, "port": ""} }
	online.want(200, "POST", "/api/links", obj{"links": []obj{{"a": end(device), "b": end(other)}}})
	links := online.want(200, "GET", "/api/state", nil)["links"].([]any)
	if len(links) != 1 {
		t.Fatalf("links: %v", links)
	}
	online.want(200, "DELETE", fmt.Sprintf("/api/links/%d", id(links[0].(obj)["id"])), obj{})
	if links, _ := edith.want(200, "GET", "/api/state", nil)["links"].([]any); len(links) != 0 {
		t.Errorf("links: %v", links)
	}
	online.want(200, "POST", fmt.Sprintf("/api/operations/%v/undo", op), nil)
	if d := placement(online); d["planId"] != 0.0 {
		t.Errorf("after undo: %v", d)
	}

	// A screen is on the local instance, and managed from both.
	tv := &client{t: t, h: local.handler()}
	screen := tv.want(200, "GET", "/api/tv", nil)
	if screen["linked"] != true {
		t.Errorf("%v", screen)
	}
	settings := obj{"theme": "dark", "plans": []int64{planID}, "seconds": 20, "links": true, "ips": false}
	viewer.want(403, "GET", "/api/displays", nil)
	viewer.want(403, "POST", "/api/displays", obj{"code": screen["code"], "name": "Accueil", "settings": settings})
	for range 5 {
		boss.want(400, "POST", "/api/displays", obj{"code": "nope", "name": "Accueil", "settings": settings})
	}
	boss.want(429, "POST", "/api/displays", obj{"code": "nope", "name": "Accueil", "settings": settings})
	online.want(200, "POST", "/api/displays", obj{"code": screen["code"], "name": "Accueil", "settings": settings}) // not held back by the other
	if d, _ := tv.want(200, "GET", "/api/tv", nil)["display"].(obj); d["name"] != "Accueil" {
		t.Errorf("%v", d)
	}
	leave := local.pairings.connected(1)
	if _, raw := online.raw("GET", "/api/displays", nil); !strings.Contains(string(raw), `"online":true`) || !strings.Contains(string(raw), `"createdBy":"editor"`) {
		t.Errorf("%s", raw)
	}
	leave()
	settings["theme"] = "light"
	online.want(200, "PATCH", "/api/displays/1", obj{"name": "Régie", "settings": settings})
	if d := tv.want(200, "GET", "/api/tv", nil)["display"].(obj); d["name"] != "Régie" || d["settings"].(obj)["theme"] != "light" {
		t.Errorf("%v", d)
	}
	online.want(200, "DELETE", "/api/displays/1", nil)
	tv.want(401, "GET", "/api/tv/state", nil)
	(&client{t: t, h: handler}).want(409, "GET", "/api/tv", nil) // not a screen of the online instance

	// The accounts and the settings stay local, even for an administrator.
	boss.want(409, "GET", "/api/users", nil)
	boss.want(409, "POST", "/api/users", obj{})
	boss.want(409, "PUT", "/api/settings/timezone", obj{"timezone": "UTC"})
	boss.want(409, "PUT", "/api/online", obj{})
	online.want(409, "PUT", "/api/me/password", obj{})

	// A role that changes counts at once, on both sides.
	accounts, err := localDB.Users(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	editor := int64(0)
	for _, u := range accounts {
		if u.Username == "editor" {
			editor = u.ID
		}
	}
	answer := local.applyRequest()(context.Background(), mirror.Request{Method: "PUT", Path: path, Body: []byte(`{}`), UserID: editor, Username: "someone"})
	if answer.Code != 403 {
		t.Errorf("another name: %d", answer.Code)
	}
	answer = local.applyRequest()(context.Background(), mirror.Request{Method: "GET", Path: "/api/users", UserID: 1, Username: "administrator"})
	if answer.Code != 409 {
		t.Errorf("accounts asked by the online instance: %d", answer.Code)
	}
	admin.want(200, "PATCH", fmt.Sprintf("/api/users/%d", editor), obj{"role": "viewer", "disabled": false})
	eventually(t, "role", func() bool { code, _ := online.do("PUT", path, place); return code == 403 })
	admin.want(200, "PATCH", fmt.Sprintf("/api/users/%d", editor), obj{"role": "editor", "disabled": false})
	eventually(t, "role", func() bool {
		return online.want(200, "GET", "/api/session", nil)["user"].(obj)["role"] == "editor"
	})

	// Another installation is refused as long as this one is linked.
	stranger := &client{t: t, h: handler, header: map[string]string{"Authorization": "Bearer " + key, mirror.InstanceHeader: "other"}}
	stranger.want(409, "GET", mirror.RequestsPath+"?wait=0", nil)

	// Without the Internet, nothing old looks current and nothing is lost.
	if s := viewer.want(200, "GET", "/api/status", nil); s["frozenSince"] != nil {
		t.Errorf("frozen: %v", s["frozenSince"])
	}
	down.Store("cut", true)
	remote.mirror.mu.Lock()
	remote.mirror.now = func() time.Time { return time.Now().Add(staleAfter + time.Second) }
	remote.mirror.mu.Unlock()
	eventually(t, "frozen", func() bool { return viewer.want(200, "GET", "/api/status", nil)["frozenSince"] != nil })
	online.want(503, "PUT", path, place)
	online.want(503, "GET", "/api/displays", nil)
	if d := placement(edith); d["planId"] != 0.0 {
		t.Errorf("changed after a refusal: %v", d)
	}
	edith.want(200, "PUT", path, place) // the local instance does not care
	eventually(t, "problem", func() bool { return admin.want(200, "GET", "/api/online", nil)["connected"] == false })
	if d := placement(online); d["planId"] != 0.0 {
		t.Errorf("online: %v", d)
	}
	remote.mirror.mu.Lock()
	remote.mirror.now = time.Now
	remote.mirror.mu.Unlock()
	down.Delete("cut")
	eventually(t, "return", func() bool { return placement(online)["x"] == 10.0 })
	if s := viewer.want(200, "GET", "/api/status", nil); s["frozenSince"] != nil {
		t.Errorf("frozen: %v", s["frozenSince"])
	}

	// After a restart, the online instance shows what it knew, as old.
	stopLink()
	again, err := newServer(remote.Config)
	if err != nil {
		t.Fatal(err)
	}
	back := &client{t: t, h: again.handler(), cookie: viewer.cookie}
	if s := back.want(200, "GET", "/api/status", nil); s["frozenSince"] == nil || len(s["devices"].(obj)) != 1 {
		t.Errorf("after a restart: %v", s)
	}
	if again.push.sender.PublicKey() != remote.push.sender.PublicKey() {
		t.Error("the browsers would have to subscribe again")
	}

	admin.want(200, "DELETE", "/api/online", nil)
	if data, err := os.ReadFile(filepath.Join(local.DataDir, "online.json")); err != nil || strings.Contains(string(data), key) {
		t.Errorf("the key stays after the end of the link: %v", err)
	}
}

func TestPush(t *testing.T) {
	s, db := newOnline(t)
	clients := signIn(t, s, db) // as if they had been copied
	victor, edith := clients[store.Viewer], clients[store.Editor]
	type sent struct {
		endpoint string
		alerts.Message
	}
	got := make(chan sent, 10)
	var gone sync.Map
	s.push.send = func(_ context.Context, to alerts.Subscription, m alerts.Message) error {
		if _, ok := gone.Load(to.Endpoint); ok {
			return alerts.ErrGone
		}
		got <- sent{to.Endpoint, m}
		return nil
	}
	browser := func(endpoint string) obj {
		k, err := ecdh.P256().GenerateKey(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		b64 := base64.RawURLEncoding
		return obj{"endpoint": endpoint, "expirationTime": nil, "keys": obj{"p256dh": b64.EncodeToString(k.PublicKey().Bytes()), "auth": b64.EncodeToString(make([]byte, 16))}}
	}
	const phone = "https://fcm.googleapis.com/fcm/send/1"

	if out := victor.want(200, "GET", "/api/push", nil); out["subscribed"] != false || len(out["key"].(string)) != 87 {
		t.Errorf("%v", out)
	}
	victor.want(400, "POST", "/api/push/test", nil)
	victor.want(400, "PUT", "/api/push/subscription", browser("https://10.0.0.1/admin"))
	if out := victor.want(200, "PUT", "/api/push/subscription", browser(phone)); out["subscribed"] != true {
		t.Errorf("%v", out)
	}
	if out := edith.want(200, "GET", "/api/push", nil); out["subscribed"] != false {
		t.Errorf("subscription of another: %v", out)
	}
	victor.want(204, "POST", "/api/push/test", nil)
	if m := <-got; m.endpoint != phone {
		t.Errorf("%v", m)
	}
	out := victor.want(200, "PUT", "/api/push/preferences", obj{"mutedTypes": []string{"tv"}, "mutedPlans": []int64{2}, "mutedUntil": "2028-03-26T01:00:00Z"})
	if p := out["preferences"].(obj); p["mutedUntil"] != "2028-03-26T01:00:00Z" || p["mutedTypes"].([]any)[0] != "tv" {
		t.Errorf("%v", p)
	}

	// A phone that left is forgotten. A signed out one too.
	edith.want(200, "PUT", "/api/push/subscription", browser(phone+"2"))
	gone.Store(phone+"2", true)
	edith.want(502, "POST", "/api/push/test", nil)
	if out := edith.want(200, "GET", "/api/push", nil); out["subscribed"] != false {
		t.Errorf("%v", out)
	}
	victor.want(204, "DELETE", "/api/session", nil)
	if list, err := db.PushSubscriptions(context.Background(), nil); err != nil || len(list) != 0 {
		t.Errorf("%v %v", list, err)
	}

	// The local instance has none of this.
	local, localDB := newTest(t)
	signIn(t, local, localDB)[store.Viewer].want(409, "GET", "/api/push", nil)
}

// From the states received to the phone, with the choices of its owner.
func TestOutageIsNotified(t *testing.T) {
	s, db := newOnline(t)
	ctx := context.Background()
	clients := signIn(t, s, db)
	exec := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	// The data of the local instance, written by its own routes.
	local, localDB := newTest(t)
	admin := signIn(t, local, localDB)[store.Administrator]
	admin.want(200, "POST", "/api/events", obj{"name": "LAN"})
	device := id(admin.want(201, "POST", "/api/devices", obj{"name": "sw-a-001", "type": "switch"})["ids"].([]any)[0])
	placeAll(t, local, localDB)
	admin.want(200, "PUT", "/api/events/1/mode", obj{"mode": "live"})
	tables, _, err := localDB.Changes(ctx, nil)
	exec(err)
	exec(db.ApplyReplica(ctx, store.Replica{Instance: "a", ID: "1", Tables: tables}, nil))

	key, err := ecdh.P256().GenerateKey(rand.Reader)
	exec(err)
	for _, role := range []store.Role{store.Viewer, store.Editor} {
		c := signInAs(t, s, role)
		clients[role] = c
		c.want(200, "PUT", "/api/push/subscription", obj{"endpoint": "https://fcm.googleapis.com/" + string(role), "keys": obj{
			"p256dh": base64.RawURLEncoding.EncodeToString(key.PublicKey().Bytes()), "auth": base64.RawURLEncoding.EncodeToString(make([]byte, 16))}})
	}
	clients[store.Editor].want(200, "PUT", "/api/push/preferences", obj{"mutedTypes": []string{"switch"}, "mutedPlans": []int64{}, "mutedUntil": nil})
	got := make(chan string, 10)
	s.push.send = func(_ context.Context, to alerts.Subscription, m alerts.Message) error {
		got <- to.Endpoint + " " + m.Title
		return nil
	}
	now := time.Now()
	s.mirror.instance, s.mirror.stale, s.mirror.contact = "a", false, now
	s.mirror.status = collector.Status{EventID: 1, Ready: true}
	exec(s.push.look(ctx, now))
	s.mirror.status.Alerts = []state.Alert{{DeviceID: device, Since: now}}
	exec(s.push.look(ctx, now.Add(time.Minute)))
	exec(s.push.look(ctx, now.Add(time.Minute+5*time.Second)))
	exec(s.push.look(ctx, now.Add(time.Minute+6*time.Second)))
	select {
	case m := <-got:
		if m != "https://fcm.googleapis.com/viewer sw-a-001 en panne" {
			t.Error(m)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("nothing sent")
	}
	time.Sleep(100 * time.Millisecond)
	if len(got) != 0 {
		t.Errorf("also sent: %s", <-got)
	}
}
