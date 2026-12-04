package app

import (
	"image"
	"image/color"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"trie/internal/locales"
	"trie/internal/motion"
)

// A page cut short as it comes in leaves from how it showed: an author's page still waiting unseen when a tab is
// chosen goes out from unseen, not from whole.
func TestInterruptedPageLeavesFromItsOpacity(t *testing.T) {
	a, _ := newTestApp(t)
	tt := ui.NewTester(a.View, 1280, 850)
	tt.SetScale(.25)
	settle(tt)
	must(t, tt.Click("Innei"))
	if a.page != (page{"author", "innei"}) {
		t.Fatalf("author page did not open: %v", a.page)
	}
	tt.Advance(80 * time.Millisecond)
	at := a.frameAt.Sub(a.movedAt)
	if at <= 0 || at >= motion.Deep.Crossing().Wait {
		t.Fatalf("author page should still be unseen, now %v after opening", at)
	}
	// The sidebar takes the pointer while the page comes in.
	must(t, tt.Click(locales.TabFavorites()))
	if a.left == nil || a.left.page != (page{"author", "innei"}) {
		t.Fatalf("the author page was not cut short: %v", a.left)
	}
	if a.left.shows > .1 {
		t.Fatalf("author page unseen at %v showed %.0f%% as it was cut short", at, a.left.shows*100)
	}
}

// A page coming back while it still goes turns where it is: it comes in from how it last showed going, at once,
// never jumping to whole.
func TestPageComingBackTurnsWhereItIs(t *testing.T) {
	a, _ := newExploreApp(t, nil)
	tt := exploreTester(a)
	settle(tt)
	must(t, tt.Click("探索"))
	tt.Advance(60 * time.Millisecond)
	if a.left == nil || a.left.page.kind != "home" {
		t.Fatalf("首页 is not going: %+v", a.left)
	}
	going := a.left.shows
	must(t, tt.Click("首页"))
	if a.page.kind != "home" || going <= 0 || going >= 1 || abs32(a.came.start.shows-going) > 0.1 {
		t.Fatalf("首页 comes back from %.2f, not as it showed going, %.2f", a.came.start.shows, going)
	}
	was := a.came.start.shows
	for range 10 {
		tt.Advance(16 * time.Millisecond)
		if s := a.showing.shows; s < was-0.01 || s-was > 0.3 {
			t.Fatalf("首页 coming back went from %.2f to %.2f in a frame", was, s)
		} else {
			was = s
		}
	}
	if was <= going {
		t.Fatalf("首页 did not turn: still %.2f", was)
	}
}

// Under less motion the pages only fade where they are: neither the page left nor the next blurs past its edges.
func TestReducedPageCrossingOnlyFades(t *testing.T) {
	a := &App{Reduce: true}
	var crossing bool
	var started time.Time
	m := &move{depth: motion.Side, run: 1, start: pageLook{0, motion.Defocus, 1}}
	var l leaving
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Fill().Background(ui.RGB(0, 0, 0))
		box := ui.Box(c.Key("page")).Absolute().Left(54).Top(20).Size(60, 50).Background(ui.RGB(255, 255, 255))
		if crossing {
			if started.IsZero() {
				started = c.Now()
				a.movedAt, l = started, leaving{move: m, at: started, was: atRest}
			}
			a.leave(c, box, &l, true)
			in := ui.Box(c.Key("next")).Absolute().Left(150).Top(20).Size(60, 50).Background(ui.RGB(255, 255, 255))
			a.comeIn(c, in, m)
		}
	}, 240, 100)
	tt.SetScale(1)
	tt.Frame()
	if got := tt.Image().RGBAAt(53, 42).R; got != 0 {
		t.Fatalf("the pixel outside the page starts at %d", got)
	}
	crossing = true
	tt.Frame()
	tt.Advance(120 * time.Millisecond)
	img := tt.Image()
	left, next := img.RGBAAt(53, 42).R, img.RGBAAt(149, 42).R
	if left != 0 || next != 0 {
		t.Fatalf("under less motion the crossing blurred past the pages' edges: left %d, next %d (want 0, 0)", left, next)
	}
	if l.shows <= 0 || l.shows >= 1 || a.showing.shows <= 0 || a.showing.shows >= 1 {
		t.Fatalf("the pages do not fade: left %.2f, next %.2f", l.shows, a.showing.shows)
	}
}

