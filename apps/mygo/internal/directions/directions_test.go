package directions

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A direction is made, read back, listed the last changed first and removed; ids that are not its own read nothing.
func TestStore(t *testing.T) {
	s := Open(t.TempDir())
	if list, err := s.List(); err != nil || len(list) != 0 {
		t.Fatalf("empty library: %v, %v", list, err)
	}
	at := time.Date(2026, 11, 28, 20, 0, 0, 0, time.UTC)
	a, err := s.New("设置页", []Ref{{ID: "art-1", Added: at}}, at)
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.New("首页", nil, at.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	// Its own project for Artideck, whatever folder the library is in.
	if fi, err := os.Stat(filepath.Join(s.Folder(a.ID), ".git")); err != nil || !fi.IsDir() {
		t.Errorf("no project mark: %v", err)
	}
	got, err := s.Get(a.ID)
	if err != nil || got.Name != "设置页" || len(got.Refs) != 1 || got.Refs[0].ID != "art-1" || !got.Final.IsZero() {
		t.Fatalf("read back %+v, %v", got, err)
	}
	if list, _ := s.List(); len(list) != 2 || list[0].ID != b.ID {
		t.Errorf("not the last changed first: %v", list)
	}
	got.Updated, got.Rounds = at.Add(time.Hour), 2
	if err := s.Save(got); err != nil {
		t.Fatal(err)
	}
	if list, _ := s.List(); list[0].ID != a.ID || list[0].Rounds != 2 {
		t.Errorf("saved change not first: %v", list[0])
	}
	if id, ok := IDOf(a.Key()); !ok || id != a.ID {
		t.Errorf("key %q gives %q, %v", a.Key(), id, ok)
	}
	for _, bad := range []string{"..", "../x", "dir-../../etc", "dir-1234567", "dir-zzzzzzzz", "fav-1a2b3c4d"} {
		if _, ok := IDOf(bad); ok {
			t.Errorf("%q taken for a direction", bad)
		}
	}
	if _, err := s.Get("../../etc"); !errors.Is(err, ErrNoDirection) {
		t.Errorf("a path read as a direction: %v", err)
	}
	if err := s.Delete(a.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(s.Folder(a.ID)); !os.IsNotExist(err) {
		t.Errorf("folder left: %v", err)
	}
	// A folder without a record it can read is passed over.
	os.MkdirAll(filepath.Join(filepath.Dir(s.Folder(b.ID)), "0badc0de"), 0o755)
	if list, _ := s.List(); len(list) != 1 || list[0].ID != b.ID {
		t.Errorf("list %v", list)
	}
}
