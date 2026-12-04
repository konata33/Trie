package app

import (
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/egoist/mygo/ui"

	"trie/internal/locales"
	"trie/internal/motion"
	"trie/internal/reader"
	"trie/internal/theme"
)

// The picture viewer: one picture large over the shade.
// Opened by the pointer, the picture travels out of its place on the page
// into the middle of the window and, closed, back into that place while it
// is in the window; it stays solid all the way, only the shade and the
// controls fade. With nowhere to travel it fades and scales like a dialog,
// and under less motion only fades; from the keyboard it is simply there
// or gone. Esc, a click beside the picture or 关闭 close it, and the focus
// goes back to what opened it, whose place stays empty while the picture
// is large. A work's pictures, its first screen and its shots, show one at
// a time, named with their place in the set: 上一张 and 下一张 at the
// sides, and ← →, walk through them and round, and the work's first screen
// follows; by the pointer the picture shown lets go where it is while the
// next comes into focus, from the keys the next is simply there. A picture
// that did not load shows as a quiet tile saying so. A work's whole page,
// far taller than the window, shows at the window's width and scrolls, from
// its top: by the pointer, and from the keys as a page reads on, a line with
// ↑ ↓, a screen less a line with Page Up, Page Down and Space (Shift for
// back).

type viewer struct {
	open    bool
	pic     reader.Pic
	rp      *readerPage // whose page shows the picture
	label   string      // what the viewer is called: 图片预览, or 截图
	run     int         // tells this opening from the one before
	since   time.Time   // the frame it opened in
	travel  bool        // it flew out of its place
	instant bool        // the keys opened it, or took it to the picture shown
	until   time.Time   // closed: its copy goes until then
	flies   bool        // closed: it flies back into its place, which stays empty until it lands

	// A work's pictures, as its strip lists them: the one shown, its place in
	// the work (stagePic's s) and 1, so that it stays the one shown as the
	// set it is a place in changes; 0 for a picture of the body. Its place on
	// the work's first screen as this build laid it out; a step asked for,
	// whether from the keys, and the frame it was asked in, which shows it in
	// the next one, so that the picture it leaves goes as that frame said; the
	// frame the last step showed in.
	shot     int
	place    ui.Rect
	step     int
	stepKeys bool
	stepAt   time.Time
	swapAt   time.Time
	back     bool // the last step went back, which the count rolls down for
	// Where the picture shown is in the window, as this build laid it out; the
	// pictures steps by the pointer left, the last left first, each letting go
	// where it showed.
	box  ui.Rect
	gone []outgoing
	// How far the whole page shown is scrolled, each picture from its top; the
	// height it scrolls in, 0 for a picture shown whole.
	page  ui.ScrollState
	pageH float32
	// A page of a work read page by page (workPages) opens with this point
	// of it, a share of its height, in the middle; band is the part of the
	// page on the reader that the viewer shows, which it flies out of and back
	// into, and which stays empty meanwhile.
	at   float32
	band ui.Rect
}

// outgoing is a picture a step by the pointer left, as shot holds it: from at it lets go where it showed, in box and
// scrolled as page, from as opaque as it showed as it was left, shows, over FadeOut; came is how it was coming in,
// which MyGo goes on with as it lets go.
type outgoing struct {
	shot  int
	box   ui.Rect
	page  ui.ScrollState
	shows float32
	at    time.Time
	came  cameIn
}

// cameIn is how a picture shown comes in, as MyGo shows it, its opacity along ease from start over d; d 0 for whole all
// the way.
type cameIn struct {
	start time.Time
	d     time.Duration
	ease  ui.Easing
}

// at is how opaque it shows at t, coming in.
func (in cameIn) at(t time.Time) float32 {
	if in.d <= 0 {
		return 1
	}
	return in.ease(clampf(float32(t.Sub(in.start))/float32(in.d), 0, 1))
}

// came is how the picture shown came in: stepped to by the pointer, over FadeIn; opened where it shows rather than
// flown out of its place, over CarryFor; else, from the keys or flown there, whole all the way.
func (v *viewer) came() cameIn {
	switch {
	case v.instant:
	case !v.swapAt.IsZero():
		return cameIn{v.swapAt, motion.FadeIn, motion.Ease}
	case !v.travel:
		return cameIn{v.since, motion.CarryFor, motion.TravelEase}
	}
	return cameIn{}
}

