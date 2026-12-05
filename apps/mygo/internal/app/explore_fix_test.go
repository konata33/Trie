package app

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"trie/internal/explore"
	"trie/internal/fetch"
	"trie/internal/library"
	"trie/internal/locales"
	"trie/internal/motion"
	"trie/internal/subscription"
)

// fixWork is a gallery's work shelved with the landing pages.
func fixWork(title string) explore.Post {
	return explore.Post{Title: title, URL: "https://gallery.example/" + title, Kinds: []string{"landing"}}
}

// fixGallery is a gallery featuring n works, Work1 to Workn.
func fixGallery(n int) []explore.Entry {
	works := make([]explore.Post, 0, n)
	for i := range n {
		works = append(works, fixWork(fmt.Sprintf("Work%d", i+1)))
	}
	return []explore.Entry{{ID: "gallery", Name: "Gallery", Kind: "site", Section: "画廊", Host: "gallery.example",
		HomeURL: "https://gallery.example", Works: works}}
}

// fixPicture is a picture that shows.
func fixPicture() *exPic {
	img := image.NewRGBA(image.Rect(0, 0, 12, 6))
	for y := range 6 {
		for x := range 12 {
			img.Set(x, y, color.Black)
		}
	}
	return picOf(img, true)
}

// fixApp is the app on an empty library, Explore listing entries, on page at, its jobs run at once and nothing
// read from the network.
func fixApp(t *testing.T, entries []explore.Entry, at page) (*App, *library.Store, *ui.Tester) {
	t.Helper()
	dir := t.TempDir()
	store, err := library.Open(filepath.Join(dir, "library.sqlite"), library.Snapshot{Version: 1, AsOf: "2026-11-30",
		Sources: []library.SourceSnapshot{}, Articles: []library.ArticleSnapshot{}, ReviewItems: []library.ReviewItem{}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	a, err := New(Options{DataDir: dir, Store: store, Sync: true, Thumbs: func(string, int) (*ui.Bitmap, error) { return nil, errOffline }})
	if err != nil {
		t.Fatal(err)
	}
	a.booted, a.page = true, at
	a.opt.Explore = explore.New(explore.Options{Resources: dir, Cache: filepath.Join(dir, "explore.json"), Fetch: offline()})
	for i := range entries {
		if entries[i].Kind == "blog" {
			a.ex.pics[shotKey(&entries[i])] = &exPic{done: true}
		}
	}
	a.ex.loaded, a.ex.entries, a.ex.listedAt = true, entries, time.Now()
	a.ex.derive()
	tt := ui.NewTester(a.View, 1280, 850)
	tt.SetScale(.125)
	return a, store, tt
}

// centre is the middle of what the Tester describes as role named name.
func centre(t *testing.T, tt *ui.Tester, role ui.Role, name string) (float32, float32) {
	t.Helper()
	n, ok := tt.AccessByRole(role, name)
	if !ok || n.Bounds.W <= 0 {
		t.Fatalf("no %q: %+v", name, tt.AccessAll())
	}
	return n.Bounds.X + n.Bounds.W/2, n.Bounds.Y + n.Bounds.H/2
}

// A work pressed on a kind's wall and let go once Explore's list was read again opens what was pressed, or nothing:
// the wall knows a work by its gallery and its address, not by its place in the gallery's list.
func TestKindWallPressOpensWhatWasPressed(t *testing.T) {
	for _, c := range []struct{ then, opens string }{{"Replacement", ""}, {"Work1", "https://gallery.example/Work1"}} {
		t.Run(c.then, func(t *testing.T) {
			a, _, tt := fixApp(t, fixGallery(1), page{"kind", "landing"})
			a.Reduce = true
			tt.Frame()
			tt.Advance(80 * time.Millisecond)
			x, y := centre(t, tt, ui.RoleButton, locales.ExploreWorkCard("Work1", "Gallery"))
			tt.Press(x, y)
			again := fixGallery(1)
			again[0].Works[0] = fixWork(c.then)
			a.ex.entries = again
			a.ex.derive()
			tt.Frame()
			tt.Release(x, y)
			tt.Frame()
			opened := ""
			if a.page.kind == "reader" {
				opened = a.page.id
			}
			if opened != c.opens {
				t.Errorf("let go after the list was read again, the wall opened %q, want %q", opened, c.opens)
			}
		})
	}
}

// Pointed at, a gallery's card turns its picks; while its title link is pressed it holds, so that letting go opens
// what was pressed, and it turns on a whole turn later. Let go once the list was read again under it, it opens
// nothing.
func TestExploreGalleryLinkHoldsWhilePressed(t *testing.T) {
	press := func(t *testing.T) (*App, *ui.Tester, float32, float32) {
		t.Helper()
		a, _, _ := fixApp(t, fixGallery(2), page{kind: "explore"})
		for _, w := range a.ex.works {
			a.ex.pics[workKey(w)] = fixPicture()
		}
		tt := ui.NewTester(func(c *ui.Context) { a.siteCard(c, &a.ex.entries[0], 400, 250, false) }, 600, 400)
		tt.SetScale(.25)
		tt.Frame()
		tt.Move(160, 155)
		tt.Advance(pickTurn - 110*time.Millisecond)
		x, y := centre(t, tt, ui.RoleButton, "Work1")
		tt.Press(x, y)
		return a, tt, x, y
	}
	t.Run("held", func(t *testing.T) {
		a, tt, x, y := press(t)
		tt.Advance(180 * time.Millisecond)
		if _, ok := tt.AccessByRole(ui.RoleButton, "Work2"); ok {
			t.Fatal("the card turned while its title link was pressed")
		}
		tt.Release(x, y)
		if a.next == nil || a.next.to != (page{"reader", "https://gallery.example/Work1"}) {
			t.Fatalf("letting go did not open the work pressed: %+v", a.next)
		}
		tt.Advance(pickTurn - 100*time.Millisecond)
		if _, ok := tt.AccessByRole(ui.RoleButton, "Work1"); !ok {
			t.Error("the card turned within a turn of its link let go")
		}
		// The next work's link comes in once the last one's has faded out (swapWords).
		tt.Advance(200*time.Millisecond + motion.FadeOut)
		if _, ok := tt.AccessByRole(ui.RoleButton, "Work2"); !ok {
			t.Error("the card did not turn on once its link was let go")
		}
	})
	t.Run("relisted", func(t *testing.T) {
		a, tt, x, y := press(t)
		again := fixGallery(2)
		again[0].Works[0] = fixWork("Replacement")
		a.ex.entries = again
		a.ex.derive()
		for _, w := range a.ex.works {
			a.ex.pics[workKey(w)] = fixPicture()
		}
		tt.Frame()
		tt.Release(x, y)
		if a.next != nil {
			t.Errorf("let go once the list was read again, the card opened %q", a.next.to.id)
		}
	})
}

// A gallery's card turns past works whose picture cannot show: the picture on it is always that of the work whose
// title and link it shows.
func TestExploreGalleryTurnsPastFailedPictures(t *testing.T) {
	a, _, _ := fixApp(t, fixGallery(3), page{kind: "explore"})
	e := &a.ex.entries[0]
	picks := a.ex.picks[e.ID]
	for _, w := range picks {
		p := fixPicture()
		if w.title == "Work2" {
			p = &exPic{done: true, list: a.ex.lists}
		}
		a.ex.pics[workKey(w)] = p
	}
	var shown *exPic
	var at int
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Size(240, 150).Children(func() {
			turn := a.turning(c, e.ID, picks, true)
			at, shown = turn.at, a.turned(c, e, turn, 1, 240, 150)
		})
	}, 500, 400)
	tt.SetScale(.125)
	tt.Frame()
	var seen []string
	for range 2 * len(picks) {
		tt.Advance(pickTurn)
		w := picks[at]
		if seen = append(seen, w.title); w.title == "Work2" || shown != a.ex.pics[workKey(w)] {
			t.Fatalf("the card turned to %q, showing another work's picture or none (turns %v)", w.title, seen)
		}
	}
	if !slices.Contains(seen, "Work3") {
		t.Errorf("the card did not turn past the work that cannot show: %v", seen)
	}
}

