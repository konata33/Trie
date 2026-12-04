package app

import (
	"math"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// Content coming in under a page moves where the scale's needle stands for the same place: in the frame it comes the
// needle still shows where it was, then glides there on the follow spring (DESIGN.md Scrollbar 内容变长); under less
// motion it is there at once.
func TestRulerGlidesAsContentGrows(t *testing.T) {
	for _, reduce := range []bool{false, true} {
		a, _ := newTestApp(t)
		a.Reduce = reduce
		s := &ui.ScrollState{}
		s.Y, s.MaxY = 500, 1000
		tt := ui.NewTester(func(c *ui.Context) {
			a.area, a.scrolling = ui.Rect{W: 800, H: 600}, s
			a.scrollbar(c)
		}, 800, 600)
		tt.Frame()
		tt.Move(795, 100) // the scale is up under the pointer: away, its needle has nothing to glide for
		tt.Advance(time.Second)
		span := float32(600 - rulerTop - rulerBottom)
		was, to := rulerTop+span/2, rulerTop+span/4
		near := func(want float32) bool { return math.Abs(float64(a.ruler.needle-want)) < 0.5 }
		if !near(was) {
			t.Fatalf("reduce %v, before: the needle at %v, not %v", reduce, a.ruler.needle, was)
		}
		s.MaxY = 2000 // the list takes its next batch
		tt.Frame()
		switch {
		case reduce && !near(to):
			t.Fatalf("under less motion the needle should be at %v at once, not %v", to, a.ruler.needle)
		case !reduce && !near(was):
			t.Fatalf("the needle jumped to %v as the content came, rather than gliding from %v", a.ruler.needle, was)
		}
		if reduce {
			continue
		}
		tt.Advance(100 * time.Millisecond)
		if n := a.ruler.needle; n >= was-1 || n <= to+1 {
			t.Errorf("100 ms on, the needle should be on its way from %v to %v, not at %v", was, to, n)
		}
		tt.Advance(600 * time.Millisecond)
		if !near(to) {
			t.Errorf("the needle should have glided to %v, not %v", to, a.ruler.needle)
		}
	}
}
