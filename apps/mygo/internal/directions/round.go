package directions

import (
	"bufio"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Status is what the AI is doing in a round, as the reader is told.
type Status int

const (
	Thinking Status = iota // started, or between steps
	Reading                // reading references through Trie
	Drawing                // writing the board
	Writing                // writing the direction's description
	Checking               // checking the board (adeck check)
)

// Event is a step of a round, as it comes.
type Event struct {
	Session string // the round's session, once it started
	Status  Status // what it is doing
	// Tool and Target are the tool call it is on, by Claude Code's names, Codex's put so: the tool (Read, Write, Edit,
	// Bash, mcp__trie__trie_read, …) and what it acts on: the first item read through Trie, the file written, the
	// command run; "" for none.
	Tool, Target string
	Said         string  // its last words to the reader so far
	Quiet        bool    // nothing came for QuietAfter while no tool ran; anything coming clears it
	Done         bool    // the round is over: the last event
	Err          error   // why it ended, when it did not end well; ErrStopped when it was stopped
	Cost         float64 // what the round cost, in US dollars, once over; 0 for Codex, which does not say
	// Model is the model drawing: Claude Code's as its first line names it (claude-opus-5-5), Codex's as it was asked
	// for (Options.Model); "" until known, or for Codex's own default.
	Model string
}

// How a round that failed ended, as the reader is told (PAGES.md 方向 出错).
var (
	ErrStopped   = errors.New("stopped")
	ErrSignedOut = errors.New("Claude Code is not signed in")
	ErrOffline   = errors.New("Claude cannot be reached")
	// ErrNoSession is a round whose session Claude Code no longer has, as it clears old ones: the direction goes on in
	// a new one (HANDOFF.md 在 Trie 里新建方向 接着做).
	ErrNoSession = errors.New("the session is gone")
)

// LimitError is a round that ran into its usage limit; Until is when it lifts, zero when Claude Code did not say.
type LimitError struct{ Until time.Time }

func (e *LimitError) Error() string { return "usage limit reached" }

// QuietAfter is how long a round goes without output, no tool running, before the reader is asked whether to wait;
// StopWait how long a round asked to stop has before it is ended; drainAfter how long, its process gone, its output has
// to end.
const (
	QuietAfter = 3 * time.Minute
	StopWait   = 5 * time.Second
	drainAfter = 2 * time.Second
)

// quietAfter and quietTick are QuietAfter and how often it is looked at, shorter in the tests.
var (
	quietAfter = QuietAfter
	quietTick  = 10 * time.Second
)

// Options are what a round runs with.
type Options struct {
	Tools   Tools
	Agent   Agent    // the AI that draws; "" for Claude Code
	Folder  string   // the direction's folder, the round's working directory
	Session string   // the Agent's session to go on with; "" starts one
	Relay   []string // Trie mcp's command line, for the library the direction is in
	System  string   // SystemFor(Agent, …): added to Claude Code's system prompt, Codex's developer instructions
	Log     string   // a file the round's output is added to; "" for none
	Model   string   // the model it draws with: Claude Code's alias or full name, Codex's slug (Models); "" for the AI's own
	Effort  string   // the reasoning effort it draws with (Efforts); "" for the AI's own
}

// Round is one round of a direction: one message to the AI, until it has done with it.
type Round struct {
	cmd     *exec.Cmd
	agent   Agent
	on      func(Event)
	mu      sync.Mutex
	ev      Event           // the state as told
	tools   map[string]bool // the tool calls under way
	last    time.Time       // when output last came
	offline time.Time       // when Codex began waiting for the network, with nothing else since; zero when it is not
	stopped error           // why the round was stopped: ErrStopped, or ErrOffline; nil while it was not
	over    bool
	done    chan struct{}
}

// allowed are the tools a round may use without asking (HANDOFF.md 在 Trie 里新建方向 能做的事); dontAsk denies the
// rest without asking. File tools reach only the working directory; of Artideck's commands only those the round is
// told to run (System): starting the board, checking it, and its comments, none that would pair a device, open it to
// other machines, install hooks or update it.
var allowed = []string{"Read", "Write", "Edit", "Glob", "Grep", "Bash(adeck start *)", "Bash(adeck check *)", "Bash(adeck comment *)",
	"mcp__trie__trie_find", "mcp__trie__trie_read"}

// args are Claude Code's arguments for a round of o.
func (o Options) args() ([]string, error) {
	relay, err := json.Marshal(map[string]any{"mcpServers": map[string]any{"trie": map[string]any{
		"command": o.Relay[0], "args": o.Relay[1:]}}})
	if err != nil {
		return nil, err
	}
	args := []string{"-p", "--input-format", "stream-json", "--output-format", "stream-json", "--verbose",
		// The reader's own settings, hooks, plugins and memory are theirs, not the direction's.
		"--setting-sources", "project",
		"--strict-mcp-config", "--mcp-config", string(relay),
		"--permission-mode", "dontAsk", "--allowedTools", strings.Join(allowed, " "),
		"--append-system-prompt", o.System}
	if o.Session != "" {
		args = append(args, "--resume", o.Session)
	}
	if o.Model != "" {
		args = append(args, "--model", o.Model)
	}
	if o.Effort != "" {
		args = append(args, "--effort", o.Effort)
	}
	return args, nil
}

// Start begins a round: message to o.Agent in o.Folder. on hears each step on a goroutine of the round's, one at a
// time, the last with Done set; it is not called after that.
func Start(o Options, message string, on func(Event)) (*Round, error) {
	if len(o.Relay) == 0 {
		return nil, errors.New("directions: no relay")
	}
	// Codex reads the message as it is; Claude Code as a line of stream-json.
	var bin string
	var args []string
	var input []byte
	if o.Agent == Codex {
		bin, args, input = o.Tools.Codex, o.codexArgs(), []byte(message)
	} else {
		var err error
		if args, err = o.args(); err != nil {
			return nil, err
		}
		line, _ := json.Marshal(map[string]any{"type": "user", "message": map[string]any{"role": "user",
			"content": []map[string]string{{"type": "text", "text": message}}}})
		bin, input = o.Tools.Claude, append(line, '\n')
	}
	if err := Mark(o.Folder); err != nil {
		return nil, err
	}
	cmd := exec.Command(bin, args...)
	cmd.Dir = o.Folder
	cmd.Env = o.Tools.Env()
	// Its own process group, which stopping it ends with whatever it started.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	// Its output and its last words on pipes of the round's own, which Wait does not wait on: once the process is gone,
	// what it started and left holding them does not keep the round going.
	stdout, out, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	words, wordsOut, err := os.Pipe()
	if err != nil {
		stdout.Close()
		out.Close()
		return nil, err
	}
	cmd.Stdout, cmd.Stderr, cmd.WaitDelay = out, wordsOut, drainAfter
	var log io.WriteCloser
	if o.Log != "" {
		if f, err := os.OpenFile(o.Log, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644); err == nil {
			log = f
		}
	}
	err = cmd.Start()
	out.Close() // the process's now
	wordsOut.Close()
	if err != nil {
		stdout.Close()
		words.Close()
		if log != nil {
			log.Close()
		}
		return nil, err
	}
	var stderr tail
	said := make(chan struct{})
	go func() {
		io.Copy(&stderr, words)
		close(said)
	}()
	r := &Round{cmd: cmd, agent: o.Agent, on: on, tools: map[string]bool{}, last: time.Now(), done: make(chan struct{})}
	r.ev.Session = o.Session
	if o.Agent == Codex { // it names no model of itself
		r.ev.Model = o.Model
	}
	go func() {
		stdin.Write(input)
		stdin.Close() // one message a round; the next round goes on with the session
	}()
	go r.quiet()
	go func() {
		read := make(chan *line, 1)
		go func() { read <- r.read(stdout, log) }()
		werr := cmd.Wait()
		var result *line
		select {
		case result = <-read:
		case <-time.After(drainAfter):
			stdout.Close() // held by what the round left running: what came is what it said
			result = <-read
		}
		select { // its last words, as far as they came
		case <-said:
		case <-time.After(200 * time.Millisecond):
		}
		stdout.Close()
		words.Close()
		if log != nil {
			log.Close()
		}
		last := stderr.String()
		if o.Agent == Codex && result != nil {
			last = "" // its turn said how it ended; its log has errors in rounds that went well
		}
		r.finish(result, werr, last)
	}()
	return r, nil
}

// Stop asks the round to stop, and ends it and what it started StopWait later.
func (r *Round) Stop() { r.halt(ErrStopped) }

// halt asks the round to stop, and ends it and what it started StopWait later; the round ends with why.
func (r *Round) halt(why error) {
	r.mu.Lock()
	if r.over || r.stopped != nil {
		r.mu.Unlock()
		return
	}
	r.stopped = why
	r.mu.Unlock()
	pid := r.cmd.Process.Pid
	syscall.Kill(-pid, syscall.SIGINT)
	time.AfterFunc(StopWait, func() {
		if syscall.Kill(-pid, 0) == nil { // some of what it started is left: the group is ended with it
			syscall.Kill(-pid, syscall.SIGKILL)
		}
	})
}

// Done is closed once the round is over.
func (r *Round) Done() <-chan struct{} { return r.done }

// KeepWaiting clears Quiet: the reader waits another QuietAfter.
func (r *Round) KeepWaiting() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.last = time.Now()
	if r.ev.Quiet && !r.over {
		r.ev.Quiet = false
		r.on(r.ev)
	}
}

