package app

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"trie/internal/fetch"
	"trie/internal/library"
	"trie/internal/locales"
	"trie/internal/motion"
	"trie/internal/reading"
)

// workTester opens an article kept as a work page whose first screen is grey
// and whose recording is clip.
func workTester(t *testing.T, opt ui.TesterOptions, clip []byte) (*App, *ui.Tester, *readerPage) {
	t.Helper()
	return workTesterWith(t, opt, func(*App, *library.Store) map[string]any {
		return map[string]any{"video": "data:video/mp4;base64," + base64.StdEncoding.EncodeToString(clip)}
	})
}

// workTesterWith opens the work page with the fields media gives it.
func workTesterWith(t *testing.T, opt ui.TesterOptions, media func(*App, *library.Store) map[string]any) (*App, *ui.Tester, *readerPage) {
	t.Helper()
	a, store := newTestApp(t)
	first := image.NewRGBA(image.Rect(0, 0, 64, 40))
	for i := range first.Pix {
		first.Pix[i] = 100
	}
	var pic bytes.Buffer
	must(t, png.Encode(&pic, first))
	fields := map[string]any{"name": "Test Work", "designer": nil, "site": nil, "host": nil, "builtWith": nil,
		"facts": []any{}, "sections": []any{}, "poster": "data:image/png;base64," + base64.StdEncoding.EncodeToString(pic.Bytes())}
	for k, v := range media(a, store) {
		fields[k] = v
	}
	work, err := json.Marshal(fields)
	must(t, err)
	kept, err := store.Content(lobehub)
	must(t, err)
	kept.Work = work
	must(t, store.SaveContent(*kept))
	tt := ui.NewTesterWith(a.View, 1280, 850, opt)
	settle(tt)
	a.Press("author:innei")
	settle(tt)
	a.Press("open:" + lobehub)
	tt.Frame()
	return a, tt, a.readers[lobehub]
}

// heroAt is the colour of the picture a quarter of the way in, clear of the
// play mark in its middle.
func heroAt(t *testing.T, tt *ui.Tester) color.RGBA {
	t.Helper()
	r, ok := tt.Find("Test Work 的首屏")
	if !ok {
		t.Fatal("no first screen")
	}
	return tt.Image().RGBAAt(int(r.X+r.W/4), int(r.Y+r.H/4))
}

// until runs the clock on, giving the decoder real time between frames,
// until ok or a few seconds have passed.
func until(t *testing.T, tt *ui.Tester, what string, ok func() bool) {
	t.Helper()
	for range 100 {
		if ok() {
			return
		}
		tt.Advance(50 * time.Millisecond)
		time.Sleep(10 * time.Millisecond)
		if !tt.FramePending() {
			tt.Frame() // the jobs' results come as a frame builds
		}
	}
	t.Fatal(what)
}

// posterGrey tells the first screen's grey, as drawn, from the recording's
// colours.
func posterGrey(c color.RGBA) bool { return c.R == c.G && c.G == c.B && c.R > 90 && c.R < 140 }

// h264 is ../video/testdata/h264.mp4: six frames, red, green, blue, white,
// black and yellow, over 0.7 s.
func h264(t *testing.T) []byte {
	clip, err := os.ReadFile("../video/testdata/h264.mp4")
	must(t, err)
	return clip
}

// A recording filmed upright shows whole, its first frame too, the ground at its sides; a work with nothing under its
// first screen (no site, no shots) keeps its words clear of it, and of the recording's line. Under less motion the
// recording waits to be asked, so the first frame stays to be seen.
func TestWorkUpright(t *testing.T) {
	_, tt, _ := workTesterWith(t, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}}, func(a *App, store *library.Store) map[string]any {
		upright := image.NewRGBA(image.Rect(0, 0, 40, 64))
		for i := range upright.Pix {
			upright.Pix[i] = 100
		}
		var pic bytes.Buffer
		must(t, png.Encode(&pic, upright))
		kept, err := store.Content(lobehub)
		must(t, err)
		kept.HTML = "<p>Words under the work.</p>"
		must(t, store.SaveContent(*kept))
		return map[string]any{"poster": "data:image/png;base64," + base64.StdEncoding.EncodeToString(pic.Bytes()),
			"video": "data:video/mp4;base64," + base64.StdEncoding.EncodeToString(h264(t))}
	})
	settle(tt)
	tt.Advance(time.Second)
	r, ok := tt.Find("Test Work 的首屏")
	if !ok {
		t.Fatal("no first screen")
	}
	if math.Abs(float64(r.W-r.H)) > 0.5 {
		t.Errorf("the frame is no taller than wide: %v", r)
	}
	side, middle := tt.Image().RGBAAt(int(r.X+r.W*0.08), int(r.Y+r.H/2)), tt.Image().RGBAAt(int(r.X+r.W/2), int(r.Y+r.H*0.9))
	if posterGrey(side) || !posterGrey(middle) {
		t.Errorf("the upright first frame is cut to the frame, not shown whole: %v at its side, %v at its foot", side, middle)
	}
	words, ok := tt.Find("Words under the work.")
	if !ok {
		t.Fatal("no words")
	}
	if gap := words.Y - (r.Y + r.H); gap < 20 {
		t.Errorf("the words sit %vpx under the first screen", gap)
	}
}

// The first screen shows first; the recording takes over once it opens, and
// plays on; the picture pauses it, dimmed, and plays it on.
func TestWorkRecording(t *testing.T) {
	_, tt, rp := workTester(t, ui.TesterOptions{}, h264(t))
	if _, ok := tt.Find("Test Work 的首屏"); !ok || rp.rec.player != nil {
		t.Fatalf("the page does not open on its first screen: %v, %v", ok, rp.rec.player)
	}
	if _, ok := tt.Find("播放 Test Work 的录屏"); !ok {
		t.Error("the picture is not the recording's control before it plays")
	}
	until(t, tt, "the recording does not open", func() bool { return rp.rec.player != nil })
	tt.Advance(400 * time.Millisecond) // its fade
	seen := map[color.RGBA]bool{}
	until(t, tt, "the recording does not play on", func() bool {
		if c := heroAt(t, tt); !posterGrey(c) {
			seen[c] = true
		}
		return len(seen) >= 3
	})
	acc, ok := tt.AccessByRole(ui.RoleToggleButton, "暂停 Test Work 的录屏")
	if !ok || !acc.Checked {
		t.Fatalf("playing, the control is not pressed: %+v", acc)
	}
	must(t, tt.Click("暂停 Test Work 的录屏"))
	settle(tt)
	if rp.rec.player.Playing() {
		t.Fatal("a click does not pause it")
	}
	held := heroAt(t, tt)
	for range 5 {
		tt.Advance(100 * time.Millisecond)
		time.Sleep(10 * time.Millisecond)
	}
	if got := heroAt(t, tt); got != held {
		t.Errorf("paused, it moves on: %v then %v", held, got)
	}
	if _, ok := tt.Find("播放 Test Work 的录屏"); !ok {
		t.Error("paused, the control does not offer to play")
	}
	must(t, tt.Click("播放 Test Work 的录屏"))
	tt.Frame()
	if !rp.rec.player.Playing() {
		t.Fatal("a second click does not play it on")
	}
	until(t, tt, "played on, it stays", func() bool { return heroAt(t, tt) != held })
	if p := rp.rec.dec.Progress(); p <= 0 || p > 1 {
		t.Errorf("the trail is at %v", p)
	}
}

