package app

import (
	"image"
	"image/color"
	"math"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"trie/internal/motion"
	"trie/internal/theme"
)

// The still laid over the board as it changes comes over it over SwapOut from the frame it is laid in, evenly: no frame
// at 60 fps moves it more than about a ninth of the way, as the still and the page under it differ by a few greys, and
// it is whole once SwapOut has passed; under less motion too, as it moves nothing. Laid after a key, it is whole at once.
// It gives way as it came, once the board under it has drawn: at once when laid after a key; else over SwapIn, a key
// pressed since or not, as Enter sends the round whose ending lays one.
func TestDirectionStillComesOver(t *testing.T) {
	red := color.RGBA{220, 30, 30, 255}
	for _, c := range []struct {
		in     time.Duration
		reduce bool
	}{{motion.Freeze.Cover, false}, {motion.Freeze.Cover, true}, {0, false}} {
		in := c.in
		a := &App{opt: Options{DataDir: t.TempDir()}, Reduce: c.reduce}
		d, err := a.dirStore().New("Board", nil, time.Now())
		must(t, err)
		p := a.dirPage(d.ID)
		p.link = "http://127.0.0.1:9/board"
		room := ui.Rect{W: 1200, H: 800}
		page, card := boardPageW(room), boardRect(room, sheetW)
		img := image.NewRGBA(image.Rect(0, 0, int(page), int(card.H)))
		for y := range int(card.H) {
			for x := range int(page) {
				img.SetRGBA(x, y, red)
			}
		}
		tt := ui.NewTester(func(ctx *ui.Context) {
			ui.Box(ctx.Key("room")).Fill().Children(func() { a.boardStage(ctx, d, p, true, boardOwn, card, page) })
		}, int(room.W), int(room.H))
		tt.Frame()
		a.layStill(ui.NewBitmap(img), p.link, true, true, in)
		a.dirs.fade.at = tt.Now()
		shows := func() float32 { // how much of the still shows at the card's middle, over the card's ground
			r, _, _, _ := tt.Image().At(int(card.X+card.W/2), int(card.Y+card.H/2)).RGBA()
			return (float32(r>>8) - float32(theme.Surface.R)) / float32(int(red.R)-int(theme.Surface.R))
		}
		// The board under it drawn, the stand-in holding it fades (standIn), a key pressed since: what of the still shows,
		// on the window's ground, as it starts to, a frame on, and SwapIn on.
		givesWay := func() (start, frame, after float32) {
			a.dirs.fade.at = time.Time{} // come over the board whole
			fading := false
			st := ui.NewTester(func(ctx *ui.Context) {
				ui.Box(ctx.Key("ground")).Fill().Background(theme.Window).Children(func() {
					a.standIn(ctx, d, p, ui.Rect{W: card.W, H: card.H}, boardOwn, true, fading)
				})
			}, int(card.W), int(card.H))
			left := func() float32 {
				r, _, _, _ := st.Image().At(int(card.W/2), int(card.H/2)).RGBA()
				return (float32(r>>8) - float32(theme.Window.R)) / float32(int(red.R)-int(theme.Window.R))
			}
			st.Frame()
			start = left()
			a.kbd, fading = true, true
			st.Frame()
			st.Advance(time.Second / 60)
			st.Frame()
			frame = left()
			st.Advance(motion.Freeze.Clear)
			st.Frame()
			return start, frame, left()
		}
		tt.Frame()
		was := shows()
		if in == 0 {
			if was < 0.99 {
				t.Errorf("laid after a key, the still shows %.2f at once", was)
			}
			if start, frame, _ := givesWay(); start < 0.99 || frame > 0.01 {
				t.Errorf("laid after a key, the still shows %.2f, then %.2f a frame after giving way", start, frame)
			}
			continue
		}
		if was > 0.15 {
			t.Errorf("the still shows %.2f in the frame it is laid in", was)
		}
		for tt.Now().Sub(a.dirs.fade.at) < in {
			tt.Advance(time.Second / 60)
			now := shows()
			if now-was > 0.15 || now < was-0.01 {
				t.Errorf("%v in, the still went from %.2f to %.2f in a frame", tt.Now().Sub(a.dirs.fade.at), was, now)
			}
			was = now
		}
		tt.Advance(time.Second / 60)
		if got := shows(); got < 0.99 {
			t.Errorf("SwapOut on, the still shows %.2f, not whole", got)
		}
		if start, frame, after := givesWay(); start < 0.99 || frame < 0.5 || frame > 0.99 || after > 0.01 {
			t.Errorf("a key pressed since, the still shows %.2f, %.2f a frame after giving way, %.2f SwapIn on: not fading",
				start, frame, after)
		}
	}
}