// line is a line of Claude Code's stream-json output, the parts a round reads.
type line struct {
	Type    string `json:"type"`
	Subtype string `json:"subtype"`
	Session string `json:"session_id"`
	Model   string `json:"model"` // the init line's: the model the session draws with
	Message *struct {
		Content json.RawMessage `json:"content"` // blocks, or a message's plain text
	} `json:"message"`
	IsError bool            `json:"is_error"`
	Result  string          `json:"result"`
	Errors  json.RawMessage `json:"errors"`
	Cost    float64         `json:"total_cost_usd"`
}

// block is a block of a message's content.
type block struct {
	Type      string `json:"type"`
	Text      string `json:"text"`
	ID        string `json:"id"`
	Name      string `json:"name"`
	ToolUseID string `json:"tool_use_id"`
	Input     struct {
		Command  string   `json:"command"`
		FilePath string   `json:"file_path"`
		Targets  []string `json:"targets"` // trie_read's
	} `json:"input"`
}

// target is what tool call b acts on (Event.Target).
func (b block) target() string {
	switch {
	case strings.HasPrefix(b.Name, "mcp__trie__"):
		if len(b.Input.Targets) > 0 {
			return b.Input.Targets[0]
		}
		return ""
	case b.Name == "Bash":
		return b.Input.Command
	}
	return b.Input.FilePath
}

