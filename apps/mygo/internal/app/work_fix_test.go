package app

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"golang.org/x/image/font/gofont/goregular"

	"trie/internal/library"
	"trie/internal/locales"
	"trie/internal/reader"
)

// solidPNG is a picture of w×h in c, as a data URL.
func solidPNG(t *testing.T, w, h int, c color.RGBA) string {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for p := 0; p < len(img.Pix); p += 4 {
		img.Pix[p], img.Pix[p+1], img.Pix[p+2], img.Pix[p+3] = c.R, c.G, c.B, c.A
	}
	var b bytes.Buffer
	must(t, png.Encode(&b, img))
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(b.Bytes())
}

// mp4 is clip as a work's recording.
func mp4(clip []byte) string {
	return "data:video/mp4;base64," + base64.StdEncoding.EncodeToString(clip)
}

// wholePictures is how many of the app's work pictures are decoded whole.
func wholePictures(a *App) (n int) {
	for _, t := range a.thumbs {
		if t.img != nil {
			n++
		}
	}
	return n
}

// The strip shows small copies of a work's pictures, the first screen the one it shows whole; the index of a work read
// page by page reads its pages' sizes, the page shown alone decoded whole; and once the work's page is left, none of
// its pictures stays whole.
func TestWorkPicturesWholeOnlyAsTheyShow(t *testing.T) {
	t.Run("the strip", func(t *testing.T) {
		a, _, rp := stageTester(t)
		for s := 1; s <= len(rp.work.Sections); s++ {
			p := a.thumbs["work:"+stageKey(rp, s)]
			if p == nil {
				continue // the shot that did not load
			}
			if p.small == nil || p.img != nil {
				t.Errorf("shot %d: small copy %v, whole %v, want the small copy alone", s, p.small != nil, p.img != nil)
			} else if w, _ := p.small.Size(); w > smallW {
				t.Errorf("shot %d's copy is %d wide", s, w)
			}
		}
		if n := wholePictures(a); n != 1 {
			t.Errorf("%d pictures decoded whole, want the first screen's", n)
		}
	})
	t.Run("pages", func(t *testing.T) {
		var sections []any
		for i := range 4 {
			sections = append(sections, map[string]any{"name": fmt.Sprintf("Page %d", i+1), "image": solidPNG(t, 160, 1010, color.RGBA{uint8(120 + 20*i), 90, 90, 255})})
		}
		a, tt, rp := workWith(t, "<p>Work notes.</p>", map[string]any{"poster": solidPNG(t, 160, 1010, color.RGBA{90, 90, 90, 255}), "sections": sections})
		for i := range 4 {
			if acc, ok := tt.AccessByRole(ui.RoleRadio, fmt.Sprintf("Page %d", i+1)); !ok || acc.Disabled {
				t.Errorf("page %d is not in the index to pick: %v %+v", i+1, ok, acc)
			}
		}
		if n := wholePictures(a); n != 1 {
			t.Errorf("%d pages decoded whole, want the one shown", n)
		}
		// The viewer walks through all of them, each decoded whole as it shows.
		tt.ClickAt(rp.pageBox.X+rp.pageBox.W/2, max(rp.pageBox.Y, 0)+100)
		tt.Advance(time.Second)
		if !a.viewer.open {
			t.Fatal("the viewer did not open")
		}
		for range 4 {
			tt.Key(0, ui.KeyRight)
			tt.Advance(200 * time.Millisecond)
		}
		if n := wholePictures(a); n < 2 {
			t.Fatalf("stepped through, %d pages decoded whole", n)
		}
		tt.Key(0, ui.KeyEscape)
		tt.Advance(time.Second)
		a.Press("back")
		settle(tt)
		if a.page.kind == "reader" {
			t.Fatalf("still on %v", a.page)
		}
		if n := wholePictures(a); n != 0 {
			t.Errorf("the work's page left, %d of its pictures stay whole", n)
		}
	})
}

