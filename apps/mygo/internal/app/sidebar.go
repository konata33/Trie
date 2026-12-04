package app

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/egoist/mygo/ui"

	"trie/internal/library"
	"trie/internal/locales"
	"trie/internal/motion"
	"trie/internal/theme"
)

// The sidebar: the tabs, the authors, and
// the tools at the foot. It changes in place as the pages cross.

var magColors = [5]ui.Color{theme.Text2, theme.Mag1, theme.Mag2, theme.Mag3, theme.Mag4}

func (a *App) sidebar(c *ui.Context) {
	side := ui.Column(c.Key("side")).Width(232).Shrink(0).FillHeight().Background(theme.Sidebar).BorderWidth(0, 1, 0, 0).
		BorderColor(theme.LineSoft).Padding(46, 12, 12, 12).ClipX().Role(ui.RoleNavigation).Label(locales.SidebarRegion())
	side.Children(func() { a.sideParts(c, side) })
}

func (a *App) sideParts(c *ui.Context, side ui.Element) {
	cur, tab := a.current(), a.tabOf()
	authorOn := ""
	if cur.kind == "author" {
		authorOn = cur.id
	}
	var tabAt map[string]ui.Rect
	bar := ui.Row(c.Key("tabs")).Gap(4).Role(ui.RoleNavigation).Label(locales.SidebarTabs())
	bar.Children(func() {
		cr := a.carry(c, bar, tab, true, motion.Carry) // the ground goes on its own way (sideGround)
		var iconAt map[string]ui.Rect
		tabAt, iconAt = map[string]ui.Rect{}, map[string]ui.Rect{}
		for _, t := range tabs {
			tabAt[t.kind], iconAt[t.kind] = a.tabButton(c, t.kind, t.label(), t.icon, tab == t.kind, cr)
		}
		// The amber itself on its way, over both tabs.
		if from, ok := iconAt[cr.from]; ok {
			fromDots, toDots := accentDots(tabIcon(cr.from), from), accentDots(tabIcon(cr.to), iconAt[cr.to])
			ui.Box(c.Key("flight")).Absolute().Left(0).Top(0).Right(0).Bottom(0).ZIndex(1).IgnoreInput(true).AccessHidden(true).
				Draw(func(p *ui.Painter, _ ui.Rect) { paintFlight(p, fromDots, toDots, cr.p) })
		}
	})
	var glows []sideGlow
	list := ui.Scroll(c.Key("authors")).Grow(1).Shrink(1).MinHeight(0).Margin(24, 0, 0, 0).Scrollbars(false)
	list.Children(func() {
		col := ui.Column(c).Gap(rowGap)
		col.Children(func() {
			var over ui.Rect
			rows := map[string]ui.Rect{}
			all := a.sideRows(c)
			place := "tab:" + tab
			if slices.ContainsFunc(all, func(r sideRow) bool { return r.au.src.ID == authorOn }) && a.writer(authorOn) != nil {
				place = "row:" + authorOn
			}
			// Resting on the current author's row, the selected ground is that row's own, so that it goes wherever the
			// row goes as the rows reorder.
			way := ui.Local(side, "way", func() groundWay { return groundWay{} })
			rest := way.to == place && way.k >= 0.999 && strings.HasPrefix(place, "row:")
			lift := a.sideLift(c, list, all)
			held := false
			for _, row := range all {
				id := row.au.src.ID
				r, hovered := a.authorRow(c, row.au, authorOn == id, row.p, rowLook{ground: rest && authorOn == id, lifted: lift(id)}, &held)
				rows[id] = r
				if hovered {
					over = r
				}
			}
			// The pointer's ground glides between the rows; the selected one is the sidebar's own.
			a.pointerGround(c, col, over, &a.layers.side)
			glows = a.sideGround(c, side, list, col, place, tab, rest, func(p string) ui.Rect {
				if id, ok := strings.CutPrefix(p, "row:"); ok {
					return rows[id]
				}
				return tabAt[strings.TrimPrefix(p, "tab:")]
			})
		})
	})
	// The selected ground while it is not resting on a row: under the tabs and the rows, over the gap between them.
	box := side.LayoutBounds()
	for i, g := range glows {
		ui.Box(c.Key(groundKey(i))).Absolute().ZIndex(-1).Radius(6).Background(theme.Selected).IgnoreInput(true).AccessHidden(true).
			Left(g.r.X-box.X).Top(g.r.Y-box.Y).Size(g.r.W, g.r.H).Opacity(g.o)
	}
	ui.Row(c.Key("foot")).AlignItems(ui.Center).Gap(4).Padding(12, 4, 0, 10).Children(func() {
		// Settings: the interface's language (the sheet), lit while open and until the sheet is back in it.
		going, _ := a.landing(c, "sheet")
		open := a.layers.sheet || going
		set := a.iconBtn(c, "settings", iconOpt{icon: "settings", label: locales.Settings(), tip: locales.Settings(), small: true, beside: true, active: open, lit: open}).
			KeyShortcuts(ui.Cmd, ui.KeyComma)
		a.layers.settingsAt = set.Bounds() // where the first-run panel goes back into
		if set.Clicked() {
			a.toggleSheet(set.Bounds())
		}
		ui.Box(c).Grow(1)
		add := a.iconBtn(c, "add-subscription", iconOpt{icon: "add", label: locales.SidebarFollowBlog(), tip: locales.SidebarFollowBlog(), small: true, beside: true,
			glow: a.landed(c, "dialog")})
		if add.Clicked() {
			a.openSubscribe(add.Bounds())
		}
		a.refreshButton(c)
	})
}

