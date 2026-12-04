package explore

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	pngenc "image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"trie/internal/fetch"
	"trie/internal/packstore"
)

// onePNG is a picture the library holds: a 1×1 PNG, whole.
const onePNG = "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAIAAACQd1PeAAAAEUlEQVR4nAAEAPv/AhEiMwMAALYAaTbffCwAAAAASUVORK5CYII="

// An article's content pack holds its text in Markdown with its pictures in place, the pictures as their own files in
// reading order, its clips, and an index that says it is the article, not its site; what could not be read is listed.
func TestWriteContentPack(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "zine")
	png := onePNG
	served := func(_ context.Context, link string, _ func(string) bool, _ int) (*fetch.Response, error) {
		if link == "https://x.example/b.jpg" {
			return &fetch.Response{URL: link, Status: 200, Type: "image/jpeg", Body: tinyJPEG(t)}, nil
		}
		return nil, errors.New("offline")
	}
	c := PackContent{Title: "Zine Era", From: "Letterform Archive", Page: "https://x.example/zine", Authors: []string{"greg@x.example (Greg)"},
		Published: "2026-11-01", Fetch: served,
		HTML: `<h2>Intro</h2><figure><img src="` + png + `" alt="cover"><figcaption>The cover</figcaption></figure>` +
			`<p>Words with <a href="https://x.example/l">a link</a>.</p><p><img src="https://x.example/b.jpg" alt="Back"></p>` +
			`<p><img src="https://x.example/gone.jpg"></p><p><video src="https://x.example/v.mp4"></video></p>`}
	var last float64
	p, err := WriteContentPack(context.Background(), c, dir, func(done float64, _ image.Image) { last = done })
	if err != nil {
		t.Fatal(err)
	}
	if p.Images != 2 || last != 1 {
		t.Errorf("saved %d pictures, progress at %v; want 2 and 1", p.Images, last)
	}
	for _, f := range []string{"pictures/01.png", "pictures/02.jpg", "text.md", "manifest.json"} {
		if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
			t.Errorf("no %s", f)
		}
	}
	if _, err := os.Stat(dir + ".part"); err == nil {
		t.Error("left its .part folder")
	}
	text, _ := os.ReadFile(filepath.Join(dir, "text.md"))
	for _, want := range []string{"# Zine Era\n", "Greg · Letterform Archive", "Published 2026-11-01", "## Intro",
		"![cover](p01)\n\n_The cover_", "[a link](https://x.example/l)", "![Back](p02)",
		"![](p03)", "[Film 1](https://x.example/v.mp4)"} {
		if !strings.Contains(string(text), want) {
			t.Errorf("text.md lacks %q:\n%s", want, text)
		}
	}
	m := manifestOf(t, dir)
	if m.Shape != packstore.ShapeArticle || m.Name != "Zine Era" || m.Source != "https://x.example/zine" || m.From != "Letterform Archive" ||
		strings.Join(m.Authors, "|") != "Greg" || m.Published != "2026-11-01" || m.Captured == "" || m.Text == nil || m.Text.File != "text.md" {
		t.Errorf("manifest's properties %+v", m)
	}
	if len(m.Pictures) != 2 || m.Pictures[0].ID != "p01" || m.Pictures[0].Files[0] != "pictures/01.png" || m.Pictures[0].Name != "The cover" || m.Pictures[0].NameFrom != "caption" ||
		m.Pictures[1].Files[0] != "pictures/02.jpg" || m.Pictures[1].Name != "Back" || m.Pictures[1].NameFrom != "alt" {
		t.Errorf("manifest's pictures %+v", m.Pictures)
	}
	if len(m.Films) != 1 || m.Films[0].ID != "f01" || m.Films[0].Link != "https://x.example/v.mp4" || !strings.HasPrefix(m.Films[0].Note, "given by its address only") {
		t.Errorf("manifest's films %+v", m.Films)
	}
	if len(m.Missing) != 1 || m.Missing[0].Address != "https://x.example/gone.jpg" {
		t.Errorf("manifest's missing %+v", m.Missing)
	}
	if _, err := WriteContentPack(context.Background(), c, dir, nil); err == nil {
		t.Error("wrote over a pack")
	}
}

