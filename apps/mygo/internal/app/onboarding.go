package app

import (
	"math"
	"strconv"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"trie/internal/locales"
	"trie/internal/motion"
	"trie/internal/theme"
)

// The first-run panel (PAGES.md 首次引导): shown once, as the app first opens
// a library folder, over the page out of focus behind the shade. Two steps
// under one illustration: what Trie is for, with the interface's language;
// then connecting the reader's AI. Finished or skipped, it is kept as seen and
// goes back as one piece into the settings button, where the connections live.

// welcome is the first-run panel's state: whether it shows, its step, whether
// it was finished or skipped, where the panel is, as the frame before laid it out, where
// its top stands for a window winH high, and the second step as a press on its foot found
// it, while the press lasts.
type welcome struct {
	open      bool
	step      int
	done      bool
	at        ui.Rect
	top, winH float32
	held      *footHold
}

// footHold is the second step as a press on one of its buttons found it: the agents
// listed and what the buttons did. It shows so until the press ends, so that a reading
// landing meanwhile neither moves the button pressed nor changes what it does.
type footHold struct {
	list        agentList
	offer, busy bool
}

func (w *welcome) showing() bool { return w != nil && w.open }

const (
	welcomeSteps = 2
	artW, artH   = 420, 240
)

// openWelcome shows the first-run panel at its first step.
func (a *App) openWelcome() {
	a.layers.asked = true
	a.layers.welcome = &welcome{open: true}
	a.layers.in, a.layers.out = motion.CarryFor, motion.FollowFor // the page behind goes out of focus as for a dialog
}

// welcomeView builds the first-run panel, and looks for it once: a library
// folder whose reader has not finished or skipped it. The app gives SetLocale;
// tests that leave it nil see the panel only when they ask for it (openWelcome).
func (a *App) welcomeView(c *ui.Context) {
	l := &a.layers
	if !l.asked {
		l.asked = true
		if a.opt.DataDir != "" && a.opt.SetLocale != nil && !a.opt.Play && !a.prefs.Welcomed {
			a.openWelcome()
		}
	}
	w := l.welcome
	if w == nil {
		return
	}
	if w.open {
		ui.Overlay(c, func() {
			ui.Box(c.Key("shade-welcome")).Absolute().Left(0).Top(0).Right(0).Bottom(0).Background(theme.Shade).IgnoreInput(true).
				Transition(a.tr(c, motion.Shade()))
		})
	}
	was := w.open
	ui.DialogBase(c.Key("welcome"), &w.open, func(back, panel ui.Element) {
		back.ObserveInput(a.observe)
		// It comes into focus where it shows, and goes back into the settings button as one piece
		// (motion.Grow's Away), fading as it goes; how it goes is settled in the frames before.
		t := motion.Dialog()
		t.Enter = motion.Popover().Enter
		if from := l.settingsAt; from.W > 0 && w.at.W > 0 {
			away := motion.DialogGrow.Away(from, w.at)
			t.Exit, t.ExitDuration, t.ExitEase = away.Exit, away.Duration, away.Ease
		}
		ww, wh := c.Size()
		if ww > 0 && wh > 0 && w.at.W > 0 {
			back.TransformOrigin((w.at.X+w.at.W/2)/ww, (w.at.Y+w.at.H/2)/wh)
		}
		back.Transition(a.tr(c, t))
		w.at = panel.LayoutBounds()
		// It shows in the window's middle and its top stays there: changing step, its height goes to the new one below
		// it on the quick spring, the illustration staying where it is (PAGES.md 首次引导 换步), as the settings' does. A
		// window of another height centres it again.
		switch {
		case w.at.H <= 0:
		case w.winH == 0:
			w.top, w.winH = w.at.Y, wh
		case w.winH != wh:
			w.top, w.winH = (wh-w.at.H)/2, wh
		}
		if w.winH > 0 {
			panel.Absolute().Left((ww - artW - 48) / 2).Top(w.top)
		}
		panel.Width(artW+48).Padding(24).Radius(12).Background(theme.Elevated).TextColor(theme.Text).FontSize(theme.Body).LineHeight(1.5).
			Shadow(0, 0, 0, 1, theme.Line).Shadow(0, 24, 64, 0, theme.ShadowDialog).Label(locales.WelcomeName()).
			ClipY().Transition(a.settles(c, ui.ElementTransition{Animation: &motion.Follow, Height: true}))
		a.welcomeContent(c, w)
	})
	if was && !w.open {
		a.finishWelcome(c) // Esc, or the shade: 跳过
	}
}

