package api

import (
	"context"
	"errors"
	"fmt"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"

	"github.com/Futurolan/futuroplan/internal/collector"
	"github.com/Futurolan/futuroplan/internal/store"
)

const secret = "do-not-tell"

// speaker is a device that answers by SNMP, and sees sw-b on its port 7.
type speaker struct{}

func (speaker) values() map[string]collector.Value {
	text := func(s string) collector.Value { return collector.Value{Text: []byte(s)} }
	const remote = "1.0.8802.1.1.2.1.4.1.1"
	return map[string]collector.Value{
		"1.3.6.1.2.1.1.1.0": text("a switch"), "1.3.6.1.2.1.1.3.0": {Number: 100}, "1.3.6.1.2.1.1.5.0": text("sw-a"),
		"1.3.6.1.2.1.17.1.1.0":   text("\x02\x00\x00\x00\x00\x0a"),
		"1.0.8802.1.1.2.1.3.1.0": {Number: 7}, "1.0.8802.1.1.2.1.3.2.0": text("x"),
		"1.0.8802.1.1.2.1.3.7.1.2.7": {Number: 5}, "1.0.8802.1.1.2.1.3.7.1.3.7": text("Ethernet7"),
		remote + ".6.0.7.1": {Number: 5}, remote + ".7.0.7.1": text("Ethernet1"), remote + ".9.0.7.1": text("sw-b"),
	}
}

func (s speaker) Get(oids ...string) (out []collector.Value, _ error) {
	for _, o := range oids {
		if v, ok := s.values()[o]; ok {
			v.OID = o
			out = append(out, v)
		}
	}
	return out, nil
}

func (s speaker) Walk(root string) (out []collector.Value, _ error) {
	for o, v := range s.values() {
		if strings.HasPrefix(o, root+".") {
			v.OID = o
			out = append(out, v)
		}
	}
	return out, nil
}

func (speaker) Close() {}

func TestSNMP(t *testing.T) {
	s, db := newTest(t)
	s.Surveyor = collector.NewSurveyor(db, func(_ context.Context, to netip.Addr, community string) (collector.Session, error) {
		if community != secret {
			return nil, errors.New("timeout with " + community)
		}
		if to != netip.MustParseAddr("10.0.0.1") {
			return nil, errors.New("timeout")
		}
		return speaker{}, nil
	}, func(int64) bool { return true }, func(*collector.Traffic) {})
	s.hub.changed = s.Surveyor.Refresh
	s.Surveyor.Found = s.followLLDP
	clients := signIn(t, s, db)
	admin, edith, victor := clients[store.Administrator], clients[store.Editor], clients[store.Viewer]
	admin.want(200, "POST", "/api/events", obj{"name": "LAN"})
	for i, name := range []string{"sw-a", "sw-b"} {
		edith.want(201, "POST", "/api/devices", obj{"name": name, "type": "switch", "ip": fmt.Sprintf("10.0.0.%d", i+1)})
	}
	placeAll(t, s, db)
	edith.want(409, "POST", "/api/devices/1/snmp-test", obj{}) // no community
	edith.want(403, "PUT", "/api/settings/snmp", obj{"community": secret})
	admin.want(200, "PUT", "/api/settings/snmp", obj{"community": secret})
	edith.want(200, "PUT", "/api/devices/2/community", obj{"community": "wrong-secret"})

	if out := edith.want(200, "POST", "/api/devices/1/snmp-test", obj{}); out["name"] != "sw-a" {
		t.Errorf("%v", out)
	}
	if out := edith.want(409, "POST", "/api/devices/1/snmp-test", obj{"community": "typed-secret"}); strings.Contains(fmt.Sprint(out), "secret") {
		t.Errorf("%v", out)
	}
	background(t, s.Surveyor.Run)
	var found obj
	eventually(t, "discovery", func() bool {
		found = edith.want(200, "GET", "/api/discovery", nil)
		return len(found["fields"].([]any)) == 1 && len(found["failing"].([]any)) == 1
	})
	// The link is there on its own. Deleted, it is only offered.
	var created []any
	eventually(t, "link", func() bool {
		created = victor.want(200, "GET", "/api/state", nil)["links"].([]any)
		return len(created) == 1
	})
	if l := created[0].(obj); l["origin"] != "lldp" || len(found["links"].([]any)) != 0 {
		t.Errorf("%v %v", l, found)
	}
	edith.want(200, "DELETE", fmt.Sprintf("/api/links/%v", created[0].(obj)["id"]), nil)
	s.followLLDP(t.Context())
	if found = edith.want(200, "GET", "/api/discovery", nil); len(found["refused"].([]any)) != 1 || len(victor.want(200, "GET", "/api/state", nil)["links"].([]any)) != 0 {
		t.Errorf("%v", found)
	}
	victor.want(403, "GET", "/api/discovery", nil)
	if d := victor.want(200, "GET", "/api/devices/1/monitoring", nil)["snmp"].(obj); d["reading"].(obj)["name"] != "sw-a" {
		t.Errorf("%v", d)
	}
	keys := func(name string) (out []any) {
		for _, x := range found[name].([]any) {
			out = append(out, x.(obj)["key"])
		}
		return out
	}

	// From the online instance: the same page, but never a community.
	remote, remoteDB := newOnline(t)
	web := httptest.NewServer(remote.handler())
	t.Cleanup(web.Close)
	t.Cleanup(remote.hub.close)
	background(t, s.link.Run)
	key, err := remoteDB.LinkKey(false)
	if err != nil {
		t.Fatal(err)
	}
	admin.want(200, "PUT", "/api/online", obj{"url": web.URL, "key": key})
	eventually(t, "link", func() bool { return admin.want(200, "GET", "/api/online", nil)["connected"] == true })
	online, boss := signInAs(t, remote, store.Editor), signInAs(t, remote, store.Administrator)
	boss.want(409, "PUT", "/api/settings/snmp", obj{"community": "x"})
	online.want(409, "PUT", "/api/devices/1/community", obj{"community": "x"})
	online.want(409, "POST", "/api/devices/1/snmp-test", obj{})
	if d := online.want(200, "GET", "/api/devices/1/monitoring", nil)["snmp"].(obj); d["reading"].(obj)["name"] != "sw-a" {
		t.Errorf("%v", d)
	}
	online.want(200, "POST", "/api/discovery/scan", obj{})
	signInAs(t, remote, store.Viewer).want(200, "GET", "/api/links/1/traffic?period=week", nil)
	out := online.want(200, "POST", "/api/discovery/accept", obj{"links": append(keys("refused"), "gone"), "fields": keys("fields")})
	if out["skipped"] != 1.0 {
		t.Errorf("%v", out)
	}
	state := online.want(200, "GET", "/api/state", nil)
	links := state["links"].([]any)
	if len(links) != 1 || links[0].(obj)["origin"] != "lldp" {
		t.Errorf("%v", links)
	}
	online.want(409, "POST", "/api/discovery/accept", obj{"links": keys("refused")})
	if c, err := remoteDB.Community(context.Background(), 1); err != nil || c != "" {
		t.Errorf("the online instance has a community: %v", err)
	}
	for name, c := range map[string]*client{"local": admin, "online": boss} {
		for _, path := range []string{"/api/state", "/api/session", "/api/status", "/api/operations", "/api/devices/2/history", "/api/devices/2/monitoring", "/api/discovery"} {
			if _, body := c.raw("GET", path, nil); strings.Contains(string(body), "secret") || strings.Contains(string(body), secret) {
				t.Errorf("%s: a secret in %s", name, path)
			}
		}
	}
}
