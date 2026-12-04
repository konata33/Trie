package directions

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A round says the tool call it is on by Claude Code's names, Codex's put so, with what it acts on: the first item read
// through Trie, the file written, the command run; checking the board is a step of its own.
func TestRoundSteps(t *testing.T) {
	type step struct {
		st           Status
		tool, target string
	}
	var got []step
	r := &Round{tools: map[string]bool{}, on: func(e Event) { got = append(got, step{e.Status, e.Tool, e.Target}) }}
	for _, l := range []string{
		`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"1","name":"mcp__trie__trie_read","input":{"targets":["fav-1a2b3c4d","fav-5e6f7a8b"]}}]}}`,
		`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"2","name":"Write","input":{"file_path":"/d/.artideck/artifacts/artboard/direction/pages/landing/a.html"}}]}}`,
		`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"3","name":"Bash","input":{"command":"adeck check --artifact artboard/direction"}}]}}`,
	} {
		r.read(strings.NewReader(l+"\n"), nil)
	}
	want := []step{{Reading, "mcp__trie__trie_read", "fav-1a2b3c4d"},
		{Drawing, "Write", "/d/.artideck/artifacts/artboard/direction/pages/landing/a.html"},
		{Checking, "Bash", "adeck check --artifact artboard/direction"}}
	if len(got) != len(want) {
		t.Fatalf("Claude Code's steps: %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("Claude Code's step %d: %+v, want %+v", i, got[i], want[i])
		}
	}

	got = nil
	c := &Round{agent: Codex, tools: map[string]bool{}, on: func(e Event) { got = append(got, step{e.Status, e.Tool, e.Target}) }}
	for _, l := range []string{
		`{"type":"item.started","item":{"id":"1","type":"mcp_tool_call","server":"trie","tool":"trie_read","arguments":{"targets":["fav-1a2b3c4d"]}}}`,
		`{"type":"item.started","item":{"id":"2","type":"command_execution","command":"bash -lc 'adeck check'"}}`,
		`{"type":"item.completed","item":{"id":"3","type":"file_change","changes":[{"path":"/d/notes.md"},{"path":"/d/.artideck/artifacts/artboard/direction/canvas.json"}]}}`,
	} {
		c.takeCodex([]byte(l))
	}
	want = []step{{Reading, "mcp__trie__trie_read", "fav-1a2b3c4d"}, {Checking, "Bash", "bash -lc 'adeck check'"},
		{Drawing, "Write", "/d/.artideck/artifacts/artboard/direction/canvas.json"}}
	if len(got) != len(want) {
		t.Fatalf("Codex's steps: %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("Codex's step %d: %+v, want %+v", i, got[i], want[i])
		}
	}
}

// A board's title is found from the page a round wrote, named from the root or from the folder; a page the canvas does
// not list yet has none.
func TestBoardTitle(t *testing.T) {
	dir := t.TempDir()
	board := BoardFolder(dir)
	if err := os.MkdirAll(board, 0o755); err != nil {
		t.Fatal(err)
	}
	canvas := `{"boards":{"r1-a":{"file":"pages/landing/editorial.html","title":"A · 纸本杂志"}}}`
	if err := os.WriteFile(filepath.Join(board, "canvas.json"), []byte(canvas), 0o644); err != nil {
		t.Fatal(err)
	}
	for file, want := range map[string]string{
		filepath.Join(board, "pages/landing/editorial.html"):                  "A · 纸本杂志",
		".artideck/artifacts/artboard/direction/pages/landing/editorial.html": "A · 纸本杂志",
		filepath.Join(board, "pages/landing/new.html"):                        "",
	} {
		if got := BoardTitle(dir, file); got != want {
			t.Errorf("%s: %q, want %q", file, got, want)
		}
	}
}