// A kind's index counts what stands on its wall, and the wall stands what the index counts: the works first in its
// order whose pictures cannot be had are left off, and a later one that can show comes in their place.
func TestKindWallStandsWhatItsIndexCounts(t *testing.T) {
	const batch = 16
	last := fmt.Sprintf("Work%d", batch+1)
	entries := append(fixGallery(batch+1), explore.Entry{ID: "other", Name: "Other", Kind: "site", Works: []explore.Post{fixWork("OtherWork")}})
	a, _, tt := fixApp(t, entries, page{"kind", "landing"})
	a.Reduce = true
	for _, w := range a.ex.kinds["landing"] {
		p := &exPic{done: true, list: a.ex.lists}
		if w.title == last || w.entry.ID == "other" {
			p = fixPicture()
		}
		a.ex.pics[workKey(w)] = p
	}
	kw := a.wall("landing")
	kw.only, kw.order, kw.shown = "gallery", nil, batch
	tt.SetSize(1600, 700)
	tt.Frame()
	tt.Advance(80 * time.Millisecond)
	if item, ok := tt.AccessByRole(ui.RoleRadio, locales.KindIndexItem("Gallery", 1)); !ok || !item.Checked {
		t.Fatalf("the gallery picked does not count its one work standing: %+v", tt.AccessAll())
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, locales.ExploreWorkCard("Work1", "Gallery")); ok {
		t.Error("a work whose picture cannot be had stands on the wall")
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, locales.ExploreWorkCard(last, "Gallery")); !ok {
		t.Error("the work that can show, past the first batch, does not come in")
	}
}