// Of the open work, the pictures decoded whole that no longer show stay within keepWork, those shown last; a work's
// that is not open lets go of them, and the pictures of a reader let go go with it.
func TestKeepWorkPictures(t *testing.T) {
	now := time.Now()
	bmp := ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 1, 1)))
	a := &App{page: page{"reader", "open"}, frameAt: now, thumbs: map[string]*thumb{},
		readers: map[string]*readerPage{"open": {id: "open"}, "other": {id: "other"}}}
	pic := func(key, of string, ago time.Duration) *thumb {
		p := &thumb{img: bmp, of: of, size: [2]int{1000, 10000}, used: now.Add(-ago)} // a page of 10M pixels
		a.thumbs[key] = p
		return p
	}
	shown, last, before, longAgo := pic("work:open:0", "open", 0), pic("work:open:1", "open", time.Second),
		pic("work:open:2", "open", 2*time.Second), pic("work:open:3", "open", 3*time.Second)
	other := pic("work:other:0", "other", time.Second)
	pic("work:gone:0", "gone", 0)
	a.keepWorkPictures()
	if shown.img == nil || last.img == nil || before.img == nil || longAgo.img != nil || other.img != nil {
		t.Errorf("kept whole: shown %v, shown last %v, before %v, longest ago %v, another work's %v; want the three shown last",
			shown.img != nil, last.img != nil, before.img != nil, longAgo.img != nil, other.img != nil)
	}
	if _, ok := a.thumbs["work:gone:0"]; ok {
		t.Error("the picture of a reader let go stays")
	}
	if longAgo.size != [2]int{1000, 10000} || other.of != "other" {
		t.Error("a picture let go forgets its size")
	}
}

// The window closed, what plays lets go: the film shown large and its sound, the films of the body and the relay
// they stream through, the work's recording, and a recording on its way to opening is dropped as it comes.
func TestWindowClosedLetsGo(t *testing.T) {
	t.Run("films", func(t *testing.T) {
		a, tt, _ := filmTester(t, ui.TesterOptions{}, false)
		until(t, tt, "the film does not open", func() bool { f := a.films.films[filmSrc]; return f != nil && f.player != nil })
		must(t, tt.Click(locales.ReaderViewLargerAlt("Reel")))
		until(t, tt, "the film does not open large", func() bool { return a.films.large.player != nil })
		body, large := a.films.films[filmSrc].player, a.films.large.player
		a.WindowClosed()
		if body.Playing() || large.Playing() || a.films.films[filmSrc].player != nil || a.films.large.player != nil || a.films.relay != nil {
			t.Errorf("closed: the body's film plays %v, the large one %v, the relay is there %v", body.Playing(), large.Playing(), a.films.relay != nil)
		}
	})
	t.Run("recordings", func(t *testing.T) {
		a, tt, rp := workTester(t, ui.TesterOptions{}, h264(t))
		until(t, tt, "the recording does not open", func() bool { return rp.rec.player != nil })
		p := rp.rec.player
		a.WindowClosed()
		if p.Playing() || rp.rec.player != nil {
			t.Errorf("closed, the recording plays on: %v", p.Playing())
		}
		a.openRecording(rp, *rp.work.Video, 64, 40, false)
		a.WindowClosed()
		for len(a.waiting) > 0 { // the opening comes, without a frame of the window
			fns := a.waiting
			a.waiting = nil
			for _, fn := range fns {
				fn()
			}
		}
		if rp.rec.player != nil || rp.rec.opening {
			t.Error("an opening on its way as the window closed plays")
		}
	})
}

// Stepped to another page in the viewer, a work read page by page changes as a pick from its strip changes it: the
// page left keeps how far down it was read, the one stepped to shows from its top, and picked from the strip again,
// the first comes back where it was left.
func TestWorkViewerKeepsPagePlaces(t *testing.T) {
	a, tt, rp := workWith(t, "<p>Work notes.</p>", map[string]any{"poster": solidPNG(t, 160, 1500, color.RGBA{90, 90, 90, 255}),
		"sections": []any{map[string]any{"name": "Short", "image": solidPNG(t, 160, 480, color.RGBA{150, 150, 150, 255})}}})
	rp.r.Scroll.Y += 3000
	settle(tt)
	read := func() float32 { return rp.pageIndex.Y + rp.pageIndex.H - rp.pageBox.Y }
	before := read()
	if before < 2000 {
		t.Fatalf("not read far into the home page: %v", before)
	}
	tt.ClickAt(rp.pageBox.X+rp.pageBox.W/2, 400)
	tt.Advance(time.Second)
	if !a.viewer.open {
		t.Fatal("the viewer did not open")
	}
	tt.Key(0, ui.KeyRight)
	tt.Advance(time.Second)
	tt.Key(0, ui.KeyEscape)
	tt.Advance(time.Second)
	if got := read(); rp.show != 1 || abs32(got) > 1 {
		t.Fatalf("stepped to Short, the reader shows %d, read %v into it; want Short from its top", rp.show, got)
	}
	tt.ClickAt(pageNameAt(t, tt, "首页"))
	tt.Advance(time.Second)
	if after := read(); abs32(before-after) > 1 {
		t.Errorf("the home page was left %v down, and comes back %v down", before, after)
	}
}

