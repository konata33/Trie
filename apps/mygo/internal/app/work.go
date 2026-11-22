package app

import (
	"bytes"
	"crypto/sha1"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"image"
	"image/color"
	"io"
	"log"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"trie/internal/library"
	"trie/internal/locales"
	"trie/internal/motion"
	"trie/internal/reader"
	"trie/internal/reading"
	"trie/internal/theme"
	"trie/internal/video"
)

// A design gallery's work: its recording or first
// screen on the screenshot ground, its parts as a contact sheet, who made it
// with the way to the real site, and the labelled facts after the words.

// workImage decodes a data: picture of a work, once.
func (a *App) workImage(key string, data *string) *ui.Bitmap {
	if data == nil || !strings.HasPrefix(*data, "data:image/") {
		return nil
	}
	if t, ok := a.thumbs["work:"+key]; ok {
		return t.img
	}
	t := &thumb{done: true}
	if _, b64, ok := strings.Cut(*data, ";base64,"); ok {
		if b, err := base64.StdEncoding.DecodeString(b64); err == nil {
			img := reader.WebP(b)
			if img == nil {
				img, _, _ = image.Decode(bytes.NewReader(b))
			}
			if img != nil {
				t.img, t.edges = ui.NewBitmap(img), edgesOf(img)
			} else {
				t.img, _ = ui.DecodeBitmap(b)
			}
		}
	}
	a.thumbs["work:"+key] = t
	return t.img
}

// edgesOf are the colours of img's top, right, bottom and left edges, each where most of it is one colour (within 12
// of the middle one, channel by channel), as a page's ground is; zero where it is not, as along a photograph.
func edgesOf(img image.Image) (sides [4]ui.Color) {
	b := img.Bounds()
	if b.Dx() < 2 || b.Dy() < 2 {
		return sides
	}
	along := func(n int, at func(i int) color.Color) ui.Color {
		step := max(1, n/200)
		var px []color.NRGBA
		for i := 0; i < n; i += step {
			px = append(px, color.NRGBAModel.Convert(at(i)).(color.NRGBA))
		}
		mid := func(of func(color.NRGBA) uint8) uint8 {
			v := make([]uint8, len(px))
			for i, p := range px {
				v[i] = of(p)
			}
			slices.Sort(v)
			return v[len(v)/2]
		}
		m := color.NRGBA{mid(func(p color.NRGBA) uint8 { return p.R }), mid(func(p color.NRGBA) uint8 { return p.G }),
			mid(func(p color.NRGBA) uint8 { return p.B }), mid(func(p color.NRGBA) uint8 { return p.A })}
		near := func(x, y uint8) bool { return max(x, y)-min(x, y) <= 12 }
		same := 0
		for _, p := range px {
			if near(p.R, m.R) && near(p.G, m.G) && near(p.B, m.B) {
				same++
			}
		}
		if m.A < 250 || same*5 < len(px)*4 {
			return ui.Color{}
		}
		return ui.Color{R: m.R, G: m.G, B: m.B, A: 255}
	}
	w, h := b.Dx(), b.Dy()
	sides[0] = along(w, func(i int) color.Color { return img.At(b.Min.X+i, b.Min.Y) })
	sides[1] = along(h, func(i int) color.Color { return img.At(b.Max.X-1, b.Min.Y+i) })
	sides[2] = along(w, func(i int) color.Color { return img.At(b.Min.X+i, b.Max.Y-1) })
	sides[3] = along(h, func(i int) color.Color { return img.At(b.Min.X, b.Min.Y+i) })
	return sides
}

// workFit is how a picture pw × ph shows in a frame ratio wide to its height, whose first picture is fw wide. Of about
// the frame's shape (within 12%) it fills it. A gallery of websites (pages) shows screenshots of them: one as wide as
// the first and as tall as the frame or taller fills the frame from the top, as a page's top shows; a strip wider than
// the frame (a section) or a narrower screen (a phone's) shows whole in the middle, rather than blown up and cut. Any
// other gallery's pictures are works in themselves, a square mark, an upright poster: they show whole.
func workFit(pw, ph, fw int, ratio float32, pages bool) (fit ui.Fit, py float32) {
	r := float32(pw) / float32(max(1, ph))
	switch {
	case pages && r <= ratio*1.12 && float32(pw) >= 0.7*float32(fw):
		return ui.Cover, 0
	case math.Abs(float64(r/ratio-1)) < 0.12:
		return ui.Cover, map[bool]float32{true: 0, false: 0.5}[pages]
	}
	return ui.Contain, 0.5
}

