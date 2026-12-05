// Package app is Trie's window: the shell (the sidebar and the content
// area's crossings), an author's page and the reader, drawn by MyGo, on the
// library, reading and subscription packages.
package app

import (
	"context"
	"log"
	"slices"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"trie/internal/explore"
	"trie/internal/library"
	"trie/internal/linkicons"
	"trie/internal/locales"
	"trie/internal/motion"
	"trie/internal/reader"
	"trie/internal/reading"
	"trie/internal/subscription"
	"trie/internal/theme"
)

// Options are what the window runs on.
type Options struct {
	DataDir string // the library's folder, for the thumbnails' cache
	Store   *library.Store
	Reading *reading.Service
	// Subscriptions may be nil: then nothing is refreshed or added.
	Subscriptions *subscription.Service
	// Explore is the catalog and its recommendations; nil leaves 探索 saying
	// it is not available.
	Explore *explore.Service
	// LinkIcons keeps the icons of the sites the links of articles' bodies go
	// to, which the reader shows before the links' words; nil shows the web
	// page mark for them all.
	LinkIcons *linkicons.Service
	// Post runs fn on the window's thread and builds a frame after it
	// (Window.Update). Nil runs the jobs' results as the next frame is
	// built, the way a tester wants them.
	Post func(fn func())
	// Sync runs the jobs at once, on the calling goroutine, for tests and
	// screenshots; otherwise each runs on a goroutine of its own.
	Sync bool
	// Refresh reads the subscriptions once as the window opens.
	Refresh bool
	// Thumbs is the tests' stand-in for articles' pictures: set, the cards
	// load none (keepPic); nil uses the library and the network (thumb.go).
	Thumbs func(id string, index int) (*ui.Bitmap, error)
	// SetLocale chooses the interface's language (mygo.App.SetLocale), from
	// the settings panel. Nil, as in the tests, keeps dates in Chinese.
	SetLocale func(tag string)
	// NewWebView makes a web view in the window (Window.NewWebView), for the
	// boards of the reader's directions (direction.go). Nil, as in the tests,
	// shows none.
	NewWebView func(mygo.WebViewOptions) (*mygo.WebView, error)
	// Raise brings the window forward.
	Raise func()
	// Play is a run TRIE_PLAY presses through: the first-run panel stays shut, over none of its steps.
	Play bool
	// SideChanged is called as the sidebar is folded away or brought back (SideHidden), for the menu bar's item that
	// does it to name what it does next.
	SideChanged func()
}

// page is what the content area shows: a sidebar tab (home, favorites,
// explore, directions), an author's page or an article.
type page struct{ kind, id string }

var tabs = []struct {
	kind  string
	label func() string
	icon  string
}{{"home", locales.TabHome, "home"}, {"favorites", locales.TabFavorites, "favorites"}, {"explore", locales.TabExplore, "explore"},
	{"directions", locales.TabDirections, "directions"}}