// A recording that comes late, the viewer showing a shot of a work with no first screen of its own yet, leaves the
// viewer on that shot and the first screen with it, though the shot's place in the set moves on.
func TestWorkViewerHoldsItsPicture(t *testing.T) {
	a, tt, rp := stageTester(t)
	t.Cleanup(rp.rec.close)
	rp.work.Poster = nil
	tt.Frame()
	tt.Advance(time.Second)
	must(t, tt.Click(locales.ReaderViewLargerAlt("Shot 1")))
	tt.Advance(time.Second)
	if !a.viewer.open || a.viewer.pic.Caption != "Shot 1" || !tt.HasText("1 / 7") {
		t.Fatalf("not open on Shot 1, 1 / 7: open %v, %q", a.viewer.open, a.viewer.pic.Caption)
	}
	video := mp4(h264(t)) // as workLate puts it in place
	rp.work.Video = &video
	tt.Frame()
	tt.Advance(20 * time.Millisecond)
	if a.viewer.pic.Caption != "Shot 1" || rp.show != 1 || !tt.HasText("2 / 8") {
		t.Fatalf("the recording came: the viewer shows %q, the first screen %d, 2 / 8 %v", a.viewer.pic.Caption, rp.show, tt.HasText("2 / 8"))
	}
}

// A work read anew with another recording plays the one it has now, upright as it shows (a film stored on its side): a
// recording that did not play before is tried, and the player of the one before lets go.
func TestWorkRecordingFollowsWork(t *testing.T) {
	var store *library.Store
	a, tt, rp := workTesterWith(t, ui.TesterOptions{}, func(_ *App, s *library.Store) map[string]any {
		store = s
		return map[string]any{"video": mp4([]byte("\x00\x00\x00\x18ftypmp42 and no more"))}
	})
	t.Cleanup(rp.rec.close)
	until(t, tt, "the broken recording is not given up", func() bool { return rp.rec.failed })
	mend := func(clip []byte) {
		t.Helper()
		kept, err := store.Content(lobehub)
		must(t, err)
		var fields map[string]any
		must(t, json.Unmarshal(kept.Work, &fields))
		fields["video"] = mp4(clip)
		kept.Work, err = json.Marshal(fields)
		must(t, err)
		must(t, store.SaveContent(*kept))
		a.mended(lobehub)
	}
	turned, err := os.ReadFile("../video/testdata/turned.mp4")
	must(t, err)
	mend(turned)
	until(t, tt, "the recording read anew does not play", func() bool { return rp.rec.player != nil })
	if w, h := rp.rec.dec.Size(); w != 48 || h != 64 {
		t.Errorf("the recording stored on its side plays %d×%d, not upright", w, h)
	}
	old := rp.rec.player
	mend(h264(t))
	until(t, tt, "the other recording does not play", func() bool { return rp.rec.player != nil && rp.rec.player != old })
	if old.Playing() {
		t.Error("the recording before plays on")
	}
}

// Scrolled away above the reader's view, the recording holds where it was; back in view, the same player plays on
// from there.
func TestWorkRecordingHoldsOutOfView(t *testing.T) {
	_, tt, rp := workTester(t, ui.TesterOptions{}, h264(t))
	t.Cleanup(rp.rec.close)
	until(t, tt, "the recording does not open", func() bool { return rp.rec.player != nil })
	settle(tt)
	tt.Scroll(700, 760, 0, 2000)
	settle(tt)
	if rp.stageBox.Y+rp.stageBox.H > 0 {
		t.Fatalf("the first screen is still in view: %+v", rp.stageBox)
	}
	p := rp.rec.player
	held := p.Position()
	for range 8 {
		tt.Advance(21 * time.Millisecond)
		time.Sleep(10 * time.Millisecond)
	}
	if got := p.Position(); got != held {
		t.Fatalf("out of view, the recording moves on from %v to %v", held, got)
	}
	tt.Scroll(700, 300, 0, -2000)
	until(t, tt, "back in view, the recording does not play on", func() bool { return p.Playing() && p.Position() != held })
	if rp.rec.player != p {
		t.Error("back in view, the recording started over")
	}
}

