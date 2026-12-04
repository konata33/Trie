package app

import (
	"image"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"trie/internal/explore"
	"trie/internal/library"
	"trie/internal/locales"
	"trie/internal/motion"
)

// Under the design room's front page, a door for each kind the galleries
// shelve works under; a door opens the kind's wall of works, newest first,
// whose way back is 探索, under its tab; Esc goes back, the focus on the
// door. A work opened from the wall goes back to it.
func TestExploreKinds(t *testing.T) {
	a, _ := newExploreApp(t, nil)
	tt := exploreTester(a)
	toExplore(t, a, tt)
	ex := a.ex
	works := ex.kinds["landing"]
	if len(works) == 0 {
		t.Fatalf("One Page Love shelves its works under landing: %v", len(ex.kinds))
	}
	for i := 1; i < len(works); i++ {
		if exTime(works[i].publishedAt) > exTime(works[i-1].publishedAt) {
			t.Fatal("a kind's works, newest first")
		}
	}
	if _, ok := tt.AccessByRole(ui.RoleNavigation, "按要做的东西找"); !ok {
		t.Fatal("the doors stand under the front page")
	}
	ex.scroll.Y = 500
	tt.Frame()
	rest(tt)
	must(t, tt.Click("落地页"))
	rest(tt)
	if a.page != (page{"kind", "landing"}) || a.tabOf() != "explore" || backLabel(a, a.backTo()) != "探索" {
		t.Fatalf("the door opens its wall, under 探索: %+v %q", a.page, a.tabOf())
	}
	if _, ok := tt.AccessByRole(ui.RoleHeading, "落地页"); !ok {
		t.Fatal("the wall names its kind")
	}
	// A work opened from the wall goes back to it.
	first := works[0]
	a.kbd = true
	ex.focus = "post:" + first.url
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	rest(tt)
	if a.page.kind != "reader" || backLabel(a, a.backTo()) != "落地页" {
		t.Fatalf("a work opens in the reader, its way back the wall: %+v", a.page)
	}
	tt.Key(0, ui.KeyEscape)
	rest(tt)
	if a.page != (page{"kind", "landing"}) {
		t.Fatalf("back to the wall: %+v", a.page)
	}
	// Esc leaves the wall for Explore, the focus on its door.
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.page != (page{kind: "explore"}) || !tt.Focused("落地页") {
		t.Fatalf("Esc goes back to the door: %+v", a.page)
	}
}

