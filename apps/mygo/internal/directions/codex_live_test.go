package directions

import (
	"cmp"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestLiveCodexSandbox runs commands in the sandbox a Codex round's run in, with the reader's own Codex, Node.js and
// Artideck: TRIE_DIRECTIONS_CODEX_SANDBOX=1 go test -run LiveCodexSandbox -v ./internal/directions. It asks no model.
func TestLiveCodexSandbox(t *testing.T) {
	if os.Getenv("TRIE_DIRECTIONS_CODEX_SANDBOX") == "" {
		t.Skip("TRIE_DIRECTIONS_CODEX_SANDBOX not set")
	}
	folder := t.TempDir()
	ctx := context.Background()
	tools, _ := Check(ctx, LoginPath(ctx), "")
	if p := tools.Problem(Codex); p != Ready {
		t.Fatalf("not ready: %d (%+v)", p, tools)
	}
	t.Logf("node %s, reads %q, PATH %s", tools.Node, tools.codexReads(), tools.codexPath())
	if err := Mark(folder); err != nil { // as a round's folder is: Artideck's project
		t.Fatal(err)
	}
	run := func(script string) (string, error) {
		cmd := exec.Command(tools.Codex, "sandbox", "-c", `default_permissions="trie"`, "-c",
			"permissions={trie="+tools.codexPermissions()+"}", "-P", "trie", "-C", folder, "--", "/bin/sh", "-c", script)
		cmd.Dir = folder
		cmd.Env = Tools{Path: tools.codexPath()}.Env() // as shell_environment_policy sets it in a round
		out, err := cmd.CombinedOutput()
		t.Logf("%s: %v\n%s", script, err, out)
		return string(out), err
	}
	if out, err := run("echo drawn > sandbox.txt && cat sandbox.txt"); err != nil || !strings.Contains(out, "drawn") {
		t.Error("cannot write its folder")
	}
	if _, err := run("touch ../outside-the-folder"); err == nil {
		t.Error("writes beside its folder")
	}
	if _, err := run("mkdir -p rounds/001"); err == nil {
		t.Error("writes the rounds Trie keeps")
	}
	home, _ := os.UserHomeDir()
	if _, err := run("ls '" + filepath.Join(home, "Documents") + "'"); err == nil {
		t.Error("reads the reader's documents")
	}
	if out, err := run("node --version && adeck --version && adeck start --artifact " + Board + " --help | head -3"); err != nil ||
		!strings.Contains(out, tools.ArtideckVersion) || !strings.Contains(out, "Usage: adeck start") {
		t.Error("cannot run Artideck")
	}
	run(`touch "$TMPDIR/trie-sandbox-probe" && echo "TMPDIR writable"; touch /tmp/trie-sandbox-probe && echo "/tmp writable"`)
}

// TestLiveCodex has the reader's own Codex draw a round in the direction folder TRIE_DIRECTIONS_LIVE_CODEX names, a copy
// of one: TRIE_DIRECTIONS_LIVE_CODEX=<folder> go test -run 'LiveCodex$' -v ./internal/directions. It spends real usage, at
// low reasoning effort, so it is not run otherwise. TRIE_DIRECTIONS_LIVE_SESSION goes on with a session,
// TRIE_DIRECTIONS_LIVE_WORDS are the reader's words, TRIE_DIRECTIONS_RELAY names a Trie binary and library copy for the
// relay ("<bin> <dir>").
func TestLiveCodex(t *testing.T) {
	folder := os.Getenv("TRIE_DIRECTIONS_LIVE_CODEX")
	if folder == "" {
		t.Skip("TRIE_DIRECTIONS_LIVE_CODEX not set")
	}
	codexTrial = []string{"-c", `model_reasoning_effort="low"`}
	t.Cleanup(func() { codexTrial = nil })
	ctx := context.Background()
	tools, _ := Check(ctx, LoginPath(ctx), "")
	t.Logf("tools %+v", tools)
	if p := tools.Problem(Codex); p != Ready {
		t.Fatalf("not ready: %d", p)
	}
	start := time.Now()
	link, err := StartBoard(ctx, tools, folder)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("board %s in %v", link, time.Since(start))
	words := cmp.Or(os.Getenv("TRIE_DIRECTIONS_LIVE_WORDS"), "画板上第二个方向的主色换成深绿色，其余不动。")
	done := make(chan Event, 1)
	r, err := Start(Options{Agent: Codex, Tools: tools, Folder: folder, Relay: liveRelay(), System: SystemFor(Codex, "zh"),
		Session: os.Getenv("TRIE_DIRECTIONS_LIVE_SESSION"), Log: filepath.Join(folder, "rounds.jsonl")},
		Ask(words, nil), func(e Event) {
			t.Logf("%v session=%s status=%d quiet=%v said=%q done=%v err=%v", time.Since(start).Round(time.Second),
				e.Session, e.Status, e.Quiet, e.Said, e.Done, e.Err)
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
	case <-time.After(8 * time.Minute):
		r.Stop()
		last = <-done
	}
	if last.Err != nil {
		t.Fatalf("round failed: %v", last.Err)
	}
	if !BoardWritten(folder) {
		t.Error("no board drawn")
	}
}