// settles is t, which moves or sizes the panel's parts, as the moment asks: at once from
// the keys and under less motion.
func (a *App) settles(c *ui.Context, t ui.ElementTransition) ui.ElementTransition {
	if a.still(c) {
		return motion.Instant(t)
	}
	return a.tr(c, t)
}

// welcomeContent is the illustration, the step's words and control, and the foot:
// the step's dots, then its two buttons, the primary last.
func (a *App) welcomeContent(c *ui.Context, w *welcome) {
	art := ui.Box(c.Key("art")).Size(artW, artH).Radius(10).ClipX().ClipY().AccessHidden(true)
	var p float32
	if a.kbd || a.still(c) {
		p = art.Jump("p", float32(w.step))
	} else {
		p = art.AnimateTo("p", float32(w.step), motion.Carry) // the travel spring, 0.5 s without bounce
	}
	art.Children(func() { onboardArt(c, ui.Rect{W: artW, H: artH}, p, a.still(c)) })
	var listed agentList
	ui.Column(c.Key(w.step)).Margin(24, 0, 0, 0).Transition(a.tr(c, swapInPlace())).Children(func() {
		title, line := locales.WelcomeTitle(), locales.WelcomeLine()
		if w.step == 1 {
			title, line = locales.WelcomeConnectTitle(), locales.WelcomeConnectLine()
		}
		ui.Text(c, title).FontSize(theme.Subtitle).FontWeight(600).LineHeight(1.4).Role(ui.RoleHeading)
		ui.Text(c, line).TextColor(theme.Text2).Margin(4, 0, 0, 0)
		ui.Box(c.Key("body")).Margin(24, 0, 0, 0).Children(func() {
			switch {
			case w.step == 0:
				a.languageRow(c)
			case w.held != nil:
				listed = a.agentRowsOf(c, &w.held.list)
			default:
				listed = a.agentRowsOf(c, nil)
			}
		})
	})
	// The foot goes down or up with the panel's foot as the step's content is taller or shorter.
	foot := ui.Row(c.Key("foot")).Margin(32, 0, 0, 0).AlignItems(ui.Center).Gap(8).
		Transition(a.settles(c, ui.ElementTransition{Animation: &motion.Follow, Position: true}))
	foot.Children(func() {
		a.welcomeDots(c, w.step)
		ui.Box(c).Grow(1)
		// The second step's primary connects the agents found, all at once, then finishes; 稍后 goes
		// once there is nothing left to connect. 完成 and 连接 are controls of their own: a press on
		// the one never lets go on the other. The buttons give way to the next ones where they stand
		// (DESIGN.md 原地换内容): the ghost's words as words do (swapWords), the primary fading into the
		// next primary, so that its pill never goes out.
		later, next, key := locales.WelcomeSkip(), locales.WelcomeContinue(), "continue"
		offer, busy := false, false
		if w.step == 1 {
			offer, busy = a.linkOffer()
			if h := w.held; h != nil {
				offer, busy = h.offer, h.busy
			}
			later, next, key = locales.WelcomeLater(), locales.WelcomeDone(), "done"
			switch {
			case offer || busy:
				next, key = locales.ConnectButton(), "connect"
			default:
				later = ""
			}
		}
		pressed := false
		if later != "" {
			lb := a.button(c, later, btnOpt{kind: ghost, key: "later:" + later}).Transition(a.swapWords(c))
			_, pressed = lb.PressedButton()
			if lb.Clicked() {
				a.finishWelcome(c)
			}
		}
		forward := func() {
			switch {
			case busy:
			case offer:
				a.connectAll(ourRegistration(a.opt.DataDir, mygo.IsDev()))
			case w.step+1 < welcomeSteps:
				w.step++
				if a.kbd {
					c.DisableAnimations() // from the keys the next step is simply there, what goes too
				}
			default:
				a.finishWelcome(c)
			}
		}
		// The primary button has the focus as it shows, at each step and as 完成 and 连接 take each other's place, so
		// that Return presses it; Tab goes on from it. As 连接, it takes the keys back once a tool is disconnected from
		// them, as 集成's does (connectionsPage).
		b := a.button(c, next, btnOpt{kind: primary, key: key, loading: busy}).KeyShortcuts(0, ui.KeyEnter).AutoFocus().Transition(a.fades(c))
		if w.step == 1 {
			l := &a.capture.links
			b.Bind(&l.connect)
			if (offer || busy) && l.refocus == "connect" {
				l.refocus = ""
				l.connect.Focus(c)
			}
		}
		if b.Clicked() {
			forward()
		}
		// While a press on the second step's buttons lasts, the step stays as the press found it; let go, it shows
		// what was read meanwhile.
		if _, on := b.PressedButton(); on {
			pressed = true
		}
		switch {
		case w.step != 1 || !pressed:
			if w.held != nil {
				w.held = nil
				c.Invalidate()
			}
		case w.held == nil:
			w.held = &footHold{list: listed, offer: offer, busy: busy}
		}
	})
}