// From the keys: Tab reaches the picture, Space pauses the recording, with
// the play mark over it, and plays it on.
func TestWorkRecordingKeys(t *testing.T) {
	_, tt, rp := workTester(t, ui.TesterOptions{}, h264(t))
	until(t, tt, "the recording does not open", func() bool { return rp.rec.player != nil })
	settle(tt)
	focused := func() bool {
		acc, ok := tt.AccessByRole(ui.RoleToggleButton, "暂停 Test Work 的录屏")
		return ok && acc.Focused
	}
	for range 40 {
		if focused() {
			break
		}
		tt.Key(0, ui.KeyTab)
		tt.Frame()
	}
	if !focused() {
		t.Fatal("Tab does not reach the recording")
	}
	tt.Key(0, ui.KeySpace)
	tt.Advance(50 * time.Millisecond)
	if rp.rec.player.Playing() {
		t.Fatal("Space does not pause it")
	}
	r, _ := tt.Find("Test Work 的首屏")
	img := tt.Image()
	if mark := img.RGBAAt(int(r.X+r.W/2+16), int(r.Y+r.H/2)); mark.R > 40 {
		t.Errorf("paused and tabbed to, the picture shows no play mark: %v", mark)
	}
	// Dimmed at once, as the keys change things: brightness(0.7) of a frame's full colour (but black).
	if c := img.RGBAAt(int(r.X+r.W/4), int(r.Y+r.H/4)); max(c.R, c.G, c.B) > 20 && (max(c.R, c.G, c.B) > 190 || max(c.R, c.G, c.B) < 160) {
		t.Errorf("paused, the picture is not dimmed: %v", c)
	}
	tt.Key(0, ui.KeySpace)
	tt.Frame()
	if !rp.rec.player.Playing() {
		t.Fatal("Space does not play it on")
	}
}

// Left, the page's recording stops decoding where it stood; back on the page,
// the same player goes on from there.
func TestWorkRecordingLeftAndBack(t *testing.T) {
	a, tt, rp := workTester(t, ui.TesterOptions{}, h264(t))
	until(t, tt, "the recording does not open", func() bool { return rp.rec.player != nil })
	settle(tt)
	p, d := rp.rec.player, rp.rec.dec
	a.Press("back")
	settle(tt)
	time.Sleep(100 * time.Millisecond) // the frames decoded ahead
	at := d.Progress()
	for range 5 {
		tt.Advance(200 * time.Millisecond)
		time.Sleep(20 * time.Millisecond)
	}
	if a.page.kind != "author" || d.Progress() != at {
		t.Fatalf("away on %v, the recording decodes on: %v then %v", a.page, at, d.Progress())
	}
	a.Press("open:" + lobehub)
	tt.Frame()
	until(t, tt, "back on the page, the recording does not go on", func() bool { return d.Progress() != at })
	if rp.rec.player != p || !p.Playing() {
		t.Error("back on the page, the recording started over")
	}
}

// A recording the read did not keep within its wait is fetched once the
// page shows, through the reader's fetch, kept with the article, and plays.
func TestWorkRecordingLate(t *testing.T) {
	const src = "https://gallery.example/rec.mp4"
	var asked atomic.Int32
	_, tt, rp := workTesterWith(t, ui.TesterOptions{}, func(a *App, store *library.Store) map[string]any {
		clip := h264(t)
		a.opt.Reading = reading.New(store, func() fetch.Fetch {
			return func(ctx context.Context, u string, scope func(string) bool, n int) (*fetch.Response, error) {
				if u != src {
					return offline()(ctx, u, scope, n)
				}
				asked.Add(1)
				return &fetch.Response{URL: u, Status: 200, Type: "video/mp4", Body: clip}, nil
			}
		}, reading.Worker)
		return map[string]any{"video": nil, "videoSource": src}
	})
	until(t, tt, "the recording is not fetched and played", func() bool { return rp.rec.player != nil })
	if asked.Load() != 1 || rp.work.Video == nil {
		t.Errorf("fetched %d times, kept %v", asked.Load(), rp.work.Video != nil)
	}
}

// Under less motion the recording waits to be asked: the first screen and
// the play mark, until the picture is clicked; then it plays, as ui.Video
// does not, and pauses.
func TestWorkRecordingStill(t *testing.T) {
	_, tt, rp := workTester(t, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}}, h264(t))
	settle(tt)
	tt.Advance(time.Second)
	if rp.rec.player != nil || rp.rec.still != nil || rp.rec.opening || !posterGrey(heroAt(t, tt)) {
		t.Fatalf("under less motion the recording starts on its own: %v", heroAt(t, tt))
	}
	must(t, tt.Click("播放 Test Work 的录屏"))
	seen := map[color.RGBA]bool{}
	until(t, tt, "asked, the recording does not play", func() bool {
		if c := heroAt(t, tt); !posterGrey(c) {
			seen[c] = true
		}
		return len(seen) >= 3
	})
	must(t, tt.Click("暂停 Test Work 的录屏"))
	settle(tt)
	held := heroAt(t, tt)
	for range 5 {
		tt.Advance(100 * time.Millisecond)
		time.Sleep(10 * time.Millisecond)
	}
	if got := heroAt(t, tt); got != held || !rp.rec.still.paused {
		t.Errorf("paused, it moves on: %v then %v", held, got)
	}
}

