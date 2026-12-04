package app

import (
	"cmp"
	"slices"
	"strconv"
	"time"

	"github.com/egoist/mygo/ui"

	"trie/internal/explore"
	"trie/internal/locales"
	"trie/internal/motion"
	"trie/internal/theme"
)

// A kind's page (PAGES.md 类别页): the wall of the kind's works under the
// band, laid out as the kind is looked at, the galleries taking turns, and
// nothing written over it; its door opens into its ground.

// kindWall is what a kind's page keeps: its scroll, its works as the wall
// lays them out, and how many it shows so far.
type kindWall struct {
	scroll ui.ScrollState
	shown  int
	endY   float32
	all    []exWork // the kind's works as the wall lays them out (takeTurns)
	of     []exWork // the kind's works all was spread from
	order  []exWork // what of all the wall shows: all, or the works of the gallery picked in the index
	only   string   // the gallery picked in the index (its entry's ID), whose works alone the wall shows; "" for all
	// The crossing run the gallery was picked in and when, its works unfolding under the index.
	pick   uint64
	pickAt time.Time
	gen    uint64         // which wall shows: a gallery picked builds a new one
	shows  wallView       // the wall as it was last built live
	gone   []goneWall     // the walls left as galleries were picked, going where they stood (goneWalls)
	tuck                  // the index, pushed out of the way as the wall is read down
	strip  ui.ScrollState // the index scrolled sideways, with more galleries than its width holds
	focus  string         // the gallery in the index the keys are on, "" for none
	doorAt ui.Rect        // where the door was last shown, in the window (doorGround)
	art    ui.Rect        // where its drawing lay on it (doorArtBox)
	// How the door's drawing stood as it was last shown live: the ground opening out of it starts as it was.
	seen doorLit
	// When the pointer came onto the door, and onto the way back from the page; zero when it is elsewhere (stage
	// lays the page coming out unseen).
	held, back time.Time
	heldY      float32 // where Explore was scrolled to as the pointer rested on the door
	// How far the door had opened by its last frame (doorGround): the ground grown, its picture gone into the
	// window's colour, the shade under its name; and the crossing it opened in, which the wall unfolds in. Gone
	// back before it has opened, the ground draws back from there and the wall goes on from where it was.
	reach, veil, shade float32
	run                uint64
}

// wallView is a wall as it is built: the works standing on it, and how they unfold, come in through the door in
// crossing run or picked in the index, from after on, from the door's side, doorCol (wallRows).
type wallView struct {
	gen     uint64
	works   []exWork
	run     uint64
	after   time.Duration
	doorCol float32
}

// goneWall is a wall left as a gallery was picked, as it was last built: from at it goes out of focus where it
// stood, the page having scrolled up by up as it was left; seen is how far down it the view began, once known.
type goneWall struct {
	wallView
	at       time.Time
	up, seen float32
}

