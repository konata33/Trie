package explore

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/jpeg"
	pngenc "image/png"
	"io/fs"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"trie/internal/fetch"
)

// noisePNG is a PNG of w×h pixels of noise, which does not compress, at alpha a.
func noisePNG(t *testing.T, seed uint64, w, h int, a uint8) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	r := rand.New(rand.NewPCG(seed, 1))
	for i := range img.Pix {
		img.Pix[i] = uint8(r.Uint32())
		if i%4 == 3 {
			img.Pix[i] = a
		}
	}
	var b bytes.Buffer
	if err := pngenc.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// The text names each picture where it stands by its ID in the index: one saved, one cut into screens, one not in the
// pack, one in a table with merged cells and a film's poster alike; never by a file of the pack.
func TestPackTextNamesPicturesByID(t *testing.T) {
	small, page, poster := dataURL("image/png", noisePNG(t, 1, 4, 4, 255)), dataURL("image/png", noisePNG(t, 2, 100, 400, 255)),
		dataURL("image/png", noisePNG(t, 3, 8, 8, 255))
	dir := filepath.Join(t.TempDir(), "ids")
	c := PackContent{Title: "Ids", Page: "https://x.example/ids", Fetch: offlineFetch,
		HTML: `<p>Pictures.</p><p><img src="` + small + `" alt="Small"></p><p><img src="` + page + `" alt="Page"></p>` +
			`<p><img src="https://x.example/gone.png" alt="Gone"></p>` +
			`<table><tr><td colspan="2"><img src="` + small + `" alt="Small"> again</td></tr><tr><td>a</td><td>b</td></tr></table>` +
			`<p><img src="` + poster + `" alt="Poster" data-reader-film="https://x.example/f.mp4"></p>`}
	if _, err := WriteContentPack(context.Background(), c, dir, nil); err != nil {
		t.Fatal(err)
	}
	m := manifestOf(t, dir)
	if len(m.Pictures) != 3 || len(m.Pictures[1].Files) != 2 || len(m.Missing) != 1 || m.Missing[0].What != `picture p03 ("Gone")` ||
		len(m.Films) != 1 || m.Films[0].Poster != "p04" {
		t.Fatalf("manifest %+v", m)
	}
	text, _ := os.ReadFile(filepath.Join(dir, "text.md"))
	for _, want := range []string{"![Small](p01)", "![Page](p02)", "![Gone](p03)", `<img src="p01" alt="Small"> again`,
		"![Poster](p04) [Film 1](https://x.example/f.mp4)"} {
		if !strings.Contains(string(text), want) {
			t.Errorf("text.md lacks %q:\n%s", want, text)
		}
	}
	if strings.Contains(string(text), "pictures/") {
		t.Errorf("text.md names the pack's files:\n%s", text)
	}
}

// A whole page's screens are given at their size: each at the screen's but the last, which is the page's foot, shorter,
// or taller with a sliver under it joined on; a page that ends on a screen's edge has none of its own.
func TestPackLastScreenSize(t *testing.T) {
	for _, tc := range []struct{ h, screens, last int }{{400, 2, 184}, {480, 2, 264}, {432, 2, 0}} {
		dir := filepath.Join(t.TempDir(), "page")
		c := PackContent{Work: true, Kind: KindWebsite, Title: "Page", Page: "https://x.example/page", Fetch: offlineFetch,
			Pictures: []PackPicture{{Src: dataURL("image/png", noisePNG(t, 4, 100, tc.h, 255))}}}
		if _, err := WriteContentPack(context.Background(), c, dir, nil); err != nil {
			t.Fatal(err)
		}
		p := manifestOf(t, dir).Pictures[0]
		if len(p.Files) != tc.screens || p.W != 100 || p.H != 216 || p.LastH != tc.last {
			t.Errorf("a page 100×%d: %+v", tc.h, p)
			continue
		}
		for i, f := range p.Files {
			want := p.H
			if i == len(p.Files)-1 && p.LastH > 0 {
				want = p.LastH
			}
			if got := decodeFile(t, filepath.Join(dir, f)); got.Dx() != p.W || got.Dy() != want {
				t.Errorf("a page 100×%d: %s is %v, the index says %d×%d", tc.h, f, got, p.W, want)
			}
		}
	}
}

