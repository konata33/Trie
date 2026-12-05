package app

import (
	"image"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	xdraw "golang.org/x/image/draw"

	"trie/internal/explore"
	"trie/internal/locales"
	"trie/internal/motion"
	"trie/internal/theme"
)

// The pieces of Explore's pages: the lead, frames, paper, stories, site
// cards, covers, plates, ink and faces.

// shrinkTo is img at most w wide, smoothly.
func shrinkTo(img image.Image, w int) image.Image {
	b := img.Bounds()
	if b.Dx() <= w {
		return img
	}
	out := image.NewNRGBA(image.Rect(0, 0, w, max(1, int(math.Round(float64(b.Dy())*float64(w)/float64(b.Dx()))))))
	xdraw.CatmullRom.Scale(out, out.Bounds(), img, b, xdraw.Src, nil)
	return out
}

// exFace is an author's face as Explore shows it (Face): the site's icon on
// a light disc, or the initial on a quiet one; a publication's is square.
func (a *App) exFace(c *ui.Context, e *explore.Entry, size float32, square bool, initial float32) ui.Element {
	r := size / 2
	if square {
		r = 6
	}
	// No clip: the picture rounds itself, so a face near a card's rounded corner needs no mask of the clips.
	box := ui.Box(c).Size(size, size).Radius(r).Shrink(0).AccessHidden(true).Center()
	pic := a.ex.pics["icon:"+e.ID]
	if pic == nil || pic.bmp == nil {
		name := e.Name
		if name == "" {
			name = e.Host
		}
		return box.Background(theme.Selected).Children(func() {
			ui.Text(c, firstRune(name)).FontSize(initial).FontWeight(600).LineHeight(1).TextColor(theme.Text2)
		})
	}
	return box.Background(theme.ChipLight).InsetShadow(0, 0, 0, 1, theme.LineSoft).Children(func() {
		ui.Image(c, pic.bmp).Fit(ui.Cover).Fill().Radius(r)
	})
}

func firstRune(s string) string {
	for _, r := range s {
		return initial(string(r))
	}
	return "?"
}

// band is the words-over-pictures band (DESIGN.md Words Over Pictures) of a
// box h high at top in its parent: clear at its top, rising over rise to
// the scrim, which runs under the words to the foot; under it the picture,
// blurred (pic's soft copy, drawn at the picture's place: y down, pw by ph).
// It is one picture baked for its size (bakeBand), or the scrim's gradient
// where there is no picture: no clip and no mask, which a scroll would make
// the CPU draw again in every frame.
func band(c *ui.Context, top, h, rise float32, pic *exPic, y, pw, ph float32, radius float32) ui.Element {
	return bandOver(c, bandKey{w: pw, h: h, top: top, rise: rise, y: y, ph: ph}, pic, radius)
}

// bandOver is band baked for g.
func bandOver(c *ui.Context, g bandKey, pic *exPic, radius float32) ui.Element {
	if g.h <= 0 {
		return ui.Element{}
	}
	var box ui.Element
	if bmp := pic.band(g); bmp != nil {
		box = ui.Image(c, bmp).Fit(ui.FillBox)
	} else {
		box = ui.Box(c).LinearGradient(bandScrim(min(1, g.rise/g.h)))
	}
	// Under the words, whether they are laid out in the flow or placed (absolute boxes paint above the flow).
	box.Absolute().Left(0).Right(0).Top(g.top).Height(g.h).ZIndex(-1).IgnoreInput(true).AccessHidden(true)
	if radius > 0 {
		box.Radius(0, 0, radius, radius)
	}
	return box
}

// intoView is how far a card has come into focus as it scrolls in:
// from 0.2 and 3 out of focus as it shows, clear once seven tenths of
// it is in; it follows the scroll.
func (a *App) intoView(e ui.Element, dy float32) {
	k := a.seenOf(e, dy)
	if k >= 1 {
		return
	}
	opacity, blur := seenLook(k)
	e.Opacity(opacity)
	if blur > 0.05 {
		e.Blur(blur)
	}
}

// seenLook is the opacity and the blur of a card k of the way into view.
func seenLook(k float32) (opacity, blur float32) { return 0.2 + 0.8*k, 3 * (1 - k) }

// seenOf is how far a card has come into view for intoView, 1 once seven
// tenths of it is in; dy is how far it is drawn below where it is laid out
// (the middle column's half card).
func (a *App) seenOf(e ui.Element, dy float32) float32 {
	b := e.LayoutBounds()
	if b.H <= 0 {
		return 1
	}
	return min(1, max(0, (a.area.Y+a.area.H-b.Y-dy)/(0.7*b.H)))
}

// --- The design room's front page: the newest works in turn, and the
// galleries' frames stacked beside them (its picks); at its foot, the doors.

func (a *App) designFront(c *ui.Context, g exGeometry, on, live bool) {
	ex := a.ex
	leadW := g.w - 320 - 16
	ui.Column(c.Key("front")).Gap(exUnder).Children(func() {
		ui.Row(c.Key("picks")).Height(g.picks).Gap(16).Children(func() {
			a.enterIn(c, ui.Box(c.Key("lead-slot")).Width(leadW).Height(g.picks), 0, on).Children(func() { a.lead(c, leadW, g.picks, !on) })
			fw, fh := float32(320-12)/2, (g.picks-3*12)/4
			a.enterIn(c, ui.Column(c.Key("newin")).Width(320).Height(g.picks).Gap(12).Role(ui.RoleGroup).Label(locales.ExploreGalleryNewest()), 1, on).Children(func() {
				for row := range 4 {
					ui.Row(c.Key(row)).Gap(12).Children(func() {
						for col := range 2 {
							if i := row*2 + col; i < len(ex.frames) {
								a.frame(c, ex.frames[i], fw, fh)
							}
						}
					})
				}
			})
		})
		if g.doors > 0 {
			a.enterIn(c, ui.Box(c.Key("doors")), 2, on).Children(func() { a.kindShelf(c, g, live) })
		}
	})
}

// enterIn plays a front page's part coming into focus on Explore's first
// arrival, the n-th 40 ms after the one before; the room away
// comes in as a whole.
func (a *App) enterIn(c *ui.Context, e ui.Element, n int, on bool) ui.Element {
	ex := a.ex
	if !ex.enter || !on || a.still(c) {
		return e
	}
	k := e.Keyframes("enter", rise(time.Duration(n)*40*time.Millisecond, motion.CarryFor, motion.TravelEase), ui.KeyframeOptions{Run: ex.run})
	if k < 1 {
		e.Opacity(k).Translate(0, 8*(1-k))
		if blur := 8 * (1 - k); blur > 0.05 {
			e.Blur(blur)
		}
	}
	return e
}

// rise is a value going from 0 to 1 over d, after delay, along ease.
func rise(delay, d time.Duration, ease ui.Easing) []ui.Keyframe {
	if delay <= 0 {
		return []ui.Keyframe{{Value: 0}, {At: d, Value: 1, Ease: ease}}
	}
	return []ui.Keyframe{{Value: 0}, {At: delay, Value: 0}, {At: delay + d, Value: 1, Ease: ease}}
}

// hovers reports whether the pointer is on e. Explore built as the page left takes no pointer: there it is as it was
// when the page was left, so that what the pointer lit, brought closer or turned stays so as the page goes (DESIGN.md
// The Leaving Page Rule).
func (a *App) hovers(e ui.Element) bool {
	on := ui.Local(e, "hovers", func() bool { return false })
	if on == nil {
		return false
	}
	if !a.ex.leaving {
		*on = e.Hovered()
	}
	return *on
}

// layer is one of the pictures a place shows coming in over those before it (DESIGN.md 原地换内容): pic, since when;
// zero since, there at once.
type layer struct {
	pic   int
	since time.Time
}

// over is ls with pic coming in on top of them from now, or, at once, standing alone.
func over(ls []layer, pic int, now time.Time, atOnce bool) []layer {
	if atOnce {
		return []layer{{pic: pic}}
	}
	return append(ls, layer{pic, now})
}

