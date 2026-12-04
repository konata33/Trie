package app

import (
	"fmt"
	"image"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"trie/internal/explore"
	"trie/internal/library"
	"trie/internal/locales"
	"trie/internal/motion"
	"trie/internal/reading"
	"trie/internal/subscription"
)

// seedFavorites keeps a spread of real articles on a copy of the library,
// which has five keeps: writers and design galleries, with and without
// pictures, eight authors in all. Times are fixed, so the order is too:
// Innei kept last.
func seedFavorites(t testing.TB, store *library.Store) {
	t.Helper()
	keep := func(id, at string) library.FavoriteTime { return library.FavoriteTime{ID: id, FavoritedAt: &at} }
	nng := "https://nngroup.com/articles/%s?utm_source=rss&utm_medium=feed&utm_campaign=rss-syndication"
	_, err := store.Mutate(library.SetFavorites{Items: []library.FavoriteTime{
		keep("https://mitchellh.com/writing/superlogical", "2026-11-09T06:00:00.000Z"),
		keep("https://thefwa.com/w/nebulofi", "2026-11-09T07:00:00.000Z"),
		keep("https://thefwa.com/w/orvae", "2026-11-09T07:10:00.000Z"),
		keep("https://smashingmagazine.com/2026/11/modern-css-might-make-your-front-end-more-complex", "2026-11-09T08:00:00.000Z"),
		keep(fmt.Sprintf(nng, "agent-harness"), "2026-11-09T09:00:00.000Z"),
		keep(fmt.Sprintf(nng, "usability-101-introduction-to-usability"), "2026-11-09T09:10:00.000Z"),
		keep("https://awwwards.com/sites/justin-jefferson", "2026-11-10T08:00:00.000Z"),
		keep("https://awwwards.com/sites/viv", "2026-11-10T08:05:00.000Z"),
		keep("https://antfu.me/posts/async-sync-in-between", "2026-11-10T09:00:00.000Z"),
		keep("https://antfu.me/posts/hello-tokyo", "2026-11-10T09:05:00.000Z"),
		keep("https://antfu.me/posts/categorize-deps", "2026-11-10T09:10:00.000Z"),
		keep("https://antfu.me/posts/ecosystem-sponsorship-forwarding", "2026-11-10T09:15:00.000Z"),
		keep("https://antfu.me/posts/pluggable-extensible-playful-devtools", "2026-11-10T09:20:00.000Z"),
		keep("https://innei.in/posts/tech/ai-native-ios-e2e-verification", "2026-11-10T10:00:00.000Z"),
		keep("https://innei.in/posts/tech/lobehub-antd-to-base-ui-stylex-migration", "2026-11-10T10:05:00.000Z"),
	}})
	if err != nil {
		t.Fatal(err)
	}
}

// newSeededApp is newTestApp on the seeded library.
func newSeededApp(t testing.TB) (*App, *library.Store) {
	t.Helper()
	a, store := newTestApp(t)
	seedFavorites(t, store)
	lib, err := store.Library()
	if err != nil {
		t.Fatal(err)
	}
	a.accept(lib)
	return a, store
}

// TestSeedFavorites writes the seeded library to SEED/library.sqlite, with
// the first screens and pictures earlier sessions kept, for screenshots:
// SEED=dir go test -run SeedFavorites.
func TestSeedFavorites(t *testing.T) {
	dir := os.Getenv("SEED")
	if dir == "" {
		t.Skip("SEED not set")
	}
	must(t, os.MkdirAll(dir, 0o755))
	copyFile(t, libraryCopy, filepath.Join(dir, "library.sqlite"))
	store, err := library.Open(filepath.Join(dir, "library.sqlite"), library.Snapshot{Version: 1, AsOf: "2026-11-09"})
	must(t, err)
	seedFavorites(t, store)
	must(t, store.Close())
}

