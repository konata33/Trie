package reader

import (
	"image"
	"image/color"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"trie/internal/theme"

	"github.com/egoist/mygo/ui"
)

// square is a w-wide icon: c inside the circle of radius r round its middle, or everywhere when r is 0.
func square(w int, c color.NRGBA, r float64) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, w))
	for y := range w {
		for x := range w {
			dx, dy := float64(x)+.5-float64(w)/2, float64(y)+.5-float64(w)/2
			if r == 0 || dx*dx+dy*dy <= r*r {
				img.SetNRGBA(x, y, c)
			}
		}
	}
	return img
}

// A site's icon is drawn in its own colours: one filling its square has its corners rounded, with a soft line round it
// when it is dark; a dark logo on nothing is drawn light, its hue kept; one with nothing to see is no mark.
func TestSiteMarkLook(t *testing.T) {
	red := markOf(square(64, color.NRGBA{220, 40, 40, 255}, 0))
	if red == nil || red.ring || red.px.NRGBAAt(0, 0).A != 0 || red.px.NRGBAAt(32, 32) != (color.NRGBA{220, 40, 40, 255}) {
		t.Errorf("a red tile: ring %v, corner %v, middle %v", red.ring, red.px.NRGBAAt(0, 0), red.px.NRGBAAt(32, 32))
	}
	black := markOf(square(64, color.NRGBA{10, 10, 10, 255}, 0))
	if black == nil || !black.ring || black.px.NRGBAAt(32, 32) != (color.NRGBA{10, 10, 10, 255}) || black.px.NRGBAAt(0, 0).A != 0 {
		t.Errorf("a black tile is not ringed, its colours kept: %+v", black)
	}
	logo := markOf(square(64, color.NRGBA{12, 12, 12, 255}, 26))
	if mid := logo.px.NRGBAAt(32, 32); logo == nil || logo.ring || mid.R < 200 || mid.A != 255 || logo.px.NRGBAAt(0, 0).A != 0 {
		t.Errorf("a black logo is not drawn light: %v", mid)
	}
	navy := markOf(square(64, color.NRGBA{10, 20, 60, 255}, 26)).px.NRGBAAt(32, 32)
	if navy.B <= navy.R || navy.R < 150 {
		t.Errorf("a navy logo lightened to %v, want a light blue", navy)
	}
	orange := markOf(square(64, color.NRGBA{240, 120, 30, 255}, 26))
	if orange.ring || orange.px.NRGBAAt(32, 32) != (color.NRGBA{240, 120, 30, 255}) {
		t.Errorf("a bright logo changed: %v", orange.px.NRGBAAt(32, 32))
	}
	if markOf(image.NewNRGBA(image.Rect(0, 0, 16, 16))) != nil {
		t.Error("an icon with nothing to see is a mark")
	}
	// The room round an icon's ink is left out: the mark is drawn as large as its box.
	small := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	for y := 22; y < 42; y++ {
		for x := 22; x < 42; x++ {
			small.SetNRGBA(x, y, color.NRGBA{220, 40, 40, 255})
		}
	}
	if m := markOf(small); m == nil || m.px.Rect.Dx() != 20 || m.px.Rect.Dy() != 20 {
		t.Errorf("a small icon keeps the room round it: %v", m.px.Rect)
	}
	// A dark square's outline is a shape, not a tile: drawn light, no ring.
	outline := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	for y := range 64 {
		for x := range 64 {
			if x < 4 || x >= 60 || y < 4 || y >= 60 {
				outline.SetNRGBA(x, y, color.NRGBA{14, 14, 14, 255})
			}
		}
	}
	if m := markOf(outline); m == nil || m.ring || m.px.NRGBAAt(1, 32).R < 180 {
		t.Errorf("a dark outline is drawn as a tile: %+v", m)
	}
	// An icon faint all over still shows.
	if markOf(square(64, color.NRGBA{255, 255, 255, 120}, 26)) == nil {
		t.Error("a faint icon is no mark")
	}
}

