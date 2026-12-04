//go:build darwin || linux

package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// One app at a time: a second lock on a library is refused until the first
// lets go.
func TestLockLibrary(t *testing.T) {
	dir := t.TempDir()
	first, err := lockLibrary(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := lockLibrary(dir); !errors.Is(err, errHeld) {
		t.Errorf("a second lock: %v", err)
	}
	first.Close()
	again, err := lockLibrary(dir)
	if err != nil {
		t.Fatalf("after the first let go: %v", err)
	}
	again.Close()
}

// A folder whose library.sqlite links to the real library's is the real library: a run from source refuses it, and
// its lock is the real library's.
func TestLinkedDatabaseIsTheRealLibrary(t *testing.T) {
	home := t.TempDir()
	real := filepath.Join(home, "Library", "Application Support", "Trie")
	copy := filepath.Join(home, "copy")
	for _, dir := range []string{real, copy} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(real, "library.sqlite"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(real, "library.sqlite"), filepath.Join(copy, "library.sqlite")); err != nil {
		t.Fatal(err)
	}
	if _, err := dataDir(copy, home, false); err == nil {
		t.Error("a run from source opens a folder linked to the real library")
	}
	held, err := lockLibrary(real)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	if again, err := lockLibrary(copy); !errors.Is(err, errHeld) {
		if again != nil {
			again.Close()
		}
		t.Errorf("the linked folder's lock is not the real library's: %v", err)
	}
}
