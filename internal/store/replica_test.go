package store

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/Futurolan/futuroplan/internal/inventory"
	"github.com/Futurolan/futuroplan/migrations"
)

func openTest(t *testing.T) *Store {
	t.Helper()
	s, err := Open(context.Background(), t.TempDir(), migrations.FS)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func read[T any](t *testing.T) func(T, error) T {
	return func(v T, err error) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

// A new column must be sent, or kept on purpose.
func TestReplicaKnowsEveryColumn(t *testing.T) {
	s, ctx := openTest(t), context.Background()
	for _, table := range replicaTables {
		var columns []string
		if err := each(ctx, s.read, "SELECT name FROM pragma_table_info(?)", func(scan func(...any) error) error {
			var name string
			err := scan(&name)
			columns = append(columns, name)
			return err
		}, table.name); err != nil {
			t.Fatal(err)
		}
		known := slices.Concat(table.columns, table.kept)
		slices.Sort(columns)
		slices.Sort(known)
		if !slices.Equal(columns, known) {
			t.Errorf("%s: columns %v, known by the replica %v", table.name, columns, known)
		}
	}
}

type pair struct {
	t        *testing.T
	from, to *Store
	cursor   *ReplicaCursor
	last     string
	n        int
}

// send goes through JSON, like on the network.
func (p *pair) send() Replica {
	p.t.Helper()
	ctx := context.Background()
	tables, cursor, err := p.from.Changes(ctx, p.cursor)
	if err != nil {
		p.t.Fatal(err)
	}
	p.n++
	r := Replica{Instance: "here", Base: p.last, ID: string(rune('a' + p.n)), Tables: tables}
	data, err := json.Marshal(r)
	if err != nil {
		p.t.Fatal(err)
	}
	var got Replica
	if err := json.Unmarshal(data, &got); err != nil {
		p.t.Fatal(err)
	}
	if err := p.to.ApplyReplica(ctx, got, nil); err != nil {
		p.t.Fatal(err)
	}
	p.cursor, p.last = cursor, r.ID
	return r
}

func (p *pair) same() {
	p.t.Helper()
	ctx := context.Background()
	for _, event := range []int64{0, 2} {
		a, b := read[State](p.t)(p.from.State(ctx, event)), read[State](p.t)(p.to.State(ctx, event))
		if !reflect.DeepEqual(a, b) {
			p.t.Fatalf("the states differ:\n%+v\n%+v", a, b)
		}
	}
	for _, device := range []int64{0, 1, 2} {
		a, b := read[[]Operation](p.t)(p.from.Operations(ctx, device, Editor)), read[[]Operation](p.t)(p.to.Operations(ctx, device, Editor))
		if !reflect.DeepEqual(a, b) {
			p.t.Fatalf("the histories of %d differ:\n%+v\n%+v", device, a, b)
		}
	}
	var problems int
	if err := each(ctx, p.to.read, "PRAGMA foreign_key_check", func(func(...any) error) error { problems++; return nil }); err != nil || problems > 0 {
		p.t.Fatalf("%d broken references, %v", problems, err)
	}
}

func TestReplica(t *testing.T) {
	ctx := context.Background()
	p := &pair{t: t, from: openTest(t), to: openTest(t)}
	by := Actor{Name: "ed", Role: Editor}
	admin := read[User](t)(p.from.CreateFirstAdmin(ctx, "admin", "hash"))
	if err := p.from.CreateEvent(ctx, NewEvent{Name: "LAN"}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := p.from.CreateDevices(ctx, by, []inventory.Fields{{Name: "sw-1", Type: "switch", MAC: "aa:bb:cc:dd:ee:01"}, {Name: "sw-2", Type: "switch"}}); err != nil {
		t.Fatal(err)
	}
	link := read[int64](t)(p.from.AddLinks(ctx, by, []inventory.Cable{{A: inventory.End{DeviceID: 1}, B: inventory.End{DeviceID: 2, Port: "3"}}}))
	p.send()
	p.same()

	// Signed in online.
	now := time.Now()
	if err := p.to.CreateSession(ctx, []byte("token"), admin.ID, now, now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	signedIn := func(want bool) {
		t.Helper()
		if _, _, err := p.to.SessionUser(ctx, []byte("token"), now); (err == nil) != want {
			t.Fatalf("signed in: %v, want %v", err, want)
		}
	}

	if r := p.send(); len(r.Tables) != 0 {
		t.Fatalf("sent although nothing changed: %+v", r.Tables)
	}

	// Two devices exchange their names, between two updates.
	for _, d := range []struct {
		id   int64
		name string
	}{{1, "tmp"}, {2, "sw-1"}, {1, "sw-2"}} {
		read[int64](t)(p.from.UpdateDevice(ctx, by, d.id, inventory.Fields{Name: d.name, Type: "switch"}, nil))
	}
	read[int](t)(p.from.Undo(ctx, by, link))
	p.send()
	p.same()
	signedIn(true)

	// Everything again: nobody is signed out.
	p.cursor, p.last = nil, ""
	p.send()
	p.same()
	signedIn(true)

	// An update that is not the next one changes nothing.
	if err := p.to.ApplyReplica(ctx, Replica{Instance: "here", Base: "lost", ID: "x"}, nil); !errors.Is(err, ErrReplicaBase) {
		t.Fatalf("got %v", err)
	}
	if err := p.to.ApplyReplica(ctx, Replica{Instance: "here", Base: p.last, ID: "x", Tables: []TableChange{
		{Table: "device", Columns: []string{"id", "future"}, Rows: [][]json.RawMessage{{json.RawMessage("1"), json.RawMessage("1")}}}}}, nil); !errors.Is(err, ErrReplicaNewer) {
		t.Fatalf("got %v", err)
	}
	if err := p.to.ApplyReplica(ctx, Replica{Instance: "here", Base: p.last, ID: "x", Tables: []TableChange{{Table: "session", Columns: []string{"token_hash"}}}}, nil); err == nil {
		t.Fatal("the sessions were written")
	}
	p.same()

	if err := p.from.SetPassword(ctx, admin.ID, "other hash", nil); err != nil {
		t.Fatal(err)
	}
	p.send()
	signedIn(false)

	// Another installation takes its place.
	if err := p.to.CreateSession(ctx, []byte("token"), admin.ID, now, now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	other := &pair{t: t, from: openTest(t), to: p.to}
	read[User](t)(other.from.CreateFirstAdmin(ctx, "admin", "hash"))
	tables, _, err := other.from.Changes(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.to.ApplyReplica(ctx, Replica{Instance: "there", ID: "1", Tables: tables}, nil); err != nil {
		t.Fatal(err)
	}
	signedIn(false)
	other.same()
}
