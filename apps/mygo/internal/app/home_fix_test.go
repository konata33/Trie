package app

import (
	"fmt"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"trie/internal/explore"
	"trie/internal/library"
	"trie/internal/locales"
	"trie/internal/reading"
)

// A writer of articles an hour apart, newest first, in a library of their
// own, opened in the smallest window.
const (
	keepsHost   = "https://keeps-writer.example"
	keepsWriter = "keeps-writer"
	keepsName   = "Keeps Writer"
)

// keepsApp is the app on a library of the writer's n articles, all kept
// when kept is set.
func keepsApp(t *testing.T, n int, kept bool) (*App, *library.Store, []string) {
	t.Helper()
	dir := t.TempDir()
	store, err := library.Open(filepath.Join(dir, "keeps.sqlite"), library.Snapshot{Version: 1, AsOf: "2026-11-30"})
	must(t, err)
	t.Cleanup(func() { store.Close() })
	feed := library.ParsedFeed{Title: keepsName, FeedURL: keepsHost + "/feed", HomeURL: keepsHost, FetchedAt: "2026-11-30T09:00:00Z"}
	var ids []string
	up := library.SetFavorites{}
	for i := range n {
		id := fmt.Sprintf("%s/post-%03d", keepsHost, i)
		date := time.Date(2026, 11, 25, 0, 0, 0, 0, time.UTC).Add(-time.Duration(i) * time.Hour).Format(time.RFC3339)
		feed.Articles = append(feed.Articles, library.FeedEntry{ID: id, URL: id, Title: keepsTitle(i), PublishedAt: &date, Authors: []string{}})
		ids = append(ids, id)
		up.Items = append(up.Items, library.FavoriteTime{ID: id, FavoritedAt: &date})
	}
	_, err = store.ImportFeed(keepsWriter, feed, true, nil, keepsName)
	must(t, err)
	if kept {
		_, err = store.Mutate(up)
		must(t, err)
	}
	a, err := New(Options{DataDir: dir, Store: store, Sync: true, Reading: reading.New(store, offline, reading.Worker),
		Thumbs: func(string, int) (*ui.Bitmap, error) { return nil, errOffline }})
	must(t, err)
	return a, store, ids
}

func keepsTitle(i int) string { return fmt.Sprintf("Keeps Article %03d", i) }

func keepsTester(a *App) *ui.Tester {
	tt := ui.NewTester(a.View, 1100, 700)
	tt.SetScale(.25)
	settle(tt)
	return tt
}

// keepsZoom zooms 收藏's map into block key.
func keepsZoom(t *testing.T, a *App, tt *ui.Tester, key string) {
	t.Helper()
	tt.Key(ui.Cmd, ui.Key2)
	settle(tt)
	_, gs := a.kept("")
	blocks := mapBlocks(gs)
	i := slices.IndexFunc(blocks, func(b mapBlock) bool { return b.key == key })
	if i < 0 {
		t.Fatalf("no block %s in %v", key, blocks)
	}
	label := locales.FavoritesWorkCount(blockName(blocks[i]), blocks[i].n)
	if key == articles {
		label = locales.FavoritesWriterCount(blockName(blocks[i]), blocks[i].n)
	}
	must(t, tt.Click(label))
	settle(tt)
	if a.favs().kind != key {
		t.Fatalf("not zoomed into %s: %q", key, a.favs().kind)
	}
}

// keepsAuthor opens the writer's page, as their sidebar row does.
func keepsAuthor(t *testing.T, a *App, tt *ui.Tester) {
	t.Helper()
	a.Press("author:" + keepsWriter)
	settle(tt)
	if a.page != (page{"author", keepsWriter}) {
		t.Fatalf("not on the author's page: %v", a.page)
	}
}

// keepsFocus walks the keys to the card or entry titled title.
func keepsFocus(t *testing.T, a *App, tt *ui.Tester, title string) {
	t.Helper()
	for range 6 {
		if tt.Focused(title) {
			return
		}
		tt.Key(0, ui.KeyJ)
		tt.Frame()
	}
	t.Fatalf("the keys never came to %q (favourites' focus %q)", title, a.favs().focused)
}

