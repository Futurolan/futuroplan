package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestRoles(t *testing.T) {
	order := []Role{Viewer, Editor, Administrator}
	for i, r := range order {
		for j, min := range order {
			if got := r.Includes(min); got != (i >= j) {
				t.Errorf("%s includes %s: %v", r, min, got)
			}
		}
		if r.Includes("") || Role("").Includes(r) || Role("root").Includes(r) {
			t.Errorf("unknown role accepted with %s", r)
		}
	}
}

func TestLastAdministratorStays(t *testing.T) {
	ctx := context.Background()
	s := open(t, t.TempDir())
	a, err := s.CreateFirstAdmin(ctx, "Alice", "h")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateFirstAdmin(ctx, "Mallory", "h"); !errors.Is(err, ErrAdminExists) {
		t.Fatalf("second first administrator: %v", err)
	}
	if _, err := s.CreateUser(ctx, "alice", "h", Viewer); !errors.Is(err, ErrUsernameTaken) {
		t.Fatalf("same name in another case: %v", err)
	}
	if _, err := s.UpdateUser(ctx, a.ID, Editor, false); !errors.Is(err, ErrLastAdmin) {
		t.Fatalf("last administrator demoted: %v", err)
	}
	if _, err := s.UpdateUser(ctx, a.ID, Administrator, true); !errors.Is(err, ErrLastAdmin) {
		t.Fatalf("last administrator disabled: %v", err)
	}
	if u, _, err := s.UserByName(ctx, "ALICE"); err != nil || u.Role != Administrator || u.Disabled {
		t.Fatalf("refused changes were kept: %+v, %v", u, err)
	}
	if _, err := s.CreateUser(ctx, "bob", "h", Administrator); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdateUser(ctx, a.ID, Viewer, false); err != nil {
		t.Fatal(err)
	}
}

func TestSessions(t *testing.T) {
	ctx := context.Background()
	s := open(t, t.TempDir())
	now := time.Now()
	if _, err := s.CreateFirstAdmin(ctx, "root", "h"); err != nil {
		t.Fatal(err)
	}
	u, err := s.CreateUser(ctx, "eve", "h", Editor)
	if err != nil {
		t.Fatal(err)
	}
	login := func(token string) {
		t.Helper()
		if err := s.CreateSession(ctx, []byte(token), u.ID, now, now.Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	valid := func(token string, at time.Time) bool {
		t.Helper()
		_, _, err := s.SessionUser(ctx, []byte(token), at)
		if err != nil && !errors.Is(err, ErrNotFound) {
			t.Fatal(err)
		}
		return err == nil
	}
	login("a")
	login("b")
	if !valid("a", now) || valid("a", now.Add(time.Hour)) || valid("x", now) {
		t.Fatal("wrong validity")
	}
	if err := s.SetPassword(ctx, u.ID, "h2", []byte("a")); err != nil {
		t.Fatal(err)
	}
	if !valid("a", now) || valid("b", now) {
		t.Fatal("a password change must close the other sessions only")
	}
	if err := s.SetPassword(ctx, u.ID, "h3", nil); err != nil || valid("a", now) {
		t.Fatal("a password reset must close all sessions", err)
	}
	login("c")
	if _, err := s.UpdateUser(ctx, u.ID, Editor, true); err != nil || valid("c", now) {
		t.Fatal("a disabled account is still signed in", err)
	}
}

func TestSetupCode(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	s := open(t, dir)
	first, err := s.SetupCode(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	if again, _ := s.SetupCode(ctx, false); again != first {
		t.Fatal("the code changed by itself")
	}
	// The command line works next to a running server.
	cli, err := OpenBeside(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cli.Close() }()
	second, err := cli.SetupCode(ctx, true)
	if err != nil || second == first {
		t.Fatalf("code not renewed: %q, %v", second, err)
	}
	check := func(code string) bool {
		ok, err := s.CheckSetupCode(ctx, code)
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}
	if check(first) || check("") || !check(second) || !check(" "+second[:4]+second[5:]) {
		t.Fatal("wrong comparison")
	}
	if _, err := s.CreateFirstAdmin(ctx, "root", "h"); err != nil {
		t.Fatal(err)
	}
	if _, err := cli.SetupCode(ctx, true); !errors.Is(err, ErrAdminExists) {
		t.Fatalf("code renewed although an administrator exists: %v", err)
	}
}
