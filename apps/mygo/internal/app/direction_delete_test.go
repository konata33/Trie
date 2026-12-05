package app

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"trie/internal/directions"
	"trie/internal/locales"
	"trie/internal/motion"
	"trie/internal/triemcp"
)

// rowAt is where the index shows direction name's row, by its button; false while it shows none.
func rowAt(tt *ui.Tester, name string) (ui.Rect, bool) {
	n, ok := tt.AccessByRole(ui.RoleButton, name)
	return n.Bounds, ok
}

// menuItems are the names of the items of the menu showing.
func menuItems(tt *ui.Tester) (out []string) {
	for _, n := range tt.AccessAll() {
		if n.Role == ui.RoleMenuItem {
			out = append(out, n.Name)
		}
	}
	return out
}

// binned tells whether direction id waits in its library's bin.
func binned(a *App, id string) bool {
	_, err := os.Stat(filepath.Join(a.opt.DataDir, "directions", ".deleted", id))
	return err == nil
}

// On the index, a row's right-click menu has 删除 alone: the direction drawn cannot be deleted, and says why; another,
// waiting its turn, leaves at once, its folder to the bin and its round off the queue, the rows under it closing up
// into its place. 撤销 puts it back where it stood, its round waiting too. ⌫ deletes the one shown, the row before it
// shown in its place, but never the one drawn; once its notice is gone, it is removed for good, ⌘Z putting nothing back.
// What the bin held as Trie opens again is removed.
func TestDirectionDeleteFromIndex(t *testing.T) {
	noClaude(t)
	a, _ := newTestApp(t)
	now := time.Now()
	first := drawnDirection(t, a, "设置页", now, 1)
	second := drawnDirection(t, a, "落地页首屏", now.Add(-time.Hour), 1)
	third := drawnDirection(t, a, "定价页", now.Add(-2*time.Hour), 1)
	a.reloadDirs()
	a.dirs.run = &dirRun{job: dirJob{id: first.ID}, began: now}
	a.dirs.queue = []dirJob{{id: second.ID, message: "再紧凑一点", kind: askJob, words: "再紧凑一点"}}
	tt := ui.NewTester(a.View, 1280, 850)
	settle(tt)
	tt.Key(ui.Cmd, ui.Key4)
	settle(tt)
	was := map[string]ui.Rect{}
	for _, d := range []*directions.Direction{first, second, third} {
		r, ok := rowAt(tt, d.Name)
		if !ok {
			t.Fatalf("no row for %q", d.Name)
		}
		was[d.ID] = r
	}
	if !(was[first.ID].Y < was[second.ID].Y && was[second.ID].Y < was[third.ID].Y) {
		t.Fatalf("not drawn, waiting, then the rest: %v", was)
	}

	// The one drawn: 删除 cannot be chosen, and says why.
	r := was[first.ID]
	tt.RightClickAt(r.X+r.W/2, r.Y+r.H/2)
	settle(tt)
	if got := menuItems(tt); !slices.Equal(got, []string{locales.DirectionDelete()}) {
		t.Fatalf("the row's menu has %q", got)
	}
	del, _ := tt.AccessByRole(ui.RoleMenuItem, locales.DirectionDelete())
	if !del.Disabled || del.Description != locales.DirectionDeleteDrawing() {
		t.Errorf("drawn, 删除 is %+v", del)
	}
	tt.Move(del.Bounds.X+del.Bounds.W/2, del.Bounds.Y+del.Bounds.H/2)
	tt.Advance(2 * time.Second)
	if !tt.HasText(locales.DirectionDeleteDrawing()) {
		t.Error("pointed at, the drawn one's 删除 does not say why it cannot")
	}
	tt.Key(0, ui.KeyEscape)
	settle(tt)
	if a.direction(first.ID) == nil || len(menuItems(tt)) > 0 {
		t.Fatal("the menu of the one drawn deleted it, or stayed open")
	}

	// The one waiting goes at once, the row under it taking its place.
	r = was[second.ID]
	tt.RightClickAt(r.X+r.W/2, r.Y+r.H/2)
	settle(tt)
	must(t, tt.Click(locales.DirectionDelete()))
	tt.Frame()
	if a.direction(second.ID) != nil || len(a.dirs.queue) != 0 || !binned(a, second.ID) {
		t.Fatalf("deleted: listed %v, queue %v, in the bin %v", a.direction(second.ID) != nil, a.dirs.queue, binned(a, second.ID))
	}
	if _, err := os.Stat(a.dirStore().Folder(second.ID)); !os.IsNotExist(err) {
		t.Errorf("its folder stays: %v", err)
	}
	if !tt.HasText(locales.DirectionDeleted(second.Name)) {
		t.Error("no notice of it")
	}
	tt.Advance(120 * time.Millisecond)
	if r, _ := rowAt(tt, third.Name); !(r.Y < was[third.ID].Y && r.Y > was[second.ID].Y) {
		t.Errorf("the row under it is at %v on its way, not between %v and %v", r.Y, was[third.ID].Y, was[second.ID].Y)
	}
	settle(tt)
	if r, ok := rowAt(tt, third.Name); !ok || r.Y != was[second.ID].Y {
		t.Errorf("the row under it is at %v, not in its place %v", r.Y, was[second.ID].Y)
	}
	if _, ok := rowAt(tt, second.Name); ok {
		t.Error("its row stays")
	}

	// 撤销: back where it stood, waiting its turn again.
	must(t, tt.Click(locales.CommonUndo()))
	settle(tt)
	if a.direction(second.ID) == nil || binned(a, second.ID) || len(a.dirs.queue) != 1 || a.dirs.queue[0].id != second.ID {
		t.Fatalf("put back: listed %v, in the bin %v, queue %v", a.direction(second.ID) != nil, binned(a, second.ID), a.dirs.queue)
	}
	for _, d := range []*directions.Direction{second, third} {
		if r, ok := rowAt(tt, d.Name); !ok || r.Y != was[d.ID].Y {
			t.Errorf("put back, %q is at %v, not %v", d.Name, r.Y, was[d.ID].Y)
		}
	}

	// ⌫ in 新建's empty field deletes nothing.
	must(t, tt.Click(locales.DirectionsCreate()))
	settle(tt)
	tt.Key(0, ui.KeyBackspace)
	tt.Key(0, ui.KeyEscape)
	settle(tt)
	if a.dirs.form != nil || len(a.dirList()) != 3 {
		t.Fatalf("⌫ in 新建: form open %v, %d directions", a.dirs.form != nil, len(a.dirList()))
	}

	// ⌫ on the last row: it goes, the one before shown, the focus there.
	tt.Key(0, ui.KeyJ)
	tt.Key(0, ui.KeyJ)
	tt.Frame()
	if a.dirs.peek != third.ID {
		t.Fatalf("J twice shows %q", a.dirs.peek)
	}
	tt.Key(0, ui.KeyBackspace)
	settle(tt)
	if a.direction(third.ID) != nil || a.dirs.peek != second.ID || !tt.Focused(second.Name) {
		t.Fatalf("⌫: listed %v, shown %q, focus on the one before %v", a.direction(third.ID) != nil, a.dirs.peek, tt.Focused(second.Name))
	}
	// Its notice gone, it is removed for good, including its thumbnails, and ⌘Z does nothing.
	removedThumb := directions.Thumb(a.dirStore().Folder(third.ID), "one")
	keptThumb := directions.Thumb(a.dirStore().Folder(second.ID), "one")
	a.dirs.thumbs = map[string]*dirThumb{removedThumb: {}, keptThumb: {}}
	tt.Move(640, 300)
	tt.Advance(motion.UndoFor + time.Second)
	whenDone(t, tt, func() bool { return !binned(a, third.ID) })
	if a.dirs.thumbs[removedThumb] != nil || a.dirs.thumbs[keptThumb] == nil {
		t.Fatal("permanent deletion did not release exactly the deleted direction's thumbnails")
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	settle(tt)
	if a.direction(third.ID) != nil {
		t.Error("⌘Z put it back after its notice had gone")
	}

	// ⌫ on the one drawn does nothing.
	tt.Key(0, ui.KeyK)
	tt.Frame()
	if a.dirs.peek != first.ID {
		t.Fatalf("K shows %q", a.dirs.peek)
	}
	tt.Key(0, ui.KeyBackspace)
	settle(tt)
	if a.direction(first.ID) == nil {
		t.Error("⌫ deleted the one drawn")
	}

	// What the bin holds as the directions are first read again is removed.
	a.dirs.run, a.dirs.store = nil, nil
	if err := a.dirStore().Delete(second.ID); err != nil {
		t.Fatal(err)
	}
	a.dirs.store = nil
	a.dirStore()
	if binned(a, second.ID) {
		t.Error("the bin is not emptied as Trie opens again")
	}
}

// On a direction's page, ··· stands 8 before 定稿…, 24 square; its menu has 重命名, which changes the name in place, and
// 删除, which goes back to the 方向 tab without it, nor do the reader's agents find it. 撤销 puts it back there, selected,
// the tab staying.
func TestDirectionDeleteFromBand(t *testing.T) {
	noClaude(t)
	a, _ := newTestApp(t)
	now := time.Now()
	d := drawnDirection(t, a, "设置页", now, 2)
	drawnDirection(t, a, "落地页首屏", now.Add(-time.Hour), 1)
	d.Final = now // finalized: the agents find it
	if err := a.dirStore().Save(d); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(a.dirStore().Folder(d.ID), directions.Description), []byte("# 设置页\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.reloadDirs()
	found := func() bool {
		items, _ := a.agentItems()
		return slices.ContainsFunc(items, func(it triemcp.Item) bool { return it.ID == dirItem+d.ID })
	}
	if !found() {
		t.Fatal("finalized, the agents do not find it")
	}
	tt := ui.NewTester(a.View, 1280, 850)
	settle(tt)
	tt.Key(ui.Cmd, ui.Key4)
	settle(tt)
	a.Press("dir:" + d.ID)
	settle(tt)
	if a.page != (page{kind: "direction", id: d.ID}) {
		t.Fatalf("on %+v", a.page)
	}
	more, ok := tt.AccessByRole(ui.RoleMenuButton, locales.DirectionActions(d.Name))
	fin, ok2 := tt.AccessByRole(ui.RoleButton, locales.DirectionFinalize())
	if !ok || !ok2 {
		t.Fatalf("··· %v, 定稿… %v", ok, ok2)
	}
	if b := more.Bounds; b.W != 24 || b.H != 24 || fin.Bounds.X-(b.X+b.W) != 8 {
		t.Errorf("··· at %+v, 定稿… at %+v: not 24 square 8 before it", b, fin.Bounds)
	}

	// 重命名 changes the name in place.
	must(t, tt.Click(locales.DirectionActions(d.Name)))
	settle(tt)
	if got := menuItems(tt); !slices.Equal(got, []string{locales.DirectionRenameItem(), locales.DirectionDelete()}) {
		t.Fatalf("··· has %q", got)
	}
	must(t, tt.Click(locales.DirectionRenameItem()))
	settle(tt)
	if !a.dirPage(d.ID).renaming || !tt.Focused(locales.DirectionName()) {
		t.Fatalf("重命名: renaming %v, the field focused %v", a.dirPage(d.ID).renaming, tt.Focused(locales.DirectionName()))
	}
	tt.Key(0, ui.KeyEscape)
	settle(tt)

	// 删除 goes back to the 方向 tab, without it.
	must(t, tt.Click(locales.DirectionActions(d.Name)))
	settle(tt)
	must(t, tt.Click(locales.DirectionDelete()))
	tt.Advance(time.Second)
	if a.page != (page{kind: "directions"}) || a.direction(d.ID) != nil {
		t.Fatalf("deleted: on %+v, listed %v", a.page, a.direction(d.ID) != nil)
	}
	if _, ok := rowAt(tt, d.Name); ok {
		t.Error("its row is on the index")
	}
	if found() {
		t.Error("deleted, the agents find it")
	}
	if o := (agentLibrary{a}).Prepare(context.Background(), []string{dirItem + d.ID}); o[0].Err == nil {
		t.Error("deleted, the agents read it")
	}

	// 撤销: back on the index, shown, the tab staying.
	must(t, tt.Click(locales.CommonUndo()))
	settle(tt)
	_, onIndex := rowAt(tt, d.Name)
	shown := a.dirs.index.shown
	if a.page != (page{kind: "directions"}) || !onIndex || shown == nil || shown.ID != d.ID || !found() {
		t.Errorf("put back: on %+v, its row %v, shown %+v, found %v", a.page, onIndex, shown, found())
	}
}
