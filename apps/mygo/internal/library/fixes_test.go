package library

import (
	"slices"
	"testing"
)

// movedFeed is a writer's feed of one post at path, titled title, published at date.
func movedFeed(path, title, date string) ParsedFeed {
	f := writerFeed("https://writer.example/", post{path, &date, ""})
	f.Articles[0].Title = title
	return f
}

const movedAt = "2026-11-15T12:00:00.000Z"

// A post another feed lists stays listed there when it moves, whichever of the two feeds is read first.
func TestMovedPostKeepsEveryFeedThatListsIt(t *testing.T) {
	for _, first := range []string{"owner", "syndicator"} {
		t.Run(first, func(t *testing.T) {
			s := mustOpen(t, ":memory:", empty)
			f := movedFeed("old", "Post", movedAt)
			importFeed(t, s, "owner", f)
			f.FeedURL = "https://syndicator.example/feed"
			importFeed(t, s, "syndicator", f)
			f = movedFeed("moved", "Post", movedAt)
			if first == "syndicator" {
				f.FeedURL = "https://syndicator.example/feed"
			}
			got := importFeed(t, s, first, f).Library.Articles
			if len(got) != 1 {
				t.Fatalf("the moved post is %d articles", len(got))
			}
			if ids := got[0].SourceIDs; len(ids) != 2 || !slices.Contains(ids, "syndicator") || got[0].SourceID != "owner" {
				t.Errorf("the post is the owner's and listed by both: %s, %v", got[0].SourceID, ids)
			}
		})
	}
}

// Times that differ below the second are one time of publishing.
func TestMovedPostToTheSecond(t *testing.T) {
	s := mustOpen(t, ":memory:", empty)
	f := movedFeed("old", "Post", "2026-11-15T12:00:00.123Z")
	importFeed(t, s, "writer", f)
	mutate(t, s, ToggleFavorite{ID: f.Articles[0].ID})
	got := importFeed(t, s, "writer", movedFeed("new", "Post", "2026-11-15T12:00:00.999Z")).Library.Articles
	if len(got) != 1 || !got[0].Favorite {
		t.Fatalf("one article with its favourite: %d", len(got))
	}
}

// Two kept posts of one title and second are not told apart: neither is merged into a third.
func TestMovedPostNotGuessedBetweenTwo(t *testing.T) {
	s := mustOpen(t, ":memory:", empty)
	f := movedFeed("a", "Daily photo", movedAt)
	f.Articles = append(f.Articles, movedFeed("b", "Daily photo", movedAt).Articles[0])
	importFeed(t, s, "writer", f)
	mutate(t, s, ToggleFavorite{ID: f.Articles[0].ID})
	if got := importFeed(t, s, "writer", movedFeed("c", "Daily photo", movedAt)).Library.Articles; len(got) != 3 {
		t.Fatalf("distinct posts were merged: %d articles", len(got))
	}
}

// A page still open on a post that moved goes on keeping and placing it under its old ID.
func TestMovedPostTakesTheOldID(t *testing.T) {
	s := mustOpen(t, ":memory:", empty)
	f := movedFeed("old", "Post", movedAt)
	old := f.Articles[0].ID
	importFeed(t, s, "writer", f)
	importFeed(t, s, "writer", movedFeed("new", "Post", movedAt))
	if _, err := s.Mutate(ToggleFavorite{ID: old}); err != nil {
		t.Errorf("keeping it: %v", err)
	}
	if err := s.SaveReadingPosition(ReadingPositionInput{ArticleID: old, ContentVersion: "v1", Progress: 0.4}); err != nil {
		t.Errorf("placing it: %v", err)
	}
	st := lib(t, s)
	if len(st.Articles) != 1 || !st.Articles[0].Favorite || st.Articles[0].ReadingPosition == nil {
		t.Errorf("all on the article that stands for it: %+v", st)
	}
	if _, err := s.Mutate(ToggleFavorite{ID: "https://writer.example/never"}); err == nil {
		t.Error("an unknown ID")
	}
}

// The post's own feed gives its address as the site writes it now; the old spelling stays known.
func TestPostTakesItsFeedsSpelling(t *testing.T) {
	s := mustOpen(t, ":memory:", empty)
	f := movedFeed("post", "Post", movedAt)
	f.Articles[0].URL = "https://www.writer.example/post/"
	importFeed(t, s, "writer", f)
	f.Articles[0].URL = "https://writer.example/post"
	got := importFeed(t, s, "writer", f).Library.Articles
	if len(got) != 1 || got[0].URL != "https://writer.example/post" || !slices.Contains(got[0].Aliases, "https://www.writer.example/post/") {
		t.Fatalf("the feed's spelling, the old one an alias: %+v", got)
	}
}

