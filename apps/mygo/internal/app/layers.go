package app

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"trie/internal/library"
	"trie/internal/locales"
	"trie/internal/motion"
	"trie/internal/theme"
	"trie/internal/web"
)

// layers are what shows over the pages: the subscription menu, the add
// dialog, the shortcut sheet and the notices.
type layers struct {
	menu     string // the open subscription menu: a source's ID for its sidebar row's, headMenu+ID for its page's
	renaming string // the source being renamed in its row
	name     string // the name being typed

	dialog *subscribeForm
	sheet  bool
	opener ui.Rect // the button the dialog or the sheet grew out of
	in     time.Duration
	out    time.Duration
	grows  map[string]*grow // the surfaces of the layers opened by the pointer, by key
	land   landing          // the layer last gone back into what opened it
	hover  menuHover
	side   ui.Rect // where the sidebar's pointer ground is, in the authors' column
	nav    ui.Rect // where the settings column's pointer ground is

	section    int         // the settings' section showing: 通用, 集成, 存储
	store      storageView // 存储's numbers and covers (settings_storage.go)
	welcome    *welcome    // the first-run panel, showing or going (onboarding.go)
	asked      bool        // whether the first-run panel was looked for
	settingsAt ui.Rect     // the sidebar's settings button, as the frame before laid it out
}

// grow is a centred layer's surface going out of the button that opened it
// or back into it (motion.Grow), in window DIPs.
type grow struct {
	motion.Grow
	from, to ui.Rect // the button; the layer, as the frame before laid it out
	at       ui.Rect // where the surface is in this frame; going back, where it was as the layer closed
	run      uint64  // tells this opening from the one before, for the words' fade
	fresh    bool    // the surface starts this frame, at at: it shows where it starts
	home     bool    // the layer has come: the surface hides under it
	closing  bool    // closed before it came, it goes back with its words, since shut
	again    bool    // opened again on its way back: its words show as they went
	start    time.Time
	shut     time.Time
	lift     float32  // the layer's shadow: down by lift, blurred 8/3 of it
	shadow   ui.Color // and its colour
}

// landing is a layer going back into what opened it, which lights as it
// takes it back.
type landing struct {
	motion.Grow
	key string
	at  time.Time
}

// landing reports whether the layer key is on its way back into what
// opened it (going), and whether that is taking it back (landed), and keeps
// frames coming until it has.
func (a *App) landing(c *ui.Context, key string) (going, landed bool) {
	l := a.layers.land
	if l.key != key || l.at.IsZero() {
		return false, false
	}
	since := c.Now().Sub(l.at)
	if since > l.Out+motion.LandHold {
		return false, false
	}
	c.AnimationFrame()
	return true, l.Landed(since)
}

// landed is landing's second answer.
func (a *App) landed(c *ui.Context, key string) bool {
	_, l := a.landing(c, key)
	return l
}

// menuHover is the item under the pointer in the open menu, as the frame
// before found it (at) and as this frame finds it (next): one ground glides
// between the items.
type menuHover struct{ at, next, last ui.Rect } // last: where the ground is, in the panel

// headMenu marks the subscription menu of an author's page, so that it and
// the one on their sidebar row open on their own.
const headMenu = "head:"

// closeAll closes the menus as a page changes (sourceMenu.close()).
func (l *layers) closeAll() { l.menu = "" }

// sourceMenu is an author's subscription menu, out of
// its ··· button, which it returns: 重命名 / 在浏览器打开 / 取消订阅. small is the
// sidebar's 24 square trigger.
func (a *App) sourceMenu(c *ui.Context, key any, src *library.Source, side bool) ui.Element {
	slot := src.ID
	if !side {
		slot = headMenu + src.ID
	}
	open := a.layers.menu == slot
	m := ui.MenuBase(c.Key(key), &open)
	t := m.Trigger.Label(locales.SidebarWriterActions(src.DisplayName)).Size(24, 24).Radius(6).Center().FocusRing(false)
	if t.FocusVisible() {
		t.FocusRing(true).FocusRingOffset(-2)
	}
	// The menu opens on the press; while it is open, the middle dot is amber.
	ink := theme.Muted
	if t.Hovered() {
		ink = theme.Text
	}
	t.Children(func() { a.dotIcon(c, t, "more", 16, iconLook{lit: open, ink: ink}) })
	m.Popup(func(panel ui.Element) {
		a.menuPanel(c, panel)
		if side {
			panel.AttachTo(m.Trigger, ui.AnchorTopRight, ui.AnchorTopLeft).Margin(-3, 0, 0, 8)
		} else {
			panel.AttachTo(m.Trigger, ui.AnchorBottomLeft, ui.AnchorTopLeft).Margin(8, 0, 0, 0)
		}
		if a.menuItem(c, m.Item(), locales.SidebarRename(), false, "").Clicked() {
			a.layers.renaming, a.layers.name = src.ID, src.DisplayName
		}
		if a.menuItem(c, m.Item(), locales.CommonOpenInBrowser(), false, "openArrow").Clicked() {
			a.openExternal(c, src.HomeURL)
		}
		ui.Box(c).Height(1).Margin(4, 8).Background(theme.Line).AccessHidden(true)
		if a.menuItem(c, m.Item(), locales.CommonUnfollow(), true, "").Clicked() {
			a.unsubscribe(src)
		}
	})
	a.layers.menu = keepOpen(a.layers.menu, slot, open)
	return t
}

