package app

import (
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"trie/internal/locales"
	"trie/internal/motion"
	"trie/internal/reader"
	"trie/internal/theme"
)

// The content area and its crossings: the page
// left lets go out of focus while the next comes into focus, and what both
// show travels from one to the other. Sideways for the
// sidebar's tabs, deep into an article or an author, back out of one. From
// the keyboard it just changes; under less motion the pages only fade where
// they are, and nothing flies.

// move is a change of page, asked for in one build and shown in the next.
type move struct {
	to    page
	depth motion.Depth
	kbd   bool
	from  []page // where going back goes from the next page
	chip  string // the author whose sidebar chip takes the face back
	row   bool   // into an author's page from their sidebar row: their face flies out of its chip (headFace)
	run   uint64 // tells this crossing from the one before
	door  string // the kind whose door opens into its page, or closes back (doorGround)
	// cut are the scaled flights the crossing cut short, their texts still on their way: a text flying again from
	// one goes on along it as it goes out (end).
	cut []*flight
	// start is how the page coming shows as the crossing begins (comeIn): unseen and a little closer, or, a page
	// coming back while it was still going, as it last showed.
	start pageLook
}

// pageLook is how a page shows as the content area crosses: how opaque, how far out of focus and at what scale.
type pageLook struct{ shows, blur, scale float32 }

// atRest is a page shown whole, in focus, at its size.
var atRest = pageLook{shows: 1, scale: 1}

// leaving is the page left, built on, inert, while it goes (leave), from
// how it showed as it was left, was; its look is how it showed as it was
// last built.
type leaving struct {
	page  page
	from  []page
	move  *move
	at    time.Time
	was   pageLook
	board boardFoldLook
	pageLook
}

// takes is how long the page left takes to go: the crossing's Out, through a door too.
func (l *leaving) takes() time.Duration { return l.move.depth.Crossing().Out }

// leave is the page left as the content area changes page: built on,
// inert and unread, while it goes out of focus and fades over l.takes(),
// rather than left to a copy of itself, which would lay all its text out
// anew in the crossing's first frames. It goes from how it showed as it was
// left, still coming in or not, so that a crossing cut short goes on from
// where it was. It goes under the page coming, or under the ground a door
// opens; closing, the kind's page goes over Explore. Under less motion it
// only fades, where it is.
func (a *App) leave(c *ui.Context, e ui.Element, l *leaving, blur bool) {
	m := l.move
	z := 1
	if m.door != "" && m.depth == motion.Back {
		z = 2
	}
	// Timed from the change rather than kept by the page: the page left may be the same element as one that came
	// back and was left again before its last leaving was over.
	t := float32(c.Now().Sub(l.at)) / float32(l.takes())
	if t < 1 {
		c.AnimationFrame()
	}
	k, w := motion.FollowEase(min(1, max(0, t))), l.was
	l.pageLook = pageLook{w.shows * (1 - k), lerpf(w.blur, motion.Defocus, k), lerpf(w.scale, m.depth.Crossing().To, k)}
	if !blur {
		l.blur = 0
	}
	a.showLook(c, e.ZIndex(z).IgnoreInput(true).AccessHidden(true), &l.pageLook)
}

// showLook shows page e as look has it; under less motion it does not blur or scale, look then saying so.
func (a *App) showLook(c *ui.Context, e ui.Element, look *pageLook) {
	if a.still(c) {
		look.blur, look.scale = 0, 1
	}
	e.Opacity(look.shows)
	if look.blur > 0.01 {
		e.Blur(look.blur)
	}
	if look.scale != 1 {
		e.TransformOrigin(0.5, 0.5).Scale(look.scale, look.scale)
	}
}

// What both pages show, matched across them, which MyGo flies from one to
// the other: an author's face, and a text (end).
type faceMatch struct{ id string }

type textMatch struct{ key string }

