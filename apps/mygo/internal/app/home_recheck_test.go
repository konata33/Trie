package app

import (
	"context"
	"image"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"trie/internal/explore"
	"trie/internal/fetch"
	"trie/internal/library"
	"trie/internal/locales"
	"trie/internal/web"
)

// halfRead leaves article id read halfway at when, as the library keeps it, so that 接着读 shows it.
func halfRead(t *testing.T, a *App, store *library.Store, id string, when time.Time) {
	t.Helper()
	at := web.ISOTime(when.UnixMilli())
	must(t, store.SaveReadingPositionAt(library.ReadingPositionInput{ArticleID: id, ContentVersion: "v1", Progress: 0.5}, at))
	lib, err := store.Library()
	must(t, err)
	a.accept(lib)
}

// On 首页 S keeps the piece the focus is on: nothing once the focus has gone on to another control, the piece again
// with the focus back on its column.
func TestHomeSKeepsOnlyWithTheFocusOnAColumn(t *testing.T) {
	a, _, ids := keepsApp(t, 1, false)
	tt := keepsTester(a)
	tt.Key(0, ui.KeyJ)
	tt.Frame()
	if !a.homeSt().onRow {
		t.Fatal("J did not come to the column")
	}
	for i := 0; i < 20 && a.homeSt().onRow; i++ {
		tt.Key(0, ui.KeyTab)
		tt.Frame()
	}
	if a.homeSt().onRow {
		t.Fatal("Tab never left the column")
	}
	tt.Key(0, ui.KeyS)
	settle(tt)
	if a.libArticle(ids[0]).Favorite {
		t.Fatal("S with the focus off the column kept the column's piece")
	}
	tt.Key(0, ui.KeyJ)
	tt.Frame()
	tt.Key(0, ui.KeyS)
	settle(tt)
	if !a.libArticle(ids[0]).Favorite {
		t.Error("S with the focus back on the column kept nothing")
	}
}

// J on 首页 goes to the people followed, past 接着读 showing the same piece. Back by the keys from the piece opened in
// 接着读, the focus comes back to 接着读; J then goes on to the column.
func TestHomeJGoesToTheColumnPastResume(t *testing.T) {
	a, store, ids := keepsApp(t, 1, false)
	a.Reduce = true
	halfRead(t, a, store, ids[0], time.Now().Add(-time.Hour))
	tt := keepsTester(a)
	resume := locales.HomeResume(keepsTitle(0), 50)
	if _, ok := tt.Find(resume); !ok {
		t.Fatalf("no 接着读 %q", resume)
	}
	tt.Key(0, ui.KeyJ)
	tt.Frame()
	if !a.homeSt().onRow {
		t.Fatal("J came to 接着读, not to the column")
	}
	must(t, tt.Click(resume))
	settle(tt)
	if a.page != (page{"reader", ids[0]}) {
		t.Fatalf("接着读 opened %v", a.page)
	}
	// Without a body kept, the reader opens at the top and says so; read on to halfway again.
	halfRead(t, a, store, ids[0], time.Now())
	tt.Key(0, ui.KeyEscape)
	settle(tt)
	if a.page.kind != "home" || !tt.Focused(resume) {
		t.Fatalf("Esc came back to %v, the focus on 接着读 %t", a.page, tt.Focused(resume))
	}
	tt.Key(0, ui.KeyJ)
	tt.Frame()
	if !a.homeSt().onRow {
		t.Error("J from 接着读 stayed there")
	}
}