// menuPanel is a menu's look: elevated, a line edge, 12 corners,
// the floating shadow; it grows out of its trigger and leaves by fading.
func (a *App) menuPanel(c *ui.Context, panel ui.Element) ui.Element {
	panel.AttachedOrigin().Transition(a.tr(c, motion.Menu())).ObserveInput(a.observe).
		Width(176).Padding(4).Radius(12).Background(theme.Elevated).Border(1, theme.Line).
		Shadow(0, 0, 0, 1, theme.ShadowEdge).Shadow(0, 12, 32, 0, theme.ShadowFloat)
	a.menuGround(c, panel)
	return panel
}

// menuGround is the pointer's ground in the open menu (pointerGround).
// Built before the items, it goes where the frame before found the pointer.
func (a *App) menuGround(c *ui.Context, panel ui.Element) {
	h := &a.layers.hover
	h.at, h.next = h.next, ui.Rect{}
	at := h.at
	if !panel.Hovered() {
		at = ui.Rect{} // none from a menu before
	}
	a.pointerGround(c, panel, at, &h.last)
}

// pointerGround builds parent's one faint ground for the pointer, under the
// item at (in the window; zero for none): it fades in under the item the
// pointer comes to, glides to the next one on motion.Follow, and fades where
// it is as the pointer leaves. last keeps where it
// is, in parent. Not under the keys, which highlight their own way.
func (a *App) pointerGround(c *ui.Context, parent ui.Element, at ui.Rect, last *ui.Rect) {
	box := parent.LayoutBounds()
	on := at.W > 0 && box.W > 0 && !a.kbd
	if on {
		*last = ui.Rect{X: at.X - box.X, Y: at.Y - box.Y, W: at.W, H: at.H}
	}
	g := ui.Box(c.Key("pointer-ground")).Absolute().ZIndex(-1).Radius(6).Background(theme.Hover).IgnoreInput(true)
	shown := g.AnimateTo("o", map[bool]float32{true: 1, false: 0}[on], a.ease(motion.FadeIn))
	move := func(key string, to float32) float32 {
		if shown < 0.01 || a.still(c) {
			return g.Jump(key, to) // it comes in where the pointer is
		}
		return g.AnimateTo(key, to, motion.Follow)
	}
	r := *last // fading, it stays where it was
	g.Opacity(shown).Left(move("x", r.X)).Top(move("y", r.Y)).Width(move("w", r.W)).Height(move("h", r.H))
}

// menuItem is a menu's item: the pointer gets the faint ground gliding
// between the items (menuGround), the keyboard's highlight the selected
// ground and the focus ring.
func (a *App) menuItem(c *ui.Context, it ui.Element, label string, danger bool, trailing string) ui.Element {
	it.Label(label).Height(32).Padding(0, 8).Radius(6).Gap(8).AlignItems(ui.Center)
	switch {
	case it.Highlighted() && a.kbd:
		it.Background(theme.Selected).FocusRing(true).FocusRingOffset(-2)
	case it.Hovered():
		if h := &a.layers.hover; !a.kbd {
			h.next = it.LayoutBounds()
			if h.next != h.at {
				c.Invalidate() // the ground goes there in the next build
			}
		}
	}
	color := theme.Text
	if danger {
		color = theme.Danger
	}
	return it.Children(func() {
		ui.Text(c, label).TextColor(color)
		if trailing != "" {
			a.icon(c, trailing, 12, false)
		}
	})
}

// openExternal opens an http(s) address in the browser.
func (a *App) openExternal(c *ui.Context, raw string) {
	u, err := web.ParseURL(raw, nil)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Username != "" || u.Password != "" {
		a.fail(locales.ErrorAddressNotOpened())
		return
	}
	c.Services().OpenURL(u.Href())
}