// doorGround is the door spreading into the ground of its kind's page
// (open), or the ground drawing back into the door (closing over Explore
// come back): one box, along the travel spring, from the door to the whole
// content area. The door's drawing and its name stay where the door was,
// as the door was pressed, and go into the window's colour as it opens
// (DoorDim), so that what lies under it is covered rather than
// dissolving and nothing between the two pages shows; closing, they show
// again, at rest, as the box nears the door, which it lands on exactly.
func (a *App) doorGround(c *ui.Context, m *move, open bool) {
	kw := a.wall(m.door)
	d := kw.doorAt
	x := m.depth.Crossing()
	gone := c.Now().Sub(a.movedAt)
	if d.W <= 0 || m.kbd || a.still(c) || gone >= x.Travel {
		if open {
			kw.reach, kw.veil, kw.shade = 1, 1, 0
		}
		return
	}
	c.After(x.Travel - gone) // drawn back into the door, it goes as the door shows again
	dim := motion.DoorDim
	g := ui.Box(c.Key("door-ground")).Absolute().ZIndex(1).ClipX().ClipY().Background(theme.Window).IgnoreInput(true).AccessHidden(true)
	opt := ui.KeyframeOptions{Run: m.run}
	// Closing, it covers Explore whole while the page's works go (motion.DoorLeave), drawing back as they are nearly gone.
	frames := []ui.Keyframe{{Value: 0}, {At: x.Travel, Value: 1, Ease: motion.TravelEase}}
	veil := []ui.Keyframe{{Value: 0}, {At: dim.Dim, Value: 1, Ease: motion.Ease}}
	shade := []ui.Keyframe{{Value: 1}, {At: dim.Shade, Value: 0, Ease: motion.Ease}}
	if !open {
		frames = []ui.Keyframe{{Value: 0}, {At: dim.Hold, Value: 0}, {At: x.Travel, Value: 1, Ease: motion.TravelEase}}
		veil = []ui.Keyframe{{Value: kw.veil}, {At: dim.Show, Value: kw.veil}, {At: dim.Shown, Value: 0, Ease: motion.Ease}}
		shade = []ui.Keyframe{{Value: kw.shade}, {At: x.Travel - dim.Shade, Value: kw.shade}, {At: x.Travel, Value: 1, Ease: motion.Ease}}
	}
	t := g.Keyframes("t", frames, opt)
	if !open {
		t = kw.reach * (1 - t) // from as far as it had opened
	}
	r := a.area
	w, h := lerpf(d.W, r.W, t), lerpf(d.H, r.H, t)
	g.Left(lerpf(d.X-r.X, 0, t)).Top(lerpf(d.Y-r.Y, 0, t)).Width(w).Height(h).Radius(10 * (1 - t))
	v, sh := g.Keyframes("veil", veil, opt), g.Keyframes("shade", shade, opt)
	if open {
		kw.reach, kw.veil, kw.shade = t, v, sh
	}
	// Opening, as the door was when it was pressed; closing, as it rests, the pointer away on the way back.
	var l doorLit
	if open {
		l = kw.seen
	}
	g.Children(func() {
		if v < 1 {
			ui.Box(c).Absolute().Left(t*(d.X-r.X)).Top(t*(d.Y-r.Y)).Size(d.W, d.H).Children(func() {
				ui.Box(c).Absolute().Left(kw.art.X).Top(kw.art.Y).Size(kw.art.W, kw.art.H).Children(func() {
					doorDrawing(c, m.door, kw.art.W, kw.art.H, l)
				})
				if sh > 0.001 {
					doorCaption(c, kindName(m.door), l.light).Opacity(sh)
				}
			})
		}
		if v > 0.001 && v < 1 {
			ui.Box(c).Absolute().Fill().Background(theme.Window).Opacity(v)
		}
	})
}

// wall is kind k's page's state.
func (a *App) wall(k string) *kindWall {
	ex := a.ex
	if ex.walls == nil {
		ex.walls = map[string]*kindWall{}
	}
	kw := ex.walls[k]
	if kw == nil {
		kw = &kindWall{}
		ex.walls[k] = kw
	}
	return kw
}

// wallLook is how a kind's wall lays its works out and looks at them.
type wallLook struct {
	cols   int
	aspect float32 // a tile's height over its width
	px, py float32 // where a tile holds its picture
	scroll bool    // lit, a picture taller than its tile scrolls on down
	lean   float32 // else lit, how close it comes
}

var wallLooks = map[string]wallLook{
	// Landing pages stand as pages, four across, from their first screen;
	// lit, a page scrolls on down.
	"landing": {cols: 4, aspect: 4.0 / 3, px: 0.5, py: 0, scroll: true, lean: 1.03},
	// Portfolios lie as screens, three across.
	"portfolio": {cols: 3, aspect: 10.0 / 16, px: 0.5, py: 0, lean: 1.03},
	// Motion as frames, three across; lit, the camera moves in.
	"motion": {cols: 3, aspect: 3.0 / 4, px: 0.5, py: 0.5, lean: 1.06},
	// Type as printed pieces, four across; lit, seen closer.
	"type": {cols: 4, aspect: 5.0 / 4, px: 0.5, py: 0.5, lean: 1.08},
	// Brands as their marks, four across.
	"brand": {cols: 4, aspect: 1, px: 0.5, py: 0.5, lean: 1.03},
}

// wallScroll is how far down a lit page scrolls, at most, in its tile's
// heights.
const wallScroll = 0.3