// flight is a text both pages show on its way (end): key names it on both
// pages, at and to are the pages it leaves and goes to (the sidebar is the
// zero page), near, when set, where the one it leaves shows (Bounds), of
// several that do. It travels on shared, over travel. born is when it was
// asked for, noted when the text it leaves first showed its Match, started
// when the text it reaches took it, and moving when that one was last seen
// on its way, until it landed; waits counts the frames that one waited, for
// the Match or to be laid out where it rests, the last at waited; rest is where that one rested as it set off,
// landed on once there to the eye, and shown where MyGo showed it on its way in the frame before (Bounds), to
// wherever it rests by then. bare tells that the reader it flies to came
// without its body, which waits for it to land (readerPage).
//
// sizes are the type sizes of the text it leaves and of the one it reaches, 0 where not known; from and laid are
// where the one it leaves showed (Bounds) and was laid out (LayoutBounds) as it last showed the Match, on its way from
// another flight when going. A flight whose texts do not both take one line is scaled (end): the one it leaves goes
// out where it is from when that was told (fades), and the one it reaches flies from its proxy (flightProxies), which
// first showed in lent. One that leaves a text still on its way in a scaled flight cut short, prev, is scaled too.
type flight struct {
	key                           string
	at, to                        page
	near, rest, shown, from, laid ui.Rect
	shared                        ui.ElementTransition
	travel                        time.Duration
	born, noted, started, moving  time.Time
	waited, fades, lent           time.Time
	waits                         int
	sizes                         [2]float32
	landed, bare                  bool
	going, told, scaled           bool
	prev                          *flight
}

// over is when f is over: once its text has landed, a while after it was
// last seen on its way, should no frame show it land, or, its way never
// begun, a while after it was asked for.
func (f *flight) over() time.Time {
	switch {
	case f.landed:
		return time.Time{}
	case f.started.IsZero():
		return f.born.Add(2 * time.Second)
	}
	return f.moving.Add(f.travel)
}

// goTo asks for page to, the depth deciding how the content area crosses
// to it; the next build shows it.
func (a *App) goTo(c *ui.Context, to page, depth motion.Depth, from []page) *move {
	if a.next != nil || to == a.page {
		return nil
	}
	// A new crossing ends the words of the one before, as a view
	// transition skips the one it interrupts; a ground melts on. A text
	// on its way in a scaled flight may fly on from there (cut).
	var cut []*flight
	for _, f := range a.flights {
		if f.scaled && !f.started.IsZero() && !f.landed {
			cut = append(cut, f)
		}
	}
	a.run, a.flights = a.run+1, a.flights[:0]
	a.next = &move{to: to, depth: depth, kbd: a.kbd, from: from, run: a.run, cut: cut}
	a.layers.closeAll()
	c.Invalidate()
	return a.next
}

// current is the list the page belongs to: an article's is the list it
// was opened from.
func (a *App) current() page {
	if a.page.kind == "reader" && len(a.from) > 0 {
		return a.from[len(a.from)-1]
	}
	return a.page
}

// tabOf is the sidebar tab the page is under: an author's page or a kind's
// is the tab's it was opened from, Home's from the sidebar.
func (a *App) tabOf() string {
	switch p := a.current(); p.kind {
	case "direction":
		return "directions" // wherever it was opened from
	case "author", "reader", "kind":
		if len(a.from) > 0 && a.from[0].kind != "author" && a.from[0].kind != "reader" {
			return a.from[0].kind
		}
		return "home"
	default:
		return p.kind
	}
}

// backTo is the page going back goes to: Home's, from the sidebar's.
func (a *App) backTo() page { return backOf(a.from) }

// backOf is where going back goes from a page whose way back is from: Home's, from the sidebar's.
func backOf(from []page) page {
	if n := len(from); n > 0 {
		return from[n-1]
	}
	return page{kind: "home"}
}

// tab goes to a sidebar tab; on it already, an open article closes as its back button closes it.
// 收藏 comes back to the author it showed last.
func (a *App) tab(c *ui.Context, kind string) {
	cur := a.current()
	if cur.kind == kind {
		if a.page.kind == "reader" {
			a.back(c)
		}
		return
	}
	if kind == "favorites" && a.fav != nil && a.fav.place != "" {
		a.goTo(c, page{"favorites", a.fav.place}, motion.Side, []page{{kind: "favorites"}})
		return
	}
	a.goTo(c, page{kind: kind}, motion.Side, nil)
}

// noMotion makes a move show at once.
func (m *move) noMotion() {
	if m != nil {
		m.kbd = true
	}
}

// openAuthor goes to an author's page from the sidebar: their face and
// name travel from the row to the head of the page.
func (a *App) openAuthor(c *ui.Context, id string) {
	if cur := a.current(); cur == (page{"author", id}) {
		if a.page.kind == "reader" {
			a.back(c)
		}
		return
	}
	au := a.writer(id)
	if au == nil {
		return
	}
	a.chipFly[id] = false // the chip stays where it is as the face leaves it
	a.hoverAuthor = ""
	m := a.goTo(c, page{"author", id}, motion.Deep, []page{{kind: "home"}})
	if m != nil && !m.kbd && !a.still(c) && a.sideSeen() {
		m.row = true
		a.fly("name:"+id, page{}, m.to, motion.Deep)
	}
}