// unsubscribe lets an author go at once; the notice offers 撤销. Their
// sidebar row turns into dots reeled into their face (letGoRow).
func (a *App) unsubscribe(src *library.Source) {
	id, name, face := src.ID, src.DisplayName, a.iconOf(src)
	a.mutate(library.SetSubscription{ID: id, Subscribed: false}, func() {
		if p := a.parting[id]; p != nil {
			p.dots = true
		}
		// Done where it is (PAGES.md 页与页之间): their page, and each way back to it, stays, as someone not
		// subscribed to, whose page has the pill where the menu was, read as far down as it was. Without such a page
		// (nothing of theirs to show), theirs goes: shown, for 首页; on the way back, from it.
		at := page{"author", id}
		as, ok := a.bylinePage(src)
		switch {
		case ok:
			a.lists[as.id] = a.list(id)
			for i := range a.from {
				if a.from[i] == at {
					a.from[i] = as
				}
			}
			if a.page == at {
				a.page = as
			}
		case a.page == at:
			a.page, a.from, a.came, a.left = page{kind: "home"}, nil, nil, nil
		default:
			a.from = slices.DeleteFunc(slices.Clone(a.from), func(p page) bool { return p == at })
		}
		a.notify(locales.NoticeUnfollowed(name), face, library.SetSubscription{ID: id, Subscribed: true})
	})
}

// fail shows an error notice, until it is closed.
func (a *App) fail(text string) {
	a.errText = text
	a.toast.add(toastItem{text: text, err: true})
}

func (a *App) toggleSheet(from ui.Rect) {
	if a.layers.sheet {
		a.layers.sheet = false
		return
	}
	a.layers.sheet, a.layers.opener, a.layers.in, a.layers.out = true, from, motion.CarryFor, motion.FollowFor
	if a.kbd {
		a.layers.opener = ui.Rect{}
	}
	a.growFrom("sheet", motion.DialogGrow, 12, theme.ShadowFloat)
}

func (a *App) openSubscribe(from ui.Rect) {
	a.layers.dialog = &subscribeForm{}
	a.layers.opener, a.layers.in, a.layers.out = from, motion.CarryFor, motion.FollowFor
	if a.kbd {
		a.layers.opener = ui.Rect{}
	}
	a.growFrom("dialog", motion.DialogGrow, 24, theme.ShadowDialog)
}

// growFrom has the layer key, opening, grow out of the button the pointer
// pressed (a.layers.opener): its surface, with the layer's shadow, lift down
// and in shadow's colour. The keys open it in place. Opened again on its way
// back, it turns from where it is (growKept).
func (a *App) growFrom(key string, g motion.Grow, lift float32, shadow ui.Color) {
	if a.layers.grows == nil {
		a.layers.grows = map[string]*grow{}
	}
	if a.layers.opener.W <= 0 {
		delete(a.layers.grows, key)
		return
	}
	was := a.layers.grows[key]
	if was != nil && was.closing {
		was.from = a.layers.opener
		return
	}
	run := uint64(1)
	if was != nil {
		run = was.run + 1
	}
	a.layers.grows[key] = &grow{Grow: g, from: a.layers.opener, at: a.layers.opener, run: run, fresh: true, lift: lift, shadow: shadow}
}

// buildLayers builds the dialog, the sheet and the notices.
func (a *App) buildLayers(c *ui.Context) {
	if a.warmed > 0 && a.warmed <= warmFrames && !a.opt.Sync {
		a.warmDialog(c)
	}
	open := a.layers.dialog != nil
	a.centred(c, "dialog", &open, motion.Dialog(), func(panel ui.Element) {
		// DESIGN.md dialog: elevated, 12px corners, the dialog shadow, 24 inside. Its height follows what it holds,
		// as an error or a preview comes, on the follow spring.
		panel.Width(480).Padding(24).Shadow(0, 0, 0, 1, theme.Line).Shadow(0, 24, 64, 0, theme.ShadowDialog).Label(locales.SubscribeTitle()).
			ClipY().Transition(a.tr(c, ui.ElementTransition{Animation: &motion.Follow, Height: true}))
	}, func() {
		ui.Text(c, locales.SubscribeTitle()).FontSize(theme.Subtitle).FontWeight(600).LineHeight(1.4).Margin(0, 0, 8, 0)
		if f := a.layers.dialog; f != nil {
			a.subscribeView(c, f)
		}
	})
	if !open && a.layers.dialog != nil {
		if a.layers.dialog.blocking() {
			open = true // a form that is saving waits until it is done
		} else {
			a.layers.dialog = nil
		}
	}
	if a.layers.welcome.showing() {
		a.layers.sheet = false // the first-run panel first
	}
	a.centred(c, "sheet", &a.layers.sheet, motion.Dialog(), func(panel ui.Element) {
		// The settings (settings.go): as wide whatever its section, as tall as what the section
		// holds, up to its most. Its top stays where the tallest would have it, so that changing
		// section the column of sections stands still and the panel grows or shrinks below it,
		// on the follow spring.
		w, h := c.Size()
		most := settingsHeight(h)
		panel.Absolute().Left((w-settingsW)/2).Top((h-most)/2).Width(settingsW).MaxHeight(most).
			FontSize(theme.Body).LineHeight(1.5).InsetShadow(0, 0, 0, 1, theme.Line).
			Shadow(0, 0, 0, 1, theme.ShadowEdge).Shadow(0, 12, 32, 0, theme.ShadowFloat).Label(locales.Settings()).ClipX().ClipY().
			Transition(a.tr(c, ui.ElementTransition{Animation: &motion.Follow, Height: true}))
	}, func() { a.settingsView(c) })
	a.directionLayer(c)
	a.welcomeView(c)
	if !a.layers.welcome.showing() && (!a.layers.sheet || a.layers.section != connectionsSection) {
		a.capture.links = agentLinks{gen: a.capture.links.gen, state: a.capture.links.state} // shown as known, read again as it shows
	}
	if !a.layers.sheet || a.layers.section != storageSection {
		a.layers.store.fresh = false // read again as it shows
	}
	a.viewerView(c)
	a.toasts(c)
}

