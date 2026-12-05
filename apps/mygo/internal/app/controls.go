package app

import (
	"strconv"
	"time"

	"github.com/egoist/mygo/ui"

	"trie/internal/motion"
	"trie/internal/theme"
)

// Controls: one look per kind of button, every state
// drawn. Keyboard focus shows at once, in the focus colour.

// pressing reports whether the pointer presses e, the keys aside: a button
// goes up a step while it does, nothing changing its shape (DESIGN.md 按下);
// an icon button's press rings out of its icon (dotIcon).
func (a *App) pressing(e ui.Element) bool { return e.Pressed() && !a.kbd }

// give shrinks a card or a passage the pointer presses a little, from the
// press on; under less motion it stays its size.
func (a *App) give(e ui.Element, scale float32) { a.giveBy(e, e, scale) }

// giveBy is give for e, pressed by way of b, a button laid over it.
func (a *App) giveBy(e, b ui.Element, scale float32) {
	p := ui.Pose{}
	if b.Pressed() && !a.kbd && !a.lessMotion {
		p.Scale = scale
	}
	e.AnimatePose(p, ui.Animation{Duration: motion.FadeIn, Ease: motion.Ease})
}

// slideGround builds list's selected ground in parent, under the item at
// to (both as the frame before laid them out, in window coordinates): one
// piece sliding between the items on Carry, its length going from the one
// item's to the other's on the same value.
// vertical says which way the list runs. At once from the keys, under less
// motion, and where it first shows (unslide).
func (a *App) slideGround(c *ui.Context, parent ui.Element, list any, to ui.Rect, vertical bool) {
	box := parent.LayoutBounds()
	if to.W <= 0 || box.W <= 0 {
		return // not laid out yet
	}
	if a.slides == nil {
		a.slides = map[any]*slide{}
	}
	r := ui.Rect{X: to.X - box.X, Y: to.Y - box.Y, W: to.W, H: to.H}
	lo, hi := r.Y, r.Y+r.H
	if !vertical {
		lo, hi = r.X, r.X+r.W
	}
	_, shown := a.slides[list]
	a.slides[list] = &slide{}
	g := ui.Box(c.Key(list)).Absolute().ZIndex(-1).Radius(6).Background(theme.Selected).IgnoreInput(true)
	var a0, a1 float32
	if !shown || a.kbd || a.still(c) {
		a0, a1 = g.Jump("lo", lo), g.Jump("hi", hi)
	} else {
		a0, a1 = g.AnimateTo("lo", lo, motion.Follow), g.AnimateTo("hi", hi, motion.Follow)
	}
	if vertical {
		g.Left(r.X).Width(r.W).Top(a0).Height(max(0, a1-a0))
	} else {
		g.Top(r.Y).Height(r.H).Left(a0).Width(max(0, a1-a0))
	}
}

// unslide forgets list's ground while it does not show, so that it next
// shows where it is at once.
func (a *App) unslide(list any) { delete(a.slides, list) }

// slide marks a list's selected ground as showing (slideGround).
type slide struct{}

type btnKind uint8

const (
	secondary btnKind = iota
	primary
	ghost
	danger
)

type btnOpt struct {
	kind     btnKind
	small    bool
	loading  bool
	disabled bool
	open     bool // what it opens shows: lit as pointed at, as a menu's trigger stays lit (定稿…)
	key      any
	trail    string // an icon after the words, 4 from them (去看看's arrow)
	lead     string // an icon before the words, 6 from them, the pill 4 narrower on its side (新建方向's plus)
	// words, when set, draws the words in place of label, in the colour
	// and weight given (摘录's 复制引文, whose wordings cross in place).
	words func(color ui.Color, weight int)
}