// An article's index names only what its pack has: no pictures folder and no word of pictures or films when it has
// none; its embeds and interactive figures listed as not in it; a film shown by a poster pointed at that poster.
func TestPackNamesOnlyWhatItHas(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "plain")
	c := PackContent{Title: "Plain", Page: "https://x.example/plain", Fetch: offlineFetch,
		HTML: `<p>Words only.</p><p id="reader-embed-1"><a href="https://youtu.be/x">YouTube: A talk</a></p>` +
			`<p><a href="https://x.example/plain#demo">互动示例，在原网页查看</a></p>`}
	if _, err := WriteContentPack(context.Background(), c, dir, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "pictures")); err == nil {
		t.Error("an empty pictures folder")
	}
	m := manifestOf(t, dir)
	if len(m.Pictures) != 0 || len(m.Films) != 0 || m.Text == nil {
		t.Errorf("manifest names what the pack lacks %+v", m)
	}
	if len(m.Embeds) != 1 || m.Embeds[0] != (packstore.Link{N: 1, Text: "YouTube: A talk", Href: "https://youtu.be/x"}) {
		t.Errorf("manifest's embeds %+v", m.Embeds)
	}
	if len(m.Interactive) != 1 || m.Interactive[0].N != 1 || m.Interactive[0].Href != "https://x.example/plain#demo" {
		t.Errorf("manifest's interactive figures %+v", m.Interactive)
	}
	text, _ := os.ReadFile(filepath.Join(dir, "text.md"))
	for _, want := range []string{"Embed 1: [YouTube: A talk](https://youtu.be/x)", "[Interactive figure 1: see it on the original page](https://x.example/plain#demo)"} {
		if !strings.Contains(string(text), want) {
			t.Errorf("text.md lacks %q:\n%s", want, text)
		}
	}

	dir = filepath.Join(t.TempDir(), "poster")
	c = PackContent{Title: "Poster", Page: "https://x.example/poster", Fetch: offlineFetch,
		HTML: `<p>A film.</p><p><img src="` + onePNG + `" alt="Poster" data-reader-film="https://x.example/f.mp4"></p>`}
	if _, err := WriteContentPack(context.Background(), c, dir, nil); err != nil {
		t.Fatal(err)
	}
	m = manifestOf(t, dir)
	if len(m.Pictures) != 1 || m.Pictures[0].Files[0] != "pictures/01.png" || len(m.Films) != 1 || m.Films[0].Link != "https://x.example/f.mp4" || m.Films[0].Poster != "p01" {
		t.Errorf("a film shown by a poster: %+v %+v", m.Pictures, m.Films)
	}
}

// A work's pack holds its pictures in its gallery's order and its facts, which its index gives as properties; its
// gallery's short words are in the index.
func TestWorkContentPack(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "lumen")
	c := PackContent{Work: true, Kind: KindBrand, Title: "Lumen", From: "Rebrand Gallery", Page: "https://g.example/lumen", Site: "https://lumen.example",
		Designer: "Studio K", HTML: "<p>A calm rebrand.</p>", Facts: []PackFact{{"配色", []string{"#112233", "#FFFFFF"}}, {"字体", []string{"Söhne"}}},
		Pictures: []PackPicture{{Src: onePNG, Name: "First screen"}, {Src: "data:image/webp;base64,UklGRhoAAABXRUJQVlA4TA0AAAAvAAAAEAcQERGIiP4HAA==", Name: "Logo"}}}
	if _, err := WriteContentPack(context.Background(), c, dir, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "text.md")); err == nil {
		t.Error("a text.md for a work's few words")
	}
	m := manifestOf(t, dir)
	if m.Shape != packstore.ShapeWork || m.Category != "brand" || m.Site != "https://lumen.example" || m.Designer != "Studio K" || m.Words != "A calm rebrand." {
		t.Errorf("manifest's properties %+v", m)
	}
	if facts := fmt.Sprint(m.Facts); facts != "[{Palette [#112233 #FFFFFF]} {Typefaces [Söhne]}]" {
		t.Errorf("manifest's facts %s", facts)
	}
	if len(m.Pictures) != 2 || m.Pictures[0].Files[0] != "pictures/01.png" || m.Pictures[0].Name != "First screen" || m.Pictures[0].NameFrom != "gallery" ||
		m.Pictures[1].Files[0] != "pictures/02.webp" || m.Pictures[1].Name != "Logo" {
		t.Errorf("manifest's pictures %+v", m.Pictures)
	}
}