// stageGround fills e, which shows picture s of rp's work whole in a frame ratio wide to its height, where the picture
// leaves room: above and below one wider than the frame, beside one narrower, each side in the colour of the picture's
// edge there, so that its page goes on past it; the frame's own where that edge is not one colour.
func (a *App) stageGround(e ui.Element, rp *readerPage, s int, ratio float32) {
	img, _ := a.stageImage(rp, s)
	t := a.thumbs["work:"+stageKey(rp, s)]
	if img == nil || t == nil {
		e.Background(theme.Surface)
		return
	}
	side := func(c ui.Color) ui.Color {
		if c.A == 0 {
			return theme.Surface
		}
		return c
	}
	pw, ph := img.Size()
	angle, from, to := float32(180), side(t.edges[0]), side(t.edges[2])
	if float32(pw)/float32(max(1, ph)) < ratio {
		angle, from, to = 90, side(t.edges[3]), side(t.edges[1])
	}
	if from == to {
		e.Background(from)
		return
	}
	e.LinearGradient(ui.LinearGradient{Angle: angle, Stops: []ui.GradientStop{{Color: from, At: 0}, {Color: from, At: 0.5},
		{Color: to, At: 0.5}, {Color: to, At: 1}}})
}

// A work's pictures, as its strip lists them and its first screen shows them: s is 0 for its own first screen and i+1 for
// shot i.

// recorded says whether rp's work has a recording that plays.
func recorded(rp *readerPage) bool {
	w := rp.work
	return w.Video != nil && *w.Video != "" && !rp.rec.failed
}

// stageSet is the pictures of rp's work from first to n: from 0 when the work has a first screen of its own (its picture,
// that picture on its way, or its recording), else from 1; n is how many shots it has.
func (a *App) stageSet(rp *readerPage) (first, n int) {
	w := rp.work
	if a.workImage(rp.id+":poster", w.Poster) == nil && !rp.lateWait[reading.Poster] && !recorded(rp) {
		first = 1
	}
	return first, len(w.Sections)
}

// stageImage is picture s, nil until it comes, and the part that fetches it late.
func (a *App) stageImage(rp *readerPage, s int) (*ui.Bitmap, reading.Part) {
	if s == 0 {
		return a.workImage(stageKey(rp, s), rp.work.Poster), reading.Poster
	}
	return a.workImage(stageKey(rp, s), rp.work.Sections[s-1].Image), reading.Part(s - 1)
}

// stageKey is the key picture s of rp's work is decoded under (workImage).
func stageKey(rp *readerPage, s int) string {
	if s == 0 {
		return rp.id + ":poster"
	}
	return rp.id + ":" + strconv.Itoa(s-1)
}

// stageName is what picture s is called: 录屏 or 首屏 for the work's own, a shot as the gallery names it.
func stageName(rp *readerPage, s int) string {
	switch {
	case s > 0:
		return rp.work.Sections[s-1].Name
	case recorded(rp):
		return locales.WorkRecording()
	}
	return locales.WorkHomepageShot()
}

// stagePic is picture s as the viewer shows it; without a picture if it did not load.
func (a *App) stagePic(rp *readerPage, s int) reader.Pic {
	name, alt := stageName(rp, s), stageName(rp, s)
	if alt == "" {
		first, _ := a.stageSet(rp)
		alt = locales.WorkShotNumber(s - first + 1)
	}
	if img, _ := a.stageImage(rp, s); img != nil {
		return reader.NewPic(s+1, img, alt, name)
	}
	return reader.Pic{ID: s + 1, Alt: alt, Caption: name}
}

// staged is the picture the first screen shows: the one picked in the strip, or else the work's own, or else the first
// shot that came or is on its way; -1 for none.
func (a *App) staged(rp *readerPage) int {
	first, n := a.stageSet(rp)
	if rp.picked && rp.show >= first && rp.show <= n {
		return rp.show
	}
	for s := first; s <= n; s++ {
		if img, part := a.stageImage(rp, s); img != nil || rp.lateWait[part] || s == 0 {
			return s
		}
	}
	return -1
}