// A picture that could not be had is asked for again under the next list, the service answering as its own retry
// has it; till the answer comes it shows as none, so that a wall standing on it does not change meanwhile.
func TestExplorePictureAskedAgainUnderNextList(t *testing.T) {
	a := &App{ex: newExploreState(), opt: Options{Sync: true}}
	a.ex.entries = fixGallery(1)
	a.ex.derive()
	key := workKey(a.ex.works[0])
	asked := 0
	load := func() string { asked++; return "" }
	settle := func() {
		for _, f := range a.waiting {
			f()
		}
		a.waiting = nil
	}
	p := a.picture(key, false, false, load)
	settle()
	a.picture(key, false, false, load)
	settle()
	if !failed(p) || asked != 1 {
		t.Fatalf("under one list, a picture that cannot be had is asked for once: %d times", asked)
	}
	a.ex.entries = fixGallery(1)
	a.ex.derive()
	if q := a.picture(key, false, false, load); q != p || !failed(q) || asked != 2 {
		t.Fatalf("under the next list it is asked for again, showing as none meanwhile: asked %d times, as none %v", asked, failed(q))
	}
	settle()
	if a.picture(key, false, false, load); asked != 2 {
		t.Errorf("asked for again under the same list: %d times", asked)
	}
}

// A design site whose first screen the service has found cannot be taken, with no small capture to stand on, is
// left out as the design stream is built again; one with a small capture stays, and a gallery stands on its works.
func TestExploreSiteWithoutFirstScreenLeavesStream(t *testing.T) {
	entries := append([]explore.Entry{
		{ID: "gone", Name: "Gone", Kind: "site", HomeURL: "https://gone.example"},
		{ID: "small", Name: "Small", Kind: "site", HomeURL: "https://small.example"},
	}, fixGallery(1)...)
	a, _, _ := fixApp(t, entries, page{kind: "explore"})
	for i := range a.ex.entries {
		a.ex.pics[shotKey(&a.ex.entries[i])] = &exPic{done: true}
	}
	a.ex.pics["thumb:small"] = fixPicture()
	a.ex.derive()
	var ids []string
	for _, e := range a.ex.sites {
		ids = append(ids, e.ID)
	}
	if slices.Contains(ids, "gone") || !slices.Contains(ids, "small") || !slices.Contains(ids, "gallery") {
		t.Fatalf("the design stream built again: %v", ids)
	}
	tt := ui.NewTester(func(c *ui.Context) { a.siteStream(c, exGeometry{cw: 900}, true) }, 1000, 420)
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleArticle, "Gone"); ok {
		t.Error("a site with no first screen stands in the stream")
	}
	if _, ok := tt.AccessByRole(ui.RoleArticle, "Small"); !ok {
		t.Error("a site with its small capture is gone from the stream")
	}
}

// Just subscribed, the pill says 已订阅 till the pointer leaves it: a second click there does nothing. Pointed at
// again, it offers 取消订阅, and a click lets go.
func TestExploreSecondClickOnFreshPillKeepsSubscription(t *testing.T) {
	a, store, _ := fixApp(t, nil, page{})
	const home = "https://writer.example/"
	feed := home + "feed"
	e := &explore.Entry{ID: "writer", Name: "Writer", HomeURL: home, FeedURL: &feed}
	a.opt.Subscriptions = subscription.New(store, func() fetch.Fetch { return feedFor(e.Name, home) }, nil, nil)
	var b ui.Rect
	tt := ui.NewTester(func(c *ui.Context) {
		for len(a.waiting) > 0 {
			w := a.waiting
			a.waiting = nil
			for _, fn := range w {
				fn()
			}
		}
		b = a.follow(c, e, "fix").LayoutBounds()
	}, 640, 300)
	tt.Frame()
	tt.Advance(220 * time.Millisecond)
	x, y := b.X+18, b.Y+b.H/2
	tt.Move(x, y)
	tt.ClickAt(x, y)
	tt.Frame()
	if a.subscribedSource(e) == "" || !tt.HasText(locales.ExploreFollowed()) {
		t.Fatalf("the first click did not subscribe: %q", a.subscribedSource(e))
	}
	tt.Advance(60 * time.Millisecond)
	tt.ClickAt(x, y)
	tt.Frame()
	if a.subscribedSource(e) == "" {
		t.Fatal("a second click on 已订阅 let go")
	}
	tt.Move(x, y+200)
	tt.Advance(400 * time.Millisecond)
	x, y = b.X+18, b.Y+b.H/2
	tt.Move(x, y)
	tt.Advance(400 * time.Millisecond)
	if !tt.HasText(locales.CommonUnfollow()) {
		t.Fatal("pointed at again, the pill does not offer 取消订阅")
	}
	tt.ClickAt(x, y)
	tt.Frame()
	if a.subscribedSource(e) != "" {
		t.Error("a click on 取消订阅 did not let go")
	}
}