// The films of bodies and the viewer's share three places: four films showing together open three, which keep their
// places frame after frame, the fourth on its poster; the viewer's takes the place of the body's wanted longest ago,
// and while it is open no body's opens in its place.
func TestFilmsShareThreePlaces(t *testing.T) {
	a := &App{}
	clip := moving(t)
	var players []*ui.VideoPlayer
	a.films.open = func(string) (*ui.VideoPlayer, error) {
		d, err := ui.NewGIFDecoder(clip)
		if err != nil {
			return nil, err
		}
		p, err := ui.NewVideoPlayer(d)
		if err == nil {
			players = append(players, p)
		}
		return p, err
	}
	t.Cleanup(a.WindowClosed)
	start := time.Now()
	frame := func(at time.Duration) {
		a.frameAt = start.Add(at)
		for i := range 4 {
			a.film(fmt.Sprintf("https://gallery.example/%d.mp4", i), 160, 90, true)
		}
	}
	for i := range 5 {
		frame(time.Duration(i) * 16 * time.Millisecond)
	}
	if len(players) != openFilms {
		t.Fatalf("four films showing together opened %d times over five frames, want three once each", len(players))
	}
	pic := reader.NewPic(1, ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 20, 20))), "Reel", "")
	pic.Film = "https://gallery.example/large.mp4"
	tt := ui.NewTester(func(c *ui.Context) { a.filmLarge(c, "large", pic, ui.Rect{}).Size(100, 100) }, 300, 300)
	tt.Frame()
	playing := func() (n int) {
		for _, p := range players {
			if p.Playing() {
				n++
			}
		}
		return n
	}
	if a.films.large.player == nil || playing() > openFilms {
		t.Fatalf("opened large: %v, %d playing", a.films.large.player != nil, playing())
	}
	n := len(players)
	frame(time.Second)
	frame(time.Second + 16*time.Millisecond)
	if len(players) != n || playing() > openFilms {
		t.Errorf("with the viewer's film open, the bodies' opened %d more, %d playing", len(players)-n, playing())
	}
}

// The viewer closed on the work's own first screen, stepped to from a shot, the focus is back on it, the recording's
// control now.
func TestWorkStageFocusComesBack(t *testing.T) {
	a, tt, rp := stageTester(t)
	t.Cleanup(rp.rec.close)
	a.Reduce = true
	video := mp4(h264(t))
	rp.work.Video = &video
	tt.Frame()
	tt.Advance(time.Second)
	must(t, tt.Click("Shot 1"))
	tt.Advance(time.Second)
	must(t, tt.Click(locales.ReaderViewLargerAlt("Shot 1")))
	tt.Advance(time.Second)
	tt.Key(0, ui.KeyLeft)
	tt.Advance(100 * time.Millisecond)
	tt.Key(0, ui.KeyEscape)
	tt.Advance(time.Second)
	if label := locales.WorkPlayRecording(rp.work.Name); a.viewer.open || rp.show != 0 || !tt.Focused(label) {
		t.Fatalf("closed %v, the first screen shows %d, the focus on %q %v", !a.viewer.open, rp.show, label, tt.Focused(label))
	}
}

// The desktop asking for less motion as the recording plays, the recording lets go and waits to be asked; asked, it
// plays; less motion off again, it plays on its own.
func TestWorkRecordingFollowsReduceMotion(t *testing.T) {
	_, tt, rp := workTester(t, ui.TesterOptions{}, h264(t))
	t.Cleanup(rp.rec.close)
	until(t, tt, "the recording does not open", func() bool { return rp.rec.player != nil })
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	settle(tt)
	if rp.rec.player != nil || rp.rec.still != nil || rp.rec.opening {
		t.Fatal("under less motion the recording plays on as it did")
	}
	must(t, tt.Click(locales.WorkPlayRecording(rp.work.Name)))
	seen := map[color.RGBA]bool{}
	for range 14 {
		tt.Advance(30 * time.Millisecond)
		time.Sleep(15 * time.Millisecond)
		tt.Frame()
		seen[heroAt(t, tt)] = true
	}
	if len(seen) < 2 {
		t.Fatalf("asked under less motion, the recording does not play: %v", seen)
	}
	tt.SetPreferences(ui.Preferences{})
	until(t, tt, "less motion off, the recording does not play on its own", func() bool { return rp.rec.player != nil && rp.rec.still == nil })
}

