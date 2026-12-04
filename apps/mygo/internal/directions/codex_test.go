package directions

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// fakeCodex is fakeClaude's program standing in for Codex.
func fakeCodex(t *testing.T, out, sleep, err string, code int) (Tools, string) {
	t.Helper()
	tools, dir := fakeClaude(t, out, sleep, err, code)
	tools.Codex, tools.Claude = tools.Claude, ""
	return tools, dir
}

// codexArgsOf are the arguments the fake in dir was run with.
func codexArgsOf(t *testing.T, dir string) []string {
	t.Helper()
	args, err := os.ReadFile(filepath.Join(dir, "args"))
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSuffix(string(args), "\n"), "\n")
}

// checkCodexArgs tells what every Codex round is run with that args lack.
func checkCodexArgs(t *testing.T, args []string) {
	t.Helper()
	for _, want := range []string{"--json", "--skip-git-repo-check", "--ignore-user-config", "--ignore-rules", "network_proxy",
		`default_permissions="trie"`, `mcp_servers={trie={command="/usr/bin/true", args=[]}}`, "agents.enabled=false",
		`web_search="disabled"`, `shell_environment_policy.set.PATH="/usr/bin:/bin"`} {
		if !slices.Contains(args, want) {
			t.Errorf("arguments lack %q:\n%s", want, strings.Join(args, "\n"))
		}
	}
	i := slices.IndexFunc(args, func(a string) bool { return strings.HasPrefix(a, "permissions=") })
	if i < 1 || args[i-1] != "-c" {
		t.Fatalf("no permissions:\n%s", strings.Join(args, "\n"))
	}
	for _, want := range []string{`":minimal"="read"`, `":workspace_roots"={"."="write", "rounds"="read"}`, `"/System/Library/OpenSSL"="read"`,
		`network={enabled=true, allow_local_binding=true, domains={"localhost"="allow", "127.0.0.1"="allow"}}`} {
		if !strings.Contains(args[i], want) {
			t.Errorf("permissions lack %q: %s", want, args[i])
		}
	}
}

const goodCodexRound = `{"type":"thread.started","thread_id":"t-1"}
{"type":"turn.started"}
{"type":"item.started","item":{"id":"item_0","type":"mcp_tool_call","server":"trie","tool":"trie_read","arguments":{"targets":["fav-1a2b3c4d"]},"result":null,"error":null,"status":"in_progress"}}
{"type":"item.completed","item":{"id":"item_0","type":"mcp_tool_call","server":"trie","tool":"trie_read","arguments":{"targets":["fav-1a2b3c4d"]},"result":{"content":[]},"error":null,"status":"completed"}}
{"type":"item.started","item":{"id":"item_1","type":"command_execution","command":"/bin/zsh -lc 'adeck check --artifact artboard/direction'","aggregated_output":"","exit_code":null,"status":"in_progress"}}
{"type":"item.completed","item":{"id":"item_1","type":"command_execution","command":"/bin/zsh -lc 'adeck check --artifact artboard/direction'","aggregated_output":"ok","exit_code":0,"status":"completed"}}
{"type":"item.completed","item":{"id":"item_2","type":"error","message":"Falling back from WebSockets to HTTPS transport."}}
{"type":"error","message":"Reconnecting... 2/5 (stream disconnected before completion)"}
{"type":"item.completed","item":{"id":"item_3","type":"file_change","changes":[{"path":"/d/.artideck/artifacts/artboard/direction/canvas.json","kind":"add"}],"status":"completed"}}
not json at all
{"type":"item.completed","item":{"id":"item_4","type":"reasoning","text":"Weighing the palette"}}
{"type":"item.completed","item":{"id":"item_5","type":"file_change","changes":[{"path":"/d/DESIGN.md","kind":"add"}],"status":"completed"}}
{"type":"item.completed","item":{"id":"item_6","type":"agent_message","text":"画好了三个方向。"}}
{"type":"turn.completed","usage":{"input_tokens":10,"cached_input_tokens":0,"output_tokens":5,"reasoning_output_tokens":0}}
`

