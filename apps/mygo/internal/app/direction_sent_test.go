package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// Words sent from the composer are known by the round they ask for: sent again word for word, they fly into the new
// round's bubble alone, the earlier round's bubble keeping its words all the while.
func TestDirectionSentByRound(t *testing.T) {
	now := time.Now()
	words := "首屏标题再大一点，价格区去掉第三档。"
	p := &dirPage{sent: sentWords{words: words, at: now, round: 3}}
	if s := sentFor(p, 2, words, now, false); s != nil {
		t.Error("round 2, asked with the same words, is taken for the words just sent")
	}
	if s := sentFor(p, 3, words, now, false); s != &p.sent {
		t.Error("round 3 is not the round the words were sent for")
	}
	p.sent.set, p.sent.landed = now.Add(-time.Second), true
	if s := sentFor(p, 3, words, now, false); s != nil {
		t.Error("landed long ago, the words still fly")
	}
}

// A still of the board taken ahead is used only while nothing that shows may have changed since: the board touched, its
// page loading again, the sheet resting elsewhere, the window resized, another board.
func TestDirectionStillFresh(t *testing.T) {
	a := &App{area: ui.Rect{W: 1048, H: 850}}
	a.dirs.webOf, a.dirs.loads, a.dirs.cut, a.dirs.touches = "http://127.0.0.1:9/board", 2, 292, 5
	a.dirs.pre = boardStill{bmp: &ui.Bitmap{}, link: a.dirs.webOf, loads: 2, cut: 292, area: a.area, touches: 5}
	if !a.boardStillFresh() {
		t.Fatal("a still taken as the board shows is not fresh")
	}
	for _, c := range []struct {
		name   string
		change func()
	}{
		{"the board touched", func() { a.dirs.touches++ }},
		{"its page loading again", func() { a.dirs.loads++ }},
		{"the sheet resting elsewhere", func() { a.dirs.cut = 0 }},
		{"the window resized", func() { a.area.W-- }},
		{"another board", func() { a.dirs.webOf += "/other" }},
	} {
		link, loads, cut, touches, area := a.dirs.webOf, a.dirs.loads, a.dirs.cut, a.dirs.touches, a.area
		c.change()
		if a.boardStillFresh() {
			t.Errorf("after %s, the still is fresh", c.name)
		}
		a.dirs.webOf, a.dirs.loads, a.dirs.cut, a.dirs.touches, a.area = link, loads, cut, touches, area
	}
}

// From the frame words are sent in, the field empty under them, they show where they were written, as the field laid
// them out, until where they land is laid out; then as the bubble they land as, its foot on that line's foot: in no
// frame are they nowhere.
func TestDirectionSentWordsShow(t *testing.T) {
	a := &App{}
	words := "首屏标题再大一点，价格区去掉第三档。"
	from := ui.Rect{X: 20, Y: 700, W: 300, H: 20}
	p := &dirPage{box: ui.Rect{X: 8, Y: 688, W: 324, H: 72}}
	tt := ui.NewTester(func(c *ui.Context) {
		sheet := ui.Column(c.Key("sheet")).Fill()
		sheet.Children(func() { a.flyingWords(c, p, sheet) })
	}, 340, 800)
	tt.Frame()
	p.sent = sentWords{words: words, at: tt.Now(), n: 1, from: from, round: 2}
	tt.Frame()
	r, ok := tt.Find(words)
	if !ok || abs32(r.X-from.X) > 1 || abs32(r.Y-from.Y) > 1 {
		t.Fatalf("as they are sent, the words are at %v (%v), not where they were written, %v", r, ok, from)
	}
	// Where they land laid out, two lines in a narrower bubble: they set off from where they were, their foot on it.
	p.sent.set, p.sent.to = tt.Now(), ui.Rect{X: 100, Y: 300, W: 180, H: 40}
	tt.Frame()
	r, ok = tt.Find(words)
	if !ok || abs32(r.Y+r.H-(from.Y+from.H)) > 1 {
		t.Fatalf("setting off, the words are at %v (%v), their foot not on the line's, %v", r, ok, from.Y+from.H)
	}
}