func copyFile(t *testing.T, from, to string) {
	t.Helper()
	src, err := os.Open(from)
	must(t, err)
	defer src.Close()
	dst, err := os.Create(to)
	must(t, err)
	if _, err := io.Copy(dst, src); err != nil {
		t.Fatal(err)
	}
	must(t, dst.Close())
}

// seededFolder is the seeded library folder TestSeedFavorites writes, with
// first screens and pictures, which the screenshots run on.
const seededFolder = "/tmp/bs-favclips/seed"

// newShotApp is the app on a copy of the seeded folder, its first screens
// read by Explore, its pictures from the folder's thumbnails, offline.
func newShotApp(t *testing.T) *App { return newShotAppOn(t, seededFolder) }

// newShotAppOn is newShotApp on folder, with the Explore cache, icons and
// works it holds.
func newShotAppOn(t *testing.T, folder string) *App {
	t.Helper()
	dir := t.TempDir()
	copyFile(t, filepath.Join(folder, "library.sqlite"), filepath.Join(dir, "library.sqlite"))
	for _, name := range []string{"library.sqlite-wal", "explore-cache.json", "explore-icons.json"} {
		if _, err := os.Stat(filepath.Join(folder, name)); err == nil {
			copyFile(t, filepath.Join(folder, name), filepath.Join(dir, name))
		}
	}
	for _, sub := range []string{"explore-shots", "thumbs", "explore-works"} {
		must(t, os.MkdirAll(filepath.Join(dir, sub), 0o755))
		files, _ := os.ReadDir(filepath.Join(folder, sub))
		for _, f := range files {
			copyFile(t, filepath.Join(folder, sub, f.Name()), filepath.Join(dir, sub, f.Name()))
			info, _ := os.Stat(filepath.Join(folder, sub, f.Name()))
			os.Chtimes(filepath.Join(dir, sub, f.Name()), info.ModTime(), info.ModTime())
		}
	}
	store, err := library.Open(filepath.Join(dir, "library.sqlite"), library.Snapshot{Version: 1, AsOf: "2026-11-09"})
	must(t, err)
	t.Cleanup(func() { store.Close() })
	reader := reading.New(store, offline, reading.Worker)
	var ex *explore.Service
	subs := subscription.New(store, offline, func(home string) *string { return ex.IconFor(home) },
		func(feedURL, home string) string { return ex.NameFor(&feedURL, home) })
	ex = explore.Open("../../resources/explore", dir, store, subs, reader, nil)
	a, err := New(Options{DataDir: dir, Store: store, Reading: reader, Subscriptions: subs, Explore: ex, Sync: true})
	must(t, err)
	return a
}

// TestFavoritesLook writes 收藏 as it shows: LOOK=dir go test -run FavoritesLook.
func TestFavoritesLook(t *testing.T) {
	dir := os.Getenv("LOOK")
	if dir == "" {
		t.Skip("LOOK not set")
	}
	os.MkdirAll(dir, 0o755)
	a := newShotApp(t)
	tt := ui.NewTester(a.View, 1280, 850)
	shot := func(name string) {
		tt.Advance(2 * time.Second)
		savePNG(t, filepath.Join(dir, name+"-mygo.png"), tt.Image())
	}
	away := func() { tt.Move(1270, 840) }
	scroll := func(st *ui.ScrollState, y float32) {
		st.ScrollTo(0, y, ui.Animation{Duration: time.Nanosecond})
		tt.Frame()
	}
	settle(tt)
	must(t, tt.Click("收藏"))
	away()
	shot("fav-1-shelves")
	scroll(&a.favs().shelves, 700)
	away()
	shot("fav-2-down")
	scroll(&a.favs().shelves, 0)
	settle(tt)
	must(t, tt.Click(inneiShelf))
	away()
	shot("fav-3-author")
	tt.Key(0, ui.KeyEscape)
	settle(tt)
	must(t, tt.Click(antfuShelf))
	settle(tt)
	first := "「Pluggable, Extensible, and Playful DevTools」的收藏操作"
	m, _ := tt.Find(first)
	tt.Move(m.X+m.W/2, m.Y+m.H/2)
	tt.Advance(300 * time.Millisecond)
	must(t, tt.Click(first))
	tt.Advance(500 * time.Millisecond)
	must(t, tt.Click("取消收藏"))
	tt.Move(1270, 600)
	tt.Advance(time.Second)
	savePNG(t, filepath.Join(dir, "fav-4-letgo-mygo.png"), tt.Image())
	must(t, tt.Click("撤销"))
	tt.Advance(1200 * time.Millisecond)
	savePNG(t, filepath.Join(dir, "fav-5-undo-mygo.png"), tt.Image())
}