// button is a pill (DESIGN.md Buttons), as the subscribe pill is: primary
// and danger in their colour, the words dark and heavier; secondary on the
// quiet ground the pill has once subscribed; ghost the words alone, the
// ground showing under the pointer. Pointed at, the ground goes up a step,
// pressed another; the keyboard's focus is the focus ring.
func (a *App) button(c *ui.Context, label string, o btnOpt) ui.Element {
	key := o.key
	if key == nil {
		key = "btn:" + label
	}
	h, pad, size := float32(32), float32(16), float32(theme.Body)
	if o.kind == ghost {
		pad = 12
	}
	if o.small {
		h, pad, size = 24, 10, theme.Label
	}
	b := ui.ButtonBase(c.Key(key)).Label(label).Height(h).Padding(0, pad).Radius(h / 2).AlignItems(ui.Center).Justify(ui.Center).
		FontSize(size).LineHeight(16.0 / 13).Shrink(0).FocusRing(false)
	if o.small {
		b.LineHeight(16.0 / 12)
	}
	if o.lead != "" {
		b.Padding(0, pad, 0, pad-4)
	}
	busy := o.disabled || o.loading
	coloured := o.kind == primary || o.kind == danger
	if o.disabled {
		b.Disabled(true)
		if !coloured {
			b.Opacity(0.4)
		}
	}
	if o.loading {
		b.Busy(true)
	}
	hover := b.Hovered() && !busy
	down := a.pressing(b) && !busy
	ground, color, weight := theme.Selected, theme.Text, 400
	switch o.kind {
	case primary, danger:
		ground, color, weight = theme.Accent, theme.OnAccent, 600
		if o.kind == danger {
			ground = theme.Danger
		}
		switch {
		case o.disabled:
			// Not yet possible, it keeps its pill but loses its colour: a dimmed amber would still outshine
			// the buttons beside it.
			ground, color = theme.Selected, theme.Faint
		case down:
			ground = brighten(ground, 1.12)
		case hover:
			ground = brighten(ground, 1.06)
		}
	case ghost:
		ground, color = ui.Transparent, theme.Text2
		switch {
		case down:
			ground, color = theme.Selected, theme.Text
		case hover:
			ground, color = theme.Hover, theme.Text
		}
	default:
		switch {
		case down:
			ground = theme.Pressed
		case hover || o.open:
			ground = theme.FollowHover
		}
	}
	b.Background(b.AnimateColor("bg", ground, a.ease(motion.FadeIn)))
	if b.FocusVisible() {
		b.FocusRing(true)
	}
	textColor := b.AnimateColor("color", color, a.ease(motion.FadeIn))
	// Busy, the words make room for the loading mark where they stood, the pill keeping its width: the words fade out as
	// the mark fades in, and back (DESIGN.md 原地换内容).
	loads, wordsGo, markGo := float32(0), a.ease(motion.FadeIn), a.ease(motion.FadeOut)
	if o.loading {
		loads, wordsGo, markGo = 1, markGo, wordsGo
	}
	words, mark := b.AnimateTo("words", 1-loads, wordsGo), b.AnimateTo("mark", loads, markGo)
	return b.Children(func() {
		if o.words != nil {
			o.words(textColor, weight)
			return
		}
		if o.lead != "" {
			a.icon(c, o.lead, 16, false).Margin(0, 6, 0, 0).TextColor(textColor)
		}
		t := ui.Text(c, label).TextColor(textColor).FontWeight(weight).NoWrap()
		if o.trail != "" {
			a.icon(c, o.trail, 16, false).Margin(0, 0, 0, 4).TextColor(textColor)
		}
		if words < 1 {
			t.Opacity(words)
		}
		if mark > 0.001 {
			ui.Box(c.Key("loading")).Absolute().Left(0).Top(0).Right(0).Bottom(0).Center().Opacity(mark).Children(func() {
				a.loading(c, pick(o.small, 12, 16)).TextColor(textColor)
			})
		}
	})
}

// iconOpt is an IconButton's: its icon, its name, its tooltip; small is
// 24 square; active shows the selected ground (its panel open); lit lights
// the accent; glow shows the hover ground for a moment, as a layer it opened
// lands back in it; turn rotates the icon, in degrees.
type iconOpt struct {
	icon, label, tip         string
	small, active, lit, glow bool
	disabled, beside         bool
	turn                     float32
	// swap: the icon changes in place as the button's state does, the old fading out as the new fades in (swapWords).
	swap bool
}

// iconButton is ui/controls IconButton: 32 square (24 small), text-2 and the
// hover ground, the selected ground while active; tip is its tooltip.
func (a *App) iconButton(c *ui.Context, key any, icon, label, tip string, small, active bool) ui.Element {
	return a.iconBtn(c, key, iconOpt{icon: icon, label: label, tip: tip, small: small, active: active})
}

func (a *App) iconBtn(c *ui.Context, key any, o iconOpt) ui.Element {
	size := float32(32)
	if o.small {
		size = 24
	}
	b := ui.ButtonBase(c.Key(key)).Label(o.label).Size(size, size).Radius(6).Center().Shrink(0).FocusRing(false)
	if o.disabled {
		b.Disabled(true).Opacity(0.4)
	}
	hover := b.Hovered() && !o.disabled
	color, ground := theme.Icon, ui.Transparent
	switch {
	case o.active:
		color, ground = theme.Text, theme.Selected
	case hover || o.glow:
		color, ground = theme.Text, theme.Hover
	}
	fg := b.AnimateColor("fg", color, a.ease(motion.FadeIn))
	b.Background(b.AnimateColor("bg", ground, a.ease(motion.FadeIn))).TextColor(fg)
	if b.FocusVisible() {
		b.FocusRing(true)
	}
	in := b
	if o.disabled {
		in = ui.Element{}
	}
	b.Children(func() {
		if !o.swap {
			a.dotIcon(c, in, o.icon, 16, iconLook{lit: o.lit, turn: o.turn, ink: fg})
			return
		}
		ui.Box(c.Key("icon:"+o.icon)).Size(16, 16).Transition(a.swapWords(c)).Children(func() {
			a.dotIcon(c, in, o.icon, 16, iconLook{lit: o.lit, turn: o.turn, ink: fg})
		})
	})
	if o.tip != "" && !o.disabled {
		a.tip(c, b, o.tip, o.beside)
	}
	return b
}