// covered is ls as they show now, bottom first, and how opaque each is: the newest comes in over motion.PictureIn on
// top of those before it, from when its picture is here (arrived): one still on its way waits unseen, rather than its
// fade running out before it can show. Each stays whole under the one over it until that one is wholly in, then goes
// at an even pace over as long, which shows only where that one lets it through (a band's clear top); so a change on
// the way starts from what shows. Those past the n pictures a list read again has are let go. It asks for the frames
// while one comes or goes; one waiting is built again as its picture comes.
func covered(c *ui.Context, ls []layer, n int, arrived func(pic int) bool) ([]layer, []float32) {
	now := c.Now()
	ls = slices.DeleteFunc(ls, func(l layer) bool { return l.pic >= n })
	top, waiting := len(ls)-1, false
	if top >= 0 && !ls[top].since.IsZero() && !arrived(ls[top].pic) {
		ls[top].since, waiting = now, true
	}
	part := func(from time.Time, ease ui.Easing) float32 {
		if from.IsZero() {
			return 1
		}
		if k := float32(now.Sub(from)) / float32(motion.PictureIn); k < 1 {
			return ease(max(0, k))
		}
		return 1
	}
	in := func(i int) float32 { return part(ls[i].since, motion.Ease) }
	out := func(i int) float32 { // under the one over it, once that one is in
		if i+1 >= len(ls) {
			return 0
		}
		if above := ls[i+1].since; !above.IsZero() {
			return part(above.Add(motion.PictureIn), motion.Even)
		}
		return 1
	}
	for i := len(ls) - 2; i >= 0; i-- {
		if out(i) >= 1 {
			ls = ls[i+1:]
			break
		}
	}
	shows := make([]float32, len(ls))
	for i := range ls {
		k, o := in(i), out(i)
		if shows[i] = k * (1 - o); (k < 1 || o > 0) && !(waiting && i == len(ls)-1) {
			c.AnimationFrame()
		}
	}
	return ls, shows
}

// pictureDone is whether a picture asked for is here, or will not come: what covered waits for.
func pictureDone(p *exPic) bool { return p == nil || p.done }

// swapWords is how words give way to others where they stand (DESIGN.md 原地换内容): the old fade out over
// motion.FadeOut, and the new fade in over motion.FadeIn from when the old are half gone, so that the place is never
// left empty and no frame reads both.
func (a *App) swapWords(c *ui.Context) ui.ElementTransition {
	return a.tr(c, ui.ElementTransition{Animation: &ui.Animation{Duration: motion.FadeIn, Ease: motion.Ease, Delay: motion.FadeOut / 2},
		ExitDuration: motion.FadeOut, ExitEase: motion.Ease, ExitDelay: -1, Colors: true, Enter: &ui.Motion{}, Exit: &ui.Motion{}})
}

// leadClock turns the lead: each work holds seven seconds while the lead is
// neither pointed at, in focus, nor out at the edge; under less motion it
// holds.
func (a *App) leadClock(c *ui.Context) {
	ex := a.ex
	now := c.Now()
	last := ex.leadAt
	if len(ex.leads) < 2 || ex.leadHeld || a.still(c) {
		ex.leadAt = time.Time{} // held: the time it waits is not the work's
		return
	}
	ex.leadAt = now
	switch gap := now.Sub(last); {
	case last.IsZero():
	case gap > leadHold:
		ex.leadLeft = 0 // back on the page, the work on show starts over (Lead mounting)
	default:
		ex.leadLeft += gap
	}
	if ex.leadLeft >= leadHold {
		ex.lead, ex.leadLeft = (ex.lead+1)%len(ex.leads), 0
		ex.leadLayers = over(ex.leadLayers, ex.lead, now, false)
	}
	// The pip fills 24 across seven seconds: a frame every 140 ms moves it half a
	// pixel. Out of view, the lead only needs waking for its next work.
	if ex.leadSeen {
		c.After(140 * time.Millisecond)
	} else {
		c.After(leadHold - ex.leadLeft)
	}
}

// lead is the newest works in turn (Lead): each fades in over the last, its
// title and source on the band at its foot; the pips are its clock.
func (a *App) lead(c *ui.Context, w, h float32, away bool) {
	ex := a.ex
	box := ui.Box(c.Key("lead")).Size(w, h).Radius(10).ClipX().ClipY().Background(theme.Surface).InsetShadow(0, 0, 0, 1, theme.LineSoft).
		Role(ui.RoleRegion).Label(locales.ExploreNewWork())
	works := ex.leads
	if len(works) == 0 {
		return
	}
	pointed := a.hovers(box)
	ex.leadHeld = pointed || box.FocusWithin() || away
	ex.leadSeen = box.InView()
	at := min(ex.lead, len(works)-1)
	work := works[at]
	pics := make([]*exPic, len(works))
	for i, wk := range works {
		pics[i] = a.workPic(wk)
	}
	// The next work fades in over the last, which stays whole beneath it until it is covered (covered); the others
	// are not drawn. One that is not the top of them, as a list read again has it, stands alone at once.
	if n := len(ex.leadLayers); n == 0 || ex.leadLayers[n-1].pic != at {
		ex.leadLayers = over(nil, at, c.Now(), true)
	}
	layers, shows := covered(c, ex.leadLayers, len(works), func(i int) bool { return pictureDone(pics[i]) })
	ex.leadLayers = layers
	box.Children(func() {
		// Pointed at, the work comes a little closer, as 首页's first screen does, in frames that only paint; the title
		// keeps still.
		lean := float32(1)
		if pointed && !a.still(c) {
			lean = 1.03
		}
		ui.Box(c.Key("lens")).Absolute().Fill().IgnoreInput(true).AnimatePose(ui.Pose{Scale: lean}, motion.Carry).Children(func() {
			for i, l := range layers {
				if p := pics[l.pic]; p != nil && p.bmp != nil {
					img := ui.Image(c.Key(l), p.bmp).Fit(ui.Cover).ObjectPosition(0.5, 0).Absolute().Fill()
					if shows[i] < 1 {
						img.Opacity(shows[i])
					}
				}
			}
		})
		// The top shade keeps the pips readable over light works; the lower one leads the eye down into the words' band.
		ui.Box(c).Absolute().Fill().ZIndex(2).IgnoreInput(true).LinearGradient(ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{
			{Color: theme.ScrimLight, At: 0}, {Color: theme.ScrimLight.Alpha(0), At: 0.16}, {Color: theme.ScrimLight.Alpha(0), At: 0.4}, {Color: theme.ScrimLight, At: 1}}})
		// The words' band at the foot, under the words: each work's own, coming in with it over the last. It is as tall
		// as the words were the frame before, going to the height of a work of more or fewer lines on the quick spring.
		fromH := float32(20)
		wordsH := ex.leadWords
		if wordsH <= 0 {
			wordsH = 40 + 12 + fromH
		}
		if a.kbd || a.still(c) {
			wordsH = box.Jump("words", wordsH)
		} else {
			wordsH = box.AnimateTo("words", wordsH, motion.Follow)
		}
		for i, l := range layers {
			b := band(c, h-24-wordsH-96, wordsH+24+96, 96, pics[l.pic], 0, w, h, 10).ZIndex(2)
			if shows[i] < 1 {
				b.Opacity(shows[i])
			}
		}
		// The link of the work on show, by its gallery and address: a press let go once the list was read again, another
		// work in its place, opens nothing. Another work's words take the place of the last as words do (swapWords), the
		// last going over the bands.
		says := ui.ButtonBase(c.Key("says:" + work.key())).Label(work.title).Absolute().Fill().ZIndex(3).Radius(10).FocusRing(false).
			Transition(a.swapWords(c))
		a.reach(c, says, "lead", work.entry.ID, work.url)
		if says.Clicked() {
			a.openPost(c, work.entry, work.post(), nil)
		}
		if says.FocusVisible() {
			says.FocusRing(true).FocusRingOffset(-2)
		}
		says.Children(func() {
			// The words at the foot: 32 in, 24 up.
			titleW := min(760, w-64)
			words := ui.Column(c.Key("words")).Absolute().Left(32).Bottom(24).Gap(12)
			if b := words.LayoutBounds(); b.H > 0 {
				ex.leadWords = b.H
			}
			words.Children(func() {
				ui.Text(c.Key("title"), work.title).FontSize(32).LineHeight(40.0 / 32).FontWeight(650).
					LetterSpacing(-0.015 * 32).Balance().MaxLines(2).TextColor(theme.Text).Width(titleW)
				ui.Row(c.Key("from")).Gap(8).AlignItems(ui.Center).Height(fromH).FontSize(theme.Body).TextColor(theme.Text2).FontFeatures(theme.Numbers).Children(func() {
					if p := ex.pics["icon:"+work.entry.ID]; p != nil && p.bmp != nil {
						ui.Box(c).Size(20, 20).Radius(10).Background(theme.Text).Children(func() {
							ui.Image(c, p.bmp).Fit(ui.Cover).Fill().Radius(10)
						})
					}
					ui.Text(c, work.entry.Name)
					if d := dateText(work.publishedAt); d != "" {
						ui.Text(c, "·").AccessHidden(true)
						ui.Text(c, d)
					}
					if p := pics[at]; p != nil && len(p.dots) > 0 {
						ui.Row(c.Key("dots")).Gap(4).Margin(0, 0, 0, 8).AccessHidden(true).Children(func() {
							for _, d := range p.dots {
								ui.Box(c).Size(8, 8).Radius(4).Background(d).Shadow(0, 0, 0, 1, theme.Faint)
							}
						})
					}
				})
			})
		})
		if len(works) > 1 {
			a.pips(c, works, at)
		}
	})
}

