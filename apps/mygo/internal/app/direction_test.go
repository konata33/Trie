package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"trie/internal/directions"
	"trie/internal/locales"
	"trie/internal/motion"
)

// The tests stand in for the reader's tools, as noClaude does, unless a test says otherwise: one that opens a
// direction's page or 新建方向, which look for them in the background (lookForTools), finds no AI rather than whatever
// this Mac has.
func init() {
	checkTools = func(context.Context) (directions.Tools, directions.Problem) {
		return directions.Tools{Lacks: []directions.Problem{directions.NoClaude}}, directions.NoClaude
	}
}

// noClaude stands in for the reader's tools: no Claude Code on this Mac, nor Codex.
func noClaude(t *testing.T) {
	t.Helper()
	real := checkTools
	checkTools = func(context.Context) (directions.Tools, directions.Problem) {
		return directions.Tools{Lacks: []directions.Problem{directions.NoClaude}}, directions.NoClaude
	}
	t.Cleanup(func() { checkTools = real })
}

// whenDone runs frames until ok, for what the window's goroutines post back.
func whenDone(t *testing.T, tt *ui.Tester, ok func() bool) {
	t.Helper()
	for range 100 {
		if ok() {
			return
		}
		time.Sleep(20 * time.Millisecond)
		tt.Frame()
	}
	t.Fatal("it never came")
}

// 方向 is the fifth tab: 新建 opens a dialog, and what is written in it makes a direction, named by its words, whose
// page opens; its round is held, neither AI on this Mac said as one row with the way to each, while the reader's tools
// are not ready. Esc leaves for the list, which has it.
func TestDirectionsTab(t *testing.T) {
	noClaude(t)
	a, _ := newTestApp(t)
	tt := ui.NewTester(a.View, 1280, 850)
	settle(tt)
	tt.Key(ui.Cmd, ui.Key4)
	settle(tt)
	if a.page.kind != "directions" {
		t.Fatalf("⌘5 went to %+v", a.page)
	}
	if _, ok := tt.Find(locales.DirectionsEmpty()); !ok {
		t.Error("no line for no directions")
	}
	if err := tt.Click(locales.DirectionsCreate()); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if a.dirs.form == nil || a.page.kind != "directions" {
		t.Fatalf("新建方向 went to %+v, no dialog", a.page)
	}
	if _, ok := tt.Find(locales.DirectionNewTitle()); !ok {
		t.Error("the dialog has no title")
	}
	a.dirs.form.words = "  做一个深色的设置页，三个开关  "
	tt.Frame()
	if err := tt.Click(locales.DirectionSend()); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if a.dirs.form != nil || a.page.kind != "direction" {
		t.Fatalf("sent, on %+v; the dialog %v", a.page, a.dirs.form)
	}
	whenDone(t, tt, func() bool { return a.waitingFor(a.page.id) })
	tt.Frame()
	if _, ok := tt.Find(locales.DirectionBoardEmpty()); !ok {
		t.Error("no line where the board will be")
	}
	d := a.direction(a.page.id)
	if d == nil || d.Name != "做一个深色的设置页，三个开关" || d.Rounds != 0 {
		t.Fatalf("direction %+v", d)
	}
	if _, ok := tt.Find(locales.DirectionSetup(1)); !ok || !tt.HasText(locales.DirectionAgents()) ||
		!tt.HasText(locales.DirectionNoAgentBody()) {
		t.Errorf("neither AI's absence said: %q", tt.Texts())
	}
	for _, get := range []string{locales.DirectionGetClaude(), locales.DirectionGetCodex(), locales.CommonTryAgain()} {
		if _, ok := tt.Find(get); !ok {
			t.Errorf("no %q", get)
		}
	}
	if a.running(d.ID) || a.dirs.run != nil {
		t.Error("a held round still counts as running")
	}
	// Enter in the field under the board sends too; ⇧Enter starts a line.
	if err := tt.Click(locales.DirectionComposer()); err != nil {
		t.Fatal(err)
	}
	tt.Type("再紧凑一点")
	tt.Key(ui.Shift, ui.KeyEnter)
	tt.Type("字小一号")
	tt.Frame()
	if got := a.dirPage(d.ID).draft; got != "再紧凑一点\n字小一号" {
		t.Fatalf("draft %q", got)
	}
	tt.Key(0, ui.KeyEnter)
	settle(tt)
	if got := a.dirPage(d.ID).draft; got != "" {
		t.Errorf("Enter did not send %q", got)
	}
	tt.Key(0, ui.KeyEscape)
	settle(tt)
	if a.page.kind != "directions" {
		t.Fatalf("Esc went to %+v", a.page)
	}
	if _, ok := tt.Find(d.Name); !ok {
		t.Error("the list lacks the direction")
	}
}

