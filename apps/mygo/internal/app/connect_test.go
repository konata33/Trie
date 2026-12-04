package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// The fake commands keep each registration as a file in $HOME/reg, its
// command and arguments one a line, and log every call in $HOME/calls. They
// warn on stderr every time, and fail plainly while $HOME/broken is there.
// Claude's also writes the user's servers into its settings, $HOME/.claude.json,
// as Claude Code keeps them, and its get joins the arguments on one line, as
// Claude Code's does. Codex's get says a server is turned off while
// $HOME/off-<name> is there; an add turns it on.
const fakeClaude = `#!/bin/sh
echo "$*" >> "$HOME/calls"
mkdir -p "$HOME/reg"
echo "⚠ connectors are disabled" >&2
[ -f "$HOME/broken" ] && { echo "Error: not logged in" >&2; exit 2; }
keep() {
  { printf '{"numStartups":3,"mcpServers":{'; sep=
    for f in "$HOME"/reg/claude-*; do
      [ -f "$f" ] || continue
      printf '%s"%s":{"type":"stdio","command":"%s","args":[%s],"env":{}}' "$sep" "${f##*/claude-}" "$(head -n 1 "$f")" \
        "$(tail -n +2 "$f" | sed 's/.*/"&"/' | paste -sd, -)"
      sep=,
    done
    printf '},"projects":{}}\n'; } > "$HOME/.claude.json"
}
case "$2" in
get)
  f="$HOME/reg/claude-$3"
  [ -f "$f" ] || { echo "No MCP server named \"$3\"."; exit 1; }
  echo "$3:"; echo "  Scope: User config"; echo "  Type: stdio"
  echo "  Command: $(head -n 1 "$f")"; echo "  Args: $(tail -n +2 "$f" | tr '\n' ' ' | sed 's/ $//')" ;;
add)
  shift 6; name="$1"; shift 2; printf '%s\n' "$@" > "$HOME/reg/claude-$name"; keep ;;
remove)
  rm "$HOME/reg/claude-$5"; keep ;;
esac
`

const fakeCodex = `#!/bin/sh
echo "$*" >> "$HOME/calls"
mkdir -p "$HOME/reg"
echo "WARNING: proceeding, even though we could not update PATH" >&2
[ -f "$HOME/broken" ] && { echo "Error: failed to load config" >&2; exit 2; }
case "$2" in
get)
  f="$HOME/reg/codex-$4"
  [ -f "$f" ] || { echo "Error: No MCP server named '$4' found."; exit 1; }
  on=true; [ -f "$HOME/off-$4" ] && on=false
  cmd=$(head -n 1 "$f")
  args=$(tail -n +2 "$f" | sed 's/.*/"&"/' | paste -sd, -)
  echo "{\"name\":\"$4\",\"enabled\":$on,\"transport\":{\"type\":\"stdio\",\"command\":\"$cmd\",\"args\":[$args]}}" ;;
add)
  name="$3"; shift 4; printf '%s\n' "$@" > "$HOME/reg/codex-$name"; rm -f "$HOME/off-$name" ;;
remove)
  rm "$HOME/reg/codex-$3" ;;
esac
`

// fakeAgents puts the fake commands that tools names in a temp HOME's ~/.local/bin, the only place looked in; Claude
// Code's settings are read from that HOME.
func fakeAgents(t *testing.T, tools ...string) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	bin := filepath.Join(home, ".local", "bin")
	must(t, os.MkdirAll(bin, 0o755))
	for _, tool := range tools {
		script := map[string]string{"claude": fakeClaude, "codex": fakeCodex}[tool]
		must(t, os.WriteFile(filepath.Join(bin, tool), []byte(script), 0o755))
	}
	was, wasPath := cliDirs, shellPath
	cliDirs, shellPath = []string{"~/.local/bin"}, func() string { return "/usr/bin:/bin" }
	t.Cleanup(func() { cliDirs, shellPath = was, wasPath })
	return home
}

