package store

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Futurolan/futuroplan/internal/inventory"
	"github.com/Futurolan/futuroplan/migrations"
)

func TestCommunities(t *testing.T) {
	w := newWorld(t)
	a, b := w.ids[0], w.ids[1]
	if s := ok[Survey](t)(w.Survey(ctx)); len(s.Targets) != 0 {
		t.Errorf("%+v", s.Targets)
	}
	must(t, w.SetDefaultCommunity(ctx, "common-secret"))
	must(t, w.SetCommunity(ctx, a, "own-secret"))
	if err := w.SetCommunity(ctx, 999, "x"); !errors.Is(err, ErrNotFound) {
		t.Error(err)
	}
	refused(t, w.SetCommunity(ctx, a, "with space"))
	refused(t, w.SetDefaultCommunity(ctx, strings.Repeat("x", 101)))
	if x := ok[string](t)(w.Community(ctx, a)); x != "own-secret" {
		t.Error("not the community of the device")
	}
	if x := ok[string](t)(w.Community(ctx, b)); x != "common-secret" {
		t.Error("not the default community")
	}
	if !w.device(a).OwnCommunity || w.device(b).OwnCommunity {
		t.Error("the interface does not know which device has its own")
	}

	// Nowhere in clear: neither the database, nor its copies, nor the history.
	must(t, w.Backup(ctx, BackupAuto))
	must(t, filepath.WalkDir(w.dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		if bytes.Contains(data, []byte("common-secret")) || bytes.Contains(data, []byte("own-secret")) {
			t.Errorf("a secret in %s", path)
		}
		return err
	}))
	// Encrypted for one device, a community is worth nothing for another one.
	_, err := w.write.ExecContext(ctx, "INSERT INTO snmp_community SELECT ?, value FROM snmp_community WHERE device_id = ?", b, a)
	must(t, err)
	if x := ok[string](t)(w.Community(ctx, b)); x != "common-secret" {
		t.Error("the community of another device is accepted")
	}
	must(t, w.SetCommunity(ctx, b, ""))

	// Without the key, everything goes on and the interface asks for them again.
	must(t, os.Remove(filepath.Join(w.dir, secretKeyFile)))
	if s := ok[Survey](t)(w.Survey(ctx)); len(s.Targets) != 0 || len(s.Devices) == 0 {
		t.Errorf("%+v", s.Targets)
	}
	if !w.state().SNMP.Lost {
		t.Error("the loss is not told")
	}
	must(t, w.SetDefaultCommunity(ctx, "again"))
	must(t, w.SetCommunity(ctx, a, ""))
	if s := w.state().SNMP; s.Lost || !s.Default {
		t.Errorf("%+v", s)
	}
	must(t, w.SetDefaultCommunity(ctx, ""))
	if s := w.state().SNMP; s.Default {
		t.Errorf("%+v", s)
	}
}

func TestAcceptDiscovery(t *testing.T) {
	w := newWorld(t)
	a, b, c := w.ids[0], w.ids[1], w.ids[2]
	w.link(cable(a, "", b, ""))
	typed := w.state().Links[0]
	mac := w.device(a).MAC
	var seen int
	op := ok[int64](t)(w.AcceptDiscovery(ctx, edith, func(k inventory.Network) ([]inventory.ProposedLink, []inventory.ProposedField) {
		seen = len(k.Links)
		return []inventory.ProposedLink{{LinkID: typed.ID, Cable: cable(a, "1", b, "2")}, {Cable: cable(a, "3", c, "4")}},
			[]inventory.ProposedField{{DeviceID: b, Field: "model", Value: "5200TX-new"}, {DeviceID: c, Field: "mac", Value: "02:00:00:00:00:77"}}
	}))
	if seen != 1 {
		t.Error("the choice was not made on the current links")
	}
	w.wantCables(cable(a, "1", b, "2"), cable(a, "3", c, "4"))
	links := w.state().Links
	if links[0].Origin != typed.Origin || links[1].Origin != inventory.OriginLLDP {
		t.Errorf("%+v", links)
	}
	if w.device(c).MAC != "02:00:00:00:00:77" {
		t.Error("the inventory is not completed")
	}
	ok[int](t)(w.Undo(ctx, edith, op))
	w.wantCables(cable(a, "", b, ""))
	if w.device(c).MAC == "02:00:00:00:00:77" || w.device(a).MAC != mac {
		t.Error("not undone")
	}
	_, err := w.AcceptDiscovery(ctx, edith, func(inventory.Network) ([]inventory.ProposedLink, []inventory.ProposedField) {
		return nil, nil
	})
	refused(t, err)
}