// pips are the lead's clock: the one filling is the work on show; pressing
// one shows it.
func (a *App) pips(c *ui.Context, works []exWork, at int) {
	ex := a.ex
	ui.Row(c.Key("pips")).Absolute().Right(24).Top(16).ZIndex(3).Children(func() {
		for i, w := range works {
			b := ui.ButtonBase(c.Key(i)).Label(locales.ExploreWorkNumber(i+1, w.title)).Size(32, 20).Padding(0, 4).AlignItems(ui.Center).FocusRing(false)
			if i == at {
				b.Current(ui.CurrentItem)
			}
			if b.Clicked() && i != ex.lead {
				ex.lead, ex.leadLeft = i, 0
				ex.leadLayers = over(ex.leadLayers, i, c.Now(), a.kbd)
				if a.kbd {
					c.DisableAnimations() // from the keys the work is simply there, its words too
				}
			}
			if b.FocusVisible() {
				b.FocusRing(true)
			}
			track := theme.Faint
			if a.hovers(b) {
				track = theme.Muted
			}
			// The work on show's pip fills in amber as it holds; those shown before it are whole in text-2. Passed, a pip's
			// amber gives way to text-2 where it stands; emptied, its fill fades there (FadeIn, FadeOut).
			fill := ui.Local(b, "fill", func() float32 { return 0 })
			if i == at {
				*fill = float32(ex.leadLeft) / float32(leadHold)
				if a.still(c) {
					*fill = 1
				}
			}
			b.Children(func() {
				ui.Box(c).Grow(1).Height(2).Radius(1).Background(b.AnimateColor("track", track, a.ease(motion.FadeIn))).Children(func() {
					layer := func(key string, on bool, width float32, color ui.Color) {
						l := ui.Box(c.Key(key)).Absolute().Left(0).Top(0).Height(2).Radius(1).WidthPercent(100 * min(1, width)).Background(color)
						fade := a.ease(motion.FadeOut)
						if on {
							fade = a.ease(motion.FadeIn)
						}
						l.Opacity(l.AnimateTo("shown", map[bool]float32{true: 1, false: 0}[on], fade))
					}
					layer("done", i < at, 1, theme.Text2)
					layer("now", i == at, *fill, theme.Accent)
				})
			})
		}
	})
}

// frame is one of the galleries' new works (Frame): its picture, the
// gallery's badge, and its title on a band that rises when pointed at.
func (a *App) frame(c *ui.Context, w exWork, width, height float32) {
	b := ui.ButtonBase(c.Key(w.key())).Label(locales.ExploreWorkCard(w.title, w.entry.Name)).Size(width, height).Radius(10).ClipX().ClipY().
		Background(theme.Surface).InsetShadow(0, 0, 0, 1, theme.LineSoft).Center().FocusRing(false)
	pic := a.nearPic(b, w)
	a.reach(c, b, "frame", w.entry.ID, w.url)
	if b.Clicked() {
		a.openPost(c, w.entry, w.post(), nil)
	}
	focus := b.FocusVisible()
	if focus {
		b.FocusRing(true).FocusRingOffset(-2)
	}
	hover := a.hovers(b)
	icon := a.ex.pics["icon:"+w.entry.ID]
	b.Children(func() {
		switch {
		case pic != nil && pic.bmp != nil:
			img := ui.Image(c, pic.bmp).Fit(ui.Cover).ObjectPosition(0.5, 0).Absolute().Opacity(a.arrived(c, pic, motion.PictureIn))
			zoom := float32(1)
			if hover && !a.still(c) {
				zoom = 1.04
			}
			grown(img, width, height, img.AnimateTo("zoom", zoom, motion.Carry))
		case icon != nil && icon.bmp != nil:
			ui.Image(c, icon.bmp).Fit(ui.Cover).Size(32, 32).Radius(6).Opacity(0.45)
		}
		if pic != nil && !pic.done {
			a.breathing(c, theme.Hover)
		}
		if icon != nil && icon.bmp != nil {
			ui.Box(c).Absolute().Left(8).Bottom(8).Size(20, 20).Radius(10).Background(theme.Text).ZIndex(1).
				Shadow(0, 0, 0, 2, theme.ScrimLight).Children(func() { ui.Image(c, icon.bmp).Fit(ui.Cover).Fill().Radius(10) })
		}
		// The caption follows the words-over-a-picture rule; a frame is small, so its band rises over 24.
		show := float32(0)
		if hover || focus {
			show = 1
		}
		cap := ui.Box(c.Key("cap")).Absolute().Left(0).Right(0).Bottom(0).Height(48).IgnoreInput(true).ZIndex(2)
		cap.Opacity(cap.AnimateTo("show", show, a.ease(motion.FadeIn))).Children(func() {
			band(c, 0, 48, 24, pic, -(height - 48), width, height, 0)
			ui.Text(c, w.title).Absolute().Left(32).Right(8).Bottom(8).FontSize(theme.Label).LineHeight(16.0 / 12).FontWeight(600).
				TextColor(theme.Text).SingleLine()
		})
	})
}

// roster is the front page before any writer's posts were read (offline on
// a first start): the writers themselves, three across, each a face and a
// name that opens their panel. It says nothing of what is missing.
func (a *App) roster(c *ui.Context, g exGeometry, on bool) {
	people := a.ex.index[:min(12, len(a.ex.index))]
	ui.Box(c.Key("paper")).Height(g.front).Radius(10).Background(theme.Surface).InsetShadow(0, 0, 0, 1, theme.LineSoft).Padding(32, 48).ClipY().
		Role(ui.RoleRegion).Label(locales.ExploreWriters()).Children(func() {
		rows := make([]ui.Track, (len(people)+2)/3)
		for i := range rows {
			rows[i] = ui.Fr(1)
		}
		// The rows share the page's height, as a front page's columns fill it.
		ui.Grid(c.Key("roster")).ColumnTracks(ui.Fr(1), ui.Fr(1), ui.Fr(1)).RowTracks(rows...).FillHeight().GapX(32).AlignItems(ui.Center).JustifyItems(ui.Start).Children(func() {
			for i, e := range people {
				b := ui.ButtonBase(c.Key(e.ID)).Label(e.Name).Row().Gap(14).AlignItems(ui.Center).Radius(6).FocusRing(false).MinWidth(0).MaxWidthPercent(100)
				a.enterIn(c, b, i%3, on)
				if b.FocusVisible() {
					b.FocusRing(true).FocusRingOffset(4)
				}
				if a.ex.focus == "who:"+e.ID {
					a.ex.focus = ""
					b.Focus()
				}
				name := glow(e)
				if a.hovers(b) {
					name = theme.Text
				}
				b.Children(func() {
					a.exFace(c, e, 40, isPress(e), 15)
					ui.Text(c, e.Name).FontSize(20).LineHeight(1.3).FontWeight(600).TextColor(b.AnimateColor("name", name, a.ease(motion.FadeIn))).
						MaxLines(2).Ellipsis("…").Balance().Shrink(1).MinWidth(0)
				})
				if b.Clicked() {
					a.openFromExplore(c, e, "who:"+e.ID)
				}
			}
		})
	})
}

