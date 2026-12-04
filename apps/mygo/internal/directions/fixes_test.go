package directions

import (
	"context"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// Artideck's start answer is taken for the board only when it links to this Mac.
func TestStartLinkOnlyOnThisMac(t *testing.T) {
	for out, want := range map[string]string{
		`{"command":"start","outcome":"success","data":{"url":"https://example.invalid/board"}}`:                   "",
		`{"command":"start","outcome":"success","data":{"url":"file:///tmp/board"}}`:                               "",
		`{"command":"start","outcome":"success","data":{"url":"http://127.0.0.1:27329/board"}}`:                    "http://127.0.0.1:27329/board",
		`{"command":"start","outcome":"success","data":{"localUrl":"http://localhost:27329/b","url":"https://x"}}`: "http://localhost:27329/b",
		`{"command":"start","outcome":"success","data":{"url":"http://[::1]:27329/board"}}`:                        "http://[::1]:27329/board",
	} {
		if got := startLink([]byte(out)); got != want {
			t.Errorf("startLink(%s) = %q, want %q", out, got, want)
		}
	}
}

// A result Claude Code marks as an error fails the round, whatever it says.
func TestRoundErrorResultFails(t *testing.T) {
	out := `{"type":"result","subtype":"error_during_execution","is_error":true,"errors":["could not draw"]}` + "\n"
	tools, _ := fakeClaude(t, out, "", "", 1)
	events := collect(t, tools, Options{}, false)
	if last := events[len(events)-1]; !last.Done || last.Err == nil {
		t.Fatalf("a failed result ended the round as drawn: %+v", last)
	}
}

// A listing of the board's comments that failed is an error, not a board with nothing new on it.
func TestFeedbackFailedListing(t *testing.T) {
	folder := t.TempDir()
	stub := filepath.Join(folder, "feedback-stub")
	script := "#!/bin/sh\necho '{\"command\":\"comment.list\",\"outcome\":\"error\"}'\nexit 1\n"
	if err := os.WriteFile(stub, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	if mark, err := Feedback(context.Background(), Tools{Artideck: stub}, folder); err == nil {
		t.Fatalf("a failed listing read as the mark %q", mark)
	}
}

// A round put back on the board that cannot be copied whole leaves the board as it was.
func TestShowRoundKeepsBoardOnCopyError(t *testing.T) {
	folder := t.TempDir()
	live, saved := BoardFolder(folder), roundFolder(folder, 1)
	for _, dir := range []string{live, saved, filepath.Join(saved, "asset-directory")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	canvas := filepath.Join(live, "canvas.json")
	for path, data := range map[string]string{canvas: "current", filepath.Join(saved, "canvas.json"): "older"} {
		if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// A link to a folder, which the copy reads as a file and fails on.
	if err := os.Symlink("asset-directory", filepath.Join(saved, "assets")); err != nil {
		t.Fatal(err)
	}
	if err := ShowRound(folder, 1); err == nil {
		t.Fatal("the copy did not fail")
	}
	if data, err := os.ReadFile(canvas); err != nil || string(data) != "current" {
		t.Fatalf("the board became %q, read error %v", data, err)
	}
}

// Before its first round, going back empties the board.
func TestEmptyBoard(t *testing.T) {
	folder := t.TempDir()
	board := BoardFolder(folder)
	if err := os.MkdirAll(filepath.Join(board, "pages"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"canvas.json", "properties.json"} {
		if err := os.WriteFile(filepath.Join(board, name), []byte("unfinished"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := EmptyBoard(folder); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"canvas.json", "pages"} {
		if _, err := os.Lstat(filepath.Join(board, name)); !os.IsNotExist(err) {
			t.Errorf("%s is still on the board: %v", name, err)
		}
	}
	if _, err := os.Stat(filepath.Join(board, "properties.json")); err != nil {
		t.Errorf("what Artideck keeps of its own went too: %v", err)
	}
}

// A round ends with its process: what it started and left holding its output does not keep it going.
func TestRoundEndsWithItsProcess(t *testing.T) {
	folder := t.TempDir()
	stub := filepath.Join(folder, "round-stub")
	script := "#!/bin/sh\ncat >/dev/null\n/bin/sleep 15 &\n" +
		`echo '{"type":"result","subtype":"success","is_error":false,"session_id":"test"}'` + "\nexit 0\n"
	if err := os.WriteFile(stub, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	said := make(chan struct{}, 1)
	r, err := Start(Options{Tools: Tools{Claude: stub, Path: "/usr/bin:/bin"}, Folder: folder,
		Relay: []string{"/usr/bin/true"}}, "draw", func(e Event) {
		if e.Session == "test" && !e.Done {
			said <- struct{}{}
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		syscall.Kill(-r.cmd.Process.Pid, syscall.SIGKILL)
		select {
		case <-r.Done():
		case <-time.After(time.Second):
		}
	})
	select {
	case <-said:
	case <-time.After(3 * time.Second):
		t.Fatal("the round's result never came")
	}
	select {
	case <-r.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("the round went on after its process, what it left running holding its output")
	}
}

// A round stopped ends what it started too, its own process gone or not.
func TestStoppedRoundEndsWhatItStarted(t *testing.T) {
	folder := t.TempDir()
	stub := filepath.Join(folder, "round-stub")
	script := `#!/bin/sh
cat >/dev/null
trap 'exit 130' INT
(
  trap '' INT
  : > child-ready
  exec /bin/sleep 15
) </dev/null >/dev/null 2>&1 &
while [ ! -e child-ready ]; do /bin/sleep 0.01; done
echo '{"type":"system","subtype":"init","session_id":"test"}'
wait
`
	if err := os.WriteFile(stub, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	ready := make(chan struct{}, 1)
	r, err := Start(Options{Tools: Tools{Claude: stub, Path: "/usr/bin:/bin"}, Folder: folder,
		Relay: []string{"/usr/bin/true"}}, "draw", func(e Event) {
		if e.Session == "test" && !e.Done {
			ready <- struct{}{}
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	group := r.cmd.Process.Pid
	t.Cleanup(func() { syscall.Kill(-group, syscall.SIGKILL) })
	select {
	case <-ready:
	case <-time.After(3 * time.Second):
		t.Fatal("the round did not start")
	}
	r.Stop()
	for end := time.Now().Add(StopWait + time.Second); time.Now().Before(end); time.Sleep(25 * time.Millisecond) {
		if syscall.Kill(-group, 0) == syscall.ESRCH {
			return
		}
	}
	t.Fatal("what the stopped round started was still running after the stop's deadline")
}