// App is the window's state; its view builds the interface from it.
type App struct {
	opt   Options
	theme *ui.Theme

	// warming is set while a page is laid out unseen (warm.go): it asks for nothing.
	warming bool
	// frameAt is this frame's time, which the texts that fly go by (end).
	frameAt time.Time

	lib     library.LibraryState
	authors []*author
	icons   map[string]*siteIcon // by source ID

	// Navigation: the page showing, where going
	// back goes, the change asked for in this build and shown in the next,
	// how the page showing came, how it showed as last built (comeIn), and
	// the page left, built on for its exit.
	page    page
	from    []page
	next    *move
	came    *move
	showing pageLook
	left    *leaving

	kbd    bool       // the last input was a key: what it does shows at once
	kbdAt  [2]float32 // where the pointer was as the keys took over, which moving it from gives back to it (keysOrPointer)
	kbdSet bool
	// keyFocus: the keys moved the focus last, or pressed what has it, as a focus ring shows, until the pointer presses.
	keyFocus bool
	side     sideFold // the sidebar folded away (side.go)
	Reduce   bool     // the app's own switch for less motion (tests)
	// lessMotion is still(c) as this frame began, for what is drawn without the context (give).
	lessMotion bool

	lay     *motion.Lay
	layRow  string // the article whose row the ground goes back to
	flights []*flight
	run     uint64
	chips   map[string]int  // a sidebar chip is built anew to take its face back
	chipFly map[string]bool // while the face flies back into it
	area    ui.Rect         // the content area, as the frame before laid it out

	moonBack *moonBack // a list's moon waning as the article's reader is left
	viewer   viewer    // a picture shown large
	films    filmShelf // the films of bodies as they play (films.go)
	dirs     dirs      // the reader's directions and the round drawing one (direction.go)

	lists   map[string]*listState // an author's page by source ID
	readers map[string]*readerPage
	thumbs  map[string]*thumb
	// Where each article was read to in this session, kept as each reader
	// is left.
	positions map[string]reader.Position
	fontSize  float32 // the body's size, for the session
	wide      bool    // 宽松

	refresh refreshState
	fresh   map[string]bool // authors with new articles from the last refresh
	slides  map[any]*slide  // where each list's selected ground was last (slideGround)

	home     *homeState // 首页
	fav      *favState  // 收藏
	ex       *exploreState
	trials   map[string]*trial      // Explore's posts opened, by the library ID they are kept by
	byURL    map[string]string      // the library's articles by every address they are known by (postID)
	chipAt   map[string]ui.Rect     // the sidebar's faces, as the frame before laid them out
	flights2 []*faceFlight          // faces flying to and from the sidebar
	lights   map[string]time.Time   // places a face, or a capture, just landed on
	parting  map[string]*partingRow // sidebar rows of authors just let go, kept a beat
	faceLeft map[string]bool        // rows whose face flew off as they were let go

	layers  layers
	toast   toastState
	capture captureState // what the reader's agents read (capture.go, 交给 AI)
	prefs   prefs        // the reader's choices kept with the library (prefs.go)
	// A work's colours as measured on its first screen, and the typefaces galleries name as the app has them (workfacts.go).
	palettes map[string]*workPalette
	faces    map[string]*face
	// Faces on their way onto the notice and back (trip), the notice's face
	// and the authors' faces in 收藏, as the frame before laid them out.
	trips      []*faceFlight
	noticeFace ui.Rect
	shelfFaces map[string]ui.Rect
	// How the rows of the page left for an article draw its title, for the
	// title to travel back to (openAs).
	looks     map[string]titleLook
	scrolling *ui.ScrollState // the live page's, for the scrollbar
	ruler     rulerState
	noDrag    []ui.Rect // controls under the window's drag strip, from the frame before

	waiting []func() // results waiting for the next build (Options.Post nil)
	warmed  int      // frames of the warm-up drawn (warm.go)
	behind  float32  // how far out of focus the page behind a layer is, this frame (View)
	hover   string   // the article whose row the pointer rests on
	pinned  bool     // hover was pressed (Press), not pointed at
	// The author whose sidebar row the pointer rests on, and since when.
	hoverAuthor   string
	hoverAuthorAt time.Time
	hoverAt       time.Time
	movedAt       time.Time // when the page last changed
	pressed       []string  // Press's, for the next build
	busy          bool      // a library change is being saved
	saves         []save    // library changes waiting for the one being saved, in the order they were made
	said          []string  // for screen readers to read out at the next build
	errText       string
	booted        bool
	winH          float32 // the window's height, as the last frame laid it out
}

// New makes the window's state from the library.
func New(opt Options) (*App, error) {
	lib, err := opt.Store.Library()
	if err != nil {
		return nil, err
	}
	t := theme.UI()
	t.TooltipDelay = motion.TipWait
	a := &App{opt: opt, theme: t, page: page{kind: "home"}, chips: map[string]int{}, chipFly: map[string]bool{},
		lists: map[string]*listState{}, readers: map[string]*readerPage{}, thumbs: map[string]*thumb{},
		positions: map[string]reader.Position{}, fontSize: theme.ReadingSize, icons: map[string]*siteIcon{}, fresh: map[string]bool{},
		ex: newExploreState(), trials: map[string]*trial{}, chipAt: map[string]ui.Rect{}, lights: map[string]time.Time{},
		parting: map[string]*partingRow{}, faceLeft: map[string]bool{}, shelfFaces: map[string]ui.Rect{},
		looks: map[string]titleLook{}}
	a.accept(lib)
	a.prefs = readPrefs(opt.DataDir)
	a.startAgents()
	if opt.Reading != nil {
		opt.Reading.Mended = func(id string) { a.post(func() { a.mended(id) }) }
		if opt.LinkIcons != nil {
			opt.Reading.Icons = func(links []string) { opt.LinkIcons.WantLater(reader.LinkHosts(links)) }
		}
	}
	return a, nil
}