// A link that someone deletes, or whose creation is undone, is not created again.
func TestFollowLLDP(t *testing.T) {
	w := newWorld(t)
	w.put(w.ids[:3]...)
	a, b, c := w.ids[0], w.ids[1], w.ids[2]
	seen := cable(a, "1", b, "2")
	follow := func() int64 {
		return ok[int64](t)(w.FollowLLDP(ctx, func(k inventory.Network) (out []inventory.ProposedLink) {
			if slices.ContainsFunc(k.Links, func(l inventory.Link) bool { return l.Cable == seen }) || slices.Contains(k.Refused, seen) {
				return nil
			}
			return []inventory.ProposedLink{{Cable: seen, Auto: true}}
		}))
	}
	refusedNow := func() int { return len(ok[inventory.Network](t)(w.DiscoveryKnowledge(ctx)).Refused) }
	op := follow()
	l := w.state().Links
	if op == 0 || len(l) != 1 || l[0].Origin != inventory.OriginLLDP || follow() != 0 {
		t.Fatalf("%d %+v", op, l)
	}
	if o := ok[[]Operation](t)(w.Operations(ctx, 0, Editor))[0]; o.Username != "LLDP" || !strings.HasPrefix(o.Label, "Lien vu par LLDP : ") || !o.CanUndo {
		t.Errorf("%+v", o)
	}
	ok[int](t)(w.Undo(ctx, edith, op))
	if follow() != 0 || refusedNow() != 1 {
		t.Error("undone, then created again")
	}
	// Typed, it is wanted again.
	w.link(seen)
	if refusedNow() != 0 {
		t.Error("still refused")
	}
	id := w.state().Links[0].ID
	op = ok[int64](t)(w.DeleteLink(ctx, edith, id, false))
	if follow() != 0 || refusedNow() != 1 {
		t.Error("deleted, then created again")
	}
	ok[int](t)(w.Undo(ctx, edith, op))
	if len(w.state().Links) != 1 || refusedNow() != 0 {
		t.Error("not undone")
	}
	// The cable is known to be elsewhere: it may come back.
	ok[int64](t)(w.DeleteLink(ctx, edith, id, true))
	if follow() == 0 {
		t.Error("not created")
	}
	// Changed by someone, it is theirs. And a second cable needs its ports.
	id = w.state().Links[0].ID
	ok[int64](t)(w.SetLinkPorts(ctx, edith, id, cable(a, "1", b, "9")))
	if l := w.state().Links; l[0].Origin != inventory.OriginManual {
		t.Errorf("%+v", l)
	}
	_, err := w.AddLinks(ctx, edith, []inventory.Cable{cable(a, "", b, "")})
	refused(t, err)
	// Accepting a deleted link lifts the refusal.
	ok[int64](t)(w.DeleteLink(ctx, edith, id, false))
	ok[int64](t)(w.AcceptDiscovery(ctx, edith, func(inventory.Network) ([]inventory.ProposedLink, []inventory.ProposedField) {
		return []inventory.ProposedLink{{Cable: cable(a, "1", b, "9")}, {Cable: cable(a, "3", c, "")}}, nil
	}))
	if refusedNow() != 0 || len(w.state().Links) != 2 {
		t.Error("not accepted")
	}
	// Undoing a replacement refuses nothing.
	op = ok[int64](t)(w.ReplaceDevice(ctx, edith, b, w.ids[3], "", true))
	if l := w.state().Links; !slices.ContainsFunc(l, func(l inventory.Link) bool { return l.Origin == inventory.OriginLLDP && l.B.DeviceID == w.ids[3] }) {
		t.Errorf("%+v", l)
	}
	ok[int](t)(w.Undo(ctx, edith, op))
	if refusedNow() != 0 {
		t.Error("refused by the undo of a replacement")
	}
}

func TestTraffic(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	at := time.Now().Truncate(time.Hour)
	must(t, s.RecordTraffic(ctx, []TrafficSample{
		{LinkID: 1, At: at.Add(-8 * 24 * time.Hour), AB: 1}, {LinkID: 1, At: at.Add(-10 * time.Minute), AB: 100, BA: 10, PeakAB: 300, PeakBA: 30},
		{LinkID: 1, At: at.Add(-5 * time.Minute), AB: 200, BA: 20, PeakAB: 250, PeakBA: 40}, {LinkID: 2, At: at, AB: 5},
	}))
	must(t, s.RecordTraffic(ctx, nil)) // forgets the oldest
	list := ok[[]TrafficSample](t)(s.Traffic(ctx, 1, at.Add(-30*24*time.Hour), 30*time.Minute))
	if len(list) != 1 || list[0].AB != 150 || list[0].PeakAB != 300 || list[0].PeakBA != 40 {
		t.Errorf("%+v", list)
	}
	must(t, s.Close())
	// Damaged, it starts again from nothing and prevents nothing.
	must(t, os.WriteFile(filepath.Join(dir, trafficName), bytes.Repeat([]byte("garbage "), 2000), 0o600))
	s = open(t, dir)
	if list := ok[[]TrafficSample](t)(s.Traffic(ctx, 1, at.Add(-time.Hour), time.Minute)); len(list) != 0 {
		t.Errorf("%+v", list)
	}
	must(t, s.RecordTraffic(ctx, []TrafficSample{{LinkID: 1, At: at, AB: 1}}))
}

// The online instance refuses data from a newer schema. ReplicaSchema only
// follows the migrations that change what it receives.
func TestReplicaSchema(t *testing.T) {
	files := ok[[]string](t)(fs.Glob(migrations.FS, "*.sql"))
	for _, f := range files[ReplicaSchema:] {
		text := regexp.MustCompile(`--.*`).ReplaceAllString(string(ok[[]byte](t)(fs.ReadFile(migrations.FS, f))), "")
		for _, table := range replicaTables {
			if regexp.MustCompile(`(?i)(TABLE|INTO|UPDATE|INDEX \w+ ON|DELETE FROM)\s+"?` + table.name + `"?\b`).MatchString(text) {
				t.Errorf("%s changes %s: ReplicaSchema must follow", f, table.name)
			}
		}
	}
}
