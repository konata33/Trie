package app

import (
	"testing"
	"time"
)

// The page left goes out of focus from whole however soon it leaves again
// after coming back: there and straight back, then away again, it fades
// rather than vanishing.
func TestLeaveAgain(t *testing.T) {
	a, _ := newExploreApp(t, nil)
	tt := exploreTester(a)
	settle(tt)
	must(t, tt.Click("探索"))
	tt.Advance(60 * time.Millisecond)
	must(t, tt.Click("首页"))
	settle(tt)
	must(t, tt.Click("探索"))
	tt.Advance(30 * time.Millisecond)
	if l := a.left; l == nil || l.page.kind != "home" || l.shows < 0.5 {
		t.Fatalf("首页 leaving again does not fade from whole: %+v", l)
	}
}