// tip is the app's tooltip: a label, not a panel, below the
// element, or beside it in the sidebar; the first waits 550 ms.
func (a *App) tip(c *ui.Context, e ui.Element, text string, beside bool) {
	a.tipAt(c, e, e, text, beside)
}

// tipAt is tip for e, set by at: a sidebar row's parts tell theirs at the row's end. Each element's tip is its
// own: moving from one control to the next, the one tip fades out where it was as the next fades in by its own.
// Going while e stays, as the pointer leaves it or presses it, the tip fades out as a live overlay, built in its
// place among the window's overlays under its own key, rather than as the copy MyGo leaves of a gone overlay, which
// paints under all the others (under the viewer's shade); it fades where it last showed, whatever at does meanwhile,
// as a row moving under it. From the keys it is gone at once, leaving no copy. Faded out, it is built, unseen and
// without an exit, through the frame it faded out in, which may build more than once, and left out from the next.
// Gone with e, it leaves MyGo's copy.
func (a *App) tipAt(c *ui.Context, e, at ui.Element, text string, beside bool) {
	type tipLeft struct {
		out  bool      // its tip shows, or fades
		gone time.Time // the frame it faded out in
		last ui.Rect   // where it fades: where it last showed
	}
	s := ui.Local(e, "tip", func() tipLeft { return tipLeft{} })
	look := func(t ui.Element, to float32, fade time.Duration) ui.Element {
		t.Key(e.ID())
		t.AttachedOrigin().AttachEdgeMargin(8).Transition(a.tr(c, motion.Tip())).IgnoreInput(true).
			MaxWidth(300).Padding(4, 8).Radius(6).Background(theme.Elevated).FontSize(theme.Label).LineHeight(16.0/12).TextColor(theme.Text2).
			InsetShadow(0, 0, 0, 1, theme.Line).Shadow(0, 0, 0, 1, theme.ShadowEdge).Shadow(0, 4, 12, 0, theme.ShadowTip)
		t.Children(func() { ui.Text(c, text) })
		return t.Opacity(t.AnimateTo("shown", to, a.ease(fade)))
	}
	attach := func(t ui.Element) {
		if beside {
			t.AttachTo(at, ui.AnchorRight, ui.AnchorLeft).Margin(0, 0, 0, 6)
		} else {
			t.AttachTo(at, ui.AnchorBottom, ui.AnchorTop).Margin(6, 0, 0, 0)
		}
	}
	if ui.TooltipBase(c, e, func(t ui.Element) { attach(t); look(t, 1, motion.FadeIn) }).Valid() {
		*s = tipLeft{out: true}
		return
	}
	if !s.out || !s.gone.IsZero() && c.Now().After(s.gone) {
		*s = tipLeft{}
		return
	}
	ui.Overlay(c, func() {
		t := look(ui.Box(c).Absolute().Role(ui.RoleTooltip), 0, motion.FadeOut)
		if s.last.W <= 0 {
			s.last = t.LayoutBounds() // its tip's, under the same key, as the frame before laid it out
		}
		if s.last.W > 0 {
			t.Left(s.last.X).Top(s.last.Y)
		} else {
			attach(t) // not laid out yet
		}
		if a.kbd {
			t.Opacity(t.Jump("shown", 0))
		}
		if t.Settled("shown") {
			if s.gone.IsZero() {
				s.gone = c.Now()
			}
			t.Transition(ui.ElementTransition{}) // nothing left to go
			c.AnimationFrame()
		}
	})
}

// linkButton is an underlined action in a line of text (重试, 清除搜索).
func (a *App) linkButton(c *ui.Context, key any, label string, strong, disabled bool) ui.Element {
	b := ui.ButtonBase(c.Key(key)).Label(label).Radius(6).FocusRing(false)
	hover := b.Hovered() && !disabled
	color, line := theme.Text2, theme.Faint
	if strong {
		color = theme.Text
	}
	if hover {
		color, line = theme.Text, theme.Text2
	}
	if disabled {
		b.Disabled(true).Opacity(0.4)
	}
	if b.FocusVisible() {
		b.FocusRing(true)
	}
	return b.Children(func() {
		ui.Text(c, label).TextColor(b.AnimateColor("fg", color, a.ease(motion.FadeIn))).Underline().UnderlineOffset(3).
			DecorationColor(b.AnimateColor("line", line, a.ease(motion.FadeIn)))
	})
}

