package app

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"trie/internal/library"
	"trie/internal/locales"
	"trie/internal/reading"
)

// Reached from the keys, a page of the strip shows the focus ring round its picture at rest, and round its name's pill
// held at the top, its picture gone up under the bar. Under less motion the selected ground is under the page picked at
// once. SHOTS=dir keeps the frames.
func TestWorkStripKeysAndLessMotion(t *testing.T) {
	a, tt, rp := workWith(t, "<p>Work notes.</p>", map[string]any{"poster": solidPNG(t, 160, 1010, color.RGBA{90, 90, 90, 255}),
		"sections": []any{map[string]any{"name": "Showcase", "image": solidPNG(t, 160, 1010, color.RGBA{200, 200, 200, 255})},
			map[string]any{"name": "Blog", "image": solidPNG(t, 160, 1010, color.RGBA{150, 150, 150, 255})}}})
	tt.SetWindowActive(true)
	th := (a.column() - 32) / 5 * 10 / 16
	keep := func(name string) {
		if dir := os.Getenv("SHOTS"); dir != "" {
			savePNG(t, filepath.Join(dir, name), tt.Image())
		}
	}
	accent := func(x, y float32) bool {
		c := tt.Image().RGBAAt(int(x), int(y))
		return c.R > 200 && c.G > 150 && c.G < 200 && c.B < 130
	}
	tab := func() ui.Rect {
		t.Helper()
		for range 40 {
			if r, ok := tt.AccessByRole(ui.RoleRadio, "Showcase"); ok && r.Focused {
				return r.Bounds
			}
			tt.Key(0, ui.KeyTab)
			tt.Advance(300 * time.Millisecond)
		}
		t.Fatal("Showcase never takes the focus from the keys")
		return ui.Rect{}
	}
	// At rest, round its picture.
	r := tab()
	tt.Advance(time.Second)
	keep("strip-keys-rest.png")
	if !accent(r.X-1, r.Y+th/2) {
		t.Errorf("at rest the focus ring is not round the picture: %v", tt.Image().RGBAAt(int(r.X-1), int(r.Y+th/2)))
	}
	// Held at the top, round the name's pill.
	rp.r.Scroll.Y += 1500
	tt.Frame()
	settle(tt)
	r = tab()
	tt.Advance(time.Second)
	keep("strip-keys-held.png")
	if !accent(r.X+12, r.Y+th+6-1) {
		t.Errorf("held, the focus ring is not round the name's pill: %v", tt.Image().RGBAAt(int(r.X+12), int(r.Y+th+5)))
	}
	if accent(r.X+r.W/2, r.Y+th-10) {
		t.Error("held, the picture gone up under the bar still shows its ring")
	}
	// Under less motion the bar fades where it is, and the strip held at its foot goes up as it fades; picked by the
	// pointer, the selected ground is under the page picked at once.
	a.Reduce = true
	rp.r.Scroll.Y += 400
	tt.Frame()
	settle(tt)
	if r, _ := tt.AccessByRole(ui.RoleRadio, "Blog"); rp.barOp > 0 || r.Bounds.Y+th+6 > 8 {
		t.Errorf("under less motion, the bar faded to %v, the names stand at %v, want at the top", rp.barOp, r.Bounds.Y+th+6)
	}
	tt.ClickAt(pageNameAt(t, tt, "Blog"))
	tt.Advance(16 * time.Millisecond)
	bx, by := pageNameAt(t, tt, "Blog")
	hx, hy := pageNameAt(t, tt, "首页")
	if g := tt.Image().RGBAAt(int(bx-12), int(by)).R; g < 30 || g > 38 {
		t.Errorf("under less motion the selected ground is not under Blog at once: %d", g)
	}
	if g := tt.Image().RGBAAt(int(hx-12), int(hy)).R; g > 24 {
		t.Errorf("under less motion the selected ground stays under 首页: %d", g)
	}
	keep("strip-less-motion.png")
}