// open goes into an article from its card on an author's page: the card's
// ground spreads into the article's page and the title travels to the
// headline as the card last drew it.
func (a *App) open(c *ui.Context, id string, card ui.Rect) {
	look, ok := a.looks[id]
	if !ok {
		look = titleLook{tileTitle(false), theme.Subtitle}
	}
	a.openAs(c, id, card, look.style, look.size)
}

// openAs opens an article from row, whose title is drawn as style draws it
// at size: a list's row, a card in 收藏, a passage's card in 摘录.
func (a *App) openAs(c *ui.Context, id string, row ui.Rect, style func(*ui.Context, string) ui.Element, size float32) {
	// A post an unsubscribed person's page lists is kept in the library as it opens.
	if a.article(id) == nil {
		if t := a.listedPost(id); t != nil {
			a.keep(&t.entry, t.post)
		}
	}
	art := a.article(id)
	if art == nil {
		return
	}
	// By the ID the library keeps it under: a post that moved, or its address spelled otherwise, opens its one reader.
	id = art.ID
	at := a.page
	m := a.goTo(c, page{"reader", id}, motion.Deep, append(a.from[:len(a.from):len(a.from)], at))
	if m == nil {
		return
	}
	a.reading(id) // starts reading it, if it is not ready
	a.hover, a.pinned = "", false
	if m.kbd {
		return
	}
	still := a.still(c)
	if !still {
		f := a.fly("title:"+id, at, m.to, motion.Deep)
		f.near, f.sizes[0] = row, size
	}
	a.lay, a.layRow = &motion.Lay{Ground: motion.Spread, From: row, To: a.paper(), Run: a.run, Still: still}, ""
}

// layInto gives the ground going back from an article the row r of
// article id on page p, once that row is laid out: it shrinks into it.
func (a *App) layInto(p page, id string, r ui.Rect) {
	if g := a.lay; g != nil && a.layRow == id && p == a.page && g.To.W <= 0 && r.W > 0 {
		g.To = r
	}
}

// back goes to the page the content area came from, the way it came: its
// back button, or the tab or the author of an open article pressed again.
// From the keys it is there at once, the focus back on what opened it.
func (a *App) back(c *ui.Context) {
	if len(a.from) == 0 {
		return
	}
	left, to := a.page, a.from[len(a.from)-1]
	m := a.goTo(c, to, motion.Back, a.from[:len(a.from)-1:len(a.from)-1])
	switch {
	case m == nil || !m.kbd:
	case to.kind == "home":
		a.homeSt().focus = left.id // the article's row, or the post's opener
	case to.kind == "explore" && (left.kind == "author" || left.kind == "kind"):
		a.ex.focus = a.ex.opener
	case (to.kind == "explore" || to.kind == "kind") && left.kind == "reader":
		if art := a.article(left.id); art != nil {
			a.ex.focus = "post:" + art.URL
		}
	}
	if m == nil || m.kbd {
		return
	}
	still := a.still(c)
	switch left.kind {
	case "reader":
		if to.kind == "kind" {
			// Back to a kind's wall, the page gathers into the work's tile (kindTile).
			a.lay, a.layRow = &motion.Lay{Ground: motion.Gather, From: a.paper(), Run: a.run, Still: still}, left.id
			break
		}
		if to.kind == "explore" || a.trials[left.id] != nil {
			// Back to Explore, or to an Explore post's row on 首页, it just crosses; from the keys, the focus goes back to the post.
			break
		}
		art := a.article(left.id)
		if look, ok := a.rowLook(to, left.id); ok && art != nil && !still {
			a.fly("title:"+art.ID, left, to, motion.Back).sizes[1] = look.size
		}
		// The page rises under the article and shrinks into its row, once
		// the row is laid out; without one, it melts where it is.
		a.lay, a.layRow = &motion.Lay{Ground: motion.Gather, From: a.paper(), Run: a.run, Still: still}, left.id
	case "kind":
		// Back to Explore the door goes home (doorGround).
		if !still && to.kind == "explore" {
			m.door = left.id
		}
	case "author":
		// Back to the sidebar the name goes home to its row, the sidebar showing; elsewhere the page just crosses.
		if !still && to.kind == "home" && a.exPersonOf(left.id) == nil && a.sideSeen() {
			if au := a.writer(left.id); au != nil {
				m.chip = left.id
				a.fly("name:"+left.id, left, page{}, motion.Back)
			}
		}
	}
}

// titleLook is how a row draws an article's title, at what size.
type titleLook struct {
	style func(*ui.Context, string) ui.Element
	size  float32
}

