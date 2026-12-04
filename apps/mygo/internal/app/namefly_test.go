package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// Opened before its body is read, an article's title flies in over the page's head alone: the body, come in on the
// way, waits for it to land, so that the headline it flies to stays one element (end, readerPage).
func TestTitleFliesBeforeItsBody(t *testing.T) {
	a, _ := newTestApp(t)
	tt := ui.NewTester(a.View, 1280, 850)
	settle(tt)
	must(t, tt.Click("Innei"))
	settle(tt)
	posts := make(chan func(), 256)
	a.opt.Post, a.opt.Sync = func(fn func()) { posts <- fn }, false
	must(t, tt.Click(lobeTitle))
	p := a.page
	var ys []float32
	for i := range 60 {
		tt.Advance(16 * time.Millisecond)
		switch {
		case i == 3:
			// The body, read on the way.
			select {
			case fn := <-posts:
				fn()
			case <-time.After(10 * time.Second):
				t.Fatal("the body was not read")
			}
			fallthrough
		case i > 3:
			for len(posts) > 0 {
				(<-posts)()
			}
		}
		f := a.titleTo(p)
		if f != nil && !f.landed && a.scrolling != nil {
			t.Fatalf("step %d: the body came in while the title flew", i)
		}
		if n, ok := tt.AccessByRole(ui.RoleHeading, titleOf(a.article(p.id).Title)); ok && (f == nil || !f.started.IsZero()) {
			ys = append(ys, n.Bounds.Y)
		}
	}
	if a.readers[p.id].r == nil || a.scrolling == nil || len(a.flights) != 0 {
		t.Fatalf("landed: body %v, shown %v, %d flights", a.readers[p.id].r != nil, a.scrolling != nil, len(a.flights))
	}
	for i := 1; i < len(ys); i++ {
		if ys[i] > ys[i-1]+0.5 {
			t.Errorf("the headline went back down, from %v to %v", ys[i-1], ys[i])
		}
	}
}

// A title that takes other lines at the reader's head than on the writer's page flies scaled (end): the page's words
// have all but gone as the headline's come in, so that one set shows at a time, and the headline keeps its own shape
// at every size on the way, then lands.
func TestTitleFliesScaledAcrossLines(t *testing.T) {
	a, _ := newTestApp(t)
	tt := ui.NewTester(a.View, 1280, 850)
	settle(tt)
	must(t, tt.Click("Innei"))
	settle(tt)
	must(t, tt.Click(lobeTitle))
	p := page{"reader", lobehub}
	scaled := false
	for i := range 60 {
		tt.Advance(16 * time.Millisecond)
		f := a.titleTo(p)
		if f == nil || !f.scaled {
			continue
		}
		scaled = true
		// The headline comes in as the page's title has all but gone: never while it shows more than an eighth.
		if f.leaving(a.frameAt) > 0.125 && f.scaledShows(a.frameAt) > 0 {
			t.Fatalf("step %d: the headline comes in while the page's title still shows (%.2f)", i, f.leaving(a.frameAt))
		}
		if n, ok := tt.AccessByRole(ui.RoleHeading, lobeTitle); ok && !f.started.IsZero() && n.Bounds.H > 0 {
			if got, want := n.Bounds.W/n.Bounds.H, f.rest.W/f.rest.H; abs32(got-want) > 0.02*want {
				t.Fatalf("step %d: the headline shows %v, stretched from its shape %v", i, n.Bounds, f.rest)
			}
		}
	}
	if !scaled || len(a.flights) != 0 {
		t.Fatalf("scaled %v, %d flights still going", scaled, len(a.flights))
	}
}