// partingRow is the row of an author just let go, kept a beat (120 ms) so
// their face can lift off it before it folds away; or, let go from its menu
// (dots), while it turns into dots reeled into its face (letGoRow) and then,
// closed up, while the notice offers 撤销, to come back in.
type partingRow struct {
	au           *author
	index        int
	start, until time.Time
	dots         bool

	h      float32       // the row's height as it set off
	strips []nameStrip   // its name in strips, once laid out
	name   ui.Rect       // where the name is
	last   time.Duration // when the last dot is in the face's point
}

type sideRow struct {
	au *author
	p  *partingRow // the author was just let go
}

// sideRows are the authors' rows: the authors, and those just let go where
// they were, for a beat, or as long as 撤销 is offered when they turn into
// dots; from the keys, or under less motion but for the dots' fade, they go
// at once.
func (a *App) sideRows(c *ui.Context) []sideRow {
	rows := make([]sideRow, 0, len(a.authors)+len(a.parting))
	for _, au := range a.authors {
		rows = append(rows, sideRow{au: au})
	}
	now := c.Now()
	var going []*partingRow
	for id, p := range a.parting {
		if p.start.IsZero() {
			p.start, p.dots, p.until = now, p.dots && !a.kbd, now.Add(120*time.Millisecond)
			if p.dots {
				p.until = now.Add(motion.UndoFor)
			}
		}
		if !p.dots && (a.kbd || a.still(c)) || !now.Before(p.until) || a.writer(id) != nil {
			delete(a.parting, id)
			delete(a.faceLeft, id)
			continue
		}
		c.After(p.until.Sub(now))
		going = append(going, p)
	}
	// Each was let go from the rows left after those let go before it: they
	// go back in the other way round.
	slices.SortFunc(going, func(x, y *partingRow) int { return y.start.Compare(x.start) })
	for _, p := range going {
		rows = slices.Insert(rows, min(p.index, len(rows)), sideRow{au: p.au, p: p})
	}
	return rows
}

// sideOrder is where each row stood in the build before, and until when a row going up past others is lifted.
type sideOrder struct {
	at   map[string]int
	lift map[string]time.Time
}

// sideLift tells the rows going over the others as they reorder (an author with an article newer than those above
// theirs): those going up past rows going down, while the standard spring takes them there, so that no name shows
// through another as they pass. list keeps the order.
func (a *App) sideLift(c *ui.Context, list ui.Element, rows []sideRow) func(id string) bool {
	o := ui.Local(list, "order", func() sideOrder { return sideOrder{at: map[string]int{}, lift: map[string]time.Time{}} })
	now := c.Now()
	down := false
	for i, r := range rows {
		if j, ok := o.at[r.au.src.ID]; ok && i > j {
			down = true
		}
	}
	at := make(map[string]int, len(rows))
	for i, r := range rows {
		id := r.au.src.ID
		if j, ok := o.at[id]; ok && i < j && down && !a.kbd && !a.still(c) {
			o.lift[id] = now.Add(motion.CarryFor)
		}
		at[id] = i
	}
	o.at = at
	return func(id string) bool { return now.Before(o.lift[id]) }
}

// rowLook is how an author's row shows besides its author: whether the selected ground rests on it, and whether it
// goes over the other rows (sideLift).
type rowLook struct{ ground, lifted bool }

// tabCarry is the light that is one thing going from tab to tab: the
// tab it left, the one it goes to, and p, how far it is, which the ground, the two labels and the amber dots all go by;
// grounded, whether the ground showed as it set off.
type tabCarry struct {
	from, to string
	p        float32
	grounded bool
}

// carry is the light's way to tab on way, set off as tab changes; at once
// from the keys or under less motion. grounded says whether the ground shows.
func (a *App) carry(c *ui.Context, bar ui.Element, tab string, grounded bool, way ui.Animation) tabCarry {
	s := ui.Local(bar, "carry", func() tabCarry { return tabCarry{to: tab} })
	if s.to != tab {
		s.from, s.to, s.grounded = s.to, tab, grounded
		bar.Jump("carry", 0)
	}
	if a.kbd || a.still(c) {
		s.p = bar.Jump("carry", 1)
	} else {
		s.p = bar.AnimateTo("carry", 1, way)
	}
	if s.p >= 0.999 {
		s.from = ""
	}
	return *s
}

// groundWay is the sidebar's one selected ground (DESIGN.md The One Object Rule): on the current tab, or on the
// current author's row while it shows (to: "tab:home", "row:innei"). from is the place it set off from, or, set off
// on its way, none, where it showed then being at (in the window); at is also where from was last seen. k is how far
// it has come, shown where it showed, tab the tab it went with, carry whether it goes with the tabs' light, fade
// whether it fades rather than moves (less motion), gone what fades out where it showed as it set off fading, each
// from how opaque it was then, and out how far they have faded.
type groundWay struct {
	to, from, tab string
	at, shown     ui.Rect
	k, out        float32
	carry, fade   bool
	gone          []sideGlow
}

// sideGlow is a selected ground the sidebar draws over its tabs and the gap under them: where, in the window, and how
// opaque.
type sideGlow struct {
	r ui.Rect
	o float32
}

type groundKey int

