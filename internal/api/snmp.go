package api

import (
	"context"
	"log/slog"
	"net/http"
	"net/netip"
	"slices"
	"time"

	"github.com/Futurolan/futuroplan/internal/inventory"
)

// The communities only go in, never out: the interface knows whether there is
// one, not which one.

func (s *server) setDefaultCommunity(w http.ResponseWriter, r *http.Request) error {
	var in struct{ Community string }
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	return s.changed(w, 0, s.Store.SetDefaultCommunity(r.Context(), in.Community))
}

func (s *server) setCommunity(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	var in struct{ Community string }
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	return s.changed(w, 0, s.Store.SetCommunity(r.Context(), id, in.Community))
}

// testSNMP asks a device its name, with the community being typed, or with the
// stored one when it is empty.
func (s *server) testSNMP(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	var in struct{ Community string }
	if err := readJSON(w, r, &in); err != nil {
		return err
	}
	st, err := s.Store.State(r.Context(), eventParam(r))
	if err != nil {
		return err
	}
	var address netip.Addr
	for _, d := range st.Devices {
		if d.ID != id {
			continue
		}
		ip := d.IP
		if d.Deployment != nil {
			ip = d.Deployment.IP
		}
		address, _ = netip.ParseAddr(ip)
	}
	if !address.IsValid() {
		return inventory.Refuse("Sans adresse IP, il ne peut pas être interrogé.")
	}
	if in.Community == "" {
		if in.Community, err = s.Store.Community(r.Context(), id); err != nil {
			return err
		}
	}
	if in.Community == "" {
		return inventory.Refuse("Aucune communauté SNMP n'est réglée.")
	}
	answer, err := s.Surveyor.Test(r.Context(), address, in.Community)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, answer)
	return nil
}

func (s *server) getDiscovery(w http.ResponseWriter, r *http.Request) error {
	k, err := s.Store.DiscoveryKnowledge(r.Context())
	if err != nil {
		return err
	}
	d := s.Surveyor.Discover(k)
	// Those are about to be stored: nobody has to accept them.
	d.Links = slices.DeleteFunc(d.Links, func(l inventory.ProposedLink) bool { return l.Auto })
	writeJSON(w, http.StatusOK, d)
	return nil
}

// followLLDP creates the links that LLDP shows, on its own.
func (s *server) followLLDP(ctx context.Context) {
	op, err := s.Store.FollowLLDP(ctx, func(k inventory.Network) []inventory.ProposedLink {
		return slices.DeleteFunc(s.Surveyor.Discover(k).Links, func(l inventory.ProposedLink) bool { return !l.Auto })
	})
	if err != nil && ctx.Err() == nil {
		slog.Error("store the links seen by LLDP", "error", err) // tried again after the next reading
	}
	if op != 0 {
		s.hub.Changed()
	}
}

func (s *server) scan(w http.ResponseWriter, _ *http.Request) error {
	s.Surveyor.ReadAll()
	writeJSON(w, http.StatusOK, struct{}{})
	return nil
}

// acceptDiscovery applies the proposals chosen, among those that still hold.
func (s *server) acceptDiscovery(w http.ResponseWriter, r *http.Request) error {
	var in struct{ Links, Fields []string }
	if err := readLargeJSON(w, r, &in, 1<<20); err != nil {
		return err
	}
	chosen := func(list []string) map[string]bool {
		out := map[string]bool{}
		for _, k := range list {
			out[k] = true
		}
		return out
	}
	links, fields := chosen(in.Links), chosen(in.Fields)
	if len(links)+len(fields) == 0 {
		return badRequest("Rien n'est sélectionné.")
	}
	done := 0
	by := actor(r)
	by.Event = 0 // only the active event is read
	op, err := s.Store.AcceptDiscovery(r.Context(), by, func(k inventory.Network) (l []inventory.ProposedLink, f []inventory.ProposedField) {
		d := s.Surveyor.Discover(k)
		for _, v := range append(d.Links, d.Refused...) {
			if links[v.Key] {
				l = append(l, v)
			}
		}
		for _, v := range d.Fields {
			if fields[v.Key] {
				f = append(f, v)
			}
		}
		done = len(l) + len(f)
		return l, f
	})
	if err != nil {
		return err
	}
	s.hub.Changed()
	writeJSON(w, http.StatusOK, map[string]int64{"operation": op, "skipped": int64(len(links) + len(fields) - done)})
	return nil
}

// linkTraffic returns the history of the traffic of a link.
func (s *server) linkTraffic(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	period, step := 24*time.Hour, 5*time.Minute
	if r.URL.Query().Get("period") == "week" {
		period, step = 7*24*time.Hour, 30*time.Minute
	}
	now := s.now()
	points, err := s.Store.Traffic(r.Context(), id, now.Add(-period), step)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"from": now.Add(-period).UTC(), "to": now.UTC(), "step": int(step.Seconds()), "points": points})
	return nil
}
