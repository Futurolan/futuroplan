package store

import (
	"strings"
	"testing"
	"time"

	"github.com/Futurolan/futuroplan/internal/inventory"
	"github.com/Futurolan/futuroplan/internal/state"
)

func cable(a int64, pa string, b int64, pb string) inventory.Cable {
	return inventory.Cable{A: inventory.End{DeviceID: a, Port: pa}, B: inventory.End{DeviceID: b, Port: pb}}
}

func (w *world) link(list ...inventory.Cable) int64 {
	w.Helper()
	return ok[int64](w.T)(w.AddLinks(ctx, edith, list))
}

func (w *world) cables() []inventory.Cable {
	w.Helper()
	var out []inventory.Cable
	for _, l := range w.state().Links {
		out = append(out, l.Cable)
	}
	return out
}

func (w *world) wantCables(want ...inventory.Cable) {
	w.Helper()
	got := w.cables()
	same := len(got) == len(want)
	for i := range got {
		same = same && got[i] == want[i]
	}
	if !same {
		w.Errorf("links: %+v, want %+v", got, want)
	}
}

func TestLinks(t *testing.T) {
	w := newWorld(t)
	a, b, c, d := w.ids[0], w.ids[1], w.ids[2], w.ids[3]
	op := w.link(cable(b, "Et2", a, "Et1"))
	w.wantCables(cable(a, "Et1", b, "Et2"))
	for _, wrong := range []inventory.Cable{cable(a, "et1", b, "ET2"), cable(a, "", a, ""), cable(a, "", 999, "")} {
		_, err := w.AddLinks(ctx, edith, []inventory.Cable{wrong})
		refused(t, err)
	}
	// Several at once: those already linked are left alone.
	w.link(cable(b, "", a, ""), cable(c, "", a, ""), cable(d, "", a, ""))
	w.wantCables(cable(a, "Et1", b, "Et2"), cable(a, "", c, ""), cable(a, "", d, ""))

	second := w.state().Links[1].ID
	ports := ok[int64](t)(w.SetLinkPorts(ctx, edith, second, cable(c, "48", a, "3")))
	if got := w.cables()[1]; got != cable(a, "3", c, "48") {
		t.Errorf("%+v", got)
	}
	_, err := w.SetLinkPorts(ctx, edith, second, cable(d, "", a, ""))
	refused(t, err)
	ok[int](t)(w.Undo(ctx, edith, ports))
	removed := ok[int64](t)(w.DeleteLink(ctx, edith, second, false))
	if len(w.cables()) != 2 {
		t.Error("not deleted")
	}
	ok[int](t)(w.Undo(ctx, edith, removed))
	ok[int](t)(w.Undo(ctx, edith, op))
	w.wantCables(cable(a, "", c, ""), cable(a, "", d, ""))

	// Both devices tell the story.
	for _, id := range []int64{a, c} {
		found := false
		for _, o := range ok[[]Operation](t)(w.Operations(ctx, id, Editor)) {
			found = found || strings.HasPrefix(o.Label, "Lien supprimé")
		}
		if !found {
			t.Errorf("not in the history of %d", id)
		}
	}
}

func (w *world) root(id int64) bool {
	d := w.device(id).Deployment
	return d != nil && d.Root
}

func TestServerHasOneCable(t *testing.T) {
	w := newWorld(t)
	a, b := w.ids[0], w.ids[1]
	ok[int64](t)(w.SetRoot(ctx, admin, a, true))
	ok[int64](t)(w.SetRoot(ctx, admin, a, true))
	_, err := w.SetRoot(ctx, admin, b, true)
	refused(t, err)
	if !w.root(a) || w.root(b) {
		t.Error("the refusal changed something")
	}
	ok[int64](t)(w.SetRoot(ctx, admin, a, false))
	ok[int64](t)(w.SetRoot(ctx, admin, b, true))
	if w.root(a) || !w.root(b) {
		t.Error("the server did not move")
	}
}

func TestLinksFollowTheDevices(t *testing.T) {
	w := newWorld(t)
	w.put(w.ids[:3]...)
	a, b, c, d := w.ids[0], w.ids[1], w.ids[2], w.ids[3]
	w.link(cable(a, "1", b, "2"))
	w.link(cable(b, "3", c, "4"))
	ok[int64](t)(w.SetRoot(ctx, admin, b, true))
	before := []inventory.Cable{cable(a, "1", b, "2"), cable(b, "3", c, "4")}

	// Removed from its plan, it is still cabled. Archived, it is not.
	ok[int](t)(w.Undo(ctx, edith, ok[int64](t)(w.Bulk(ctx, edith, BulkWithdraw, []int64{b}, 0))))
	w.wantCables(before...)
	gone := ok[int64](t)(w.Bulk(ctx, edith, BulkArchive, []int64{b}, 0))
	w.wantCables()
	if skipped := ok[int](t)(w.Undo(ctx, edith, gone)); skipped != 0 || !w.device(b).Deployment.Root {
		t.Errorf("%d skipped, root %v", skipped, w.device(b).Deployment.Root)
	}
	w.wantCables(before...)

	// The new device takes the links and the place next to the server.
	replaced := ok[int64](t)(w.ReplaceDevice(ctx, edith, b, d, "", true))
	w.wantCables(cable(a, "1", d, "2"), cable(c, "4", d, "3"))
	if !w.device(d).Deployment.Root {
		t.Error("the root was lost")
	}
	if skipped := ok[int](t)(w.Undo(ctx, edith, replaced)); skipped != 0 {
		t.Errorf("%d skipped", skipped)
	}
	w.wantCables(before...)
	if w.device(d).Deployment.Root || !w.device(b).Deployment.Root {
		t.Error("the root is not back")
	}

	// The same with a device that joins the event for that.
	ids, _, err := w.CreateDevices(ctx, edith, []inventory.Fields{{Name: "sw-spare", Type: "switch", IP: "10.0.0.99"}})
	must(t, err)
	replaced = ok[int64](t)(w.ReplaceDevice(ctx, edith, a, ids[0], "", false))
	if skipped := ok[int](t)(w.Undo(ctx, edith, replaced)); skipped != 0 || w.device(ids[0]).InUse() {
		t.Errorf("%d skipped", skipped)
	}

	// A spare can be linked before it is placed.
	w.link(cable(ids[0], "", a, ""))
	if len(w.cables()) != 3 || w.target(ids[0]) != nil {
		t.Error("link of a spare")
	}

	// The next edition.
	must(t, w.CreateEvent(ctx, NewEvent{Name: "Next", From: w.event, Links: true}))
	must(t, w.CreateEvent(ctx, NewEvent{Name: "Without", From: w.event}))
	events := w.state().Events
	next, without := ok[State](t)(w.State(ctx, events[1].ID)), ok[State](t)(w.State(ctx, events[0].ID))
	if len(next.Links) != 3 || len(without.Links) != 0 {
		t.Errorf("%d and %d links", len(next.Links), len(without.Links))
	}
	deleted := ok[int64](t)(w.DeleteEvent(ctx, admin, events[1].ID))
	ok[int](t)(w.Undo(ctx, admin, deleted))
	if next = ok[State](t)(w.State(ctx, events[1].ID)); len(next.Links) != 3 {
		t.Error("the links of the event are lost")
	}
}