// Read page by page, a work's shot that is a recording is none of its pages: its strip and the viewer leave it out,
// the viewer counting and walking through the pages alone.
func TestWorkPagesLeaveRecordingsOut(t *testing.T) {
	a, tt, rp := workWith(t, "<p>Work notes.</p>", map[string]any{
		"poster": solidPNG(t, 160, 1010, color.RGBA{90, 90, 90, 255}),
		"sections": []any{
			map[string]any{"name": "Full website video recording", "image": solidPNG(t, 160, 90, color.RGBA{200, 60, 60, 255}),
				"film": "https://gallery.example/recording.mp4"},
			map[string]any{"name": "Work", "image": solidPNG(t, 160, 1010, color.RGBA{150, 150, 150, 255})},
		}})
	if !a.pageWork(rp) {
		t.Fatal("not read page by page")
	}
	if _, ok := tt.AccessByRole(ui.RoleRadio, "Full website video recording"); ok {
		t.Error("the recording stands among the pages")
	}
	if _, ok := tt.AccessByRole(ui.RoleRadio, "Work"); !ok {
		t.Fatalf("no Work in the strip: %q", tt.Texts())
	}
	tt.ClickAt(rp.pageBox.X+rp.pageBox.W/2, max(rp.pageBox.Y, 0)+100)
	tt.Advance(time.Second)
	if !a.viewer.open {
		t.Fatal("the viewer did not open")
	}
	if _, ok := tt.Find("1 / 2"); !ok {
		t.Errorf("the viewer does not count the two pages: %q", tt.Texts())
	}
	for _, want := range []int{2, 0} {
		tt.Key(0, ui.KeyRight)
		tt.Advance(time.Second)
		if rp.show != want {
			t.Errorf("stepped on to %d, want %d", rp.show, want)
		}
	}
}

// A strip holding more than its width goes on by four pictures from the arrow in the margin past its end, level with its
// pictures, which shows as the pointer comes on the strip, and back by four from the arrow before its start.
func TestWorkStripArrows(t *testing.T) {
	var sections []any
	for i := range 8 {
		sections = append(sections, map[string]any{"name": fmt.Sprintf("Page %d", i+1),
			"image": solidPNG(t, 160, 1010, color.RGBA{uint8(100 + 10*i), 90, 90, 255})})
	}
	a, tt, rp := workWith(t, "<p>Work notes.</p>", map[string]any{"poster": solidPNG(t, 160, 1010, color.RGBA{90, 90, 90, 255}),
		"sections": sections})
	if rp.shots.MaxX <= 0 {
		t.Fatalf("nine pages fit the strip: %v", rp.shots.MaxX)
	}
	tw := (a.column() - 32) / 5
	th := tw * 10 / 16
	box := rp.pageIndex
	tt.Move(box.X+box.W/2, box.Y+th/2)
	tt.Advance(time.Second)
	tt.ClickAt(box.X+box.W+20, box.Y+th/2)
	tt.Advance(2 * time.Second)
	if want := 4 * (tw + 8); abs32(rp.shots.X-want) > 1 {
		t.Errorf("the arrow went on to %v, want %v", rp.shots.X, want)
	}
	tt.Move(box.X+box.W/2, box.Y+th/2)
	tt.Advance(time.Second)
	tt.ClickAt(box.X-20, box.Y+th/2)
	tt.Advance(2 * time.Second)
	if rp.shots.X > 1 {
		t.Errorf("the arrow back went to %v, want the start", rp.shots.X)
	}
}

// longPNG is a whole page, 80×500, as a data URL.
func longPNG(t *testing.T) string {
	t.Helper()
	return solidPNG(t, 80, 500, color.RGBA{100, 100, 100, 255})
}

// A work whose first picture is a recording is read page by page when its first page is a whole page, the recording
// left out; recordings alone are no pages, and the work shows as any other.
func TestWorkPagesRecordingFirst(t *testing.T) {
	film := "https://gallery.example/recording.mp4"
	a, _, rp := workWith(t, "<p>Work notes.</p>", map[string]any{"poster": nil, "sections": []any{
		map[string]any{"name": "Recording", "image": solidPNG(t, 80, 50, color.RGBA{100, 100, 100, 255}), "film": film},
		map[string]any{"name": "Page", "image": longPNG(t)},
		map[string]any{"name": "Another page", "image": longPNG(t)},
	}})
	if got := a.stageList(rp); !a.pageWork(rp) || !slices.Equal(got, []int{2, 3}) || rp.pageShown != 2 {
		t.Errorf("a recording first: read page by page %v, pages %v, showing %d", a.pageWork(rp), got, rp.pageShown)
	}
	a, _, rp = workWith(t, "<p>Work notes.</p>", map[string]any{"poster": nil, "sections": []any{
		map[string]any{"name": "Recording", "image": longPNG(t), "film": film},
	}})
	if a.pageWork(rp) {
		t.Error("a recording alone is read page by page")
	}
}

