package app

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"trie/internal/motion"
)

// Under less motion nothing on a direction's page moves to show a change; it fades instead: the round button's arrow and
// square cross-fade where they are, what comes up into place as the page opens fades in where it is, a round's steps
// fade in where they come, and the amber light on the scale fades out where it was as it fades in where it goes. By the
// pointer, the arrow's dots walk into the square, things come up from below and the light slides.
func TestDirectionLessMotion(t *testing.T) {
	at := func(ps [11][2]float32, d markDot) bool {
		return slices.ContainsFunc(ps[:], func(p [2]float32) bool { return p[0] == d.x && p[1] == d.y })
	}
	for _, k := range []float32{0.25, 0.5, 0.75} {
		// A pair a dot: the arrow's, fading where it is, and the square's, coming in where it is.
		for i, d := range sendStopDots(k, true) {
			want, a := sendDots[i/2], 1-k
			if i%2 == 1 {
				want, a = stopDots[i/2], k
			}
			if d.x != want[0] || d.y != want[1] || d.a != a {
				t.Errorf("under less motion, %v of the way, dot %d is at (%g, %g) showing %g, not at %v showing %g", k, i, d.x, d.y, d.a, want, a)
			}
		}
		if !slices.ContainsFunc(sendStopDots(k, false), func(d markDot) bool { return !at(sendDots, d) && !at(stopDots, d) }) {
			t.Errorf("by the pointer, %v of the way, no dot walks", k)
		}
	}

	if o, below := comeUpLook(0.5, true); o != 0.5 || below != 0 {
		t.Errorf("under less motion, half come up shows %g, %g below", o, below)
	}
	if _, below := comeUpLook(0.5, false); below <= 0 {
		t.Error("by the pointer, half come up is in its place already")
	}
	rise := ui.ElementTransition{Animation: &motion.Carry, Enter: &ui.Motion{Y: 4}} // a step coming (stepRow)
	if e := motion.Still(rise).Enter; e == nil || e.Y != 0 || e.Opacity != 0 {
		t.Errorf("under less motion, a step comes in from %+v", e)
	}

	// The amber light on round 1, its line moving from 10 down the scale to 20 as the conversation's layout moves: it
	// rides on it, nothing fading.
	a := &App{Reduce: true}
	target, round := float32(10), 1
	var lit float32
	var was litDot
	tt := ui.NewTester(func(c *ui.Context) {
		rail := ui.Box(c.Key("rail")).Size(10, 10)
		lit, was = a.litFades(c, rail, target, round), a.litWas(c, rail)
	}, 100, 100)
	tt.Frame()
	target = 20
	tt.Frame()
	if lit != 20 || was.a != 0 {
		t.Errorf("under less motion, its line moved, the light is at %g, and one fading at %g by %g", lit, was.y, was.a)
	}
	// Then going to round 2, at 50.
	target, round = 50, 2
	tt.Frame()
	tt.Advance(motion.FadeIn / 2)
	if lit != 50 || was.y != 20 || was.a <= 0 || was.a >= 1 {
		t.Errorf("under less motion, halfway the light is at %g, and fading at %g by %g", lit, was.y, was.a)
	}
	tt.Advance(motion.FadeIn)
	if lit != 50 || was.a != 0 {
		t.Errorf("under less motion, the light rests at %g, and shows at %g by %g", lit, was.y, was.a)
	}
}