// breathing is a placeholder breathing while its picture is on its way, as
// long as it shows: laid out unseen or scrolled away, it waits still, asking
// for no frames.
func (a *App) breathing(c *ui.Context, color ui.Color) {
	box := ui.Box(c.Key("wait")).Absolute().Fill().Radius(10).Background(color).IgnoreInput(true)
	o := float32(1)
	if !a.still(c) {
		o = 0.35
		if box.InView() {
			o += 0.65 * breathe(box.Loop("breathe", 2*motion.Breathe, ui.Linear))
		}
	}
	box.Opacity(o)
}

// --- The writing room's front page: a lead story, two seconds and a column
// of briefs, all in type, each with the opening of its post (Paper).

// frontPaper is the writing room's front page. held, the room is away past the design room's right, which shows no
// more than the start of its lead story, as the sidebar moves: the columns past the lead keep the measures they had at
// rest (exploreState.rest), laid out anew once the sidebar rests, as a stream out of view does (room).
func (a *App) frontPaper(c *ui.Context, g exGeometry, on, held bool) {
	ex := a.ex
	items := ex.fresh
	if len(items) == 0 {
		a.roster(c, g, on)
		return
	}
	unit := (g.w - 32) / 3.3
	widths := [3]float32{unit * 1.35, unit, unit * 0.95}
	if held && ex.rest.w > 0 {
		u := (ex.rest.w - 32) / 3.3
		widths[1], widths[2] = u, u*0.95
	}
	ui.Row(c.Key("paper")).Height(g.front).Gap(16).Role(ui.RoleRegion).Label(locales.ExploreWritersLatest()).Children(func() {
		cols := [3][]exFresh{items[:1], items[min(1, len(items)):min(3, len(items))], items[min(3, len(items)):min(8, len(items))]}
		sizes := [3]string{"top", "second", "brief"}
		for i, col := range cols {
			a.enterIn(c, ui.Column(c.Key(i)).Width(widths[i]).Height(g.front).Gap(16), i, on).Children(func() {
				n := float32(max(1, len(col)))
				h := (g.front - 16*(n-1)) / n
				for _, it := range col {
					a.story(c, it, sizes[i], widths[i], h, g)
				}
			})
		}
	})
}

// story is one post on the front page, standing on its writer's ground:
// their latest picture rising from the foot, or their face's colours.
func (a *App) story(c *ui.Context, it exFresh, size string, w, h float32, g exGeometry) {
	e, post := it.entry, it.post
	pad := float32(24)
	if size == "brief" {
		pad = 16
	}
	var full *exPic
	if size != "brief" {
		full = a.fullShot(e)
	}
	card := ui.Column(c.Key(e.ID+"|"+post.URL)).Size(w, h).Padding(pad).Radius(10).ClipX().ClipY().Background(theme.Surface).
		InsetShadow(0, 0, 0, 1, theme.LineSoft).Role(ui.RoleArticle)
	hover := a.hovers(card)
	gap := float32(12)
	if size == "brief" {
		gap = 8
	}
	card.Gap(gap)
	if size == "brief" {
		card.Justify(ui.SpaceBetween)
	}
	card.Children(func() {
		a.ink(c, e, full, inkStory, w, h, hover && size != "brief")
		var ts, tl float32
		var lines int
		var ex, el float32
		switch size {
		case "top":
			ts, tl, lines, ex, el = 32, 1.25, 4, 17, 1.85
			// Larger in a window with room for it beside the sidebar shown, whether the sidebar shows or not: folded away,
			// it gives the paper room, not a larger title, which does not change size as the sidebar goes or comes.
			if g.cw+a.side.room-sideW >= 1180 {
				ts, tl = 40, 1.15
			}
		case "second":
			ts, tl, lines, ex, el = 24, 1.3, 3, 15, 1.6
		default:
			ts, tl, lines, ex, el = 15, 1.45, 2, 13, 1.5
		}
		weight := 650
		if size == "brief" {
			weight = 600
		}
		b := ui.ButtonBase(c.Key("post")).Label(post.Title).Radius(6).FocusRing(false).AlignItems(ui.Stretch).Justify(ui.Start)
		if size != "brief" {
			b.Grow(1).Shrink(1).MinHeight(0)
		}
		b.Column().Gap(map[bool]float32{true: 4, false: 12}[size == "brief"])
		a.reach(c, b, "story", e.ID, post.URL)
		if b.FocusVisible() {
			b.FocusRing(true)
		}
		titleStyle := func(c *ui.Context, s string) ui.Element {
			return ui.Text(c, s).FontSize(ts).LineHeight(tl).FontWeight(weight).LetterSpacing(-0.015 * ts).Balance().MaxLines(lines).TextColor(theme.Text)
		}
		var title ui.Element
		b.Children(func() {
			title = titleStyle(c, post.Title)
			// A large title takes the pointer on its card's ground (ink): underlined, its lines would read as bars.
			if ts < theme.Title {
				a.underline(title, b, a.hovers(b), theme.Faint, 0.2*ts)
			}
			a.end(title, page{kind: "explore"}, "title:"+a.postID(post.URL))
			if post.Excerpt == "" {
				return
			}
			if size == "brief" {
				// A title of two lines leaves room for one of the opening, so that the byline stays whole at the foot.
				n := 2
				_, one := c.MeasureText(0, ui.Span{Text: "x", Size: ts, Weight: weight})
				if _, all := c.MeasureText(w-2*pad, ui.Span{Text: post.Title, Size: ts, Weight: weight}); all > one*1.5 {
					n = 1
				}
				ui.Text(c, post.Excerpt).FontSize(ex).LineHeight(el).TextColor(theme.Muted).MaxLines(n).Pretty()
				return
			}
			// The opening runs to the foot of its space and fades there, on a
			// scrim of the card's own colour that fades with it.
			scrim := ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{{Color: theme.Surface.Alpha(0.9), At: 0.5}, {Color: theme.Surface.Alpha(0), At: 0.9}}}
			ui.Box(c.Key("ex")).Grow(1).Shrink(1).MinHeight(0).Children(func() {
				ui.Box(c).Absolute().Top(0).Bottom(0).Left(-pad + 1).Right(-pad + 1).LinearGradient(scrim).IgnoreInput(true)
				ui.Box(c).Absolute().Fill().ClipY().Effect(storyFade).Children(func() {
					ui.Text(c, post.Excerpt).FontSize(ex).LineHeight(el).TextColor(theme.Text2).Pretty().FillWidth()
				})
			})
		})
		if b.Clicked() {
			a.openPost(c, e, post, &trialFrom{title: title.Bounds(), button: b.Bounds(), style: titleStyle, size: ts})
		}
		a.byline(c, e, post, size)
	})
}

// byline is a story's writer, which opens their panel, growing out of it.
func (a *App) byline(c *ui.Context, e *explore.Entry, post explore.Post, size string) {
	face, font, top := float32(20), float32(theme.Label), float32(0)
	switch size {
	case "top":
		face, font, top = 24, theme.Body, 16
	case "second":
		top = 12
	case "brief":
		face = 16
	}
	b := ui.ButtonBase(c.Key("byline")).Label(e.Name).Margin(top, 0, 0, 0).AlignSelf(ui.Start).Gap(8).
		AlignItems(ui.Center).Radius(6).FocusRing(false).MaxWidthPercent(100).FontSize(font).TextColor(theme.Muted)
	if size != "brief" {
		b.Margin(max(top, 0), 0, 0, 0)
	}
	if b.FocusVisible() {
		b.FocusRing(true)
	}
	if a.ex.focus == "who:"+e.ID {
		a.ex.focus = ""
		b.Focus()
	}
	name := theme.Text2
	if a.hovers(b) {
		name = theme.Text
	}
	b.Children(func() {
		a.exFace(c, e, face, false, map[bool]float32{true: 9, false: 11}[size == "brief"])
		ui.Text(c, e.Name).FontWeight(500).TextColor(b.AnimateColor("name", name, a.ease(motion.FadeIn))).SingleLine().Shrink(1)
		if d := dateText(post.PublishedAt); d != "" {
			ui.Text(c, "·").Shrink(0).AccessHidden(true)
			ui.Text(c, d).Shrink(0).FontFeatures(theme.Numbers)
		}
	})
	if b.Clicked() {
		a.openFromExplore(c, e, "who:"+e.ID)
	}
}

// The grounds an author stands on (Ink): where it shows.
type inkKind uint8

const (
	inkStory inkKind = iota // a story on the front page
	inkCover                // a writer's cover
	inkSheet                // a writer's thumbnail in their panel
)