// rowLook is how page p draws article id's title, when it shows it: a card
// on an author's page or 收藏 as its last build drew it. 摘录 shows
// passages, not titles: the title goes with its page there.
func (a *App) rowLook(p page, id string) (titleLook, bool) {
	switch p.kind {
	case "author":
		look, ok := a.looks[id]
		return look, ok && a.showsRow(p, id)
	case "favorites":
		look, ok := a.looks[id]
		art := a.article(id)
		return look, ok && art != nil && art.Favorite
	case "home":
		look, ok := a.homeSt().shows[id]
		return look, ok
	}
	return titleLook{}, false
}

// showsRow reports whether page p shows a card for article id.
func (a *App) showsRow(p page, id string) bool {
	if p.kind != "author" {
		return false
	}
	if au := a.writer(p.id); au != nil {
		for _, art := range au.arts {
			if art.ID == id {
				return true
			}
		}
	}
	return false
}

// fly asks for the flight of the text under key from page at to page to: a list's row gives its own type size
// (sizes), the reader's headline, an author's name and the sidebar's are known here.
func (a *App) fly(key string, at, to page, d motion.Depth) *flight {
	for i, f := range a.flights {
		if f.key == key {
			a.flights = append(a.flights[:i], a.flights[i+1:]...)
			break
		}
	}
	x := d.Crossing()
	f := &flight{key: key, at: at, to: to, shared: x.Shared(textMatch{key}), travel: x.Travel, born: a.frameAt,
		sizes: [2]float32{flownSize(at, key), flownSize(to, key)}}
	if m := a.next; m != nil {
		for _, g := range m.cut {
			if g.key == key {
				f.prev = g
			}
		}
	}
	a.flights = append(a.flights, f)
	return f
}

// flownSize is the type size of the text under key that page p flies, where the page says: the reader's headline,
// the name at the head of an author's page, the sidebar's name; 0 for a list's row.
func flownSize(p page, key string) float32 {
	switch {
	case p.kind == "reader", p.kind == "author" && strings.HasPrefix(key, "name:"):
		return theme.Headline
	case p == (page{}):
		return theme.Body
	}
	return 0
}

// flying reports whether a text flies under key.
func (a *App) flying(key string) bool { return a.flight(key) != nil }

// flight is the flight of the text under key, if any.
func (a *App) flight(key string) *flight {
	for _, f := range a.flights {
		if f.key == key {
			return f
		}
	}
	return nil
}

// titleTo is the flight of an article's title to its reader, page p, if any.
func (a *App) titleTo(p page) *flight {
	for _, f := range a.flights {
		if f.to == p && f.key == "title:"+p.id {
			return f
		}
	}
	return nil
}

