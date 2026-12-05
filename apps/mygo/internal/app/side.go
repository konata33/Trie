package app

import (
	"math"
	"time"

	"github.com/egoist/mygo/ui"

	"trie/internal/locales"
	"trie/internal/motion"
	"trie/internal/theme"
)

// The sidebar folded away (DESIGN.md Navigation 收起侧栏). Its button stays right of the traffic lights whether the
// sidebar shows or not, and ⌃⌘S does what it does. Folding, the sidebar goes off to the left on the follow spring as the
// content area widens with it, the pages laid out anew as it goes, and the top bands keep clear of the button
// (clearOfSide); unfolding, the other way round; from the keys and under less motion, at once. Folded, the pointer
// resting on the window's left edge under the top band slides it back out over the page, which stays as it is, until
// the pointer goes off it to the right or a page changed from it has crossed; under less motion it fades in and out
// where it stands.

const (
	sideW    = 232 // the sidebar
	sideTop  = 52  // the top band: below it the window's edge slides the sidebar out
	sideEdge = 4   // the window's edge the pointer rests on
	sideAway = 24  // how far right of the sidebar slid out the pointer goes for it to slide back
	sideGap  = 12  // round the button: from the traffic lights, and to what the top bands hold
	sideFade = 32  // how far from the window's edge the sidebar slid out casts its shadow whole
	// The line the window's top keeps: through the middle of the pages' top bands (band: 14 down, 32 tall), the traffic
	// lights (main.go) and the sidebar's button.
	bandMid = 30
	// The sidebar's room at its top for the window's controls: its tabs as far under the traffic lights as they ever
	// were.
	sideHead = 55
)

// The sidebar's button: two chevrons side by side, made of dots, the leading one's point the accent: pointing left,
// to fold the sidebar away, while it shows; pointing right, to bring it back, folded. Every dot on a whole pixel at
// 16, about 3 apart.
func init() {
	fold := []dot{{x: 7, y: 4}, {x: 5, y: 6}, {x: 3, y: 8, acc: true}, {x: 5, y: 10}, {x: 7, y: 12},
		{x: 12, y: 4}, {x: 10, y: 6}, {x: 8, y: 8}, {x: 10, y: 10}, {x: 12, y: 12}}
	var left, right []dot
	for _, d := range fold {
		left = append(left, dot{x: d.x / 16, y: d.y / 16, r: 1.0 / 16, a: 1, acc: d.acc})
		right = append(right, dot{x: (16 - d.x) / 16, y: d.y / 16, r: 1.0 / 16, a: 1, acc: d.acc})
	}
	iconDots16["sideFold"], iconDots16["sideUnfold"] = left, right
}

// sideFold is the sidebar folded away, beyond prefs.SideHidden: whether it is slid out over the page, since when, and
// where the pointer was across the window, last seen while it was; whether the pointer was on the window's edge in the
// build before, and since when it rests there, having come to it; when it went off the sidebar slid out to the right.
// room is the content area's left, x the sidebar's, shows how far it shows and clear where the top bands' contents start
// at least, as this frame lays them out; moving while room is on its way to where it rests; over while the pointer is on
// the sidebar's button; asked and byKey describe a pending toggle from the menu bar (FoldSidebar).
type sideFold struct {
	out                        bool
	outAt                      time.Time
	px                         float32
	edge                       bool
	edgeAt, awayAt             time.Time
	room, x, shows, clear      float32
	moving, over, asked, byKey bool
}

// foldSide folds the sidebar away or brings it back, kept with the prefs: the app opens again as the reader left it.
// Brought back while slid out, it stays where it is as the content area makes room beside it (sideLook).
func (a *App) foldSide() {
	p := a.prefs
	p.SideHidden = !p.SideHidden
	a.keepPrefs(p)
	s := &a.side
	s.edgeAt, s.awayAt = time.Time{}, time.Time{}
	if p.SideHidden {
		s.out = false
	}
	if a.opt.SideChanged != nil {
		a.opt.SideChanged()
	}
}

// SideHidden reports whether the sidebar is folded away. Call it on the window's thread.
func (a *App) SideHidden() bool { return a.prefs.SideHidden }

// FoldSidebar handles a native View menu action on the window's thread.
func (a *App) FoldSidebar(byKey, repeated bool) {
	if repeated {
		return
	}
	a.side.asked, a.side.byKey = !a.side.asked, byKey
	a.post(func() {}) // a frame
}

// contentW is how wide the content area is in this frame: the window less the sidebar's room, where its layout from
// the frame before (area) is a frame behind as the sidebar moves, and wrong for a frame as it goes or comes at once.
func (a *App) contentW(c *ui.Context) float32 {
	w, _ := c.Size()
	return w - a.side.room
}

