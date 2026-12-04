package app

import (
	"image"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"trie/internal/directions"
	"trie/internal/locales"
	"trie/internal/motion"
	"trie/internal/theme"
)

// noticesTester builds a's notices over a page that hears the keys and the pointer, as the window does.
func noticesTester(a *App) *ui.Tester {
	return ui.NewTester(func(c *ui.Context) {
		a.keysOrPointer(c)
		ui.Box(c).Fill().Background(theme.Window).TextColor(theme.Text).ObserveInput(a.observe)
		a.toasts(c)
	}, 720, 400)
}

// A notice changing into one that offers 撤销 keeps the focus on ×: 撤销 and × are keyed, so Space after the change
// closes the notice rather than undoing.
func TestNoticeCloseKeepsFocusAsUndoComes(t *testing.T) {
	a := &App{}
	tt := noticesTester(a)
	a.notify("Read", nil, nil)
	settle(tt)
	tt.Key(0, ui.KeyTab)
	if !tt.Focused(locales.NoticeClose()) {
		t.Fatal("setup: close is not focused")
	}
	undone := false
	a.toast.add(toastItem{text: "Removed", onUndo: func() { undone = true }})
	tt.Frame()
	closeFocused, undoFocused := tt.Focused(locales.NoticeClose()), tt.Focused(locales.CommonUndo())
	tt.Key(0, ui.KeySpace)
	if !closeFocused || undone {
		t.Fatalf("after the change, close focus = %v, undo focus = %v, Space ran undo = %v", closeFocused, undoFocused, undone)
	}
}

// A notice changed again while its words cross keeps the words still going, at the opacity they show, fading out
// on their own: the first words do not drop out as the third come.
func TestNoticeChangedAgainKeepsFadingWords(t *testing.T) {
	a := &App{}
	tt := noticesTester(a)
	const first, second, third = "MMMMMMMMMM", "HHHHHHHHHH", "LLLLLLLLLL"
	a.notify(first, nil, nil)
	settle(tt)
	a.notify(second, nil, nil)
	tt.Frame()
	tt.Advance(oneFrame)
	r, ok := tt.Find(first)
	if !ok {
		t.Fatal("setup: first text not visible during crossfade")
	}
	lit := func() int {
		box := image.Rect(int(r.X), int(r.Y), int(r.X+r.W), int(r.Y+r.H))
		return bright(tt.Image(), box, 0, 0, 90)
	}
	was := lit()
	a.notify(third, nil, nil)
	tt.Frame()
	if !slices.Contains(tt.Texts(), first) && lit() < was/2 {
		t.Fatalf("first text dropped at the change frame; bright pixels %d to %d, texts %q", was, lit(), tt.Texts())
	}
}

// A notice changing while the keys drive shows its new words whole at once, the old ones gone, even while words
// from a change before were still crossing.
func TestNoticeChangedFromKeysShowsNewWordsAtOnce(t *testing.T) {
	a := &App{}
	tt := noticesTester(a)
	a.notify("MMMMMMMMMM", nil, nil)
	settle(tt)
	a.notify("HHHHHHHHHH", nil, nil)
	tt.Frame()
	tt.Advance(oneFrame)
	tt.Key(0, ui.KeyTab)
	if !a.kbd {
		t.Fatal("setup: keyboard did not take over")
	}
	a.notify("LLLLLLLLLL", nil, nil)
	tt.Frame()
	r, ok := tt.Find("LLLLLLLLLL")
	if !ok {
		t.Fatal("no new notice")
	}
	box := image.Rect(int(r.X), int(r.Y), int(r.X+r.W), int(r.Y+r.H))
	was := bright(tt.Image(), box, 0, 0, 155)
	old := tt.HasText("MMMMMMMMMM")
	tt.Advance(200 * time.Millisecond)
	end := bright(tt.Image(), box, 0, 0, 155)
	if old || was < end/2 {
		t.Fatalf("change from the keys left old text = %v; bright pixels in new label %d immediately, %d at rest", old, was, end)
	}
}