// sideGround takes the selected ground to place under tab; rect is where a place is in the window, as the frame
// before laid it out (zero while it is not). From tab to tab it goes with the light (Carry), else on Follow, from
// where it is; from the keys and where it first shows it is there at once; under less motion what shows of it fades
// out where it is, each part from how opaque it shows, as it fades in there, and less motion coming on as it moves
// stops it where it is so. Resting on a row it is that row's own ground (rest, authorRow), but in the frame it
// lands, built in col under the row; else it returns the grounds for the sidebar to draw (sideGlow), a row's held to
// what shows of list.
func (a *App) sideGround(c *ui.Context, side, list, col ui.Element, place, tab string, rest bool, rect func(string) ui.Rect) []sideGlow {
	g := ui.Local(side, "way", func() groundWay { return groundWay{} })
	view := list.LayoutBounds()
	seen := func(p string) ui.Rect {
		r := rect(p)
		if strings.HasPrefix(p, "row:") && r.W > 0 {
			r = heldTo(r, view)
		}
		return r
	}
	still := a.still(c)
	if g.to != place || still && !g.fade && g.k < 0.999 {
		var gone []sideGlow
		if still && g.to != "" && !a.kbd {
			gone = g.showing()
		}
		if g.to != place {
			switch {
			case g.to == "" || a.kbd:
				g.from, g.at = "", ui.Rect{}
			case g.k >= 0.999:
				g.from, g.at = g.to, g.shown
			default:
				g.from, g.at = "", g.shown
			}
			g.carry, g.to = g.tab != tab, place
		}
		g.fade, g.gone, g.k, g.out = still, gone, 0, 0
		// Back where it still fades out, it fades in again from how it shows there.
		if r := seen(place); r.W > 0 {
			for i, f := range gone {
				if f.r == r {
					g.gone, g.k = slices.Delete(gone, i, i+1), f.o
					break
				}
			}
		}
		side.Jump("ground", g.k)
		side.Jump("gone", 0)
	}
	g.tab = tab
	to, from := seen(place), g.at
	if g.from != "" {
		if r := seen(g.from); r.W > 0 {
			from, g.at = r, r
		}
	}
	var k float32
	switch {
	case from.W <= 0 || a.kbd:
		k = side.Jump("ground", 1)
	case to.W <= 0:
		k, to = side.Jump("ground", g.k), from // where it goes is not laid out yet: it waits
	case g.fade:
		k = side.AnimateTo("ground", 1, motion.Fade(motion.FadeIn))
	case g.carry:
		k = side.AnimateTo("ground", 1, motion.Carry)
	default:
		k = side.AnimateTo("ground", 1, motion.Follow)
	}
	g.k = k
	var gone []sideGlow
	if len(g.gone) > 0 {
		g.out = side.AnimateTo("gone", 1, motion.Fade(motion.FadeOut))
		for _, f := range g.gone {
			if o := f.o * (1 - g.out); o > 0 {
				gone = append(gone, sideGlow{f.r, o})
			}
		}
		if g.out >= 1 {
			g.gone = nil
		}
	}
	switch {
	case to.W <= 0:
		return gone
	case g.fade && k < 1:
		g.shown = to
		return append([]sideGlow{{to, k}}, gone...)
	case k >= 0.999 && strings.HasPrefix(place, "row:"):
		g.shown = to
		if !rest {
			r, box := rect(place), col.LayoutBounds()
			ui.Box(c.Key("ground")).Absolute().ZIndex(-1).Radius(6).Background(theme.Selected).IgnoreInput(true).AccessHidden(true).
				Left(r.X-box.X).Top(r.Y-box.Y).Size(r.W, r.H)
		}
		return gone
	}
	g.shown = ui.Rect{X: lerpf(from.X, to.X, k), Y: lerpf(from.Y, to.Y, k), W: lerpf(from.W, to.W, k), H: lerpf(from.H, to.H, k)}
	return append([]sideGlow{{g.shown, 1}}, gone...)
}

// showing is what shows of the ground, where and how opaque, as last built.
func (g *groundWay) showing() []sideGlow {
	var parts []sideGlow
	if g.shown.W > 0 {
		o := float32(1)
		if g.fade {
			o = g.k
		}
		parts = append(parts, sideGlow{g.shown, o})
	}
	for _, f := range g.gone {
		parts = append(parts, sideGlow{f.r, f.o * (1 - g.out)})
	}
	return parts
}

// heldTo is what of r shows in view, top to bottom: out of it, a line at the edge it is past.
func heldTo(r, view ui.Rect) ui.Rect {
	top, bottom := max(r.Y, view.Y), min(r.Y+r.H, view.Y+view.H)
	if bottom < top {
		top = min(top, view.Y+view.H)
		bottom = top
	}
	return ui.Rect{X: r.X, Y: top, W: r.W, H: bottom - top}
}

// tabIcon is the icon of tab kind.
func tabIcon(kind string) string {
	for _, t := range tabs {
		if t.kind == kind {
			return t.icon
		}
	}
	return ""
}

// tabButton is a sidebar tab: its icon, and its label while current. The
// label opens and comes into focus out of 1.6px of blur, inside its own
// tab, as the light comes (cr), and closes as it leaves; the icons' amber
// stays icon-fill while the light is on its way. It returns where the frame
// before laid the tab and its icon out.
func (a *App) tabButton(c *ui.Context, kind, label, icon string, on bool, cr tabCarry) (tab, at ui.Rect) {
	b := ui.ButtonBase(c.Key("tab-"+kind)).Label(label).Height(32).Padding(0, 8).Radius(6).AlignItems(ui.Center).FocusRing(false)
	if on {
		b.Current(ui.CurrentPage)
	}
	if b.Clicked() {
		a.tab(c, kind)
	}
	hover := b.Hovered() && !on
	color, bg := theme.Icon, ui.Transparent
	switch {
	case on:
		color = theme.Text
	case hover:
		color, bg = theme.Text, theme.Hover
	}
	fg := b.AnimateColor("fg", color, a.ease(motion.FadeIn))
	b.Background(b.AnimateColor("bg", bg, a.ease(motion.FadeIn))).TextColor(fg)
	if b.FocusVisible() {
		b.FocusRing(true).FocusRingOffset(-2)
	}
	if !on {
		a.tip(c, b, label, true)
	}
	open := float32(0)
	switch {
	case cr.from != "" && kind == cr.to:
		open = cr.p
	case cr.from != "" && kind == cr.from:
		open = 1 - cr.p
	case on:
		open = 1
	}
	b.Children(func() {
		lit, jump := on && cr.from == "", !a.still(c)
		at = a.dotIcon(c, b, icon, 16, iconLook{lit: lit, jump: jump, ink: fg}).LayoutBounds()
		if kind == "directions" && a.dirs.run != nil {
			// A round runs: a quiet mark by the icon, breathing slowly, no count (PAGES.md 方向 离开); under less motion
			// it stays still.
			dot := ui.Box(c.Key("running")).Absolute().Top(6).Left(21).Size(6, 6).Radius(3).Background(theme.Text2).
				IgnoreInput(true).Label(locales.DirectionRunning())
			if !a.still(c) {
				// ponytail: 20 frames a second, as slow a breath needs no more, rather than the screen's rate for the
				// minutes a round runs; a compositor animation if MyGo gives one.
				breath := (2 * motion.Breathe).Milliseconds()
				dot.Opacity(0.35 + 0.65*breathe(float32(c.Now().UnixMilli()%breath)/float32(breath)))
				c.After(50 * time.Millisecond)
			}
		}
		if open > 0.001 {
			w := textWidth(label, theme.Body)
			ui.Box(c).Width((w + 7) * open).Height(19.5).ClipX().Children(func() {
				t := ui.Text(c, label).Absolute().Top(0).Left(7).NoWrap().Opacity(open)
				if bl := 1.6 * (1 - open); bl > 0.05 {
					t.Blur(bl)
				}
			})
		}
	})
	return b.LayoutBounds(), at
}

