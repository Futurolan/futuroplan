package api

import (
	"context"
	"fmt"
	"net/netip"
	"sync"
	"testing"
	"time"

	"github.com/Futurolan/futuroplan/internal/collector"
	"github.com/Futurolan/futuroplan/internal/store"
)

type network struct {
	mu     sync.Mutex
	silent bool
}

func (n *network) Ping(context.Context, netip.Addr, time.Duration) (time.Duration, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.silent {
		return 0, collector.ErrSilent
	}
	return time.Millisecond, nil
}

func TestMonitoring(t *testing.T) {
	s, db := newTest(t)
	fake := &network{}
	s.Pinger = fake
	s.Monitor = collector.New(db, fake, s.hub.wake)
	s.hub.changed = s.Monitor.Refresh
	clients := signIn(t, s, db)
	admin, edith, victor := clients[store.Administrator], clients[store.Editor], clients[store.Viewer]
	work, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); s.Monitor.Run(work) }()
	defer func() { stop(); <-done }()

	admin.want(200, "POST", "/api/events", obj{"name": "LAN"})
	admin.want(200, "PUT", "/api/settings/monitoring", obj{"interval": 2, "failures": 1, "successes": 1})
	admin.want(409, "PUT", "/api/settings/monitoring", obj{"interval": 0, "failures": 1, "successes": 1})
	made := edith.want(201, "POST", "/api/devices", obj{"name": "sw-a-001", "type": "switch", "ip": "10.0.0.1"})
	placeAll(t, s, db)
	device := id(made["ids"].([]any)[0])
	becomes := func(want string) obj {
		t.Helper()
		var d obj
		for range 100 {
			st := victor.want(200, "GET", "/api/status", nil)
			if st["now"] == nil || st["revision"] == nil {
				t.Fatalf("status: %v", st)
			}
			if d, _ = st["devices"].(obj)[fmt.Sprint(device)].(obj); d != nil && d["state"] == want {
				return d
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatalf("state: %v, want %s", d, want)
		return nil
	}
	if d := becomes("up"); d["since"] == nil || d["seen"] != true {
		t.Errorf("%v", d)
	}
	fake.mu.Lock()
	fake.silent = true
	fake.mu.Unlock()
	becomes("down")
	if m := victor.want(200, "GET", fmt.Sprintf("/api/devices/%d/monitoring", device), nil); m["checkedAt"] == nil || m["latency"] != nil {
		t.Errorf("%v", m)
	}
	edith.want(200, "POST", "/api/devices/bulk", obj{"action": "maintenance", "ids": []int64{device}})
	becomes("maintenance")
	edith.want(200, "PUT", fmt.Sprintf("/api/devices/%d/rules", device), obj{"interval": 60})
	edith.want(200, "PUT", "/api/events/1/mode", obj{"mode": "live"})
	edith.want(400, "PUT", "/api/events/1/mode", obj{"mode": "party"})
}
