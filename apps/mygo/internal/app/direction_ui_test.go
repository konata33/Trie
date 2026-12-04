package app

import (
	"encoding/json"
	"fmt"
	"image"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"

	"trie/internal/directions"
	"trie/internal/locales"
	"trie/internal/motion"
	"trie/internal/reader"
	"trie/internal/theme"
)

// drawnDirection is a direction named name, changed last at at, with rounds rounds drawn a minute apart, the last at at
// and on its board: first asked in words other than its name, which its sheet opens with.
func drawnDirection(t *testing.T, a *App, name string, at time.Time, rounds int) *directions.Direction {
	t.Helper()
	d, err := a.dirStore().New(name, nil, at)
	if err != nil {
		t.Fatal(err)
	}
	d.Asked, d.Updated, d.Rounds, d.Shown = "照这个风格做一个"+name, at, rounds, rounds
	for n := 1; n <= rounds; n++ {
		d.Notes = append(d.Notes, directions.Note{Round: n, Words: fmt.Sprintf("再改一处 %d", n), At: at.Add(time.Duration(n-rounds) * time.Minute)})
	}
	if err := a.dirStore().Save(d); err != nil {
		t.Fatal(err)
	}
	return d
}

// Reached by Tab, a row of the index has the board beside it show its direction; the pointer moved onto another row
// then has it show that one, the focus ring left on the first not taking the board back.
func TestDirectionsIndexPointerAfterKeys(t *testing.T) {
	noClaude(t)
	a, _ := newTestApp(t)
	now := time.Now()
	first := drawnDirection(t, a, "设置页", now, 1)
	second := drawnDirection(t, a, "落地页首屏", now.Add(-time.Hour), 1)
	a.reloadDirs()
	tt := ui.NewTester(a.View, 1280, 850)
	settle(tt)
	tt.Key(ui.Cmd, ui.Key4)
	settle(tt)
	for range 40 {
		if tt.Focused(second.Name) {
			break
		}
		tt.Key(0, ui.KeyTab)
		tt.Frame()
	}
	if !tt.Focused(second.Name) || a.dirs.peek != second.ID {
		t.Fatalf("Tab: focused %v, shown %q", tt.Focused(second.Name), a.dirs.peek)
	}
	r, ok := tt.Find(first.Name)
	if !ok {
		t.Fatalf("no row for %q", first.Name)
	}
	tt.Move(r.X+r.W/2, r.Y+r.H/2)
	settle(tt)
	if a.dirs.peek != first.ID {
		t.Errorf("pointed at, %q is not shown: shown %q", first.Name, a.dirs.peek)
	}
}

// The index's rows, the references under the board beside it and the rounds on a direction's sheet are buttons, each
// in an item of its list: a round the board does not show has the button that shows it.
func TestDirectionListsHoldButtons(t *testing.T) {
	noClaude(t)
	a, _ := newTestApp(t)
	ref := ""
	for _, art := range a.lib.Articles {
		if art.Title == lobeTitle {
			ref = art.ID
		}
	}
	if ref == "" {
		t.Fatalf("no %q in the library", lobeTitle)
	}
	d := drawnDirection(t, a, "设置页", time.Now(), 2)
	d.Refs = []directions.Ref{refOf(ref)}
	if err := a.dirStore().Save(d); err != nil {
		t.Fatal(err)
	}
	a.reloadDirs()
	a.dirs.fold = dirFold{set: true} // open
	tt := ui.NewTester(a.View, 1280, 850)
	settle(tt)
	tt.Key(ui.Cmd, ui.Key4)
	settle(tt)
	items := func() (n int) {
		for _, node := range tt.AccessAll() {
			if node.Role == ui.RoleListItem {
				n++
			}
		}
		return n
	}
	for _, name := range []string{d.Name, locales.DirectionOpenRef(lobeTitle)} {
		if _, ok := tt.AccessByRole(ui.RoleButton, name); !ok {
			t.Errorf("on the 方向 tab, no button %q", name)
		}
	}
	if n := items(); n < 2 {
		t.Errorf("on the 方向 tab, %d list items, not one for the row and one for the reference", n)
	}
	a.Press("dir:" + d.ID)
	settle(tt)
	if _, ok := tt.AccessByRole(ui.RoleButton, locales.DirectionShowVersionAt(ago(d.Notes[0].At))); !ok {
		t.Error("on the sheet, no button for round 1, which the board does not show")
	}
	if n := items(); n < 3 {
		t.Errorf("on the sheet, %d list items, not one for the reference and one a round", n)
	}
}

// Folded, a sheet with more rounds than the room holds scrolls its spine, the newest round in view as it shows and as
// a round comes.
func TestDirectionSpineScrolls(t *testing.T) {
	noClaude(t)
	a, _ := newTestApp(t)
	d := drawnDirection(t, a, "设置页", time.Now().Add(-time.Minute), 30) // a minute before the one to come
	a.reloadDirs()
	a.dirs.fold = dirFold{set: true, on: true}
	const tall = 600
	tt := ui.NewTester(a.View, 1280, tall)
	settle(tt)
	a.Press("dir:" + d.ID)
	settle(tt)
	inView := func(round int) {
		t.Helper()
		foot := float32(tall - sheetIn) // the spine's foot, inside its padding: what scrolls is laid out past it
		tick, ok := tt.AccessByRole(ui.RoleButton, locales.DirectionShowVersionAt(ago(d.Notes[round-1].At)))
		if b := tick.Bounds; !ok || b.H < 20 || b.Y+b.H > foot+0.5 {
			t.Errorf("round %d's tick is not in view, above %v: %+v (%v)", round, foot, b, ok)
		}
	}
	inView(30)
	d.Rounds, d.Shown = 31, 31
	d.Notes = append(d.Notes, directions.Note{Round: 31, Words: "再紧凑一点", At: time.Now()})
	if err := a.dirStore().Save(d); err != nil {
		t.Fatal(err)
	}
	a.reloadDirs()
	settle(tt)
	inView(31)
}

