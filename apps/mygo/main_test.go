package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Run from source, the window opens a copy of the library, never the real
// one; built as Trie.app, it opens the real one unless told another.
func TestDataDir(t *testing.T) {
	home := t.TempDir()
	real := filepath.Join(home, "Library", "Application Support", "Trie")
	if err := os.MkdirAll(real, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(home, "link")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	for _, refused := range []string{"", "relative/dir", real, real + "/", strings.ToLower(real), filepath.Join(real, "sub"), link,
		filepath.Join(real, "..", "Trie")} {
		if _, err := dataDir(refused, home, false); err == nil {
			t.Errorf("%q was taken", refused)
		}
	}
	copy := filepath.Join(home, "copy")
	for _, release := range []bool{false, true} {
		if dir, err := dataDir(copy+"/", home, release); err != nil || dir != copy {
			t.Errorf("a copy, release %v: %q, %v", release, dir, err)
		}
	}
	if dir, err := dataDir("", home, true); err != nil || dir != real {
		t.Errorf("Trie.app: %q, %v", dir, err)
	}
	if _, err := dataDir(real, home, true); err == nil {
		t.Error("TRIE_DATA_DIR named the real library and was taken")
	}
}

// Trie mcp reads the library --data-dir names; without it a release build reads
// the real one, and a development build reads only a copy.
func TestMCPDir(t *testing.T) {
	home := t.TempDir()
	real := filepath.Join(home, "Library", "Application Support", "Trie")
	copy := filepath.Join(home, "copy")
	for _, c := range []struct {
		args    []string
		release bool
		want    string
	}{
		{nil, true, real},
		{[]string{"--data-dir", copy + "/"}, true, copy},
		{[]string{"--data-dir", real}, true, real},
		{[]string{"--data-dir", copy}, false, copy},
	} {
		if dir, err := mcpDir(c.args, home, c.release); err != nil || dir != c.want {
			t.Errorf("%v, release %v: %q, %v", c.args, c.release, dir, err)
		}
	}
	for _, c := range []struct {
		args    []string
		release bool
	}{{nil, false}, {[]string{"--data-dir", "rel"}, true}, {[]string{"--data-dir", "rel"}, false}, {[]string{"--data-dir", real}, false}} {
		if dir, err := mcpDir(c.args, home, c.release); err == nil {
			t.Errorf("%v, release %v: took %q", c.args, c.release, dir)
		}
	}
}

// MYGO_ENV=production makes MyGo count a run from source as a release; it still opens only a copy of the library.
func TestProductionEnvironmentIsNoRelease(t *testing.T) {
	t.Setenv("MYGO_ENV", "production")
	if release() {
		t.Error("a run from source with MYGO_ENV=production opens the real library")
	}
}

// A copy whose database links to the file the real library's own links to, wherever that lies, is the real library.
func TestRelocatedRealDatabaseIsTheRealLibrary(t *testing.T) {
	home := t.TempDir()
	real := filepath.Join(home, "Library", "Application Support", "Trie")
	dev := filepath.Join(home, "copy")
	target := filepath.Join(home, "relocated.sqlite")
	for _, p := range []string{real, dev} {
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(target, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{real, dev} {
		if err := os.Symlink(target, database(p)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := dataDir(dev, home, false); err == nil {
		t.Fatal("opened")
	}
}