// A kind's page indexes the galleries its works come from, each with how many
// of its works stand on the wall, 综合 first and picked. One picked, the wall
// shows its works alone; picked again, or Esc, all of them; Esc then leaves.
// Through the door again, all of them.
func TestKindIndex(t *testing.T) {
	a, _ := newExploreApp(t, nil)
	tt := exploreTester(a)
	toExplore(t, a, tt)
	ex := a.ex
	ex.scroll.Y = 500
	tt.Frame()
	rest(tt)
	must(t, tt.Click("字体"))
	rest(tt)
	if _, ok := tt.AccessByRole(ui.RoleRadioGroup, "来源"); !ok {
		t.Fatal("no index of the galleries")
	}
	// Offline, no picture can be had: the wall stands every work, waiting, and the index counts them all.
	by := map[string]int{}
	for _, w := range ex.kinds["type"] {
		by[w.entry.Name]++
	}
	name := "Letterform Archive"
	all, one := locales.KindIndexItem("综合", len(ex.kinds["type"])), locales.KindIndexItem(name, by[name])
	if len(by) < 2 || !checked(tt, all) {
		t.Fatalf("%q is not picked first: %q", all, picked(tt))
	}
	// Picked from a wall of more works than the gallery has, as the wall builds.
	must(t, tt.Click(one))
	rest(tt)
	kw := a.wall("type")
	if !checked(tt, one) || len(kw.order) != by[name] || slices.ContainsFunc(kw.order, func(w exWork) bool { return w.entry.Name != name }) {
		t.Fatalf("picked %q, the wall shows %d works, not %s's %d alone", picked(tt), len(kw.order), name, by[name])
	}
	must(t, tt.Click(one))
	rest(tt)
	if !checked(tt, all) || len(kw.order) != len(ex.kinds["type"]) {
		t.Fatalf("picked again, the wall shows %d works, not all", len(kw.order))
	}
	must(t, tt.Click(one))
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	rest(tt)
	if a.page != (page{"kind", "type"}) || !checked(tt, all) {
		t.Fatalf("Esc shows all again first: %+v", a.page)
	}
	tt.Key(0, ui.KeyEscape)
	rest(tt)
	if a.page != (page{kind: "explore"}) {
		t.Fatalf("Esc then leaves: %+v", a.page)
	}
	// Back from a work and picked again by the pointer, the wall's first work unfolds from its first instant.
	must(t, tt.Click("字体"))
	rest(tt)
	a.kbd, ex.focus = true, "post:"+kw.order[0].url
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	rest(tt)
	if a.page.kind != "reader" {
		t.Fatalf("the work did not open: %+v", a.page)
	}
	tt.Key(0, ui.KeyEscape)
	rest(tt)
	a.kbd = false
	must(t, tt.Click(one))
	tt.Frame()
	rest(tt)
	if !checked(tt, one) {
		t.Fatalf("picked after coming back from a work: %q", picked(tt))
	}
	tt.Key(0, ui.KeyEscape)
	rest(tt)
	tt.Key(0, ui.KeyEscape)
	rest(tt)
	kw.only = ex.kinds["type"][0].entry.ID
	must(t, tt.Click("字体"))
	rest(tt)
	if !checked(tt, all) {
		t.Fatal("through the door again, the wall shows all of them")
	}
}

// With more galleries than its width holds, each keeps its face and the index scrolls sideways under a sideways
// scroll, an up-and-down one reading on down the wall; one picked partly past the edge comes into view; held at the
// page's top, under the window's drag strip, it is picked there as anywhere.
func TestKindIndexScrolls(t *testing.T) {
	a, _ := newExploreApp(t, nil)
	tt := exploreTester(a)
	toExplore(t, a, tt)
	must(t, tt.Click("字体"))
	rest(tt)
	tt.SetSize(900, 850)
	rest(tt)
	kw := a.wall("type")
	if kw.strip.MaxX <= 0 {
		t.Fatal("the index holds every gallery at 900 wide: their faces are gone")
	}
	by, names := map[string]int{}, []string{}
	for _, w := range kw.all {
		if by[w.entry.Name] == 0 {
			names = append(names, w.entry.Name)
		}
		by[w.entry.Name]++
	}
	group, _ := tt.AccessByRole(ui.RoleRadioGroup, "来源")
	x, y := group.Bounds.X+200, group.Bounds.Y+24
	tt.Scroll(x, y, 2000, 0)
	rest(tt)
	if kw.strip.X != kw.strip.MaxX || kw.scroll.Y != 0 {
		t.Fatalf("scrolled sideways, the index is at %v of %v, the wall at %v", kw.strip.X, kw.strip.MaxX, kw.scroll.Y)
	}
	cut := ""
	for _, n := range names {
		if r, _ := tt.AccessByRole(ui.RoleRadio, locales.KindIndexItem(n, by[n])); r.Bounds.X < group.Bounds.X && r.Bounds.X+r.Bounds.W > group.Bounds.X+8 {
			cut = locales.KindIndexItem(n, by[n])
		}
	}
	if cut == "" {
		t.Fatal("no gallery partly past the index's left edge")
	}
	must(t, tt.Click(cut))
	rest(tt)
	if r, _ := tt.AccessByRole(ui.RoleRadio, cut); !checked(tt, cut) || r.Bounds.X < group.Bounds.X-0.5 {
		t.Fatalf("%q picked partly past the edge stays there: %+v", cut, r.Bounds)
	}
	at := kw.strip.X
	tt.Scroll(x, y, 0, 160)
	rest(tt)
	if kw.scroll.Y != 160 || kw.strip.X != at {
		t.Fatalf("scrolled down over the index, the wall is at %v, the index at %v", kw.scroll.Y, kw.strip.X)
	}
	must(t, tt.Click(cut))
	rest(tt)
	if all := locales.KindIndexItem("综合", len(kw.all)); !checked(tt, all) {
		t.Fatalf("held at the top, %q picked again is not all of them: %q", cut, picked(tt))
	}
}