// S on an author's page keeps or lets go of the entry whose favourite shows:
// none with neither the pointer nor the keyboard on one, else the entry the
// pointer is on, again while it stays there.
func TestAuthorSKeepsTheEntryUnderThePointer(t *testing.T) {
	a, _, ids := keepsApp(t, 3, true)
	tt := keepsTester(a)
	keepsAuthor(t, a, tt)
	tt.Key(0, ui.KeyS)
	settle(tt)
	for i, id := range ids {
		if !a.libArticle(id).Favorite {
			t.Fatalf("S on no entry let go of article %d", i)
		}
	}
	r, ok := tt.Find(keepsTitle(1))
	if !ok {
		t.Fatal("no second entry on screen")
	}
	tt.Move(r.X+r.W/2, r.Y+r.H/2)
	settle(tt)
	tt.Key(0, ui.KeyS)
	settle(tt)
	if first, second := a.libArticle(ids[0]).Favorite, a.libArticle(ids[1]).Favorite; !first || second {
		t.Fatalf("S over the second entry: the first kept %t, the second kept %t", first, second)
	}
	tt.Key(0, ui.KeyS)
	settle(tt)
	if !a.libArticle(ids[1]).Favorite {
		t.Error("S again, the pointer still on the second entry, did not keep it again")
	}
}

// On the page of someone not subscribed to, a post the library does not
// keep has no favourite: S says nothing.
func TestAuthorSOnAPostNotInTheLibrarySaysNothing(t *testing.T) {
	a, _, _ := keepsApp(t, 0, false)
	a.ex.entries = []explore.Entry{{ID: "unopened", Name: "Unopened Writer", HomeURL: "https://unopened.example", Host: "unopened.example",
		Posts: []explore.Post{{URL: "https://unopened.example/new", Title: "Unopened story"}}}}
	a.ex.loaded = true
	a.page = page{"author", "explore:unopened"}
	tt := keepsTester(a)
	tt.Key(0, ui.KeyJ)
	tt.Frame()
	if !tt.Focused("Unopened story") {
		t.Fatal("the keys did not come to the post")
	}
	tt.Key(0, ui.KeyS)
	settle(tt)
	if a.errText != "" {
		t.Errorf("S on a post not in the library: %q", a.errText)
	}
}

// An author's page's search finds an article by its address.
func TestAuthorSearchFindsAnArticleByItsAddress(t *testing.T) {
	a, _, ids := keepsApp(t, 2, false)
	tt := keepsTester(a)
	keepsAuthor(t, a, tt)
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Frame()
	tt.Type(ids[1])
	settle(tt)
	l := a.list(keepsWriter)
	if got := a.shown(a.writer(keepsWriter), l.query); len(got) != 1 || got[0].ID != ids[1] {
		t.Errorf("searching %q: %d articles", l.query, len(got))
	}
}

// In the smallest window the time rail's names stand over the entries'
// favourites: a click there keeps the entry, the rail taking the pointer
// along its ticks alone.
func TestTimeRailLeavesTheFavouriteToItsEntry(t *testing.T) {
	a, _, ids := keepsApp(t, 3, false)
	a.page = page{"author", keepsWriter}
	tt := keepsTester(a)
	r := a.list(keepsWriter).rows[ids[1]]
	tt.Move(r.X+r.W-20, r.Y+30)
	settle(tt)
	tt.ClickAt(r.X+r.W-24, r.Y+38) // the favourite, at the end of the date's line
	settle(tt)
	if !a.libArticle(ids[1]).Favorite {
		t.Error("the favourite under the rail did not keep its entry")
	}
}