// 流行's lead stands on the picture of the post ranked, not on the writer's latest post's: with none of its own, it
// stands in type alone, though the writer's newer post has one.
func TestHomeLeadShowsTheRankedPostsOwnPicture(t *testing.T) {
	a, _, _ := keepsApp(t, 0, false)
	const newest, top = "https://rank-writer.example/newest", "https://rank-writer.example/top"
	dir := t.TempDir()
	must(t, os.WriteFile(filepath.Join(dir, "catalog.json"), []byte(`[{"id":"rank-writer","kind":"blog","homeURL":"https://rank-writer.example",`+
		`"feedURL":"https://rank-writer.example/feed"}]`), 0o600))
	must(t, os.WriteFile(filepath.Join(dir, "seed.json"), []byte(`{"https://rank-writer.example/feed":{"posts":[{"url":"`+newest+`"},{"url":"`+top+`"}],`+
		`"pictures":{"`+newest+`":["`+newest+`.png"]}}}`), 0o600))
	svc := explore.New(explore.Options{Resources: dir, Cache: filepath.Join(dir, "cache.json"),
		Fetch: func(_ context.Context, url string, _ func(string) bool, _ int) (*fetch.Response, error) {
			return &fetch.Response{URL: url, Status: 200, Type: "image/png", Body: pngWide(t, 700)}, nil
		}})
	t.Cleanup(svc.Stop)
	a.opt.Explore = svc
	a.ex.entries = []explore.Entry{{ID: "rank-writer", Name: "Rank Writer", Kind: "blog", Posts: []explore.Post{
		{URL: newest, Title: "Newest", From: "Hacker News", Rank: 4},
		{URL: top, Title: "Ranked title", From: "Hacker News", Rank: 0},
	}}}
	a.ex.loaded, a.ex.listedAt = true, time.Now()
	tt := keepsTester(a)
	r, ok := tt.Find("Ranked title")
	if !ok {
		t.Fatal("no lead")
	}
	if r.H > 120 {
		t.Errorf("the lead, whose post has no picture, keeps room for one: %.0f high", r.H)
	}
}

// On a writer's own page under a search, letting go takes the whole shelf as it does without one: ⌘⌫ all they keep,
// ⌫ their last keep. The map shows; 撤销 opens their page again (the notice's: ⌘Z is the search field's own, which
// has the focus once nothing is left to hand it to).
func TestFavoritesLettingGoUnderASearchTakesTheWholeShelf(t *testing.T) {
	for _, n := range []int{1, 3} {
		t.Run(strconv.Itoa(n), func(t *testing.T) {
			a, _, ids := keepsApp(t, n, true)
			a.Reduce = true
			tt := keepsTester(a)
			keepsZoom(t, a, tt, articles)
			must(t, tt.Click(locales.FavoritesWriterCount(keepsName, n)))
			settle(tt)
			tt.Key(ui.Cmd, ui.KeyF)
			tt.Frame()
			tt.Type(keepsTitle(0))
			settle(tt)
			tt.Key(0, ui.KeyTab)
			tt.Frame()
			keepsFocus(t, a, tt, keepsTitle(0))
			if n == 1 {
				tt.Key(0, ui.KeyBackspace)
			} else {
				tt.Key(ui.Cmd, ui.KeyBackspace)
			}
			settle(tt)
			for i, id := range ids {
				if a.libArticle(id).Favorite {
					t.Errorf("article %d still kept", i)
				}
			}
			if a.page != (page{kind: "favorites"}) {
				t.Errorf("stayed on %v", a.page)
			}
			must(t, tt.Click(locales.CommonUndo()))
			settle(tt)
			if a.page != (page{"favorites", keepsWriter}) {
				t.Errorf("撤销 came to %v", a.page)
			}
		})
	}
}