// land shows a step asked for in a frame before this one, through the set
// of the work's pictures, list (stageList), round at both ends. By the
// pointer the picture it leaves lets go from as it showed in the frame the
// step was asked in, over those still letting go; from the keys the next is
// simply there.
func (v *viewer) land(now time.Time, list []int) {
	if k := len(list); v.step != 0 && now.After(v.stepAt) && k > 0 {
		if v.stepKeys {
			v.gone = nil
		} else {
			in := v.came()
			v.gone = slices.Insert(v.gone, 0, outgoing{shot: v.shot, box: v.box, page: v.page, shows: in.at(v.stepAt), at: now, came: in})
		}
		at := max(0, slices.Index(list, v.shot-1))
		v.shot, v.back = list[((at+v.step)%k+k)%k]+1, v.step < 0
		v.step, v.swapAt, v.page, v.instant = 0, now, ui.ScrollState{}, v.stepKeys
	}
}

// hides is whether the picture's own place stays empty: while the picture is large, having come out of it, and,
// closed, while it flies back into it. Under less motion the picture comes and goes where it shows, and its place
// keeps it under the shade.
func (v *viewer) hides(now time.Time, still bool) bool {
	if v.open {
		return !still
	}
	return v.flies && now.Before(v.until)
}

// pictures has the reader show its pictures large, and leave empty the
// place of the one that is.
func (a *App) pictures(c *ui.Context, rp *readerPage, live bool) {
	r := rp.r
	r.OnPicture, r.Hide = nil, 0
	if live {
		now := c.Now()
		r.OnPicture = func(p reader.Pic) {
			a.viewer = viewer{open: true, pic: p, rp: rp, label: locales.ViewerImagePreview(), run: a.viewer.run + 1, since: now, instant: a.kbd}
		}
	}
	if v := &a.viewer; v.rp == rp && v.shot == 0 && v.hides(c.Now(), a.still(c)) {
		r.Hide = v.pic.ID
	}
}