// blocks are the line's message's blocks; none for a message of plain text.
func (l *line) blocks() []block {
	if l.Message == nil || len(l.Message.Content) == 0 || l.Message.Content[0] != '[' {
		return nil
	}
	var bs []block
	json.Unmarshal(l.Message.Content, &bs)
	return bs
}

// read follows the output until it ends, or until its result line, the round's last, and gives that line, nil when there
// was none. Codex's last line is given as a result line too (takeCodex).
func (r *Round) read(stdout io.Reader, log io.Writer) *line {
	br := bufio.NewReaderSize(stdout, 64<<10)
	for {
		raw, err := br.ReadBytes('\n')
		if len(raw) > 0 {
			if log != nil {
				log.Write(raw)
			}
			if r.agent == Codex {
				if result := r.takeCodex(raw); result != nil {
					return result
				}
			} else {
				var l line
				if json.Unmarshal(raw, &l) == nil {
					r.take(&l)
					if l.Type == "result" {
						return &l
					}
				} else {
					r.take(nil)
				}
			}
		}
		if err != nil {
			return nil
		}
	}
}

// take tells what a line of output says.
func (r *Round) take(l *line) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.last = time.Now()
	ev := r.ev
	ev.Quiet = false
	if l != nil {
		if l.Session != "" {
			ev.Session = l.Session
		}
		if l.Type == "system" && l.Subtype == "init" && l.Model != "" {
			ev.Model = l.Model
		}
		{
			for _, b := range l.blocks() {
				switch b.Type {
				case "text":
					if s := strings.TrimSpace(b.Text); s != "" && l.Type == "assistant" {
						ev.Said = s
					}
				case "tool_use":
					r.tools[b.ID] = true
					ev.Status = statusOf(b.Name, b.Input.Command, b.Input.FilePath)
					ev.Tool, ev.Target = b.Name, b.target()
				case "tool_result":
					delete(r.tools, b.ToolUseID)
				}
			}
		}
	}
	if ev != r.ev && !r.over {
		r.ev = ev
		r.on(ev)
	}
}

