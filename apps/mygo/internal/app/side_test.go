package app

import (
	"image"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"trie/internal/locales"
	"trie/internal/motion"
	"trie/internal/reading"
)

// sideButtonOf is the sidebar's button, named for what it does: 收起侧栏, or 展开侧栏 folded.
func sideButtonOf(t *testing.T, tt *ui.Tester, folded bool) ui.AccessInfo {
	t.Helper()
	name := locales.SidebarCollapse()
	if folded {
		name = locales.SidebarExpand()
	}
	b, ok := tt.AccessByRole(ui.RoleButton, name)
	if !ok {
		t.Fatalf("no button %q", name)
	}
	return b
}

// sideRead reports whether screen readers find the sidebar.
func sideRead(tt *ui.Tester) bool {
	_, ok := tt.AccessByRole(ui.RoleNavigation, locales.SidebarRegion())
	return ok
}

// The sidebar's button, right of the traffic lights, folds the sidebar away by the pointer: it goes off to the left on
// the follow spring as the content area widens with it, the button staying where it is, and the app keeps it so. ⌃⌘S
// brings it back at once, held only once; the app opens again as it was left.
func TestSideFoldButtonAndKeys(t *testing.T) {
	a, store := newTestApp(t)
	tt := ui.NewTester(a.View, 1280, 850)
	// Where the traffic lights end, the window tells; the line through their middle is the window's own (main.go).
	lights := ui.TitleBar{Height: 44, Left: 70, Bottom: 30}
	tt.SetTitleBar(lights)
	settle(tt)
	open := sideButtonOf(t, tt, false)
	if want := (ui.Rect{X: 70 + sideGap, Y: bandMid - 12, W: 24, H: 24}); open.Bounds != want {
		t.Errorf("the button stands at %v, not 12 right of the traffic lights on their middle line, %v", open.Bounds, want)
	}
	if a.area.X != sideW || a.area.W != 1280-sideW {
		t.Fatalf("the content area is %v beside the sidebar", a.area)
	}

	// The window's drag strip leaves the button to the pointer from two frames after it was first laid out (control).
	tt.Frame()
	tt.Frame()
	must(t, tt.Click(locales.SidebarCollapse()))
	tt.Advance(60 * time.Millisecond)
	if r := a.side.room; r <= 1 || r >= sideW-1 || a.side.x != r-sideW {
		t.Errorf("60 ms into folding, the content area starts at %v and the sidebar at %v: not on its way, the sidebar's edge on it", r, a.side.x)
	}
	settle(tt)
	if a.area.X != 0 || a.area.W != 1280 {
		t.Fatalf("folded, the content area is %v, not the window's width", a.area)
	}
	if b := sideButtonOf(t, tt, true); b.Bounds != open.Bounds {
		t.Errorf("folded, the button moved from %v to %v", open.Bounds, b.Bounds)
	}
	if sideRead(tt) {
		t.Error("folded, screen readers still find the sidebar")
	}
	if !readPrefs(a.opt.DataDir).SideHidden {
		t.Error("folded, the prefs do not keep it")
	}

	// From the keys it comes back at once, the key held doing it once.
	tt.Key(ui.Ctrl|ui.Cmd, ui.KeyS)
	tt.KeyRepeat(ui.Ctrl|ui.Cmd, ui.KeyS)
	tt.Frame()
	if a.side.room != sideW || a.side.x != 0 {
		t.Fatalf("after ⌃⌘S the content area starts at %v and the sidebar at %v, not at once where they rest", a.side.room, a.side.x)
	}
	tt.Frame()
	if a.area.X != sideW || !sideRead(tt) || readPrefs(a.opt.DataDir).SideHidden {
		t.Fatalf("after ⌃⌘S, the content area is %v; the sidebar read %v; kept folded %v", a.area, sideRead(tt), readPrefs(a.opt.DataDir).SideHidden)
	}
	tt.Key(ui.Ctrl|ui.Cmd, ui.KeyS)
	settle(tt)

	// The app opened again on the same library comes folded; in full screen, where the traffic lights hide and the window
	// tells none, the button stands 12 in from its edge.
	b, err := New(Options{DataDir: a.opt.DataDir, Store: store, Reading: reading.New(store, offline, reading.Worker), Sync: true,
		Thumbs: a.opt.Thumbs})
	must(t, err)
	tt2 := ui.NewTester(b.View, 1280, 850)
	settle(tt2)
	if b.area.X != 0 || sideRead(tt2) {
		t.Errorf("opened again, the content area is %v and the sidebar read %v: not folded as it was left", b.area, sideRead(tt2))
	}
	if r := sideButtonOf(t, tt2, true).Bounds; r.X != sideGap || r.Y != bandMid-12 {
		t.Errorf("in full screen the button stands at %v, not 12 in from the window's edge on the line %d down", r, bandMid)
	}
}