const (
	inneiShelf = "Innei，收藏 4 篇"
	antfuShelf = "Anthony Fu，收藏 5 篇"
	asyncID    = "https://antfu.me/posts/async-sync-in-between"
	ecoID      = "https://antfu.me/posts/ecosystem-sponsorship-forwarding"
	ecoTitle   = "Ecosystem Sponsorship Forwarding"
)

// toArticles zooms 收藏's map into the articles, where the writers are.
func toArticles(t *testing.T, a *App, tt *ui.Tester) {
	t.Helper()
	_, groups := a.kept("")
	for _, b := range mapBlocks(groups) {
		if b.key == articles {
			must(t, tt.Click(locales.FavoritesWriterCount(blockName(b), b.n)))
			settle(tt)
			return
		}
	}
	t.Fatal("the map has no articles")
}

func kept(a *App, id string) bool {
	art := a.article(id)
	return art != nil && art.Favorite
}

// 收藏: the authors, kept last first, each a picture; into an author, whose
// keeps are cards, and back; the tab remembers the author; an article
// opened from a card comes back to it, its title travelling home.
func TestFavoritesPages(t *testing.T) {
	a, _ := newSeededApp(t)
	tt := ui.NewTester(a.View, 1280, 850)
	settle(tt)
	must(t, tt.Click("收藏"))
	settle(tt)
	if a.page != (page{kind: "favorites"}) || !tt.HasText(lobeTitle) {
		t.Fatalf("the map: page %v, %q", a.page, tt.Texts())
	}
	toArticles(t, a, tt)
	if ri, _ := tt.Find(inneiShelf); ri.Y > 160 {
		t.Errorf("the author kept last does not stand first among the articles: %v", ri)
	}
	must(t, tt.Click(inneiShelf))
	tt.Advance(50 * time.Millisecond)
	if m := a.came; a.page != (page{"favorites", "innei"}) || m == nil || m.depth != motion.Deep || m.kbd {
		t.Fatalf("into Innei: page %v, crossing %+v", a.page, m)
	}
	settle(tt)
	for _, title := range []string{lobeTitle, "我的 AI Native iOS 开发验证工作流", "十月未央"} {
		if _, ok := tt.Find(title); !ok {
			t.Errorf("Innei's page has no card %q", title)
		}
	}
	tt.Key(0, ui.KeyEscape)
	settle(tt)
	if a.page != (page{kind: "favorites"}) {
		t.Fatalf("Esc: page %v", a.page)
	}
	// The tab comes back to the author shown last.
	must(t, tt.Click(inneiShelf))
	settle(tt)
	must(t, tt.Click("方向"))
	settle(tt)
	must(t, tt.Click("收藏"))
	settle(tt)
	if a.page != (page{"favorites", "innei"}) {
		t.Fatalf("back on 收藏: page %v", a.page)
	}
	// An article from a card, and back into it.
	must(t, tt.Click(lobeTitle))
	tt.Advance(50 * time.Millisecond)
	if a.page != (page{"reader", lobehub}) || a.lay == nil || len(a.flights) == 0 {
		t.Fatalf("opening: page %v, ground %v, flights %d", a.page, a.lay != nil, len(a.flights))
	}
	settle(tt)
	tt.ClickAt(460, 30) // ‹ 收藏
	tt.Advance(50 * time.Millisecond)
	if a.page != (page{"favorites", "innei"}) || a.layRow != lobehub || len(a.flights) == 0 {
		t.Fatalf("back: page %v, ground into %q, flights %d", a.page, a.layRow, len(a.flights))
	}
	tt.Advance(100 * time.Millisecond)
	if a.lay != nil && a.lay.To.W <= 0 {
		t.Error("the ground did not find its card")
	}
	settle(tt)
	if a.lay != nil || len(a.flights) != 0 || tt.FramePending() {
		t.Error("the crossing does not end")
	}
}

