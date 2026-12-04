package library

import (
	"math"
	"strings"
	"testing"
	"time"
)

// Favourite and reading-position cases.

// keeping stamps favoritedAt, letting go clears it, and an old library gains the column with its favourites intact
func TestFavoritedAtAndMigration(t *testing.T) {
	path, snapshot := libraryPath(t), fixture(t)
	id := snapshot.Articles[0].ID
	s := mustOpen(t, path, snapshot)
	find := func(state LibraryState) Article {
		for _, a := range state.Articles {
			if a.ID == id {
				return a
			}
		}
		t.Fatal("article missing")
		return Article{}
	}
	before := time.Now().Add(-time.Second)
	kept := find(mutate(t, s, ToggleFavorite{ID: id}))
	at, err := time.Parse(time.RFC3339, *kept.FavoritedAt)
	if !kept.Favorite || err != nil || at.Before(before) {
		t.Fatalf("kept %v at %v", kept.Favorite, kept.FavoritedAt)
	}
	released := find(mutate(t, s, ToggleFavorite{ID: id}))
	if released.Favorite || released.FavoritedAt != nil {
		t.Fatalf("released %v at %v", released.Favorite, released.FavoritedAt)
	}
	mutate(t, s, ToggleFavorite{ID: id})
	s.Close()
	if _, err := raw(t, path).Exec("ALTER TABLE articles DROP COLUMN favoritedAt"); err != nil {
		t.Fatal(err)
	}
	upgraded := find(lib(t, mustOpen(t, path, snapshot)))
	if !upgraded.Favorite || upgraded.FavoritedAt != nil {
		t.Fatalf("upgraded %v at %v", upgraded.Favorite, upgraded.FavoritedAt)
	}
}

// letting go of several keeps at once, and undoing it, puts each back with the time it was kept
func TestSetFavoritesUndo(t *testing.T) {
	snapshot := fixture(t)
	s := mustOpen(t, libraryPath(t), snapshot)
	a, b := snapshot.Articles[0].ID, snapshot.Articles[1].ID
	mutate(t, s, ToggleFavorite{ID: a})
	mutate(t, s, ToggleFavorite{ID: b})
	var kept, gone []FavoriteTime
	for _, article := range lib(t, s).Articles {
		if article.ID == a || article.ID == b {
			kept = append(kept, FavoriteTime{ID: article.ID, FavoritedAt: article.FavoritedAt})
			gone = append(gone, FavoriteTime{ID: article.ID})
		}
	}
	for _, article := range mutate(t, s, SetFavorites{Items: gone}).Articles {
		if (article.ID == a || article.ID == b) && (article.Favorite || article.FavoritedAt != nil) {
			t.Fatalf("%s is still kept", article.ID)
		}
	}
	back := mutate(t, s, SetFavorites{Items: kept}).Articles
	for _, item := range kept {
		for _, article := range back {
			if article.ID == item.ID && (!article.Favorite || *article.FavoritedAt != *item.FavoritedAt) {
				t.Fatalf("%s came back as %v at %v", article.ID, article.Favorite, article.FavoritedAt)
			}
		}
	}
	for _, items := range [][]FavoriteTime{{{ID: a}, {ID: a}}, {{ID: "missing"}}, {{ID: a, FavoritedAt: ptr("yesterday")}}, {}} {
		if _, err := s.Mutate(SetFavorites{Items: items}); err == nil {
			t.Fatalf("%v was accepted", items)
		}
	}
	// A time is stored as new Date(time).toISOString() would write it.
	mutate(t, s, SetFavorites{Items: []FavoriteTime{{ID: a, FavoritedAt: ptr("2026-11-02T10:00:00+08:00")}}})
	equal(t, *lib(t, s).Articles[0].FavoritedAt, "2026-11-02T02:00:00.000Z", "normalized time")
}

// reading position survives reopen and overwrite without touching article state or content
func TestReadingPositionSurvivesReopen(t *testing.T) {
	path, snapshot := libraryPath(t), fixture(t)
	id := snapshot.Articles[0].ID
	first := mustOpen(t, path, snapshot)
	content := ArticleContent{ArticleID: id, Status: "ready", HTML: "<p>Body</p>", TextLength: 4, Links: []string{},
		FetchedAt: "2026-11-02T00:00:00.000Z", SourceURL: snapshot.Articles[0].URL, SourceKind: "page"}
	mutate(t, first, MarkRead{ID: id, Read: true})
	mutate(t, first, ToggleFavorite{ID: id})
	if err := first.SaveContent(content); err != nil {
		t.Fatal(err)
	}
	before := lib(t, first)
	if err := first.SaveReadingPosition(ReadingPositionInput{ArticleID: id, ContentVersion: "v1", UnitID: ptr("paragraph-4"), Offset: 12, ScrollTop: 340, Progress: 0.4, Page: 3}); err != nil {
		t.Fatal(err)
	}
	equal(t, lib(t, first).Revision, before.Revision, "revision")
	first.Close()

	second := mustOpen(t, path, snapshot)
	p := lib(t, second).Articles[0].ReadingPosition
	equal(t, p.ReadingPositionInput, ReadingPositionInput{ArticleID: id, ContentVersion: "v1", UnitID: ptr("paragraph-4"), Offset: 12, ScrollTop: 340, Progress: 0.4, Page: 3}, "position")
	if !dateOK(p.UpdatedAt) {
		t.Fatalf("updatedAt %q", p.UpdatedAt)
	}
	if err := second.SaveReadingPosition(ReadingPositionInput{ArticleID: id, ContentVersion: "v2", Offset: -7, Progress: 1}); err != nil {
		t.Fatal(err)
	}
	after := lib(t, second)
	q := after.Articles[0].ReadingPosition
	if q.ContentVersion != "v2" || q.UnitID != nil || q.Offset != -7 || q.Page != 0 {
		t.Fatalf("overwritten position %#v", q)
	}
	equal(t, []any{after.Revision, after.AsOf, after.Articles[0].Read, after.Articles[0].Favorite}, []any{before.Revision, before.AsOf, true, true}, "library state")
	content.FromCache = true
	equal(t, *must[*ArticleContent](t)(second.Content(id)), content, "content")
}

