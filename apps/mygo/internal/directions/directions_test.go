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
	// A folder without a record it can read is passed over, as is the bin the one deleted waits in.
	os.MkdirAll(filepath.Join(filepath.Dir(s.Folder(b.ID)), "0badc0de"), 0o755)
	if list, _ := s.List(); len(list) != 1 || list[0].ID != b.ID {
		t.Errorf("list %v", list)
	}
}

// A direction deleted waits in the bin, out of List and Get, until it is put back whole, a folder made at its place
// meanwhile giving way, or removed for good; Trie opening again empties the bin.
func TestDeleteRestore(t *testing.T) {
	s := Open(t.TempDir())
	at := time.Date(2026, 12, 4, 9, 0, 0, 0, time.UTC)
	a, _ := s.New("设置页", []Ref{{ID: "art-1", Added: at}}, at)
	b, _ := s.New("首页", nil, at.Add(time.Minute))
	ids := func() (out []string) {
		list, err := s.List()
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range list {
			out = append(out, d.ID)
		}
		return out
	}
	if err := s.Delete(a.ID); err != nil {
		t.Fatal(err)
	}
	if got := ids(); len(got) != 1 || got[0] != b.ID {
		t.Errorf("deleted, listed %v", got)
	}
	if _, err := s.Get(a.ID); !errors.Is(err, ErrNoDirection) {
		t.Errorf("deleted, read back: %v", err)
	}
	// Artideck starting for it as it went makes its folder again; put back, it is as it was, the last changed after b.
	if err := Mark(s.Folder(a.ID)); err != nil {
		t.Fatal(err)
	}
	if err := s.Restore(a.ID); err != nil {
		t.Fatal(err)
	}
	if got := ids(); len(got) != 2 || got[0] != b.ID || got[1] != a.ID {
		t.Errorf("put back, listed %v", got)
	}
	if got, err := s.Get(a.ID); err != nil || got.Name != "设置页" || len(got.Refs) != 1 {
		t.Errorf("put back %+v, %v", got, err)
	}
	// Removed for good, it cannot be put back; the rest stay.
	s.Delete(b.ID)
	if err := s.Purge(b.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.Restore(b.ID); err == nil {
		t.Error("put back once removed for good")
	}
	if got := ids(); len(got) != 1 || got[0] != a.ID {
		t.Errorf("one removed for good, listed %v", got)
	}
	s.Delete(a.ID)
	if err := s.PurgeAll(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(s.Folder(a.ID)), bin)); !os.IsNotExist(err) {
		t.Errorf("bin left: %v", err)
	}
	if got := ids(); len(got) != 0 {
		t.Errorf("bin emptied, listed %v", got)
	}
}
