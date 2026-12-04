package app

import (
	"image"
	"image/color"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"trie/internal/directions"
	"trie/internal/library"
	"trie/internal/locales"
)

// What once changed within a frame goes over frames now (DESIGN.md Motion).

const oneFrame = time.Second / 60

// bright counts the pixels of m within r, less a band of x0..x1 left out, that are brighter than over: the words drawn
// there, on the dark grounds behind them.
func bright(m *image.RGBA, r image.Rectangle, x0, x1 int, over float64) int {
	n := 0
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			if x >= x0 && x < x1 {
				continue
			}
			if p := m.RGBAAt(x, y); 0.299*float64(p.R)+0.587*float64(p.G)+0.114*float64(p.B) > over {
				n++
			}
		}
	}
	return n
}

// A notice changed into a longer one with 撤销 goes to its new width as one piece: its close button rides on the pill's
// edge, 8 in from it, never outside it; 撤销 takes its room, its gap with it, out of nothing as it comes, so that the
// old words before it show whole as they fade.
func TestNoticeChangeKeepsItsCloseOnThePill(t *testing.T) {
	a, _ := newTestApp(t)
	tt := ui.NewTester(a.View, 1280, 850)
	settle(tt)
	a.notify("已复制", nil, nil)
	tt.Frame()
	tt.Advance(time.Second)
	old, ok := tt.Find("已复制")
	if !ok {
		t.Fatal("no notice")
	}
	text := locales.NoticeUnfollowed("Nielsen Norman Group")
	a.notify(text, nil, library.SetSubscription{ID: "x", Subscribed: true})
	tt.Frame()
	for i := range 40 {
		tt.Advance(oneFrame)
		pill, ok := tt.AccessByRole(ui.RoleStatus, text+" "+locales.CommonUndo()+" "+locales.NoticeClose())
		cl, ok2 := tt.Access(locales.NoticeClose())
		if !ok || !ok2 {
			t.Fatalf("frame %d: no notice or no close button: %q", i+1, tt.Texts())
		}
		if out := cl.Bounds.X + cl.Bounds.W - (pill.Bounds.X + pill.Bounds.W - 8); math.Abs(float64(out)) > 0.5 {
			t.Fatalf("frame %d: the close button stands %.1f off the pill's edge (pill %v, close %v)", i+1, out, pill.Bounds, cl.Bounds)
		}
		if i >= 3 {
			continue
		}
		if act, ok := tt.Access(locales.CommonUndo()); i == 0 && (!ok || act.Bounds.W >= 16) {
			t.Fatalf("frame 1: 撤销 took %v at once", act.Bounds)
		}
		if was, ok := tt.Find("已复制"); !ok || was.W < old.W-0.5 {
			t.Fatalf("frame %d: the old words were covered at once: %v of their %v show", i+1, was, old)
		}
	}
}

// noticeStart is where a notice's words start, its pill's start, 16 in from its edge: the notice saying words.
func noticeStart(t *testing.T, tt *ui.Tester, words string) float32 {
	t.Helper()
	for _, n := range tt.AccessAll() {
		if n.Role == ui.RoleStatus && strings.HasPrefix(n.Name, words) {
			return n.Bounds.X + 16
		}
	}
	t.Fatalf("no notice saying %q: %q", words, tt.Texts())
	return 0
}

// Changing into another notice, the old words and the new stand at one place, the pill's start, and go with it as it
// widens or narrows, the old fading out as the new fade in; faded, the old are gone.
func TestNoticeWordsCrossAtThePillsStart(t *testing.T) {
	a, _ := newTestApp(t)
	tt := ui.NewTester(a.View, 1280, 850)
	settle(tt)
	long := locales.NoticeUnfollowed("Nielsen Norman Group")
	cross := func(from, to string, undo library.LibraryAction) {
		t.Helper()
		a.notify(to, nil, undo)
		tt.Frame()
		var first float32
		for i := range 4 {
			tt.Advance(oneFrame)
			start := noticeStart(t, tt, to)
			old, ok1 := tt.Find(from)
			now, ok2 := tt.Find(to)
			if !ok1 || !ok2 {
				t.Fatalf("%s → %s, frame %d: the old words %v, the new %v: %q", from, to, i+1, ok1, ok2, tt.Texts())
			}
			if math.Abs(float64(old.X-start)) > 0.5 || math.Abs(float64(now.X-start)) > 0.5 {
				t.Fatalf("%s → %s, frame %d: the old words at %.1f, the new at %.1f, the pill's start at %.1f", from, to, i+1, old.X, now.X, start)
			}
			if i == 0 {
				first = start
			} else if i == 3 && start == first {
				t.Fatalf("%s → %s: the pill's start stood still", from, to)
			}
		}
		settle(tt)
		if slices.Contains(tt.Texts(), from) {
			t.Fatalf("%s → %s: the old words stayed: %q", from, to, tt.Texts())
		}
	}
	a.notify("已复制", nil, nil)
	settle(tt)
	cross("已复制", long, library.SetSubscription{ID: "x", Subscribed: true})
	cross(long, "已复制", nil)
}