// Under less motion, a recording whose file opens but gives no frame falls back to the first screen once asked: no
// control over it, and nothing waiting for frames.
func TestWorkRecordingStillBroken(t *testing.T) {
	_, tt, rp := workTester(t, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}}, h264(t)[:1000])
	t.Cleanup(rp.rec.close)
	must(t, tt.Click(locales.WorkPlayRecording(rp.work.Name)))
	until(t, tt, "the recording that gives no frame is not given up", func() bool { return rp.rec.failed })
	settle(tt)
	if rp.rec.still != nil || rp.rec.player != nil {
		t.Error("it waits for frames on")
	}
	if _, ok := tt.Access(locales.WorkPlayRecording(rp.work.Name)); ok {
		t.Error("a recording that does not play still offers to")
	}
	if _, ok := tt.Access(locales.ReaderViewLargerAlt(locales.WorkHomepageShot())); !ok {
		t.Error("the first screen does not stand alone")
	}
}

// Two works of one name whose first screens are as long, one red, one blue, each have their own colours.
func TestWorkPaletteByPicture(t *testing.T) {
	red, blue := solidPNG(t, 24, 24, color.RGBA{241, 21, 52, 255}), solidPNG(t, 24, 24, color.RGBA{52, 21, 241, 255})
	if len(red) != len(blue) || red == blue {
		t.Fatalf("the pictures are %d and %d long", len(red), len(blue))
	}
	a := &App{opt: Options{Sync: true, Post: func(f func()) { f() }}}
	c1, c2 := a.workColours(&library.GalleryWork{Name: "Studio", Poster: &red}), a.workColours(&library.GalleryWork{Name: "Studio", Poster: &blue})
	if len(c1) != 1 || len(c2) != 1 || c1[0].hex != "#F11534" || c2[0].hex != "#3415F1" {
		t.Errorf("a red and a blue first screen give %v and %v", c1, c2)
	}
}

// A typeface kept broken, written as nothing, is not taken as kept: it goes, to be asked for afresh.
func TestFaceKeptBrokenGoes(t *testing.T) {
	dir := t.TempDir()
	a := &App{opt: Options{DataDir: dir, Thumbs: func(string, int) (*ui.Bitmap, error) { return nil, errOffline }}}
	file := filepath.Join(dir, "faces", faceSlug("review broken")+".ttf")
	must(t, os.MkdirAll(filepath.Dir(file), 0o755))
	must(t, os.WriteFile(file, nil, 0o644))
	if f := a.faceOf("Review Broken"); f.family != "" {
		t.Errorf("an empty file is set as %q", f.family)
	}
	if _, err := os.Stat(file); err == nil {
		t.Error("the empty file stays, kept as the face")
	}
}

// Names apart only in their spaces and signs keep faces of their own: a face kept for one is not another's.
func TestFaceNamesKeepTheirOwn(t *testing.T) {
	dir := t.TempDir()
	a := &App{opt: Options{DataDir: dir, Thumbs: func(string, int) (*ui.Bitmap, error) { return nil, errOffline }}}
	if faceSlug("review font") == faceSlug("review-font") {
		t.Fatal("two names share a file")
	}
	file := filepath.Join(dir, "faces", faceSlug("review font")+".ttf")
	must(t, os.MkdirAll(filepath.Dir(file), 0o755))
	must(t, os.WriteFile(file, goregular.TTF, 0o644))
	if one, other := a.faceOf("Review Font"), a.faceOf("Review-Font"); one.family == "" || other.family != "" {
		t.Errorf("only Review Font's face is kept; set in %q and %q", one.family, other.family)
	}
}

// A whole page one pixel wide, its first screen a pixel tall, keeps its colours.
func TestWorkOnePixelPageColours(t *testing.T) {
	red := solidPNG(t, 1, 3, color.RGBA{255, 0, 0, 255})
	a := &App{opt: Options{Sync: true, Post: func(f func()) { f() }}}
	if got := a.workColours(&library.GalleryWork{Name: "Narrow", Poster: &red}); len(got) != 1 || got[0].hex != "#FF0000" {
		t.Errorf("a red page one pixel wide gives %v", got)
	}
	if b := pageTop(image.NewRGBA(image.Rect(0, 0, 1, 3))).Bounds(); b.Dx() != 1 || b.Dy() != 1 {
		t.Errorf("its first screen is %v", b)
	}
}