// Folded, the top bands of the pages keep clear of the button: nothing they hold reaches under it, and what they start
// with stands 12 past it, on 首页, an author's page, the reader and a direction; under the band, the page starts at the
// window's left edge. On a direction both the sidebar and the conversation folded, the board is as wide as it gets.
func TestSideBandsClear(t *testing.T) {
	noClaude(t)
	a, _ := newTestApp(t)
	d := drawnDirection(t, a, "设置页", time.Now(), 1)
	a.reloadDirs()
	a.dirs.fold = dirFold{set: true} // its conversation open
	a.prefs.SideHidden = true
	tt := ui.NewTester(a.View, 1280, 850)
	settle(tt)
	btn := sideButtonOf(t, tt, true).Bounds
	clear := btn.X + btn.W + sideGap
	// under reports what the page shows in its top band reaching under the button.
	under := func(page string) {
		t.Helper()
		for _, n := range tt.AccessAll() {
			r := n.Bounds
			if r == btn || r.W < 4 || r.H < 4 || r.Y+r.H > sideTop+1 {
				continue
			}
			if r.X < btn.X+btn.W {
				t.Errorf("%s: %v %q at %v reaches under the button at %v", page, n.Role, n.Name, r, btn)
			}
		}
	}
	// starts checks that what a band starts with stands at least 12 past the button; reach is how far its box reaches
	// left of where its band's contents start (a way back's glyph keeps the column's edge).
	starts := func(page string, n ui.AccessInfo, ok bool, reach float32) {
		t.Helper()
		if !ok {
			t.Fatalf("%s: the band's first control is not there", page)
		}
		if x := n.Bounds.X + reach; x < clear {
			t.Errorf("%s: the band starts at %v, not 12 past the button (%v)", page, x, clear)
		}
	}

	status, ok := tt.AccessByRole(ui.RoleStatus, "")
	under("首页")
	starts("首页", status, ok && status.Bounds.Y < sideTop, 0)

	a.Press("author:innei")
	settle(tt)
	under("an author's page")
	back, ok := tt.AccessByRole(ui.RoleButton, locales.TabHome())
	starts("an author's page", back, ok, 8)

	l := a.list("innei")
	a.Press("open:" + a.shown(a.writer("innei"), l.query)[0].ID)
	settle(tt)
	under("the reader")
	bar, ok := tt.AccessByRole(ui.RoleToolbar, locales.ReaderToolbar())
	starts("the reader", bar, ok, 0)

	a.Press("dir:" + d.ID)
	settle(tt)
	under("a direction")
	fold, ok := tt.AccessByRole(ui.RoleButton, locales.DirectionFold())
	starts("a direction", fold, ok, 0)
	composer, ok := tt.Access(locales.DirectionComposer())
	if !ok || composer.Bounds.X != sheetIn {
		t.Errorf("folded, the conversation's composer stands at %v, not %v from the window's edge", composer.Bounds.X, sheetIn)
	}
	// ⌘\ folds the conversation as ever: the board as wide as it gets.
	must(t, tt.Click(locales.DirectionComposer()))
	tt.Key(ui.Cmd, ui.KeyBackslash)
	settle(tt)
	if !a.sheetFolded(d.ID) {
		t.Fatal("folded away, the sidebar keeps ⌘\\ from folding the conversation")
	}
	if w, most := boardRect(ui.Rect{W: a.area.W}, a.sheetRest(d.ID)).W, float32(1280-spineW-cardCorner); w != most {
		t.Errorf("both folded, the board is %v wide, not %v", w, most)
	}
	under("a direction, its conversation folded")
	unfold, ok := tt.AccessByRole(ui.RoleButton, locales.DirectionUnfold())
	starts("a direction, its conversation folded", unfold, ok, 0)
}