// Flying in from below, the title passes the line under the headline, which waits unseen where it rests until the
// title has risen past it (underTitle).
func TestTitleClearsTheLineUnderIt(t *testing.T) {
	a, _ := newTestApp(t)
	tt := ui.NewTester(a.View, 1280, 850)
	settle(tt)
	must(t, tt.Click("Innei"))
	settle(tt)
	must(t, tt.Click(lobeTitle))
	p := page{"reader", lobehub}
	type seen struct {
		title ui.Rect
		held  bool
	}
	var frames []seen
	for range 60 {
		tt.Advance(16 * time.Millisecond)
		n, _ := tt.AccessByRole(ui.RoleHeading, lobeTitle)
		rp := a.readers[p.id]
		frames = append(frames, seen{n.Bounds, a.titleTo(p) != nil && rp != nil && rp.lineHeld.Equal(a.frameAt)})
	}
	n, ok := tt.AccessByRole(ui.RoleHeading, lobeTitle)
	if !ok || len(a.flights) != 0 {
		t.Fatalf("landed: %v, %d flights", ok, len(a.flights))
	}
	line := n.Bounds.Y + n.Bounds.H + 12 // the line's top, under the headline as it rests
	under := false
	for i, s := range frames {
		if s.title.H > 0 && s.title.Y+s.title.H > line+1 {
			under = true
			if !s.held {
				t.Fatalf("step %d: the title, at %v, passes over the line at %v", i, s.title, line)
			}
		}
	}
	if !under {
		t.Fatal("the title never came from below the line")
	}
}

// A name in Chinese at the head of an author's page sets its lines as high as PingFang SC does, which the head allows
// for (nameLine): the rail waits under it and the menu centres on its first line.
func TestNameLine(t *testing.T) {
	for _, s := range []string{"Innei", "王小明"} {
		tt := ui.NewTester(func(c *ui.Context) { authorName(c, s).Role(ui.RoleHeading).Level(1) }, 800, 200)
		tt.Frame()
		tt.Frame()
		if n, ok := tt.AccessByRole(ui.RoleHeading, s); !ok || abs32(n.Bounds.H-nameLine(s)) > 0.5 {
			t.Errorf("%s: %v tall, not %v", s, n.Bounds.H, nameLine(s))
		}
	}
}

// Into an author's page from the sidebar, the name flies out of its row, MyGo's way (end): in its first frames it is
// still by the sidebar, then it lands at the page's head.
func TestAuthorNameFliesIn(t *testing.T) {
	a, _ := newTestApp(t)
	tt := ui.NewTester(a.View, 1280, 850)
	settle(tt)
	must(t, tt.Click("Innei"))
	out := false
	for range 6 {
		tt.Advance(16 * time.Millisecond)
		if n, ok := tt.AccessByRole(ui.RoleHeading, "Innei"); ok && n.Bounds.W > 0 && n.Bounds.X < a.area.X {
			out = true
		}
	}
	if !out {
		t.Fatal("the name did not fly out of the sidebar")
	}
	settle(tt)
	if n, ok := tt.AccessByRole(ui.RoleHeading, "Innei"); !ok || n.Bounds.X < a.area.X {
		t.Fatalf("the name rests at %v, not at the page's head", n.Bounds)
	}
}

// Back from an author's page by the pointer, the name flies from the page's head back into its sidebar row, MyGo's
// way (end): the head's name shows the flight's Match, the sidebar's takes it a frame later, its characters moving
// into it as it shrinks, and lands.
func TestAuthorNameFliesBack(t *testing.T) {
	a, _ := newTestApp(t)
	tt := ui.NewTester(a.View, 1280, 850)
	settle(tt)
	must(t, tt.Click("Innei"))
	settle(tt)
	a.Press("back")
	tt.Frame()
	if len(a.flights) == 0 {
		t.Fatalf("back: page %v, no flight", a.page)
	}
	f := a.flights[0]
	for range 4 {
		tt.Advance(16 * time.Millisecond)
	}
	if f.noted.IsZero() || !f.started.After(f.noted) {
		t.Fatalf("the head's name showed the Match at %v, the sidebar's took it at %v", f.noted, f.started)
	}
	for range 60 {
		tt.Advance(16 * time.Millisecond)
	}
	if len(a.flights) != 0 {
		t.Errorf("%d flights still going", len(a.flights))
	}
}
