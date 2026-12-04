package app

import (
	"math"
	"testing"
	"time"
)

// A bar goes up with the page read down past where it starts, pixel for
// pixel, up to its height, and comes back as the page is scrolled up; a move
// the page was sent on leaves it; from the keys it goes, or comes, whole.
func TestTuckFollow(t *testing.T) {
	var b tuck
	at := time.Unix(0, 0)
	step := func(y float32, sent, keys bool, want float32) {
		t.Helper()
		at = at.Add(16 * time.Millisecond)
		b.follow(y, 200, 53, at, sent, keys)
		if b.by != want || b.away != (want >= 53) {
			t.Fatalf("at %v (sent %v, keys %v): pushed %v, away %v; want %v", y, sent, keys, b.by, b.away, want)
		}
	}
	step(150, false, false, 0)  // not past where it starts
	step(230, false, false, 30) // 30 past it
	step(400, false, false, 53) // all the way, no further
	step(390, false, false, 43) // scrolled up 10
	step(3000, true, false, 43) // a move it was sent on
	if b.way >= 0 || !b.wayAt.IsZero() {
		t.Fatalf("a move it was sent on turned the way the bar goes: %v, or is a scroll still going on: %v", b.way, b.wayAt)
	}
	step(3004, false, true, 43) // from the keys, 4 is no way yet
	step(3011, false, true, 53) // 11 one way is: gone whole
	at = at.Add(time.Second)    // a new scroll
	step(3000, false, true, 0)  // 11 up from the keys: back whole
}

// In the reader: read 20 past 200, the bar is 20 up; stopped there, it goes
// on away, the way the scroll went; scrolled up 30, it is 30 down; stopped,
// it comes back.
func TestBarFollowsTheScroll(t *testing.T) {
	_, tt, rp := openLobehub(t)
	scrollBy(tt, 180)
	for range 4 {
		tt.Scroll(700, 500, 0, 10)
		tt.Advance(16 * time.Millisecond)
	}
	near := func(got, want float32) bool { return math.Abs(float64(got-want)) <= 3 }
	if y, want := barTop(t, tt), -(rp.r.Scroll.Y - 200); !near(y, want) || rp.away {
		t.Fatalf("read to %v, the bar is at %v (away %v), not %v", rp.r.Scroll.Y, y, rp.away, want)
	}
	tt.Advance(time.Second)
	if y := barTop(t, tt); y != -53 || !rp.away {
		t.Fatalf("stopped part way, read down, the bar went to %v (away %v)", y, rp.away)
	}
	for range 3 {
		tt.Scroll(700, 500, 0, -10)
		tt.Advance(16 * time.Millisecond)
	}
	if y := barTop(t, tt); !near(y, -23) {
		t.Fatalf("scrolled up 30, the bar is at %v, not -23", y)
	}
	tt.Advance(time.Second)
	if y := barTop(t, tt); y != 0 || rp.away {
		t.Errorf("stopped part way, scrolled up, the bar went to %v (away %v)", y, rp.away)
	}
}

// One scroll after a pause: the bar is as far up as it pushed it, and goes
// on away once it stops. (The tester builds more than the one frame a
// scroll does in the window, so it does not show whether the frames that
// settle the bar are asked for; trackBar asks for them.)
func TestBarAfterAPause(t *testing.T) {
	_, tt, rp := openLobehub(t)
	scrollBy(tt, 150)
	tt.Advance(600 * time.Millisecond)
	tt.Scroll(700, 500, 0, 70)
	if y, want := barTop(t, tt), -(rp.r.Scroll.Y - 200); y < want-3 || y > want+3 {
		t.Fatalf("a frame after scrolling to %v, the bar is at %v, not %v", rp.r.Scroll.Y, y, want)
	}
	tt.Advance(600 * time.Millisecond)
	if y := barTop(t, tt); y != -53 || !rp.away {
		t.Errorf("600 ms after the scroll stopped part way, the bar is at %v (away %v)", y, rp.away)
	}
}

// A move the reader is sent on while the bar goes on its way, a link's
// target, does not turn it round.
func TestBarSentKeepsItsWay(t *testing.T) {
	a, tt, rp := openLobehub(t)
	scrollBy(tt, 180)
	for range 4 {
		tt.Scroll(700, 500, 0, 10)
		tt.Advance(16 * time.Millisecond)
	}
	rp.r.Jump(a.readers[lobehub].content.Headings[3].ID, false)
	tt.Frame()
	tt.Advance(time.Second)
	if y := barTop(t, tt); y != -53 || !rp.away {
		t.Errorf("sent to a heading while it went away, the bar is at %v (away %v)", y, rp.away)
	}
}