// An entry stands for the source subscribed to its own feed, however the address is spelled, and never for one
// subscribed to another feed of the same site (a gallery's section and the whole); one with no feed of its own
// stands for one of its site, and one naming its source for that one.
func TestExploreEntryStandsForItsOwnFeed(t *testing.T) {
	a, _, _ := fixApp(t, nil, page{})
	const home = "https://gallery.example/"
	section, whole, spelled := home+"portfolio/feed", home+"feed", "https://www.gallery.example/feed/"
	a.lib.Sources = []library.Source{{SourceSnapshot: library.SourceSnapshot{ID: "section", HomeURL: home}, FeedURL: &section, Subscribed: true}}
	e := &explore.Entry{ID: "whole", HomeURL: home, FeedURL: &whole}
	if got := a.subscribedSource(e); got != "" {
		t.Errorf("the whole site stands for its section's source %q", got)
	}
	if got := a.entryPage(e); got != (page{"author", "explore:whole"}) {
		t.Errorf("the whole site opens another feed's author page: %+v", got)
	}
	a.lib.Sources = append(a.lib.Sources, library.Source{SourceSnapshot: library.SourceSnapshot{ID: "whole", HomeURL: home}, FeedURL: &spelled, Subscribed: true})
	if got := a.subscribedSource(e); got != "whole" {
		t.Errorf("the source of the same feed spelled otherwise is not the entry's: %q", got)
	}
	if got := a.subscribedSource(&explore.Entry{ID: "site", HomeURL: "https://www.gallery.example"}); got != "section" {
		t.Errorf("an entry with no feed does not stand for a source of its site: %q", got)
	}
	named := "whole"
	if got := a.subscribedSource(&explore.Entry{ID: "named", HomeURL: "https://elsewhere.example", FeedURL: &section, SubscribedSourceID: &named}); got != "whole" {
		t.Errorf("the source an entry names does not come first: %q", got)
	}
}

// The lead never shows the work 首页 opens on, however few the works: that one stands first among the frames, and
// the lead takes up to five of the rest.
func TestExploreLeadLeavesHomeWorkOut(t *testing.T) {
	for _, n := range []int{1, 2, 5, 6, 8, 14} {
		ex := newExploreState()
		ex.entries = fixGallery(n)
		ex.derive()
		home := exampleOf(ex.entries)
		if len(ex.frames) == 0 || ex.frames[0].url != home.post.URL {
			t.Errorf("%d works: 首页's work is not the first frame", n)
		}
		if len(ex.leads) != min(5, n-1) || slices.ContainsFunc(ex.leads, func(w exWork) bool { return w.url == home.post.URL }) {
			t.Errorf("%d works: the lead has %d works, 首页's among them or not five of the rest", n, len(ex.leads))
		}
		if want := min(8, 1+max(0, n-6)); len(ex.frames) != want {
			t.Errorf("%d works: %d frames, want %d", n, len(ex.frames), want)
		}
	}
}

// The first momentum after the fingers lift hands the swipe to the spring at once, at the pull and the speed the
// fingers left it with; the rest of the momentum is no drag.
func TestExploreSwipeMomentumHandsOver(t *testing.T) {
	a := &App{ex: newExploreState()}
	g := exGeometry{w: 900}
	now := time.Now()
	a.exploreWheel(ui.InputEvent{Kind: ui.InputScroll, Time: now, Precise: true, DX: 36}, g)
	speed := a.ex.sw.speed
	lift := now.Add(20 * time.Millisecond)
	for i, dx := range []float32{50, 40} {
		a.exploreWheel(ui.InputEvent{Kind: ui.InputScroll, Time: lift.Add(time.Duration(i) * 16 * time.Millisecond), Precise: true, Momentum: true, DX: dx}, g)
	}
	if s := a.ex.sw; s.x != 36 || s.speed != speed || !s.release.Equal(lift) {
		t.Errorf("after the fingers lifted: pull %g, speed %g (was %g), handed over %v after the lift", s.x, s.speed, speed, s.release.Sub(lift))
	}
}

