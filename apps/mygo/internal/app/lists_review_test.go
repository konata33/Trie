package app

import (
	"fmt"
	"image"
	"math"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"trie/internal/library"
	"trie/internal/locales"
)

// A card coming into the place of one going, nothing else moving (首页: a writer's newer article where their older
// one stood), waits there until that one has faded: no frame shows the two over each other, and then it comes in.
func TestGridCardInAPlaceLeftWaitsForTheOneGoing(t *testing.T) {
	a := &App{}
	ids := []string{"old", "b", "c"}
	tt := ui.NewTester(func(c *ui.Context) {
		grid := ui.Grid(c.Key("following")).ColumnTracks(ui.Fr(1), ui.Fr(1), ui.Fr(1)).FillWidth()
		grid.Children(func() {
			moves := gridMoves(c, grid, ids, 3, true, true)
			for i, id := range ids {
				cell := ui.Box(c.Key(id)).Height(100)
				a.gridCell(c, cell, moves[i], false, true)
				cell.Children(func() {
					switch id {
					case "old":
						ui.Box(c).Absolute().Left(20).Top(20).Size(60, 12).Background(ui.RGB(255, 0, 0))
					case "new":
						ui.Box(c).Absolute().Left(20).Top(60).Size(60, 12).Background(ui.RGB(0, 0, 255))
					}
				})
			}
		})
	}, 300, 200)
	settle(tt)
	// Each card's mark tinting the white ground, red for the one going, blue for the one coming.
	tint := func(x, y int, red bool) bool {
		p := tt.Image().RGBAAt(x, y)
		if red {
			return int(p.R) > int(p.B)+8
		}
		return int(p.B) > int(p.R)+8
	}
	ids[0] = "new"
	tt.Frame()
	for at := time.Duration(0); at <= 800*time.Millisecond; at += 10 * time.Millisecond {
		if old, new := tint(50, 26, true), tint(50, 66, false); old && new {
			t.Fatalf("%v on, the card going and the one coming both show in the place", at)
		}
		tt.Advance(10 * time.Millisecond)
	}
	if !tint(50, 66, false) || tint(50, 26, true) {
		t.Fatal("the card coming should be there, the one going gone")
	}
}

// A card swapping into another row, brought back from the keys on its way while it is unseen, shows whole where it is
// at once; and stays whole as the pointer moves again: its swap's fade does not play on.
func TestGridSwapCutShortByTheKeysShowsWhole(t *testing.T) {
	a := &App{}
	ids := []string{"a", "b", "c", "d"}
	tt := ui.NewTester(func(c *ui.Context) {
		grid := ui.Grid(c.Key("grid")).ColumnTracks(ui.Fr(1), ui.Fr(1), ui.Fr(1)).FillWidth()
		grid.Children(func() {
			moves := gridMoves(c, grid, ids, 3, !a.kbd, true)
			for i, id := range ids {
				box := ui.Box(c.Key(id)).Height(60)
				a.gridCell(c, box, moves[i], false, true)
				if id == "d" {
					box.Background(ui.RGB(255, 0, 0))
				}
			}
		})
	}, 300, 200)
	tt.Frame()
	tt.Advance(time.Second)
	ids = ids[1:] // a let go: d goes up a row, fading out first
	tt.Frame()
	tt.Advance(115 * time.Millisecond)
	whole := func() bool {
		p := tt.Image().RGBAAt(50, 90) // d's place in the second row
		return p.R >= 240 && p.G <= 10 && p.B <= 10
	}
	a.kbd = true
	ids = append([]string{"a"}, ids...) // 撤销 from the keys: d back in the second row
	tt.Frame()
	if !whole() {
		t.Fatalf("from the keys d should be whole in its place at once: %v", tt.Image().RGBAAt(50, 90))
	}
	a.kbd = false
	tt.Advance(time.Second / 60)
	tt.Frame()
	tt.Advance(100 * time.Millisecond)
	if !whole() {
		t.Fatalf("the pointer moving again, d's swap played on: %v", tt.Image().RGBAAt(50, 90))
	}
}