// Letting go asks nothing; the notice offers 撤销 (and ⌘Z), which puts the
// keeps back with the time they were kept. An author's whole shelf lifts
// their face onto the notice and back.
func TestFavoritesLetGoAndUndo(t *testing.T) {
	a, _ := newSeededApp(t)
	tt := ui.NewTester(a.View, 1280, 850)
	settle(tt)
	must(t, tt.Click("收藏"))
	settle(tt)
	toArticles(t, a, tt)
	must(t, tt.Click(antfuShelf))
	settle(tt)
	before := *a.article(ecoID).FavoritedAt
	must(t, tt.Click("「"+ecoTitle+"」的收藏操作"))
	tt.Frame()
	must(t, tt.Click("取消收藏"))
	settle(tt)
	if kept(a, ecoID) || !tt.HasText("已取消收藏「Ecosystem Sponsor…」") {
		t.Fatalf("let go: kept %v, notice %q", kept(a, ecoID), tt.Texts())
	}
	if _, ok := tt.Find(ecoTitle); ok {
		t.Error("its card is still there")
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	settle(tt)
	if !kept(a, ecoID) || *a.article(ecoID).FavoritedAt != before {
		t.Fatalf("⌘Z: kept %v at %v, was %v", kept(a, ecoID), a.article(ecoID).FavoritedAt, before)
	}
	if _, ok := tt.Find(ecoTitle); !ok {
		t.Error("its card did not come back")
	}
	// The whole shelf, from the shelves.
	tt.Key(0, ui.KeyEscape)
	settle(tt)
	must(t, tt.Click("Anthony Fu 的收藏操作"))
	tt.Frame()
	must(t, tt.Click("取消收藏全部 5 篇"))
	tt.Advance(30 * time.Millisecond)
	if !a.tripping("notice") {
		t.Error("the face does not fly onto the notice")
	}
	settle(tt)
	if kept(a, asyncID) || !tt.HasText("已取消收藏 Anthony Fu 的 5 篇") {
		t.Fatalf("the shelf: kept %v, %q", kept(a, asyncID), tt.Texts())
	}
	must(t, tt.Click("撤销"))
	tt.Advance(30 * time.Millisecond)
	settle(tt)
	if !kept(a, asyncID) {
		t.Fatal("撤销 did not put the shelf back")
	}
	if _, ok := tt.Find(antfuShelf); !ok {
		t.Error("the shelf did not come back")
	}
}

// The keys: J and K walk the cards, Enter goes into an author (the focus
// on their first keep), ⌫ lets a keep go (the focus to the next), ⌘Z puts
// it back, Esc goes back to the author, ⌘⌫ lets their shelf go. Nothing
// moves or flies.
func TestFavoritesKeyboard(t *testing.T) {
	a, _ := newSeededApp(t)
	tt := ui.NewTester(a.View, 1280, 850)
	settle(tt)
	tt.Key(ui.Cmd, ui.Key2)
	settle(tt)
	// J walks the map's blocks to the articles; Enter zooms in, the focus on
	// the first writer; J walks on: Innei's sheet, its titles, then Anthony Fu's.
	_, groups := a.kept("")
	words := mapBlocks(groups)[len(mapBlocks(groups))-1]
	label := locales.FavoritesWriterCount(blockName(words), words.n)
	for range 8 {
		if tt.Focused(label) {
			break
		}
		tt.Key(0, ui.KeyJ)
		tt.Frame()
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	tt.Frame()
	if a.favs().kind != articles || !tt.Focused(inneiShelf) {
		t.Fatalf("Enter on the articles: zoomed into %q, cursor %q", a.favs().kind, a.favs().cursor)
	}
	for range 8 {
		if tt.Focused(antfuShelf) {
			break
		}
		tt.Key(0, ui.KeyJ)
		tt.Frame()
	}
	if !tt.Focused(antfuShelf) {
		t.Fatalf("J: the focus never reached Anthony Fu (cursor %q)", a.favs().cursor)
	}
	tt.Key(0, ui.KeyEnter)
	if a.page != (page{"favorites", "antfu"}) || a.left != nil {
		t.Fatalf("Enter: page %v, a crossing %v", a.page, a.left != nil)
	}
	tt.Frame()
	tt.Frame()
	first := "Pluggable, Extensible, and Playful DevTools"
	if !tt.Focused(first) {
		t.Fatalf("the focus is not on the first keep (cursor %q)", a.favs().cursor)
	}
	tt.Key(0, ui.KeyBackspace)
	tt.Frame()
	tt.Frame()
	if kept(a, "https://antfu.me/posts/pluggable-extensible-playful-devtools") || a.tripping("notice") {
		t.Fatalf("⌫: still kept, or a face flies")
	}
	if !tt.Focused("Ecosystem Sponsorship Forwarding") {
		t.Errorf("the focus did not go on to the next keep (cursor %q)", a.favs().cursor)
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	tt.Frame()
	if !kept(a, "https://antfu.me/posts/pluggable-extensible-playful-devtools") {
		t.Fatal("⌘Z did not put it back")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	tt.Frame()
	if a.page != (page{kind: "favorites"}) || !tt.Focused(antfuShelf) {
		t.Fatalf("Esc: page %v, focus on the author %v", a.page, tt.Focused(antfuShelf))
	}
	tt.Key(ui.Cmd, ui.KeyBackspace)
	tt.Frame()
	tt.Frame()
	if kept(a, asyncID) || len(a.trips) != 0 {
		t.Fatalf("⌘⌫: the shelf is still kept, or a face flies")
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	tt.Frame()
	if !kept(a, asyncID) {
		t.Fatal("⌘Z did not put the shelf back")
	}
}

// Under less motion nothing travels or flies: the picture does not fold
// (it only fades with its page), no face flies onto the notice.
func TestFavoritesReducedMotion(t *testing.T) {
	a, _ := newSeededApp(t)
	tt := ui.NewTesterWith(a.View, 1280, 850, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	settle(tt)
	must(t, tt.Click("收藏"))
	settle(tt)
	toArticles(t, a, tt)
	must(t, tt.Click(lobeTitle)) // a title on Innei's sheet
	tt.Advance(50 * time.Millisecond)
	if a.page != (page{"reader", lobehub}) || len(a.flights) != 0 || a.lay == nil || !a.lay.Still {
		t.Fatalf("opening: page %v, flights %d, ground still %v", a.page, len(a.flights), a.lay != nil && a.lay.Still)
	}
	settle(tt)
	tt.ClickAt(460, 30)
	settle(tt)
	must(t, tt.Click("Innei 的收藏操作"))
	tt.Frame()
	must(t, tt.Click("取消收藏全部 4 篇"))
	tt.Advance(30 * time.Millisecond)
	if len(a.trips) != 0 || kept(a, lobehub) {
		t.Fatalf("let go: trips %d, kept %v", len(a.trips), kept(a, lobehub))
	}
}

// TestFavoritesFrames records 收藏's crossings frame by frame, a frame every
// 40 ms at half size, as GIFs and contact sheets:
// FAVFRAMES=dir go test -run FavoritesFrames.
func TestFavoritesFrames(t *testing.T) {
	dir := os.Getenv("FAVFRAMES")
	if dir == "" {
		t.Skip("FAVFRAMES not set")
	}
	os.MkdirAll(dir, 0o755)
	const step = 40 * time.Millisecond
	type phase struct {
		act  func(a *App, tt *ui.Tester)
		span time.Duration
	}
	click := func(s string) func(*App, *ui.Tester) {
		return func(a *App, tt *ui.Tester) { must(t, tt.Click(s)) }
	}
	at := func(x, y float32) func(*App, *ui.Tester) { return func(a *App, tt *ui.Tester) { tt.ClickAt(x, y) } }
	rest := func(tt *ui.Tester) { tt.Move(1270, 845); tt.Advance(2 * time.Second) }
	scenarios := []struct {
		name   string
		set    func(a *App, tt *ui.Tester)
		phases []phase
	}{
		{"fav-enter-back", func(a *App, tt *ui.Tester) { must(t, tt.Click("收藏")) },
			[]phase{{click(inneiShelf), 900 * time.Millisecond}, {at(285, 30), 760 * time.Millisecond}}},
		{"fav-letgo-undo", func(a *App, tt *ui.Tester) {
			must(t, tt.Click("收藏"))
			rest(tt)
			tt.Scroll(700, 500, 0, 760)
			rest(tt)
			must(t, tt.Click("Anthony Fu 的收藏操作"))
			tt.Advance(time.Second)
		}, []phase{{func(a *App, tt *ui.Tester) { must(t, tt.Click("取消收藏全部 5 篇")) }, 1100 * time.Millisecond},
			{click("撤销"), 1100 * time.Millisecond}}},
	}
	for _, s := range scenarios {
		if only := os.Getenv("ONLY"); only != "" && !strings.Contains(s.name, only) {
			continue
		}
		a := newShotApp(t)
		tt := ui.NewTester(a.View, 1280, 850)
		tt.SetScale(0.5)
		settle(tt)
		s.set(a, tt)
		rest(tt)
		var frames []*image.RGBA
		for _, ph := range s.phases {
			ph.act(a, tt)
			t0 := tt.Now()
			for d := time.Duration(0); d <= ph.span; d += step {
				tt.Advance(d - tt.Now().Sub(t0))
				frames = append(frames, tt.Image())
			}
			tt.Advance(time.Second)
			frames = append(frames, tt.Image())
		}
		writeSheet(t, filepath.Join(dir, s.name+".png"), frames)
		writeGIF(t, filepath.Join(dir, s.name+".gif"), frames, step)
	}
}

// Searching: 收藏 lists the keeps it finds as cards, with whose they are
// and how many. With nothing kept, it shows its pictogram, a short title
// and one line.
func TestFavoritesSearchAndEmpty(t *testing.T) {
	a, store := newSeededApp(t)
	tt := ui.NewTester(a.View, 1280, 850)
	settle(tt)
	tt.Key(ui.Cmd, ui.Key2)
	tt.Key(ui.Cmd, ui.KeyF)
	settle(tt)
	tt.Type("tokyo")
	settle(tt)
	if !tt.HasText("匹配 1 篇") || !tt.HasText("Hello Tokyo!") || !tt.HasText("Anthony Fu") || tt.HasText(lobeTitle) {
		t.Errorf("searching 收藏: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	settle(tt)
	// Nothing kept.
	lib, err := store.Library()
	must(t, err)
	off := library.SetFavorites{}
	for _, art := range lib.Articles {
		if art.Favorite {
			off.Items = append(off.Items, library.FavoriteTime{ID: art.ID})
		}
	}
	_, err = store.Mutate(off)
	must(t, err)
	lib, err = store.Library()
	must(t, err)
	a.accept(lib)
	settle(tt)
	tt.Key(ui.Cmd, ui.Key2)
	settle(tt)
	if !tt.HasText("收藏过的，都会放在这里") {
		t.Errorf("收藏 empty: %q", tt.Texts())
	}
}