// workLate fetches the pictures of a work the read did not get to within its
// wait: the first screen, the recording and the shots,
// two at a time; each takes its place as it lands.
func (a *App) workLate(rp *readerPage) {
	if rp.lateAsked || rp.work == nil || a.warming {
		return
	}
	rp.lateAsked = true
	w, id, svc := rp.work, rp.id, a.opt.Reading
	var parts []reading.Part
	if w.Poster == nil && w.PosterSource.Value != nil && *w.PosterSource.Value != "" {
		parts = append(parts, reading.Poster)
	}
	if w.Video == nil && w.VideoSource.Value != nil && *w.VideoSource.Value != "" {
		parts = append(parts, reading.Video)
	}
	for i, s := range w.Sections {
		if s.Image == nil && s.Source.Value != nil && *s.Source.Value != "" {
			parts = append(parts, reading.Part(i))
		}
	}
	if len(parts) == 0 || svc == nil {
		return
	}
	rp.lateWait, rp.lateAt = map[reading.Part]bool{}, map[reading.Part]time.Time{}
	shots := len(w.Sections)
	two := make(chan struct{}, 2)
	for _, part := range parts {
		rp.lateWait[part] = true
		a.do(func() func() {
			if !a.opt.Sync {
				two <- struct{}{}
				defer func() { <-two }()
			}
			data, _ := svc.WorkMedia(bg, id, part)
			// A first screen that is a whole page came as its top screen; its further screens follow the shots.
			var kept *library.GalleryWork
			if part == reading.Poster && data != "" {
				if k := svc.KeptWork(id); k != nil && len(k.Sections) > shots {
					kept = k
				}
			}
			return func() {
				delete(rp.lateWait, part)
				if data == "" || rp.work != w {
					return
				}
				if part == reading.Video {
					w.Video = &data // played as the page next builds
					return
				}
				if part == reading.Poster {
					w.Poster = &data
					delete(a.thumbs, "work:"+id+":poster")
					if kept != nil && len(w.Sections) == shots {
						w.Sections = append(w.Sections, kept.Sections[shots:]...)
					}
				} else {
					w.Sections[part].Image = &data
					delete(a.thumbs, "work:"+id+":"+strconv.Itoa(int(part)))
				}
				rp.lateAt[part] = time.Time{} // timed from the frame it shows
			}
		})
	}
}

// lateIn is a late picture coming in, from 0 and 4 out of focus to rest,
// the opacity it rests at, over d from the frame it first shows; untouched
// for one that came with the read.
func (a *App) lateIn(c *ui.Context, rp *readerPage, part reading.Part, e ui.Element, rest float32, d time.Duration) {
	at, ok := rp.lateAt[part]
	if !ok || a.still(c) {
		return
	}
	if at.IsZero() {
		at = c.Now()
		rp.lateAt[part] = at
	}
	k := float32(c.Now().Sub(at)) / float32(d)
	if k >= 1 {
		delete(rp.lateAt, part)
		return
	}
	k = motion.Ease(k)
	e.Opacity(rest * k)
	if b := 4 * (1 - k); b > 0.05 {
		e.Blur(b)
	}
	c.AnimationFrame()
}

// waitingGround is a picture's place breathing softly while it is on its
// way, between the tile and the floating ground; still under less motion.
func (a *App) waitingGround(c *ui.Context, e ui.Element) {
	if a.still(c) {
		e.Background(theme.Surface)
		return
	}
	t := e.Loop("wait", 3200*time.Millisecond, ui.Linear)
	e.Background(theme.Surface.Mix(theme.Elevated, breathe(t)))
}

// workHero builds the work's first screen, its strip of shots and who made it, one under another. Each part's top margin
// collapses with what is above it, as CSS margins do: with the head's 36, a notice's 24 (afterNotice), or the part before's
// none. It returns the margin under the last part, for the body's to collapse with: 24 under who made it and under the
// first screen (the recording's line runs there), none under the strip, 36, the head's, when there is none.
func (a *App) workHero(c *ui.Context, rp *readerPage, art *library.Article, afterNotice bool) float32 {
	w := rp.work
	a.workLate(rp)
	gap, above := float32(36), map[bool]float32{false: 36, true: 24}[afterNotice]
	top := func(margin, under float32) float32 {
		margin, above, gap = max(0, margin-above), 0, under
		return margin
	}
	ui.Column(c.Key("work")).Children(func() {
		first, n := a.stageSet(rp)
		pages := a.collectsSites(art) // its pictures are screenshots of a website's pages
		v := &a.viewer
		if v.rp == rp && v.shot > 0 {
			v.land(c.Now(), n-first+1)
			if v.open {
				rp.show, rp.picked, rp.pickAt = v.shot-1+first, true, time.Time{} // the first screen follows the viewer
			}
		}
		s := a.staged(rp)
		// The recording plays over the work's own first screen alone: another picked, it lets go, and starts over once
		// the work's own is back.
		playing := s == 0 && recorded(rp)
		if !playing && (rp.rec.player != nil || rp.rec.still != nil || rp.rec.opening) {
			rp.rec.close()
		}
		if s >= 0 {
			a.workStage(c, rp, s, first, playing, pages, top(32, 24))
		}
		if n > first {
			a.workStrip(c, rp, s, first, n, pages, top(24, 0))
		}
		var by []string
		if w.Designer != nil && *w.Designer != "" {
			// The library keeps several designers joined with 、; they read with the interface's own separator.
			by = append(by, locales.WorkDesignedBy(strings.ReplaceAll(*w.Designer, "、", locales.CommonListSeparator())))
		}
		if w.BuiltWith != nil && *w.BuiltWith != "" {
			by = append(by, locales.WorkBuiltWith(*w.BuiltWith))
		}
		site := w.Site != nil && *w.Site != ""
		if len(by) == 0 && !site {
			return
		}
		ui.Row(c.Key("by")).Margin(top(16, 24), 0, 0, 0).AlignItems(ui.Center).FontSize(theme.Body).LineHeight(20.0 / 13).TextColor(theme.Muted).Children(func() {
			ui.Text(c, strings.Join(by, " · "))
			if site {
				if len(by) > 0 {
					ui.Text(c, "·").Margin(0, 8).Opacity(0.6).AccessHidden(true)
				}
				host := ""
				if w.Host != nil {
					host = *w.Host
				}
				a.hostLink(c, "site", host, *w.Site, locales.WorkOpenInBrowserTip())
			}
		})
	})
	return gap
}

