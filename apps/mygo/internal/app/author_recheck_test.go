package app

import (
	"strings"
	"testing"
)

// With the page's head still in view the rail stands lower, under it; a
// dense one still ends over the window's foot, its last tick the last
// article.
func TestTimeRailHoldsManyArticlesUnderTheHead(t *testing.T) {
	a, _, _ := keepsApp(t, 240, false)
	a.Reduce = true
	tt := keepsTester(a)
	keepsAuthor(t, a, tt)
	if l := a.list(keepsWriter); l.scroll.Y != 0 {
		t.Fatalf("the page did not open at its head: %.0f", l.scroll.Y)
	}
	shown := map[string]int{}
	for _, s := range tt.Texts() {
		shown[s]++
	}
	tt.Move(1074, 660) // the rail's foot, 48 over the window's
	settle(tt)
	peek := ""
	for _, s := range tt.Texts() {
		if shown[s] > 0 {
			shown[s]--
		} else if strings.HasPrefix(s, "Keeps Article") {
			peek = s
		}
	}
	if want := keepsTitle(239); peek != want {
		t.Errorf("under the head, the rail's foot names %q, not the last article, %q", peek, want)
	}
}
