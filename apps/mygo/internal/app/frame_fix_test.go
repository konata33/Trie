package app

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"trie/internal/library"
	"trie/internal/locales"
	"trie/internal/reader"
	"trie/internal/reading"
	"trie/internal/web"
)

// A reader open on a post that moves goes with it: one reader under the new
// ID, its place saved there and not on a post given the old address later,
// and the old address, opened from an older reference, opens that reader.
func TestReaderFollowsAMovedPost(t *testing.T) {
	a, s := trialFixApp(t)
	const old, moved = "https://writer.example/article", "https://writer.example/moved"
	a.accept(trialFixMoved(t, s, old))
	a.opt.Reading = reading.New(s, offline, reading.Worker)
	must(t, s.SaveContent(library.ArticleContent{ArticleID: old, Status: "ready", HTML: strings.Repeat("<p>Original body.</p>", 100),
		Links: []string{}, FetchedAt: web.Now(), SourceKind: "page", SourceURL: old}))
	a.Reduce = true
	a.page, a.from = page{"reader", old}, []page{{kind: "home"}}
	var open string
	tt := ui.NewTester(func(c *ui.Context) {
		if open != "" {
			a.open(c, open, ui.Rect{})
			open = ""
		}
		a.View(c)
	}, 1100, 700)
	tt.SetScale(.25)
	settle(tt)
	rp := a.readers[old]
	movedLib := trialFixMoved(t, s, moved)
	a.accept(movedLib)
	if a.page != (page{"reader", moved}) || a.readers[moved] != rp || a.readers[old] != nil {
		t.Fatalf("the open reader did not follow its post: page %v, reader moved %t, old kept %t", a.page, a.readers[moved] == rp, a.readers[old] != nil)
	}
	tt.Key(0, ui.KeyEscape)
	settle(tt)
	open = old // a direction's reference, from before the move
	settle(tt)
	if a.page != (page{"reader", moved}) || a.readers[moved] != rp || a.readers[old] != nil {
		t.Fatalf("the old address opened page %v, its own reader %t", a.page, a.readers[old] != nil)
	}
	// The next read of the feed gives the old address to another post.
	now := web.Now()
	r, err := s.ImportFeed("writer", library.ParsedFeed{FeedURL: "https://writer.example/feed", HomeURL: "https://writer.example/", Title: "Writer",
		FetchedAt: now, Articles: []library.FeedEntry{
			{ID: moved, URL: moved, Title: "A story", PublishedAt: movedLib.Articles[0].PublishedAt, Authors: []string{}},
			{ID: old, URL: old, Title: "A different article", PublishedAt: &now, Authors: []string{}},
		}}, true, nil, "")
	must(t, err)
	a.accept(r.Library)
	tt.Scroll(600, 420, 0, 530)
	settle(tt)
	tt.Key(0, ui.KeyEscape)
	settle(tt)
	state, err := s.Library()
	must(t, err)
	for _, art := range state.Articles {
		switch p := art.ReadingPosition; {
		case art.ID == old && p != nil:
			t.Errorf("the place read was saved on the post given the old address: %+v", p)
		case art.ID == moved && (p == nil || p.ScrollTop < 500):
			t.Errorf("the place read was not saved on the post that moved: %+v", p)
		}
	}
}

// Two places saved one after the other: a library read between the two
// writes, taken in after both, does not bring back the first.
func TestPlaceQueuedLaterOutlastsARefreshReadBetween(t *testing.T) {
	a, s := trialFixApp(t)
	const id = "https://writer.example/article"
	a.accept(trialFixMoved(t, s, id))
	place := func(top float32) {
		a.savePosition(&readerPage{id: id, saveAt: time.Now(), measured: reader.Position{ArticleID: id, ContentVersion: "v1", ScrollTop: top, Progress: top / 1000}})
		time.Sleep(3 * time.Millisecond)
	}
	a.busy = true // a change being written holds the queue
	place(200)
	place(800)
	a.saveNext() // writes 200
	between, err := s.Library()
	must(t, err)
	trialFixRun(a) // and 800
	a.accept(between)
	if got := a.article(id).ReadingPosition; got == nil || got.ScrollTop != 800 {
		t.Fatalf("a library read between the saves brought back %+v over 800", got)
	}
}