// A recording that does not decode leaves the first screen alone, with no
// control over it.
func TestWorkRecordingBroken(t *testing.T) {
	_, tt, rp := workTester(t, ui.TesterOptions{}, []byte("\x00\x00\x00\x18ftypmp42 and no more"))
	until(t, tt, "the broken recording is not given up", func() bool { return rp.rec.failed })
	settle(tt)
	if _, ok := tt.Find("Test Work 的首屏"); !ok {
		t.Error("the first screen went with the recording")
	}
	if _, ok := tt.Find("播放 Test Work 的录屏"); ok {
		t.Error("a recording that does not play still offers to")
	}
}

// A recording is written to the data folder once, named by its content, and
// only the eight used last are kept.
func TestRecordingFile(t *testing.T) {
	dir := t.TempDir()
	clip := func(i int) string {
		return "data:video/mp4;base64," + base64.StdEncoding.EncodeToString([]byte{0, 0, 0, 8, 'f', 't', 'y', 'p', byte(i)})
	}
	first, err := recordingFile(dir, clip(0))
	must(t, err)
	if data, err := os.ReadFile(first); err != nil || len(data) != 9 || filepath.Ext(first) != ".mp4" {
		t.Fatalf("%s: %v %v", first, data, err)
	}
	old := time.Now().Add(-time.Hour)
	must(t, os.Chtimes(first, old, old))
	if again, err := recordingFile(dir, clip(0)); err != nil || again != first {
		t.Errorf("written again: %s, %v", again, err)
	}
	for i := 1; i <= 9; i++ {
		_, err := recordingFile(dir, clip(i))
		must(t, err)
		if i == 1 {
			// first is now older than every other but the one written next.
			must(t, os.Chtimes(first, old.Add(time.Minute), old.Add(time.Minute)))
		}
	}
	files, _ := filepath.Glob(filepath.Join(dir, "recordings", "*"))
	if len(files) != 8 {
		t.Errorf("%d kept: %v", len(files), files)
	}
	if _, err := os.Stat(first); err == nil {
		t.Error("the recording used longest ago is kept")
	}
	if _, err := recordingFile(dir, "data:video/mp4,not base64"); err == nil {
		t.Error("a recording that is not base64 is written")
	}
}

// shotColors are the colours of the shots of shotsTester's work, Shot 1 to
// Shot 7: the second did not load.
var shotColors = []color.RGBA{{230, 40, 40, 255}, {}, {40, 40, 230, 255}, {40, 200, 40, 255}, {230, 200, 40, 255}, {200, 40, 200, 255}, {40, 200, 200, 255}}

// shotsTester opens the work page with seven shots, a strip wider than the
// column, 200 below the top of the window.
func shotsTester(t *testing.T) (*App, *ui.Tester, *readerPage) {
	t.Helper()
	var sections []any
	for i, col := range shotColors {
		var data any
		if col.A != 0 {
			m := image.NewRGBA(image.Rect(0, 0, 160, 100))
			for p := 0; p < len(m.Pix); p += 4 {
				m.Pix[p], m.Pix[p+1], m.Pix[p+2], m.Pix[p+3] = col.R, col.G, col.B, 255
			}
			var b bytes.Buffer
			must(t, png.Encode(&b, m))
			data = "data:image/png;base64," + base64.StdEncoding.EncodeToString(b.Bytes())
		}
		sections = append(sections, map[string]any{"name": fmt.Sprintf("Shot %d", i+1), "image": data})
	}
	a, tt, rp := workTesterWith(t, ui.TesterOptions{}, func(*App, *library.Store) map[string]any {
		return map[string]any{"sections": sections, "video": nil}
	})
	settle(tt)
	for range 3 {
		b, ok := tt.Find("Test Work 的截图")
		if !ok {
			t.Fatal("no strip of shots")
		}
		if abs32(b.Y-200) < 1 {
			break
		}
		rp.r.Scroll.Y = max(0, rp.r.Scroll.Y+b.Y-200)
		tt.Frame()
		settle(tt)
	}
	return a, tt, rp
}

// stageTester is shotsTester with the page scrolled back, so that the first
// screen shows whole over the strip, 540 below the top of the window.
func stageTester(t *testing.T) (*App, *ui.Tester, *readerPage) {
	t.Helper()
	a, tt, rp := shotsTester(t)
	rp.r.Scroll.Y = max(0, rp.r.Scroll.Y-340)
	tt.Frame()
	settle(tt)
	return a, tt, rp
}

// A first screen that is a whole page and comes after the read shows whole,
// the strip adding nothing. A work read anew (mended) shows its own
// pictures, not the ones decoded for its places before.
func TestWorkLatePage(t *testing.T) {
	const src = "https://gallery.example/page.png"
	var store *library.Store
	a, tt, rp := workTesterWith(t, ui.TesterOptions{}, func(a *App, s *library.Store) map[string]any {
		store = s
		m := image.NewRGBA(image.Rect(0, 0, 160, 1010))
		var b bytes.Buffer
		must(t, png.Encode(&b, m))
		a.opt.Reading = reading.New(s, func() fetch.Fetch {
			return func(ctx context.Context, u string, scope func(string) bool, n int) (*fetch.Response, error) {
				if u != src {
					return offline()(ctx, u, scope, n)
				}
				return &fetch.Response{URL: u, Status: 200, Type: "image/png", Body: b.Bytes()}, nil
			}
		}, reading.Worker)
		return map[string]any{"poster": nil, "posterSource": src, "video": nil, "fromPage": true}
	})
	size := func() (int, int) {
		img, _ := a.stageImage(rp, 0)
		if img == nil {
			return 0, 0
		}
		return img.Size()
	}
	until(t, tt, "the page does not come", func() bool { return rp.work.Poster != nil })
	tt.Frame()
	if w, h := size(); w != 160 || h != 1010 || len(rp.work.Sections) != 0 {
		t.Fatalf("the page is not whole and alone: %d×%d, %d shots", w, h, len(rp.work.Sections))
	}
	m := image.NewRGBA(image.Rect(0, 0, 64, 40))
	var b bytes.Buffer
	must(t, png.Encode(&b, m))
	kept, err := store.Content(lobehub)
	must(t, err)
	var w map[string]any
	must(t, json.Unmarshal(kept.Work, &w))
	w["poster"] = "data:image/png;base64," + base64.StdEncoding.EncodeToString(b.Bytes())
	kept.Work, err = json.Marshal(w)
	must(t, err)
	must(t, store.SaveContent(*kept))
	a.mended(lobehub)
	until(t, tt, "the work read anew shows the picture decoded before", func() bool { w, h := size(); return w == 64 && h == 40 })
}