// Folded by the pointer, the sheet keeps what it holds where it was laid out while the paper narrows over it to the
// spine, its writing scrolled in it as it was; at rest, the spine alone. After a key it is the spine at once; under less
// motion what it holds fades out where it is, then it is the spine at once.
func TestDirectionFoldCovers(t *testing.T) {
	noClaude(t)
	a, _ := newTestApp(t)
	d := drawnDirection(t, a, "设置页", time.Now(), 30) // more than the room holds: the writing scrolls
	a.reloadDirs()
	a.dirs.fold = dirFold{set: true} // open
	tt := ui.NewTester(a.View, 1280, 850)
	settle(tt)
	a.Press("dir:" + d.ID)
	settle(tt)
	words, ok := accessText(tt, d.Asked)
	field, ok2 := tt.Access(locales.DirectionComposer())
	if !ok || !ok2 {
		t.Fatalf("no %q (%v) or no composer (%v) on the sheet", d.Asked, ok, ok2)
	}
	must(t, tt.Click(locales.DirectionFold()))
	tt.Advance(60 * time.Millisecond)
	mid, said := accessText(tt, d.Asked)
	midField, laid := tt.Access(locales.DirectionComposer())
	if !said || !laid {
		t.Fatalf("folding, the sheet went blank: its words %v, its composer %v", said, laid)
	}
	if mid.X != words.X || mid.Y != words.Y || midField.Bounds.X != field.Bounds.X || midField.Bounds.Y != field.Bounds.Y {
		t.Errorf("folding, the words moved from %+v to %+v, the composer from %+v to %+v", words, mid, field.Bounds, midField.Bounds)
	}
	if _, ok := tt.Find(locales.DirectionUnfold()); !ok {
		t.Error("folding, no spine")
	}
	settle(tt)
	if _, ok := tt.Access(locales.DirectionComposer()); ok || !a.sheetFolded(d.ID) {
		t.Fatalf("folded, the sheet's content stays: folded %v", a.sheetFolded(d.ID))
	}
	for _, how := range []string{"keys", "still"} {
		must(t, tt.Click(locales.DirectionUnfold()))
		settle(tt)
		if _, ok := tt.Access(locales.DirectionComposer()); !ok {
			t.Fatalf("%s: unfolded, no composer", how)
		}
		if how == "keys" {
			must(t, tt.Click(locales.DirectionComposer())) // the app knows a key by the focus it goes to
			tt.Key(ui.Cmd, ui.KeyBackslash)
		} else {
			a.Reduce = true
			must(t, tt.Click(locales.DirectionFold()))
			tt.Frame()
			if _, ok := tt.Access(locales.DirectionComposer()); !ok {
				t.Error("still: the sheet's content went at once, rather than fading where it is")
			}
			settle(tt)
		}
		tt.Frame()
		if _, ok := tt.Access(locales.DirectionComposer()); ok {
			t.Errorf("%s: the sheet's content stays as it folds", how)
		}
	}
}

// The direction 新建方向 just started has its sheet open, though the reader left sheets folded; once they fold it, it
// stays folded.
func TestDirectionNewSheetOpen(t *testing.T) {
	noClaude(t)
	a, _ := newTestApp(t)
	d := drawnDirection(t, a, "设置页", time.Now(), 1)
	a.reloadDirs()
	a.dirs.fold = dirFold{set: true, on: true} // the sheets left folded
	a.dirs.openFor = d.ID                      // as startDirection leaves it
	tt := ui.NewTester(a.View, 1280, 850)
	settle(tt)
	a.Press("dir:" + d.ID)
	settle(tt)
	if a.noting(d.ID) != "" {
		t.Fatalf("a note keeps the sheet open: %q", a.noting(d.ID))
	}
	if _, ok := tt.Find(locales.DirectionFold()); a.sheetFolded(d.ID) || !ok {
		t.Fatalf("the new direction's sheet comes folded (%v), or without the way to fold it (%v)", a.sheetFolded(d.ID), ok)
	}
	must(t, tt.Click(locales.DirectionFold()))
	settle(tt)
	if _, ok := tt.Find(locales.DirectionUnfold()); !a.sheetFolded(d.ID) || !ok || a.dirs.openFor != "" {
		t.Errorf("folded, the sheet is open (%v), or has no way to unfold (%v); open for %q", !a.sheetFolded(d.ID), ok, a.dirs.openFor)
	}
}

// Enter on the 方向 tab, no row having the focus, opens the direction its board shows.
func TestDirectionsEnterOpensShown(t *testing.T) {
	noClaude(t)
	a, _ := newTestApp(t)
	now := time.Now()
	drawnDirection(t, a, "设置页", now, 1)
	pointed := drawnDirection(t, a, "落地页首屏", now.Add(-time.Hour), 1)
	a.reloadDirs()
	tt := ui.NewTester(a.View, 1280, 850)
	settle(tt)
	tt.Key(ui.Cmd, ui.Key4)
	settle(tt)
	r, ok := tt.Find(pointed.Name)
	if !ok {
		t.Fatalf("no row for %q", pointed.Name)
	}
	tt.Move(r.X+r.W/2, r.Y+r.H/2)
	settle(tt)
	if a.dirs.peek != pointed.ID || tt.Focused(pointed.Name) {
		t.Fatalf("pointed at: shown %q, focused %v", a.dirs.peek, tt.Focused(pointed.Name))
	}
	tt.Key(0, ui.KeyEnter)
	settle(tt)
	if a.page != (page{kind: "direction", id: pointed.ID}) {
		t.Errorf("Enter went to %+v", a.page)
	}
}

// Beside the index, a direction whose round did not finish says so, without numbering it or the round shown.
func TestDirectionsCutRound(t *testing.T) {
	noClaude(t)
	a, _ := newTestApp(t)
	d := drawnDirection(t, a, "设置页", time.Now(), 2)
	d.Shown, d.Cut = 1, time.Now().Add(-time.Minute)
	if err := a.dirStore().Save(d); err != nil {
		t.Fatal(err)
	}
	a.reloadDirs()
	tt := ui.NewTester(a.View, 1280, 850)
	settle(tt)
	tt.Key(ui.Cmd, ui.Key4)
	settle(tt)
	if !tt.HasText(locales.DirectionsUnfinished()) || roundNumbers(tt) != "" {
		t.Errorf("the round cut is not said so, or numbered: %q", tt.Texts())
	}
}

// roundNumber is a round's number as the pages used to write it.
var roundNumber = regexp.MustCompile(`第\s*\d+\s*轮|\bRound \d+`)