// finishWelcome keeps that the panel was finished or skipped, and closes it: the
// settings button lights as the panel goes back into it, then dims.
func (a *App) finishWelcome(c *ui.Context) {
	w := a.layers.welcome
	w.open = false
	if w.done {
		return
	}
	w.done = true
	a.setWelcomed()
	if !a.kbd && a.layers.settingsAt.W > 0 {
		a.layers.land = landing{Grow: motion.DialogGrow, key: "sheet", at: c.Now()}
	}
}

// welcomeDots are the steps' two dots; the current one's amber travels to the next
// along a low arc on the carry spring, icon-fill on the
// way, amber once it lands. At once from the keys and under less motion.
func (a *App) welcomeDots(c *ui.Context, step int) {
	const gap, r, y = 16, 3, 11
	box := ui.Box(c.Key("dots")).Size(gap+2*r+4, 16).Role(ui.RoleImage).Label(locales.WelcomeStep(strconv.Itoa(step+1), strconv.Itoa(welcomeSteps)))
	var k float32
	if a.kbd || a.still(c) {
		k = box.Jump("k", float32(step))
	} else {
		k = box.AnimateTo("k", float32(step), motion.Carry)
	}
	box.Draw(func(p *ui.Painter, b ui.Rect) {
		x0 := b.X + r + 2
		dot := func(x, y, r float32, c ui.Color) { p.Fill(ui.Rect{X: x - r, Y: y - r, W: 2 * r, H: 2 * r}, c, r) }
		for i := range welcomeSteps {
			dot(x0+float32(i)*gap, b.Y+y, r, theme.Faint)
		}
		way := float32(math.Sin(math.Pi * float64(k-float32(int(k)))))
		color := theme.Accent
		if math.Abs(float64(k-float32(step))) > 0.02 {
			color = theme.IconFill // on its way
		}
		dot(x0+k*gap, b.Y+y-way*(5+0.06*gap), r*(1+0.25*way), color)
	})
}

// onboardArt draws the first-run panel's illustration (onboard_art.go) in r, the
// area at the panel's top in its own coordinates. p goes from 0 at the first step to
// 1 at the second: as it leaves 0 the selection's journey starts, onboardJourney
// long; when it jumps there, from the keys or under less motion, the journey is over
// at once. Unless still, the illustration moves while it shows, painting itself again
// without building the view: 30 times a second, and at the display's rate while the
// selection travels, which crosses the scene too fast for 30.
func onboardArt(c *ui.Context, r ui.Rect, p float32, still bool) {
	box := ui.Box(c.Key("dots")).Size(r.W, r.H)
	at := ui.Local(box, "at", func() onboardTimes { return onboardTimes{shown: c.Now()} })
	switch {
	case p <= 0:
		at.left = time.Time{}
	case at.left.IsZero() && p >= 1:
		at.left = c.Now().Add(-time.Duration(onboardJourney * float64(time.Second)))
	case at.left.IsZero():
		at.left = c.Now()
	}
	times := *at
	box.Draw(func(pt *ui.Painter, b ui.Rect) {
		now, j := pt.Now(), 0.0
		if !times.left.IsZero() {
			j = clamp01(now.Sub(times.left).Seconds() / onboardJourney)
		}
		paintOnboardArt(pt, b, now.Sub(times.shown).Seconds(), j, still)
		switch {
		case still:
		case j > 0 && j < 1:
			pt.AnimationFrame()
		default:
			pt.AnimationFrameRate(pictogramFPS)
		}
	})
}

// onboardTimes are when the illustration first showed, and when its journey began:
// zero before it does.
type onboardTimes struct{ shown, left time.Time }
