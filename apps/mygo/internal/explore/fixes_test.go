package explore

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"trie/internal/fetch"
	"trie/internal/library"
)

// writerCatalog is a catalog of one writer, with its feed and its first post.
func writerCatalog(t *testing.T) (dir, feedURL, post string) {
	t.Helper()
	dir = t.TempDir()
	feedURL, post = "https://writer.example/feed", "https://writer.example/first"
	writeCatalog(t, dir, catalogEntry{ID: "writer", Name: "Writer", Kind: "blog", HomeURL: "https://writer.example/", FeedURL: &feedURL})
	return dir, feedURL, post
}

func writeStats(t *testing.T, file string, values map[string]*stats) {
	t.Helper()
	data, err := json.Marshal(values)
	if err != nil {
		t.Fatal(err)
	}
	write(t, file, data)
}

func catalogOf(t *testing.T, s *Service) []catalogEntry {
	t.Helper()
	c, err := s.catalogEntries()
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// A cache written before the catalog gained a feed leaves that feed to the seed, which stands where the cache is older.
func TestSeedFillsWhatTheCacheLacks(t *testing.T) {
	dir, f, post := writerCatalog(t)
	cache := filepath.Join(dir, "cache", "explore-cache.json")
	other := "https://other.example/feed"
	writeStats(t, cache, map[string]*stats{other: {At: 200, V: version, Posts: []Post{{Title: "Local"}}}})
	writeStats(t, filepath.Join(dir, "seed.json"), map[string]*stats{
		other: {At: 100, V: version, Posts: []Post{{Title: "Shipped, older"}}},
		f:     {At: 100, V: version, Posts: []Post{{Title: "Shipped", URL: post}}},
	})
	s := New(Options{Resources: dir, Cache: cache})
	check(t, len(s.missing(catalogOf(t, s))) == 0, "the seed's feed shows at once", s.missing(catalogOf(t, s)))
	check(t, s.stats[other].Posts[0].Title == "Local", "the later read stands", s.stats[other].Posts)
}

// A preview reading a post's feed again takes the post's entry, and leaves the list to the refreshes.
func TestPreviewKeepsTheNewerList(t *testing.T) {
	dir, f, first := writerCatalog(t)
	second := "https://writer.example/second"
	cache := filepath.Join(dir, "explore-cache.json")
	writeStats(t, cache, map[string]*stats{f: {At: 1, V: version, Posts: []Post{{Title: "First", URL: first}}}})
	started, release, done := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	var reads atomic.Int32
	s := New(Options{Resources: dir, Cache: cache, FetchFeed: func(_ context.Context, url string) (library.ParsedFeed, error) {
		entry := library.FeedEntry{URL: first, Title: "First"}
		if reads.Add(1) == 1 {
			close(started)
			<-release
			return library.ParsedFeed{FeedURL: url, Articles: []library.FeedEntry{entry}}, nil
		}
		return library.ParsedFeed{FeedURL: url, Articles: []library.FeedEntry{{URL: second, Title: "Second"}, entry}}, nil
	}})
	go func() { _, err := s.ReadTarget(t.Context(), "writer", first); done <- err }()
	<-started
	s.refresh([]string{f})
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	got := s.stats[f].Posts
	check(t, len(got) == 2 && got[0].URL == second, "the slower preview's read undid the newer list", got)
	_, shown := s.shown[first]
	check(t, shown, "the preview has the post's entry")
}

// A read that failed on the snapshot's run replaces nothing kept, and the feed is still read from its site when due.
func TestFailedSnapshotReadKeepsTheSeed(t *testing.T) {
	dir, f, post := writerCatalog(t)
	at := float64(nowMS())
	writeStats(t, filepath.Join(dir, "seed.json"), map[string]*stats{f: {At: at - 2*fresh, V: version, Posts: []Post{{Title: "Offline copy", URL: post}}}})
	snapshot := map[string]*stats{f: {At: at - fresh + retry, V: version, Error: "source returned 503", Posts: []Post{}, Works: []work{}}}
	get, _ := served(t, map[string]*fetch.Response{hostedBase + "explore-cache.json": hostedJSON(t, snapshot)})
	s := New(Options{Resources: dir, Cache: filepath.Join(dir, "explore-cache.json"), Snapshot: hostedBase, Fetch: get})
	s.pull(make(chan struct{}))
	got := s.stats[f].Posts
	check(t, len(got) == 1 && got[0].URL == post, "the failed read erased the seed's posts", got)
	behind := s.behind(catalogOf(t, s))
	check(t, len(behind) == 1 && behind[0] == f, "the feed is read from its site", behind)
}

// A later snapshot that lists less than what is kept (its feed's copy was older) is not taken.
func TestSnapshotKeepsTheNewerPost(t *testing.T) {
	dir, f, first := writerCatalog(t)
	cache := filepath.Join(dir, "explore-cache.json")
	second := "https://writer.example/second"
	at := float64(nowMS())
	kept := []Post{{Title: "Second", URL: second, PublishedAt: ptr("2026-11-25")}, {Title: "First", URL: first, PublishedAt: ptr("2026-11-24")}}
	writeStats(t, cache, map[string]*stats{f: {At: at - 60_000, V: version, Posts: kept}})
	snapshot := map[string]*stats{f: {At: at, V: version, Posts: kept[1:]}}
	get, _ := served(t, map[string]*fetch.Response{hostedBase + "explore-cache.json": hostedJSON(t, snapshot)})
	s := New(Options{Resources: dir, Cache: cache, Snapshot: hostedBase, Fetch: get})
	s.pull(make(chan struct{}))
	got := s.stats[f].Posts
	check(t, len(got) == 2 && got[0].URL == second, "the snapshot dropped the newest post kept", got)
}

// A gallery item's link to an article it cites, or to the gallery's own subdomain, is no website it features; records
// kept before are read so too.
func TestCitedArticleIsNoDesignSite(t *testing.T) {
	body := `<p>As <a href="https://au.variety.com/2026/tv/news/gta-6-look/">Variety</a> reported, and as our
		<a href="https://oa.gallery.example/?q=x">archive</a> shows, <a href="https://studio.example/">Studio</a> made it.</p>`
	st := feedStats(library.ParsedFeed{HomeURL: "https://gallery.example/", Articles: []library.FeedEntry{
		{URL: "https://gallery.example/story", Title: "A story", FeedBody: &library.FeedBody{HTML: body}},
	}}, nowMS(), true)
	check(t, len(st.Sites) == 1 && st.Sites[0].URL == "https://studio.example/", "the site the item features", st.Sites)

	dir := t.TempDir()
	feedURL := "https://gallery.example/feed"
	writeCatalog(t, dir, catalogEntry{ID: "gallery", Name: "Gallery", Kind: "site", Section: "设计灵感画廊", HomeURL: "https://gallery.example/", FeedURL: &feedURL})
	s := New(Options{Resources: dir, Cache: filepath.Join(dir, "explore-cache.json")})
	s.stats[feedURL] = &stats{At: 1, V: version, Sites: []featuredRecord{
		{URL: "https://au.variety.com/2026/tv/news/gta-6-look/", Title: "Cited"},
		{URL: "https://oa.gallery.example/?q=x", Title: "Own"},
		{URL: "https://studio.example/", Title: "Featured"},
	}}
	sites := s.featuredList(catalogOf(t, s))
	check(t, len(sites) == 1 && sites[0].host == "studio.example", "only the featured site goes on the walls", sites)
}

// A picture kept for a work is no writer's card when it is too narrow for one, nor is a narrow WebP.
func TestNarrowPictureIsNoCard(t *testing.T) {
	webp, err := os.ReadFile(filepath.Join("testdata", "narrow-400.webp"))
	if err != nil {
		t.Fatal(err)
	}
	const narrowJPEG, narrowWebP = "https://cdn.example/narrow.jpg", "https://cdn.example/narrow.webp"
	get, _ := served(t, map[string]*fetch.Response{narrowJPEG: picture("image/jpeg", jpegOf(400, 300)), narrowWebP: picture("image/webp", webp)})
	s := New(Options{Cache: filepath.Join(t.TempDir(), "explore-cache.json"), Fetch: get})
	check(t, s.Picture(t.Context(), narrowJPEG) != "", "kept as a work")
	for _, src := range []string{narrowJPEG, narrowWebP} {
		check(t, s.picture(t.Context(), src, 600) == "", "a 400px picture behind a 600px card", src)
	}
	check(t, fits(jpegOf(1200, 300), 600) && !fits(pngOf(8000, 6000), 0), "the width asked for, and at most maxPixels")
}

// A recommended post whose page gave no article is looked up again with the upstream's next read.
func TestUnreadablePickLookedUpAgain(t *testing.T) {
	dir := t.TempDir()
	writeCatalog(t, dir)
	f, post := "https://upstream.example/rss", "https://writer.example/story"
	var pages atomic.Int32
	feed := library.ParsedFeed{FeedURL: f, Articles: []library.FeedEntry{{URL: post, Title: "Story"}}}
	s := New(Options{Resources: dir, Cache: filepath.Join(dir, "explore-cache.json"), Upstreams: []Upstream{{Name: "Upstream", FeedURL: f, Picks: shared}},
		ReadPage: func(context.Context, string, string) string {
			if pages.Add(1) == 1 {
				return ""
			}
			return "<p>" + strings.Repeat("The article is available now. ", 30) + "</p>"
		},
	})
	look := func() {
		s.mu.Lock()
		s.lookForOpenings()
		s.mu.Unlock()
		s.bg.Wait()
	}
	s.remember(f, feed)
	look()
	look() // marked unreadable: not looked up again until the upstream is read again
	check(t, pages.Load() == 1, "looked up once per read of the upstream", pages.Load())
	s.remember(f, feed)
	look()
	writers, _, _ := s.writers(nil, nil)
	check(t, pages.Load() == 2 && len(writers) == 1, "the post shows once its page reads", pages.Load(), len(writers))
}

// A catalog writer's latest post whose feed only points to the page takes its opening from the page, read once a
// session, and keeps it through the feed's next reads.
func TestWriterOpeningReadOffItsPage(t *testing.T) {
	dir := t.TempDir()
	f, post := "https://writer.example/feed", "https://writer.example/notes/1"
	writeCatalog(t, dir, catalogEntry{ID: "writer", Name: "Writer", Kind: "blog", HomeURL: "https://writer.example", Host: "writer.example", FeedURL: &f})
	var pages atomic.Int32
	s := service(t, Options{Resources: dir, Cache: filepath.Join(dir, "explore-cache.json"),
		ReadPage: func(context.Context, string, string) string {
			pages.Add(1)
			return "<p>" + strings.Repeat("The note opens here. ", 30) + "</p>"
		},
	})
	feed := library.ParsedFeed{FeedURL: f, Articles: []library.FeedEntry{{URL: post, Title: "Note",
		FeedBody: &library.FeedBody{HTML: `<p>往原址览之：<a href="` + post + `">` + post + `</a></p>`}}}}
	catalog := catalogOf(t, s)
	look := func() {
		s.mu.Lock()
		s.lookForWriterOpenings(catalog)
		s.mu.Unlock()
		s.bg.Wait()
	}
	opened := func(what string) {
		t.Helper()
		got := s.stats[f].Posts[0]
		check(t, pages.Load() == 1 && got.Opened && strings.HasPrefix(got.Excerpt, "The note opens here."), what, pages.Load(), got)
	}
	s.remember(f, feed)
	look()
	look()
	opened("read once, its opening kept")
	s.remember(f, feed) // read again, the feed still gives none
	look()
	opened("kept through the feed's next read")
}

// A published snapshot fetches the pictures of the posts whose openings were found while it read.
func TestPublishFetchesTheNewlyReadPicksPicture(t *testing.T) {
	dir := t.TempDir()
	writeCatalog(t, dir)
	f, post, src := "https://upstream.example/rss", "https://writer.example/story", "https://writer.example/cover.jpg"
	get, calls := served(t, map[string]*fetch.Response{src: picture("image/jpeg", jpegOf(640, 300))})
	s := New(Options{Resources: dir, Cache: filepath.Join(dir, "explore-cache.json"), Upstreams: []Upstream{{Name: "Upstream", FeedURL: f, Picks: shared}},
		FetchFeed: func(context.Context, string) (library.ParsedFeed, error) {
			return library.ParsedFeed{FeedURL: f, Articles: []library.FeedEntry{{URL: post, Title: "Story", Image: library.MaybeString{Set: true, Value: &src}}}}, nil
		},
		ReadPage: func(context.Context, string, string) string {
			return "<p>" + strings.Repeat("This is the full article. ", 30) + "</p>"
		},
		Fetch: get,
	})
	out := t.TempDir()
	if err := s.Publish(t.Context(), out); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(out, "explore", "v"+strconv.Itoa(version), filesList))
	if err != nil {
		t.Fatal(err)
	}
	check(t, calls.Load() > 0 && strings.Contains(string(data), "explore-works/"), "the pick's cover is in the snapshot", calls.Load(), string(data))
}

