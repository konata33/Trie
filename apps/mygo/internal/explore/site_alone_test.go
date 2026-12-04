package explore

import (
	"context"
	"path/filepath"
	"testing"

	"trie/internal/library"
)

// A writer whose site has one feed in the catalog stands for a subscription
// of that site by another of its feeds (Atom subscribed, RSS listed): it
// shows subscribed rather than offer a second subscription.
func TestOneFeedSiteStandsForItsOtherFeed(t *testing.T) {
	dir := t.TempDir()
	const home = "https://writer.example/"
	writeCatalog(t, dir, catalogEntry{ID: "writer", Name: "Writer", Kind: "blog", HomeURL: home, FeedURL: ptr(home + "rss.xml")})
	read := func(_ context.Context, url string) (library.ParsedFeed, error) {
		return parsed(t, rss([2]string{"p", daysAgo(5)}), url), nil
	}
	sources := []library.Source{{SourceSnapshot: library.SourceSnapshot{ID: "atom", HomeURL: home}, Subscribed: true, FeedURL: ptr(home + "atom.xml")}}
	s := service(t, Options{Resources: dir, Cache: filepath.Join(dir, "cache.json"), FetchFeed: read, Sources: func() []library.Source { return sources }})
	byID := list(t, s)
	s.bg.Wait()
	if p := byID["writer"].SubscribedSourceID; p == nil || *p != "atom" {
		t.Errorf("the writer's entry stands for %v, not their Atom subscription", p)
	}
}
