package app

import (
	"time"

	"github.com/egoist/mygo/ui"

	"trie/internal/locales"
	"trie/internal/motion"
	"trie/internal/theme"
)

// A work whose gallery gives its site's pages whole (pageWork) is read page by page, as an article is read down: the
// strip of its pages, the work's own strip (workStrip), held at the top while a page shows, its names alone, then the
// page picked, whole, at the column's width. A page clicked shows large in the viewer from where it was clicked; picked
// from the strip held at the top, a page read into starts where it was left, at its top the first time.

// pageWork says whether rp's work gives its site's pages whole (longPage), the first of its pictures at least, its
// recording aside: it plays over the first screen, above the pages.
func (a *App) pageWork(rp *readerPage) bool {
	first, n := a.pictureSet(rp)
	for s := first; s <= n; s++ {
		if s > 0 {
			if f := rp.work.Sections[s-1].Film; f != nil && *f != "" {
				continue // a recording is none of its pages (stageList)
			}
		}
		t, _, _ := a.stagePart(rp, s)
		return t.ok() && t.size[1] >= longPage*t.size[0]
	}
	return false // no picture yet, or recordings alone
}

// pageName is what page s is called in the strip: 首页 for the work's own first screen, a page as the gallery names it.
func pageName(rp *readerPage, s int) string {
	if s == 0 {
		return locales.WorkHomePage()
	}
	return stageName(rp, s)
}

// pageOf is the page rp's reader shows of a work read page by page (pagePicture), which its place keeps (keepPosition);
// 0 for an article and for a work shown as any other.
func (a *App) pageOf(rp *readerPage) int {
	if rp.work == nil || !a.pageWork(rp) {
		return 0
	}
	return rp.pageShown
}

// workPages builds the strip of the work's pages and the page picked. It returns its top margin, 36 clear of the words
// before it.
func (a *App) workPages(c *ui.Context, rp *readerPage) float32 {
	list := a.stageList(rp)
	s := a.staged(rp)
	if s < 0 && len(list) > 0 {
		s = list[0]
	}
	ui.Column(c.Key("pages")).Children(func() {
		if len(list) > 1 {
			a.workStrip(c, rp, s, list, true, true, 0)
		}
		a.pagePicture(c, rp, s)
	})
	return 36
}

// heldGround is the pointer's ground under the names of the strip held at the top (fold): a pill top down the strip's
// row, under the name pointed at, at, w wide, gliding from name to name, staying where it was as it fades.
func (a *App) heldGround(c *ui.Context, rp *readerPage, row ui.Element, at ui.Rect, w, top, fold float32) {
	box := row.LayoutBounds()
	on := at.W > 0 && box.W > 0 && !a.kbd
	if on {
		rp.indexHover = ui.Rect{X: at.X - box.X, W: w}
	}
	g := ui.Box(c.Key("pointer-ground")).Absolute().ZIndex(-1).Top(top).Height(24).Radius(12).Background(theme.Hover).
		IgnoreInput(true).AccessHidden(true)
	shown := g.AnimateTo("o", map[bool]float32{true: 1, false: 0}[on], a.ease(motion.FadeIn))
	move := func(key string, to float32) float32 {
		if shown < 0.01 || a.still(c) {
			return g.Jump(key, to) // it comes in where the pointer is
		}
		return g.AnimateTo(key, to, motion.Follow)
	}
	r := rp.indexHover
	g.Opacity(shown * fold).Left(move("x", r.X)).Width(move("w", r.W))
}

// pageTurn is the page a pick from the strip left, from, at the time it was picked, letting go where it showed over
// the one picked, which comes into focus in its place; dy is how far the reader moved to show
// the one picked from where it was left, and focus the middle of what showed of the page left, in its own terms, which
// it backs away from.
type pageTurn struct {
	from      int
	at        time.Time
	dy, focus float32
}

// turnPage picks page to, from page from, as turnPlace keeps their places.
func (a *App) turnPage(c *ui.Context, rp *readerPage, from, to int) {
	rp.show, rp.picked, rp.pickAt, rp.flies = to, true, c.Now(), false
	rp.turn = pageTurn{}
	if !a.kbd {
		rp.turn = pageTurn{from: from, at: c.Now()} // from the keys the page picked is simply there
	}
	idx, pic := rp.pageIndex, rp.pageBox
	under := idx.Y + idx.H
	_, wh := c.Size()
	rp.turn.focus = (max(pic.Y, under)+min(pic.Y+pic.H, wh))/2 - pic.Y
	rp.turn.dy = turnPlace(rp, from, to)
}

// turnPlace moves the reader for page to to take the place of page from, as the frame before laid them out, and
// returns how far. Read into, under the strip held at the top, the page left keeps how far down it was read, and the
// one picked shows from where it was left, its top the first time, the bar staying as it is; above that, the page
// changes where it is.
func turnPlace(rp *readerPage, from, to int) float32 {
	idx, pic := rp.pageIndex, rp.pageBox
	under := idx.Y + idx.H
	if rp.r == nil || idx.H <= 0 || pic.Y > under+1 { // the strip in its place, 16 over the page
		return 0
	}
	if rp.pageAt == nil {
		rp.pageAt = map[int]float32{}
	}
	rp.pageAt[from] = under - pic.Y
	// A move the reader is sent on, not reading: the bar stays as it is (trackBar).
	d := rp.pageAt[to] - rp.pageAt[from]
	rp.r.Scroll.Y += d
	rp.lastY += d
	return d
}