// 撤销 after letting go of a writer's whole shelf on their own page opens it again where it was left: as far down, and
// by the keys (⌘Z) with them on the card they were on; let go of from the writer's menu, on their first keep.
func TestFavoritesUndoOpensTheWritersPageWhereItWasLeft(t *testing.T) {
	for _, how := range []string{"keys", "pointer", "menu"} {
		t.Run(how, func(t *testing.T) {
			a, _, _ := keepsApp(t, 12, true)
			a.Reduce = true
			tt := keepsTester(a)
			keepsZoom(t, a, tt, articles)
			must(t, tt.Click(locales.FavoritesWriterCount(keepsName, 12)))
			settle(tt)
			card := keepsTitle(0)
			if how != "menu" {
				card = keepsTitle(9)
				for i := 0; i < 14 && !tt.Focused(card); i++ {
					tt.Key(0, ui.KeyJ)
					tt.Frame()
				}
				if !tt.Focused(card) || a.favs().keeps.Y < 500 {
					t.Fatalf("the keys came to %q, %.0f down", a.favs().focused, a.favs().keeps.Y)
				}
			}
			y := a.favs().keeps.Y
			if how == "menu" {
				must(t, tt.Click(locales.FavoritesWriterActions(keepsName)))
				tt.Frame()
				must(t, tt.Click(locales.FavoritesRemoveAll(12)))
			} else {
				tt.Key(ui.Cmd, ui.KeyBackspace)
			}
			settle(tt)
			if a.page != (page{kind: "favorites"}) || a.toast.undo == nil {
				t.Fatalf("letting go left %v, 撤销 offered %t", a.page, a.toast.undo != nil)
			}
			if how == "pointer" {
				must(t, tt.Click(locales.CommonUndo()))
			} else {
				tt.Key(ui.Cmd, ui.KeyZ)
			}
			settle(tt)
			if a.page != (page{"favorites", keepsWriter}) {
				t.Fatalf("撤销 came to %v", a.page)
			}
			if got := a.favs().keeps.Y; got < y-1 || got > y+1 {
				t.Errorf("opened again %.0f down, left %.0f down", got, y)
			}
			if how != "pointer" && !tt.Focused(card) {
				t.Errorf("the keys are on %q, not on %q", a.favs().focused, card)
			}
		})
	}
}

// A picture none could be had of is asked for again on the next page that shows it, not again on the same one.
func TestFavoritesMissedPictureIsAskedAgainOnTheNextPage(t *testing.T) {
	a, _, _ := keepsApp(t, 0, false)
	tt := keepsTester(a)
	asked := 0
	load := func() image.Image {
		if asked++; asked == 1 {
			return nil
		}
		return image.NewNRGBA(image.Rect(0, 0, 4, 4))
	}
	key := "keep:https://missing.example/post"
	a.favPicture(key, load)
	settle(tt)
	a.favPicture(key, load)
	settle(tt)
	if p := a.favs().pics[key]; asked != 1 || !p.done || p.bmp != nil {
		t.Fatalf("on the same page: asked %d times", asked)
	}
	tt.Key(ui.Cmd, ui.Key2)
	settle(tt)
	a.favPicture(key, load)
	settle(tt)
	if p := a.favs().pics[key]; asked != 2 || p.bmp == nil {
		t.Errorf("on the next page: asked %d times, came %t", asked, p.bmp != nil)
	}
}

// A writer's page at rest asks for no frames: the pictures far from the view, not asked for yet, do not breathe.
func TestFavoritesWritersPageRestsWithPicturesFarOff(t *testing.T) {
	a, _, ids := keepsApp(t, 28, true)
	for _, id := range ids {
		a.libArticle(id).Preview = &library.ArticlePreview{HasImage: true}
	}
	a.page = page{"favorites", keepsWriter}
	tt := keepsTester(a)
	tt.Advance(3 * time.Second)
	far := 0
	for _, id := range ids {
		if a.favs().pics["keep:"+id] == nil {
			far++
		}
	}
	if far == 0 {
		t.Fatal("every picture is near the view")
	}
	if tt.FramePending() {
		t.Errorf("at rest the page asks for frames, %d pictures far off", far)
	}
}

// A writer whose feed fails tells assistive technology since when and why first, then their latest.
func TestSidebarSaysTheFailureBeforeTheLatest(t *testing.T) {
	a, _, _ := keepsApp(t, 1, false)
	au := a.writer(keepsWriter)
	failure, read := "address", time.Now().Add(-72*time.Hour).UTC().Format(time.RFC3339)
	au.src.LastError, au.src.LastFetchedAt = &failure, &read
	tt := keepsTester(a)
	b, ok := tt.AccessByRole(ui.RoleButton, keepsName)
	if !ok {
		t.Fatal("no sidebar row")
	}
	want := failingSince(au.src, failure) + locales.CommonListSeparator() + locales.SidebarLatest(keepsTitle(0))
	if b.Description != want {
		t.Errorf("description %q, want %q", b.Description, want)
	}
}
