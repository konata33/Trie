package app

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"trie/internal/explore"
	"trie/internal/fetch"
	"trie/internal/library"
	"trie/internal/locales"
	"trie/internal/subscription"
)

// pngWide is a PNG w wide, told apart by its width.
func pngWide(t *testing.T, w int) []byte {
	var b bytes.Buffer
	must(t, png.Encode(&b, image.NewRGBA(image.Rect(0, 0, w, 64))))
	return b.Bytes()
}

// drain applies the results waiting for the next build.
func drain(a *App) {
	for len(a.waiting) > 0 {
		w := a.waiting
		a.waiting = nil
		for _, f := range w {
			f()
		}
	}
}

// An entry without a feed stands for a subscription of its site only under its own address there, a site a gallery
// featured too; a writer an upstream recommends on a platform, who has no feed, for none of the platform's.
func TestExploreEntryWithoutFeedStandsForItsOwnPlace(t *testing.T) {
	a, _, _ := fixApp(t, nil, page{})
	a.lib.Sources = []library.Source{
		{SourceSnapshot: library.SourceSnapshot{ID: "platform", HomeURL: "https://medium.com/"}, Subscribed: true},
		{SourceSnapshot: library.SourceSnapshot{ID: "right", HomeURL: "https://studio.example/right/"}, Subscribed: true},
		{SourceSnapshot: library.SourceSnapshot{ID: "shop", HomeURL: "https://shop.example/journal"}, Subscribed: true}}
	hn, gallery := "Hacker News", "Gallery"
	for _, c := range []struct {
		e    explore.Entry
		want string
	}{
		{explore.Entry{ID: "pick:medium.com:Alice", Kind: "blog", HomeURL: "https://medium.com/", Upstream: &hn}, ""},
		{explore.Entry{ID: "left", Kind: "site", HomeURL: "https://studio.example/left"}, ""},
		{explore.Entry{ID: "right", Kind: "site", HomeURL: "https://www.studio.example/right"}, "right"},
		{explore.Entry{ID: "featured:shop.example", Kind: "site", HomeURL: "https://shop.example/", Upstream: &gallery}, "shop"},
	} {
		if got := a.subscribedSource(&c.e); got != c.want {
			t.Errorf("%s stands for %q, want %q", c.e.ID, got, c.want)
		}
	}
}

// Subscribed from its pill, an entry whose feed moved to another site is subscribed: the pill says 已订阅 and the
// entry, listed again, still stands for the source kept at the address the feed moved to.
func TestExplorePillStaysOnForAFeedThatMovedSite(t *testing.T) {
	a, store, _ := fixApp(t, nil, page{})
	const home = "https://writer.example/"
	feed, moved := home+"rss", "https://feeds.example/writer.xml"
	e := &explore.Entry{ID: "writer", Name: "Writer", HomeURL: home, FeedURL: &feed}
	a.opt.Subscriptions = subscription.New(store, func() fetch.Fetch {
		return func(ctx context.Context, url string, allow func(string) bool, max int) (*fetch.Response, error) {
			r, err := feedFor(e.Name, "https://writer-elsewhere.example/")(ctx, url, allow, max)
			r.URL = moved
			return r, err
		}
	}, nil, nil)
	var b ui.Rect
	tt := ui.NewTester(func(c *ui.Context) {
		drain(a)
		b = a.follow(c, e, "fix").LayoutBounds()
	}, 640, 300)
	tt.Frame()
	tt.Advance(220 * time.Millisecond)
	x, y := b.X+18, b.Y+b.H/2
	tt.Move(x, y)
	tt.ClickAt(x, y)
	tt.Frame()
	if len(a.lib.Sources) != 1 || a.lib.Sources[0].FeedURL == nil || *a.lib.Sources[0].FeedURL != moved {
		t.Fatalf("not subscribed at the address the feed moved to: %+v", a.lib.Sources)
	}
	if id := a.subscribedSource(e); id != a.lib.Sources[0].ID || !tt.HasText(locales.ExploreFollowed()) {
		t.Errorf("the pill is off (%q)", id)
	}
	again := *e
	if id := a.subscribedSource(&again); id != a.lib.Sources[0].ID {
		t.Errorf("listed again, the entry stands for %q", id)
	}
}

