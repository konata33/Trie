package app

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"

	"trie/internal/motion"
	"trie/internal/reader"
)

// The plotter keeps its dots: as many at any moment, all inside the scene,
// its amber ones all there; still, one picture. No part goes more than about
// three units a frame, and each round ends as the next begins, the schedule's
// end as its start.
func TestPictogramDirectionsPlotter(t *testing.T) {
	m := plotParts()
	total := m.starts[len(m.starts)-1]
	amber := func(ds []sceneDot) (n int) {
		for _, d := range ds {
			if d.amber {
				n++
			}
		}
		return n
	}
	prev := directionsScene(0, false, nil)
	want, wantAmber := len(prev), amber(prev)
	if wantAmber == 0 {
		t.Fatal("no amber dot")
	}
	worst, at := 0.0, 0.0
	bufs := [2][]sceneDot{prev}
	for k, s := 1, 1.0/30; s < total+3; k, s = k+1, s+1.0/30 {
		ds := directionsScene(s, false, bufs[k%2][:0]) // into the buffer prev is not in
		bufs[k%2] = ds
		if len(ds) != want {
			t.Fatalf("%d dots at %.2f s, %d at first", len(ds), s, want)
		}
		if n := amber(ds); n != wantAmber {
			t.Fatalf("%d amber dots at %.2f s, %d at first", n, s, wantAmber)
		}
		for i, d := range ds {
			if d.x < 0 || d.x > 200 || d.y < 0 || d.y > 160 {
				t.Fatalf("a dot outside the scene at %.1f, %.1f, %.2f s", d.x, d.y, s)
			}
			if mv := math.Hypot(d.x-prev[i].x, d.y-prev[i].y); mv > worst {
				worst, at = mv, s
			}
		}
		prev = ds
	}
	if worst > 3.2 {
		t.Errorf("a dot goes %.2f units in a frame, at %.2f s", worst, at)
	}
	if !slices.Equal(directionsScene(0, true, nil), directionsScene(9.3, true, nil)) {
		t.Error("the still moves")
	}
	for _, s := range m.starts[1:] {
		a, b := directionsScene(s-1e-3, false, nil), directionsScene(s+1e-3, false, nil)
		for i := range a {
			if math.Hypot(a[i].x-b[i].x, a[i].y-b[i].y) > 0.05 || math.Abs(a[i].a-b[i].a) > 0.05 || math.Abs(a[i].r-b[i].r) > 0.05 ||
				math.Abs(a[i].z-b[i].z) > 0.05 || math.Abs(a[i].g-b[i].g) > 0.05 {
				t.Errorf("dot %d jumps at the round starting %.2f s", i, s)
				break
			}
		}
	}
	// Drawing, the gantry only climbs: from the first stroke on, the pen never
	// goes back down the sheet.
	first := slices.IndexFunc(m.legs, func(g plotLeg) bool { return g.down })
	_, high, _ := m.pen(m.legs[first].t0)
	for u := m.legs[first].t0; u < m.drawn; u += 0.01 {
		_, y, _ := m.pen(u)
		if y > high+1e-9 {
			t.Fatalf("the gantry goes back down at %.2f s, %.3f past %.3f", u, y, high)
		}
		high = y
	}
	t.Logf("%d dots, %d amber, %d inked; the page drawn in %.1f s, a round %.1f s, the schedule %.1f s; at most %.2f units a frame, at %.2f s",
		want, wantAmber, len(m.ink), m.drawn, m.starts[1], total, worst, at)
}

