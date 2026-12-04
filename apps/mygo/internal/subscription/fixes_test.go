package subscription

import (
	"context"
	"testing"

	"trie/internal/fetch"
	"trie/internal/library"
)

// Subscribing again at the feed's old address, which the site now redirects, is the source kept from before.
func TestResubscribeThroughARedirect(t *testing.T) {
	store := open(t, ":memory:", empty)
	const old, moved = "https://writer.example/rss.xml", "https://writer.example/atom.xml"
	redirected := false
	s := New(store, func() fetch.Fetch {
		return func(_ context.Context, asked string, _ func(string) bool, _ int) (*fetch.Response, error) {
			url, slug := asked, "old-post"
			if redirected {
				url, slug = moved, "new-post"
			}
			return &fetch.Response{URL: url, Status: 200, Type: "application/rss+xml", Body: []byte(feedXML("https://writer.example/", "text", slug))}, nil
		}
	}, nil, nil)
	first := add(t, s, old)
	must[library.LibraryState](t)(store.Mutate(library.SetSubscription{ID: first.SourceID, Subscribed: false}))
	redirected = true
	p := preview(t, s, old)
	if p.ExistingSourceID == nil || *p.ExistingSourceID != first.SourceID {
		t.Errorf("the preview names the source kept: %v", p.ExistingSourceID)
	}
	res := must[library.SubscriptionResult](t)(s.Add(p.Token, true))
	if res.SourceID != first.SourceID || len(res.Library.Sources) != 1 || !res.Library.Sources[0].Subscribed {
		t.Fatalf("one source, subscribed again: %s, %d sources", res.SourceID, len(res.Library.Sources))
	}
}

// A preview confirmed after a refresh read the feed again subscribes, and leaves what the refresh brought.
func TestPreviewOlderThanARefresh(t *testing.T) {
	store := open(t, ":memory:", empty)
	body := "Version 1"
	s := New(store, serve(func(string) string { return feedXML("https://writer.example/", body, "post") }), nil, nil)
	const url = "https://writer.example/feed"
	first := add(t, s, url)
	pending := preview(t, s, url)
	body = "Version 2"
	latest := must[RefreshResult](t)(s.Refresh(context.Background(), first.SourceID, nil)).Library.Articles[0].FeedVersion
	got := must[library.SubscriptionResult](t)(s.Add(pending.Token, true)).Library.Articles[0].FeedVersion
	if *got != *latest {
		t.Fatal("the older preview replaced what the refresh brought")
	}
}

// A page whose declared feed fails says why it failed, not that it is malformed.
func TestDeclaredFeedSaysWhyItFailed(t *testing.T) {
	const url = "https://writer.example/feed"
	for _, c := range []struct {
		status int
		why    string
	}{{403, ReasonRefused}, {410, ReasonGone}, {503, ReasonSiteError}} {
		s := New(open(t, ":memory:", empty), func() fetch.Fetch {
			return func(_ context.Context, u string, _ func(string) bool, _ int) (*fetch.Response, error) {
				if u == url {
					return &fetch.Response{URL: u, Status: 200, Type: "text/html", Body: []byte(`<html><head><link rel="alternate" type="application/rss+xml" href="/new.xml"></head></html>`)}, nil
				}
				return &fetch.Response{URL: u, Status: c.status}, nil
			}
		}, nil, nil)
		if _, err := s.FetchFeed(context.Background(), url); reason(err) != c.why {
			t.Errorf("HTTP %d: %q, want %q", c.status, reason(err), c.why)
		}
	}
}
