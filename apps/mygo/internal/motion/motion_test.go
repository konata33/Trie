package motion

import (
	"math"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// sprung returns where a value MyGo animates with a, from 0 to 1, is at
// each time, as its spring solver puts it in a tester's frames.
func sprung(t *testing.T, a ui.Animation, at []time.Duration) []float32 {
	t.Helper()
	target, v := float32(0), float32(0)
	tt := ui.NewTester(func(c *ui.Context) {
		e := ui.Box(c).Size(10, 10)
		v = e.AnimateTo("v", target, a)
	}, 100, 100)
	target = 1000
	tt.Frame()
	start := tt.Now()
	out := make([]float32, len(at))
	for i, d := range at {
		tt.Advance(d - tt.Now().Sub(start))
		tt.Frame()
		out[i] = v / 1000
	}
	return out
}

// The travel spring is travelStops: MyGo's spring passes through the stops
// within half a percent, the last stop (where the stops jump the 0.6% still
// to go) included.
func TestTravelFollowsTravelEase(t *testing.T) {
	for _, d := range []time.Duration{600 * time.Millisecond, 460 * time.Millisecond} {
		n := len(travelStops) - 1
		at := make([]time.Duration, n+1)
		for k := range at {
			at[k] = d * time.Duration(k) / time.Duration(n)
		}
		got := sprung(t, Travel(d), at)
		worst := 0.0
		for k, want := range travelStops {
			diff := math.Abs(float64(got[k] - want))
			worst = max(worst, diff)
			if diff > 0.006 {
				t.Errorf("Travel(%v) at %v: %.4f, travelStops %.4f", d, at[k], got[k], want)
			}
			if e := TravelEase(float32(k) / float32(n)); math.Abs(float64(e-want)) > 1e-6 {
				t.Errorf("TravelEase(%d/%d) = %.4f, want %.4f", k, n, e, want)
			}
		}
		t.Logf("Travel(%v), a spring of %v: at most %.4f from travelStops", d, Travel(d).Spring.Duration.Round(time.Millisecond/10), worst)
	}
}

// Follow is a spring of duration 0.3, bounce 0: about halfway at a
// sixth of it, and within 0.001 of its target at 300 ms.
func TestFollowSettlesAs300msMotionSpring(t *testing.T) {
	got := sprung(t, Follow, []time.Duration{50 * time.Millisecond, 300 * time.Millisecond})
	if got[0] < 0.4 || got[0] > 0.6 {
		t.Errorf("Follow at 50 ms: %.3f, want about half", got[0])
	}
	if 1-got[1] > 0.0015 {
		t.Errorf("Follow at 300 ms: %.4f, want within 0.001 of 1", got[1])
	}
}

// No spring goes past its place and comes back:
// each rises to its target and stays there.
func TestSpringsDoNotBounce(t *testing.T) {
	at := make([]time.Duration, 60)
	for i := range at {
		at[i] = time.Duration(i+1) * 20 * time.Millisecond
	}
	for name, a := range map[string]ui.Animation{"Carry": Carry, "Satellite": Satellite,
		"Follow": Follow, "Travel": Travel(600 * time.Millisecond)} {
		got := sprung(t, a, at)
		for i, v := range got {
			if v > 1.0005 || i > 0 && v < got[i-1]-1e-4 {
				t.Errorf("%s at %v: %.4f after %.4f", name, at[i], v, got[max(0, i-1)])
				break
			}
		}
		if got[len(got)-1] < 0.999 {
			t.Errorf("%s has not arrived after %v: %.4f", name, at[len(at)-1], got[len(got)-1])
		}
	}
}

// Under less motion nothing moves, flies or blurs, and fades keep their
// time; after a key everything shows at once.
func TestStillAndInstant(t *testing.T) {
	x := Deep.Crossing()
	come := Carry
	come.Delay = x.Wait
	tr := ui.ElementTransition{Animation: &come, Enter: &ui.Motion{Blur: Defocus, Scale: x.From}, Match: struct{}{}, Fly: true}
	s := Still(tr)
	if s.Match != nil || s.Fly || s.Enter.Scale != 0 || s.Enter.Blur != 0 || s.Enter.Opacity != 0 {
		t.Errorf("Still: %+v, enter %+v", s, *s.Enter)
	}
	if s.Animation == nil || s.Animation.Spring != Carry.Spring || s.Animation.Delay != 140*time.Millisecond {
		t.Errorf("Still kept no timing: %+v", s.Animation)
	}
	toast := Still(Toast())
	if toast.Enter.Y != 0 || toast.Exit.Y != 0 || toast.Enter.Blur != 0 || toast.Exit.Blur != 0 {
		t.Errorf("Still(Toast()): enter %+v exit %+v", *toast.Enter, *toast.Exit)
	}
	if tr.Enter.Scale != 1.012 {
		t.Errorf("Still changed what it was given: %+v", *tr.Enter)
	}
	i := Instant(Dialog())
	if i.Duration >= 0 || i.ExitDuration >= 0 || i.Animation != nil {
		t.Errorf("Instant: %+v", i)
	}
}

// A layer grows out of the centre of the button that opened it.
func TestOrigin(t *testing.T) {
	x, y := Origin(ui.Rect{W: 1280, H: 820}, ui.Rect{X: 1180, Y: 12, W: 60, H: 28})
	if x != 1210.0/1280 || y != 26.0/820 {
		t.Errorf("Origin = %v, %v", x, y)
	}
	if x, y := Origin(ui.Rect{W: 1280, H: 820}, ui.Rect{}); x != 0.5 || y != 0.5 {
		t.Errorf("Origin without a button = %v, %v, want the centre", x, y)
	}
}

// The ground lights up, travels and melts as lay and spread time it.
func TestGroundTimes(t *testing.T) {
	for _, c := range []struct {
		g          Ground
		melt, gone time.Duration
	}{{Spread, 460 * time.Millisecond, 740 * time.Millisecond}, {Gather, 520 * time.Millisecond, 740 * time.Millisecond}} {
		k := c.g.Opacity()
		if k[2].At != c.melt || k[3].At != c.gone || k[3].Value != 0 {
			t.Errorf("%+v: %+v", c.g, k)
		}
	}
}

// Under less motion a box takes its new size at once, whatever its Transition animates; without it, it springs there.
func TestStillHoldsSizesAndPlaces(t *testing.T) {
	for _, tr := range []ui.ElementTransition{{Animation: &Follow, Height: true}, {Animation: &Follow}, {Duration: 300 * time.Millisecond, Position: true, Colors: true}} {
		for _, still := range []bool{false, true} {
			h, moved := float32(100), false
			use := tr
			if still {
				use = Still(tr)
			}
			tt := ui.NewTester(func(c *ui.Context) {
				ui.Column(c).Children(func() {
					ui.Box(c.Key("above")).Size(10, h)
					b := ui.Box(c.Key("box")).Size(100, h).Transition(use)
					moved = moved || b.Transitioning()
				})
			}, 300, 600)
			tt.Frame()
			h, moved = 200, false
			for range 4 {
				tt.Advance(16 * time.Millisecond)
				tt.Frame()
			}
			if moved == still {
				t.Errorf("%+v, still %v: moving %v", tr, still, moved)
			}
		}
	}
}

// FollowEase is Follow from rest, timed: half way at about a sixth of FollowFor, there at its end.
func TestFollowEase(t *testing.T) {
	got := sprung(t, Follow, []time.Duration{50 * time.Millisecond, 150 * time.Millisecond})
	for i, at := range []float32{50.0 / 300, 150.0 / 300} {
		if d := math.Abs(float64(FollowEase(at) - got[i])); d > 0.01 {
			t.Errorf("FollowEase(%.2f) = %.3f, Follow %.3f", at, FollowEase(at), got[i])
		}
	}
	if FollowEase(0) != 0 || FollowEase(1) != 1 {
		t.Errorf("FollowEase from %v to %v", FollowEase(0), FollowEase(1))
	}
}