// checked reports whether the radio named name is picked.
func checked(tt *ui.Tester, name string) bool {
	r, ok := tt.AccessByRole(ui.RoleRadio, name)
	return ok && r.Checked
}

// picked is the name of the radio picked.
func picked(tt *ui.Tester) string {
	for _, r := range tt.AccessAll() {
		if r.Role == ui.RoleRadio && r.Checked {
			return r.Name
		}
	}
	return ""
}

// A gallery picked by the pointer with the wall read down, the wall left goes out of focus where it stood while the
// page goes back up under the index and the one picked comes in (DESIGN.md 同级切换), and is gone once out.
func TestKindWallLeftGoesWhereItStood(t *testing.T) {
	a, _ := newExploreApp(t, nil)
	tt := exploreTester(a)
	toExplore(t, a, tt)
	must(t, tt.Click("字体"))
	rest(tt)
	kw := a.wall("type")
	tt.Scroll(700, 500, 0, 900)
	rest(tt)
	tt.Scroll(700, 500, 0, -100) // the index comes back down
	rest(tt)
	was, left := kw.scroll.Y, kw.shows
	g := kw.all[0].entry
	n := 0
	for _, w := range kw.all {
		if w.entry == g {
			n++
		}
	}
	must(t, tt.Click(locales.KindIndexItem(g.Name+map[bool]string{true: g.Host}[g.Name == ""], n)))
	if kw.only != g.ID || len(kw.gone) != 1 || kw.gone[0].gen != left.gen || kw.gone[0].gen == kw.gen {
		t.Fatalf("picked %q: the wall left is not going (%d going)", kw.only, len(kw.gone))
	}
	if up := was - kw.scroll.Y; was <= kindIndexTop || kw.gone[0].up != up {
		t.Fatalf("the page went up from %v to %v; the wall left moved %v the other way", was, kw.scroll.Y, kw.gone[0].up)
	}
	tt.Advance(motion.Side.Crossing().Out + 50*time.Millisecond)
	if len(kw.gone) != 0 {
		t.Fatal("the wall left is not let go once out")
	}
}

// A site two galleries featured stands on its kind's wall once, as the newer
// feature; the older one still knows its kind, for a keep of it.
func TestKindWallOnce(t *testing.T) {
	at := func(d string) *string { v := "2026-11-" + d + "T08:00:00.000Z"; return &v }
	ex := &exploreState{entries: []explore.Entry{
		{ID: "a", Kind: "site", Works: []explore.Post{
			{Title: "Ilnaz Khasanshin", URL: "a/ilnaz", PublishedAt: at("10"), Kinds: []string{"portfolio"}},
			{Title: "Jungle", URL: "a/jungle", PublishedAt: at("06"), Kinds: []string{"portfolio"}},
		}},
		{ID: "b", Kind: "site", Works: []explore.Post{
			{Title: "ilnaz khasanshin ", URL: "b/ilnaz", PublishedAt: at("15"), Kinds: []string{"portfolio"}},
		}},
	}}
	ex.derive()
	var got []string
	for _, w := range ex.kinds["portfolio"] {
		got = append(got, w.url)
	}
	if want := []string{"b/ilnaz", "a/jungle"}; !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	if !slices.Equal(ex.kindOf["a/ilnaz"], []string{"portfolio"}) {
		t.Fatalf("the older feature keeps its kind: %v", ex.kindOf["a/ilnaz"])
	}
}