// What an address answers that is not a picture, as a sign-in page, is not kept as one: the index lists it as not here,
// with what came; an SVG and an AVIF, which do not decode here, are pictures still.
func TestPackKeepsOnlyPictures(t *testing.T) {
	answers := map[string]fetch.Response{
		"https://x.example/login.jpg": {Status: 200, Type: "image/jpeg", Body: []byte("<!doctype html><title>Sign in</title><p>Sign in")},
		"https://x.example/d.svg": {Status: 200, Type: "image/svg+xml", Body: []byte("<?xml version=\"1.0\" encoding=\"ISO-8859-1\"?>\n" +
			"<!-- drawn by hand -->\n<!DOCTYPE svg [ <!ENTITY a \"<b>\"> ]>\n<svg xmlns=\"http://www.w3.org/2000/svg\" width=\"4\" height=\"4\"/>")},
		"https://x.example/p.avif": {Status: 200, Type: "application/octet-stream", Body: []byte("\x00\x00\x00\x1cftypavif\x00\x00\x00\x00avifmif1miaf")},
	}
	served := func(_ context.Context, link string, _ func(string) bool, _ int) (*fetch.Response, error) {
		r := answers[link]
		r.URL = link
		return &r, nil
	}
	dir := filepath.Join(t.TempDir(), "pics")
	c := PackContent{Title: "Pics", Page: "https://x.example/pics", Fetch: served,
		HTML: `<p>Three.</p><p><img src="https://x.example/login.jpg"></p><p><img src="https://x.example/d.svg"></p><p><img src="https://x.example/p.avif"></p>`}
	if _, err := WriteContentPack(context.Background(), c, dir, nil); err != nil {
		t.Fatal(err)
	}
	m := manifestOf(t, dir)
	if len(m.Missing) != 1 || m.Missing[0].Address != "https://x.example/login.jpg" || m.Missing[0].Why != "not a picture: text/html" {
		t.Errorf("a sign-in page in a picture's place: %+v", m.Missing)
	}
	if len(m.Pictures) != 2 || m.Pictures[0].ID != "p02" || m.Pictures[0].Files[0] != "pictures/02.svg" || m.Pictures[1].Files[0] != "pictures/03.avif" {
		t.Errorf("an SVG and an AVIF: %+v", m.Pictures)
	}
}

// A picture written again is a PNG when it has transparency, or was a PNG and still fits pictureBytes, else a JPEG,
// and is kept as it came unless that is smaller; a whole page's screens are PNGs only when they have transparency.
func TestPackPictureFormats(t *testing.T) {
	big := noisePNG(t, 5, 850, 850, 255) // past pictureBytes as a PNG however it is written
	if len(big) <= pictureBytes {
		t.Fatalf("the PNG is only %d bytes", len(big))
	}
	if f := fitPicture(big, ".png", pictureEdge); len(f.files) != 1 || f.files[0].ext != ".jpg" || len(f.files[0].data) >= len(big) {
		t.Errorf("a large opaque PNG is kept as %s, %d bytes of %d", f.files[0].ext, len(f.files[0].data), len(big))
	}
	clear := image.NewNRGBA(image.Rect(0, 0, 320, 1000))
	clear.SetNRGBA(0, 0, color.NRGBA{255, 255, 255, 255})
	var b bytes.Buffer
	if err := pngenc.Encode(&b, clear); err != nil {
		t.Fatal(err)
	}
	solid := image.NewRGBA(image.Rect(0, 0, 320, 1000))
	for i := range solid.Pix {
		solid.Pix[i] = 200
		if i%4 == 3 {
			solid.Pix[i] = 255
		}
	}
	var j, p bytes.Buffer
	if err := jpeg.Encode(&j, solid, nil); err != nil {
		t.Fatal(err)
	}
	if err := pngenc.Encode(&p, solid); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		data        []byte
		kind, ext   string
		transparent bool
	}{{b.Bytes(), "image/png", ".png", true}, {p.Bytes(), "image/png", ".jpg", false}, {j.Bytes(), "image/jpeg", ".jpg", false}} {
		ext, err := checkPicture(tc.data)
		if err != nil {
			t.Fatal(err)
		}
		f := fitPicture(tc.data, ext, pictureEdge)
		if len(f.files) < 2 {
			t.Fatalf("a whole %s page is %d files", tc.kind, len(f.files))
		}
		for _, s := range f.files {
			img, _, err := image.Decode(bytes.NewReader(s.data))
			if err != nil {
				t.Fatal(err)
			}
			if _, _, _, a := img.At(10, 10).RGBA(); s.ext != tc.ext || tc.transparent && a != 0 {
				t.Errorf("a screen of a %s page is %s, alpha %d", tc.kind, s.ext, a)
			}
		}
	}
}