func calls(home string) string {
	data, _ := os.ReadFile(filepath.Join(home, "calls"))
	return string(data)
}

// byHand runs kind's command with args, as the reader would: mcp add name -- …, or mcp remove name, Claude Code's at
// the user's scope.
func byHand(t *testing.T, kind agentKind, args ...string) {
	t.Helper()
	if kind == claudeAgent {
		scope := []string{"--scope", "user"}
		if args[1] == "add" {
			scope = []string{"--transport", "stdio", "--scope", "user"}
		}
		args = slices.Concat(args[:2], scope, args[2:])
	}
	if _, errs, err := runCLI(findCLI(kind.tool), args...); err != nil {
		t.Fatalf("%v: %s", err, errs)
	}
}

// launch has r's launcher lead to the test's own program, as the app has it lead to its own.
func launch(t *testing.T, r registration) {
	t.Helper()
	exe, err := os.Executable()
	must(t, err)
	must(t, pointLauncher(r.args[0], exe))
}

// launches tells whether the launcher at path leads to a program.
func launches(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && fi.Mode().IsRegular() && fi.Mode()&0o111 != 0
}

// unreadable has kind's settings not read plainly: Claude Code's file broken, Codex's command failing.
func unreadable(t *testing.T, home string, kind agentKind) {
	t.Helper()
	if kind == claudeAgent {
		must(t, os.WriteFile(filepath.Join(home, ".claude.json"), []byte(`{"mcpServers":`), 0o644))
		return
	}
	must(t, os.WriteFile(filepath.Join(home, "broken"), nil, 0o644))
}

func TestConnectAgents(t *testing.T) {
	for _, kind := range agentKinds {
		t.Run(kind.tool, func(t *testing.T) {
			home := fakeAgents(t, kind.tool)
			lib := filepath.Join(t.TempDir(), "Application Support", "Trie Dev") // its launcher made in it
			r := ourRegistration(lib, true)
			if r.name != "trie-dev" || strings.Join(r.args[1:], " ") != "mcp --data-dir "+lib {
				t.Fatalf("registration %+v", r)
			}
			if st := agentLink(kind, r); st != linkOff {
				t.Fatalf("before: %v", st)
			}
			// A fresh add, with the command as an argument list, its launcher made first.
			if st, err := connectAgent(kind, r); err != nil || st != linkOn {
				t.Fatalf("connect: %v, %v\n%s", st, err, calls(home))
			}
			reg, _ := os.ReadFile(filepath.Join(home, "reg", kind.tool+"-trie-dev"))
			if string(reg) != strings.Join(r.args, "\n")+"\n" {
				t.Errorf("registered %q", reg)
			}
			if !launches(r.args[0]) {
				t.Error("no launcher")
			}
			// The same already there: left as it is.
			if st, err := connectAgent(kind, r); err != nil || st != linkOn || strings.Count(calls(home), " add ") != 1 {
				t.Errorf("again: %v, %v\n%s", st, err, calls(home))
			}
			// Ours removed.
			if st, err := disconnectAgent(kind, r); err != nil || st != linkOff {
				t.Errorf("disconnect: %v, %v\n%s", st, err, calls(home))
			}
			// Someone else's of the name: neither overwritten nor removed.
			byHand(t, kind, "mcp", "add", "trie-dev", "--", "/usr/local/bin/other-server", "--flag")
			other := "/usr/local/bin/other-server\n--flag\n"
			if st, _ := connectAgent(kind, r); st != linkTaken {
				t.Errorf("someone else's: %v", st)
			}
			if st, _ := disconnectAgent(kind, r); st != linkTaken {
				t.Errorf("someone else's, disconnected: %v", st)
			}
			if reg, _ := os.ReadFile(filepath.Join(home, "reg", kind.tool+"-trie-dev")); string(reg) != other {
				t.Errorf("someone else's became %q", reg)
			}
			if strings.Count(calls(home), " add ") != 2 || strings.Count(calls(home), " remove ") != 1 {
				t.Errorf("calls:\n%s", calls(home))
			}
			// Settings that do not read plainly are unread, not absent: nothing is added or removed.
			byHand(t, kind, "mcp", "remove", "trie-dev")
			unreadable(t, home, kind)
			if st := agentLink(kind, r); st != linkUnread {
				t.Errorf("broken: %v", st)
			}
			if st, err := connectAgent(kind, r); st != linkUnread || err != nil {
				t.Errorf("broken, connected: %v, %v", st, err)
			}
			if st, err := disconnectAgent(kind, r); st != linkUnread || err != nil {
				t.Errorf("broken, disconnected: %v, %v", st, err)
			}
			if strings.Count(calls(home), " add ") != 2 || strings.Count(calls(home), " remove ") != 2 {
				t.Errorf("broken calls:\n%s", calls(home))
			}
		})
	}
}

