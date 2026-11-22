package subscription

import (
	"context"
	"testing"

	"trie/internal/fetch"
	"trie/internal/library"
)

// a site with no feed whose own list the app reads is subscribed to at that list, its entries those it lists
func TestSubscribeToListing(t *testing.T) {
	store := open(t, ":memory:", empty)
	page := `<html><head><meta property="og:site_name" content="Vibe Design Tips"></head><body>` +
		`<a class="card-link" href="/zh/022-empty-states/"><img src="/_app/022.jpg"><span class="card-title">空状态的诊断与改造</span></a></body></html>`
	s := New(store, func() fetch.Fetch {
		return func(_ context.Context, url string, _ func(string) bool, _ int) (*fetch.Response, error) {
			return &fetch.Response{URL: url, Status: 200, Type: "text/html; charset=utf-8", Body: []byte(page)}, nil
		}
	}, nil, nil)
	p := preview(t, s, "https://vibedesign.tips/zh/")
	if p.FeedURL != "https://vibedesign.tips/zh/" || p.Title != "Vibe Design Tips" || p.ArticleCount != 1 {
		t.Fatalf("%+v", p)
	}
	if len(must[library.SubscriptionResult](t)(s.Add(p.Token, true)).Library.Sources) != 1 {
		t.Fatal("not added")
	}
}

// a list a site serves as data (JSON, not a page) is read as its feed too; a feed is still read as a feed
func TestFetchListingData(t *testing.T) {
	answers := map[string]*fetch.Response{
		"https://type-01.com/wp-json/wp/v2/posts": {Status: 200, Type: "application/json; charset=UTF-8",
			Body: []byte(`[{"date_gmt":"2026-11-09T14:05:00","link":"https://type-01.com/the-latinotype-archive/","title":{"rendered":"The Latinotype Archive"}}]`)},
		"https://type-01.com/feed/": {Status: 200, Type: "application/rss+xml; charset=UTF-8",
			Body: []byte(`<rss><channel><title>TYPE01</title><link>https://type-01.com/</link><item><title>A post</title><link>https://type-01.com/a-post/</link></item></channel></rss>`)},
	}
	s := New(open(t, ":memory:", empty), func() fetch.Fetch {
		return func(_ context.Context, url string, _ func(string) bool, _ int) (*fetch.Response, error) {
			res := *answers[url]
			res.URL = url
			return &res, nil
		}
	}, nil, nil)
	for url, want := range map[string]string{"https://type-01.com/wp-json/wp/v2/posts": "The Latinotype Archive", "https://type-01.com/feed/": "A post"} {
		f, err := s.FetchFeed(context.Background(), url)
		if err != nil || len(f.Articles) != 1 || f.Articles[0].Title != want {
			t.Errorf("%s: %v %+v", url, err, f)
		}
	}
}
