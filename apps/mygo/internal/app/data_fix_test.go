package app

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/png"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"trie/internal/explore"
	"trie/internal/library"
	"trie/internal/subscription"
	"trie/internal/web"
)

// dataFixApp is an app on an empty library of its own, its work done at once.
func dataFixApp(t *testing.T) (*App, *library.Store) {
	t.Helper()
	dir := t.TempDir()
	s, err := library.Open(filepath.Join(dir, "library.sqlite"), library.Snapshot{Version: 1, AsOf: "2026-11-30",
		Sources: []library.SourceSnapshot{}, Articles: []library.ArticleSnapshot{}, ReviewItems: []library.ReviewItem{}})
	must(t, err)
	t.Cleanup(func() { s.Close() })
	a, err := New(Options{DataDir: dir, Store: s, Sync: true, Thumbs: func(string, int) (*ui.Bitmap, error) { return nil, errOffline }})
	must(t, err)
	return a, s
}

// dataFixImport subscribes source id to a feed of one post, read at.
func dataFixImport(t *testing.T, s *library.Store, id, feed, home, post, at string) library.LibraryState {
	t.Helper()
	r, err := s.ImportFeed(id, library.ParsedFeed{FeedURL: feed, HomeURL: home, Title: id, FetchedAt: at,
		Articles: []library.FeedEntry{{ID: post, URL: post, Title: "A post", Authors: []string{}}}}, true, nil, "")
	must(t, err)
	return r.Library
}

// dataFixRun runs the results waiting for the next build, and those they leave.
func dataFixRun(a *App) {
	for len(a.waiting) > 0 {
		w := a.waiting
		a.waiting = nil
		for _, fn := range w {
			fn()
		}
	}
}

// One failed refresh marks nothing, even the first after the app was closed for
// days: a feed that read fine is marked once it has failed for a day in this
// run, and a read that comes through starts the count again. A feed already
// failing as the app opened is marked from its last read, at once.
func TestFailureCountsADayOfTrying(t *testing.T) {
	a, s := dataFixApp(t)
	closed := web.ISOTime(time.Now().Add(-72 * time.Hour).UnixMilli())
	a.accept(dataFixImport(t, s, "fine", "https://fine.example/feed", "https://fine.example/", "https://fine.example/a", closed))
	dataFixImport(t, s, "failing", "https://failing.example/feed", "https://failing.example/", "https://failing.example/a", closed)
	must(t, s.RecordFeedError("failing", subscription.ReasonUnreachable))
	lib, err := s.Library()
	must(t, err)
	a.accept(lib)
	fine, failing := a.writer("fine"), a.writer("failing")
	if a.failure(fine) != "" || a.failure(failing) != subscription.ReasonUnreachable {
		t.Fatalf("as the app opens: fine %q, failing %q", a.failure(fine), a.failure(failing))
	}

	a.opt.Subscriptions = subscription.New(s, offline, nil, nil)
	a.refreshFeeds(false)
	dataFixRun(a)
	fine, failing = a.writer("fine"), a.writer("failing")
	if got := a.failure(fine); got != "" {
		t.Fatalf("the first failure after three days closed marks the feed: %q", got)
	}
	if a.failure(failing) == "" {
		t.Fatal("a feed failing as the app opened is no longer marked")
	}

	// A day of failing later, and the hour's refresh fails again.
	a.refresh.since["fine"] = a.refresh.since["fine"].Add(-25 * time.Hour)
	if a.failure(fine) == "" {
		t.Fatal("a feed failing for over a day in this run is not marked")
	}
	a.refreshFeeds(true)
	dataFixRun(a)
	if a.failure(a.writer("fine")) == "" {
		t.Fatal("a refresh that fails again starts the day again")
	}

	a.opt.Subscriptions = subscription.New(s, feedAt, nil, nil)
	a.refreshFeeds(false)
	dataFixRun(a)
	if _, counting := a.refresh.since["fine"]; counting || a.failure(a.writer("fine")) != "" {
		t.Fatal("a read that comes through leaves the feed counted as failing")
	}
}