// A gallery picked in a kind's index once its door's wall has come in unfolds from the top left at once, in the
// pick's own crossing, not again from the door.
func TestKindSourcePickUnfoldsFromLeftAtOnce(t *testing.T) {
	a, _ := newExploreApp(t, nil)
	tt := exploreTester(a)
	toExplore(t, a, tt)
	must(t, tt.Click("字体"))
	rest(tt)
	kw := a.wall("type")
	g := kw.all[0].entry
	n := 0
	for _, w := range kw.all {
		if w.entry == g {
			n++
		}
	}
	must(t, tt.Click(locales.KindIndexItem(g.Name, n)))
	if kw.only != g.ID || kw.pick == 0 {
		t.Fatalf("the pointer did not pick the gallery: %q, run %d", kw.only, kw.pick)
	}
	if got := kw.shows; got.run != kw.pick || got.after != 0 || got.doorCol != 0 {
		t.Fatalf("the new wall follows the door (run %d, delay %v, from column %.2f); want the pick's run %d, no delay, column 0",
			got.run, got.after, got.doorCol, kw.pick)
	}
}

// Left while its type size still glides, the reader goes with the size it showed: its words do not move as it goes.
func TestLeavingReaderKeepsItsFontSize(t *testing.T) {
	a, _ := newTestApp(t)
	tt := ui.NewTester(a.View, 1280, 850)
	tt.SetScale(.25)
	settle(tt)
	must(t, tt.Click("Innei"))
	settle(tt)
	must(t, tt.Click(lobeTitle))
	settle(tt)
	must(t, tt.Click(locales.ReaderOptions()))
	settle(tt)
	rp := a.readers[lobehub]
	rest := rp.r.Size
	must(t, tt.Click(locales.ReaderTextLarger()))
	tt.Advance(50 * time.Millisecond)
	shown, target := rp.r.Size, a.fontSize
	if shown <= rest || shown >= target-.05 {
		t.Fatalf("the size was not gliding: from %.3f, shown %.3f, to %.3f", rest, shown, target)
	}
	a.Press("back")
	tt.Frame()
	if a.left == nil || a.left.page != (page{"reader", lobehub}) {
		t.Fatal("the reader did not begin to go")
	}
	for range 3 {
		if abs32(rp.r.Size-shown) > .05 {
			t.Fatalf("the reader going laid its words out anew: size %.3f → %.3f (to %.3f)", shown, rp.r.Size, target)
		}
		tt.Advance(16 * time.Millisecond)
	}
}

// A title flying scaled lands where its layout is by then: the window widened as it nears where it rested, it flies
// on there rather than jumping.
func TestScaledTitleFliesOnAsTheWindowResizes(t *testing.T) {
	a, _ := newTestApp(t)
	tt := ui.NewTester(a.View, 1280, 850)
	tt.SetScale(.25)
	settle(tt)
	must(t, tt.Click("Innei"))
	settle(tt)
	must(t, tt.Click(lobeTitle))
	p := page{"reader", lobehub}
	// How far the spring has yet to take the box from its proxy to where it rested as it set off.
	left := func(f *flight) float32 {
		r, q := f.rest, f.proxy()
		far := max(abs32(r.X-q.X), abs32(r.Y-q.Y), abs32(r.W-q.W), abs32(r.H-q.H))
		return far * float32(1-f.shared.Animation.Spring.Progress(a.frameAt.Sub(f.started)))
	}
	for range 60 {
		tt.Advance(time.Second / 60)
		if f := a.titleTo(p); f != nil && f.scaled && !f.started.IsZero() && left(f) < 1.5 && !f.landed {
			before, ok := tt.AccessByRole(ui.RoleHeading, lobeTitle)
			if !ok {
				t.Fatal("no title near its landing")
			}
			tt.SetSize(1680, 850)
			tt.Frame()
			for range 8 {
				tt.Advance(time.Second / 60)
				after, ok := tt.AccessByRole(ui.RoleHeading, lobeTitle)
				if !ok {
					t.Fatal("no title once resized")
				}
				if x := abs32(after.Bounds.X - before.Bounds.X); x > 65 {
					t.Fatalf("the flying title jumped %.1f DIPs in a frame once resized: X %.1f → %.1f, still flying: %v",
						x, before.Bounds.X, after.Bounds.X, a.titleTo(p) != nil)
				}
				before = after
			}
			return
		}
	}
	t.Fatal("the scaled title never neared where it rested")
}