// end is a text a flight may leave or reach, built on page where (the
// sidebar is the zero page). The one it leaves shows the flight's Match
// until the one it reaches, built in a later frame, takes it: MyGo flies
// that one from where the other showed in the frame before, the characters
// they share moving from the other's places and sizes to its own (Morph),
// and the one left hides, but for the sidebar's, which stays as the name
// leaves it. The one it reaches takes it once it is laid out where it rests,
// its page not on its way to another place in it (a reader going to where it
// was left), hiding until then, a few frames at most. Only a text in sight at
// both ends flies: out of view where it leaves or where it rests, nothing
// flies, the one left staying with its page and the other coming with its own.
// The flight is over once that one has landed, there or within a pixel of
// where it rests (the rest of a spring settling), but for a frame it is
// built anew in, which MyGo takes on from the one before. The
// one it leaves morphs too, should it be on its way from a flight not over,
// where it is the one clicked whatever where it rests. Frames are told
// apart by their time: MyGo builds a frame again after a click, which asks
// for the flight. A page laid out unseen takes no part.
//
// Its characters move only between two texts of one line each. Where either
// takes more, words would change lines on the way and cross one another, so
// the flight is scaled instead, told once the text it reaches is laid out: that
// one keeps its lines and grows or shrinks with its box (ScaleContent), from
// the top left of the one it leaves and at its type size, its proxy's box
// having its own shape (flightProxies), so that it never stretches. One set
// of words shows at a time: the one it leaves goes out where it is over
// FadeOut (the sidebar's stays, as ever), and the one it reaches, on its way
// from the first, comes in over FadeIn once that one has mostly gone, halfway
// through its going, so that neither shows clearly with the other and the
// title never blinks out between them (scaledShows). It lands once MyGo has
// it where it rests by then, a window resized on the way having moved that.
func (a *App) end(e ui.Element, where page, key string) ui.Element {
	if a.warming {
		return e
	}
	for _, f := range a.flights {
		if f.key != key {
			continue
		}
		// It may set off once the text it leaves has shown the Match, in a frame before this one, and the page it
		// reaches is built.
		ready := !f.noted.IsZero() && a.frameAt.After(f.noted) && (f.to == (page{}) || a.page == f.to)
		wait := func() {
			e.Opacity(0)
			if !a.frameAt.Equal(f.waited) {
				f.waited, f.waits = a.frameAt, f.waits+1
			}
		}
		switch where {
		case f.at:
			switch {
			case f.prev != nil:
				// Still on its way in a scaled flight cut short, it goes on along it, coming in as it was, and goes
				// out once this one is told.
				g := f.prev
				e.Transition(g.scaledTransition()).Opacity(g.scaledShows(a.frameAt) * f.leaving(a.frameAt))
				if f.noted.IsZero() {
					f.noted = a.frameAt
				}
				if !f.scaled {
					f.from, f.laid = e.Bounds(), e.LayoutBounds()
				}
			case f.scaled:
				if where != (page{}) {
					e.Opacity(f.leaving(a.frameAt))
				}
			case !f.started.IsZero():
				if where != (page{}) {
					e.Opacity(0)
				}
			case f.near.W <= 0 || e.Transitioning() || centredIn(e.Bounds(), f.near):
				if f.noted.IsZero() && !a.inSight(where, e.Bounds()) {
					a.drop(f)
					return e
				}
				e.Transition(f.shared).ContentTransition(ui.ContentTransition{Morph: true})
				if f.noted.IsZero() {
					f.noted = a.frameAt
				}
				f.from, f.laid, f.going = e.Bounds(), e.LayoutBounds(), e.Transitioning()
			}
		case f.to:
			switch {
			case ready && f.started.IsZero():
				b := e.LayoutBounds()
				if (b.W <= 0 || !f.bare && a.settling(f.to)) && f.waits < flightWaits {
					wait()
					return e
				}
				if b.W <= 0 || !a.inSight(where, b) {
					a.drop(f)
					return e
				}
				if !f.told {
					f.told = true
					// One on its way from another flight goes on as it went: morphing, or scaled.
					s := f.sizes
					f.scaled = f.prev != nil || !f.going && s[0] > 0 && s[1] > 0 && !(oneLine(f.laid.H, s[0]) && oneLine(b.H, s[1]))
					if f.scaled {
						f.rest, f.fades = b, a.frameAt
					}
				}
				if f.scaled && (f.lent.IsZero() || !a.frameAt.After(f.lent)) {
					// Its proxy shows the Match after the page is built: it sets off in the frame after that.
					if f.waits < flightWaits+2 {
						wait()
					} else {
						a.drop(f)
					}
					return e
				}
				a.sendOn(e, f)
				f.started, f.moving, f.rest = a.frameAt, a.frameAt, b
			case ready:
				a.sendOn(e, f)
				b := e.LayoutBounds() // where it showed: as it flies, where MyGo has it
				if r := e.Bounds(); r.W > 0 && a.frameAt.After(f.started) {
					f.shown = r
				}
				switch {
				case !a.frameAt.After(f.started):
				case b.W <= 0:
					f.moving = a.frameAt // built anew
				case f.scaled:
					// Scaled, its box shows its layout's size, and MyGo flies it on to wherever its layout now is. It has landed
					// once MyGo shows it where it rests, within a pixel, rather than when its spring's long tail has run out,
					// which would hold the body waiting for it (bare) after it shows home; its rest moved on the way, the
					// window resized, once MyGo is done flying it there.
					switch {
					case !e.Transitioning(), landedOn(b, f.rest) && landedOn(e.Bounds(), b):
						f.landed = true
					default:
						f.moving = a.frameAt
					}
				case !e.Transitioning() || landedOn(b, f.rest):
					f.landed = true
				default:
					f.moving = a.frameAt
				}
			case f.waits < 3:
				wait()
			}
		}
		return e
	}
	return e
}

// flightWaits is how many frames the text a flight reaches waits to set off, at most.
const flightWaits = 4

// oneLine reports whether a text of type size size, h high, takes one line: the app's lines are 1.2 to 1.6 em.
func oneLine(h, size float32) bool { return h < 2*size }

// scaledMatch is the Match of a scaled flight, which its proxy shows (flightProxies): apart from the one the text it
// leaves showed while the flight was not told, and from a flight before it of the same text, which that text may
// still be on its way in (prev).
type scaledMatch struct {
	key  string
	born time.Time
}

// scaledTransition is the Transition of the text a scaled flight reaches: from its proxy, its layout scaled.
func (f *flight) scaledTransition() ui.ElementTransition {
	t := f.shared
	t.Match, t.ScaleContent = scaledMatch{f.key, f.born}, true
	return t
}