// A Codex round runs Codex on its own, in its sandbox, the message on stdin; it tells the session, what Codex does as it
// does it and its last words. Codex's log on stderr says nothing of how it went.
func TestCodexRound(t *testing.T) {
	tools, dir := fakeCodex(t, goodCodexRound, "", "ERROR codex_models_manager: failed to refresh available models: request timed out", 0)
	evs := collect(t, tools, Options{Agent: Codex, System: "be brief"}, false)
	last := evs[len(evs)-1]
	if !last.Done || last.Err != nil || last.Session != "t-1" || last.Said != "画好了三个方向。" || last.Cost != 0 {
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
	if want := []Status{Thinking, Reading, Checking, Drawing, Writing}; !slices.Equal(seen, want) {
		t.Errorf("statuses %v, want %v", seen, want)
	}
	args := codexArgsOf(t, dir)
	checkCodexArgs(t, args)
	if args[0] != "exec" || slices.Contains(args, "resume") || slices.Contains(args, "--") || args[len(args)-1] != "-" ||
		!slices.Contains(args, `developer_instructions="be brief"`) {
		t.Errorf("arguments:\n%s", strings.Join(args, "\n"))
	}
	if in, _ := os.ReadFile(filepath.Join(dir, "in")); string(in) != "照这个风格做一个设置页" {
		t.Errorf("message %q", in)
	}
}

// A direction's next Codex round goes on with its session, named after --.
func TestCodexRoundResumes(t *testing.T) {
	tools, dir := fakeCodex(t, goodCodexRound, "", "", 0)
	collect(t, tools, Options{Agent: Codex, Session: "t-0"}, false)
	args := codexArgsOf(t, dir)
	checkCodexArgs(t, args)
	if !slices.Equal(args[:2], []string{"exec", "resume"}) || !slices.Equal(args[len(args)-3:], []string{"--", "t-0", "-"}) {
		t.Errorf("not resumed:\n%s", strings.Join(args, "\n"))
	}
}

// A Codex round that fails says why: at its limit, signed out, its session gone, or Codex's own words.
func TestCodexRoundFailures(t *testing.T) {
	for _, c := range []struct {
		name, out, stderr string
		code              int
		want              func(error) bool
	}{
		{"limit", `{"type":"turn.failed","error":{"message":"You've hit your usage limit. Upgrade to Plus to continue using Codex, or try again at 9:41 PM."}}`,
			"", 1, func(err error) bool {
				var le *LimitError
				return errors.As(err, &le) && le.Until.IsZero()
			}},
		// As Codex with no sign-in ends a round: its requests refused.
		{"signed out", `{"type":"thread.started","thread_id":"t-1"}
{"type":"turn.failed","error":{"message":"unexpected status 401 Unauthorized: Missing bearer or basic authentication in header, url: https://api.openai.com/v1/responses"}}`,
			"", 1, func(err error) bool { return errors.Is(err, ErrSignedOut) }},
		{"token gone", "", "Error: Your access token could not be refreshed. Please log out and sign in again.", 1,
			func(err error) bool { return errors.Is(err, ErrSignedOut) }},
		// As Codex 0.172 ends a round whose session it does not have.
		{"no session", "", "Error: thread/resume: thread/resume failed: no rollout found for thread id t-0 (code -32600)", 1,
			func(err error) bool { return errors.Is(err, ErrNoSession) }},
		{"other", `{"type":"turn.failed","error":{"message":"something else entirely"}}`,
			"ERROR codex_api::endpoint::responses_websocket: failed to connect to Responses WebSocket", 1, func(err error) bool {
				return err != nil && strings.Contains(err.Error(), "something else") && !strings.Contains(err.Error(), "WebSocket")
			}},
		{"wordless", `{"type":"turn.failed","error":{"message":""}}`, "", 1, func(err error) bool {
			return err != nil && err.Error() == "Codex ended the round with an error"
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			tools, _ := fakeCodex(t, c.out+"\n", "", c.stderr, c.code)
			evs := collect(t, tools, Options{Agent: Codex}, false)
			if last := evs[len(evs)-1]; !last.Done || !c.want(last.Err) {
				t.Errorf("ended %+v", last)
			}
		})
	}
}

// Codex waits for the network for as long as it is gone: a round that waited offlineAfter with nothing else coming is
// stopped, offline; one that heard more since goes on.
func TestCodexRoundOffline(t *testing.T) {
	offlineAfter, quietTick = 300*time.Millisecond, 20*time.Millisecond
	t.Cleanup(func() { offlineAfter, quietTick = 30*time.Second, 10*time.Second })
	waiting := `{"type":"thread.started","thread_id":"t-1"}
{"type":"turn.started"}
{"type":"error","message":"Reconnecting... 5/5 (stream disconnected before completion: Connection refused (os error 61))"}
{"type":"error","message":"Reconnecting... waiting for network (Connection failed: error sending request)"}
`
	tools, _ := fakeCodex(t, waiting, "30", "", 0)
	start := time.Now()
	evs := collect(t, tools, Options{Agent: Codex}, false)
	if last := evs[len(evs)-1]; !last.Done || !errors.Is(last.Err, ErrOffline) || last.Session != "t-1" {
		t.Errorf("ended %+v", last)
	}
	if d := time.Since(start); d > 20*time.Second { // the fake waits 30
		t.Errorf("took %v to stop", d)
	}
	back := waiting + `{"type":"item.started","item":{"id":"item_0","type":"command_execution","command":"ls","status":"in_progress"}}` + "\n"
	tools, _ = fakeCodex(t, back, "1", "", 0)
	if last := collect(t, tools, Options{Agent: Codex}, false); errors.Is(last[len(last)-1].Err, ErrOffline) {
		t.Errorf("stopped as offline once back: %+v", last[len(last)-1])
	}
}

// Stopped, a Codex round ends with what it started, well within StopWait, and says it was stopped.
func TestCodexRoundStops(t *testing.T) {
	tools, _ := fakeCodex(t, `{"type":"thread.started","thread_id":"t-1"}`+"\n", "30", "", 0)
	evs := make(chan Event, 8)
	r, err := Start(Options{Agent: Codex, Tools: tools, Relay: []string{"/usr/bin/true"}, Folder: t.TempDir()}, "停下",
		func(e Event) { evs <- e })
	if err != nil {
		t.Fatal(err)
	}
	select { // under way, however slowly the machine starts it
	case <-evs:
	case <-time.After(20 * time.Second):
		t.Fatal("the round did not start")
	}
	start := time.Now()
	r.Stop()
	select {
	case <-r.Done():
	case <-time.After(StopWait + 5*time.Second):
		t.Fatal("the round did not end")
	}
	var last Event
	for len(evs) > 0 {
		last = <-evs
	}
	if !last.Done || !errors.Is(last.Err, ErrStopped) || last.Session != "t-1" {
		t.Errorf("ended %+v", last)
	}
	if d := time.Since(start); d > StopWait {
		t.Errorf("took %v to stop", d)
	}
}

// Codex's -c values are TOML: a string is a basic string that reads back as it was.
func TestTOMLString(t *testing.T) {
	for _, s := range []string{`say "hi"`, `C:\back\slash\`, "two\nlines\r\n\ttab", "设计 中文", "/Users/a/Library/Application Support/fnm",
		"del\x7f", "\u2028\u2029", "\x00\x01\x1b\x1f", ""} {
		q := tomlString(s)
		if len(q) < 2 || q[0] != '"' || q[len(q)-1] != '"' {
			t.Errorf("%q: %s is not quoted", s, q)
			continue
		}
		for i := 1; i < len(q)-1; i++ {
			switch c := q[i]; {
			case c == '\\':
				if i+1 >= len(q)-1 || !strings.ContainsRune(`btnfr"\u`, rune(q[i+1])) {
					t.Errorf("%q: %s has an escape TOML does not", s, q)
				}
				i++
			case c < 0x20 && c != '\t', c == 0x7f, c == '"':
				t.Errorf("%q: %s has %q as it is", s, q, c)
			}
		}
		var back string // TOML's escapes read as JSON's
		if err := json.Unmarshal([]byte(q), &back); err != nil || back != s {
			t.Errorf("%q: %s reads back as %q (%v)", s, q, back, err)
		}
	}
}