// Through a door Explore goes on, inert and unread, while it goes out of
// focus over the door's ground, and is let go once gone, rather than left
// to a copy that would lay its text out anew. On the wall, the pointer
// resting on the way back marks it, for Explore to be laid out unseen.
func TestDoorLeave(t *testing.T) {
	a, _ := newExploreApp(t, nil)
	tt := exploreTester(a)
	toExplore(t, a, tt)
	a.ex.scroll.Y = 500
	tt.Frame()
	rest(tt)
	must(t, tt.Click("落地页"))
	tt.Advance(50 * time.Millisecond)
	if l := a.left; l == nil || l.page != (page{kind: "explore"}) {
		t.Fatalf("Explore goes on as the door opens: %+v", a.left)
	}
	if _, ok := tt.AccessByRole(ui.RoleNavigation, "按要做的东西找"); ok {
		t.Fatal("the page left is not read out")
	}
	tt.Advance(motion.FollowFor)
	if a.left != nil {
		t.Fatalf("Explore is let go once gone: %+v", a.left)
	}
	rest(tt)
	if a.page != (page{"kind", "landing"}) {
		t.Fatalf("on the wall: %+v", a.page)
	}
	kw := a.wall("landing")
	// The way back: the button named 探索 in the content area, not the sidebar's tab.
	var way ui.Rect
	for _, n := range tt.AccessAll() {
		if n.Role == ui.RoleButton && n.Name == "探索" && n.Bounds.X >= a.area.X {
			way = n.Bounds
		}
	}
	if way.W <= 0 {
		t.Fatal("no way back to 探索 on the wall")
	}
	tt.Move(way.X+way.W/2, way.Y+way.H/2)
	tt.Advance(50 * time.Millisecond)
	if kw.back.IsZero() {
		t.Fatal("resting on the way back marks it")
	}
	tt.Move(way.X+200, 400)
	tt.Frame()
	if !kw.back.IsZero() {
		t.Fatal("leaving it unmarks it")
	}
	// Scrolled down and left, the page opens at its top again through its door.
	kw.scroll.Y = 300
	tt.Frame()
	if kw.scroll.Y == 0 {
		t.Fatal("the wall scrolls")
	}
	a.Press("back")
	tt.Frame()
	rest(tt)
	must(t, tt.Click("落地页"))
	rest(tt)
	if a.page != (page{"kind", "landing"}) || kw.scroll.Y != 0 {
		t.Fatalf("through its door the page opens at its top: %+v at %v", a.page, kw.scroll.Y)
	}
}