// sideSeen reports whether the sidebar shows at rest: unfolded, or slid out.
func (a *App) sideSeen() bool { return !a.prefs.SideHidden || a.side.out }

// sidebar is the sidebar's button, first to the keys; the sidebar, first in the window's row, the content area's left
// at room, its right edge on it or, slid out, further right over the page, which stays where it is; and the window's
// edge that slides it out, folded.
func (a *App) sidebar(c *ui.Context) {
	a.sideButton(c)
	side := ui.Column(c.Key("side"))
	a.sidePeek(c, side)
	x, lift, shows := a.sideLook(c, side)
	side.Width(sideW).Shrink(0).FillHeight().MarginStart(x).MarginEnd(a.side.room-x-sideW).Background(theme.Sidebar).
		BorderWidth(0, 1, 0, 0).BorderColor(theme.LineSoft.Mix(theme.Line, lift)).Padding(sideHead, 12, 12, 12).ClipX().
		Role(ui.RoleNavigation).Label(locales.SidebarRegion())
	if x+sideW > a.side.room+0.5 {
		side.ZIndex(1) // over the page it reaches over
	}
	switch {
	case x <= 0.5-sideW:
		side.Invisible().AccessHidden(true) // gone: out of the pointer's, the focus' and screen readers' way
	case lift > 0.001:
		// Slid out over the page, a floating layer (DESIGN.md Elevation 浮层); its shadow fading as it nears the edge.
		k := lift * min(1, (x+sideW)/sideFade)
		r := 12 * lift
		side.Radius(0, r, r, 0).Shadow(0, 0, 0, 1, theme.ShadowEdge.Alpha(k)).Shadow(0, 12, 32, 0, theme.ShadowFloat.Alpha(k))
	}
	if shows < 1 {
		side.Opacity(shows)
	}
	side.Children(func() { a.sideParts(c, side) })
}

// sideLook is how the sidebar, side, stands in this frame. The content area's left, room, goes between the sidebar's
// width and none on the follow spring, at once after a key or under less motion, on whole points: what the pages hold
// stands on the same pixels from frame to frame, so that what MyGo keeps of it, as the fade of a list's edges (a mask it
// draws on the CPU), is not drawn again in every frame. The sidebar stands with its right edge
// on it, or, slid out, further right, as far as its own follow spring has come; under less motion, slid out, it stands
// where it rests and fades in and out (shows). lift is how far it floats over the page: whole slid out, less as the
// content area makes room beside it again.
func (a *App) sideLook(c *ui.Context, side ui.Element) (x, lift, shows float32) {
	s := &a.side
	still := a.still(c)
	w := float32(sideW)
	if a.prefs.SideHidden {
		w = 0
	}
	if a.kbd || still {
		s.room = side.Jump("room", w)
	} else {
		s.room = float32(math.Round(float64(side.AnimateTo("room", w, motion.Follow))))
	}
	s.moving = s.room != w
	// Unfolded slid out, it stays out until the content area has made room for it.
	if !a.prefs.SideHidden && s.out && s.room >= sideW-0.5 {
		s.out = false
	}
	to := map[bool]float32{true: 1}[s.out]
	x, shows = s.room-sideW, 1
	float := 1 - s.room/sideW
	switch {
	case still:
		fade := motion.FadeOut
		if s.out {
			fade = motion.FadeIn
		}
		if k := side.AnimateTo("shows", to, a.ease(fade)); (s.out || k > 0.001) && s.room < sideW {
			x, lift, shows = 0, float, k
		}
	default:
		var k float32
		if a.kbd {
			k = side.Jump("out", to)
		} else {
			k = side.AnimateTo("out", to, motion.Follow)
		}
		if k > 0.001 {
			x, lift = max(x, (k-1)*sideW), float
		}
	}
	s.x, s.shows = x, shows
	return x, lift, shows
}