// As the sheet folds or opens by the pointer, the board's canvas held still over its card (dirs.held) goes with the
// card's left edge every frame, as the page's canvas does laid out at the new cut, so that the two meet as the still
// gives way; where the still does not reach, the card shows the canvas's ground.
func TestDirectionFoldStill(t *testing.T) {
	red := color.RGBA{220, 30, 30, 255}
	surface := color.RGBA{theme.Surface.R, theme.Surface.G, theme.Surface.B, 255}
	for _, c := range []struct {
		name   string
		folded bool // as it sets off
	}{{"folding", false}, {"opening", true}} {
		t.Run(c.name, func(t *testing.T) {
			a := &App{opt: Options{DataDir: t.TempDir()}}
			d, err := a.dirStore().New("Board", nil, time.Now())
			must(t, err)
			p := a.dirPage(d.ID)
			p.link = "http://127.0.0.1:9/board"
			a.dirs.fold = dirFold{set: true, on: c.folded}
			room := ui.Rect{W: 1200, H: 800}
			page, card := boardPageW(room), boardRect(room, 0)
			cut := float32(0)
			if !c.folded {
				cut = sheetW - spineW
			}
			// The page as it showed, the canvas's ground with a mark 100 into the card from its left edge.
			still := image.NewRGBA(image.Rect(0, 0, int(page), int(card.H)))
			for y := range int(card.H) {
				for x := range int(page) {
					still.SetRGBA(x, y, surface)
				}
				for x := int(cut) + 100; x < int(cut)+102; x++ {
					still.SetRGBA(x, y, red)
				}
			}
			a.dirs.held, a.dirs.heldOf, a.dirs.heldCut, a.dirs.hide = ui.NewBitmap(still), p.link, cut, time.Now()
			var w float32
			tt := ui.NewTester(func(ctx *ui.Context) {
				box := ui.Box(ctx.Key("room")).Fill()
				w = a.sheetWidth(ctx, d.ID, box)
				box.Children(func() { a.boardStage(ctx, d, p, true, boardOwn, boardRect(room, w), page) })
			}, int(room.W), int(room.H))
			tt.Frame()
			a.foldSheet(!c.folded)
			tt.Frame()
			moved := 0
			for range 30 {
				tt.Advance(time.Second / 60)
				img := tt.Image()
				y := int(card.Y + card.H/2)
				got := -1
				for x := range img.Bounds().Dx() {
					if r, g, b, _ := img.At(x, y).RGBA(); r>>8 > 180 && g>>8 < 80 && b>>8 < 80 {
						got = x
						break
					}
				}
				if want := int(math.Round(float64(w))) + 100; got < want-1 || got > want+1 {
					t.Errorf("the sheet %.1f wide: the canvas's mark is at %d, not %d, 100 into the card", w, got, want)
				}
				if w != sheetW && w != spineW {
					moved++
				}
			}
			if moved < 10 {
				t.Errorf("the sheet moved over %d frames", moved)
			}
			// Folded, the card reaches past the still: the canvas's ground there.
			if !c.folded {
				x, y := int(room.W)-40, int(card.Y+card.H/2)
				if r, g, b, _ := tt.Image().At(x, y).RGBA(); uint8(r>>8) != surface.R || uint8(g>>8) != surface.G || uint8(b>>8) != surface.B {
					t.Errorf("past the still, the card shows %d %d %d, not the canvas's ground", r>>8, g>>8, b>>8)
				}
			}
		})
	}
}

