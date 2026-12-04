package directions

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// waitDelay is how long a command killed as its time ran out has to let go of its output: what it started and left
// holding it, as a login shell's jobs may, does not keep the reader waiting on it.
const waitDelay = time.Second

// The oldest tools a direction is drawn with: Claude Code that takes stream-json input, dontAsk permissions and
// setting sources; the Artideck whose board and comment commands Trie reads; the Node.js Artideck runs on; the Codex
// whose sandbox permissions, network proxy and --json events a Codex round is run with.
const (
	MinClaude   = "2.1.0"
	MinArtideck = "1.118.0"
	MinNode     = "20.12.0"
	MinCodex    = "0.172.0"
)

// Problem is what keeps a direction from being drawn, as the reader is told (PAGES.md 方向 准备、出错).
type Problem int

const (
	Ready          Problem = iota
	NoClaude               // Claude Code is not on this Mac
	OldClaude              // older than MinClaude
	SignedOut              // Claude Code is not signed in
	NoNode                 // no Node.js to run Artideck on: Trie gets its own
	NoArtideck             // Artideck is not installed
	OldArtideck            // older than MinArtideck
	NoCodex                // Codex is not on this Mac
	OldCodex               // older than MinCodex
	CodexSignedOut         // Codex is not signed in
)

// Tools are the reader's tools as found, and Path, the PATH they run with.
type Tools struct {
	Claude, ClaudeVersion     string
	Codex, CodexVersion       string
	Node, NodeVersion         string // node, its folder on Path
	Artideck, ArtideckVersion string
	Path                      string
	// Lacks are the problems found drawing with Claude Code, its own first, then Artideck's: one each at most.
	Lacks []Problem
	// CodexLack is what keeps Codex itself from drawing, Ready for nothing; LacksFor(Codex) adds Artideck's.
	CodexLack Problem
	// CodexModels are the models Codex offers (codexModels); none when it could not say, Codex then drawing with its own.
	CodexModels []Model
}

// Check finds the tools on path (LoginPath) and tells the first problem drawing with Claude Code, Ready when there is
// none; Lacks has Claude Code's and Artideck's, CodexLack Codex's. node is the Node.js Trie keeps of its own, "" for
// none; one on path new enough comes first. Claude Code, Codex and Artideck are looked at at once, each in its own
// Tools: Codex and Artideck once the Node.js they run on is found, as Codex's own command is a Node.js script too.
func Check(ctx context.Context, path, node string) (Tools, Problem) {
	var claude, codex Tools
	var lacks [2]Problem // Claude Code's, Artideck's
	var codexLack Problem
	var wg sync.WaitGroup
	wg.Go(func() { lacks[0] = claude.claude(ctx, path) })
	t := Tools{Path: path}
	lacks[1] = t.node(ctx, path, node)
	codex.Path = t.Path
	wg.Go(func() { codexLack = codex.codex(ctx) })
	if lacks[1] == Ready {
		lacks[1] = t.artideck(ctx)
	}
	wg.Wait()
	t.Claude, t.ClaudeVersion = claude.Claude, claude.ClaudeVersion
	t.Codex, t.CodexVersion, t.CodexModels, t.CodexLack = codex.Codex, codex.CodexVersion, codex.CodexModels, codexLack
	for _, p := range lacks {
		if p != Ready {
			t.Lacks = append(t.Lacks, p)
		}
	}
	return t, t.Problem(Claude)
}

// Has tells whether a is on this Mac, too old or signed out as it may be.
func (t Tools) Has(a Agent) bool {
	if a == Codex {
		return t.Codex != ""
	}
	return t.Claude != ""
}

// LacksFor are the problems drawing with a: a's own first, then Artideck's, one each at most.
func (t Tools) LacksFor(a Agent) []Problem {
	if a != Codex {
		return slices.Clone(t.Lacks)
	}
	var lacks []Problem
	switch {
	case t.Codex == "":
		lacks = append(lacks, NoCodex)
	case t.CodexLack != Ready:
		lacks = append(lacks, t.CodexLack)
	}
	for _, p := range t.Lacks {
		if p == NoNode || p == NoArtideck || p == OldArtideck {
			lacks = append(lacks, p)
		}
	}
	return lacks
}

// Problem is the first problem drawing with a, Ready when there is none.
func (t Tools) Problem(a Agent) Problem {
	if lacks := t.LacksFor(a); len(lacks) > 0 {
		return lacks[0]
	}
	return Ready
}

// claude finds Claude Code on path, and tells what keeps it from drawing.
func (t *Tools) claude(ctx context.Context, path string) Problem {
	t.Claude = lookPath("claude", path)
	if t.Claude == "" {
		return NoClaude
	}
	t.ClaudeVersion = version(ctx, t.Claude, path, "--version")
	if older(t.ClaudeVersion, MinClaude) {
		return OldClaude
	}
	if !signedIn(ctx, t.Claude, path) {
		return SignedOut
	}
	return Ready
}

// node finds the Node.js Artideck runs on, on path or Trie's own node, its folder put first on t.Path, where Artideck's
// launcher and Codex's command find it; NoNode for none new enough.
func (t *Tools) node(ctx context.Context, path, node string) Problem {
	t.Node = lookPath("node", path)
	if t.Node != "" {
		t.NodeVersion = version(ctx, t.Node, path, "--version")
	}
	if (t.Node == "" || older(t.NodeVersion, MinNode)) && node != "" {
		t.Node, t.NodeVersion = node, version(ctx, node, path, "--version")
	}
	if t.Node == "" || older(t.NodeVersion, MinNode) {
		return NoNode
	}
	t.Path = filepath.Dir(t.Node) + string(os.PathListSeparator) + path
	return Ready
}