// Held, the time rail scrubs wherever the pointer goes, off its ticks too.
func TestTimeRailScrubsOffItsTicks(t *testing.T) {
	a, _, _ := keepsApp(t, 40, false)
	a.page = page{"author", keepsWriter}
	a.Reduce = true
	tt := keepsTester(a)
	l := a.list(keepsWriter)
	l.scroll.Y = 1200 // the head gone: the first tick stands at railTop, the rest railGap… apart
	settle(tt)
	x := a.area.X + a.area.W - railRight - 6
	tt.Move(x, railTop+50)
	tt.Press(x, railTop+50)
	tt.Frame()
	if !l.held {
		t.Fatal("a press on the ticks did not take the rail")
	}
	at := l.scroll.Y
	tt.Move(x-240, railTop+150)
	tt.Frame()
	if !l.held || l.scroll.Y < at+500 {
		t.Errorf("dragged off the ticks, the rail let go (held %t) or stopped scrubbing: %.0f from %.0f", l.held, l.scroll.Y, at)
	}
	tt.Release(x-240, railTop+150)
	tt.Frame()
	if l.held {
		t.Error("let go, the rail is still held")
	}
}

// ⌘⌫ on one of a writer's keeps lets go of all of theirs, and only theirs.
func TestFavoritesCmdBackspaceOnAKeepLetsGoOfItsWriter(t *testing.T) {
	a, store, ids := keepsApp(t, 3, true)
	date := "2026-11-20T00:00:00Z"
	other := "https://other-writer.example/one"
	_, err := store.ImportFeed("other-writer", library.ParsedFeed{Title: "Other Writer", FeedURL: "https://other-writer.example/feed",
		HomeURL: "https://other-writer.example", FetchedAt: "2026-11-30T09:00:00Z",
		Articles: []library.FeedEntry{{ID: other, URL: other, Title: "Other One", PublishedAt: &date, Authors: []string{}}}}, true, nil, "Other Writer")
	must(t, err)
	lib, err := store.Mutate(library.SetFavorites{Items: []library.FavoriteTime{{ID: other, FavoritedAt: &date}}})
	must(t, err)
	a.accept(lib)
	tt := keepsTester(a)
	keepsZoom(t, a, tt, articles)
	keepsFocus(t, a, tt, keepsTitle(0))
	tt.Key(ui.Cmd, ui.KeyBackspace)
	settle(tt)
	for i, id := range ids {
		if a.libArticle(id).Favorite {
			t.Errorf("⌘⌫ on the writer's keep left their article %d kept", i)
		}
	}
	if !a.libArticle(other).Favorite {
		t.Error("⌘⌫ let go of another writer's keep")
	}
}

