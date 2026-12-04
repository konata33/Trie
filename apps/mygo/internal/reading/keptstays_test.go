package reading

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"

	"trie/internal/extract"
	"trie/internal/fetch"
	"trie/internal/library"
)

// What stands in for a page that could not be read, the publisher's feed or the subscription's own short body, does
// not replace a kept page that holds more
func TestStandInKeepsFullerBody(t *testing.T) {
	full := "<p>" + strings.Repeat("The archived page includes the rest of the story. ", 75) + "</p>"
	t.Run("publisher's feed", func(t *testing.T) {
		store := open(t, ":memory:", formatSnapshot)
		kept := cached(full)
		kept.TextLength = 3750
		save(t, store, kept)
		reader := New(store, serve(func(url string, _ func(string) bool, _ int) (*fetch.Response, error) {
			switch url {
			case "https://writer.example/":
				return reply(url, 200, "text/html", []byte(`<html><head><link rel="alternate" type="application/rss+xml" href="/feed"></head><body>Home</body></html>`)), nil
			case "https://writer.example/feed":
				return reply(url, 200, "application/rss+xml", []byte(writerFeed("This is a short sample from the full article.", "article"))), nil
			}
			return nil, errors.New("connection failed")
		}), direct)
		got := read(t, reader, "article", true)
		if saved := content(t, store, "article"); got.RefreshError == nil || saved.SourceKind != "page" || saved.TextLength != 3750 {
			t.Fatalf("the full page gave way to the feed: %s, %d chars, notice %v", saved.SourceKind, saved.TextLength, got.RefreshError != nil)
		}
	})
	t.Run("subscription's short body", func(t *testing.T) {
		store := open(t, ":memory:", empty)
		id := importXML(t, store, "writer", writerFeed("The first version.", "one"), "https://writer.example/feed")
		kept := cached(full)
		kept.ArticleID, kept.TextLength = id, 3750
		kept.FeedVersion = str(must[*library.FeedBody](t)(store.FeedContent(id)).Version)
		save(t, store, kept)
		importXML(t, store, "writer", writerFeed(strings.Repeat("A short note on the update. ", 12), "one"), "https://writer.example/feed")
		reader := New(store, serve(func(url string, _ func(string) bool, _ int) (*fetch.Response, error) {
			return nil, errors.New("connection failed")
		}), withFragment(direct))
		got := read(t, reader, id, false)
		if saved := content(t, store, id); got.RefreshError == nil || saved.SourceKind != "page" || saved.TextLength != 3750 {
			t.Fatalf("the full page gave way to the feed: %s, %d chars", saved.SourceKind, saved.TextLength)
		}
	})
}

// A work read again in the background keeps the pictures kept has: one its read could not get is asked again, nobody
// waiting, and stays as kept when it cannot be had; for a work whose pages were cut into screens the whole work stays
// as it was then, to be read again next time
func TestBehindKeepsWorkPictures(t *testing.T) {
	for _, tc := range []struct {
		name string
		cut  bool // kept cut into screens (cutWork), else built from its feed's card
		got  int  // the request for the poster that succeeds; 0 for none
	}{{"card, cannot be had", false, 0}, {"card, asked again", false, 2}, {"cut, cannot be had", true, 0}, {"cut, asked again", true, 2}} {
		t.Run(tc.name, func(t *testing.T) {
			store := open(t, ":memory:", formatSnapshot)
			kept := cached("<p>Full gallery article already saved.</p>")
			old := dataURL("image/png", wholePNG)
			from := ""
			if tc.cut {
				from = `,"fromPage":true`
			}
			kept.Work = []byte(`{"name":"Gallery","designer":null,"site":null,"host":null,"builtWith":null,"facts":[],"sections":[],"poster":"` + old + `","video":null` + from + `}`)
			save(t, store, kept)
			x := direct
			x.Page = func(string, string, bool) (extract.Extracted, error) {
				return extract.Extracted{Status: "ready", HTML: kept.HTML, TextLength: kept.TextLength, Work: &extract.Work{Name: "Gallery", FromPage: true,
					Facts: []extract.Fact{}, Sections: []extract.Shot{}, Poster: str("https://writer.example/poster.png")}}, nil
			}
			var asked atomic.Int32
			fresh := pngBytes(t, 2, 2)
			reader := New(store, serve(func(url string, _ func(string) bool, _ int) (*fetch.Response, error) {
				if strings.HasSuffix(url, "poster.png") {
					if int(asked.Add(1)) == tc.got {
						return reply(url, 200, "image/png", fresh), nil
					}
					return reply(url, 404, "image/png", nil), nil
				}
				return reply(url, 200, "text/html", []byte(page)), nil
			}), x)
			reader.ReadAgain("article")
			w := workOf(t, *content(t, store, "article"))
			want, saved := old, !tc.cut || tc.got != 0
			if tc.got != 0 {
				want = dataURL("image/png", fresh)
			}
			if w == nil || !w.FromPage || w.Whole != saved || value(w.Poster) != want || w.PosterSource.Value != nil {
				t.Fatalf("after the read in the background: whole %v, poster %.40s (asked %d times)", w != nil && w.Whole, value(w.Poster), asked.Load())
			}
		})
	}
}