// Stop gives up a read of a feed under way, and List with it.
func TestStopEndsFeedReads(t *testing.T) {
	dir, _, _ := writerCatalog(t)
	began, release, finished := make(chan struct{}), make(chan struct{}), make(chan struct{})
	defer close(release)
	s := New(Options{Resources: dir, Cache: filepath.Join(dir, "explore-cache.json"),
		FetchFeed: func(ctx context.Context, _ string) (library.ParsedFeed, error) {
			close(began)
			select {
			case <-ctx.Done():
				return library.ParsedFeed{}, ctx.Err()
			case <-release:
				return library.ParsedFeed{}, errors.New("test cleanup")
			}
		},
	})
	go func() { defer close(finished); _, _ = s.List(t.Context()) }()
	<-began
	s.Stop()
	select {
	case <-finished:
	case <-time.After(2 * time.Second):
		t.Fatal("Stop left the read and List running")
	}
	check(t, s.stats["https://writer.example/feed"] == nil, "a read Stop gave up records no failure")
}

// A work two of a gallery's lists show with different pictures stands on the other when its first cannot be had.
func TestDuplicateWorkStandsOnItsOtherPicture(t *testing.T) {
	dir := t.TempDir()
	feedURL, section := "https://gallery.example/feed", "https://gallery.example/portfolio/feed"
	writeCatalog(t, dir, catalogEntry{ID: "gallery", Name: "Gallery", Kind: "site", Section: "设计灵感画廊", HomeURL: "https://gallery.example/", FeedURL: &feedURL,
		Kinds: []Shelf{{Kind: "portfolio", Feed: section}}})
	const link, small, large = "https://gallery.example/works/mayo", "https://cdn.gallery.example/600/mayo.jpg", "https://cdn.gallery.example/1200/mayo.jpg"
	get, _ := served(t, map[string]*fetch.Response{large: picture("image/jpeg", jpegOf(1200, 750))})
	s := service(t, Options{Resources: dir, Cache: filepath.Join(dir, "explore-cache.json"), Fetch: get, FetchFeed: hanging(t)})
	s.stats[feedURL] = &stats{At: 1, V: version, Works: []work{{Title: "Mayo", URL: link, Image: small}}}
	s.stats[section] = &stats{At: 1, V: version, Works: []work{{Title: "Mayo", URL: link, Image: large}}}
	works := list(t, s)["gallery"].Works
	check(t, len(works) == 1 && works[0].Image == small, "one work, on its first picture", works)
	check(t, s.Picture(t.Context(), small) != "", "the first could not be had: the other stands in")
}