// Folded, the pointer come from outside the window onto its left edge under the top band slides the sidebar out once it
// has rested there SideRest: over the page, which does not move. Within 24 right of it the pointer keeps it out; further,
// it slides back SideLeave later, unless the pointer comes back first. Above the top band the edge does nothing, nor
// does the pointer resting on it as the sidebar went.
func TestSidePeek(t *testing.T) {
	a, _ := newTestApp(t)
	a.prefs.SideHidden = true
	tt := ui.NewTester(a.View, 1280, 850)
	settle(tt)
	area := a.area
	tt.Move(2, 30) // the top band's
	tt.Advance(time.Second)
	if a.side.out {
		t.Fatal("the edge above the top band slid the sidebar out")
	}
	tt.Move(-40, 400)
	tt.Move(2, 400)
	tt.Advance(motion.SideRest - 30*time.Millisecond)
	if a.side.out || a.side.x > 0.5-sideW {
		t.Fatalf("%v on the edge, the sidebar is out already, at %v", motion.SideRest-30*time.Millisecond, a.side.x)
	}
	tt.Advance(60 * time.Millisecond)
	if !a.side.out {
		t.Fatalf("%v on the edge, the sidebar did not slide out", motion.SideRest+30*time.Millisecond)
	}
	tt.Advance(60 * time.Millisecond)
	if x := a.side.x; x <= 0.5-sideW || x >= -0.5 {
		t.Errorf("60 ms on, the sidebar stands at %v, not on its way", x)
	}
	settle(tt)
	if a.side.x != 0 || a.area != area || a.side.room != 0 {
		t.Fatalf("slid out, the sidebar stands at %v and the content area is %v, not %v as it was", a.side.x, a.area, area)
	}
	if !sideRead(tt) {
		t.Error("slid out, screen readers do not find the sidebar")
	}

	tt.Move(sideW+sideAway-2, 400)
	tt.Advance(time.Second)
	if !a.side.out {
		t.Fatal("the pointer within 24 of the sidebar slid it back")
	}
	tt.Move(sideW+sideAway+20, 400)
	tt.Advance(motion.SideLeave - 40*time.Millisecond)
	tt.Move(100, 400)
	tt.Advance(time.Second)
	if !a.side.out {
		t.Fatal("the pointer gone off the sidebar and back before SideLeave slid it back")
	}
	tt.Move(700, 400)
	tt.Advance(motion.SideLeave - 40*time.Millisecond)
	if !a.side.out {
		t.Fatalf("%v after the pointer went off it, the sidebar slid back already", motion.SideLeave-40*time.Millisecond)
	}
	tt.Advance(60 * time.Millisecond)
	if a.side.out {
		t.Fatalf("%v after the pointer went off it, the sidebar is still out", motion.SideLeave+20*time.Millisecond)
	}
	settle(tt)
	if a.side.x > 0.5-sideW || sideRead(tt) || a.area != area {
		t.Fatalf("slid back, the sidebar stands at %v (read %v), the content area %v", a.side.x, sideRead(tt), a.area)
	}

	// Folded by the keys with the pointer resting on the edge, nothing slides out until it comes there anew.
	tt.Key(ui.Ctrl|ui.Cmd, ui.KeyS)
	settle(tt)
	tt.Move(2, 400)
	settle(tt)
	tt.Key(ui.Ctrl|ui.Cmd, ui.KeyS)
	settle(tt)
	if a.side.out {
		t.Fatal("folded with the pointer on the edge, the sidebar slid out at once")
	}
	tt.Move(40, 400)
	tt.Move(1, 400)
	settle(tt)
	if !a.side.out {
		t.Fatal("the pointer come back onto the edge does not slide the sidebar out")
	}
}

// peekSide has the pointer slide the sidebar folded away out, and rest on it.
func peekSide(t *testing.T, a *App, tt *ui.Tester) {
	t.Helper()
	tt.Move(-40, 400)
	tt.Move(1, 400)
	settle(tt)
	if !a.side.out {
		t.Fatal("the edge did not slide the sidebar out")
	}
	tt.Move(120, 400)
	tt.Frame()
}

