package directions

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// offlineAfter is how long a Codex round waits for the network, nothing else coming, before it is stopped as offline:
// Codex itself waits however long it takes.
var offlineAfter = 30 * time.Second

// codexTrial are arguments the live tests add to Codex's: none in Trie.
var codexTrial []string

// codexArgs are Codex's arguments for a round of o (HANDOFF.md 在 Trie 里新建方向 能做的事). The reader's own settings,
// rules and MCP servers are left out, and with them Trie's relay is its only MCP server; it starts no sub-agents and
// searches no web. Its commands run in its sandbox (codexPermissions), with the node Artideck runs on first on their
// PATH. It draws with o's model and effort, a session gone on with too. A round going on with a session names it after
// --, as nothing that reads like an option.
func (o Options) codexArgs() []string {
	relay := make([]string, len(o.Relay)-1)
	for i, a := range o.Relay[1:] {
		relay[i] = tomlString(a)
	}
	args := []string{"exec"}
	if o.Session != "" {
		args = append(args, "resume")
	}
	args = append(args, "--json", "--skip-git-repo-check", "--ignore-user-config", "--ignore-rules", "--enable", "network_proxy",
		"-c", `default_permissions="trie"`,
		"-c", "permissions={trie="+o.Tools.codexPermissions()+"}",
		"-c", "mcp_servers={trie={command="+tomlString(o.Relay[0])+", args=["+strings.Join(relay, ", ")+"]}}",
		"-c", "agents.enabled=false",
		"-c", `web_search="disabled"`,
		"-c", "shell_environment_policy.set.PATH="+tomlString(o.Tools.codexPath()),
		"-c", "developer_instructions="+tomlString(o.System))
	if o.Model != "" {
		args = append(args, "-m", o.Model)
	}
	if o.Effort != "" {
		args = append(args, "-c", "model_reasoning_effort="+tomlString(o.Effort))
	}
	args = append(args, codexTrial...)
	if o.Session != "" {
		args = append(args, "--", o.Session)
	}
	return append(args, "-") // the message comes on stdin
}

// codexPermissions is the sandbox a Codex round's commands run in, as a TOML inline table: they read what the system
// needs and codexReads, write only the direction's folder but for the rounds Trie keeps there (KeepRound), and reach
// only this Mac, where the board's server is.
func (t Tools) codexPermissions() string {
	fs := []string{`":minimal"="read"`, `":workspace_roots"={"."="write", "rounds"="read"}`}
	for _, p := range t.codexReads() {
		fs = append(fs, tomlString(p)+`="read"`)
	}
	return "{filesystem={" + strings.Join(fs, ", ") + "}, " +
		`network={enabled=true, allow_local_binding=true, domains={"localhost"="allow", "127.0.0.1"="allow"}}}`
}

// codexReads are the folders a Codex round's commands read besides the system's: OpenSSL's settings, which node reads
// as it starts; the Node.js Artideck runs on, as it is on disk, with the libraries and OpenSSL settings of a Homebrew
// one; Artideck's command, the folder it is installed in, and its own folder in the reader's home, where it finds its
// server.
func (t Tools) codexReads() []string {
	reads := []string{"/System/Library/OpenSSL"}
	if node := realNode(t.Node); node != "" {
		reads = append(reads, filepath.Dir(filepath.Dir(node))) // …/bin/node: its whole release
		if prefix, _, ok := strings.Cut(node, "/Cellar/"); ok {
			// ponytail: Homebrew's whole Cellar and opt, which its libraries are linked from, rather than each library.
			reads = append(reads, filepath.Join(prefix, "Cellar"), filepath.Join(prefix, "opt"))
			ssl, _ := filepath.Glob(filepath.Join(prefix, "etc", "openssl@*"))
			reads = append(reads, ssl...)
		}
	}
	if t.Artideck != "" {
		reads = append(reads, filepath.Dir(t.Artideck)) // the link, which the sandbox reads before it follows it
		if real, err := filepath.EvalSymlinks(t.Artideck); err == nil {
			reads = append(reads, filepath.Dir(real))
		}
	}
	if home, err := os.UserHomeDir(); err == nil {
		reads = append(reads, filepath.Join(home, ".artideck"))
	}
	slices.Sort(reads)
	return slices.Compact(reads) // a key twice is no TOML
}

// codexPath is the PATH a Codex round's commands run with: the folder of the node Artideck runs on, as it is on disk,
// then t.Path. The reader's shell, which Codex runs them in, may put a version manager's link to it first (fnm's),
// which the sandbox does not follow.
func (t Tools) codexPath() string {
	if node := realNode(t.Node); node != "" {
		return filepath.Dir(node) + string(os.PathListSeparator) + t.Path
	}
	return t.Path
}

// realNode is node as it is on disk, its links followed; "" for none.
func realNode(node string) string {
	if node == "" {
		return ""
	}
	real, _ := filepath.EvalSymlinks(node)
	return real
}