// An hour after a refresh began, the app reads every subscription again on its
// own, quietly: no row dims, a failing name stays marked until its feed is
// read, and nothing is said. A feed that reads then is no longer marked.
func TestSubscriptionsRefreshEachHour(t *testing.T) {
	a, s := dataFixApp(t)
	closed := web.ISOTime(time.Now().Add(-72 * time.Hour).UnixMilli())
	dataFixImport(t, s, "failing", "https://failing.example/feed", "https://failing.example/", "https://failing.example/a", closed)
	must(t, s.RecordFeedError("failing", subscription.ReasonUnreachable))
	lib, err := s.Library()
	must(t, err)
	a.accept(lib)
	a.opt.Refresh, a.opt.Subscriptions = true, subscription.New(s, offline, nil, nil)
	tt := ui.NewTester(a.View, 1280, 850)
	tt.Frame() // the launch's refresh, which fails again
	dataFixRun(a)
	r, launched := &a.refresh, a.refresh.at
	if r.busy || launched.IsZero() || a.failure(a.writer("failing")) == "" {
		t.Fatal("setup: the launch's refresh did not run, or did not leave the feed marked")
	}

	a.opt.Subscriptions = subscription.New(s, feedAt, nil, nil)
	tt.Advance(refreshEvery - time.Minute)
	if !r.at.Equal(launched) {
		t.Fatal("the subscriptions were read again before the hour was up")
	}
	tt.Announcements()
	tt.Advance(time.Minute)
	if r.at.Equal(launched) || !r.busy {
		t.Fatal("the subscriptions were not read again an hour after the launch's refresh")
	}
	if len(r.pending) != 0 || a.failure(a.writer("failing")) == "" {
		t.Fatalf("while the hour's refresh reads, rows dim (%v) or the failing name is unmarked", r.pending)
	}
	dataFixRun(a)
	tt.Frame()
	if r.busy || a.failure(a.writer("failing")) != "" {
		t.Fatal("a feed the hour's refresh read is still marked failing")
	}
	if said := tt.Announcements(); len(said) > 0 {
		t.Fatalf("the hour's refresh says %q", said)
	}
}

// A writer subscribed to by hand and let go of, whom Explore does not have,
// keeps the byline of their articles a way to their page: what the library
// keeps of them, under the pill that subscribes to them again. They stay off
// the sidebar and Home.
func TestBylineOfALetGoWriterOpensTheirPage(t *testing.T) {
	a, s := dataFixApp(t)
	home := "https://independent.example/"
	id := home + "article"
	a.accept(dataFixImport(t, s, "writer", home+"feed", home, id, web.Now()))
	a.unsubscribe(a.source("writer"))
	dataFixRun(a)
	art := a.article(id)
	if art == nil || a.writer("writer") != nil {
		t.Fatal("setup: letting go took the article, or kept them subscribed")
	}
	p, ok := a.bylinePage(a.sourceOf(art))
	if !ok {
		t.Fatal("the article still shows its author, but their byline is no longer a link")
	}
	if au := a.writer(p.id); au == nil || len(au.arts) != 1 || au.arts[0].ID != id {
		t.Fatalf("their page lists %+v, want the article the library keeps", au)
	}

	a.opt.Subscriptions = subscription.New(s, feedAt, nil, nil)
	a.page = p
	tt := ui.NewTester(a.View, 1280, 850)
	settle(tt)
	if _, ok := tt.Find("A post"); !ok {
		t.Fatalf("their page does not list their article: %q", tt.Texts())
	}
	must(t, tt.Click("订阅 writer"))
	settle(tt)
	if a.writer("writer") == nil || len(a.lib.Sources) != 1 {
		t.Fatalf("the pill on their page does not subscribe to them again: %+v", a.lib.Sources)
	}
}

// A post that moved, which Explore lists at both its addresses while the
// library keeps it as one article, is one row on its unsubscribed author's page.
func TestUnsubscribedPageListsAMovedPostOnce(t *testing.T) {
	a, s := dataFixApp(t)
	home := "https://writer.example/"
	old, moved := home+"before", home+"after"
	at := "2026-11-29T09:00:00.000Z"
	keep := func(url string) library.LibraryState {
		r, err := s.ImportFeed("writer", library.ParsedFeed{FeedURL: home + "feed", HomeURL: home, Title: "Writer", FetchedAt: web.Now(),
			Articles: []library.FeedEntry{{ID: url, URL: url, Title: "A moved story", Authors: []string{}, PublishedAt: &at}}}, true, nil, "")
		must(t, err)
		return r.Library
	}
	keep(old)
	keep(moved)
	lib, err := s.Mutate(library.SetSubscription{ID: "writer", Subscribed: false})
	must(t, err)
	a.accept(lib)
	if a.postID(old) != moved {
		t.Fatalf("setup: the library did not take the old address into the moved post: %s", a.postID(old))
	}
	a.ex.entries = []explore.Entry{{ID: "writer", Name: "Writer", HomeURL: home,
		Posts: []explore.Post{{URL: moved, Title: "A moved story", PublishedAt: &at}, {URL: old, Title: "A moved story", PublishedAt: &at}}}}
	p := a.exPersonOf("explore:writer")
	if len(p.au.arts) != 1 || p.au.arts[0].ID != moved {
		t.Fatalf("their page lists %d rows for the one article", len(p.au.arts))
	}
}