// kindPage is a kind's page: the way back, to the last of from, then the
// wall, the next batch coming as its end nears.
func (a *App) kindPage(c *ui.Context, k string, from []page, live bool) {
	ex := a.ex
	kw := a.wall(k)
	works := ex.kinds[k]
	if len(kw.of) != len(works) || len(works) > 0 && &kw.of[0] != &works[0] {
		kw.all, kw.of, kw.order = takeTurns(works), works, nil
	}
	if kw.order == nil {
		kw.order = onlyOf(kw.all, kw.only)
		if len(kw.order) == 0 {
			kw.only, kw.order = "", kw.all // the gallery picked has no work here any more
		}
	}
	l, ok := wallLooks[k]
	if !ok {
		l = wallLooks["portfolio"]
	}
	w := min(1200, a.area.W) - 64
	cols := l.cols
	batch := cols * 4
	sc := ui.Scroll(c.Key("scroll")).TrackScroll(&kw.scroll).Grow(1).FillWidth().Scrollbars(false)
	if live {
		a.scrolling = &kw.scroll
	}
	tw := (w - float32(cols-1)*16) / float32(cols)
	th := tw * l.aspect
	// Come in through the door, the wall unfolds under the band from the door's side: a row later for each row
	// down, half a row for each column away from the door. Left before the wall is in, back through the door or
	// elsewhere, the page goes on from where it was as it leaves; come in any other way, it is there.
	run := uint64(0)
	goes := a.left != nil && a.left.page == (page{"kind", k}) // the page left
	switch m := a.came; {
	case live && m != nil && m.to == (page{"kind", k}) && m.door == k && m.depth == motion.Deep:
		run = m.run
	case live:
		kw.run = 0
	case goes:
		run = kw.run
	}
	doorCol := float32(0)
	if d := kw.doorAt; d.W > 0 {
		left := a.area.X + (a.area.W-w)/2
		doorCol = min(float32(cols-1), max(0, (d.X+d.W/2-left)/(tw+16)-0.5))
	}
	sc.Children(func() {
		frame(c).Padding(0, 32, 140, 32).Children(func() {
			a.band(c, func() {
				way := ui.Row(c.Key("way-back"))
				if on := way.Hovered(); live && on && kw.back.IsZero() {
					kw.back = c.Now()
				} else if live && !on {
					kw.back = time.Time{}
				}
				// Come in through the door, the way back comes in with the wall, not before it over the door's ground.
				if run != 0 {
					if in := unfolding(way, run, motion.Unfold.After); in < 1 {
						way.Opacity(in)
					}
				}
				way.Children(func() { a.backLink(c, backLabel(a, backOf(from))) })
				// The page's name, for a screen reader only: on the screen the works say what kind they are.
				ui.Box(c.Key("name")).Size(0, 0).Role(ui.RoleHeading).Level(1).Label(kindName(k))
			}, func() {})
			a.kindIndex(c, kw, w, live, run)
			// The wall as the index leaves it, a gallery picked there in this build too.
			if kw.shown == 0 {
				kw.shown = batch
			}
			stands := a.stands(kw.order, kw.all)
			wv := wallView{gen: kw.gen, works: stands[:min(kw.shown, len(stands))], run: run, after: motion.Unfold.After, doorCol: doorCol}
			switch {
			case live && kw.pick != 0 && (run != 0 || c.Now().Sub(kw.pickAt) < motion.CarryFor+8*motion.Unfold.Row):
				// A gallery picked in the index: its works unfold under it from the left, at once, in the pick's own
				// crossing, which a wall come in through the door keeps from then on.
				wv.run, wv.after, wv.doorCol = kw.pick, 0, 0
			case goes:
				// The page left keeps its wall as it was last built (DESIGN.md The Leaving Page Rule).
				wv.run, wv.after, wv.doorCol = kw.shows.run, kw.shows.after, kw.shows.doorCol
			}
			if live {
				kw.shows = wv
			}
			// The walls left go under it, where they stood.
			ui.Column(c.Key("walls")).Children(func() {
				a.goneWalls(c, k, kw, l, cols, tw, th)
				ui.Column(c.Key(wv.gen)).Gap(16).Role(ui.RoleList).Label(kindName(k)).Children(func() {
					a.wallRows(c, k, l, wv, cols, tw, th, 0)
				})
			})
			if len(wv.works) < len(stands) {
				end := ui.Box(c.Key("end")).Height(1).FillWidth().AccessHidden(true)
				if live && !a.warming {
					if y := end.LayoutBounds().Y; end.InViewMargin(0, 0, 600, 0) && y != kw.endY {
						kw.endY = y
						kw.shown += batch
						c.Invalidate()
					}
				}
			}
		})
	})
	if live {
		a.openerGone(c)
	}
}

