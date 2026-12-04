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
	xdraw "golang.org/x/image/draw"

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

// A work's pictures as its page shows them (thumb): the index of its pages and the frames go by their sizes, read from
// their headers; the strip shows small copies; the first screen, the page read and the viewer show a picture whole,
// decoded as it is wanted and let go once it no longer shows, of the open work within keepWork (keepWorkPictures).
const (
	// smallW is the widest a picture's copy for the strip is: a shot of the strip in the wide column at 2x, 2 × 162, with
	// room for one a little wider than its frame that fills it (workFit's 12%).
	smallW = 400
	// keepWork is how many pixels of the open work's pictures stay decoded whole once they no longer show, those shown
	// last first: 128 MiB at 4 bytes a pixel.
	keepWork = 32 << 20
)

// workThumb is picture key of rp's work, whose data is data, with its size read from its header, once; nil for none.
func (a *App) workThumb(rp *readerPage, key string, data *string) *thumb {
	if data == nil || !strings.HasPrefix(*data, "data:image/") {
		return nil
	}
	if t, ok := a.thumbs["work:"+key]; ok {
		return t
	}
	t := &thumb{of: rp.id}
	a.thumbs["work:"+key] = t
	_, b64, ok := strings.Cut(*data, ";base64,")
	// The header is in a picture's first bytes, but for a JPEG's long metadata: then the whole tells.
	head, _ := base64.StdEncoding.DecodeString(b64[:min(len(b64), 1<<16)&^3])
	c, _, err := image.DecodeConfig(bytes.NewReader(head))
	if err != nil && len(b64) > 1<<16 {
		all, _ := base64.StdEncoding.DecodeString(b64)
		c, _, err = image.DecodeConfig(bytes.NewReader(all))
	}
	t.size, t.failed = [2]int{c.Width, c.Height}, !ok || err != nil
	return t
}

// workImage is picture t, of data, whole: decoded at once, or, for a whole page (longPage), which takes a while, off the
// window's thread, nil until it lands, when arrived is called; stageComing tells it on its way meanwhile. Wanted while
// it is decoded for its small copy alone, that decode brings it whole too. A page laid out unseen (warming) lays it out
// by its size, and asks for nothing.
func (a *App) workImage(t *thumb, data string, arrived func()) *ui.Bitmap {
	if a.warming {
		return t.img
	}
	t.used = a.frameAt
	switch {
	case t.img != nil || !t.ok():
	case t.busy:
		t.whole.Store(true)
	default:
		a.decodeWork(t, data, true, arrived)
	}
	return t.img
}

// workSmall is picture t's copy for the strip, decoded as workImage decodes it.
func (a *App) workSmall(t *thumb, data string, arrived func()) *ui.Bitmap {
	if t.small == nil && !t.busy && t.ok() && !a.warming {
		a.decodeWork(t, data, false, arrived)
	}
	return t.small
}

// decodeWork decodes picture t from data, a data URL: its small copy and its edges' colours, unless it has them, and,
// whole, or wanted whole meanwhile (t.whole), the picture whole too; at once, or a whole page off the window's thread,
// arrived called as it lands.
func (a *App) decodeWork(t *thumb, data string, whole bool, arrived func()) {
	keep := t.small != nil // the small copy made before stays, and its edges
	if whole {
		t.whole.Store(true)
	}
	// m is the picture decoded, nil when it does not decode.
	decode := func() (m image.Image, img, small *ui.Bitmap, edges [4]ui.Color) {
		_, b64, _ := strings.Cut(data, ";base64,")
		b, err := base64.StdEncoding.DecodeString(b64)
		if err != nil {
			return
		}
		if m = reader.WebP(b); m == nil {
			m, _, _ = image.Decode(bytes.NewReader(b))
		}
		if m == nil {
			return
		}
		if !keep {
			small, edges = ui.NewBitmap(shrink(pageTop(m), smallW, xdraw.BiLinear)), edgesOf(m)
		}
		if t.whole.Load() {
			img = ui.NewBitmap(m)
		}
		return m, img, small, edges
	}
	land := func(m image.Image, img, small *ui.Bitmap, edges [4]ui.Color) {
		t.busy, t.failed = false, m == nil
		t.whole.Store(false)
		if !keep {
			t.small, t.edges = small, edges
		}
		if img != nil {
			t.img = img
		}
	}
	if t.size[1] < longPage*t.size[0] {
		land(decode())
		return
	}
	t.busy = true
	a.do(func() func() {
		m, img, small, edges := decode()
		return func() {
			if m != nil && img == nil && t.whole.Load() {
				// Wanted whole after the decode looked: whole from the pixels it decoded, still off the window's thread.
				a.do(func() func() {
					img := ui.NewBitmap(m)
					return func() { land(m, img, small, edges); arrived() }
				})
				return
			}
			land(m, img, small, edges)
			arrived()
		}
	})
}