// invalid runtime positions and unknown articles never write a row (values
// of the wrong JSON type, and a missing unitID, cannot be written in Go)
func TestInvalidPositionsNeverWrite(t *testing.T) {
	snapshot := fixture(t)
	s := mustOpen(t, libraryPath(t), snapshot)
	valid := ReadingPositionInput{ArticleID: snapshot.Articles[0].ID, ContentVersion: "v1"}
	before := lib(t, s)
	for _, edit := range []func(*ReadingPositionInput){
		func(p *ReadingPositionInput) { p.ArticleID = "" },
		func(p *ReadingPositionInput) { p.ArticleID = "missing" },
		func(p *ReadingPositionInput) { p.ArticleID = strings.Repeat("x", 4097) },
		func(p *ReadingPositionInput) { p.ContentVersion = "" },
		func(p *ReadingPositionInput) { p.ContentVersion = strings.Repeat("x", 257) },
		func(p *ReadingPositionInput) { p.UnitID = ptr("") },
		func(p *ReadingPositionInput) { p.UnitID = ptr("a\n") },
		func(p *ReadingPositionInput) { p.UnitID = ptr(strings.Repeat("x", 257)) },
		func(p *ReadingPositionInput) { p.Offset = math.NaN() },
		func(p *ReadingPositionInput) { p.Offset = math.Inf(1) },
		func(p *ReadingPositionInput) { p.Offset = 1e7 + 1 },
		func(p *ReadingPositionInput) { p.ScrollTop = -1 },
		func(p *ReadingPositionInput) { p.ScrollTop = math.Inf(1) },
		func(p *ReadingPositionInput) { p.Progress = -0.1 },
		func(p *ReadingPositionInput) { p.Progress = 1.1 },
		func(p *ReadingPositionInput) { p.Progress = math.NaN() },
		func(p *ReadingPositionInput) { p.Page = -1 },
	} {
		p := valid
		edit(&p)
		if s.SaveReadingPosition(p) == nil {
			t.Fatalf("%#v was saved", p)
		}
		if p.ArticleID != "missing" && checkPosition(p) == nil {
			t.Fatalf("%#v passed the check", p)
		}
		equal(t, lib(t, s), before, "library")
	}
}

// a stored place's page is a whole number, none for the first page; another is damage
func TestPositionPage(t *testing.T) {
	row := func(page string) string {
		return `{"articleID":"a","contentVersion":"v1","unitID":null,"offset":0,"scrollTop":0,"progress":0` + page +
			`,"updatedAt":"2026-11-02T00:00:00.000Z"}`
	}
	for page, want := range map[string]int{"": 0, `,"page":0`: 0, `,"page":2`: 2} {
		if p := positionJSON(row(page), "a"); p == nil || p.Page != want {
			t.Errorf("%q read as %+v", page, p)
		}
	}
	for _, page := range []string{`,"page":1.5`, `,"page":-1`, `,"page":10001`, `,"page":"2"`, `,"page":null`} {
		if p := positionJSON(row(page), "a"); p != nil {
			t.Errorf("%q read as %+v", page, p)
		}
	}
}

// damaged stored position is ignored while the rest of the library loads
func TestDamagedPositionIsIgnored(t *testing.T) {
	path, snapshot := libraryPath(t), fixture(t)
	mustOpen(t, path, snapshot).Close()
	db := raw(t, path)
	for _, row := range [][2]string{
		{snapshot.Articles[0].ID, "{bad json"},
		{snapshot.Articles[1].ID, `{"articleID":"` + snapshot.Articles[1].ID + `","contentVersion":"v1","unitID":null,"offset":0,"scrollTop":0,"progress":2,"updatedAt":"2026-11-02T00:00:00.000Z"}`},
		{snapshot.Articles[2].ID, `{"articleID":"` + snapshot.Articles[2].ID + `","contentVersion":"v1","offset":0,"scrollTop":0,"progress":0,"updatedAt":"2026-11-02T00:00:00.000Z"}`},
		{snapshot.Articles[3].ID, `{"articleID":"` + snapshot.Articles[3].ID + `","contentVersion":"v1","unitID":null,"offset":0,"scrollTop":0,"progress":0,"updatedAt":"2026-11-02T00:00:00Z"}`},
		{snapshot.Articles[4].ID, `{"articleID":"` + snapshot.Articles[4].ID + `","contentVersion":"v1","unitID":null,"offset":1.5,"scrollTop":0,"progress":0.25,"updatedAt":"2026-11-02T00:00:00.000Z"}`},
	} {
		if _, err := db.Exec("INSERT INTO article_reading_positions(articleID, data) VALUES (?, ?)", row[0], row[1]); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()
	state := lib(t, mustOpen(t, path, snapshot))
	equal(t, len(state.Articles), len(snapshot.Articles), "articles")
	for i := 0; i < 4; i++ {
		if state.Articles[i].ReadingPosition != nil {
			t.Fatalf("damaged position %d was read", i)
		}
	}
	equal(t, state.Articles[4].ReadingPosition.Offset, 1.5, "valid position")
}
