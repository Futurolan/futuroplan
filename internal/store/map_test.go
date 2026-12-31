package store

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/Futurolan/futuroplan/internal/inventory"
	"github.com/Futurolan/futuroplan/internal/state"
)

var (
	ctx   = context.Background()
	edith = Actor{Name: "edith", Role: Editor}
	admin = Actor{Name: "admin", Role: Administrator}
)

type world struct {
	*testing.T
	*Store
	event int64
	plans []int64
	ids   []int64
}

func ok[T any](t *testing.T) func(T, error) T {
	return func(v T, err error) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func refused(t *testing.T, err error) {
	t.Helper()
	var r *inventory.Refusal
	if !errors.As(err, &r) {
		t.Fatalf("got %v, want a refusal", err)
	}
}

// newWorld has an active event, two converted plans and four devices.
func newWorld(t *testing.T) *world {
	w := &world{T: t, Store: open(t, t.TempDir())}
	must(t, w.CreateEvent(ctx, NewEvent{Name: "LAN 2030"}))
	for i, name := range []string{"Halls", "Mezzanine"} {
		must(t, w.AddPlan(ctx, edith, name, PlanSource{Files: fmt.Sprint("files", i), FileName: "v1.pdf", Kind: "pdf", Page: 1}))
	}
	for _, v := range ok[[]PlanVersion](t)(w.VersionsToConvert(ctx)) {
		must(t, w.FinishVersion(ctx, v.ID, &PlanImage{1191, 842, 5.5, 5}))
	}
	var list []inventory.Fields
	for i := range 4 {
		list = append(list, inventory.Fields{Name: fmt.Sprintf("sw-a-%03d", i+1), Type: "switch", RoleID: 3, IP: fmt.Sprintf("10.0.0.%d", i+1)})
	}
	var err error
	w.ids, _, err = w.CreateDevices(ctx, edith, list)
	must(t, err)
	st := w.state()
	w.event = st.Events[0].ID
	for _, p := range st.Plans {
		w.plans = append(w.plans, p.ID)
	}
	return w
}

func (w *world) state() State {
	w.Helper()
	return ok[State](w.T)(w.State(ctx, 0))
}

func (w *world) device(id int64) Device {
	w.Helper()
	for _, d := range w.state().Devices {
		if d.ID == id {
			return d
		}
	}
	w.Fatalf("device %d is gone", id)
	return Device{}
}

func (w *world) place(id int64, from, to *Place) int64 {
	w.Helper()
	return ok[int64](w.T)(w.PlaceDevice(ctx, edith, w.event, id, from, to))
}

// put places devices on the first plan, one below the other.
func (w *world) put(ids ...int64) {
	w.Helper()
	for _, id := range ids {
		w.place(id, nil, &Place{w.plans[0], 10, float64(10 * id)})
	}
}

func (w *world) at(id int64) *Place {
	w.Helper()
	d := w.device(id).Deployment
	if d == nil || d.PlanID == 0 {
		return nil
	}
	return &Place{d.PlanID, d.X, d.Y}
}

func (w *world) wantAt(id int64, p *Place) {
	w.Helper()
	if got := w.at(id); !samePlace(got, p) {
		w.Errorf("device %d is at %+v, want %+v", id, got, p)
	}
}

func TestPlacement(t *testing.T) {
	w := newWorld(t)
	a, b := &Place{w.plans[0], 10.25, 20}, &Place{w.plans[1], 30, 40}
	first := w.place(w.ids[0], nil, a)
	w.wantAt(w.ids[0], a)
	// The answer was lost on the wifi: sending it again is harmless.
	if op := w.place(w.ids[0], nil, a); op != 0 {
		t.Error("the same placement is recorded twice")
	}
	// Someone else believes that it is not placed.
	_, err := w.PlaceDevice(ctx, admin, w.event, w.ids[0], nil, b)
	refused(t, err)
	w.wantAt(w.ids[0], a)

	second := w.place(w.ids[0], a, b)
	w.wantAt(w.ids[0], b)
	// The first operation was overtaken: nothing to undo.
	_, err = w.Undo(ctx, edith, first)
	refused(t, err)
	if skipped := ok[int](t)(w.Undo(ctx, edith, second)); skipped != 0 {
		t.Errorf("%d skipped", skipped)
	}
	w.wantAt(w.ids[0], a)
	_, err = w.Undo(ctx, edith, second)
	refused(t, err)

	w.place(w.ids[0], a, nil)
	w.wantAt(w.ids[0], nil)
	_, err = w.PlaceDevice(ctx, edith, w.event+1, w.ids[0], nil, a)
	refused(t, err)
	_, err = w.PlaceDevice(ctx, edith, w.event, w.ids[0], nil, &Place{999, 1, 1})
	refused(t, err)
}

// The whole inventory is available to every event: nothing to prepare.
func TestPlacingASpare(t *testing.T) {
	w := newWorld(t)
	ids, _, err := w.CreateDevices(ctx, edith, []inventory.Fields{{Name: "TV-001", Type: "tv", IP: "10.0.9.1"}})
	must(t, err)
	if w.device(ids[0]).InUse() || w.target(ids[0]) != nil {
		t.Fatal("a spare must not be monitored")
	}
	op := w.place(ids[0], nil, &Place{w.plans[0], 1, 2})
	if d := w.device(ids[0]).Deployment; d == nil || d.IP != "10.0.9.1" || d.PlacedBy != "edith" || d.PlacedAt == nil {
		t.Fatalf("deployment: %+v", d)
	}
	ok[int](t)(w.Undo(ctx, edith, op))
	if w.device(ids[0]).InUse() || w.target(ids[0]) != nil {
		t.Error("undoing must also make it a spare")
	}

	// A spare takes its usual address of the day, even when it was placed before.
	f := w.device(ids[0]).Fields
	f.IP = "10.0.9.2"
	ok[int64](t)(w.UpdateDevice(ctx, edith, ids[0], f, nil))
	if d := w.device(ids[0]).Deployment; d.IP != "10.0.9.2" {
		t.Errorf("address of the spare: %s", d.IP)
	}
	a := &Place{w.plans[0], 1, 2}
	op = w.place(ids[0], nil, a)
	if got := w.target(ids[0]).Context.Address.String(); got != "10.0.9.2" {
		t.Errorf("address once placed: %s", got)
	}

	// A link found meanwhile does not prevent from undoing.
	w.put(w.ids[0])
	w.link(cable(ids[0], "1", w.ids[0], "1"))
	if skipped := ok[int](t)(w.Undo(ctx, edith, op)); skipped != 0 || w.device(ids[0]).InUse() || len(w.cables()) != 1 {
		t.Errorf("%d skipped, %+v", skipped, w.device(ids[0]).Deployment)
	}

	// Removed from the plan: neither its first answer nor its maintenance stay.
	w.place(ids[0], nil, a)
	w.happens(ids[0], state.Up, time.Unix(1_800_000_000, 0))
	ok[int64](t)(w.Bulk(ctx, edith, BulkMaintenance, ids, 0))
	w.place(ids[0], a, nil)
	if w.target(ids[0]) != nil {
		t.Error("still monitored")
	}
	w.place(ids[0], nil, a)
	if tg := w.target(ids[0]); !tg.FirstSeen.IsZero() || !tg.Context.Maintenance.IsZero() {
		t.Errorf("%+v", tg)
	}
}

// Positions are the most precious data: replacing a plan never touches them.
func TestReplacingAPlanMovesNothing(t *testing.T) {
	w := newWorld(t)
	for i, id := range w.ids {
		w.place(id, nil, &Place{w.plans[0], 100.01 * float64(i+1), 1100})
	}
	before := w.state()
	must(t, w.AddVersion(ctx, edith, w.plans[0], PlanSource{Files: "new", FileName: "v2.pdf", Kind: "pdf", Page: 1}))
	v := ok[[]PlanVersion](t)(w.VersionsToConvert(ctx))[0]
	_, err := w.PublishVersion(ctx, edith, w.plans[0], v.ID)
	refused(t, err) // not converted yet
	must(t, w.FinishVersion(ctx, v.ID, &PlanImage{1400, 900, 5.5, 5}))
	if p := w.state().Plans[0]; p.VersionID == v.ID || p.Versions[0].Published {
		t.Fatal("the new version is shown before the validation")
	}
	// A placement made during the preview is kept.
	w.place(w.ids[0], w.at(w.ids[0]), &Place{w.plans[0], 7, 7})
	op := ok[int64](t)(w.PublishVersion(ctx, edith, w.plans[0], v.ID))
	st := w.state()
	if st.Plans[0].VersionID != v.ID {
		t.Fatal("not published")
	}
	w.wantAt(w.ids[0], &Place{w.plans[0], 7, 7})
	for i := 1; i < 4; i++ {
		if a, b := before.Devices[i].Deployment, st.Devices[i].Deployment; a.X != b.X || a.Y != b.Y || a.PlanID != b.PlanID {
			t.Errorf("%s moved", st.Devices[i].Name)
		}
	}
	ok[int](t)(w.Undo(ctx, edith, op))
	if w.state().Plans[0].VersionID == v.ID {
		t.Error("undo did not bring the previous version back")
	}
	_, err = w.DiscardVersion(ctx, w.plans[0], v.ID)
	must(t, err) // never shown any more: undo also made it a preview again

	// Pixels cannot replace points.
	refused(t, w.AddVersion(ctx, edith, w.plans[0], PlanSource{Files: "png", FileName: "v3.png", Kind: "image", Page: 1}))
}

func TestFailedFirstVersion(t *testing.T) {
	w := newWorld(t)
	must(t, w.AddPlan(ctx, edith, "Bad", PlanSource{Files: "bad", FileName: "bad.pdf", Kind: "pdf", Page: 1}))
	v := ok[[]PlanVersion](t)(w.VersionsToConvert(ctx))[0]
	must(t, w.FinishVersion(ctx, v.ID, nil))
	if files := ok[string](t)(w.DiscardVersion(ctx, v.PlanID, v.ID)); files != "bad" {
		t.Errorf("files: %q", files)
	}
	if n := len(w.state().Plans); n != 2 {
		t.Errorf("%d plans: the empty one must go", n)
	}
}

func TestDeletedPlanComesBack(t *testing.T) {
	w := newWorld(t)
	a := &Place{w.plans[0], 1.5, 2}
	w.place(w.ids[0], nil, a)
	w.place(w.ids[1], nil, a)
	op := ok[int64](t)(w.DeletePlan(ctx, admin, w.plans[0]))
	w.wantAt(w.ids[0], nil)
	// Placed elsewhere since: that choice wins.
	b := &Place{w.plans[1], 5, 5}
	w.place(w.ids[1], nil, b)
	if used := ok[map[string]bool](t)(w.PlanFilesInUse(ctx)); !used["files0"] {
		t.Error("the files of a deletion that can be undone are not protected")
	}
	_, err := w.Undo(ctx, edith, op)
	refused(t, err) // deleting is for administrators, so is undoing it
	if skipped := ok[int](t)(w.Undo(ctx, admin, op)); skipped != 1 {
		t.Errorf("%d skipped, want 1", skipped)
	}
	w.wantAt(w.ids[0], a)
	w.wantAt(w.ids[1], b)
	if p := w.state().Plans; len(p) != 2 || p[0].VersionID == 0 || p[0].Versions[0].Width != 1191 {
		t.Errorf("plans: %+v", p)
	}
}

func TestReplaceDevice(t *testing.T) {
	w := newWorld(t)
	a := &Place{w.plans[0], 3, 4}
	w.place(w.ids[0], nil, a)
	spare, _, err := w.CreateDevices(ctx, edith, []inventory.Fields{{Name: "sw-b-001", Type: "switch", IP: "10.0.5.1"}, {Name: "sw-b-002", Type: "switch"}})
	must(t, err)

	op := ok[int64](t)(w.ReplaceDevice(ctx, edith, w.ids[0], spare[0], "", true))
	w.wantAt(spare[0], a)
	if d := w.device(spare[0]).Deployment; d.IP != "10.0.5.1" {
		t.Errorf("the new device must keep its own address, got %s", d.IP)
	}
	if d := w.device(w.ids[0]); d.InUse() || !d.Archived {
		t.Errorf("replaced device: %+v", d)
	}
	for _, id := range []int64{w.ids[0], spare[0]} {
		if h := ok[[]Operation](t)(w.Operations(ctx, id, Viewer)); h[0].Label != "sw-a-001 remplacé par sw-b-001" || h[0].CanUndo {
			t.Errorf("history: %+v", h[0])
		}
	}
	ok[int](t)(w.Undo(ctx, edith, op))
	w.wantAt(w.ids[0], a)
	if d := w.device(w.ids[0]); d.Archived || d.Deployment.IP != "10.0.0.1" {
		t.Errorf("undone: %+v", d)
	}

	_, err = w.ReplaceDevice(ctx, edith, w.ids[0], spare[1], "", false)
	refused(t, err) // address unknown
	w.wantAt(w.ids[0], a)
	ok[int64](t)(w.ReplaceDevice(ctx, edith, w.ids[0], spare[1], "10.0.5.2", false))
	if d := w.device(spare[1]); d.IP != "10.0.5.2" || d.Deployment.IP != "10.0.5.2" {
		t.Errorf("typed address: %+v", d)
	}
	w.place(w.ids[1], nil, a)
	_, err = w.ReplaceDevice(ctx, edith, w.ids[2], w.ids[1], "", false)
	refused(t, err) // already placed
}

func TestImportThenUndo(t *testing.T) {
	w := newWorld(t)
	w.put(w.ids[0], w.ids[1])
	a := w.at(w.ids[0])
	table := ok[inventory.Table](t)(inventory.ParseCSV("name,type,ip,model\nsw-a-001,switch,10.0.0.200,X\nsw-n-001,switch,10.0.7.1,Y\nsw-n-002,switch,10.0.7.2,Y\n"))
	op := ok[int64](t)(w.ApplyImport(ctx, edith, true, func(k inventory.Known) (inventory.Import, error) {
		return k.Plan(table, inventory.Mapping{}, nil), nil
	}))
	st := w.state()
	if len(st.Devices) != 6 || st.Devices[0].Deployment.IP != "10.0.0.200" || st.Devices[4].InUse() {
		t.Fatalf("after the import: %+v", st.Devices)
	}
	if m := ok[inventory.Mapping](t)(w.ImportMapping(ctx)); m.Columns["ip"] != "ip" {
		t.Errorf("mapping not remembered: %+v", m)
	}
	w.place(st.Devices[4].ID, nil, a)
	if skipped := ok[int](t)(w.Undo(ctx, edith, op)); skipped == 0 {
		t.Error("a device placed since the import must stay")
	}
	st = w.state()
	if len(st.Devices) != 5 || st.Devices[0].Deployment.IP != "10.0.0.1" || st.Devices[0].Model != "" {
		t.Errorf("after the undo: %+v", st.Devices)
	}
	w.wantAt(w.ids[0], a)
	w.wantAt(st.Devices[4].ID, a)
}

func TestBulk(t *testing.T) {
	w := newWorld(t)
	_, err := w.Bulk(ctx, edith, BulkDelete, w.ids[:1], 0)
	must(t, err) // never used
	w = newWorld(t)
	w.place(w.ids[0], nil, &Place{w.plans[0], 1, 1})
	_, err = w.Bulk(ctx, edith, BulkDelete, w.ids[:1], 0)
	refused(t, err) // in use
	op := ok[int64](t)(w.Bulk(ctx, edith, BulkArchive, w.ids, 0))
	if d := w.device(w.ids[0]); !d.Archived || d.Deployment != nil {
		t.Errorf("archived: %+v", d)
	}
	ok[int](t)(w.Undo(ctx, edith, op))
	w.wantAt(w.ids[0], &Place{w.plans[0], 1, 1})
	ok[int64](t)(w.Bulk(ctx, edith, BulkRole, w.ids, 5))
	if d := w.device(w.ids[3]); d.RoleID != 5 {
		t.Errorf("role: %+v", d)
	}
	refused(t, w.DeleteRole(ctx, 5))
	must(t, w.DeleteRole(ctx, 1))
	_, err = w.Bulk(ctx, edith, BulkRole, w.ids, 99)
	refused(t, err)
}

func TestDeviceErrors(t *testing.T) {
	w := newWorld(t)
	w.put(w.ids[0])
	f := inventory.Fields{Name: "SW-A-001", Type: "switch"}
	_, _, err := w.CreateDevices(ctx, edith, []inventory.Fields{f})
	refused(t, err)
	f.Name, f.MAC = "x-1", "aa:bb:cc:dd:ee:ff"
	_, _, err = w.CreateDevices(ctx, edith, []inventory.Fields{f, {Name: "x-2", Type: "switch", MAC: f.MAC}})
	refused(t, err)
	if n := len(w.state().Devices); n != 4 {
		t.Errorf("%d devices: a refused series must create nothing", n)
	}
	other := "10.0.0.50"
	f = w.device(w.ids[0]).Fields
	f.IP = "10.0.0.60"
	ok[int64](t)(w.UpdateDevice(ctx, edith, w.ids[0], f, nil))
	if d := w.device(w.ids[0]); d.Deployment.IP != "10.0.0.1" {
		t.Error("the usual address changed the running event")
	}
	ok[int64](t)(w.UpdateDevice(ctx, edith, w.ids[0], f, &other))
	if d := w.device(w.ids[0]); d.Deployment.IP != other || d.IP != "10.0.0.60" {
		t.Errorf("addresses: %+v", d)
	}
}

func TestCamera(t *testing.T) {
	w := newWorld(t)
	k := ok[inventory.Known](t)(w.Known(ctx))
	table := ok[inventory.Table](t)(inventory.ParseCSV("name,type,ip\ncam-001,Caméra IP,10.0.8.1\ncam-002,IP Camera,10.0.8.2\n"))
	for _, x := range k.Plan(table, inventory.Mapping{}, nil).Writes() {
		if x.Type != "camera" {
			t.Errorf("%s is a %q", x.Name, x.Type)
		}
	}
	if types := w.state().Types; types[5].Key != "camera" || types[6].Key != "other" {
		t.Errorf("types: %+v", types)
	}
}

func TestEvents(t *testing.T) {
	w := newWorld(t)
	a := &Place{w.plans[1], 8.5, 9}
	w.place(w.ids[0], nil, a)
	refused(t, w.CreateEvent(ctx, NewEvent{Name: "lan 2030"}))
	must(t, w.CreateEvent(ctx, NewEvent{Name: "LAN 2031", From: w.event, Plans: true, Positions: true}))
	must(t, w.CreateEvent(ctx, NewEvent{Name: "Empty"}))
	ev := w.state().Events
	if !ev[2].Active || ev[1].Active || ev[1].Placed != 1 || ev[1].Plans != 2 {
		t.Fatalf("events: %+v", ev)
	}
	_, err := w.DeleteEvent(ctx, admin, w.event)
	refused(t, err) // active
	must(t, w.ActivateEvent(ctx, ev[1].ID))
	if p := w.at(w.ids[0]); p == nil || p.X != 8.5 || p.PlanID == a.PlanID {
		t.Errorf("copied position: %+v", p)
	}
	op := ok[int64](t)(w.DeleteEvent(ctx, admin, w.event))
	if n := len(w.state().Events); n != 2 {
		t.Fatalf("%d events", n)
	}
	ok[int](t)(w.Undo(ctx, admin, op))
	must(t, w.ActivateEvent(ctx, w.event))
	w.wantAt(w.ids[0], a)

}

// Preparing the next event, or looking at a past one, must not touch the one
// in progress.
func TestWorkingOnAnotherEvent(t *testing.T) {
	w := newWorld(t)
	a := &Place{w.plans[0], 1, 1}
	w.place(w.ids[0], nil, a)
	must(t, w.CreateEvent(ctx, NewEvent{Name: "LAN 2031"}))
	next := w.state().Events[0].ID
	there := edith
	there.Event = next
	see := func() State { return ok[State](t)(w.State(ctx, next)) }

	must(t, w.AddPlan(ctx, there, "Hall C", PlanSource{Files: "c", FileName: "c.pdf", Kind: "pdf", Page: 1}))
	if n := len(w.state().Plans); n != 2 {
		t.Errorf("%d plans in the active event", n)
	}
	st := see()
	if st.EventID != next || len(st.Plans) != 1 || st.Devices[0].Deployment != nil {
		t.Fatalf("state of the other event: %+v", st)
	}
	b := &Place{st.Plans[0].ID, 5, 6}
	op := ok[int64](t)(w.PlaceDevice(ctx, there, next, w.ids[0], nil, b))
	if d := see().Devices[0].Deployment; d == nil || d.PlanID != b.PlanID || d.X != 5 {
		t.Errorf("placed there: %+v", d)
	}
	w.wantAt(w.ids[0], a)
	_, err := w.PlaceDevice(ctx, edith, w.event, w.ids[1], nil, b)
	refused(t, err) // a plan of the other event
	if h := ok[[]Operation](t)(w.Operations(ctx, w.ids[0], Editor)); h[0].Label != "sw-a-001 placé sur Hall C (LAN 2031)" {
		t.Errorf("history: %q", h[0].Label)
	}
	_, err = w.ReplaceDevice(ctx, there, w.ids[0], w.ids[1], "", true)
	refused(t, err) // still used by the active event
	ok[int](t)(w.Undo(ctx, edith, op))
	if see().Devices[0].InUse() {
		t.Error("not undone there")
	}
	w.wantAt(w.ids[0], a)

	ok[int64](t)(w.Bulk(ctx, there, BulkArchive, w.ids[:1], 0))
	if d := w.device(w.ids[0]); !d.Archived || d.Deployment != nil {
		t.Errorf("an archived device stays in the active event: %+v", d)
	}
	there.Event = 999
	_, err = w.Bulk(ctx, there, BulkWithdraw, w.ids, 0)
	refused(t, err)
	if st := ok[State](t)(w.State(ctx, 999)); st.EventID != w.event {
		t.Errorf("state of a deleted event: %d", st.EventID)
	}
}

// An event without a file is usable at once, and its blank plan leaves when a
// real one comes, unless it was used.
func TestBlankPlan(t *testing.T) {
	w := newWorld(t)
	blank := func(files string) PlanSource {
		return PlanSource{Files: files, FileName: BlankName, Kind: "pdf", Page: BlankPage}
	}
	pdf := PlanSource{Files: "pdf", FileName: "a.pdf", Kind: "pdf", Page: 1}
	create := func(n NewEvent) (Actor, func() []Plan) {
		t.Helper()
		n.Blank, n.By = blank("b-"+n.Name), admin
		must(t, w.CreateEvent(ctx, n))
		by := edith
		by.Event = w.state().Events[0].ID
		return by, func() []Plan { return ok[State](t)(w.State(ctx, by.Event)).Plans }
	}
	convert := func() {
		t.Helper()
		for _, v := range ok[[]PlanVersion](t)(w.VersionsToConvert(ctx)) {
			must(t, w.FinishVersion(ctx, v.ID, &PlanImage{1191, 842, 1.4, 3}))
		}
	}

	by, plans := create(NewEvent{Name: "Unused"})
	convert()
	if p := plans(); len(p) != 1 || p[0].Name != BlankName || p[0].VersionID == 0 || p[0].Versions[0].CreatedBy != "admin" {
		t.Fatalf("new event: %+v", p)
	}
	must(t, w.AddPlan(ctx, by, "Halls", pdf))
	if p := plans(); len(p) != 1 || p[0].Name != "Halls" {
		t.Errorf("the unused blank plan stays: %+v", p)
	}
	// Asked for: it stays beside the others, whatever comes next.
	must(t, w.AddPlan(ctx, by, BlankName, blank("asked")))
	must(t, w.AddPlan(ctx, by, "Mezzanine", pdf))
	if p := plans(); len(p) != 3 {
		t.Errorf("%d plans, want 3", len(p))
	}

	by, plans = create(NewEvent{Name: "Used"})
	convert()
	id := plans()[0].ID
	ok[int64](t)(w.PlaceDevice(ctx, by, by.Event, w.ids[0], nil, &Place{id, 100, 200}))
	must(t, w.AddPlan(ctx, by, "Halls", pdf))
	if p := plans(); len(p) != 2 || p[0].ID != id {
		t.Errorf("a blank plan with a device left: %+v", p)
	}
	// It has no scale: an image may follow it, then only images.
	must(t, w.AddVersion(ctx, by, id, PlanSource{Files: "png", FileName: "a.png", Kind: "image", Page: 1}))
	convert()
	ok[int64](t)(w.PublishVersion(ctx, by, id, plans()[0].Versions[0].ID))
	refused(t, w.AddVersion(ctx, by, id, pdf))
	if d := ok[State](t)(w.State(ctx, by.Event)).Devices[0].Deployment; d == nil || d.X != 100 || d.Y != 200 {
		t.Errorf("the device moved: %+v", d)
	}

	_, plans = create(NewEvent{Name: "Copy", From: w.event, Plans: true})
	if p := plans(); len(p) != 2 {
		t.Errorf("a copy with its plans has %d plans, want 2", len(p))
	}
	_, plans = create(NewEvent{Name: "Without plans", From: w.event})
	if p := plans(); len(p) != 1 {
		t.Errorf("a copy without its plans has %d plans, want 1", len(p))
	}
}