// A Codex round's commands read the node Artideck runs on as it is on disk, a Homebrew one's libraries and OpenSSL
// settings with it, and Artideck where it is installed; that node comes first on their PATH.
func TestCodexReads(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	mk := func(rel string) string {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, nil, 0o755); err != nil {
			t.Fatal(err)
		}
		return p
	}
	link := func(target, rel string) string {
		p := filepath.Join(root, rel)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.Symlink(target, p); err != nil {
			t.Fatal(err)
		}
		return p
	}
	node := mk("brew/Cellar/node/26.8.2/bin/node")
	mk("brew/etc/openssl@3/openssl.cnf")
	launcher := mk("share/ryugi/install/launcher.cjs")
	tools := Tools{Node: link(node, "brew/bin/node"), Artideck: link(launcher, "bin/adeck"), Path: "/usr/bin:/bin"}
	reads := tools.codexReads()
	for _, rel := range []string{"brew/Cellar/node/26.8.2", "brew/Cellar", "brew/opt", "brew/etc/openssl@3", "bin", "share/ryugi/install"} {
		if !slices.Contains(reads, filepath.Join(root, rel)) {
			t.Errorf("reads lack %s: %v", rel, reads)
		}
	}
	if slices.Contains(reads, filepath.Join(root, "brew/bin")) || slices.Contains(reads, filepath.Join(root, "brew/etc")) {
		t.Errorf("reads more than they need: %v", reads)
	}
	if p := tools.codexPath(); p != filepath.Dir(node)+":/usr/bin:/bin" {
		t.Errorf("PATH %s", p)
	}
}