// sendOn has e, the text flight f reaches, on its way: its characters moving from the other's, or, scaled, its box
// from its proxy's, as opaque as scaledShows says.
func (a *App) sendOn(e ui.Element, f *flight) {
	if !f.scaled {
		e.Transition(f.shared).ContentTransition(ui.ContentTransition{Morph: true})
		return
	}
	e.Transition(f.scaledTransition()).Opacity(f.scaledShows(a.frameAt))
}

// leaving is how opaque the text a scaled flight leaves is at now: it goes out over FadeOut once the flight is told.
func (f *flight) leaving(now time.Time) float32 {
	if !f.scaled {
		return 1
	}
	return 1 - motion.Ease(clampf(float32(now.Sub(f.fades))/float32(motion.FadeOut), 0, 1))
}

// scaledShows is how opaque the text a scaled flight reaches is at now, as its own: it comes in over FadeIn from
// halfway through the going of the one it leaves, over FadeOut along Ease, by when that one shows an eighth of itself
// and fading on. MyGo shows it that much of the way from its proxy's opacity, none, as far as the flight has come: the
// share is divided by that.
func (f *flight) scaledShows(now time.Time) float32 {
	in := motion.Ease(clampf(float32(now.Sub(f.fades)-motion.FadeOut/2)/float32(motion.FadeIn), 0, 1))
	k := float32(f.shared.Animation.Spring.Progress(now.Sub(f.started)))
	if in <= 0 || k <= 0 {
		return 0
	}
	return min(1, in/k)
}

// proxy is where a scaled flight sets off, in the window: at the top left of the text it leaves, the box of the
// text it reaches at the type size the one it leaves shows at, its page's scale, or its own on its way, included.
func (f *flight) proxy() ui.Rect {
	s := f.sizes[0] / f.sizes[1]
	if f.laid.H > 0 {
		s *= f.from.H / f.laid.H
	}
	return ui.Rect{X: f.from.X, Y: f.from.Y, W: f.rest.W * s, H: f.rest.H * s}
}

// below reports whether the text flight f reaches shows lower than y: where MyGo last showed it on its way, to
// wherever it rests by then; before that, where it sets off, the text it leaves or, scaled, its proxy.
func (f *flight) below(y float32) bool {
	b := f.from
	switch {
	case f.shown.H > 0:
		b = f.shown
	case f.scaled:
		b = f.proxy()
	}
	return b.Y+b.H > y
}

// flightProxies shows, unseen, the box each scaled flight sets off from, until the text it reaches takes its Match:
// over the pages, whose own transforms MyGo moves that text from (end).
func (a *App) flightProxies(c *ui.Context) {
	for _, f := range a.flights {
		if !f.scaled || !f.started.IsZero() {
			continue
		}
		p := f.proxy()
		ui.Box(c.Key("proxy:"+f.key)).Absolute().Left(p.X-a.area.X).Top(p.Y-a.area.Y).Size(p.W, p.H).Opacity(0).
			IgnoreInput(true).AccessHidden(true).Transition(ui.ElementTransition{Colors: true, Match: scaledMatch{f.key, f.born}})
		if f.lent.IsZero() {
			f.lent = a.frameAt
		}
	}
}

// inSight reports whether the middle of b shows: in the content area for a page's text, in the sidebar for the
// sidebar's, as far as it shows in the window (side.go).
func (a *App) inSight(where page, b ui.Rect) bool {
	view := a.area
	if where == (page{}) {
		view = ui.Rect{W: max(0, a.side.x+sideW), H: a.area.Y + a.area.H}
	}
	return centredIn(b, view)
}

// settling reports whether page p is on its way to another place in it: a reader going to where it was left.
func (a *App) settling(p page) bool {
	if p.kind != "reader" {
		return false
	}
	rp := a.readers[p.id]
	return rp != nil && rp.r != nil && (rp.r.Restoring() || rp.r.Sent())
}

// drop lets flight f go: the text it leaves stays with its page, the one it reaches comes with its own.
func (a *App) drop(f *flight) {
	a.flights = slices.DeleteFunc(a.flights, func(g *flight) bool { return g == f })
}

// landedOn reports whether box b is within a pixel of r.
func landedOn(b, r ui.Rect) bool {
	return abs32(b.X-r.X) < 1 && abs32(b.Y-r.Y) < 1 && abs32(b.W-r.W) < 1 && abs32(b.H-r.H) < 1
}

