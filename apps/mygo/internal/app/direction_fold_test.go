package app

import (
	"regexp"
	"strconv"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"trie/internal/motion"
)

// toldCut is the cut a board's page is told to take (tellCut).
var toldCut = regexp.MustCompile(`setProperty\('--trie-cut', '(-?[0-9.]+)px'\)`)

// layOut is how long the board's page takes to lay out at a cut it is told, as the tests have it answer.
const layOut = 120 * time.Millisecond

// foldFrame is a frame of a direction's page as the sheet folds: the sheet's width, what the board's page was told, and
// how much its web view shows.
type foldFrame struct {
	at    time.Time
	w     float32
	js    string
	shows float32
}

// foldPage is the part of a direction's page that folds: the sheet's width, the board's page told the cut beside it at
// rest, which answers layOut after (fitBoard), and its web view's opacity, a frame each.
func foldPage(a *App, id string, frames *[]foldFrame) func(*ui.Context) {
	var toldAt time.Time
	return func(c *ui.Context) {
		w := a.sheetWidth(c, id, ui.Box(c.Key("room")).Fill())
		rest := a.sheetRest(id)
		js := a.tellBoard(c, boardCut(rest))
		if js != "" {
			toldAt = c.Now()
		}
		if a.dirs.heard < a.dirs.told {
			if left := layOut - c.Now().Sub(toldAt); left > 0 {
				c.After(left)
			} else {
				a.dirs.heard = a.dirs.told
			}
		}
		shows := a.boardShows(c, boardCut(rest), w, rest)
		view := ui.Box(c.Key("view")).Size(10, 10)
		*frames = append(*frames, foldFrame{c.Now(), w, js, view.AnimateTo("shows", map[bool]float32{true: 1}[shows], a.boardFade(shows))})
	}
}

// Folded or unfolded by the pointer, the sheet slides over Follow while the board's page fades out from the frame it
// sets off, over Freeze.Hide; only once it has faded is the page told the cut beside the sheet at rest, so that Artideck
// lays its board out unseen, its own motion being too slow to go with the card's edge; without a still of it held over
// the card (takeStill), which the tests have none of, it fades back over Freeze.Show as soon as it has laid out. After a key it is told at once and does not fade;
// under less motion the sheet does not slide, and the page still fades around its new layout. As the page loads it is
// told at once; told, it is not told again.
func TestDirectionFoldFadesBoard(t *testing.T) {
	a := &App{opt: Options{DataDir: t.TempDir()}}
	d, err := a.dirStore().New("Board", nil, time.Now())
	must(t, err)
	a.dirs.fold, a.dirs.cut = dirFold{set: true}, -1 // open, its page just loaded
	var frames []foldFrame
	tt := ui.NewTester(foldPage(a, d.ID, &frames), 1200, 800)
	tt.Advance(time.Second)
	cutOf := func(js string) float64 {
		t.Helper()
		m := toldCut.FindStringSubmatch(js)
		if m == nil {
			t.Fatalf("not a cut told: %q", js)
		}
		v, _ := strconv.ParseFloat(m[1], 64)
		return v
	}
	if js := frames[0].js; cutOf(js) != sheetW-spineW {
		t.Fatalf("as its page loads, the page is told %q", js)
	}
	for _, f := range frames {
		if f.shows < 1 {
			t.Fatalf("as its page loads, the page fades: %+v", f)
		}
	}

	// fold runs the sheet folded or unfolded as set leaves things, and gives the frames from the one it set off in.
	fold := func(set func()) []foldFrame {
		set()
		frames = frames[:0]
		a.foldSheet(!a.sheetFolded(d.ID))
		tt.Frame()
		tt.Advance(1500 * time.Millisecond)
		return frames
	}
	// told is the frame the page was told in, and how many times it was.
	told := func(fs []foldFrame) (foldFrame, int) {
		var at foldFrame
		n := 0
		for _, f := range fs {
			if f.js != "" {
				at, n = f, n+1
			}
		}
		return at, n
	}
	for _, c := range []struct {
		name  string
		set   func()
		slide bool
	}{{"the pointer", func() {}, true}, {"less motion", func() { a.Reduce = true }, false}} {
		fs := fold(c.set)
		off := fs[0].at
		at, n := told(fs)
		if n != 1 {
			t.Fatalf("by %s, the page was told %d times", c.name, n)
		}
		if wait := at.at.Sub(off); wait < motion.Freeze.Hide || wait > motion.Freeze.Hide+20*time.Millisecond {
			t.Errorf("by %s, the page is told %v after the sheet set off, not once it has faded (%v)", c.name, wait, motion.Freeze.Hide)
		}
		if at.shows > 0.01 {
			t.Errorf("by %s, the page is told while it still shows %.2f", c.name, at.shows)
		}
		var rest time.Time // when the sheet came to rest, within half a point
		moved := 0
		for _, f := range fs {
			if f.w != sheetW && f.w != spineW {
				moved++
			}
			if to := a.sheetRest(d.ID); rest.IsZero() && abs32(f.w-to) < 0.5 && f.at.After(off) {
				rest = f.at
			}
		}
		if c.slide && moved < 10 || !c.slide && moved > 0 {
			t.Errorf("by %s, the sheet moved over %d frames", c.name, moved)
		}
		back := at.at.Add(layOut) // laid out: without a still held over it, back at once, whether the sheet rests or not
		for _, f := range fs {
			switch since := f.at.Sub(off); {
			case f.at.Before(back) && f.at.After(at.at) && f.shows > 0.01:
				t.Errorf("by %s, %v in, before the page has laid out, it shows %.2f", c.name, since, f.shows)
			case f.at.Sub(back) > motion.Freeze.Show+20*time.Millisecond && f.shows < 1:
				t.Errorf("by %s, %v in, past its fading back, the page shows %.2f", c.name, since, f.shows)
			}
		}
		if last := fs[len(fs)-1]; last.shows != 1 || !a.dirs.hide.IsZero() {
			t.Errorf("by %s, the page rests showing %.2f", c.name, last.shows)
		}
		t.Logf("by %s: faded and told %v in, the sheet at rest %v in, showing again from %v in", c.name, at.at.Sub(off),
			rest.Sub(off), back.Sub(off))
	}

	// After a key, at once, never faded.
	a.Reduce = false
	fs := fold(func() { a.kbd = true })
	if at, n := told(fs); n != 1 || !at.at.Equal(fs[0].at) {
		t.Errorf("after a key, the page is told %d times, the first %v in", n, at.at.Sub(fs[0].at))
	}
	for _, f := range fs {
		if f.shows < 1 {
			t.Fatalf("after a key, the page fades: %+v", f)
		}
	}
}