// Under less motion the selected ground slides nowhere: less motion coming on as it slides from a tab to a writer's
// row stops it where it is, and it fades out there as it fades in on the row; nothing moves after.
func TestSidebarGroundStopsWhereItIsAsLessMotionComesOn(t *testing.T) {
	a := &App{}
	place := "tab:home"
	positions := map[string]ui.Rect{"tab:home": {X: 10, Y: 46, W: 70, H: 32}, "row:writer": {X: 10, Y: 200, W: 200, H: 30}}
	var glows []sideGlow
	tt := ui.NewTester(func(c *ui.Context) {
		side := ui.Column(c.Key("side")).Fill()
		side.Children(func() {
			list := ui.Scroll(c.Key("list")).Fill()
			list.Children(func() {
				col := ui.Column(c.Key("rows"))
				col.Children(func() {
					glows = a.sideGround(c, side, list, col, place, "home", false, func(p string) ui.Rect { return positions[p] })
				})
			})
		})
	}, 232, 400)
	tt.Frame()
	tt.Advance(time.Second)
	place = "row:writer"
	tt.Frame()
	tt.Advance(65 * time.Millisecond)
	if len(glows) != 1 || glows[0].r.Y <= 46 || glows[0].r.Y >= 200 {
		t.Fatalf("fixture: the ground should be on its way to the row: %v", glows)
	}
	was, to := glows[0].r, positions["row:writer"]
	a.Reduce = true
	tt.Frame()
	o := map[ui.Rect]float32{}
	for _, g := range glows {
		o[g.r] = g.o
	}
	if len(glows) != 2 || o[was] < 0.99 || o[to] > 0.01 {
		t.Fatalf("less motion coming on, the ground should stay where it was, whole, and start in on the row: %v", glows)
	}
	for range 3 {
		tt.Advance(20 * time.Millisecond)
		for _, g := range glows {
			if g.r != was && g.r != to {
				t.Fatalf("under less motion the ground moved to %v", g.r)
			}
		}
	}
	tt.Advance(300 * time.Millisecond)
	for _, g := range glows {
		if g.r == was {
			t.Fatalf("the ground where it stopped should have faded out: %v", glows)
		}
	}
}

// Under less motion, a tab changed again before its ground has faded in fades each ground showing out from how opaque
// it shows: the one coming in does not light up full, the one still going does not go at once.
func TestSidebarGroundFadesOutFromHowItShows(t *testing.T) {
	a := &App{Reduce: true}
	place, tab := "tab:home", "home"
	positions := map[string]ui.Rect{
		"tab:home":      {X: 12, Y: 46, W: 64, H: 32},
		"tab:explore":   {X: 80, Y: 46, W: 64, H: 32},
		"tab:favorites": {X: 148, Y: 46, W: 64, H: 32},
	}
	var glows []sideGlow
	tt := ui.NewTester(func(c *ui.Context) {
		side := ui.Column(c.Key("side")).Fill()
		side.Children(func() {
			list := ui.Scroll(c.Key("list")).Fill()
			list.Children(func() {
				col := ui.Column(c.Key("rows"))
				col.Children(func() {
					glows = a.sideGround(c, side, list, col, place, tab, false, func(p string) ui.Rect { return positions[p] })
				})
			})
		})
	}, 232, 400)
	alpha := func(p string) float32 {
		for _, g := range glows {
			if g.r == positions[p] {
				return g.o
			}
		}
		return 0
	}
	tt.Frame()
	tt.Advance(time.Second)
	tab, place = "explore", "tab:explore"
	tt.Frame()
	tt.Advance(20 * time.Millisecond)
	explore, home := alpha("tab:explore"), alpha("tab:home")
	if explore <= 0 || explore >= 1 || home <= 0 || home >= 1 {
		t.Fatalf("fixture: 20 ms on, Explore's ground should be fading in and Home's out: %v", glows)
	}
	tab, place = "favorites", "tab:favorites"
	tt.Frame()
	if now := alpha("tab:explore"); now > explore+0.05 {
		t.Errorf("Explore's ground lit up as it set off fading out: %.2f -> %.2f", explore, now)
	}
	if now := alpha("tab:home"); now < home-0.05 {
		t.Errorf("Home's ground went at once rather than fading on: %.2f -> %.2f", home, now)
	}
	tt.Advance(300 * time.Millisecond)
	if alpha("tab:favorites") != 1 || alpha("tab:explore") != 0 || alpha("tab:home") != 0 {
		t.Errorf("faded, only Favorites' ground should show: %v", glows)
	}
}

// Taken while it still glides for content that came in under the page, the scale's needle stays under the pointer and
// the scale's ends are still the page's: the press moves neither, and dragged to the bottom tick the page is at its
// end. More content coming in as it is held moves neither the page nor the needle.
func TestRulerDragReachesTheEndWhileItGlides(t *testing.T) {
	a := &App{}
	s := &ui.ScrollState{Y: 800, MaxY: 1000}
	const height = 600
	tt := ui.NewTester(func(c *ui.Context) {
		a.area, a.scrolling = ui.Rect{W: 800, H: height}, s
		a.scrollbar(c)
	}, 800, height)
	tt.Frame()
	tt.Move(795, 400)
	tt.Advance(time.Second)
	s.MaxY = 1600
	tt.Frame()
	needle := a.ruler.needle
	tt.Press(795, needle)
	if math.Abs(float64(s.Y-800)) > 0.5 || math.Abs(float64(a.ruler.needle-needle)) > 0.5 {
		t.Fatalf("taking the needle moved it: scroll %.1f, not 800; needle at %.1f, not %.1f", s.Y, a.ruler.needle, needle)
	}
	tt.Move(795, 540)
	y, at := a.ruler.needle, s.Y
	s.MaxY = 2400
	tt.Frame()
	if math.Abs(float64(s.Y-at)) > 0.5 || math.Abs(float64(a.ruler.needle-y)) > 0.5 {
		t.Fatalf("content coming in as the needle is held: scroll %.1f -> %.1f, needle %.1f -> %.1f", at, s.Y, y, a.ruler.needle)
	}
	tt.Move(795, height-rulerBottom)
	if math.Abs(float64(s.Y-s.MaxY)) > 1 || a.ruler.needle > height-rulerBottom+1 {
		t.Fatalf("dragged to the bottom tick: scroll %.1f of %.1f, needle at %.1f, the tick at %d", s.Y, s.MaxY, a.ruler.needle, height-rulerBottom)
	}
}