// Letting go of a writer's last keep on their own page shows the map;
// 撤销 opens their page again.
func TestFavoritesUndoOpensTheWritersPageAgain(t *testing.T) {
	a, _, ids := keepsApp(t, 1, true)
	tt := keepsTester(a)
	keepsZoom(t, a, tt, articles)
	must(t, tt.Click(locales.FavoritesWriterCount(keepsName, 1)))
	settle(tt)
	if a.page != (page{"favorites", keepsWriter}) {
		t.Fatalf("not on the writer's page: %v", a.page)
	}
	keepsFocus(t, a, tt, keepsTitle(0))
	tt.Key(0, ui.KeyBackspace)
	settle(tt)
	if a.libArticle(ids[0]).Favorite || a.toast.undo == nil || a.page != (page{kind: "favorites"}) {
		t.Fatalf("letting go of the last keep: kept %t, page %v", a.libArticle(ids[0]).Favorite, a.page)
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	settle(tt)
	if !a.libArticle(ids[0]).Favorite || a.page != (page{"favorites", keepsWriter}) {
		t.Errorf("撤销: kept %t, page %v", a.libArticle(ids[0]).Favorite, a.page)
	}
	if a.favs().kind != articles {
		t.Errorf("going back from the writer comes to %q, not the articles zoomed into", a.favs().kind)
	}
}

// A keep chosen for a new direction and let go of is chosen no more: 撤销
// chooses it again; kept again any other way, it comes back unchosen.
func TestFavoritesLetGoUnpicksForANewDirection(t *testing.T) {
	a, _, ids := keepsApp(t, 3, true)
	tt := keepsTester(a)
	keepsZoom(t, a, tt, articles)
	must(t, tt.ClickWith(ui.Cmd, keepsTitle(0)))
	settle(tt)
	if len(a.pickedRefs()) != 1 {
		t.Fatal("⌘ and a click did not choose the keep")
	}
	keepsFocus(t, a, tt, keepsTitle(0))
	tt.Key(0, ui.KeyBackspace)
	settle(tt)
	if a.libArticle(ids[0]).Favorite || len(a.favs().picked) != 0 {
		t.Fatalf("let go of: kept %t, chosen %v", a.libArticle(ids[0]).Favorite, a.favs().picked)
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	settle(tt)
	if !a.libArticle(ids[0]).Favorite || len(a.pickedRefs()) != 1 {
		t.Fatalf("撤销: kept %t, chosen %v", a.libArticle(ids[0]).Favorite, a.favs().picked)
	}
	// Let go of and kept again on the writer's page, by S.
	keepsAuthor(t, a, tt)
	r, ok := tt.Find(keepsTitle(0))
	if !ok {
		t.Fatal("no first entry on screen")
	}
	tt.Move(r.X+r.W/2, r.Y+r.H/2)
	settle(tt)
	tt.Key(0, ui.KeyS)
	settle(tt)
	tt.Key(0, ui.KeyS)
	settle(tt)
	if !a.libArticle(ids[0]).Favorite {
		t.Fatal("S twice did not keep the entry again")
	}
	tt.Key(ui.Cmd, ui.Key2)
	settle(tt)
	if refs := a.pickedRefs(); len(refs) > 0 {
		t.Errorf("kept again, the keep came back chosen: %v", refs)
	}
}

// Back from an article by the keys, the focus comes back to what opened it:
// its entry on an author's page, its card in 收藏.
func TestBackFromAnArticleByTheKeysFocusesWhatOpenedIt(t *testing.T) {
	for _, kind := range []string{"author", "favorites"} {
		t.Run(kind, func(t *testing.T) {
			a, _, ids := keepsApp(t, 3, true)
			tt := keepsTester(a)
			if kind == "author" {
				keepsAuthor(t, a, tt)
			} else {
				keepsZoom(t, a, tt, articles)
			}
			keepsFocus(t, a, tt, keepsTitle(1))
			tt.Key(0, ui.KeyEnter)
			settle(tt)
			if a.page != (page{"reader", ids[1]}) {
				t.Fatalf("Enter did not open the article: %v", a.page)
			}
			tt.Key(0, ui.KeyEscape)
			settle(tt)
			if a.page.kind != kind || !tt.Focused(keepsTitle(1)) {
				t.Errorf("Esc came back to %v, the focus on what opened the article %t", a.page, tt.Focused(keepsTitle(1)))
			}
		})
	}
}

// Clearing a search that narrowed the strip beside a block zoomed into
// brings that block into the lengthened strip.
func TestFavoritesStripShowsTheBlockAfterTheSearch(t *testing.T) {
	a, _, _ := keepsApp(t, 0, false)
	lib := a.lib
	for i := range 36 {
		id := fmt.Sprintf("gallery-%02d", i)
		host := id + ".example"
		home := "https://" + host
		name := fmt.Sprintf("Gallery %02d", i)
		title := name + " work"
		if i == 0 || i == 35 {
			title += " special"
		}
		date := time.Date(2026, 11, 28, 0, 0, 0, 0, time.UTC).Add(-time.Duration(i) * time.Hour).Format(time.RFC3339)
		src := library.SourceSnapshot{ID: id, HomeURL: home, Host: host, Title: name}
		item := library.ArticleSnapshot{ID: home + "/work", URL: home + "/work", Title: title, SourceID: id}
		lib.Sources = append(lib.Sources, library.Source{SourceSnapshot: src, DisplayName: name})
		lib.Articles = append(lib.Articles, library.Article{ArticleSnapshot: item, Favorite: true, FavoritedAt: &date})
		a.ex.entries = append(a.ex.entries, explore.Entry{ID: id, HomeURL: home, Host: host, Name: name, Kind: "site", Works: []explore.Post{{Title: title, URL: item.URL}}})
	}
	a.ex.loaded = true
	a.ex.derive()
	a.accept(lib)
	a.page = page{kind: "favorites"}
	fs := a.favs()
	fs.query = "special"
	tt := keepsTester(a)
	must(t, tt.Click(locales.FavoritesWorkCount("Gallery 35", 1)))
	settle(tt)
	if fs.kind != "gallery-35" || fs.rail.MaxY != 0 {
		t.Fatalf("zoomed into %q, the strip scrolling %.0f", fs.kind, fs.rail.MaxY)
	}
	tt.Key(0, ui.KeyEscape)
	settle(tt)
	if fs.query != "" || fs.kind != "gallery-35" {
		t.Fatalf("Esc: search %q, zoomed into %q", fs.query, fs.kind)
	}
	_, gs := a.kept("")
	blocks := mapBlocks(gs)
	h := float32(700 - 52 - 32 - 32)
	rects, _ := railRects(blocks, h)
	r := rects[slices.IndexFunc(blocks, func(b mapBlock) bool { return b.key == fs.kind })]
	if r.Y < fs.rail.Y || r.Y+r.H > fs.rail.Y+h {
		t.Errorf("the block zoomed into stands at %.0f–%.0f, the strip shows %.0f–%.0f", r.Y, r.Y+r.H, fs.rail.Y, fs.rail.Y+h)
	}
}

// The scrollbar's needle, dragged, keeps dragging flung off the scale.
func TestRulerKeepsDraggingOffTheScale(t *testing.T) {
	a := &App{area: ui.Rect{W: 400, H: 700}}
	s := &ui.ScrollState{}
	a.scrolling = s
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Scroll(c.Key("page")).Fill().TrackScroll(s).Scrollbars(false).Children(func() {
			ui.Box(c).Width(400).Height(1800)
		})
		a.scrollbar(c)
	}, 400, 700)
	tt.SetScale(.25)
	tt.Frame()
	s.Y = s.MaxY / 2
	settle(tt)
	if s.MaxY == 0 {
		t.Fatal("the page does not scroll")
	}
	y := float32(rulerTop + (700-rulerTop-rulerBottom)/2)
	tt.Move(395, y)
	tt.Press(395, y)
	if !a.ruler.held {
		t.Fatal("the press did not take the needle")
	}
	before := s.Y
	tt.Move(300, y+130)
	tt.Frame()
	if !a.ruler.held || s.Y < before+100 {
		t.Errorf("flung off the scale the drag stopped: at %.0f from %.0f", s.Y, before)
	}
	tt.Release(300, y+130)
	tt.Frame()
	if a.ruler.held {
		t.Error("let go, the needle is still held")
	}
}