// A picture the feed attaches outside a body without pictures stands for the post in the lists.
func TestAttachedPictureStandsForThePost(t *testing.T) {
	s := mustOpen(t, ":memory:", empty)
	f := movedFeed("photo", "Photo", movedAt)
	const image = "https://cdn.writer.example/photo.jpg"
	f.Articles[0].Image = Some(image)
	id := importFeed(t, s, "writer", f).Library.Articles[0].ID
	if got := must[string](t)(s.Picture(id, 0)); got != image {
		t.Fatalf("picture: %q, want %q", got, image)
	}
	// One that comes later, with the body unchanged, shows too.
	f.Articles[0].Image = Some("https://cdn.writer.example/photo-2.jpg")
	importFeed(t, s, "writer", f)
	if got := must[string](t)(s.Picture(id, 0)); got != "https://cdn.writer.example/photo-2.jpg" {
		t.Errorf("the later picture: %q", got)
	}
}

// A feed that lists two posts of one title and second and lets one go, the other its own and listed before, merges
// nothing: the one it listed already is another post.
func TestMovedPostLandsOnlyOnAnEntryNotListedBefore(t *testing.T) {
	s := mustOpen(t, ":memory:", empty)
	a := movedFeed("owned", "Daily photo", movedAt)
	b := movedFeed("already-listed", "Daily photo", movedAt)
	importFeed(t, s, "owner", a)
	both := b
	both.FeedURL = "https://syndicator.example/feed"
	both.Articles = append(slices.Clone(both.Articles), a.Articles...)
	importFeed(t, s, "syndicator", both)
	mutate(t, s, ToggleFavorite{ID: a.Articles[0].ID})
	b.FeedURL = both.FeedURL
	got := importFeed(t, s, "syndicator", b).Library.Articles
	if len(got) != 2 {
		t.Fatalf("the owner's post went: %d left", len(got))
	}
	for _, x := range got {
		if x.ID == a.Articles[0].ID && (!x.Favorite || x.SourceID != "owner") {
			t.Errorf("the owner's post changed: %+v", x)
		}
	}
}

// A post moved to an address another feed brought in first merges into that one, which becomes the owner's.
func TestMovedPostLandsOnAnotherFeedsEntry(t *testing.T) {
	s := mustOpen(t, ":memory:", empty)
	old, next := movedFeed("old", "Post", movedAt), movedFeed("new", "Post", movedAt)
	importFeed(t, s, "owner", old)
	mutate(t, s, ToggleFavorite{ID: old.Articles[0].ID})
	copied := next
	copied.FeedURL = "https://syndicator.example/feed"
	importFeed(t, s, "syndicator", copied)
	got := importFeed(t, s, "owner", next).Library.Articles
	if len(got) != 1 || !got[0].Favorite || got[0].SourceID != "owner" {
		t.Fatalf("one post, the owner's, kept: %+v", got)
	}
}

// A moved post keeps its read mark.
func TestMovedPostKeepsItsReadMark(t *testing.T) {
	s := mustOpen(t, ":memory:", empty)
	a, b := movedFeed("old", "Post", movedAt), movedFeed("new", "Post", movedAt)
	a.FetchedAt, b.FetchedAt = movedAt, movedAt
	importFeed(t, s, "writer", a)
	mutate(t, s, MarkRead{ID: a.Articles[0].ID, Read: true})
	if got := importFeed(t, s, "writer", b).Library.Articles; len(got) != 1 || !got[0].Read {
		t.Fatalf("read, moved: %+v", got)
	}
}

// A post another feed reports moved first keeps its owner's body and attached picture, not the other feed's summary.
func TestMovedPostKeepsItsOwnersBody(t *testing.T) {
	s := mustOpen(t, ":memory:", empty)
	f := movedFeed("old", "Post", movedAt)
	f.Articles[0].FeedBody = &FeedBody{HTML: "<p>The original, full article</p>", Kind: "body", Version: "owner-version"}
	f.Articles[0].Image = Some("https://writer.example/owner.jpg")
	importFeed(t, s, "owner", f)
	syndicated := movedFeed("old", "Post", movedAt)
	syndicated.FeedURL = "https://syndicator.example/feed"
	importFeed(t, s, "syndicator", syndicated)
	moved := movedFeed("new", "Post", movedAt)
	moved.FeedURL = syndicated.FeedURL
	moved.Articles[0].FeedBody = &FeedBody{HTML: "<p>Short syndicated teaser</p>", Kind: "summary", Version: "syndicator-version"}
	moved.Articles[0].Image = Some("https://syndicator.example/teaser.jpg")
	got := importFeed(t, s, "syndicator", moved).Library.Articles
	if len(got) != 1 {
		t.Fatalf("moved: %d", len(got))
	}
	b := must[*FeedBody](t)(s.FeedContent(got[0].ID))
	p := must[string](t)(s.Picture(got[0].ID, 0))
	if b == nil || b.HTML != f.Articles[0].FeedBody.HTML || p != *f.Articles[0].Image.Value {
		t.Fatalf("the owner's body and picture became %+v and %q", b, p)
	}
}