// ink is an author's ground: their latest picture (full) rising in the
// lower half, or with none, a still halo of their face's two strongest
// colours.
func (a *App) ink(c *ui.Context, e *explore.Entry, full *exPic, kind inkKind, w, h float32, hover bool) {
	// Not clipped: the card or plate it fills clips it, and a clip inside its rounded one would be masked on the CPU.
	ui.Box(c.Key("ink")).Absolute().Fill().ZIndex(-1).IgnoreInput(true).AccessHidden(true).Children(func() {
		var ground *exPic
		if kind == inkStory && full != nil {
			ground = a.ground(e, groundStory, w, h/2)
		}
		if ground != nil && ground.bmp != nil {
			// The writer's picture rises in the lower half, blurred, under a
			// scrim of the card's colour that carries the byline.
			o := float32(0.3)
			if hover {
				o = 0.36
			}
			at := func(img ui.Element) ui.Element {
				return img.Fit(ui.FillBox).Absolute().Left(0).Right(0).Bottom(0).Height(h / 2)
			}
			k := a.arrived(c, ground, motion.PictureIn)
			was := ground.under(k)
			// Match the new image's fade with the old one so their combined opacity stays bounded.
			if was != nil {
				w := at(ui.Image(c.Key("site-was"), was.bmp))
				w.Opacity(w.AnimateTo("o", o, a.ease(motion.FadeIn)) * (1 - k))
			}
			img := at(ui.Image(c.Key("site"), ground.bmp))
			img.Opacity(img.AnimateTo("o", o, a.ease(motion.FadeIn)) * k)
			ui.Box(c).Absolute().Fill().LinearGradient(ui.LinearGradient{Angle: 0, Stops: []ui.GradientStop{
				{Color: theme.Scrim, At: 48 / h}, {Color: theme.Scrim.Alpha(0.85), At: 58 / h}, {Color: theme.Scrim.Alpha(0.45), At: 74 / h},
				{Color: theme.Scrim.Alpha(0.12), At: 92 / h}, {Color: theme.Scrim.Alpha(0), At: 112 / h}}})
			return
		}
		// Every writer's ground glows the same quiet grey, whoever wrote it: a wall of cards each in its writer's
		// own colours reads as a row of paint swatches, not as pages.
		colors := grey
		// The two halos, baked into one picture for the box (bakeHalos): two
		// gradients each larger than the card cost the GPU more than the rest
		// of it in every frame of a scroll.
		ui.Image(c, a.ex.aura(colors, kind, w, h, a.side.moving)).Fit(ui.FillBox).Absolute().Left(0).Top(0).Width(w).Height(h)
	})
}

// halos are an aura's two discs in a box w×h, as kind places them.
func halos(colors [2]ui.Color, kind inkKind, w, h float32) [2]haloDisc {
	switch kind {
	case inkCover:
		return [2]haloDisc{halo(colors[0], 0.32, w, h, -0.3, -0.12, 1.2, 40, false), halo(colors[1], 0.18, w, h, 0, 0.1, 1, 40, true)}
	case inkSheet:
		return [2]haloDisc{halo(colors[0], 0.3, w, h, -0.3, -0.12, 1.2, 34, false), halo(colors[1], 0.18, w, h, 0.22, -0.7, 0.62, 34, true)}
	}
	return [2]haloDisc{halo(colors[0], 0.3, w, h, -0.18, -0.55, 0.78, 34, false), halo(colors[1], 0.18, w, h, 0.22, -0.7, 0.62, 34, true)}
}

// haloDisc is a radial gradient around (cx, cy), stops out to reach.
type haloDisc struct {
	cx, cy, reach float32
	stops         []ui.GradientStop
}

// auraKey is the halos a box is baked with.
type auraKey struct {
	colors [2]ui.Color
	kind   inkKind
	w, h   float32
}

// aura is the halos of a box w×h, baked (bakeHalos) once for its colours and
// size. While its box changes size in every frame (moving), as the sidebar
// folding has it, the one baked last for its colours stands in, stretched:
// baked again at every step, it would hold up every frame.
func (ex *exploreState) aura(colors [2]ui.Color, kind inkKind, w, h float32, moving bool) *ui.Bitmap {
	k, last := auraKey{colors, kind, w, h}, auraKey{colors: colors, kind: kind}
	if b := ex.auras[k]; b != nil {
		return b
	}
	if b := ex.auras[last]; moving && b != nil {
		return b
	}
	// ponytail: the auras of every card shown are kept, a few kilobytes each,
	// until there are 256; then they are baked again as they show.
	if len(ex.auras) >= 256 || ex.auras == nil {
		ex.auras = map[auraKey]*ui.Bitmap{}
	}
	b := ui.NewBitmap(bakeHalos(halos(colors, kind, w, h), w, h))
	ex.auras[k], ex.auras[last] = b, b
	return b
}

// halo is one of an aura's blurred discs: right and top (or bottom) are
// fractions of the box, as CSS's percentages, size its diameter as a
// fraction of the box's width, blurred by blur.
func halo(color ui.Color, opacity, w, h, right, edge, size, blur float32, fromBottom bool) haloDisc {
	d := size * w
	r := d / 2
	cx := w - right*w - r
	cy := edge*h + r
	if fromBottom {
		cy = h - edge*h - r
	}
	reach := r + 2*blur
	// A disc blurred as a Gaussian is: its edge at half, ±1σ at 84% and 16%, ±2σ nearly all and nothing.
	stops := []ui.GradientStop{}
	for _, s := range [][2]float32{{-2, 0.977}, {-1, 0.841}, {0, 0.5}, {1, 0.159}, {2, 0}} {
		at := (r + s[0]*blur) / reach
		if at < 0 {
			continue
		}
		stops = append(stops, ui.GradientStop{Color: color.Alpha(opacity * s[1]), At: at})
	}
	if stops[0].At > 0 {
		stops = append([]ui.GradientStop{{Color: color.Alpha(opacity * float32(phi(float64(r/blur)))), At: 0}}, stops...)
	}
	return haloDisc{cx, cy, reach, stops}
}

// phi is the standard normal distribution.
func phi(x float64) float64 { return 0.5 * (1 + math.Erf(x/math.Sqrt2)) }

// --- The streams below the front pages.

// siteStream is the design room's sites, freshest first, three across, the
// middle column half a card lower; the next nine come as the end nears.
func (a *App) siteStream(c *ui.Context, g exGeometry, live bool) {
	ex := a.ex
	list := ex.sites
	n := min(ex.shown[design], len(list))
	cw := (g.cw - 32) / 3
	ch := cw * 10 / 16
	ui.Column(c.Key("sites")).Gap(16).Padding(0, 0, ch/2, 0).Role(ui.RoleRegion).Label(locales.ExploreDesignSites()).Children(func() {
		for row := 0; row*3 < n; row++ {
			ui.Row(c.Key(row)).Gap(16).AlignItems(ui.Start).Children(func() {
				for col := range 3 {
					if i := row*3 + col; i < n {
						a.siteCard(c, list[i], cw, ch, col == 1)
					}
				}
			})
		}
		a.streamEnd(c, design, n < len(list), live, siteBatch)
	})
}

// coverStream is the writing room's writers, freshest first, each once:
// four across, three when the page is narrower than 1000.
func (a *App) coverStream(c *ui.Context, g exGeometry, live bool) {
	ex := a.ex
	list := ex.index
	n := min(ex.shown[writing], len(list))
	cols := 4
	if g.cw <= 1000 {
		cols = 3
	}
	if g.cw <= 760 {
		cols = 2
	}
	cw := (g.cw - float32(cols-1)*16) / float32(cols)
	ui.Column(c.Key("covers")).Gap(24).Role(ui.RoleRegion).Label(locales.ExploreWriters()).Children(func() {
		for row := 0; row*cols < n; row++ {
			ui.Row(c.Key(row)).Gap(16).Children(func() {
				for col := range cols {
					if i := row*cols + col; i < n {
						a.cover(c, list[i], cw, cw*4/3)
					}
				}
			})
		}
		a.streamEnd(c, writing, n < len(list), live, coverBatch)
	})
}