// roundNumbers is the first of tt's words that numbers a round; "" for none.
func roundNumbers(tt *ui.Tester) string {
	for _, s := range tt.Texts() {
		if m := roundNumber.FindString(s); m != "" {
			return s
		}
	}
	return ""
}

// showsInk tells whether anything is drawn in r, in tt's last frame, brighter than the sheet under it: text shows there.
func showsInk(tt *ui.Tester, r ui.Rect, scale float32) bool {
	img := tt.Image()
	for y := int(r.Y * scale); y < int((r.Y+r.H)*scale); y++ {
		for x := int(r.X * scale); x < int((r.X+r.W)*scale); x++ {
			if c := img.RGBAAt(x, y); c.R > 0x60 || c.G > 0x60 {
				return true
			}
		}
	}
	return false
}

// A reply the board does not show has, at the end of its last line, the way to show it on the board, named for when it
// was drawn: hidden until the reply is pointed at or the keys reach it. The reply the board shows has none. Chosen, it
// puts its round on the board, and the reply now shown loses it while the one left gains it.
func TestDirectionShowVersion(t *testing.T) {
	noClaude(t)
	a, _ := newTestApp(t)
	d := drawnDirection(t, a, "设置页", time.Now(), 3)
	folder := a.dirStore().Folder(d.ID)
	for n := 1; n <= 3; n++ { // each round's board, kept
		board := directions.BoardFolder(folder)
		must(t, os.MkdirAll(board, 0o755))
		must(t, os.WriteFile(filepath.Join(board, "canvas.json"), []byte(fmt.Sprint(n)), 0o644))
		must(t, directions.KeepRound(folder, n))
		d.Notes[n-1].Said = fmt.Sprintf("改好了第 %d 处。", n)
	}
	must(t, a.dirStore().Save(d))
	a.reloadDirs()
	a.dirs.fold = dirFold{set: true} // open
	tt := ui.NewTester(a.View, 1280, 850)
	settle(tt)
	a.Press("dir:" + d.ID)
	settle(tt)
	tt.Move(1270, 840)
	settle(tt)
	show := func(n int) (ui.AccessInfo, bool) {
		return tt.AccessByRole(ui.RoleButton, locales.DirectionShowVersionAt(ago(d.Notes[n-1].At)))
	}
	if _, ok := show(3); ok {
		t.Error("the reply the board shows offers to show it")
	}
	first, ok := show(1)
	if _, ok2 := show(2); !ok || !ok2 {
		t.Fatalf("a reply the board does not show has no way to show it: round 1 %v, round 2 %v", ok, ok2)
	}
	if showsInk(tt, first.Bounds, 1) {
		t.Error("the way to show round 1 shows while nothing points at its reply")
	}
	said, ok := tt.Find(d.Notes[0].Said)
	if !ok {
		t.Fatal("no reply for round 1")
	}
	tt.Move(said.X+said.W/2, said.Y+said.H/2)
	settle(tt)
	if first, _ = show(1); !showsInk(tt, first.Bounds, 1) {
		t.Error("pointed at, round 1's reply does not show the way to show it")
	}
	if b, _ := show(2); showsInk(tt, b.Bounds, 1) {
		t.Error("the way to show round 2 shows while round 1's reply is pointed at")
	}
	tt.ClickAt(first.Bounds.X+first.Bounds.W/2, first.Bounds.Y+first.Bounds.H/2)
	settle(tt)
	canvas, _ := os.ReadFile(filepath.Join(directions.BoardFolder(folder), "canvas.json"))
	if got := a.direction(d.ID); got.Shown != 1 || string(canvas) != "1" {
		t.Fatalf("chosen, round 1 is not on the board: shown %d, board %q", got.Shown, canvas)
	}
	if _, ok := show(1); ok {
		t.Error("the reply now shown still offers to show it")
	}
	if _, ok := show(3); !ok {
		t.Error("the reply no longer shown has no way to show it")
	}
	// From the keys: Tab reaches round 2's, which shows with nothing pointing at its reply.
	tt.Move(1270, 840)
	for range 60 {
		if tt.Focused(locales.DirectionShowVersionAt(ago(d.Notes[1].At))) {
			break
		}
		tt.Key(0, ui.KeyTab)
		tt.Frame()
	}
	settle(tt)
	if b, ok := show(2); !ok || !tt.Focused(locales.DirectionShowVersionAt(ago(d.Notes[1].At))) || !showsInk(tt, b.Bounds, 1) {
		t.Errorf("Tab: round 2's way to show it focused %v, shown %v", ok && tt.Focused(locales.DirectionShowVersionAt(ago(d.Notes[1].At))),
			ok && showsInk(tt, b.Bounds, 1))
	}
}

// Neither the 方向 tab nor a direction's top band numbers rounds: drawn, waiting or cut short, each says so without a
// number; between rounds the tab says when it last changed, and the band has the name alone.
func TestDirectionNoRoundNumbers(t *testing.T) {
	noClaude(t)
	a, _ := newTestApp(t)
	now := time.Now()
	idle := drawnDirection(t, a, "设置页", now.Add(-5*time.Minute), 2)
	drawing := drawnDirection(t, a, "落地页首屏", now.Add(-time.Hour), 2)
	waiting := drawnDirection(t, a, "订阅弹窗", now.Add(-2*time.Hour), 1)
	cut := drawnDirection(t, a, "404 页", now.Add(-3*time.Hour), 3)
	cut.Cut = now.Add(-time.Minute)
	must(t, a.dirStore().Save(cut))
	a.reloadDirs()
	a.dirs.fold = dirFold{set: true} // open
	a.dirs.run = &dirRun{job: dirJob{id: drawing.ID}, began: now.Add(-42 * time.Second)}
	a.dirs.queue = []dirJob{{id: waiting.ID}}
	t.Cleanup(func() { a.dirs.run, a.dirs.queue = nil, nil })
	a.dirPage(drawing.ID).status = locales.DirectionDrawing()
	tt := ui.NewTester(a.View, 1280, 850)
	settle(tt)
	tt.Key(ui.Cmd, ui.Key4)
	settle(tt)
	for _, c := range []struct {
		d    *directions.Direction
		says string
	}{{idle, ago(idle.Updated)}, {drawing, locales.DirectionDrawing()}, {waiting, locales.DirectionQueued()},
		{cut, locales.DirectionsUnfinished()}} {
		r, ok := tt.Find(c.d.Name)
		if !ok {
			t.Fatalf("no row for %q", c.d.Name)
		}
		tt.Move(r.X+r.W/2, r.Y+r.H/2)
		settle(tt)
		if a.dirs.peek != c.d.ID || !tt.HasText(c.says) {
			t.Errorf("beside the index, %q does not say %q", c.d.Name, c.says)
		}
		if s := roundNumbers(tt); s != "" {
			t.Errorf("the 方向 tab, %q shown: %q numbers a round", c.d.Name, s)
		}
	}
	for _, d := range []*directions.Direction{idle, drawing, waiting, cut} {
		a.Press("dir:" + d.ID)
		settle(tt)
		if s := roundNumbers(tt); s != "" {
			t.Errorf("%q's page: %q numbers a round", d.Name, s)
		}
		banded := false // where it stands, in the top band
		for _, n := range tt.AccessAll() {
			banded = banded || n.Role == ui.RoleStatus && n.Bounds.Y < topBand
		}
		if banded != (d != idle) {
			t.Errorf("%q's top band says where it stands: %v", d.Name, banded)
		}
	}
}