// Closing the window within the half second a place waits for, the place is
// saved all the same: no frame comes to save it.
func TestClosingTheWindowSavesThePlace(t *testing.T) {
	a, s, ids := keepsApp(t, 1, false)
	id := ids[0]
	must(t, s.SaveContent(library.ArticleContent{ArticleID: id, Status: "ready", HTML: strings.Repeat("<p>There is more to read in this paragraph.</p>", 100),
		Links: []string{}, FetchedAt: web.Now(), SourceKind: "page", SourceURL: id}))
	a.page, a.from = page{"reader", id}, []page{{kind: "home"}}
	tt := keepsTester(a)
	rp := a.readers[id]
	tt.Scroll(600, 420, 0, 530)
	tt.Frame()
	if rp.saveAt.IsZero() {
		t.Fatal("no place waiting to be saved")
	}
	a.WindowClosed()
	trialFixRun(a)
	state, err := s.Library()
	must(t, err)
	if p := state.Articles[0].ReadingPosition; p == nil || p.ScrollTop != float64(rp.measured.ScrollTop) {
		t.Fatalf("the window closed on a place of %v not saved: %+v", rp.measured.ScrollTop, p)
	}
}

// Quitting writes, before the app goes, the place waiting and the changes
// queued behind one being written.
func TestQuittingWritesWhatWaits(t *testing.T) {
	a, s, ids := keepsApp(t, 2, false)
	must(t, s.SaveContent(library.ArticleContent{ArticleID: ids[0], Status: "ready", HTML: strings.Repeat("<p>There is more to read in this paragraph.</p>", 100),
		Links: []string{}, FetchedAt: web.Now(), SourceKind: "page", SourceURL: ids[0]}))
	a.page, a.from = page{"reader", ids[0]}, []page{{kind: "home"}}
	tt := keepsTester(a)
	tt.Scroll(600, 420, 0, 530)
	tt.Frame()
	a.busy = true // a change being written holds the queue
	a.toggleFav(a.libArticle(ids[1]))
	a.Quitting()
	state, err := s.Library()
	must(t, err)
	for _, art := range state.Articles {
		switch {
		case art.ID == ids[0] && (art.ReadingPosition == nil || art.ReadingPosition.ScrollTop == 0):
			t.Error("the place waiting was not written on quitting")
		case art.ID == ids[1] && !art.Favorite:
			t.Error("the favourite queued was not written on quitting")
		}
	}
	if !a.busy || len(a.saves) > 0 {
		t.Errorf("quitting left the queue busy %t with %d saves", a.busy, len(a.saves))
	}
}

// Unsubscribed from inside an article of theirs, Esc goes back to their
// page, as someone not subscribed to, where it was left.
func TestUnfollowingFromTheirArticleKeepsTheirPlace(t *testing.T) {
	a, _, ids := keepsApp(t, 30, false)
	a.Reduce = true
	tt := keepsTester(a)
	keepsAuthor(t, a, tt)
	a.list(keepsWriter).scroll.Y = 440
	settle(tt)
	a.Press("open:" + ids[4])
	settle(tt)
	a.unsubscribe(a.source(keepsWriter))
	settle(tt)
	tt.Key(0, ui.KeyEscape)
	settle(tt)
	if a.page != (page{"author", "explore:" + keepsWriter}) {
		t.Fatalf("back went to %v", a.page)
	}
	if at := a.list(a.page.id).scroll.Y; at != 440 {
		t.Errorf("back on their page at %v, not 440", at)
	}
}

// Every way back to their page turns into their page as someone not
// subscribed to, however deep.
func TestUnfollowingTurnsEveryWayBackToThem(t *testing.T) {
	a, _, ids := keepsApp(t, 3, false)
	a.Reduce = true
	a.page, a.from = page{"direction", "another"}, []page{{kind: "home"}, {"author", keepsWriter}, {"reader", ids[0]}}
	tt := keepsTester(a)
	a.unsubscribe(a.source(keepsWriter))
	settle(tt)
	if want := (page{"author", "explore:" + keepsWriter}); a.from[1] != want {
		t.Fatalf("the way back still goes to %v", a.from[1])
	}
}

// An undo runs once: by its key or its button, and the notice goes with it.
func TestUndoRunsOnce(t *testing.T) {
	a, _ := trialFixApp(t)
	a.Reduce = true
	runs := 0
	a.toast.add(toastItem{text: "Undo this", onUndo: func() { runs++ }})
	tt := keepsTester(a)
	tt.Key(ui.Cmd, ui.KeyZ)
	settle(tt)
	if _, shown := tt.Find(locales.CommonUndo()); runs != 1 || shown {
		t.Errorf("⌘Z ran the undo %d times, its notice still shown %t", runs, shown)
	}
}