// pageNameAt is where the name of page name shows in the strip of a work read page by page: under its picture at rest,
// in the middle of its pill held at the top, its picture gone up under the bar.
func pageNameAt(t *testing.T, tt *ui.Tester, name string) (float32, float32) {
	t.Helper()
	r, ok := tt.AccessByRole(ui.RoleRadio, name)
	if !ok {
		t.Fatalf("no %q in the strip of pages: %q", name, tt.Texts())
	}
	return r.Bounds.X + 16, r.Bounds.Y + r.Bounds.H - 8
}

// A work giving its site's pages whole is read page by page: the strip of its pages, no strip of shots under a first
// screen, the page picked whole down the column; picked by the pointer, a page comes into focus in its place as the one
// left lets go over it. Read into, the strip is held at the top: its pictures go up under the bar, and its names stand
// 8 under the bar's foot, the page shown's on the selected ground, on a ground that hides the page going on under it.
// Clicked, a page shows large from where it was clicked, at its own width up to the window's, as tall
// as the window holds, and scrolls: from the keys a line with ↓, a screen less a line with Page Down, back with Page
// Up, at once under less motion. The next page starts at its top; stepped to by the pointer, the page left lets go
// where it was scrolled to; Esc closes it, the reader staying. Under the strip held at the top, a page stepped to in
// the viewer, as one picked from the strip, starts at its top under it the first time, and the page left comes back
// where it was left.
func TestWorkPages(t *testing.T) {
	page := func(c uint8) string {
		m := image.NewRGBA(image.Rect(0, 0, 160, 1010))
		for p := 0; p < len(m.Pix); p += 4 {
			m.Pix[p], m.Pix[p+1], m.Pix[p+2], m.Pix[p+3] = c, c, c, 255
		}
		var b bytes.Buffer
		must(t, png.Encode(&b, m))
		return "data:image/png;base64," + base64.StdEncoding.EncodeToString(b.Bytes())
	}
	a, tt, rp := workTesterWith(t, ui.TesterOptions{}, func(*App, *library.Store) map[string]any {
		return map[string]any{"poster": page(90), "sections": []any{map[string]any{"name": "Showcase", "image": page(200)}}, "video": nil}
	})
	settle(tt)
	if _, ok := tt.AccessByRole(ui.RoleRadio, "首页"); !ok {
		t.Fatalf("no strip of the pages: %q", tt.Texts())
	}
	if _, ok := tt.Find(locales.WorkPagesOf("Test Work")); !ok {
		t.Error("the strip of the pages is not named")
	}
	if _, ok := tt.Find("Test Work 的截图"); ok {
		t.Error("a work read page by page has no strip of shots under a first screen")
	}
	tw := (a.column() - 32) / 5
	th := tw * 10 / 16
	if idx, pic := rp.pageIndex, rp.pageBox; abs32(pic.Y-(idx.Y+idx.H)-16) > 1 || idx.H < th {
		t.Fatalf("at rest the strip's pictures are not 16 over the page: %+v over %+v", idx, pic)
	}
	// Scrolled into the page, the strip held at the top, it is clicked in its middle.
	rp.r.Scroll.Y += 1500
	tt.Frame()
	settle(tt)
	idx, pic := rp.pageIndex, rp.pageBox
	if pic.Y >= idx.Y+idx.H || idx.Y > 1 {
		t.Fatalf("the strip is not held at the top over the page: %+v over %+v", idx, pic)
	}
	if want := 52 + rp.barY + 8; abs32(idx.Y+th+6-want) > 1 {
		t.Errorf("held, the names' pills stand at %v, want 8 under the bar's foot, %v", idx.Y+th+6, want)
	}
	px := func(x, y float32) uint8 { return tt.Image().RGBAAt(int(x), int(y)).R }
	hx, hy := pageNameAt(t, tt, "首页")
	sx, sy := pageNameAt(t, tt, "Showcase")
	if g := px(hx-12, hy); g < 30 || g > 38 {
		t.Errorf("the page shown's name is not on the selected ground: %d", g)
	}
	if g := px(sx-12, sy); g > 24 {
		t.Errorf("another page's name stands on a ground: %d", g)
	}
	if g := px(idx.X+idx.W-20, hy); g > 24 {
		t.Errorf("the page shows through the ground the names stand on: %d", g)
	}
	read := func() float32 { return rp.pageIndex.Y + rp.pageIndex.H - rp.pageBox.Y }
	homeRead := read()
	_, wh := float32(1280), float32(850)
	x, y := pic.X+pic.W/2, wh/2
	tt.Move(x, y)
	tt.Advance(time.Second)
	tt.ClickAt(x, y)
	tt.Advance(time.Second)
	v := &a.viewer
	big, ok := tt.AccessByRole(ui.RoleImage, "首页")
	if !ok || big.Bounds.W != 160 || v.page.MaxY < 200 {
		t.Fatalf("the whole page at its width, scrolling: %v %+v, %v", ok, big.Bounds, v.page.MaxY)
	}
	// The page large is big.Bounds.H tall, of which it shows all but MaxY.
	if want, mid := (y-pic.Y)/pic.H*big.Bounds.H, v.page.Y+(big.Bounds.H-v.page.MaxY)/2; abs32(mid-want) > 2 {
		t.Errorf("it opens where it was clicked: %v in the middle, want %v", mid, want)
	}
	key := func(k ui.Key, want float32) {
		t.Helper()
		tt.Key(0, k)
		tt.Advance(time.Second)
		if abs32(v.page.Y-want) > 1 {
			t.Fatalf("%v: scrolled to %v, want %v", k, v.page.Y, want)
		}
	}
	key(ui.KeyPageUp, 0) // the page is less than two screens
	key(ui.KeyDown, 40)
	key(ui.KeyPageDown, v.page.MaxY)
	key(ui.KeyPageUp, 0)
	key(ui.KeyDown, 40)
	next, _ := tt.Access("下一张")
	tt.Move(center(next.Bounds))
	tt.Advance(time.Second)
	tt.ClickAt(center(next.Bounds))
	tt.Advance(20 * time.Millisecond)
	if _, ok := tt.Find("Showcase"); !ok || v.page.Y != 0 || len(v.gone) != 1 || v.gone[0].shot != 1 || abs32(v.gone[0].page.Y-40) > 1 {
		t.Errorf("the next page starts at its top, the one left stays where it was: %v, %v, %+v", ok, v.page.Y, v.gone)
	}
	// Under less motion a key scrolls at once.
	a.Reduce = true
	tt.Advance(time.Second)
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if abs32(v.page.Y-40) > 1 {
		t.Errorf("under less motion ↓ scrolls at once: %v of %v", v.page.Y, v.page.MaxY)
	}
	a.Reduce = false
	tt.Key(0, ui.KeyEscape)
	tt.Advance(time.Second)
	if v.open || a.page.kind != "reader" {
		t.Fatalf("Esc closes the viewer alone: open %v, on %q", v.open, a.page.kind)
	}
	// The viewer stepped to Showcase as a pick from the index under it does: Showcase starts at its top, and 首页 keeps
	// how far down it was read. Read on into Showcase, 首页 picked comes back where it was left, and so does Showcase.
	if got := read(); abs32(got) > 1 {
		t.Errorf("a page stepped to under the index starts at its top: %v read", got)
	}
	rp.r.Scroll.Y += 600
	tt.Frame()
	settle(tt)
	left := read()
	hx, hy = pageNameAt(t, tt, "首页")
	tt.Move(hx, hy)
	tt.Advance(time.Second)
	tt.ClickAt(hx, hy)
	// By the pointer the page left lets go where it showed while the one picked comes into focus in its place: some
	// three frames in, on the follow spring, it is about half gone.
	grey := func() uint8 { return tt.Image().RGBAAt(int(rp.pageBox.X+rp.pageBox.W/2), 600).R }
	for range 3 {
		tt.Advance(16 * time.Millisecond)
	}
	if g := grey(); g < 110 || g > 185 {
		t.Errorf("the two pages do not cross: %d", g)
	}
	for range 15 {
		tt.Advance(16 * time.Millisecond)
		if g := grey(); g < 88 {
			t.Fatalf("a darker moment between the two pages: %d", g)
		}
	}
	tt.Advance(time.Second)
	if g := grey(); g > 92 {
		t.Errorf("crossed, 首页 alone: %d", g)
	}
	if got := read(); abs32(got-homeRead) > 1 {
		t.Errorf("the page left in the viewer comes back where it was left: %v, want %v", got, homeRead)
	}
	tt.ClickAt(pageNameAt(t, tt, "Showcase"))
	tt.Advance(time.Second)
	if got := read(); left < 100 || abs32(got-left) > 1 {
		t.Errorf("the page left comes back where it was left: %v, want %v", got, left)
	}
}

