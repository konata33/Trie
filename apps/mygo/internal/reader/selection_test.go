package reader

import (
	"strings"
	"testing"
	"time"

	"trie/internal/theme"

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

// selectionReader shows two paragraphs, the first with a link, in a window as the app's reading column has it.
func selectionReader(t *testing.T) (*Reader, *ui.Tester, ui.Rect, ui.Rect) {
	t.Helper()
	body := Prepare(&Content{Status: "ready", HTML: `<p>The first paragraph runs on for a while, long enough to break over ` +
		`more than one line of the column, and it holds <a href="https://example.com/a">a link to a page</a> in its ` +
		`words, then more words after it until it ends.</p><p>The second paragraph follows it, with words of its own ` +
		`that run on over a line or two as well.</p>`})
	r := NewReader(&Article{ID: "s", Title: "Selection"}, &Content{Status: "ready"}, body)
	th := theme.UI()
	tt := ui.NewTester(func(c *ui.Context) { c.SetTheme(th); r.View(c) }, 724, 900)
	tt.SetWindowActive(true)
	tt.SetFocused(true)
	tt.Frame()
	var link ui.Rect
	for _, a := range tt.AccessAll() {
		if a.Role == ui.RoleLink && strings.Contains(a.Name, "a link to a page") {
			link = a.Bounds
		}
	}
	if link.H == 0 {
		t.Fatal("no link")
	}
	second := box(t, tt, "The second paragraph")
	return r, tt, link, second
}

func drag(tt *ui.Tester, x0, y0, x1, y1 float32) {
	tt.Move(x0, y0)
	tt.Advance(50 * time.Millisecond)
	tt.Press(x0, y0)
	for i := 1; i <= 6; i++ {
		f := float32(i) / 6
		tt.Move(x0+(x1-x0)*f, y0+(y1-y0)*f)
		tt.Advance(16 * time.Millisecond)
	}
	tt.Release(x1, y1)
	tt.Advance(400 * time.Millisecond)
}

// A selection across two paragraphs is one shape: its first line from where it starts to the column's right edge,
// the column between, its last line from the column's left edge to where it ends; it shows in full once it came in.
func TestSelectionShape(t *testing.T) {
	r, tt, link, second := selectionReader(t)
	drag(tt, link.X-30, link.Y+link.H/2, second.X+80, second.Y+12)
	s := r.sel.shown
	if r.sel.k < 0.99 {
		t.Fatalf("the selection shows at %.2f", r.sel.k)
	}
	if s.first.x1 != r.body.W || s.first.x0 <= 0 {
		t.Errorf("its first line goes from %.1f to %.1f, want from inside the column to its right edge %.1f", s.first.x0, s.first.x1, r.body.W)
	}
	if s.lastX <= 0 || s.lastX >= r.body.W/2 || s.lastTop <= s.first.bottom || s.lastBottom <= s.lastTop {
		t.Errorf("its last line is %+v under a first line of %+v", s, s.first)
	}
	if bands := stacks(s.bands(r.body.W, nil)); len(bands) != 1 {
		t.Errorf("it paints as %d shapes, want one", len(bands))
	}
	if rounded(stacks(s.bands(r.body.W, nil))[0], 0, 0, selRadius).Bounds().W < r.body.W-0.5 {
		t.Error("its outline does not reach across the column")
	}
	// The link's light gives way under it.
	if _, shown, ok := r.selectedIn(firstLinked(r)); !ok || shown < 0.99 {
		t.Error("the linked paragraph has no stretch under the selection")
	}
	// A click on the words lets it go: it fades out where it was.
	tt.ClickAt(second.X+40, second.Y+12)
	tt.Advance(20 * time.Millisecond)
	if r.sel.k <= 0 || r.sel.k >= 1 {
		t.Errorf("going, it shows at %.2f", r.sel.k)
	}
	tt.Advance(300 * time.Millisecond)
	if r.sel.k > 0.004 {
		t.Errorf("gone, it still shows at %.2f", r.sel.k)
	}
}

// Under less motion the selection comes, spreads and goes at once.
func TestSelectionUnderLessMotion(t *testing.T) {
	body := Prepare(&Content{Status: "ready", HTML: `<p>Words to pick out of a paragraph that runs on over more than ` +
		`one line of the column, so that a third click spreads the word to all of it.</p>`})
	r := NewReader(&Article{ID: "m", Title: "Motion"}, &Content{Status: "ready"}, body)
	th := theme.UI()
	tt := ui.NewTesterWith(func(c *ui.Context) { c.SetTheme(th); r.View(c) }, 724, 600,
		ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	tt.SetWindowActive(true)
	tt.Frame()
	p := box(t, tt, "Words to pick")
	x, y := p.X+30, p.Y+12
	tt.ClickAt(x, y)
	tt.ClickAt(x, y)
	tt.Frame()
	if r.sel.k != 1 {
		t.Errorf("a word double-clicked shows at %.2f", r.sel.k)
	}
	tt.ClickAt(x, y)
	tt.Frame()
	if r.sel.gliding || r.sel.shown != r.sel.shape {
		t.Errorf("the third click glides: shown %+v, measured %+v", r.sel.shown, r.sel.shape)
	}
	tt.ClickAt(x+200, y)
	tt.Frame()
	if r.sel.k != 0 {
		t.Errorf("let go, it shows at %.2f", r.sel.k)
	}
}

// Copy gives the selection as plain text and as HTML that keeps its link.
func TestCopyKeepsLinks(t *testing.T) {
	r, tt, link, second := selectionReader(t)
	drag(tt, link.X-30, link.Y+10, second.X+60, second.Y+12)
	tt.Key(ui.Cmd, ui.KeyC)
	data := tt.ClipboardData()
	text, _ := data.Read(transfer.Text)
	page, err := data.Read(transfer.HTML)
	if err != nil {
		t.Fatal("no HTML on the clipboard")
	}
	if got := string(text); got != r.join(r.selected) || !strings.Contains(got, "a link to a page in its words") {
		t.Errorf("the text copied is %q", got)
	}
	for _, want := range []string{`<a href="https://example.com/a">a link to a page</a>`, "</p><p>The"} {
		if !strings.Contains(string(page), want) {
			t.Errorf("the HTML copied lacks %q:\n%s", want, page)
		}
	}
}

// A right-click on a link opens the menu the app gives links; a left press on it still selects.
func TestLinkMenu(t *testing.T) {
	r, tt, link, _ := selectionReader(t)
	var asked []string
	r.LinkMenu = func(c *ui.Context, l ui.Element, href string, open *bool) {
		asked = append(asked, href)
		m := ui.ContextMenuBase(c, l, open)
		m.Popup(func(panel ui.Element) {
			if m.Item().Children(func() { ui.Text(c, "Copy Link") }).Clicked() {
				c.Services().WriteClipboard(href)
			}
		})
	}
	tt.Frame()
	if len(asked) == 0 || asked[0] != "https://example.com/a" {
		t.Fatalf("the link's menu was given for %v", asked)
	}
	tt.RightClickAt(link.X+8, link.Y+10)
	tt.Advance(300 * time.Millisecond)
	if err := tt.Click("Copy Link"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(300 * time.Millisecond)
	if got := tt.Clipboard(); got != "https://example.com/a" {
		t.Errorf("the menu copied %q", got)
	}
}

// firstLinked is the ID of the paragraph holding a link.
func firstLinked(r *Reader) uint64 {
	for id, p := range r.paras {
		if hasLink(p.segs) {
			return id
		}
	}
	return 0
}

// A press on a link starts a selection as on any other word, and a drag that ends on the link opens nothing; a click
// opens it, once.
func TestLinkPressSelects(t *testing.T) {
	r, tt, link, second := selectionReader(t)
	y := link.Y + 10
	drag(tt, link.X+8, y, link.X+60, y)
	if got := strings.TrimSpace(r.join(r.selected)); got == "" || len(tt.OpenedURLs()) > 0 {
		t.Fatalf("a drag within the link selected %q and opened %v", got, tt.OpenedURLs())
	}
	drag(tt, link.X+8, y, second.X+60, second.Y+12)
	if got := r.join(r.selected); !strings.Contains(got, "\n\nThe") || len(tt.OpenedURLs()) > 0 {
		t.Fatalf("a drag from the link selected %q and opened %v", got, tt.OpenedURLs())
	}
	// Past a double click's time, where the drags went down: a click of its own, which went down on the link too.
	tt.Advance(time.Second)
	tt.ClickAt(link.X+8, y)
	tt.Advance(100 * time.Millisecond)
	if got := tt.OpenedURLs(); len(got) != 1 || got[0] != "https://example.com/a" {
		t.Fatalf("a click on the link opened %v", got)
	}
}