// Slid out, a tab chosen in it changes the page as ever, and the sidebar slides back once the page has crossed; the
// pointer still on it, it does not come out again.
func TestSidePeekPageChanged(t *testing.T) {
	a, _ := newTestApp(t)
	a.prefs.SideHidden = true
	tt := ui.NewTester(a.View, 1280, 850)
	settle(tt)
	peekSide(t, a, tt)
	tab, ok := tt.AccessByRole(ui.RoleButton, locales.TabFavorites())
	if !ok {
		t.Fatal("no 收藏 tab on the sidebar slid out")
	}
	tt.ClickAt(tab.Bounds.X+tab.Bounds.W/2, tab.Bounds.Y+tab.Bounds.H/2)
	tt.Advance(motion.CarryFor - 100*time.Millisecond)
	if a.page.kind != "favorites" || !a.side.out {
		t.Fatalf("crossing to %q, the sidebar went back (%v) before the page crossed", a.page.kind, !a.side.out)
	}
	tt.Advance(150 * time.Millisecond)
	if a.side.out {
		t.Fatal("the page crossed, the sidebar stays out")
	}
	settle(tt)
	if a.side.out || a.side.x > 0.5-sideW {
		t.Errorf("the pointer resting where the sidebar was, it stands at %v", a.side.x)
	}
}

// Slid out, the sidebar stays while the keyboard's focus is in it, the pointer gone; a press elsewhere lets it go.
func TestSidePeekHeldByKeys(t *testing.T) {
	a, _ := newTestApp(t)
	a.prefs.SideHidden = true
	tt := ui.NewTester(a.View, 1280, 850)
	settle(tt)
	peekSide(t, a, tt)
	for range 8 {
		if tt.Focused(locales.TabHome()) {
			break
		}
		tt.Key(0, ui.KeyTab)
		tt.Frame()
	}
	if !tt.Focused(locales.TabHome()) {
		t.Fatal("Tab does not reach the sidebar slid out")
	}
	tt.Move(800, 400)
	tt.Advance(time.Second)
	if !a.side.out {
		t.Fatal("the keyboard's focus in it, the sidebar slid back as the pointer went")
	}
	tt.ClickAt(800, 600)
	tt.Advance(motion.SideLeave + 50*time.Millisecond)
	if a.side.out {
		t.Error("pressed elsewhere, the pointer gone, the sidebar stays out")
	}
}

// Under less motion the sidebar folds and unfolds at once, and slid out it fades in and out where it stands.
func TestSideLessMotion(t *testing.T) {
	a, _ := newTestApp(t)
	a.Reduce = true
	tt := ui.NewTester(a.View, 1280, 850)
	settle(tt)
	tt.Frame() // the drag strip leaves the button's room from the frame after the one that laid it out (dragStrip)
	tt.Frame()
	must(t, tt.Click(locales.SidebarCollapse()))
	tt.Frame()
	if a.side.room != 0 || a.side.x > 0.5-sideW {
		t.Fatalf("under less motion, folding, the content area starts at %v and the sidebar at %v: not at once", a.side.room, a.side.x)
	}
	tt.Move(-40, 400)
	tt.Move(1, 400)
	tt.Advance(motion.SideRest + 20*time.Millisecond)
	tt.Advance(60 * time.Millisecond)
	if !a.side.out || a.side.x != 0 || a.side.shows <= 0 || a.side.shows >= 1 {
		t.Fatalf("under less motion, sliding out, the sidebar stands at %v showing %v: not fading in where it rests", a.side.x, a.side.shows)
	}
	settle(tt)
	if a.side.shows != 1 {
		t.Fatalf("under less motion, slid out, the sidebar shows %v", a.side.shows)
	}
	tt.Move(800, 400)
	tt.Advance(motion.SideLeave + 20*time.Millisecond)
	tt.Advance(40 * time.Millisecond)
	if a.side.out || a.side.x != 0 || a.side.shows <= 0 || a.side.shows >= 1 {
		t.Fatalf("under less motion, going back, the sidebar stands at %v showing %v: not fading out where it rests", a.side.x, a.side.shows)
	}
	settle(tt)
	if a.side.x > 0.5-sideW || sideRead(tt) {
		t.Errorf("under less motion, gone back, the sidebar stands at %v, read %v", a.side.x, sideRead(tt))
	}
}