// wallRows are the works of wall v, cols across, each tw×th, from cut above
// its top; come in through the door, or picked in the index, they unfold as
// v says, and take the pointer once they show.
func (a *App) wallRows(c *ui.Context, k string, l wallLook, v wallView, cols int, tw, th, cut float32) {
	works, n := v.works, len(v.works)
	for row := 0; row*cols < n; row++ {
		r := ui.Row(c.Key(row)).Gap(16)
		if row == 0 && cut > 0 {
			r.Margin(-cut, 0, 0, 0)
		}
		r.Children(func() {
			for col := range cols {
				if i := row*cols + col; i < n {
					cell := ui.Box(c.Key(works[i].key())).Role(ui.RoleListItem)
					in := float32(1)
					if v.run != 0 && row < 4 {
						away := float32(row) + 0.5*max(float32(col)-v.doorCol, v.doorCol-float32(col))
						in = unfolding(cell, v.run, v.after+time.Duration(away*float32(motion.Unfold.Row)))
					}
					// Not come in yet, it takes no pointer: a click there falls through to the page.
					cell.IgnoreInput(in <= 0)
					a.cellIn(cell, in)
					cell.Children(func() { a.kindTile(c, k, works[i], l, tw, th) })
				}
			}
		})
	}
}

// goneWalls are the walls left as galleries were picked in the index, under the one picked coming in (DESIGN.md
// 同级切换): each where it stood, inert and unread, going out of focus as a page left does, over the crossing between
// tabs; then gone. Of each only the part the view showed goes, cut to the view's height: what blurs, backing away round
// its middle, is no larger than the view, however far down the wall was read.
func (a *App) goneWalls(c *ui.Context, k string, kw *kindWall, l wallLook, cols int, tw, th float32) {
	out := motion.Side.Crossing().Out
	kw.gone = slices.DeleteFunc(kw.gone, func(g goneWall) bool { return c.Now().Sub(g.at) >= out })
	for i := range kw.gone {
		g := &kw.gone[i]
		c.AnimationFrame()
		e := ui.Column(c.Key(g.gen)).Gap(16).Absolute().Left(0).Right(0).Height(a.area.H).ClipY().IgnoreInput(true).AccessHidden(true)
		if g.seen < 0 {
			g.seen = max(0, a.area.Y-e.LayoutBounds().Y) // as the frame it was left in laid it out
		}
		t := motion.FollowEase(min(1, float32(c.Now().Sub(g.at))/float32(out)))
		e.Top(g.seen - g.up).Opacity(1 - t)
		if b := motion.Defocus * t; b > 0.01 {
			e.Blur(b)
		}
		if s := lerpf(1, motion.Recede, t); !a.still(c) && s != 1 {
			e.TransformOrigin(0.5, 0.5).Scale(s, s)
		}
		e.Children(func() { a.wallRows(c, k, l, g.wallView, cols, tw, th, g.seen) })
	}
}

// kindIndexTop is where a kind's index stands on its page: under the band and the 32 under it.
const kindIndexTop = 52 + 32