// Stepped on again quickly, the viewer's pictures let go from how each showed: the one still coming in goes out from
// its own faint self, not brightened whole.
func TestViewerSteppedTwiceKeepsFading(t *testing.T) {
	const w, h = 300, 200
	red, blue, green := color.RGBA{230, 30, 30, 255}, color.RGBA{30, 30, 230, 255}, color.RGBA{30, 230, 30, 255}
	_, tt, _ := workWith(t, "<p>Notes.</p>", map[string]any{
		"poster": solidPNG(t, w, h, red),
		"sections": []map[string]any{
			{"name": "Blue", "image": solidPNG(t, w, h, blue)},
			{"name": "Green", "image": solidPNG(t, w, h, green)},
		},
	})
	must(t, tt.Click("查看大图：首屏"))
	settle(tt)
	at := func() color.RGBA { return tt.Image().RGBAAt(640, 425) }
	if got := at(); got.R < 210 || got.B > 55 {
		t.Fatalf("the viewer did not open on red: %v", got)
	}
	must(t, tt.Click(locales.ViewerNext()))
	tt.Advance(34 * time.Millisecond)
	before := at()
	if before.B >= 155 {
		t.Fatalf("blue had already come in before the second step: %v", before)
	}
	must(t, tt.Click(locales.ViewerNext()))
	tt.Advance(17 * time.Millisecond)
	if after := at(); int(after.B)-int(before.B) > 60 {
		t.Fatalf("blue, going, brightened on the second step: %v → %v", before, after)
	}
}

// Under an author's name in more than one line, the time rail waits under the site's address, as laid out.
func TestAuthorRailWaitsUnderWrappedName(t *testing.T) {
	a, _, _ := keepsApp(t, 3, false)
	src := a.source(keepsWriter)
	src.DisplayName = strings.Repeat("A wider author name  ", 4)
	bmp := ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 40, 16)))
	a.favs().pics["site:"+src.ID] = &favPic{bmp: bmp, done: true, rest: 1, lit: 1}
	tt := ui.NewTester(a.View, 1100, 700)
	tt.SetScale(1)
	settle(tt)
	keepsAuthor(t, a, tt)
	name, ok := tt.AccessByRole(ui.RoleHeading, src.DisplayName)
	if !ok || name.Bounds.H < 2*nameLine(src.DisplayName)-1 {
		t.Fatalf("the author's name did not wrap: %v", name.Bounds)
	}
	host, ok := tt.Access(src.Host)
	if !ok {
		t.Fatalf("the author's address %q is missing", src.Host)
	}
	img := tt.Image()
	first := img.Bounds().Max.Y
	for y := 0; y < img.Bounds().Max.Y; y++ {
		p := img.RGBAAt(img.Bounds().Max.X-30, y)
		if p.R > 190 && p.G > 135 && p.G < 200 && p.B < 125 {
			first = y
			break
		}
	}
	if first == img.Bounds().Max.Y {
		t.Fatal("no amber pill on the rail")
	}
	if y := float32(first); y < host.Bounds.Y+host.Bounds.H-3 {
		t.Fatalf("the rail's pill begins at Y %d, over the address's foot at %.1f", first, host.Bounds.Y+host.Bounds.H)
	}
}

// Between tabs the page left backs away round its middle to Recede as it goes out of focus.
func TestSideCrossingRecedes(t *testing.T) {
	a := &App{}
	var switched bool
	var l leaving
	var seen ui.Rect
	tt := ui.NewTester(func(c *ui.Context) {
		p := ui.Box(c.Key("outgoing")).Absolute().Left(20).Top(20).Size(600, 150).Background(ui.RGB(255, 255, 255))
		seen = p.Bounds() // as the frame before showed it, scaled
		if switched {
			if l.at.IsZero() {
				l = leaving{move: &move{depth: motion.Side}, at: c.Now(), was: atRest}
			}
			a.leave(c, p, &l, true)
		}
	}, 640, 190)
	tt.SetScale(.5)
	tt.Frame()
	tt.Frame()
	was := seen
	switched = true
	tt.Frame()
	tt.Advance(220 * time.Millisecond)
	tt.Frame()
	if was.W <= 0 || seen.W <= 0 {
		t.Fatalf("the page left has no bounds: %v → %v", was, seen)
	}
	if seen.W >= was.W-2 || abs32((seen.X+seen.W/2)-(was.X+was.W/2)) > 1 {
		t.Fatalf("the tab left faded to %.0f%% without backing away round its middle: %v → %v", l.shows*100, was, seen)
	}
}
