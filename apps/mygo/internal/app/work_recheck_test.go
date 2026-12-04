package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"trie/internal/fetch"
	"trie/internal/library"
	"trie/internal/locales"
	"trie/internal/reader"
	"trie/internal/reading"
)

// The first screen shown large, the work read anew as a plain article: the viewer closes, as it does when the picture
// it shows leaves the work.
func TestWorkViewerClosesAsItsWorkGoes(t *testing.T) {
	a, tt, rp := stageTester(t)
	must(t, tt.Click(locales.ReaderViewLargerAlt(locales.WorkHomepageShot())))
	tt.Advance(time.Second)
	if !a.viewer.open || a.viewer.shot != 1 {
		t.Fatal("the first screen did not open large")
	}
	content, err := a.opt.Store.Content(lobehub)
	must(t, err)
	content.Work = nil
	must(t, a.opt.Store.SaveContent(*content))
	a.mended(lobehub)
	tt.Frame()
	if rp.work != nil || a.viewer.open {
		t.Errorf("read anew without its work: the work kept %v, the viewer open %v", rp.work != nil, a.viewer.open)
	}
}

// Closed from the keys, without its flight back, the viewer holds nothing of what it showed: the work left, none of its
// pictures stays whole. It still tells its next opening from this one.
func TestWorkViewerLetsGoClosedByKeys(t *testing.T) {
	a, tt, _ := stageTester(t)
	must(t, tt.Click(locales.ReaderViewLargerAlt(locales.WorkHomepageShot())))
	tt.Advance(time.Second)
	if !a.viewer.open || a.viewer.pic.W <= 0 {
		t.Fatal("the first screen did not open large")
	}
	run := a.viewer.run
	tt.Key(0, ui.KeyEscape)
	tt.Advance(time.Second)
	a.Press("back")
	settle(tt)
	if a.page.kind == "reader" || a.viewer.open || wholePictures(a) != 0 {
		t.Fatalf("the work not left: page %+v, viewer open %v, %d pictures whole", a.page, a.viewer.open, wholePictures(a))
	}
	if a.viewer.pic != (reader.Pic{}) || a.viewer.rp != nil || a.viewer.run != run {
		t.Errorf("closed, the viewer holds %q of %v, run %d after %d", a.viewer.pic.Caption, a.viewer.rp != nil, a.viewer.run, run)
	}
}

// A work without a first screen of its own, read page by page down its first page: its recording, come late, plays over
// the first screen and is no page. The work is still read page by page, on the page it was, from where it was; the
// viewer walks its pages alone.
func TestWorkPagesStayAsARecordingComesLate(t *testing.T) {
	a, tt, rp := workWith(t, "<p>Work notes.</p>", map[string]any{
		"poster": nil,
		"sections": []any{
			map[string]any{"name": "Long", "image": solidPNG(t, 160, 1150, color.RGBA{90, 90, 90, 255})},
			map[string]any{"name": "Next", "image": solidPNG(t, 160, 640, color.RGBA{150, 150, 150, 255})},
		},
	})
	t.Cleanup(rp.rec.close)
	if rp.pageShown != 1 || !a.pageWork(rp) {
		t.Fatal("the work did not open page by page")
	}
	rp.r.Scroll.Y += 1300
	settle(tt)
	was := rp.r.Scroll.Y
	video := mp4(h264(t))
	rp.work.Video = &video
	settle(tt)
	if !a.pageWork(rp) || rp.pageShown != 1 || rp.r.Scroll.Y < was {
		t.Fatalf("the recording come: page by page %v, page %d shown, read %.0f down after %.0f", a.pageWork(rp), rp.pageShown,
			rp.r.Scroll.Y, was)
	}
	must(t, tt.Click(locales.ReaderViewLargerAlt("Long")))
	tt.Advance(time.Second)
	if !a.viewer.open {
		t.Fatal("the page did not open large")
	}
	if _, ok := tt.Find("1 / 2"); !ok {
		t.Errorf("the viewer counts more than the two pages: %q", tt.Texts())
	}
}