// A face going gives its room back as it fades: the words after it close up over frames rather than jump to the
// pill's start.
func TestNoticeFaceGoesWithItsRoom(t *testing.T) {
	a, _ := newTestApp(t)
	tt := ui.NewTester(a.View, 1280, 850)
	settle(tt)
	a.notify(locales.NoticeFollowing("Innei"), a.iconOf(a.source("innei")), nil)
	settle(tt)
	a.notify("已复制", nil, nil)
	tt.Frame()
	at := func() float32 {
		now, ok := tt.Find("已复制")
		if !ok {
			t.Fatalf("no words: %q", tt.Texts())
		}
		return now.X - noticeStart(t, tt, "已复制")
	}
	tt.Advance(oneFrame)
	if in := at(); in < 8 || in > 28 {
		t.Fatalf("frame 1: the words stand %.1f in from the pill's start, as the face's room of 28 closes", in)
	}
	settle(tt)
	if in := at(); math.Abs(float64(in)) > 0.5 {
		t.Fatalf("the words stand %.1f in from the pill's start, the face gone", in)
	}
}

// A tip its button's press puts away fades out where it showed, over what it showed over: over the viewer's shade for
// 下一张, rather than under it. Put away by the keys, it is gone at once, leaving nothing under the shade.
func TestTipPressedAwayFadesOverTheShade(t *testing.T) {
	grey := color.RGBA{100, 100, 100, 255}
	_, tt, _ := workWith(t, "<p>Work notes.</p>", map[string]any{"poster": solidPNG(t, 160, 300, grey), "sections": []any{
		map[string]any{"name": "Shot", "image": solidPNG(t, 160, 100, grey)},
	}})
	must(t, tt.Click("查看大图：首屏"))
	tt.Advance(time.Second)
	next, ok := tt.Access(locales.ViewerNext())
	if !ok {
		t.Fatalf("no 下一张: %q", tt.Texts())
	}
	x, y := next.Bounds.X+next.Bounds.W/2, next.Bounds.Y+next.Bounds.H/2
	tt.Move(x, y)
	tt.Advance(time.Second)
	tip, ok := tt.Find(locales.ViewerNextTip())
	if !ok {
		t.Fatalf("no tip: %q", tt.Texts())
	}
	r := image.Rect(int(tip.X), int(tip.Y), int(tip.X+tip.W), int(tip.Y+tip.H))
	lit := func() float64 {
		m, most := tt.Image(), 0.0
		for y := r.Min.Y; y < r.Max.Y; y++ {
			for x := r.Min.X; x < r.Max.X; x++ {
				p := m.RGBAAt(x, y)
				most = max(most, 0.299*float64(p.R)+0.587*float64(p.G)+0.114*float64(p.B))
			}
		}
		return most
	}
	shown := lit()
	tt.ClickAt(x, y)
	tt.Advance(oneFrame)
	if now := lit(); now < shown/2 {
		t.Fatalf("pressed away, the tip went under the shade in a frame: its brightest %.0f, from %.0f", now, shown)
	}
	settle(tt)
	if slices.Contains(tt.Texts(), locales.ViewerNextTip()) {
		t.Fatalf("the tip stayed: %q", tt.Texts())
	}
	// Brought back by Tab, kept by the pointer resting on 下一张 (which drives again), put away by Return.
	tt.Move(640, 120)
	settle(tt)
	dark := lit()
	for i := 0; i < 12 && (i == 0 || !tt.Focused(locales.ViewerNext())); i++ {
		tt.Key(0, ui.KeyTab)
	}
	tt.Move(x, y)
	settle(tt)
	if _, ok := tt.Find(locales.ViewerNextTip()); !ok || !tt.Focused(locales.ViewerNext()) {
		t.Fatalf("no tip on 下一张 with the focus (%v): %q", tt.Focused(locales.ViewerNext()), tt.Texts())
	}
	tt.Key(0, ui.KeyEnter)
	tt.Advance(oneFrame)
	if now := lit(); now > dark+3 {
		t.Fatalf("put away by the keys, the tip was still there a frame on: its brightest %.0f, the shade's %.0f", now, dark)
	}
}