// A website's pack has no text.md: the gallery's words are in its index; the date the gallery gives stands in for the
// feed's; a film is named as the gallery names it.
func TestWebsiteIndex(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "exe")
	c := PackContent{Work: true, Kind: KindWebsite, Title: "exe.dev", From: "Lapa Ninja", Page: "https://g.example/exe", Site: "https://exe.dev/", Published: "2026-11-20",
		Facts: []PackFact{{"收录", []string{"November 21, 2026"}}},
		Films: []PackFilm{{Src: "https://g.example/contact.mp4", Link: "https://g.example/contact.mp4", Name: "Contact Page"}},
		HTML:  "<p>Prod for your agents.</p>", Pictures: []PackPicture{{Src: onePNG, Name: "Home page"}}}
	if _, err := WriteContentPack(context.Background(), c, dir, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "text.md")); err == nil {
		t.Error("a website's pack has a text.md")
	}
	m := manifestOf(t, dir)
	if m.Published != "" {
		t.Error("the feed's date beside the date the gallery gives")
	}
	if m.Words != "Prod for your agents." || fmt.Sprint(m.Facts) != "[{Added [November 21, 2026]}]" {
		t.Errorf("manifest's words and facts %q %v", m.Words, m.Facts)
	}
	if len(m.Films) != 1 || m.Films[0].Name != "Contact Page" || m.Films[0].Link != "https://g.example/contact.mp4" {
		t.Errorf("manifest's films %+v", m.Films)
	}
}

// The facts a work's gallery gives are written in the index's words: the reader's own labels and score names, and the
// mark that joins a work's makers, are not.
func TestWorkFactsInEnglish(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "psp")
	c := PackContent{Work: true, Kind: KindWebsite, Title: "PSP Production", Page: "https://g.example/psp", Designer: "Lynksen、Ross Burylo",
		Facts:    []PackFact{{"评分", []string{"总分 7.33", "设计 7.5", "可用性 7.06", "创意 7.31", "内容 7.44"}}, {"类别", []string{"Film & TV"}}, {"平台", []string{"Webflow"}}},
		Pictures: []PackPicture{{Src: onePNG, Name: "Home page"}}}
	if _, err := WriteContentPack(context.Background(), c, dir, nil); err != nil {
		t.Fatal(err)
	}
	m := manifestOf(t, dir)
	facts := fmt.Sprint(m.Facts)
	if m.Designer != "Lynksen, Ross Burylo" || facts != "[{Scores [Overall 7.33 Design 7.5 Usability 7.06 Creativity 7.31 Content 7.44]} {Categories [Film & TV]} {Platforms [Webflow]}]" {
		t.Errorf("manifest's designer and facts %q %s", m.Designer, facts)
	}
	if strings.ContainsAny(m.Designer+facts, "、总类平") {
		t.Errorf("manifest keeps the reader's own words: %q %s", m.Designer, facts)
	}
}