// kindIndex is the index of the galleries a kind's works come from, over its wall (PAGES.md 类别页): 综合, then each
// gallery in the order its works first come on the wall, its face, name and how many of its works stand there. One
// picks what the wall shows, an amber line on the index's foot sliding to it. It holds at the page's top as the wall
// scrolls under it; reading down sends it up and away, scrolling up brings it back (trackIndex). A kind whose works
// all come from one gallery has none.
func (a *App) kindIndex(c *ui.Context, kw *kindWall, w float32, live bool, run uint64) {
	type item struct {
		id, name string
		n        int
		e        *explore.Entry
	}
	items := []item{{name: locales.KindAll()}}
	at := map[string]int{}
	// Counted as the wall stands them (stands).
	for _, wk := range a.stands(kw.all, kw.all) {
		i, ok := at[wk.entry.ID]
		if !ok {
			i, at[wk.entry.ID] = len(items), len(items)
			items = append(items, item{id: wk.entry.ID, name: cmp.Or(wk.entry.Name, wk.entry.Host), e: wk.entry})
		}
		items[i].n++
		items[0].n++
	}
	if _, ok := at[kw.only]; kw.only != "" && !ok {
		kw.only, kw.order = "", kw.all // none of the gallery picked stands on the wall any more
	}
	if len(items) < 3 {
		return
	}
	if live {
		kw.follow(kw.scroll.Y, kindIndexTop+200, 49, c.Now(), false, a.kbd)
	}
	// Each gallery with its face, 32 between, else 24 or 20; else 16, the index scrolling sideways when that does not
	// hold them either.
	var words float32
	for _, it := range items {
		nw, _ := c.MeasureText(0, ui.Span{Text: it.name, Size: theme.Body})
		cw, _ := c.MeasureText(0, ui.Span{Text: strconv.Itoa(it.n), Size: theme.Label})
		words += nw + 6 + cw + 1
	}
	gaps, faces := float32(len(items)-1), float32(len(items)-1)*(20+8)
	gap := float32(16)
	for _, g := range []float32{32, 24, 20} {
		if words+faces+gaps*g <= w {
			gap = g
			break
		}
	}
	row := ui.Row(c.Key("index")).Width(w).Height(48).Margin(0, 0, 24, 0).Sticky().Top(0).ZIndex(4).
		Background(theme.Window).Role(ui.RoleRadioGroup).Label(locales.KindIndex())
	// Pushed out of the way as the wall is read down, as the reader's bar (tuck); it comes down while one of its
	// galleries has the focus. Under less motion it fades where it is; from the keys it is there or gone at once.
	y, o := kw.stand(c, row, 49, row.FocusWithin(), a.kbd || !live, a.still(c))
	// Come in through the door, it comes in with the wall.
	if run != 0 {
		o *= unfolding(row, run, motion.Unfold.After)
	}
	if y != 0 {
		row.Translate(0, y)
	}
	if o < 1 {
		row.Opacity(o)
	}
	// Away, or not come in yet through the door, it takes no pointer.
	if kw.away || o <= 0 {
		row.IgnoreInput(true)
	}
	row.Children(func() {
		ui.Box(c).Absolute().Left(0).Bottom(0).Width(w).Height(1).Background(theme.Line).IgnoreInput(true).AccessHidden(true)
		// 8 past the wall either side, each item 8 wider either side than its face and words: its focus ring is inside
		// what the strip clips, and the words stand on the wall's edges.
		strip := ui.ScrollHorizontal(c.Key("strip")).TrackScroll(&kw.strip).Width(w+16).Height(48).Margin(0, -8).Scrollbars(false)
		a.control(strip) // held at the page's top, under the window's drag strip
		// Scrolling sideways, it fades over 32 at an edge with more past it, as much as there is up to 32.
		if s := kw.strip; s.MaxX > 0 {
			l, r, e := min(1, s.X/32), min(1, (s.MaxX-s.X)/32), 32/(w+16)
			strip.MaskLinearGradient(ui.LinearGradient{Angle: 90, Stops: []ui.GradientStop{{Color: theme.Text.Alpha(1 - l), At: 0},
				{Color: theme.Text, At: e}, {Color: theme.Text, At: 1 - e}, {Color: theme.Text.Alpha(1 - r), At: 1}}})
		}
		// One picked, or come to from the keys, within 32 of the strip's edges comes to its middle, clear of the fade.
		reveal := func(b ui.Element, glide bool) {
			r, box := b.LayoutBounds(), strip.LayoutBounds()
			if r.X < box.X+32 || r.X+r.W > box.X+box.W-32 {
				o := ui.ScrollIntoViewOptions{Inline: ui.ScrollCenter}
				if glide {
					o.Animation = &motion.Scroll
				}
				b.ScrollIntoView(o)
			}
		}
		focused := ""
		strip.Children(func() {
			// The items in a row of their own, which the amber line goes along, scrolling with them.
			shelf := ui.Row(c.Key("items")).Height(48).Gap(gap - 16).AlignItems(ui.Center).Shrink(0)
			shelf.Children(func() {
				var picked ui.Rect
				for _, it := range items {
					on := it.id == kw.only
					b := ui.ButtonBase(c.Key("g:"+it.id)).Role(ui.RoleRadio).Checked(on).Label(locales.KindIndexItem(it.name, it.n)).
						Height(48).Padding(0, 8).Radius(8).Gap(8).AlignItems(ui.Center).Shrink(0).FocusRing(false).FocusRingOffset(-4)
					if b.Clicked() {
						a.pickGallery(c, kw, it.id)
						reveal(b, !a.kbd && !a.still(c))
					}
					if on {
						picked = b.LayoutBounds()
					}
					focus := b.FocusVisible()
					if focus {
						b.FocusRing(true)
						if focused = it.id; kw.focus != it.id {
							reveal(b, false)
						}
					}
					lit := float32(0)
					if on || b.Hovered() || focus && a.kbd {
						lit = 1
					}
					light := b.AnimateTo("light", lit, a.ease(motion.FadeIn))
					b.Children(func() {
						if it.e != nil {
							a.exFace(c, it.e, 20, false, 11).Opacity(lerpf(0.56, 1, light))
						}
						ui.Row(c).Gap(6).AlignItems(ui.Center).Shrink(1).MinWidth(0).AccessHidden(true).Children(func() {
							ui.Text(c, it.name).FontSize(theme.Body).LineHeight(16.0 / 13).SingleLine().Ellipsis("…").Shrink(1).
								TextColor(theme.Text2.Mix(theme.Text, light))
							ui.Text(c, strconv.Itoa(it.n)).FontSize(theme.Label).LineHeight(16.0 / 12).FontFeatures(theme.Numbers).NoWrap().
								Shrink(0).TextColor(theme.Muted.Mix(theme.Text2, light))
						})
					})
				}
				// The amber line under the one picked, on the index's foot: one line that slides along to the one picked on
				// Carry, as wide as it.
				if box := shelf.LayoutBounds(); picked.W > 0 {
					line := ui.Box(c.Key("mark")).Absolute().Bottom(0).Height(2).Radius(1).Background(theme.Accent).IgnoreInput(true).AccessHidden(true)
					lo, hi := picked.X-box.X+8, picked.X-box.X+picked.W-8
					if a.kbd || a.still(c) {
						lo, hi = line.Jump("lo", lo), line.Jump("hi", hi)
					} else {
						lo, hi = line.AnimateTo("lo", lo, motion.Follow), line.AnimateTo("hi", hi, motion.Follow)
					}
					line.Left(lo).Width(max(0, hi-lo))
				}
			})
		})
		kw.focus = focused
	})
}