// textWidth is how wide s is in the system face at size.
func textWidth(s string, size float32) float32 { return textWidthIn(s, theme.Sans, size) }

// textWidthIn is how wide s is in family at size.
func textWidthIn(s, family string, size float32) float32 {
	g := ui.Shape(s, ui.Font{Family: family, Size: size})
	if len(g) == 0 {
		return 0
	}
	last := g[len(g)-1]
	return last.X + last.Advance
}

// authorRow is an author in the sidebar (AuthorRow): their face and name,
// brighter the more recently they wrote; ··· and a right click open the
// subscription menu. It returns its box and whether the pointer is on it,
// for the ground that glides between the rows (pointerGround). p is set
// while the author is being let go. held is set once a row folds or opens
// by hand (letGoRow, comeBack): the rows after it keep to the layout.
func (a *App) authorRow(c *ui.Context, au *author, on bool, p *partingRow, look rowLook, held *bool) (ui.Rect, bool) {
	id := au.src.ID
	row := ui.Row(c.Key("author:" + id)).Radius(6).AlignItems(ui.Start)
	// A row arriving opens its own height and comes into view on the standard spring, the rows below making room; one
	// leaving folds away on the follow spring, the rows below closing up after it. One let go from its menu has turned
	// into dots and closed up by then: it goes at once. The rows go to their new places on the standard spring (DESIGN.md
	// 增删和重排), but while a row above folds or opens by hand, which they follow as it does.
	tr := ui.ElementTransition{Animation: &motion.Carry, ExitDuration: motion.FollowFor, ExitEase: motion.FollowEase,
		Position: !*held, Width: true, Enter: &ui.Motion{Collapse: true}, Exit: &ui.Motion{Collapse: true}}
	t, dots, gone := time.Duration(0), false, false
	if p != nil && p.dots {
		tr.Exit = nil
		t, dots, gone = a.letGoRow(c, row, p)
		*held = *held || !gone && p.strips != nil && t > p.last+motion.LetGo.Wait
	} else if opens, back, bt := a.comeBack(c, row); opens {
		*held = true
	} else if back != nil {
		p, t, dots = back, bt, true
	}
	row.Transition(a.tr(c, tr))
	if p != nil {
		row.IgnoreInput(true)
	}
	if gone {
		return row.LayoutBounds(), false
	}
	hover := row.Hovered()
	switch {
	case look.lifted:
		// Over the rows it passes, on the sidebar's ground, lit as it would be.
		bg := theme.Sidebar
		if look.ground {
			bg = theme.Selected.Over(bg)
		} else if hover {
			bg = theme.Hover.Over(bg)
		}
		row.ZIndex(1).Background(bg)
	case look.ground:
		row.Background(theme.Selected)
	}
	if row.RightClicked() && a.layers.renaming != id {
		a.layers.menu = id
	}
	row.Children(func() {
		// Renaming, the field's ground comes in under the name where it stands, and goes once the name is kept (FadeIn,
		// FadeOut): where renameField's field is.
		renaming := a.layers.renaming == id && !dots
		field := ui.Box(c.Key("field")).Absolute().Left(10 + 18 + 10 - 4).Top(5).Right(4).Height(20).Radius(6).Background(theme.Field).ZIndex(-1).
			IgnoreInput(true).AccessHidden(true)
		fade := a.ease(motion.FadeOut)
		if renaming {
			fade = a.ease(motion.FadeIn)
		}
		field.Opacity(field.AnimateTo("shown", map[bool]float32{true: 1, false: 0}[renaming], fade))
		if renaming {
			a.renameField(c, au)
			return
		}
		b := ui.ButtonBase(c.Key("open")).Label(au.src.DisplayName).Grow(1).Shrink(1).MinWidth(0).MinHeight(30).Padding(5, 4, 5, 10).Gap(10).
			AlignItems(ui.Start).FocusRing(false)
		if on {
			b.Current(ui.CurrentPage)
		}
		if b.Clicked() {
			a.openAuthor(c, id)
		}
		// Resting on an author lays their page out, unseen (warm.go).
		if b.Hovered() && !a.kbd && !on {
			if a.hoverAuthor != id {
				a.hoverAuthor, a.hoverAuthorAt = id, c.Now()
			}
		} else if a.hoverAuthor == id && !a.pinned {
			a.hoverAuthor = ""
		}
		if b.FocusVisible() {
			row.FocusRing(true).FocusRingOffset(-2)
		}
		pending, failure := a.refresh.pending[id], a.failure(au)
		if pending {
			b.Opacity(b.AnimateTo("dim", 0.45, a.ease(motion.FadeIn)))
		} else {
			b.Opacity(b.AnimateTo("dim", 1, a.ease(motion.FadeIn)))
		}
		// A feed failing for over a day: its name turns danger, and pointing at it, or reaching it by the keys, says
		// since when and why, as Folo tells it. Read out, that comes first, then their latest.
		var says []string
		if failure != "" {
			since := failingSince(au.src, failure)
			says = append(says, since)
			a.tipAt(c, b, row, since, true)
		}
		if au.latest != "" {
			says = append(says, locales.SidebarLatest(au.latest))
		}
		if len(says) > 0 {
			b.Description(strings.Join(says, locales.CommonListSeparator()))
		}
		lit := on || hover || b.FocusVisible()
		b.Children(func() {
			chip := a.chip(c, au, lit)
			// One element has the face's Match at a time: the chip, but while
			// its author's page, or an article of it, shows (from the page's
			// second frame, coming from here: the face sets off with its name,
			// headFace), and as that page leaves for another (the face goes
			// with it). It flies only as the face comes back.
			leaving := a.left != nil && a.left.page == (page{"author", id}) && !a.chipFly[id]
			coming := a.came != nil && a.came.to == (page{"author", id}) && a.came.depth == motion.Deep && !c.Now().After(a.movedAt) &&
				a.flying("name:"+id)
			if (a.current() != (page{"author", id}) || coming) && !leaving && !dots {
				t := ui.ElementTransition{Match: faceMatch{id}}
				if a.chipFly[id] {
					t = motion.Back.Crossing().Shared(faceMatch{id})
					t.ScaleContent = true
				}
				chip.Transition(a.tr(c, t))
			}
			color := magColors[magnitude(au.days, a.fresh[id])]
			if lit {
				color = theme.Text
			}
			if failure != "" {
				color = theme.Danger
			}
			fg := b.AnimateColor("fg", color, a.ease(motion.FadeIn))
			name := sideName(c, au.src.DisplayName).Grow(1).Shrink(1).MinWidth(0).TextColor(fg)
			if failure != "" {
				// The mark sits right after the name, as Folo's does, so failing rows don't line their marks up.
				nw, _ := c.MeasureText(0, ui.Span{Text: au.src.DisplayName, Size: theme.Body})
				name.Grow(0).Basis(float32(math.Ceil(float64(nw))))
				b.Justify(ui.Start)
				a.dotIcon(c, ui.Element{}, "close", 12, iconLook{}).TextColor(fg).Margin(4, 0, 0, -6)
			}
			if dots {
				a.dissolve(c, p, t, b, chip, name, au.src.DisplayName, fg)
				return
			}
			// The name stays in its row as it flies to the page's head: what sets off is an unseen copy of it, so that the
			// flying one comes into sight as it leaves rather than over the row's own (end). Coming home from the head,
			// the face and the name fly into their places fading out, the row's own standing there meanwhile: no frame
			// without them. Where they rest in the row is as it last showed them at rest (flying, their boxes are MyGo's
			// on the way).
			rest := ui.Local(b, "rest", func() [2]ui.Rect { return [2]ui.Rect{} })
			bb := b.LayoutBounds()
			launch := sideName(c.Key("launch"), au.src.DisplayName).Absolute().Left(rest[1].X).Top(rest[1].Y).Width(rest[1].W).Opacity(0).
				AccessHidden(true).IgnoreInput(true)
			if f := a.flight("name:" + id); f != nil && f.at == (page{}) {
				a.end(launch, page{}, f.key)
			} else {
				a.end(name, page{}, "name:"+id)
			}
			if m := a.came; m == nil || m.chip != id || !a.flying("name:"+id) && !chip.Transitioning() && !name.Transitioning() {
				if cb, nb := chip.LayoutBounds(), name.LayoutBounds(); cb.W > 0 && nb.W > 0 {
					*rest = [2]ui.Rect{{X: cb.X - bb.X, Y: cb.Y - bb.Y}, {X: nb.X - bb.X, Y: nb.Y - bb.Y, W: nb.W}}
				}
			} else if r := *rest; r[1].W > 0 {
				chip.Opacity(0)
				name.Opacity(0)
				still := ui.Box(c.Key("still-chip")).Absolute().Left(r[0].X).Top(r[0].Y)
				ui.Local(still, "lit", func() bool { return still.Jump("dim", 0) == 0 }) // lit as it was, its page current
				a.chipFace(c, still, au, lit)
				sideName(c.Key("still-name"), au.src.DisplayName).Absolute().Left(r[1].X).Top(r[1].Y).Width(r[1].W).TextColor(fg)
			}
		})
		more := a.sourceMenu(c, "more", au.src, true).Absolute().Top(3).Right(4)
		show := hover || more.FocusVisible() || a.layers.menu == id
		k := more.AnimateTo("show", map[bool]float32{true: 1, false: 0}[show], a.ease(motion.FadeIn))
		// While ··· shows, and always on a failing row so its mark stays clear, a long name gives way 28 before the
		// row's end and ends in an ellipsis, as Notion's sidebar does, rather than running under ···: on the value ···
		// comes in by, its room at once under less motion.
		room := 28 * k
		switch {
		case failure != "":
			room = 28
		case a.still(c) && k > 0:
			room = 28
		}
		if room > 0 {
			b.Margin(0, room, 0, 0)
		}
		mc, mb := theme.Muted, ui.Transparent
		if more.Hovered() {
			mc, mb = theme.Text, theme.Selected
		}
		more.Opacity(k).Background(mb).TextColor(mc)
	})
	return row.LayoutBounds(), hover && !on
}

