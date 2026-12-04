package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"

	"trie/internal/directions"
	"trie/internal/locales"
	"trie/internal/reader"
)

// agentTools stands in for the reader's tools, the AIs given on this Mac and ready: an Artideck whose board is at a link
// no page loads, and each AI given keeping the arguments it is run with and the messages it is sent (in dir, as
// claude-args, claude-in, codex-args, codex-in), drawing each round in a new session: Claude Code's s-new, Codex's
// t-new. What they lack is as Check tells it.
func agentTools(t *testing.T, claude, codex bool) (tools directions.Tools, dir string) {
	t.Helper()
	dir = t.TempDir()
	write := func(name, s string) string {
		p := filepath.Join(dir, name)
		must(t, os.WriteFile(p, []byte("#!/bin/sh\n"+s), 0o755))
		return p
	}
	tools = directions.Tools{Artideck: write("adeck", `echo '{"data":{"localUrl":"http://127.0.0.1:9/board"}}'`+"\n"),
		Path: "/usr/bin:/bin"}
	if claude {
		tools.Claude = write("claude", `printf '%s\n' "$@" > '`+dir+`/claude-args'
cat >> '`+dir+`/claude-in'
echo '{"type":"system","subtype":"init","session_id":"s-new"}'
echo '{"type":"assistant","message":{"content":[{"type":"text","text":"画好了。"}]}}'
echo '{"type":"result","subtype":"success","is_error":false,"result":"画好了。","session_id":"s-new"}'
`)
	} else {
		tools.Lacks = []directions.Problem{directions.NoClaude}
	}
	if codex {
		tools.Codex = write("codex", `printf '%s\n' "$@" > '`+dir+`/codex-args'
cat >> '`+dir+`/codex-in'
echo '{"type":"thread.started","thread_id":"t-new"}'
echo '{"type":"item.completed","item":{"id":"item_0","type":"agent_message","text":"画好了。"}}'
echo '{"type":"turn.completed","usage":{"input_tokens":1,"cached_input_tokens":0,"output_tokens":1,"reasoning_output_tokens":0}}'
`)
	} else {
		tools.CodexLack = directions.NoCodex
	}
	return tools, dir
}

// standIn has the reader's tools found as tools.
func standIn(t *testing.T, tools directions.Tools) {
	t.Helper()
	real := checkTools
	checkTools = func(context.Context) (directions.Tools, directions.Problem) {
		return tools, tools.Problem(directions.Claude)
	}
	t.Cleanup(func() { checkTools = real })
}

// switchShown tells whether the AI switch shows on direction id's page, or on 新建方向 for "", and naming which AI.
func switchShown(a *App, tt *ui.Tester, id string) (string, bool) {
	for _, ag := range []directions.Agent{directions.Claude, directions.Codex} {
		pk := a.lastPick(ag)
		if id != "" {
			pk = a.pickOf(id, ag)
		}
		if _, ok := tt.Access(a.switchLabel(pk)); ok {
			return agentName(ag), true
		}
	}
	return "", false
}

// The AI switch shows on 新建方向 once the tools were looked for, with an AI on this Mac: not before they were, to go
// again; with one alone too, its model and effort being the reader's to choose.
func TestDirectionAgentSwitchShows(t *testing.T) {
	for _, c := range []struct {
		name          string
		claude, codex bool
	}{{"both", true, true}, {"Claude Code alone", true, false}, {"Codex alone", false, true}} {
		t.Run(c.name, func(t *testing.T) {
			tools, _ := agentTools(t, c.claude, c.codex)
			release := make(chan struct{})
			var once sync.Once
			let := func() { once.Do(func() { close(release) }) }
			real := checkTools
			checkTools = func(context.Context) (directions.Tools, directions.Problem) {
				<-release
				return tools, tools.Problem(directions.Claude)
			}
			t.Cleanup(func() { let(); checkTools = real })
			a, _ := newTestApp(t)
			tt := ui.NewTester(a.View, 1280, 850)
			settle(tt)
			a.newDirection(ui.Rect{}, nil, nil)
			settle(tt)
			if name, ok := switchShown(a, tt, ""); ok {
				t.Fatalf("the switch (%s) shows before the tools were looked for", name)
			}
			let()
			whenDone(t, tt, func() bool { return a.dirs.known })
			settle(tt)
			want := locales.DirectionClaude()
			if !c.claude {
				want = locales.DirectionCodex()
			}
			if name, ok := switchShown(a, tt, ""); !ok || name != want {
				t.Errorf("the switch shows %v (%s)", ok, name)
			}
		})
	}
}

