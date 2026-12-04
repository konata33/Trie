package reading

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"trie/internal/fetch"
	"trie/internal/library"
)

// a work kept as its feed's card alone, before the gallery's own entry page was read, stays as kept for a read alone
// and is read again behind the reader into the gallery's work page; a work read from the gallery's page is not read
// again
func TestCardWorkReadBehind(t *testing.T) {
	store := open(t, ":memory:", gallerySnapshot)
	id := importXML(t, store, "aw", `<rss><channel><title>Awwwards - Sites of the day</title><link>https://www.awwwards.com</link><item><title>Agrumea Farm</title><link>`+awardURL+`</link>
    <description><![CDATA[<div><img src='https://www.awwwards.com/awards/submissions/2026/09/agrumea.jpg' alt='Agrumea Farm'/></div>An immersive web journey through Agrumea Farm.]]></description></item></channel></rss>`, "https://feeds.feedburner.com/awwwards-sites-of-the-day")
	var pages atomic.Int32
	reader := New(store, serve(func(url string, _ func(string) bool, _ int) (*fetch.Response, error) {
		body := jpeg
		if url == awardURL {
			pages.Add(1)
			body = []byte(awardPage)
		}
		return reply(url, 200, "text/html", body), nil
	}), withFragment(direct))
	card := `{"name":"Agrumea Farm","designer":null,"site":null,"host":null,"builtWith":null,"facts":[],"sections":[],"poster":"` + tinyPNG + `","video":null}`
	fb := must[*library.FeedBody](t)(store.FeedContent(id))
	version := imageCacheVersion
	save(t, store, library.ArticleContent{ArticleID: id, Status: "ready", HTML: "<p>An immersive web journey through Agrumea Farm.</p>", TextLength: 47, Links: []string{},
		FetchedAt: "2026-11-20T00:00:00Z", SourceURL: awardURL, SourceKind: "page", FeedVersion: &fb.Version, ImageCacheVersion: &version, Work: json.RawMessage(card)})
	got := read(t, reader, id, false)
	check(t, pages.Load() == 0 && workOf(t, got) != nil && len(workOf(t, got).Facts) == 0, "a read alone reached the page: %d", pages.Load())
	mended := make(chan string, 1)
	reader.Mended = func(id string) { mended <- id }
	reader.ReadBehind(id)
	select {
	case <-mended:
	case <-time.After(20 * time.Second):
		t.Fatal("the card was not read again")
	}
	idle(t, reader, id)
	w := workOf(t, read(t, reader, id, false))
	check(t, w != nil && w.FromPage && len(w.Facts) > 0 && pages.Load() == 1, "the card did not become the work page: %d pages, %+v", pages.Load(), w)
	reader.ReadBehind(id)
	idle(t, reader, id)
	check(t, pages.Load() == 1, "a work read from its page was read again")
}

// ReadAgain is ReadBehind waited for: once it returns, a work kept from its card is the gallery's work page, and Mended
// was told; a work read from its page it leaves as it is, at once
func TestCardWorkReadAgain(t *testing.T) {
	store := open(t, ":memory:", gallerySnapshot)
	id := importXML(t, store, "aw", `<rss><channel><title>Awwwards - Sites of the day</title><link>https://www.awwwards.com</link><item><title>Agrumea Farm</title><link>`+awardURL+`</link>
    <description><![CDATA[<div><img src='https://www.awwwards.com/awards/submissions/2026/09/agrumea.jpg' alt='Agrumea Farm'/></div>An immersive web journey through Agrumea Farm.]]></description></item></channel></rss>`, "https://feeds.feedburner.com/awwwards-sites-of-the-day")
	var pages atomic.Int32
	reader := New(store, serve(func(url string, _ func(string) bool, _ int) (*fetch.Response, error) {
		body := jpeg
		if url == awardURL {
			pages.Add(1)
			body = []byte(awardPage)
		}
		return reply(url, 200, "text/html", body), nil
	}), withFragment(direct))
	card := `{"name":"Agrumea Farm","designer":null,"site":null,"host":null,"builtWith":null,"facts":[],"sections":[],"poster":"` + tinyPNG + `","video":null}`
	fb := must[*library.FeedBody](t)(store.FeedContent(id))
	version := imageCacheVersion
	save(t, store, library.ArticleContent{ArticleID: id, Status: "ready", HTML: "<p>An immersive web journey through Agrumea Farm.</p>", TextLength: 47, Links: []string{},
		FetchedAt: "2026-11-20T00:00:00Z", SourceURL: awardURL, SourceKind: "page", FeedVersion: &fb.Version, ImageCacheVersion: &version, Work: json.RawMessage(card)})
	var told atomic.Bool
	reader.Mended = func(string) { told.Store(true) }
	reader.ReadAgain(id)
	w := workOf(t, *content(t, store, id))
	check(t, told.Load() && w != nil && w.FromPage && len(w.Facts) > 0 && pages.Load() == 1, "not the work page once ReadAgain returned: told %v, %d pages, %+v",
		told.Load(), pages.Load(), w)
	reader.ReadAgain(id)
	check(t, pages.Load() == 1, "a work read from its page was read again")
}