// Two works a gallery lists with the same picture, which cannot be had, each stand on their own other picture, on
// Explore and on the gallery's page.
func TestExploreWorksSharingAFailedPictureStandOnTheirOwn(t *testing.T) {
	dir := t.TempDir()
	const main, section = "https://gallery.example/feed", "https://gallery.example/section/feed"
	const first, altA, altB = "https://cdn.example/failed.png", "https://cdn.example/a.png", "https://cdn.example/b.png"
	gallery := fixGallery(2)
	for i := range gallery[0].Works {
		gallery[0].Works[i].Image = first
	}
	inSection := append([]explore.Post(nil), gallery[0].Works...)
	inSection[0].Image, inSection[1].Image = altA, altB
	seed, err := json.Marshal(map[string]any{main: map[string]any{"works": gallery[0].Works}, section: map[string]any{"works": inSection}})
	must(t, err)
	must(t, os.WriteFile(filepath.Join(dir, "catalog.json"), []byte(`[{"id":"gallery","kind":"site","section":"设计灵感画廊","homeURL":"https://gallery.example",`+
		`"feedURL":"`+main+`","kinds":[{"kind":"landing","feed":"`+section+`"}]}]`), 0o600))
	must(t, os.WriteFile(filepath.Join(dir, "seed.json"), seed, 0o600))
	pictures := map[string][]byte{altA: pngWide(t, 700), altB: pngWide(t, 900)}
	svc := explore.New(explore.Options{Resources: dir, Cache: filepath.Join(dir, "cache.json"),
		Fetch: func(_ context.Context, url string, _ func(string) bool, _ int) (*fetch.Response, error) {
			if body, ok := pictures[url]; ok {
				return &fetch.Response{URL: url, Status: 200, Type: "image/png", Body: body}, nil
			}
			return &fetch.Response{URL: url, Status: 404}, nil
		}})
	t.Cleanup(svc.Stop)
	a, _, _ := fixApp(t, gallery, page{kind: "explore"})
	a.opt.Explore = svc
	a.ex.derive() // the first frame asked the offline service
	w0, w1 := a.loadWork(a.ex.works[0]), a.loadWork(a.ex.works[1])
	on := page{"author", "explore:gallery"}
	var onPage []*favPic
	for _, art := range a.exPersonOf(on.id).au.arts {
		pic, _ := a.entryPic(on, art)
		onPage = append(onPage, pic)
	}
	drain(a)
	shown := []*ui.Bitmap{w0.bmp, w1.bmp}
	widths := func(bmps ...*ui.Bitmap) []int {
		var out []int
		for _, b := range bmps {
			w := 0
			if b != nil {
				w, _ = b.Size()
			}
			out = append(out, w)
		}
		return out
	}
	if got := widths(shown...); got[0] != 700 || got[1] != 900 {
		t.Errorf("Explore shows %v, want 700 and 900", got)
	}
	if len(onPage) != 2 || onPage[0] == nil || onPage[1] == nil {
		t.Fatalf("the gallery's page has %d pictures", len(onPage))
	}
	if got := widths(onPage[0].bmp, onPage[1].bmp); got[0] != 700 || got[1] != 900 {
		t.Errorf("the gallery's page shows %v, want 700 and 900", got)
	}
}