// pagesOf is a work of n whole pages, its own first screen first.
func pagesOf(t *testing.T, n int) map[string]any {
	t.Helper()
	var sections []any
	for i := 1; i < n; i++ {
		sections = append(sections, map[string]any{"name": fmt.Sprintf("Page %02d", i), "image": longPNG(t)})
	}
	return map[string]any{"poster": longPNG(t), "sections": sections}
}

// Held at the top, a name's pill alone takes the pointer, not the rest of its picture's width; the arrow past the
// strip's end, in the window's drag strip, goes on by four pictures rather than drag the window.
func TestWorkStripHeldTakesItsPills(t *testing.T) {
	a, tt, rp := workWith(t, "<p>Work notes.</p>", pagesOf(t, 15))
	rp.r.Scroll.Y = 1000
	settle(tt)
	th := (a.column() - 32) / 5 * 10 / 16
	r, ok := tt.AccessByRole(ui.RoleRadio, "Page 01")
	if !ok || rp.barOp != 0 {
		t.Fatalf("the strip is not held with the bar away: %v %v", ok, rp.barOp)
	}
	tt.ClickAt(r.Bounds.X+r.Bounds.W-3, r.Bounds.Y+th+18)
	settle(tt)
	if rp.pageShown != 0 {
		t.Errorf("the room right of Page 01's pill picked page %d", rp.pageShown)
	}
	box := rp.pageIndex
	y := box.Y + th + 18
	// Away from the strip, its arrows are hidden, and leave the drag strip as it is.
	tt.Move(box.X+box.W/2, 300)
	settle(tt)
	for _, h := range a.noDrag {
		if x := box.X + box.W + 20; x >= h.X && x < h.X+h.W && y >= h.Y && y < h.Y+h.H {
			t.Errorf("the hidden arrow at %v, %v is kept from the drag strip: %+v", x, y, h)
		}
	}
	tt.Move(box.X+box.W/2, y)
	tt.Advance(time.Second)
	tt.ClickAt(box.X+box.W+20, y)
	settle(tt)
	if want := 4 * ((a.column()-32)/5 + 8); y >= 38 || abs32(rp.shots.X-want) > 1 {
		t.Errorf("held at %v, the arrow went on to %v, want %v", y, rp.shots.X, want)
	}
}

// Stepped to a page past the strip's width in the viewer, the strip brings it into view.
func TestWorkStripFollowsTheViewer(t *testing.T) {
	a, tt, rp := workWith(t, "<p>Work notes.</p>", pagesOf(t, 15))
	tt.ClickAt(rp.pageBox.X+rp.pageBox.W/2, max(rp.pageBox.Y, 0)+100)
	settle(tt)
	if !a.viewer.open {
		t.Fatal("the viewer did not open")
	}
	for range 6 {
		tt.Key(0, ui.KeyRight)
		tt.Advance(30 * time.Millisecond)
	}
	tt.Key(0, ui.KeyEscape)
	settle(tt)
	r, ok := tt.AccessByRole(ui.RoleRadio, "Page 06")
	if box := rp.pageIndex; rp.pageShown != 6 || !ok || r.Bounds.X < box.X || r.Bounds.X+r.Bounds.W > box.X+box.W+1 {
		t.Errorf("page %d shown, Page 06 at %+v, the strip %+v", rp.pageShown, r.Bounds, box)
	}
}

// A page wanted whole while its small copy is on its way comes whole from that same decode; decoded whole later, the
// small copy made before stays.
func TestWorkPageWholeFromItsSmallDecode(t *testing.T) {
	img := longPNG(t)
	a := &App{opt: Options{Sync: true}}
	p := &thumb{size: [2]int{80, 500}}
	p.busy = true // its small copy on its way
	if a.workImage(p, img, func() {}); !p.whole.Load() {
		t.Fatal("wanted whole meanwhile, it is not marked")
	}
	p.busy = false
	a.decodeWork(p, img, false, func() {}) // the decode on its way
	a.waiting[0]()
	a.waiting = nil
	if p.img == nil || p.small == nil || p.whole.Load() {
		t.Fatalf("the decode for its small copy did not bring it whole: whole %v, small %v", p.img != nil, p.small != nil)
	}
	small := p.small
	p.img = nil // let go, as keepWorkPictures does
	a.workImage(p, img, func() {})
	a.waiting[0]()
	if p.img == nil || p.small != small {
		t.Errorf("decoded whole again, the small copy changed: whole %v, same copy %v", p.img != nil, p.small == small)
	}
}