// centredIn reports whether the middle of b, as it showed (Bounds: Explore's
// rooms slide on a track), lies in r, give or take a few DIPs.
func centredIn(b, r ui.Rect) bool {
	x, y := b.X+b.W/2, b.Y+b.H/2
	return b.W > 0 && x >= r.X-4 && x <= r.X+r.W+4 && y >= r.Y-4 && y <= r.Y+r.H+4
}

// paper is the page an article's ground spreads into: the reading column
// and 24 more on each side, from under the toolbar to the window's foot.
func (a *App) paper() ui.Rect {
	w := a.column()
	col := min(a.area.W, w+80) - 80
	return motion.Paper(ui.Rect{X: a.area.X + (a.area.W-col)/2, Y: a.area.Y + 52, W: col, H: a.area.H - 52})
}

// column is the reading column's width.
func (a *App) column() float32 {
	if a.wide {
		return theme.ReaderWide
	}
	return theme.ReaderColumn
}

// The texts both pages show, as each side draws them.

// headline is the reader's (reader.Headline), at the width the reader
// gives it.
func (a *App) headline(c *ui.Context, s string) ui.Element {
	return reader.Headline(c, s, min(a.area.W-80, a.column())).TextColor(theme.Text)
}

func sideName(c *ui.Context, s string) ui.Element {
	return ui.Text(c, s).FontSize(theme.Body).LineHeight(20.0 / 13).TextColor(theme.Text2).SingleLine().Ellipsis("…")
}

// authorName is the name at the head of an author's page, 32, its lines
// nameLine high, in the room the column leaves between the portrait, set in
// from the first screen's edge, and the menu: one text, which the sidebar's
// flies into (end).
func authorName(c *ui.Context, s string) ui.Element {
	return ui.Text(c, s).Font(theme.Sans).FontSize(theme.Headline).FontWeight(650).LineHeight(40.0 / 32).LetterSpacing(-0.012 * theme.Headline).
		MaxWidth(theme.ReaderColumn - faceInset - portrait - 20 - 40).TextColor(theme.Text)
}

// han finds a character in Chinese.
var han = regexp.MustCompile(`\p{Han}`)

// nameLine is how high a line of authorName's is: 40, or 1.4 em for a name
// in Chinese, which PingFang SC sets no lower (DESIGN.md Hierarchy).
func nameLine(s string) float32 {
	if han.MatchString(s) {
		return 1.4 * theme.Headline
	}
	return 40
}

func titleOf(s string) string {
	if s == "" {
		return locales.CommonUntitled()
	}
	return s
}

