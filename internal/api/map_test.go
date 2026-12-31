package api

import (
	"bufio"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Futurolan/futuroplan/internal/store"
)

func (c *client) want(code int, method, path string, body any) obj {
	c.t.Helper()
	got, out := c.do(method, path, body)
	if got != code {
		c.t.Fatalf("%s %s: %d %v, want %d", method, path, got, out, code)
	}
	return out
}

func id(v any) int64 { return int64(v.(float64)) }

// placeAll puts every device on a new plan of the active event: the others are
// not monitored.
func placeAll(t *testing.T, s *server, db *store.Store) {
	t.Helper()
	by := store.Actor{Name: "editor", Role: store.Editor}
	if err := db.AddPlan(t.Context(), by, "Hall", store.PlanSource{Files: "none", FileName: "hall.pdf", Kind: "pdf", Page: 1}); err != nil {
		t.Fatal(err)
	}
	st, err := db.State(t.Context(), 0)
	if err != nil {
		t.Fatal(err)
	}
	for i, d := range st.Devices {
		if _, err := db.PlaceDevice(t.Context(), by, st.EventID, d.ID, nil, &store.Place{PlanID: st.Plans[0].ID, X: float64(i), Y: 1}); err != nil {
			t.Fatal(err)
		}
	}
	s.hub.Changed()
}

func sendFile(c *client, path string) obj {
	c.t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		c.t.Fatal(err)
	}
	req := httptest.NewRequest("POST", "/api/uploads", strings.NewReader(string(data)))
	req.AddCookie(c.cookie)
	rec := httptest.NewRecorder()
	c.h.ServeHTTP(rec, req)
	var out obj
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if rec.Code != 201 {
		c.t.Fatalf("upload: %d %v", rec.Code, out)
	}
	return out
}