// pickGallery has the wall show the works of the gallery id alone, or all of them for ""; the one picked, picked
// again, is all of them. The wall comes back to its start under the index, the works unfolding there from the
// left, while the wall left goes out of focus where it stood (goneWalls); from the keys or under less motion the
// one picked is there at once.
func (a *App) pickGallery(c *ui.Context, kw *kindWall, id string) {
	if id == kw.only {
		id = ""
	}
	if id == kw.only {
		return
	}
	was := kw.scroll.Y
	kw.only, kw.order, kw.shown, kw.endY, kw.gen = id, onlyOf(kw.all, id), 0, 0, kw.gen+1
	// The works it leaves off give their places in the queue up (wanted), as works scrolled away do.
	shown := map[string]bool{}
	for _, w := range kw.order {
		shown[workKey(w)] = true
	}
	for _, w := range kw.all {
		if k := workKey(w); !shown[k] {
			if p := a.ex.pics[k]; p != nil && !p.done {
				a.ex.away.Store(k, true)
			}
		}
	}
	kw.scroll.Y = min(kw.scroll.Y, kindIndexTop)
	kw.pick = 0
	if !a.kbd && !a.still(c) {
		a.run++
		kw.pick, kw.pickAt = a.run, c.Now()
		// The walls left stay where they stood as the page scrolls up.
		up := was - kw.scroll.Y
		for i := range kw.gone {
			kw.gone[i].up += up
		}
		kw.gone = append(kw.gone, goneWall{wallView: kw.shows, at: c.Now(), up: up, seen: -1})
	}
}

// onlyOf is works, or those of the gallery id alone.
func onlyOf(works []exWork, id string) []exWork {
	if id == "" {
		return works
	}
	var out []exWork
	for _, w := range works {
		if w.entry.ID == id {
			out = append(out, w)
		}
	}
	return out
}

