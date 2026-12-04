package app

import (
	"cmp"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"trie/internal/theme"
)

// The first-run illustration keeps its dots in the scene. Its selection, the one amber
// part, rests on the favourite, ends on the terminal's face and loses no dot on the
// way; its still does not move. ONBOARD_PNG=<dir> also writes its frames there.
func TestOnboardArt(t *testing.T) {
	o := onboardScene()
	if len(o.amber) < 40 || len(o.answer) == 0 {
		t.Fatalf("a selection of %d dots, an answer of %d", len(o.amber), len(o.answer))
	}
	f := o.f
	fav := f.boxHull(obFX-1.5, obFY-1.5, obFavZ-3, obFX+obW+1.5, obFY+obD+1.5, obFavZ+3)
	face := []picPt{f.of(obFace(0, 0)), f.of(obFace(obTW, 0)), f.of(obFace(obTW, obTH)), f.of(obFace(0, obTH))}
	for _, j := range []float64{0, 0.2, 0.4, 0.6, 0.8, 1} {
		ds := onboardDots(1.3, j, false, nil)
		amber := 0
		for _, d := range ds {
			if d.x < 0 || d.x > 200 || d.y < 0 || d.y > onboardH {
				t.Errorf("j %.1f: a dot outside the scene at %.1f, %.1f", j, d.x, d.y)
			}
			if !d.amber {
				continue
			}
			amber++
			if j == 0 && !obInside(picPt{d.x, d.y}, fav, 0) {
				t.Errorf("at rest, a selection dot off the favourite at %.1f, %.1f", d.x, d.y)
			}
			if j == 1 && !obInside(picPt{d.x, d.y}, face, 0.5) {
				t.Errorf("at the end, a selection dot off the terminal at %.1f, %.1f", d.x, d.y)
			}
		}
		if amber != len(o.amber) {
			t.Errorf("j %.1f: %d amber dots of %d", j, amber, len(o.amber))
		}
	}
	if a, b := onboardDots(0.3, 0, true, nil), onboardDots(7.9, 0, true, nil); !slices.Equal(a, b) {
		t.Error("the still moves")
	}
	t.Logf("%d dots at rest, %d at the end", len(onboardDots(0, 0, false, nil)), len(onboardDots(0, 1, false, nil)))
	out := os.Getenv("ONBOARD_PNG")
	if out == "" {
		return
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	// A second at rest, the journey, and a second after it.
	const fps, w, wait = 30, 840, 1.0
	n := int((wait + onboardJourney + 1) * fps)
	for i := range n {
		sec := float64(i) / fps
		j := clamp01((sec - wait) / onboardJourney)
		writeScene(t, filepath.Join(out, fmt.Sprintf("f%03d.png", i)), onboardDots(sec, j, false, nil), w)
	}
	writeScene(t, filepath.Join(out, "rest.png"), onboardDots(0.9, 0, false, nil), w)
	writeScene(t, filepath.Join(out, "mid.png"), onboardDots(2, 0.42, false, nil), w)
	writeScene(t, filepath.Join(out, "end.png"), onboardDots(0.9, 1, false, nil), w)
	t.Logf("%d frames in %s", n, out)
}

// writeScene paints ds as paintScene does, on the panel's ground, w wide, into a PNG.
func writeScene(t *testing.T, path string, ds []sceneDot, w int) {
	t.Helper()
	h := int(math.Round(float64(w) * onboardH / 200))
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	g := theme.Elevated
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = g.R, g.G, g.B, 255
	}
	slices.SortStableFunc(ds, func(a, b sceneDot) int { return cmp.Compare(a.z, b.z) })
	k := float64(w) / 200
	ghost := theme.Muted.Mix(theme.Text, 0.7)
	for _, d := range ds {
		col := ghost
		switch {
		case d.amber:
			col = theme.Accent
		case !d.ghost:
			col = theme.Muted.Mix(theme.Text, float32(0.5*(1+clamp01(max(d.z, 0)+d.g)-clamp01(-d.z))))
		}
		if d.mix > 0 {
			col = col.Mix(theme.Accent, float32(d.mix))
		}
		col = col.Alpha(float32(clamp01(d.a)))
		blendDot(img, d.x*k, d.y*k, max(0.3, d.r*(1+0.3*d.z)*k), col)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}

// blendDot lays a round dot of radius rad at (cx, cy) over img, its edge antialiased.
func blendDot(img *image.RGBA, cx, cy, rad float64, col ui.Color) {
	b := img.Bounds()
	for y := max(b.Min.Y, int(cy-rad-1)); y <= min(b.Max.Y-1, int(cy+rad+1)); y++ {
		for x := max(b.Min.X, int(cx-rad-1)); x <= min(b.Max.X-1, int(cx+rad+1)); x++ {
			a := clamp01(rad+0.5-math.Hypot(float64(x)+0.5-cx, float64(y)+0.5-cy)) * float64(col.A) / 255
			if a <= 0 {
				continue
			}
			o := img.RGBAAt(x, y)
			mix := func(dst, src uint8) uint8 { return uint8(math.Round(float64(dst)*(1-a) + float64(src)*a)) }
			img.SetRGBA(x, y, color.RGBA{mix(o.R, col.R), mix(o.G, col.G), mix(o.B, col.B), 255})
		}
	}
}