// Pressed on the work on show in the lead, or on a writer's latest post on their cover, and let go once a list read
// meanwhile put another in its place, nothing opens.
func TestExploreHeldPressOverARelistOpensNothing(t *testing.T) {
	a, _, _ := fixApp(t, fixGallery(2), page{kind: "explore"})
	a.Reduce, a.warming = true, true
	tt := ui.NewTester(func(c *ui.Context) { a.lead(c, 400, 250, false) }, 600, 400)
	tt.Frame()
	x, y := centre(t, tt, ui.RoleButton, "Work2")
	tt.Press(x, y)
	a.ex.entries = fixGallery(2)
	a.ex.entries[0].Works[1] = fixWork("Replacement")
	a.ex.derive()
	tt.Frame()
	tt.Release(x, y)
	if a.next != nil {
		t.Errorf("the lead's press opened %+v", a.next.to)
	}

	const old, newer = "https://writer.example/old", "https://writer.example/new"
	e := explore.Entry{ID: "writer", Kind: "blog", Name: "Writer", HomeURL: "https://writer.example/", Posts: []explore.Post{{Title: "Old", URL: old}}}
	a, _, _ = fixApp(t, []explore.Entry{e}, page{kind: "explore"})
	a.Reduce, a.warming = true, true
	tt = ui.NewTester(func(c *ui.Context) { a.cover(c, &e, 350, 350) }, 600, 400)
	tt.Frame()
	x, y = centre(t, tt, ui.RoleButton, "Old")
	tt.Press(x, y)
	e.Posts = []explore.Post{{Title: "New", URL: newer}, {Title: "Old", URL: old}}
	tt.Frame()
	tt.Release(x, y)
	if a.next != nil {
		t.Errorf("the cover's press opened %+v", a.next.to)
	}
}

// Back from a post by the keys, the focus goes to its link where it was opened, a writer's cover, also once a list
// read meanwhile moved the cover to another row; not to the front page, which shows the same post.
func TestExploreFocusReturnsToTheCoverInItsNewRow(t *testing.T) {
	const title = "The same lead and cover"
	older, current, newer := "2026-11-01", "2026-11-02", "2026-11-03"
	post := explore.Post{Title: title, URL: "https://writer.example/article", PublishedAt: &current, Excerpt: "Enough text to stay on the front page"}
	entries := []explore.Entry{{ID: "writer", Kind: "blog", Name: "Writer", HomeURL: "https://writer.example", Posts: []explore.Post{post}}}
	for _, n := range []string{"a", "b", "c", "d"} {
		entries = append(entries, explore.Entry{ID: n, Kind: "blog", Name: n, HomeURL: "https://" + n + ".example",
			Posts: []explore.Post{{Title: n, URL: "https://" + n + ".example/post", PublishedAt: &older}}})
	}
	a, _, tt := fixApp(t, entries, page{kind: "explore"})
	a.Reduce, a.warming, a.ex.room = true, true, writing
	tt.Frame()
	a.ex.scroll.Y = 430
	tt.Frame()
	tt.Advance(time.Second)
	links := func() (front, cover ui.AccessInfo) {
		for _, n := range tt.AccessAll() {
			if n.Name != title || n.Role != ui.RoleButton {
				continue
			}
			if front.Bounds.W == 0 || n.Bounds.Y < front.Bounds.Y {
				cover, front = front, n
			} else {
				cover = n
			}
		}
		return
	}
	_, cover := links()
	if cover.Bounds.W == 0 {
		t.Fatal("no cover")
	}
	tt.ClickAt(cover.Bounds.X+cover.Bounds.W/2, cover.Bounds.Y+min(22, cover.Bounds.H/2))
	tt.Frame()
	if a.page != (page{"reader", post.URL}) {
		t.Fatalf("the cover did not open: %+v", a.page)
	}
	for i := 1; i < len(entries); i++ {
		entries[i].Posts[0].PublishedAt = &newer
	}
	a.ex.derive()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	tt.Advance(100 * time.Millisecond)
	if front, cover := links(); !cover.Focused {
		t.Errorf("the focus is not on the cover (the front page's link has it: %t)", front.Focused)
	}
}