// streamEnd brings the next batch as the end of a stream comes within 600 of
// showing; while it is still near, the next follows at once.
func (a *App) streamEnd(c *ui.Context, room int, more, live bool, step int) {
	if !more {
		return
	}
	ex := a.ex
	end := ui.Box(c.Key("end")).Height(1).FillWidth().AccessHidden(true)
	if !live || a.warming {
		return
	}
	y := end.LayoutBounds().Y
	if end.InViewMargin(0, 0, 600, 0) && y != ex.endY[room] {
		ex.endY[room] = y
		ex.shown[room] += step
		c.Invalidate()
	}
}

// siteCard is a design site in the stream: the site itself fills the card (a
// gallery shows its own picks, turning while pointed at), and at its foot,
// on the band, its face, name and address, then the newest thing it has.
func (a *App) siteCard(c *ui.Context, e *explore.Entry, w, h float32, middle bool) {
	ex := a.ex
	picks := ex.picks[e.ID]
	gallery := len(picks) > 0
	var full *exPic
	if !gallery {
		full = a.fullShot(e)
	}
	thumb := ex.pics["thumb:"+e.ID]
	card := ui.Box(c.Key(e.ID)).Size(w, h).Radius(10).Role(ui.RoleArticle).Label(e.Name)
	dy := float32(0)
	if middle {
		dy = h / 2
		card.Translate(0, dy)
	}
	a.intoView(card, dy)
	hover := a.hovers(card)
	turn := a.turning(c, e.ID, picks, hover)
	card.Children(func() {
		// The card is one piece, its picture and the words on its foot, which grows into the first screen at the head
		// of their page and folds back out of it (shareShot): the words ride its foot, over the picture, all the way.
		frame := ui.Box(c.Key("frame")).Absolute().Fill()
		a.shareShot(c, frame, a.entryPage(e).id)
		frame.Children(func() {
			// Not clipped: the plate inside clips itself, and a rounded clip in another reaching into its corners is masked on the CPU.
			win := ui.ButtonBase(c.Key("window")).Label(locales.CommonNameColon(e.Name, e.Intro)).Absolute().Fill().Radius(10).FocusRing(false)
			if ex.focus == "card:"+e.ID {
				ex.focus = ""
				win.Focus()
			}
			if win.FocusVisible() {
				win.FocusRing(true)
			}
			// Pressed, a card gives a little at once.
			a.giveBy(card, win, 0.99)
			zoom := a.zoom(c, card, hover)
			var shown *exPic
			win.Children(func() {
				if gallery {
					shown = a.turned(c, e, turn, zoom, w, h)
					return
				}
				a.plate(c, e, plateOpt{shot: thumb, has: true, sharp: full, round: 10, zoom: zoom, w: w, h: h})
				shown = thumb
				if full != nil && full.bmp != nil {
					shown = full
				}
			})
			if win.Clicked() {
				a.openFromExplore(c, e, "card:"+e.ID)
			}
			// The caption: face, name, address and palette, then the newest thing.
			var post *explore.Post
			var work *exWork
			if gallery && turn != nil && turn.at < len(picks) {
				work = &picks[turn.at]
			} else if !gallery && len(e.Posts) > 0 {
				post = &e.Posts[0]
			}
			capH := float32(20)
			if post != nil || work != nil {
				capH += 22
			}
			// The caption takes the pointer only on its link; elsewhere it reaches the card.
			words := ui.Box(c.Key("cap")).Absolute().Fill().PassThrough()
			words.Children(func() {
				// Under the words, the band of the picture on show; on a gallery's card, each pick's own, coming in with it
				// over the last (turned).
				// They hang from the card's foot, so that they stay on it as the card grows or folds (shareShot).
				ui.Box(c.Key("bands")).Absolute().Left(0).Right(0).Bottom(0).Height(h).IgnoreInput(true).Children(func() {
					bandOf := func(pic *exPic) ui.Element { return band(c, h-14-capH-72, capH+14+72, 72, pic, 0, w, h, 10) }
					if gallery && len(turn.layers) > 0 {
						for i, l := range turn.layers {
							if b := bandOf(turn.pics[l.pic]); turn.shows[i] < 1 {
								b.Opacity(turn.shows[i])
							}
						}
					} else {
						bandOf(shown)
					}
				})
				ui.Column(c.Key("words")).Absolute().Left(16).Right(16).Bottom(14).Gap(2).Children(func() {
					ui.Row(c.Key("name")).Gap(8).AlignItems(ui.Center).Height(20).Children(func() {
						a.exFace(c, e, 20, false, 11)
						// The name before the address: the address shows only whole, beside a
						// name that fits, and not when the name is the address itself.
						ui.Text(c, e.Name).FontSize(theme.Item).LineHeight(20.0 / 15).FontWeight(600).TextColor(theme.Text).SingleLine().Shrink(1)
						if room := w - 32 - 20 - 8 - dotsW(shown, gallery); !sameHost(e.Name, e.Host) && textW(c, e.Name, theme.Item, 600)+8+textW(c, e.Host, theme.Label, 0) <= room {
							ui.Text(c, e.Host).FontSize(theme.Label).TextColor(theme.Text2).Shrink(0).NoWrap()
						}
						if !gallery && shown != nil && len(shown.dots) > 0 {
							ui.Box(c).Grow(1)
							ui.Row(c.Key("dots")).Gap(4).Padding(0, 0, 0, 8).Children(func() {
								for _, d := range shown.dots {
									dot := ui.Box(c.Key(hexOf(d))).Size(8, 8).Radius(4).Background(d).Shadow(0, 0, 0, 1, theme.DotRing)
									a.tip(c, dot, hexOf(d), false)
								}
							})
						}
					})
					switch {
					case work != nil:
						turn.pressed = a.capPost(c, e, work.post(), "pick-"+strconv.Itoa(turn.at)).Pressed()
					case post != nil:
						a.capPost(c, e, *post, "post")
					}
				})
			})
		})
	})
}

// turned is a plate standing on works turning while pointed at (turning):
// the first at rest, the next coming in over the last (covered), each as
// close as the plate's zoom has it; breathing while one is on its way. It
// returns the picture on show.
func (a *App) turned(c *ui.Context, e *explore.Entry, turn *pickTurns, zoom, w, h float32) *exPic {
	o := plateOpt{has: true, bare: true, round: 10, zoom: zoom, w: w, h: h}
	if turn == nil {
		a.plate(c, e, o)
		return nil
	}
	o.shot = turn.pics[0]
	shown := o.shot
	if p := turn.pics[turn.at]; p != nil && p.bmp != nil {
		shown = p
	}
	o.over = func() {
		for i, l := range turn.layers {
			if p := turn.pics[l.pic]; p != nil && p.bmp != nil {
				img := ui.Image(c.Key(l), p.bmp).Fit(ui.Cover).ObjectPosition(0.5, 0).Absolute()
				if turn.shows[i] < 1 {
					img.Opacity(turn.shows[i])
				}
				grown(img, w, h, zoom)
			}
		}
	}
	a.plate(c, e, o)
	if turn.at < len(turn.pics) && turn.pics[turn.at] != nil && !turn.pics[turn.at].done {
		a.breathing(c, theme.Hover)
	}
	return shown
}

// capPost is a card's newest thing, under its name: 13, its words a step
// brighter when pointed at. It is the link of that thing, by its address: a
// press let go once the card shows another opens nothing. Another thing's
// link takes its place as words do (swapWords).
func (a *App) capPost(c *ui.Context, e *explore.Entry, post explore.Post, key string) ui.Element {
	b := ui.ButtonBase(c.Key("site-post:"+post.URL)).Label(post.Title).AlignSelf(ui.Start).Justify(ui.Start).MaxWidthPercent(100).Padding(0, 0, 0, 28).Radius(6).FocusRing(false).
		Transition(a.swapWords(c))
	a.reach(c, b, "card", e.ID, post.URL)
	if b.FocusVisible() {
		b.FocusRing(true)
	}
	pointed := a.hovers(b)
	color := theme.Text2
	if pointed {
		color = theme.Text
	}
	style := func(c *ui.Context, s string) ui.Element {
		return ui.Text(c, s).FontSize(theme.Body).LineHeight(20.0 / 13).SingleLine()
	}
	var title ui.Element
	b.Children(func() {
		title = style(c.Key(key), post.Title).TextColor(b.AnimateColor("fg", color, a.ease(motion.FadeIn)))
		a.underline(title, b, pointed, theme.UnderlineHover, 4)
		a.end(title, page{kind: "explore"}, "title:"+a.postID(post.URL))
	})
	if b.Clicked() {
		a.openPost(c, e, post, &trialFrom{title: title.Bounds(), button: b.Bounds(), style: func(c *ui.Context, s string) ui.Element {
			return style(c, s).TextColor(theme.Text2)
		}, size: theme.Body})
	}
	return b
}