// A picture of the work fetched late while a read in the background runs is not undone by that read
func TestBehindLeavesPictureFetchedMeanwhile(t *testing.T) {
	store := open(t, ":memory:", formatSnapshot)
	kept := cached("<p>Gallery article saved before its first screen.</p>")
	kept.Work = []byte(`{"name":"Gallery","designer":null,"site":null,"host":null,"builtWith":null,"facts":[],"sections":[],"poster":null,"posterSource":"https://writer.example/poster.png","video":null}`)
	save(t, store, kept)
	entered, release := make(chan struct{}), make(chan struct{})
	x := direct
	x.Page = func(string, string, bool) (extract.Extracted, error) {
		close(entered)
		<-release
		return extract.Extracted{Status: "ready", HTML: kept.HTML, TextLength: kept.TextLength, Work: &extract.Work{Name: "Gallery", FromPage: true,
			Facts: []extract.Fact{}, Sections: []extract.Shot{}, Poster: str("https://writer.example/poster.png")}}, nil
	}
	var asked atomic.Int32
	reader := New(store, serve(func(url string, _ func(string) bool, _ int) (*fetch.Response, error) {
		if strings.HasSuffix(url, "poster.png") {
			if asked.Add(1) == 1 {
				return reply(url, 200, "image/png", wholePNG), nil
			}
			return reply(url, 404, "image/png", nil), nil
		}
		return reply(url, 200, "text/html", []byte(page)), nil
	}), x)
	done := make(chan struct{})
	go func() { reader.ReadAgain("article"); close(done) }()
	<-entered
	if data, err := reader.WorkMedia(context.Background(), "article", Poster); err != nil || data == "" {
		t.Fatalf("the late poster: %q, %v", data, err)
	}
	close(release)
	<-done
	if w := workOf(t, *content(t, store, "article")); w == nil || w.Poster == nil {
		t.Fatal("the read in the background undid the poster fetched meanwhile")
	}
}

// 「重试」 keeps a work read from its gallery's page: neither a work built from its card when the page now gives none,
// nor a page that refuses the read, takes its place
func TestRetryKeepsWorkFromItsPage(t *testing.T) {
	work := `{"name":"Gallery","designer":null,"site":null,"host":null,"builtWith":null,"facts":[],"sections":[],"poster":"` +
		dataURL("image/png", wholePNG) + `","video":null,"fromPage":true,"whole":true}`
	for name, answer := range map[string]*fetch.Response{
		"page without the work": reply("https://writer.example/article", 200, "text/html", []byte("<article><p>Only the gallery introduction is here.</p></article>")),
		"page refused":          reply("https://writer.example/article", 403, "text/html", nil),
	} {
		t.Run(name, func(t *testing.T) {
			store := open(t, ":memory:", formatSnapshot)
			kept := cached("")
			kept.TextLength, kept.Work = 0, []byte(work)
			save(t, store, kept)
			reader := New(store, serve(func(string, func(string) bool, int) (*fetch.Response, error) { return answer, nil }), direct)
			reader.Gallery = func(_ library.Source, a library.Article, _ *library.FeedBody) *Card { return &Card{Name: a.Title} }
			got := read(t, reader, "article", true)
			if w := workOf(t, got); w == nil || !w.FromPage || got.RefreshError == nil || !pageWork(*content(t, store, "article")) {
				t.Fatalf("the work from its page gave way: %s, %+v", got.Status, w)
			}
		})
	}
}

