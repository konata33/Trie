//go:build darwin

package video

import (
	"image"
	"path/filepath"
	"testing"
)

// A film stored on its side plays upright (testdata/turned.mp4, frames_darwin_test.go): OpenUpright gives its frames
// as it shows, 48×64 with the block at the top right, at their own size and scaled to cover a box as they show,
// again after Rewind; a film stored upright plays as it is stored.
func TestPlayUpright(t *testing.T) {
	red := func(img image.Image, x, y int) bool {
		r, g, _, _ := img.At(x, y).RGBA()
		return r>>8 > 150 && g>>8 < 100
	}
	for _, k := range []struct{ boxW, boxH, w, h int }{{0, 0, 48, 64}, {24, 24, 24, 32}} {
		d, err := OpenUpright(filepath.Join("testdata", "turned.mp4"), k.boxW, k.boxH)
		if err != nil {
			t.Fatal(err)
		}
		if w, h := d.Size(); w != k.w || h != k.h {
			t.Errorf("for %d×%d the frames are %d×%d, want %d×%d", k.boxW, k.boxH, w, h, k.w, k.h)
		}
		for round := range 2 {
			f, err := d.Next()
			if err != nil {
				t.Fatalf("for %d×%d, round %d: %v", k.boxW, k.boxH, round, err)
			}
			img, w, h := f.Image, k.w, k.h
			if b := img.Bounds(); b.Dx() != w || b.Dy() != h {
				t.Fatalf("for %d×%d, round %d: a frame of %v, want %d×%d", k.boxW, k.boxH, round, b, w, h)
			}
			if !red(img, w*7/8, h/8) || red(img, w/8, h/8) || red(img, w/8, h*7/8) {
				t.Errorf("for %d×%d, round %d: red at the top right %v, top left %v, bottom left %v", k.boxW, k.boxH, round,
					red(img, w*7/8, h/8), red(img, w/8, h/8), red(img, w/8, h*7/8))
			}
			if err := d.Rewind(); err != nil {
				t.Fatal(err)
			}
		}
		d.Close()
	}
	d, err := OpenUpright(filepath.Join("testdata", "h264.mp4"), 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	f, err := d.Next()
	if err != nil {
		t.Fatal(err)
	}
	if b := f.Image.Bounds(); b.Dx() != 64 || b.Dy() != 48 || !red(f.Image, 32, 24) {
		t.Errorf("a film stored upright plays as %v, red %v", b, red(f.Image, 32, 24))
	}
}