// A shot the gallery gives no name (a screen of a whole page) is told by its
// place in the strip, the first screen first; no name shows under it.
func TestWorkUnnamedShots(t *testing.T) {
	m := image.NewRGBA(image.Rect(0, 0, 160, 100))
	var b bytes.Buffer
	must(t, png.Encode(&b, m))
	data := "data:image/png;base64," + base64.StdEncoding.EncodeToString(b.Bytes())
	_, tt, _ := workTesterWith(t, ui.TesterOptions{}, func(*App, *library.Store) map[string]any {
		return map[string]any{"sections": []any{map[string]any{"name": "", "image": data}, map[string]any{"name": "", "image": data}}, "video": nil}
	})
	settle(tt)
	for _, name := range []string{"首屏", "第 2 张", "第 3 张"} {
		if _, ok := tt.AccessByRole(ui.RoleRadio, name); !ok {
			t.Errorf("no %q in the strip", name)
		}
	}
	// The tester lists a button's label among the texts: the place is its label alone, not written under it as well.
	if n := len(slices.DeleteFunc(tt.Texts(), func(s string) bool { return s != "第 2 张" })); n != 1 {
		t.Errorf("the place of a shot shows %d times, want only as its label", n)
	}
}

// The strip lists the work's own first screen, then its shots, the one the
// first screen shows checked and ringed. A shot clicked grows up out of the
// strip into the first screen, over the picture it showed, which goes out of
// focus beneath it; from the keys the next is simply there, and under less
// motion it comes into focus where it shows. A shot that did not load, or
// is on its way, cannot be picked.
func TestWorkStage(t *testing.T) {
	_, tt, rp := stageTester(t)
	if acc, ok := tt.Access("Shot 2：截图没能载入"); !ok || !acc.Disabled {
		t.Errorf("a shot that did not load is a disabled button: %v %+v", ok, acc)
	}
	rp.lateWait = map[reading.Part]bool{1: true}
	tt.Frame()
	if acc, ok := tt.Access("Shot 2：截图载入中"); !ok || !acc.Disabled {
		t.Errorf("a shot on its way is a disabled button: %v %+v", ok, acc)
	}
	rp.lateWait = nil
	tt.Frame()
	checked := func(name string) bool {
		t.Helper()
		acc, ok := tt.AccessByRole(ui.RoleRadio, name)
		if !ok {
			t.Fatalf("no %q in the strip", name)
		}
		return acc.Checked
	}
	if !checked("首屏") || checked("Shot 1") {
		t.Fatal("the work's own first screen leads the strip, checked")
	}
	hero, ok := tt.Access("查看大图：首屏")
	if !ok {
		t.Fatal("the first screen is not a button")
	}
	hx, hy := center(hero.Bounds)
	at := func() color.RGBA { return tt.Image().RGBAAt(int(hx), int(hy)) }
	if c := at(); c.R != c.B || c.R < 80 {
		t.Fatalf("the first screen shows the work's own, grey: %v", c)
	}
	// By the pointer: Shot 3 grows up out of the strip.
	b, _ := tt.AccessByRole(ui.RoleRadio, "Shot 3")
	tt.Move(center(b.Bounds))
	tt.Advance(time.Second)
	tt.ClickAt(center(b.Bounds))
	tt.Advance(16 * time.Millisecond)
	tt.Advance(40 * time.Millisecond)
	if c := at(); c.B > 150 && c.R < 80 {
		t.Errorf("Shot 3 is at once where it rests: %v", c)
	}
	tt.Advance(time.Second)
	if c := at(); c.B < 200 || c.R > 60 {
		t.Errorf("Shot 3 is not on the first screen: %v", c)
	}
	if !checked("Shot 3") || checked("首屏") {
		t.Error("the strip does not check Shot 3")
	}
	if _, ok := tt.Access("查看大图：Shot 3"); !ok {
		t.Error("the first screen is not called after Shot 3")
	}
	// From the keys: Tab reaches Shot 4, Enter shows it at once.
	for range 60 {
		if tt.Focused("Shot 4") {
			break
		}
		tt.Key(0, ui.KeyTab)
		tt.Frame()
	}
	if !tt.Focused("Shot 4") {
		t.Fatal("Tab does not reach Shot 4")
	}
	tt.Key(0, ui.KeyEnter)
	tt.Advance(16 * time.Millisecond)
	if c := at(); c.G < 150 || c.B > 80 {
		t.Errorf("from the keys Shot 4 is simply there: %v", c)
	}
	// Under less motion Shot 5 comes into focus where it shows, over Shot 4.
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	b, _ = tt.AccessByRole(ui.RoleRadio, "Shot 5")
	tt.Move(center(b.Bounds))
	tt.Advance(time.Second)
	tt.ClickAt(center(b.Bounds))
	tt.Advance(16 * time.Millisecond)
	tt.Advance(60 * time.Millisecond)
	if c := at(); c.R < 60 || c.R > 210 {
		t.Errorf("under less motion the two cross where they show: %v", c)
	}
	tt.Advance(time.Second)
	if c := at(); c.R < 200 || c.G < 180 || c.B > 80 {
		t.Errorf("Shot 5 is not on the first screen: %v", c)
	}
}