// A notice on its way up stops where it rests as less motion is turned on in the app, and stays there.
func TestNoticeRisingStopsUnderLessMotion(t *testing.T) {
	a := &App{}
	tt := noticesTester(a)
	a.notify("Rising", nil, nil)
	tt.Frame()
	tt.Advance(oneFrame)
	a.Reduce = true
	tt.Frame()
	r, ok := tt.Find("Rising")
	if !ok {
		t.Fatal("setup: notice not visible")
	}
	tt.Advance(time.Second)
	end, ok := tt.Find("Rising")
	if !ok {
		t.Fatal("setup: notice not visible at rest")
	}
	if r.Y != end.Y {
		t.Fatalf("notice kept rising with the app's less motion on: y %.0f to %.0f", r.Y, end.Y)
	}
}

// A notice on its way up stops where it rests as the keys take over, and stays there.
func TestNoticeRisingStopsAsKeysTakeOver(t *testing.T) {
	a := &App{}
	tt := noticesTester(a)
	a.notify("Short", nil, nil)
	tt.Frame()
	tt.Advance(oneFrame)
	tt.Key(0, ui.KeyTab)
	if !a.kbd {
		t.Fatal("setup: keyboard did not take over")
	}
	at, ok := tt.Find("Short")
	if !ok {
		t.Fatal("setup: notice not visible")
	}
	tt.Advance(time.Second)
	end, ok := tt.Find("Short")
	if !ok || at.Y != end.Y {
		t.Fatalf("notice kept rising after the keys took over: y %.0f to %.0f", at.Y, end.Y)
	}
}

// Under less motion a dialog and a notice come and go by fading alone, without a blur.
func TestLessMotionLayersDoNotBlur(t *testing.T) {
	a := &App{Reduce: true}
	ui.NewTester(func(c *ui.Context) {
		dialog, notice := a.tr(c, motion.Dialog()), a.tr(c, motion.Toast())
		if dialog.Enter.Blur != 0 || dialog.Exit.Blur != 0 || notice.Enter.Blur != 0 || notice.Exit.Blur != 0 {
			t.Fatalf("with Reduce true, dialog enters/exits with %.0f/%.0f DIP of blur, notice with %.0f/%.0f", dialog.Enter.Blur, dialog.Exit.Blur, notice.Enter.Blur, notice.Exit.Blur)
		}
	}, 320, 240)
}

// The AI switch changing to a model without efforts keeps the effort it showed where it stood, fading out as the
// pill closes over it, rather than dropping it in the change's frame.
func TestAgentSwitchEffortFadesWhenTakenAway(t *testing.T) {
	a := &App{}
	cur := agentPick{agent: directions.Claude, model: "opus", effort: "high"}
	const key = "fading-effort"
	effort := "· " + effortName(cur.effort)
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Row(c).Fill().AlignItems(ui.Start).Children(func() {
			a.agentSwitch(c, key, cur, func(agentPick) {})
		})
	}, 550, 150)
	settle(tt)
	if _, ok := tt.Find(effort); !ok {
		t.Fatalf("setup: effort %q absent in %q", effort, tt.Texts())
	}
	cur = agentPick{agent: directions.Codex, model: "Effortless model"}
	tt.Frame()
	if _, ok := tt.Find(effort); !ok {
		t.Fatalf("effort %q vanished on the change frame: %q", effort, tt.Texts())
	}
}

// A sidebar row's tip, left by the pointer, fades out where it last showed, while the row it was set by moves.
func TestTipFadesWhereItLastShowed(t *testing.T) {
	a := &App{}
	offset := float32(30)
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Fill().Background(theme.Window).Children(func() {
			row := ui.Box(c.Key("row")).Absolute().Left(34).Top(offset).Size(110, 28)
			row.Children(func() {
				b := ui.ButtonBase(c.Key("edge")).Size(27, 27).Label("Row action")
				a.tipAt(c, b, row, "Row detail", true)
			})
		})
	}, 400, 250)
	tt.Move(45, 44)
	tt.Advance(time.Second)
	before, ok := tt.Find("Row detail")
	if !ok {
		t.Fatal("setup: no row tip")
	}
	tt.Move(270, 210)
	offset += 44
	tt.Frame()
	tt.Advance(oneFrame)
	after, ok := tt.Find("Row detail")
	if !ok || before.Y != after.Y {
		t.Fatalf("outgoing row tip followed the moving row: y %.0f to %.0f, tip present = %v", before.Y, after.Y, ok)
	}
}