// centred is a centred layer over the shade: it grows out of the button that opened it and shrinks back into it, the
// shade fading on its timing. Opened from the keyboard, it is simply there; closed from it, simply gone, leaving no
// copy, however it was opened. One the pointer opened has its surface come out of the button and go back into it
// instead (grow), built under the layer in its backdrop: closed at any time, the surface and the words on it go back
// as one piece. The backdrop, which takes the pointer's presses, covers the window all the while.
func (a *App) centred(c *ui.Context, key string, open *bool, t ui.ElementTransition, look func(ui.Element), content func()) {
	shown := ui.Local(c.Root(), layerShown(key), func() bool { return false })
	if *shown && !*open && a.kbd {
		c.DisableAnimations() // the frame it goes in: the copy it would leave goes too
	}
	*shown = *open
	g := a.layers.grows[key]
	if g != nil && a.still(c) {
		delete(a.layers.grows, key) // less motion: it comes into focus where it shows
		g = nil
	}
	if *open {
		ui.Overlay(c, func() {
			ui.Box(c.Key("shade-" + key)).Absolute().Left(0).Top(0).Right(0).Bottom(0).Background(theme.Shade).IgnoreInput(true).
				Transition(a.tr(c, motion.Shade()))
		})
	}
	if g != nil && !a.growKept(c, key, g, *open) {
		delete(a.layers.grows, key)
		g = nil
	}
	ui.DialogBase(c.Key(key), open, func(back, panel ui.Element) {
		back.ObserveInput(a.observe)
		// One Esc closes it, as the viewer's stage does: a tip its focus or the pointer shows, an overlay on top of it,
		// would take the first; around the focus, the layer takes it first. A menu in it has the focus in its own
		// overlay, and closes on its own Esc.
		if back.Shortcut(0, ui.KeyEscape) {
			*open = false
		}
		w, h := c.Size()
		var from ui.Rect // where it goes back from: its surface, or the layer once it has come
		if g != nil {
			// The layer and its surface are placed in back's frame, which comes back from where its copy was as the
			// layer opens again on its way back: the two go with it as one. Laid out anew then, the layer keeps the
			// place it had meanwhile.
			if b, o := panel.LayoutBounds(), back.LayoutBounds(); b.W > 0 {
				g.to = ui.Rect{X: b.X - o.X, Y: b.Y - o.Y, W: b.W, H: b.H}
			}
			from = g.to
			if !g.home {
				back.Children(func() { a.growSurface(c, g) })
				from = g.at
			}
		}
		growing := g != nil && !g.home && g.at.W > 0 && g.to.W > 0
		if g != nil {
			if !g.again {
				panel.Opacity(panel.Keyframes("words", g.WordsIn(), ui.KeyframeOptions{Run: g.run, NonMotion: true}))
			}
			if w > 0 && h > 0 {
				back.TransformOrigin((from.X+from.W/2)/w, (from.Y+from.H/2)/h) // for Away
			}
			if growing {
				// The layer rides on its surface, scaled whole to fit it, top centre on top centre.
				s := motion.Fit(g.to.W, g.to.H, g.at.W, g.at.H)
				panel.TransformOrigin(0.5, 0).Scale(s, s).Translate(g.at.X+g.at.W/2-g.to.X-g.to.W/2, g.at.Y-g.to.Y)
			}
		} else {
			back.TransformOrigin(motion.Origin(ui.Rect{W: w, H: h}, a.layers.opener)).Transition(a.tr(c, t))
		}
		panel.Radius(12).Background(theme.Elevated).TextColor(theme.Text)
		look(panel)
		if growing {
			panel.Background(ui.Transparent).NoShadow() // the surface under it is its paper until it has come
		}
		content()
		if g != nil {
			// How it goes is settled before it goes: the frame that closes it keeps the
			// transition of the frame before.
			back.Transition(a.tr(c, g.Away(g.from, from)))
		}
	})
}

// layerShown keys whether the centred layer of its name showed in the build before (centred).
type layerShown string