// keepWorkPictures lets go of the work pictures decoded whole that this frame did not show: a work's not open, and, past
// keepWork, the open work's, those shown longest ago first; their sizes and small copies stay. The pictures of a reader
// let go (letReaderGo) go with it.
func (a *App) keepWorkPictures() {
	open := ""
	if a.page.kind == "reader" {
		open = a.page.id
	}
	var kept []*thumb
	n := 0
	for k, t := range a.thumbs {
		switch {
		case a.readers[t.of] == nil:
			delete(a.thumbs, k)
		case t.img == nil:
		case t.used.Equal(a.frameAt):
			n += t.size[0] * t.size[1]
		case t.of == open:
			kept = append(kept, t)
		default:
			t.img = nil
		}
	}
	slices.SortFunc(kept, func(x, y *thumb) int { return y.used.Compare(x.used) })
	for _, t := range kept {
		if n += t.size[0] * t.size[1]; n > keepWork {
			t.img = nil
		}
	}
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

// longPage is how many times its width a work's picture is tall to be a whole page: its frame, its place in the strip,
// its colours and its card take the page's top screen, 16:10; the viewer shows the whole of it.
const longPage = 3

// pageTop is img's top screen, 16:10, when it is a whole page (longPage); else img.
func pageTop(img image.Image) image.Image {
	if img == nil || img.Bounds().Dy() < longPage*img.Bounds().Dx() {
		return img
	}
	if s, ok := img.(interface {
		SubImage(image.Rectangle) image.Image
	}); ok {
		return s.SubImage(topWindow(img.Bounds()))
	}
	return img
}

// topWindow is the 16:10 window onto the top of a picture of bounds b: its
// whole width, or the middle of a wide one; a pixel at least each way of a
// picture so small that the window's sides round to none.
func topWindow(b image.Rectangle) image.Rectangle {
	w, h := b.Dx(), b.Dy()
	cw, ch := w, max(1, w*10/16)
	if ch > h {
		cw, ch = max(1, h*16/10), h
	}
	x := b.Min.X + (w-cw)/2
	return image.Rect(x, b.Min.Y, x+cw, b.Min.Y+ch)
}

// workFit is how a picture pw × ph shows in a frame ratio wide to its height, whose first picture is fw wide. A whole
// page (longPage) fills the frame from the top. Of about the frame's shape (within 12%) it fills it. A gallery of websites (pages) shows screenshots of them: one as wide as
// the first and as tall as the frame or taller fills the frame from the top, as a page's top shows; a strip wider than
// the frame (a section) or a narrower screen (a phone's) shows whole in the middle, rather than blown up and cut. Any
// other gallery's pictures are works in themselves, a square mark, an upright poster: they show whole.
func workFit(pw, ph, fw int, ratio float32, pages bool) (fit ui.Fit, py float32) {
	r := float32(pw) / float32(max(1, ph))
	switch {
	case ph >= longPage*pw, pages && r <= ratio*1.12 && float32(pw) >= 0.7*float32(fw):
		return ui.Cover, 0
	case math.Abs(float64(r/ratio-1)) < 0.12:
		return ui.Cover, map[bool]float32{true: 0, false: 0.5}[pages]
	}
	return ui.Contain, 0.5
}

// stageGround fills e, which shows picture s of rp's work whole in a frame ratio wide to its height, where the picture
// leaves room: above and below one wider than the frame, beside one narrower, each side in the colour of the picture's
// edge there, so that its page goes on past it; the frame's own where that edge is not one colour, or not known yet.
func (a *App) stageGround(e ui.Element, rp *readerPage, s int, ratio float32) {
	t, _, _ := a.stagePart(rp, s)
	if t == nil || t.small == nil { // its edges are known once it is decoded
		e.Background(theme.Surface)
		return
	}
	side := func(c ui.Color) ui.Color {
		if c.A == 0 {
			return theme.Surface
		}
		return c
	}
	pw, ph := t.size[0], t.size[1]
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
// that picture on its way, or its recording, unless the work is read page by page: its pages are pictures alone), else
// from 1; n is how many shots it has.
func (a *App) stageSet(rp *readerPage) (first, n int) {
	first, n = a.pictureSet(rp)
	if first > 0 && recorded(rp) && !a.pageWork(rp) {
		first = 0
	}
	return first, n
}

// pictureSet is stageSet with the recording aside: from 0 when the work has a picture of its own first screen, or one on
// its way.
func (a *App) pictureSet(rp *readerPage) (first, n int) {
	if t, _, _ := a.stagePart(rp, 0); !t.ok() && !a.stageComing(rp, 0, reading.Poster) {
		first = 1
	}
	return first, len(rp.work.Sections)
}

// stageList is the pictures of rp's work as its strip lists them and the viewer walks through them, stagePic's s each:
// stageSet's, but for a work read page by page a shot that is a recording, which is none of its pages and plays only on
// the gallery's own site; its poster alone would stand for a page.
func (a *App) stageList(rp *readerPage) []int {
	first, n := a.stageSet(rp)
	paged := a.pageWork(rp)
	list := make([]int, 0, max(0, n-first+1))
	for s := first; s <= n; s++ {
		if paged && s > 0 {
			if f := rp.work.Sections[s-1].Film; f != nil && *f != "" {
				continue
			}
		}
		list = append(list, s)
	}
	return list
}

// stagePart is picture s of rp's work as workThumb has it, nil for none; the part that fetches it late; its data.
func (a *App) stagePart(rp *readerPage, s int) (*thumb, reading.Part, *string) {
	part, data := reading.Poster, rp.work.Poster
	if s > 0 {
		part, data = reading.Part(s-1), rp.work.Sections[s-1].Image
	}
	return a.workThumb(rp, stageKey(rp, s), data), part, data
}

// stageImage is picture s whole, nil until it comes, and the part that fetches it late.
func (a *App) stageImage(rp *readerPage, s int) (*ui.Bitmap, reading.Part) {
	t, part, data := a.stagePart(rp, s)
	if t == nil {
		return nil, part
	}
	return a.workImage(t, *data, a.stageArrived(rp, s, part)), part
}

// stageSmall is picture s's copy for the strip, nil until it comes; the picture as workThumb has it; its part.
func (a *App) stageSmall(rp *readerPage, s int) (*ui.Bitmap, *thumb, reading.Part) {
	t, part, data := a.stagePart(rp, s)
	if t == nil {
		return nil, nil, part
	}
	return a.workSmall(t, *data, a.stageArrived(rp, s, part)), t, part
}

// stageArrived is what a picture s decoded after the page showed does as it lands: it comes in as a picture fetched late
// does (lateIn), where it shows; of a work read page by page, only the page shown, another simply there when it is
// picked. Landing for a reader let go, or a work read anew since (mended), it does nothing.
func (a *App) stageArrived(rp *readerPage, s int, part reading.Part) func() {
	w := rp.work
	return func() {
		if a.readers[rp.id] != rp || rp.work != w || rp.pageShown != s && a.pageWork(rp) {
			return
		}
		if rp.lateAt == nil {
			rp.lateAt = map[reading.Part]time.Time{}
		}
		rp.lateAt[part] = time.Time{}
	}
}

// stageComing says whether picture s of rp's work, its part, is on its way: fetched late (workLate), or a whole page
// being decoded (decodeWork).
func (a *App) stageComing(rp *readerPage, s int, part reading.Part) bool {
	t, ok := a.thumbs["work:"+stageKey(rp, s)]
	return rp.lateWait[part] || ok && t.busy
}

// stageKey is the key picture s of rp's work is kept under (workThumb).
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

// stagePic is picture s as the viewer shows it; on its way, its size alone, without a picture; without either if it did
// not load.
func (a *App) stagePic(rp *readerPage, s int) reader.Pic {
	name := stageName(rp, s)
	if a.pageWork(rp) {
		name = pageName(rp, s) // a site's pages, its own first among them its home page
	}
	alt := name
	if alt == "" {
		alt = locales.WorkShotNumber(slices.Index(a.stageList(rp), s) + 1)
	}
	if img, _ := a.stageImage(rp, s); img != nil {
		return reader.NewPic(s+1, img, alt, name)
	}
	p := reader.Pic{ID: s + 1, Alt: alt, Caption: name}
	if t, part, _ := a.stagePart(rp, s); t.ok() && a.stageComing(rp, s, part) {
		p.W, p.H = float32(t.size[0]), float32(t.size[1])
	}
	return p
}

// staged is the picture the first screen shows: the one picked in the strip, or else the work's own, or else the first
// shot that came or is on its way; -1 for none.
func (a *App) staged(rp *readerPage) int {
	list := a.stageList(rp)
	if rp.picked && slices.Contains(list, rp.show) {
		return rp.show
	}
	for _, s := range list {
		if t, part, _ := a.stagePart(rp, s); t.ok() || a.stageComing(rp, s, part) || s == 0 {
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
	wait := map[reading.Part]bool{}
	rp.lateWait, rp.lateAt = wait, map[reading.Part]time.Time{}
	two := make(chan struct{}, 2)
	for _, part := range parts {
		wait[part] = true
		a.do(func() func() {
			if !a.opt.Sync {
				two <- struct{}{}
				defer func() { <-two }()
			}
			data, _ := svc.WorkMedia(bg, id, part)
			return func() {
				delete(wait, part) // this asking's: one asked anew after the page is read again waits on its own
				if data == "" || rp.work != w {
					return
				}
				if part == reading.Video {
					// Read by its pages, a work's recording comes in its frame above them: late while they are read down
					// past the head, it waits as a page read again does (mended), kept in the library, and comes in once
					// the reader is left, rather than push the page being read down.
					if a.pageWork(rp) && !rp.left && rp.r != nil && rp.r.Scroll.Y > mendedTop {
						rp.mended = true
						return
					}
					w.Video = &data // played as the page next builds
					return
				}
				if part == reading.Poster {
					w.Poster = &data
					delete(a.thumbs, "work:"+id+":poster")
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
	t := e.Loop("wait", 2*motion.Breathe, ui.Linear)
	e.Background(theme.Surface.Mix(theme.Elevated, breathe(t)))
}

// workHero builds the work's first screen, its strip of shots and who made it, one under another. Each part's top margin
// collapses with what is above it, as CSS margins do: with the head's 36, a notice's 24 (afterNotice), or the part before's
// none. It returns the margin under the last part, for the body's to collapse with: 24 under who made it and under the
// first screen (the recording's line runs there), none under the strip, 36, the head's, when there is none.
func (a *App) workHero(c *ui.Context, rp *readerPage, art *library.Article, afterNotice bool) float32 {
	w := rp.work
	a.workLate(rp)
	rp.rec.follow(w.Video)
	gap, above := float32(36), map[bool]float32{false: 36, true: 24}[afterNotice]
	top := func(margin, under float32) float32 {
		margin, above, gap = max(0, margin-above), 0, under
		return margin
	}
	ui.Column(c.Key("work")).Children(func() {
		list := a.stageList(rp)
		first := 1 // the frame's picture: the first listed
		if len(list) > 0 {
			first = list[0]
		}
		pages := a.collectsSites(art) // its pictures are screenshots of a website's pages
		paged := a.pageWork(rp)
		v := &a.viewer
		if v.rp == rp && v.shot > 0 {
			v.land(c.Now(), list)
			if s := v.shot - 1; v.open {
				// The first screen follows the viewer; a page read page by page changes as a pick from its index changes
				// it, where it was left.
				if paged && s != rp.pageShown {
					turnPlace(rp, rp.pageShown, s)
					rp.turn = pageTurn{}
				}
				rp.show, rp.picked, rp.pickAt = s, true, time.Time{}
			}
		}
		s := a.staged(rp)
		// The recording plays over the work's own first screen alone: another picked, it lets go, and starts over once
		// the work's own is back. A work read page by page (workPages) shows here only its recording.
		playing := (s == 0 || paged) && recorded(rp)
		if !playing && (rp.rec.player != nil || rp.rec.still != nil || rp.rec.opening) {
			rp.rec.close()
		}
		switch {
		case paged:
			// The page shown is asked for whole as the head builds too: the reader holds back its body, where the page
			// shows (workPages), while the title flies in, and the page is decoded meanwhile.
			a.stageImage(rp, max(first, s))
			if playing {
				a.workStage(c, rp, 0, first, true, pages, top(32, 24))
			}
		case s >= 0:
			a.workStage(c, rp, s, first, playing, pages, top(32, 24))
			fallthrough
		default:
			if len(list) > 1 {
				a.workStrip(c, rp, s, list, pages, false, top(24, 0))
			}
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
	b.TextColor(b.AnimateColor("fg", color, a.ease(motion.FadeIn))).Children(func() {
		ui.Text(c, host).Underline().UnderlineOffset(3).DecorationColor(b.AnimateColor("line", line, a.ease(motion.FadeIn)))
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
	waiting := img == nil && a.stageComing(rp, s, part)
	var pw, ph int
	if frame, _, _ := a.stagePart(rp, first); frame.ok() {
		pw, ph = frame.size[0], frame.size[1]
	} else if img != nil {
		pw, ph = img.Size()
	}
	ratio, fit, py, fw := float32(16.0/10), ui.Cover, float32(0), 0
	if pw > 0 && ph > 0 {
		ratio, fw = max(1, float32(pw)/float32(ph)), pw // no taller than it is wide: a long page shows its top
		if ph >= longPage*pw {
			ratio = 16.0 / 10 // a whole page: its top screen
		}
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
			k := float32(now.Sub(rp.pickAt)) / float32(motion.CarryFor)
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
			a.lateIn(c, rp, part, pic, 1, motion.PictureIn)
			if v.rp == rp && v.shot-1 == s && (v.open || now.Before(v.until)) {
				v.place = pic.LayoutBounds()
				if v.hides(now, a.still(c)) {
					pic.Opacity(0)
				}
			}
		}
		// The control the whole picture is, the recording's or the one that shows it large, goes by one key: the viewer
		// closed, the focus goes back to it whichever shows.
		if playing {
			a.workRecording(c, rp, hero, ratio, fit)
			return
		}
		b := ui.ButtonBase(c.Key("stage")).Label(locales.ReaderViewLargerAlt(name)).Absolute().Fill().Radius(10).Center().TextColor(theme.Faint).
			Cursor(ui.CursorZoomIn).FocusRing(false)
		if b.FocusVisible() {
			b.FocusRing(true).FocusRingOffset(-2)
		}
		if b.Clicked() {
			*v = viewer{open: true, rp: rp, shot: s + 1, label: locales.ViewerScreenshots(), run: v.run + 1, since: now, instant: a.kbd}
		}
		if img == nil && !waiting {
			b.Children(func() { a.icon(c, "brokenImage", 20, false) })
		}
	})
}

// workStrip is the strip of the work's pictures, list (stageList), under its first screen, or, read page by page
// (paged), the strip of its pages over the one shown: a contact sheet of their small copies, with an amber line under s,
// the one shown, that slides along to the one picked. It rests with a picture at its start. Holding more than its
// width, it fades out over 40 at a side more lies past, less as that side nears its end (as a table does), and, the
// pointer on the strip, an arrow beside such a side goes on by four pictures. A picture that came is picked by a click,
// Enter or Space; one on its way breathes in its place, and one that did not load cannot be picked.
//
// Read page by page, its pages' small copies wait for the page shown to come whole, and it is held at the top as the
// page is read down (fold): its pictures go on up under the bar while their names stay, on the window's ground over the
// fog the page goes on into, a pill each, the page shown's on the selected ground, the pointer's on the hover ground
// gliding from name to name. Everything follows the scroll: scrolled back, it all goes back the same way.
func (a *App) workStrip(c *ui.Context, rp *readerPage, s int, list []int, pages, paged bool, margin float32) {
	col := a.column()
	tw, th, fw := (col-32)/5, (col-32)/5*10/16, 0 // a picture's width and height
	if frame, _, _ := a.stagePart(rp, list[0]); frame.ok() {
		fw = frame.size[0]
	}
	// A name's pill: its words and 10 either side, no wider than a picture.
	pill := func(name string) float32 {
		w, _ := c.MeasureText(0, ui.Span{Text: name, Size: theme.Label})
		return min(tw, w+20)
	}
	wrap := ui.Column(c.Key("strip")).Margin(margin, 0, 0, 0).Font(theme.Sans) // the interface's, in the body too
	// fold is 0 at rest and 1 held at the top, coming on over the 24 before its hold, as the frame before laid it out.
	// Held, the names' pills stand 8 under the bar's foot.
	var fold float32
	ready := true // the others' small copies may come: the page shown has come whole, or it will not
	if paged {
		// The bar's foot: 52 while it shows, going up with it as it is pushed away, as it goes from 1 to none, or, under
		// less motion, as it fades where it is (tuck).
		hold := 53*rp.barOp - 1 + 2 - th
		if box := wrap.LayoutBounds(); box.H > 0 {
			fold = max(0, min(1, 1-(box.Y-rp.held)/24))
			rp.pageIndex = box
		}
		rp.held = a.area.Y + hold
		wrap.Sticky().Top(hold).ZIndex(3).Role(ui.RoleRadioGroup).Label(locales.WorkPagesOf(rp.work.Name))
		a.control(wrap) // held at the page's top, under the window's drag strip
		if t, part, _ := a.stagePart(rp, s); t.ok() && t.img == nil || a.stageComing(rp, s, part) {
			ready = false
		}
	}
	// It keeps its place in pictures as the column changes width, and the picture shown comes into view from the side it
	// is past: picked in the viewer, or shown as the page opens.
	st, pitch := &rp.shots, tw+8
	if was := ui.Local(wrap, "pitch", func() float32 { return pitch }); *was != pitch {
		st.X, *was = st.X / *was * pitch, pitch
	}
	if at := slices.Index(list, s); at >= 0 {
		seen := ui.Local(wrap, "seen", func() int { return -1 })
		if x, to := float32(at)*pitch, st.X; *seen != s {
			switch {
			case x < st.X:
				to = x
			case x+tw > st.X+col:
				to = x + tw - col
			}
			switch {
			case to == st.X:
			case *seen < 0 || a.kbd || a.still(c):
				st.X = to
			default:
				st.ScrollTo(to, 0, motion.Scroll)
			}
			*seen = s
		}
	}
	// Read page by page, the pages' small copies are decoded two at a time, each a whole page as it decodes, those of a
	// work left a moment before counted in.
	asking := 0
	for _, t := range a.thumbs {
		if paged && t.busy {
			asking++
		}
	}
	wrap.Children(func() {
		if fold > 0 {
			// The ground the names stand on, held at the top, and the fog under it that the page goes on into.
			ui.Box(c.Key("ground")).Absolute().ZIndex(-1).Left(-40).Width(col + 80).Top(th - 2).Height(40).Background(theme.Window).
				Opacity(fold).IgnoreInput(true).AccessHidden(true)
			ui.Box(c.Key("fog")).Absolute().ZIndex(-1).Left(-40).Width(col + 80).Top(th + 38).Height(fogFade).Opacity(fold).
				IgnoreInput(true).AccessHidden(true).LinearGradient(ui.LinearGradient{Angle: 180, From: theme.Window, To: theme.Window.Alpha(0)})
		}
		strip := ui.ScrollHorizontal(c.Key("shots")).TrackScroll(&rp.shots).ScrollSnap(ui.SnapProximity).Scrollbars(false)
		if !paged {
			strip.Label(locales.WorkScreenshotsOf(rp.work.Name))
		}
		strip.Children(func() {
			row := ui.Row(c.Key("row")).Gap(8).Padding(0, 0, 4, 0)
			var hover ui.Rect // the name pointed at, held at the top, and its pill's width
			var hoverW float32
			row.Children(func() {
				for k, i := range list {
					var img *ui.Bitmap
					t, part, _ := a.stagePart(rp, i)
					// A small copy in hand shows while the page shown comes whole, so that a page left keeps its picture
					// and the way it dims.
					if !paged || i == s || t != nil && t.small != nil || ready && (t == nil || t.busy || asking < 2) {
						asked := t != nil && t.busy
						if img, t, part = a.stageSmall(rp, i); paged && i != s && t != nil && t.busy && !asked {
							asking++
						}
					}
					name := stageName(rp, i)
					if paged {
						// A page has a name to stand under it, its place where the gallery gives none.
						if name = pageName(rp, i); name == "" {
							name = locales.WorkShotNumber(k + 1)
						}
					}
					coming := a.stageComing(rp, i, part)
					// Read page by page, a page whose small copy waits its turn breathes as one on its way does; it is decoded
					// whole as it is picked, its header telling it is there.
					waiting := img == nil && (coming || paged && t.ok())
					ok := img != nil || i == 0 && recorded(rp)
					if paged {
						ok = t.ok() || coming
					}
					label := name
					// A picture the gallery gives no name (a screen of a whole page, an FWA shot) is told by its place; the
					// strip shows no name under it.
					if label == "" {
						label = locales.WorkShotNumber(k + 1)
					}
					switch {
					case waiting && !paged:
						label = locales.WorkShotLoading(name)
					case !ok:
						label = locales.WorkShotFailed(name)
					}
					cur := i == s
					b := ui.ButtonBase(c.Key(i)).Label(label).Role(ui.RoleRadio).Checked(cur).Column().AlignItems(ui.Stretch).
						Justify(ui.Start).Gap(8).Width(tw).SnapAlign(ui.Start).FocusRing(false).Disabled(!ok)
					if fold >= 0.5 {
						// Held at the top, its name's pill alone takes the pointer: its picture is up under the bar.
						pw := pill(name)
						b.HitTest(func(x, y float32, r ui.Rect) bool { return x < r.X+pw && y >= r.Y+th+6 && y < r.Y+th+30 })
					}
					if b.Clicked() && !cur {
						if paged {
							a.turnPage(c, rp, s, i)
						} else {
							rp.show, rp.picked, rp.pickAt, rp.flies = i, true, c.Now(), !a.kbd
							// Where its picture shows in the strip, from the first screen's corner.
							from, hero := b.LayoutBounds(), rp.stageBox
							rp.pickFrom = ui.Rect{X: from.X - hero.X, Y: from.Y - hero.Y, W: tw, H: th}
						}
					}
					lit := b.Hovered() || cur
					if fold > 0 && b.Hovered() && !cur && ok {
						hover, hoverW = b.LayoutBounds(), pill(name)
					}
					b.Children(func() {
						f := ui.Box(c).FillWidth().AspectRatio(16.0 / 10).Radius(6).ClipX().ClipY().Background(theme.Surface).
							Center().TextColor(theme.Faint)
						if b.FocusVisible() && fold < 0.5 {
							f.Shadow(0, 0, 0, 2, theme.Focus)
						} else {
							f.InsetShadow(0, 0, 0, 1, theme.LineSoft)
						}
						if fold > 0 {
							f.Opacity(1 - fold) // going on up under the bar
						}
						press := ui.Pose{}
						if b.Pressed() && !a.kbd && !cur {
							press.Scale = motion.Pressed
						}
						f.AnimatePose(press, ui.Animation{Duration: motion.FadeIn, Ease: motion.Ease})
						if waiting {
							a.waitingGround(c, f)
						}
						f.Children(func() {
							switch {
							case img != nil:
								fit, py := workFit(t.size[0], t.size[1], fw, 16.0/10, pages) // as it shows whole, of which it is a copy
								pic := ui.Image(c, img).Fit(fit).ObjectPosition(0.5, py).Fill()
								if fit == ui.Contain {
									a.stageGround(pic, rp, i, 16.0/10)
								}
								o := pic.AnimateTo("lit", map[bool]float32{true: 1, false: 0.88}[lit], a.ease(motion.FadeIn))
								pic.Opacity(o)
								a.lateIn(c, rp, part, pic, o, motion.PictureIn)
							case ok && !paged:
								a.icon(c, "play", 16, false) // a recording without its first screen's picture
							case !waiting:
								a.icon(c, "brokenImage", 16, false)
							}
						})
						// The name: under the picture at rest, muted, brighter pointed at; held at the top, a pill's words, a
						// step brighter on the window's ground and 10 in from its edge. The one shown's is the text's.
						rest := map[bool]ui.Color{true: theme.Text2, false: theme.Muted}[lit]
						held := map[bool]ui.Color{true: theme.Text, false: theme.Text2}[b.Hovered()]
						if cur {
							rest, held = theme.Text, theme.Text
						}
						words := ui.Text(c, name).FontSize(theme.Label).LineHeight(16.0/12).SingleLine().Ellipsis("…").Margin(2, 0, 0, 10*fold)
						ink := words.AnimateColor("ink", rest, a.ease(motion.FadeIn))
						words.TextColor(ink.Mix(words.AnimateColor("held", held, a.ease(motion.FadeIn)), fold))
						if b.FocusVisible() && fold >= 0.5 {
							ui.Box(c.Key("ring")).Absolute().Left(0).Top(th+6).Width(pill(name)).Height(24).Radius(12).
								Shadow(0, 0, 0, 2, theme.Focus).IgnoreInput(true).AccessHidden(true)
						}
					})
				}
				// The amber line under the picture shown, on the window's ground, where any picture's colours leave it clear,
				// and, held at the top, the selected ground under its name: a line, as wide as a shot, and a pill, as wide as the
				// name, that slide along the strip to the picture picked on Carry, in the strip's own terms, so that they
				// scroll with it.
				at := slices.Index(list, s)
				if at < 0 {
					return
				}
				line := ui.Box(c.Key("mark")).Absolute().Top(th + 4).Height(2).Radius(1).Background(theme.Accent).
					IgnoreInput(true).AccessHidden(true)
				x := float32(at) * (tw + 8)
				var l float32
				if a.kbd || a.still(c) {
					l = line.Jump("l", x)
				} else {
					l = line.AnimateTo("l", x, motion.Follow)
				}
				line.Left(l).Width(tw)
				if fold <= 0 {
					return
				}
				line.Opacity(1 - fold)
				g := ui.Box(c.Key("held")).Absolute().ZIndex(-1).Top(th + 6).Height(24).Radius(12).Background(theme.Selected).
					Opacity(fold).IgnoreInput(true).AccessHidden(true)
				name := pageName(rp, s)
				if name == "" {
					name = locales.WorkShotNumber(at + 1)
				}
				w := pill(name)
				if a.kbd || a.still(c) {
					w = g.Jump("w", w)
				} else {
					w = g.AnimateTo("w", w, motion.Follow)
				}
				g.Left(l).Width(w)
				a.heldGround(c, rp, row, hover, hoverW, th+6, fold)
			})
		})
		if st.MaxX <= 1 {
			return
		}
		// Its sides that more lies past fade out over 40 into the window's ground, less as they near their end; held at
		// the top, over the names' ground alone.
		top, bottom := (th-2)*fold, th+30+8*fold
		fade := func(key string, k, angle float32) ui.Element {
			return ui.Box(c.Key(key)).Absolute().Top(top).Height(bottom - top).Width(40).Opacity(k).IgnoreInput(true).AccessHidden(true).
				LinearGradient(ui.LinearGradient{Angle: angle, From: theme.Window.Alpha(0), To: theme.Window})
		}
		if k := min(1, st.X/40); k > 0 {
			fade("fade-start", k, 270).Left(0)
		}
		if k := min(1, (st.MaxX-st.X)/40); k > 0 {
			fade("fade-end", k, 90).Right(0)
		}
		// The pointer on the strip, an arrow beside a side more lies past, in the margin, level with the pictures, or with
		// the names held at the top, goes on by four pictures; the keys go through the pictures themselves.
		over := wrap.Hovered()
		arrow := func(key, icon, label string, shown bool, by float32) ui.Element {
			b := a.iconBtn(c, key, iconOpt{icon: icon, label: label, small: true})
			o := b.AnimateTo("shown", map[bool]float32{true: 1, false: 0}[shown], a.ease(motion.FadeIn))
			b.Absolute().Top(th/2 - 12 + (th/2+18)*fold).Opacity(o).TabStop(false).AccessHidden(true)
			if o < 0.5 {
				b.IgnoreInput(true)
			} else {
				a.control(b) // held at the page's top, under the window's drag strip
			}
			if b.Clicked() {
				st.ScrollTo(max(0, min(st.MaxX, st.X+by)), 0, motion.Scroll)
			}
			return b
		}
		arrow("back", "back", locales.ViewerPrevious(), over && st.X > 1, -4*(tw+8)).Left(-32)
		arrow("forward", "forward", locales.ViewerNext(), over && st.MaxX-st.X > 1, 4*(tw+8)).Right(-32)
	})
}

// recording is a work's recording as its page plays it: the player of the file it is kept in, or why
// there is none yet.
type recording struct {
	player  *ui.VideoPlayer
	still   *stillPlay // the player while the desktop asks for less motion
	dec     *video.Decoder
	src     string  // the recording, as the work gives it (follow)
	run     int     // counts openings and lettings go: an opening let go meanwhile is dropped
	opening bool    // its file and its first frame are on their way
	failed  bool    // it does not decode: the first screen stands alone
	asked   bool    // the picture was clicked: under less motion it plays only once asked
	reduce  bool    // the desktop asked for less motion as it opened: it plays as stillPlay
	away    bool    // paused as the first screen left the reader's view, to play on as it comes back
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
	r.player, r.still, r.dec, r.opening, r.away = nil, nil, nil, false, false
}

// follow takes the work's recording, video: another than the one it had, read anew, its player and an opening on its
// way let go, and whether it played forgotten, for it to open as it shows.
func (r *recording) follow(video *string) {
	src := ""
	if video != nil {
		src = *video
	}
	if src != r.src {
		r.close()
		r.failed, r.asked = false, false
	}
	r.src = src // the one the work holds, compared at once from now on
}

// workRecording plays the recording over the first screen, muted and looping, on its own unless the desktop asks for less
// motion, when it waits to be asked; it plays while the first screen shows in the reader, and holds where it was
// otherwise. The whole picture is the control: it pauses the recording, which dims, and plays it on;
// the play mark shows before the first frame and on a paused picture pointed at or tabbed to. A trail of light just under the
// picture shows how far through the loop it is, brightest at its head.
func (a *App) workRecording(c *ui.Context, rp *readerPage, hero ui.Element, ratio float32, fit ui.Fit) {
	rec, w := &rp.rec, rp.work
	still, reduce := a.still(c), c.Preferences().ReduceMotion
	// The desktop asks for less motion, or no longer does: the recording plays the way it asks for now, under less
	// motion once the picture is clicked again.
	if (rec.player != nil || rec.still != nil || rec.opening) && rec.reduce != reduce {
		rec.close()
		rec.asked = false
	}
	box, area := rp.stageBox, a.area
	in := box.H <= 0 || area.H <= 0 || box.Y < area.Y+area.H && box.Y+box.H > area.Y
	hero.Draw(func(p *ui.Painter, _ ui.Rect) { rec.scale = p.Scale() })
	fade := func(d time.Duration) ui.Animation {
		if still {
			return ui.Animation{Duration: time.Nanosecond} // no transitions under less motion
		}
		return a.ease(d)
	}
	p, sp := rec.player, rec.still
	var frame *ui.Bitmap
	var err error
	if sp != nil {
		if frame = sp.show(c, in); sp.ended {
			err = sp.err
		}
	}
	if p != nil {
		err = p.Err()
	}
	if err != nil {
		// It stopped decoding: the first screen stands alone, as for a recording that does not open.
		log.Printf("trie: the recording of %s does not play: %v", rp.id, err)
		rec.close()
		rec.failed = true
		p, sp = nil, nil
	}
	switch {
	case p == nil:
	case !in && p.Playing():
		p.Pause()
		rec.away = true
	case in && rec.away:
		p.Play()
		rec.away = false
	}
	started := p != nil || sp != nil
	paused := p != nil && !p.Playing() && !rec.away || sp != nil && sp.paused
	if started {
		var v ui.Element
		if sp != nil {
			v = ui.Image(c, frame)
		} else {
			v = ui.Video(c, p)
			if !still && !a.kbd {
				v.Opacity(v.Keyframes("in", rise(0, motion.PictureIn, motion.Ease), ui.KeyframeOptions{NonMotion: true}))
			}
		}
		v.Absolute().Fill().Fit(fit).Radius(10).AccessHidden(true)
		// Paused, it dims: brightness(0.7), black at 0.3 over it (ShadowFloat is black at 0.5).
		dim := ui.Box(c).Absolute().Fill().Radius(10).Background(theme.ShadowFloat.Alpha(0.6)).IgnoreInput(true).AccessHidden(true)
		dim.Opacity(dim.AnimateTo("dim", map[bool]float32{true: 1, false: 0}[paused], fade(motion.FadeIn)))
	}
	label := locales.WorkPlayRecording(w.Name)
	if started && !paused {
		label = locales.WorkPauseRecording(w.Name)
	}
	b := ui.ButtonBase(c.Key("stage")).Label(label).Role(ui.RoleToggleButton).Checked(started && !paused).Absolute().Fill().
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
		case p.Playing() || rec.away:
			p.Pause()
			rec.away = false
		default:
			p.Play()
		}
	}
	// Only the page showing opens its recording, as its first screen shows: the page left, built on for its exit, does
	// not take it back.
	if !started && !rec.opening && !rec.failed && (rec.asked || !still) && in && !a.warming && a.page == (page{"reader", rp.id}) {
		if rec.scale == 0 {
			c.AnimationFrame() // its size in pixels is known once the picture has painted
		} else {
			px := a.column() * rec.scale
			a.openRecording(rp, *w.Video, int(px), int(px/ratio), reduce)
		}
	}
	mark := !started || paused && (b.Hovered() || b.FocusVisible())
	shown := b.AnimateTo("mark", map[bool]float32{true: 1, false: 0}[mark], fade(motion.FadeIn))
	size := map[bool]float32{true: 1, false: 0.92}[mark]
	if b.Pressed() && !a.kbd {
		size = motion.Pressed
	}
	size = b.AnimateTo("markSize", size, fade(motion.FadeIn))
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
	h := b.Jump("trailHeight", thick)
	if !still && !a.kbd {
		h = b.AnimateTo("trailHeight", thick, motion.Follow)
	}
	trail := ui.Box(c).Absolute().Left(0).Bottom(-8).WidthPercent(100 * progress).Height(h).IgnoreInput(true).AccessHidden(true).
		Opacity(b.AnimateTo("trail", lit, fade(motion.FadeIn))).LinearGradient(ui.LinearGradient{Angle: 90, Stops: []ui.GradientStop{
		{Color: theme.Text.Alpha(0), At: 0}, {Color: theme.Text.Alpha(0.16), At: 0.45}, {Color: theme.Text.Alpha(0.7), At: 1}}})
	trail.Children(func() {
		head := map[bool]float32{true: 0.4, false: 1}[paused]
		ui.Box(c).Absolute().Right(-2).Top(h/2-2).Size(4, 4).Radius(2).Background(theme.Text).Shadow(0, 0, 4, 1, theme.Text.Alpha(0.4)).
			Opacity(b.AnimateTo("trailHead", head, fade(motion.FadeIn)))
	})
}

// openRecording opens the recording off the window's thread: the file it is kept in, a decoder of frames covering w×h
// pixels, upright as the recording shows, and its player, which decodes the first frame at once; still plays it as
// stillPlay does. One page's recording stays open: another's lets go.
func (a *App) openRecording(rp *readerPage, data string, w, h int, still bool) {
	for _, other := range a.readers {
		if other != rp {
			other.rec.close()
		}
	}
	rec, dir := &rp.rec, a.opt.DataDir
	rec.opening, rec.reduce = true, still
	run := rec.run
	a.do(func() func() {
		var p *ui.VideoPlayer
		var sp *stillPlay
		path, err := recordingFile(dir, data)
		var d *video.Decoder
		if err == nil {
			d, err = video.OpenUpright(path, w, h)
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
// frame as it comes due, on time while it shows, and stops as it goes from view or out of sight. A frame that does not
// decode ends it (ended), the goroutine closing next with err.
type stillPlay struct {
	bmp    *ui.Bitmap
	next   chan ui.VideoFrame
	quit   chan struct{}
	due    time.Time
	paused bool
	ended  bool
	err    error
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
				sp.err = err
				close(sp.next)
				return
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

// show takes the frame due, once decoded, and asks for the frame the next one is due in while it plays where it shows
// (in); it returns the bitmap to show, nil before the first frame. Ended, it asks for none.
func (sp *stillPlay) show(c *ui.Context, in bool) *ui.Bitmap {
	now := c.Now()
	run := in && !sp.paused && !c.WindowHidden()
	if sp.bmp == nil || run && !now.Before(sp.due) {
		select {
		case f, ok := <-sp.next:
			switch {
			case !ok:
				sp.ended = true
				return sp.bmp
			case sp.bmp == nil:
				sp.bmp = ui.NewBitmap(f.Image)
			default:
				sp.bmp.Update(f.Image)
			}
			sp.due = now.Add(f.Duration)
		default:
			sp.due = now.Add(time.Second / 60) // still decoding: looked for again a frame on
		}
	}
	if run {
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