// a card read again into a card again (the gallery's page still gives no work) is kept as it was, and nobody is told
func TestCardReadAgainIntoCard(t *testing.T) {
	store := open(t, ":memory:", gallerySnapshot)
	id := importXML(t, store, "g", `<rss><channel><title>G</title><link>https://gallery.example/</link><item><title>Tokyo Atlas</title><link>https://gallery.example/w/atlas</link>`+
		`<description><![CDATA[<img src="https://gallery.example/atlas.webp">]]></description></item></channel></rss>`, "https://gallery.example/feed")
	var pages atomic.Int32
	reader := New(store, serve(func(url string, _ func(string) bool, _ int) (*fetch.Response, error) {
		if strings.HasSuffix(url, ".webp") {
			return reply(url, 200, "image/png", png), nil
		}
		pages.Add(1)
		return reply(url, 200, "text/html", []byte(`<html><body><div id="app"></div></body></html>`)), nil
	}), withFragment(direct))
	reader.Gallery = func(src library.Source, a library.Article, _ *library.FeedBody) *Card { return &Card{Name: a.Title} }
	first := read(t, reader, id, false)
	check(t, cardWork(first), "the card: %+v", first)
	var told atomic.Bool
	reader.Mended = func(string) { told.Store(true) }
	reader.ReadBehind(id)
	// The read behind starts on a goroutine of its own: wait for it to reach the page, then to end.
	for i := 0; i < 500 && pages.Load() < 2; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	idle(t, reader, id)
	check(t, pages.Load() == 2 && !told.Load() && content(t, store, id).FetchedAt == first.FetchedAt, "%d pages, told %v", pages.Load(), told.Load())
}

// a work page with no words of its own (Land-book) is kept like any other: opened again, it comes from the library
func TestWordlessWorkKept(t *testing.T) {
	store := open(t, ":memory:", gallerySnapshot)
	entry := "https://land-book.com/websites/1-atlas"
	id := importXML(t, store, "lb", `<rss><channel><title>Land-book</title><link>https://land-book.com</link><item><title>Atlas</title><link>`+entry+`</link>
    <description><![CDATA[<img src="https://cdn.land-book.com/atlas.webp">]]></description></item></channel></rss>`, "https://land-book.com/rss.xml")
	cut := func(y0, y1, name string) string {
		return `<div class="website-item"><img src="https://cdn.land-book.com/image/0x` + y0 + `:2880x` + y1 + `/1200x0/website/1/shot"><div class="website-item-details"><a href="/sections/x">` + name + `</a></div></div>`
	}
	page := `<html><body><div class="website-content"><h1>Atlas</h1><a aria-label="Visit website" href="https://atlas.example/?ref=land-book.com">Visit</a>
<div id="website-tabpane-sections">` + cut("900", "1800", "Features") + cut("0", "900", "Hero") + `</div></div></body></html>`
	var pages atomic.Int32
	reader := New(store, serve(func(url string, _ func(string) bool, _ int) (*fetch.Response, error) {
		if url == entry {
			pages.Add(1)
			return reply(url, 200, "text/html", []byte(page)), nil
		}
		return reply(url, 200, "image/png", png), nil
	}), withFragment(direct))
	got := read(t, reader, id, false)
	w := workOf(t, got)
	check(t, w != nil && w.FromPage && strings.TrimSpace(got.HTML) == "" && len(w.Sections) == 1 && w.Sections[0].Name == "Features" && value(w.Site) == "https://atlas.example/",
		"%+v %+v", got, w)
	again := read(t, reader, id, false)
	check(t, again.FromCache && pages.Load() == 1 && workOf(t, again) != nil, "a wordless work was not kept: %d pages, %+v", pages.Load(), again)
}

