package api

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Futurolan/futuroplan/internal/store"
)

func TestDisplays(t *testing.T) {
	s, db := newTest(t)
	now := time.Now()
	s.now = func() time.Time { return now }
	clients := signIn(t, s, db)
	admin, edith := clients[store.Administrator], clients[store.Editor]
	admin.want(200, "POST", "/api/events", obj{"name": "LAN"})
	edith.want(201, "POST", "/api/devices", obj{"name": "sw-1", "type": "switch", "ip": "10.0.0.1"})
	placeAll(t, s, db)

	tv := &client{t: t, h: s.handler()}
	first := tv.want(200, "GET", "/api/tv", nil)
	if code := first["code"].(string); len(code) != 6 || first["display"] != nil || first["timezone"] != "Europe/Paris" {
		t.Fatalf("%v", first)
	}
	if again := tv.want(200, "GET", "/api/tv", nil); again["code"] != first["code"] {
		t.Error("the code changes at each request")
	}
	now = now.Add(pairingLifetime)
	settings := obj{"theme": "dark", "plans": []int{}, "seconds": 20, "links": true, "ips": false}
	edith.want(400, "POST", "/api/displays", obj{"code": first["code"], "name": "Accueil", "settings": settings}) // expired
	code := tv.want(200, "GET", "/api/tv", nil)["code"].(string)
	edith.want(409, "POST", "/api/displays", obj{"code": code, "name": "Accueil", "settings": obj{"theme": "pink", "seconds": 20}})
	edith.want(200, "POST", "/api/displays", obj{"code": code[:3] + " " + code[3:], "name": "Accueil", "settings": settings})
	edith.want(400, "POST", "/api/displays", obj{"code": code, "name": "Again", "settings": settings}) // used

	d := tv.want(200, "GET", "/api/tv", nil)["display"].(obj)
	if d["name"] != "Accueil" || d["settings"].(obj)["theme"] != "dark" || d["settings"].(obj)["separate"] != false {
		t.Errorf("%v", d)
	}
	if _, raw := tv.raw("GET", "/api/tv/state", nil); !strings.Contains(string(raw), "sw-1") || strings.Contains(string(raw), "10.0.0.1") {
		t.Errorf("state: %s", raw)
	}
	tv.want(200, "GET", "/api/tv/status", nil)
	tv.want(401, "GET", "/api/state", nil)

	_, raw := edith.raw("GET", "/api/displays", nil)
	if !strings.Contains(string(raw), `"online":false`) || strings.Contains(string(raw), "token") {
		t.Errorf("%s", raw)
	}
	leave := s.pairings.connected(1)
	if _, raw = edith.raw("GET", "/api/displays", nil); !strings.Contains(string(raw), `"online":true`) {
		t.Errorf("%s", raw)
	}
	leave()
	settings["ips"], settings["separate"] = true, true
	edith.want(200, "PATCH", "/api/displays/1", obj{"name": "Régie", "settings": settings})
	if _, raw := tv.raw("GET", "/api/tv/state", nil); !strings.Contains(string(raw), "10.0.0.1") {
		t.Error("the address is still hidden")
	}
	if d := tv.want(200, "GET", "/api/tv", nil)["display"].(obj); d["settings"].(obj)["separate"] != true {
		t.Errorf("%v", d)
	}
	edith.want(200, "DELETE", "/api/displays/1", nil)
	tv.want(401, "GET", "/api/tv/state", nil)
	if again := tv.want(200, "GET", "/api/tv", nil); again["code"] == "" || again["display"] != nil {
		t.Errorf("revoked: %v", again)
	}
}

func TestPairingLimits(t *testing.T) {
	s, db := newTest(t)
	edith := signIn(t, s, db)[store.Editor]
	body := func(code string) obj {
		return obj{"code": code, "name": "TV", "settings": obj{"theme": "auto", "seconds": 20}}
	}
	for range 5 {
		edith.want(400, "POST", "/api/displays", body("nope"))
	}
	edith.want(429, "POST", "/api/displays", body("nope"))

	for i := range maxPairingsPerAddress {
		if _, _, err := s.pairings.code([]byte(fmt.Sprint(i)), "a"); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := s.pairings.code([]byte("more"), "a"); err == nil {
		t.Error("no limit by address")
	}
	if _, _, err := s.pairings.code([]byte("3"), "a"); err != nil {
		t.Error("a screen already waiting is refused")
	}
	for i := range maxPairings {
		_, _, _ = s.pairings.code([]byte(fmt.Sprint("x", i)), fmt.Sprint(i))
	}
	if len(s.pairings.list) != maxPairings {
		t.Errorf("%d waiting", len(s.pairings.list))
	}
}

func TestLinkRoutes(t *testing.T) {
	s, db := newTest(t)
	clients := signIn(t, s, db)
	admin, edith := clients[store.Administrator], clients[store.Editor]
	admin.want(200, "POST", "/api/events", obj{"name": "LAN"})
	ids := edith.want(201, "POST", "/api/devices/series", obj{"name": "sw-", "type": "switch", "first": 1, "last": 3, "digits": 1})["ids"].([]any)
	links := func() []any { return edith.want(200, "GET", "/api/state", nil)["links"].([]any) }
	end := func(i int, port string) obj { return obj{"deviceId": ids[i], "port": port} }

	edith.want(200, "POST", "/api/links", obj{"links": []obj{{"a": end(1, "Et1"), "b": end(0, "")}}})
	link := links()[0].(obj)
	if link["a"].(obj)["deviceId"] != ids[0] || link["b"].(obj)["port"] != "Et1" || link["origin"] != "manual" {
		t.Errorf("%v", link)
	}
	path := fmt.Sprintf("/api/links/%v", link["id"])
	edith.want(200, "PATCH", path, obj{"a": end(1, "Et1"), "b": end(0, "Et48")})
	if link = links()[0].(obj); link["a"].(obj)["port"] != "Et48" {
		t.Errorf("%v", link)
	}
	op := edith.want(200, "DELETE", path, nil)["operation"]
	edith.want(200, "POST", fmt.Sprintf("/api/operations/%v/undo", op), nil)
	edith.want(404, "DELETE", "/api/links/99", nil)
	admin.want(200, "PUT", fmt.Sprintf("/api/devices/%v/root", ids[0]), obj{"root": true})
	admin.want(200, "PUT", "/api/settings/patience", obj{"minutes": 10})
	admin.want(409, "PUT", "/api/settings/patience", obj{"minutes": 0})
	if st := edith.want(200, "GET", "/api/state", nil); st["patience"] != 10.0 || st["devices"].([]any)[0].(obj)["deployment"].(obj)["root"] != true {
		t.Errorf("%v", st)
	}

	in := obj{"text": "x;y\nsw-1;sw-3\n", "columns": obj{"a": "x", "b": "y"}}
	p := edith.want(200, "POST", "/api/links/import/preview", in)
	if l := p["lines"].([]any)[0].(obj); l["action"] != "add" {
		t.Fatalf("%v", p)
	}
	edith.want(409, "POST", "/api/links/import", in) // without what was shown
	in["check"] = p["check"]
	edith.want(200, "POST", "/api/links/import", in)
	if len(links()) != 2 {
		t.Error("not imported")
	}
}