// kbd is a keycap (Kbd).
func kbd(c *ui.Context, key string) ui.Element {
	return ui.Text(c, key).MinWidth(20).Height(20).Padding(0, 4).Radius(6).Background(theme.Selected).TextAlign(ui.Center).
		FontSize(theme.Label).LineHeight(20.0/12).FontWeight(500).TextColor(theme.Text).InsetShadow(0, -1, 0, 0, theme.Line).NoWrap()
}

// segmented is Segmented: one choice of a few, the selected ground sliding
// between them on the shared spring.
func (a *App) segmented(c *ui.Context, key any, label string, options []string, chosen *int) ui.Element {
	frame := ui.Row(c.Key(key)).Height(32).Padding(2).Radius(6).InsetShadow(0, 0, 0, 1, theme.Line).FontSize(theme.Label).LineHeight(16.0 / 12).
		Role(ui.RoleRadioGroup).Label(label).Shrink(0)
	return frame.Children(func() {
		var at ui.Rect
		for i, o := range options {
			s := ui.ButtonBase(c.Key(o)).Role(ui.RoleRadio).Label(o).Checked(i == *chosen).Height(28).Padding(0, 12).Radius(6).Center().FocusRing(false)
			if s.Clicked() {
				*chosen = i
			}
			if i == *chosen {
				at = s.LayoutBounds()
			}
			color := theme.Text2
			if i == *chosen || s.Hovered() {
				color = theme.Text
			}
			if s.FocusVisible() {
				s.FocusRing(true)
			}
			s.Children(func() {
				ui.Text(c, o).TextColor(s.AnimateColor("fg", color, a.ease(motion.FadeIn)))
			})
		}
		a.slideGround(c, frame, segmentMatch{key}, at, false)
	})
}

type segmentMatch struct{ key any }

func sign(v float32) float32 {
	switch {
	case v > 0:
		return 1
	case v < 0:
		return -1
	}
	return 0
}

// stepper is Stepper: − value +, the digits rolling to the new value.
func (a *App) stepper(c *ui.Context, key any, label string, value *float32, lo, hi float32, less, more string) ui.Element {
	frame := ui.Row(c.Key(key)).Height(32).Padding(2).Radius(6).InsetShadow(0, 0, 0, 1, theme.Line).AlignItems(ui.Center).Role(ui.RoleGroup).Label(label).Shrink(0)
	return frame.Children(func() {
		minus := a.iconButton(c, "minus", "minus", less, "", false, false).Size(28, 28)
		if *value <= lo {
			minus.Opacity(0.4)
		}
		if minus.Clicked() && *value > lo {
			*value--
		}
		plusOff := *value >= hi
		// The size shows as a share of the default, 100%: one setting sets
		// Chinese at 17 and English at 20 (DESIGN.md Reading), so a size in
		// px would tell one language's alone.
		pct := int(*value/theme.ReadingSize*100 + 0.5)
		ui.Row(c).MinWidth(44).Padding(0, 4).Justify(ui.Center).AlignItems(ui.Center).FontSize(theme.Body).LineHeight(16.0 / 13).
			Label(strconv.Itoa(pct) + "%").Children(func() {
			a.count(c, pct, 16).AccessHidden(true)
			ui.Text(c, "%").FixedLineHeight(16).AccessHidden(true)
		})
		plus := a.iconButton(c, "plus", "add", more, "", false, false).Size(28, 28)
		if plusOff {
			plus.Opacity(0.4)
		}
		if plus.Clicked() && *value < hi {
			*value++
		}
	})
}

// count is a number whose digits roll to their new value, each place a
// one-line window onto 0–9 that slides over 300 ms along the one curve and
// stops at its place; lineH is the line's height.
func (a *App) count(c *ui.Context, n int, lineH float32) ui.Element {
	s := strconv.Itoa(n)
	row := ui.Row(c).Label(s).FontFeatures(theme.Numbers).Height(lineH)
	return row.Children(func() {
		for i := range len(s) {
			d := float32(s[i] - '0')
			// Keyed by place from the right, so 9 → 10 rolls the ones and adds the tens.
			ui.Box(c.Key(len(s) - i)).Height(lineH).ClipY().AccessHidden(true).Children(func() {
				col := ui.Column(c)
				var y float32
				if a.kbd || a.still(c) {
					y = col.Jump("y", -d)
				} else {
					y = col.AnimateTo("y", -d, motion.Follow)
				}
				col.Translate(0, y*lineH).Children(func() {
					for k := 0; k <= 9; k++ {
						ui.Text(c, strconv.Itoa(k)).Height(lineH).FixedLineHeight(lineH)
					}
				})
			})
		}
	})
}
