package reading

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"trie/internal/extract"
	"trie/internal/fetch"
	"trie/internal/library"
)

// figurePage is a page with a figure it draws with its own elements, which a read takes as a picture (Figures).
var figurePage = `<html><body><article><h1>Post</h1><p>` + long + `</p><figure><div><button type="button">Nuxt</button>` +
	`<button type="button">Vue</button></div><div><span>Modules</span><span>Vitest</span></div></figure><p>` + long + `</p></article></body></html>`

// A figure the page draws is taken from the page, the picture sized as the page shows it; without Figures it is missing.
func TestDrawnFiguresTaken(t *testing.T) {
	var on string
	var asked []extract.Figure
	reader := New(nil, serve(htmlPage(figurePage)), direct)
	reader.Figures = func(_ context.Context, page string, figures []extract.Figure, _ time.Time) []Shot {
		on, asked = page, figures
		return []Shot{{JPEG: jpeg, Width: 320, Height: 180}}
	}
	target := Target{ID: "entry", URL: "https://writer.example/entry", HomeURL: "https://writer.example/", TrustedArticle: true}
	got := preview(reader, target, "")
	check(t, on == "https://writer.example/entry" && len(asked) == 1 && asked[0].Text == "NuxtVueModulesVitest", "asked %s for %+v", on, asked)
	check(t, strings.Contains(got.HTML, `<img data-reader-figure="https://writer.example/entry" src="data:image/jpeg;base64,`) &&
		strings.Contains(got.HTML, `width="320" height="180"`) && strings.Contains(got.HTML, extract.InteractiveExample) &&
		!strings.Contains(got.HTML, "trie-figure") && count(got.MissingImageCount) == 0, "%d missing: %s", count(got.MissingImageCount), got.HTML)
	// Laid out for the reader, it keeps its mark, which the library takes.
	laid := direct
	laid.Format = extract.FormatArticleHTML
	formatted := preview(New(nil, serve(htmlPage(figurePage)), laid), target, "")
	check(t, library.IsReaderDocument(formatted.Document) && strings.Contains(string(formatted.Document), `"dataReaderFigure":"https://writer.example/entry"`),
		"%s", formatted.Document)
	reader.Figures = nil
	got = preview(reader, target, "")
	check(t, count(got.MissingImageCount) == 1 && !strings.Contains(got.HTML, "data:image/jpeg"), "%d missing: %s", count(got.MissingImageCount), got.HTML)
}

// A page kept with a figure it draws as only a line leading to it is read again behind the reader, the figure taken.
func TestFlatFigureReadAgain(t *testing.T) {
	store := open(t, ":memory:", formatSnapshot)
	save(t, store, cached(`<p>Words before the figure.</p><p><a href="https://writer.example/article#kit">`+extract.InteractiveExample+`</a></p>`))
	var pages atomic.Int32
	reader := New(store, serve(func(url string, _ func(string) bool, _ int) (*fetch.Response, error) {
		pages.Add(1)
		return reply(url, 200, "text/html", []byte(figurePage)), nil
	}), direct)
	reader.Figures = func(_ context.Context, _ string, figures []extract.Figure, _ time.Time) []Shot {
		return []Shot{{JPEG: jpeg, Width: 320, Height: 180}}
	}
	reader.ReadAgain("article")
	kept := content(t, store, "article")
	check(t, pages.Load() == 1 && strings.Contains(kept.HTML, "data:image/jpeg") && !extract.HasFlatFigure(kept.HTML), "%d reads: %s", pages.Load(), kept.HTML)
	reader.ReadAgain("article")
	check(t, pages.Load() == 1, "a figure taken was read again")
}

// A feed's body holding the site's components unrendered gives way to the page, unless the feed is chosen; one kept so
// is read again behind the reader, from the page.
func TestComponentsInFeedReadFromPage(t *testing.T) {
	words := `<p>` + strings.Repeat("The feed carries the whole article but for what its components draw. ", 30) + `</p>`
	page := `<html><body><article><h1>Post</h1>` + strings.Repeat(`<p>The page draws what the feed only names, and holds the article's words too.</p>`, 20) + `</article></body></html>`
	reader := New(nil, serve(htmlPage(page)), withFragment(direct))
	target := Target{ID: "explore:https://blog.example/post", URL: "https://blog.example/post", Aliases: []string{}, HomeURL: "https://blog.example/", TrustedArticle: true,
		FeedBody: feedBody(words+`<UniversalDevToolsEcosystem />`+words, "body", "https://blog.example/post", "https://blog.example/feed")}
	check(t, preview(reader, target, "").SourceKind == "page", "a feed's body missing its components is kept over the page")
	check(t, preview(reader, target, "feed").SourceKind == "feed", "a feed chosen is not read as chosen")
	whole := target
	whole.FeedBody = feedBody(words+words, "body", "https://blog.example/post", "https://blog.example/feed")
	check(t, preview(reader, whole, "").SourceKind == "feed", "a whole feed body gives way to the page")

	store := open(t, ":memory:", gallerySnapshot)
	id := importXML(t, store, "blog", `<rss><channel><title>Blog</title><link>https://blog.example/</link><item><title>Post</title><link>https://blog.example/post</link>`+
		`<description><![CDATA[`+words+`<UniversalDevToolsEcosystem />`+words+`]]></description></item></channel></rss>`, "https://blog.example/feed")
	fb := must[*library.FeedBody](t)(store.FeedContent(id))
	version, missing := imageCacheVersion, 0
	save(t, store, library.ArticleContent{ArticleID: id, Status: "ready", HTML: words + words, TextLength: 4000, Links: []string{}, FetchedAt: "2026-11-20T00:00:00Z",
		SourceURL: "https://blog.example/feed", SourceKind: "feed", FeedVersion: &fb.Version, ImageCacheVersion: &version, MissingImageCount: &missing})
	behind := New(store, serve(htmlPage(page)), withFragment(direct))
	behind.ReadAgain(id)
	check(t, content(t, store, id).SourceKind == "page", "a feed's body kept without its components is not read again from the page")
}
