package collector

import (
	"context"
	"errors"
	"net/netip"
	"sync"
	"testing"
	"time"
)

// The whole 127.0.0.0/8 network answers on Linux: these are real pings.
func TestRealPings(t *testing.T) {
	p := NewICMP()
	var wg sync.WaitGroup
	for i := range 200 {
		wg.Go(func() {
			d, err := p.Ping(context.Background(), netip.AddrFrom4([4]byte{127, 9, 9, byte(i + 1)}), 2*time.Second)
			if err != nil || d <= 0 || d > time.Second {
				t.Errorf("%d: %v %v", i, d, err)
			}
		})
	}
	wg.Wait()
	if n := len(p.v4.waiting); n != 0 {
		t.Errorf("%d pings still waiting", n)
	}
	if _, err := p.Ping(context.Background(), netip.MustParseAddr("::1"), 2*time.Second); err != nil && errors.Is(err, ErrSilent) {
		t.Errorf("IPv6: %v", err)
	}
}

func TestSocketIsOpenedAgain(t *testing.T) {
	p := NewICMP()
	to := netip.MustParseAddr("127.0.0.1")
	if _, err := p.Ping(context.Background(), to, time.Second); err != nil {
		t.Fatal(err)
	}
	p.v4.mu.Lock()
	_ = p.v4.conn.Close()
	p.v4.mu.Unlock()
	for range 50 {
		if _, err := p.Ping(context.Background(), to, time.Second); err == nil {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Error("no answer after the socket was closed")
}

func TestImpossiblePingIsNotSilence(t *testing.T) {
	_, err := NewICMP().Ping(context.Background(), netip.MustParseAddr("255.255.255.255"), time.Second)
	if err == nil || errors.Is(err, ErrSilent) || explain(err) == "" {
		t.Errorf("got %v", err)
	}
}