// heldLooks stands in for looking for the reader's tools, each look held until let go, and finding the tools given as
// it began.
type heldLooks struct {
	mu    sync.Mutex
	tools directions.Tools
	gate  chan struct{}
	gates []chan struct{}
	n     int
}

func holdLooks(t *testing.T) *heldLooks {
	t.Helper()
	l := &heldLooks{}
	real := checkTools
	checkTools = func(context.Context) (directions.Tools, directions.Problem) {
		l.mu.Lock()
		l.n++
		tools, gate := l.tools, l.gate
		l.mu.Unlock()
		<-gate
		return tools, tools.Problem(directions.Claude)
	}
	t.Cleanup(func() { l.let(); checkTools = real })
	return l
}

// finding has the looks from now on find tools, held until let go.
func (l *heldLooks) finding(tools directions.Tools) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.tools, l.gate = tools, make(chan struct{})
	l.gates = append(l.gates, l.gate)
}

// let lets every look held go.
func (l *heldLooks) let() {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, g := range l.gates {
		select {
		case <-g:
		default:
			close(g)
		}
	}
}

func (l *heldLooks) looks() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.n
}

// Found once, the reader's AIs are remembered with the library: as the next window opens, the AI switch shows on
// 新建方向 by them, Codex's models with it, while the tools are looked for again, and changes only once they did. Never
// found, the switch waits on the look. What is remembered draws the switch alone: sending looks for the tools anew.
func TestDirectionAgentSwitchRemembered(t *testing.T) {
	both, _ := agentTools(t, true, true)
	both.CodexModels = []directions.Model{{ID: "gpt-6.2-sol", Name: "GPT-6.2-Sol", Efforts: directions.Efforts}}
	l := holdLooks(t)
	l.finding(both)
	a, store := newTestApp(t)
	open := func(a *App) *ui.Tester {
		tt := ui.NewTester(a.View, 1280, 850)
		settle(tt)
		a.newDirection(ui.Rect{}, nil, nil)
		settle(tt)
		return tt
	}
	tt := open(a)
	if name, ok := switchShown(a, tt, ""); ok {
		t.Fatalf("never found, the switch (%s) shows before the tools were looked for", name)
	}
	l.let()
	whenDone(t, tt, func() bool { return a.dirs.looked })
	settle(tt)
	kept := readPrefs(a.opt.DataDir).Tools
	if _, ok := switchShown(a, tt, ""); !ok || kept == nil || kept.Claude != both.Claude || kept.Codex != both.Codex ||
		!kept.ClaudeReady || !kept.CodexReady || len(kept.CodexModels) != 1 {
		t.Fatalf("found, the switch shows %v; remembered %+v", ok, kept)
	}
	next := func() *App {
		b, err := New(Options{DataDir: a.opt.DataDir, Store: store, Reading: a.opt.Reading, Sync: true, Thumbs: a.opt.Thumbs})
		must(t, err)
		return b
	}

	// The next window: as they were found, while they are looked for again.
	l.finding(both)
	b := next()
	tb := open(b)
	if name, ok := switchShown(b, tb, ""); !ok || name != locales.DirectionClaude() || !b.bothAgents() ||
		b.modelName(directions.Codex, "gpt-6.2-sol") != "GPT-6.2 Sol" || b.dirs.looked {
		t.Fatalf("as the window opens, the switch shows %v (%s), both %v, looked %v", ok, name, b.bothAgents(), b.dirs.looked)
	}
	// Sent, the round looks for the tools itself.
	b.dirs.form.words = "做一个深色的设置页"
	tb.Frame()
	must(t, tb.Click(locales.DirectionSend()))
	settle(tb)
	whenDone(t, tb, func() bool { return l.looks() == 3 }) // the first window's, the next window's, and the round's
	if b.dirs.checked {
		t.Fatal("the round started on what was remembered")
	}
	l.let()
	id := b.page.id
	whenDone(t, tb, func() bool { d := b.direction(id); return d != nil && !b.running(id) && d.Rounds == 1 })

	// Codex gone since: the switch shows by what was remembered until the look finds it gone.
	claude := both
	claude.Codex, claude.CodexModels, claude.CodexLack = "", nil, directions.NoCodex
	l.finding(claude)
	c := next()
	tc := open(c)
	if !c.bothAgents() {
		t.Fatal("as the window opens, Codex is not on the switch")
	}
	l.let()
	whenDone(t, tc, func() bool { return c.dirs.looked })
	settle(tc)
	if name, ok := switchShown(c, tc, ""); !ok || name != locales.DirectionClaude() || c.bothAgents() {
		t.Errorf("Codex gone, the switch shows %v (%s), both %v", ok, name, c.bothAgents())
	}
	if kept := readPrefs(a.opt.DataDir).Tools; kept == nil || kept.Codex != "" || kept.CodexModels != nil {
		t.Errorf("Codex gone, remembered %+v", kept)
	}
}