// conversationShown opens a direction whose conversation shows words, its sheet open and at rest, and returns where
// the words show.
func conversationShown(t *testing.T, reduce bool) (*App, *ui.Tester, image.Rectangle) {
	t.Helper()
	noClaude(t)
	a, _ := newTestApp(t)
	a.Reduce = reduce
	d, err := a.dirStore().New("Folding", nil, time.Now())
	must(t, err)
	d.Asked = conversationWords
	must(t, a.dirStore().Save(d))
	a.reloadDirs()
	tt := ui.NewTester(a.View, 980, 620)
	settle(tt)
	a.Press("dir:" + d.ID)
	a.foldSheet(false)
	settle(tt)
	r, ok := tt.Find(conversationWords)
	if !ok {
		t.Fatalf("setup: no conversation %q", conversationWords)
	}
	return a, tt, image.Rect(int(r.X), int(r.Y), int(r.X+r.W), int(r.Y+r.H))
}

const conversationWords = "Conversation visibility"

// The sheet's words, fading out as it folds, turn back from the opacity they show as it is opened again on the way.
func TestDirectionFoldTurnedBackKeepsWords(t *testing.T) {
	_, tt, box := conversationShown(t, false)
	lit := func() int { return bright(tt.Image(), box, 0, 0, 90) }
	full := lit()
	must(t, tt.Click(locales.DirectionFold()))
	tt.Advance(oneFrame)
	partial := lit()
	must(t, tt.Click(locales.DirectionUnfold()))
	reversed := lit()
	if full < 40 || partial < 10 {
		t.Fatalf("setup: conversation bright pixels at rest %d, while folding %d", full, partial)
	}
	if reversed < partial/2 {
		t.Fatalf("opening a fold on its way at the same clock time made the conversation go blank: bright pixels %d to %d (at rest %d)", partial, reversed, full)
	}
}

// Under less motion, folding the sheet by the pointer fades its words out where they are, the sheet open meanwhile;
// then it folds at once.
func TestLessMotionFoldFadesWordsBeforeFolding(t *testing.T) {
	_, tt, box := conversationShown(t, true)
	lit := func() int { return bright(tt.Image(), box, 0, 0, 90) }
	before := lit()
	must(t, tt.Click(locales.DirectionFold()))
	if n := lit(); n < before/2 {
		t.Fatalf("less motion folding removed the conversation in the click frame: bright pixels %d to %d", before, n)
	}
	settle(tt)
	if tt.HasText(conversationWords) {
		t.Fatal("less motion: the sheet did not fold once its words had faded")
	}
}

// centredTester builds a centred layer, the settings' sheet, that a button opens, over a page that hears the keys and
// the pointer, as the window does.
func centredTester(a *App) *ui.Tester {
	return ui.NewTester(func(c *ui.Context) {
		a.keysOrPointer(c)
		ui.Box(c).Fill().Background(theme.Window).ObserveInput(a.observe).Children(func() {
			b := ui.ButtonBase(c.Key("trigger")).Absolute().Left(36).Top(28).Size(44, 30).Label("Panel opener")
			if b.Clicked() {
				a.toggleSheet(b.LayoutBounds())
			}
		})
		a.centred(c, "sheet", &a.layers.sheet, motion.Dialog(), func(p ui.Element) {
			p.Size(340, 172).Center().Label("Panel")
		}, func() { ui.Text(c, "Panel content") })
	}, 780, 600)
}

