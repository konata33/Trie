//go:build darwin

package video

import (
	"context"
	"image"
	"image/color"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// testdata/turned.mp4 is three 64×48 frames, black with a red block of 16×12 at the top left as stored, made with
// ffmpeg (-display_rotation -90): its track's matrix turns it a quarter clockwise to show, as a phone stores a film it
// took held upright, which AVFoundation shows 48×64 with the block at the top right.

// A film stored on its side gives its stills as it shows, upright, at the size it shows at, on its sheet too.
func TestStillsUpright(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "frames")
	film, err := Frames(context.Background(), filepath.Join("testdata", "turned.mp4"), dir, StillsMost)
	if err != nil {
		t.Fatal(err)
	}
	if film.W != 48 || film.H != 64 || film.StillW != 48 || film.StillH != 64 || len(film.Stills) != 3 {
		t.Fatalf("%+v", film)
	}
	img := decodeJPEG(t, filepath.Join(dir, film.Stills[0].File))
	red := func(x, y int) bool {
		r, g, _, _ := img.At(x, y).RGBA()
		return r>>8 > 150 && g>>8 < 100
	}
	if b := img.Bounds(); b.Dx() != 48 || b.Dy() != 64 || !red(42, 6) || red(6, 6) || red(6, 58) {
		t.Errorf("the still is %v, red at the top right %v, top left %v, bottom left %v", b, red(42, 6), red(6, 6), red(6, 58))
	}
	if sheet := decodeJPEG(t, filepath.Join(dir, "sheet.jpg")).Bounds(); sheet.Dx() != 3*360+2*4 || sheet.Dy() != 480 {
		t.Errorf("the sheet is %v", sheet)
	}
}

// A turn moves a frame's top left corner as AVFoundation shows it: a quarter clockwise to the top right, a quarter
// the other way to the bottom left, a half to the bottom right; a matrix that is no turn leaves the frame as it is.
func TestTurnUpright(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 4, 2))
	src.Set(0, 0, color.RGBA{255, 0, 0, 255})
	for _, tc := range []struct {
		t          turn
		w, h, x, y int
	}{
		{turn{0, 1, -1, 0}, 2, 4, 1, 0},
		{turn{0, -1, 1, 0}, 2, 4, 0, 3},
		{turn{-1, 0, 0, -1}, 4, 2, 3, 1},
		{turn{1, 0, 0, 1}, 4, 2, 0, 0},
		{turn{2, 0, 0, 2}, 4, 2, 0, 0},
		{turn{1, 1, -1, 1}, 4, 2, 0, 0},
		{turn{}, 4, 2, 0, 0},
	} {
		out := tc.t.upright(src)
		if b := out.Bounds(); b.Dx() != tc.w || b.Dy() != tc.h || out.At(tc.x, tc.y) != (color.RGBA{255, 0, 0, 255}) {
			t.Errorf("%+v: %v, the corner at %d,%d is %v", tc.t, b, tc.x, tc.y, out.At(tc.x, tc.y))
		}
	}
}

// A cut to the last frame keeps the frame before it, the state the film leaves, as any cut does: a place is kept for
// it, however few stills there are.
func TestPickStillsCutAtEnd(t *testing.T) {
	const n = 100
	times, change := make([]time.Duration, n), make([]float64, n)
	for i := range n {
		times[i] = time.Duration(i) * time.Second / 10
	}
	change[n-2] = 0.015 // a detail changes just before the cut
	change[n-1] = 1
	if got := pickStills(times, change, 10*time.Second, 16); !slices.Contains(got, n-2) || got[len(got)-1] != n-1 || len(got) > 16 {
		t.Errorf("a cut on the last frame keeps %v", got)
	}
	if got := pickStills(times, change, 10*time.Second, 3); !slices.Equal(got, []int{0, n - 2, n - 1}) {
		t.Errorf("three stills of a film that cuts on its last frame: %v", got)
	}
}
