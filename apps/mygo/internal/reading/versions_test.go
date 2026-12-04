package reading

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"trie/internal/extract"
	"trie/internal/fetch"
	"trie/internal/library"
)

// Which version of an article a read gives and keeps: the source chosen for it, a kept body against a worse one read
// later, and a read in the background against a body saved meanwhile.

// 「重试」 on a body kept whole from its feed reads it as any read does: the feed's long body is taken again, not the
// page's introduction
func TestRetryReadsKeptFeed(t *testing.T) {
	store := open(t, ":memory:", empty)
	whole := strings.Repeat("Every chapter has a different explanation. ", 55)
	id := importXML(t, store, "writer", writerFeed(whole+"<img src='/broken.png'>", "one"), "https://writer.example/feed")
	var pages atomic.Int32
	reader := New(store, serve(func(url string, s func(string) bool, n int) (*fetch.Response, error) {
		if !strings.HasSuffix(url, ".png") {
			pages.Add(1)
		}
		return htmlPage("<article><p>This page gives just the introduction.</p></article>")(url, s, n)
	}), withFragment(direct))
	first := read(t, reader, id, false)
	check(t, first.SourceKind == "feed" && first.TextLength >= shortFeedText && count(first.MissingImageCount) == 1, "%s, %d characters, %d missing",
		first.SourceKind, first.TextLength, count(first.MissingImageCount))
	again := read(t, reader, id, true)
	saved := content(t, store, id)
	check(t, again.SourceKind == "feed" && saved.SourceKind == "feed" && saved.TextLength == first.TextLength && pages.Load() == 0,
		"the feed's %d characters became %s's %d (%d page reads)", first.TextLength, saved.SourceKind, saved.TextLength, pages.Load())
}

// a feed description sharing only the page's opening paragraph, with a picture the page has not, is an excerpt: the
// page's whole article is read, not the excerpt as the full text
func TestSharedOpeningIsExcerpt(t *testing.T) {
	opening := "<p>Here is the opening paragraph shared with the feed, introducing a topic that the remainder of this article explains with real examples and diagrams.</p>"
	rest := strings.Repeat("<p>The rest of the article is important and adds another example, with concrete details for readers.</p>", 12)
	reader := New(nil, serve(func(url string, s func(string) bool, n int) (*fetch.Response, error) {
		if strings.HasSuffix(url, ".png") {
			return reply(url, 200, "image/png", png), nil
		}
		return htmlPage("<article>"+opening+rest+"</article>")(url, s, n)
	}), withFragment(direct))
	got := preview(reader, Target{ID: "entry", URL: "https://writer.example/entry", HomeURL: "https://writer.example/", TrustedArticle: true,
		FeedBody: feedBody("<img src='/photo.png'>"+opening, "summary", "https://writer.example/entry", "https://writer.example/feed")}, "")
	check(t, got.SourceKind == "page" && strings.Contains(got.HTML, "adds another example"), "%s/%s, %d characters", got.SourceKind, got.Status, got.TextLength)
}

// a read in the background saves its body only over the body it began from: one 「重试」 saved meanwhile stays, and the
// reader is not told of a body that was not saved
func TestBehindKeepsBodySavedMeanwhile(t *testing.T) {
	store := open(t, ":memory:", formatSnapshot)
	kept, older := cached("<p>Saved words</p>"), 3
	kept.ImageCacheVersion = &older
	save(t, store, kept)
	entered, release := make(chan struct{}), make(chan struct{})
	x := direct
	x.Format = func(html string, snapshot *library.ReaderSourceSnapshot) (extract.Formatted, error) {
		if strings.Contains(html, "background version") {
			close(entered)
			<-release
		}
		return extract.FormatArticleHTML(html, snapshot)
	}
	var reads atomic.Int32
	reader := New(store, serve(func(url string, s func(string) bool, n int) (*fetch.Response, error) {
		name := "foreground version"
		if reads.Add(1) == 1 {
			name = "background version"
		}
		return htmlPage("<article><p>"+name+": "+long+"</p></article>")(url, s, n)
	}), x)
	var told atomic.Bool
	reader.Mended = func(string) { told.Store(true) }
	behind := make(chan struct{})
	go func() { reader.ReadAgain("article"); close(behind) }()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		close(release)
		t.Fatal("the read behind never reached its layout")
	}
	got, err := reader.Read(context.Background(), "article", true, "")
	close(release)
	<-behind
	saved := content(t, store, "article")
	check(t, err == nil && strings.Contains(got.HTML, "foreground version"), "the retry: %v, %s", err, got.HTML)
	check(t, strings.Contains(saved.HTML, "foreground version") && !told.Load(), "the read behind replaced the retry's body (told %v): %s", told.Load(), saved.HTML)
}