// hostLink is the way to a page on its own site, under key: its host, underlined with a hairline, then the arrow;
// pressed, the page opens in the browser.
func (a *App) hostLink(c *ui.Context, key, host, href, tip string) {
	b := ui.ButtonBase(c.Key(key)).Label(host).Gap(4).AlignItems(ui.Center).Radius(6).FocusRing(false)
	color, line := theme.Text2, theme.Line
	if b.Hovered() {
		color, line = theme.Text, theme.Faint
	}
	if b.FocusVisible() {
		b.FocusRing(true)
	}
	if b.Clicked() {
		a.openExternal(c, href)
	}
	b.TextColor(b.AnimateColor("fg", color, a.ease(motion.LinkHover))).Children(func() {
		ui.Text(c, host).Underline().UnderlineOffset(3).DecorationColor(b.AnimateColor("line", line, a.ease(motion.LinkHover)))
		a.icon(c, "openArrow", 16, false)
	})
	a.tip(c, b, tip, false)
}

// workStage is the work's first screen: picture s on the screenshot ground and shadow, or its place breathing while it
// is on its way, with the recording over the work's own as it plays (playing). The frame keeps the shape of the work's
// first picture, its own first screen or else its first shot, and the pictures picked show in it as workFit says
// (pages: a gallery of websites). A picture
// picked by the pointer grows up out of the strip into it, over the strip, while the one shown goes out of focus
// beneath; from the keys
// it is simply there, and under less motion it comes into focus where it shows. A click on it shows it large in the
// viewer, which walks through all the pictures and leaves its place empty meanwhile.
func (a *App) workStage(c *ui.Context, rp *readerPage, s, first int, playing, pages bool, margin float32) {
	w, v, now := rp.work, &a.viewer, c.Now()
	img, part := a.stageImage(rp, s)
	waiting := img == nil && rp.lateWait[part]
	frame, _ := a.stageImage(rp, first)
	if frame == nil {
		frame = img
	}
	ratio, fit, py, fw := float32(16.0/10), ui.Cover, float32(0), 0
	if frame != nil {
		pw, ph := frame.Size()
		ratio, fw = max(1, float32(pw)/float32(max(1, ph))), pw // no taller than it is wide: a long page shows its top
	}
	if img != nil {
		pw, ph := img.Size()
		fit, py = workFit(pw, ph, fw, ratio, pages)
		// An upright recording's first frame is no page's top: it and the film show whole.
		if ph > pw && recorded(rp) && s == 0 {
			fit, py = ui.Contain, 0.5
		}
	}
	name := stageName(rp, s)
	alt, coming := name, locales.WorkShotLoading(name)
	if s == 0 {
		alt, coming = locales.WorkHomepageShotOf(w.Name), locales.WorkHomepageShotLoading(w.Name)
	}
	// Over the strip, which a picture picked grows up out of.
	hero := ui.Box(c.Key("poster")).FillWidth().AspectRatio(ratio).Radius(10).Margin(margin, 0, 0, 0).Background(theme.Surface).
		Shadow(0, 0, 0, 1, theme.LineSoft).Shadow(0, 16, 32, -16, theme.ShadowShot).ZIndex(1)
	if waiting {
		hero.Role(ui.RoleStatus).Label(coming)
		a.waitingGround(c, hero)
	}
	box := hero.LayoutBounds()
	rp.stageBox = box
	hero.Children(func() {
		if img != nil {
			pic := ui.Image(c.Key(s), img).Absolute().Fit(fit).ObjectPosition(0.5, py).IgnoreInput(true).Label(alt)
			if fit == ui.Contain {
				a.stageGround(pic, rp, s, ratio) // the room it leaves, in its own edges' colours
			}
			picked := s == rp.show && rp.picked && now.Sub(rp.pickAt) < time.Second
			k := float32(now.Sub(rp.pickAt)) / float32(motion.TravelIn)
			switch {
			case a.still(c):
				pic.Fill().Radius(10).Transition(a.tr(c, motion.StageStill(picked)))
			case picked && rp.flies && k < 1 && box.W > 0:
				// It grows up out of its place in the strip, from the first screen's corner, so that it scrolls
				// with the page: from the strip's 16:10 and 6 corners to the first screen's frame and 10.
				e, from := motion.TravelEase(k), rp.pickFrom
				at := func(a, b float32) float32 { return a + (b-a)*e }
				pic.Left(at(from.X, 0)).Top(at(from.Y, 0)).Size(at(from.W, box.W), at(from.H, box.H)).Radius(at(6, 10)).
					Transition(a.tr(c, motion.Stage()))
				c.AnimationFrame()
			default:
				pic.Fill().Radius(10).Transition(a.tr(c, motion.Stage()))
			}
			a.lateIn(c, rp, part, pic, 1, 420*time.Millisecond)
			if v.rp == rp && v.shot > 0 && (v.open || now.Before(v.until)) {
				pic.Opacity(0)
				v.place = pic.LayoutBounds()
			}
		}
		if playing {
			a.workRecording(c, rp, hero, ratio, fit)
			return
		}
		b := ui.ButtonBase(c.Key("zoom")).Label(locales.ReaderViewLargerAlt(name)).Absolute().Fill().Radius(10).Center().TextColor(theme.Faint).
			Cursor(ui.CursorZoomIn).FocusRing(false)
		if b.FocusVisible() {
			b.FocusRing(true).FocusRingOffset(-2)
		}
		if b.Clicked() {
			*v = viewer{open: true, rp: rp, shot: s - first + 1, label: locales.ViewerScreenshots(), run: v.run + 1, since: now, instant: a.kbd}
		}
		if img == nil && !waiting {
			b.Children(func() { a.icon(c, "brokenImage", 20, false) })
		}
	})
}