// Scrolled while a shot grows up out of the strip, the shot scrolls with the
// page: it keeps its way from its place in the strip to the first screen,
// from the first screen's corner, and lands there; so does the line under
// the strip's pictures.
func TestWorkStageScroll(t *testing.T) {
	_, tt, rp := stageTester(t)
	hero, _ := tt.Access("查看大图：首屏")
	b, _ := tt.AccessByRole(ui.RoleRadio, "Shot 3")
	from := ui.Rect{X: b.Bounds.X - hero.Bounds.X, Y: b.Bounds.Y - hero.Bounds.Y, W: b.Bounds.W, H: b.Bounds.W * 10 / 16}
	tt.Move(center(b.Bounds))
	tt.Advance(time.Second)
	tt.ClickAt(center(b.Bounds))
	for range 6 {
		tt.Scroll(700, 760, 0, 12)
		tt.Advance(16 * time.Millisecond)
	}
	moved, _ := tt.Access("查看大图：Shot 3")
	if moved.Bounds.Y > hero.Bounds.Y-20 {
		t.Fatalf("the page did not scroll: the first screen at %v, then %v", hero.Bounds.Y, moved.Bounds.Y)
	}
	pic, ok := tt.AccessByRole(ui.RoleImage, "Shot 3")
	if !ok {
		t.Fatal("Shot 3 is not on its way")
	}
	// How far along it is, by its width; the rest of its box must be as far along.
	got := ui.Rect{X: pic.Bounds.X - moved.Bounds.X, Y: pic.Bounds.Y - moved.Bounds.Y, W: pic.Bounds.W, H: pic.Bounds.H}
	e := (got.W - from.W) / (hero.Bounds.W - from.W)
	at := func(a, b float32) float32 { return a + (b-a)*e }
	want := ui.Rect{X: at(from.X, 0), Y: at(from.Y, 0), W: got.W, H: at(from.H, hero.Bounds.H)}
	if e < 0.1 || e > 0.9 || abs32(got.X-want.X) > 1.5 || abs32(got.Y-want.Y) > 1.5 || abs32(got.H-want.H) > 1.5 {
		t.Errorf("scrolled on its way, from the first screen's corner it is at %+v, not %+v (%.2f of the way)", got, want, e)
	}
	_ = rp
	tt.Advance(time.Second)
	pic, _ = tt.AccessByRole(ui.RoleImage, "Shot 3")
	moved, _ = tt.Access("查看大图：Shot 3")
	if pic.Bounds != moved.Bounds {
		t.Errorf("it lands on the first screen: %+v, not %+v", pic.Bounds, moved.Bounds)
	}
}