// failed reports whether p is a picture that could not be had.
func failed(p *exPic) bool { return p != nil && p.done && p.bmp == nil }

// stands is what of works stands on a kind's wall, and so in its index's
// counts (PAGES.md 类别页): a work whose picture cannot be had under the list
// now shown is left off, as a site whose first screen cannot be taken is left
// out of Explore's stream, the next standing in its place; unless no work of
// the kind, all, has a picture to show (offline, none kept), when all stand,
// waiting for theirs. One that could not be had under an earlier list stands
// again, its picture asked for anew as it comes near the window (nearPic).
func (a *App) stands(works, all []exWork) []exWork {
	if !slices.ContainsFunc(all, func(w exWork) bool { p := a.ex.pics[workKey(w)]; return p != nil && p.bmp != nil }) {
		return works
	}
	return slices.DeleteFunc(slices.Clone(works), func(w exWork) bool { p := a.ex.pics[workKey(w)]; return failed(p) && p.list == a.ex.lists })
}

// unfolding is how far e has come in, come in through the door: from 0
// until delay into crossing run, to 1 along Carry.
func unfolding(e ui.Element, run uint64, delay time.Duration) float32 {
	frames := []ui.Keyframe{{Value: 0}}
	if delay > 0 { // a work picked in the index unfolds first at once: keyframes' times strictly increase
		frames = append(frames, ui.Keyframe{At: delay, Value: 0})
	}
	frames = append(frames, ui.Keyframe{At: delay + motion.CarryFor, Value: 1, Ease: motion.TravelEase})
	return e.Keyframes("unfold", frames, ui.KeyframeOptions{Run: run, NonMotion: true})
}

// cellIn is a work on the wall coming into focus as it scrolls in
// (intoView) and as it comes in through the door, in of the way, rising from
// Unfold.Rise below: one opacity and one blur for both, on the work itself,
// so that no blur is drawn inside another's layer (a blur in a layer that
// stops showing jumps to the window's top for a few frames).
func (a *App) cellIn(e ui.Element, in float32) {
	seen := a.seenOf(e, 0)
	if seen >= 1 && in >= 1 {
		return
	}
	opacity, blur := seenLook(seen)
	e.Opacity(opacity * in)
	if b := max(blur, motion.Defocus*(1-in)); b > 0.05 {
		e.Blur(b)
	}
	if in < 1 {
		e.Translate(0, motion.Unfold.Rise*(1-in))
	}
}

