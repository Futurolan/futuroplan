package store

import (
	"testing"
	"time"

	"github.com/Futurolan/futuroplan/internal/inventory"
	"github.com/Futurolan/futuroplan/internal/state"
)

func (w *world) target(id int64) *state.Target {
	w.Helper()
	f := ok[state.Fleet](w.T)(w.Fleet(ctx))
	for i, t := range f.Targets {
		if t.DeviceID == id {
			return &f.Targets[i]
		}
	}
	return nil
}

func (w *world) happens(id int64, s state.State, at time.Time) {
	w.Helper()
	c := state.Change{EventID: w.event, DeviceID: id, DeploymentID: w.target(id).DeploymentID, At: at, State: s}
	if s == state.Up {
		c.FirstSeen = at
	}
	must(w.T, w.Record(ctx, []state.Change{c}))
}

func TestFleet(t *testing.T) {
	empty := open(t, t.TempDir())
	if f, err := empty.Fleet(ctx); err != nil || f.EventID != 0 || len(f.Targets) != 0 {
		t.Fatalf("%+v %v", f, err)
	}
	w := newWorld(t)
	w.put(w.ids...)
	id := w.ids[0]
	tg := w.target(id)
	if tg.Rules != (state.Rules{Interval: 10 * time.Second, Failures: 3, Successes: 2}) || tg.Context.Address.String() != "10.0.0.1" ||
		tg.Context.Placed.IsZero() || !tg.Context.Live.IsZero() || !tg.FirstSeen.IsZero() || tg.Recorded != "" {
		t.Errorf("%+v", tg)
	}
	at := time.Unix(1_800_000_000, 0)
	w.happens(id, state.Up, at)
	w.happens(id, state.Down, at.Add(time.Minute))
	w.happens(id, state.Maintenance, at.Add(2*time.Minute))
	tg = w.target(id)
	if !tg.FirstSeen.Equal(at) || !tg.WasDown || !tg.Since.Equal(at.Add(time.Minute)) || tg.Recorded != state.Maintenance {
		t.Errorf("%+v", tg)
	}
	// Leaving the plan and coming back: never seen again.
	ok[int64](t)(w.Bulk(ctx, edith, BulkWithdraw, []int64{id}, 0))
	w.put(id)
	if tg := w.target(id); !tg.FirstSeen.IsZero() || tg.WasDown || !tg.Since.IsZero() {
		t.Errorf("%+v", tg)
	}
	// Only the active event is checked.
	must(t, w.CreateEvent(ctx, NewEvent{Name: "Next"}))
	next := w.state().Events[0].ID
	must(t, w.ActivateEvent(ctx, next))
	if f, err := w.Fleet(ctx); err != nil || f.EventID != next || len(f.Targets) != 0 {
		t.Errorf("%+v %v", f, err)
	}
}

func TestRules(t *testing.T) {
	w := newWorld(t)
	w.put(w.ids...)
	refused(t, w.SetDefaultRules(ctx, Rules{Interval: 1, Failures: 3, Successes: 2}))
	refused(t, w.SetDefaultRules(ctx, Rules{Interval: 10, Successes: 2}))
	must(t, w.SetDefaultRules(ctx, Rules{20, 4, 1}))
	_, err := w.SetDeviceRules(ctx, edith, w.ids[0], Rules{Interval: 301})
	refused(t, err)
	op := ok[int64](t)(w.SetDeviceRules(ctx, edith, w.ids[0], Rules{Interval: 5}))
	if r := w.target(w.ids[0]).Rules; r != (state.Rules{Interval: 5 * time.Second, Failures: 4, Successes: 1}) {
		t.Errorf("%+v", r)
	}
	if st := w.state(); st.Rules != (Rules{20, 4, 1}) || w.device(w.ids[0]).Rules != (Rules{Interval: 5}) {
		t.Errorf("%+v", st.Rules)
	}
	// Editing the device leaves its rules alone.
	d := w.device(w.ids[0])
	ok[int64](t)(w.UpdateDevice(ctx, edith, d.ID, d.Fields, nil))
	if w.device(d.ID).Rules.Interval != 5 {
		t.Error("the rules were lost")
	}
	ok[int](t)(w.Undo(ctx, edith, op))
	if r := w.target(w.ids[0]).Rules; r.Interval != 20*time.Second {
		t.Errorf("%+v", r)
	}
}