// One Esc puts 新建方向 away, though a tip in it shows.
func TestDirectionNewEscOverTip(t *testing.T) {
	noClaude(t)
	a, _ := newTestApp(t)
	tt := ui.NewTester(a.View, 1280, 850)
	settle(tt)
	tt.Key(ui.Cmd, ui.Key4)
	settle(tt)
	must(t, tt.Click(locales.DirectionsCreate()))
	settle(tt)
	shut, ok := tt.AccessByRole(ui.RoleButton, locales.CommonClose())
	if a.dirs.form == nil || !ok {
		t.Fatalf("no 新建方向 (%v), or no way to close it (%v)", a.dirs.form != nil, ok)
	}
	tt.Move(shut.Bounds.X+shut.Bounds.W/2, shut.Bounds.Y+shut.Bounds.H/2)
	tt.Advance(time.Second)
	if !tt.HasText(locales.CommonCloseTip()) {
		t.Fatalf("no tip: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	settle(tt)
	if a.dirs.form != nil || a.page.kind != "directions" {
		t.Errorf("one Esc: 新建方向 open %v, on %+v", a.dirs.form != nil, a.page)
	}
}

// Opened from the keys, 新建方向 gives the focus back to 新建 as it closes.
func TestDirectionNewFocusBack(t *testing.T) {
	noClaude(t)
	a, _ := newTestApp(t)
	tt := ui.NewTester(a.View, 1280, 850)
	settle(tt)
	tt.Key(ui.Cmd, ui.Key4)
	settle(tt)
	for range 40 {
		if tt.Focused(locales.DirectionsCreate()) {
			break
		}
		tt.Key(0, ui.KeyTab)
	}
	if !tt.Focused(locales.DirectionsCreate()) {
		t.Fatal("Tab never comes to 新建")
	}
	tt.Key(0, ui.KeySpace)
	settle(tt)
	if a.dirs.form == nil || !tt.Focused(locales.DirectionComposer()) {
		t.Fatalf("新建 from the keys: open %v, the field focused %v", a.dirs.form != nil, tt.Focused(locales.DirectionComposer()))
	}
	tt.Key(0, ui.KeyEscape)
	settle(tt)
	if a.dirs.form != nil || !tt.Focused(locales.DirectionsCreate()) {
		t.Errorf("closed (%v), the focus is not back on 新建", a.dirs.form == nil)
	}
}

// 新建方向's mark sits in a round over the middle of the card's top edge, the round's middle on the edge: measured where
// it shows, at 2×, from the shade round it.
func TestDirectionNewSeatOnEdge(t *testing.T) {
	noClaude(t)
	a, _ := newTestApp(t)
	a.Reduce = true // at rest at once: the mark breathing would have every frame drawn at 2×
	tt := ui.NewTester(a.View, 1280, 850)
	tt.SetScale(2)
	settle(tt)
	tt.Key(ui.Cmd, ui.Key4)
	settle(tt)
	must(t, tt.Click(locales.DirectionsCreate()))
	settle(tt)
	tt.Move(1270, 840)
	settle(tt)
	at, ok := tt.AccessByRole(ui.RoleDialog, locales.DirectionNewTitle())
	if !ok {
		t.Fatal("no card")
	}
	card, m := at.Bounds, tt.Image()
	seat := func(x, y float32) bool { return m.RGBAAt(int(x*2), int(y*2)).G > 24 } // lighter than the shade
	mid := card.X + card.W/2
	top := float32(-1)
	for y := card.Y - 40; y < card.Y; y += 0.5 {
		if seat(mid, y) {
			top = y
			break
		}
	}
	const over = 4 // a line over the card's edge, across the round
	left, right := float32(-1), float32(-1)
	for x := mid - 40; x < mid; x += 0.5 {
		if seat(x, card.Y-over) {
			left = x
			break
		}
	}
	for x := mid + 40; x > mid; x -= 0.5 {
		if seat(x, card.Y-over) {
			right = x + 0.5
			break
		}
	}
	if top < 0 || left < 0 || right < 0 {
		t.Fatalf("no round over the card's edge (%v): top %v, sides %v and %v", card, top, left, right)
	}
	half := (right - left) / 2
	r := float32(math.Sqrt(float64(half*half + over*over)))
	cx, cy := (left+right)/2, top+r
	if math.Abs(float64(cx-mid)) > 1 || math.Abs(float64(cy-card.Y)) > 1 || math.Abs(float64(2*r-seatD)) > 2 {
		t.Errorf("the round is %.1f across, its middle at (%.1f, %.1f); the card's top edge's middle at (%.1f, %.1f)",
			2*r, cx, cy, mid, card.Y)
	}
}

// TestDirectionNewLook writes 新建方向 as it shows, the card under its seat, and the mark's moods four times over:
// DIRNEW=dir go test -run DirectionNewLook; on the library folder DIRNEW_DATA, for its pictures, else on the sample
// library.
func TestDirectionNewLook(t *testing.T) {
	dir := os.Getenv("DIRNEW")
	if dir == "" {
		t.Skip("DIRNEW not set")
	}
	noClaude(t)
	reader.RegisterSerif() // English words in New York, as the app sets them
	// Under less motion: the shots are of the card at rest, and the mark breathing would have every frame on the way
	// drawn at 2×. Its moods are drawn on their own (mark.png).
	open := func() *App {
		var a *App
		if data := os.Getenv("DIRNEW_DATA"); data != "" {
			a = newShotAppOn(t, data)
		} else {
			a, _ = newTestApp(t)
		}
		a.Reduce = true
		return a
	}
	refsOf := func(a *App, n int) []directions.Ref {
		var works, rest []directions.Ref
		for i := range a.lib.Articles {
			art := &a.lib.Articles[i]
			if src := a.sourceOf(art); art.Favorite && src != nil && a.gallery(src) {
				works = append(works, refOf(art.ID))
			} else if art.Favorite {
				rest = append(rest, refOf(art.ID))
			}
		}
		all := append(works, rest...)
		for _, art := range a.lib.Articles {
			all = append(all, refOf(art.ID))
		}
		if len(works) >= 2 && len(rest) > 0 {
			all = append([]directions.Ref{works[0], rest[0], works[1]}, all...) // an article among the works
		}
		var out []directions.Ref
		for _, r := range all {
			if !slices.ContainsFunc(out, func(x directions.Ref) bool { return x.ID == r.ID }) {
				out = append(out, r)
			}
			if len(out) == n {
				break
			}
		}
		return out
	}
	shot := func(tt *ui.Tester, name string) {
		tt.Move(1270, 840)
		tt.Advance(2 * time.Second)
		tt.Frame()
		savePNG(t, filepath.Join(dir, name+".png"), tt.Image())
	}
	lang := func(en bool) {
		loc := "zh-Hans"
		if en {
			loc = "en"
		}
		i18n.SetLocaleFunc(func() string { return loc })
	}
	t.Cleanup(func() { lang(false) })
	for _, en := range []bool{false, true} {
		lang(en)
		pre := ""
		if en {
			pre = "en-"
		}
		// From the 方向 tab's 新建, nothing written.
		a := open()
		tt := ui.NewTester(a.View, 1280, 850)
		tt.SetScale(2)
		if en {
			tt.SetLocale("en")
		}
		settle(tt)
		tt.Key(ui.Cmd, ui.Key4)
		settle(tt)
		must(t, tt.Click(locales.DirectionsCreate()))
		shot(tt, pre+"1-empty")
		// A line written, three references.
		a = open()
		tt = ui.NewTester(a.View, 1280, 850)
		tt.SetScale(2)
		if en {
			tt.SetLocale("en")
		}
		settle(tt)
		a.newDirection(ui.Rect{}, refsOf(a, 3), nil)
		settle(tt)
		// Written at once, rather than typed a frame a letter at 2×.
		if en {
			a.dirs.form.words = "A quiet, dark settings page in the style of these"
		} else {
			a.dirs.form.words = "照这几件的风格做一个深色、安静的设置页"
		}
		shot(tt, pre+"2-three")
		if en {
			continue
		}
		// The first pointed at: its tip, and the way to take it out.
		if field, ok := tt.Find(locales.DirectionComposer()); ok {
			tt.Move(field.X+attachW/2, field.Y+field.H+16+attachH/2)
			tt.Advance(time.Second)
			tt.Frame()
			savePNG(t, filepath.Join(dir, "2-three-pointed.png"), tt.Image())
		}
		// Twelve references; then sixty, past the card's height.
		for _, n := range []int{12, 60} {
			a = open()
			tt = ui.NewTester(a.View, 1280, 850)
			tt.SetScale(2)
			settle(tt)
			a.newDirection(ui.Rect{}, refsOf(a, n), nil)
			settle(tt)
			// Six lines, the first wrapping under the way to close the card.
			a.dirs.form.words = strings.Join([]string{"做一个深色的设置页，左边一栏分区，右边是这一区的设置行，整体像一台安静的仪器：",
				"行高 56，上下各一条细线；", "开关用胶囊，打开时才亮琥珀；", "字用 13px，标题不重复分区名；", "导航收成一行。"}, "\n")
			shot(tt, fmt.Sprintf("3-%d", n))
		}
		// At 1×, as a screen without Retina shows it.
		a = open()
		tt = ui.NewTester(a.View, 1280, 850)
		settle(tt)
		a.newDirection(ui.Rect{}, refsOf(a, 3), nil)
		settle(tt)
		a.dirs.form.words = "照这几件的风格做一个深色、安静的设置页"
		shot(tt, "1x-three")
	}
	// The mark's moods in its seat, four times over: waiting, a breath's frames; listening, the words just changed.
	a := &App{}
	words := ""
	mt := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Fill().Background(theme.Shade.Over(theme.Window)).Center().Children(func() {
			ui.Box(c).Size(seatD, seatD).Radius(seatD/2).Background(theme.Elevated).InsetShadow(0, 0, 0, 1, theme.LineSoft).Center().
				Children(func() { a.agentMark(c, 24, words) })
		})
	}, 64, 64)
	mt.SetScale(4)
	mt.Frame()
	var frames []*image.RGBA
	for range 4 {
		mt.Advance(motion.CursorBreath / 4)
		frames = append(frames, cloneRGBA(mt.Image()))
	}
	words = "照"
	mt.Frame()
	mt.Advance(motion.Heard / 3)
	frames = append(frames, cloneRGBA(mt.Image()))
	mt.Advance(motion.Heard)
	frames = append(frames, cloneRGBA(mt.Image()))
	writeSheet(t, filepath.Join(dir, "mark.png"), frames)
}

