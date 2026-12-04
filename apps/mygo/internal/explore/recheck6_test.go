package explore

import (
	"context"
	"path/filepath"
	"slices"
	"testing"

	"trie/internal/fetch"
	"trie/internal/library"
)

// A subscription stands for the catalog entry whose feed it is, and for no other entry by their shared site: not the
// whole gallery for a section whose feed moved, not one writer for another on the same host. An entry without a feed
// stands for a subscription of its site, on a host several entries share only under its own path.
func TestSubscriptionStandsForNoOtherEntryOfItsSite(t *testing.T) {
	dir := t.TempDir()
	const home, sub = "https://onepagelove.com/", "https://example.substack.com/"
	const section, moved = home + "genre/portfolio/feed", home + "feeds/portfolio.xml"
	writeCatalog(t, dir,
		catalogEntry{ID: "whole", Name: "One Page Love", Kind: "site", Section: "设计灵感画廊", HomeURL: home, FeedURL: ptr(home + "feed"),
			Kinds: []Shelf{{Kind: "portfolio", Feed: section}}},
		catalogEntry{ID: "alice", Name: "Alice", Kind: "blog", HomeURL: sub + "alice", FeedURL: ptr(sub + "alice/feed")},
		catalogEntry{ID: "bob", Name: "Bob", Kind: "blog", HomeURL: sub + "bob", FeedURL: ptr(sub + "bob/feed")},
		catalogEntry{ID: "left", Name: "Left", Kind: "site", HomeURL: "https://studio.example/left"},
		catalogEntry{ID: "right", Name: "Right", Kind: "site", HomeURL: "https://studio.example/right"})
	read := func(_ context.Context, url string) (library.ParsedFeed, error) {
		at := url
		if url == section {
			at = moved
		}
		return parsed(t, rss([2]string{"p", daysAgo(5)}), at), nil
	}
	source := func(id, home string, feed *string) library.Source {
		return library.Source{SourceSnapshot: library.SourceSnapshot{ID: id, HomeURL: home}, Subscribed: true, FeedURL: feed}
	}
	sources := []library.Source{source("portfolio", home, ptr(moved)), source("bob", sub+"bob", ptr(sub+"bob/rss")),
		source("right", "https://studio.example/right/", nil)}
	s := service(t, Options{Resources: dir, Cache: filepath.Join(dir, "cache.json"), FetchFeed: read, Sources: func() []library.Source { return sources }})
	for range 2 { // before and after the section's feed is read behind the list
		byID := list(t, s)
		s.bg.Wait()
		for id, want := range map[string]string{"whole": "", "alice": "", "left": "", "right": "right"} {
			got := ""
			if p := byID[id].SubscribedSourceID; p != nil {
				got = *p
			}
			if got != want {
				t.Errorf("%s stands for %q, want %q", id, got, want)
			}
		}
	}
}

// An entry whose feed moved, to another site too, stands for the subscription kept where its read ended: as Explore
// read it, after a restart, and as the snapshot's run read it.
func TestEntryStandsForItsFeedWhereItMoved(t *testing.T) {
	const feed, moved = "https://writer.example/feed", "https://new-writer.example/feed.xml"
	catalog := catalogEntry{ID: "writer", Name: "Writer", Kind: "blog", HomeURL: "https://writer.example", FeedURL: ptr(feed)}
	sources := func() []library.Source {
		return []library.Source{{SourceSnapshot: library.SourceSnapshot{ID: "kept", HomeURL: "https://new-writer.example/"}, Subscribed: true, FeedURL: ptr(moved)}}
	}
	stands := func(s *Service) bool { return is(list(t, s)["writer"].SubscribedSourceID, "kept") }
	dir := t.TempDir()
	writeCatalog(t, dir, catalog)
	redirected := func(_ context.Context, url string) (library.ParsedFeed, error) {
		at := url
		if url == feed {
			at = moved
		}
		return parsed(t, rss([2]string{"p", daysAgo(5)}), at), nil
	}
	s := service(t, Options{Resources: dir, Cache: filepath.Join(dir, "cache.json"), FetchFeed: redirected, Sources: sources})
	check(t, stands(s), "read here")
	s.bg.Wait()
	again := service(t, Options{Resources: dir, Cache: filepath.Join(dir, "cache.json"), FetchFeed: hanging(t), Sources: sources})
	check(t, stands(again), "after a restart")

	other := t.TempDir()
	writeCatalog(t, other, catalog)
	get, _ := served(t, map[string]*fetch.Response{
		hostedBase + "explore-cache.json": hostedJSON(t, map[string]*stats{feed: {At: float64(nowMS()), V: version, Posts: []Post{{Title: "p", URL: "https://writer.example/p"}}}}),
		hostedBase + movedFile:            hostedJSON(t, map[string]string{feed: moved}),
	})
	pulled := service(t, Options{Resources: other, Cache: filepath.Join(other, "cache.json"), FetchFeed: hanging(t), Fetch: get, Snapshot: hostedBase, Sources: sources})
	check(t, stands(pulled), "from the snapshot")
}

// A post two upstreams recommend is listed once, at its best place, and each upstream's place in its list is kept.
func TestPostSeveralUpstreamsRankIsListedOnceWithEachPlace(t *testing.T) {
	const first, second = "https://first.example/feed", "https://second.example/feed"
	s := New(Options{Cache: filepath.Join(t.TempDir(), "cache.json"),
		Upstreams: []Upstream{{Name: "Hacker News", FeedURL: first}, {Name: "Lobsters", FeedURL: second}}})
	pick := func(writer, name string) *pickRecord {
		home := "https://" + writer + ".example"
		return &pickRecord{URL: home + "/" + name, Title: name, Author: writer, HomeURL: home, Excerpt: "Post body"}
	}
	shared := pick("alice", "Shared")
	s.stats[first] = &stats{Picks: []*pickRecord{pick("bob", "First"), shared}}
	s.stats[second] = &stats{Picks: []*pickRecord{shared, pick("carol", "Second")}}
	ws, _, _ := s.writers(nil, nil)
	i := slices.IndexFunc(ws, func(w Entry) bool { return w.Name == "alice" })
	if i < 0 {
		t.Fatal("no Alice")
	}
	alice := ws[i]
	if len(alice.Posts) != 1 || alice.Posts[0].From != "Lobsters" || alice.Posts[0].Rank != 0 {
		t.Errorf("the post is not listed once at its best place: %+v", alice.Posts)
	}
	want := []Ranked{{URL: shared.URL, From: "Hacker News", Rank: 1}, {URL: shared.URL, From: "Lobsters", Rank: 0}}
	if !slices.Equal(alice.Ranks, want) {
		t.Errorf("each upstream's place: %+v, want %+v", alice.Ranks, want)
	}
}