// pickTurns is a gallery's picks, loaded on first sight and turned on the
// lead's clock while pointed at, from one whose picture shows to the next
// (picture, title and link are always one work's); a pick whose title link is
// pressed holds.
type pickTurns struct {
	at      int
	pics    []*exPic
	asked   int // how many are asked for: the first at once, the rest once pointed at
	since   time.Time
	step    int  // the turns made since it was pointed at
	pressed bool // its title link was pressed as the card was last built
	hover   bool
	// The picks on show as one turns into another, the pick on show on top (covered), and how opaque each is; none
	// at rest on the first, which its plate shows.
	layers []layer
	shows  []float32
}

// after is the pick after at whose picture shows, going round; at for none.
func (t *pickTurns) after(at int) int {
	for i := 1; i < len(t.pics); i++ {
		if p := t.pics[(at+i)%len(t.pics)]; p != nil && p.bmp != nil {
			return (at + i) % len(t.pics)
		}
	}
	return at
}

// rest is the pick a card rests on: the first whose picture has not failed, there or on its way; the first for none.
func (t *pickTurns) rest() int {
	return max(0, slices.IndexFunc(t.pics, func(p *exPic) bool { return !failed(p) }))
}

func (a *App) turning(c *ui.Context, id string, picks []exWork, hover bool) *pickTurns {
	if len(picks) == 0 {
		return nil
	}
	t := a.ex.turns[id]
	if t == nil {
		t = &pickTurns{asked: 1}
		a.ex.turns[id] = t
	}
	// Explore built as the page left shows the work it showed, as it showed it.
	if a.ex.leaving && len(t.pics) == len(picks) {
		return t
	}
	if hover && !t.hover {
		t.asked, t.since, t.step = len(picks), c.Now(), 0
	}
	was := t.at
	t.hover = hover
	if len(t.pics) != len(picks) {
		t.pics = make([]*exPic, len(picks))
	}
	for i := range min(t.asked, len(picks)) {
		t.pics[i] = a.workPic(picks[i])
	}
	// At rest, a card stands on the first pick whose picture can show: while those asked for have all failed, the
	// next is asked for.
	for ; t.asked < len(picks) && !slices.ContainsFunc(t.pics[:t.asked], func(p *exPic) bool { return !failed(p) }); t.asked++ {
		t.pics[t.asked] = a.workPic(picks[t.asked])
	}
	if !hover {
		t.at = t.rest()
	}
	if hover && !a.still(c) && len(picks) > 1 {
		since := c.Now().Sub(t.since)
		if t.pressed {
			// Its title link pressed, the work on show holds, and holds a whole turn once let go.
			t.since = c.Now().Add(-time.Duration(t.step) * pickTurn)
			c.After(pickTurn)
		} else {
			for ; t.step < int(since/pickTurn); t.step++ {
				t.at = t.after(t.at)
			}
			c.After(pickTurn - since%pickTurn)
		}
	}
	t.at = min(t.at, len(picks)-1)
	if t.at != was {
		if len(t.layers) == 0 {
			t.layers = []layer{{pic: 0}} // from the first, which the plate shows
		}
		t.layers = over(t.layers, t.at, c.Now(), false)
	}
	// The pick on show is on top, shown at once as the card first shows, or once its picks were read again; the first,
	// once on top and whole, is its plate's.
	if n := len(t.layers); n == 0 && t.at != 0 || n > 0 && t.layers[n-1].pic != t.at {
		t.layers = over(nil, t.at, c.Now(), true)
	}
	t.layers, t.shows = covered(c, t.layers, len(picks), func(i int) bool { return i >= len(t.pics) || pictureDone(t.pics[i]) })
	if len(t.layers) == 1 && t.layers[0].pic == 0 && t.shows[0] >= 1 {
		t.layers, t.shows = nil, nil
	}
	return t
}

// zoom is a card's picture drifting a little closer while pointed at, slowly,
// the way a lens settles, and back from wherever it got to (motion.Carry);
// not under less motion.
func (a *App) zoom(c *ui.Context, card ui.Element, hover bool) float32 {
	z := float32(1)
	if hover && !a.still(c) {
		z = 1.03
	}
	if a.still(c) {
		return card.Jump("zoom", 1)
	}
	return card.AnimateTo("zoom", z, motion.Carry)
}

// plateOpt is what a card's surface shows (Plate): its small capture (shot,
// when has: nil while it is on its way), the sharp one landing over it, or
// a writer's ground.
type plateOpt struct {
	shot, sharp *exPic
	has         bool // a shot is given (undefined in Plate: the writer's ground)
	bare        bool // a gallery's: no mark while its picture comes
	writer      bool
	round       float32
	zoom        float32
	w, h        float32
	sheet       bool
	over        func() // what the plate shows over its shot, in its clip: a gallery's picks (turned)
}

// plateMatch names the surface a card and its author's panel share.
type plateMatch struct{ id string }

// plate is the surface a card stands on; it travels into the author's panel
// and back (a spring that does not bounce; at once from the keys).
func (a *App) plate(c *ui.Context, e *explore.Entry, o plateOpt) ui.Element {
	p := ui.Box(c.Key("plate")).Absolute().Fill().Radius(o.round).ClipX().ClipY().Background(theme.Surface).
		InsetShadow(0, 0, 0, 1, theme.LineSoft).AccessHidden(true).Center()
	t := ui.ElementTransition{Animation: &motion.Carry, Match: plateMatch{e.ID}, Fly: true, ScaleContent: true}
	p.Transition(a.tr(c, t))
	if o.zoom == 0 {
		o.zoom = 1
	}
	return p.Children(func() {
		if !o.has {
			a.ink(c, e, nil, map[bool]inkKind{true: inkSheet, false: inkCover}[o.sheet], o.w, o.h, false)
		} else if o.shot != nil && o.shot.bmp != nil && !(o.sharp != nil && !o.writer && o.sharp.bmp != nil && a.arrived(c, o.sharp, motion.PictureIn) >= 1) {
			// (Once the sharp one has fully covered it, the small capture is not drawn.)
			grown(ui.Image(c, o.shot.bmp).Fit(ui.Cover).ObjectPosition(0.5, 0).Absolute(), o.w, o.h, o.zoom)
		} else if !o.bare && (o.sharp == nil || o.sharp.bmp == nil) {
			if ic := a.ex.pics["icon:"+e.ID]; ic != nil && ic.bmp != nil {
				ui.Image(c, ic.bmp).Fit(ui.Cover).Size(34, 34).Radius(34 * 0.22).Opacity(0.5)
			}
		}
		// The full-size picture fades in over the small one once it has
		// loaded, so the card sharpens instead of popping.
		if o.writer {
			// A writer's latest picture sunk into the foot, dimmed and blurred,
			// baked for the plate's size (bakeGround).
			if g := a.ground(e, groundCover, o.w, o.h*0.52); g != nil && g.bmp != nil {
				gh := o.h * 0.52
				at := func(img ui.Element) ui.Element {
					return img.Fit(ui.FillBox).Absolute().Left(-o.w * (o.zoom - 1) / 2).Bottom(-gh * (o.zoom - 1) / 2).
						Width(o.w * o.zoom).Height(gh * o.zoom)
				}
				k := a.arrived(c, g, motion.PictureIn)
				if was := g.under(k); was != nil {
					at(ui.Image(c.Key("sharp-was"), was.bmp)).Opacity(1 - k)
				}
				at(ui.Image(c.Key("sharp"), g.bmp)).Opacity(k)
			}
			return
		}
		if s := o.sharp; s != nil && s.bmp != nil && s != o.shot {
			k := a.arrived(c, s, motion.PictureIn)
			grown(ui.Image(c.Key("sharp"), s.bmp).Fit(ui.Cover).ObjectPosition(0.5, 0).Absolute().Opacity(k), o.w, o.h, o.zoom)
		}
		if o.over != nil {
			o.over()
		}
	})
}

