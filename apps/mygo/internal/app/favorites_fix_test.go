package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"trie/internal/library"
)

// Letting go from the keys, the focus goes on to the next card that stays,
// past the ones leaving with it, else back to the one before.
func TestHandOnSkipsCardsLeaving(t *testing.T) {
	fs := &favState{cards: []favCard{{key: "a:1"}, {key: "k:x"}, {key: "a:2"}, {key: "k:y"}}}
	fs.handOn("a:1", "k:x")
	if fs.focus != "a:2" || fs.cursor != "a:2" {
		t.Fatalf("a writer let go with their keep: the focus goes to the next writer, not to their keep: %q", fs.focus)
	}
	fs.focus, fs.cursor = "", ""
	fs.handOn("k:y", "a:2")
	if fs.focus != "k:x" {
		t.Fatalf("a writer's last keep let go, their sheet with it: the focus goes back past the sheet: %q", fs.focus)
	}
	fs.focus = ""
	fs.handOn("k:gone")
	if fs.focus != "" {
		t.Fatalf("a card not shown moves no focus: %q", fs.focus)
	}
}

// The strip beside a block zoomed into is the map smaller; with so many
// blocks that one would stand under mapRailMin on a side, it grows taller
// rather than shrink them.
func TestRailRects(t *testing.T) {
	few := []mapBlock{{n: 4}, {n: 2}, {n: 1}}
	if _, h := railRects(few, 600); h != 600 {
		t.Fatalf("three blocks fit the window: %v tall", h)
	}
	var many []mapBlock
	for i := range 24 {
		many = append(many, mapBlock{n: 1 + i%5})
	}
	rects, h := railRects(many, 600)
	if h <= 600 {
		t.Fatalf("24 blocks in 600: the strip does not grow (%v)", h)
	}
	for i, r := range rects {
		if min(r.W, r.H) < mapRailMin || r.Y+r.H > h+0.01 {
			t.Fatalf("block %d is %v in a strip %v tall", i, r, h)
		}
	}
}

// In a grid of cards, one going a step along its row the way the rest go slides; one changing rows, or going the
// other way, swaps rather than crossing the cards between; one coming in as the rest move comes in late. Either comes
// in once its place is clear: of a card sliding out of it (cleared), or fading where it stood (FadeOut). Built again
// within a frame, it says the same.
func TestGridMoves(t *testing.T) {
	ids, cols, moving := []string{"a", "b", "c", "d", "e"}, 3, true
	var got []cellMove
	tt := ui.NewTester(func(c *ui.Context) {
		g := ui.Grid(c.Key(cols))
		g.Children(func() { got = gridMoves(c, g, ids, cols, moving, false) })
	}, 400, 300)
	tt.Frame()
	step := func(next []string, want string) {
		t.Helper()
		ids = next
		tt.Advance(time.Second / 60)
		tt.Frame()
		tt.Frame() // the same frame's time: a second build of it
		s := ""
		for i, m := range got {
			switch {
			case m.now:
				s += ids[i] + ":swap@" + m.in.String() + " "
			case m.late:
				s += ids[i] + ":late@" + m.in.String() + " "
			}
		}
		if s != want {
			t.Fatalf("%v: %q, want %q", next, s, want)
		}
	}
	step([]string{"a", "c", "d", "e"}, "d:swap@200ms ")                   // b let go: d goes up a row, where c slides out
	step([]string{"a", "b", "c", "d", "e"}, "b:late@200ms d:swap@200ms ") // b back: d goes down a row
	step([]string{"b", "a", "c", "d", "e"}, "b:swap@200ms ")              // a and b trade places
	step([]string{"e", "b", "a", "c", "d"}, "e:swap@200ms c:swap@200ms ") // e newest: c down a row, e across all
	moving = false
	step([]string{"a", "b", "c", "d", "e"}, "")
	if got[0].run != 0 || got[3].run != 2 {
		t.Fatalf("each swap is a run of its own: %+v", got)
	}
	// Two across: t back where a swaps out of, a into a place no card held.
	ids, cols, moving = []string{"m", "t", "a"}, 2, true
	tt.Advance(time.Second / 60)
	tt.Frame()
	step([]string{"m", "a"}, "a:swap@200ms ") // over t leaving, which fades as its Exit has it
	step([]string{"m", "t", "a"}, "t:late@100ms a:swap@100ms ")
}

// Zoomed into a block, letting go of its last keep shows the map; 撤销
// brings the keep back and opens the block again.
func TestFavoritesUndoReopens(t *testing.T) {
	a, store := newExploreApp(t, nil)
	tt := exploreTester(a)
	toExplore(t, a, tt)
	for _, w := range []struct{ url, kind string }{{"https://gallery.example/a", "landing"}, {"https://gallery.example/c", "brand"}} {
		lib, err := store.Mutate(library.Keep{Source: library.SourceSnapshot{ID: "feed:gallery", Title: "Gallery", Host: "gallery.example", HomeURL: "https://gallery.example/"},
			Name: "Gallery", FeedURL: "https://gallery.example/feed", Article: library.ArticleSnapshot{ID: w.url, URL: w.url, Title: w.kind, Authors: []string{},
				Aliases: []string{}, BodyStatus: "not_extracted", Kinds: []string{w.kind}}})
		if err == nil {
			lib, err = store.Mutate(library.ToggleFavorite{ID: w.url})
		}
		must(t, err)
		a.accept(lib)
	}
	must(t, tt.Click("收藏"))
	settle(tt)
	must(t, tt.Click("品牌，收藏 1 件"))
	settle(tt)
	fs := a.favs()
	if fs.kind != "kind:brand" {
		t.Fatalf("into 品牌: %q", fs.kind)
	}
	tt.Key(0, ui.KeyJ)
	tt.Frame()
	tt.Key(0, ui.KeyS)
	settle(tt)
	if fs.kind != "" || a.toast.undo == nil {
		t.Fatalf("its last keep let go, the map shows, with 撤销: %q", fs.kind)
	}
	a.toast.undo()
	tt.Frame()
	settle(tt)
	if fs.kind != "kind:brand" {
		t.Fatalf("撤销 opens the block again: %q", fs.kind)
	}
}