// A recommended writer's posts each say which upstream recommends them, and where in its list.
func TestPicksKeepTheirUpstream(t *testing.T) {
	dir := t.TempDir()
	writeCatalog(t, dir)
	hackerNews, lobsters := Upstreams[0], Upstreams[3]
	first := &pickRecord{URL: "https://writer.example/first", HomeURL: "https://writer.example/", Author: "Writer", Title: "First", Excerpt: "First text", PublishedAt: ptr("2026-11-20")}
	second := &pickRecord{URL: "https://writer.example/second", HomeURL: "https://writer.example/", Author: "Writer", Title: "Second", Excerpt: "Second text", PublishedAt: ptr("2026-11-21")}
	s := New(Options{Resources: dir, Cache: filepath.Join(dir, "explore-cache.json"), Upstreams: []Upstream{hackerNews, lobsters}})
	s.stats[hackerNews.FeedURL] = &stats{Picks: []*pickRecord{{URL: "https://else.example/a", HomeURL: "https://else.example/", Title: "A", Excerpt: "A"}, first}}
	s.stats[lobsters.FeedURL] = &stats{Picks: []*pickRecord{second}}
	writers, _, _ := s.writers(nil, nil)
	for _, w := range writers {
		if w.Host != "writer.example" {
			continue
		}
		check(t, len(w.Posts) == 2 && w.Posts[0].From == lobsters.Name && w.Posts[0].Rank == 0 && w.Posts[1].From == hackerNews.Name && w.Posts[1].Rank == 1,
			"each post's upstream and place", w.Posts)
		return
	}
	t.Fatal("the writer is missing")
}