const (
	rowGap     = 2 // between the authors' rows
	stripWidth = 3 // a strip of a name turning into dots
)

// rowBack is how a row let go showed as it went, for it to come back from
// there (comeBack): its opacity, how open it was, and its full height; caught
// turning into dots, those dots and how far they had come, and when 撤销 came.
type rowBack struct {
	going, coming bool
	o, open, h    float32
	p             *partingRow
	t             time.Duration
	at            time.Time
}

// letGoRow carries on the row of an author let go from its menu (DESIGN.md
// 取消订阅), and returns how long since it set off and whether it turns into
// dots (dissolve), after which the rows below close up over it; or whether
// it is gone, closed up, an empty row kept where it was for 撤销 to bring
// it back in (comeBack). Under less motion it fades where it is instead,
// and the rows below close up at once.
func (a *App) letGoRow(c *ui.Context, row ui.Element, p *partingRow) (t time.Duration, dots, gone bool) {
	d := motion.LetGo
	t = c.Now().Sub(p.start)
	if p.h == 0 {
		p.h = row.LayoutBounds().H
	}
	back := ui.Local(row, "back", func() rowBack { return rowBack{} })
	*back = rowBack{going: true, open: 1, h: p.h}
	row.AccessHidden(true)
	still := a.still(c)
	if still && t >= d.Fade || !still && p.strips != nil && t >= p.last+d.Wait+d.Closing() {
		back.o, back.open = 0, 0
		row.Height(0).Margin(0, 0, -rowGap, 0)
		return t, false, true
	}
	c.AnimationFrame()
	if still {
		back.o = 1 - motion.Ease(through(t, d.Fade))
		row.Opacity(back.o)
		return t, false, false
	}
	if cl := d.Closed(t - p.last - d.Wait); p.strips != nil && cl > 0 {
		back.open = 1 - cl
		folded(row, p.h, cl)
	} else {
		back.o, back.p, back.t = 1, p, t
	}
	return t, true, false
}