// workStrip is the strip of the work's pictures, first to n, under its first screen: a contact sheet, with an amber
// line under s, the one the first screen shows, that slides along to the one picked. It rests with a picture at its
// start. A picture that came is picked by a click,
// Enter or Space; one on its way breathes in its place, and one that did not load cannot be picked.
func (a *App) workStrip(c *ui.Context, rp *readerPage, s, first, n int, pages bool, margin float32) {
	tw, fw := (a.column()-32)/5, 0
	if frame, _ := a.stageImage(rp, first); frame != nil {
		fw, _ = frame.Size()
	}
	rp.r.Aside(c, "shots").ScrollSnap(ui.SnapProximity).Margin(margin, 0, 0, 0).Scrollbars(false).Label(locales.WorkScreenshotsOf(rp.work.Name)).Children(func() {
		ui.Row(c).Gap(8).Padding(0, 0, 4, 0).Children(func() {
			for i := first; i <= n; i++ {
				img, part := a.stageImage(rp, i)
				name := stageName(rp, i)
				waiting := img == nil && rp.lateWait[part]
				ok := img != nil || i == 0 && recorded(rp)
				label := name
				// A picture the gallery gives no name (a screen of a whole page, an FWA shot) is told by its place; the
				// strip shows no name under it.
				if label == "" {
					label = locales.WorkShotNumber(i - first + 1)
				}
				switch {
				case waiting:
					label = locales.WorkShotLoading(name)
				case !ok:
					label = locales.WorkShotFailed(name)
				}
				cur := i == s
				b := ui.ButtonBase(c.Key(i)).Label(label).Role(ui.RoleRadio).Checked(cur).Column().AlignItems(ui.Stretch).
					Justify(ui.Start).Gap(8).Width(tw).SnapAlign(ui.Start).FocusRing(false).Disabled(!ok)
				if b.Clicked() && !cur {
					rp.show, rp.picked, rp.pickAt, rp.flies = i, true, c.Now(), !a.kbd
					// Where its picture shows in the strip, from the first screen's corner.
					at, hero := b.LayoutBounds(), rp.stageBox
					rp.pickFrom = ui.Rect{X: at.X - hero.X, Y: at.Y - hero.Y, W: tw, H: tw * 10 / 16}
				}
				lit := b.Hovered() || cur
				b.Children(func() {
					f := ui.Box(c).FillWidth().AspectRatio(16.0 / 10).Radius(6).ClipX().ClipY().Background(theme.Surface).
						Center().TextColor(theme.Faint)
					if b.FocusVisible() {
						f.Shadow(0, 0, 0, 2, theme.Focus)
					} else {
						f.InsetShadow(0, 0, 0, 1, theme.LineSoft)
					}
					press := ui.Pose{}
					if b.Pressed() && !a.kbd && !cur {
						press.Scale = motion.Pressed
					}
					f.AnimatePose(press, ui.Animation{Duration: motion.WorkShot, Ease: motion.Ease})
					if waiting {
						a.waitingGround(c, f)
					}
					f.Children(func() {
						switch {
						case img != nil:
							pw, ph := img.Size()
							fit, py := workFit(pw, ph, fw, 16.0/10, pages)
							pic := ui.Image(c, img).Fit(fit).ObjectPosition(0.5, py).Fill()
							if fit == ui.Contain {
								a.stageGround(pic, rp, i, 16.0/10)
							}
							o := pic.AnimateTo("lit", map[bool]float32{true: 1, false: 0.88}[lit], a.ease(motion.WorkShot))
							pic.Opacity(o)
							a.lateIn(c, rp, part, pic, o, 360*time.Millisecond)
						case ok:
							a.icon(c, "play", 16, false) // a recording without its first screen's picture
						case !waiting:
							a.icon(c, "brokenImage", 16, false)
						}
					})
					ink := map[bool]ui.Color{true: theme.Text2, false: theme.Muted}[lit]
					if cur {
						ink = theme.Text
					}
					t := ui.Text(c, name).FontSize(theme.Label).LineHeight(16.0/12).SingleLine().Ellipsis("…").Margin(2, 0, 0, 0)
					t.TextColor(t.AnimateColor("ink", ink, a.ease(motion.WorkShot)))
				})
			}
			// The amber line under the picture shown, on the window's ground, where any picture's colours leave it clear: one
			// line, as wide as a shot, that slides along the strip to the picture picked on Carry, in the strip's own terms,
			// so that it scrolls with it (DESIGN.md 选中的光是一份).
			if s >= first {
				line := ui.Box(c.Key("mark")).Absolute().Top(tw*10/16 + 4).Height(2).Radius(1).Background(theme.Accent).
					IgnoreInput(true).AccessHidden(true)
				x := float32(s-first) * (tw + 8)
				var l float32
				if a.kbd || a.still(c) {
					l = line.Jump("l", x)
				} else {
					l = line.AnimateTo("l", x, motion.Carry)
				}
				line.Left(l).Width(tw)
			}
		})
	})
}