// Letting go of a writer from the sidebar while an article of theirs is open leaves the article open; going back goes
// to them as someone not subscribed to.
func TestUnfollowingLeavesTheOpenArticle(t *testing.T) {
	a, _, ids := keepsApp(t, 3, false)
	a.Reduce = true
	tt := keepsTester(a)
	must(t, tt.Click(keepsName))
	settle(tt)
	tt.Key(0, ui.KeyJ)
	tt.Key(0, ui.KeyEnter)
	settle(tt)
	if a.page != (page{"reader", ids[0]}) {
		t.Fatalf("not reading: %v", a.page)
	}
	r, ok := tt.Find(keepsName)
	if !ok {
		t.Fatal("no sidebar row")
	}
	tt.Move(r.X+r.W/2, r.Y+r.H/2)
	settle(tt)
	must(t, tt.Click(locales.SidebarWriterActions(keepsName)))
	tt.Frame()
	must(t, tt.Click(locales.CommonUnfollow()))
	settle(tt)
	if a.page != (page{"reader", ids[0]}) {
		t.Fatalf("the article gave way to %v", a.page)
	}
	if back := a.from[len(a.from)-1]; back != (page{"author", "explore:" + keepsWriter}) {
		t.Errorf("going back goes to %v", back)
	}
}