// pagePicture is page s, whole, at the column's width, on the screenshot ground and shadow; its place breathes while it
// is on its way, as tall as it will be; one that did not load shows so in a 16:10 frame, as the viewer shows it. Picked
// from the strip by the pointer, it comes into focus out of a 2 DIP blur over SwapIn while the page it took the place of
// lets go over it, where it showed, over SwapOut. While it shows large, the part of it the viewer shows is empty.
func (a *App) pagePicture(c *ui.Context, rp *readerPage, s int) {
	v, now, col := &a.viewer, c.Now(), a.column()
	img, part := a.stageImage(rp, s)
	tall := col * 10 / 16
	p := a.thumbs["work:"+stageKey(rp, s)]
	if p.ok() {
		tall = col * float32(p.size[1]) / float32(p.size[0])
	}
	name := pageName(rp, s)
	box := ui.Box(c.Key("page")).Width(col).Height(tall).Margin(16, 0, 0, 0).Radius(10).Background(theme.Surface).
		Shadow(0, 0, 0, 1, theme.LineSoft).Shadow(0, 16, 32, -16, theme.ShadowShot).ClipX().ClipY()
	coming := img == nil && a.stageComing(rp, s, part)
	failed := img == nil && !coming && !p.ok()
	switch {
	case coming:
		box.Role(ui.RoleStatus).Label(locales.WorkShotLoading(name))
		a.waitingGround(c, box)
	case failed:
		label := locales.ReaderImageFailed()
		if name != "" {
			label = locales.ReaderImageFailedAlt(name)
		}
		box.Role(ui.RoleImage).Label(label)
	}
	at := box.LayoutBounds()
	rp.pageBox, rp.pageShown = at, s
	box.Children(func() {
		t := rp.turn
		since := now.Sub(t.at)
		turning := !t.at.IsZero() && t.from != s && since < motion.CarryFor
		if img != nil {
			pic := ui.Image(c.Key(s), img).Fill().Radius(10).IgnoreInput(true).Label(name)
			a.lateIn(c, rp, part, pic, 1, motion.PictureIn)
			if turning {
				// Whole under the page letting go, so that no darker moment falls between the two, coming into focus.
				delete(rp.lateAt, part)
				k := motion.TravelEase(float32(since) / float32(motion.CarryFor))
				pic.Blur(2 * (1 - k))
				c.AnimationFrame()
			}
		}
		if failed {
			ui.Column(c.Key("failed")).Absolute().Fill().Center().Gap(8).FontSize(theme.Body).LineHeight(1.5).TextColor(theme.Muted).
				IgnoreInput(true).AccessHidden(true).Children(func() {
				a.icon(c, "brokenImage", 20, false)
				ui.Text(c, locales.ReaderImageFailed())
			})
		}
		// The page left, where it showed, letting go over the one picked: it goes out of focus, backs away from the middle
		// of what showed of it and fades; under less motion it only fades.
		var old *ui.Bitmap
		if turning && since < motion.FollowFor {
			old, _ = a.stageImage(rp, t.from)
		}
		if old != nil {
			ow, oh := old.Size()
			oldH := col * float32(oh) / float32(max(1, ow))
			k := motion.FollowEase(float32(since) / float32(motion.FollowFor))
			e := ui.Image(c.Key("left"), old).Absolute().Left(0).Top(t.dy).Size(col, oldH).Radius(10).Opacity(1 - k).
				IgnoreInput(true).AccessHidden(true)
			if !a.still(c) {
				sc := 1 - (1-motion.Recede)*k
				e.Blur(motion.Defocus*k).TransformOrigin(0.5, max(0, min(1, t.focus/max(1, oldH)))).Scale(sc, sc)
			}
			c.AnimationFrame()
		}
		if v.rp == rp && v.shot-1 == s && v.hides(now, a.still(c)) && v.band.H > 0 {
			ui.Box(c.Key("lent")).Absolute().Left(0).Width(col).Top(v.band.Y - at.Y).Height(v.band.H).Background(theme.Surface).
				IgnoreInput(true).AccessHidden(true)
		}
		b := ui.ButtonBase(c.Key("zoom")).Label(locales.ReaderViewLargerAlt(name)).Absolute().Fill().Radius(10).Cursor(ui.CursorZoomIn).
			FocusRing(false).Disabled(img == nil)
		if b.FocusVisible() {
			b.FocusRing(true).FocusRingOffset(-2)
		}
		if b.Clicked() && at.H > 0 {
			// Where it was clicked, or from the keys the middle of what shows of it.
			_, y, over := b.PointerPosition()
			if a.kbd || !over {
				_, wh := c.Size()
				y = (max(at.Y, 0)+min(at.Y+at.H, wh))/2 - at.Y
			}
			*v = viewer{open: true, rp: rp, shot: s + 1, label: locales.ViewerScreenshots(), run: v.run + 1, since: now,
				instant: a.kbd, at: y / at.H}
		}
	})
}