// A notice comes up a whole pixel at a time, its words with its pill, and rests where it came to.
func TestNoticeRisesWholePixels(t *testing.T) {
	a, _ := newTestApp(t)
	tt := ui.NewTester(a.View, 1280, 850)
	settle(tt)
	a.notify("已复制", nil, nil)
	tt.Frame()
	var ys []float32
	for range 60 {
		tt.Advance(oneFrame)
		r, ok := tt.Find("已复制")
		if !ok {
			t.Fatal("no notice")
		}
		ys = append(ys, r.Y)
	}
	rest := ys[len(ys)-1]
	if ys[0]-rest < 6 {
		t.Fatalf("it did not come up: %v", ys)
	}
	for i, y := range ys {
		if d := float64(y - rest); math.Abs(d-math.Round(d)) > 1e-3 {
			t.Fatalf("frame %d: %.3f off its place, not a whole pixel", i+1, d)
		}
	}
}

// Left for another page by the pointer while its name is changed, a direction keeps the new name and its page goes
// with the field as it showed; come to anew, it shows the name.
func TestRenameLeftKeepsTheField(t *testing.T) {
	noClaude(t)
	a, _ := newTestApp(t)
	d, err := a.dirStore().New("设置页", nil, time.Now())
	must(t, err)
	a.reloadDirs()
	tt := ui.NewTester(a.View, 1280, 850)
	settle(tt)
	a.Press("dir:" + d.ID)
	settle(tt)
	must(t, tt.Click(locales.DirectionRename("设置页")))
	settle(tt)
	tt.Type("新")
	settle(tt)
	must(t, tt.Click(locales.TabHome()))
	tt.Advance(oneFrame)
	p := a.dirPage(d.ID)
	if a.page.kind != "home" || !p.renaming || a.direction(d.ID).Name != "设置页新" {
		t.Fatalf("left: on %+v, the field kept %v, the name %q", a.page, p.renaming, a.direction(d.ID).Name)
	}
	settle(tt)
	a.Press("dir:" + d.ID)
	settle(tt)
	if p.renaming {
		t.Fatal("come to anew, the name is still being changed")
	}
	if _, ok := tt.Access(locales.DirectionRename("设置页新")); !ok {
		t.Fatalf("no name in the band: %q", tt.Texts())
	}
}

// Another AI's model taking no effort, 思考强度 fades out as the menu closes up over it on the follow spring, rather
// than going in a frame.
func TestEffortGoesAsTheMenuCloses(t *testing.T) {
	tools, _ := agentTools(t, true, true)
	tools.CodexModels = []directions.Model{{ID: "gpt-old", Name: "GPT-Old"}}
	standIn(t, tools)
	a, _ := newTestApp(t)
	d, err := a.dirStore().New("设置页", nil, time.Now())
	must(t, err)
	d.Asked, d.Session, d.Rounds, d.Shown = "做一个设置页", "s-old", 1, 1
	must(t, a.dirStore().Save(d))
	a.reloadDirs()
	tt := ui.NewTester(a.View, 1280, 850)
	settle(tt)
	a.Press("dir:" + d.ID)
	settle(tt)
	whenDone(t, tt, func() bool { return a.dirs.known })
	settle(tt)
	must(t, tt.Click(a.switchLabel(a.pickFor(d.ID))))
	settle(tt)
	menu := func() float32 {
		m, ok := tt.Access(locales.DirectionAgentMenu())
		if !ok {
			t.Fatalf("no menu: %q", tt.Texts())
		}
		return m.Bounds.H
	}
	from := menu()
	must(t, tt.Click(locales.DirectionCodex()))
	tt.Advance(oneFrame)
	first := menu()
	settle(tt)
	to := menu()
	if want := from - 3*32 - effortsH; math.Abs(float64(to-want)) > 1 {
		t.Fatalf("the menu is %.0f tall, want %.0f", to, want)
	}
	if from-first > (from-to)/3 {
		t.Fatalf("the menu closed up %.0f of %.0f in its first frame", from-first, from-to)
	}
}

// Read page by page, the page left from the strip dims over frames, its picture kept while the page picked decodes.
func TestPageLeftDimsOverFrames(t *testing.T) {
	_, tt, _ := workWith(t, "<p>Work notes.</p>", pagesOf(t, 3))
	first, ok := tt.AccessByRole(ui.RoleRadio, locales.WorkHomePage())
	if !ok {
		t.Fatalf("no first page in the strip: %q", tt.Texts())
	}
	r := first.Bounds
	shot := func() float64 {
		m := tt.Image()
		var s, n float64
		for y := int(r.Y) + 4; y < int(r.Y+r.W*10/16)-4; y++ {
			for x := int(r.X) + 4; x < int(r.X+r.W)-4; x++ {
				o := m.PixOffset(x, y)
				s += float64(m.Pix[o]) + float64(m.Pix[o+1]) + float64(m.Pix[o+2])
				n += 3
			}
		}
		return s / n
	}
	lit := shot()
	tt.ClickAt(pageNameAt(t, tt, "Page 01"))
	tt.Advance(oneFrame)
	soon := shot()
	settle(tt)
	dim := shot()
	if lit-dim < 3 {
		t.Fatalf("the page left did not dim: %.1f to %.1f", lit, dim)
	}
	if lit-soon > (lit-dim)/2 {
		t.Fatalf("the page left dimmed %.1f of %.1f in its first frame", lit-soon, lit-dim)
	}
}