// kindTile is a work on its kind's wall: its picture fills it, resting as
// bright as the picture allows and coming up under the pointer, held and
// moving as its kind is looked at (wallLook); its title stands at its foot,
// lighting with it, and the gallery's face rises there as it lights. Opened, its ground spreads
// into the work's page, and gathers back into it on the way back.
func (a *App) kindTile(c *ui.Context, k string, w exWork, l wallLook, tw, th float32) {
	b := ui.ButtonBase(c.Key(w.key())).Label(locales.ExploreWorkCard(w.title, w.entry.Name)).Size(tw, th).Radius(10).ClipX().ClipY().
		Background(theme.Surface).FocusRing(false)
	// Asked for as it comes near the window; gone far while it waits its turn, it gives its place up (nearPic).
	pic := a.nearPic(b, w)
	a.reach(c, b, "wall", w.entry.ID, w.url)
	if a.lay != nil && a.layRow != "" {
		a.layInto(page{"kind", k}, a.postID(w.url), b.LayoutBounds())
	}
	focus := b.FocusVisible()
	if focus {
		b.FocusRing(true).FocusRingOffset(-2)
	}
	a.give(b, 0.99)
	on := float32(0)
	if b.Hovered() || focus {
		on = 1
	}
	light := b.AnimateTo("light", on, a.glow())
	look := light
	if a.still(c) {
		look = 0
	}
	if b.Clicked() {
		a.openPost(c, w.entry, w.post(), &trialFrom{button: b.LayoutBounds()})
	}
	icon := a.ex.pics["icon:"+w.entry.ID]
	b.Children(func() {
		if pic != nil && pic.bmp != nil {
			py, z := l.py, lerpf(1, l.lean, look)
			if d := overhang(pic, tw, th); l.scroll && d > 1 {
				py, z = lerpf(l.py, min(1, wallScroll*th/d), look), 1
			}
			img := ui.Image(c, pic.bmp).Fit(ui.Cover).ObjectPosition(l.px, py).Absolute().Opacity(a.arrived(c, pic, motion.PictureIn))
			grown(img, tw, th, z)
			// Half as dim as a picture alone rests (toneOf): a wall of white pages stays a wall of pages, and the one
			// under the pointer comes up whole.
			if v := 1 - lerpf(lerpf(pic.rest, 1, 0.5), 1, light); pic.rest > 0 && v > 0.001 {
				ui.Box(c).Absolute().Fill().Background(theme.Darken).Opacity(v).IgnoreInput(true)
			}
		}
		if pic != nil && !pic.done {
			a.breathing(c, theme.Hover)
		}
		// The title always stands on the words' band (baked for the picture at rest), text-2, lit to text; the
		// gallery's face comes up at the band's right end only when lit: at rest a wall of faces would be noise, and the
		// index over the wall names the galleries.
		capH := float32(56)
		ui.Box(c.Key("cap")).Absolute().Left(0).Right(0).Bottom(0).Height(capH).IgnoreInput(true).ZIndex(1).Children(func() {
			bandOver(c, bandKey{w: tw, h: capH, rise: 32, y: -(th - capH), ph: th, pw: tw, px: l.px, py: l.py}, pic, 10)
			right := float32(12)
			if icon != nil && icon.bmp != nil {
				right = 40
				if light > 0.01 {
					ui.Box(c).Absolute().Right(10).Bottom(10).Size(20, 20).Radius(10).Background(theme.Text).Opacity(light).Translate(0, 4*(1-look)).
						Children(func() { ui.Image(c, icon.bmp).Fit(ui.Cover).Fill().Radius(10) })
				}
			}
			ui.Text(c, w.title).FontSize(theme.Body).LineHeight(20.0 / 13).FontWeight(600).TextColor(theme.Text2.Mix(theme.Text, light)).
				SingleLine().Ellipsis("…").Absolute().Left(12).Right(right).Bottom(10)
		})
		ui.Box(c).Absolute().Fill().Radius(10).InsetShadow(0, 0, 0, 1, theme.LineSoft).IgnoreInput(true).ZIndex(3)
	})
}

// overhang is how much taller than a tile tw×th a picture covering it is.
func overhang(p *exPic, tw, th float32) float32 {
	iw, ih := p.bmp.Size()
	if iw <= 0 || ih <= 0 {
		return 0
	}
	s := max(tw/float32(iw), th/float32(ih))
	return float32(ih)*s - th
}

// takeTurns is a kind's works as its wall lays them out: the newest first,
// then each gallery's over the wall by its share of them, newest first
// within it, none three times running while another has works left.
func takeTurns(works []exWork) []exWork {
	if len(works) < 3 {
		return works
	}
	var gals [][]exWork
	at := map[string]int{}
	for _, w := range works {
		i, ok := at[w.entry.ID]
		if !ok {
			i = len(gals)
			at[w.entry.ID] = i
			gals = append(gals, nil)
		}
		gals[i] = append(gals[i], w)
	}
	next := make([]int, len(gals))
	out := make([]exWork, 0, len(works))
	take := func(g int) {
		out = append(out, gals[g][next[g]])
		next[g]++
	}
	left := func(g int) bool { return next[g] < len(gals[g]) }
	// ran reports whether gallery g has the last two places.
	ran := func(g int) bool {
		n, id := len(out), gals[g][0].entry.ID
		return n >= 2 && out[n-1].entry.ID == id && out[n-2].entry.ID == id
	}
	take(at[works[0].entry.ID])
	for len(out) < len(works) {
		others := 0
		for g := range gals {
			if left(g) {
				others++
			}
		}
		best, key := -1, 0.0
		for g := range gals {
			if !left(g) || ran(g) && others > 1 {
				continue
			}
			kg := (float64(next[g]) + 0.5) / float64(len(gals[g]))
			if best < 0 || kg < key || kg == key && exTime(gals[g][next[g]].publishedAt) > exTime(gals[best][next[best]].publishedAt) {
				best, key = g, kg
			}
		}
		take(best)
	}
	return out
}