// A film is never in the pack: the index gives its address, length and size, and stills taken where it changes, a
// folder a film with a sheet of them all, read from the copy the library holds; a film known only by its address is
// not read but linked, with how to take its stills; one that does not decode gets no stills, the index saying why.
func TestPackFilms(t *testing.T) {
	clip, err := os.ReadFile(filepath.Join("..", "video", "testdata", "h264.mp4"))
	if err != nil {
		t.Skip(err)
	}
	held := "data:video/mp4;base64," + base64.StdEncoding.EncodeToString(clip)
	dir := filepath.Join(t.TempDir(), "tilt")
	c := PackContent{Work: true, Kind: KindEffect, Title: "Tilt", From: "Vibe Design Tips", Page: "https://x.example/tilt",
		Fetch: offlineFetch, HTML: "<p>Tilt the card toward the pointer.</p>",
		Films: []PackFilm{{Src: held, Link: "https://x.example/demo.mp4"}, {Src: "https://x.example/remote.mp4", Link: "https://x.example/remote.mp4"},
			{Src: "data:video/mp4;base64,bm90IGEgZmlsbQ=="}}}
	p, err := WriteContentPack(context.Background(), c, dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"frames/01/01-0.00s.jpg", "frames/01/06-0.60s.jpg", "frames/01/sheet.jpg"} {
		if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(f))); err != nil {
			t.Errorf("no %s", f)
		}
	}
	for _, gone := range []string{"films", "frames/02", "frames/03"} {
		if _, err := os.Stat(filepath.Join(dir, gone)); err == nil {
			t.Errorf("the pack has %s", gone)
		}
	}
	if p.Films != 1 {
		t.Errorf("stills of %d films", p.Films)
	}
	m := manifestOf(t, dir)
	if m.Shape != packstore.ShapeWork || m.Category != "motion" || len(m.Films) != 3 {
		t.Fatalf("manifest %+v", m)
	}
	if f := m.Films[0]; f.Link != "https://x.example/demo.mp4" || fmt.Sprintf("%.2f", f.Length) != "0.70" || f.W != 64 || f.H != 48 || len(f.Stills) != 6 ||
		f.Stills[0].File != "frames/01/01-0.00s.jpg" || f.Sheet != "frames/01/sheet.jpg" {
		t.Errorf("a film held: %+v", f)
	}
	if f := m.Films[1]; f.Link != "https://x.example/remote.mp4" || !strings.HasPrefix(f.Note, "given by its address only") {
		t.Errorf("a film known by its address: %+v", f)
	}
	if f := m.Films[2]; f.Link != "https://x.example/tilt" || len(f.Stills) != 0 || !strings.HasPrefix(f.Note, "no stills") {
		t.Errorf("a film that does not decode: %+v", f)
	}
}

// Whether to download what a pack only links is the reader's call: no index tells their AI to.
func TestPackLeavesDownloadsToTheReader(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "links")
	c := PackContent{Title: "Links", Page: "https://x.example/links", Fetch: offlineFetch,
		HTML: `<p>Words.</p><p><img src="https://x.example/far.png" alt="Far"></p><p><video src="https://x.example/v.mp4"></video></p>`}
	if _, err := WriteContentPack(context.Background(), c, dir, nil); err != nil {
		t.Fatal(err)
	}
	index, _ := os.ReadFile(filepath.Join(dir, packstore.ManifestFile))
	for _, word := range []string{"download", "Download", "curl", "ffmpeg", "Fetch "} {
		if strings.Contains(string(index), word) {
			t.Errorf("the index says %q:\n%s", word, index)
		}
	}
}

