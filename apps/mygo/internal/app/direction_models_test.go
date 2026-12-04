package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"trie/internal/directions"
	"trie/internal/locales"
)

// codexList stands in for the models a Codex lists.
var codexList = []directions.Model{
	{ID: "gpt-6.2-sol", Name: "GPT-6.2-Sol", Efforts: directions.Efforts},
	{ID: "gpt-6.2-astra", Name: "GPT-6.2-Astra", Efforts: directions.Efforts},
}

// Chosen on a direction's switch, a model and an effort are the direction's and the reader's last for the AI: a model
// closes the menu, an effort keeps it open. The next round draws with them, the same AI going on with its session.
// Another AI, chosen in the menu, which stays open, shows its own models; sent, it takes the direction over with what
// was last chosen for it, and the replies then name the model each was drawn with.
func TestDirectionModelPick(t *testing.T) {
	tools, dir := agentTools(t, true, true)
	tools.CodexModels = codexList
	standIn(t, tools)
	a, _ := newTestApp(t)
	d, err := a.dirStore().New("设置页", nil, time.Now())
	must(t, err)
	d.Asked, d.Session, d.Rounds, d.Shown = "做一个设置页", "s-old", 2, 2
	must(t, a.dirStore().Save(d))
	a.reloadDirs()
	tt := ui.NewTester(a.View, 1280, 850)
	settle(tt)
	a.Press("dir:" + d.ID)
	settle(tt)
	whenDone(t, tt, func() bool { return a.dirs.known })
	settle(tt)
	if pk := a.pickFor(d.ID); pk != (agentPick{directions.Claude, "opus", "high"}) {
		t.Fatalf("starts with %+v", pk)
	}
	// The switch, the round button and the words stand on whole pixels at 1× and 2×.
	for _, scale := range []float32{1, 2} {
		tt.SetScale(scale)
		settle(tt)
		for _, name := range []string{a.switchLabel(a.pickFor(d.ID)), locales.DirectionSend(), locales.DirectionComposer()} {
			n, ok := tt.Access(name)
			r := n.Bounds
			if whole := func(v float32) bool { return v*scale == float32(int(v*scale)) }; !ok || !whole(r.X) || !whole(r.Y) ||
				!whole(r.W) || !whole(r.H) {
				t.Errorf("at %g×, %q at %+v (%v)", scale, name, r, ok)
			}
		}
	}
	tt.SetScale(1)
	settle(tt)
	open := func() {
		t.Helper()
		must(t, tt.Click(a.switchLabel(a.pickFor(d.ID))))
		settle(tt)
	}
	menuOpen := func() bool { _, ok := tt.Access(locales.DirectionEffort()); return ok }
	open()
	must(t, tt.Click("Sonnet 5.5"))
	settle(tt)
	if menuOpen() {
		t.Error("the menu stayed open as a model was chosen")
	}
	open()
	must(t, tt.Click(locales.DirectionEffortMax()))
	settle(tt)
	if !menuOpen() {
		t.Error("the menu closed as an effort was chosen")
	}
	// The keys: End to the efforts, on the one chosen; ← to the one before; Enter chooses it, the menu staying.
	tt.Key(0, ui.KeyEnd)
	tt.Key(0, ui.KeyLeft)
	tt.Key(0, ui.KeyEnter)
	settle(tt)
	if pk := a.pickFor(d.ID); pk.effort != "xhigh" || !menuOpen() {
		t.Errorf("the keys chose %q, the menu open %v", pk.effort, menuOpen())
	}
	tt.Key(0, ui.KeyRight)
	tt.Key(0, ui.KeyEnter)
	settle(tt)
	tt.Key(0, ui.KeyEscape)
	settle(tt)
	got := a.direction(d.ID)
	if got.Model != "sonnet" || got.Effort != "max" || a.prefs.Picks[directions.Claude] != (modelPick{"sonnet", "max"}) {
		t.Fatalf("the direction's %q %q, the reader's %+v", got.Model, got.Effort, a.prefs.Picks)
	}
	if data, _ := os.ReadFile(filepath.Join(a.opt.DataDir, prefsFile)); !strings.Contains(string(data), `"model": "sonnet"`) {
		t.Errorf("prefs.json %s", data)
	}
	a.dirPage(d.ID).draft = "导航再紧凑一点"
	a.sendDirection(d.ID)
	whenDone(t, tt, func() bool { return !a.running(d.ID) && a.direction(d.ID).Rounds == 3 })
	args, _ := os.ReadFile(filepath.Join(dir, "claude-args"))
	for _, want := range []string{"--model\nsonnet\n", "--effort\nmax\n", "--resume\ns-old\n"} {
		if !strings.Contains(string(args), want) {
			t.Errorf("Claude Code was run without %q:\n%s", want, args)
		}
	}
	if n := a.direction(d.ID).Notes[0]; n.Agent != directions.Claude || n.Model != "sonnet" || n.Effort != "max" {
		t.Errorf("noted %+v", n)
	}

	open()
	must(t, tt.Click(locales.DirectionCodex()))
	settle(tt)
	if _, ok := tt.Access("GPT-6.2 Sol"); !ok || !menuOpen() {
		t.Fatalf("Codex chosen, the menu: %q", tt.Texts())
	}
	must(t, tt.Click("GPT-6.2 Astra"))
	settle(tt)
	if pk := a.pickFor(d.ID); pk != (agentPick{directions.Codex, "gpt-6.2-astra", "high"}) {
		t.Errorf("Codex chosen: %+v", pk)
	}
	if got := a.direction(d.ID); got.DrawnBy() != directions.Claude || got.Model != "sonnet" {
		t.Errorf("chosen, not sent, the direction changed: %+v", got)
	}
	a.dirPage(d.ID).draft = "换一种配色"
	a.sendDirection(d.ID)
	whenDone(t, tt, func() bool { return !a.running(d.ID) && a.direction(d.ID).Rounds == 4 })
	args, _ = os.ReadFile(filepath.Join(dir, "codex-args"))
	if !strings.Contains(string(args), "-m\ngpt-6.2-astra\n") || !strings.Contains(string(args), `model_reasoning_effort="high"`) {
		t.Errorf("Codex was run with\n%s", args)
	}
	got = a.direction(d.ID)
	if got.Agent != directions.Codex || got.Model != "gpt-6.2-astra" || got.Effort != "high" {
		t.Errorf("taken over: %q %q %q", got.Agent, got.Model, got.Effort)
	}
	if names := a.drawnWith(got); names[3] != "Sonnet 5.5" || names[4] != "GPT-6.2 Astra" {
		t.Errorf("the replies name %v", names)
	}
	// Drawn with one model, the replies name none.
	got.Notes = got.Notes[:1]
	if names := a.drawnWith(got); names != nil {
		t.Errorf("one model, the replies name %v", names)
	}
}