// accept takes a library the store gave back, unless an older one. A reading position, saved without a new revision,
// stays where it is newer than the one lib was read with.
func (a *App) accept(lib library.LibraryState) {
	if a.lib.Revision > lib.Revision && len(a.lib.Sources) > 0 {
		return
	}
	placed := map[string]*library.ReadingPosition{}
	for _, art := range a.lib.Articles {
		if art.ReadingPosition != nil {
			placed[art.ID] = art.ReadingPosition
		}
	}
	for i := range lib.Articles {
		art := &lib.Articles[i]
		// Also one saved on the article a post moved from, whose ID the one it moved into keeps as an alias.
		for _, id := range append([]string{art.ID}, art.Aliases...) {
			if p := placed[id]; p != nil && (art.ReadingPosition == nil || p.UpdatedAt > art.ReadingPosition.UpdatedAt) {
				moved := *p
				moved.ArticleID = art.ID
				art.ReadingPosition = &moved
			}
		}
	}
	moved := movedIn(a.lib, lib)
	a.lib = lib
	a.derive()
	a.followMoved(moved)
}

// movedIn is, for each article of was that moved in now, the article now keeps it as: the one given its ID as an
// alias it did not have.
func movedIn(was, now library.LibraryState) map[string]string {
	had := make(map[string][]string, len(was.Articles)) // was's articles' aliases, by ID
	for _, art := range was.Articles {
		had[art.ID] = art.Aliases
	}
	moved := map[string]string{}
	for _, art := range now.Articles {
		for _, id := range art.Aliases {
			if _, ok := had[id]; ok && id != art.ID && !slices.Contains(had[art.ID], id) {
				moved[id] = art.ID
			}
		}
	}
	return moved
}

// followMoved takes what was open on posts that moved to the articles they moved into: their readers and places, and
// the pages that show or go back to them. A post read is then one reader under the ID the library keeps: not two,
// nor one whose place a later post given the old address would take.
func (a *App) followMoved(moved map[string]string) {
	for old, now := range moved {
		open := a.page == page{"reader", old}
		if rp := a.readers[old]; rp != nil {
			if a.readers[now] == nil || open {
				rp.id, a.readers[now] = now, rp
			}
			delete(a.readers, old)
		}
		if p, ok := a.positions[old]; ok {
			if _, has := a.positions[now]; !has || open {
				p.ArticleID, a.positions[now] = now, p
			}
			delete(a.positions, old)
		}
		to := func(ps ...*page) {
			for _, p := range ps {
				if *p == (page{"reader", old}) {
					p.id = now
				}
			}
		}
		all := func(ps []page) {
			for i := range ps {
				to(&ps[i])
			}
		}
		to(&a.page)
		all(a.from)
		for _, m := range []*move{a.next, a.came} {
			if m != nil {
				to(&m.to)
				all(m.from)
			}
		}
		if a.left != nil {
			to(&a.left.page)
			all(a.left.from)
		}
	}
}

// do runs job off the window's thread and its result on it.
func (a *App) do(job func() func()) {
	if a.opt.Sync {
		a.post(job())
		return
	}
	go func() { a.post(job()) }()
}

func (a *App) post(fn func()) {
	if fn == nil {
		return
	}
	if a.opt.Post != nil {
		// What the reader's agents asked for moves on with each result, frame or none: macOS builds no frame for a
		// window out of sight, closed or under the screen's lock (captureFrame).
		a.opt.Post(func() {
			fn()
			a.captureFrame()
		})
		return
	}
	a.waiting = append(a.waiting, fn)
}

var bg = context.Background()

// still reports whether motion should move nothing: the desktop asks for
// less motion, or the app's switch does.
func (a *App) still(c *ui.Context) bool { return a.Reduce || c.Preferences().ReduceMotion }

// tr returns t as the moment asks: at once after a key, without moving
// under less motion.
func (a *App) tr(c *ui.Context, t ui.ElementTransition) ui.ElementTransition {
	switch {
	case a.kbd:
		return motion.Instant(t)
	case a.still(c):
		return motion.Still(t)
	}
	return t
}

// ease is a change of colour or opacity over d along the one curve, at once
// after a key.
func (a *App) ease(d time.Duration) ui.Animation {
	if a.kbd {
		return ui.Animation{Duration: time.Nanosecond}
	}
	return ui.Animation{Duration: d, Ease: motion.Ease, NonMotion: true}
}

// glow is a light coming up or going on the standard spring, as a picture
// under the pointer brightens; at once after a key.
func (a *App) glow() ui.Animation {
	if a.kbd {
		return ui.Animation{Duration: time.Nanosecond}
	}
	return motion.NonMotion(motion.Carry)
}