// A layer closed while it grows, opened again on its way back into its button, turns from where its surface is.
func TestDialogReopenedOnItsWayBackTurnsWhereItIs(t *testing.T) {
	a := &App{}
	tt := centredTester(a)
	must(t, tt.Click("Panel opener"))
	tt.Advance(130 * time.Millisecond)
	tt.ClickAt(135, 320)
	tt.Advance(oneFrame)
	g := a.layers.grows["sheet"]
	if g == nil || !g.closing || g.at.X < 70 {
		t.Fatalf("setup: no moving surface on the way back: %+v", g)
	}
	before := g.at.X
	must(t, tt.Click("Panel opener"))
	g = a.layers.grows["sheet"]
	if g == nil {
		t.Fatal("setup: panel did not reopen")
	}
	if abs32(g.at.X-before) > 12 {
		t.Fatalf("reopen on the way back jumped from x %.1f to %.1f at the same clock time", before, g.at.X)
	}
}

// A layer the pointer opened, closed by Esc, is gone in the next frame, leaving no copy of its words.
func TestDialogClosedByEscLeavesNoCopy(t *testing.T) {
	a := &App{}
	tt := centredTester(a)
	must(t, tt.Click("Panel opener"))
	settle(tt)
	if !tt.HasText("Panel content") {
		t.Fatal("setup: no open panel")
	}
	r, _ := tt.Find("Panel content")
	box := image.Rect(int(r.X), int(r.Y), int(r.X+r.W), int(r.Y+r.H))
	tt.Key(0, ui.KeyEscape)
	tt.Advance(oneFrame)
	if n := bright(tt.Image(), box, 0, 0, 90); n > 10 {
		t.Fatalf("Esc closed the dialog, but %d bright panel-text pixels remain a frame later, open = %v", n, a.layers.sheet)
	}
}

// While a layer grows out of its button, the shade over the whole window takes the pointer's presses and closes it.
func TestDialogShadeTakesPressesWhileGrowing(t *testing.T) {
	a := &App{}
	tt := centredTester(a)
	must(t, tt.Click("Panel opener"))
	tt.Advance(130 * time.Millisecond)
	tt.ClickAt(760, 20)
	if a.layers.sheet {
		t.Fatal("pointer clicked the shaded top-right corner during growth; the dialog stayed open")
	}
}

// A layer closed by the pointer while it grows goes back into its button as one piece: its words stay on its surface,
// shrinking and fading with it, rather than leaving an empty surface to go back.
func TestDialogClosedWhileGrowingTakesItsWordsBack(t *testing.T) {
	a := &App{}
	tt := centredTester(a)
	must(t, tt.Click("Panel opener"))
	tt.Advance(130 * time.Millisecond)
	g := a.layers.grows["sheet"]
	if g == nil || g.home {
		t.Fatalf("setup: no surface on its way: %+v", g)
	}
	r := g.at
	surface := image.Rect(int(r.X), int(r.Y), int(r.X+r.W), int(r.Y+r.H))
	was := bright(tt.Image(), surface, 0, 0, 90)
	tt.ClickAt(135, 320)
	tt.Advance(oneFrame)
	if n := bright(tt.Image(), surface, 0, 0, 90); was < 20 || n < was/2 {
		t.Fatalf("closed while growing, the surface went back without its words: bright pixels on it %d to %d", was, n)
	}
}

// A press on the 方向 tab's preview opens the direction it began on or nothing: J showing another before the release
// does not open that one.
func TestDirectionPreviewPressOpensOnlyItsOwn(t *testing.T) {
	noClaude(t)
	a, _ := newTestApp(t)
	now := time.Now()
	second, err := a.dirStore().New("Second card", nil, now)
	must(t, err)
	first, err := a.dirStore().New("First card", nil, now.Add(time.Minute))
	must(t, err)
	a.reloadDirs()
	tt := ui.NewTester(a.View, 1280, 850)
	settle(tt)
	tt.Key(ui.Cmd, ui.Key4)
	settle(tt)
	going, _ := a.dirGroups()
	if len(going) != 2 || going[0].ID != first.ID {
		t.Fatal("setup: first card was not the first preview")
	}
	tt.Press(850, 200)
	tt.Key(0, ui.KeyJ)
	if a.dirs.peek != second.ID {
		t.Fatalf("setup: J did not select the second card: %q", a.dirs.peek)
	}
	tt.Release(850, 200)
	tt.Frame()
	if a.page == (page{"direction", second.ID}) {
		t.Fatal("release over the replacement opened Second card after the press began on First card")
	}
}