// filmShelfOf is an app whose films play moving, the first openFilms of them, from at, open and playing, one frame on.
func filmShelfOf(t *testing.T, source func(int) string) *App {
	t.Helper()
	a := &App{frameAt: time.Now()}
	clip := moving(t)
	a.films.open = func(string) (*ui.VideoPlayer, error) {
		d, err := ui.NewGIFDecoder(clip)
		if err != nil {
			return nil, err
		}
		return ui.NewVideoPlayer(d)
	}
	t.Cleanup(a.WindowClosed)
	for i := range openFilms {
		if a.film(source(i), 100, 100, true) == nil {
			t.Fatalf("film %d did not open", i)
		}
	}
	a.frameAt = a.frameAt.Add(time.Second)
	return a
}

// Films that left the view, paused, give their places to one coming into view in the same frame, the page building
// them first; built before them, it waits a frame on its poster, and asks for that frame.
func TestFilmsGiveWayToOneComingIntoView(t *testing.T) {
	source := func(i int) string { return fmt.Sprintf("https://gallery.example/%d.mp4", i) }
	a := filmShelfOf(t, source)
	for i := range openFilms {
		if p := a.film(source(i), 100, 100, false); p == nil || p.Playing() {
			t.Fatalf("film %d left the view, not paused", i)
		}
	}
	if a.film(source(openFilms), 100, 100, true) == nil {
		t.Error("built after the films that left the view, the one coming into it stays on its poster")
	}

	a = filmShelfOf(t, source)
	frames := 0
	tt := ui.NewTester(func(c *ui.Context) { frames++; a.viewerView(c) }, 300, 300)
	if a.film(source(openFilms), 100, 100, true) != nil || !a.films.again {
		t.Fatalf("built before the films leaving the view, the one coming into it took a place, or asks no frame: %v",
			a.films.again)
	}
	for i := range openFilms {
		a.film(source(i), 100, 100, false)
	}
	built := frames
	tt.Frame() // the frame these were asked in ends, and asks for the next
	if a.films.again || frames-built != 2 {
		t.Errorf("the frame the film waits on was not asked for: %d frames built", frames-built)
	}
	a.frameAt = a.frameAt.Add(16 * time.Millisecond)
	if a.film(source(openFilms), 100, 100, true) == nil {
		t.Error("in the next frame, the film coming into view stays on its poster")
	}
}

// brokenAfterFirst decodes one frame, then fails.
type brokenAfterFirst struct{ started bool }

func (d *brokenAfterFirst) Next() (ui.VideoFrame, error) {
	if d.started {
		return ui.VideoFrame{}, errors.New("broken after a frame that decodes")
	}
	d.started = true
	return ui.VideoFrame{Image: image.NewRGBA(image.Rect(0, 0, 16, 9)), Duration: time.Millisecond}, nil
}

func (d *brokenAfterFirst) Rewind() error { d.started = false; return nil }

// A film shown large that stops after its first frame shows its poster and lets its player and its place go; it is not
// opened again while the viewer stays open.
func TestFilmLargeThatStopsLetsGo(t *testing.T) {
	a := &App{frameAt: time.Now()}
	var p *ui.VideoPlayer
	opened := 0
	a.films.open = func(string) (*ui.VideoPlayer, error) {
		opened++
		var err error
		p, err = ui.NewVideoPlayer(&brokenAfterFirst{})
		return p, err
	}
	t.Cleanup(a.WindowClosed)
	pic := reader.NewPic(1, ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 20, 20))), "Reel", "")
	pic.Film = "https://gallery.example/broken.mp4"
	tt := ui.NewTester(func(c *ui.Context) { a.filmLarge(c, "large", pic, ui.Rect{}).Size(100, 100) }, 300, 300)
	until(t, tt, "the film did not stop", func() bool { return p != nil && p.Err() != nil })
	tt.Frame()
	tt.Frame()
	if a.films.large.player != nil || opened != 1 {
		t.Errorf("stopped: its player kept %v, opened %d times", a.films.large.player != nil, opened)
	}
}

