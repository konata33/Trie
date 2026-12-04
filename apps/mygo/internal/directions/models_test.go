package directions

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// next tells whether args have flag with value right after it, at any of its places.
func next(args []string, flag, value string) bool {
	for i := range len(args) - 1 {
		if args[i] == flag && args[i+1] == value {
			return true
		}
	}
	return false
}

// Both AIs draw with the model and effort asked for, Codex in a session gone on with too, the session still last; asked
// for neither, each draws with its own.
func TestModelArgs(t *testing.T) {
	o := Options{Tools: Tools{Path: "/usr/bin:/bin"}, Relay: []string{"/usr/bin/true"}, Model: "opus", Effort: "max"}
	args, err := o.args()
	if err != nil || !next(args, "--model", "opus") || !next(args, "--effort", "max") {
		t.Errorf("Claude Code's: %q (%v)", args, err)
	}
	o.Model, o.Effort = "", ""
	if args, _ := o.args(); slices.Contains(args, "--model") || slices.Contains(args, "--effort") {
		t.Errorf("Claude Code's, asked for neither: %q", args)
	}
	o.Agent, o.Model, o.Effort = Codex, "gpt-6.2-astra", "xhigh"
	for _, session := range []string{"", "t-1"} {
		o.Session = session
		args := o.codexArgs()
		if !next(args, "-m", "gpt-6.2-astra") || !next(args, "-c", `model_reasoning_effort="xhigh"`) {
			t.Errorf("Codex's (session %q): %q", session, args)
		}
		if session != "" && (!slices.Equal(args[:2], []string{"exec", "resume"}) || slices.Index(args, "-m") > slices.Index(args, "--") ||
			!slices.Equal(args[len(args)-3:], []string{"--", "t-1", "-"})) {
			t.Errorf("Codex's, going on: %q", args)
		}
	}
	o.Model, o.Effort = "", ""
	if args := strings.Join(o.codexArgs(), "\n"); strings.Contains(args, "\n-m\n") || strings.Contains(args, "model_reasoning_effort") {
		t.Errorf("Codex's, asked for neither: %q", args)
	}
}

const codexList = `{"models":[
{"slug":"b","display_name":"B","visibility":"list","priority":2,"upgrade":null,"supported_reasoning_levels":[{"effort":"low"},{"effort":"high"},{"effort":"ultra"}]},
{"slug":"a","display_name":"A","visibility":"list","priority":1,"upgrade":null,"supported_reasoning_levels":[{"effort":"max"},{"effort":"medium"}]},
{"slug":"old","display_name":"Old","visibility":"list","priority":0,"upgrade":{"model":"a"},"supported_reasoning_levels":[{"effort":"low"}]},
{"slug":"hidden","display_name":"Hidden","visibility":"hide","priority":0,"upgrade":null},
{"slug":"c","visibility":"list","priority":3},
{"slug":"d","display_name":"D","visibility":"list","priority":5},
{"slug":"e","display_name":"E","visibility":"list","priority":4}
]}`

// Of Codex's list, the models it lists and would not have the reader move on from, by its order, four at most, with the
// efforts there are of theirs, ultra not among them.
func TestCodexModelList(t *testing.T) {
	got := codexModelList([]byte(codexList))
	ids := make([]string, len(got))
	for i, m := range got {
		ids[i] = m.ID
	}
	if !slices.Equal(ids, []string{"a", "b", "c", "e"}) {
		t.Fatalf("models %q", ids)
	}
	if !slices.Equal(got[0].Efforts, []string{"medium", "max"}) || !slices.Equal(got[1].Efforts, []string{"low", "high"}) ||
		got[1].Name != "B" || got[2].Name != "c" || len(got[2].Efforts) != 0 {
		t.Errorf("%+v", got)
	}
	for _, raw := range []string{"", "not json", `{"models":[]}`} {
		if got := codexModelList([]byte(raw)); got != nil {
			t.Errorf("%q: %+v", raw, got)
		}
	}
}

// Codex's list is read from the Codex found, told nothing of another provider; one that cannot say gives none.
func TestCodexModels(t *testing.T) {
	dir := t.TempDir()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.WriteFile(filepath.Join(dir, "models.json"), []byte(codexList), 0o644))
	put := func(script string) Tools {
		p := filepath.Join(dir, "codex")
		must(os.WriteFile(p, []byte("#!/bin/sh\n"+script), 0o755))
		return Tools{Codex: p, Path: "/usr/bin:/bin"}
	}
	t.Setenv("CODEX_API_KEY", "sk-reader")
	t.Setenv("OPENAI_BASE_URL", "https://elsewhere.example")
	ctx := context.Background()
	tools := put(`[ -n "$CODEX_API_KEY$OPENAI_BASE_URL" ] && exit 3
[ "$1 $2 $3" = "debug models --bundled" ] || exit 4
cat '` + filepath.Join(dir, "models.json") + "'\n")
	if got := tools.codexModels(ctx); len(got) != 4 || got[0].ID != "a" {
		t.Errorf("listed %+v", got)
	}
	for _, script := range []string{"exit 1\n", "echo 'codex-cli 0.98.0'\n"} {
		if got := put(script).codexModels(ctx); got != nil {
			t.Errorf("%q listed %+v", script, got)
		}
	}
}

// A round tells the model drawing it: Claude Code's as its first line names it, Codex's as asked for.
func TestRoundTellsModel(t *testing.T) {
	out := strings.Replace(goodRound, `"subtype":"init",`, `"subtype":"init","model":"claude-opus-5-5",`, 1)
	tools, dir := fakeClaude(t, out, "", "", 0)
	evs := collect(t, tools, Options{Model: "opus", Effort: "max"}, false)
	if len(evs) == 0 || evs[len(evs)-1].Model != "claude-opus-5-5" {
		t.Errorf("Claude Code's: %+v", evs)
	}
	if args := codexArgsOf(t, dir); !next(args, "--model", "opus") || !next(args, "--effort", "max") {
		t.Errorf("Claude Code was run with %q", args)
	}
	tools, _ = fakeCodex(t, goodCodexRound, "", "", 0)
	evs = collect(t, tools, Options{Agent: Codex, Model: "gpt-6.2-sol"}, false)
	if len(evs) == 0 || evs[0].Model != "gpt-6.2-sol" || evs[len(evs)-1].Model != "gpt-6.2-sol" {
		t.Errorf("Codex's: %+v", evs)
	}
}
