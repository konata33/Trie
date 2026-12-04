package explore

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"golang.org/x/image/bmp"

	"trie/internal/extract"
	"trie/internal/fetch"
)

// A picture that does not decode is not here, its address and why in the index: one cut short after its signature, and
// one whose header is whole but its pixels cut.
func TestBrokenPictureIsNotHere(t *testing.T) {
	whole := noisePNG(t, 3, 40, 30, 255)
	for name, body := range map[string][]byte{"signature": []byte("\x89PNG\r\n\x1a\n"), "half": whole[:len(whole)/2]} {
		if _, _, err := image.DecodeConfig(bytes.NewReader(body)); name == "half" && err != nil {
			t.Fatalf("the half PNG's header does not read: %v", err)
		}
		dir := filepath.Join(t.TempDir(), "pack")
		c := PackContent{Title: "Gallery", Page: "https://gallery.example/page", Work: true,
			Pictures: []PackPicture{{Src: "https://gallery.example/cut.png"}},
			Fetch: func(_ context.Context, link string, _ func(string) bool, _ int) (*fetch.Response, error) {
				return &fetch.Response{URL: link, Status: 200, Type: "image/png", Body: body}, nil
			}}
		p, err := WriteContentPack(t.Context(), c, dir, nil)
		if err != nil {
			t.Fatal(err)
		}
		m := manifestOf(t, dir)
		if p.Images != 0 || len(m.Missing) != 1 || m.Missing[0].Address != "https://gallery.example/cut.png" ||
			!strings.HasPrefix(m.Missing[0].Why, "a PNG that does not decode") {
			t.Errorf("%s: %d saved, missing %+v", name, p.Images, m.Missing)
		}
	}
}