// comeBack brings back a row let go and followed again before it was gone
// (撤销): it fades in where it is, and opens back to its height if it had
// begun to close, the rows below making room. Caught turning into dots before
// it began to close, it turns back the way it went instead, on the standard
// speed, what is left of the name staying as it is: it returns those dots and
// how far into them to draw (dissolve). It reports whether it opens.
func (a *App) comeBack(c *ui.Context, row ui.Element) (opens bool, dots *partingRow, t time.Duration) {
	back := ui.Local(row, "back", func() rowBack { return rowBack{} })
	if back.going {
		back.going, back.coming, back.at = false, true, c.Now()
		row.Jump("in", back.o)
		row.Jump("open", back.open)
	}
	if back.p != nil {
		if k := float32(c.Now().Sub(back.at)) / float32(min(back.t, motion.CarryFor)); back.t > 0 && k < 1 && !a.kbd {
			c.AnimationFrame()
			return false, back.p, time.Duration(float32(back.t) * (1 - motion.TravelEase(k)))
		}
		back.p = nil
	}
	if !back.coming {
		return false, nil, 0
	}
	in, open := row.AnimateTo("in", 1, a.ease(motion.FadeIn)), float32(1)
	if a.kbd || a.still(c) {
		row.Jump("open", 1)
	} else {
		open = row.AnimateTo("open", 1, motion.Carry)
	}
	row.Opacity(in)
	if open < 1 {
		folded(row, back.h, 1-open)
	}
	back.coming = in < 1 || open < 1
	return open < 1, nil, 0
}

// folded has row, h tall, folded away by k with the gap under it (0 open, 1 closed): what it gives up taken in whole
// pixels, first from its height, then from the gap, so that the rows below move by whole pixels as their words, drawn on
// whole pixels, do, rather than stepping a pixel late in the spring's tail.
func folded(row ui.Element, h, k float32) {
	gone := float32(math.Round(float64((h + rowGap) * k)))
	row.Height(max(0, h-gone)).Margin(0, 0, -max(0, gone-h), 0).ClipY()
}

type stripKey int

// dissolve turns an author's name into dots reeled into their face, t after
// they were let go (DESIGN.md 取消订阅). The face draws into its point. From
// its side, each strip of the name draws in toward its ink, a little soft,
// and fades as a dot grows there, in the name's ink; the dot is then reeled
// into the point, smaller and fainter on the way. Once the last is in, the
// point goes out. b, the row's button, its face and its name place it, as
// the frame before laid them out.
func (a *App) dissolve(c *ui.Context, p *partingRow, t time.Duration, b, face, name ui.Element, text string, ink ui.Color) {
	d := motion.LetGo
	bb, fb, nb := b.LayoutBounds(), face.LayoutBounds(), name.LayoutBounds()
	if p.strips == nil {
		// A name not laid out the frame before (it was being renamed) has
		// no strips: only the face goes.
		p.strips = []nameStrip{}
		if nb.W > 0 {
			p.strips = append(p.strips, nameStrips(text, nb.W, nb.H)...)
		}
		last := 0
		for i, s := range p.strips {
			if s.ink > 0 {
				last = i
			}
		}
		p.last = time.Duration(last)*d.Stagger + d.Grow + d.Reel
	}
	p.name = nb
	nx, ny := nb.X-bb.X, nb.Y-bb.Y
	fx, fy, fr := fb.X-bb.X+fb.W/2, fb.Y-bb.Y+fb.H/2, fb.W/2
	// The face shrinks into its point and lightens to its grey; the point
	// holds till the last dot is in, and goes out without swelling.
	point := inkDot{x: fx, y: fy}
	if sa := motion.Ease(through(t, d.Face)); sa < 1 {
		s := 1 - 0.8*sa
		face.TransformOrigin(0.5, 0.5).Scale(s, s)
		point.r, point.c, point.a = fr*s, theme.Mag2, sa*sa
	} else {
		face.Opacity(0)
		out := motion.Ease(through(t-p.last, d.Out))
		point.r, point.c, point.a = 0.2*fr+(0.2-0.2*fr)*out, theme.Mag2, 1-out
	}
	// What the wave has not reached is still the name, in one piece.
	cut := float32(-4)
	for i := range p.strips {
		if t < time.Duration(i)*d.Stagger {
			break
		}
		cut = float32(i+1) * stripWidth
	}
	name.ClipInset(-4, -4, -4, cut, 0)
	var dots []inkDot
	for i, s := range p.strips {
		e := p.drawn(t, i)
		if e <= 0 {
			break
		}
		x := float32(i) * stripWidth
		if e < 1 && s.ink > 0 {
			sc := 1 - 0.85*e
			sideName(c.Key(stripKey(i)), text).Absolute().Left(nx).Top(ny).Width(nb.W).Height(nb.H).TextColor(ink).
				ClipInset(-4, nb.W-x-stripWidth, -4, x, 0).TransformOrigin(s.cx/nb.W, s.cy/nb.H).Scale(sc, sc).
				Opacity(1 - unit((e-0.55)/0.45)).Blur(e)
		}
		q := motion.Ease(through(t-time.Duration(i)*d.Stagger-d.Grow, d.Reel))
		if s.dot && q < 1 {
			dots = append(dots, inkDot{x: nx + s.cx + (fx-nx-s.cx)*q, y: ny + s.cy + (fy-ny-s.cy)*q, r: 0.85 * e * (1 - 0.3*q), a: 1 - 0.6*q, c: ink})
		}
	}
	dots = append(dots, point)
	ui.Box(c.Key("dots")).Absolute().Left(0).Top(0).Right(0).Bottom(0).IgnoreInput(true).Draw(func(pt *ui.Painter, r ui.Rect) {
		for _, d := range dots {
			if d.r > 0 && d.a > 0 {
				pt.Fill(ui.Rect{X: r.X + d.x - d.r, Y: r.Y + d.y - d.r, W: 2 * d.r, H: 2 * d.r}, d.c.Alpha(d.a), d.r)
			}
		}
	})
}