// The first screen clicked opens its picture in the viewer, out of its
// place, which stays empty while it shows: 截图, its name and its place in
// the set under it, 上一张 and 下一张 at the sides. ← and → step through the
// work's pictures, its own first screen and its shots, and round, the shot
// that did not load showing as a missing picture, and the first screen
// follows; by the pointer the picture shown lets go where it is while the
// next comes in, from the keys the next is simply there. Esc closes it, the
// focus back on the first screen; closed by the pointer, the picture flies
// back into it.
func TestWorkShotsViewer(t *testing.T) {
	a, tt, _ := stageTester(t)
	v := &a.viewer
	b, _ := tt.AccessByRole(ui.RoleRadio, "Shot 1")
	tt.Move(center(b.Bounds))
	tt.Advance(time.Second)
	tt.ClickAt(center(b.Bounds))
	tt.Advance(time.Second)
	hero, ok := tt.Access("查看大图：Shot 1")
	if !ok {
		t.Fatal("the first screen does not show Shot 1")
	}
	at := func(x, y float32) color.RGBA { return tt.Image().RGBAAt(int(x), int(y)) }
	hx, hy := center(hero.Bounds)
	tt.Move(hx, hy)
	tt.Advance(time.Second)
	tt.ClickAt(hx, hy)
	if !v.open || !v.travel {
		t.Fatalf("clicked: open %v, travels %v", v.open, v.travel)
	}
	if _, ok := tt.AccessByRole(ui.RoleDialog, "截图"); !ok || !tt.Focused("上一张") {
		t.Errorf("a dialog called 截图, the focus on 上一张: %v, %v", ok, tt.Focused("上一张"))
	}
	tt.Advance(time.Second)
	shows := func(s ...string) bool {
		for _, s := range s {
			if _, ok := tt.Find(s); !ok {
				return false
			}
		}
		return true
	}
	if !shows("Shot 1", "2 / 8", "上一张", "下一张", "关闭") {
		t.Fatalf("the shot's name, 2 / 8 and the arrows: %q", tt.Texts())
	}
	if c := at(hx, hy); c.R > 120 {
		t.Errorf("its place on the first screen stays empty while it shows: %v", c)
	}
	big, ok := tt.AccessByRole(ui.RoleImage, "Shot 1")
	if !ok {
		t.Fatal("the shot does not show large")
	}
	px, py := center(big.Bounds)
	step := func(k ui.Key, want string) {
		t.Helper()
		tt.Key(0, k)
		tt.Advance(20 * time.Millisecond) // a step shows a frame later
		if !shows(want) {
			t.Fatalf("stepping to %s: %q", want, tt.Texts())
		}
	}
	step(ui.KeyRight, "3 / 8")
	if _, ok := tt.Access("图片没能载入：Shot 2"); !ok {
		t.Error("the shot that did not load shows as a missing picture")
	}
	step(ui.KeyLeft, "2 / 8")
	step(ui.KeyLeft, "1 / 8")
	if !shows("首屏") {
		t.Errorf("the work's own first screen is the first of the set: %q", tt.Texts())
	}
	step(ui.KeyLeft, "8 / 8")
	step(ui.KeyRight, "1 / 8")
	step(ui.KeyRight, "2 / 8")
	step(ui.KeyRight, "3 / 8")
	step(ui.KeyRight, "4 / 8")
	if c := at(px, py); c.B < 200 || c.R > 60 {
		t.Errorf("from the keys the next is simply there: %v", c)
	}
	// By the pointer: Shot 3 lets go while Shot 4 comes in.
	next, _ := tt.Access("下一张")
	tt.Move(center(next.Bounds))
	tt.Advance(time.Second)
	tt.ClickAt(center(next.Bounds))
	tt.Advance(16 * time.Millisecond)
	tt.Advance(40 * time.Millisecond)
	if c := at(px, py); !shows("5 / 8") || c.B < 40 || c.G < 40 {
		t.Errorf("by the pointer the two cross: %v, %q", c, tt.Texts())
	}
	tt.Advance(400 * time.Millisecond)
	if c := at(px, py); c.B > 60 || c.G < 150 {
		t.Errorf("crossed, Shot 4 alone: %v", c)
	}
	// Esc: the focus goes back to the first screen, which shows Shot 4 now.
	tt.Key(0, ui.KeyEscape)
	tt.Advance(16 * time.Millisecond)
	if v.open || !tt.Focused("查看大图：Shot 4") {
		t.Fatalf("Esc: open %v, the focus back on the first screen %v", v.open, tt.Focused("查看大图：Shot 4"))
	}
	if c := at(hx, hy); c.G < 150 || c.B > 80 {
		t.Errorf("closed, the first screen shows Shot 4: %v", c)
	}
	if acc, ok := tt.AccessByRole(ui.RoleRadio, "Shot 4"); !ok || !acc.Checked {
		t.Error("the strip does not check Shot 4")
	}
	// Enter opens it at once; ← goes back to Shot 3; closed by the pointer
	// it flies back into the first screen, which shows it.
	tt.Key(0, ui.KeyEnter)
	tt.Advance(16 * time.Millisecond)
	if !v.open || v.travel || !v.instant {
		t.Fatalf("Enter: open %v, travels %v, at once %v", v.open, v.travel, v.instant)
	}
	step(ui.KeyLeft, "4 / 8")
	tt.ClickAt(640, 830)
	if v.open || v.until.Sub(tt.Now()) != motion.CarryFor {
		t.Errorf("closed by the pointer, it flies back to the first screen: open %v, for %v", v.open, v.until.Sub(tt.Now()))
	}
	tt.Advance(time.Second)
	if !tt.Focused("查看大图：Shot 3") {
		t.Error("the focus is not back on the first screen")
	}
	if c := at(hx, hy); c.B < 200 || c.R > 60 {
		t.Errorf("the first screen shows Shot 3: %v", c)
	}
}

// workWith opens a work page whose body is html and whose work has fields
// (over workTesterWith's, and no recording), settled.
func workWith(t *testing.T, html string, fields map[string]any) (*App, *ui.Tester, *readerPage) {
	t.Helper()
	a, tt, rp := workTesterWith(t, ui.TesterOptions{}, func(_ *App, store *library.Store) map[string]any {
		kept, err := store.Content(lobehub)
		must(t, err)
		kept.HTML, kept.Document, kept.Headings = html, nil, nil
		must(t, store.SaveContent(*kept))
		out := map[string]any{"video": nil}
		maps.Copy(out, fields)
		return out
	})
	settle(tt)
	return a, tt, rp
}

// find is the box of the text s, which must show.
func find(t *testing.T, tt *ui.Tester, s string) ui.Rect {
	t.Helper()
	r, ok := tt.Find(s)
	if !ok {
		t.Fatalf("no %q in %q", s, tt.Texts())
	}
	return r
}

// The body sits under the work's last part, their margins
// collapsing: 24 under who made it and under the first screen (clear of the
// recording's line), nothing under the strip of shots (its 4px of padding),
// or the first block's own margin when larger; who made it sits 16 under the
// strip.
func TestWorkBodyGap(t *testing.T) {
	shot := []any{map[string]any{"name": "Shot 1", "image": nil}}
	by := map[string]any{"designer": "Someone", "site": "https://work.example/", "host": "work.example", "sections": shot}
	for _, k := range []struct {
		name, html string
		fields     map[string]any
		last       string // what the body sits under
		gap        float32
	}{
		{"who made it", "<p>Words of the work.</p>", by, "由 Someone 设计", 24},
		{"who made it, a heading first", "<h2>Heading</h2><p>Words of the work.</p>", by, "由 Someone 设计", 24}, // the head's room, not the heading's 2.8em
		{"the strip", "<p>Words of the work.</p>", map[string]any{"sections": shot}, "Test Work 的截图", 0},
		{"the first screen", "<p>Words of the work.</p>", map[string]any{}, "Test Work 的首屏", 24},
	} {
		t.Run(k.name, func(t *testing.T) {
			_, tt, _ := workWith(t, k.html, k.fields)
			last := find(t, tt, k.last)
			body, ok := tt.AccessByRole(ui.RoleArticle, "")
			if !ok {
				t.Fatal("no body")
			}
			if d := body.Bounds.Y - (last.Y + last.H); abs32(d-k.gap) > 0.5 {
				t.Errorf("the body sits %v under %s, not %v", d, k.last, k.gap)
			}
			if k.last == "由 Someone 设计" {
				if d := last.Y - (find(t, tt, "Test Work 的截图").Y + find(t, tt, "Test Work 的截图").H); abs32(d-16) > 0.5 {
					t.Errorf("who made it sits %v under the strip, not 16", d)
				}
			}
		})
	}
}