// A page wanted whole after the decode for its small copy looked, before that decode landed, comes whole from the pixels
// it decoded, on its way till then.
func TestWorkPageWholeAsItsSmallCopyLands(t *testing.T) {
	data := longPNG(t)
	posted := make(chan func(), 2)
	a := &App{opt: Options{Post: func(f func()) { posted <- f }}}
	next := func() func() {
		t.Helper()
		select {
		case f := <-posted:
			return f
		case <-time.After(3 * time.Second):
			t.Fatal("the decode did not land")
			return nil
		}
	}
	p := &thumb{size: [2]int{80, 500}}
	a.workSmall(p, data, func() {})
	landing := next()
	a.workImage(p, data, func() {}) // picked as it lands
	landing()
	if !p.busy || p.img != nil {
		t.Fatalf("landed without the page wanted whole: busy %v, whole %v", p.busy, p.img != nil)
	}
	next()()
	if p.img == nil || p.small == nil || p.busy {
		t.Errorf("not whole from its decode: whole %v, small %v, busy %v", p.img != nil, p.small != nil, p.busy)
	}
}

// galleryWork is a work of one named shot, data both its first screen and its shot.
func galleryWork(t *testing.T, data string) *library.GalleryWork {
	t.Helper()
	w := &library.GalleryWork{}
	must(t, json.Unmarshal([]byte(`{"sections":[{"name":"Old"}]}`), w))
	w.Poster, w.Sections[0].Image = &data, &data
	return w
}

// A decode landing for a reader let go, or for a work read anew without its pictures (mended), does nothing: it puts no
// picture of the work gone back for the reader opened in its place, nor reads the work gone.
func TestWorkDecodeLandsForAWorkGone(t *testing.T) {
	data := longPNG(t)
	posted := make(chan func(), 1)
	land := func() {
		t.Helper()
		select {
		case f := <-posted:
			f()
		case <-time.After(3 * time.Second):
			t.Fatal("the decode did not land")
		}
	}
	rp := &readerPage{id: "work", left: true, work: galleryWork(t, data)}
	a := &App{opt: Options{Post: func(f func()) { posted <- f }}, thumbs: map[string]*thumb{}, readers: map[string]*readerPage{rp.id: rp}}
	a.stageSmall(rp, 1)
	a.letReaderGo(&packItem{Page: rp.id, ownReader: true})
	a.keepWorkPictures()
	if len(a.thumbs) != 0 || a.readers[rp.id] != nil {
		t.Fatal("the reader was not let go")
	}
	a.readers[rp.id] = &readerPage{id: rp.id, work: &library.GalleryWork{}}
	land()
	if len(a.thumbs) != 0 {
		t.Errorf("landing for the reader let go put %d pictures back", len(a.thumbs))
	}
	rp = &readerPage{id: "work", work: galleryWork(t, data)}
	a.readers[rp.id] = rp
	a.stageSmall(rp, 1)
	clear(a.thumbs) // read anew (loadReader)
	rp.work = nil
	land()
}

// A work read anew (mended) with fewer pages while a page picked takes the place of one it no longer has comes in, the
// page letting go gone with it.
func TestWorkPagesMendedMidTurn(t *testing.T) {
	a, tt, rp := workWith(t, "<p>Work notes.</p>", pagesOf(t, 3))
	tt.ClickAt(pageNameAt(t, tt, "Page 02"))
	settle(tt)
	kept, err := a.opt.Store.Content(rp.id)
	must(t, err)
	var short library.GalleryWork
	must(t, json.Unmarshal(kept.Work, &short))
	short.Sections = short.Sections[:1]
	kept.Work, err = json.Marshal(short)
	must(t, err)
	must(t, a.opt.Store.SaveContent(*kept))
	tt.ClickAt(pageNameAt(t, tt, "首页"))
	if rp.turn.from != 2 || rp.turn.at.IsZero() {
		t.Fatalf("Page 02 is not letting go: %+v", rp.turn)
	}
	a.mended(rp.id)
	tt.Frame()
	if rp.work == nil || len(rp.work.Sections) != 1 {
		t.Fatalf("the work read anew did not come in: %v", rp.work)
	}
}

// Read page by page, while the page shown is still on its way (workLate), no other page's small copy is decoded.
func TestWorkPagesWaitForALatePage(t *testing.T) {
	data := longPNG(t)
	rp := &readerPage{id: "work", work: &library.GalleryWork{Poster: &data}, lateWait: map[reading.Part]bool{0: true}}
	must(t, json.Unmarshal([]byte(`[{"name":"Late"},{"name":"Next"},{"name":"After"}]`), &rp.work.Sections))
	rp.work.Sections[1].Image, rp.work.Sections[2].Image = &data, &data
	a := &App{opt: Options{Sync: true}, thumbs: map[string]*thumb{}}
	ui.NewTester(func(c *ui.Context) { a.workStrip(c, rp, 1, []int{0, 1, 2, 3}, true, true, 0) }, 1000, 700).Frame()
	if len(a.waiting) != 0 {
		t.Errorf("with the page shown on its way, %d other pages are decoded", len(a.waiting))
	}
}