// A reader makes a site's mark once for each icon it is given, again when the icon changes, and keeps them itself.
func TestSiteMarksKept(t *testing.T) {
	r := &Reader{}
	a := square(64, color.NRGBA{220, 40, 40, 255}, 0)
	m := r.siteMark("a.dev", a)
	if n := testing.AllocsPerRun(20, func() { r.siteMark("a.dev", a) }); n > 0 || r.siteMark("a.dev", a) != m {
		t.Errorf("the same icon is made again: %v allocations", n)
	}
	b := square(64, color.NRGBA{40, 40, 220, 255}, 0)
	if r.siteMark("a.dev", b) == m {
		t.Error("a new icon keeps the old mark")
	}
	if (&Reader{}).siteMark("a.dev", b) == r.siteMark("a.dev", b) {
		t.Error("readers share their marks")
	}
}

// linkHTML is a paragraph with a link to a site, example.dev.
const linkHTML = `<p>Read the notes on <a href="https://example.dev/notes">the release</a> before you upgrade, then the guide.</p>`

// linkReader is a reader of linkHTML, its site's icon icon (none when nil).
func linkReader(icon image.Image) (*Reader, *ui.Tester) {
	return paraReader(linkHTML, icon, ui.TesterOptions{})
}

// paraReader is a reader of html, the icon of example.dev icon (none when nil), in an active window.
func paraReader(html string, icon image.Image, opts ui.TesterOptions) (*Reader, *ui.Tester) {
	body := Prepare(&Content{Status: "ready", HTML: html})
	r := NewReader(&Article{ID: "links", Title: "Links"}, &Content{Status: "ready"}, body)
	r.SiteIcon = func(host string) (image.Image, bool) {
		if host == "example.dev" && icon != nil {
			return icon, true
		}
		return nil, false
	}
	th := theme.UI()
	tt := ui.NewTesterWith(func(c *ui.Context) { c.SetTheme(th); r.View(c) }, 720, 420, opts)
	tt.SetWindowActive(true)
	tt.SetFocused(true)
	tt.Frame()
	tt.Frame()
	return r, tt
}

// linkBoxes are the boxes of a link's mark and of its words, the link's text holding s: its mark stands first in it.
func linkBoxes(t *testing.T, tt *ui.Tester, r *Reader, s string) (mark, words ui.Rect) {
	t.Helper()
	box, ok := findText(tt, s)
	if !ok {
		t.Fatal("the link is not laid out")
	}
	w := (glyphLead + glyphSize + glyphGap) * r.textSize()
	return ui.Rect{X: box.X, Y: box.Y, W: w, H: box.H}, ui.Rect{X: box.X + w, Y: box.Y, W: box.W - w, H: box.H}
}

// findText is the box of the shortest text of the frame holding s: a link's own, rather than its paragraph's.
func findText(tt *ui.Tester, s string) (ui.Rect, bool) {
	best := ""
	for _, text := range tt.Texts() {
		if strings.Contains(text, s) && (best == "" || len(text) < len(best)) {
			best = text
		}
	}
	if best == "" {
		return ui.Rect{}, false
	}
	return tt.Find(best)
}

// near reports whether a pixel is within 24 of c on every channel.
func near(px color.RGBA, c ui.Color) bool {
	d := func(a, b uint8) bool { return int(a)-int(b) < 24 && int(b)-int(a) < 24 }
	return d(px.R, c.R) && d(px.G, c.G) && d(px.B, c.B)
}

// lineRows are the rows within the box under which nearly every pixel across it is c: a line, not words.
func lineRows(img *image.RGBA, box ui.Rect, c ui.Color) int {
	rows := 0
	for y := int(box.Y); y < int(box.Y+box.H+12); y++ {
		hit := 0
		for x := int(box.X + 2); x < int(box.X+box.W-2); x++ {
			if near(img.RGBAAt(x, y), c) {
				hit++
			}
		}
		if float32(hit) >= 0.85*(box.W-4) {
			rows++
		}
	}
	return rows
}