// 收藏's first page is a map, one screen tall: a block for each kind kept
// under, a design under two in both, and the articles; the more a block
// holds, the larger. Choosing one zooms into it: its keeps are the cards,
// the rest of the map a strip, from which another is chosen or the map
// opened again; Esc opens it too.
func TestFavoritesMap(t *testing.T) {
	a, store := newExploreApp(t, nil)
	tt := exploreTester(a)
	toExplore(t, a, tt)
	keep := func(url, title string, kinds ...string) {
		t.Helper()
		lib, err := store.Mutate(library.Keep{Source: library.SourceSnapshot{ID: "feed:gallery", Title: "Gallery", Host: "gallery.example", HomeURL: "https://gallery.example/"},
			Name: "Gallery", FeedURL: "https://gallery.example/feed", Article: library.ArticleSnapshot{ID: url, URL: url, Title: title, Authors: []string{},
				Aliases: []string{}, BodyStatus: "not_extracted", Kinds: kinds}})
		if err == nil {
			lib, err = store.Mutate(library.ToggleFavorite{ID: url})
		}
		if err != nil {
			t.Fatal(err)
		}
		a.accept(lib)
	}
	keep("https://gallery.example/a", "Alpha", "landing", "motion")
	keep("https://gallery.example/b", "Beta", "landing")
	keep("https://gallery.example/c", "Gamma", "brand")
	writer := a.lib.Articles[0]
	if lib, err := store.Mutate(library.ToggleFavorite{ID: writer.ID}); err == nil {
		a.accept(lib)
	}
	paper := nameOf(a.keeperOf(&writer)) + "，收藏 1 篇"
	must(t, tt.Click("收藏"))
	settle(tt)
	blocks := map[string]ui.Rect{}
	for _, name := range []string{"落地页，收藏 2 件", "动效，收藏 1 件", "品牌，收藏 1 件", "文章，收藏 1 篇"} {
		r, ok := tt.Find(name)
		if !ok {
			t.Fatalf("the map has no %q", name)
		}
		if r.Y+r.H > 850 {
			t.Errorf("%q runs past the screen: %v", name, r)
		}
		blocks[name] = r
	}
	if l, m := blocks["落地页，收藏 2 件"], blocks["动效，收藏 1 件"]; l.W*l.H <= m.W*m.H {
		t.Errorf("落地页 holds two and is no larger than 动效 with one: %v %v", l, m)
	}
	for _, c := range a.favs().cards {
		if !strings.HasPrefix(c.key, "m:") {
			t.Errorf("the keys reach %q inside a block on the map", c.key)
		}
	}
	must(t, tt.Click("落地页，收藏 2 件"))
	settle(tt)
	cards := func() []string {
		var keys []string
		for _, c := range a.favs().cards {
			keys = append(keys, c.key)
		}
		return keys
	}
	if a.favs().kind != "kind:landing" || !slices.Equal(cards(), []string{"k:https://gallery.example/b", "k:https://gallery.example/a"}) {
		t.Fatalf("into 落地页: %q, cards %q", a.favs().kind, cards())
	}
	if _, ok := tt.Find("品牌，收藏 1 件"); !ok {
		t.Fatal("zoomed in, the rest of the map is gone")
	}
	must(t, tt.Click("品牌，收藏 1 件"))
	settle(tt)
	if a.favs().kind != "kind:brand" {
		t.Fatalf("the strip does not go to 品牌: %q", a.favs().kind)
	}
	must(t, tt.Click("品牌，收藏 1 件"))
	settle(tt)
	if a.favs().kind != "" {
		t.Fatal("the block zoomed into, chosen in the strip, does not open the map again")
	}
	must(t, tt.Click("文章，收藏 1 篇"))
	settle(tt)
	if _, ok := tt.Find(paper); !ok {
		t.Fatalf("the articles hold no %q", paper)
	}
	tt.Key(0, ui.KeyEscape)
	settle(tt)
	if a.favs().kind != "" {
		t.Fatal("Esc does not open the map again")
	}
}

// A writer kept from once, on a sheet however narrow, shows how the
// article opens under its title rather than leaving the sheet empty.
func TestNarrowSheetOpens(t *testing.T) {
	a := &App{icons: map[string]*siteIcon{}}
	opens := "Every Devframe starts with defineDevframe."
	art := &library.Article{ArticleSnapshot: library.ArticleSnapshot{ID: "https://writer.example/a", Title: "A title"},
		Preview: &library.ArticlePreview{Excerpt: &opens}}
	b := mapBlock{key: articles, n: 1, writers: []*favGroup{{src: &library.Source{DisplayName: "Writer"}, list: []*library.Article{art}}}}
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Size(180, 600).Children(func() { a.mapWriters(c, b, ui.Rect{W: 180, H: 600}, false, true) })
	}, 180, 600)
	settle(tt)
	if !tt.HasText(opens) {
		t.Fatal("a sheet 180 wide shows no opening under its title")
	}
}