// The window closed, the notice is gone, and ⌘Z with it.
func TestUndoGoesWithTheWindow(t *testing.T) {
	a, _ := trialFixApp(t)
	runs := 0
	a.toast.add(toastItem{text: "Undo this", onUndo: func() { runs++ }})
	keepsTester(a)
	a.WindowClosed()
	tt := keepsTester(a)
	tt.Key(ui.Cmd, ui.KeyZ)
	if runs != 0 {
		t.Errorf("⌘Z in the window opened again ran the undo of a notice gone: %d", runs)
	}
}

// An undo the library could not save puts back nothing: a keep let go of
// stays out of the pieces picked for a direction.
func TestFailedUndoPicksNothingAgain(t *testing.T) {
	a, store, ids := keepsApp(t, 3, true)
	a.Reduce = true
	tt := keepsTester(a)
	keepsZoom(t, a, tt, articles)
	must(t, tt.ClickWith(ui.Cmd, keepsTitle(0)))
	settle(tt)
	keepsFocus(t, a, tt, keepsTitle(0))
	tt.Key(0, ui.KeyBackspace)
	settle(tt)
	if a.libArticle(ids[0]).Favorite || len(a.favs().picked) != 0 || a.toast.undo == nil {
		t.Fatal("the keep was not let go of and unpicked")
	}
	must(t, store.Close())
	tt.Key(ui.Cmd, ui.KeyZ)
	settle(tt)
	reopened, err := library.Open(filepath.Join(a.opt.DataDir, "keeps.sqlite"), library.Snapshot{Version: 1, AsOf: "2026-11-30"})
	must(t, err)
	t.Cleanup(func() { reopened.Close() })
	a.opt.Store, a.opt.Reading = reopened, nil
	a.toggleFav(a.libArticle(ids[0]))
	settle(tt)
	if !a.libArticle(ids[0]).Favorite || slices.Contains(a.favs().picked, ids[0]) {
		t.Errorf("kept again after an undo that failed: kept %t, picked %v", a.libArticle(ids[0]).Favorite, a.favs().picked)
	}
}

// Past readersKept, the readers left longest ago go with their bodies; their
// places stay.
func TestReadersLeftLongAgoLetGo(t *testing.T) {
	a, s, ids := keepsApp(t, 12, false)
	for _, id := range ids {
		must(t, s.SaveContent(library.ArticleContent{ArticleID: id, Status: "ready", HTML: "<p>Words to read.</p>", Links: []string{},
			FetchedAt: web.Now(), SourceKind: "page", SourceURL: id}))
	}
	a.positions[ids[0]] = reader.Position{ArticleID: ids[0], ScrollTop: 300}
	for _, id := range ids {
		a.reading(id)
		trialFixRun(a)
		time.Sleep(2 * time.Millisecond) // made one after another
	}
	if n := len(a.readers); n > readersKept+1 {
		t.Errorf("%d readers kept for %d articles read", n, len(ids))
	}
	if a.readers[ids[0]] != nil || a.readers[ids[11]] == nil || a.readers[ids[11]].content == nil {
		t.Error("not the readers made longest ago went")
	}
	if _, ok := a.positions[ids[0]]; !ok {
		t.Error("a reader let go of took its place with it")
	}
}

// ⌘⌫ on a writer's own page by the keys: back on the map, the focus goes
// to the writer next to them.
func TestLettingGoOfAWriterFromTheirPageHandsTheKeysOn(t *testing.T) {
	a, store, _ := keepsApp(t, 3, true)
	date := "2026-11-20T00:00:00Z"
	other := "https://other-writer.example/one"
	_, err := store.ImportFeed("other-writer", library.ParsedFeed{Title: "Other Writer", FeedURL: "https://other-writer.example/feed",
		HomeURL: "https://other-writer.example", FetchedAt: "2026-11-30T09:00:00Z",
		Articles: []library.FeedEntry{{ID: other, URL: other, Title: "Other One", PublishedAt: &date, Authors: []string{}}}}, true, nil, "Other Writer")
	must(t, err)
	lib, err := store.Mutate(library.SetFavorites{Items: []library.FavoriteTime{{ID: other, FavoritedAt: &date}}})
	must(t, err)
	a.accept(lib)
	a.Reduce = true
	tt := keepsTester(a)
	keepsZoom(t, a, tt, articles)
	must(t, tt.Click(locales.FavoritesWriterCount(keepsName, 3)))
	settle(tt)
	keepsFocus(t, a, tt, keepsTitle(1))
	tt.Key(ui.Cmd, ui.KeyBackspace)
	settle(tt)
	if a.page != (page{kind: "favorites"}) {
		t.Fatalf("⌘⌫ left the page at %v", a.page)
	}
	if got := a.favs().focused; got != "a:other-writer" {
		t.Errorf("the keys are on %q, not on the writer left", got)
	}
}