// observe keeps what the last input was: a key marks
// the keyboard, the pointer moving clears it.
func (a *App) observe(ev ui.InputEvent) {
	switch ev.Kind {
	case ui.InputKeyDown, ui.InputKeyUp:
		if ev.Kind == ui.InputKeyDown && ev.Key != ui.KeyUnknown {
			a.kbd = true
		}
		// The keys that move the focus, or press what has it, show it (a Tab into the window comes up where it went).
		switch ev.Key {
		case ui.KeyTab, ui.KeyEnter, ui.KeySpace, ui.KeyUp, ui.KeyDown, ui.KeyLeft, ui.KeyRight:
			a.keyFocus = true
		}
	case ui.InputPointerDown, ui.InputPointerMove:
		a.kbd, a.pinned = false, false
		a.keyFocus = a.keyFocus && ev.Kind == ui.InputPointerMove
	}
}

// keysOrPointer keeps which drove last where observe cannot see it: a key held down marks the keys whatever has the
// focus, none having it too, which observe does not see; while the keys drive, the pointer is followed, and moved, it
// drives again. Only then does the window build as the pointer moves (PointerPosition), as observe hears no moves.
func (a *App) keysOrPointer(c *ui.Context) {
	if len(c.KeysDown()) > 0 {
		a.kbd = true
	}
	if !a.kbd {
		a.kbdSet = false
		return
	}
	x, y, _ := c.Root().PointerPosition()
	switch {
	case !a.kbdSet:
		a.kbdAt, a.kbdSet = [2]float32{x, y}, true
	case max(x-a.kbdAt[0], a.kbdAt[0]-x, y-a.kbdAt[1], a.kbdAt[1]-y) > 2:
		a.kbd, a.pinned, a.kbdSet = false, false, false
	}
}

// View builds the window.
func (a *App) View(c *ui.Context) {
	hourCycle = c.Region().HourCycle
	a.lessMotion = a.still(c)
	c.SetTheme(a.theme)
	_, a.winH = c.Size()
	a.frameAt = c.Now()
	for len(a.waiting) > 0 {
		fns := a.waiting
		a.waiting = nil
		for _, fn := range fns {
			fn()
		}
	}
	if !a.booted {
		a.booted = true
		a.boot(c)
	}
	a.refreshHourly(c)
	a.keysOrPointer(c)
	if len(a.pressed) > 0 {
		a.presses(c)
	}
	if l := a.left; l != nil && c.Now().Sub(l.at) >= l.takes() {
		a.left = nil // once it has gone (leave)
	}
	if m := a.next; m != nil {
		a.movedAt = c.Now()
		// A crossing cut short goes on from how each page showed: the page left from how it last showed, coming in
		// or not; the page coming, unseen and a little closer, or, still going, as it last showed going.
		m.start = pageLook{0, motion.Defocus, m.depth.Crossing().From}
		if l := a.left; l != nil && l.page == m.to {
			m.start = l.pageLook
		}
		a.left = &leaving{page: a.page, from: a.from, move: m, at: c.Now(), was: a.showing}
		if a.page.kind == "direction" {
			a.left.board, a.dirs.foldLook = a.dirs.foldLook, boardFoldLook{}
		}
		a.leaveReader(a.page, m.to)
		a.next, a.page, a.from, a.came = nil, m.to, m.from, m
		if m.kbd {
			a.left = nil // gone at once, without a copy
			c.DisableAnimations()
		}
		if m.chip != "" {
			a.chips[m.chip]++ // built anew, it appears, and the face flies into it
			a.chipFly[m.chip] = true
		}
	}
	a.shortcuts(c)
	holes := a.noDrag
	a.noDrag = nil
	root := ui.Row(c).Fill().AlignItems(ui.Stretch).Background(theme.Window).Font(theme.Sans).FontSize(theme.FontSize).
		LineHeight(theme.LineHeight).FontFeatures(theme.Numbers).TextColor(theme.Text).ObserveInput(a.observe)
	// The page behind a dialog, 新建方向's paper, the settings or the first-run panel goes out of focus while it shows.
	target, d := float32(0), a.layers.out
	if a.layers.dialog != nil || a.dirs.form != nil || a.layers.sheet || a.layers.welcome.showing() {
		target, d = motion.Behind, a.layers.in
	}
	var behind float32
	if a.kbd || d == 0 {
		behind = root.Jump("behind", target)
	} else {
		behind = root.AnimateTo("behind", target, motion.Fade(d))
	}
	a.behind = behind
	if behind > 0.01 {
		if !a.still(c) {
			root.Blur(behind) // with less motion nothing blurs: the shade alone covers the page
		}
	} else if a.warmed <= warmFrames && !a.opt.Sync {
		a.warmed++ // past warmFrames once it is over, so the warm dialog goes too
		if a.warmed <= warmFrames {
			root.Blur(warmBlur)
			c.Invalidate()
		}
	}
	root.Children(func() {
		a.sidebar(c)
		a.stage(c)
	})
	if a.moonBack != nil && !a.moonBack.started {
		a.moonBack = nil // the page gone back to does not show its row
	}
	a.dragStrip(c, holes)
	a.captureFrame()
	a.buildLayers(c)
	// What Explore says as it changes (a room crossed, a subscription), for screen readers.
	if a.ex.live != "" {
		c.Announce(a.ex.live)
		a.ex.live = ""
	}
	for _, text := range a.said {
		c.Announce(text)
	}
	a.said = nil
	ui.Overlay(c, func() {
		// A text that flies is MyGo's on its way (end): it is let go once it has landed.
		live := a.flights[:0]
		for _, f := range a.flights {
			if left := f.over().Sub(c.Now()); left > 0 {
				live = append(live, f)
				c.After(left)
			}
		}
		a.flights = live
		a.faceFlights(c)
		a.tripsView(c)
	})
}