// The map's arithmetic: the blocks share the screen by what they hold, gap
// apart, none under half an even share; tiles cover a block; rows fill the
// width.
func TestMapLayout(t *testing.T) {
	r := ui.Rect{W: 1000, H: 600}
	blocks := []mapBlock{{n: 12}, {n: 6}, {n: 1}, {n: 3}}
	rects := mapRects(blocks, r, 4)
	var area float32
	for i, b := range rects {
		if b.X < 0 || b.Y < 0 || b.X+b.W > r.W+0.01 || b.Y+b.H > r.H+0.01 {
			t.Fatalf("block %d out of the map: %v", i, b)
		}
		for j := range i {
			o := rects[j]
			if b.X < o.X+o.W-0.01 && o.X < b.X+b.W-0.01 && b.Y < o.Y+o.H-0.01 && o.Y < b.Y+b.H-0.01 {
				t.Fatalf("blocks %d and %d overlap: %v %v", j, i, o, b)
			}
		}
		area += b.W * b.H
	}
	if share := rects[2].W * rects[2].H / area; share < 0.1 {
		t.Errorf("the block of one has %.2f of the map, not about half an even share", share)
	}
	if rects[0].W*rects[0].H <= rects[1].W*rects[1].H {
		t.Error("twelve is no larger than six")
	}
	for _, n := range []int{1, 2, 5, 9, 13} {
		tiles := mosaic(n, 400, 300, 2)
		if len(tiles) != n {
			t.Fatalf("%d tiles for %d", len(tiles), n)
		}
		var covered float32
		for _, c := range tiles {
			covered += (c.W + 2) * (c.H + 2)
		}
		if covered < 402*302*0.99 {
			t.Errorf("%d tiles leave the block uncovered: %.0f of %d", n, covered, 402*302)
		}
	}
	rows := mapRows([]float32{1.5, 1.5, 1.5, 1.5, 1.5}, 1000, 280, 8)
	if last := rows[2]; last.Y != rows[0].Y || last.X+last.W < 999 {
		t.Errorf("the first row does not fill the width: %v", rows[:3])
	}
}