// The owner's feed, slow to follow a move another feed reported, leaves the post at its new address.
func TestSlowFeedLeavesAMovedPostWhereItIs(t *testing.T) {
	s := mustOpen(t, ":memory:", empty)
	old, want := movedFeed("old", "Post", movedAt), movedFeed("new", "Post", movedAt)
	copied := old
	copied.FeedURL = "https://syndicator.example/feed"
	importFeed(t, s, "owner", old)
	importFeed(t, s, "syndicator", copied)
	moved := want
	moved.FeedURL = copied.FeedURL
	importFeed(t, s, "syndicator", moved)
	if got := importFeed(t, s, "owner", old).Library.Articles[0].URL; got != want.Articles[0].URL {
		t.Fatalf("back at %s", got)
	}
}

// A picture the feed no longer attaches leaves the lists.
func TestAttachedPictureGoes(t *testing.T) {
	s := mustOpen(t, ":memory:", empty)
	f := movedFeed("post", "Post", movedAt)
	f.Articles[0].Image = Some("https://writer.example/image.jpg")
	a := importFeed(t, s, "writer", f).Library.Articles[0]
	if p := must[string](t)(s.Picture(a.ID, 0)); p == "" {
		t.Fatal("no picture at first")
	}
	f.Articles[0].Image = MaybeString{Set: true}
	importFeed(t, s, "writer", f)
	if p := must[string](t)(s.Picture(a.ID, 0)); p != "" {
		t.Fatalf("still %s", p)
	}
}

// A feed that listed two posts of one second gives one of them again under the other's title, the other gone: the one
// it listed already is not where the other moved, and the other's favourite and place stay its own.
func TestRetitledPostTakesNothingOfAnother(t *testing.T) {
	s := mustOpen(t, ":memory:", empty)
	old, other := movedFeed("old", "Daily photo", movedAt), movedFeed("other", "Day's photo", movedAt)
	both := old
	both.Articles = append(slices.Clone(old.Articles), other.Articles...)
	importFeed(t, s, "owner", both)
	mutate(t, s, ToggleFavorite{ID: old.Articles[0].ID})
	if err := s.SaveReadingPosition(ReadingPositionInput{ArticleID: old.Articles[0].ID, ContentVersion: "v1", Progress: .6}); err != nil {
		t.Fatal(err)
	}
	other.Articles[0].Title = old.Articles[0].Title
	if got := importFeed(t, s, "owner", other).Library.Articles; len(got) != 2 {
		t.Fatalf("one post took the other's: %+v", got)
	}
}

// A post moved to an address another feed brought in first under its own title is found by the title and time its own
// feed gives, and stays its own feed's, with its favourite.
func TestMovedPostFoundByItsOwnFeedsTitle(t *testing.T) {
	s := mustOpen(t, ":memory:", empty)
	old, next := movedFeed("old", "Owner title", movedAt), movedFeed("new", "Owner title", movedAt)
	importFeed(t, s, "owner", old)
	mutate(t, s, ToggleFavorite{ID: old.Articles[0].ID})
	copied := movedFeed("new", "Syndicated title", movedAt)
	copied.FeedURL = "https://syndicator.example/feed"
	importFeed(t, s, "syndicator", copied)
	got := importFeed(t, s, "owner", next).Library.Articles
	if len(got) != 1 || got[0].SourceID != "owner" || !got[0].Favorite || got[0].Title != "Owner title" {
		t.Fatalf("moved: %+v", got)
	}
}

// Reported moved by another feed, a post whose own feed attached no picture and gave no body takes none of the other
// feed's.
func TestMovedPostTakesNoOtherFeedsMaterial(t *testing.T) {
	s := mustOpen(t, ":memory:", empty)
	old := movedFeed("old", "Post", movedAt)
	importFeed(t, s, "owner", old)
	old.FeedURL = "https://syndicator.example/feed"
	importFeed(t, s, "syndicator", old)
	next := movedFeed("new", "Post", movedAt)
	next.FeedURL = old.FeedURL
	next.Articles[0].Image = Some("https://syndicator.example/unrelated.jpg")
	next.Articles[0].FeedBody = &FeedBody{HTML: "<p>Editorial preview</p>", Kind: "summary", Version: "s1"}
	got := importFeed(t, s, "syndicator", next).Library.Articles
	if len(got) != 1 || got[0].SourceID != "owner" {
		t.Fatalf("not moved: %+v", got)
	}
	if p, b := must[string](t)(s.Picture(got[0].ID, 0)), must[*FeedBody](t)(s.FeedContent(got[0].ID)); p != "" || b != nil {
		t.Fatalf("took %q and %+v", p, b)
	}
}

