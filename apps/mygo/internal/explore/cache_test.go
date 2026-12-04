package explore

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"trie/internal/fetch"
)

// What Explore downloaded moves out of the library into the system's caches folder, the library's own folder there;
// the folders of libraries no longer found go, and anything else there stays. A link among them is dropped, never
// followed.
func TestCacheDir(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	lib, other, elsewhere := filepath.Join(home, "lib"), filepath.Join(home, "other"), filepath.Join(home, "elsewhere")
	write(t, filepath.Join(lib, "library.sqlite"), []byte("db"))
	write(t, filepath.Join(lib, "explore-cache.json"), []byte("{}"))
	write(t, filepath.Join(lib, "explore-works", "a-1200.jpg"), []byte("work"))
	write(t, filepath.Join(other, "library.sqlite"), []byte("db"))
	write(t, filepath.Join(elsewhere, "site.example-400.jpg"), []byte("someone's"))
	if err := os.Symlink(elsewhere, filepath.Join(lib, "explore-shots")); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(home, "Library", "Caches", "Trie")
	write(t, filepath.Join(root, "gone", libraryFile), []byte(filepath.Join(home, "removed")))
	write(t, filepath.Join(root, "kept", libraryFile), []byte(other))
	write(t, filepath.Join(root, "unnamed", "x"), []byte("x"))
	write(t, filepath.Join(root, "0123456789abcdef.sock"), nil)
	sum := sha1.Sum([]byte(lib))
	want := filepath.Join(root, hex.EncodeToString(sum[:8]))
	// A link where the folder names its library: replaced, and what it led to left as it was.
	write(t, filepath.Join(elsewhere, "note"), []byte("mine"))
	if err := os.MkdirAll(want, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(elsewhere, "note"), filepath.Join(want, libraryFile)); err != nil {
		t.Fatal(err)
	}

	dir, err := CacheDir(lib)
	if err != nil {
		t.Fatal(err)
	}
	if dir != want {
		t.Fatalf("kept in %s", dir)
	}
	for file, want := range map[string]string{"explore-cache.json": "{}", "explore-works/a-1200.jpg": "work", libraryFile: lib} {
		if data, err := os.ReadFile(filepath.Join(dir, file)); err != nil || string(data) != want {
			t.Errorf("%s: %q, %v", file, data, err)
		}
	}
	if info, err := os.Lstat(filepath.Join(dir, libraryFile)); err != nil || !info.Mode().IsRegular() {
		t.Errorf("the library's name is not a file of the cache's own: %v", err)
	}
	for _, name := range Cached {
		if _, err := os.Lstat(filepath.Join(lib, name)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s left in the library: %v", name, err)
		}
	}
	if _, err := os.Lstat(filepath.Join(dir, "explore-shots")); !errors.Is(err, os.ErrNotExist) {
		t.Error("a link moved into the cache")
	}
	for file, want := range map[string]string{filepath.Join(lib, "library.sqlite"): "db",
		filepath.Join(elsewhere, "site.example-400.jpg"): "someone's", filepath.Join(elsewhere, "note"): "mine"} {
		if data, err := os.ReadFile(file); err != nil || string(data) != want {
			t.Errorf("%s: %q, %v", file, data, err)
		}
	}
	for name, stays := range map[string]bool{"gone": false, "kept": true, "unnamed": true, "0123456789abcdef.sock": true} {
		if _, err := os.Lstat(filepath.Join(root, name)); (err == nil) != stays {
			t.Errorf("%s: %v", name, err)
		}
	}

	// Again, once moved: what an older copy of the app left in the library goes, and what is kept stays.
	write(t, filepath.Join(lib, "explore-works", "b-1200.jpg"), []byte("old"))
	if again, err := CacheDir(lib); err != nil || again != dir {
		t.Fatalf("again: %s, %v", again, err)
	}
	if _, err := os.Lstat(filepath.Join(lib, "explore-works")); !errors.Is(err, os.ErrNotExist) {
		t.Error("an older copy's pictures left in the library")
	}
	if _, err := os.Stat(filepath.Join(dir, "explore-works", "a-1200.jpg")); err != nil {
		t.Error("the kept picture went:", err)
	}
}