// The text weighs against what an item holds as its pictures do: a picture it leaves no room for is listed as not here.
func TestPackTextInBudget(t *testing.T) {
	budget := packBudget
	defer func() { packBudget = budget }()
	packBudget = 1 << 20
	body := "<pre><code>" + strings.Repeat("a line of a long log\n", 700<<10/21) + "</code></pre>"
	for i := range 3 {
		body += `<p><img src="` + dataURL("image/png", noisePNG(t, uint64(10+i), 224, 224, 255)) + `"></p>`
	}
	dir := filepath.Join(t.TempDir(), "log")
	c := PackContent{Title: "Log", Page: "https://x.example/log", Fetch: offlineFetch, HTML: body}
	if _, err := WriteContentPack(context.Background(), c, dir, nil); err != nil {
		t.Fatal(err)
	}
	m := manifestOf(t, dir)
	total := 0
	for _, f := range m.Files() {
		info, err := fs.Stat(os.DirFS(dir), f)
		if err != nil {
			t.Fatal(err)
		}
		total += int(info.Size())
	}
	if total > packBudget || len(m.Pictures) != 2 || len(m.Missing) != 1 || !strings.HasPrefix(m.Missing[0].Why, "past the") {
		t.Errorf("%d bytes of text and pictures, past %d: %d pictures, missing %+v", total, packBudget, len(m.Pictures), m.Missing)
	}
}

// One date for the pack: a gallery that dates the entry on its page gives it in the index's facts, and then neither
// the index nor the text gives the feed's; an article keeps its feed's in both.
func TestPackOneDate(t *testing.T) {
	long := "<p>" + strings.Repeat("The gallery describes this page at length. ", 50) + "</p>"
	for _, tc := range []struct {
		c    PackContent
		want string
	}{
		{PackContent{Work: true, Kind: KindWebsite, Facts: []PackFact{{"收录", []string{"November 21, 2026"}}}}, ""},
		{PackContent{}, "2026-11-20"},
	} {
		c := tc.c
		c.Title, c.Page, c.Published, c.HTML, c.Fetch = "Dated", "https://x.example/dated", "2026-11-20", long, offlineFetch
		dir := filepath.Join(t.TempDir(), "dated")
		if _, err := WriteContentPack(context.Background(), c, dir, nil); err != nil {
			t.Fatal(err)
		}
		m := manifestOf(t, dir)
		text, _ := os.ReadFile(filepath.Join(dir, "text.md"))
		if m.Published != tc.want || strings.Contains(string(text), "Published") != (tc.want != "") ||
			tc.want != "" && !strings.Contains(string(text), "Published "+tc.want) {
			t.Errorf("work %v: the index gives %q, the text:\n%s", c.Work, m.Published, text)
		}
	}
}