// dragStrip is the window's drag strip: the top 38
// DIPs move the window, but for the controls there.
func (a *App) dragStrip(c *ui.Context, holes []ui.Rect) {
	ui.Box(c.Key("titlebar")).Absolute().Left(0).Top(0).Right(0).Height(38).DragWindow().AccessHidden(true).
		HitTest(func(x, y float32, r ui.Rect) bool {
			for _, h := range holes {
				if x >= h.X && x < h.X+h.W && y >= h.Y && y < h.Y+h.H {
					return false
				}
			}
			return true
		})
}

// control notes e, a control that may lie under the drag strip, where the
// frame before showed it (a sticky bar's, a scrolled band's).
func (a *App) control(e ui.Element) ui.Element {
	if r := e.Bounds(); r.Y < 38 && r.W > 0 {
		a.noDrag = append(a.noDrag, r)
	}
	return e
}

// boot runs once, with the first frame: the launch's refresh, which reads
// the subscriptions again as the app opens (each hour after, refreshHourly).
func (a *App) boot(c *ui.Context) {
	if !a.opt.Sync {
		go warmFonts()
	}
	if a.opt.Refresh && a.opt.Subscriptions != nil && len(a.authors) > 0 {
		a.refreshFeeds(false)
	}
}

// mutate saves a change to the library and takes the library it gives
// back; after runs once it is saved.
func (a *App) mutate(action library.LibraryAction, after func()) { a.mutateOr(action, after, nil) }

// save is a library change and what runs once it is saved, or is not; or a write of its own (write: a reading
// position), which gives back no library.
type save struct {
	action        library.LibraryAction
	write         func() error
	after, failed func()
}

// mutateOr is mutate, with failed run when the change is not saved. A change
// made while another is being saved waits for it, so changes save one at a
// time and in the order they were made.
func (a *App) mutateOr(action library.LibraryAction, after, failed func()) {
	a.queueSave(save{action: action, after: after, failed: failed})
}

// queueSave saves s once the changes made before it are saved.
func (a *App) queueSave(s save) {
	a.saves = append(a.saves, s)
	if !a.busy {
		a.saveNext()
	}
}

// saveNext saves the first waiting change; busy holds until none is left.
func (a *App) saveNext() {
	if len(a.saves) == 0 {
		a.busy = false
		return
	}
	s := a.saves[0]
	a.saves = a.saves[1:]
	a.busy = true
	store := a.opt.Store
	a.do(func() func() {
		var lib library.LibraryState
		var err error
		if s.write != nil {
			err = s.write()
		} else {
			lib, err = store.Mutate(s.action)
		}
		return func() {
			switch {
			case err != nil:
				if s.write == nil {
					a.fail(locales.ErrorNotSaved(err.Error()))
				}
				if s.failed != nil {
					s.failed()
				}
			default:
				if s.write == nil {
					a.accept(lib)
				}
				if s.after != nil {
					s.after()
				}
			}
			a.saveNext()
		}
	})
}

// Quitting writes, before the app quits, what is waiting to be written: the
// places not saved yet and the changes waiting their turn, at once and in
// order, behind the one being written. Their results come to no window.
func (a *App) Quitting() {
	busy := a.busy
	a.busy = true // the places join the queue, not a write of their own off this thread
	a.keepPlaces()
	saves := a.saves
	a.saves, a.busy = nil, busy
	for _, s := range saves {
		var err error
		if s.write != nil {
			err = s.write()
		} else {
			_, err = a.opt.Store.Mutate(s.action)
		}
		if err != nil {
			log.Print("Not saved as the app quit: ", err)
		}
	}
}