// growKept keeps g as its layer opens and closes, and reports whether it still holds. Closed, the layer goes back into
// the button as one piece (Away): its words and, if it had not come, its surface under them. Until it has, g stays as
// it was as the layer closed, so that the layer opened again meanwhile turns from there, its words showing. By the
// keys it is gone at once.
func (a *App) growKept(c *ui.Context, key string, g *grow, open bool) bool {
	now := c.Now()
	switch {
	case open && g.closing: // opened again on the way back
		g.closing, g.again, g.fresh = false, true, true
	case !open && !g.closing:
		if !a.kbd && g.to.W > 0 {
			a.layers.land = landing{Grow: g.Grow, key: key, at: now}
		}
		if a.kbd || g.home || g.to.W <= 0 {
			return false
		}
		g.closing, g.shut = true, now
	}
	if !g.closing {
		return true
	}
	left := g.Out - now.Sub(g.shut)
	if left > 0 {
		c.After(left)
	}
	return left > 0
}

// growSurface builds g's surface in its layer's backdrop, under the layer, from where it starts (g.at: the button, or
// where it was as the layer closed) to the layer, and keeps where it is in g.at; once it has come, the layer is its
// own paper.
func (a *App) growSurface(c *ui.Context, g *grow) {
	e := ui.Box(c.Key("grow")).Absolute().ZIndex(-1).Background(theme.Elevated).InsetShadow(0, 0, 0, 1, theme.Line).
		IgnoreInput(true).AccessHidden(true)
	target := g.to
	if target.W <= 0 {
		target = g.at // the layer is not laid out yet: the surface waits where it is
	}
	an := g.Surface()
	v := func(k string, from, to float32, a ui.Animation) float32 {
		if g.fresh {
			return e.Jump(k, from)
		}
		return e.AnimateTo(k, to, a)
	}
	x, y := v("x", g.at.X, target.X, an), v("y", g.at.Y, target.Y, g.Rise())
	w, h := v("w", g.at.W, target.W, an), v("h", g.at.H, target.H, an)
	// How far it has come, by its width: its corners, its shadow and, near
	// the button, its opacity go with it.
	var p float32
	if d := g.to.W - g.from.W; d != 0 {
		p = max(0, min(1, (w-g.from.W)/d))
	}
	g.at = ui.Rect{X: x, Y: y, W: w, H: h}
	e.Left(x).Top(y).Width(w).Height(h).Radius(6+6*p).Opacity(min(1, 3*p)).Shadow(0, g.lift*p, g.lift*8/3*p, 0, g.shadow)
	if g.fresh {
		g.fresh, g.start = false, c.Now()
		c.Invalidate() // it sets off in the next frame
		return
	}
	if e.Settled("x") && e.Settled("y") && e.Settled("w") && e.Settled("h") && g.to.W > 0 && c.Now().Sub(g.start) >= g.In {
		g.home = true // the words are in too
	}
}

// Notices: one at a time; a notice about someone carries their
// face; 4 s for news, 8 s while it offers 撤销, errors until closed. ⌘Z
// presses 撤销.
type toastItem struct {
	text   string
	face   *siteIcon
	undo   library.LibraryAction
	err    bool
	onUndo func() // as 撤销 is pressed, before what it saves is saved; alone, all 撤销 does
	onEnd  func() // offering 撤销, once 撤销 is gone, pressed or not: the notice closed, or changed into another
}

type toastState struct {
	queue   []toastItem
	undo    func()
	closing bool   // its undo ran by the keys or a named press: the notice closes in the next build
	end     func() // the onEnd of the notice showing, until it runs
}

func (t *toastState) add(it toastItem) { t.queue = append(t.queue, it) }

// ended runs the onEnd of the notice showing, once.
func (t *toastState) ended() {
	if end := t.end; end != nil {
		t.end = nil
		end()
	}
}

const (
	noticeFoot = 24 // the notices over the window's foot
	// Over a direction's board, they clear its 提交 bar, 40 tall artideckFoot over the foot, by 12: nothing covers the
	// board's tools (PAGES.md 方向 画板).
	noticeOverBoard = artideckFoot + 40 + 12
)

// notify shows a notice; undo, when not nil, is what 撤销 saves.
func (a *App) notify(text string, face *siteIcon, undo library.LibraryAction) {
	a.toast.add(toastItem{text: text, face: face, undo: undo})
}