// Through its door a kind's works take the pointer only once they show: a click on the wall before they come in
// opens nothing, and one once they are in opens the work; Esc goes back at once.
func TestKindWorksTakeThePointerOnceTheyShow(t *testing.T) {
	door := func(t *testing.T) (*App, *ui.Tester) {
		t.Helper()
		a, _, tt := fixApp(t, fixGallery(1), page{kind: "explore"})
		tt.Frame()
		a.Press("kind:landing")
		tt.Frame()
		tt.Advance(34 * time.Millisecond)
		if a.page != (page{"kind", "landing"}) || tt.Now().Sub(a.movedAt) >= motion.Unfold.After {
			t.Fatalf("not on the wall before its works come in: %+v, %v", a.page, tt.Now().Sub(a.movedAt))
		}
		return a, tt
	}
	t.Run("click", func(t *testing.T) {
		a, tt := door(t)
		tt.ClickAt(380, 220)
		tt.Frame()
		if a.page.kind == "reader" {
			t.Fatalf("a click before the works came in opened %s", a.page.id)
		}
		tt.Advance(time.Second)
		tt.ClickAt(centre(t, tt, ui.RoleButton, locales.ExploreWorkCard("Work1", "Gallery")))
		tt.Frame()
		if a.page.kind != "reader" {
			t.Errorf("come in, the work does not open: %+v", a.page)
		}
	})
	t.Run("escape", func(t *testing.T) {
		a, tt := door(t)
		tt.Key(0, ui.KeyEscape)
		tt.Frame()
		if a.page != (page{kind: "explore"}) {
			t.Errorf("Esc before the works came in did not go back: %+v", a.page)
		}
	})
	t.Run("index", func(t *testing.T) {
		entries := append(fixGallery(2), explore.Entry{ID: "other", Name: "Other", Kind: "site", Works: []explore.Post{fixWork("OtherWork")}})
		a, _, tt := fixApp(t, entries, page{kind: "explore"})
		tt.Frame()
		a.Press("kind:landing")
		tt.Frame()
		tt.Advance(34 * time.Millisecond)
		item := locales.KindIndexItem("Other", 1)
		tt.ClickAt(centre(t, tt, ui.RoleRadio, item))
		tt.Frame()
		if kw := a.wall("landing"); kw.only != "" {
			t.Fatalf("a click on the index before it came in picked %q", kw.only)
		}
		tt.Advance(time.Second)
		tt.ClickAt(centre(t, tt, ui.RoleRadio, item))
		tt.Frame()
		if kw := a.wall("landing"); kw.only != "other" {
			t.Errorf("come in, the index does not pick: %q", kw.only)
		}
	})
}

// A placeholder breathes only while it shows and its picture is on its way: a work laid out unseen, as a kind's page
// is behind a door the pointer rests on, asks for neither its picture nor frames, even with its picture on its way;
// one that shows, waiting, keeps them coming.
func TestKindWaitingBreathesOnlyWhereItShows(t *testing.T) {
	entries := fixGallery(1)
	w := exWork{entry: &entries[0], index: 0, title: "Work1", url: entries[0].Works[0].URL}
	for _, c := range []struct {
		name            string
		unseen, waiting bool
	}{{"unseen", true, false}, {"unseen waiting", true, true}, {"waiting", false, true}} {
		t.Run(c.name, func(t *testing.T) {
			a := &App{ex: newExploreState(), opt: Options{Sync: true}}
			if c.waiting {
				a.ex.pics[workKey(w)] = &exPic{} // on its way
			}
			tt := ui.NewTester(func(ctx *ui.Context) {
				tile := func() { a.kindTile(ctx, "landing", w, wallLooks["landing"], 160, 200) }
				if c.unseen {
					a.unseen(func() { ui.Box(ctx).Invisible().Children(tile) })
				} else {
					tile()
				}
			}, 400, 300)
			tt.SetScale(.125)
			tt.Frame()
			tt.Advance(2 * time.Second)
			if c.unseen && (!c.waiting && len(a.ex.pics) != 0 || tt.FramePending()) {
				t.Error("a work laid out unseen asks for its picture or for frames")
			}
			if !c.unseen && !tt.FramePending() {
				t.Error("a work that shows, waiting for its picture, does not breathe")
			}
		})
	}
}

// Resting on a door, the kind's page is laid out unseen behind it; once the door's act has settled, nothing asks for
// frames.
func TestKindWallBehindDoorAsksNoFrames(t *testing.T) {
	a, _, tt := fixApp(t, fixGallery(17), page{kind: "explore"})
	a.ex.scroll.Y = 500
	tt.Frame()
	tt.Advance(time.Second)
	tt.Move(centre(t, tt, ui.RoleButton, locales.KindLanding()))
	tt.Advance(3 * time.Second)
	if a.wall("landing").held.IsZero() {
		t.Fatal("the door was not rested on")
	}
	if tt.FramePending() {
		t.Error("resting on a door, frames keep coming after its act settled")
	}
}