// A still of the board's page shows its map of the canvas grey, as the page does: each pixel there its luminance, at
// the page's pixels a point; elsewhere as it was.
func TestDirectionStillGreysMap(t *testing.T) {
	const k = 2 // pixels a point
	img := image.NewRGBA(image.Rect(0, 0, 100*k, 60*k))
	accent := color.RGBA{227, 176, 97, 255}
	for y := range 60 * k {
		for x := range 100 * k {
			img.SetRGBA(x, y, accent)
		}
	}
	out := greyTools(img, toolRects{W: 100, Tools: [][4]float64{{60, 30, 30, 20}}})
	l := uint8(math.Round(0.2126*227 + 0.7152*176 + 0.0722*97))
	if got := out.RGBAAt(70*k, 40*k); got != (color.RGBA{l, l, l, 255}) {
		t.Errorf("on the map, the still shows %v, not grey %d", got, l)
	}
	if got := out.RGBAAt(20*k, 40*k); got != accent {
		t.Errorf("off the map, the still shows %v, not %v", got, accent)
	}
}

// The still the board is held by keeps its canvas alone: where a tool and the shadow it casts were, the canvas's ground,
// at the page's pixels a point; elsewhere the page as it showed.
func TestDirectionStillMasksTools(t *testing.T) {
	const k = 2 // pixels a point
	img := image.NewRGBA(image.Rect(0, 0, 400*k, 300*k))
	board := color.RGBA{240, 240, 240, 255}
	for y := range 300 * k {
		for x := range 400 * k {
			img.SetRGBA(x, y, board)
		}
	}
	tools := toolRects{W: 400, Tools: [][4]float64{{16, 16, 120, 32}, {300, 200, 84, 84}}}
	out := maskTools(img, tools)
	surface := color.RGBA{theme.Surface.R, theme.Surface.G, theme.Surface.B, 255}
	at := func(x, y float64) color.RGBA { return out.RGBAAt(int(x*k), int(y*k)) }
	for _, pt := range [][2]float64{{20, 20}, {130, 40}, {140, 70}, {16 + 120 + floatBlur, 30}, {310, 210}, {380, 290}, {290, 190}} {
		if got := at(pt[0], pt[1]); got != surface {
			t.Errorf("at %v, where a tool or its shadow is, the still shows %v", pt, got)
		}
	}
	for _, pt := range [][2]float64{{200, 120}, {20, 120}, {250, 20}, {200, 280}} {
		if got := at(pt[0], pt[1]); got != board {
			t.Errorf("at %v, on the canvas, the still shows %v", pt, got)
		}
	}
}

func TestDirectionExitKeepsFoldStill(t *testing.T) {
	a := &App{opt: Options{DataDir: t.TempDir()}}
	d, err := a.dirStore().New("Board", nil, time.Now())
	must(t, err)
	p := a.dirPage(d.ID)
	p.link = "http://127.0.0.1:9/board"
	room := ui.Rect{W: 160, H: 120}
	card := boardRect(room, spineW)
	red := color.RGBA{220, 30, 30, 255}
	img := image.NewRGBA(image.Rect(0, 0, int(card.W), int(card.H)))
	for y := range img.Bounds().Dy() {
		for x := range img.Bounds().Dx() {
			img.SetRGBA(x, y, red)
		}
	}
	a.dirs.held, a.dirs.heldOf = ui.NewBitmap(img), p.link
	live := true
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Fill().Children(func() { a.boardStage(c, d, p, live, boardOwn, card, card.W) })
	}, int(room.W), int(room.H))
	tt.Frame()
	a.left = &leaving{page: page{kind: "direction", id: d.ID}, board: a.dirs.foldLook}
	a.dirs.held = nil // The live board is no longer available to the outgoing page.
	live = false
	tt.Frame()
	if got := tt.Image().RGBAAt(int(card.X+card.W/2), int(card.Y+card.H/2)); got != red {
		t.Fatalf("outgoing card changed from the held still to %v", got)
	}
}