func TestConnectNotFound(t *testing.T) {
	fakeAgents(t)
	for _, kind := range agentKinds {
		if st := agentLink(kind, ourRegistration(t.TempDir(), false)); st != linkMissing {
			t.Errorf("%s: %v", kind.tool, st)
		}
		if st, err := connectAgent(kind, ourRegistration(t.TempDir(), false)); st != linkMissing || err != nil {
			t.Errorf("%s connect: %v, %v", kind.tool, st, err)
		}
	}
}

// Trie's registration is Trie's when its settings for the user hold it as Trie writes it, each argument as it is:
// Claude Code's arguments joined otherwise, a project's server, or a server Codex has turned off are not connected,
// and only Trie's own is removed. Connecting turns Trie's own on again.
func TestConnectOwnEntryOnly(t *testing.T) {
	home := fakeAgents(t, "claude", "codex")
	lib := filepath.Join(t.TempDir(), "Application Support", "Trie")
	r := ourRegistration(lib, false)
	launch(t, r)
	// Claude Code's get joins the arguments: these read as Trie's there.
	byHand(t, claudeAgent, "mcp", "add", r.name, "--", r.args[0], "mcp --data-dir", lib)
	if st := agentLink(claudeAgent, r); st != linkTaken {
		t.Errorf("arguments joined otherwise: %v", st)
	}
	if st, err := disconnectAgent(claudeAgent, r); st != linkTaken || err != nil || strings.Contains(calls(home), " remove ") {
		t.Errorf("arguments joined otherwise, disconnected: %v, %v\n%s", st, err, calls(home))
	}
	// A project's server of the name, Trie's as written: not the user's.
	byHand(t, claudeAgent, "mcp", "remove", r.name)
	byHand(t, claudeAgent, append([]string{"mcp", "add", r.name, "--"}, r.args...)...)
	project := fmt.Sprintf(`{"mcpServers":{},"projects":{%q:{"mcpServers":{%q:{"type":"stdio","command":%q,"args":[%q,%q,%q]}}}}}`,
		os.TempDir(), r.name, r.args[0], r.args[1], r.args[2], r.args[3])
	must(t, os.WriteFile(filepath.Join(home, ".claude.json"), []byte(project), 0o644))
	if st := agentLink(claudeAgent, r); st != linkOff {
		t.Errorf("a project's: %v", st)
	}
	// Codex's turned off, then on again by connecting.
	if st, err := connectAgent(codexAgent, r); st != linkOn || err != nil {
		t.Fatalf("codex: %v, %v", st, err)
	}
	must(t, os.WriteFile(filepath.Join(home, "off-"+r.name), nil, 0o644))
	if st := agentLink(codexAgent, r); st != linkOff {
		t.Errorf("turned off: %v", st)
	}
	if st, err := connectAgent(codexAgent, r); st != linkOn || err != nil {
		t.Errorf("turned on again: %v, %v", st, err)
	}
}