// drawn is how far strip i of the name has drawn in toward its ink, t after
// the row set off: as far as its dot has grown.
func (p *partingRow) drawn(t time.Duration, i int) float32 {
	d := motion.LetGo
	return motion.Ease(through(t-time.Duration(i)*d.Stagger, d.Grow))
}

// share is how much of d has gone by t, from 0 to 1.
func through(t, d time.Duration) float32 { return unit(float32(t) / float32(d)) }

// nameStrip is a strip of a name turning into dots: where its ink centres,
// in the name's box, how much it holds, and whether a dot grows there.
type nameStrip struct {
	cx, cy, ink float32
	dot         bool
}

// nameStrips cuts s, as sideName sets it in a box w×h, into strips from its
// left, and finds the ink of each from the glyphs: their advances, and how
// high their letters reach (glyphInk). As in the study, a strip with less
// than 15% of the median strip's ink grows no dot.
func nameStrips(s string, w, h float32) []nameStrip {
	f := ui.Font{Family: theme.Sans, Size: theme.Body}
	type span struct {
		x, w float32
		r    rune
	}
	rs, line := []rune(s), []span{}
	for _, g := range ui.Shape(s, f) {
		if g.Cluster < len(rs) {
			line = append(line, span{g.X, g.Advance, rs[g.Cluster]})
		}
	}
	if n := len(line); n > 0 && line[n-1].x+line[n-1].w > w {
		// Cut short with an ellipsis, as it shows.
		ew, k, end := textWidth("…", theme.Body), 0, float32(0)
		for k < n && line[k].x+line[k].w <= w-ew {
			end, k = line[k].x+line[k].w, k+1
		}
		line = append(line[:k], span{end, ew, '…'})
	}
	if len(line) == 0 {
		return nil
	}
	m := f.Metrics()
	base := (h-m.Ascent-m.Descent)/2 + m.Ascent
	end := line[len(line)-1].x + line[len(line)-1].w
	out := make([]nameStrip, int(math.Ceil(float64(end/stripWidth))))
	masses := make([]float32, len(out))
	for i := range out {
		x0 := float32(i) * stripWidth
		x1 := x0 + stripWidth
		var ink, mx, my float32
		for _, g := range line {
			top, bottom := glyphInk(g.r)
			l, r := max(x0, g.x+0.1*g.w), min(x1, g.x+0.9*g.w)
			if top == bottom || r <= l {
				continue
			}
			k := (r - l) * (top - bottom)
			ink, mx, my = ink+k, mx+k*(l+r)/2, my+k*(base-f.Size*(top+bottom)/2)
		}
		if ink > 0 {
			out[i] = nameStrip{cx: mx / ink, cy: my / ink, ink: ink}
		}
		masses[i] = ink
	}
	slices.Sort(masses)
	median := masses[len(masses)/2]
	for i := range out {
		out[i].dot = out[i].ink > 0.15*median
	}
	return out
}

// glyphInk is how far a letter's ink reaches above its baseline and down to
// (below it, negative), in ems: near enough to find where a strip of it
// centres. A space has none.
func glyphInk(r rune) (top, bottom float32) {
	switch {
	case unicode.IsSpace(r):
		return 0, 0
	case r >= 0x2E80: // CJK and the like fill the square
		return 0.84, -0.08
	case strings.ContainsRune("gpqy", r):
		return 0.53, -0.21
	case r == 'j':
		return 0.72, -0.21
	case strings.ContainsRune("bdfhiklt", r), unicode.IsUpper(r), unicode.IsDigit(r):
		return 0.72, 0
	case unicode.IsLower(r):
		return 0.53, 0
	case strings.ContainsRune(".,…", r):
		return 0.12, -0.06
	case strings.ContainsRune("-–—~", r):
		return 0.34, 0.24
	case strings.ContainsRune("()[]{}/\\|", r):
		return 0.78, -0.2
	case strings.ContainsRune("'\"‘’“”`", r):
		return 0.72, 0.5
	}
	return 0.6, 0
}