func TestFleetLinks(t *testing.T) {
	w := newWorld(t)
	w.put(w.ids[1])
	a, b := w.ids[0], w.ids[1]
	w.link(cable(a, "1", b, "1"))
	w.link(cable(a, "2", b, "2"))
	_, err := w.SetRoot(ctx, admin, 999, true)
	if err == nil {
		t.Error("unknown device accepted")
	}
	ok[int64](t)(w.SetRoot(ctx, admin, a, true))
	refused(t, w.SetPatience(ctx, 0))
	must(t, w.SetPatience(ctx, 7))
	f := ok[state.Fleet](t)(w.Fleet(ctx))
	if len(f.Pairs) != 1 || f.Pairs[0] != [2]int64{a, b} || len(f.Roots) != 1 || f.Roots[0] != a || f.Patience.Minutes() != 7 || w.state().Patience != 7 {
		t.Errorf("%+v", f)
	}
	// Next to the server but on no plan: known for the cabling, not monitored.
	if len(f.Targets) != 1 || f.Targets[0].DeviceID != b {
		t.Errorf("monitored: %+v", f.Targets)
	}
	at := time.Unix(1_800_000_000, 0)
	w.happens(b, state.Up, at)
	w.happens(b, state.Unreachable, at.Add(time.Minute))
	if tg := w.target(b); !tg.WasDown || !tg.WasCut || !tg.Since.Equal(at.Add(time.Minute)) {
		t.Errorf("%+v", tg)
	}
}

func TestImportLinks(t *testing.T) {
	w := newWorld(t)
	table, err := inventory.ParseCSV("a,b\nsw-a-001,sw-a-002\nsw-a-003,sw-a-002\nsw-a-003,nope\n")
	must(t, err)
	plan := func(d []inventory.Device, l []inventory.Link) (inventory.LinkImport, error) {
		return inventory.PlanLinks(table, nil, d, l), nil
	}
	op := ok[int64](t)(w.ImportLinks(ctx, edith, plan))
	w.wantCables(cable(w.ids[0], "", w.ids[1], ""), cable(w.ids[1], "", w.ids[2], ""))
	if again := ok[int64](t)(w.ImportLinks(ctx, edith, plan)); again != 0 {
		t.Error("imported twice")
	}
	ok[int](t)(w.Undo(ctx, edith, op))
	w.wantCables()
}

func TestDisplays(t *testing.T) {
	w := newWorld(t)
	w.put(w.ids[:2]...)
	w.link(cable(w.ids[0], "", w.ids[1], ""))
	set := DisplaySettings{Theme: "dark", Seconds: 20}
	must(t, w.AddDisplay(ctx, edith, "Accueil", []byte("a"), set))
	refused(t, w.AddDisplay(ctx, edith, "accueil", []byte("b"), set))
	refused(t, w.AddDisplay(ctx, edith, "Autre", []byte("c"), DisplaySettings{Theme: "pink", Seconds: 20}))
	d := ok[Display](t)(w.DisplayByToken(ctx, []byte("a")))
	if d.Name != "Accueil" || d.CreatedBy != "edith" || d.Settings.Seconds != 20 || d.Settings.Plans == nil {
		t.Errorf("%+v", d)
	}
	hidden := ok[State](t)(w.DisplayState(ctx, d.Settings))
	if len(hidden.Devices) != 2 || hidden.Devices[0].IP != "" || hidden.Devices[0].Deployment.IP != "" || len(hidden.Links) != 0 {
		t.Errorf("%+v", hidden.Devices[0])
	}
	set.IPs, set.Links = true, true
	must(t, w.UpdateDisplay(ctx, d.ID, "Régie", set))
	d = ok[[]Display](t)(w.Displays(ctx))[0]
	shown := ok[State](t)(w.DisplayState(ctx, d.Settings))
	if d.Name != "Régie" || shown.Devices[0].Deployment.IP == "" || len(shown.Links) != 1 {
		t.Errorf("%+v", d)
	}
	must(t, w.DeleteDisplay(ctx, d.ID))
	if _, err := w.DisplayByToken(ctx, []byte("a")); err != ErrNotFound { //nolint:errorlint // returned as is
		t.Errorf("still accepted: %v", err)
	}
}
