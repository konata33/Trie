package packstore

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
)

// A manifest round-trips, and names the files an agent may read: the text, every screen of a picture, a film's stills
// and its sheet.
func TestManifest(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "pack")
	m := Manifest{Shape: ShapeWork, Name: "New", Text: &Text{File: "text.md", Chars: 3},
		Pictures: []Picture{{ID: "p01", Files: []string{"pictures/01.jpg"}},
			{ID: "p02", Files: []string{"pictures/02-01.jpg", "pictures/02-02.jpg"}}},
		Films: []Film{{ID: "f01", Stills: []Still{{File: "frames/01/01-0.00s.jpg"}}, Sheet: "frames/01/sheet.jpg"}}}
	if err := WriteManifest(dir, m); err != nil {
		t.Fatal(err)
	}
	got, err := ReadManifest(os.DirFS(dir))
	if err != nil || got.Version != ManifestVersion || got.Name != "New" || got.Shape != ShapeWork {
		t.Fatalf("manifest %+v %v", got, err)
	}
	want := []string{"text.md", "pictures/01.jpg", "pictures/02-01.jpg", "pictures/02-02.jpg", "frames/01/01-0.00s.jpg",
		"frames/01/sheet.jpg"}
	if files := got.Files(); !slices.Equal(files, want) {
		t.Errorf("files %q", files)
	}
	if _, err := ReadManifest(os.DirFS(t.TempDir())); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a pack without a manifest: %v", err)
	}
	os.WriteFile(filepath.Join(dir, ManifestFile), []byte("{nope"), 0o644)
	if _, err := ReadManifest(os.DirFS(dir)); err == nil {
		t.Error("a broken manifest read")
	}
}

// A file is never written through a link out of its folder, and many writers of one file leave it whole.
func TestWritesStayInside(t *testing.T) {
	dir, out := t.TempDir(), t.TempDir()
	victim := filepath.Join(out, "victim.json")
	os.WriteFile(victim, []byte("keep"), 0o644)
	in := IntegrationDir(dir)
	os.MkdirAll(in, 0o755)
	// A link where a fixed temporary name could be, and a link as the file itself.
	os.Symlink(victim, filepath.Join(in, ".links.json.tmp"))
	os.Symlink(victim, filepath.Join(in, "links.json"))
	if err := WriteFile(filepath.Join(in, "links.json"), []byte("{}")); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(victim); string(data) != "keep" {
		t.Fatalf("wrote out of the library: %q", data)
	}
	if data, _ := os.ReadFile(filepath.Join(in, "links.json")); string(data) != "{}" {
		t.Fatalf("links.json is %q", data)
	}

	var wg sync.WaitGroup
	path := filepath.Join(dir, "prefs.json")
	for i := range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := WriteFile(path, []byte(strings.Repeat("p", 1000*(i%3+1)))); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if data, err := os.ReadFile(path); err != nil || len(data)%1000 != 0 || strings.Trim(string(data), "p") != "" {
		t.Errorf("%d bytes, %v", len(data), err)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, ".*.tmp")); len(left) != 0 {
		t.Errorf("left %v", left)
	}
}