// recording is a work's recording as its page plays it: the player of the file it is kept in, or why
// there is none yet.
type recording struct {
	player  *ui.VideoPlayer
	still   *stillPlay // the player while the desktop asks for less motion
	dec     *video.Decoder
	run     int     // counts openings and lettings go: an opening let go meanwhile is dropped
	opening bool    // its file and its first frame are on their way
	failed  bool    // it does not decode: the first screen stands alone
	asked   bool    // the picture was clicked: under less motion it plays only once asked
	scale   float32 // the display's pixels to a DIP, as the picture last painted
}

// close lets the player go; shown again, the recording opens again from its start.
func (r *recording) close() {
	r.run++
	if r.player != nil {
		r.player.Close()
	}
	if r.still != nil {
		close(r.still.quit)
	}
	r.player, r.still, r.dec, r.opening = nil, nil, nil, false
}

// workRecording plays the recording over the first screen, muted and looping, on its own unless the desktop asks for less
// motion, when it waits to be asked. The whole picture is the control: it pauses the recording, which dims, and plays it on;
// the play mark shows before the first frame and on a paused picture pointed at or tabbed to. A trail of light just under the
// picture shows how far through the loop it is, brightest at its head.
func (a *App) workRecording(c *ui.Context, rp *readerPage, hero ui.Element, ratio float32, fit ui.Fit) {
	rec, w := &rp.rec, rp.work
	still := a.still(c)
	hero.Draw(func(p *ui.Painter, _ ui.Rect) { rec.scale = p.Scale() })
	fade := func(d time.Duration) ui.Animation {
		if still {
			return ui.Animation{Duration: time.Nanosecond} // no transitions under less motion
		}
		return a.ease(d)
	}
	p, sp := rec.player, rec.still
	started := p != nil || sp != nil
	paused := p != nil && !p.Playing() || sp != nil && sp.paused
	if started {
		var v ui.Element
		if sp != nil {
			v = ui.Image(c, sp.show(c))
		} else {
			v = ui.Video(c, p)
			if !still && !a.kbd {
				v.Opacity(v.Keyframes("in", rise(0, motion.WorkIn, motion.Ease), ui.KeyframeOptions{NonMotion: true}))
			}
		}
		v.Absolute().Fill().Fit(fit).Radius(10).AccessHidden(true)
		// Paused, it dims: brightness(0.7), black at 0.3 over it (ShadowFloat is black at 0.5).
		dim := ui.Box(c).Absolute().Fill().Radius(10).Background(theme.ShadowFloat.Alpha(0.6)).IgnoreInput(true).AccessHidden(true)
		dim.Opacity(dim.AnimateTo("dim", map[bool]float32{true: 1, false: 0}[paused], fade(motion.WorkDim)))
	}
	label := locales.WorkPlayRecording(w.Name)
	if started && !paused {
		label = locales.WorkPauseRecording(w.Name)
	}
	b := ui.ButtonBase(c.Key("recording")).Label(label).Role(ui.RoleToggleButton).Checked(started && !paused).Absolute().Fill().
		Radius(10).Center().FocusRing(false)
	if b.FocusVisible() {
		b.FocusRing(true).FocusRingOffset(-2)
	}
	if b.Clicked() {
		switch {
		case sp != nil:
			sp.paused = !sp.paused
		case p == nil:
			rec.asked = true
		case p.Playing():
			p.Pause()
		default:
			p.Play()
		}
	}
	// Only the page showing opens its recording: the page left, built on for its exit, does not take it back.
	if !started && !rec.opening && (rec.asked || !still) && !a.warming && a.page == (page{"reader", rp.id}) {
		if rec.scale == 0 {
			c.AnimationFrame() // its size in pixels is known once the picture has painted
		} else {
			px := a.column() * rec.scale
			a.openRecording(rp, *w.Video, int(px), int(px/ratio), c.Preferences().ReduceMotion)
		}
	}
	mark := !started || paused && (b.Hovered() || b.FocusVisible())
	shown := b.AnimateTo("mark", map[bool]float32{true: 1, false: 0}[mark], fade(motion.WorkMark))
	size := map[bool]float32{true: 1, false: 0.92}[mark]
	if b.Pressed() && !a.kbd {
		size = motion.Pressed
	}
	size = b.AnimateTo("markSize", size, fade(motion.WorkMarkGrow))
	b.Children(func() {
		if shown < 0.001 {
			return
		}
		filmMark(c).Opacity(shown).TransformOrigin(0.5, 0.5).Scale(size, size).Children(func() { a.icon(c, "play", 20, false) })
	})
	// The trail, on the dark just under the picture: faint where the loop began.
	var progress float32
	if rec.dec != nil {
		progress = rec.dec.Progress()
	}
	lit := map[bool]float32{true: 1, false: 0}[started]
	if paused {
		lit = 0.45
	}
	thick := map[bool]float32{true: 3, false: 2}[started && !paused && b.Hovered()]
	h := b.AnimateTo("trailHeight", thick, fade(motion.WorkTrailGrow))
	trail := ui.Box(c).Absolute().Left(0).Bottom(-8).WidthPercent(100 * progress).Height(h).IgnoreInput(true).AccessHidden(true).
		Opacity(b.AnimateTo("trail", lit, fade(motion.WorkTrail))).LinearGradient(ui.LinearGradient{Angle: 90, Stops: []ui.GradientStop{
		{Color: theme.Text.Alpha(0), At: 0}, {Color: theme.Text.Alpha(0.16), At: 0.45}, {Color: theme.Text.Alpha(0.7), At: 1}}})
	trail.Children(func() {
		head := map[bool]float32{true: 0.4, false: 1}[paused]
		ui.Box(c).Absolute().Right(-2).Top(h/2-2).Size(4, 4).Radius(2).Background(theme.Text).Shadow(0, 0, 4, 1, theme.Text.Alpha(0.4)).
			Opacity(b.AnimateTo("trailHead", head, fade(motion.WorkTrail)))
	})
}