func TestModeAndMaintenance(t *testing.T) {
	w := newWorld(t)
	w.put(w.ids...)
	op := ok[int64](t)(w.SetMode(ctx, edith, w.event, true))
	if w.state().Events[0].Mode != "live" || w.target(w.ids[0]).Context.Live.IsZero() {
		t.Error("not live")
	}
	if again := ok[int64](t)(w.SetMode(ctx, edith, w.event, true)); again != 0 {
		t.Error("the date changed again")
	}
	ok[int](t)(w.Undo(ctx, edith, op))
	if w.state().Events[0].Mode != "setup" || !w.target(w.ids[0]).Context.Live.IsZero() {
		t.Error("not undone")
	}
	must(t, w.CreateEvent(ctx, NewEvent{Name: "Next"}))
	_, err := w.SetMode(ctx, edith, w.state().Events[0].ID, true)
	refused(t, err)

	op = ok[int64](t)(w.Bulk(ctx, edith, BulkMaintenance, w.ids[:2], 0))
	if d := w.device(w.ids[1]).Deployment; d.MaintenanceAt == nil || d.MaintenanceBy != "edith" {
		t.Errorf("%+v", d)
	}
	if w.target(w.ids[0]).Context.Maintenance.IsZero() {
		t.Error("still monitored")
	}
	ok[int64](t)(w.Bulk(ctx, edith, BulkService, w.ids[:1], 0))
	// The first one was already put back by someone.
	if skipped := ok[int](t)(w.Undo(ctx, edith, op)); skipped != 1 || w.device(w.ids[1]).Deployment.MaintenanceAt != nil {
		t.Errorf("undo: %d skipped", skipped)
	}
}

// What the monitoring writes must not prevent from undoing.
func TestUndoAfterTheFirstAnswer(t *testing.T) {
	w := newWorld(t)
	w.put(w.ids...)
	ids, op, err := w.CreateDevices(ctx, edith, []inventory.Fields{{Name: "sw-new-1", Type: "switch", IP: "10.0.9.1"}})
	must(t, err)
	_ = op
	placed := w.place(ids[0], nil, &Place{w.plans[0], 1, 2})
	at := time.Unix(1_800_000_000, 0)
	w.happens(ids[0], state.Up, at)
	if skipped := ok[int](t)(w.Undo(ctx, edith, placed)); skipped != 0 || w.target(ids[0]) != nil {
		t.Errorf("%d skipped", skipped)
	}
	// A device with a history cannot be deleted, only archived.
	_, err = w.Bulk(ctx, edith, BulkDelete, ids, 0)
	refused(t, err)

	// Withdrawn by mistake: its first answer comes back with it.
	w.happens(w.ids[0], state.Up, at)
	gone := ok[int64](t)(w.Bulk(ctx, edith, BulkWithdraw, w.ids[:1], 0))
	ok[int](t)(w.Undo(ctx, edith, gone))
	if !w.target(w.ids[0]).FirstSeen.Equal(at) {
		t.Error("first answer lost")
	}

	// Replaced by a device that already answered: it starts from the beginning.
	w.happens(w.ids[1], state.Up, at)
	w.place(w.ids[1], w.at(w.ids[1]), nil)
	replaced := ok[int64](t)(w.ReplaceDevice(ctx, edith, w.ids[0], w.ids[1], "", false))
	if !w.target(w.ids[1]).FirstSeen.IsZero() {
		t.Error("the new device does not start again")
	}
	w.happens(w.ids[1], state.Up, at.Add(time.Hour))
	if skipped := ok[int](t)(w.Undo(ctx, edith, replaced)); skipped != 0 {
		t.Errorf("%d skipped", skipped)
	}
}

func TestOutages(t *testing.T) {
	w := newWorld(t)
	w.put(w.ids...)
	at := time.Unix(1_800_000_000, 0)
	for i, s := range []state.State{state.Up, state.Down, state.Up, state.Down} {
		w.happens(w.ids[0], s, at.Add(time.Duration(i)*time.Minute))
	}
	w.happens(w.ids[1], state.Down, at)
	list := ok[[]Outage](t)(w.Outages(ctx, 0))
	if len(list) != 3 || list[0].DeviceID != w.ids[1] || list[0].End != nil || list[1].End != nil ||
		list[2].End == nil || list[2].End.Sub(list[2].Start) != time.Minute || list[2].Then != state.Up {
		t.Errorf("%+v", list)
	}
	changes := ok[[]StateChange](t)(w.StateChanges(ctx, w.event, w.ids[0]))
	if len(changes) != 4 || changes[0].State != state.Down {
		t.Errorf("%+v", changes)
	}
}