// Works' pictures come eight at a time. One whose turn comes once the page that asked for it is no longer on gives
// its place up without loading, to be asked for again when a page wants it; asked for under the page on, it loads;
// let go of by a list read again, it does not.
func TestExploreQueuedPictureLoadsOnlyForItsPage(t *testing.T) {
	posted := make(chan func(), 64)
	a := &App{ex: newExploreState(), opt: Options{Post: func(f func()) { posted <- f }}}
	a.page = page{"kind", "landing"}
	// The window's thread runs what the jobs post here, for at most within, till done says so.
	pumpFor := func(within time.Duration, done func() bool) bool {
		for end := time.Now().Add(within); time.Now().Before(end); {
			select {
			case f := <-posted:
				f()
			case <-time.After(5 * time.Millisecond):
			}
			if done() {
				return true
			}
		}
		return false
	}
	pump := func(done func() bool) bool { return pumpFor(2*time.Second, done) }
	started, release := make(chan struct{}, 16), make(chan struct{})
	defer close(release)
	for i := range cap(a.ex.loads) {
		a.picture(fmt.Sprintf("work:wall-%d", i), true, false, func() string {
			started <- struct{}{}
			<-release
			return ""
		})
	}
	if !pump(func() bool { return len(started) == cap(a.ex.loads) }) {
		t.Fatalf("the first eight did not take the eight places: %d", len(started))
	}
	loaded := make(chan struct{}, 2)
	queued := func() string { loaded <- struct{}{}; return "" }
	a.picture("work:queued", true, false, queued)
	a.page = page{kind: "home"}
	release <- struct{}{}
	if !pump(func() bool { return a.ex.pics["work:queued"] == nil }) {
		t.Fatal("the picture of a page left neither loaded nor gave its place up")
	}
	if len(loaded) > 0 {
		t.Error("a picture loaded for a page left")
	}
	a.page = page{"kind", "landing"}
	a.picture("work:queued", true, false, queued)
	if !pump(func() bool { return len(loaded) > 0 }) {
		t.Error("asked for again under the page on, the picture does not load")
	}
	forgotten := make(chan struct{}, 1)
	a.picture("work:forgotten", true, false, func() string { forgotten <- struct{}{}; return "" })
	a.ex.derive() // a list that does not hold it
	if pumpFor(300*time.Millisecond, func() bool { return len(forgotten) > 0 }) {
		t.Error("a picture the list let go of loaded")
	}
}

// On a kind's wall a work asks for its picture once it comes within 600 of the window, not before.
func TestKindWallAsksNearTheWindowOnly(t *testing.T) {
	a, _, tt := fixApp(t, fixGallery(16), page{"kind", "landing"})
	a.Reduce = true
	tt.SetSize(1280, 400)
	tt.Frame()
	tt.Advance(100 * time.Millisecond)
	asked := func(title string) bool {
		i := slices.IndexFunc(a.ex.works, func(w exWork) bool { return w.title == title })
		return i >= 0 && a.ex.pics[workKey(a.ex.works[i])] != nil
	}
	if !asked("Work1") || asked("Work16") {
		t.Fatalf("the first row asked %v, the last %v", asked("Work1"), asked("Work16"))
	}
	kw := a.wall("landing")
	kw.scroll.Y = kw.scroll.MaxY
	tt.Frame()
	tt.Advance(100 * time.Millisecond)
	if !asked("Work16") {
		t.Error("scrolled near, the last row did not ask for its pictures")
	}
}

// A list read again lets go of the pictures of works it no longer shows, and keeps those it does.
func TestExploreRelistLetsGoOfPictures(t *testing.T) {
	a := &App{ex: newExploreState(), opt: Options{Sync: true}}
	var raw bytes.Buffer
	if err := png.Encode(&raw, image.NewRGBA(image.Rect(0, 0, 64, 48))); err != nil {
		t.Fatal(err)
	}
	data := "data:image/png;base64," + base64.StdEncoding.EncodeToString(raw.Bytes())
	entries := fixGallery(3)
	for i := range entries[0].Works {
		entries[0].Works[i].Image = fmt.Sprintf("https://pix.example/%d", i)
	}
	a.ex.entries = entries
	a.ex.derive()
	for _, w := range a.ex.works {
		a.picture(workKey(w), false, false, func() string { return data })
	}
	for _, f := range a.waiting {
		f()
	}
	a.waiting = nil
	again := fixGallery(3)
	again[0].Works = again[0].Works[:1]
	again[0].Works[0].Image = entries[0].Works[0].Image
	a.ex.entries = again
	a.ex.derive()
	for i, w := range entries[0].Works {
		if p := a.ex.pics[workPicKey("gallery", w.URL, w.Image)]; (p != nil && p.bmp != nil) != (i == 0) {
			t.Errorf("work %d: kept %v", i, p != nil)
		}
	}
}