// statusOf is what a tool call says the round is doing.
func statusOf(tool, command, file string) Status {
	switch {
	case strings.HasPrefix(tool, "mcp__trie__"):
		return Reading
	case strings.HasSuffix(file, Description):
		return Writing
	case strings.Contains(command, "adeck check"):
		return Checking
	case strings.Contains(file, ".artideck"), tool == "Bash" && strings.Contains(command, "adeck"):
		return Drawing
	}
	return Thinking
}

// quiet tells, once a round has gone QuietAfter without output and no tool runs, that it has; and stops a Codex round
// that has waited offlineAfter for the network with nothing else coming, as offline.
func (r *Round) quiet() {
	t := time.NewTicker(quietTick)
	defer t.Stop()
	for {
		select {
		case <-r.done:
			return
		case <-t.C:
			r.mu.Lock()
			if !r.over && !r.ev.Quiet && len(r.tools) == 0 && time.Since(r.last) >= quietAfter {
				r.ev.Quiet = true
				r.on(r.ev)
			}
			offline := !r.over && !r.offline.IsZero() && time.Since(r.offline) >= offlineAfter
			r.mu.Unlock()
			if offline {
				r.halt(ErrOffline)
			}
		}
	}
}

// finish tells the round is over, and how.
func (r *Round) finish(result *line, werr error, stderr string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	ev := r.ev
	ev.Done, ev.Quiet = true, false
	fail, name := failure, r.agent.Name()
	if r.agent == Codex {
		fail = codexFailure
	}
	switch {
	case result != nil && !result.IsError && result.Subtype == "success": // done as it was stopped: the board has it
		ev.Cost = result.Cost
	case r.stopped != nil:
		ev.Err = r.stopped
	case result != nil:
		ev.Cost = result.Cost
		ev.Err = fail(result.Result + " " + string(result.Errors) + " " + stderr)
		if ev.Err == nil { // a failure that says nothing is a failure still
			ev.Err = fmt.Errorf("%s ended the round with %s", name, cmp.Or(result.Subtype, "an error"))
		}
	default:
		ev.Err = fail(stderr)
		switch {
		case ev.Err != nil:
		case werr != nil:
			ev.Err = fmt.Errorf("%s stopped: %v", name, werr)
		default:
			ev.Err = fmt.Errorf("%s ended without an answer", name)
		}
	}
	r.over = true
	r.ev = ev
	r.on(ev)
	close(r.done)
}

var resetsAt = regexp.MustCompile(`\|(\d{10})\b`)

// failure is what Claude Code's words about a failed round say went wrong; nil for no words.
func failure(said string) error {
	s := strings.TrimSpace(said)
	if s == "" {
		return nil
	}
	low := strings.ToLower(s)
	switch {
	case strings.Contains(low, "no conversation found"):
		return ErrNoSession
	case strings.Contains(low, "/login"), strings.Contains(low, "not logged in"), strings.Contains(low, "log in"),
		strings.Contains(low, "invalid api key"), strings.Contains(low, "authentication"), strings.Contains(low, "oauth token"):
		return ErrSignedOut
	case strings.Contains(low, "usage limit"), strings.Contains(low, "hit your limit"), strings.Contains(low, "limit reached"),
		strings.Contains(low, "rate limit"):
		e := &LimitError{}
		if m := resetsAt.FindStringSubmatch(s); m != nil {
			if sec, err := strconv.ParseInt(m[1], 10, 64); err == nil {
				e.Until = time.Unix(sec, 0)
			}
		}
		return e
	case strings.Contains(low, "connection error"), strings.Contains(low, "enotfound"), strings.Contains(low, "econnrefused"),
		strings.Contains(low, "network"), strings.Contains(low, "fetch failed"), strings.Contains(low, "etimedout"):
		return ErrOffline
	}
	if len(s) > 300 {
		s = s[len(s)-300:]
	}
	return errors.New(s)
}

// tail keeps the last few KB written to it: a program's last words on stderr.
type tail struct {
	mu  sync.Mutex
	buf []byte
}

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, p...)
	if len(t.buf) > 4<<10 {
		t.buf = t.buf[len(t.buf)-4<<10:]
	}
	return len(p), nil
}

func (t *tail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return string(t.buf)
}