// Its notice gone, ⌘Z undoes nothing.
func TestUndoGoesWithItsNotice(t *testing.T) {
	a, _, ids := keepsApp(t, 3, true)
	tt := keepsTester(a)
	keepsZoom(t, a, tt, articles)
	keepsFocus(t, a, tt, keepsTitle(0))
	tt.Key(0, ui.KeyBackspace)
	settle(tt)
	if a.libArticle(ids[0]).Favorite || a.toast.undo == nil {
		t.Fatal("not let go of, or no undo")
	}
	must(t, tt.Click(locales.NoticeClose()))
	settle(tt)
	tt.Key(ui.Cmd, ui.KeyZ)
	settle(tt)
	if a.libArticle(ids[0]).Favorite {
		t.Error("undone after its notice closed")
	}
}

// On the home page S changes a favourite only on the piece the cursor is on: the columns show none.
func TestHomeSOffTheColumnsChangesNothing(t *testing.T) {
	a, _, ids := keepsApp(t, 3, false)
	tt := keepsTester(a)
	tt.Key(0, ui.KeyS)
	settle(tt)
	for _, id := range ids {
		if a.libArticle(id).Favorite {
			t.Fatalf("%s kept with no cursor on it", id)
		}
	}
}

// A piece several feeds list stands for the first of them followed, so that a followed writer has one column.
func TestHomeGivesASharedPieceToItsFollowedWriter(t *testing.T) {
	a, _, _ := keepsApp(t, 2, false)
	lib := a.lib
	lib.Sources = append(lib.Sources, library.Source{SourceSnapshot: library.SourceSnapshot{ID: "gone", HomeURL: "https://gone.example", Host: "gone.example"},
		DisplayName: "Gone"})
	lib.Articles[0].SourceID, lib.Articles[0].SourceIDs = "gone", []string{"gone", keepsWriter}
	a.accept(lib)
	if got := a.followsOf(a.homeItems("")); len(got) != 1 {
		t.Fatalf("%d columns for one followed writer", len(got))
	}
}

// Letting go of a writer on their own page stays there, as someone not subscribed to: the pill where the menu was, the
// page read as far down as it was.
func TestUnfollowingOnTheirPageStaysThere(t *testing.T) {
	a, _, _ := keepsApp(t, 40, false)
	tt := keepsTester(a)
	keepsAuthor(t, a, tt)
	a.list(keepsWriter).scroll.Y = 300
	a.unsubscribe(a.source(keepsWriter))
	settle(tt)
	if a.page != (page{"author", "explore:" + keepsWriter}) {
		t.Fatalf("on %v", a.page)
	}
	if y := a.list(a.page.id).scroll.Y; y < 299 {
		t.Errorf("read down to %v, want 300", y)
	}
	if _, ok := tt.Find("订阅 " + keepsName); !ok {
		t.Error("no pill to subscribe again")
	}
}

// The time rail of an author of more articles than the view holds 3 apart has them closer: the last is still on it.
func TestTimeRailHoldsManyArticles(t *testing.T) {
	a, _, ids := keepsApp(t, 240, false)
	a.Reduce = true
	tt := keepsTester(a)
	keepsAuthor(t, a, tt)
	l := a.list(keepsWriter)
	l.scroll.Y = 200
	settle(tt)
	tt.ClickAt(1074, 697-48+2) // the rail's foot: 48 over the window's
	settle(tt)
	if l.scroll.Y < l.scroll.MaxY-1 {
		t.Errorf("the rail's last tick reached %.0f of %.0f, the last article at %.0f", l.scroll.Y, l.scroll.MaxY, l.rows[ids[len(ids)-1]].Y)
	}
}