// noticeRise is how a notice comes up from the window's foot: as motion.Toast() brings it, from below on Carry, but a
// whole pixel at a time, its pill and its words together. Moved by fractions, the words, which are drawn on whole
// pixels, would step their last pixel after the pill had all but stopped. It returns the notice's Transition without
// that move, and how far below its place the notice shows in this frame: from where Toast() starts it, the first time
// the notice shows; a notice changed into another stays where it is. From the keys, and under less motion, it shows
// where it rests, on its way up too, and stays there. Risen, it goes to a new width on the follow spring, as a box
// changing size does.
func (a *App) noticeRise(c *ui.Context, root ui.Element) (ui.ElementTransition, float32) {
	t := a.tr(c, motion.Toast())
	in := *t.Enter
	by := in.Y
	in.Y = 0
	t.Enter = &in
	risen := ui.Local(root, "risen", func() bool { return false })
	if a.kbd || a.still(c) {
		*risen = true
	}
	rise := func(k float32) float32 {
		return float32(motion.Carry.Spring.Progress(time.Duration(float64(k) * float64(riseFor))))
	}
	var y float32
	if !*risen {
		y = root.Keyframes("rise", []ui.Keyframe{{Value: by}, {At: riseFor, Value: 0, Ease: rise}})
	}
	if !a.kbd && (*risen || root.Settled("rise")) {
		t.Animation = &motion.Follow
	}
	return t, float32(math.Round(float64(y)))
}

// riseFor is how long a notice takes to come up, until Carry rests.
var riseFor = motion.Carry.Spring.SettleTime()

// noticeRoom has part, w wide, take its room in the pill out of nothing as it comes into a notice that showed the
// frame before, as one changes into another with a face or 撤销 the other had not, and give it back as it goes
// (going): its width and the pill's gap of 8 on its side toward the words (before them, lead, or after them) grow and
// close together on the follow spring, the pill's own as it goes to its new width, so that the words keep their room
// as both move, rather than being squeezed, covered or jumping. In a notice coming up, from the keys and under less
// motion, it takes its room at once. It returns how much of its room it takes, 1 once it has come.
func (a *App) noticeRoom(c *ui.Context, root, part ui.Element, w float32, lead, going bool) float32 {
	if fresh := ui.Local(part, "fresh", func() bool { return true }); *fresh {
		*fresh = false
		if root.LayoutBounds().W > 0 && !a.kbd && !a.still(c) {
			part.Jump("room", 0)
		}
	}
	to := float32(1)
	if going {
		to = 0
	}
	k := part.AnimateTo("room", to, motion.Follow)
	if k < 1 {
		part.Width(w * k).ClipX()
		if gap := -8 * (1 - k); lead {
			part.Margin(0, gap, 0, 0)
		} else {
			part.Margin(0, 0, 0, gap)
		}
	}
	return k
}

// noticeWords are a notice's words in box, w wide, in color. Changing into another notice's, the new come in at the
// same place in the pill as the old, its start, and the two go with the pill as it moves to its new width, the old
// fading out as the new fade in: MyGo's ContentTransition would hold the old where they were in the window, apart
// from the new, as the pill's edges move about its middle. Words changed again before they had come in, and those
// still going, each fade out from the opacity they show. Under less motion, the pill taking its new width at once,
// the old fade where they were, as ContentTransition has them; from the keys the new are there at once, the old gone.
func (a *App) noticeWords(c *ui.Context, box ui.Element, text string, color ui.Color, w float32) {
	line := func(key any, s string, color ui.Color, w float32) ui.Element {
		return ui.Text(c.Key(key), s).TextColor(color).SingleLine().Ellipsis("…").Width(w)
	}
	type said struct {
		text  string
		color ui.Color
		w     float32
		n     int  // its key, and that of its opacity on box
		fresh bool // it comes in from nothing
	}
	s := ui.Local(box, "said", func() []said { return []said{{text: text}} }) // the words going, then those shown
	if shown := (*s)[len(*s)-1]; shown.text != text {
		*s = append(*s, said{text: text, n: shown.n + 1, fresh: !a.still(c)})
	}
	if a.kbd || a.still(c) {
		*s = (*s)[len(*s)-1:]
	}
	shown := &(*s)[len(*s)-1]
	shown.color, shown.w = color, w
	if a.still(c) {
		box.Jump(shown.n, 1) // whole, to fade from as motion comes back
		l := line("now", text, color, w)
		if !a.kbd {
			l.ContentTransition(ui.ContentTransition{Animation: &ui.Animation{Duration: motion.FadeIn, Ease: motion.Ease}})
		}
		return
	}
	kept := (*s)[:0]
	for i, l := range *s {
		going := i < len(*s)-1
		var o float32
		switch {
		case going:
			if o = box.AnimateTo(l.n, 0, a.ease(motion.FadeOut)); box.Settled(l.n) {
				continue
			}
		case a.kbd:
			o = box.Jump(l.n, 1)
		default:
			if l.fresh {
				box.Jump(l.n, 0)
			}
			o = box.AnimateTo(l.n, 1, a.ease(motion.FadeIn))
		}
		l.fresh = false
		e := line(l.n, l.text, l.color, l.w).Opacity(o)
		if going {
			e.Absolute().Left(0).Top(0).AccessHidden(true)
		}
		kept = append(kept, l)
	}
	*s = kept
}