// The icon a refresh brings shows in place of the initial the source had until
// then, and is made once.
func TestIconARefreshBringsShows(t *testing.T) {
	a, s := dataFixApp(t)
	home := "https://writer.example"
	a.accept(dataFixImport(t, s, "writer", home+"/feed", home, home+"/article", web.Now()))
	if a.iconOf(a.source("writer")) != nil {
		t.Fatal("setup: an icon before any refresh")
	}
	icon := "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString([]byte(
		`<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16"><rect width="16" height="16" fill="red"/></svg>`))
	a.opt.Subscriptions = subscription.New(s, feedAt, func(string) *string { return &icon }, nil)
	a.refreshFeeds(false)
	dataFixRun(a)
	src := a.source("writer")
	if src.Icon == nil {
		t.Fatal("setup: the refresh did not save the icon")
	}
	ic := a.iconOf(src)
	if ic == nil {
		t.Fatal("the initial stays after a refresh saved the source's icon")
	}
	if a.iconOf(a.source("writer")) != ic {
		t.Fatal("the icon is made again for the same picture")
	}
}

// A day written alone sorts as the day the pages show, from midnight here, and
// an unreadable published date goes by the modified one, as the pages write it.
func TestDayAloneSortsAsItShows(t *testing.T) {
	loc := time.Local
	time.Local = time.FixedZone("UTC-8", -8*3600)
	t.Cleanup(func() { time.Local = loc })
	date := func(s string) *string { return &s }
	day := &library.Article{ArticleSnapshot: library.ArticleSnapshot{Title: "November 17", PublishedAt: date("2026-11-17")}}
	night := &library.Article{ArticleSnapshot: library.ArticleSnapshot{Title: "November 16", PublishedAt: date("2026-11-16T23:30:00-08:00")}}
	if byDate(day, night) >= 0 {
		t.Fatalf("newest first puts %s ahead of %s", dateText(night.PublishedAt), dateText(day.PublishedAt))
	}
	updated := &library.Article{ArticleSnapshot: library.ArticleSnapshot{Title: "Updated", PublishedAt: date("soon"), ModifiedAt: date("2026-11-18")}}
	if articleDate(updated, false) != updatedText(updated.ModifiedAt) || byDate(updated, day) >= 0 {
		t.Fatalf("an article shown as %q sorts after %s", articleDate(updated, false), dateText(day.PublishedAt))
	}
}

// 接着读 goes by when each place was left as the time reads: a place stamped
// later than now (the clock set back since) takes none of its three, and an
// offset written otherwise sorts by the moment it names.
func TestFuturePlaceIsNotResumed(t *testing.T) {
	now := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	left := func(id, at string) library.Article {
		return library.Article{ArticleSnapshot: library.ArticleSnapshot{ID: id},
			ReadingPosition: &library.ReadingPosition{ReadingPositionInput: library.ReadingPositionInput{Progress: .4}, UpdatedAt: at}}
	}
	a := &App{lib: library.LibraryState{Articles: []library.Article{
		left("future", web.ISOTime(now.AddDate(0, 2, 0).UnixMilli())),
		left("earlier", "2026-11-29T20:00:00.000Z"),     // four hours ago
		left("latest", "2026-11-29T15:00:00.000-08:00"), // an hour ago
		left("third", "2026-11-29T18:00:00.000Z"),
	}}}
	var got []string
	for _, art := range a.resumable(now) {
		got = append(got, art.ID)
	}
	if want := []string{"latest", "earlier", "third"}; !slices.Equal(got, want) {
		t.Fatalf("接着读 holds %q, want %q", got, want)
	}
}

// An icon whose picture says it holds more than iconPixels is none, its size
// read before it is decoded: a PNG, one inside an ICO, an SVG too tall for the
// width it is drawn at. Icons of an icon's size still decode.
func TestOversizedIconsAreNone(t *testing.T) {
	pngOf := func(w, h int) []byte {
		var b bytes.Buffer
		must(t, png.Encode(&b, image.NewNRGBA(image.Rect(0, 0, w, h))))
		return b.Bytes()
	}
	icoOf := func(p []byte) []byte {
		n, at := len(p), 6+16
		return append([]byte{0, 0, 1, 0, 1, 0, 0, 0, 0, 0, 1, 0, 32, 0,
			byte(n), byte(n >> 8), byte(n >> 16), byte(n >> 24), byte(at), 0, 0, 0}, p...)
	}
	big, small := pngOf(1100, 1000), pngOf(64, 64)
	if decodeIcon(big) != nil || decodeAny(icoOf(big)) != nil {
		t.Error("a picture over iconPixels is decoded as an icon")
	}
	if decodeIcon(small) == nil || decodeAny(icoOf(small)) == nil {
		t.Error("an icon of an icon's size is none")
	}
	if decodeAny([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="1" height="200"/>`)) != nil {
		t.Error("an SVG drawn 96 across and 19200 down is drawn")
	}
	if decodeAny([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16"/>`)) == nil {
		t.Error("a square SVG is none")
	}
	a, s := dataFixApp(t)
	a.accept(dataFixImport(t, s, "writer", "https://writer.example/feed", "https://writer.example", "https://writer.example/a", web.Now()))
	src := *a.source("writer")
	icon := "data:image/png;base64," + base64.StdEncoding.EncodeToString(big)
	src.Icon = &icon
	if a.iconOf(&src) != nil {
		t.Error("a source's oversized icon is drawn")
	}
}