// stage is the content area: the ground under the pages, and the page.
func (a *App) stage(c *ui.Context) {
	st := ui.Box(c.Key("stage")).Grow(1).Shrink(1).MinWidth(0).FillHeight().ClipX().ClipY()
	a.area = st.LayoutBounds()
	st.Children(func() {
		if l := a.lay; l != nil && !l.View(c, ui.Point{X: a.area.X, Y: a.area.Y}) {
			a.lay = nil
		}
		// The page left is built on as it goes (leave): under the next, or a kind's page closing back into its door
		// over Explore, which its ground uncovers (doorGround).
		if l := a.left; l != nil {
			lp := ui.Column(c.Key(l.page.kind + ":" + l.page.id)).Absolute().Fill()
			// A direction's page going with its board's web view goes out of focus around it: a web view shows in what
			// fades and scales, not in what blurs (directionPage).
			a.leave(c, lp, l, !(l.page.kind == "direction" && a.boardGoes(a.dirPage(l.page.id))))
			lp.Children(func() { a.pageView(c, l.page, l.from, false) })
		}
		// The article under the pointer, laid out unseen where its page will
		// be; not while a crossing plays, nor while its page is leaving.
		if id := a.hover; id != "" && a.page.kind == "author" && a.next == nil && a.left == nil {
			if rp := a.readers[id]; rp != nil && rp.r != nil {
				if wait := max(hoverWarm-c.Now().Sub(a.hoverAt), crossingTime-c.Now().Sub(a.movedAt)); wait > 0 {
					c.After(wait)
				} else {
					from := append(a.from[:len(a.from):len(a.from)], a.page)
					ui.Column(c.Key("reader:" + id)).Absolute().Fill().ZIndex(1).Invisible().AccessHidden(true).
						Children(func() { a.unseen(func() { a.pageView(c, page{"reader", id}, from, false) }) })
				}
			}
		}
		// And the author under the pointer in the sidebar, likewise.
		if id := a.hoverAuthor; id != "" && a.next == nil && a.left == nil && a.current() != (page{"author", id}) && a.writer(id) != nil {
			if wait := max(hoverWarm-c.Now().Sub(a.hoverAuthorAt), crossingTime-c.Now().Sub(a.movedAt)); wait > 0 {
				c.After(wait)
			} else {
				ui.Column(c.Key("author:" + id)).Absolute().Fill().ZIndex(1).Invisible().AccessHidden(true).
					Children(func() { a.unseen(func() { a.pageView(c, page{"author", id}, nil, false) }) })
			}
		}
		// And a kind's page, the pointer resting on its door: rested on, not passed over as Explore scrolls under the
		// pointer, whose wait starts again each time the page moves.
		if p := a.page; p.kind == "explore" && a.next == nil && a.left == nil {
			for _, k := range kindOrder {
				kw := a.wall(k)
				at := kw.held
				if at.IsZero() {
					continue
				}
				if y := a.ex.scroll.Y; y != kw.heldY {
					kw.heldY, kw.held = y, c.Now()
					c.After(hoverWarm)
					continue
				}
				if wait := max(hoverWarm-c.Now().Sub(at), crossingTime-c.Now().Sub(a.movedAt)); wait > 0 {
					c.After(wait)
				} else {
					from := append(a.from[:len(a.from):len(a.from)], p)
					ui.Column(c.Key("kind:" + k)).Absolute().Fill().ZIndex(1).Invisible().AccessHidden(true).
						Children(func() { a.unseen(func() { a.pageView(c, page{"kind", k}, from, false) }) })
				}
			}
		}
		// And Explore under a kind's way back to it, the pointer on it.
		if p := a.page; p.kind == "kind" && a.next == nil && a.left == nil && a.backTo() == (page{kind: "explore"}) {
			if at := a.wall(p.id).back; !at.IsZero() {
				if wait := max(hoverWarm-c.Now().Sub(at), crossingTime-c.Now().Sub(a.movedAt)); wait > 0 {
					c.After(wait)
				} else {
					ui.Column(c.Key("explore:")).Absolute().Fill().ZIndex(1).Invisible().AccessHidden(true).
						Children(func() { a.unseen(func() { a.pageView(c, page{kind: "explore"}, nil, false) }) })
				}
			}
		}
		p := a.page
		m := a.came
		door := m != nil && m.door != ""
		if door && m.depth == motion.Deep {
			a.doorGround(c, m, true)
		}
		pg := ui.Column(c.Key(p.kind + ":" + p.id)).Absolute().Fill().ZIndex(1)
		pg.Children(func() { a.pageView(c, p, a.from, true) })
		// Through a door the page comes in on the ground the door opens (its wall unfolds); closing, Explore comes into
		// focus under the ground as it draws back.
		a.showing = atRest
		if m != nil && !m.kbd && !(door && m.depth == motion.Deep && !a.still(c)) {
			a.comeIn(c, pg, m)
		}
		if door && m.depth == motion.Back {
			a.doorGround(c, m, false)
		}
		a.flightProxies(c) // once the pages have told their flights
		a.scrollbar(c)
	})
}

// pageView builds page p, whose back button goes to the last of from; live
// is false for the page left, built on for its exit.
func (a *App) pageView(c *ui.Context, p page, from []page, live bool) {
	switch p.kind {
	case "reader":
		a.readerPage(c, p.id, from, live)
	case "author":
		a.authorPage(c, p.id, from, live)
	case "explore":
		a.explorePage(c, live)
	case "kind":
		a.kindPage(c, p.id, from, live)
	case "favorites":
		a.favoritesPage(c, p.id, live)
	case "home":
		a.homePage(c, live)
	case "directions":
		a.directionsPage(c, live)
	case "direction":
		a.directionPage(c, p.id, live)
	}
}

// comeIn is the next page coming into focus (Crossing: it waits unseen,
// then comes into focus from a little closer over In), timed from the frame
// it first shows, the frame the page changed in. A page coming back while it
// was still going turns at once, from how it showed (move.start). It is
// played on the page's own values rather than as its entering transition, as
// an article laid out unseen beforehand (warm.go) is not new when it shows;
// a.showing keeps how it showed, which it leaves from should another
// crossing cut this one short. Under less motion it only fades, where it is.
func (a *App) comeIn(c *ui.Context, pg ui.Element, m *move) {
	x, s := m.depth.Crossing(), m.start
	wait := x.Wait
	if s.shows > 0 {
		wait = 0
	}
	t := float32(c.Now().Sub(a.movedAt)-wait) / float32(x.In)
	if t >= 1 {
		return
	}
	c.AnimationFrame()
	k := motion.TravelEase(t)
	a.showing = pageLook{lerpf(s.shows, 1, k), lerpf(s.blur, 0, k), lerpf(s.scale, 1, k)}
	a.showLook(c, pg, &a.showing)
}