// A feed version a refused page (403) left untried is noted all the same: opening the article does not read it again
func TestRefusedPageNotesFeedVersion(t *testing.T) {
	store := open(t, ":memory:", empty)
	id := importXML(t, store, "writer", writerFeed("The first version.", "one"), "https://writer.example/feed")
	kept := cached("<p>The full article as it was saved.</p>")
	kept.ArticleID = id
	kept.FeedVersion = str(must[*library.FeedBody](t)(store.FeedContent(id)).Version)
	save(t, store, kept)
	importXML(t, store, "writer", writerFeed(`<img src="https://writer.example/pixel.gif" width="1" height="1">`, "one"), "https://writer.example/feed")
	var asked atomic.Int32
	reader := New(store, serve(func(url string, _ func(string) bool, _ int) (*fetch.Response, error) {
		asked.Add(1)
		return reply(url, 403, "text/html", nil), nil
	}), withFragment(direct))
	if first := read(t, reader, id, false); first.RefreshError == nil || !strings.Contains(first.HTML, "as it was saved") {
		t.Fatalf("the refused page replaced the kept article: %s", first.Status)
	}
	before := asked.Load()
	read(t, reader, id, false)
	if n := asked.Load(); n != before {
		t.Fatalf("the refused version was read again on opening (%d → %d requests)", before, n)
	}
}

// 「重试」 that reads only the page leaves the feed's new version to be read when the article opens
func TestPageRetryLeavesFeedVersionUntried(t *testing.T) {
	store := open(t, ":memory:", empty)
	id := importXML(t, store, "writer", writerFeed("Old feed version", "one"), "https://writer.example/feed")
	kept := cached("<p>Old full page with its photograph.</p>")
	kept.ArticleID = id
	kept.FeedVersion = str(must[*library.FeedBody](t)(store.FeedContent(id)).Version)
	save(t, store, kept)
	importXML(t, store, "writer", writerFeed(strings.Repeat("The new feed body has complete text. ", 75), "one"), "https://writer.example/feed")
	reader := New(store, serve(func(url string, _ func(string) bool, _ int) (*fetch.Response, error) {
		if strings.HasSuffix(url, "/photo.png") {
			return reply(url, 404, "image/png", nil), nil
		}
		return reply(url, 200, "text/html", []byte(strings.Replace(page, "</article>", "<img src='/photo.png'></article>", 1))), nil
	}), withFragment(direct))
	if retry := read(t, reader, id, true); retry.RefreshError == nil {
		t.Fatal("the page with a picture missing replaced the kept page")
	}
	if tried := content(t, store, id).TriedFeedVersion; tried != nil {
		t.Fatalf("the page's read noted the feed's version %s", *tried)
	}
	if next := read(t, reader, id, false); next.SourceKind != "feed" || !strings.Contains(next.HTML, "The new feed body") {
		t.Fatalf("opening read %s, not the feed's new full body", next.SourceKind)
	}
}

// A rejected read of an older feed version that ends after a newer one's leaves the newer one noted
func TestLateRejectionLeavesNewerNote(t *testing.T) {
	store := open(t, ":memory:", empty)
	id := importXML(t, store, "writer", writerFeed("The old feed.", "one"), "https://writer.example/feed")
	kept := cached("<p>The previously saved full article.</p>")
	kept.ArticleID = id
	kept.FeedVersion = str(must[*library.FeedBody](t)(store.FeedContent(id)).Version)
	save(t, store, kept)
	teaser := func(words string) string { return writerFeed(words+" <a href='/one'>Read more</a>", "one") }
	importXML(t, store, "writer", teaser("Read the older teaser on the site."), "https://writer.example/feed")
	entered, release := make(chan struct{}), make(chan struct{})
	x := withFragment(direct)
	fragment := x.Fragment
	x.Fragment = func(html, base, kind string) (extract.Extracted, error) {
		if strings.Contains(html, "older teaser") {
			close(entered)
			<-release
		}
		return fragment(html, base, kind)
	}
	reader := New(store, serve(func(url string, _ func(string) bool, _ int) (*fetch.Response, error) {
		return reply(url, 404, "text/html", nil), nil
	}), x)
	pending := later(reader, id)
	<-entered
	importXML(t, store, "writer", teaser("Read the newest teaser on the site."), "https://writer.example/feed")
	newest := must[*library.FeedBody](t)(store.FeedContent(id)).Version
	if got := read(t, reader, id, false); got.RefreshError == nil {
		t.Fatal("the newest teaser replaced the kept article")
	}
	close(release)
	<-pending
	if tried := value(content(t, store, id).TriedFeedVersion); tried != newest {
		t.Fatalf("noted %q, not the newest version %q", tried, newest)
	}
}