// A writer's ground is kept at one size of each kind: baked at a new size, it lets the last go; a list without the
// writer lets them all go.
func TestExploreGroundKeptAtOneSize(t *testing.T) {
	a, _, _ := fixApp(t, []explore.Entry{{ID: "writer", Kind: "blog", Name: "Writer",
		Posts: []explore.Post{{Title: "Post", URL: "https://writer.example/post"}}}}, page{kind: "explore"})
	e := &a.ex.entries[0]
	grounds := func() []string {
		var out []string
		for k := range maps.Keys(a.ex.pics) {
			if strings.HasPrefix(k, "ground:") {
				out = append(out, k)
			}
		}
		slices.Sort(out)
		return out
	}
	a.ground(e, groundCover, 300, 200)
	a.ground(e, groundStory, 400, 300)
	a.ground(e, groundCover, 340, 200)
	got := grounds()
	if len(got) != 2 || !strings.HasSuffix(got[0], ":352x208") || !strings.HasSuffix(got[1], ":400x304") {
		t.Errorf("grounds kept: %v", got)
	}
	a.ex.entries = nil
	a.ex.derive()
	if got := grounds(); len(got) != 0 {
		t.Errorf("a list without the writer keeps their grounds: %v", got)
	}
}

// While the sidebar moves, a writer's ground is the one baked last, whatever size its box asks for: baked at every
// step, it would hold up the frames. At rest it is baked for its box, the last showing in its place until it is.
func TestExploreGroundHeldWhileSidebarMoves(t *testing.T) {
	a, _, _ := fixApp(t, []explore.Entry{{ID: "writer", Kind: "blog", Name: "Writer",
		Posts: []explore.Post{{Title: "Post", URL: "https://writer.example/post"}}}}, page{kind: "explore"})
	e := &a.ex.entries[0]
	grounds := func() []string {
		var out []string
		for k := range maps.Keys(a.ex.pics) {
			if strings.HasPrefix(k, "ground:0:") { // a cover's: the page shows a story's too
				out = append(out, k)
			}
		}
		slices.Sort(out)
		return out
	}
	first := a.ground(e, groundCover, 300, 200)
	a.side.moving = true
	if g := a.ground(e, groundCover, 340, 200); g != first {
		t.Error("moving, the ground asked for another size is not the one baked last")
	}
	if got := grounds(); len(got) != 1 || !strings.HasSuffix(got[0], ":304x208") {
		t.Errorf("moving, grounds kept: %v", got)
	}
	a.side.moving = false
	a.ground(e, groundCover, 340, 200)
	if got := grounds(); len(got) != 1 || !strings.HasSuffix(got[0], ":352x208") {
		t.Errorf("at rest, grounds kept: %v", got)
	}
	// One baked over the last comes in over it: the last under it until it has, then let go.
	was := &exPic{done: true, bmp: ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 1, 1)))}
	p := &exPic{done: true, bmp: ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 1, 1))), was: was}
	if p.under(0.5) != was || p.under(1) != nil || p.was != nil {
		t.Error("the ground baked before is not under the new one only while it comes in")
	}
	if baking := (&exPic{was: was}); baking.shown() != was {
		t.Error("while it is baked, the ground baked before does not stand in for it")
	}
}

// A door's pass starts over as the pointer comes back onto it, even midway; resting on it, it runs once.
func TestDoorPassStartsOverOnReturn(t *testing.T) {
	a := &App{}
	on := float32(0)
	var act, fade float32
	tt := ui.NewTester(func(c *ui.Context) { act, fade = a.doorAct(c, ui.Box(c), "motion", on) }, 200, 100)
	tt.Frame()
	on = 1
	tt.Frame()
	tt.Advance(400 * time.Millisecond)
	on = 0
	tt.Frame()
	tt.Advance(150 * time.Millisecond)
	if act <= 0.1 || fade <= 0 {
		t.Fatalf("the pass did not get midway: act %g, fade %g", act, fade)
	}
	on = 1
	tt.Frame()
	if act > 0.1 {
		t.Errorf("back on the door midway, the pass goes on from %g", act)
	}
	tt.Advance(motion.DoorPass + 500*time.Millisecond)
	if act != 1 {
		t.Fatalf("the pass did not run through: %g", act)
	}
	tt.Advance(3 * time.Second)
	if act != 1 || tt.FramePending() {
		t.Errorf("resting on the door, the pass ran again: act %g", act)
	}
}