// A registration needs its launcher: when it cannot be made, connecting fails and registers nothing; once gone, the
// agent is not connected, and connecting makes it again without registering again.
func TestConnectNeedsItsLauncher(t *testing.T) {
	for _, kind := range agentKinds {
		t.Run(kind.tool, func(t *testing.T) {
			home := fakeAgents(t, kind.tool)
			r := ourRegistration(t.TempDir(), false)
			must(t, os.MkdirAll(r.args[0], 0o700)) // a folder where the launcher goes
			if st, err := connectAgent(kind, r); err == nil || st == linkOn || strings.Contains(calls(home), " add ") {
				t.Errorf("without its launcher: %v, %v\n%s", st, err, calls(home))
			}
			must(t, os.Remove(r.args[0]))
			if st, err := connectAgent(kind, r); st != linkOn || err != nil {
				t.Fatalf("connect: %v, %v", st, err)
			}
			must(t, os.Remove(r.args[0]))
			if st := agentLink(kind, r); st != linkOff {
				t.Errorf("its launcher gone: %v", st)
			}
			if st, err := connectAgent(kind, r); st != linkOn || err != nil || strings.Count(calls(home), " add ") != 1 {
				t.Errorf("connected again: %v, %v\n%s", st, err, calls(home))
			}
		})
	}
}

func TestLauncher(t *testing.T) {
	dir := t.TempDir()
	path := launcher(dir)
	must(t, pointLauncher(path, "/Applications/Old.app/Contents/MacOS/Trie"))
	must(t, pointLauncher(path, "/Applications/Trie.app/Contents/MacOS/Trie"))
	if got, err := os.Readlink(path); err != nil || got != "/Applications/Trie.app/Contents/MacOS/Trie" {
		t.Errorf("launcher points at %q, %v", got, err)
	}
	if r := ourRegistration(dir, false); r.name != "trie" || strings.Join(r.args, " ") != path+" mcp --data-dir "+dir {
		t.Errorf("release registration %+v", r)
	}
	if !translocated("/private/var/folders/x/T/AppTranslocation/1234/d/Trie.app/Contents/MacOS/Trie") || translocated("/Applications/Trie.app/Contents/MacOS/Trie") {
		t.Error("translocation")
	}
}

// The panel shows the agents as last read at once, on opening again and in the next session, with nothing busy; it
// reads them again quietly: a reading that differs changes the row and is kept, one that does not answer plainly
// leaves a known state as it was.
func TestConnectKnownAtOnce(t *testing.T) {
	home := fakeAgents(t, "claude", "codex")
	dir := t.TempDir()
	r := ourRegistration(dir, true)
	posts := make(chan func(), 16)
	run := func() {
		for {
			select {
			case fn := <-posts:
				fn()
			default:
				return
			}
		}
	}
	a := &App{opt: Options{DataDir: dir, Sync: true, Post: func(fn func()) { posts <- fn }}}
	l := &a.capture.links
	a.openLinks(r)
	if len(a.capture.changes.busy) != 0 {
		t.Errorf("busy as the panel opens: %v", a.capture.changes.busy)
	}
	run()
	if l.state["claude"] != linkOff || l.state["codex"] != linkOff {
		t.Fatalf("first reading %v", l.state)
	}
	a.changeLink(claudeAgent, true, func() (linkState, error) { return connectAgent(claudeAgent, r) })
	run()
	if l.state["claude"] != linkOn {
		t.Fatalf("connected %v", l.state)
	}
	// Closed and opened again: known at once, nothing busy, read again quietly.
	*l = agentLinks{gen: l.gen, state: l.state}
	a.openLinks(r)
	if l.state["claude"] != linkOn || len(a.capture.changes.busy) != 0 {
		t.Errorf("reopened: %v, busy %v", l.state, a.capture.changes.busy)
	}
	run()
	// The next session knows them before any reading.
	b := &App{opt: Options{DataDir: dir, Sync: true, Post: func(fn func()) { posts <- fn }}}
	b.loadLinks()
	run()
	if b.capture.links.state["claude"] != linkOn || b.capture.links.state["codex"] != linkOff {
		t.Errorf("next session: %v", b.capture.links.state)
	}
	// A command that does not answer plainly leaves what was known.
	must(t, os.WriteFile(filepath.Join(home, "broken"), nil, 0o644))
	*l = agentLinks{gen: l.gen, state: l.state}
	a.openLinks(r)
	run()
	if l.state["claude"] != linkOn || l.state["codex"] != linkOff {
		t.Errorf("an unread reading replaced a known state: %v", l.state)
	}
	// Removed outside Trie: the quiet reading says so, and keeps it.
	must(t, os.Remove(filepath.Join(home, "broken")))
	byHand(t, claudeAgent, "mcp", "remove", "trie-dev")
	*l = agentLinks{gen: l.gen, state: l.state}
	a.openLinks(r)
	run()
	if l.state["claude"] != linkOff || readLinks(dir)["claude"] != linkOff {
		t.Errorf("removed outside: %v, kept %v", l.state, readLinks(dir))
	}
}