// Whole pages' small copies are decoded two at a time across works: with two of a work left still on their way, the
// next work's wait.
func TestWorkPagesCopiesTwoAcrossWorks(t *testing.T) {
	data := longPNG(t)
	a := &App{opt: Options{Sync: true}, thumbs: map[string]*thumb{}}
	work := func(id string) *readerPage {
		rp := &readerPage{id: id, work: &library.GalleryWork{Poster: &data}}
		must(t, json.Unmarshal([]byte(`[{}, {}, {}]`), &rp.work.Sections))
		for i := range rp.work.Sections {
			rp.work.Sections[i].Image = &data
		}
		a.stageImage(rp, 0)
		a.waiting[0]() // the page shown, whole
		a.waiting = nil
		return rp
	}
	first, second := work("first"), work("second")
	rp := first
	tt := ui.NewTester(func(c *ui.Context) { a.workStrip(c, rp, 0, []int{0, 1, 2, 3}, true, true, 0) }, 1000, 700)
	tt.Frame()
	if len(a.waiting) != 2 {
		t.Fatalf("the first work's strip asks for %d small copies, want 2", len(a.waiting))
	}
	rp = second
	tt.Frame()
	if len(a.waiting) != 2 {
		t.Errorf("with two of the work left on their way, %d are", len(a.waiting))
	}
}

// Opened again, a work read page by page shows the page it was left on, at the place it was left: from this session's
// places, and from the library's.
func TestWorkPagesReopenOnThePageLeft(t *testing.T) {
	a, tt, rp := workWith(t, "<p>Work notes.</p>", pagesOf(t, 3))
	tt.ClickAt(pageNameAt(t, tt, "Page 02"))
	settle(tt)
	rp.r.Scroll.Y = 1250
	settle(tt)
	tt.Advance(time.Second) // kept in the library
	id, at := rp.id, rp.r.Scroll.Y
	if rp.pageShown != 2 || a.positions[id].Page != 2 {
		t.Fatalf("page %d shown, page %d kept", rp.pageShown, a.positions[id].Page)
	}
	for _, fromLibrary := range []bool{false, true} {
		a.Press("author:innei")
		settle(tt)
		delete(a.readers, id)
		a.keepWorkPictures()
		if fromLibrary {
			delete(a.positions, id)
		}
		a.Press("open:" + id)
		settle(tt)
		again := a.readers[id]
		if again == nil || again == rp {
			t.Fatalf("from the library %v: the reader was not opened anew", fromLibrary)
		}
		if again.pageShown != 2 || abs32(again.r.Scroll.Y-at) > 2 {
			t.Errorf("from the library %v: page %d shown at %v, want page 2 at %v", fromLibrary, again.pageShown, again.r.Scroll.Y, at)
		}
		rp = again
		tt.Advance(time.Second)
	}
}

// Stepped to in the viewer, a page that does not decode shows so once the viewer closes, in a 16:10 frame.
func TestWorkPageFailedShowsSo(t *testing.T) {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(longPNG(t), "data:image/png;base64,"))
	must(t, err)
	broken := "data:image/png;base64," + base64.StdEncoding.EncodeToString(raw[:33]) // its header alone
	a, tt, rp := workWith(t, "<p>Work notes.</p>", map[string]any{"poster": longPNG(t),
		"sections": []any{map[string]any{"name": "Broken", "image": broken}, map[string]any{"name": "Next", "image": longPNG(t)}}})
	tt.ClickAt(rp.pageBox.X+rp.pageBox.W/2, rp.pageBox.Y+30)
	settle(tt)
	if !a.viewer.open {
		t.Fatal("the viewer did not open")
	}
	tt.Key(0, ui.KeyRight)
	tt.Advance(time.Second)
	tt.Key(0, ui.KeyEscape)
	settle(tt)
	if _, ok := tt.Find(locales.ReaderImageFailed()); rp.pageShown != 1 || !ok || abs32(rp.pageBox.H-a.column()*10/16) > 1 {
		t.Errorf("page %d shown, %v tall, said it did not load: %v", rp.pageShown, rp.pageBox.H, ok)
	}
}