// kept writes a file of size bytes under dir, last shown and written at those times.
func kept(t *testing.T, dir, name string, size int, shown, written time.Time) {
	t.Helper()
	f := filepath.Join(dir, name)
	write(t, f, make([]byte, size))
	if err := os.Chtimes(f, shown, written); err != nil {
		t.Fatal(err)
	}
}

// exist fails the test for each of names under dir that is not, or is, there.
func exist(t *testing.T, dir string, there bool, names ...string) {
	t.Helper()
	for _, n := range names {
		if _, err := os.Stat(filepath.Join(dir, n)); (err == nil) != there {
			t.Errorf("%s: there %v, want %v", n, err == nil, there)
		}
	}
}

// trim removes the least recently shown first, by when each was shown, not written; a site's two first screens go
// together, as last shown either; files being written, marks of failed captures, those kept and links stay.
func TestTrim(t *testing.T) {
	dir := t.TempDir()
	at := time.Now().Add(-time.Hour).Truncate(time.Second)
	h := func(n int) time.Time { return at.Add(time.Duration(n) * time.Hour) }
	kept(t, dir, "explore-works/w1-1200.jpg", 100, h(-3), h(0))
	kept(t, dir, "explore-works/w2-1200.jpg", 100, h(-1), h(-2))
	kept(t, dir, "explore-works/w3-1200.jpg", 100, h(0), h(-9))
	kept(t, dir, "explore-shots/site.example-400.jpg", 50, h(-4), h(-9))
	kept(t, dir, "explore-shots/site.example-1280.jpg", 150, h(-2), h(-9))
	kept(t, dir, "explore-shots/site.example.failed", 0, h(-9), h(-9))
	kept(t, dir, "explore-works/.w4-1200.jpg.123", 1000, h(-9), h(-9))
	kept(t, dir, "explore-shots/room.example-400.jpg", 500, h(-9), h(-9))
	kept(t, dir, "explore-shots/room.example-1280.jpg", 500, h(-9), h(-9))
	keep := map[string]bool{filepath.Join(dir, "explore-shots", "room.example-1280.jpg"): true}

	trim(dir, 1500, keep) // all of it fits
	exist(t, dir, true, "explore-works/w1-1200.jpg", "explore-shots/site.example-400.jpg")
	// The site's small screen was shown longest ago, but its large one after w1: w1 goes, and is enough.
	trim(dir, 1460, keep)
	exist(t, dir, false, "explore-works/w1-1200.jpg")
	exist(t, dir, true, "explore-works/w2-1200.jpg", "explore-works/w3-1200.jpg", "explore-shots/site.example-400.jpg",
		"explore-shots/site.example-1280.jpg", "explore-shots/room.example-400.jpg")
	trim(dir, 1260, keep)
	exist(t, dir, false, "explore-shots/site.example-400.jpg", "explore-shots/site.example-1280.jpg")
	exist(t, dir, true, "explore-works/w2-1200.jpg", "explore-works/w3-1200.jpg", "explore-shots/site.example.failed",
		"explore-works/.w4-1200.jpg.123", "explore-shots/room.example-400.jpg", "explore-shots/room.example-1280.jpg")

	// A folder that is a link is not trimmed: what it leads to is not the cache's.
	elsewhere, linked := t.TempDir(), t.TempDir()
	kept(t, elsewhere, "w-1200.jpg", 100, h(-9), h(-9))
	if err := os.Symlink(elsewhere, filepath.Join(linked, "explore-works")); err != nil {
		t.Fatal(err)
	}
	trim(linked, 0, nil)
	exist(t, elsewhere, true, "w-1200.jpg")
}