// Chosen on a direction's switch, an AI draws the next round as it is sent, and the reader's next 新建方向 starts with
// it; until then the direction keeps its AI and its session. Sent, it takes the direction over in a new session of its
// own, which is told what the direction is so far, once.
func TestDirectionAgentPick(t *testing.T) {
	tools, dir := agentTools(t, true, true)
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
	if name, ok := switchShown(a, tt, d.ID); !ok || name != locales.DirectionClaude() {
		t.Fatalf("the switch shows %v (%s), not Claude Code's: %q", ok, name, tt.Texts())
	}
	must(t, tt.Click(a.switchLabel(a.pickFor(d.ID))))
	settle(tt)
	must(t, tt.Click(locales.DirectionCodex()))
	settle(tt)
	if p := a.dirPage(d.ID); p.agent != directions.Codex || a.prefs.Agent != directions.Codex {
		t.Fatalf("chose %q, kept %q", p.agent, a.prefs.Agent)
	}
	if name, _ := switchShown(a, tt, d.ID); name != locales.DirectionCodex() {
		t.Errorf("the switch shows %q", name)
	}
	if got := a.direction(d.ID); got.DrawnBy() != directions.Claude || got.Session != "s-old" {
		t.Errorf("chosen, not sent, the direction changed: %+v", got)
	}
	if data, _ := os.ReadFile(filepath.Join(a.opt.DataDir, prefsFile)); !strings.Contains(string(data), `"agent": "codex"`) {
		t.Errorf("prefs.json %s", data)
	}
	a.dirPage(d.ID).draft = "导航再紧凑一点"
	a.sendDirection(d.ID)
	whenDone(t, tt, func() bool { return !a.running(d.ID) && a.direction(d.ID).Rounds == 3 })
	got := a.direction(d.ID)
	if got.Agent != directions.Codex || got.Session != "t-new" || a.dirPage(d.ID).fail.title != "" {
		t.Fatalf("direction %+v, page %+v", got, a.dirPage(d.ID))
	}
	args, _ := os.ReadFile(filepath.Join(dir, "codex-args"))
	sent, _ := os.ReadFile(filepath.Join(dir, "codex-in"))
	if strings.Contains(string(args), "resume") || strings.Count(string(sent), "earlier session") != 1 ||
		!strings.Contains(string(sent), "设置页") || !strings.Contains(string(sent), "导航再紧凑一点") {
		t.Errorf("Codex was run with\n%s\nand sent\n%s", args, sent)
	}
	if _, err := os.Stat(filepath.Join(dir, "claude-in")); err == nil {
		t.Error("Claude Code was sent the round too")
	}
	// 新建方向 starts with the AI last chosen.
	a.newDirection(ui.Rect{}, nil, nil)
	settle(tt)
	if name, _ := switchShown(a, tt, ""); name != locales.DirectionCodex() || a.formAgent(a.dirs.form) != directions.Codex {
		t.Errorf("新建方向 starts with %q", name)
	}
}