// A film the library holds with no address of its own is given by the page it plays on.
func TestPackFilmPlaysOnPage(t *testing.T) {
	clip, err := os.ReadFile(filepath.Join("..", "video", "testdata", "h264.mp4"))
	if err != nil {
		t.Skip(err)
	}
	dir := filepath.Join(t.TempDir(), "hoy")
	c := PackContent{Work: true, Kind: KindWebsite, Title: "Hoy", Page: "https://g.example/hoy", Fetch: offlineFetch,
		Films: []PackFilm{{Src: dataURL("video/mp4", clip)}}}
	if _, err := WriteContentPack(context.Background(), c, dir, nil); err != nil {
		t.Fatal(err)
	}
	if fs := manifestOf(t, dir).Films; len(fs) != 1 || fs[0].Link != "https://g.example/hoy" {
		t.Errorf("a film held with no address: %+v", fs)
	}
}

// Inline code keeps its text as it is, its runs of spaces, tabs and no-break spaces among it, in a paragraph, a
// heading, a link and a table; a link to part of the page finds its target when it is percent-encoded, and when it is a
// table's row group or row, whose anchor goes at the start of its first cell; a table with merged cells is HTML
// through and through, its cells' links, emphasis, code and pictures too.
func TestMarkdownKeepsCodeAndTargets(t *testing.T) {
	local := func(src string) string {
		if src == "data:image/png;base64,AAAA" {
			return "p01"
		}
		return src
	}
	for _, tc := range []struct{ name, in, want string }{
		{"code's spaces", `<p>Match <code>title="A  B"</code>  exactly.</p>`, "Match `title=\"A  B\"` exactly."},
		{"code's tab and no-break spaces", "<p><code>a\tb&nbsp;&nbsp;c</code></p>", "`a\tb\u00a0\u00a0c`"},
		{"code in a heading, a link and a table", `<h2>Use <code>x  y</code></h2><p><a href="https://x.example/d"><code>go  vet</code></a></p><table><tr><th>A</th></tr><tr><td><code>p  q</code></td></tr></table>`,
			"## Use `x  y`\n\n[`go  vet`](https://x.example/d)\n\n| A |\n| --- |\n| `p  q` |"},
		{"percent-encoded target", `<p><a href="#%E4%B8%80">First</a></p><h2 id="一">One</h2>`, "[First](#%E4%B8%80)\n\n## <a id=\"一\"></a>One"},
		{"a row group as target", `<p><a href="#pricing">Pricing</a></p><table><tbody id="pricing"><tr><td>Free</td><td>0</td></tr></tbody></table>`,
			"[Pricing](#pricing)\n\n|  |  |\n| --- | --- |\n| <a id=\"pricing\"></a>Free | 0 |"},
		{"a row as target", `<p><a href="#pro">Pro</a></p><table><tr><th>Plan</th></tr><tr id="pro"><td>Pro</td></tr></table>`,
			"[Pro](#pro)\n\n| Plan |\n| --- |\n| <a id=\"pro\"></a>Pro |"},
		{"merged cells in HTML", `<p><a href="#t">T</a></p><table><tr><th colspan="2">Plan &amp; price</th></tr><tbody id="t"><tr><td><a href="https://x.example/a?b=1&amp;c=2">Look <em>up</em></a></td>` +
			`<td><strong>10</strong> <code>a  &lt;b&gt;</code><br><img src="data:image/png;base64,AAAA" alt="A &quot;q&quot;"> <a href="#gone">gone</a></td></tr></tbody></table>`,
			"[T](#t)\n\n<table>\n<tr><th colspan=\"2\">Plan &amp; price</th></tr>\n<tr><td><a id=\"t\"></a><a href=\"https://x.example/a?b=1&amp;c=2\">Look <em>up</em></a></td>" +
				"<td><strong>10</strong> <code>a  &lt;b&gt;</code><br><img src=\"p01\" alt=\"A &quot;q&quot;\"> <a href=\"https://x.example/post#gone\">gone</a></td></tr>\n</table>"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := strings.TrimSuffix(markdownOf(tc.in, "https://x.example/post", local), "\n"); got != tc.want {
				t.Errorf("got\n%s\nwant\n%s", got, tc.want)
			}
		})
	}
	if out := markdownOf(`<p><code>a  b</code></p>`, "", local); strings.Contains(out, "\x00") {
		t.Errorf("a stand-in for code's spaces is left: %q", out)
	}
}