func (a *App) toasts(c *ui.Context) {
	if a.toast.closing {
		a.toast.closing = false
		c.CloseToast("notice")
	}
	for _, it := range a.toast.queue {
		// One notice at a time: a new one becomes the one showing, which
		// changes into it rather than leaving for it.
		t := ui.Toast{ID: "notice", Title: it.text, Timeout: motion.NoticeFor, Data: it}
		if it.err {
			t.Type, t.Timeout = "error", -1
		}
		a.toast.undo = nil
		a.toast.ended() // the notice showing changes into this one, its 撤销 gone
		a.toast.end = it.onEnd
		if it.undo != nil || it.onUndo != nil {
			undo, onUndo := it.undo, it.onUndo
			t.Action, t.Timeout = locales.CommonUndo(), motion.UndoFor
			done := false
			run := func() {
				// Once, by its button, ⌘Z or a named press; the notice goes with it.
				if done {
					return
				}
				done, a.toast.undo, a.toast.closing = true, nil, true
				switch {
				case undo != nil:
					// What it puts back on the page shows once the library has it back: a write that fails changes
					// nothing more.
					a.mutate(undo, onUndo)
				case onUndo != nil:
					onUndo()
				}
			}
			t.OnAction, a.toast.undo = run, run
			// The notice gone (its time, its ×, its 撤销), ⌘Z undoes nothing more. A notice changed into a new one does
			// not close: the new one's undo stays.
			t.OnClose = func() {
				a.toast.undo = nil
				a.toast.ended()
			}
		}
		c.AddToast(t)
	}
	a.toast.queue = nil
	foot := float32(noticeFoot)
	if p, v := a.dirs.pages[a.page.id], a.dirs.web; a.page.kind == "direction" && p != nil && p.link != "" && v != nil &&
		!v.IsDestroyed() && a.dirs.webOf == p.link {
		foot = noticeOverBoard // the direction's board shows in the web view
	}
	ui.ToastViewportBase(c, func(viewport ui.Element, toasts []ui.Toast) {
		viewport.Padding(0, 0, foot, 0).Justify(ui.End).AlignItems(ui.Center).Gap(8).Label(locales.NoticesRegion())
		for _, t := range toasts {
			it, _ := t.Data.(toastItem)
			tb := ui.ToastBase(c, t)
			color := theme.Text
			if t.Type == "error" {
				color = theme.Danger
			}
			tr, rise := a.noticeRise(c, tb.Root)
			tb.Root.Row().Padding(8, 8, 8, 16).Radius(12).Background(theme.Elevated).AlignItems(ui.Center).FontSize(theme.Body).
				Shadow(0, 0, 0, 1, theme.Line).Shadow(0, 0, 0, 2, theme.ShadowEdge).Shadow(0, 12, 32, 0, theme.ShadowFloat).
				Translate(0, rise).Transition(tr).Children(func() {
				// Changing into another notice, the pill goes to its new width as one piece, on its own Transition,
				// which lays out what it holds at each width on the way: the old words and the new cross at its start,
				// going with it, each keeping its width, shown or hidden by the room the pill gives them (noticeWords);
				// the close button rides on its edge; 撤销 and a face take their room out of nothing as they come
				// (noticeRoom). Going, 撤销 stays where it stood in the pill, which narrows about its middle: its edge
				// hides what of it it passes, as it does the words. A face going gives its room back as it fades, so
				// that the words after it close up rather than jump.
				room := float32(560 - 24 - 32)
				if it.face != nil {
					room -= 28
				}
				if t.Action != "" {
					room -= textWidth(t.Action, theme.Body) + 24
				}
				ui.Row(c.Key("pill")).Grow(1).Shrink(1).MinWidth(0).ClipX().Gap(8).AlignItems(ui.Center).Children(func() {
					face := ui.Local(tb.Root, "face", func() *siteIcon { return nil }) // the face shown, kept as it goes
					going := it.face == nil && *face != nil && !a.kbd && !a.still(c)
					if !going {
						*face = it.face
					}
					if f := *face; f != nil {
						slot := ui.Box(c.Key("face")).Height(20).Shrink(0).Center().Transition(a.fades(c))
						if k := a.noticeRoom(c, tb.Root, slot, 20, true, going); going {
							slot.Opacity(k)
							if slot.Settled("room") {
								*face = nil
								slot.Transition(ui.ElementTransition{}) // given back: nothing left to go
							}
						}
						slot.Children(func() {
							shown := a.face(c, f, "", 20)
							if going {
								return
							}
							a.noticeFace = shown.LayoutBounds()
							if a.tripping("notice") {
								shown.Opacity(0)
							}
						})
					}
					words := ui.Box(c.Key("words")).Grow(1).Shrink(1).MinWidth(0).ClipX()
					words.Children(func() { a.noticeWords(c, words, t.Title, color, min(textWidth(t.Title, theme.Body)+1, room)) })
					// 撤销 and × are keyed, so that each keeps the focus it has as the notice changes into one with or
					// without 撤销 or a face: the focus on × stays there, rather than going to a 撤销 just come.
					if t.Action != "" {
						// No padding of its own, which would hold it 16 wide as it comes: its words stand 8 in.
						c.Key("undo")
						act := tb.ActionButton().Height(24).Radius(6).AlignItems(ui.Center).FocusRing(false).Shrink(0).
							Transition(a.fades(c))
						a.noticeRoom(c, tb.Root, act, textWidth(t.Action, theme.Body)+16, false, false)
						if act.Hovered() {
							act.Background(theme.Hover)
						}
						if act.FocusVisible() {
							act.FocusRing(true).FocusRingOffset(-2)
						}
						act.Children(func() { ui.Text(c, t.Action).TextColor(theme.Accent).NoWrap().Margin(0, 8) })
					}
					c.Key("close")
					cl := tb.CloseButton().Label(locales.NoticeClose()).Size(24, 24).Radius(6).Center().FocusRing(false).Shrink(0)
					if cl.Hovered() {
						cl.Background(theme.Hover)
					}
					if cl.FocusVisible() {
						cl.FocusRing(true).FocusRingOffset(-2)
					}
					cl.TextColor(theme.Text2).Children(func() { a.icon(c, "close", 16, false) })
				})
				// How long the undo stays: a hairline along the foot that runs down.
				if left, total := tb.Left(), t.Timeout; left > 0 && total > 0 {
					ui.Box(c).Absolute().Left(16).Right(16).Bottom(0).Height(1).IgnoreInput(true).Children(func() {
						ui.Box(c).Height(1).WidthPercent(100 * float32(left) / float32(total)).Background(theme.Faint).Opacity(0.6)
					})
					c.AnimationFrame()
				}
			})
		}
	})
}