// a read in the background does not replace a body with one missing more pictures
func TestBehindKeepsFewerMissing(t *testing.T) {
	store := open(t, ":memory:", formatSnapshot)
	kept, older, one := cached("<p>Saved words and pictures</p>"), 3, 1
	kept.ImageCacheVersion, kept.MissingImageCount = &older, &one
	save(t, store, kept)
	reader := New(store, serve(func(url string, s func(string) bool, n int) (*fetch.Response, error) {
		if strings.HasSuffix(url, ".png") {
			return reply(url, 404, "image/png", nil), nil
		}
		return htmlPage("<article><p>"+long+"</p><img src='/a.png'><img src='/b.png'></article>")(url, s, n)
	}), direct)
	var told atomic.Bool
	reader.Mended = func(string) { told.Store(true) }
	reader.ReadAgain("article")
	saved := content(t, store, "article")
	check(t, count(saved.MissingImageCount) == 1 && strings.Contains(saved.HTML, "Saved words") && !told.Load(), "%d missing, told %v",
		count(saved.MissingImageCount), told.Load())
}

// a work read from its gallery's page, read again in the background, is not replaced by a work stood from its feed's
// card
func TestBehindKeepsPageWork(t *testing.T) {
	store := open(t, ":memory:", formatSnapshot)
	kept := cached("<p>Full gallery article already saved.</p>")
	kept.Work = []byte(`{"name":"Gallery","designer":null,"site":null,"host":null,"builtWith":null,"facts":[],"sections":[{"name":"A","image":null,"source":"https://writer.example/a.png"}],"poster":null,"video":null,"fromPage":true}`)
	save(t, store, kept)
	reader := New(store, serve(htmlPage("<article><p>Only the gallery introduction is available right now.</p></article>")), direct)
	reader.Gallery = func(_ library.Source, a library.Article, _ *library.FeedBody) *Card { return &Card{Name: a.Title} }
	var told atomic.Bool
	reader.Mended = func(string) { told.Store(true) }
	reader.ReadAgain("article")
	w := workOf(t, *content(t, store, "article"))
	check(t, w != nil && w.FromPage && len(w.Sections) == 1 && !told.Load(), "the work became its card (told %v): %+v", told.Load(), w)
}

// a feed's new version that reads worse than the kept body (a teaser, its page gone) is read once: opened again, the
// kept body shows without reaching the network; 「重试」 and a newer version read again; the kept body still names the
// version it was read from
func TestRejectedFeedVersionReadOnce(t *testing.T) {
	store := open(t, ":memory:", empty)
	id := importXML(t, store, "writer", writerFeed("Old version of the feed body", "one"), "https://writer.example/feed")
	version := must[*library.FeedBody](t)(store.FeedContent(id)).Version
	kept := cached("<p>Offline body already saved in full.</p>")
	kept.ArticleID, kept.FeedVersion = id, &version
	save(t, store, kept)
	teaser := func(words string) string { return writerFeed(words+" <a href='/one'>Read more</a>", "one") }
	importXML(t, store, "writer", teaser("Read this post on the website."), "https://writer.example/feed")
	var asked atomic.Int32
	reader := New(store, serve(func(url string, _ func(string) bool, _ int) (*fetch.Response, error) {
		asked.Add(1)
		return reply(url, 404, "text/html", nil), nil
	}), withFragment(direct))
	got := read(t, reader, id, false)
	check(t, got.Status == "ready" && got.RefreshError != nil && strings.Contains(got.HTML, "already saved") && asked.Load() > 0, "the first open: %+v", got)
	tried := asked.Load()
	got = read(t, reader, id, false)
	check(t, got.RefreshError == nil && strings.Contains(got.HTML, "already saved") && asked.Load() == tried, "the same version read again: %d requests", asked.Load()-tried)
	check(t, value(content(t, store, id).FeedVersion) == version, "the kept body's version became %s", value(content(t, store, id).FeedVersion))
	read(t, reader, id, true)
	check(t, asked.Load() > tried, "「重试」 did not read again")
	retried := asked.Load()
	importXML(t, store, "writer", teaser("Read the new post on the website."), "https://writer.example/feed")
	read(t, reader, id, false)
	check(t, asked.Load() > retried, "a newer version was not read")
}