// The switch is reached with Tab; ↓, Enter and Space open its menu, and Esc closes it alone, the focus back on the
// switch: 新建方向 stays open, the direction's page stays.
func TestDirectionAgentSwitchKeys(t *testing.T) {
	tools, _ := agentTools(t, true, true)
	standIn(t, tools)
	a, _ := newTestApp(t)
	d, err := a.dirStore().New("设置页", nil, time.Now())
	must(t, err)
	d.Asked = "做一个设置页"
	must(t, a.dirStore().Save(d))
	a.reloadDirs()
	tt := ui.NewTester(a.View, 1280, 850)
	settle(tt)
	name := a.switchLabel(a.lastPick(directions.Claude))
	reach := func() {
		t.Helper()
		for range 80 {
			if tt.Focused(name) {
				return
			}
			tt.Key(0, ui.KeyTab)
			tt.Frame()
		}
		t.Fatalf("Tab never reached the switch: %q", tt.Texts())
	}
	for _, c := range []struct {
		where string
		open  func()
		key   ui.Key
		still func() bool
	}{
		{"新建方向", func() { a.newDirection(ui.Rect{}, nil, nil) }, ui.KeySpace, func() bool { return a.dirs.form != nil }},
		{"the direction", func() { a.Press("dir:" + d.ID) }, ui.KeyEnter, func() bool { return a.page.id == d.ID }},
		{"the direction, ↓", func() {}, ui.KeyDown, func() bool { return a.page.id == d.ID }},
	} {
		c.open()
		settle(tt)
		whenDone(t, tt, func() bool { return a.dirs.known })
		settle(tt)
		reach()
		tt.Key(0, c.key)
		settle(tt)
		if _, ok := tt.Access(locales.DirectionCodex()); !ok {
			t.Fatalf("%s: %v did not open the menu: %q", c.where, c.key, tt.Texts())
		}
		tt.Key(0, ui.KeyEscape)
		settle(tt)
		if _, ok := tt.Access(locales.DirectionCodex()); ok || !c.still() || !tt.Focused(name) {
			t.Errorf("%s: Esc left the menu %v, the page %v, the focus on the switch %v", c.where, ok, c.still(), tt.Focused(name))
		}
		if c.where == "新建方向" {
			tt.Key(0, ui.KeyEscape) // the card itself, now
			settle(tt)
		}
	}
}

// A round going on with a round Trie quit in the middle of, in a new session, is told what the direction is so far
// once, whether the AI never had it (its message kept) or did.
func TestDirectionCarryToldOnce(t *testing.T) {
	tools, dir := agentTools(t, true, false)
	standIn(t, tools)
	a, _ := newTestApp(t)
	tt := ui.NewTester(a.View, 1280, 850)
	settle(tt)
	for i, pending := range []*directions.Pending{{Message: "导航再紧凑一点", Words: "导航再紧凑一点"}, nil} {
		d, err := a.dirStore().New("设置页", nil, time.Now())
		must(t, err)
		d.Asked, d.Rounds, d.Shown, d.Cut, d.Pending = "做一个设置页", 2, 2, time.Now().Add(-time.Hour), pending
		must(t, a.dirStore().Save(d))
		a.reloadDirs()
		a.continueCut(d.ID)
		whenDone(t, tt, func() bool { return !a.running(d.ID) && a.direction(d.ID).Rounds == 3 })
		sent, _ := os.ReadFile(filepath.Join(dir, "claude-in"))
		if n := strings.Count(string(sent), "earlier session"); n != i+1 {
			t.Errorf("round %d: told what the direction is %d times in all:\n%s", i, n, sent)
		}
	}
}

