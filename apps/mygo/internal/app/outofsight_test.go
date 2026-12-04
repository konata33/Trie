package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// An article read down the page opens where it was left, its headline out of sight: its title does not fly there, nor
// back from there; each stays with its page (end).
func TestTitleOutOfSightDoesNotFly(t *testing.T) {
	a, _ := newTestApp(t)
	tt := ui.NewTester(a.View, 1280, 850)
	settle(tt)
	must(t, tt.Click("Innei"))
	settle(tt)
	must(t, tt.Click(lobeTitle))
	settle(tt)
	tt.Scroll(700, 500, 0, 3000)
	tt.Advance(time.Second)
	flew := func(step string) {
		t.Helper()
		for range 40 {
			tt.Advance(16 * time.Millisecond)
			for _, f := range a.flights {
				if f.key == "title:"+lobehub && !f.started.IsZero() {
					t.Fatalf("%s: the title flies, its headline out of sight", step)
				}
			}
		}
	}
	a.Press("back")
	flew("back")
	settle(tt)
	if a.page != (page{"author", "innei"}) {
		t.Fatalf("back on %v", a.page)
	}
	must(t, tt.Click(lobeTitle))
	flew("in")
	settle(tt)
	if a.page != (page{"reader", lobehub}) || a.readers[lobehub].r.Scroll.Y < 1000 {
		t.Fatalf("the reader: %v at %v", a.page, a.readers[lobehub].r.Scroll.Y)
	}
}
