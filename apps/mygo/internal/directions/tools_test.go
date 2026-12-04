package directions

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// fakeTools are a claude, node and adeck on a folder of their own that print the versions and sign-in given; an empty
// version leaves the tool out.
func fakeTools(t *testing.T, claude string, signedIn bool, node, adeck string) string {
	t.Helper()
	dir := t.TempDir()
	put := func(name, script string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if claude != "" {
		in := "false"
		if signedIn {
			in = "true"
		}
		put("claude", `if [ "$1" = auth ]; then echo '{"loggedIn": `+in+`, "authMethod": "oauth_token"}'; else echo '`+claude+` (Claude Code)'; fi`+"\n")
	}
	if node != "" {
		put("node", "echo v"+node+"\n")
	}
	if adeck != "" {
		put("adeck", "echo 'artideck "+adeck+"'\n")
	}
	return dir
}

// Check tells the first thing missing, in the order the reader would fix them.
func TestCheck(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct {
		name                 string
		claude               string
		signedIn             bool
		node, adeck, ownNode string
		want                 Problem
	}{
		{"ready", "2.1.332", true, "22.11.0", "1.118.2", "", Ready},
		{"no claude", "", true, "22.11.0", "1.118.2", "", NoClaude},
		{"old claude", "1.0.128", true, "22.11.0", "1.118.2", "", OldClaude},
		{"signed out", "2.1.332", false, "22.11.0", "1.118.2", "", SignedOut},
		{"no node", "2.1.332", true, "", "1.118.2", "", NoNode},
		{"old node", "2.1.332", true, "18.19.0", "1.118.2", "", NoNode},
		{"no artideck", "2.1.332", true, "22.11.0", "", "", NoArtideck},
		{"old artideck", "2.1.332", true, "22.11.0", "1.51.2", "", OldArtideck},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := fakeTools(t, c.claude, c.signedIn, c.node, c.adeck)
			tools, p := Check(ctx, dir, c.ownNode)
			if p != c.want {
				t.Errorf("problem %d, want %d (%+v)", p, c.want, tools)
			}
			if p == Ready && (tools.Claude == "" || tools.Artideck == "" || tools.ClaudeVersion != "2.1.332") {
				t.Errorf("ready without its tools: %+v", tools)
			}
		})
	}
	// What both lack is told, Claude Code's first, for the reader to set up at once.
	if tools, p := Check(ctx, fakeTools(t, "2.1.332", false, "22.11.0", ""), ""); p != SignedOut ||
		len(tools.Lacks) != 2 || tools.Lacks[0] != SignedOut || tools.Lacks[1] != NoArtideck {
		t.Errorf("both: %d, lacks %v", p, tools.Lacks)
	}
	// Without a Node.js of the reader's, Trie's own runs Artideck, and goes on Path for its launcher.
	dir := fakeTools(t, "2.1.332", true, "", "1.118.2")
	own := filepath.Join(fakeTools(t, "", true, "22.11.0", ""), "node")
	tools, p := Check(ctx, dir, own)
	if p != Ready || tools.Node != own || filepath.SplitList(tools.Path)[0] != filepath.Dir(own) {
		t.Errorf("own node: %d %+v", p, tools)
	}
}

// Claude Code, Codex and Artideck are looked at at once, once the Node.js Codex and Artideck run on is found: with
// each command taking took, the look takes about the longest of the three, not their sum, and finds what looking at
// them one after another finds.
func TestCheckAtOnce(t *testing.T) {
	const took = 150 * time.Millisecond
	dir := t.TempDir()
	put := func(name, script string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\nsleep 0.15\n"+script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	put("claude", `if [ "$1" = auth ]; then echo '{"loggedIn": true}'; else echo '2.1.332 (Claude Code)'; fi`+"\n")
	put("node", "echo v22.11.0\n")
	put("adeck", "echo 'artideck 1.118.2'\n")
	put("codex", `case "$1" in
debug) echo '{"models":[{"slug":"a","display_name":"A","visibility":"list","priority":1,"upgrade":null}]}' ;;
login) echo 'Logged in using ChatGPT' ;;
*) echo 'codex-cli 0.172.0' ;;
esac
`)
	path := dir + string(os.PathListSeparator) + "/usr/bin:/bin"
	ctx := context.Background()
	// As it was looked at before, one command after another: Claude Code's, Artideck's, then Codex's.
	start := time.Now()
	var seq Tools
	seq.Path = path
	seq.claude(ctx, path)
	if seq.node(ctx, path, "") == Ready {
		seq.artideck(ctx)
	}
	if seq.Codex = lookPath("codex", seq.Path); seq.Codex != "" {
		seq.CodexModels = seq.codexModels(ctx)
		seq.CodexVersion = version(ctx, seq.Codex, seq.Path, "--version")
		codexSignedIn(ctx, seq.Codex, seq.Path)
	}
	before := time.Since(start)
	start = time.Now()
	tools, p := Check(ctx, path, "")
	after := time.Since(start)
	t.Logf("with each command taking %v: one after another %v, at once %v", took, before.Round(time.Millisecond),
		after.Round(time.Millisecond))
	if p != Ready || tools.CodexLack != Ready || len(tools.Lacks) != 0 || tools.ClaudeVersion != "2.1.332" ||
		tools.CodexVersion != "0.172.0" || tools.ArtideckVersion != "1.118.2" || len(tools.CodexModels) != 1 ||
		tools.Path != seq.Path || tools.Node != seq.Node || tools.Artideck != seq.Artideck {
		t.Errorf("found %+v (%d), not as one after another, %+v", tools, p, seq)
	}
	if after > 4*took {
		t.Errorf("the look took %v, past the longest of the three, %v", after, 3*took)
	}
}

// Versions compare by their numbers; one that cannot be read is too old.
func TestOlder(t *testing.T) {
	for _, c := range []struct {
		v, min string
		want   bool
	}{
		{"2.1.332", "2.1.0", false}, {"2.1.0", "2.1.0", false}, {"2.0.99", "2.1.0", true},
		{"10.0.0", "9.9.9", false}, {"v22.11.0", "20.12.0", false}, {"", "1.0.0", true}, {"unknown", "1.0.0", true},
	} {
		if got := older(c.v, c.min); got != c.want {
			t.Errorf("older(%q, %q) = %v", c.v, c.min, got)
		}
	}
}