// openInReader opens the article of title, from Innei's page, and gives its id.
func openInReader(t *testing.T, tt *ui.Tester, a *App, title string) string {
	t.Helper()
	if err := tt.Click("Innei"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if err := tt.Click(title); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	return a.page.id
}

// The reader's 方向 button opens 新建方向 with the article open in its field; sent, the direction has it on its sheet.
func TestDirectionFromReader(t *testing.T) {
	noClaude(t)
	a, _ := newTestApp(t)
	tt := ui.NewTester(a.View, 1280, 850)
	settle(tt)
	art := openInReader(t, tt, a, lobeTitle)
	if err := tt.Click(locales.DirectionsButton()); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	f := a.dirs.form
	if f == nil || len(f.refs) != 1 || f.refs[0].ID != art {
		t.Fatalf("on %+v, dialog %+v", a.page, f)
	}
	if _, ok := tt.Find(lobeTitle); !ok {
		t.Error("the reference is not in the field")
	}
	if !tt.Focused(locales.DirectionComposer()) {
		t.Error("the field has not the focus")
	}
	f.words = "照这个风格做一个设置页"
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	settle(tt)
	d := a.direction(a.page.id)
	if a.page.kind != "direction" || d == nil || len(d.Refs) != 1 || d.Refs[0].ID != art {
		t.Fatalf("on %+v, direction %+v", a.page, d)
	}
	if _, ok := tt.Find(lobeTitle); !ok {
		t.Error("the reference is not on the sheet")
	}
}

// While a direction is in progress, the 方向 button is a menu: 加到「名字」 adds the article open to that direction at
// once, told with the next words, and says so; the reader stays on the article.
func TestAddToDirection(t *testing.T) {
	noClaude(t)
	a, _ := newTestApp(t)
	d, err := a.dirStore().New("设置页", nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	a.reloadDirs()
	tt := ui.NewTester(a.View, 1280, 850)
	settle(tt)
	art := openInReader(t, tt, a, lobeTitle)
	must(t, tt.Click(locales.DirectionsButton()))
	settle(tt)
	must(t, tt.Click(locales.DirectionsAddTo("设置页")))
	settle(tt)
	got, _ := a.dirStore().Get(d.ID)
	if len(got.Refs) != 1 || got.Refs[0].ID != art || !slices.Contains(a.dirPage(d.ID).unsent, art) {
		t.Fatalf("references %+v, to tell %v", got.Refs, a.dirPage(d.ID).unsent)
	}
	if _, ok := tt.Find(locales.DirectionAddedTo("设置页")); !ok {
		t.Error("no notice")
	}
	if a.page.kind != "reader" || a.dirs.form != nil {
		t.Errorf("left the article for %+v, a dialog %v", a.page, a.dirs.form)
	}
}

// A direction's name in its top band changes in place: Enter keeps the new name, Esc the old one.
func TestRenameDirection(t *testing.T) {
	noClaude(t)
	a, _ := newTestApp(t)
	d, err := a.dirStore().New("设置页", nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	a.reloadDirs()
	tt := ui.NewTester(a.View, 1280, 850)
	settle(tt)
	tt.Key(ui.Cmd, ui.Key4)
	settle(tt)
	if err := tt.Click("设置页"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	for _, try := range []struct {
		key  ui.Key
		want string
	}{{ui.KeyEscape, "设置页"}, {ui.KeyEnter, "深夜仪器"}} {
		if err := tt.Click(locales.DirectionRename(a.direction(d.ID).Name)); err != nil {
			t.Fatal(err)
		}
		settle(tt)
		if !a.dirPage(d.ID).renaming {
			t.Fatal("the name is not being changed")
		}
		a.dirPage(d.ID).name = "深夜仪器"
		tt.Frame()
		tt.Key(0, try.key)
		settle(tt)
		if got, _ := a.dirStore().Get(d.ID); got.Name != try.want || a.dirPage(d.ID).renaming || a.page.kind != "direction" {
			t.Fatalf("after %v: %q, renaming %v, on %+v", try.key, got.Name, a.dirPage(d.ID).renaming, a.page)
		}
	}
}

// A new direction is named by the reader's first sentence, at most 20 characters of it.
func TestDirectionName(t *testing.T) {
	for in, want := range map[string]string{
		"做一个深色的设置页，三个开关。这次只画两个方向。":                 "做一个深色的设置页，三个开关",
		"  A settings page in this style. Dark.  ": "A settings page in t",
		"照这个风格做一个设置页":                              "照这个风格做一个设置页",
		"一二三四五六七八九十一二三四五六七八九十一二三":                  "一二三四五六七八九十一二三四五六七八九十",
	} {
		if got := directionName(in); got != want {
			t.Errorf("%q named %q, want %q", in, got, want)
		}
	}
}

// In 收藏's block zoomed into, ⌘ and a click choose keeps for a new direction, across writers, and choose them no
// more; Esc or a click on no keep lets go of them. The band’s 新建方向 takes the ones chosen, as they were chosen.
func TestDirectionFromFavorites(t *testing.T) {
	noClaude(t)
	a, _ := newSeededApp(t)
	tt := ui.NewTester(a.View, 1280, 850)
	settle(tt)
	must(t, tt.Click("收藏"))
	settle(tt)
	toArticles(t, a, tt)
	fs := a.favs()
	lobe := "https://innei.in/posts/tech/lobehub-antd-to-base-ui-stylex-migration"
	choose := func(title string) {
		t.Helper()
		must(t, tt.ClickWith(ui.Cmd, title))
		settle(tt)
	}
	choose(lobeTitle)
	choose(ecoTitle)
	if a.page.kind != "favorites" || !slices.Equal(fs.picked, []string{lobe, ecoID}) {
		t.Fatalf("on %+v, chosen %v", a.page, fs.picked)
	}
	if _, ok := tt.Find(locales.DirectionsNew()); !ok {
		t.Error("the band has no 新建方向")
	}
	choose(lobeTitle)
	if !slices.Equal(fs.picked, []string{ecoID}) {
		t.Fatalf("chosen again, still %v", fs.picked)
	}
	tt.Key(0, ui.KeyEscape)
	settle(tt)
	if len(fs.picked) != 0 || fs.kind != articles {
		t.Fatalf("Esc: chosen %v, zoomed into %q", fs.picked, fs.kind)
	}
	if _, ok := tt.Find(locales.DirectionsNew()); ok {
		t.Error("新建方向 stays with nothing chosen")
	}
	choose(ecoTitle)
	head, _ := tt.Find(inneiShelf)
	tt.ClickAt(head.X-8, head.Y+head.H/2) // the sheet's margin
	settle(tt)
	if len(fs.picked) != 0 || a.page.kind != "favorites" {
		t.Fatalf("a click on no keep: chosen %v, on %+v", fs.picked, a.page)
	}
	choose(ecoTitle)
	choose(lobeTitle)
	must(t, tt.Click(locales.DirectionsNew()))
	settle(tt)
	f := a.dirs.form
	if f == nil || len(f.refs) != 2 || f.refs[0].ID != ecoID || f.refs[1].ID != lobe {
		t.Fatalf("dialog %+v", f)
	}
	f.words = "照这几件的风格做一个设置页"
	tt.Frame()
	must(t, tt.Click(locales.DirectionSend()))
	settle(tt)
	if d := a.direction(a.page.id); d == nil || len(d.Refs) != 2 || len(fs.picked) != 0 {
		t.Fatalf("direction %+v, still chosen %v", d, fs.picked)
	}
}

// fakeTools stands in for the reader's tools, ready: an Artideck whose board is at a link no page loads, and a Claude
// Code that keeps each message it is sent, has none of the sessions it is asked to go on with, and draws a round in a
// new one, s-new.
func fakeTools(t *testing.T) (messages string) {
	t.Helper()
	dir := t.TempDir()
	write := func(name, s string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(s), 0o755); err != nil {
			t.Fatal(err)
		}
		return p
	}
	messages = filepath.Join(dir, "messages")
	adeck := write("adeck", "#!/bin/sh\necho '{\"data\":{\"localUrl\":\"http://127.0.0.1:9/board\"}}'\n")
	claude := write("claude", `#!/bin/sh
cat >> '`+messages+`'
for a in "$@"; do
  if [ "$a" = --resume ]; then
    echo '{"type":"result","subtype":"error_during_execution","is_error":true,"num_turns":0}'
    echo 'No conversation found with session ID: s-old' >&2
    exit 1
  fi
done
echo '{"type":"system","subtype":"init","session_id":"s-new"}'
echo '{"type":"assistant","message":{"content":[{"type":"text","text":"改好了。"}]}}'
echo '{"type":"result","subtype":"success","is_error":false,"result":"改好了。","session_id":"s-new"}'
`)
	real := checkTools
	checkTools = func(context.Context) (directions.Tools, directions.Problem) {
		return directions.Tools{Claude: claude, Artideck: adeck, Path: "/usr/bin:/bin"}, directions.Ready
	}
	t.Cleanup(func() { checkTools = real })
	return messages
}

// A direction whose Claude Code session is gone, as Claude Code clears old ones, goes on in a new session, told what
// the direction is so far before the reader's words; the reader sees the round done, not a failure.
func TestDirectionSessionGone(t *testing.T) {
	messages := fakeTools(t)
	a, _ := newTestApp(t)
	d, err := a.dirStore().New("设置页", []directions.Ref{refOf("https://innei.in/posts/tech/lobehub-antd-to-base-ui-stylex-migration")}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	d.Session, d.Rounds, d.Shown = "s-old", 2, 2
	if err := a.dirStore().Save(d); err != nil {
		t.Fatal(err)
	}
	a.reloadDirs()
	tt := ui.NewTester(a.View, 1280, 850)
	settle(tt)
	a.dirPage(d.ID).draft = "导航再紧凑一点"
	a.sendDirection(d.ID)
	whenDone(t, tt, func() bool { return !a.running(d.ID) && a.direction(d.ID).Rounds == 3 })
	got := a.direction(d.ID)
	if got.Session != "s-new" || a.dirPage(d.ID).fail.title != "" || a.dirPage(d.ID).status != "改好了。" {
		t.Fatalf("direction %+v, page %+v", got, a.dirPage(d.ID))
	}
	sent, _ := os.ReadFile(messages)
	if n := strings.Count(string(sent), `"type":"user"`); n != 2 {
		t.Fatalf("%d messages:\n%s", n, sent)
	}
	lines := strings.Split(strings.TrimSpace(string(sent)), "\n")
	again := lines[len(lines)-1]
	for _, want := range []string{"earlier session", "设置页", "2 rounds", "references in Trie", "导航再紧凑一点"} {
		if !strings.Contains(again, want) {
			t.Errorf("the new session is not told %q:\n%s", want, again)
		}
	}
}

// noteAt is the note on the sheet (dirNote) and the composer's field under it, as the last frame laid them out.
func noteAt(t *testing.T, tt *ui.Tester, role ui.Role) (note, field ui.Rect) {
	t.Helper()
	for _, n := range tt.AccessAll() {
		if n.Role == role && (role != ui.RoleGroup || strings.HasPrefix(n.Name, "还差")) {
			note = n.Bounds
			break
		}
	}
	f, ok := tt.Access(locales.DirectionComposer())
	if note.W == 0 || !ok {
		t.Fatalf("no note (%v) or no composer (%v): %q", note, ok, tt.Texts())
	}
	return note, f.Bounds
}

// onSheet checks that the note is on the sheet just above the composer, as wide as its box (from the field, which starts
// it at its top, to 10 past its round button) and 8 above it, and so not over the board.
func onSheet(t *testing.T, tt *ui.Tester, note, field ui.Rect) {
	t.Helper()
	round, ok := tt.AccessByRole(ui.RoleButton, locales.DirectionSend())
	if !ok {
		round, ok = tt.AccessByRole(ui.RoleButton, locales.DirectionStop())
	}
	if !ok {
		t.Fatal("the composer has no round button")
	}
	near := func(a, b float32) bool { return a-b < 1 && b-a < 1 }
	right := round.Bounds.X + round.Bounds.W + 10
	if !near(note.X, field.X) || !near(note.X+note.W, right) || !near(note.Y+note.H, field.Y-8) {
		t.Errorf("the note %+v is not just above the composer's box, from %+v to %v", note, field, right)
	}
}

// What the reader's tools lack is said on one note on the sheet, above the composer, a row each, Claude Code's first:
// what to do about Claude Code and 重试, Artideck's 安装. The round it holds keeps the sheet open.
func TestDirectionSetupNote(t *testing.T) {
	real := checkTools
	checkTools = func(context.Context) (directions.Tools, directions.Problem) {
		return directions.Tools{Lacks: []directions.Problem{directions.SignedOut, directions.NoArtideck}}, directions.SignedOut
	}
	t.Cleanup(func() { checkTools = real })
	a, _ := newTestApp(t)
	tt := ui.NewTester(a.View, 1280, 850)
	settle(tt)
	a.newDirection(ui.Rect{}, nil, nil)
	settle(tt)
	a.dirs.form.words = "做一个深色的设置页"
	tt.Frame()
	must(t, tt.Click(locales.DirectionSend()))
	settle(tt)
	whenDone(t, tt, func() bool { return a.waitingFor(a.page.id) })
	tt.Frame()
	for _, want := range []string{locales.DirectionSetup(2), locales.DirectionClaude(), locales.DirectionSignedOutBody(),
		locales.DirectionArtideck(), locales.DirectionNotInstalled(), locales.CommonTryAgain(), locales.DirectionInstall()} {
		if !tt.HasText(want) {
			t.Errorf("the setup card lacks %q", want)
		}
	}
	if a.dirPage(a.page.id).fail.title != "" {
		t.Errorf("a failure said besides: %+v", a.dirPage(a.page.id).fail)
	}
	note, field := noteAt(t, tt, ui.RoleGroup)
	onSheet(t, tt, note, field)
	if a.dirs.fold = (dirFold{set: true, on: true}); a.sheetFolded(a.page.id) {
		t.Error("folded with a round waiting for the tools")
	}
}

// What needs the reader is a note on the sheet, just above the composer: a round Trie quit in the middle of says when it
// stopped, not what the top band says, and keeps the sheet open, folded as the reader left it; the keys reach its pills
// before the composer, and 退回一轮 there puts it away. A round quiet for long offers 再等等 alone, the composer's
// button stopping it.
func TestDirectionNote(t *testing.T) {
	noClaude(t)
	a, _ := newTestApp(t)
	d, err := a.dirStore().New("墨色设置页", nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	d.Asked, d.Cut = "照这个风格做一个深色的设置页", time.Now().Add(-8*time.Minute)
	if err := a.dirStore().Save(d); err != nil {
		t.Fatal(err)
	}
	a.reloadDirs()
	a.dirs.fold = dirFold{set: true, on: true}
	tt := ui.NewTester(a.View, 1280, 850)
	settle(tt)
	a.Press("dir:" + d.ID)
	settle(tt)
	if a.sheetFolded(d.ID) {
		t.Fatal("the sheet stays folded with a note on it")
	}
	if !tt.HasText(locales.DirectionCut(cutAt(d.Cut))) || !tt.HasText(locales.DirectionCutBody()) {
		t.Fatalf("the note does not say when it stopped: %q", tt.Texts())
	}
	said := 0
	for _, s := range tt.Texts() {
		if s == locales.DirectionsUnfinished() {
			said++
		}
	}
	if said != 1 {
		t.Errorf("that the round did not finish is said %d times, not once by the top band", said)
	}
	note, field := noteAt(t, tt, ui.RoleAlert)
	onSheet(t, tt, note, field)
	first := ""
	for range 120 {
		tt.Key(0, ui.KeyTab)
		tt.Frame()
		if tt.Focused(locales.DirectionContinue()) || tt.Focused(locales.DirectionComposer()) {
			first = map[bool]string{true: "pill", false: "composer"}[tt.Focused(locales.DirectionContinue())]
			break
		}
	}
	if first != "pill" {
		t.Errorf("Tab reached the %s first", first)
	}
	must(t, tt.Click(locales.DirectionGoBack()))
	settle(tt)
	if got := a.direction(d.ID); !got.Cut.IsZero() || a.noting(d.ID) != "" || tt.HasText(locales.DirectionCutBody()) {
		t.Fatalf("退回一轮 left the note: cut %v, %q", got.Cut, tt.Texts())
	}
	if !a.sheetFolded(d.ID) {
		t.Error("the sheet did not fold back as the reader left it")
	}
	a.dirs.fold = dirFold{set: true}
	a.dirs.run = &dirRun{job: dirJob{id: d.ID}, began: time.Now()}
	t.Cleanup(func() { a.dirs.run = nil })
	a.dirPage(d.ID).quiet = true
	settle(tt)
	if !tt.HasText(locales.DirectionQuiet(locales.DirectionClaude())) {
		t.Fatalf("no note of the quiet round: %q", tt.Texts())
	}
	stops := 0
	for _, n := range tt.AccessAll() {
		if n.Role == ui.RoleButton && n.Name == locales.DirectionStop() {
			stops++
		}
	}
	if stops != 1 {
		t.Errorf("%d buttons stop the round, not the composer's alone", stops)
	}
	must(t, tt.Click(locales.DirectionKeepWaiting()))
	settle(tt)
	if a.dirPage(d.ID).quiet || tt.HasText(locales.DirectionQuiet(locales.DirectionClaude())) {
		t.Error("再等等 left the note")
	}
}

// 定稿… opens 定下这个方向 under it, its name to finalize under filled in: Esc puts it away, 定稿… again too; Enter
// finalizes under the name written.
func TestDirectionFinalize(t *testing.T) {
	noClaude(t)
	a, _ := newTestApp(t)
	d, err := a.dirStore().New("墨色设置页", nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	d.Asked, d.Rounds, d.Shown = "照这个风格做一个深色的设置页", 1, 1
	d.Notes = []directions.Note{{Round: 1, Words: d.Asked, Said: "画了三个方向。"}}
	if err := a.dirStore().Save(d); err != nil {
		t.Fatal(err)
	}
	a.reloadDirs()
	tt := ui.NewTester(a.View, 1280, 850)
	settle(tt)
	a.Press("dir:" + d.ID)
	settle(tt)
	p := a.dirPage(d.ID)
	for _, shut := range []func(){func() { tt.Key(0, ui.KeyEscape) }, func() { must(t, tt.Click(locales.DirectionFinalize())) }} {
		must(t, tt.Click(locales.DirectionFinalize()))
		settle(tt)
		var panel ui.Rect // the widest thing named so: the panel, round its title
		for _, n := range tt.AccessAll() {
			if n.Name == locales.DirectionFinalizeTitle() && n.Bounds.W > panel.W {
				panel = n.Bounds
			}
		}
		button, _ := tt.AccessByRole(ui.RoleButton, locales.DirectionFinalize())
		if !p.final || !tt.Focused(locales.DirectionName()) || p.name != d.Name {
			t.Fatalf("定稿…: open %v, its name %q focused %v", p.final, p.name, tt.Focused(locales.DirectionName()))
		}
		if r, b := panel, button.Bounds; r.W != 320 || r.X+r.W != b.X+b.W || r.Y != b.Y+b.H+8 {
			t.Errorf("the panel %+v is not 320 wide under 定稿… %+v", r, b)
		}
		shut()
		settle(tt)
		if _, shown := tt.Find(locales.DirectionFinalizeTitle()); p.final || shown {
			t.Fatalf("the panel stays: open %v, shown %v", p.final, shown)
		}
	}
	must(t, tt.Click(locales.DirectionFinalize()))
	settle(tt)
	p.name = "深夜仪器"
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	settle(tt)
	if got := a.direction(d.ID); got.Name != "深夜仪器" || p.final {
		t.Errorf("Enter: named %q, the panel open %v", got.Name, p.final)
	}
}

// A direction's sheet has what was asked and a reply a round, each dated, the version the board shows marked on its
// scale alone, its number nowhere; another version shown from its reply puts its round on the board, the notice naming
// it by when it was drawn, 撤销 the one before. ⌘\ folds the sheet to its spine, a dot a version, and unfolds it; the
// latest shown again from there is named so.
func TestDirectionSheet(t *testing.T) {
	noClaude(t)
	a, _ := newTestApp(t)
	d, err := a.dirStore().New("墨色设置页", nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	folder := a.dirStore().Folder(d.ID)
	for n, text := range []string{"one", "two"} {
		board := directions.BoardFolder(folder)
		if err := os.MkdirAll(board, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(board, "canvas.json"), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := directions.KeepRound(folder, n+1); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now()
	d.Asked, d.Rounds, d.Shown = "照这个风格做一个深色的设置页", 2, 2
	d.Notes = []directions.Note{{Round: 1, Words: d.Asked, Said: "画了三个方向。", At: now.Add(-48 * time.Minute)},
		{Round: 2, Words: "导航再紧凑一点", Said: "导航收成一行了。", At: now.Add(-9 * time.Minute)}}
	if err := a.dirStore().Save(d); err != nil {
		t.Fatal(err)
	}
	a.reloadDirs()
	a.dirs.fold = dirFold{set: true} // open, whatever the window
	tt := ui.NewTester(a.View, 1280, 850)
	settle(tt)
	tt.Key(ui.Cmd, ui.Key4)
	settle(tt)
	must(t, tt.Click("墨色设置页"))
	settle(tt)
	first, second := ago(d.Notes[0].At), ago(d.Notes[1].At)
	for _, want := range []string{d.Asked, "导航再紧凑一点", "画了三个方向。", "导航收成一行了。", first, second} {
		if !tt.HasText(want) {
			t.Errorf("the sheet lacks %q", want)
		}
	}
	if s := roundNumbers(tt); s != "" {
		t.Errorf("the page numbers its rounds: %q", s)
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, locales.DirectionShowVersionAt(second)); ok {
		t.Error("the version the board shows offers to be shown")
	}
	must(t, tt.Click(locales.DirectionShowVersionAt(first)))
	settle(tt)
	canvas := func() string {
		b, _ := os.ReadFile(filepath.Join(directions.BoardFolder(folder), "canvas.json"))
		return string(b)
	}
	if got := a.direction(d.ID); got.Shown != 1 || canvas() != "one" {
		t.Fatalf("shown %d, board %q", got.Shown, canvas())
	}
	if _, ok := tt.Find(locales.DirectionShowingVersion(first)); !ok {
		t.Error("no notice of the version shown")
	}
	tt.Key(ui.Cmd, ui.KeyBackslash)
	settle(tt)
	if !a.sheetFolded(d.ID) || tt.HasText("导航收成一行了。") {
		t.Fatal("⌘\\ did not fold the sheet")
	}
	if _, ok := tt.Find(locales.DirectionUnfold()); !ok {
		t.Error("the spine has no way to unfold")
	}
	must(t, tt.Click(locales.DirectionShowVersionAt(second))) // its dot
	settle(tt)
	if got := a.direction(d.ID); got.Shown != 2 || canvas() != "two" {
		t.Errorf("the spine's dot: shown %d, board %q", got.Shown, canvas())
	}
	if _, ok := tt.Find(locales.DirectionShowingLatest()); !ok {
		t.Error("no notice of the latest version shown again")
	}
	tt.Key(ui.Cmd, ui.KeyBackslash)
	settle(tt)
	if a.sheetFolded(d.ID) || !tt.HasText("导航收成一行了。") {
		t.Error("⌘\\ did not unfold the sheet")
	}
}

// A direction drawn before it has a board: the board's place has the loading scene, and the top band says what the round
// is doing, as the sheet's scale does; with nothing under way, the board's place says where the board will be.
// Finalized, a direction's sheet has the colophon the 方向 tab shows under its board.
func TestDirectionUnderWay(t *testing.T) {
	noClaude(t)
	a, _ := newTestApp(t)
	now := time.Now()
	fresh, err := a.dirStore().New("墨色设置页", nil, now)
	if err != nil {
		t.Fatal(err)
	}
	final, err := a.dirStore().New("深夜仪器", nil, now)
	if err != nil {
		t.Fatal(err)
	}
	final.Asked, final.Rounds, final.Shown, final.Final = "深夜读书用的设置页", 1, 1, now
	final.Notes = []directions.Note{{Round: 1, Words: final.Asked, Said: "画了两个方向。", At: now}}
	for _, d := range []*directions.Direction{fresh, final} {
		if err := a.dirStore().Save(d); err != nil {
			t.Fatal(err)
		}
	}
	recipe := []byte("## 颜色\n\n- 底 #121010\n- 强调 #D9A441\n")
	if err := os.WriteFile(filepath.Join(a.dirStore().Folder(final.ID), directions.Description), recipe, 0o644); err != nil {
		t.Fatal(err)
	}
	a.reloadDirs()
	a.dirs.fold = dirFold{set: true} // open, whatever the window
	a.dirs.run = &dirRun{job: dirJob{id: fresh.ID}, began: now.Add(-42 * time.Second)}
	t.Cleanup(func() { a.dirs.run = nil })
	a.dirPage(fresh.ID).doing(directions.Step{Do: directions.Drawing}, false)
	tt := ui.NewTester(a.View, 1280, 850)
	settle(tt)
	a.Press("dir:" + fresh.ID)
	settle(tt)
	saying := 0
	for _, s := range tt.Texts() {
		if s == locales.DirectionDrawing() {
			saying++
		}
	}
	if saying != 2 || tt.HasText(locales.DirectionBoardEmpty()) {
		t.Errorf("drawn, %d places say what the round is doing, not the sheet and the band: %q", saying, tt.Texts())
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, locales.DirectionStop()); !ok {
		t.Error("the composer's button does not stop the round under way")
	}
	a.dirs.run = nil
	settle(tt)
	if !tt.HasText(locales.DirectionBoardEmpty()) {
		t.Error("with nothing under way, no line where the board will be")
	}
	// The composer's one button rests while nothing is written, and sends what is.
	if b, ok := tt.AccessByRole(ui.RoleButton, locales.DirectionSend()); !ok || !b.Disabled {
		t.Errorf("with nothing written, the composer's button %+v", b)
	}
	a.dirPage(fresh.ID).draft = "导航再紧凑一点"
	tt.Frame()
	must(t, tt.Click(locales.DirectionSend()))
	settle(tt)
	if a.dirPage(fresh.ID).draft != "" {
		t.Error("the composer's button did not send")
	}
	a.Press("dir:" + final.ID)
	settle(tt)
	for _, want := range []string{"#121010", "#D9A441", "dir-" + final.ID} {
		if !tt.HasText(want) {
			t.Errorf("the finalized direction's sheet lacks %q", want)
		}
	}
}

// A board shows as the page of its canvas, without Artideck's top bar: on the board's server, the artifact's embed at
// the board's path.
func TestDirectionBoardEmbed(t *testing.T) {
	link := "http://localhost:27319/artboard/W5bnyCRkPDyxiFF09t4KG"
	got := boardEmbed(link)
	if want := "http://localhost:27319/embed/artboard/direction?at=%2Fartboard%2FW5bnyCRkPDyxiFF09t4KG"; got != want {
		t.Errorf("the board's canvas is at %q, want %q", got, want)
	}
	if !sameOrigin(got, link) {
		t.Error("the canvas is not on the board's server")
	}
}

// The 方向 tab sorts the directions in two. In progress: the round under way first, saying what it is doing; the one
// waiting its turn next; then the last changed, one finalized and changed since saying when it was last finalized, one
// cut short saying its round did not finish. Finalized: the last finalized first, saying when. 加到方向 offers what is
// in progress, the one changed since it was finalized too. The rows take the keys.
func TestDirectionsGrouped(t *testing.T) {
	noClaude(t)
	a, _ := newTestApp(t)
	now := time.Now()
	day := 24 * time.Hour
	made := func(name string, updated time.Time, edit func(d *directions.Direction)) *directions.Direction {
		t.Helper()
		d, err := a.dirStore().New(name, nil, updated)
		if err != nil {
			t.Fatal(err)
		}
		d.Asked, d.Updated, d.Rounds, d.Shown = name, updated, 2, 2
		d.Notes = []directions.Note{{Round: 1, Words: name, At: updated.Add(-time.Hour)}, {Round: 2, Words: "再紧凑一点", At: updated}}
		if edit != nil {
			edit(d)
		}
		if err := a.dirStore().Save(d); err != nil {
			t.Fatal(err)
		}
		return d
	}
	drawing := made("设置页", now.Add(-5*day), nil)
	waiting := made("落地页首屏", now.Add(-4*day), nil)
	recent := made("订阅弹窗", now.Add(-time.Hour), nil)
	changed := made("图标风格", now.Add(-2*day), func(d *directions.Direction) { d.Final = now.Add(-3 * day) })
	cut := made("404 页", now.Add(-3*day), func(d *directions.Direction) { d.Cut = d.Updated })
	older := made("空状态插画", now.Add(-day), func(d *directions.Direction) { d.Final = d.Updated })
	newer := made("阅读进度", now.Add(-10*day), func(d *directions.Direction) { d.Final = now.Add(-time.Minute); d.Notes[1].At = d.Final })
	a.reloadDirs()
	a.dirs.run = &dirRun{job: dirJob{id: drawing.ID}}
	a.dirs.queue = []dirJob{{id: waiting.ID}}
	t.Cleanup(func() { a.dirs.run, a.dirs.queue = nil, nil })
	a.dirPage(drawing.ID).status = locales.DirectionDrawing()
	names := func(ds []*directions.Direction) []string {
		var out []string
		for _, d := range ds {
			out = append(out, d.Name)
		}
		return out
	}
	going, done := a.dirGroups()
	if want := names([]*directions.Direction{drawing, waiting, recent, changed, cut}); !slices.Equal(names(going), want) {
		t.Errorf("in progress %v, want %v", names(going), want)
	}
	if want := names([]*directions.Direction{newer, older}); !slices.Equal(names(done), want) {
		t.Errorf("finalized %v, want %v", names(done), want)
	}
	if offered := names(a.inProgress()); !slices.Contains(offered, changed.Name) || slices.Contains(offered, older.Name) {
		t.Errorf("加到方向 offers %v", offered)
	}
	tt := ui.NewTester(a.View, 1280, 850)
	settle(tt)
	tt.Key(ui.Cmd, ui.Key4)
	settle(tt)
	for _, s := range []string{locales.DirectionDrawing(), locales.DirectionQueued(), locales.DirectionsUnfinished(),
		locales.DateDaysAgo(1)} {
		if !tt.HasText(s) {
			t.Errorf("no %q in %q", s, tt.Texts())
		}
	}
	if !slices.ContainsFunc(tt.Texts(), func(s string) bool { return strings.Contains(s, locales.DirectionsChangedSinceFinal()) }) {
		t.Errorf("the one changed since it was finalized does not say so: %q", tt.Texts())
	}
	// The board beside the index shows the round under way's first; pointed at, a row's; K and J walk the index.
	if shown := a.peekDirection(slices.Concat(going, done)); shown.ID != drawing.ID {
		t.Errorf("the board shows %q first, not the round under way's", shown.Name)
	}
	r, ok := tt.Find(older.Name)
	if !ok {
		t.Fatalf("no row for %q", older.Name)
	}
	tt.Move(r.X+r.W/2, r.Y+r.H/2)
	settle(tt)
	if a.dirs.peek != older.ID || !tt.HasText("dir-"+older.ID) {
		t.Fatalf("pointed at, %q is not shown: peek %q", older.Name, a.dirs.peek)
	}
	must(t, tt.Click(locales.DirectionsCopyCode()))
	tt.Frame()
	if got := tt.Clipboard(); got != "dir-"+older.ID || !tt.HasText(locales.CommonCopied()) {
		t.Errorf("the code copied %q", got)
	}
	tt.Key(0, ui.KeyK)
	settle(tt)
	if a.dirs.peek != newer.ID || !tt.Focused(newer.Name) {
		t.Errorf("K went to %q, focused %v", a.dirs.peek, tt.Focused(newer.Name))
	}
	tt.Key(0, ui.KeyDown)
	settle(tt)
	if a.dirs.peek != older.ID {
		t.Errorf("↓ went to %q", a.dirs.peek)
	}
	for _, group := range []string{locales.DirectionsInProgress(), locales.DirectionsFinalized()} {
		if _, ok := tt.AccessByRole(ui.RoleList, group); !ok {
			t.Errorf("no list named %q", group)
		}
	}
	for range 40 {
		if tt.Focused(recent.Name) {
			break
		}
		tt.Key(0, ui.KeyTab)
		tt.Frame()
	}
	if !tt.Focused(recent.Name) {
		t.Fatal("Tab never reached a row")
	}
	tt.Key(0, ui.KeyEnter)
	settle(tt)
	if a.page != (page{kind: "direction", id: recent.ID}) {
		t.Errorf("Enter on the row went to %v", a.page)
	}
}

// A cover frames what is drawn on a board, with room around it, at the board's ratio and inside its canvas, from the
// top of what is drawn where the canvas is too small, cut from the page's capture at its scale; with nothing drawn it
// is the whole canvas, and a page measured as nothing is kept.
func TestCoverFrame(t *testing.T) {
	near := func(p, q ui.Rect) bool {
		return max(p.X-q.X, q.X-p.X, p.Y-q.Y, q.Y-p.Y, p.W-q.W, q.W-p.W, p.H-q.H, q.H-p.H) < 0.01
	}
	canvas := ui.Rect{Y: 44, W: 968, H: 626}
	for _, tc := range []struct {
		name        string
		drawn, want ui.Rect
	}{
		{"tall, widened about its middle", ui.Rect{X: 315, Y: 135, W: 338, H: 467}, ui.Rect{X: 72, Y: 111, W: 824, H: 515}},
		{"wide at the edge, moved into the canvas", ui.Rect{X: 800, Y: 300, W: 160, H: 40}, ui.Rect{X: 760, Y: 255, W: 208, H: 130}},
		{"larger than the canvas, from its top", ui.Rect{X: -100, W: 1200, H: 800}, ui.Rect{Y: 44, W: 968, H: 605}},
		{"tall in a narrow canvas, from its top", ui.Rect{X: 80, Y: 100, W: 450, H: 470}, ui.Rect{Y: 76, W: 612, H: 382.5}},
		{"nothing drawn", ui.Rect{}, canvas},
	} {
		in := canvas
		if strings.Contains(tc.name, "narrow") {
			in = ui.Rect{W: 612, H: 650}
		}
		if got := coverFrame(in, tc.drawn); !near(got, tc.want) {
			t.Errorf("%s: %+v, not %+v", tc.name, got, tc.want)
		}
	}

	var page bytes.Buffer
	if err := png.Encode(&page, image.NewGray(image.Rect(0, 0, 200, 200))); err != nil {
		t.Fatal(err)
	}
	laid := map[string]any{"page": 100, "canvas": []any{0, 0, 100, 100}, "drawn": []any{40, 40, 20, 10}}
	cut, err := png.DecodeConfig(bytes.NewReader(coverCrop(page.Bytes(), laid)))
	if err != nil || cut.Width != 185 || cut.Height != 116 {
		t.Errorf("cut to %dx%d (%v), not 185x116", cut.Width, cut.Height, err)
	}
	if kept := coverCrop(page.Bytes(), nil); !bytes.Equal(kept, page.Bytes()) {
		t.Error("a page measured as nothing was cut")
	}

	// Where it was cut from stands in for the board on a page of the same size beside the same room, and nowhere else.
	m, ok := readLaid(map[string]any{"page": 1048, "high": 798, "canvas": []any{362, 6, 680, 776}, "drawn": []any{400, 100, 500, 300}})
	f := m.frame()
	pl := &coverPlace{Page: [2]float32{m.Page, m.High}, Inset: [4]float32{16, 16, 16, 16}, Frame: [4]float32{f.X, f.Y, f.W, f.H}}
	room, in := ui.Rect{X: 232, Y: 52, W: 1048, H: 798}, boardOwn
	if got, ok2 := pl.at(room, in); !ok || !ok2 || got != f {
		t.Errorf("stands at %+v (%v %v), not where it was cut, %+v", got, ok, ok2, f)
	}
	for name, try := range map[string]func() (ui.Rect, bool){
		"a wider window": func() (ui.Rect, bool) { return pl.at(ui.Rect{W: 1100, H: 798}, in) },
		"another inset":  func() (ui.Rect, bool) { return pl.at(room, boardInset{left: 372, top: 16, right: 16, bottom: 16}) },
		"no place kept":  func() (ui.Rect, bool) { return (*coverPlace)(nil).at(room, in) },
		"none measured":  func() (ui.Rect, bool) { return (&coverPlace{}).at(room, in) },
	} {
		if _, ok := try(); ok {
			t.Errorf("%s: the cover stands where it was cut", name)
		}
	}
}

// Scrolled under a resting pointer, the index keeps the direction it shows; moved, the pointer takes the row under it.
func TestDirectionsIndexScroll(t *testing.T) {
	noClaude(t)
	a, _ := newTestApp(t)
	now := time.Now()
	for i := range 9 {
		at := now.Add(-time.Duration(i) * time.Hour)
		d, err := a.dirStore().New(fmt.Sprintf("方向 %d", i+1), nil, at)
		if err != nil {
			t.Fatal(err)
		}
		d.Updated = at
		if err := a.dirStore().Save(d); err != nil {
			t.Fatal(err)
		}
	}
	a.reloadDirs()
	tt := ui.NewTester(a.View, 1280, 420)
	settle(tt)
	tt.Key(ui.Cmd, ui.Key4)
	settle(tt)
	r, ok := tt.Find("方向 2")
	if !ok {
		t.Fatalf("no row: %q", tt.Texts())
	}
	x, y := r.X+r.W/2, r.Y+r.H/2
	tt.Move(x, y)
	settle(tt)
	was := a.dirs.peek
	tt.Scroll(x, y, 0, 120)
	settle(tt)
	if a.dirs.scroll.Y == 0 || a.dirs.peek != was {
		t.Fatalf("scrolled under the pointer: scrolled %v, shown %q (was %q)", a.dirs.scroll.Y, a.dirs.peek, was)
	}
	tt.Move(x, y+2)
	settle(tt)
	if a.dirs.peek == was {
		t.Error("moved, the pointer did not take the row under it")
	}
}

// Sent, 新建方向's card does not go back into the button that opened it: card and shade go where they are, and the
// direction's page comes with the sheet open, the words on it, laid down on the board by the pointer: larger as the page
// comes, then at its size where it rests. From the keys, and under less motion, it is at once where it rests.
func TestDirectionSent(t *testing.T) {
	noClaude(t)
	const words = "做一个深色的设置页，三个开关，导航收成一行" // longer than a name, which the top band shows
	for _, how := range []string{"pointer", "keys", "still"} {
		a, _ := newTestApp(t)
		a.Reduce = how == "still"
		a.dirs.fold = dirFold{set: true, on: true} // the sheet left folded
		tt := ui.NewTester(a.View, 1280, 850)
		settle(tt)
		tt.Key(ui.Cmd, ui.Key4)
		settle(tt)
		must(t, tt.Click(locales.DirectionsCreate()))
		settle(tt)
		a.dirs.form.words = words
		tt.Frame()
		card, ok := tt.AccessByRole(ui.RoleDialog, locales.DirectionNewTitle())
		if !ok {
			t.Fatalf("%s: no card", how)
		}
		if card.Bounds.W != composeW {
			t.Errorf("%s: the card is %v wide, not %v", how, card.Bounds.W, composeW)
		}
		if how == "keys" {
			tt.Key(0, ui.KeyEnter)
		} else {
			must(t, tt.Click(locales.DirectionSend()))
		}
		for range 3 {
			if a.page.kind == "direction" {
				break
			}
			tt.Frame()
		}
		if a.page.kind != "direction" {
			t.Fatalf("%s: sent, on %+v", how, a.page)
		}
		if a.layers.grows["direction"] != nil {
			t.Errorf("%s: sent, the card goes back into the button", how)
		}
		if _, ok := tt.AccessByRole(ui.RoleDialog, locales.DirectionNewTitle()); ok {
			t.Errorf("%s: the card stays on as the page comes", how)
		}
		if a.sheetFolded(a.page.id) {
			t.Errorf("%s: the sheet comes folded, without the words just written", how)
		}
		first, ok := accessText(tt, words)
		if !ok {
			t.Fatalf("%s: no words on the sheet", how)
		}
		settle(tt)
		rest, _ := accessText(tt, words)
		grew := first.W / rest.W
		t.Logf("%s: the words came %v wide, rest %v (×%.4f)", how, first.W, rest.W, grew)
		switch {
		case how == "pointer" && grew < 1.02:
			t.Errorf("by the pointer, the sheet's words came at %v, ×%.4f of where they rest, %v: the sheet was not laid down",
				first, grew, rest)
		case how != "pointer" && !nearRect(first, rest):
			t.Errorf("%s: the sheet's words came at %v, not at once where they rest, %v", how, first, rest)
		}
		if rest.X > a.area.X+floatIn+sheetW {
			t.Errorf("%s: the sheet's words rest at %v, not on the sheet", how, rest)
		}
	}
}

// accessText is where the window shows text s to assistive technology, which leaves out a page left: the first.
func accessText(tt *ui.Tester, s string) (ui.Rect, bool) {
	for _, n := range tt.AccessAll() {
		if n.Name == s {
			return n.Bounds, true
		}
	}
	return ui.Rect{}, false
}

// solidCover makes direction id's cover one colour.
func solidCover(t *testing.T, a *App, id string, col color.RGBA) {
	t.Helper()
	m := image.NewRGBA(image.Rect(0, 0, 320, 200))
	draw.Draw(m, m.Bounds(), image.NewUniform(col), image.Point{}, draw.Src)
	var b bytes.Buffer
	if err := png.Encode(&b, m); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(a.dirStore().Folder(id), "cover.png"), b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

// redAt is where the window shows red right of x: the bounds of its red pixels, nothing for none.
func redAt(m *image.RGBA, x int) ui.Rect {
	b := m.Bounds()
	x0, y0, x1, y1 := b.Max.X, b.Max.Y, -1, -1
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := max(b.Min.X, x); x < b.Max.X; x++ {
			if i := m.PixOffset(x, y); m.Pix[i] > 180 && m.Pix[i+1] < 90 && m.Pix[i+2] < 90 {
				x0, y0, x1, y1 = min(x0, x), min(y0, y), max(x1, x), max(y1, y)
			}
		}
	}
	if x1 < 0 {
		return ui.Rect{}
	}
	return ui.Rect{X: float32(x0), Y: float32(y0), W: float32(x1 - x0 + 1), H: float32(y1 - y0 + 1)}
}

// nearRect tells whether p and q are within a few pixels of each other.
func nearRect(p, q ui.Rect) bool {
	return max(p.X-q.X, q.X-p.X, p.Y-q.Y, q.Y-p.Y, p.W-q.W, q.W-p.W, p.H-q.H, q.H-p.H) <= 3
}

// Opened from the 方向 tab, a direction's page crosses in as any page does: the board's cover stands in for the board
// where the board will show, 16:10 as large as fits beside the sheet, from the frame the page comes, and comes into focus
// with it; nothing flies from the picture beside the index, by the pointer, from the keys or under less motion. Going
// back, the page left shows the cover where the board was as it goes.
func TestDirectionBoardStandsIn(t *testing.T) {
	noClaude(t)
	a, _ := newTestApp(t)
	d, err := a.dirStore().New("墨色设置页", nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	d.Asked, d.Rounds, d.Shown = "墨色设置页", 1, 1
	d.Notes = []directions.Note{{Round: 1, Words: d.Asked, Said: "画了三个方向。"}}
	if err := a.dirStore().Save(d); err != nil {
		t.Fatal(err)
	}
	solidCover(t, a, d.ID, color.RGBA{220, 40, 40, 255})
	a.reloadDirs()
	a.dirs.fold = dirFold{set: true} // open, whatever the window
	tt := ui.NewTester(a.View, 1280, 850)
	settle(tt)
	tt.Key(ui.Cmd, ui.Key4)
	settle(tt)
	right := int(a.area.X + floatIn + sheetW + floatIn) // past the index, and a direction's sheet
	pic := redAt(tt.Image(), right)
	if pic.W < 200 {
		t.Fatalf("no picture beside the index: %v", pic)
	}
	// way follows the red from the frame the crossing starts until it rests, and gives where it was in turn.
	way := func() []ui.Rect {
		tt.Frame()
		got := []ui.Rect{redAt(tt.Image(), right)}
		for range 60 {
			tt.Advance(16 * time.Millisecond)
			got = append(got, redAt(tt.Image(), right))
		}
		return got
	}
	a.Press("dir:" + d.ID)
	there := way()
	board := there[len(there)-1]
	if a.page.kind != "direction" || board.W <= pic.W+16 {
		t.Fatalf("on %v, the board's cover rests at %v, the index's picture was %v", a.page, board, pic)
	}
	if r := board.W / board.H; r < 1.55 || r > 1.65 {
		t.Errorf("the board's cover is %v, not 16:10", board)
	}
	// Between the two: neither the picture beside the index, nor the board's place, give or take a page's depth.
	between := func(w []ui.Rect) bool {
		return slices.ContainsFunc(w, func(r ui.Rect) bool { return r.W > pic.W+8 && r.W < board.W*motion.Recede-4 })
	}
	if between(there) {
		t.Errorf("the picture flew to the board: %v", there)
	}
	a.Press("back")
	back := way()
	if a.page.kind != "directions" || !nearRect(back[len(back)-1], pic) {
		t.Fatalf("back on %v, the picture rests at %v, not %v", a.page, back[len(back)-1], pic)
	}
	if !nearRect(back[0], board) {
		t.Errorf("going back, the page left showed %v, not the cover where the board was, %v", back[0], board)
	}
	if between(back) {
		t.Errorf("going back, the board flew to the picture: %v", back)
	}
	// From the keys: at once.
	for range 40 {
		if tt.Focused(d.Name) {
			break
		}
		tt.Key(0, ui.KeyTab)
		tt.Frame()
	}
	tt.Key(0, ui.KeyEnter)
	if got := redAt(tt.Image(), right); a.page.kind != "direction" || !nearRect(got, board) {
		t.Errorf("from the keys, on %v the cover is at %v, not at once at %v", a.page, got, board)
	}
	settle(tt)
	// Under less motion: in place, nothing between.
	a.Reduce = true
	a.Press("back")
	if w := way(); between(w) {
		t.Errorf("under less motion the board flew: %v", w)
	}
	a.Press("dir:" + d.ID)
	if w := way(); between(w) || !nearRect(w[len(w)-1], board) {
		t.Errorf("under less motion the picture flew, or rests elsewhere: %v", w)
	}
}

// Where the room is as it was when the cover was cut from the board's page, the stand-in is the page as it showed whole
// then, filling the room, rather than the cover cut from it: what is drawn past the cover's frame stays as the board
// comes, and as it goes. Elsewhere, the cover.
func TestDirectionBoardWhole(t *testing.T) {
	noClaude(t)
	a, _ := newTestApp(t)
	d, err := a.dirStore().New("墨色设置页", nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	d.Asked, d.Rounds, d.Shown = "墨色设置页", 1, 1
	d.Notes = []directions.Note{{Round: 1, Words: d.Asked, Said: "画了三个方向。"}}
	if err := a.dirStore().Save(d); err != nil {
		t.Fatal(err)
	}
	solidCover(t, a, d.ID, color.RGBA{220, 40, 40, 255})
	folder := a.dirStore().Folder(d.ID)
	if err := os.Rename(filepath.Join(folder, "cover.png"), filepath.Join(folder, "board.png")); err != nil {
		t.Fatal(err)
	}
	solidCover(t, a, d.ID, color.RGBA{40, 40, 220, 255})
	a.reloadDirs()
	a.dirs.fold = dirFold{set: true}
	tt := ui.NewTester(a.View, 1280, 850)
	settle(tt)
	// The board's own rect beside the open sheet, in the window.
	at := boardRect(ui.Rect{W: a.area.W, H: a.area.H - topBand}, sheetW)
	room := ui.Rect{X: a.area.X + at.X, Y: a.area.Y + topBand + at.Y, W: at.W, H: at.H}
	in := boardOwn
	place := coverPlace{Page: [2]float32{room.W, room.H}, Inset: [4]float32{in.left, in.top, in.right, in.bottom},
		Frame: [4]float32{in.left, 200, 400, 250}}
	raw, _ := json.Marshal(place)
	if err := os.WriteFile(filepath.Join(folder, "cover.json"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	corner := func() color.RGBA { // the board's foot, right: past any 16:10 frame in it
		return tt.Image().RGBAAt(int(room.X+room.W-30), int(room.Y+room.H-30))
	}
	a.Press("dir:" + d.ID)
	tt.Frame()
	settle(tt)
	if c := corner(); c.R < 180 || c.B > 90 {
		t.Errorf("the room's foot shows %v, not the board's page whole", c)
	}
	// Another room: the cover, where the page fits what is drawn.
	os.WriteFile(filepath.Join(folder, "cover.json"), []byte(`{"page":[1,1],"inset":[0,0,0,0],"frame":[0,0,1,1]}`), 0o644)
	os.Chtimes(filepath.Join(folder, "cover.png"), time.Now(), time.Now().Add(time.Second)) // read again, with its place
	for range 20 {
		tt.Frame()
		time.Sleep(10 * time.Millisecond)
	}
	settle(tt)
	if c := corner(); c.R > 90 && c.B < 90 {
		t.Errorf("in another room, the room's foot shows %v, the board's page whole", c)
	}
}

// Going back to the 方向 tab, a direction's page goes with the way back it showed, not the one of the page it goes to.
func TestDirectionBackKeepsWay(t *testing.T) {
	noClaude(t)
	a, _ := newTestApp(t)
	d, err := a.dirStore().New("深色设置页", nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	a.reloadDirs()
	tt := ui.NewTester(a.View, 1280, 850)
	settle(tt)
	homes := func() (n int) {
		for _, s := range tt.Texts() {
			if s == locales.TabHome() {
				n++
			}
		}
		return n
	}
	a.Press("tab:directions")
	tt.Frame()
	settle(tt)
	rest := homes() // the sidebar's
	a.Press("dir:" + d.ID)
	tt.Frame()
	settle(tt)
	a.Press("back")
	tt.Frame()
	for range 12 {
		tt.Advance(20 * time.Millisecond)
		if n := homes(); n > rest {
			t.Fatalf("going back, the page left says it goes back to %s", locales.TabHome())
		}
	}
}

// TestDirectionMotionFrames writes 方向's crossings frame by frame, every 20 ms as a contact sheet and a GIF: 新建方向
// grown out of the 方向 tab's 新建 with its seat, and gone back into it; sent, with a reference, the direction's sheet
// laid down on its page; a direction opened from the 方向 tab, its cover standing in for the board, and left; and the
// moments of each side by side (key.png: the start, a quarter, a half and three quarters of the crossing, at rest):
// FRAMES=dir go test -run DirectionMotionFrames.
func TestDirectionMotionFrames(t *testing.T) {
	dir := os.Getenv("FRAMES")
	if dir == "" {
		t.Skip("FRAMES not set")
	}
	os.MkdirAll(dir, 0o755)
	cover, err := os.ReadFile("../../../../.context/density-lib/directions/15febad2/cover.png")
	if err != nil {
		t.Skip("no sample cover: ", err)
	}
	noClaude(t)
	const step = 20 * time.Millisecond
	var keys [][]*image.RGBA
	film := func(name string, tt *ui.Tester, travel time.Duration) {
		var frames []*image.RGBA
		t0 := tt.Now()
		span := travel + 400*time.Millisecond
		for d := time.Duration(0); d <= span; d += step {
			tt.Advance(d - tt.Now().Sub(t0))
			frames = append(frames, halve(tt.Image()))
		}
		writeSheet(t, filepath.Join(dir, name+".png"), frames)
		writeGIF(t, filepath.Join(dir, name+".gif"), frames, step)
		at := func(d time.Duration) *image.RGBA { return frames[min(len(frames)-1, int(d/step))] }
		keys = append(keys, []*image.RGBA{at(0), at(travel / 4), at(travel / 2), at(travel * 3 / 4), frames[len(frames)-1]})
	}

	// The card, out of 新建 and back into it.
	a, _ := newTestApp(t)
	tt := ui.NewTester(a.View, 1280, 850)
	settle(tt)
	tt.Key(ui.Cmd, ui.Key4)
	settle(tt)
	tt.Move(1100, 500)
	settle(tt)
	must(t, tt.Click(locales.DirectionsCreate()))
	film("new-grow", tt, motion.CarryFor)
	settle(tt)
	must(t, tt.Click(locales.CommonClose()))
	film("new-back", tt, motion.FollowFor)

	// Sent, from the article it was opened on, a reference on it.
	a, _ = newTestApp(t)
	tt = ui.NewTester(a.View, 1280, 850)
	settle(tt)
	openInReader(t, tt, a, lobeTitle)
	must(t, tt.Click(locales.DirectionsButton()))
	settle(tt)
	a.dirs.form.words = "照这个风格做一个深色的设置页，三个开关"
	tt.Frame()
	tt.Advance(time.Second)
	must(t, tt.Click(locales.DirectionSend()))
	deep, back := motion.Deep.Crossing(), motion.Back.Crossing()
	film("sent", tt, deep.Wait+deep.In)

	// The board, there and back.
	a, _ = newTestApp(t)
	d, err := a.dirStore().New("深色设置页", nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	d.Asked, d.Rounds, d.Shown = "做一个深色的设置页，三个开关", 1, 1
	d.Notes = []directions.Note{{Round: 1, Words: d.Asked, Said: "画了两个方向。"}}
	if err := a.dirStore().Save(d); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(a.dirStore().Folder(d.ID), "cover.png"), cover, 0o644); err != nil {
		t.Fatal(err)
	}
	if place, err := os.ReadFile("../../../../.context/density-lib/directions/15febad2/cover.json"); err == nil {
		os.WriteFile(filepath.Join(a.dirStore().Folder(d.ID), "cover.json"), place, 0o644) // where it was cut, as the app keeps it
	}
	a.reloadDirs()
	a.dirs.fold = dirFold{set: true}
	tt = ui.NewTester(a.View, 1280, 850)
	settle(tt)
	tt.Key(ui.Cmd, ui.Key4)
	settle(tt)
	a.Press("dir:" + d.ID)
	tt.Frame()
	film("board-there", tt, deep.Wait+deep.In)
	settle(tt)
	a.Press("back")
	tt.Frame()
	film("board-back", tt, back.Wait+back.In)

	var all []*image.RGBA
	for _, k := range keys {
		all = append(all, k...)
	}
	w, h := all[0].Bounds().Dx(), all[0].Bounds().Dy()
	const gap = 6
	out := image.NewRGBA(image.Rect(0, 0, 5*w+4*gap, len(keys)*h+(len(keys)-1)*gap))
	draw.Draw(out, out.Bounds(), image.NewUniform(color.RGBA{0x30, 0x30, 0x30, 0xff}), image.Point{}, draw.Src)
	for i, f := range all {
		draw.Draw(out, f.Bounds().Add(image.Pt((i%5)*(w+gap), (i/5)*(h+gap))), f, image.Point{}, draw.Src)
	}
	savePNG(t, filepath.Join(dir, "key.png"), out)
}

// Quitting while a round is under way marks it cut short, with its session, and the round's own end, run as the
// window closes, leaves the mark be.
func TestDirectionQuitKeepsCut(t *testing.T) {
	noClaude(t)
	a, _ := newTestApp(t)
	d, err := a.dirStore().New("设置页", nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	d.Rounds, d.Shown = 1, 1
	if err := a.dirStore().Save(d); err != nil {
		t.Fatal(err)
	}
	a.reloadDirs()
	r := &dirRun{job: dirJob{id: d.ID, kind: askJob, words: "再安静一点"}, began: time.Now().Add(-time.Minute)}
	r.ev.Session = "s-1"
	a.dirs.run = r
	a.StopDirections()
	a.dirEvent(r, directions.Event{Done: true, Err: directions.ErrStopped, Session: "s-1"})
	if got, _ := a.dirStore().Get(d.ID); got.Cut.IsZero() || got.Session != "s-1" {
		t.Errorf("after quitting: cut %v, session %q", got.Cut, got.Session)
	}
}

// Rounds held until the reader's tools are ready, of several directions, all go on, in turn, whichever direction's
// note tries again.
func TestDirectionHeldRoundsGoOn(t *testing.T) {
	noClaude(t)
	a, _ := newTestApp(t)
	x, err := a.dirStore().New("甲", nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	y, err := a.dirStore().New("乙", nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	a.reloadDirs()
	tt := ui.NewTester(a.View, 1280, 850)
	settle(tt)
	a.enqueue(dirJob{id: x.ID, message: "甲", kind: askJob, words: "甲"})
	a.enqueue(dirJob{id: y.ID, message: "乙", kind: askJob, words: "乙"})
	whenDone(t, tt, func() bool { return a.dirs.checked && a.dirs.run == nil })
	if a.noting(y.ID) != noteSetup {
		t.Fatalf("the second direction's round is not held for the tools: %q", a.noting(y.ID))
	}
	a.retryDirection(x.ID)
	if !a.running(x.ID) || !a.running(y.ID) {
		t.Errorf("tried again on the first direction, the rounds go on: first %v, second %v", a.running(x.ID), a.running(y.ID))
	}
}

// The board's comments are kept as told once a round has had them; a round that failed with them leaves them to be
// told again.
func TestDirectionCommentsTold(t *testing.T) {
	noClaude(t)
	a, _ := newTestApp(t)
	t.Cleanup(a.dirs.kept.Wait) // the round's version still being kept, before its folder is taken away
	d, err := a.dirStore().New("设置页", nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	d.Rounds, d.Shown = 1, 1
	if err := a.dirStore().Save(d); err != nil {
		t.Fatal(err)
	}
	a.reloadDirs()
	run := func(err error) string {
		r := &dirRun{job: dirJob{id: d.ID, kind: feedbackJob, mark: "c-2"}, began: time.Now()}
		a.dirs.run = r
		a.dirEvent(r, directions.Event{Done: true, Err: err})
		got, _ := a.dirStore().Get(d.ID)
		return got.Told
	}
	if told := run(directions.ErrOffline); told == "c-2" {
		t.Error("a round that failed kept the comments as told")
	}
	if told := run(nil); told != "c-2" {
		t.Errorf("a round that had the comments kept %q as told", told)
	}
}

// A key pressed with nothing focused hands the window to the keys, as one pressed in a field does; the pointer moved
// hands it back.
func TestKeysThenPointer(t *testing.T) {
	noClaude(t)
	a, _ := newTestApp(t)
	tt := ui.NewTester(a.View, 1280, 850)
	settle(tt)
	tt.Move(640, 400)
	tt.Frame()
	a.kbd = false
	tt.Key(0, ui.KeyJ)
	tt.Frame()
	if !a.kbd {
		t.Fatal("a key pressed with nothing focused left the pointer driving")
	}
	tt.Frame()
	if !a.kbd {
		t.Fatal("the keys stopped driving with the pointer still")
	}
	tt.Move(700, 420)
	tt.Frame()
	if a.kbd {
		t.Error("the pointer moved, the keys still drive")
	}
}

// A round's version is kept before the round waiting starts: the board is not drawn on while it is copied.
func TestDirectionRoundKeptFirst(t *testing.T) {
	noClaude(t)
	a, _ := newTestApp(t)
	x, err := a.dirStore().New("甲", nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	y, err := a.dirStore().New("乙", nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	a.reloadDirs()
	tt := ui.NewTester(a.View, 1280, 850)
	settle(tt)
	r := &dirRun{job: dirJob{id: x.ID, kind: askJob, words: "甲"}, began: time.Now()}
	a.dirs.run, a.dirs.queue = r, []dirJob{{id: y.ID, message: "乙", kind: askJob, words: "乙"}}
	a.dirEvent(r, directions.Event{Done: true, Said: "画好了。"})
	if a.dirs.run != nil || len(a.dirs.queue) != 1 {
		t.Fatalf("the waiting round started before the last one's version was kept: run %v, queue %v", a.dirs.run, a.dirs.queue)
	}
	whenDone(t, tt, func() bool { return !a.dirs.keeping && len(a.dirs.queue) == 0 })
}

// A round kept is noted with when it began, and the sheet says how long it took; what it drew anew stands under its
// words, by the question it asked, the board recommended marked once. The round under way lists the steps it went
// through, their dots gone, and the one it is on last, a step come again moved there.
func TestDirectionSheetRounds(t *testing.T) {
	noClaude(t)
	a, _ := newTestApp(t)
	d, err := a.dirStore().New("落地页", nil, time.Now())
	must(t, err)
	board := directions.BoardFolder(a.dirStore().Folder(d.ID))
	must(t, os.MkdirAll(board, 0o755))
	must(t, os.WriteFile(filepath.Join(board, "canvas.json"), []byte(`{"boards":{"a":{"title":"A · 纸本杂志"},`+
		`"b":{"title":"B · 清爽产品","x":1360}},"groups":{"g":{"title":"落地页走哪种气质？","boards":["a","b"],"recommend":"a"}}}`), 0o644))
	d.Asked = "做一个落地页"
	must(t, a.dirStore().Save(d))
	a.reloadDirs()
	a.dirs.fold = dirFold{set: true} // open
	tt := ui.NewTester(a.View, 1280, 850)
	settle(tt)
	r := &dirRun{job: dirJob{id: d.ID, kind: askJob, words: d.Asked}, began: time.Now().Add(-109 * time.Second)}
	a.dirs.run = r
	a.dirEvent(r, directions.Event{Done: true, Said: "画了两个方向。"})
	whenDone(t, tt, func() bool { got := a.direction(d.ID); return got != nil && got.Rounds == 1 })
	if n := a.direction(d.ID).Notes[0]; !n.Began.Equal(r.began) {
		t.Errorf("the round is noted as begun at %v, not %v", n.Began, r.began)
	}
	a.Press("dir:" + d.ID)
	settle(tt)
	for _, want := range []string{locales.DirectionTook("1:49"), "落地页走哪种气质？", "A · 纸本杂志", "B · 清爽产品"} {
		if !tt.HasText(want) {
			t.Errorf("the sheet lacks %q: %q", want, tt.Texts())
		}
	}
	if n := slices.Index(tt.Texts(), locales.DirectionRecommended()); n < 0 || slices.Index(tt.Texts()[n+1:], locales.DirectionRecommended()) >= 0 {
		t.Errorf("the board recommended is not marked once: %q", tt.Texts())
	}
	a.dirs.run = &dirRun{job: dirJob{id: d.ID, words: "再紧凑一点"}, began: time.Now()}
	t.Cleanup(func() { a.dirs.run = nil })
	p := a.dirPage(d.ID)
	for _, s := range []directions.Step{{Do: directions.Thinking}, {Do: directions.Reading}, {Do: directions.Drawing}, {Do: directions.Reading}} {
		p.doing(s, true)
	}
	settle(tt)
	// In the frame's order, the sheet's after the top band's, which says the step it is on too.
	texts := tt.Texts()
	last := func(s string) int {
		for i := len(texts) - 1; i >= 0; i-- {
			if texts[i] == s {
				return i
			}
		}
		return -1
	}
	at := []int{last(strings.TrimSuffix(locales.DirectionThinking(), "…")), last(strings.TrimSuffix(locales.DirectionRevising(), "…")),
		last(locales.DirectionReading())}
	if at[0] < 0 || !slices.IsSorted(at) || at[0] == at[1] || at[1] == at[2] {
		t.Errorf("the steps are not listed in the order they were last on: at %v in %q", at, texts)
	}
}