// Its own feed giving a moved post anew, at an address another feed brought in first, its new body and its picture let
// go of are what it keeps.
func TestMovedPostTakesItsOwnFeedsUpdate(t *testing.T) {
	s := mustOpen(t, ":memory:", empty)
	old, next := movedFeed("old", "Post", movedAt), movedFeed("new", "Post", movedAt)
	old.Articles[0].Image = Some("https://writer.example/old.jpg")
	old.Articles[0].FeedBody = &FeedBody{HTML: "<p>Old text</p>", Kind: "body", Version: "old"}
	importFeed(t, s, "owner", old)
	copied := movedFeed("new", "Post", movedAt)
	copied.FeedURL = "https://syndicator.example/feed"
	importFeed(t, s, "syndicator", copied)
	next.Articles[0].Image = MaybeString{Set: true}
	next.Articles[0].FeedBody = &FeedBody{HTML: "<p>New text</p>", Kind: "body", Version: "new"}
	got := importFeed(t, s, "owner", next).Library.Articles
	if len(got) != 1 || got[0].SourceID != "owner" {
		t.Fatalf("not moved: %+v", got)
	}
	p, b := must[string](t)(s.Picture(got[0].ID, 0)), must[*FeedBody](t)(s.FeedContent(got[0].ID))
	if p != "" || b == nil || b.Version != "new" {
		t.Fatalf("kept %q and %+v", p, b)
	}
}

// A post marked unread, older than a feed's 30 unread days, stays unread at the address it moved to.
func TestMovedPostStaysUnread(t *testing.T) {
	s := mustOpen(t, ":memory:", empty)
	old, next := movedFeed("old", "Post", movedAt), movedFeed("new", "Post", movedAt)
	old.FetchedAt, next.FetchedAt = "2026-12-20T12:00:00.000Z", "2026-12-20T12:00:01.000Z"
	if got := importFeed(t, s, "owner", old).Library.Articles; !got[0].Read {
		t.Fatal("an old post comes read")
	}
	mutate(t, s, MarkRead{ID: old.Articles[0].ID, Read: false})
	if got := importFeed(t, s, "owner", next).Library.Articles; len(got) != 1 || got[0].Read {
		t.Fatalf("moved: %+v", got)
	}
}

// An address a post moved from, given again by its feed for another post beside the moved one, is that other post's.
func TestAddressAPostLeftIsAnotherPosts(t *testing.T) {
	s := mustOpen(t, ":memory:", empty)
	old, next := movedFeed("old", "Original", movedAt), movedFeed("new", "Original", movedAt)
	importFeed(t, s, "owner", old)
	mutate(t, s, ToggleFavorite{ID: old.Articles[0].ID})
	importFeed(t, s, "owner", next)
	next.Articles = append(next.Articles, movedFeed("old", "Different post", "2026-11-29T12:00:00.000Z").Articles...)
	got := importFeed(t, s, "owner", next).Library.Articles
	if len(got) != 2 {
		t.Fatalf("two posts became %+v", got)
	}
	for _, a := range got {
		if a.Favorite != (a.Title == "Original") {
			t.Errorf("%s: favourite %v", a.Title, a.Favorite)
		}
	}
}

// A place asked for before the one kept, written late, does not replace it.
func TestOlderPlaceStaysOut(t *testing.T) {
	s := mustOpen(t, ":memory:", empty)
	f := movedFeed("post", "Post", movedAt)
	id := f.Articles[0].ID
	importFeed(t, s, "writer", f)
	if err := s.SaveReadingPositionAt(ReadingPositionInput{ArticleID: id, ContentVersion: "v1", ScrollTop: 800, Progress: .8}, "2026-12-01T10:00:00.002Z"); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveReadingPositionAt(ReadingPositionInput{ArticleID: id, ContentVersion: "v1", ScrollTop: 200, Progress: .2}, "2026-12-01T10:00:00.001Z"); err != nil {
		t.Fatal(err)
	}
	if p := lib(t, s).Articles[0].ReadingPosition; p == nil || p.ScrollTop != 800 {
		t.Errorf("an older place replaced the newer: %+v", p)
	}
}