// A picture's file is named by what it decodes as, not by its address or the type it is served as; one that does not
// decode here by its signature. No picture is kept as a .bin.
func TestPictureNamedByWhatItIs(t *testing.T) {
	jpg, png := tinyJPEG(t), noisePNG(t, 4, 20, 10, 255)
	served := map[string]fetch.Response{
		"https://cdn.example/render?asset=23": {Status: 200, Type: "application/octet-stream", Body: jpg},
		"https://cdn.example/shot.jpg":        {Status: 200, Type: "image/jpeg", Body: png},
	}
	dir := filepath.Join(t.TempDir(), "pack")
	c := PackContent{Title: "Gallery", Page: "https://gallery.example/page", Work: true,
		Pictures: []PackPicture{{Src: "https://cdn.example/render?asset=23"}, {Src: "https://cdn.example/shot.jpg"}},
		Fetch: func(_ context.Context, link string, _ func(string) bool, _ int) (*fetch.Response, error) {
			r := served[link]
			r.URL = link
			return &r, nil
		}}
	p, err := WriteContentPack(t.Context(), c, dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	m := manifestOf(t, dir)
	if p.Images != 2 || m.Pictures[0].Files[0] != "pictures/01.jpg" || m.Pictures[1].Files[0] != "pictures/02.png" {
		t.Errorf("a JPEG served as bytes and a PNG served as a JPEG: %+v", m.Pictures)
	}
	var b bytes.Buffer
	if err := bmp.Encode(&b, image.NewGray(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	ftyp := func(brands string) []byte {
		return []byte(fmt.Sprintf("\x00\x00\x00%c", 8+len(brands)) + "ftyp" + brands)
	}
	for want, data := range map[string][]byte{
		".bmp": b.Bytes(), ".ico": []byte("\x00\x00\x01\x00\x01\x00\x10\x10"),
		".avif": ftyp("mif1\x00\x00\x00\x00mif1avifmiaf"), ".heic": ftyp("mif1\x00\x00\x00\x00mif1heic"),
		".svg": []byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`),
	} {
		if ext, err := checkPicture(data); ext != want || err != nil {
			t.Errorf("%s kept as %q, %v", want, ext, err)
		}
	}
}

// A code block in a table with merged cells, written as HTML, is an HTML code block: escaped, its spaces and its lines
// kept.
func TestCodeBlockInMergedTableKeepsItsLines(t *testing.T) {
	h := "<table><tr><td colspan=\"2\"><pre><code>alpha &lt; b\n  beta</code></pre></td></tr><tr><td>a</td><td>b</td></tr></table>"
	body, err := extract.FormatArticleHTML(h, nil)
	if err != nil {
		t.Fatal(err)
	}
	got := markdownOf(body.HTML, "https://zine.example/x", func(s string) string { return s })
	if !strings.Contains(got, `<td colspan="2"><pre><code>alpha &lt; b`+"\n  beta</code></pre></td>") {
		t.Errorf("a code block in a merged cell:\n%s", got)
	}
}

// Inline code of spaces, tabs or no-break spaces alone stays code, in Markdown and in a table's HTML.
func TestBlankInlineCodeStays(t *testing.T) {
	merged := `<table><tr><td colspan="2">Indent with <code> &nbsp;</code> here.</td></tr><tr><td>a</td><td>b</td></tr></table>`
	for h, want := range map[string]string{
		"<p>Indent with <code> \t&nbsp;</code> here.</p>": "Indent with ` \t\u00a0` here.",
		merged:                              "Indent with <code> \u00a0</code> here.",
		"<p>Nothing<code></code> here.</p>": "Nothing here.",
	} {
		body, err := extract.FormatArticleHTML(h, nil)
		if err != nil {
			t.Fatal(err)
		}
		if got := markdownOf(body.HTML, "https://zine.example/x", func(s string) string { return s }); !strings.Contains(got, want) {
			t.Errorf("%s gives %q", h, got)
		}
	}
}

// A link to a part of the page goes by its fragment decoded: to the target of that id in the text, whose anchor alone
// is kept; to the original page when the text has no such target, whatever id the encoded form spells.
func TestFragmentGoesByItsDecodedID(t *testing.T) {
	local := func(s string) string { return s }
	got := markdownOf(`<a href="#%E4%B8%80">link</a><table><tr id="%E4%B8%80"><td>Wrong</td></tr><tr id="一"><td>Right</td></tr></table>`,
		"https://zine.example/x", local)
	if !strings.Contains(got, "[link](#%E4%B8%80)") || strings.Contains(got, `<a id="%E4%B8%80">`) || !strings.Contains(got, `<a id="一"></a>Right`) {
		t.Errorf("a link to 一:\n%s", got)
	}
	got = markdownOf(`<a href="#%E4%B8%80">link</a><p id="%E4%B8%80">Literal percent sequences</p>`, "https://zine.example/x", local)
	if !strings.Contains(got, "[link](https://zine.example/x#%E4%B8%80)") || strings.Contains(got, "<a id=") {
		t.Errorf("a link to 一 the text lacks:\n%s", got)
	}
}

// A text past the budget alone is cut at a character's start within it; the index says the rest is not here, and where
// the whole is.
func TestTextPastBudgetIsCut(t *testing.T) {
	budget := packBudget
	defer func() { packBudget = budget }()
	packBudget = 4096
	dir := filepath.Join(t.TempDir(), "pack")
	c := PackContent{Title: "Long", Page: "https://zine.example/x", Fetch: offlineFetch, HTML: "<p>" + strings.Repeat("字", 3000) + "</p>"}
	p, err := WriteContentPack(t.Context(), c, dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	text, err := os.ReadFile(filepath.Join(dir, "text.md"))
	if err != nil {
		t.Fatal(err)
	}
	m := manifestOf(t, dir)
	if len(text) > packBudget || len(text) < packBudget-3 || !utf8.Valid(text) || p.Text != utf8.RuneCount(text) || m.Text.Chars != p.Text {
		t.Errorf("text.md of %d bytes, valid %t, %d characters, the index says %d", len(text), utf8.Valid(text), p.Text, m.Text.Chars)
	}
	if len(m.Missing) != 1 || m.Missing[0].What != "the rest of the text" || m.Missing[0].Address != "https://zine.example/x" ||
		!strings.HasPrefix(m.Missing[0].Why, "past the") {
		t.Errorf("missing %+v", m.Missing)
	}
}

// A phone's page that makes one screen, its foot joined on, is kept as tall as it is: not cut, not scaled down.
func TestOneScreenPageAtItsHeight(t *testing.T) {
	f := fitPicture(noisePNG(t, 5, 390, 980, 255), ".png", pictureEdge)
	if len(f.files) != 1 || f.w != 390 || f.h != 980 || f.ow != 0 || f.oh != 0 || f.lastH != 0 {
		t.Errorf("a 390×980 page kept as %d files of %d×%d, from %d×%d, the last %d", len(f.files), f.w, f.h, f.ow, f.oh, f.lastH)
	}
}

// The progress of a pack read by several workers at once is heard one call at a time.
func TestPackProgressOneCallAtATime(t *testing.T) {
	jpg := tinyJPEG(t)
	var pics []PackPicture
	for i := range 3 * packReads {
		pics = append(pics, PackPicture{Src: fmt.Sprintf("https://x.example/%02d.jpg", i)})
	}
	c := PackContent{Title: "Many", Page: "https://x.example/many", Work: true, Pictures: pics,
		Fetch: func(_ context.Context, link string, _ func(string) bool, _ int) (*fetch.Response, error) {
			return &fetch.Response{URL: link, Status: 200, Type: "image/jpeg", Body: jpg}, nil
		}}
	var in atomic.Int32
	var overlapped atomic.Bool
	_, err := WriteContentPack(t.Context(), c, filepath.Join(t.TempDir(), "pack"), func(float64, image.Image) {
		if in.Add(1) > 1 {
			overlapped.Store(true)
		}
		time.Sleep(time.Millisecond)
		in.Add(-1)
	})
	if err != nil {
		t.Fatal(err)
	}
	if overlapped.Load() {
		t.Error("progress heard by two calls at once")
	}
}
