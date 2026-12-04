package directions

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestLive draws a small direction with the reader's own Claude Code and Artideck, on a model that costs little:
// TRIE_DIRECTIONS_LIVE=haiku go test -run Live -v ./internal/directions. It spends real usage, so it is not run
// otherwise. TRIE_DIRECTIONS_RELAY names a Trie binary and library copy for its relay ("<bin> <dir>").
func TestLive(t *testing.T) {
	model := os.Getenv("TRIE_DIRECTIONS_LIVE")
	if model == "" {
		t.Skip("TRIE_DIRECTIONS_LIVE not set")
	}
	ctx := context.Background()
	tools, p := Check(ctx, LoginPath(ctx), "")
	t.Logf("tools %+v, problem %d", tools, p)
	if p != Ready {
		t.Fatalf("not ready: %d", p)
	}
	folder := t.TempDir()
	start := time.Now()
	link, err := StartBoard(ctx, tools, folder)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("board %s in %v", link, time.Since(start))
	done := make(chan Event, 1)
	r, err := Start(Options{Tools: tools, Folder: folder, Relay: liveRelay(), System: System("zh"), Model: model,
		Log: filepath.Join(folder, "round.jsonl")},
		Ask("一个深色的设置页，三个开关，要很简单。这次只画两个方向。", nil), func(e Event) {
			t.Logf("%v status=%d quiet=%v said=%q done=%v err=%v cost=%.3f", time.Since(start).Round(time.Second),
				e.Status, e.Quiet, e.Said, e.Done, e.Err, e.Cost)
			if e.Done {
				done <- e
			}
		})
	if err != nil {
		t.Fatal(err)
	}
	var last Event
	select {
	case last = <-done:
	case <-time.After(10 * time.Minute):
		r.Stop()
		last = <-done
	}
	if last.Err != nil {
		t.Fatalf("round failed: %v", last.Err)
	}
	if _, err := os.Stat(filepath.Join(BoardFolder(folder), "canvas.json")); err != nil {
		t.Errorf("no board drawn: %v", err)
	}
	mark, err := Feedback(ctx, tools, folder)
	t.Logf("feedback %q, %v; board changed %v", mark, err, BoardChanged(folder))
}

// liveRelay is the relay of TRIE_DIRECTIONS_RELAY ("<bin> <dir>"), /usr/bin/true without it.
func liveRelay() []string {
	r := os.Getenv("TRIE_DIRECTIONS_RELAY")
	i := strings.LastIndexByte(r, ' ')
	if i < 0 {
		return []string{"/usr/bin/true"}
	}
	return []string{r[:i], "mcp", "--data-dir", r[i+1:]}
}