// a work whose first screen is its whole page in one picture keeps it whole, one picture, its screenshots after it as
// the gallery gives them; the work is marked as kept whole, so it is not read again
func TestWholePageWork(t *testing.T) {
	long, short := pngBytes(t, 160, 1010), pngBytes(t, 160, 100)
	work := func(shots int) *library.GalleryWork {
		t.Helper()
		store := open(t, ":memory:", gallerySnapshot)
		entry := "https://land-book.com/websites/1-atlas"
		id := importXML(t, store, "lb", `<rss><channel><title>Land-book</title><link>https://land-book.com</link><item><title>Atlas</title><link>`+entry+`</link>
    <description><![CDATA[<img src="https://cdn.land-book.com/atlas.webp">]]></description></item></channel></rss>`, "https://land-book.com/rss.xml")
		items := `<div class="website-item"><img src="https://cdn.land-book.com/image/0x0:2880x99/1200x0/website/1/hero"><div class="website-item-details"><a href="/sections/hero">Hero</a></div></div>`
		for i := range shots {
			y := strconv.Itoa(100 + i)
			items += `<div class="website-item"><img src="https://cdn.land-book.com/image/0x` + y + `:2880x` + y + `/1200x0/website/1/shot"><div class="website-item-details"><a href="/sections/x">Shot</a></div></div>`
		}
		page := `<html><body><div class="website-content"><h1>Atlas</h1><a aria-label="Visit website" href="https://atlas.example/">Visit</a>
<div id="website-tabpane-sections">` + items + `</div></div></body></html>`
		reader := New(store, serve(func(url string, _ func(string) bool, _ int) (*fetch.Response, error) {
			switch {
			case url == entry:
				return reply(url, 200, "text/html", []byte(page)), nil
			case strings.HasSuffix(url, "/hero"):
				return reply(url, 200, "image/png", long), nil
			}
			return reply(url, 200, "image/png", short), nil
		}), withFragment(direct))
		return workOf(t, read(t, reader, id, false))
	}
	height := func(data *string) int {
		t.Helper()
		_, enc, _ := strings.Cut(value(data), ";base64,")
		b, _ := base64.StdEncoding.DecodeString(enc)
		c, _, err := image.DecodeConfig(bytes.NewReader(b))
		if err != nil {
			t.Fatalf("no picture: %.40s", value(data))
		}
		return c.Height
	}
	w := work(0)
	check(t, w != nil && w.Whole && height(w.Poster) == 1010 && len(w.Sections) == 0, "the page whole: %d shots", len(w.Sections))
	w = work(12)
	check(t, w != nil && height(w.Poster) == 1010 && len(w.Sections) == 12 && height(w.Sections[0].Image) == 100, "the page and its shots: %d shots", len(w.Sections))
}

// a first screen or a screenshot that is a whole page and comes after the read is kept whole, in its own place, adding no
// pictures; a work kept before whole pages were kept whole is read again, and one kept since is not
func TestLatePageScreens(t *testing.T) {
	store := open(t, ":memory:", gallerySnapshot)
	id := importXML(t, store, "g", `<rss><channel><title>G</title><link>https://g.example/</link><item><title>W</title><link>https://g.example/w</link></item></channel></rss>`, "https://g.example/feed")
	work := `{"name":"W","designer":null,"site":null,"host":null,"builtWith":null,"facts":[],"poster":null,"posterSource":"https://cdn.g.example/page.png","video":null,` +
		`"sections":[{"name":"About","image":null,"source":"https://cdn.g.example/about.png"}],"fromPage":true}`
	save(t, store, library.ArticleContent{ArticleID: id, Status: "ready", HTML: "", Links: []string{}, SourceURL: "https://g.example/w", SourceKind: "page", Work: json.RawMessage(work)})
	long := pngBytes(t, 160, 1010)
	service := New(store, serve(func(url string, _ func(string) bool, _ int) (*fetch.Response, error) {
		return reply(url, 200, "image/png", long), nil
	}), direct)
	height := func(data string) int {
		_, enc, _ := strings.Cut(data, ";base64,")
		b, _ := base64.StdEncoding.DecodeString(enc)
		c, _, _ := image.DecodeConfig(bytes.NewReader(b))
		return c.Height
	}
	poster := must[string](t)(service.WorkMedia(context.Background(), id, Poster))
	check(t, height(poster) == 1010, "the page: %d", height(poster))
	w := workOf(t, *content(t, store, id))
	check(t, len(w.Sections) == 1 && w.Sections[0].Name == "About" && w.Sections[0].Image == nil, "the screenshot keeps its place, alone: %d", len(w.Sections))
	shot := must[string](t)(service.WorkMedia(context.Background(), id, 0))
	check(t, height(shot) == 1010 && value(workOf(t, *content(t, store, id)).Sections[0].Image) == shot, "a whole-page screenshot whole")
	kept := *content(t, store, id)
	check(t, cutWork(kept), "a work read before whole pages were kept whole is not read again")
	w.Whole = true
	kept.Work, _ = json.Marshal(w)
	check(t, !cutWork(kept), "a work kept whole is read again")
}

// A Rebrand Gallery work kept with the stock values of its colour words is read again; one kept with the words, or
// another gallery's work with values, is not.
func TestStockPaletteReadBehind(t *testing.T) {
	kept := func(page string, palette ...string) library.ArticleContent {
		w := library.GalleryWork{Name: "Docker", FromPage: true, Whole: true}
		w.Facts = append(w.Facts, struct {
			Label  string   `json:"label"`
			Values []string `json:"values"`
		}{"配色", palette})
		c := library.ArticleContent{Status: "ready", SourceKind: "page", SourceURL: page}
		c.Work, _ = json.Marshal(w)
		return c
	}
	check(t, stockPalette(kept("https://www.rebrand.gallery/rebrand/docker", "#000000", "#EEEEEE")), "stock values are kept")
	check(t, !stockPalette(kept("https://www.rebrand.gallery/rebrand/docker", "Black", "Off-White")), "colour words are read again")
	check(t, !stockPalette(kept("https://maxibestof.one/websites/antimetal", "#1A1614")), "another gallery's values are read again")
}

func pngBytes(t *testing.T, w, h int) []byte {
	t.Helper()
	_, enc, _ := strings.Cut(pngData(t, w, h), ";base64,")
	b, err := base64.StdEncoding.DecodeString(enc)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