// A whole page (a desktop's from 1.6 times as tall as wide) is kept as its 16:10 screens from the top, a phone's as a
// phone's screens, a sliver at its foot joining
// the last; a picture larger than an AI looks at is scaled down; past an item's budget a picture is listed by its
// address instead.
func TestPackPictures(t *testing.T) {
	noise := func(w, h int) string {
		img := image.NewNRGBA(image.Rect(0, 0, w, h))
		for i := range img.Pix {
			img.Pix[i] = byte(i*7919 + i/w*104729)
			if i%4 == 3 {
				img.Pix[i] = 255
			}
		}
		var b bytes.Buffer
		if err := pngenc.Encode(&b, img); err != nil {
			t.Fatal(err)
		}
		return "data:image/png;base64," + base64.StdEncoding.EncodeToString(b.Bytes())
	}
	page, wide, phone, tall := noise(160, 1010), noise(3000, 200), noise(120, 780), noise(200, 340)
	budget, narrow := packBudget, phoneWidth
	defer func() { packBudget, phoneWidth = budget, narrow }()
	phoneWidth = 150 // the page 160 wide stands for a desktop's
	dir := filepath.Join(t.TempDir(), "joyco")
	c := PackContent{Work: true, Kind: KindWebsite, Title: "JOYCO", Page: "https://x.example/joyco", Fetch: offlineFetch,
		Pictures: []PackPicture{{Src: page, Name: "Home"}, {Src: wide, Name: "Footer"}, {Src: "https://x.example/far.png", Name: "Blog"}, {Src: phone, Name: "Mobile"}, {Src: tall, Name: "Showcase"}}}
	if _, err := WriteContentPack(context.Background(), c, dir, nil); err != nil {
		t.Fatal(err)
	}
	if last := decodeFile(t, filepath.Join(dir, "pictures", "04-03.jpg")); last.Dx() != 120 || last.Dy() != 262 {
		t.Errorf("the phone's page's last screen is %v", last)
	}
	screens, _ := filepath.Glob(filepath.Join(dir, "pictures", "01-*.jpg"))
	if len(screens) != 10 {
		t.Errorf("the whole page is %d screens", len(screens))
	}
	if last := decodeFile(t, filepath.Join(dir, "pictures", "01-10.jpg")); last.Dx() != 160 || last.Dy() != 110 {
		t.Errorf("its last screen is %v", last)
	}
	if b := decodeFile(t, filepath.Join(dir, "pictures", "02.png")); b.Dx() != pictureEdge {
		t.Errorf("the wide picture is %v", b)
	}
	if screens, _ := filepath.Glob(filepath.Join(dir, "pictures", "05-*.jpg")); len(screens) != 3 {
		t.Errorf("a desktop's page 1.7 times as tall as wide is %d screens", len(screens))
	}
	m := manifestOf(t, dir)
	files := 0
	for _, p := range m.Pictures {
		files += len(p.Files)
	}
	if len(m.Pictures) != 4 || files != 17 {
		t.Fatalf("%d pictures in %d files: %+v", len(m.Pictures), files, m.Pictures)
	}
	for i, want := range []struct {
		id, first, last, name string
		w, h, ow, oh          int
	}{
		{"p01", "pictures/01-01.jpg", "pictures/01-10.jpg", "Home", 160, 100, 160, 1010},
		{"p02", "pictures/02.png", "pictures/02.png", "Footer", 2560, 170, 3000, 200},
		{"p04", "pictures/04-01.jpg", "pictures/04-03.jpg", "Mobile", 120, 259, 120, 780},
	} {
		p := m.Pictures[i]
		if p.ID != want.id || p.Files[0] != want.first || p.Files[len(p.Files)-1] != want.last || p.Name != want.name || p.W != want.w || p.H != want.h || p.OW != want.ow || p.OH != want.oh {
			t.Errorf("picture %s: %+v", want.id, p)
		}
	}
	if len(m.Missing) != 1 || m.Missing[0] != (packstore.Missing{What: `picture p03 ("Blog")`, Address: "https://x.example/far.png", Why: "offline"}) {
		t.Errorf("manifest's missing %+v", m.Missing)
	}
	packBudget = 64 << 10
	dir = filepath.Join(t.TempDir(), "small")
	if _, err := WriteContentPack(context.Background(), c, dir, nil); err != nil {
		t.Fatal(err)
	}
	if m := manifestOf(t, dir); !slices.Contains(m.Missing, packstore.Missing{What: `picture p02 ("Footer")`, Why: "past the 0 MB Trie gives one item"}) {
		t.Errorf("past the budget: %+v", m.Missing)
	}
}