// What is said of a round names the AI that drew it: signed out, how to sign it in; at its limit; offline, its maker;
// its own words.
func TestDirectionAgentWords(t *testing.T) {
	a := &App{}
	codex, claude := locales.DirectionCodex(), locales.DirectionClaude()
	for _, c := range []struct {
		ag          directions.Agent
		err         error
		title, body string
	}{
		{directions.Codex, directions.ErrSignedOut, locales.DirectionSignedOut(codex), locales.DirectionCodexSignedOutBody()},
		{directions.Claude, directions.ErrSignedOut, locales.DirectionSignedOut(claude), locales.DirectionSignedOutBody()},
		{directions.Codex, &directions.LimitError{}, locales.DirectionLimited(codex), locales.DirectionLimitedSoon()},
		{directions.Codex, directions.ErrOffline, locales.DirectionOfflineCodex(), locales.DirectionOfflineBody()},
		{directions.Claude, directions.ErrOffline, locales.DirectionOffline(), locales.DirectionOfflineBody()},
		{directions.Codex, errors.New("context too long"), locales.DirectionFailed(), locales.DirectionFailedBody(codex, "context too long")},
	} {
		if f := a.roundFail(c.ag, c.err, nil); f.title != c.title || f.body != c.body {
			t.Errorf("%s, %v: %q / %q", c.ag, c.err, f.title, f.body)
		}
	}
	zh, en := locales.In("zh-Hans"), locales.In("en")
	for got, want := range map[string]string{
		zh.DirectionSignedOut("Codex"):                                "Codex 没登录",
		zh.DirectionQuiet("Codex"):                                    "Codex 一直没回应",
		zh.DirectionLimited("Codex"):                                  "Codex 这会儿用不了",
		zh.DirectionOfflineCodex():                                    "连不上 OpenAI",
		zh.DirectionFailedBody("Codex", "原话"):                         "Codex 说：原话",
		zh.DirectionBoardTaken("Codex"):                               "Codex 接着画下一轮",
		zh.DirectionCodexSignedOutBody():                              "在终端运行 codex login，登录后重试。",
		zh.DirectionOldCodexBody():                                    "在终端运行 codex update 后重试。",
		en.DirectionSignedOut("Codex"):                                "Codex Isn't Signed In",
		en.DirectionBoardTaken("Claude Code"):                         "Claude Code draws the next round",
		en.DirectionAgentSwitch("Codex", "GPT-6.2-Sol", "Extra High"): "AI for this round: Codex, GPT-6.2-Sol, Extra High effort",
		zh.DirectionAgentSwitch("Claude Code", "Opus 5.5", "高"):       "画这一轮：Claude Code，Opus 5.5，思考强度高",
		zh.DirectionQuiet("Claude Code"):                              "Claude Code 一直没回应",
		en.DirectionFailedBody("Claude Code", "x"):                    "Claude Code said: x",
	} {
		if got != want {
			t.Errorf("%q, not %q", got, want)
		}
	}
	// A round under way names its own AI; the board's 提交 bar can name either.
	a.dirs.run = &dirRun{job: dirJob{id: "a0000001", agent: directions.Codex}}
	if ag := a.runAgent("a0000001"); ag != directions.Codex {
		t.Errorf("the round under way is %q's", ag)
	}
	if js := boardWords(); !strings.Contains(js, boardTaken(directions.Codex)) || !strings.Contains(js, boardTaken(directions.Claude)) {
		t.Errorf("the 提交 bar's words: %s", js)
	}
}