// The facts go before the body's first h2, else after
// its last block, their margins (40 above, none under) collapsing with the
// blocks' around them: 40 from the paragraph before them, a heading's 2.8em
// after them; the sign-off 48 under them.
func TestWorkFactsPlace(t *testing.T) {
	facts := map[string]any{"facts": []any{map[string]any{"label": "技术", "values": []any{"WebGL"}}}}
	box := func(t *testing.T, tt *ui.Tester) (top, bottom float32) {
		g, ok := tt.AccessByRole(ui.RoleGroup, "资料")
		if !ok {
			t.Fatalf("no 技术 in %q", tt.Texts())
		}
		return g.Bounds.Y, g.Bounds.Y + g.Bounds.H
	}
	t.Run("before the first h2", func(t *testing.T) {
		_, tt, _ := workWith(t, "<p>Intro.</p><h2>Section</h2><p>More.</p>", facts)
		top, bottom := box(t, tt)
		intro, section := find(t, tt, "Intro."), find(t, tt, "Section")
		if d := top - (intro.Y + intro.H); abs32(d-40) > 0.5 {
			t.Errorf("the facts sit %v under the paragraph before them, not 40", d)
		}
		if d := section.Y - bottom; abs32(d-2.8*17) > 0.5 {
			t.Errorf("the h2 sits %v under the facts, not its 2.8em", d)
		}
	})
	t.Run("after the last block", func(t *testing.T) {
		_, tt, _ := workWith(t, "<p>Intro.</p><p>More.</p>", facts)
		top, _ := box(t, tt)
		more := find(t, tt, "More.")
		if d := top - (more.Y + more.H); abs32(d-40) > 0.5 {
			t.Errorf("the facts sit %v under the last paragraph, not 40", d)
		}
	})
	t.Run("categories and tags alone show nothing", func(t *testing.T) {
		_, tt, _ := workWith(t, "<p>Intro.</p>", map[string]any{"facts": []any{map[string]any{"label": "类别", "values": []any{"Portfolio"}},
			map[string]any{"label": "标签", "values": []any{"UI design"}}}})
		for _, s := range []string{"类别", "Portfolio", "标签", "UI design"} {
			if _, ok := tt.Find(s); ok {
				t.Errorf("%q shows", s)
			}
		}
	})
}

// A shot that arrives late comes in to where it rests, 0.88 of its colour,
// never past it.
func TestWorkShotLateIn(t *testing.T) {
	_, tt, rp := shotsTester(t)
	first, ok := tt.Access("Shot 1")
	if !ok {
		t.Fatal("the first shot is not a button")
	}
	x, y := int(first.Bounds.X+first.Bounds.W/2), int(first.Bounds.Y+first.Bounds.W*10/16/2)
	red := func() int { return int(tt.Image().RGBAAt(x, y).R) }
	rest := red()
	if rp.lateAt == nil {
		rp.lateAt = map[reading.Part]time.Time{}
	}
	rp.lateAt[0] = time.Time{} // it came late: it comes in from the next frame
	tt.Frame()
	most := 0
	for range 30 {
		tt.Advance(16 * time.Millisecond)
		most = max(most, red())
	}
	if most > rest+2 {
		t.Errorf("coming in, the shot shows at %d, past where it rests (%d)", most, rest)
	}
	if got := red(); got > rest+2 || got < rest-2 {
		t.Errorf("it came in to %d, not where it rests (%d)", got, rest)
	}
}

// How a work's pictures show in its 16:10 frame: a website's screenshots as wide as its first fill it from the top; its
// sections' strips and a phone's screen show whole, not blown up and cut; another gallery's square mark or poster
// shows whole; a picture of about the frame's shape fills it; a whole page of any gallery fills it from the top.
func TestWorkFit(t *testing.T) {
	for _, c := range []struct {
		name   string
		pw, ph int
		pages  bool
		want   ui.Fit
	}{
		{"a page's first screen", 1400, 875, true, ui.Cover},
		{"a section taller than the frame", 1400, 1234, true, ui.Cover},
		{"a section's strip", 1400, 150, true, ui.Contain},
		{"a phone's screen", 700, 1515, true, ui.Contain},
		{"a recording a little wider", 1920, 1080, false, ui.Cover},
		{"a square mark", 1200, 1200, false, ui.Contain},
		{"an upright poster", 1000, 1400, false, ui.Contain},
		{"a whole page of another gallery", 1400, 9000, false, ui.Cover},
	} {
		if got, _ := workFit(c.pw, c.ph, 1400, 1.6, c.pages); got != c.want {
			t.Errorf("%s (%d×%d): %v, want %v", c.name, c.pw, c.ph, got, c.want)
		}
	}
	// A whole page's colours and card take its top screen; a picture short of a whole page stays as it is.
	if b := pageTop(image.NewRGBA(image.Rect(0, 0, 160, 1010))).Bounds(); b != image.Rect(0, 0, 160, 100) {
		t.Errorf("a whole page's top screen: %v", b)
	}
	if b := pageTop(image.NewRGBA(image.Rect(0, 0, 160, 400))).Bounds(); b != image.Rect(0, 0, 160, 400) {
		t.Errorf("a tall picture short of a page: %v", b)
	}
}

// A picture shown whole is grounded in its own edges' colours: one colour along an edge, a page's ground, is kept; a
// photograph's busy edge is not.
func TestEdgesOf(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 200, 40))
	for y := range 40 {
		for x := range 200 {
			c := color.NRGBA{0x1A, 0x16, 0x14, 255} // dark above
			if y >= 20 {
				c = color.NRGBA{0xF5, 0xF6, 0xF1, 255} // light below
			}
			if x == 0 {
				c = color.NRGBA{uint8(y * 6), uint8(255 - y*6), uint8(y * 3), 255} // a busy left edge
			}
			img.SetNRGBA(x, y, c)
		}
	}
	sides := edgesOf(img)
	if sides[0] != (ui.Color{R: 0x1A, G: 0x16, B: 0x14, A: 255}) || sides[2] != (ui.Color{R: 0xF5, G: 0xF6, B: 0xF1, A: 255}) {
		t.Errorf("top %v, bottom %v", sides[0], sides[2])
	}
	if sides[3].A != 0 {
		t.Errorf("a busy left edge kept as %v", sides[3])
	}
}