// TestDirectionSheetLook writes a direction's page as it shows, its sheet in each state, at 2×, one at 1× and one in
// English: DIRSHEET=dir DIRSHEET_DIRS=folder go test -run DirectionSheetLook, the directions made from the one drawn
// round in folder/69a8e7ad (its record, its kept round and its board's cover), on the library folder DIRSHEET_DATA for
// the references' pictures, else on the sample library; DIRSHEET_ONLY=name writes that one alone.
func TestDirectionSheetLook(t *testing.T) {
	out, from := os.Getenv("DIRSHEET"), os.Getenv("DIRSHEET_DIRS")
	if out == "" || from == "" {
		t.Skip("DIRSHEET or DIRSHEET_DIRS not set")
	}
	noClaude(t)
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
	now := time.Now()
	open := func() *App {
		var a *App
		if data := os.Getenv("DIRSHEET_DATA"); data != "" {
			a = newShotAppOn(t, data)
		} else {
			a, _ = newTestApp(t)
		}
		t.Cleanup(a.dirs.kept.Wait) // a round's version still being kept, before its folder is taken away
		return a
	}
	// works are three of the library's favourite works, with their pictures, as references.
	works := func(a *App) []directions.Ref {
		var refs []directions.Ref
		for i := range a.lib.Articles {
			art := &a.lib.Articles[i]
			if src := a.sourceOf(art); art.Favorite && src != nil && a.gallery(src) && len(refs) < 3 {
				refs = append(refs, refOf(art.ID))
			}
		}
		return refs
	}
	// seed is the drawn direction copied to id, as edit leaves it.
	seed := func(a *App, id string, edit func(d *directions.Direction, folder string)) {
		folder := a.dirStore().Folder(id)
		must(t, os.CopyFS(folder, os.DirFS(filepath.Join(from, "69a8e7ad"))))
		d, err := a.dirStore().Get(id)
		must(t, err)
		if edit != nil {
			edit(d, folder)
		}
		must(t, a.dirStore().Save(d))
	}
	// canvas writes round n's board: the first round's, with boards and their groups added.
	canvas := func(folder string, n int, boards map[string]any, groups map[string]any) {
		raw, err := os.ReadFile(filepath.Join(folder, "rounds", "001", "canvas.json"))
		must(t, err)
		var cv map[string]any
		must(t, json.Unmarshal(raw, &cv))
		for k, v := range boards {
			cv["boards"].(map[string]any)[k] = v
		}
		for k, v := range groups {
			cv["groups"].(map[string]any)[k] = v
		}
		dir := filepath.Join(folder, "rounds", fmt.Sprintf("%03d", n))
		must(t, os.CopyFS(dir, os.DirFS(filepath.Join(folder, "rounds", "001", "pages")))) // its pages, as kept
		raw, err = json.MarshalIndent(cv, "", "  ")
		must(t, err)
		must(t, os.WriteFile(filepath.Join(dir, "canvas.json"), raw, 0o644))
	}
	board := func(title string, x int) map[string]any {
		return map[string]any{"file": "pages/landing/editorial.html", "page": "landing", "x": x, "y": 3000, "w": 1280, "h": 2400,
			"title": title}
	}
	type words struct{ asked, second, said2, said3 string }
	zh := words{"做一个落地页", "A 的方向不错。导航再紧凑一点，主按钮试试琥珀色，再给一版窄屏的样子。",
		"在 A 的基础上画了两版：A1 把导航收成一行、主按钮换成琥珀色；A2 再加上窄屏的排法。我更推荐 A1，窄屏可以之后再细化。",
		"照画板上的两条评论改了 A1：首屏标题缩到两行，价格区三张卡片对齐到同一条基线。"}
	en := words{"Make a landing page", "A is close. Tighten the navigation, try an amber primary button, and show it on a narrow screen.",
		"Drew two takes on A: A1 puts the navigation on one line with an amber primary button; A2 adds the narrow layout. A1 is the one I'd pick.",
		"Changed A1 as the two comments on the board asked: the headline now takes two lines, and the three price cards share a baseline."}
	// rounds is the direction of three rounds, the second shown: the reader's words, then the board's comments.
	rounds := func(w words) func(a *App) string {
		return func(a *App) string {
			seed(a, "a0000003", func(d *directions.Direction, folder string) {
				d.Name, d.Asked, d.Refs, d.Rounds, d.Shown = w.asked, w.asked, works(a), 3, 2
				d.Notes = []directions.Note{
					{Round: 1, Words: w.asked, Said: d.Notes[0].Said, Began: now.Add(-3*time.Hour - 109*time.Second), At: now.Add(-3 * time.Hour)},
					{Round: 2, Words: w.second, Said: w.said2, Began: now.Add(-48*time.Minute - 151*time.Second), At: now.Add(-48 * time.Minute)},
					{Round: 3, Kind: directions.NoteBoard, Said: w.said3, Began: now.Add(-9*time.Minute - 58*time.Second),
						At: now.Add(-9 * time.Minute)},
				}
				if w == en {
					d.Notes[0].Said = "I drew three landing page directions side by side: a paper magazine, a crisp product page and dark big type. Pick one, or tell me about your product on the board."
				}
				canvas(folder, 2, map[string]any{"r2-a": board("A1 · 紧凑导航", 0), "r2-b": board("A2 · 窄屏", 1360)},
					map[string]any{"r2": map[string]any{"title": "导航收紧后选哪一版？", "boards": []string{"r2-a", "r2-b"}, "choose": true,
						"recommend": "r2-a"}})
				canvas(folder, 3, map[string]any{"r2-a": board("A1 · 紧凑导航", 0), "r2-b": board("A2 · 窄屏", 1360)},
					map[string]any{"r2": map[string]any{"title": "导航收紧后选哪一版？", "boards": []string{"r2-a", "r2-b"}, "choose": true,
						"recommend": "r2-a"}})
			})
			return "a0000003"
		}
	}
	// edited is the direction of three rounds as edit leaves it.
	edited := func(w words, edit func(d *directions.Direction)) func(a *App) string {
		return func(a *App) string {
			id := rounds(w)(a)
			d, err := a.dirStore().Get(id)
			must(t, err)
			edit(d)
			must(t, a.dirStore().Save(d))
			return id
		}
	}
	// showOf is round n's way to show it on the board, as the sheet names it.
	showOf := func(a *App, id string, n int) string {
		return locales.DirectionShowVersionAt(ago(a.direction(id).Notes[n-1].At))
	}
	looks := []struct {
		name  string
		w, h  int
		scale float32
		en    bool
		fold  bool
		point int // the round whose reply the pointer is over; 0 for none
		set   func(a *App) string
		act   func(a *App, tt *ui.Tester, id string) // what is done on the page before it is shot
	}{
		{name: "1-drawing", w: 1280, h: 850, scale: 2, set: func(a *App) string {
			d, err := a.dirStore().New(zh.asked, works(a), now)
			must(t, err)
			d.Asked = zh.asked
			must(t, a.dirStore().Save(d))
			a.dirs.run = &dirRun{job: dirJob{id: d.ID, words: zh.asked}, began: now.Add(-83 * time.Second)}
			p := a.dirPage(d.ID)
			for _, s := range []directions.Step{{Do: directions.Thinking}, {Do: directions.Reading, What: "Linear"},
				{Do: directions.Reading, What: "Vercel"}, {Do: directions.Drawing, What: "A · 纸本杂志"}} {
				p.doing(s, false)
			}
			return d.ID
		}},
		{name: "2-round", w: 1280, h: 850, scale: 2, set: func(a *App) string {
			seed(a, "69a8e7ad", nil)
			return "69a8e7ad"
		}},
		{name: "3-rounds", w: 1280, h: 850, scale: 2, set: rounds(zh)},
		{name: "4-final", w: 1280, h: 850, scale: 2, set: func(a *App) string {
			seed(a, "a0000004", func(d *directions.Direction, folder string) {
				at := now.Add(-20 * time.Minute)
				d.Name, d.Refs, d.Rounds, d.Shown, d.Final = "纸本杂志落地页", works(a), 2, 2, at
				d.Notes[0].At = now.Add(-2 * time.Hour)
				d.Notes = append(d.Notes, directions.Note{Round: 2, Kind: directions.NoteFinal, Words: "纸本杂志落地页",
					Said: "定稿了。配色、字体、间距和不要做的事写进了 DESIGN.md，每一块注明了来自哪件参考。", At: at})
				canvas(folder, 2, nil, nil)
				must(t, os.WriteFile(filepath.Join(folder, directions.Description), []byte("## 颜色\n\n- 纸 #F3EEE4\n- 墨 #1F1B16\n- 朱红 #B5442B\n- 灰 #8A8378\n\n## 字体\n\n- 标题 \"Songti SC\"\n- 正文 \"PingFang SC\"\n"), 0o644))
			})
			return "a0000004"
		}},
		// Finalized, its third colour pointed at: its value after the row.
		{name: "4-final-swatch", w: 1280, h: 850, scale: 2, set: func(a *App) string {
			seed(a, "a0000008", func(d *directions.Direction, folder string) {
				at := now.Add(-20 * time.Minute)
				d.Name, d.Refs, d.Rounds, d.Shown, d.Final = "纸本杂志落地页", works(a), 2, 2, at
				d.Notes = append(d.Notes, directions.Note{Round: 2, Kind: directions.NoteFinal, Words: d.Name,
					Said: "定稿了。配色、字体、间距和不要做的事写进了 DESIGN.md，每一块注明了来自哪件参考。", At: at})
				canvas(folder, 2, nil, nil)
				must(t, os.WriteFile(filepath.Join(folder, directions.Description), []byte("## 颜色\n\n- 纸 #F3EEE4\n- 墨 #1F1B16\n- 朱红 #B5442B\n- 灰 #8A8378\n"), 0o644))
			})
			return "a0000008"
		}, act: func(a *App, tt *ui.Tester, id string) {
			if b, ok := tt.AccessByRole(ui.RoleButton, locales.WorkCopyColor("#B5442B")); ok {
				tt.Move(b.Bounds.X+b.Bounds.W/2, b.Bounds.Y+b.Bounds.H/2)
			}
		}},
		{name: "5-fail", w: 1280, h: 850, scale: 2, set: func(a *App) string {
			seed(a, "a0000005", nil)
			a.dirPage("a0000005").fail = dirFail{title: locales.DirectionOffline(), body: locales.DirectionOfflineBody(), retry: func() {}}
			return "a0000005"
		}},
		{name: "6-folded", w: 1280, h: 850, scale: 2, fold: true, set: rounds(zh)},
		// Folded, round 2's tick pointed at: its tip, what the reader asked for it on one line.
		{name: "6-folded-tip", w: 1280, h: 850, scale: 2, fold: true, set: rounds(zh), act: func(a *App, tt *ui.Tester, id string) {
			if b, ok := tt.AccessByRole(ui.RoleButton, showOf(a, id, 2)); ok {
				tt.Move(b.Bounds.X+b.Bounds.W/2, b.Bounds.Y+b.Bounds.H/2)
			}
		}},
		{name: "7-1100x700", w: 1100, h: 700, scale: 2, set: rounds(zh)},
		{name: "1x-rounds", w: 1280, h: 850, scale: 1, set: rounds(zh)},
		{name: "8-drawing-later", w: 1280, h: 850, scale: 2, set: func(a *App) string {
			id := rounds(zh)(a)
			a.dirs.run = &dirRun{job: dirJob{id: id, words: "首屏标题再大一点，价格区去掉第三档。"}, began: now.Add(-37 * time.Second)}
			p := a.dirPage(id)
			for _, s := range []directions.Step{{Do: directions.Thinking}, {Do: directions.Drawing, What: "A1 · 紧凑导航"}} {
				p.doing(s, true)
			}
			return id
		}},
		{name: "en-rounds", w: 1280, h: 850, scale: 2, en: true, set: rounds(en)},
		// A direction the second round drew, pointed at in its reply.
		{name: "16-drawn-pointed", w: 1280, h: 850, scale: 2, set: rounds(zh), act: func(a *App, tt *ui.Tester, id string) {
			for _, s := range []string{"A1 · 紧凑导航", "紧凑导航"} {
				if r, ok := tt.Find(s); ok {
					tt.Move(r.X+r.W/2, r.Y+r.H/2)
					return
				}
			}
		}},
		{name: "9-pointed", w: 1280, h: 850, scale: 2, point: 3, set: rounds(zh)},
		// The way to show round 3 pointed at itself; reached by the keys.
		{name: "10-show-hover", w: 1280, h: 850, scale: 2, set: rounds(zh), act: func(a *App, tt *ui.Tester, id string) {
			if b, ok := tt.AccessByRole(ui.RoleButton, showOf(a, id, 3)); ok {
				tt.Move(b.Bounds.X+b.Bounds.W/2, b.Bounds.Y+b.Bounds.H/2)
			}
		}},
		{name: "11-show-keys", w: 1280, h: 850, scale: 2, set: rounds(zh), act: func(a *App, tt *ui.Tester, id string) {
			for range 120 { // past the sidebar's tabs and writers, the top band and the references
				if tt.Focused(showOf(a, id, 1)) {
					break
				}
				tt.Key(0, ui.KeyTab)
				tt.Frame()
			}
		}},
		// Three lines written; the round waiting its turn; the round cut short.
		{name: "12-written", w: 1280, h: 850, scale: 2, set: rounds(zh), act: func(a *App, tt *ui.Tester, id string) {
			a.dirPage(id).draft = "首屏标题再大一点，\n价格区去掉第三档，\n按钮换成描边的样子。"
		}},
		{name: "13-queued", w: 1280, h: 850, scale: 2, set: func(a *App) string {
			id := rounds(zh)(a)
			a.dirs.run = &dirRun{job: dirJob{id: "another"}, began: now}
			a.dirs.queue = []dirJob{{id: id, words: "首屏标题再大一点，价格区去掉第三档。"}}
			return id
		}},
		{name: "14-cut", w: 1280, h: 850, scale: 2, set: edited(zh, func(d *directions.Direction) {
			d.Cut = now.Add(-5 * time.Minute)
		})},
		// Long words: the reader's, wrapping in their bubble at its widest, and a long question over what was drawn.
		{name: "15-long", w: 1280, h: 850, scale: 2, set: edited(zh, func(d *directions.Direction) {
			d.Notes[1].Words = "A 的方向不错，但我想再往前推一步：导航收成一行，主按钮试试琥珀色；首屏的标题用更大的衬线字，副标题压到两行以内；" +
				"价格区三张卡片对齐到同一条基线；最后再给一版窄屏的样子，看看导航收起来以后怎么展开。"
		})},
		{name: "en-final", w: 1280, h: 850, scale: 2, en: true, set: func(a *App) string {
			seed(a, "a0000006", func(d *directions.Direction, folder string) {
				at := now.Add(-20 * time.Minute)
				d.Name, d.Asked, d.Refs, d.Rounds, d.Shown, d.Final = "Paper magazine landing page", en.asked, works(a), 2, 2, at
				d.Notes[0].Words, d.Notes[0].At = en.asked, now.Add(-2*time.Hour)
				d.Notes[0].Said = "I drew three landing page directions side by side: a paper magazine, a crisp product page and dark big type."
				d.Notes = append(d.Notes, directions.Note{Round: 2, Kind: directions.NoteFinal, Words: d.Name,
					Said: "Finalized. The colours, type, spacing and what not to do are in DESIGN.md, each part noting the reference it came from.", At: at})
				canvas(folder, 2, nil, nil)
				must(t, os.WriteFile(filepath.Join(folder, directions.Description), []byte("## Colour\n\n- Paper #F3EEE4\n- Ink #1F1B16\n- Vermilion #B5442B\n- Grey #8A8378\n- Line #D8D0C2\n\n## Type\n\n- Headings \"Georgia\"\n- Body \"SF Pro\"\n"), 0o644))
			})
			return "a0000006"
		}},
		// The 方向 tab: a direction drawn, one finalized, one between rounds, shown beside the index.
		{name: "tab", w: 1280, h: 850, scale: 2, set: func(a *App) string {
			id := rounds(zh)(a)
			seed(a, "a0000007", func(d *directions.Direction, folder string) {
				d.Name, d.Asked, d.Rounds, d.Shown, d.Final = "深夜读书设置页", "深夜读书用的设置页", 1, 1, now.Add(-3*24*time.Hour)
				d.Notes[0].Words, d.Updated = d.Asked, now.Add(-3*24*time.Hour)
			})
			drawn, err := a.dirStore().New("订阅弹窗", nil, now.Add(-time.Hour))
			must(t, err)
			drawn.Asked = "订阅弹窗"
			must(t, a.dirStore().Save(drawn))
			a.dirs.run = &dirRun{job: dirJob{id: drawn.ID, words: drawn.Asked}, began: now.Add(-71 * time.Second)}
			a.dirPage(drawn.ID).doing(directions.Step{Do: directions.Drawing}, false)
			a.dirs.peek = id
			return id
		}, act: func(a *App, tt *ui.Tester, id string) {
			tt.Key(ui.Cmd, ui.Key4)
			settle(tt)
		}},
		// The 方向 tab with no direction: its empty state.
		{name: "tab-empty", w: 1280, h: 850, scale: 2, set: func(a *App) string { return "" }, act: func(a *App, tt *ui.Tester, id string) {
			tt.Key(ui.Cmd, ui.Key4)
			settle(tt)
		}},
	}
	for _, l := range looks {
		if only := os.Getenv("DIRSHEET_ONLY"); only != "" && only != l.name {
			continue
		}
		lang(l.en)
		a := open()
		tt := ui.NewTester(a.View, l.w, l.h)
		tt.SetScale(l.scale)
		if l.en {
			tt.SetLocale("en")
		}
		settle(tt) // the library read, for the references
		id := l.set(a)
		a.reloadDirs()
		a.dirs.fold = dirFold{set: true, on: l.fold}
		if id != "" {
			a.dirPage(id).starting = true // the board is not started, nor the reader's tools looked for: no note of them
			a.Press("dir:" + id)
			settle(tt)
		}
		tt.Move(float32(l.w-8), float32(l.h-8))
		if l.point > 0 {
			if r, ok := tt.Find(a.direction(id).Notes[l.point-1].Said); ok {
				tt.Move(r.X+r.W/2, r.Y+r.H/2)
			}
		}
		if l.act != nil {
			l.act(a, tt, id)
			tt.Frame() // what it changed built now, its motion run over the wait below rather than caught as it starts
		}
		tt.Advance(2 * time.Second)
		if r := a.dirs.run; r != nil { // the stopwatch's digits rolled to the second's, rather than caught rolling
			tt.Advance(time.Second + 700*time.Millisecond - tt.Now().Sub(r.began)%time.Second)
		}
		tt.Frame()
		savePNG(t, filepath.Join(out, l.name+".png"), tt.Image())
		a.dirs.run, a.dirs.queue = nil, nil
	}
}