// One that cannot be removed still takes its room, and the next goes in its stead.
func TestTrimCountsWhatGoes(t *testing.T) {
	dir := t.TempDir()
	at := time.Now().Add(-time.Hour).Truncate(time.Second)
	kept(t, dir, "explore-works/w1-1200.jpg", 100, at.Add(-3*time.Hour), at)
	kept(t, dir, "explore-shots/a.example-400.jpg", 100, at.Add(-2*time.Hour), at)
	kept(t, dir, "explore-shots/a.example-1280.jpg", 100, at.Add(-2*time.Hour), at)
	kept(t, dir, "explore-shots/b.example-400.jpg", 100, at, at)
	kept(t, dir, "explore-shots/b.example-1280.jpg", 100, at, at)
	works := filepath.Join(dir, "explore-works")
	if err := os.Chmod(works, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(works, 0o755) })
	trim(dir, 420, nil)
	exist(t, dir, true, "explore-works/w1-1200.jpg", "explore-shots/b.example-400.jpg")
	exist(t, dir, false, "explore-shots/a.example-400.jpg", "explore-shots/a.example-1280.jpg")
}

// Service.Trim keeps the first screens of the design room's sites, the catalog's and those galleries featured, which
// Start would take again at once; and reads none of them.
func TestTrimKeepsTheDesignRoom(t *testing.T) {
	dir := t.TempDir()
	writeCatalog(t, dir, catalogEntry{ID: "gallery", Name: "Gallery", Kind: "site", Section: "设计灵感",
		HomeURL: "https://gallery.example/", Host: "gallery.example", FeedURL: ptr("https://gallery.example/feed")})
	write(t, filepath.Join(dir, "explore-cache.json"), []byte(`{"https://gallery.example/feed": {"at": 1, "posts": [],
		"sites": [{"url": "https://featured.example/", "title": "Featured", "publishedAt": null}]}}`))
	s := service(t, Options{Resources: dir, Cache: filepath.Join(dir, "explore-cache.json")})
	old := time.Now().Add(-48 * time.Hour).Truncate(time.Second)
	for _, site := range []string{"gallery.example", "featured.example", "gone.example"} {
		for _, width := range []string{"-400.jpg", "-1280.jpg"} {
			kept(t, dir, "explore-shots/"+site+width, 100, old, old)
		}
	}
	kept(t, dir, "explore-works/w-1200.jpg", 100, time.Now(), old)
	s.Trim(100)
	exist(t, dir, true, "explore-shots/gallery.example-400.jpg", "explore-shots/gallery.example-1280.jpg",
		"explore-shots/featured.example-400.jpg", "explore-shots/featured.example-1280.jpg")
	exist(t, dir, false, "explore-shots/gone.example-400.jpg", "explore-shots/gone.example-1280.jpg",
		"explore-works/w-1200.jpg")
	info, err := os.Stat(filepath.Join(dir, "explore-shots", "featured.example-400.jpg"))
	if err != nil || !lastShown(info).Equal(old) {
		t.Errorf("a first screen read as Explore opens, as though shown: %v", err)
	}
}

// A kept picture or first screen that is read is marked shown now; a first screen keeps the time it was taken.
func TestShownWhenRead(t *testing.T) {
	dir := t.TempDir()
	old := time.Now().Add(-72 * time.Hour).Truncate(time.Second)
	src := "https://cdn.example/kept.jpg"
	sum := sha1.Sum([]byte(src))
	work := filepath.Join(dir, "explore-works", hex.EncodeToString(sum[:])+"-1200.jpg")
	shot := ShotFile(filepath.Join(dir, "explore-shots"), "site.example", 400)
	for _, f := range []string{work, shot} {
		write(t, f, jpegOf(40, 30))
		if err := os.Chtimes(f, old, old); err != nil {
			t.Fatal(err)
		}
	}
	offline := func(context.Context, string, func(string) bool, int) (*fetch.Response, error) {
		return nil, errors.New("offline")
	}
	s := service(t, Options{Resources: dir, Cache: filepath.Join(dir, "explore-cache.json"), Fetch: offline})
	if s.Picture(context.Background(), src) == "" {
		t.Fatal("the kept picture was not read")
	}
	s.mu.Lock()
	read := s.captured("site.example", 400)
	s.mu.Unlock()
	if read == nil {
		t.Fatal("the kept first screen was not read")
	}
	for _, f := range []string{work, shot} {
		info, err := os.Stat(f)
		if err != nil {
			t.Fatal(err)
		}
		if !info.ModTime().Equal(old) || time.Since(lastShown(info)) > time.Minute {
			t.Errorf("%s: written %v, shown %v", filepath.Base(f), info.ModTime(), lastShown(info))
		}
	}
}