// Away, the scale's needle has nothing to glide for: content coming in under the page asks for no frames.
func TestRulerAwayAsksNoFramesAsContentGrows(t *testing.T) {
	a := &App{}
	s := &ui.ScrollState{Y: 500, MaxY: 1000}
	builds := 0
	tt := ui.NewTester(func(c *ui.Context) {
		builds++
		a.area, a.scrolling = ui.Rect{W: 800, H: 600}, s
		a.scrollbar(c)
	}, 800, 600)
	tt.Frame()
	tt.Advance(2 * time.Second)
	if a.ruler.up {
		t.Fatal("fixture: the scale is up")
	}
	s.MaxY = 2000
	tt.Frame()
	before := builds
	tt.Advance(250 * time.Millisecond)
	if builds > before {
		t.Fatalf("the scale away, content coming in asked for %d builds in 250 ms", builds-before)
	}
}

// Zoomed into the articles, a window widening from two columns of writers' sheets to three moves a sheet into the new
// column at once, with no copy of it left where it stood.
func TestPapersLeaveNoCopyAsTheWindowWidens(t *testing.T) {
	a, _, _ := keepsApp(t, 0, false)
	lib := a.lib
	for i := range 3 {
		id := fmt.Sprintf("writer-%d", i)
		host := id + ".example"
		home := "https://" + host
		src := library.SourceSnapshot{ID: id, HomeURL: home, Host: host, Title: id}
		art := library.ArticleSnapshot{ID: home + "/post", URL: home + "/post", SourceID: id, Title: fmt.Sprintf("Paper Title %d", i)}
		lib.Sources = append(lib.Sources, library.Source{SourceSnapshot: src, DisplayName: id})
		lib.Articles = append(lib.Articles, library.Article{ArticleSnapshot: art, Favorite: true})
	}
	a.accept(lib)
	tt := ui.NewTester(a.View, 1016, 700)
	settle(tt)
	keepsZoom(t, a, tt, articles)
	before, ok := tt.Find("Paper Title 2")
	if !ok || before.X > 420 || before.Y < 180 {
		t.Fatalf("fixture: the third sheet should be under the first, in the left column: %v", before)
	}
	x, y := int(before.X+105), int(before.Y)
	tt.SetSize(1100, 700)
	tt.Frame()
	after, ok := tt.Find("Paper Title 2")
	if !ok || after.X < 700 || after.Y > 180 {
		t.Fatalf("fixture: the third sheet should be in the right column now: %v", after)
	}
	if left, ground := tt.Image().RGBAAt(x, y), tt.Image().RGBAAt(x, 350); left != ground {
		t.Fatalf("a copy of the sheet stayed at (%d,%d) as it moved: %v over the window's %v", x, y, left, ground)
	}
}

// A writer let go from their row's menu and brought back by 撤销 while their name turns into dots turns back the way
// it went: what is still the name stays, frame by frame the dots come back into it, and then the row is whole.
func TestSidebarUndoWhileTurningIntoDotsTurnsBack(t *testing.T) {
	a, _, _ := keepsApp(t, 2, false)
	tt := ui.NewTester(a.View, 1100, 700)
	settle(tt)
	r, ok := tt.Find(keepsName)
	if !ok {
		t.Fatal("fixture: the sidebar name is missing")
	}
	// The name's ink from from on, as pixels lit above the sidebar's ground.
	ink := func(img *image.RGBA, from float32) int {
		n := 0
		for x := int(r.X + from); x < int(r.X+r.W); x++ {
			for y := int(r.Y); y < int(r.Y+r.H); y++ {
				if img.RGBAAt(x, y).R > 85 {
					n++
				}
			}
		}
		return n
	}
	whole := ink(tt.Image(), 0)
	unfollowFromMenu(t, tt, keepsName)
	// The notice's 撤销 in, the first strips of the name turning into dots, its end untouched.
	tt.Advance(145 * time.Millisecond)
	rest := ink(tt.Image(), 35)
	if rest == 0 || ink(tt.Image(), 0) >= whole {
		t.Fatal("fixture: the name should be part way into dots")
	}
	must(t, tt.Click(locales.CommonUndo()))
	tt.Frame()
	for at := time.Duration(0); at <= 300*time.Millisecond; at += 16 * time.Millisecond {
		if n := ink(tt.Image(), 35); n < rest*9/10 {
			t.Fatalf("%v after 撤销, the end of the name still there went: ink %d -> %d", at, rest, n)
		}
		tt.Advance(16 * time.Millisecond)
	}
	if n := ink(tt.Image(), 0); n < whole*95/100 {
		t.Fatalf("turned back, the row should be whole: ink %d of %d", n, whole)
	}
}