// A recording played on its own whose frames stop decoding after the first lets go, as one that does not open: the
// first screen stands alone, and is not asked to open it again.
func TestWorkRecordingThatStopsDecodingGivesWay(t *testing.T) {
	_, tt, rp := workTester(t, ui.TesterOptions{}, h264(t))
	t.Cleanup(rp.rec.close)
	until(t, tt, "the recording did not open", func() bool { return rp.rec.player != nil })
	p, err := ui.NewVideoPlayer(&brokenAfterFirst{})
	must(t, err)
	rp.rec.player.Close()
	rp.rec.player = p.SetLoop(true)
	until(t, tt, "the recording did not stop", func() bool { return p.Err() != nil })
	tt.Frame()
	tt.Advance(time.Second)
	if rp.rec.player != nil || rp.rec.opening || !rp.rec.failed {
		t.Errorf("stopped: player kept %v, opening again %v, failed %v", rp.rec.player != nil, rp.rec.opening, rp.rec.failed)
	}
}

// The same first screen with other colours given by the gallery is measured anew: the colours given keep their values.
func TestWorkPaletteByGivenColours(t *testing.T) {
	shot := solidPNG(t, 24, 24, color.RGBA{241, 21, 52, 255})
	given := func(hex string) *library.GalleryWork {
		w := &library.GalleryWork{}
		must(t, json.Unmarshal(fmt.Appendf(nil, `{"name":"Studio","facts":[{"label":"配色","values":[%q]}]}`, hex), w))
		w.Poster = &shot
		return w
	}
	a := &App{opt: Options{Sync: true, Post: func(f func()) { f() }}}
	red, blue := a.workColours(given("#F11534")), a.workColours(given("#3415F1"))
	has := func(cols []workColour, hex string) bool {
		for _, c := range cols {
			if c.hex == hex {
				return true
			}
		}
		return false
	}
	if !has(red, "#F11534") || !has(blue, "#3415F1") {
		t.Errorf("one first screen, given red and then blue, gives %v and %v", red, blue)
	}
}

// A work read by its pages, without a first screen of its own: its recording, late while the pages are read down past
// the head, waits as a page read again does; the page being read stays where it is, and the recording comes in once
// the reader is left.
func TestWorkLateRecordingWaitsWhileThePagesAreRead(t *testing.T) {
	const src = "https://gallery.example/rec.mp4"
	a, tt, rp := workWith(t, "<p>Work notes.</p>", map[string]any{"poster": nil, "videoSource": src, "sections": []any{
		map[string]any{"name": "Long", "image": solidPNG(t, 160, 1150, color.RGBA{90, 90, 90, 255})},
		map[string]any{"name": "Next", "image": solidPNG(t, 160, 640, color.RGBA{150, 150, 150, 255})},
	}})
	t.Cleanup(rp.rec.close)
	if !a.pageWork(rp) || rp.work.Video != nil {
		t.Fatal("the work did not open page by page, its recording still to come")
	}
	rp.r.Scroll.Y += 1300
	settle(tt)
	at := rp.r.Scroll.Y
	// The recording comes now, asked for again where it can be had.
	clip := h264(t)
	a.opt.Reading = reading.New(a.opt.Store, func() fetch.Fetch {
		return func(ctx context.Context, u string, scope func(string) bool, n int) (*fetch.Response, error) {
			if u != src {
				return offline()(ctx, u, scope, n)
			}
			return &fetch.Response{URL: u, Status: 200, Type: "video/mp4", Body: clip}, nil
		}
	}, reading.Worker)
	rp.lateAsked = false
	until(t, tt, "the late recording came neither in nor later", func() bool { return rp.mended || rp.work.Video != nil })
	tt.Advance(50 * time.Millisecond)
	if rp.work.Video != nil || rp.r.Scroll.Y != at || !a.pageWork(rp) {
		t.Fatalf("the recording came in over the pages being read: video %v, scroll %v -> %v", rp.work.Video != nil, at, rp.r.Scroll.Y)
	}
}