// Back by the keys from a post opened from a writer's cover, the focus goes to that cover's link, not to the same
// post on the front page, and the page stays where it was.
func TestExploreFocusGoesBackToTheOpener(t *testing.T) {
	p := explore.Post{Title: "Duplicate opener", URL: "https://writer.example/article"}
	a, _, tt := fixApp(t, []explore.Entry{{ID: "writer", Kind: "blog", Name: "Writer", HomeURL: "https://writer.example/", Posts: []explore.Post{p}}}, page{kind: "explore"})
	a.Reduce, a.warming, a.ex.room = true, true, writing
	tt.Frame()
	a.ex.scroll.Y = a.ex.scroll.MaxY
	tt.Frame()
	tt.Advance(70 * time.Millisecond)
	links := func() []ui.AccessInfo {
		var out []ui.AccessInfo
		for _, n := range tt.AccessAll() {
			if n.Name == p.Title && n.Role == ui.RoleButton {
				out = append(out, n)
			}
		}
		slices.SortFunc(out, func(x, y ui.AccessInfo) int { return int(x.Bounds.Y - y.Bounds.Y) })
		return out
	}
	shown := links()
	if len(shown) < 2 || shown[len(shown)-1].Bounds.Y < 150 {
		t.Fatalf("the post is not shown on the front page and on the cover: %+v", shown)
	}
	cover, scroll := shown[len(shown)-1].Bounds, a.ex.scroll.Y
	tt.ClickAt(cover.X+cover.W/2, cover.Y+min(22, cover.H/2))
	tt.Frame()
	if a.page != (page{"reader", p.URL}) {
		t.Fatalf("the cover's link did not open the post: %+v", a.page)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	tt.Advance(100 * time.Millisecond)
	if a.ex.scroll.Y < scroll-1 {
		t.Errorf("back, the page moved from %g to %g", scroll, a.ex.scroll.Y)
	}
	if back := links(); len(back) == 0 || !back[len(back)-1].Focused || back[0].Focused {
		t.Errorf("back, the focus is not on the cover's link: %+v", back)
	}
}

// A writer's cover, and the ground baked from it, stand on the picture of the post the page lists, also once the feed
// lists a newer one first: the newer post's picture is neither asked for nor kept under the listed one's.
func TestWriterCoverStandsOnTheListedPost(t *testing.T) {
	dir := t.TempDir()
	for name, data := range map[string]string{
		"catalog.json": `[{"id":"writer","kind":"blog","homeURL":"https://writer.example","feedURL":"https://writer.example/feed"}]`,
		"seed.json": `{"https://writer.example/feed":{"posts":[{"title":"New","url":"https://writer.example/new"},{"title":"Old","url":"https://writer.example/old"}],` +
			`"pictures":{"https://writer.example/new":["https://writer.example/new.png"],"https://writer.example/old":["https://writer.example/old.png"]}}}`,
	} {
		must(t, os.WriteFile(filepath.Join(dir, name), []byte(data), 0o600))
	}
	var raw bytes.Buffer
	must(t, png.Encode(&raw, image.NewRGBA(image.Rect(0, 0, 700, 96))))
	asked := make(chan string, 4)
	svc := explore.New(explore.Options{Resources: dir, Cache: filepath.Join(dir, "cache.json"),
		Fetch: func(_ context.Context, url string, _ func(string) bool, _ int) (*fetch.Response, error) {
			asked <- url
			return &fetch.Response{URL: url, Status: 200, Type: "image/png", Body: raw.Bytes()}, nil
		}})
	t.Cleanup(svc.Stop)
	a := &App{ex: newExploreState(), opt: Options{Sync: true, Explore: svc}}
	listed := &explore.Entry{ID: "writer", Kind: "blog", Posts: []explore.Post{{Title: "Old", URL: "https://writer.example/old"}}}
	p, g := a.fullShot(listed), a.ground(listed, groundStory, 250, 200)
	for _, f := range a.waiting {
		f()
	}
	if p.bmp == nil || g.bmp == nil {
		t.Fatalf("no cover (%v) or ground (%v)", p.bmp != nil, g.bmp != nil)
	}
	if len(asked) == 0 {
		t.Fatal("no picture asked for")
	}
	for len(asked) > 0 {
		if url := <-asked; url != "https://writer.example/old.png" {
			t.Errorf("the listed post's cover or ground stands on %s", url)
		}
	}
}

// A work turned to on the lead comes in over the last from when its picture is here, not from when it turned: one
// whose picture was still on its way showed at once, its fade spent before it could show.
func TestCoveredWaitsForItsPicture(t *testing.T) {
	ls := []layer{{pic: 0}}
	var shows []float32
	here := false
	tt := ui.NewTester(func(c *ui.Context) {
		ls, shows = covered(c, ls, 2, func(pic int) bool { return pic == 0 || here })
		ui.Box(c).Size(10, 10)
	}, 20, 20)
	tt.Frame()
	ls = over(ls, 1, tt.Now(), false)
	tt.Advance(2 * motion.PictureIn)
	tt.Frame()
	if len(shows) != 2 || shows[0] != 1 || shows[1] != 0 {
		t.Fatalf("its picture on its way, the last shows whole and it not at all: %v", shows)
	}
	here = true
	tt.Frame()
	tt.Advance(motion.PictureIn / 3)
	tt.Frame()
	if k := shows[len(shows)-1]; k <= 0 || k >= 1 {
		t.Fatalf("its picture here, it fades in from then: %v", shows)
	}
}