// chip is an author's face in the sidebar: their site's icon, toned for the
// dark interface and dimmed at rest, or their initial.
func (a *App) chip(c *ui.Context, au *author, lit bool) ui.Element {
	box := ui.Box(c.Key("chip-"+au.src.ID+"-"+strconv.Itoa(a.chips[au.src.ID]))).Margin(1, 0, 0, 0)
	// A face on its way here from Explore: the place stays hidden until it lands, then lights once.
	a.chipAt[au.src.ID] = box.LayoutBounds()
	if a.flyingTo("chip:"+au.src.ID) || a.faceLeft[au.src.ID] {
		box.Opacity(0)
	}
	return a.chipFace(c, box, au, lit)
}

// chipFace draws an author's chip in box.
func (a *App) chipFace(c *ui.Context, box ui.Element, au *author, lit bool) ui.Element {
	ic := a.iconOf(au.src)
	box.Size(18, 18).Radius(9).Background(theme.Selected).Center().ClipX().ClipY().Shrink(0)
	return box.Children(func() {
		if ic == nil {
			ui.Text(c, initial(au.src.DisplayName)).FontSize(theme.Label).FontWeight(600).TextColor(theme.Text2).LineHeight(1)
			a.landedLight(c, "chip:"+au.src.ID, 9)
			return
		}
		pad := float32(0)
		if ic.inset {
			pad = 18 * 0.12
		}
		ui.Image(c, ic.toned).Fit(ui.Cover).Absolute().Left(pad).Top(pad).Right(pad).Bottom(pad).Radius(9)
		// At rest the face is dimmed (saturate(0.55) brightness(0.92)); it
		// clears over 220 ms as the row is pointed at or current.
		if dim := box.AnimateTo("dim", map[bool]float32{true: 0, false: 1}[lit], a.ease(motion.FadeIn)); dim > 0.001 {
			ui.Image(c, ic.dim).Fit(ui.Cover).Absolute().Left(pad).Top(pad).Right(pad).Bottom(pad).Radius(9).Opacity(dim)
		}
		a.flare(c, au.src.ID)
		a.landedLight(c, "chip:"+au.src.ID, 9)
	})
}

// renameField renames an author in their row, as in Finder: Enter or
// leaving the field keeps the name, Esc keeps the old one.
func (a *App) renameField(c *ui.Context, au *author) {
	ui.Row(c).Grow(1).MinHeight(30).Padding(5, 4, 5, 10).Gap(10).AlignItems(ui.Start).Children(func() {
		a.chip(c, au, true)
		// Its ground is the row's (authorRow), which fades in and out where it stands.
		in := ui.TextInputBase(c.Key("rename"), &a.layers.name).Label(locales.SidebarRenameField()).MaxLength(40).Grow(1).Height(20).Margin(0, 0, 0, -4).Padding(0, 4).
			Radius(6).LineHeight(20.0 / 13).AutoFocus().FocusRing(true).FocusRingOffset(0)
		switch {
		case in.Submitted():
			a.rename(au.src, a.layers.name)
		case in.OverlayShortcut(0, ui.KeyEscape):
			a.layers.renaming = ""
		case in.FocusLeft():
			a.rename(au.src, a.layers.name)
		}
	})
}

func (a *App) rename(src *library.Source, name string) {
	a.layers.renaming = ""
	if name = trimSpace(name); name != "" && name != src.DisplayName {
		a.mutate(library.RenameSource{ID: src.ID, Name: name}, nil)
	}
}

// refreshButton is the foot's refresh: its icon turns only while a refresh
// runs, and when it ends keeps its speed until a little short of upright,
// then slows evenly to rest there (900 ms a turn, 100° of braking). Under less motion it stays still, its accent lit.
func (a *App) refreshButton(c *ui.Context) {
	r := &a.refresh
	label := locales.CommonRefresh()
	if r.busy {
		label = locales.CommonRefreshing()
	}
	b := a.iconBtn(c, "refresh", iconOpt{icon: "refresh", label: label, tip: locales.CommonRefresh(), small: true, lit: r.busy, beside: true,
		turn: r.angle(c, a.still(c)), disabled: len(a.authors) == 0})
	b.Busy(r.busy)
	if b.Clicked() && !r.busy && len(a.authors) > 0 {
		a.refreshFeeds(false)
	}
}

const (
	turnPeriod = motion.Turn
	brakeDeg   = 100.0
)

// angle is where the refresh icon is turned to now, asking for frames while it moves.
func (r *refreshState) angle(c *ui.Context, still bool) float32 {
	now := c.Now()
	if still {
		return 0
	}
	if r.busy {
		if r.spinAt.IsZero() {
			r.spinAt, r.stopAt = now.Add(-time.Duration(r.rest/360*float64(turnPeriod))), time.Time{}
		}
		c.AnimationFrame()
		return float32(float64(now.Sub(r.spinAt)) / float64(turnPeriod) * 360)
	}
	if r.spinAt.IsZero() {
		return 0
	}
	if r.stopAt.IsZero() {
		r.stopAt = now
		r.from = float64(now.Sub(r.spinAt)) / float64(turnPeriod) * 360
	}
	from := r.from
	rest := float64(int((from+brakeDeg)/360)+1) * 360
	if int(from+brakeDeg)%360 == 0 {
		rest = from + brakeDeg
	}
	coast := (rest - brakeDeg - from) / 360 * float64(turnPeriod)
	brake := 2 * brakeDeg / 360 * float64(turnPeriod)
	t := float64(now.Sub(r.stopAt))
	switch {
	case t < coast:
		c.AnimationFrame()
		return float32(from + t/float64(turnPeriod)*360)
	case t < coast+brake:
		c.AnimationFrame()
		k := (t - coast) / brake
		return float32(rest - brakeDeg + brakeDeg*float64(motion.Brake(float32(k))))
	}
	r.spinAt, r.rest = time.Time{}, 0
	return 0
}