// A design site whose capture fails leaves the walls at once, and is not taken again before shotRetry.
func TestFailedCaptureLeavesTheWalls(t *testing.T) {
	dir := t.TempDir()
	const site = "https://site.example/"
	writeCatalog(t, dir, catalogEntry{ID: "site", Name: "Site", Kind: "site", HomeURL: site})
	shots := NewShots(filepath.Join(dir, "explore-shots"))
	var attempts atomic.Int32
	shots.take = func(string, string) bool { attempts.Add(1); return false }
	changed := make(chan struct{}, 4)
	s := New(Options{Resources: dir, Cache: filepath.Join(dir, "explore-cache.json"), Shots: shots, Changed: func() { changed <- struct{}{} }})
	check(t, len(list(t, s)) == 1, "the site shows")
	if shot, err := s.Shot(t.Context(), "site"); err != nil || shot != "" {
		t.Fatalf("a capture: %q %v", shot, err)
	}
	select {
	case <-changed:
	case <-time.After(2 * time.Second):
		t.Error("the open page is not told to read the list again")
	}
	check(t, len(list(t, s)) == 0, "the site leaves the walls")
	_, _ = s.SiteShot(t.Context(), "site")
	check(t, attempts.Load() == 1, "taken again before shotRetry", attempts.Load())
}