// sidePeek slides the sidebar folded away out over the page once the pointer, come onto the window's left edge under
// the top band from the page or from outside the window, has rested there SideRest; and back once the pointer has been
// off it to the right, past sideAway, for SideLeave, or once a page changed from it has crossed. While the keyboard's
// focus is in it, or a menu, a name being changed, the settings or a dialog is open, it stays out. The edge is there
// whatever the sidebar does, so that the pointer resting on it as the sidebar folds or slides back is not taken for one
// coming to it. Shown, the sidebar's list starts 12 in, past its margin: the edge over that margin takes no wheel the
// list would.
func (a *App) sidePeek(c *ui.Context, side ui.Element) {
	s := &a.side
	now := c.Now()
	on := ui.Box(c.Key("side-edge")).Absolute().Left(0).Top(sideTop).Bottom(0).Width(sideEdge).ZIndex(2).AccessHidden(true).Hovered()
	came := on && !s.edge
	s.edge = on
	if !a.prefs.SideHidden {
		s.edgeAt, s.awayAt = time.Time{}, time.Time{}
		return
	}
	if !s.out {
		s.awayAt = time.Time{}
		switch {
		case !on:
			s.edgeAt = time.Time{}
			return
		case came:
			s.edgeAt = now
		case s.edgeAt.IsZero():
			return
		}
		if left := motion.SideRest - now.Sub(s.edgeAt); left > 0 {
			c.After(left)
			return
		}
		s.out, s.outAt, s.px, s.edgeAt = true, now, 0, time.Time{}
		return
	}
	// Where the pointer is across the window, moving over it or not: last seen over it.
	if x, _, in := c.Root().PointerPosition(); in {
		s.px = x
	}
	l := &a.layers
	switch {
	case l.menu != "" || l.renaming != "" || l.sheet || l.dialog != nil || a.keyFocus && side.FocusWithin():
		s.awayAt = time.Time{}
	case a.movedAt.After(s.outAt):
		if left := motion.CarryFor - now.Sub(a.movedAt); left > 0 {
			c.After(left)
		} else {
			a.sideBack()
		}
	case s.px <= sideW+sideAway:
		s.awayAt = time.Time{}
	case s.awayAt.IsZero():
		s.awayAt = now
		c.After(motion.SideLeave)
	case now.Sub(s.awayAt) >= motion.SideLeave:
		a.sideBack()
	default:
		c.After(motion.SideLeave - now.Sub(s.awayAt))
	}
}

// sideBack slides the sidebar slid out back.
func (a *App) sideBack() { a.side.out, a.side.awayAt = false, time.Time{} }

// sideButton is the way to fold the sidebar away or bring it back: 12 right of the traffic lights, where the window
// tells they end, or 12 in from its edge in full screen, where they hide; on the line through their middle and the top
// bands' (bandMid), over the sidebar and the page, wherever the sidebar is; its chevrons pointing the way it goes,
// turning in place as it does (iconOpt.swap), named for what it does, its tip saying so with ⌃⌘S. Past it, 12 on, the
// top bands' contents start at least (clearOfSide).
func (a *App) sideButton(c *ui.Context) {
	left := c.TitleBar().Left + sideGap
	label, tip, icon := locales.SidebarCollapse(), locales.SidebarCollapseTip(), "sideFold"
	if a.prefs.SideHidden {
		label, tip, icon = locales.SidebarExpand(), locales.SidebarExpandTip(), "sideUnfold"
	}
	b := a.control(a.iconBtn(c, "side-fold", iconOpt{icon: icon, label: label, tip: tip, small: true, swap: true})).
		Absolute().Left(left).Top(bandMid-12).ZIndex(3).KeyShortcuts(ui.Ctrl|ui.Cmd, ui.KeyS)
	// On a direction, the pointer coming to it, the board's card is about to widen or narrow, and the board cannot have
	// changed since: its still is taken again, ahead, as the pointer coming to the conversation's fold has it taken.
	if over := b.Hovered(); over != a.side.over {
		if a.side.over = over; over && a.page.kind == "direction" {
			a.dirs.touches++
			a.takeStill()
		}
	}
	if b.Clicked() {
		a.foldSide()
	}
	s := &a.side
	if s.asked {
		s.asked = false
		a.kbd = s.byKey
		a.foldSide()
	}
	s.clear = left + 24 + sideGap
}

// clearOfSide keeps a top band's contents clear of the sidebar's button while the content area reaches under it: band,
// the band's row, gets the room on its left that starts them 12 past the button with the sidebar folded away, in step
// with how far the sidebar has gone, so that they glide there along the follow spring with the rest of the page, slower
// than it, never under the button, rather than stopping short of it. Where the row starts is as the frame before laid it
// out, within the content area. Laid out for the first time there, it waits a frame unseen rather than showing under
// the button first.
func (a *App) clearOfSide(c *ui.Context, band ui.Element) ui.Element {
	s := &a.side
	gone := 1 - s.room/sideW
	if gone <= 0 {
		return band
	}
	b := band.LayoutBounds()
	if b.H <= 0 { // not laid out yet: a band is 52 high at least
		c.Invalidate()
		return band.Opacity(0)
	}
	if in := (s.clear - (b.X - a.area.X)) * gone; in > 0 {
		band.PaddingStart(in)
	}
	return band
}