// artideck finds Artideck on t.Path, with the Node.js it runs on (node), and tells what it lacks.
func (t *Tools) artideck(ctx context.Context) Problem {
	t.Artideck = lookPath("adeck", t.Path)
	if t.Artideck == "" {
		return NoArtideck
	}
	t.ArtideckVersion = version(ctx, t.Artideck, t.Path, "--version")
	if older(t.ArtideckVersion, MinArtideck) {
		return OldArtideck
	}
	return Ready
}

// codex finds Codex on t.Path, and tells what keeps it from drawing.
func (t *Tools) codex(ctx context.Context) Problem {
	t.Codex = lookPath("codex", t.Path)
	if t.Codex == "" {
		return NoCodex
	}
	// Its list is asked with its version, at once; its sign-in only of one new enough to know the command.
	found := *t
	var wg sync.WaitGroup
	wg.Go(func() { t.CodexModels = found.codexModels(ctx) })
	t.CodexVersion = version(ctx, t.Codex, t.Path, "--version")
	wg.Wait()
	if older(t.CodexVersion, MinCodex) {
		return OldCodex
	}
	if !codexSignedIn(ctx, t.Codex, t.Path) {
		return CodexSignedOut
	}
	return Ready
}

// Env is the environment the tools run in: Trie's own, with t.Path, and without the marks Claude Code leaves in the
// programs it runs, which would keep a Trie opened from one from starting another. Its sign-in variables stay.
func (t Tools) Env() []string {
	var env []string
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		if k == "PATH" || k == "CLAUDECODE" || k == "CLAUDE_CODE_ENTRYPOINT" {
			continue
		}
		env = append(env, kv)
	}
	return append(env, "PATH="+t.Path)
}

// LoginPath is PATH as the reader's login shell sets it, which an app opened from the Dock is not given (a Trie opened
// from the Dock would find no claude), then the folders the tools install to.
func LoginPath(ctx context.Context) string {
	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = "/bin/zsh"
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, shell, "-ilc", `printf '<trie-path>%s</trie-path>' "$PATH"`)
	cmd.Stdin = nil
	cmd.WaitDelay = waitDelay
	out, _ := cmd.Output()
	path := ""
	if _, rest, ok := bytes.Cut(out, []byte("<trie-path>")); ok {
		if p, _, ok := bytes.Cut(rest, []byte("</trie-path>")); ok {
			path = string(p)
		}
	}
	home, _ := os.UserHomeDir()
	dirs := filepath.SplitList(path)
	dirs = append(dirs, filepath.SplitList(os.Getenv("PATH"))...)
	dirs = append(dirs, filepath.Join(home, ".local", "bin"), filepath.Join(home, ".claude", "local"),
		"/opt/homebrew/bin", "/usr/local/bin", "/usr/bin", "/bin")
	var seen []string
	for _, d := range dirs {
		if d != "" && !contains(seen, d) {
			seen = append(seen, d)
		}
	}
	return strings.Join(seen, string(os.PathListSeparator))
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// lookPath is the first file called name on path that can run, "" for none.
func lookPath(name, path string) string {
	for _, dir := range filepath.SplitList(path) {
		p := filepath.Join(dir, name)
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() && fi.Mode()&0o111 != 0 {
			return p
		}
	}
	return ""
}

var semver = regexp.MustCompile(`\d+\.\d+\.\d+`)

// version is the version the program at bin prints with flag, "" when it prints none in time.
func version(ctx context.Context, bin, path, flag string) string {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, flag)
	cmd.Env = Tools{Path: path}.Env()
	cmd.WaitDelay = waitDelay
	out, _ := cmd.CombinedOutput()
	return semver.FindString(string(out))
}

// older tells whether version v is older than min; an unknown version is.
func older(v, min string) bool {
	a, b := parts(v), parts(min)
	if a == nil {
		return true
	}
	for i := range 3 {
		if a[i] != b[i] {
			return a[i] < b[i]
		}
	}
	return false
}

func parts(v string) []int {
	f := strings.Split(semver.FindString(v), ".")
	if len(f) != 3 {
		return nil
	}
	out := make([]int, 3)
	for i, s := range f {
		n, err := strconv.Atoi(s)
		if err != nil {
			return nil
		}
		out[i] = n
	}
	return out
}

// signedIn tells whether Claude Code says it is signed in. A Claude Code that cannot say counts as signed in: its
// round then tells, as a round of one signed out does.
func signedIn(ctx context.Context, claude, path string) bool {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, claude, "auth", "status", "--json")
	cmd.Env = Tools{Path: path}.Env()
	cmd.WaitDelay = waitDelay
	out, err := cmd.Output()
	var st struct {
		LoggedIn *bool `json:"loggedIn"`
	}
	if json.Unmarshal(bytes.TrimSpace(out), &st) != nil || st.LoggedIn == nil {
		return err == nil || !strings.Contains(string(out), "loggedIn")
	}
	return *st.LoggedIn
}

// codexSignedIn tells whether Codex says it is signed in: "Logged in using ChatGPT" or "Not logged in". A Codex that
// cannot say counts as signed in, as Claude Code does.
func codexSignedIn(ctx context.Context, codex, path string) bool {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, codex, "login", "status")
	cmd.Env = Tools{Path: path}.Env()
	cmd.WaitDelay = waitDelay
	out, _ := cmd.CombinedOutput()
	return !strings.Contains(strings.ToLower(string(out)), "not logged in")
}