// A work left off a kind's wall as its picture could not be had stands again once the list is read again, and its
// picture is asked for anew.
func TestKindWallAsksAgainForAWorkThatFailedUnderTheLastList(t *testing.T) {
	a, _, tt := fixApp(t, fixGallery(2), page{"kind", "landing"})
	a.Reduce = true
	works := a.ex.kinds["landing"]
	gone := workKey(works[0])
	a.ex.pics[gone] = &exPic{done: true, list: a.ex.lists}
	a.ex.pics[workKey(works[1])] = fixPicture()
	tt.Frame()
	tt.Advance(time.Second)
	if _, ok := tt.AccessByRole(ui.RoleButton, locales.ExploreWorkCard(works[0].title, works[0].entry.Name)); ok {
		t.Fatal("the work whose picture failed stands on the wall")
	}
	a.ex.entries = fixGallery(2)
	a.ex.derive()
	tt.Frame()
	tt.Advance(time.Second)
	if p := a.ex.pics[gone]; p == nil || p.list != a.ex.lists {
		t.Error("its picture was not asked for again under the new list")
	}
}

// Picking a gallery in a kind's index, the works it leaves off give up their places in the picture queue: one
// waiting there starts nothing once a place frees.
func TestKindGalleryFilterGivesUpQueuedWorksItLeavesOff(t *testing.T) {
	entries := append(fixGallery(1), explore.Entry{ID: "other", Name: "Other", Kind: "site", Works: []explore.Post{fixWork("OtherWork")}})
	a, _, _ := fixApp(t, entries, page{"kind", "landing"})
	a.Reduce = true
	ex := a.ex
	kw := a.wall("landing")
	kw.all, kw.order = ex.kinds["landing"], ex.kinds["landing"]
	posted := make(chan func(), 32)
	a.opt.Sync, a.opt.Post = false, func(f func()) { posted <- f }
	for range cap(ex.loads) {
		ex.loads <- struct{}{}
	}
	started := make(chan struct{}, 1)
	left := kw.all[0]
	delete(ex.pics, workKey(left))
	a.picture(workKey(left), true, false, func() string {
		started <- struct{}{}
		return ""
	})
	ui.NewTester(func(c *ui.Context) {
		if kw.only == "" {
			a.pickGallery(c, kw, kw.all[1].entry.ID)
		}
	}, 400, 300).Frame()
	<-ex.loads
	timer := time.NewTimer(2 * time.Second)
	defer timer.Stop()
	for ex.pics[workKey(left)] != nil {
		select {
		case <-started:
			t.Fatal("a work the gallery picked leaves off started loading")
		case f := <-posted:
			f()
		case <-timer.C:
			t.Fatal("the queued work neither started nor gave up")
		}
	}
}

// A gallery's card whose first pick cannot be had rests on the next one that can, asked for once the first failed,
// also once the pointer has come and gone.
func TestExploreGalleryRestsOnAPickThatShows(t *testing.T) {
	a, _, _ := fixApp(t, fixGallery(2), page{kind: "explore"})
	e := &a.ex.entries[0]
	picks := a.ex.picks[e.ID]
	a.ex.pics[workKey(picks[0])] = &exPic{done: true, list: a.ex.lists}
	hover, at := false, -1
	var shown *exPic
	tt := ui.NewTester(func(c *ui.Context) {
		turn := a.turning(c, e.ID, picks, hover)
		at, shown = turn.at, a.turned(c, e, turn, 1, 240, 150)
	}, 400, 300)
	tt.Frame()
	if turn := a.ex.turns[e.ID]; turn.asked < 2 || turn.pics[1] == nil {
		t.Fatal("the next pick was not asked for")
	}
	a.ex.pics[workKey(picks[1])] = fixPicture()
	tt.Frame()
	if at != 1 || shown == nil || shown.bmp == nil {
		t.Errorf("at rest it stands on %d (%v)", at, shown)
	}
	hover = true
	tt.Frame()
	tt.Advance(pickTurn + 350*time.Millisecond)
	hover = false
	tt.Frame()
	tt.Advance(350 * time.Millisecond)
	if at != 1 || shown == nil || shown.bmp == nil {
		t.Errorf("left, it stands on %d (%v)", at, shown)
	}
}

