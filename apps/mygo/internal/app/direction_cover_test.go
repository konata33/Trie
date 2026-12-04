package app

import (
	"image"
	"image/color"
	"testing"

	"trie/internal/theme"
)

// An old cover, cut while the board stood on the window's ground, shows that ground as the card's surface; the board's
// own colours stay.
func TestDirectionOldCoverGround(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 3, 1))
	w := theme.Window
	img.Set(0, 0, color.RGBA{w.R, w.G, w.B, 255})
	img.Set(1, 0, color.RGBA{w.R + 1, w.G + 1, w.B + 1, 255})
	img.Set(2, 0, color.RGBA{200, 40, 30, 255})
	out := liftGround(img)
	s := theme.Surface
	for x, want := range []color.RGBA{{s.R, s.G, s.B, 255}, {s.R, s.G, s.B, 255}, {200, 40, 30, 255}} {
		if got := out.RGBAAt(x, 0); got != want {
			t.Errorf("pixel %d is %v, not %v", x, got, want)
		}
	}
}