// On a Mac with Codex alone, 新建方向's switch names Codex, without a choice of AI in its menu, and Codex draws; what it
// lacks is Codex's, never Claude Code.
func TestDirectionCodexAlone(t *testing.T) {
	tools, dir := agentTools(t, false, true)
	standIn(t, tools)
	a, _ := newTestApp(t)
	tt := ui.NewTester(a.View, 1280, 850)
	settle(tt)
	a.newDirection(ui.Rect{}, nil, nil)
	settle(tt)
	whenDone(t, tt, func() bool { return a.dirs.known })
	settle(tt)
	if name, ok := switchShown(a, tt, ""); !ok || name != locales.DirectionCodex() {
		t.Errorf("the switch shows %v (%s) with Codex alone", ok, name)
	}
	must(t, tt.Click(a.switchLabel(a.formPick(a.dirs.form))))
	settle(tt)
	if _, ok := tt.Access(locales.DirectionAgentGroup()); ok || !tt.HasText(locales.DirectionDefaultModel()) {
		t.Errorf("Codex alone, its menu: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	settle(tt)
	a.dirs.form.words = "做一个深色的设置页"
	tt.Frame()
	must(t, tt.Click(locales.DirectionSend()))
	settle(tt)
	id := a.page.id
	whenDone(t, tt, func() bool { d := a.direction(id); return d != nil && !a.running(id) && d.Rounds == 1 })
	if d := a.direction(id); d.Agent != directions.Codex || d.Session != "t-new" || a.lacking(id) {
		t.Fatalf("direction %+v", d)
	}
	if sent, _ := os.ReadFile(filepath.Join(dir, "codex-in")); !strings.Contains(string(sent), "做一个深色的设置页") {
		t.Errorf("Codex was sent %q", sent)
	}
	// Codex signed out: its sign-in is what the note asks for.
	tools.CodexLack = directions.CodexSignedOut
	standIn(t, tools)
	a.dirs.checked = false
	a.dirPage(id).draft = "再紧凑一点"
	a.sendDirection(id)
	whenDone(t, tt, func() bool { return a.waitingFor(id) })
	settle(tt)
	for _, want := range []string{locales.DirectionSetup(1), locales.DirectionCodex(), locales.DirectionCodexSignedOutBody()} {
		if !tt.HasText(want) {
			t.Errorf("the setup note lacks %q: %q", want, tt.Texts())
		}
	}
	for _, not := range []string{locales.DirectionClaude(), locales.DirectionAgents(), locales.DirectionSignedOutBody()} {
		if tt.HasText(not) {
			t.Errorf("the setup note says %q", not)
		}
	}
}

// TestDirectionAgentLook writes the AI switch as it shows: a direction's composer with it, its menu open, 新建方向 with
// it, in Chinese and English, at 2× and 1×; and the setup note with neither AI on this Mac:
// DIRAGENT=dir DIRAGENT_DIRS=folder go test -run DirectionAgentLook, the direction made from the one drawn round in
// folder/69a8e7ad.
func TestDirectionAgentLook(t *testing.T) {
	out, from := os.Getenv("DIRAGENT"), os.Getenv("DIRAGENT_DIRS")
	if out == "" || from == "" {
		t.Skip("DIRAGENT or DIRAGENT_DIRS not set")
	}
	both, _ := agentTools(t, true, true)
	standIn(t, both)
	reader.RegisterSerif() // English words in New York, as the app sets them
	must(t, os.MkdirAll(out, 0o755))
	lang := func(en bool) {
		loc := "zh-Hans"
		if en {
			loc = "en"
		}
		i18n.SetLocaleFunc(func() string { return loc })
	}
	t.Cleanup(func() { lang(false) })
	shot := func(tt *ui.Tester, name string) {
		tt.Advance(2 * time.Second)
		tt.Frame()
		savePNG(t, filepath.Join(out, name+".png"), tt.Image())
	}
	const id = "a0000001"
	for _, en := range []bool{false, true} {
		for _, scale := range []float32{2, 1} {
			lang(en)
			pre := map[bool]string{false: "zh", true: "en"}[en] + map[float32]string{2: "-2x", 1: "-1x"}[scale]
			a, _ := newTestApp(t)
			t.Cleanup(a.dirs.kept.Wait)
			must(t, os.CopyFS(a.dirStore().Folder(id), os.DirFS(filepath.Join(from, "69a8e7ad"))))
			d, err := a.dirStore().Get(id)
			must(t, err)
			if en {
				d.Name, d.Asked = "Make a landing page", "Make a landing page"
				d.Notes[0].Words = d.Asked
				d.Notes[0].Said = "I drew three landing page directions side by side: a paper magazine, a crisp product page and dark big type."
			}
			must(t, a.dirStore().Save(d))
			a.reloadDirs()
			tt := ui.NewTester(a.View, 1280, 850)
			tt.SetScale(scale)
			if en {
				tt.SetLocale("en")
			}
			settle(tt)
			a.Press("dir:" + id)
			settle(tt)
			whenDone(t, tt, func() bool { return a.dirs.known })
			tt.Move(900, 400)
			shot(tt, pre+"-1-direction")
			if n, ok := tt.Access(a.switchLabel(a.pickFor(id))); ok { // pointed at
				tt.Move(n.Bounds.X+n.Bounds.W/2, n.Bounds.Y+n.Bounds.H/2)
				shot(tt, pre+"-1-switch-hover")
			}
			must(t, tt.Click(a.switchLabel(a.pickFor(id))))
			shot(tt, pre+"-2-menu")
			if r, ok := tt.Find(locales.DirectionCodex()); ok { // Codex pointed at: its mark in its maker's colour
				tt.Move(r.X+r.W/2, r.Y+r.H/2)
				shot(tt, pre+"-2-menu-pointed")
			}
			tt.Move(1270, 840) // the keys, the pointer away: down to Codex
			tt.Key(0, ui.KeyDown)
			tt.Key(0, ui.KeyDown)
			shot(tt, pre+"-2-menu-keys")
			tt.Key(0, ui.KeyEscape)
			settle(tt)
			refs := []directions.Ref{}
			for i := range a.lib.Articles {
				if art := &a.lib.Articles[i]; art.Favorite && len(refs) < 2 {
					refs = append(refs, refOf(art.ID))
				}
			}
			a.newDirection(ui.Rect{}, refs, nil)
			settle(tt)
			a.dirs.form.words = map[bool]string{false: "照这几件的风格做一个深色、安静的设置页",
				true: "A quiet, dark settings page in the style of these"}[en]
			tt.Move(1270, 840)
			shot(tt, pre+"-3-new")
		}
	}
	// Neither AI on this Mac: one row, the way to each, 重试, within the sheet.
	none, _ := agentTools(t, false, false)
	standIn(t, none)
	for _, en := range []bool{false, true} {
		lang(en)
		a, _ := newTestApp(t)
		tt := ui.NewTester(a.View, 1280, 850)
		tt.SetScale(2)
		if en {
			tt.SetLocale("en")
		}
		settle(tt)
		a.newDirection(ui.Rect{}, nil, nil)
		settle(tt)
		a.dirs.form.words = map[bool]string{false: "做一个深色的设置页", true: "A dark settings page"}[en]
		tt.Frame()
		must(t, tt.Click(locales.DirectionSend()))
		settle(tt)
		whenDone(t, tt, func() bool { return a.waitingFor(a.page.id) })
		tt.Move(1270, 840)
		shot(tt, map[bool]string{false: "zh", true: "en"}[en]+"-2x-4-none")
	}
}