// A capture is refused a name that resolves to this Mac, or to another private address, before its window opens; one
// whose name is being looked up gives up at Stop.
func TestCaptureNeedsAPublicAddress(t *testing.T) {
	check(t, !resolvesPublic(t.Context(), "localhost"), "localhost resolves to a private address")
	dir := t.TempDir()
	writeCatalog(t, dir)
	shots := NewShots(filepath.Join(dir, "explore-shots"))
	s := New(Options{Resources: dir, Cache: filepath.Join(dir, "explore-cache.json"), Shots: shots})
	var asked atomic.Int32
	lookupIP = func(ctx context.Context, _, host string) ([]netip.Addr, error) {
		asked.Add(1)
		if host == "printer.example" {
			return []netip.Addr{netip.MustParseAddr("192.168.1.20")}, nil
		}
		<-ctx.Done()
		return nil, ctx.Err()
	}
	t.Cleanup(func() { lookupIP = net.DefaultResolver.LookupNetIP })
	check(t, !shots.window("printer.example", "https://printer.example/") && asked.Load() == 1, "a capture of a private address is refused", asked.Load())
	taken := make(chan bool)
	go func() { taken <- shots.window("slow.example", "https://slow.example/") }()
	s.Stop()
	select {
	case ok := <-taken:
		check(t, !ok, "a capture given up at Stop is not taken")
	case <-time.After(2 * time.Second):
		t.Fatal("the lookup of a capture's name went on after Stop")
	}
}

// workImage is where the picture one of a gallery's works stands on first lives (workImages).
func (s *Service) workImage(entryID string, index int) (string, error) {
	srcs, err := s.workImages(entryID, index)
	if len(srcs) == 0 {
		return "", err
	}
	return srcs[0], err
}

// galleryCatalog is a catalog of one gallery with a section of its own, and their feeds.
func galleryCatalog(t *testing.T) (dir, main, section string) {
	t.Helper()
	dir = t.TempDir()
	main, section = "https://gallery.example/feed", "https://gallery.example/portfolio/feed"
	writeCatalog(t, dir, catalogEntry{ID: "gallery", Name: "Gallery", Kind: "site", Section: "设计灵感画廊", HomeURL: "https://gallery.example/", FeedURL: &main,
		Kinds: []Shelf{{Kind: "portfolio", Feed: section}}})
	return dir, main, section
}