func trimSpace(s string) string { return strings.TrimSpace(s) }

// trip sends a face from (a window box) onto a place read every frame: the
// notice's face ("notice") or an author's in 收藏 ("shelf:<source ID>"), as
// what they stand for is let go of and put back (letGo). It flies
// as a face flies to the sidebar (faceFlight), and the place hides until
// it lands.
func (a *App) trip(img *ui.Bitmap, from ui.Rect, to string) {
	a.trips = append(a.trips, &faceFlight{img: img, from: from, to: to})
}

func (a *App) tripping(to string) bool {
	return slices.ContainsFunc(a.trips, func(f *faceFlight) bool { return f.to == to })
}

// tripTarget is where a trip heads, as the frame before laid it out.
func (a *App) tripTarget(to string) ui.Rect {
	if to == "notice" {
		return a.noticeFace
	}
	if id, ok := strings.CutPrefix(to, "shelf:"); ok && a.page == (page{kind: "favorites"}) {
		return a.shelfFaces[id]
	}
	return ui.Rect{}
}

// trips draws the faces on their way, over the window, along faceFlight's
// arc: 600 ms for a short hop up to 900 across the window.
func (a *App) tripsView(c *ui.Context) {
	now := c.Now()
	live := a.trips[:0]
	for i, f := range a.trips {
		to := a.tripTarget(f.to)
		if f.start.IsZero() {
			if to.W <= 0 {
				// The place is not laid out yet: wait for it, a few frames at most.
				if f.tries++; f.tries < 30 {
					live = append(live, f)
					c.AnimationFrame()
				}
				continue
			}
			f.start, f.last = now, to
			f.length = time.Duration(min(900, 600+math.Hypot(float64(to.X-f.from.X), float64(to.Y-f.from.Y))*0.35)) * time.Millisecond
		}
		if to.W > 0 {
			f.last = to
		}
		t := now.Sub(f.start)
		if t >= f.length {
			continue
		}
		p := float64(motion.Flight(float32(t) / float32(f.length)))
		x0, y0 := float64(f.from.X+f.from.W/2), float64(f.from.Y+f.from.H/2)
		x1, y1 := float64(f.last.X+f.last.W/2), float64(f.last.Y+f.last.H/2)
		cx, cy := (x0+x1)/2, math.Min(y0, y1)-math.Min(120, math.Hypot(x1-x0, y1-y0)*0.18)
		x := (1-p)*(1-p)*x0 + 2*(1-p)*p*cx + p*p*x1
		y := (1-p)*(1-p)*y0 + 2*(1-p)*p*cy + p*p*y1
		size := float64(f.from.W) + float64(f.last.W-f.from.W)*p
		ui.Image(c.Key("trip-"+strconv.Itoa(i)), f.img).Fit(ui.Cover).Absolute().Left(float32(x-size/2)).Top(float32(y-size/2)).
			Size(float32(size), float32(size)).Radius(float32(size/2)).Shadow(0, 10, 24, -8, theme.ShadowDialog).IgnoreInput(true).AccessHidden(true)
		live = append(live, f)
		c.AnimationFrame()
	}
	a.trips = live
}