// openRecording opens the recording off the window's thread: the file it is kept in, a decoder of frames covering w×h
// pixels and its player, which decodes the first frame at once; still plays it as stillPlay does. One page's recording
// stays open: another's lets go.
func (a *App) openRecording(rp *readerPage, data string, w, h int, still bool) {
	for _, other := range a.readers {
		if other != rp {
			other.rec.close()
		}
	}
	rec, dir := &rp.rec, a.opt.DataDir
	rec.opening = true
	run := rec.run
	a.do(func() func() {
		var p *ui.VideoPlayer
		var sp *stillPlay
		path, err := recordingFile(dir, data)
		var d *video.Decoder
		if err == nil {
			d, err = video.Open(path, w, h)
		}
		switch {
		case err != nil:
		case still:
			sp = playStill(d)
		default:
			if p, err = ui.NewVideoPlayer(d); err != nil {
				d.Close()
			}
		}
		return func() {
			if rec.run != run {
				if p != nil {
					p.Close()
				}
				if sp != nil {
					close(sp.quit)
				}
				return
			}
			rec.opening = false
			if err != nil {
				// A recording that does not play: the first screen stays, and nothing is said.
				log.Printf("trie: the recording of %s does not play: %v", rp.id, err)
				rec.failed = true
				return
			}
			rec.dec, rec.still = d, sp
			if p != nil {
				rec.player = p.SetLoop(true)
			}
		}
	})
}