// Two works whose first picture is the same one that cannot be had each stand on their own other picture, kept under
// its own address, so they still do after a restart.
func TestWorksSharingAFirstPictureStandOnTheirOwn(t *testing.T) {
	dir, main, section := galleryCatalog(t)
	const a, b, first, altA, altB = "https://gallery.example/a", "https://gallery.example/b", "https://cdn.gallery.example/placeholder.jpg",
		"https://cdn.gallery.example/a.jpg", "https://cdn.gallery.example/b.jpg"
	get, _ := served(t, map[string]*fetch.Response{altA: picture("image/jpeg", jpegOf(800, 600)), altB: picture("image/jpeg", jpegOf(900, 600))})
	cache := filepath.Join(dir, "explore-cache.json")
	s := New(Options{Resources: dir, Cache: cache, Fetch: get})
	newer, older := ptr("2026-11-02"), ptr("2026-11-01")
	s.stats[main] = &stats{V: version, Works: []work{{URL: a, Title: "A", PublishedAt: newer, Image: first}, {URL: b, Title: "B", PublishedAt: older, Image: first}}}
	s.stats[section] = &stats{V: version, Works: []work{{URL: a, Title: "A", PublishedAt: newer, Image: altA}, {URL: b, Title: "B", PublishedAt: older, Image: altB}}}
	widths := func(s *Service) (out [2]int) {
		for i := range out {
			if got, err := s.Work(t.Context(), "gallery", i); err == nil && got != "" {
				_, size := decoded(t, got)
				out[i] = size.Width
			}
		}
		return out
	}
	got := widths(s)
	check(t, got == [2]int{800, 900}, "each work on its own other picture", got)
	none, _ := served(t, nil)
	again := New(Options{Resources: dir, Cache: cache, Fetch: none})
	again.stats = s.stats
	got = widths(again)
	check(t, got == [2]int{800, 900}, "after a restart", got)
}

// A work whose first picture failed before another list showed it stands on that list's picture once it does, as
// Work gives it and as the app asks for it by its first picture's address (Picture).
func TestPictureListedAfterTheFirstFailedStandsIn(t *testing.T) {
	dir, main, section := galleryCatalog(t)
	const link, first, alt = "https://gallery.example/work", "https://cdn.gallery.example/gone.jpg", "https://cdn.gallery.example/alt.jpg"
	get, _ := served(t, map[string]*fetch.Response{alt: picture("image/jpeg", jpegOf(800, 600))})
	s := New(Options{Resources: dir, Cache: filepath.Join(dir, "explore-cache.json"), Fetch: get})
	s.stats[main] = &stats{V: version, Works: []work{{URL: link, Title: "Work", Image: first}}}
	got, err := s.Work(t.Context(), "gallery", 0)
	check(t, got == "" && err == nil, "no picture yet", len(got), err)
	s.stats[section] = &stats{V: version, Works: []work{{URL: link, Title: "Work", Image: alt}}}
	got, err = s.Work(t.Context(), "gallery", 0)
	check(t, got != "" && err == nil, "the picture listed since stands in", len(got), err)
	check(t, s.Picture(t.Context(), first) != "", "asked for by the first picture's address")
}

// A failed read that lists nothing leaves a record that lists something, of an older version too.
func TestFailedEmptyReadKeepsAnOlderVersionsSeed(t *testing.T) {
	dir, f, post := writerCatalog(t)
	cache := filepath.Join(dir, "explore-cache.json")
	writeStats(t, filepath.Join(dir, "seed.json"), map[string]*stats{f: {At: 1, V: version - 1, Posts: []Post{{Title: "Seed", URL: post}}}})
	writeStats(t, cache, map[string]*stats{f: {At: 2, V: version, Error: "temporarily unavailable"}})
	s := New(Options{Resources: dir, Cache: cache})
	check(t, len(s.stats[f].Posts) == 1, "the failed read erased the seed's posts", s.stats[f].Posts)
}

// A later read that lists a post again under a corrected, earlier date drops nothing, and stands.
func TestCorrectedDateDropsNoPost(t *testing.T) {
	dir, f, post := writerCatalog(t)
	cache := filepath.Join(dir, "explore-cache.json")
	writeStats(t, filepath.Join(dir, "seed.json"), map[string]*stats{f: {At: 1, V: version, Posts: []Post{{Title: "Old title", URL: post, PublishedAt: ptr("2026-11-05")}}}})
	writeStats(t, cache, map[string]*stats{f: {At: 2, V: version, Posts: []Post{{Title: "Corrected title", URL: post, PublishedAt: ptr("2026-11-04")}}}})
	s := New(Options{Resources: dir, Cache: cache})
	check(t, s.stats[f].Posts[0].Title == "Corrected title", "the later read stands", s.stats[f].Posts)
}

