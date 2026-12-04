package library

import (
	"strings"
	"testing"
)

// A post its site moved to another address keeps the body read for offline
// reading: the old address's read goes to the one that stays, as its own, and
// the list shows it; one that stays with a read of its own keeps that read.
func TestMovedPostKeepsRead(t *testing.T) {
	s := mustOpen(t, ":memory:", empty)
	at := daysAgo(3)
	feed := func(slug, title string) ParsedFeed {
		f := writerFeed("https://writer.example/", post{slug, at, ""})
		f.Articles[0].Title = title
		return f
	}
	body := func(id, words string) ArticleContent {
		return ArticleContent{ArticleID: id, Status: "ready", HTML: "<p>" + words + "</p>", TextLength: len(words), Links: []string{},
			FetchedAt: "2026-11-20T00:00:00Z", SourceURL: id, SourceKind: "page"}
	}
	old := must[SubscriptionResult](t)(s.ImportFeed("writer", feed("old", "Same article"), true, nil, "")).Library.Articles[0]
	if err := s.SaveContent(body(old.ID, "The full body is already saved for offline reading.")); err != nil {
		t.Fatal(err)
	}
	after := must[SubscriptionResult](t)(s.ImportFeed("writer", feed("new", "Same article"), false, nil, "")).Library.Articles
	if len(after) != 1 || after[0].ID == old.ID {
		t.Fatalf("not merged: %+v", after)
	}
	got := must[*ArticleContent](t)(s.Content(after[0].ID))
	if got == nil || !strings.Contains(got.HTML, "already saved") || got.ArticleID != after[0].ID {
		t.Fatalf("the read did not move: %+v", got)
	}
	if a := after[0]; a.BodyStatus != "ready" || a.Preview == nil || a.Preview.Excerpt == nil || !strings.Contains(*a.Preview.Excerpt, "already saved") {
		t.Errorf("the list does not show the moved read: %s, %+v", a.BodyStatus, a.Preview)
	}

	// The address the post moves to is kept already, brought in first by another feed, with a read of its own.
	s = mustOpen(t, ":memory:", empty)
	old = must[SubscriptionResult](t)(s.ImportFeed("writer", feed("old", "Same article"), true, nil, "")).Library.Articles[0]
	if err := s.SaveContent(body(old.ID, "The read of the old address.")); err != nil {
		t.Fatal(err)
	}
	copied := feed("new", "Same article")
	copied.FeedURL = "https://syndicator.example/feed"
	moved := must[SubscriptionResult](t)(s.ImportFeed("syndicator", copied, false, nil, "")).Library.Articles
	if len(moved) != 2 {
		t.Fatalf("merged by a feed that never listed the old one: %+v", moved)
	}
	id := "https://writer.example/new/"
	if err := s.SaveContent(body(id, "The read of the new address.")); err != nil {
		t.Fatal(err)
	}
	after = must[SubscriptionResult](t)(s.ImportFeed("writer", feed("new", "Same article"), false, nil, "")).Library.Articles
	if len(after) != 1 || after[0].ID != id {
		t.Fatalf("not merged: %+v", after)
	}
	if got := must[*ArticleContent](t)(s.Content(id)); got == nil || !strings.Contains(got.HTML, "new address") {
		t.Errorf("the read of the address that stays was replaced: %+v", got)
	}
}
