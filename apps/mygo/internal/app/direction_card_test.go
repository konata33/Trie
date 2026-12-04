package app

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"trie/internal/directions"
	"trie/internal/locales"
	"trie/internal/theme"
)

// 新建方向's card (direction_compose.go): what Esc, the keys, the shade and screen readers have of it.

// Opened from the reader's 方向 menu and put away, the card gives the focus back to the menu's button: the item that
// had it went with the menu.
func TestDirectionNewFromMenuGivesFocusBack(t *testing.T) {
	noClaude(t)
	a, _ := newTestApp(t)
	a.Reduce = true
	if _, err := a.dirStore().New("A direction in progress", nil, time.Now()); err != nil {
		t.Fatal(err)
	}
	a.reloadDirs()
	tt := ui.NewTester(a.View, 1100, 700)
	settle(tt)
	openInReader(t, tt, a, lobeTitle)
	must(t, tt.Click(locales.DirectionsButton()))
	settle(tt)
	must(t, tt.Click(locales.DirectionsNew()))
	settle(tt)
	if !tt.Focused(locales.DirectionComposer()) {
		t.Fatal("the card opened without the focus in its field")
	}
	tt.Key(0, ui.KeyEscape)
	settle(tt)
	if a.dirs.form != nil || !tt.Focused(locales.DirectionsButton()) {
		t.Fatalf("put away %v, the focus back on 方向 %v", a.dirs.form == nil, tt.Focused(locales.DirectionsButton()))
	}
}

// Each reference's way out says which it takes out; taken out from the keys, the focus goes to the next one's.
func TestDirectionNewReferencesWayOut(t *testing.T) {
	noClaude(t)
	a, _ := newTestApp(t)
	a.Reduce = true
	tt := ui.NewTester(a.View, 1100, 700)
	settle(tt)
	var refs []directions.Ref
	for _, art := range a.lib.Articles {
		if name := a.refName(art.ID); name != locales.CommonUntitled() {
			if refs = append(refs, refOf(art.ID)); len(refs) == 3 {
				break
			}
		}
	}
	a.newDirection(ui.Rect{}, refs, nil)
	settle(tt)
	focused := func() ui.AccessInfo {
		for _, n := range tt.AccessAll() {
			if n.Focused {
				return n
			}
		}
		return ui.AccessInfo{}
	}
	for _, r := range refs[:2] {
		tt.Key(0, ui.KeyTab)
		if f := focused(); f.Role != ui.RoleButton || !strings.Contains(f.Name, a.refName(r.ID)) {
			t.Errorf("the way out of %q is named %q", a.refName(r.ID), f.Name)
		}
	}
	tt.Key(0, ui.KeySpace) // the second taken out
	settle(tt)
	if len(a.dirs.form.refs) != 2 || a.dirs.form.refs[1].ID != refs[2].ID {
		t.Fatalf("Space took out %+v", a.dirs.form.refs)
	}
	if f := focused(); !strings.Contains(f.Name, a.refName(refs[2].ID)) {
		t.Errorf("after taking one out, the focus is on %q, not the next one's way out", f.Name)
	}
}

// Spaces of any kind are nothing written: Send stays idle.
func TestDirectionNewSpacesAreBlank(t *testing.T) {
	noClaude(t)
	a, _ := newTestApp(t)
	a.Reduce = true
	tt := ui.NewTester(a.View, 1100, 700)
	settle(tt)
	tt.Key(ui.Cmd, ui.Key4)
	must(t, tt.Click(locales.DirectionsCreate()))
	settle(tt)
	tt.Type("  　")
	if send, ok := tt.AccessByRole(ui.RoleButton, locales.DirectionSend()); !ok || !send.Disabled {
		t.Fatalf("spaces alone let Send be pressed: found %v, disabled %v", ok, send.Disabled)
	}
}

// The seat takes the pointer within its round only: a click past it, on the shade over the card, puts the card away.
func TestDirectionNewSeatRound(t *testing.T) {
	a := &App{Reduce: true}
	tt := ui.NewTester(a.directionLayer, 740, 540)
	tt.Frame()
	a.dirs.form = &dirForm{}
	settle(tt)
	card, ok := tt.AccessByRole(ui.RoleDialog, locales.DirectionNewTitle())
	if !ok {
		t.Fatal("no card")
	}
	x, y := card.Bounds.X+card.Bounds.W/2, card.Bounds.Y
	tt.ClickAt(x, y-seatD/4) // in the round
	if a.dirs.form == nil {
		t.Fatal("a click in the seat put the card away")
	}
	tt.ClickAt(x+20, y-20) // past it
	if a.dirs.form != nil {
		t.Fatal("a click on the shade past the seat's round did not put the card away")
	}
}

// Idle, Send is drawn on the selected ground, not dimmed besides.
func TestDirectionSendIdleGround(t *testing.T) {
	a := &App{Reduce: true}
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Fill().Background(theme.Elevated).Children(func() {
			ui.Box(c.Key("swatch")).Absolute().Left(10).Top(10).Size(20, 20).Background(theme.Selected)
			ui.Column(c.Key("card")).Absolute().Left(60).Top(20).Width(composeW).Children(func() { a.newForm(c, &dirForm{}) })
		})
	}, 700, 300)
	tt.Frame()
	send, ok := tt.AccessByRole(ui.RoleButton, locales.DirectionSend())
	if !ok || !send.Disabled {
		t.Fatal("no idle Send")
	}
	img := tt.Image()
	if got, want := img.RGBAAt(int(send.Bounds.X)+5, int(send.Bounds.Y)+14), img.RGBAAt(20, 20); got != want {
		t.Errorf("idle Send's ground is %v, the selected ground %v", got, want)
	}
}