// grown places a picture filling a w×h box, z times as large around its
// middle: a zoom laid out rather than a transform, which in a rounded clip
// would have the clip masked on the CPU in every frame it moves.
func grown(img ui.Element, w, h, z float32) {
	if z == 0 {
		z = 1
	}
	img.Left(-w * (z - 1) / 2).Top(-h * (z - 1) / 2).Width(w * z).Height(h * z)
}

// cover is a writer in the room's list, read like the front page: their
// name, their latest post's title and opening, then their next two. The
// card stands on their latest picture sunk into its foot, or on their
// colours; opening it lifts that ground into their page.
func (a *App) cover(c *ui.Context, e *explore.Entry, w, h float32) {
	ex := a.ex
	full := a.fullShot(e)
	card := ui.Box(c.Key(e.ID)).Size(w, h).Radius(10).Role(ui.RoleArticle).Label(e.Name)
	a.intoView(card, 0)
	hover := a.hovers(card)
	var posts []explore.Post
	for _, p := range e.Posts {
		dup := false
		for _, q := range posts {
			dup = dup || q.Title == p.Title
		}
		if !dup && len(posts) < 3 {
			posts = append(posts, p)
		}
	}
	card.Children(func() {
		open := ui.ButtonBase(c.Key("open")).Label(locales.CommonNameColon(e.Name, e.Intro)).Absolute().Fill().Radius(10).FocusRing(false)
		if ex.focus == "card:"+e.ID {
			ex.focus = ""
			open.Focus()
		}
		if open.FocusVisible() {
			open.FocusRing(true)
		}
		a.giveBy(card, open, 0.99)
		zoom := a.zoom(c, card, hover)
		open.Children(func() {
			a.plate(c, e, plateOpt{sharp: full, writer: true, round: 10, zoom: zoom, w: w, h: h})
		})
		if open.Clicked() {
			a.openFromExplore(c, e, "card:"+e.ID)
		}
		words := ui.Column(c.Key("read")).Absolute().Fill().Padding(18, 18, 16, 18).Gap(14).PassThrough()
		words.Children(func() {
			ui.Row(c.Key("name")).Gap(8).AlignItems(ui.Center).IgnoreInput(true).Children(func() {
				a.exFace(c, e, 20, isPress(e), 11)
				ui.Text(c, e.Name).FontSize(theme.Item).LineHeight(20.0 / 15).FontWeight(600).TextColor(glow(e)).SingleLine().Shrink(1)
			})
			if len(posts) == 0 {
				return // nothing of theirs read yet: their name on the paper, no apology
			}
			latest := posts[0]
			// By the writer and the post's address: a press let go once a newer post leads opens nothing.
			lb := ui.ButtonBase(c.Key("lead:" + e.ID + "|" + latest.URL)).Label(latest.Title).Grow(1).Shrink(1).MinHeight(0).Column().AlignItems(ui.Stretch).
				Justify(ui.Start).Gap(10).Radius(6).FocusRing(false)
			a.reach(c, lb, "cover", e.ID, latest.URL)
			if lb.FocusVisible() {
				lb.FocusRing(true)
			}
			style := func(c *ui.Context, s string) ui.Element {
				return ui.Text(c, s).FontSize(theme.Subtitle).LineHeight(1.35).FontWeight(650).LetterSpacing(-0.01 * theme.Subtitle).Balance().MaxLines(3).TextColor(theme.Text)
			}
			var title ui.Element
			lb.Children(func() {
				title = style(c, latest.Title).Shrink(0)
				a.underline(title, lb, a.hovers(lb), theme.Faint, 0.2*theme.Subtitle)
				a.end(title, page{kind: "explore"}, "title:"+a.postID(latest.URL))
				if latest.Excerpt != "" {
					ui.Box(c.Key("ex")).Grow(1).Shrink(1).MinHeight(0).ClipY().Effect(coverFade).Children(func() {
						ui.Text(c, latest.Excerpt).FontSize(theme.Item).LineHeight(1.6).TextColor(theme.Text2).Pretty().FillWidth()
					})
				} else {
					ui.Box(c).Grow(1)
				}
				if d := dateText(latest.PublishedAt); d != "" {
					ui.Text(c, d).FontSize(theme.Label).LineHeight(16.0 / 12).TextColor(theme.Muted).FontFeatures(theme.Numbers).Shrink(0)
				}
			})
			if lb.Clicked() {
				a.openPost(c, e, latest, &trialFrom{title: title.Bounds(), button: lb.Bounds(), style: style, size: theme.Subtitle})
			}
			if len(posts) > 1 {
				a.toc(c, e, posts[1:], w, h)
			}
		})
	})
}

// toc is a cover's next posts at its foot, like a contents list, on the band.
func (a *App) toc(c *ui.Context, e *explore.Entry, posts []explore.Post, w, h float32) {
	full := a.ex.pics[shotKey(e)]
	n := float32(len(posts))
	listH := 20*n + 2*(n-1)
	ui.Column(c.Key("foot")).Margin(0, -18, -16, -18).Padding(0, 16, 16, 16).Children(func() {
		band(c, -88, listH+16+88, 88, full, -(h - listH - 16 - 88), w, h, 10)
		ui.Column(c.Key("toc")).Gap(2).Children(func() {
			for _, p := range posts {
				b := ui.ButtonBase(c.Key(p.URL)).Label(p.Title).Row().AlignItems(ui.End).Justify(ui.Start).Gap(12).FillWidth().Radius(6).FocusRing(false)
				a.reach(c, b, "toc", e.ID, p.URL)
				if b.FocusVisible() {
					b.FocusRing(true)
				}
				pointed := a.hovers(b)
				color := theme.Text2
				if pointed {
					color = theme.Text
				}
				style := func(c *ui.Context, s string) ui.Element {
					return ui.Text(c, s).FontSize(theme.Body).LineHeight(20.0 / 13).FontWeight(500).SingleLine()
				}
				var title ui.Element
				b.Children(func() {
					title = style(c, p.Title).Grow(1).Shrink(1).MinWidth(0).TextColor(b.AnimateColor("fg", color, a.ease(motion.FadeIn)))
					a.underline(title, b, pointed, theme.UnderlineHover, 4)
					a.end(title, page{kind: "explore"}, "title:"+a.postID(p.URL))
					if d := dateText(p.PublishedAt); d != "" {
						ui.Text(c, d).FontSize(theme.Label).LineHeight(16.0 / 12).TextColor(theme.Muted).FontFeatures(theme.Numbers).Shrink(0).NoWrap()
					}
				})
				if b.Clicked() {
					a.openPost(c, e, p, &trialFrom{title: title.Bounds(), button: b.Bounds(), style: func(c *ui.Context, s string) ui.Element {
						return style(c, s).TextColor(theme.Text2)
					}, size: theme.Body})
				}
			}
		})
	})
}

// underline draws a link's line under t, in color, fading in over FadeIn
// while on (text-decoration-color from transparent); none at rest.
func (a *App) underline(t, owner ui.Element, on bool, color ui.Color, offset float32) {
	k := owner.AnimateTo("underline", map[bool]float32{true: 1, false: 0}[on], a.ease(motion.FadeIn))
	if k > 0.01 {
		t.Underline().UnderlineOffset(offset).DecorationColor(color.Alpha(k))
	}
}

// hexOf is a colour as #RRGGBB.
func hexOf(c ui.Color) string {
	const digits = "0123456789ABCDEF"
	b := []byte{'#', 0, 0, 0, 0, 0, 0}
	for i, v := range []uint8{c.R, c.G, c.B} {
		b[1+2*i], b[2+2*i] = digits[v>>4], digits[v&15]
	}
	return string(b)
}

// textW is how wide text is set in one line at size and weight.
func textW(c *ui.Context, text string, size float32, weight int) float32 {
	w, _ := c.MeasureText(0, ui.Span{Text: text, Size: size, Weight: weight})
	return w
}

// dotsW is how wide a site card's palette is beside its name, with the gap
// before it; none on a gallery's card.
func dotsW(shown *exPic, gallery bool) float32 {
	if gallery || shown == nil || len(shown.dots) == 0 {
		return 0
	}
	n := float32(len(shown.dots))
	return 8 + 8 + n*8 + (n-1)*4
}

// sameHost reports whether a site's name is only its address (pentagram.com
// for pentagram.com), told apart from www. and case.
func sameHost(name, host string) bool {
	trim := func(s string) string { return strings.TrimPrefix(strings.ToLower(strings.TrimSpace(s)), "www.") }
	return trim(name) == trim(host)
}
