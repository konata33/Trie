package app

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"trie/internal/explore"
	"trie/internal/library"
	"trie/internal/reader"
	"trie/internal/reading"
	"trie/internal/subscription"
	"trie/internal/web"
)

// trialFixApp is an app on an empty library of its own, its work done at once.
func trialFixApp(t *testing.T) (*App, *library.Store) {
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

// trialFixImport imports a feed of one post into source id.
func trialFixImport(t *testing.T, s *library.Store, id, feed, home, post string) library.SubscriptionResult {
	t.Helper()
	r, err := s.ImportFeed(id, library.ParsedFeed{FeedURL: feed, HomeURL: home, Title: id, FetchedAt: web.Now(),
		Articles: []library.FeedEntry{{ID: post, URL: post, Title: "A post", Authors: []string{}}}}, true, nil, "")
	must(t, err)
	return r
}

func trialFixRun(a *App) {
	for len(a.waiting) > 0 {
		w := a.waiting
		a.waiting = nil
		for _, fn := range w {
			fn()
		}
	}
}

// Two feeds of one site subscribed, the pill of the one Explore names lets go of that one.
func TestPillUnfollowsTheFeedItNames(t *testing.T) {
	a, s := trialFixApp(t)
	home := "https://onepagelove.com/"
	trialFixImport(t, s, "category", home+"genre/portfolio/feed", home, home+"article")
	whole := trialFixImport(t, s, "whole", home+"feed", home, home+"other")
	a.accept(whole.Library)
	feed := home + "feed"
	e := &explore.Entry{ID: "onepagelove-com", Name: "One Page Love", HomeURL: home, FeedURL: &feed, SubscribedSourceID: &whole.SourceID}
	tt := ui.NewTester(func(c *ui.Context) { a.follow(c, e, "fix") }, 640, 300)
	tt.Frame()
	must(t, tt.Click("订阅 One Page Love"))
	trialFixRun(a)
	state, err := s.Library()
	must(t, err)
	for _, src := range state.Sources {
		if src.Subscribed != (src.ID == "category") {
			t.Errorf("%s subscribed %v", src.ID, src.Subscribed)
		}
	}
}

// A place saved while a refresh is on its way stays in 接着读 once the refresh's library arrives.
func TestRefreshKeepsAPlaceSavedMeanwhile(t *testing.T) {
	a, s := trialFixApp(t)
	host := "https://writer.example"
	id := host + "/article"
	a.accept(trialFixImport(t, s, "writer", host+"/feed", host, id).Library)
	a.opt.Subscriptions = subscription.New(s, feedAt, nil, nil)
	a.refreshFeeds(false)
	late := a.waiting
	a.waiting = nil
	a.savePosition(&readerPage{id: id, saveAt: time.Now(), measured: reader.Position{ArticleID: id, ContentVersion: "v1", Progress: 0.4}})
	trialFixRun(a)
	if len(a.resumable(time.Now())) != 1 {
		t.Fatal("not in 接着读 once saved")
	}
	for _, fn := range late {
		fn()
	}
	trialFixRun(a)
	if len(a.resumable(time.Now())) != 1 {
		t.Fatal("gone from 接着读 once the refresh arrived")
	}
}

// A post from Explore the library keeps by another spelling of its address is that article, and its body is kept
// under the library's ID.
func TestKeptPostTakesTheLibrarysID(t *testing.T) {
	a, s := trialFixApp(t)
	home := "https://writer.example"
	id := "https://www.writer.example/article/"
	trialFixImport(t, s, "writer", home+"/feed", home, id)
	feed := home + "/feed"
	e := &explore.Entry{ID: "writer", Name: "Writer", HomeURL: home, FeedURL: &feed}
	post := explore.Post{URL: home + "/article", Title: "A post"}
	a.keep(e, post)
	trialFixRun(a)
	if art := a.article(post.URL); art == nil || art.ID != id {
		t.Fatalf("the post is %+v, want the library's %s", art, id)
	}
	if t0 := a.trials[post.URL]; t0 == nil || t0.saved != id {
		t.Fatalf("kept as %+v", t0)
	}
}

// A pick of a writer the library has is kept under that writer, not a new one from the pick's address.
func TestPickKeptUnderItsKnownWriter(t *testing.T) {
	a, s := trialFixApp(t)
	home := "https://writer.example/"
	full := trialFixImport(t, s, "writer", home+"feed", home, home+"other")
	a.accept(full.Library)
	e := &explore.Entry{ID: "pick:writer.example", Name: "Writer", HomeURL: home, FeedURL: &home, SubscribedSourceID: &full.SourceID}
	post := explore.Post{URL: home + "recommended", Title: "A recommendation"}
	a.keep(e, post)
	trialFixRun(a)
	if art := a.libArticle(post.URL); art == nil || art.SourceID != full.SourceID {
		t.Fatalf("kept as %+v", art)
	}
}

// The article open in the reader, merged into its new address by a refresh, is still there.
func TestOpenArticleFollowsItsMove(t *testing.T) {
	a, s := trialFixApp(t)
	home := "https://writer.example/"
	old, moved := home+"before", home+"after"
	at := "2026-11-29T09:00:00.000Z"
	give := func(id string) library.LibraryState {
		r, err := s.ImportFeed("writer", library.ParsedFeed{FeedURL: home + "feed", HomeURL: home, Title: "Writer", FetchedAt: web.Now(),
			Articles: []library.FeedEntry{{ID: id, URL: id, Title: "A moved story", Authors: []string{}, PublishedAt: &at}}}, true, nil, "")
		must(t, err)
		return r.Library
	}
	a.accept(give(old))
	a.page = page{"reader", old}
	a.accept(give(moved))
	if art := a.article(a.page.id); art == nil || art.ID != moved {
		t.Fatalf("the open article is %+v", art)
	}
}

// A post kept from Explore, gone from Explore's list since, reads again from the library.
func TestKeptPostReadsFromTheLibraryOnceGoneFromExplore(t *testing.T) {
	a, s := trialFixApp(t)
	dir := t.TempDir()
	home, feed := "https://writer.example/", "https://writer.example/feed"
	catalog := fmt.Sprintf(`[{"id":"writer","name":"Writer","kind":"blog","homeURL":"%s","feedURL":"%s"}]`, home, feed)
	must(t, os.WriteFile(filepath.Join(dir, "catalog.json"), []byte(catalog), 0o600))
	svc := explore.New(explore.Options{Resources: dir, Cache: filepath.Join(dir, "cache.json"),
		FetchFeed: func(context.Context, string) (library.ParsedFeed, error) { return library.ParsedFeed{}, errOffline }})
	t.Cleanup(svc.Stop)
	a.opt.Explore, a.opt.Reading = svc, reading.New(s, offline, reading.Worker)
	entry := explore.Entry{ID: "writer", Name: "Writer", Kind: "blog", HomeURL: home, FeedURL: &feed}
	post := explore.Post{URL: home + "article", Title: "A story"}
	a.keep(&entry, post)
	trialFixRun(a)
	const kept = "<p>The library keeps the whole article.</p>"
	must(t, s.SaveContent(library.ArticleContent{ArticleID: post.URL, Status: "ready", HTML: kept, SourceURL: post.URL, SourceKind: "page",
		FetchedAt: web.Now(), Links: []string{}}))
	rp := a.readerOf(post.URL)
	a.loadReader(rp, true, "")
	trialFixRun(a)
	if rp.err != "" {
		t.Fatalf("read again: %s", rp.err)
	}
}

// trialFixExplore is Explore offline with one writer, writer.example, whose post A story it lists when listed is set;
// a preview of it reads body.
func trialFixExplore(t *testing.T, listed bool, body string) (*explore.Service, explore.Entry, explore.Post) {
	t.Helper()
	dir := t.TempDir()
	home, feed := "https://writer.example/", "https://writer.example/feed"
	post := explore.Post{URL: home + "article", Title: "A story"}
	catalog := fmt.Sprintf(`[{"id":"writer","name":"Writer","kind":"blog","homeURL":"%s","feedURL":"%s"}]`, home, feed)
	must(t, os.WriteFile(filepath.Join(dir, "catalog.json"), []byte(catalog), 0o600))
	if listed {
		seed := fmt.Sprintf(`{"%s":{"at":1000,"posts":[{"url":"%s","title":"A story"}]}}`, feed, post.URL)
		must(t, os.WriteFile(filepath.Join(dir, "seed.json"), []byte(seed), 0o600))
	}
	svc := explore.New(explore.Options{Resources: dir, Cache: filepath.Join(dir, "cache.json"),
		FetchFeed: func(context.Context, string) (library.ParsedFeed, error) { return library.ParsedFeed{}, errOffline },
		Preview: func(_ context.Context, target reading.Target, _ string) library.ArticleContent {
			return library.ArticleContent{ArticleID: target.ID, Status: "ready", HTML: body, SourceURL: post.URL, SourceKind: "page",
				FetchedAt: web.Now(), Links: []string{}}
		}})
	t.Cleanup(svc.Stop)
	return svc, explore.Entry{ID: "writer", Name: "Writer", Kind: "blog", HomeURL: home, FeedURL: &feed}, post
}

// trialFixMoved is the writer's feed giving A story, published at one time, at address id.
func trialFixMoved(t *testing.T, s *library.Store, id string) library.LibraryState {
	t.Helper()
	at := "2026-11-29T09:00:00.000Z"
	r, err := s.ImportFeed("writer", library.ParsedFeed{FeedURL: "https://writer.example/feed", HomeURL: "https://writer.example/",
		Title: "Writer", FetchedAt: web.Now(), Articles: []library.FeedEntry{{ID: id, URL: id, Title: "A story", Authors: []string{},
			PublishedAt: &at}}}, true, nil, "")
	must(t, err)
	return r.Library
}

// The reader's place in a post from Explore that the library keeps under another spelling of its address is kept.
func TestPlaceOfAPostKeptByAnotherSpellingIsSaved(t *testing.T) {
	a, s := trialFixApp(t)
	svc, e, p := trialFixExplore(t, true, "<p>The Explore body</p>")
	a.opt.Explore, a.opt.Reading = svc, reading.New(s, offline, reading.Worker)
	trialFixImport(t, s, "writer", "https://writer.example/feed", "https://writer.example/", "https://www.writer.example/article/")
	a.keep(&e, p)
	rp := a.reading(p.URL)
	trialFixRun(a)
	if rp.r == nil {
		t.Fatalf("not read: %s", rp.err)
	}
	rp.saveAt, rp.measured = time.Now(), reader.Position{ArticleID: rp.r.Article.ID, ContentVersion: "v1", Progress: .4}
	a.savePosition(rp)
	trialFixRun(a)
	state, err := s.Library()
	must(t, err)
	if pos := state.Articles[0].ReadingPosition; pos == nil || math.Abs(pos.Progress-.4) > 1e-6 || rp.feedback != "" {
		t.Fatalf("kept %+v, said %q", pos, rp.feedback)
	}
}

// Read again, an article open at the address it moved from reads the one the library keeps now.
func TestRetryReadsAMovedArticle(t *testing.T) {
	a, s := trialFixApp(t)
	old, next := "https://writer.example/article", "https://writer.example/moved"
	a.opt.Reading = reading.New(s, offline, reading.Worker)
	a.accept(trialFixMoved(t, s, old))
	must(t, s.SaveContent(library.ArticleContent{ArticleID: old, Status: "ready", HTML: "<p>Kept</p>", Links: []string{},
		FetchedAt: web.Now(), SourceKind: "page", SourceURL: old}))
	rp := a.reading(old)
	trialFixRun(a)
	a.accept(trialFixMoved(t, s, next))
	a.loadReader(rp, true, "")
	trialFixRun(a)
	if rp.err != "" {
		t.Fatalf("read again: %s", rp.err)
	}
}

// A body the library keeps for a post from Explore, read meanwhile, is not replaced by Explore's earlier one.
func TestKeptPostKeepsTheLibrarysBody(t *testing.T) {
	a, s := trialFixApp(t)
	svc, e, p := trialFixExplore(t, true, "<p>The earlier Explore body</p>")
	a.opt.Explore, a.opt.Reading = svc, reading.New(s, offline, reading.Worker)
	id := "https://www.writer.example/article/"
	trialFixImport(t, s, "writer", "https://writer.example/feed", "https://writer.example/", id)
	a.keep(&e, p)
	trialFixRun(a)
	read := a.trialRead(a.trials[p.URL], false, "")
	const newer = "<p>The newer body the library read</p>"
	must(t, s.SaveContent(library.ArticleContent{ArticleID: id, Status: "ready", HTML: newer, Links: []string{}, FetchedAt: web.Now(),
		SourceKind: "page", SourceURL: id}))
	if _, err := read(); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Content(id); err != nil || got == nil || got.HTML != newer {
		t.Fatalf("kept %+v %v", got, err)
	}
}

// A post from Explore, kept, moved since and gone from Explore's list, reads again from the library at its new address.
func TestKeptPostReadsAgainOnceMoved(t *testing.T) {
	a, s := trialFixApp(t)
	svc, e, p := trialFixExplore(t, false, "")
	a.opt.Explore, a.opt.Reading = svc, reading.New(s, offline, reading.Worker)
	first := trialFixMoved(t, s, "https://writer.example/first")
	a.accept(first)
	p.PublishedAt = first.Articles[0].PublishedAt
	e.SubscribedSourceID = &first.Sources[0].ID
	a.keep(&e, p)
	trialFixRun(a)
	tr := a.trials[p.URL]
	must(t, s.SaveContent(library.ArticleContent{ArticleID: p.URL, Status: "ready", HTML: "<p>Kept by the library</p>", Links: []string{},
		FetchedAt: web.Now(), SourceKind: "page", SourceURL: p.URL}))
	next, other := "https://writer.example/moved", "https://writer.example/first"
	r, err := s.ImportFeed("writer", library.ParsedFeed{FeedURL: "https://writer.example/feed", HomeURL: "https://writer.example/",
		Title: "Writer", FetchedAt: web.Now(), Articles: []library.FeedEntry{
			{ID: other, URL: other, Title: "Another story", Authors: []string{}},
			{ID: next, URL: next, Title: "A story", Authors: []string{}, PublishedAt: p.PublishedAt}}}, true, nil, "")
	must(t, err)
	a.accept(r.Library)
	if a.postID(p.URL) != next {
		t.Fatalf("not moved: %s", a.postID(p.URL))
	}
	if _, err := a.trialRead(tr, true, "")(); err != nil {
		t.Fatalf("read again: %v", err)
	}
}

// A place saved as the window takes a library read made before it, in which the post moved, stays on the moved post.
func TestPlaceSavedAsTheArticleMovesStays(t *testing.T) {
	a, s := trialFixApp(t)
	old, next := "https://writer.example/article", "https://writer.example/moved"
	a.accept(trialFixMoved(t, s, old))
	moved := trialFixMoved(t, s, next)
	a.savePosition(&readerPage{id: old, saveAt: time.Now(), measured: reader.Position{ArticleID: old, ContentVersion: "v1", Progress: .55}})
	trialFixRun(a)
	a.accept(moved)
	if got := a.article(next).ReadingPosition; got == nil || got.Progress < .5 {
		t.Fatalf("the place went: %+v", got)
	}
}

// Two places saved one after the other: the last asked for is the one the library keeps and the lists show, also once
// a library read comes back.
func TestLastPlaceAskedForIsKept(t *testing.T) {
	a, s := trialFixApp(t)
	id := "https://writer.example/article"
	a.accept(trialFixMoved(t, s, id))
	for _, p := range []float32{.4, 0} {
		a.savePosition(&readerPage{id: id, saveAt: time.Now(), measured: reader.Position{ArticleID: id, ContentVersion: "v1", Progress: p}})
	}
	trialFixRun(a)
	state, err := s.Library()
	must(t, err)
	if got := state.Articles[0].ReadingPosition; got == nil || got.Progress != 0 {
		t.Fatalf("the library keeps %+v", got)
	}
	a.accept(state)
	if got := a.article(id).ReadingPosition; got == nil || got.Progress != 0 {
		t.Fatalf("the lists show %+v", got)
	}
}