// Codex is told the board's server is started, where the board's files are, and that the reader's own instructions to
// it are not for directions; Claude Code is told what it was.
func TestSystemFor(t *testing.T) {
	for _, lang := range []string{"zh", "en"} {
		claude, codex := SystemFor(Claude, lang), SystemFor(Codex, lang)
		if System(lang) != claude || !strings.Contains(claude, "--background") || strings.Contains(claude, "ignore them") {
			t.Errorf("Claude Code's:\n%s", claude)
		}
		if !strings.Contains(codex, "--help") || strings.Contains(codex, "--background") || !strings.HasSuffix(codex, "ignore them.") ||
			!strings.Contains(codex, "`.artideck/artifacts/artboard/direction/`") {
			t.Errorf("Codex's:\n%s", codex)
		}
	}
}

// putCodex puts a codex of version v in dir, signed in or not, beside fakeTools' tools.
func putCodex(t *testing.T, dir, v string, signedIn bool) {
	t.Helper()
	status := "echo 'Logged in using ChatGPT'"
	if !signedIn {
		status = "echo 'Not logged in'; exit 1"
	}
	script := "#!/bin/sh\nif [ \"$1\" = login ]; then " + status + "; else echo 'codex-cli " + v + "'; fi\n"
	if err := os.WriteFile(filepath.Join(dir, "codex"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
}

// Check finds Codex too, and tells what it lacks apart: what drawing with Claude Code lacks is as it was.
func TestCheckCodex(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct {
		name, codex string
		signedIn    bool
		want        Problem
	}{
		{"ready", "0.172.0", true, Ready},
		{"none", "", true, NoCodex},
		{"old", "0.98.0", true, OldCodex},
		{"signed out", "0.172.0", false, CodexSignedOut},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := fakeTools(t, "2.1.332", true, "22.11.0", "1.118.2")
			if c.codex != "" {
				putCodex(t, dir, c.codex, c.signedIn)
			}
			tools, p := Check(ctx, dir, "")
			if p != Ready || len(tools.Lacks) != 0 || tools.Problem(Claude) != Ready {
				t.Errorf("Claude Code's: %d %v", p, tools.Lacks)
			}
			if got := tools.Problem(Codex); got != c.want || tools.Has(Codex) != (c.codex != "") {
				t.Errorf("Codex's: %d, want %d (%+v)", got, c.want, tools)
			}
			if c.want == Ready && tools.CodexVersion != "0.172.0" {
				t.Errorf("version %q", tools.CodexVersion)
			}
		})
	}
	// Each lists its own first, then Artideck's.
	dir := fakeTools(t, "", true, "22.11.0", "")
	putCodex(t, dir, "0.172.0", false)
	tools, p := Check(ctx, dir, "")
	if p != NoClaude || !slices.Equal(tools.Lacks, []Problem{NoClaude, NoArtideck}) ||
		!slices.Equal(tools.LacksFor(Claude), tools.Lacks) || !slices.Equal(tools.LacksFor(Codex), []Problem{CodexSignedOut, NoArtideck}) ||
		tools.Problem(Codex) != CodexSignedOut || tools.Has(Claude) || !tools.Has(Codex) {
		t.Errorf("%d, lacks %v, Codex lacks %v", p, tools.Lacks, tools.LacksFor(Codex))
	}
	dir = fakeTools(t, "", true, "22.11.0", "1.118.2")
	putCodex(t, dir, "0.172.0", true)
	if tools, _ := Check(ctx, dir, ""); tools.Problem(Codex) != Ready || tools.Problem(Claude) != NoClaude {
		t.Errorf("Codex alone: %v, %v", tools.LacksFor(Codex), tools.Lacks)
	}
	if p := (Tools{}).Problem(Codex); p != NoCodex {
		t.Errorf("no Codex found: %d", p)
	}
}
