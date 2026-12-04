package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// A body mended in the background is asked for while the reader is near its top, and the reader goes down the page
// before it is ready: it waits then, as one asked for down the page does, and comes in once the reader is left.
func TestMendedWaitsForAReaderGoneDown(t *testing.T) {
	a, store := newTestApp(t)
	tt := ui.NewTester(a.View, 1280, 850)
	settle(tt)
	must(t, tt.Click("Anthony Fu"))
	settle(tt)
	var id, title string
	for _, art := range a.lib.Articles {
		r, ok := tt.Find(art.Title)
		if art.SourceID != "antfu" || !ok || r.Y < 60 || r.Y > 800 {
			continue
		}
		if c, err := store.Content(art.ID); err == nil && c != nil && c.Status == "ready" {
			id, title = art.ID, art.Title
			break
		}
	}
	if id == "" {
		t.Fatal("no kept article of Anthony Fu's on screen")
	}
	must(t, tt.Click(title))
	settle(tt)
	rp := a.readers[id]
	if rp == nil || rp.r == nil {
		t.Fatal("the reader did not open")
	}
	shown := rp.r
	shown.Scroll.Y = 120
	// Near the top, the body is read in at once; it is ready only once the reader has gone down the page.
	var ready []func()
	a.opt.Post = func(fn func()) { ready = append(ready, fn) }
	a.mended(id)
	a.opt.Post = nil
	if len(ready) == 0 {
		t.Fatal("near its top, the mended body was not read in")
	}
	shown.Scroll.Y = 2000
	for _, fn := range ready {
		fn()
	}
	settle(tt)
	if !rp.mended || rp.r != shown {
		t.Fatal("gone down the page while the body was made ready, the words changed under the eye")
	}
	tt.Key(0, ui.KeyEscape)
	settle(tt)
	if rp.mended || rp.r == shown {
		t.Fatal("left, the reader did not take in the mended body")
	}
}
