package directions

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeClaude is a claude that records its arguments and the message it reads, answers with out, then sleeps for
// sleep, says err on stderr and exits with code, as the test asks.
func fakeClaude(t *testing.T, out, sleep, err string, code int) (Tools, string) {
	t.Helper()
	dir := t.TempDir()
	write := func(name, s string, mode os.FileMode) string {
		p := filepath.Join(dir, name)
		if e := os.WriteFile(p, []byte(s), mode); e != nil {
			t.Fatal(e)
		}
		return p
	}
	wait := "0"
	if sleep != "" {
		if _, e := strconv.ParseFloat(sleep, 64); e != nil {
			t.Fatal(e)
		}
		wait = sleep
	}
	quote := func(s string) string { return "'" + strings.NewReplacer(`\`, `\\`, `'`, `\'`).Replace(s) + "'" } // for Perl
	// Asked to stop, it stops at once, as Claude Code does, wherever it is. A shell would not: waiting on a command, it
	// takes a SIGINT that comes as the command ends of itself for the command's, and goes on; one that comes between
	// commands may wait out the next before its trap runs. Perl runs its handler as the signal comes, cutting a read
	// or a sleep short.
	script := "#!/usr/bin/perl\n$SIG{INT} = sub { exit 130 };\n$| = 1;\nbinmode STDIN;\nbinmode STDOUT;\nlocal $/;\n" +
		"sub put { my ($path, $s) = @_; open(my $f, '>', $path) or die \"$path: $!\"; binmode $f; print $f $s; close $f }\n" +
		"sub get { my ($path) = @_; open(my $f, '<', $path) or die \"$path: $!\"; binmode $f; my $s = <$f>; close $f; " +
		"defined $s ? $s : '' }\n" +
		"put(" + quote(filepath.Join(dir, "args")) + ", join('', map { \"$_\\n\" } @ARGV));\n" +
		"my $in = <STDIN>;\nput(" + quote(filepath.Join(dir, "in")) + ", defined $in ? $in : '');\n" +
		"print get(" + quote(write("out.jsonl", out, 0o644)) + ");\n" +
		"select(undef, undef, undef, " + wait + ");\n" +
		"my $err = get(" + quote(write("err.txt", err, 0o644)) + ");\nprint STDERR \"$err\\n\" if length $err;\n" +
		"exit " + strconv.Itoa(code) + ";\n"
	claude := write("claude", script, 0o755)
	return Tools{Claude: claude, Path: "/usr/bin:/bin"}, dir
}

// collect runs a round of tools and gives what it told, waiting for it to end.
func collect(t *testing.T, tools Tools, o Options, stop bool) []Event {
	t.Helper()
	o.Tools, o.Relay = tools, []string{"/usr/bin/true"}
	if o.Folder == "" {
		o.Folder = t.TempDir()
	}
	var mu sync.Mutex
	var evs []Event
	told := make(chan struct{}, 1) // a step came with the round's session
	r, err := Start(o, "照这个风格做一个设置页", func(e Event) {
		mu.Lock()
		evs = append(evs, e)
		mu.Unlock()
		if e.Session != "" {
			select {
			case told <- struct{}{}:
			default:
			}
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if stop {
		select { // stopped once under way, however slowly the machine starts it
		case <-told:
		case <-time.After(5 * time.Second):
		}
		r.Stop()
	}
	select {
	case <-r.Done():
	case <-time.After(StopWait + 5*time.Second):
		t.Fatal("the round did not end")
	}
	mu.Lock()
	defer mu.Unlock()
	return evs
}

const goodRound = `{"type":"system","subtype":"init","session_id":"s-1"}
{"type":"user","message":{"role":"user","content":"照这个风格做一个设置页"}}
{"type":"assistant","message":{"content":[{"type":"tool_use","id":"t1","name":"mcp__trie__trie_read","input":{"targets":["fav-1a2b3c4d"]}}]}}
{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"t1","content":"…"}]}}
{"type":"assistant","message":{"content":[{"type":"tool_use","id":"t2","name":"Write","input":{"file_path":"/d/.artideck/artifacts/artboard/direction/canvas.json"}}]}}
{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"t2","content":"ok"}]}}
not json at all
{"type":"assistant","message":{"content":[{"type":"text","text":"画好了三个方向。"}]}}
{"type":"result","subtype":"success","is_error":false,"result":"画好了三个方向。","total_cost_usd":0.12,"session_id":"s-1"}
`

// A round runs Claude Code on its own: the reader's settings left out, Trie's relay alone, nothing asked; it tells the
// session, what it does as it does it, its last words and what it cost.
func TestRound(t *testing.T) {
	tools, dir := fakeClaude(t, goodRound, "", "", 0)
	evs := collect(t, tools, Options{System: "be brief"}, false)
	last := evs[len(evs)-1]
	if !last.Done || last.Err != nil || last.Session != "s-1" || last.Said != "画好了三个方向。" || last.Cost != 0.12 {
		t.Fatalf("last %+v", last)
	}
	var seen []Status
	for _, e := range evs[:len(evs)-1] {
		if e.Done {
			t.Errorf("done before the end: %+v", e)
		}
		if len(seen) == 0 || seen[len(seen)-1] != e.Status {
			seen = append(seen, e.Status)
		}
	}
	if !slices.Contains(seen, Reading) || !slices.Contains(seen, Drawing) {
		t.Errorf("statuses %v", seen)
	}
	args, _ := os.ReadFile(filepath.Join(dir, "args"))
	a := string(args)
	for _, want := range []string{"--input-format\nstream-json", "--setting-sources\nproject", "--strict-mcp-config",
		"--permission-mode\ndontAsk", "mcp__trie__trie_read", "Bash(adeck start *)", "Bash(adeck comment *)", "be brief", `"trie"`} {
		if !strings.Contains(a, want) {
			t.Errorf("arguments lack %q:\n%s", want, a)
		}
	}
	if strings.Contains(a, "--resume") {
		t.Errorf("a new direction resumed a session:\n%s", a)
	}
	in, _ := os.ReadFile(filepath.Join(dir, "in"))
	if !strings.Contains(string(in), `"type":"user"`) || !strings.Contains(string(in), "照这个风格做一个设置页") {
		t.Errorf("message %s", in)
	}
}

// A direction's next round goes on with its session.
func TestRoundResumes(t *testing.T) {
	tools, dir := fakeClaude(t, goodRound, "", "", 0)
	collect(t, tools, Options{Session: "s-0"}, false)
	if args, _ := os.ReadFile(filepath.Join(dir, "args")); !strings.Contains(string(args), "--resume\ns-0") {
		t.Errorf("not resumed:\n%s", args)
	}
}

// A round that fails says why, as the reader is told: signed out, at its limit, offline, or Claude Code's own words.
func TestRoundFailures(t *testing.T) {
	for _, c := range []struct {
		name, out, stderr string
		code              int
		want              func(error) bool
	}{
		{"signed out", `{"type":"result","subtype":"success","is_error":true,"result":"Invalid API key · Please run /login"}`,
			"", 1, func(err error) bool { return errors.Is(err, ErrSignedOut) }},
		{"limit", `{"type":"result","subtype":"success","is_error":true,"result":"Claude AI usage limit reached|1760000000"}`,
			"", 1, func(err error) bool {
				var le *LimitError
				return errors.As(err, &le) && le.Until.Equal(time.Unix(1760000000, 0))
			}},
		{"offline", "", "Error: connect ECONNREFUSED 127.0.0.1:443", 1, func(err error) bool { return errors.Is(err, ErrOffline) }},
		// As Claude Code 2.1 ends a round whose session it cleared.
		{"no session", `{"type":"result","subtype":"error_during_execution","is_error":true,"num_turns":0,"session_id":"s-0"}`,
			"No conversation found with session ID: s-0", 1, func(err error) bool { return errors.Is(err, ErrNoSession) }},
		{"other", "", "Error: something else entirely", 1, func(err error) bool {
			return err != nil && strings.Contains(err.Error(), "something else")
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			tools, _ := fakeClaude(t, c.out+"\n", "", c.stderr, c.code)
			evs := collect(t, tools, Options{}, false)
			if last := evs[len(evs)-1]; !last.Done || !c.want(last.Err) {
				t.Errorf("ended %+v", last)
			}
		})
	}
}

// Stopped, a round ends with what it started, well within StopWait, and says it was stopped.
func TestRoundStops(t *testing.T) {
	tools, _ := fakeClaude(t, `{"type":"system","subtype":"init","session_id":"s-1"}`+"\n", "30", "", 0)
	start := time.Now()
	evs := collect(t, tools, Options{}, true)
	if last := evs[len(evs)-1]; !last.Done || !errors.Is(last.Err, ErrStopped) || last.Session != "s-1" {
		t.Errorf("ended %+v", last)
	}
	if d := time.Since(start); d > StopWait {
		t.Errorf("took %v to stop", d)
	}
}

// A round that says nothing for a while, no tool running, is quiet until it speaks or ends; one waiting on a tool is not.
func TestRoundQuiet(t *testing.T) {
	// Long enough that starting the fake is not taken for silence.
	quietAfter, quietTick = 500*time.Millisecond, 20*time.Millisecond
	t.Cleanup(func() { quietAfter, quietTick = QuietAfter, 10*time.Second })
	tools, _ := fakeClaude(t, `{"type":"system","subtype":"init","session_id":"s-1"}`+"\n", "1.5", "", 0)
	evs := collect(t, tools, Options{}, false)
	if !slices.ContainsFunc(evs, func(e Event) bool { return e.Quiet }) {
		t.Errorf("never quiet: %+v", evs)
	}
	if last := evs[len(evs)-1]; last.Quiet {
		t.Errorf("still quiet at the end: %+v", last)
	}
	busy := `{"type":"system","subtype":"init","session_id":"s-1"}
{"type":"assistant","message":{"content":[{"type":"tool_use","id":"t1","name":"Bash","input":{"command":"adeck start"}}]}}
`
	tools, _ = fakeClaude(t, busy, "1.5", "", 0)
	if evs := collect(t, tools, Options{}, false); slices.ContainsFunc(evs, func(e Event) bool { return e.Quiet }) {
		t.Errorf("quiet while a tool ran: %+v", evs)
	}
}