// The pen stands up out of the carriage: what of it rises over the carriage's
// top shows, the pen down or lifted.
func TestPictogramDirectionsPenOverCarriage(t *testing.T) {
	m := plotParts()
	pen := slices.IndexFunc(m.parts, func(p plotSolid) bool { return p.moves == 2 })
	at := len(m.fixed) + len(m.grain) + len(m.ink) + len(m.shadow)
	for _, p := range m.parts[:pen] {
		at += len(p.ds)
	}
	over := 0
	for _, u := range []float64{m.still, m.legs[0].t0 + 0.3} { // down, and lifted on its way to the first stroke
		_, _, lift := m.pen(u)
		ds := directionsScene(0, true, nil)
		if u != m.still {
			ds = directionsScene(u, false, nil)
		}
		for i, z := range m.parts[pen].zs {
			if z+lift*plotLift > plotCarTop+0.1 {
				over++
				if ds[at+i].a == 0 {
					t.Errorf("the pen's dot %d, %.2f over the carriage's top, is hidden (lift %.2f)", i, z+lift*plotLift-plotCarTop, lift)
				}
			}
		}
	}
	if over == 0 {
		t.Fatal("no dot of the pen stands over the carriage")
	}
}

// Held still, the page is whole, every dot of it inked, and the plotter is
// home, its pen lifted.
func TestPictogramDirectionsStillWhole(t *testing.T) {
	m := plotParts()
	ds := directionsScene(0, true, nil)
	for i, k := range m.ink {
		d := ds[len(m.fixed)+len(m.grain)+i]
		if r := d.r * (1 + 0.3*d.z); math.Abs(r-k.r[0]) > 0.01 {
			t.Fatalf("dot %d of the page is %.3f across, inked %.3f", i, r, k.r[0])
		}
	}
	x, y, lift := m.pen(m.still)
	if math.Hypot(x-plotHomeX, y-plotHomeY-plotReach) > 1e-6 || lift != 1 {
		t.Errorf("the pen is at %.2f, %.2f lifted %.2f, not home", x, y, lift)
	}
}

// Fresh ink glows for Glow and is settled after it.
func TestPictogramDirectionsInkSettles(t *testing.T) {
	m := plotParts()
	glow, base := motion.Plotter.Glow.Seconds(), len(m.fixed)+len(m.grain)
	settled := 0
	var buf []sceneDot
	for i := 0; i < len(m.ink); i += 23 { // a sample, every few
		k := m.ink[i]
		buf = directionsScene(k.t+glow+0.02, false, buf[:0])
		d := buf[base+i]
		if d.a < 0.99 {
			continue // under the machine
		}
		want := plotDot(k.x, k.y, k.r[0], k.b[0], 1)
		if r := d.r * (1 + 0.3*d.z); math.Abs(r-k.r[0]) > 0.01 || math.Abs(d.g-want.g) > 0.01 {
			t.Fatalf("dot %d, %.2f s after the pen, is %.3f across and lit %.3f; settled, %.3f and %.3f", i, glow+0.02, r, d.g, k.r[0], want.g)
		}
		settled++
	}
	if settled == 0 {
		t.Fatal("no dot to look at")
	}
}