// Under less motion, a step in the viewer to a picture of another height leaves the caption of the one left where it
// was, fading out, as the next one's fades in under its picture: no line jumps from one place to the other.
func TestViewerCaptionStillStep(t *testing.T) {
	grey := color.RGBA{100, 100, 100, 255}
	a, tt, _ := workWith(t, "<p>Work notes.</p>", map[string]any{"poster": solidPNG(t, 160, 300, grey), "sections": []any{
		map[string]any{"name": "A rather long name for the shot", "image": solidPNG(t, 160, 100, grey)},
	}})
	a.Reduce = true
	must(t, tt.Click("查看大图：首屏"))
	tt.Advance(time.Second)
	from, ok := tt.Find("1 / 2")
	if !ok {
		t.Fatalf("no caption: %q", tt.Texts())
	}
	band := func(r ui.Rect) image.Rectangle { return image.Rect(200, int(r.Y)-2, 1080, int(r.Y+r.H)+2) }
	// The tester draws each frame into one image: each kept is a copy.
	snap := func() *image.RGBA {
		m := image.NewRGBA(tt.Image().Bounds())
		copy(m.Pix, tt.Image().Pix)
		return m
	}
	before := snap()
	must(t, tt.Click(locales.ViewerNext()))
	var frames []*image.RGBA
	for range 30 {
		tt.Advance(oneFrame)
		frames = append(frames, snap())
	}
	to, ok := tt.Find("2 / 2")
	if !ok {
		t.Fatalf("no caption of the next picture: %q", tt.Texts())
	}
	if math.Abs(float64(to.Y-from.Y)) < 40 {
		t.Fatalf("the captions are %v and %v, too close to tell apart", from, to)
	}
	// The first picture, 160 wide in the middle, crosses the next caption's line: left out there.
	old, next := band(from), band(to)
	was, came := bright(before, old, 0, 0, 50), bright(frames[len(frames)-1], next, 560, 720, 50)
	if was == 0 || came == 0 || bright(frames[len(frames)-1], old, 0, 0, 50) > 0 {
		t.Fatalf("the captions did not change places: %d, %d", was, came)
	}
	if left := bright(frames[0], old, 0, 0, 50); left < was*3/10 {
		t.Errorf("the caption left was gone from where it was in a frame: %d of its %d pixels show", left, was)
	}
	if shown := bright(frames[0], next, 560, 720, 50); shown > came*7/10 {
		t.Errorf("the next caption was there in a frame: %d of its %d pixels show", shown, came)
	}
}

// A new article coming in on its writer's page, as a refresh brings it, takes the top of the list as the entries make
// room on the standard spring: the one that was first slides down over frames rather than jumping there in one
// (DESIGN.md 增删和重排).
func TestAuthorEntriesMakeRoomForANewArticle(t *testing.T) {
	a, store, _ := keepsApp(t, 3, false)
	tt := keepsTester(a)
	keepsAuthor(t, a, tt)
	was, ok := tt.Find(keepsTitle(0))
	if !ok {
		t.Fatal("no first entry on screen")
	}
	date := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC).Format(time.RFC3339)
	id := keepsHost + "/post-new"
	r, err := store.ImportFeed(keepsWriter, library.ParsedFeed{Title: keepsName, FeedURL: keepsHost + "/feed", HomeURL: keepsHost,
		FetchedAt: "2026-11-30T10:00:00Z", Articles: []library.FeedEntry{{ID: id, URL: id, Title: "Keeps Article New",
			PublishedAt: &date, Authors: []string{}}}}, true, nil, keepsName)
	must(t, err)
	a.accept(r.Library)
	tt.Frame() // the library is taken in a build: a page at rest asks for none
	var ys []float32
	for range 50 {
		tt.Advance(16 * time.Millisecond)
		if b, ok := tt.Find(keepsTitle(0)); ok {
			ys = append(ys, b.Y)
		}
	}
	now, ok := tt.Find(keepsTitle(0))
	if !ok || now.Y < was.Y+40 {
		t.Fatalf("the first entry did not make room for the new one: at %v, then %v", was, now)
	}
	way, at := now.Y-was.Y, was.Y
	for i, y := range ys {
		if y-at > 0.4*way {
			t.Fatalf("frame %d: the first entry went %.0f of its %.0f at once (%v)", i, y-at, way, ys)
		}
		at = y
	}
}