// Claude Code's models are its aliases, written with the version its rounds last named them by; Codex's as it lists
// them. What is kept for an AI is fitted to what it takes now.
func TestDirectionModelNames(t *testing.T) {
	for full, want := range map[string][2]string{
		"claude-opus-5-5":            {"opus", "5.5"},
		"claude-haiku-4-5-20251001":  {"haiku", "4.5"},
		"claude-3-5-sonnet-20241022": {"sonnet", "3.5"},
		"claude-fable-5-2[1m]":       {"fable", "5.2"},
		"gpt-6.2-sol":                {"", ""},
		"opus":                       {"", ""},
	} {
		if tier, v := claudeVersion(full); tier != want[0] || v != want[1] {
			t.Errorf("%s: %q %q", full, tier, v)
		}
	}
	a, _ := newTestApp(t)
	if got := a.modelName(directions.Claude, "opus"); got != "Opus 5.5" {
		t.Errorf("not yet seen, the version Trie knows: %q", got)
	}
	a.dirs.run = &dirRun{job: dirJob{id: "a0000001", agent: directions.Claude}}
	a.dirEvent(a.dirs.run, directions.Event{Model: "claude-opus-5-6"})
	if got := a.modelName(directions.Claude, "opus"); got != "Opus 5.6" || readPrefs(a.opt.DataDir).Seen["opus"] != "claude-opus-5-6" {
		t.Errorf("seen: %q, kept %v", got, readPrefs(a.opt.DataDir).Seen)
	}
	if got := a.modelName(directions.Claude, "claude-sonnet-5-5"); got != "Sonnet 5.5" {
		t.Errorf("a full name: %q", got)
	}
	if got := a.modelName(directions.Codex, ""); got != locales.DirectionDefaultModel() {
		t.Errorf("Codex unlisted: %q", got)
	}
	if pk := a.fit(agentPick{agent: directions.Codex, model: "gpt-6.2-astra", effort: "max"}); pk != (agentPick{directions.Codex, "", "max"}) {
		t.Errorf("Codex unlisted, fitted: %+v", pk)
	}
	a.dirs.tools.CodexModels = append(codexList[:1:1], directions.Model{ID: "gpt-6.1-terra", Name: "GPT-6.1 Terra",
		Efforts: []string{"low", "medium"}})
	for _, c := range []struct{ in, want agentPick }{
		{agentPick{directions.Claude, "", ""}, agentPick{directions.Claude, "opus", "high"}},
		{agentPick{directions.Claude, "gone", "ultra"}, agentPick{directions.Claude, "opus", "high"}},
		{agentPick{directions.Codex, "", ""}, agentPick{directions.Codex, "gpt-6.2-sol", "high"}},
		{agentPick{directions.Codex, "gpt-6.1-terra", "max"}, agentPick{directions.Codex, "gpt-6.1-terra", "medium"}},
	} {
		if got := a.fit(c.in); got != c.want {
			t.Errorf("%+v fitted to %+v, not %+v", c.in, got, c.want)
		}
	}
	if got := a.modelName(directions.Codex, "gpt-6.1-terra"); got != "GPT-6.1 Terra" {
		t.Errorf("Codex listed: %q", got)
	}
}

// Folding or unfolding, the board's page keeps one width, its card's beside the folded sheet, at the card's right: what
// of it lies past the card's left edge is the cut, which its canvas and tools stand in past.
func TestDirectionBoardPageW(t *testing.T) {
	room := ui.Rect{W: 1048, H: 798}
	page := boardPageW(room)
	if page != boardRect(room, spineW).W {
		t.Fatalf("the page is %g wide, not the card's beside the folded sheet, %g", page, boardRect(room, spineW).W)
	}
	for w := float32(sheetW); w >= spineW; w -= 7 {
		at := boardRect(room, w)
		if got := at.W + boardCut(w); got != page {
			t.Errorf("beside the sheet %g wide, the card and the cut are %g wide, not the page's %g", w, got, page)
		}
	}
	if boardCut(spineW) != 0 || boardCut(sheetW) != sheetW-spineW {
		t.Errorf("cut folded %g, open %g", boardCut(spineW), boardCut(sheetW))
	}
}