// tomlString is s as a TOML basic string: JSON's string, which is one, but for DEL.
func tomlString(s string) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.Encode(s)
	return strings.ReplaceAll(strings.TrimSuffix(b.String(), "\n"), "\x7f", `\u007f`)
}

// codexLine is a line of Codex's --json output, the parts a round reads.
type codexLine struct {
	Type     string `json:"type"`
	ThreadID string `json:"thread_id"`
	Message  string `json:"message"` // an error's
	Error    struct {
		Message string `json:"message"`
	} `json:"error"` // a failed turn's
	Item codexItem `json:"item"`
}

// codexItem is an item of a turn: a message, a command, a call to an MCP server, a change to files.
type codexItem struct {
	ID        string `json:"id"`
	Type      string `json:"type"`
	Text      string `json:"text"`
	Command   string `json:"command"`
	Server    string `json:"server"`
	Tool      string `json:"tool"`
	Arguments struct {
		Targets []string `json:"targets"` // trie_read's
	} `json:"arguments"`
	Changes []struct {
		Path string `json:"path"`
	} `json:"changes"`
}

// step is the tool call item is, by Claude Code's names (Event.Tool, Event.Target): a call to Trie's server, a
// command, a change to files (the first of them on the board, else the first); "" for any other item.
func (it codexItem) step() (tool, target string) {
	switch it.Type {
	case "mcp_tool_call":
		if len(it.Arguments.Targets) > 0 {
			target = it.Arguments.Targets[0]
		}
		return "mcp__" + it.Server + "__" + it.Tool, target
	case "command_execution":
		return "Bash", it.Command
	case "file_change":
		for _, c := range it.Changes {
			if target == "" || !strings.Contains(target, ".artideck") && strings.Contains(c.Path, ".artideck") {
				target = c.Path
			}
		}
		return "Write", target
	}
	return "", ""
}

// takeCodex tells what a line of Codex's output says, and gives the turn's end once it came, as a result line of
// Claude Code's: a turn done, or failed with its words.
func (r *Round) takeCodex(raw []byte) *line {
	var l codexLine
	json.Unmarshal(raw, &l) // a line that is no JSON says nothing; one with a part of another shape, the rest
	r.mu.Lock()
	defer r.mu.Unlock()
	r.last = time.Now()
	ev := r.ev
	ev.Quiet = false
	if l.Type == "error" && strings.Contains(l.Message, "waiting for network") {
		if r.offline.IsZero() {
			r.offline = r.last
		}
	} else {
		r.offline = time.Time{}
	}
	var result *line
	switch l.Type {
	case "thread.started":
		if l.ThreadID != "" {
			ev.Session = l.ThreadID
		}
	case "item.started":
		if l.Item.Type != "todo_list" { // a plan, which lasts the turn
			r.tools[l.Item.ID] = true
		}
		if st, ok := codexStatus(l.Item); ok {
			ev.Status = st
			ev.Tool, ev.Target = l.Item.step()
		}
	case "item.completed":
		delete(r.tools, l.Item.ID)
		switch l.Item.Type {
		case "agent_message":
			if s := strings.TrimSpace(l.Item.Text); s != "" {
				ev.Said = s
			}
		case "file_change": // told only once made
			ev.Status, _ = codexStatus(l.Item)
			ev.Tool, ev.Target = l.Item.step()
		}
	case "turn.completed":
		result = &line{Type: "result", Subtype: "success"}
	case "turn.failed":
		result = &line{Type: "result", IsError: true, Result: l.Error.Message}
	}
	if ev != r.ev && !r.over {
		r.ev = ev
		r.on(ev)
	}
	return result
}

// codexStatus is what an item says the round is doing; false for an item that says nothing of it.
func codexStatus(it codexItem) (Status, bool) {
	switch it.Type {
	case "mcp_tool_call":
		if it.Server == "trie" {
			return Reading, true
		}
		return Thinking, true
	case "command_execution":
		if strings.Contains(it.Command, "adeck") {
			return statusOf("Bash", it.Command, ""), true
		}
		return Thinking, true
	case "file_change":
		st := Thinking
		for _, c := range it.Changes {
			st = max(st, statusOf("", "", c.Path))
		}
		return st, true
	}
	return Thinking, false
}

// codexFailure is what Codex's words about a failed round say went wrong, as failure tells Claude Code's; nil for no
// words.
func codexFailure(said string) error {
	low := strings.ToLower(said)
	switch {
	case strings.Contains(low, "no rollout found"):
		return ErrNoSession
	case strings.Contains(low, "not logged in"), strings.Contains(low, "no codex credentials"),
		strings.Contains(low, "codex login"), strings.Contains(low, "sign in again"), strings.Contains(low, "401 unauthorized"):
		return ErrSignedOut
	case strings.Contains(low, "usage limit"), strings.Contains(low, "rate limit"):
		return &LimitError{} // Codex says when it lifts only in words
	}
	return failure(said)
}