// A reading of an earlier opening of the panel is dropped: it does not overwrite the new one's.
func TestConnectOlderGeneration(t *testing.T) {
	fakeAgents(t, "claude")
	posts := make(chan func(), 4)
	a := &App{opt: Options{Post: func(fn func()) { posts <- fn }}}
	l := &a.capture.links
	l.gen, l.state = 1, map[string]linkState{}
	a.recheckLink(claudeAgent, ourRegistration(t.TempDir(), false))
	l.gen++ // closed and opened again
	(<-posts)()
	if _, ok := l.state["claude"]; ok {
		t.Errorf("the older reading landed: %v", l.state)
	}
}

// A change goes on, and what it comes to is kept, whether or not a panel shows it: closed and opened again while it is
// under way, the panel shows it so, its quiet reading does not land, and it lands as it comes out; one that fails
// unseen is shown failed in the next opening, a disconnection that failed leaving the agent connected, with nothing to
// connect.
func TestConnectGoesOnUnseen(t *testing.T) {
	fakeAgents(t, "claude")
	dir := t.TempDir()
	r := ourRegistration(dir, false)
	posts := make(chan func(), 16)
	a := &App{opt: Options{DataDir: dir, Post: func(fn func()) { posts <- fn }}}
	l := &a.capture.links
	// quiet runs the window's thread until nothing has come for a while.
	quiet := func() {
		for {
			select {
			case fn := <-posts:
				fn()
			case <-time.After(300 * time.Millisecond):
				return
			}
		}
	}
	a.openLinks(r)
	quiet()
	if l.state["claude"] != linkOff {
		t.Fatalf("first reading %v", l.state)
	}
	release, done := make(chan struct{}), make(chan struct{})
	a.changeLink(claudeAgent, true, func() (linkState, error) {
		defer close(done)
		<-release
		return connectAgent(claudeAgent, r)
	})
	*l = agentLinks{gen: l.gen, state: l.state} // closed, as the layers have it each frame it does not show
	a.openLinks(r)
	quiet()
	if offer, busy := a.linkOffer(); offer || !busy || a.canConnect(claudeAgent) {
		t.Errorf("opened again while connecting: offer %v, busy %v", offer, busy)
	}
	close(release)
	<-done
	quiet()
	if l.state["claude"] != linkOn || agentLink(claudeAgent, r) != linkOn {
		t.Errorf("connected meanwhile, the panel shows %v", l.state["claude"])
	}
	if _, ok := l.joined["claude"]; !ok {
		t.Error("no tick in the panel that shows it")
	}
	// A change that fails while no panel shows it.
	done = make(chan struct{})
	a.changeLink(claudeAgent, false, func() (linkState, error) { defer close(done); return linkOn, errors.New("refused") })
	*l = agentLinks{gen: l.gen, state: l.state}
	<-done
	quiet()
	a.openLinks(r)
	quiet()
	if offer, _ := a.linkOffer(); !a.linkApart(claudeAgent) || l.state["claude"] != linkOn || offer {
		t.Errorf("a disconnection that failed unseen: shown failed %v, state %v, 连接 offered %v", a.linkApart(claudeAgent), l.state["claude"], offer)
	}
}
