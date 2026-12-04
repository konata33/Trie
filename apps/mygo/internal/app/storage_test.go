package app

import (
	"os"
	"path/filepath"
	"testing"
)

// The library's use of the disk by kind: the picture folders, and the rest of its folder; folders known in any case.
func TestReadStorage(t *testing.T) {
	dir := t.TempDir()
	a := &App{opt: Options{DataDir: dir, Sync: true, Post: func(fn func()) { fn() }}}
	must(t, os.MkdirAll(filepath.Join(dir, "thumbs"), 0o755))
	must(t, os.WriteFile(filepath.Join(dir, "thumbs", "a.jpg"), make([]byte, 100), 0o644))
	must(t, os.MkdirAll(filepath.Join(dir, "Recordings"), 0o755))
	must(t, os.WriteFile(filepath.Join(dir, "Recordings", "r.mp4"), make([]byte, 20), 0o644))
	// What Explore downloaded, kept in the library's folder when the caches folder could not be had, is neither.
	must(t, os.MkdirAll(filepath.Join(dir, "Explore-Works"), 0o755))
	must(t, os.WriteFile(filepath.Join(dir, "Explore-Works", "w.jpg"), make([]byte, 400), 0o644))
	must(t, os.WriteFile(filepath.Join(dir, "explore-cache.json"), make([]byte, 30), 0o644))
	must(t, os.WriteFile(filepath.Join(dir, ".explore-cache.json.123"), make([]byte, 700), 0o644))
	must(t, os.WriteFile(filepath.Join(dir, "library.sqlite"), make([]byte, 50), 0o644))
	var got storageUse
	a.readStorage(func(u storageUse) { got = u })
	if got.Pictures != 120 || got.Library != 50 {
		t.Errorf("use %+v", got)
	}
}

// prefs.json from before still loads.
func TestReadPrefsOld(t *testing.T) {
	dir := t.TempDir()
	must(t, os.WriteFile(filepath.Join(dir, prefsFile), []byte(`{"keepDays": 0, "welcomed": true}`), 0o644))
	if !readPrefs(dir).Welcomed {
		t.Error("an old prefs.json did not load")
	}
}