// A body exactly half as long again as the stand-in counts as holding more
func TestStandInHalfAsMuchAgain(t *testing.T) {
	store := open(t, ":memory:", formatSnapshot)
	kept := cached("<p>" + strings.Repeat("字", 900) + "</p>")
	kept.TextLength = 900
	save(t, store, kept)
	x := direct
	x.Feed = func(string, string, []string) (*extract.Extracted, error) {
		return &extract.Extracted{Status: "ready", HTML: "<p>" + strings.Repeat("文", 600) + "</p>", TextLength: 600, Links: []string{}, Images: []string{}, FeedURLs: []string{}}, nil
	}
	reader := New(store, serve(func(url string, _ func(string) bool, _ int) (*fetch.Response, error) {
		switch url {
		case "https://writer.example/":
			return reply(url, 200, "text/html", []byte(`<html><head><link rel="alternate" type="application/rss+xml" href="/feed"></head><body>Home</body></html>`)), nil
		case "https://writer.example/feed":
			return reply(url, 200, "application/rss+xml", []byte(writerFeed("Six hundred characters.", "article"))), nil
		}
		return nil, errors.New("connection failed")
	}), x)
	if got := read(t, reader, "article", true); got.RefreshError == nil || content(t, store, "article").TextLength != 900 {
		t.Fatalf("the 900 kept gave way to the feed's 600")
	}
}

// 「重试」 of a body the publisher's feed gave, the page still not found, that brings back no missing picture says so
func TestFallbackRetryWithoutPicturesSaysSo(t *testing.T) {
	store := open(t, ":memory:", formatSnapshot)
	text := strings.Repeat("Every chapter has a different explanation. ", 55)
	reader := New(store, serve(func(url string, _ func(string) bool, _ int) (*fetch.Response, error) {
		switch url {
		case "https://writer.example/":
			return reply(url, 200, "text/html", []byte(`<html><head><link rel="alternate" type="application/rss+xml" href="/feed"></head><body>Home</body></html>`)), nil
		case "https://writer.example/feed":
			return reply(url, 200, "application/rss+xml", []byte(writerFeed(text+"<img src='https://writer.example/photo.png'>", "article"))), nil
		}
		return reply(url, 404, "text/html", nil), nil
	}), direct)
	if first := read(t, reader, "article", false); first.SourceKind != "feed" || count(first.MissingImageCount) != 1 {
		t.Fatalf("setup read %s with %d missing", first.SourceKind, count(first.MissingImageCount))
	}
	kept := *content(t, store, "article")
	kept.FetchedAt = "2026-11-01T00:00:00Z"
	save(t, store, kept)
	if retry := read(t, reader, "article", true); retry.RefreshError == nil || content(t, store, "article").FetchedAt != kept.FetchedAt {
		t.Fatal("a retry that brought back no picture did not say so, or saved its body")
	}
}

// 「重试」 that brings back none of a kept body's missing pictures keeps it and says so; one that brings them back
// saves the body with them
func TestRetryWithoutPicturesSaysSo(t *testing.T) {
	store := open(t, ":memory:", empty)
	text := strings.Repeat("Every chapter has a different explanation. ", 55)
	id := importXML(t, store, "writer", writerFeed(text+"<img src='/photo.png'>", "one"), "https://writer.example/feed")
	var online atomic.Bool
	reader := New(store, serve(func(url string, _ func(string) bool, _ int) (*fetch.Response, error) {
		if !online.Load() {
			return nil, errors.New("offline")
		}
		return reply(url, 200, "image/png", wholePNG), nil
	}), withFragment(direct))
	first := read(t, reader, id, false)
	if first.SourceKind != "feed" || count(first.MissingImageCount) != 1 {
		t.Fatalf("setup read %s with %d missing", first.SourceKind, count(first.MissingImageCount))
	}
	kept := *content(t, store, id)
	kept.FetchedAt = "2026-11-01T00:00:00Z"
	save(t, store, kept)
	retry := read(t, reader, id, true)
	if retry.RefreshError == nil || content(t, store, id).FetchedAt != kept.FetchedAt {
		t.Fatal("a retry that brought back no picture did not say so, or saved its body")
	}
	online.Store(true)
	retry = read(t, reader, id, true)
	if saved := content(t, store, id); retry.RefreshError != nil || count(saved.MissingImageCount) != 0 || !strings.Contains(saved.HTML, "data:image/png") {
		t.Fatalf("a retry that brought the picture back kept %d missing", count(saved.MissingImageCount))
	}
}