// Folding the sidebar away or bringing it back, the board's page keeps one width, its card's beside the folded sheet
// with the sidebar folded away: at rest, what of it lies past the card's left edge takes in the sidebar's room as it
// takes in the sheet's. The board's still, held over the card as the sidebar moves, gives way to the page only once the
// sidebar rests.
func TestSideKeepsBoardPage(t *testing.T) {
	a := &App{opt: Options{DataDir: t.TempDir()}}
	d, err := a.dirStore().New("Board", nil, time.Now())
	must(t, err)
	const win, h = 1280, 798
	page := float32(-1)
	for _, side := range []float32{sideW, 90, 0} { // shown, on its way, folded away
		a.area, a.prefs.SideHidden = ui.Rect{X: side, W: win - side, H: h}, side < sideW
		room := ui.Rect{W: a.area.W, H: h}
		if p := boardPageW(a.boardRoom(room)); page < 0 {
			page = p
		} else if p != page {
			t.Errorf("the sidebar's room %g, the page is %g wide, not %g", side, p, page)
		}
		if side == 0 || side == sideW {
			if got := boardRect(room, a.sheetRest(d.ID)).W + a.restCut(d.ID); got != page {
				t.Errorf("the sidebar's room %g at rest, the card and the cut are %g wide, not the page's %g", side, got, page)
			}
		}
	}
	rest, cut := a.sheetRest(d.ID), a.restCut(d.ID)
	a.dirs.cut, a.dirs.told, a.dirs.heard = cut, 1, 1
	a.dirs.hide, a.dirs.held = time.Now(), ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 1, 1)))
	a.side.moving = true
	tt := ui.NewTester(func(c *ui.Context) { a.boardShows(c, cut, rest, rest) }, 10, 10)
	tt.Frame()
	if !a.dirs.letGo.IsZero() {
		t.Error("the still gave way to the page while the sidebar moved")
	}
	a.side.moving = false
	tt.Frame()
	if a.dirs.letGo.IsZero() {
		t.Error("the sidebar at rest, the still held on")
	}
}

// The menu bar's item folds the sidebar away and brings it back as its button does: chosen by the pointer, on the
// follow spring; by ⌃⌘S, which the menu takes before the window, at once, and held down, the menu choosing it again
// and again, only once until ⌃⌘ are let go. Each time it names what it does next (SideChanged).
func TestSideMenuItem(t *testing.T) {
	a, _ := newTestApp(t)
	named := 0
	a.opt.SideChanged = func() { named++ }
	tt := ui.NewTester(a.View, 1280, 850)
	settle(tt)
	a.FoldSidebar(false, false)
	tt.Frame()
	tt.Advance(60 * time.Millisecond)
	if r := a.side.room; !a.prefs.SideHidden || r <= 1 || r >= sideW-1 {
		t.Fatalf("chosen by the pointer, the sidebar is folded %v, the content area starting at %v: not on its way", a.prefs.SideHidden, r)
	}
	settle(tt)
	tt.HoldModifiers(ui.Ctrl | ui.Cmd)
	a.FoldSidebar(true, false)
	tt.Frame()
	if a.prefs.SideHidden || a.side.room != sideW {
		t.Fatalf("by ⌃⌘S, the sidebar is folded %v, the content area starting at %v: not back at once", a.prefs.SideHidden, a.side.room)
	}
	for range 3 { // the keys held, repeating
		a.FoldSidebar(true, true)
		tt.Frame()
		tt.Advance(40 * time.Millisecond)
	}
	if a.prefs.SideHidden {
		t.Fatal("⌃⌘S held down folded the sidebar again")
	}
	tt.CodeUp(ui.Ctrl|ui.Cmd, ui.CodeKeyS)
	a.FoldSidebar(true, false)
	tt.Frame()
	if !a.prefs.SideHidden || a.side.room != 0 {
		t.Fatalf("⌃⌘S pressed again, the sidebar is folded %v, the content area starting at %v", a.prefs.SideHidden, a.side.room)
	}
	if named != 3 {
		t.Errorf("the item was named anew %d times, not 3", named)
	}
}

// Explore takes its measures from the content area's width in the frame it builds, the window less the sidebar's room
// then: the sidebar gone at once, from the keys, the page is laid out for the whole window in that very frame, not for
// the width the frame before laid the content area out at.
func TestSideExploreAtOnce(t *testing.T) {
	a := &App{opt: Options{DataDir: t.TempDir()}, ex: newExploreState()}
	a.area = ui.Rect{X: sideW, W: 1280 - sideW, H: 850}
	var g exGeometry
	tt := ui.NewTester(func(c *ui.Context) { g = a.exGeometry(c) }, 1280, 850)
	tt.Frame()
	if want := float32(1280 - 2*exPad); g.cw != want {
		t.Errorf("with the sidebar's room gone in this frame, Explore is laid out %v wide, not %v", g.cw, want)
	}
}