// A link's words are amber; pointed at, a line lies under them, and none at rest; its site's icon stands before it,
// and the web page mark while none is kept.
func TestLinkLook(t *testing.T) {
	r, tt := linkReader(square(64, color.NRGBA{40, 200, 90, 255}, 0))
	mark, box := linkBoxes(t, tt, r, "the release")
	if n := lineRows(tt.Image(), box, theme.LinkLit); n != 0 {
		t.Errorf("a line under the link at rest: %d rows", n)
	}
	img := tt.Image()
	green := 0
	for y := int(mark.Y); y < int(mark.Y+mark.H); y++ {
		for x := int(mark.X); x < int(mark.X+mark.W); x++ {
			if near(img.RGBAAt(x, y), ui.RGB(40, 200, 90)) {
				green++
			}
		}
	}
	if green < 40 {
		t.Errorf("the site's icon is not before the link: %d of its pixels", green)
	}
	tt.Move(box.X+box.W/2, box.Y+box.H/2)
	tt.Frame()
	tt.Advance(400 * time.Millisecond)
	if n := lineRows(tt.Image(), box, theme.LinkLit); n < 1 || n > 2 {
		t.Errorf("the line under the link pointed at takes %d rows, want 1 or 2", n)
	}

	r, tt = linkReader(nil)
	mark, _ = linkBoxes(t, tt, r, "the release")
	img = tt.Image()
	grey := 0
	for y := int(mark.Y); y < int(mark.Y+mark.H); y++ {
		for x := int(mark.X); x < int(mark.X+mark.W); x++ {
			if near(img.RGBAAt(x, y), theme.Muted) {
				grey++
			}
		}
	}
	if grey < 6 {
		t.Errorf("no web page mark before a link whose site's icon is not kept: %d pixels", grey)
	}
}