// Pictures that would not all fit the budget are each kept smaller, not the last of them left out.
func TestPackPicturesShrinkToFit(t *testing.T) {
	noise := func(seed, w, h int) string {
		img := image.NewNRGBA(image.Rect(0, 0, w, h))
		x := uint32(seed)
		for i := range img.Pix {
			x ^= x << 13 // xorshift: noise that does not compress
			x ^= x >> 17
			x ^= x << 5
			img.Pix[i] = byte(x)
			if i%4 == 3 {
				img.Pix[i] = 255
			}
		}
		var b bytes.Buffer
		if err := pngenc.Encode(&b, img); err != nil {
			t.Fatal(err)
		}
		return "data:image/png;base64," + base64.StdEncoding.EncodeToString(b.Bytes())
	}
	budget := packBudget
	defer func() { packBudget = budget }()
	packBudget = 3 << 20 // two pictures that fit only scaled down
	dir := filepath.Join(t.TempDir(), "talk")
	c := PackContent{Title: "Talk", Page: "https://x.example/talk", Fetch: offlineFetch,
		HTML: `<p>Slides.</p><p><img src="` + noise(1, 2400, 1350) + `" alt="One"></p><p><img src="` + noise(2, 2400, 1350) + `" alt="Two"></p>`}
	if _, err := WriteContentPack(context.Background(), c, dir, nil); err != nil {
		t.Fatal(err)
	}
	m := manifestOf(t, dir)
	if len(m.Missing) != 0 || len(m.Pictures) != 2 || m.Pictures[1].Name != "Two" || m.Pictures[1].NameFrom != "alt" || m.Pictures[1].OW != 2400 || m.Pictures[1].OH != 1350 {
		t.Errorf("past the budget at full size: %+v %+v", m.Pictures, m.Missing)
	}
	total := 0
	filepath.Walk(dir, func(_ string, fi os.FileInfo, err error) error {
		if err == nil && !fi.IsDir() {
			total += int(fi.Size())
		}
		return nil
	})
	if total > packBudget {
		t.Errorf("the pack is %d bytes, past %d", total, packBudget)
	}
}

// manifestOf is the manifest of the pack in dir.
func manifestOf(t *testing.T, dir string) packstore.Manifest {
	t.Helper()
	m, err := packstore.ReadManifest(os.DirFS(dir))
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func offlineFetch(context.Context, string, func(string) bool, int) (*fetch.Response, error) {
	return nil, errors.New("offline")
}

func decodeFile(t *testing.T, path string) image.Rectangle {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	c, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	return image.Rect(0, 0, c.Width, c.Height)
}

// Pictures that all share one name each keep it in the index.
func TestPackPictureNames(t *testing.T) {
	png := onePNG
	webp := "data:image/webp;base64,UklGRhoAAABXRUJQVlA4TA0AAAAvAAAAEAcQERGIiP4HAA=="
	dir := filepath.Join(t.TempDir(), "opera")
	c := PackContent{Kind: KindType, Title: "Opera", Page: "https://x.example/opera", Fetch: offlineFetch,
		HTML: `<p>Set in Sectra.</p><figure><img src="` + png + `" alt="Opera, set in Sectra"></figure><figure><img src="` + webp + `" alt="Opera, set in Sectra"></figure>`}
	if _, err := WriteContentPack(context.Background(), c, dir, nil); err != nil {
		t.Fatal(err)
	}
	m := manifestOf(t, dir)
	if len(m.Pictures) != 2 || m.Pictures[0].Name != "Opera, set in Sectra" || m.Pictures[1].Name != m.Pictures[0].Name {
		t.Errorf("one name for every picture: %+v", m.Pictures)
	}
	// An article in the type door is still about type.
	if m.Shape != packstore.ShapeArticle || m.Category != "type-in-use" {
		t.Errorf("an article in the type door: %q %q", m.Shape, m.Category)
	}
}

// Several authors given as one are named each on their own when each is a whole name; a surname before a given name stays.
func TestAuthorNames(t *testing.T) {
	got := authorNames([]string{"hi@antfu.me (Anthony Fu)", "Megan Chan, Rachel Banawa", "Chan, Megan", "Mark & Sam"})
	if strings.Join(got, "|") != "Anthony Fu|Megan Chan|Rachel Banawa|Chan, Megan|Mark & Sam" {
		t.Errorf("authors %q", got)
	}
}

// tinyJPEG is a JPEG of one pixel.
func tinyJPEG(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := jpeg.Encode(&b, image.NewGray(image.Rect(0, 0, 1, 1)), nil); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}