// viewerView builds the picture viewer while it is open; the frame built,
// the work pictures it did not show let go (keepWorkPictures). Built after
// the page, it asks for the next frame for a film of the page that waited on
// the order the page was built in (filmShelf.again).
func (a *App) viewerView(c *ui.Context) {
	defer a.keepWorkPictures()
	if a.films.again {
		a.films.again = false
		c.AnimationFrame()
	}
	v := &a.viewer
	now := c.Now()
	if !v.open {
		a.films.large.close()
		if now.Before(v.until) {
			c.After(v.until.Sub(now))
			return
		}
		// Closed, and back in its place or simply gone: nothing it showed is held.
		*v = viewer{run: v.run}
		return
	}
	var list []int // the work's pictures, stagePic's s each
	if v.shot > 0 && v.rp != nil && v.rp.work != nil {
		list = a.stageList(v.rp)
	}
	shots := len(list)
	if v.rp == nil || a.page != (page{"reader", v.rp.id}) || v.shot > 0 && (v.rp.work == nil || !slices.Contains(list, v.shot-1)) ||
		v.shot == 0 && (v.pic.W <= 0 || v.pic.H <= 0) {
		*v = viewer{run: v.run} // its page, its work, or its picture, went
		return
	}
	// Its place on the page, or on the work's first screen, if it shows
	// there: closed now, the picture would fly back into it. A work's
	// picture still being decoded waits in its place (coming).
	twin, coming := v.rp.r.HiddenBox(), func(int) bool { return false }
	if v.shot > 0 {
		v.land(now, list)
		v.pic, twin, v.place = a.stagePic(v.rp, v.shot-1), v.place, ui.Rect{}
		coming = func(shot int) bool {
			_, part, _ := a.stagePart(v.rp, shot-1)
			return a.stageComing(v.rp, shot-1, part)
		}
	}
	p := v.pic
	w, h := c.Size()
	still := a.still(c)
	// At its own size within the window less 80 a side and 64 above and
	// below, or a tile 420 by 260 for a shot that did not load; the caption
	// 12 under it, with the place in the set 8 after the words, the two in
	// the middle.
	missing := p.W <= 0 || p.H <= 0
	pw, ph := min(420, w-160), float32(260)
	if !missing {
		fit := min(1, (w-160)/p.W, (h-128)/p.H)
		pw, ph = p.W*fit, p.H*fit
	}
	words, count := p.Caption, ""
	if shots > 1 {
		count = fmt.Sprintf("%d / %d", slices.Index(list, v.shot-1)+1, shots)
	}
	room := float32(0)
	if words != "" || count != "" {
		said := words
		if count != "" {
			said += " " + count
		}
		_, line := c.MeasureText(0, ui.Span{Text: "图", Size: theme.Body})
		_, all := c.MeasureText(w-160, ui.Span{Text: said, Size: theme.Body})
		room = 12 + float32(max(1, math.Round(float64(all/max(1, line)))))*theme.Body*1.5
	}
	// A whole page, far taller than the window holds, shows as wide as the window allows, up to 1280 and its own
	// width, as tall as the window holds, and scrolls (picture).
	v.pageH = 0
	if !missing && p.H*(w-160) > 1.5*p.W*(h-128-room) {
		pw, ph = min(w-160, p.W, 1280), h-128-room
		v.pageH = ph
	}
	box := ui.Rect{X: (w - pw) / 2, Y: (h - ph - room) / 2, W: pw, H: ph}
	v.box = box
	first := now.Equal(v.since)
	v.band = ui.Rect{}
	if pb := v.rp.pageBox; v.shot > 0 && v.rp.pageShown == v.shot-1 && pb.W > 0 && !missing {
		tall := p.H * pw / p.W
		if first {
			v.page.Y = max(0, min(tall-ph, v.at*tall-ph/2))
		}
		k := pb.W / pw
		v.band = ui.Rect{X: pb.X, Y: pb.Y + v.page.Y*k, W: pb.W, H: min(ph, tall) * k}
		twin = v.band
	}
	if first && twin.W <= 0 {
		twin = p.Box // the page has not left it empty yet
	}
	// Anywhere in the window, as a first screen scrolled partly away.
	back := !still && twin.W > 0 && twin.H > 0 && twin.Y < h && twin.Y+twin.H > 0 && twin.X < w && twin.X+twin.W > 0
	if first {
		v.travel = back && !v.instant
	}
	// It comes on the standard spring; it goes back to its place along the same, a way as long, or where it shows on the
	// follow spring: timed (TravelEase, FollowEase).
	in, out, outEase := motion.CarryFor, motion.FollowFor, motion.FollowEase
	if back {
		out, outEase = motion.CarryFor, motion.TravelEase
	}
	// The shade, the controls and the caption fade on the picture's timing.
	fade := ui.ElementTransition{Duration: in, Ease: motion.TravelEase, ExitDuration: out, ExitEase: outEase, Colors: true,
		Enter: &ui.Motion{}, Exit: &ui.Motion{}}
	// The picture flies between its place and the middle as one move and
	// one scale, or comes into focus where it shows.
	flight := func(r ui.Rect) *ui.Motion {
		s := min(r.W/pw, r.H/ph)
		return &ui.Motion{X: r.X + r.W/2 - (box.X + pw/2), Y: r.Y + r.H/2 - (box.Y + ph/2), Scale: s, Opacity: 1}
	}
	focus := &ui.Motion{Blur: 2, Scale: 0.97}
	if still {
		focus = &ui.Motion{} // only fading, where it shows
	}
	pt := ui.ElementTransition{Duration: in, Ease: motion.TravelEase, ExitDuration: out, ExitEase: outEase, Colors: true, Enter: focus, Exit: focus}
	if v.travel {
		pt.Enter = flight(twin)
	}
	if !v.swapAt.IsZero() {
		// A step's picture settles in where it shows, out of a 2 DIP blur; under less motion it only fades in.
		pt.Duration, pt.Ease, pt.Enter = motion.FadeIn, motion.Ease, &ui.Motion{Blur: 2}
		if still {
			pt.Enter = &ui.Motion{}
		}
	}
	if back {
		pt.Exit = flight(twin)
	}
	if first && v.instant {
		fade.Duration, pt.Duration = -1, -1
	}
	if v.swapAt.Equal(now) && a.kbd {
		pt.Duration = -1 // a step from the keys is simply there
	}
	closed, kbd := false, false
	ask := func(by int) {
		if v.step == 0 {
			v.stepAt = now
		}
		v.step, v.stepKeys = v.step+by, a.kbd
	}
	// The picture of p in box, its place breathing while it is on its way
	// (coming), or a quiet tile for a picture that did not load, as a
	// dialog: 12 corners and the dialog's shadow; a whole page scrolls as
	// page keeps it.
	picture := func(key any, p reader.Pic, box ui.Rect, page *ui.ScrollState, coming bool) ui.Element {
		var e ui.Element
		if coming {
			e = ui.Box(c.Key(key)).Role(ui.RoleStatus).Label(locales.WorkShotLoading(p.Caption))
			a.waitingGround(c, e)
		} else if p.W <= 0 || p.H <= 0 {
			name := locales.ReaderImageFailed()
			if p.Alt != "" {
				name = locales.ReaderImageFailedAlt(p.Alt)
			}
			e = ui.Column(c.Key(key)).Role(ui.RoleImage).Label(name).Center().Gap(8).FontSize(theme.Body).LineHeight(1.5).TextColor(theme.Muted).
				Background(theme.Surface).InsetShadow(0, 0, 0, 1, theme.LineSoft).Children(func() {
				a.icon(c, "brokenImage", 20, false)
				ui.Text(c, locales.ReaderImageFailed()).AccessHidden(true)
			})
		} else if p.Film != "" {
			e = a.filmLarge(c, key, p, box).Unselectable().Label(p.Alt)
		} else if tall := p.H * box.W / p.W; tall > box.H+1 {
			// A whole page: at the box's width, scrolled within it, from its top.
			e = ui.Scroll(c.Key(key)).TrackScroll(page).Children(func() {
				p.View(c.Key("page")).Unselectable().Label(p.Alt).Size(box.W, tall)
			})
		} else {
			e = p.View(c.Key(key)).Unselectable().Label(p.Alt)
		}
		return e.Absolute().Left(box.X).Top(box.Y).Size(box.W, box.H).Radius(12).Shadow(0, 24, 64, 0, theme.ShadowDialog).TransformOrigin(0.5, 0.5)
	}
	ui.Overlay(c, func() {
		ui.Box(c.Key("viewer-shade")).Absolute().Left(0).Top(0).Right(0).Bottom(0).Background(theme.Shade).IgnoreInput(true).
			AccessHidden(true).Transition(fade)
		// The whole window is the dialog, so the buttons at its edges are
		// inside it; a click on the bare stage closes.
		stage := ui.Box(c.Key("viewer")).Absolute().Left(0).Top(0).Right(0).Bottom(0).Modal().Role(ui.RoleDialog).Label(v.label).
			ObserveInput(a.observe).Transition(fade)
		// Esc closes it before a tooltip of its buttons.
		if stage.Shortcut(0, ui.KeyEscape) || stage.OverlayShortcut(0, ui.KeyEscape) {
			closed, kbd = true, true
		}
		if stage.Clicked() {
			closed = true
		}
		if shots > 1 && stage.Shortcut(0, ui.KeyLeft) {
			ask(-1)
		}
		if shots > 1 && stage.Shortcut(0, ui.KeyRight) {
			ask(1)
		}
		if v.page.MaxY > 0 {
			by := func(d float32) {
				a.kbd = true
				if y := max(0, min(v.page.MaxY, v.page.Y+d)); still {
					v.page.Y = y
				} else {
					v.page.ScrollTo(0, y, motion.Scroll)
				}
			}
			screen := max(40, ph-40)
			for _, k := range []struct {
				mod ui.Modifiers
				key ui.Key
				d   float32
			}{{0, ui.KeyDown, 40}, {0, ui.KeyUp, -40}, {0, ui.KeyPageDown, screen}, {0, ui.KeySpace, screen},
				{0, ui.KeyPageUp, -screen}, {ui.Shift, ui.KeySpace, -screen}} {
				if stage.Shortcut(k.mod, k.key) {
					by(k.d)
				}
			}
		}
		stage.Children(func() {
			if shots > 1 {
				if a.roundButton(c, "prev", "back", locales.ViewerPrevious(), locales.ViewerPreviousTip()).Absolute().Left(24).Top(h/2 - 20).Clicked() {
					ask(-1)
				}
				if a.roundButton(c, "next", "forward", locales.ViewerNext(), locales.ViewerNextTip()).Absolute().Right(24).Top(h/2 - 20).Clicked() {
					ask(1)
				}
			}
			b := a.roundButton(c, "close", "close", locales.CommonClose(), locales.CommonCloseTip()).Absolute().Top(24).Right(24)
			if b.Clicked() {
				closed = true
			}
		})
		if v.step != 0 {
			// A step shows in the next frame; the picture shown goes without
			// a copy of its own.
			pt.Exit = nil
			c.AnimationFrame()
		}
		img := picture(fmt.Sprint("viewer-pic:", v.run, ":", v.shot), p, box, &v.page, coming(v.shot)).Transition(pt)
		img.Clicked() // a click on the picture is not one beside it
		// The pictures stepped from by the pointer let go where they were, over the next, each from as opaque as it
		// showed as it was left, the one left last under those before it: stepped on quickly, what showed goes on
		// fading as it was. MyGo goes on with how each came in, which its opacity is a share of; the one shown again
		// takes its picture back.
		v.gone = slices.DeleteFunc(v.gone, func(g outgoing) bool {
			return now.Sub(g.at) >= motion.FadeOut || g.shot == v.shot || !slices.Contains(list, g.shot-1)
		})
		for i := range v.gone {
			g := &v.gone[i]
			k := motion.Ease(float32(now.Sub(g.at)) / float32(motion.FadeOut))
			picture(fmt.Sprint("viewer-pic:", v.run, ":", g.shot), a.stagePic(v.rp, g.shot-1), g.box, &g.page, coming(g.shot)).
				Opacity(g.shows * (1 - k) / max(g.came.at(now), 0.001)).IgnoreInput(true).AccessHidden(true).Transition(ui.ElementTransition{Duration: -1})
			c.AnimationFrame()
		}
		if words != "" || count != "" {
			// A step's caption is the next picture's (DESIGN.md 原地换内容): it goes where that picture has it on the
			// quick spring, its words giving way to the next as words do (swapWords) and the count rolling to its
			// number, the characters it keeps staying. From the keys it is simply there. Under less motion it does not
			// move: the line of the picture left fades out where it was, then the next one's fades in where it goes, as
			// words give way to others (swapWords). The line stands in a layer of its own over the shade, which comes
			// and goes with the viewer: a copy going goes under all the window's overlay holds, the shade too, but in
			// it only under the line coming.
			lt, key := fade, "viewer-words"
			moves := !first && !still && !a.kbd
			switch {
			case moves:
				lt.Animation, lt.Position = &motion.Follow, true
			case still && !a.kbd:
				key = fmt.Sprint("viewer-words:", v.shot)
				if v.step != 0 || v.swapAt.Equal(now) {
					lt = a.swapWords(c) // the frame a step is asked in, which the line left goes as, and the one it shows in
				}
			}
			layer := ui.Box(c.Key("viewer-caption")).Absolute().Left(0).Top(0).Right(0).Bottom(0).PassThrough().Transition(fade)
			layer.Children(func() {
				line := ui.Row(c.Key(key)).Absolute().Left(80).Width(w - 160).Top(box.Y + ph + 12).Justify(ui.Center).
					AlignItems(ui.Baseline).Gap(8).FontSize(theme.Body).LineHeight(1.5).TextColor(theme.Text2).Transition(lt)
				line.Children(func() {
					if words != "" {
						ui.Text(c.Key(v.shot), words).TextAlign(ui.Center).Shrink(1).MinWidth(0).Transition(a.swapWords(c))
					}
					if count != "" {
						n := ui.Text(c.Key("count"), count).FontSize(theme.Label).TextColor(theme.Muted).FontFeatures("tnum").Shrink(0)
						if !a.kbd {
							n.ContentTransition(ui.ContentTransition{Numeric: !still, Down: v.back, Animation: &motion.Follow})
						}
						if moves {
							n.Transition(ui.ElementTransition{Animation: &motion.Follow, Position: true})
						}
					}
				})
				line.Clicked()
			})
		}
	})
	if closed {
		v.open = false
		v.until, v.flies = now.Add(out), back
		if kbd || a.kbd {
			c.DisableAnimations() // from the keys it is simply gone
			v.until = time.Time{}
		}
	}
}

// roundButton is the viewer's: 40 across and round, on a faint ground of
// its own, so that it reads on the shade.
func (a *App) roundButton(c *ui.Context, key, icon, label, tip string) ui.Element {
	b := ui.ButtonBase(c.Key(key)).Label(label).Size(40, 40).Radius(20).Center().FocusRing(false)
	ground, ink := theme.Selected, theme.Text2
	if b.Hovered() {
		ground, ink = theme.ViewerHover, theme.Text
	}
	fg := b.AnimateColor("fg", ink, a.ease(motion.FadeIn))
	b.Background(b.AnimateColor("bg", ground, a.ease(motion.FadeIn))).TextColor(fg)
	if b.FocusVisible() {
		b.FocusRing(true)
	}
	b.Children(func() { a.dotIcon(c, b, icon, 16, iconLook{ink: fg}) })
	a.tip(c, b, tip, false)
	return b
}
