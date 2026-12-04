package app

import (
	"time"

	"github.com/egoist/mygo/ui"

	"trie/internal/motion"
)

// tuck is a bar held at the top of a page that reading pushes out of the
// way (PAGES.md 阅读器, 类别页): reading down past where it starts, the bar
// goes up with the page, pixel for pixel, out of sight; scrolling up brings
// it back the same way. A scroll that stops with the bar part way leaves it
// to go on, to the end that scroll went towards, or to the nearer end after
// a scroll of no more than 6 either way.
type tuck struct {
	by    float32   // how far up the scroll has pushed it, 0 to its height
	away  bool      // pushed all the way up, out of sight
	lastY float32   // the page's scroll as last seen
	way   float32   // how far this scroll has gone one way
	wayAt time.Time // when it last moved
}

// scrollGap is how long a scroll may pause and stay one scroll.
const scrollGap = 160 * time.Millisecond

// follow takes the page scrolled to y at now, the bar h high and pushed only
// as far as the page goes past from. A move the page was sent on (the saved
// place, a heading) is not reading: it leaves the bar as it is, going on the
// way it went, and the next scroll starts a way of its own. From the keys
// the bar is there or gone at once: past 6 one way it goes, or comes.
func (t *tuck) follow(y, from, h float32, now time.Time, sent, keys bool) {
	last := t.lastY
	t.lastY = y
	delta := y - last
	if sent {
		t.wayAt = time.Time{}
		return
	}
	if delta == 0 {
		return
	}
	// One scroll's way: the frames of a gesture going one way add up, as a
	// scroll event's delta does in the browser, whatever the frame rate.
	if delta*t.way < 0 || now.Sub(t.wayAt) > scrollGap {
		t.way = 0
	}
	t.way, t.wayAt = t.way+delta, now
	switch {
	case keys && t.way > 6 && y > from:
		t.by = h
	case keys && t.way < -6:
		t.by = 0
	case keys:
	case delta > 0:
		t.by = min(h, t.by+max(0, y-max(last, from)))
	default:
		t.by = max(0, t.by+delta)
	}
	t.away = t.by >= h
}

// stand is where e, the bar, h high, stands in this frame: up by y, op opaque.
// While the page scrolls it is where the scroll pushed it; once the scroll
// stops it goes on to its end along the following spring; held (a control in
// it has the focus, its panel is open), it comes down. At once from the keys
// (instant); under less motion it fades where it is.
func (t *tuck) stand(c *ui.Context, e ui.Element, h float32, held, instant, still bool) (y, op float32) {
	now := c.Now()
	to := t.by
	switch {
	case held:
		to = 0
	case now.Sub(t.wayAt) <= scrollGap:
		c.After(scrollGap - now.Sub(t.wayAt)) // to see the scroll stop
	case t.by > 0 && t.by < h:
		to = 0
		if t.way > 6 || t.way >= -6 && t.by >= h/2 {
			to = h
		}
	}
	var by float32
	switch {
	case instant || to == t.by:
		by = e.Jump("tuck", to)
	case still:
		by = e.AnimateTo("tuck", to, ui.Animation{Duration: motion.FadeIn, Ease: motion.Ease, NonMotion: true})
	default:
		by = e.AnimateTo("tuck", to, motion.Follow)
	}
	t.by, t.away = by, by >= h
	if !still {
		y = -by
	}
	return y, 1 - by/h
}