func TestPlanFromUploadToTile(t *testing.T) {
	s, db := newTest(t)
	clients := signIn(t, s, db)
	admin, edith, victor := clients[store.Administrator], clients[store.Editor], clients[store.Viewer]
	work, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); s.Plans.Run(work) }()
	defer func() { stop(); <-done }()

	up := sendFile(edith, "../../testdata/plans/halls-v1.pdf")
	page := obj{"upload": up["token"], "fileName": `C:\plans\halls-v1.pdf`, "page": 1, "name": " Halls  1 et 2 "}
	edith.want(409, "POST", "/api/plans", page) // no event yet
	admin.want(200, "POST", "/api/events", obj{"name": "LAN"})
	if code, _ := edith.raw("GET", fmt.Sprintf("/api/uploads/%s/pages/2", up["token"]), nil); code != 200 {
		t.Errorf("thumbnail: %d", code)
	}
	edith.want(200, "POST", "/api/plans", page)
	page["page"] = 3
	edith.want(409, "POST", "/api/plans", page)

	var plan, version obj
	for range 600 {
		plan = victor.want(200, "GET", "/api/state", nil)["plans"].([]any)[0].(obj)
		version = plan["versions"].([]any)[0].(obj)
		if version["status"] != "converting" {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if version["status"] != "ready" || plan["name"] != "Halls 1 et 2" || version["fileName"] != "halls-v1.pdf" || plan["versionId"] != version["id"] {
		t.Fatalf("plan: %v", plan)
	}
	tile := fmt.Sprintf("/api/tiles/%s/dark/5/3/4", version["files"])
	if code, body := victor.raw("GET", tile, nil); code != 200 || !strings.HasPrefix(string(body), "RIFF") {
		t.Errorf("tile: %d", code)
	}
	if code, _ := clients[""].raw("GET", tile, nil); code != 401 {
		t.Errorf("tile without session: %d", code)
	}
	if code, _ := victor.raw("GET", fmt.Sprintf("/api/tiles/%s/dark/5/999/4", version["files"]), nil); code != 404 {
		t.Errorf("missing tile: %d", code)
	}

	// Placement, seen by the other roles, then undone.
	made := edith.want(201, "POST", "/api/devices", obj{"name": "sw-a-001", "type": "switch"})
	device := id(made["ids"].([]any)[0])
	place := obj{"eventId": 1, "from": nil, "to": obj{"planId": plan["id"], "x": 10.123456, "y": 5}}
	victor.want(403, "PUT", fmt.Sprintf("/api/devices/%d/place", device), place)
	op := edith.want(200, "PUT", fmt.Sprintf("/api/devices/%d/place", device), place)["operation"]
	d := victor.want(200, "GET", "/api/state", nil)["devices"].([]any)[0].(obj)["deployment"].(obj)
	if d["x"] != 10.12 || d["placedBy"] != "editor" {
		t.Errorf("deployment: %v", d)
	}
	edith.want(200, "POST", fmt.Sprintf("/api/operations/%v/undo", op), nil)
}

func TestImportRoutes(t *testing.T) {
	s, db := newTest(t)
	edith := signIn(t, s, db)[store.Editor]
	in := obj{"text": "nom,type,ip\nsw-1,switch,10.0.0.1\n"}
	p := edith.want(200, "POST", "/api/import/preview", in)
	if l := p["lines"].([]any)[0].(obj); l["action"] != "add" {
		t.Fatalf("preview: %v", p)
	}
	in["check"] = p["check"]
	edith.want(201, "POST", "/api/devices", obj{"name": "SW-1", "type": "switch"})
	edith.want(409, "POST", "/api/import", in) // no longer what was shown
	in["check"] = edith.want(200, "POST", "/api/import/preview", in)["check"]
	edith.want(200, "POST", "/api/import", in)
	edith.want(409, "POST", "/api/import/preview", obj{"text": "nom\n"})
}

func TestLive(t *testing.T) {
	s, db := newTest(t)
	clients := signIn(t, s, db)
	srv := httptest.NewUnstartedServer(s.handler())
	srv.Config.ReadTimeout = 300 * time.Millisecond // must not cut the stream
	srv.Start()
	defer srv.Close()
	req, _ := http.NewRequest("GET", srv.URL+"/api/live", nil)
	req.AddCookie(clients[store.Viewer].cookie)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	lines := bufio.NewReader(res.Body)
	next := func() string {
		t.Helper()
		line, err := lines.ReadString('\n')
		if err != nil {
			t.Fatal(err)
		}
		_, _ = lines.ReadString('\n')
		return line
	}
	first := next()
	time.Sleep(500 * time.Millisecond)
	clients[store.Administrator].want(200, "POST", "/api/events", obj{"name": "LAN"})
	if second := next(); second <= first || !strings.HasPrefix(second, "data: ") {
		t.Errorf("%q then %q", first, second)
	}
	s.hub.close()
	if _, err := lines.ReadString('\n'); err == nil {
		t.Error("the stream goes on after the stop")
	}
}

func TestStateIsCompressed(t *testing.T) {
	s, db := newTest(t)
	c := signIn(t, s, db)[store.Viewer]
	c.header = map[string]string{"Accept-Encoding": "gzip, br"}
	_, raw := c.raw("GET", "/api/state", nil)
	z, err := gzip.NewReader(strings.NewReader(string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	var out obj
	if err := json.NewDecoder(z).Decode(&out); err != nil || out["revision"] == nil || len(out["roles"].([]any)) != 5 {
		t.Errorf("state: %v %v", out, err)
	}
}

func TestEmbeddedFieldNames(t *testing.T) {
	s, db := newTest(t)
	c := signIn(t, s, db)[store.Editor]
	made := c.want(201, "POST", "/api/devices/series", obj{"name": "TV-", "type": "tv", "first": 1, "last": 3, "digits": 3, "model": "QE55"})
	ids := made["ids"].([]any)
	if len(ids) != 3 {
		t.Fatalf("series: %v", made)
	}
	c.want(200, "PATCH", fmt.Sprintf("/api/devices/%v", ids[0]), obj{"name": "TV-001", "type": "tv", "mac": "AABB.CCDD.EEFF", "ip": "10.0.0.9", "eventIp": nil})
	c.want(200, "POST", "/api/devices/bulk", obj{"action": "role", "ids": ids, "roleId": 5})
	d := c.want(200, "GET", "/api/state", nil)["devices"].([]any)[0].(obj)
	if d["mac"] != "aa:bb:cc:dd:ee:ff" || d["roleId"] != 5.0 || d["model"] != "" || d["deployment"] != nil {
		t.Errorf("device: %v", d)
	}
	if code, body := c.raw("GET", fmt.Sprintf("/api/devices/%v/history", ids[0]), nil); code != 200 || strings.Count(string(body), `"label"`) != 3 {
		t.Errorf("history: %s", body)
	}
}

func TestProductionPeriod(t *testing.T) {
	s, db := newTest(t)
	c := signIn(t, s, db)[store.Administrator]
	event := func() obj { return c.want(200, "GET", "/api/state", nil)["events"].([]any)[0].(obj) }
	c.want(200, "POST", "/api/events", obj{"name": "LAN", "productionStart": "2028-03-25T10:00", "productionEnd": "2028-03-27T16:00"})
	// The clocks change on the night of the 27th: UTC+1, then UTC+2.
	if e := event(); e["name"] != "LAN" || e["productionStart"] != "2028-03-25T09:00:00Z" || e["productionEnd"] != "2028-03-27T14:00:00Z" {
		t.Errorf("event: %v", e)
	}
	for _, p := range [][2]string{
		{"2028-03-25T10:00", ""},
		{"2028-03-26T02:30", "2028-03-27T16:00"}, // does not exist
		{"2028-03-27T16:00", "2028-03-25T10:00"},
		{"soon", "later"},
	} {
		c.want(400, "PATCH", "/api/events/1", obj{"name": "LAN", "productionStart": p[0], "productionEnd": p[1]})
	}
	c.want(200, "PATCH", "/api/events/1", obj{"name": "LAN 2030"})
	if e := event(); e["name"] != "LAN 2030" || e["productionStart"] != nil {
		t.Errorf("without a period: %v", e)
	}
	c.want(409, "POST", "/api/devices?event=x", obj{"name": "sw-1", "type": "switch"})
}