// A door's drawing is its kind's own, in ink dots inside its scene, with one
// amber part, its lowest dot on the row's line, at rest, through its act and
// at its end. Pointed at, the door lights and its drawing acts the way things
// with weight move: a state goes in from rest on its spring and, left half
// way, turns from where it is at the speed it has; a pass runs once at an even
// pace and, left half way, runs on while it settles rather than going back.
// From the keys a door is lit and at its act's end at once; under less motion
// the drawing keeps its rest and only the light changes.
func TestDoorDrawing(t *testing.T) {
	for _, k := range kindOrder {
		for _, act := range []float64{0, 0.5, 1} {
			ds := doorDots(k, act, 1)
			amber, foot := false, 0.0
			for _, d := range ds {
				if d.x-d.r < 0 || d.x+d.r > doorSceneW || d.y-d.r < 0 || d.y+d.r > doorSceneH {
					t.Fatalf("%s at %v: a dot out of its scene: %+v", k, act, d)
				}
				amber = amber || d.amber
				foot = max(foot, d.y)
			}
			if len(ds) < 200 || !amber {
				t.Errorf("%s at %v: %d dots, amber %v", k, act, len(ds), amber)
			}
			if act != 0.5 && math.Abs(foot-doorFoot) > 1.5 {
				t.Errorf("%s at %v stands at %.1f, not on the row's line at %.1f", k, act, foot, doorFoot)
			}
		}
	}
	if r := doorArtBox(150, 150*6/7); r.Y+(doorFoot-doorFitH)*r.H/doorSceneH < doorMargin-0.01 {
		t.Errorf("in a narrow door the drawing comes within %v of its top", r.Y+(doorFoot-doorFitH)*r.H/doorSceneH)
	}
	a, _ := newExploreApp(t, nil)
	tt := exploreTester(a)
	toExplore(t, a, tt)
	a.ex.scroll.Y = 500
	tt.Frame()
	rest(tt)
	point := func(name string) {
		t.Helper()
		r, ok := tt.Find(name)
		if !ok {
			t.Fatalf("no door %s", name)
		}
		tt.Move(r.X+r.W/2, r.Y+r.H/2)
	}
	landing, mot, typ := a.wall("landing"), a.wall("motion"), a.wall("type")
	if landing.seen.act != 0 || landing.seen.light != 0 {
		t.Fatalf("a door at rest: %+v", landing.seen)
	}
	// A state: from rest, and left half way, on from where it is.
	point("落地页")
	tt.Advance(150 * time.Millisecond)
	was := landing.seen.act
	if was <= 0 || was > 0.5 {
		t.Fatalf("pointed at, the sections start closing from rest: %v", was)
	}
	tt.Move(10, 10)
	tt.Advance(16 * time.Millisecond)
	if landing.seen.act < was {
		t.Fatalf("left half way, the sections jump back: %v from %v", landing.seen.act, was)
	}
	settle(tt)
	if landing.seen.act != 0 {
		t.Fatalf("left, the sections part again: %v", landing.seen.act)
	}
	point("落地页")
	tt.Advance(1200 * time.Millisecond)
	if landing.seen.act < 0.99 || landing.seen.light < 0.999 {
		t.Fatalf("pointed at, the door lights and its sections close up: %+v", landing.seen)
	}
	// A pass: once, at an even pace, as the door left goes back.
	point("动效")
	tt.Advance(600 * time.Millisecond)
	if v := float64(mot.seen.act); math.Abs(v-0.5) > 0.06 || mot.seen.fade < 0.999 {
		t.Fatalf("half way through its time, the light is half way through the frames: %+v", mot.seen)
	}
	tt.Advance(time.Second)
	if mot.seen.act != 1 || landing.seen.act > 0.01 {
		t.Fatalf("the pass has run; the door left has gone back: %+v %+v", mot.seen, landing.seen)
	}
	tt.Advance(time.Second)
	if mot.seen.act != 1 {
		t.Fatalf("the pass runs once: %+v", mot.seen)
	}
	// Come back to, it runs again; left half way, it runs on as it settles.
	tt.Move(10, 10)
	settle(tt)
	point("动效")
	tt.Advance(400 * time.Millisecond)
	was = mot.seen.act
	if was <= 0.2 || was >= 0.5 {
		t.Fatalf("come back to, the pass runs again: %+v", mot.seen)
	}
	tt.Move(10, 10)
	tt.Advance(100 * time.Millisecond)
	if mot.seen.act <= was || mot.seen.fade >= 1 {
		t.Fatalf("left half way, the pass goes back rather than running on as it settles: %+v from %v", mot.seen, was)
	}
	tt.Advance(500 * time.Millisecond)
	if mot.seen.fade > 0.01 {
		t.Fatalf("left, the pass has settled: %+v", mot.seen)
	}
	// From the keys: a pass at its end, which is its rest; a state at its end.
	settle(tt)
	tt.SetWindowActive(true)
	a.ex.focus = "kind:portfolio"
	tt.Frame()
	tt.Key(0, ui.KeyTab)
	tt.Advance(50 * time.Millisecond)
	if !tt.Focused("动效") || mot.seen.light < 0.999 || mot.seen.act != 0 && mot.seen.fade != 0 {
		t.Fatalf("in focus from the keys, the door is lit and its pass at its end at once: %+v", mot.seen)
	}
	tt.Key(0, ui.KeyTab)
	tt.Advance(50 * time.Millisecond)
	if !tt.Focused("字体") || typ.seen.act != 1 || typ.seen.light < 0.999 {
		t.Fatalf("in focus from the keys, the door is lit and acted at once: %+v", typ.seen)
	}
	// Under less motion.
	a.kbd = false
	a.Reduce = true
	tt.Move(10, 10)
	settle(tt)
	point("落地页")
	settle(tt)
	if landing.seen.act != 0 || landing.seen.light < 0.999 {
		t.Fatalf("under less motion the drawing keeps its rest and only lights: %+v", landing.seen)
	}
}