// TestPictogramDirectionsShots writes the plotter: alone, beside the other
// empty pages, each round's page, a frame every quarter second through a
// round, frames for a GIF, and the 方向 tab it stands on: PLOTTER_SHOTS=dir.
func TestPictogramDirectionsShots(t *testing.T) {
	dir := os.Getenv("PLOTTER_SHOTS")
	if dir == "" {
		t.Skip("PLOTTER_SHOTS not set")
	}
	must(t, os.MkdirAll(filepath.Join(dir, "gif"), 0o755))
	m, pm := plotParts(), motion.Plotter
	round := m.starts[1]
	shown := m.drawn + (pm.Lift + pm.Lag + pm.Home).Seconds() + 0.6
	seconds := func(s float64) time.Duration { return time.Duration(s * float64(time.Second)) }
	still := ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}}
	row := pictogramView("favorites", "mailbox", "directions")
	for _, scale := range []float32{1, 2} {
		tt := ui.NewTesterWith(pictogramView("directions"), 200, 168, still)
		tt.SetScale(scale)
		tt.Frame()
		savePNG(t, filepath.Join(dir, fmt.Sprintf("alone-still-%gx.png", scale)), tt.Image())
		tt = ui.NewTesterWith(row, 608, 168, still)
		tt.SetScale(scale)
		tt.Frame()
		savePNG(t, filepath.Join(dir, fmt.Sprintf("beside-still-%gx.png", scale)), tt.Image())
		for name, at := range map[string]float64{"drawing": m.drawn * 0.55, "shown": shown} {
			tt = ui.NewTester(row, 608, 168)
			tt.SetScale(scale)
			tt.Frame()
			tt.Advance(seconds(at))
			savePNG(t, filepath.Join(dir, fmt.Sprintf("beside-%s-%gx.png", name, scale)), tt.Image())
		}
	}
	for i := range plotPics {
		tt := ui.NewTester(pictogramView("directions"), 200, 168)
		tt.SetScale(2)
		tt.Frame()
		tt.Advance(seconds(m.starts[i] + shown))
		savePNG(t, filepath.Join(dir, fmt.Sprintf("shown-%d-2x.png", i)), tt.Image())
	}
	for _, scale := range []float32{1, 2} {
		tt := ui.NewTester(pictogramView("directions"), 200, 168)
		tt.SetScale(scale)
		tt.Frame()
		var frames []*image.RGBA
		for range int(round/0.25) + 1 {
			frames = append(frames, tt.Image())
			tt.Advance(250 * time.Millisecond)
		}
		plotterSheet(t, filepath.Join(dir, fmt.Sprintf("frames-%gx.png", scale)), frames, 10)
	}
	tt := ui.NewTester(pictogramView("directions"), 200, 168)
	tt.SetScale(2)
	tt.Frame()
	for i := range int(round * 15) {
		savePNG(t, filepath.Join(dir, "gif", fmt.Sprintf("%04d.png", i)), tt.Image())
		tt.Advance(time.Second / 15)
	}

	// The 方向 tab with nothing on it.
	noClaude(t)
	reader.RegisterSerif()
	defer i18n.SetLocaleFunc(func() string { return "zh-Hans" })
	shoot := func(loc string, scale float32, still bool, after time.Duration, name string) {
		i18n.SetLocaleFunc(func() string { return loc })
		a, _ := newTestApp(t)
		a.Reduce = still
		tt := ui.NewTester(a.View, 1280, 850)
		tt.SetScale(scale)
		if loc == "en" {
			tt.SetLocale("en")
		}
		settle(tt)
		tt.Key(ui.Cmd, ui.Key4)
		settle(tt)
		tt.Move(1270, 840)
		tt.Advance(after)
		tt.Frame()
		savePNG(t, filepath.Join(dir, name+".png"), tt.Image())
	}
	shoot("zh-Hans", 2, true, 2*time.Second, "page-still-2x")
	shoot("zh-Hans", 1, true, 2*time.Second, "page-still-1x")
	shoot("zh-Hans", 2, false, 8*time.Second, "page-moving-2x")
	shoot("en", 2, true, 2*time.Second, "page-en-2x")
}

// plotterSheet lays frames out in cols columns.
func plotterSheet(t *testing.T, path string, frames []*image.RGBA, cols int) {
	w, h := frames[0].Bounds().Dx(), frames[0].Bounds().Dy()
	const gap = 4
	rows := (len(frames) + cols - 1) / cols
	out := image.NewRGBA(image.Rect(0, 0, cols*w+(cols-1)*gap, rows*h+(rows-1)*gap))
	draw.Draw(out, out.Bounds(), image.NewUniform(color.RGBA{0x30, 0x30, 0x30, 0xff}), image.Point{}, draw.Src)
	for i, f := range frames {
		at := image.Pt((i%cols)*(w+gap), (i/cols)*(h+gap))
		draw.Draw(out, f.Bounds().Add(at), f, image.Point{}, draw.Src)
	}
	savePNG(t, path, out)
}
