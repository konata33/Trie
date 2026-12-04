package triemcp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"trie/internal/packstore"
)

// A direction the reader finalized is found by its kind under the dir- id find gives, and read by it: its references
// among its facts, its description as its text.
func TestDirections(t *testing.T) {
	lib := library(t)
	const id = "dir:0a1b2c3d"
	p := lib.add(id, "", "Trie", time.Now().Add(time.Hour), packstore.Manifest{Shape: packstore.ShapeDirection, Name: "深夜仪器",
		From: "Trie", Facts: []packstore.Fact{{Label: "References", Values: []string{`- fav-1a2b3c4d "Antimetal" (MaxiBestOf)`}}},
		Text: &packstore.Text{File: "DESIGN.md", Chars: 30}})
	if err := os.WriteFile(filepath.Join(p, "DESIGN.md"), []byte("# 深夜仪器\n\nColours: #141414 for the ground."), 0o644); err != nil {
		t.Fatal(err)
	}
	lib.item(id).Favorite = false
	s := NewServer(lib)
	dir := "dir-" + hash(id)
	if got := lib.item(id).Key(); got != dir {
		t.Fatalf("key %q", got)
	}
	r := callTool(t, s, findName, map[string]any{"kind": "direction"})
	has(t, r, "1 of the 8 favourites in Trie match kind direction", "- "+dir+" · 深夜仪器 · direction · from Trie")
	if strings.Contains(r.text, key("antimetal")) {
		t.Errorf("not only directions:\n%s", r.text)
	}
	has(t, callTool(t, s, findName, nil), dir) // among the favourites, newest first
	r = callTool(t, s, readName, map[string]any{"targets": []string{dir}})
	has(t, r, "深夜仪器", "References", "Antimetal", "Colours: #141414 for the ground.")
}