// a page that cannot be reached is read, like one that answers 404, from the feeds its publisher's home page declares
func TestPublisherFeedsAfterConnectionFailure(t *testing.T) {
	for _, reachable := range []bool{true, false} {
		reader := New(nil, serve(func(url string, _ func(string) bool, _ int) (*fetch.Response, error) {
			switch url {
			case "https://writer.example/entry":
				if !reachable {
					return nil, errors.New("connection failed")
				}
				return reply(url, 404, "text/plain", nil), nil
			case "https://writer.example/":
				return reply(url, 200, "text/html", []byte(`<html><head><link rel="alternate" type="application/rss+xml" href="https://writer.example/feed"></head><body>Home page</body></html>`)), nil
			case "https://writer.example/feed":
				return reply(url, 200, "application/rss+xml", []byte(`<rss version="2.0"><channel><title>Feed</title><item><title>Article</title><link>https://writer.example/entry</link><description><![CDATA[<p>`+long+`</p>]]></description></item></channel></rss>`)), nil
			}
			return nil, errors.New("unexpected address")
		}), direct)
		got := preview(reader, Target{ID: "entry", URL: "https://writer.example/entry", HomeURL: "https://writer.example/", TrustedArticle: true}, "")
		check(t, got.Status == "summary" && got.SourceKind == "feed", "reachable %v: %s/%s", reachable, got.SourceKind, got.Status)
	}
}

// a feed chosen in the reading options that carries only a summary is read as chosen: the summary, said to be one
func TestChosenFeedSummary(t *testing.T) {
	reader := New(nil, serve(htmlPage(page)), withFragment(direct))
	got := preview(reader, Target{ID: "entry", URL: "https://writer.example/entry", HomeURL: "https://writer.example/", TrustedArticle: true,
		FeedBody: feedBody("<p>Summary only.</p>", "summary", "https://writer.example/entry", "https://writer.example/feed")}, "feed")
	check(t, got.SourceKind == "feed" && got.Status == "summary", "%s/%s", got.SourceKind, got.Status)
}

// a feed body that is only a picture gives way to a page of 600 characters or more, not to a shorter one; a short feed
// body gives way only to a page more than half as long again
func TestFeedBodyAgainstPageThresholds(t *testing.T) {
	for _, c := range []struct {
		feed  string
		chars int
		want  string
	}{{"<img src='/photo.png'>", 599, "feed"}, {"<img src='/photo.png'>", 600, "page"},
		{"<p>" + strings.Repeat("甲", 300) + "</p>", 450, "feed"}, {"<p>" + strings.Repeat("甲", 300) + "</p>", 451, "page"}} {
		x := withFragment(direct)
		x.Page = func(string, string, bool) (extract.Extracted, error) {
			return extract.Extracted{Status: "ready", HTML: "<p>" + strings.Repeat("乙", c.chars) + "</p>", TextLength: c.chars}, nil
		}
		got := preview(New(nil, serve(htmlPage(page)), x), Target{ID: "entry", URL: "https://writer.example/entry", HomeURL: "https://writer.example/",
			FeedBody: feedBody(c.feed, "body", "https://writer.example/entry", "https://writer.example/feed")}, "")
		check(t, got.SourceKind == c.want, "%.30s against a page of %d: %s", c.feed, c.chars, got.SourceKind)
	}
}