// Stop gives up a preview under way, its read of the post's feed too, and the page is told nothing after it.
func TestStopEndsPreviews(t *testing.T) {
	dir, f, post := writerCatalog(t)
	started, release, stopped := make(chan struct{}), make(chan struct{}), make(chan struct{})
	defer close(release)
	var told atomic.Int32
	s := New(Options{Resources: dir, Cache: filepath.Join(dir, "explore-cache.json"), Changed: func() { told.Add(1) },
		FetchFeed: func(ctx context.Context, _ string) (library.ParsedFeed, error) {
			close(started)
			select {
			case <-ctx.Done():
				close(stopped)
				return library.ParsedFeed{}, ctx.Err()
			case <-release:
				return library.ParsedFeed{}, errors.New("test cleanup")
			}
		}})
	s.stats[f] = &stats{V: version, Posts: []Post{{Title: "Post", URL: post}}}
	go s.Read(t.Context(), "writer", post, "")
	<-started
	s.Stop()
	select {
	case <-stopped:
	case <-time.After(2 * time.Second):
		t.Fatal("the preview's read of the feed went on after Stop")
	}
	s.changed()
	check(t, told.Load() == 0, "the page is told nothing after Stop", told.Load())
}

// Subscribed to a gallery's section only, the section's entry is subscribed and the whole gallery, on the same site, is
// not: the site stands only for a subscription no entry has the feed of.
func TestSectionFeedDoesNotStandForTheWholeSite(t *testing.T) {
	dir := t.TempDir()
	writeCatalog(t, dir,
		catalogEntry{ID: "whole", Name: "Gallery", Kind: "blog", HomeURL: "https://gallery.example/", Host: "gallery.example", FeedURL: ptr("https://gallery.example/feed")},
		catalogEntry{ID: "section", Name: "Gallery Portfolios", Kind: "blog", HomeURL: "https://gallery.example/", Host: "gallery.example", FeedURL: ptr("https://gallery.example/portfolio/feed")})
	fetchFeed := func(_ context.Context, url string) (library.ParsedFeed, error) {
		return parsed(t, rss([2]string{"p", daysAgo(5)}), url), nil
	}
	sources := []library.Source{{SourceSnapshot: library.SourceSnapshot{ID: "feed:section", HomeURL: "https://gallery.example/"}, Subscribed: true,
		FeedURL: ptr("https://gallery.example/portfolio/feed")}}
	byID := list(t, service(t, Options{Resources: dir, Cache: filepath.Join(dir, "cache.json"), FetchFeed: fetchFeed,
		Sources: func() []library.Source { return sources }}))
	if !is(byID["section"].SubscribedSourceID, "feed:section") || byID["whole"].SubscribedSourceID != nil {
		t.Fatalf("section %v, whole %v", byID["section"].SubscribedSourceID, byID["whole"].SubscribedSourceID)
	}
}

// Subscribed to a gallery's section, as the catalog writes its sections (kinds[].feed), the whole gallery on the same
// site is not subscribed.
func TestSectionOfAGalleryDoesNotStandForIt(t *testing.T) {
	dir := t.TempDir()
	home := "https://onepagelove.com/"
	const section = "https://onepagelove.com/genre/portfolio/feed"
	writeCatalog(t, dir, catalogEntry{ID: "onepagelove-com", Name: "One Page Love", Kind: "site", HomeURL: home,
		Host: "onepagelove.com", FeedURL: ptr(home + "feed"), Kinds: []Shelf{{Kind: "portfolio", Feed: section}}})
	sources := []library.Source{{SourceSnapshot: library.SourceSnapshot{ID: "feed:section", HomeURL: home}, Subscribed: true,
		FeedURL: ptr(section)}}
	fetchFeed := func(_ context.Context, url string) (library.ParsedFeed, error) {
		return parsed(t, rss([2]string{"p", daysAgo(5)}), url), nil
	}
	byID := list(t, service(t, Options{Resources: dir, Cache: filepath.Join(dir, "cache.json"), FetchFeed: fetchFeed,
		Sources: func() []library.Source { return sources }}))
	if id := byID["onepagelove-com"].SubscribedSourceID; id != nil {
		t.Fatalf("the whole gallery stands on its section's subscription %s", *id)
	}
}
