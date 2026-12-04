//go:build darwin

package video

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// testdata/h264.mp4 and hevc.mp4 are six 64×48 frames of solid colours, made
// with ffmpeg: red, green, blue at 0, 0.1 and 0.2 s, white at 0.3 s shown
// until 0.5 s, then black and yellow, the video ending at 0.7 s; the H.264
// one has B-frames, decoded out of order.
var clip = []struct {
	c color.RGBA
	d time.Duration
}{
	{color.RGBA{255, 0, 0, 255}, 100 * time.Millisecond},
	{color.RGBA{0, 255, 0, 255}, 100 * time.Millisecond},
	{color.RGBA{0, 0, 255, 255}, 100 * time.Millisecond},
	{color.RGBA{255, 255, 255, 255}, 200 * time.Millisecond},
	{color.RGBA{0, 0, 0, 255}, 100 * time.Millisecond},
	{color.RGBA{255, 255, 0, 255}, 100 * time.Millisecond},
}

func near(a, b color.RGBA) bool {
	d := func(x, y uint8) bool { return int(x)-int(y) < 8 && int(y)-int(x) < 8 }
	return d(a.R, b.R) && d(a.G, b.G) && d(a.B, b.B) && a.A == b.A
}

// The frames come in presentation order, each timed until the next, and
// again after Rewind.
func TestFrames(t *testing.T) {
	for _, name := range []string{"h264.mp4", "hevc.mp4"} {
		d, err := Open(filepath.Join("testdata", name), 0, 0)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if w, h := d.Size(); w != 64 || h != 48 {
			t.Errorf("%s is %d×%d", name, w, h)
		}
		for round := range 2 {
			for i, want := range clip {
				f, err := d.Next()
				if err != nil {
					t.Fatalf("%s, round %d, frame %d: %v", name, round, i, err)
				}
				px := f.Image.At(32, 24).(color.RGBA)
				if !near(px, want.c) || f.Duration != want.d {
					t.Errorf("%s, round %d, frame %d: %v for %v, want %v for %v", name, round, i, px, f.Duration, want.c, want.d)
				}
			}
			if _, err := d.Next(); err != io.EOF {
				t.Fatalf("%s, round %d: after the last frame, %v", name, round, err)
			}
			if p := d.Progress(); p < 0.85 || p > 0.86 {
				t.Errorf("%s: the last frame begins %.3f of the way", name, p)
			}
			if err := d.Rewind(); err != nil {
				t.Fatalf("%s: rewind: %v", name, err)
			}
		}
		d.Close()
		if _, err := d.Next(); err == nil {
			t.Errorf("%s decodes after Close", name)
		}
	}
}

// Frames come scaled down by the system to cover the box they show in, and
// never larger than the video.
func TestScaled(t *testing.T) {
	for _, k := range []struct{ boxW, boxH, w, h int }{{32, 24, 32, 24}, {40, 10, 40, 30}, {128, 96, 64, 48}} {
		d, err := Open("testdata/hevc.mp4", k.boxW, k.boxH)
		if err != nil {
			t.Fatal(err)
		}
		f, err := d.Next()
		if err != nil {
			t.Fatal(err)
		}
		if b := f.Image.Bounds(); b.Dx() != k.w || b.Dy() != k.h {
			t.Errorf("for %d×%d: %v, want %d×%d", k.boxW, k.boxH, b, k.w, k.h)
		}
		if px := f.Image.At(k.w/2, k.h/2).(color.RGBA); !near(px, clip[0].c) {
			t.Errorf("for %d×%d: %v", k.boxW, k.boxH, px)
		}
		d.Close()
	}
}