// A writer's ground that could not be baked is baked again under the next list, once the post's picture can be had.
func TestExploreWriterGroundBakedAgainUnderTheNextList(t *testing.T) {
	const u = "https://writer.example/post"
	e := explore.Entry{ID: "writer", Kind: "blog", Posts: []explore.Post{{URL: u}}}
	a := &App{ex: newExploreState(), opt: Options{Sync: true}}
	a.ex.entries = []explore.Entry{e}
	a.ex.derive()
	service := func(pictures string) *explore.Service {
		dir := t.TempDir()
		must(t, os.WriteFile(filepath.Join(dir, "catalog.json"), []byte(`[{"id":"writer","kind":"blog","homeURL":"https://writer.example","feedURL":"https://writer.example/feed"}]`), 0o600))
		must(t, os.WriteFile(filepath.Join(dir, "seed.json"), []byte(`{"https://writer.example/feed":{"posts":[{"url":"`+u+`"}],"pictures":`+pictures+`}}`), 0o600))
		s := explore.New(explore.Options{Resources: dir, Cache: filepath.Join(dir, "cache.json"),
			Fetch: func(_ context.Context, url string, _ func(string) bool, _ int) (*fetch.Response, error) {
				return &fetch.Response{URL: url, Status: 200, Type: "image/png", Body: pngWide(t, 700)}, nil
			}})
		t.Cleanup(s.Stop)
		return s
	}
	a.opt.Explore = service("{}")
	g := a.ground(&e, groundStory, 250, 200)
	drain(a)
	if !failed(g) {
		t.Fatal("a ground baked with no picture")
	}
	a.opt.Explore = service(`{"` + u + `":["https://writer.example/post.png"]}`)
	a.ex.derive()
	g = a.ground(&e, groundStory, 250, 200)
	drain(a)
	if g.bmp == nil {
		t.Error("the ground was not baked again under the next list")
	}
}

// 流行 takes a writer where each upstream ranks them: a post two upstreams recommend, listed once at its place in
// the second's list, leads the first's list where it stands first there.
func TestTrendingTakesEachUpstreamsPlace(t *testing.T) {
	post := func(writer, title, from string, rank int) explore.Entry {
		url := "https://" + writer + ".example/" + title
		return explore.Entry{ID: "pick:" + writer, Posts: []explore.Post{{Title: title, URL: url, From: from, Rank: rank}},
			Ranks: []explore.Ranked{{URL: url, From: from, Rank: rank}}}
	}
	alice := post("alice", "Shared", "Lobsters", 2)
	alice.Ranks = append(alice.Ranks, explore.Ranked{URL: alice.Posts[0].URL, From: "Hacker News", Rank: 5})
	got := trendingOf([]explore.Entry{post("bob", "First", "Lobsters", 0), post("carol", "Second", "Lobsters", 1), alice})
	if len(got) == 0 || got[0].entry.ID != "pick:alice" || got[0].post.From != "Hacker News" {
		t.Errorf("Hacker News's first is not Alice's post: %+v", got)
	}
}

// A list read again lets go of the pictures a gallery's turns held: one no work of the list has any more is kept
// nowhere.
func TestExploreRelistLetsGoOfTheTurnsPictures(t *testing.T) {
	a, _, _ := fixApp(t, fixGallery(2), page{kind: "explore"})
	e := &a.ex.entries[0]
	p := fixPicture()
	a.ex.pics[workKey(a.ex.works[0])] = p
	a.ex.turns[e.ID] = &pickTurns{pics: []*exPic{p}, asked: 1}
	a.ex.entries = fixGallery(2)
	a.ex.entries[0].Works[0] = fixWork("Replacement")
	a.page = page{kind: "home"}
	a.ex.derive()
	if turn := a.ex.turns[e.ID]; turn != nil && len(turn.pics) > 0 && turn.pics[0] == p {
		t.Error("the gallery's turn still holds the removed work's picture")
	}
}