// stillPlay plays a recording asked for, its picture clicked, while the desktop asks for less motion, where ui.Video
// holds a video at its first frame: a goroutine decodes it a frame ahead, and the view shows each
// frame as it comes due, on time while it shows, and stops as it goes from view or out of sight.
type stillPlay struct {
	bmp    *ui.Bitmap
	next   chan ui.VideoFrame
	quit   chan struct{}
	due    time.Time
	paused bool
}

func playStill(d *video.Decoder) *stillPlay {
	sp := &stillPlay{next: make(chan ui.VideoFrame), quit: make(chan struct{})}
	go func() {
		defer d.Close()
		var bufs [3]*image.RGBA // the frame showing, the one waiting and the one decoding, each drawn into again two frames on
		for i := 0; ; i = (i + 1) % 3 {
			f, err := d.Next()
			if err == io.EOF {
				if err = d.Rewind(); err == nil {
					f, err = d.Next()
				}
			}
			if err != nil {
				return // it shows the frame it was at, as a player does
			}
			img := f.Image.(*image.RGBA)
			if bufs[i] == nil || bufs[i].Rect != img.Rect {
				bufs[i] = image.NewRGBA(img.Rect)
			}
			copy(bufs[i].Pix, img.Pix)
			select {
			case sp.next <- ui.VideoFrame{Image: bufs[i], Duration: f.Duration}:
			case <-sp.quit:
				return
			}
		}
	}()
	return sp
}

// show takes the frame due, once decoded, and asks for the frame the next one is due in; it returns the bitmap to show.
func (sp *stillPlay) show(c *ui.Context) *ui.Bitmap {
	now, hidden := c.Now(), c.WindowHidden()
	if sp.bmp == nil || !sp.paused && !hidden && !now.Before(sp.due) {
		select {
		case f := <-sp.next:
			if sp.bmp == nil {
				sp.bmp = ui.NewBitmap(f.Image)
			} else {
				sp.bmp.Update(f.Image)
			}
			sp.due = now.Add(f.Duration)
		default:
			sp.due = now.Add(time.Second / 60) // still decoding: looked for again a frame on
		}
	}
	if !sp.paused && !hidden {
		c.After(max(0, sp.due.Sub(now)))
	}
	return sp.bmp
}

// recordingFile is the file a recording kept as a data URL plays from, as AVFoundation reads files and tells an mp4 by its
// name: in the data folder's recordings, named by its content and written once.
func recordingFile(dataDir, data string) (string, error) {
	sum := sha1.Sum([]byte(data))
	dir := filepath.Join(dataDir, "recordings")
	path := filepath.Join(dir, hex.EncodeToString(sum[:])+".mp4")
	now := time.Now()
	if os.Chtimes(path, now, now) == nil {
		return path, nil // kept before, and now used last
	}
	_, b64, ok := strings.Cut(data, ";base64,")
	body, err := base64.StdEncoding.DecodeString(b64)
	if !ok || err != nil {
		return "", errors.New("the recording is not a data URL")
	}
	if err := keepFile(dir, path, body); err != nil {
		return "", err
	}
	// ponytail: the eight used last stay, the rest go as another comes; the library keeps every recording anyway.
	if files, err := filepath.Glob(filepath.Join(dir, "*.mp4")); err == nil && len(files) > 8 {
		at := func(f string) time.Time {
			info, err := os.Stat(f)
			if err != nil {
				return time.Time{}
			}
			return info.ModTime()
		}
		slices.SortFunc(files, func(x, y string) int { return at(y).Compare(at(x)) })
		for _, f := range files[8:] {
			if f != path {
				os.Remove(f)
			}
		}
	}
	return path, nil
}