// A file cut short or not a video at all fails, at Open or at its first
// frame, rather than playing nothing.
func TestBroken(t *testing.T) {
	good, err := os.ReadFile("testdata/h264.mp4")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for name, data := range map[string][]byte{"cut.mp4": good[:1000], "noise.mp4": good[len(good)-900:], "empty.mp4": nil} {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, data, 0o644); err != nil {
			t.Fatal(err)
		}
		d, err := Open(path, 0, 0)
		if err == nil {
			_, err = d.Next()
			d.Close()
		}
		if err == nil || err == io.EOF {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// The stills crowd where a film changes: a short flurry in a long hold gets most of them, the hold still shows, and
// the first and last frames are always kept; a film that never changes keeps those two; one with few frames keeps all.
func TestPickStills(t *testing.T) {
	var times []time.Duration
	var change []float64
	for i := range 600 { // 10 s at 60 fps, still but for a flurry from 4 s to 4.5 s
		times = append(times, time.Duration(i)*time.Second/60)
		c := 0.0
		if i >= 240 && i < 270 {
			c = 0.05
		}
		change = append(change, c)
	}
	keep := pickStills(times, change, 10*time.Second, 16)
	if len(keep) > 16 || keep[0] != 0 || keep[len(keep)-1] != 599 {
		t.Fatalf("kept %v", keep)
	}
	flurry, after := 0, 0
	for _, i := range keep {
		switch {
		case i >= 240 && i <= 270:
			flurry++
		case i > 300:
			after++
		}
	}
	if flurry < 8 || after == 0 {
		t.Errorf("the flurry has %d stills, the hold after it %d: %v", flurry, after, keep)
	}
	if k := pickStills(times, make([]float64, 600), 10*time.Second, 16); len(k) != 2 {
		t.Errorf("a still film keeps %v", k)
	}
	if k := pickStills(times[:5], change[:5], 100*time.Millisecond, 16); len(k) != 5 {
		t.Errorf("a short film keeps %v", k)
	} // A cut at 5 s in a film that barely moves: the frame before it and the one after, not a run after it.
	cut := make([]float64, 600)
	for i := range cut {
		cut[i] = 0.001
	}
	cut[300] = 0.9
	k := pickStills(times, cut, 10*time.Second, 16)
	if !slices.Contains(k, 299) || !slices.Contains(k, 300) || slices.Contains(k, 301) || slices.Contains(k, 302) {
		t.Errorf("a cut keeps %v", k)
	}
}

// Every change of the test clip is a still, at the time it shows, and the sheet lays them out in rows of four.
func TestStills(t *testing.T) {
	for _, name := range []string{"h264.mp4", "hevc.mp4"} {
		dir := filepath.Join(t.TempDir(), "frames")
		film, err := Frames(context.Background(), filepath.Join("testdata", name), dir, StillsMost)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if film.W != 64 || film.H != 48 || film.Length != 700*time.Millisecond || len(film.Stills) != len(clip) {
			t.Fatalf("%s: %+v", name, film)
		}
		var at time.Duration
		for i, w := range clip {
			st := film.Stills[i]
			if st.At != at || st.File != fmt.Sprintf("%02d-%.2fs.jpg", i+1, at.Seconds()) {
				t.Errorf("%s: still %d is %+v", name, i, st)
			}
			img := decodeJPEG(t, filepath.Join(dir, st.File))
			r, g, b, _ := img.At(32, 24).RGBA()
			if px := (color.RGBA{uint8(r >> 8), uint8(g >> 8), uint8(b >> 8), 255}); !near(px, w.c) {
				t.Errorf("%s: %s is %v, want %v", name, st.File, px, w.c)
			}
			at += w.d
		}
		if sheet := decodeJPEG(t, filepath.Join(dir, "sheet.jpg")).Bounds(); sheet.Dx() != 4*480+3*4 || sheet.Dy() != 2*360+4 {
			t.Errorf("%s: the sheet is %v", name, sheet)
		}
	}
	dir := filepath.Join(t.TempDir(), "frames")
	if _, err := Frames(context.Background(), "frames.go", dir, StillsMost); err == nil {
		t.Error("a Go file gives stills")
	}
	if _, err := os.Stat(dir); err == nil {
		t.Error("a file that gives no stills left a folder")
	}
}

func decodeJPEG(t *testing.T, path string) image.Image {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	img, err := jpeg.Decode(f)
	if err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	return img
}