// The doors are the design room's front page's foot: in a row as wide as
// its picks, just under them, the two filling the window but its foot, the
// doors whole in view without a scroll, however short or wide the window.
func TestDoorsFirstScreen(t *testing.T) {
	a, _ := newExploreApp(t, nil)
	tt := exploreTester(a)
	toExplore(t, a, tt)
	for _, size := range [][2]int{{1280, 850}, {1100, 700}, {1800, 700}, {1440, 900}, {1600, 1400}} {
		tt.SetSize(size[0], size[1])
		rest(tt)
		s := [2]float32{float32(size[0]), float32(size[1])}
		g := a.geometryAt(s[1])
		first, last := a.wall(kindOrder[0]).doorAt, a.wall(kindOrder[len(kindOrder)-1]).doorAt
		top := a.area.Y + exTop + g.picks + exUnder
		switch {
		case g.picks < 480 || g.doors < 130 || g.doors > 180:
			t.Errorf("%v: picks %v, doors %v", s, g.picks, g.doors)
		case math.Abs(float64(first.Y-top)) > 0.5 || last.X+last.W-first.X < g.w-0.5:
			t.Errorf("%v: the doors at %v to %v, not just under the picks across %v", s, first, last, g.w)
		case first.Y+first.H > s[1]-exSill+0.5:
			t.Errorf("%v: the doors reach %v, past the first screen's foot", s, first.Y+first.H)
		case g.picks < 920 && first.Y+first.H < s[1]-exSill-0.5:
			t.Errorf("%v: the first screen ends at %v, short of the window's foot", s, first.Y+first.H)
		}
	}
}

// A kind's wall has the galleries take turns: the newest first, each
// gallery's works in its own order, spread by its share, and none three
// times running while another has works left.
func TestTakeTurns(t *testing.T) {
	big, b, c := &explore.Entry{ID: "big"}, &explore.Entry{ID: "b"}, &explore.Entry{ID: "c"}
	var works []exWork
	for i := range 8 {
		works = append(works, exWork{entry: big, index: i})
	}
	works = append(works, exWork{entry: b, index: 0}, exWork{entry: c, index: 0}, exWork{entry: b, index: 1}, exWork{entry: c, index: 1})
	got := takeTurns(works)
	if len(got) != len(works) || got[0] != works[0] {
		t.Fatalf("every work, the newest first: %v", got)
	}
	last := map[string]int{}
	for i, w := range got {
		if w.index < last[w.entry.ID] {
			t.Fatalf("a gallery's works keep their order: %v", got)
		}
		last[w.entry.ID] = w.index
		if i >= 2 && got[i-1].entry == w.entry && got[i-2].entry == w.entry && slices.ContainsFunc(got[i+1:], func(x exWork) bool { return x.entry != w.entry }) {
			t.Fatalf("%s three times running at %d while others wait: %v", w.entry.ID, i, got)
		}
	}
	if got[1].entry == big && got[2].entry == big {
		t.Errorf("the small galleries come in near the top: %v", got[:4])
	}
}

// A work's picture taller than twice its width keeps only its top, as no
// box holding it by its top shows more; one no taller stays as it is.
func TestTopOf(t *testing.T) {
	if b := topOf(image.NewRGBA(image.Rect(0, 0, 120, 1240))).Bounds(); b != image.Rect(0, 0, 120, 240) {
		t.Fatalf("a page captured whole keeps its top: %v", b)
	}
	short := image.Image(image.NewRGBA(image.Rect(0, 0, 120, 200)))
	if topOf(short) != short {
		t.Fatal("a picture no taller than twice its width stays whole")
	}
}