// From the keys, under less motion, a link lights at once: its line is the focus's mark.
func TestLinkFocusLine(t *testing.T) {
	r, tt := paraReader(linkHTML, nil, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	_, box := linkBoxes(t, tt, r, "the release")
	for range 6 {
		if lineRows(tt.Image(), box, theme.LinkLit) > 0 {
			break
		}
		tt.Key(0, ui.KeyTab)
		tt.Frame()
	}
	if n := lineRows(tt.Image(), box, theme.LinkLit); n < 1 || n > 2 {
		t.Errorf("the line under the link focused from the keys takes %d rows, want 1 or 2", n)
	}
}

// A mark keeps as much room before it as a space where it would touch a letter or a figure (Chinese, a link right after
// another), none more after a space or punctuation; the room after it, before its words, is less.
func TestMarkRoom(t *testing.T) {
	body := Prepare(&Content{Status: "ready", HTML: `<p>See <a href="https://github.com/x">GitHub</a><a href="https://vite.dev/">Vite</a>, ` +
		`then 加上了<a href="https://github.com/y">签名校验</a>（<a href="https://github.com/z">仓库</a>），<a href="https://github.com/w">最开始</a>.</p>`})
	var apartOf []bool
	walkBlocks(body.blocks, func(b *block) {
		for _, rn := range b.runs {
			if rn.style&glyph != 0 {
				apartOf = append(apartOf, rn.style&apart != 0)
			}
		}
	})
	if want := []bool{false, true, true, false, false}; !slices.Equal(apartOf, want) {
		t.Errorf("marks apart %v, want %v", apartOf, want)
	}
	if glyphApart <= glyphGap {
		t.Error("a mark after a word is no further from it than from its own words")
	}
}

// A link within the page has the page's mark; a link set small, a footnote's or a source's number, has none, nor one of
// signs alone, a footnote's way back.
func TestPageMarks(t *testing.T) {
	body := Prepare(&Content{Status: "ready", HTML: `<h2 id="install">Install</h2><p>See <a href="#install">the install notes</a> and a note<sup><a href="#install">1</a></sup>` +
		`, a source<sup><a href="https://example.dev/ref">2</a></sup>.</p><ol><li id="fn1">A note. <a href="#install">↩</a></li></ol>`})
	var got []string
	walkBlocks(body.blocks, func(b *block) {
		for _, rn := range b.runs {
			switch {
			case rn.style&glyph != 0:
				got = append(got, "["+rn.glyph+"]")
			case rn.href != "":
				got = append(got, strings.TrimPrefix(rn.text, "\u2060"))
			}
		}
	})
	if want := []string{"[page]", "the install notes", "1", "2", "↩"}; !slices.Equal(got, want) {
		t.Errorf("links and marks %q, want %q", got, want)
	}
}

// Pointing at a link's mark lights the link, as pointing at its words does.
func TestMarkLightsLink(t *testing.T) {
	r, tt := linkReader(square(64, color.NRGBA{40, 200, 90, 255}, 0))
	mark, words := linkBoxes(t, tt, r, "the release")
	tt.Move(mark.X+mark.W/2, mark.Y+mark.H/2)
	tt.Frame()
	tt.Advance(400 * time.Millisecond)
	if n := lineRows(tt.Image(), words, theme.LinkLit); n < 1 {
		t.Error("pointing at the mark does not light the link")
	}
}

// lineCover is the most of the width of words any row below their middle has in c: 1 for an unbroken line.
func lineCover(img *image.RGBA, words ui.Rect, c ui.Color) float32 {
	best := float32(0)
	for y := int(words.Y + words.H/2); y < int(words.Y+words.H+12); y++ {
		hit := 0
		for x := int(words.X + 2); x < int(words.X+words.W-2); x++ {
			if near(img.RGBAAt(x, y), c) {
				hit++
			}
		}
		best = max(best, float32(hit)/(words.W-4))
	}
	return best
}

// The line under a lit link breaks where letters' descenders cross it, as a browser's underline does: in the serif
// English is set in, whose descenders reach it.
func TestLineSkipsDescenders(t *testing.T) {
	RegisterSerif()
	t.Cleanup(func() { serif = false }) // the other tests are set in the system face
	cover := func(text string) float32 {
		r, tt := paraReader(`<p>Read the notes on <a href="https://example.dev/notes">`+text+`</a> before you upgrade.</p>`, nil, ui.TesterOptions{})
		_, words := linkBoxes(t, tt, r, text)
		tt.Move(words.X+words.W/2, words.Y+words.H/2)
		tt.Frame()
		tt.Advance(400 * time.Millisecond)
		c := lineCover(tt.Image(), words, theme.LinkLit)
		t.Logf("%q: the line covers %.2f", text, c)
		return c
	}
	if c := cover("the release"); c < 0.95 {
		t.Errorf("the line under words without descenders covers %.2f of them", c)
	}
	if c := cover("happy typography"); c > 0.92 || c < 0.5 {
		t.Errorf("the line under words with descenders covers %.2f of them, want it broken round them", c)
	}
}

// Under the selection a lit link's line gives way; it stays under the words the selection leaves.
func TestLineGivesWayToSelection(t *testing.T) {
	r, tt := paraReader(linkHTML, nil, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	_, words := linkBoxes(t, tt, r, "the release")
	y := words.Y + words.H/2
	drag(tt, words.X+words.W*0.55, y, words.X+words.W+60, y)
	tt.Move(words.X+words.W*0.2, y)
	tt.Frame()
	img := tt.Image()
	left := ui.Rect{X: words.X, Y: words.Y, W: words.W * 0.45, H: words.H}
	right := ui.Rect{X: words.X + words.W*0.62, Y: words.Y, W: words.W * 0.38, H: words.H}
	if lineRows(img, left, theme.LinkLit) < 1 {
		t.Error("no line under the words the selection leaves")
	}
	if n := lineRows(img, right, theme.LinkLit); n != 0 {
		t.Errorf("a line under the selected words: %d rows", n)
	}
}

// A link that opens with a break or a picture has its site's mark before its first word, on that word's line.
func TestLinkMarkAtFirstWord(t *testing.T) {
	for html, want := range map[string]string{
		`<p>See <a href="https://example.dev/"><br>documentation</a>.</p>`:                                  "See \n|[site:example.dev]|documentation(link)|.",
		`<p>Logo <a href="https://example.dev/"><img src="https://example.com/a.png">Example</a> here.</p>`: "Logo/[site:example.dev]|Example(link)| here.",
		`<p>Plain <a href="https://example.dev/"><svg><text>x</text></svg></a> then words.</p>`:             "Plain then words.",
	} {
		var got strings.Builder
		walkBlocks(Prepare(&Content{Status: "ready", HTML: html}).blocks, func(b *block) {
			if len(b.runs) == 0 {
				return
			}
			if got.Len() > 0 {
				got.WriteString("/")
			}
			for i, rn := range b.runs {
				if i > 0 {
					got.WriteString("|")
				}
				switch {
				case rn.style&glyph != 0:
					got.WriteString("[" + rn.glyph + "]")
				case rn.href != "":
					got.WriteString(strings.TrimPrefix(rn.text, "\u2060") + "(link)")
				default:
					got.WriteString(rn.text)
				}
			}
		})
		if got.String() != want {
			t.Errorf("%s reads\n%q, want\n%q", html, got.String(), want)
		}
	}
}

// A paragraph's marks are found by where their objects stand in its text, which right-to-left words reorder on the line.
func TestGlyphsByOffset(t *testing.T) {
	body := Prepare(&Content{Status: "ready", HTML: `<p>בצילום <a href="https://example.dev">ראשון</a> ואז <a href="https://github.com">שני</a> ושלישי.</p>`})
	r := NewReader(&Article{ID: "rtl", Title: "RTL"}, &Content{Status: "ready"}, body)
	sp := spans(r.segments(body.blocks[0]), 17)
	text, marks := utf16Of(sp), glyphsAt(sp)
	objs := ui.ShapeRichText(sp, ui.Font{Size: 17}, 0).Objects()
	if len(objs) != 2 {
		t.Fatalf("%d objects", len(objs))
	}
	for _, o := range objs {
		// The mark at an object is the one before the link its words go on to.
		next := o.Index + 1
		for next < len(text) && text[next] == 0x2060 {
			next++
		}
		want := "site:example.dev"
		if string(utf16.Decode(text[next:min(next+3, len(text))])) == "שני" {
			want = "github"
		}
		if marks[o.Index] != want {
			t.Errorf("the object at %d draws %q, want %q", o.Index, marks[o.Index], want)
		}
	}
}

// A flow lays a paragraph out as the body does, its lines broken where the body's are.
func TestFlowBreaksAsTheBody(t *testing.T) {
	body := Prepare(&Content{Status: "ready", HTML: `<p><a href="https://example.dev">A long set of ordinary linked words that should wrap nicely instead of leaving a single stranded word</a> yesterday.</p>`})
	r := NewReader(&Article{ID: "flow", Title: "Flow"}, &Content{Status: "ready"}, body)
	r.Width = 401
	th := theme.UI()
	tt := ui.NewTester(func(c *ui.Context) { c.SetTheme(th); r.View(c) }, 720, 600)
	tt.Frame()
	tt.Frame()
	var want []int
	for _, p := range r.paras {
		if p.segs != nil {
			for _, ln := range p.layout().Lines() {
				want = append(want, ln.End)
			}
		}
	}
	r.Flow, r.Live, r.Width = true, true, 480
	tt.Frame()
	if r.fl == nil || len(r.fl.words) != 1 {
		t.Fatal("no flow")
	}
	var got []int
	for _, ln := range r.fl.words[0].layout.Lines() {
		got = append(got, ln.End)
	}
	if !slices.Equal(got, want) {
		t.Errorf("the flow breaks at %v, the body at %v", got, want)
	}
}
