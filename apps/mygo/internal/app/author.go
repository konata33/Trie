package app

import (
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"trie/internal/library"
	"trie/internal/locales"
	"trie/internal/motion"
	"trie/internal/reader"
	"trie/internal/theme"
)

// A subscribed author's page reads as their journal: everything they wrote,
// newest first, down the reading column, each entry its date, its title,
// its picture and how it opens, hairlines between. Beside it runs a rail of
// what they wrote, one tick an article: the page's scrollbar, the article
// in view an amber pill on it.

// listState is what an author's page keeps: its scroll, the list cursor
// (the entry J and K move, which Tab enters on) and the search.
type listState struct {
	scroll   ui.ScrollState
	cursor   string
	query    string
	queried  string    // the search as the page last built it
	searched time.Time // the frame the search last changed in
	search   bool      // the search field is open
	focus    string    // the entry J or K moved the cursor to, to focus
	rows     map[string]ui.Rect
	held     bool // the rail is held: its pointer scrubs
	tick     int  // the rail's tick under the pointer as the page last built live, -1 for none

	focused string // the entry whose button had the focus as the page last built
	pointed string // the entry the pointer last came onto, unless the keys moved on since: S keeps it
	back    *move  // the move back from an article the focus was last given back on

	crossing uint64 // the crossing between Explore and the page that flies its first screen (shareShot)
}

func (a *App) list(id string) *listState {
	l := a.lists[id]
	if l == nil {
		l = &listState{rows: map[string]ui.Rect{}, tick: -1}
		a.lists[id] = l
	}
	return l
}

// shown is what the page lists: the author's articles under the search, by
// their titles, names and addresses (an old one still finds its article).
func (a *App) shown(au *author, query string) []*library.Article {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return au.arts
	}
	var out []*library.Article
	for _, art := range au.arts {
		hay := []string{art.Title, art.URL, au.src.DisplayName, au.src.Host}
		hay = append(hay, art.Authors...)
		hay = append(hay, art.Aliases...)
		for _, h := range hay {
			if strings.Contains(strings.ToLower(h), q) {
				out = append(out, art)
				break
			}
		}
	}
	return out
}

// authorPage builds author id's page, whose back button goes to the last of from; live is false for the page left,
// built on for its exit as it was, its rail too.
func (a *App) authorPage(c *ui.Context, id string, from []page, live bool) {
	au := a.writer(id)
	if au == nil {
		return
	}
	l := a.list(id)
	p := page{"author", id}
	items := a.shown(au, l.query)
	if live {
		l.focused = ""
		// Typed (whether or not the app saw a key: an input method), or cleared from the keys, the entries change at once
		// (DESIGN.md 键盘), what goes too, which leaves as the frame before set it to; only 清除搜索, pressed, fades.
		if l.query != l.queried {
			if a.kbd || l.search || l.query != "" {
				c.DisableAnimations()
			}
			l.queried, l.searched = l.query, c.Now()
		}
		// Back from an article by the keys, the focus comes back to its entry.
		if m := a.came; a.kbd && m != nil && m != l.back && m.kbd && m.depth == motion.Back && m.to == p {
			l.back, l.focus = m, l.cursor
		}
	}
	col := a.column()
	sc := ui.Scroll(c.Key("scroll")).TrackScroll(&l.scroll).Grow(1).FillWidth().Scrollbars(false)
	view := sc.LayoutBounds()
	var foot float32
	sc.Children(func() {
		ui.Column(c).FillWidth().MinHeight(view.H).Children(func() {
			ui.Column(c).FillWidth().MaxWidth(col+80).AlignSelf(ui.Center).Padding(0, 40, 140, 40).Children(func() {
				a.band(c, func() { a.backLink(c, backLabel(a, backOf(from))) }, func() {
					a.searchField(c, &l.query, &l.search, locales.AuthorSearchLabel(), locales.AuthorSearchPlaceholder())
				})
				foot = bandFoot + a.authorHead(c, au, p, live)
				cursor := l.cursor
				if !containsArticle(items, cursor) && len(items) > 0 {
					cursor = items[0].ID
				}
				// The entries reach 16 past the column, so that the keyboard's ground has room round the words.
				entries := ui.Column(c.Key("entries")).Margin(0, -16).Role(ui.RoleList).Label(locales.AuthorArticles(au.src.DisplayName))
				entries.Children(func() {
					// Articles coming or going other than by the search, as a refresh brings a new one, move as a list's do
					// (DESIGN.md 增删和重排): the rest slide to their places as the new one grows out of its own once clear.
					searched := l.searched.Equal(c.Now())
					ids := make([]string, len(items))
					for i, art := range items {
						ids[i] = art.ID
					}
					moves := gridMoves(c, entries, ids, 1, live && !searched && !a.kbd && !a.still(c), true)
					for i, art := range items {
						a.entry(c, l, p, art, i == 0, art.ID == cursor, live, searched, moves[i])
					}
				})
				if len(items) == 0 {
					if strings.TrimSpace(l.query) != "" {
						// Cleared, it fades out as the entries fade in, and the field folds up.
						ui.Column(c.Key("none")).Margin(28, 0, 0, 0).Transition(a.fades(c)).Children(func() {
							ui.Text(c, locales.CommonNoMatchingArticles()).FontSize(theme.Body).LineHeight(20.0 / 13).TextColor(theme.Muted)
							if a.linkButton(c, "clear", locales.CommonClearSearch(), false, false).Margin(8, 0, 0, 0).Clicked() {
								l.query, l.search = "", false
							}
						})
					} else if a.exPersonOf(id) == nil {
						// Someone only Explore has, with nothing of theirs read yet, has the page end at its head.
						a.emptyState(c, "mailbox", locales.AuthorEmptyTitle(), "", nil)
					}
				}
			})
		})
	})
	// The rail stands for the scrollbar here; it waits under the head
	// until the head has scrolled away.
	if live {
		a.scrolling = nil
	}
	a.rail(c, l, items, view, max(0, foot+8-railTop-l.scroll.Y), live)
}

func containsArticle(arts []*library.Article, id string) bool {
	for _, art := range arts {
		if art.ID == id {
			return true
		}
	}
	return false
}

// band is the 52 band every page starts with (ui/page PageBand): something
// on the left, clear of the sidebar's button, controls on the right; 32 under it.
func (a *App) band(c *ui.Context, left, right func()) {
	row := ui.Row(c.Key("band")).MinHeight(52).FillWidth().Padding(14, 0, 6, 0)
	a.clearOfSide(c, row).Margin(0, 0, 32, 0).Gap(8).AlignItems(ui.Center).ZIndex(3).Children(func() {
		left()
		ui.Box(c).Grow(1)
		right()
	})
}

// backLink is "‹ 首页": the way back; its glyph sits 8 out so the word keeps
// the page's left edge.
func (a *App) backLink(c *ui.Context, label string) {
	if a.backButton(c, label) {
		a.back(c)
	}
}

// backButton is backLink's look, reporting whether it was chosen: the way
// back out of something other than a page.
func (a *App) backButton(c *ui.Context, label string) bool {
	b := ui.ButtonBase(c.Key("back")).Label(label).Height(28).Margin(0, 0, 0, -8).Padding(0, 10, 0, 6).Gap(4).Radius(6).AlignItems(ui.Center).
		MaxWidth(220).FocusRing(false)
	color, bg := theme.Text2, ui.Transparent
	if b.Hovered() {
		color, bg = theme.Text, theme.Hover
	}
	if a.pressing(b) {
		bg = theme.Selected // pressed, a step up
	}
	b.Background(b.AnimateColor("bg", bg, a.ease(motion.FadeIn))).TextColor(b.AnimateColor("fg", color, a.ease(motion.FadeIn)))
	if b.FocusVisible() {
		b.FocusRing(true)
	}
	a.control(b)
	b.Children(func() {
		a.icon(c, "back", 16, false)
		ui.Text(c, label).FontSize(theme.Body).LineHeight(16.0 / 13).SingleLine().Ellipsis("…").Shrink(1)
	})
	return b.Clicked()
}

// searchField is the band's search, folded to its icon until it is wanted
// (ui/fields SearchField collapsed): 224 wide open, gliding over 250 ms, one
// box whose words fade in as it opens and out, as they were, as it folds.
// query is what is typed, search whether it was asked open.
func (a *App) searchField(c *ui.Context, query *string, search *bool, label, placeholder string) {
	open := *search || *query != ""
	box := ui.Row(c.Key("search")).Height(32).Padding(0, 8).Gap(8).Radius(6).AlignItems(ui.Center).ClipX().Shrink(0)
	w := float32(32)
	if open {
		w = 224
	}
	if a.kbd || a.still(c) {
		box.Width(box.Jump("w", w))
	} else {
		box.Width(box.AnimateTo("w", w, motion.Follow))
	}
	ground, edge, color := ui.Transparent, ui.Transparent, theme.Muted
	if open {
		ground, edge = theme.Field, theme.Line
	} else if box.Hovered() {
		ground, color = theme.Hover, theme.Text2
	}
	box.Background(box.AnimateColor("bg", ground, a.ease(motion.FadeIn))).InsetShadow(0, 0, 0, 1, box.AnimateColor("edge", edge, a.ease(motion.FadeIn))).
		TextColor(color)
	a.control(box)
	box.Children(func() {
		if !open {
			b := ui.ButtonBase(c.Key("open")).Label(label).Size(16, 16).FocusRing(false)
			if b.Clicked() {
				*search = true
			}
			ink := theme.Muted
			if box.Hovered() {
				ink = theme.Text2
			}
			b.Children(func() { a.dotIcon(c, b, "search", 16, iconLook{ink: ink}) })
			a.tip(c, b, locales.CommonSearch()+" · ⌘F", false)
			return
		}
		a.icon(c, "search", 16, false)
		in := ui.TextInputBase(c.Key("query"), query).Label(label).Placeholder(placeholder).Grow(1).Height(32).FontSize(theme.Body).
			PlaceholderColor(theme.Muted).CaretColor(theme.Accent).TextColor(theme.Text).AutoFocus().Transition(a.fades(c))
		if in.Focused() {
			box.FocusRing(true).FocusRingOffset(-2)
		}
		if in.OverlayShortcut(0, ui.KeyEscape) {
			*query, *search = "", false
		}
		if in.FocusLeft() && *query == "" {
			*search = false
		}
	})
}

// authorHead is the head of the journal. With the first screen of their own
// site, it is that screen, clear and in its own colours, at half its size
// across the reading column and lifted off the page like a print (siteShot);
// their face stands on its foot, half in it; under it, beside the face, their
// name and their site. With none to be had, it is a name plate: the face,
// and beside it, the two centred on it, the name and the site. Come from the
// sidebar, the face flies out of its chip and the name travels with it;
// going back, they return. It gives how tall it is, for the rail to wait
// under: as laid out, its name in as many lines as it takes; before it is,
// with a one-line name.
func (a *App) authorHead(c *ui.Context, au *author, p page, live bool) float32 {
	var head ui.Element
	tall := float32(portrait)
	if pic := a.sitePic(au.src); pic == nil || !pic.done || pic.bmp != nil {
		col := min(a.column(), a.area.W-80)
		h := float32(math.Round(float64(col / shotAspect)))
		// The same element as the name plate's row, should the picture turn out missing: the name in it stays itself as
		// it flies in (end).
		head = ui.Column(c.Key("head")).FillWidth().Margin(0, 0, headGap, 0).Children(func() {
			// The screen and the face on its foot are one piece, which the Explore card opening the page grows into
			// and folds back into (shareShot): the face rides the screen's foot, over it, all the way.
			frame := ui.Box(c.Key("frame")).FillWidth().Height(h)
			a.shareShot(c, frame, p.id)
			frame.Children(func() {
				a.siteShot(c, au.src, pic)
				ui.Box(c.Key("portrait")).Absolute().Left(faceInset-portraitRing).Bottom(-portrait/2-portraitRing).
					Size(portrait+2*portraitRing, portrait+2*portraitRing).Radius(portrait/2 + portraitRing).Background(theme.Window).Center().AccessHidden(true).
					Children(func() { a.headFace(c, au, p, portrait, live) })
			})
			a.headWords(c, au, p).Margin(nameDrop, 0, 0, faceInset+portrait+20)
		})
		tall = h + nameDrop + nameLine(au.src.DisplayName) + 2 + 20
	} else {
		head = ui.Row(c.Key("head")).FillWidth().Margin(0, 0, headGap, 0).Gap(20).AlignItems(ui.Center).Children(func() {
			a.headFace(c, au, p, portrait, live)
			a.headWords(c, au, p).Grow(1).Shrink(1)
		})
	}
	if h := head.LayoutBounds().H; h > 0 {
		return h
	}
	return tall
}

// siteShot is the first screen of an author's site at the head of their page,
// filling its frame: from its top, at half its size, in a print's shadow; resting dimmed
// by how light it is, lit under the pointer, and opening the site, as their
// address under it does (so neither the keys nor a screen reader stop on it);
// on its way, the surface breathing.
func (a *App) siteShot(c *ui.Context, src *library.Source, pic *favPic) {
	b := ui.ButtonBase(c.Key("shot")).Label(src.Host).Absolute().Fill().Radius(10).ClipX().ClipY().Background(theme.Surface).
		Shadow(0, 0, 0, 1, theme.LineSoft).Shadow(0, 16, 32, -16, theme.ShadowShot).TabStop(false).FocusRing(false).AccessHidden(true)
	if pic == nil || !pic.done {
		b.Opacity(1 - 0.45*breathe(b.Loop("breathe", 2*motion.Breathe, ui.Linear)))
	}
	if b.Clicked() && src.HomeURL != "" {
		a.openExternal(c, src.HomeURL)
	}
	a.tip(c, b, locales.CommonOpenInBrowser(), false)
	b.Children(func() {
		if pic == nil || pic.bmp == nil {
			return
		}
		fade := a.picFade(c, pic)
		picImage(c, pic.bmp, true, fade)
		bright := pic.rest
		if b.Hovered() {
			bright = pic.lit
		}
		bright = b.AnimateTo("bright", bright, a.glow())
		if v := (1 - bright) * fade; v > 0.001 {
			ui.Box(c).Absolute().Fill().Background(theme.Darken).Opacity(v)
		}
	})
}

// shotMatch pairs the first screen at the head of author page id with the
// Explore card that opens it.
type shotMatch struct{ id string }

// shareShot makes e, an Explore card or the first screen at the head of
// author page id (each with what stands on it: the card's words, the face), one with the other while the pages cross
// between Explore and that page: both fly, so that one fades into the other as their frame
// grows into the head or folds back into the card (as share does in 收藏).
func (a *App) shareShot(c *ui.Context, e ui.Element, id string) {
	m, p := a.came, page{"author", id}
	// Noted in the crossing's first frame, while the page left is still built, and kept for the whole flight.
	if m != nil && a.left != nil && a.left.move == m && (a.left.page.kind == "explore" && m.to == p || a.left.page == p && m.to.kind == "explore") {
		a.list(id).crossing = m.run
	}
	if l := a.lists[id]; l != nil && m != nil && !m.kbd && m.run == l.crossing && (m.depth == motion.Deep || m.depth == motion.Back) {
		e.Transition(a.tr(c, m.depth.Crossing().Shared(shotMatch{id})))
		if c.Now().Sub(a.movedAt) < crossingTime {
			e.Cache()
		}
		return
	}
	e.Transition(ui.ElementTransition{Match: shotMatch{id}})
}

// headWords are the name and, under it, the site; at their end, level with
// the name's first line, the subscription menu, or for someone not
// subscribed to, the pill that subscribes: after the site, so that the keys
// and a screen reader come to it last.
func (a *App) headWords(c *ui.Context, au *author, p page) ui.Element {
	id := au.src.ID
	return ui.Column(c.Key("words")).Children(func() {
		name := authorName(c, au.src.DisplayName).Role(ui.RoleHeading).Level(1)
		a.end(name, p, "name:"+id)
		ui.Row(c).Margin(2, 0, 0, 0).FontSize(theme.Body).LineHeight(20.0 / 13).Children(func() { a.siteLink(c, au.src) })
		mid := nameLine(au.src.DisplayName) / 2 // the first line's middle, which the pill (32) and the menu (24) centre on
		if who := a.exPersonOf(id); who != nil {
			a.follow(c, who.entry, "head").Absolute().Right(0).Top(mid - 16)
			return
		}
		more := a.sourceMenu(c, "more", au.src, false).Absolute().Right(0).Top(mid - 12).TextColor(theme.Muted)
		if more.Hovered() {
			more.Background(theme.Hover).TextColor(theme.Text)
		}
	})
}

// The head: the portrait 88 across in a ring of 4, its centre on the first
// screen's foot, faceInset in from its edge; the screen shotAspect wide to
// high, the top 480 of a site 1280 across; the name nameDrop under the
// screen; the entries headGap under the head. bandFoot is where the band
// ends, the 32 under it included.
const (
	portrait, portraitRing = 88, 4
	faceInset              = 24
	shotAspect             = 8.0 / 3
	nameDrop               = 8
	headGap                = 24
	bandFoot               = 52 + 32
)

// headFace is the face at the head of an author's page, size across, with
// its flight: out of the sidebar chip coming in from the row, back to it going back. Come in from anywhere else, it
// comes with its page.
func (a *App) headFace(c *ui.Context, au *author, p page, size float32, live bool) ui.Element {
	id := au.src.ID
	if l := a.left; l != nil && l.page == p && l.move.chip == id {
		// The page left, built on for its exit, keeps the face's place
		// but not the face: the face flies to its chip as itself.
		return ui.Box(c.Key("face-gone")).Size(size, size).Shrink(0)
	}
	f := a.face(c, a.iconOf(au.src), "face", size)
	switch m := a.came; {
	case !live:
		// The page left for an article: the face goes with its page.
	case m != nil && m.to == p && m.depth == motion.Deep && m.row && !c.Now().After(a.movedAt) && a.flying("name:"+id):
		// Its page's first frame, its name flying in: the face waits unseen, to set off with the name, which
		// takes its Match no sooner than the frame after (end).
		f.Opacity(0)
	case m != nil && m.to == p && m.depth == motion.Deep && m.row:
		// Come from the sidebar: the face flies out of its chip.
		t := m.depth.Crossing().Shared(faceMatch{id})
		t.ScaleContent = true
		f.Transition(a.tr(c, t))
	case m != nil && m.to == p && m.depth == motion.Deep && !c.Now().After(a.movedAt):
		// Come from elsewhere (a byline, a card), its page's first frame: no Match yet, so that it does not come out
		// of the chip, which showed it the frame before.
	default:
		// Where the face is, for its chip to take it back from.
		f.Transition(ui.ElementTransition{Match: faceMatch{id}})
	}
	return f
}

// siteLink is the address of an author's site with the arrow of a way out
// of the app, which opens it: muted, both lighting up under the pointer, the
// address underlined.
func (a *App) siteLink(c *ui.Context, src *library.Source) {
	if src.Host == "" {
		return
	}
	if src.HomeURL == "" {
		ui.Text(c, src.Host).TextColor(theme.Muted)
		return
	}
	site := ui.ButtonBase(c.Key("site")).Label(src.Host).Margin(0, -4).Padding(0, 4).Gap(4).Radius(6).AlignItems(ui.Center).FocusRing(false)
	color, mark := theme.Muted, theme.Faint
	if site.Hovered() {
		color, mark = theme.Text, theme.Text2
	}
	if site.FocusVisible() {
		site.FocusRing(true)
	}
	if site.Clicked() {
		a.openExternal(c, src.HomeURL)
	}
	a.control(site)
	site.Children(func() {
		t := ui.Text(c, src.Host).TextColor(site.AnimateColor("fg", color, a.ease(motion.FadeIn)))
		if site.Hovered() {
			t.Underline().UnderlineOffset(3)
		}
		a.icon(c, "openArrow", 12, false).TextColor(site.AnimateColor("mark", mark, a.ease(motion.FadeIn)))
	})
	a.tip(c, site, locales.CommonOpenInBrowser(), false)
}

// face is a round author face: the site icon toned for the dark interface,
// or an empty disc, never a letter.
func (a *App) face(c *ui.Context, ic *siteIcon, key string, size float32) ui.Element {
	box := ui.Box(c.Key(key)).Size(size, size).Radius(size/2).Background(theme.Selected).ClipX().ClipY().Shrink(0).
		InsetShadow(0, 0, 0, 1, theme.LineSoft).AccessHidden(true)
	return box.Children(func() {
		if ic == nil {
			return
		}
		pad := float32(0)
		if ic.inset {
			pad = size * 0.12
		}
		ui.Image(c, ic.toned).Fit(ui.Cover).Absolute().Left(pad).Top(pad).Right(pad).Bottom(pad).Radius(size / 2)
	})
}

// avatar is a person's face; with none, the first letter of their name on
// a quiet disc, as the sidebar shows them.
func (a *App) avatar(c *ui.Context, name string, ic *siteIcon, size float32) ui.Element {
	if ic != nil {
		return a.face(c, ic, "avatar", size)
	}
	fs := float32(theme.Label)
	if size >= 32 {
		fs = theme.Item
	}
	return ui.Box(c.Key("avatar")).Size(size, size).Radius(size/2).Background(theme.Selected).InsetShadow(0, 0, 0, 1, theme.LineSoft).Center().Shrink(0).
		AccessHidden(true).Children(func() {
		ui.Text(c, initial(name)).FontSize(fs).LineHeight(1).FontWeight(600).TextColor(theme.Text2)
	})
}

// entry is one article of the journal: the date it was written, with the
// moon of an article being read and the orbit of one kept; its title; its
// picture; and how it opens, three lines of what the feed gave. The pointer
// lays no ground over it; the keyboard's cursor takes the selected ground
// and a 1.5 amber line inside it.
func (a *App) entry(c *ui.Context, l *listState, p page, art *library.Article, first, cursor, live, searched bool, m cellMove) {
	row := ui.Box(c.Key(art.ID)).FillWidth()
	if searched {
		// A search cleared, the entries fade in where they stand (a search typed changes them at once).
		row.Transition(a.fades(c))
	} else {
		// Coming or going otherwise, as words without a ground of their own (gridCell).
		a.gridCell(c, row, m, false, true)
	}
	pv := art.Preview
	var pic *favPic
	wants := false
	if row.InViewMargin(600, 0) || a.favs().pics["keep:"+art.ID] != nil {
		pic, wants = a.entryPic(p, art)
	} else {
		if who := a.exPersonOf(p.id); who != nil {
			_, wants = who.works[art.ID]
		}
		wants = wants || pv != nil && pv.HasImage
	}
	pictured := wants && !(pic != nil && pic.done && pic.bmp == nil)
	row.Children(func() {
		if !first {
			ui.Box(c).Absolute().Top(0).Left(16).Right(16).Height(1).Background(theme.LineSoft).IgnoreInput(true)
		}
		b := ui.ButtonBase(c.Key("open")).Label(titleOf(art.Title)).FillWidth().Padding(28, 16).Radius(10).
			FocusRing(false).TabStop(cursor).KeyShortcuts(0, ui.KeyEnter)
		r := b.LayoutBounds()
		if b.Clicked() && live {
			l.cursor = art.ID
			a.open(c, art.ID, r)
		}
		if l.focus == art.ID {
			l.focus = ""
			b.Focus().ScrollIntoView()
		} else if b.Focused() && a.kbd {
			if l.cursor != art.ID && live {
				l.pointed = "" // the keys moved on (Tab) from where the pointer is
			}
			l.cursor = art.ID
		}
		if b.Focused() && live {
			l.focused = art.ID
		}
		focus := b.FocusVisible() || b.Focused() && a.kbd
		if focus {
			b.Background(theme.Selected).InsetShadow(0, 0, 0, 1.5, theme.Focus)
		}
		l.rows[art.ID] = r
		a.layInto(p, art.ID, r)
		b.Children(func() {
			ui.Column(c).FillWidth().Children(func() {
				ui.Row(c.Key("when")).Gap(8).AlignItems(ui.Center).FontSize(theme.Body).LineHeight(20.0 / 13).FontFeatures(theme.Numbers).Children(func() {
					if d := articleDate(art, false); d != "" {
						ui.Text(c, d).TextColor(theme.Text2).NoWrap()
					}
					a.progress(c, art)
					// Kept, the orbit closes and lights here as the favourite's does, coming in; let go, it opens, then
					// fades (DESIGN.md Icons). It is there, unseen, while the article is not kept.
					fade := a.ease(motion.FadeIn)
					if !art.Favorite {
						fade = a.ease(motion.FadeOut)
						if !a.kbd {
							fade.Delay = motion.Orbit - motion.FadeOut
						}
					}
					kept := a.orbit(c, "kept", 12, art.Favorite)
					kept.Opacity(kept.AnimateTo("shown", map[bool]float32{true: 1, false: 0}[art.Favorite], fade))
					if art.Favorite {
						kept.AccessHidden(false).Label(locales.CommonFavorited())
					}
				})
				t := entryTitle(c, titleOf(art.Title)).Margin(8, 0, 0, 0)
				a.end(t, p, "title:"+art.ID)
				a.looks[art.ID] = titleLook{entryTitle, theme.Subtitle}
				if pictured {
					a.entryPicture(c, pic, row.Hovered())
				}
				if pv != nil && pv.Excerpt != nil && *pv.Excerpt != "" {
					ui.Text(c, *pv.Excerpt).Margin(12, 0, 0, 0).FontSize(theme.Item).LineHeight(1.8).TextColor(theme.Text2).MaxLines(3).Ellipsis("…")
				}
			})
		})
		// Resting on an entry reads its article and lays it out, unseen (warm.go):
		// only a body the library keeps as it is (readAhead), so the pointer
		// alone never reaches the network: nothing is read before the click.
		hover := row.Hovered()
		if live && !hover && l.pointed == art.ID {
			l.pointed = ""
		}
		if hover && !a.kbd && live {
			l.pointed = art.ID
			if a.hover != art.ID {
				a.hover, a.hoverAt = art.ID, c.Now()
				if art.BodyStatus != "not_extracted" {
					a.readAhead(art.ID)
				}
			}
		} else if a.hover == art.ID && !a.pinned {
			a.hover = ""
		}
		// The favourite, beside the date, shown on the entry the pointer came onto (until the keys move on from it, as S
		// does) and on the keyboard's cursor, once the library has the article.
		if a.libArticle(art.ID) == nil {
			return
		}
		fav := a.favButton(c, art, 28, 14).Absolute().Right(10).Top(24).TabStop(false)
		fav.Opacity(fav.AnimateTo("show", map[bool]float32{true: 1, false: 0}[l.pointed == art.ID || focus || fav.Hovered()], a.ease(motion.FadeIn)))
	})
}

// entryTitle is an entry's title: 20, two lines at most.
func entryTitle(c *ui.Context, s string) ui.Element {
	// 500: New York has one weight, and PingFang's medium is as dark as it is; its semibold stood heavier in the column.
	return ui.Text(c, s).Font(reader.TitleFont(s)).FontSize(theme.Subtitle).LineHeight(1.4).FontWeight(500).TextColor(theme.Text).Balance().MaxLines(2).Ellipsis("…")
}

// entryPicture is an entry's picture across the column, 5:2, held a little
// above its middle; breathing on its way, fading in once there. It is as
// bright as the picture is (toneOf): a white one rests dimmer and comes up
// while the pointer is on its entry.
func (a *App) entryPicture(c *ui.Context, pic *favPic, lit bool) {
	box := ui.Box(c.Key("picture")).FillWidth().AspectRatio(2.5).Margin(16, 0, 0, 0).Radius(10).ClipX().ClipY().Background(theme.Surface).AccessHidden(true)
	if pic != nil && !pic.done {
		box.Opacity(1 - 0.45*breathe(box.Loop("breathe", 2*motion.Breathe, ui.Linear)))
	}
	box.Children(func() {
		if pic != nil && pic.bmp != nil {
			fade := a.picFade(c, pic)
			picImage(c, pic.bmp, false, fade)
			bright := pic.rest
			if lit {
				bright = pic.lit
			}
			if a.kbd {
				bright = box.Jump("bright", bright)
			} else {
				bright = box.AnimateTo("bright", bright, a.glow())
			}
			if v := (1 - bright) * fade; v > 0.001 {
				ui.Box(c).Absolute().Fill().Background(theme.Darken).Opacity(v)
			}
		}
		ui.Box(c).Absolute().Fill().Radius(10).InsetShadow(0, 0, 0, 1, theme.LineSoft)
	})
}

// Where the rail sits: from under the head to above the window's foot, its
// ticks at its right edge; groups of ticks a little apart.
const (
	railTop, railBottom = 104, 48
	railWide, railGap   = 160, 14
	railRight           = 20
)

// rail is the page's scrollbar, down from its place by down while the head
// is in view: one tick an article, newest at the top, in
// groups of a month (of a year, when they span more than a year and a half)
// whose first tick is longer and named; the article in view an amber pill
// with its date, gliding as the page scrolls. The pointer lights the tick
// under it, the title beside it; a press goes there, a drag scrubs. On the
// page left (not live) it stays as it was, the pointer the next page's.
func (a *App) rail(c *ui.Context, l *listState, items []*library.Article, view ui.Rect, down float32, live bool) {
	n := len(items)
	if n < 2 || view.H <= 0 {
		return
	}
	days := make([]time.Time, n)
	dated := make([]bool, n)
	var newest, oldest time.Time
	for i, art := range items {
		if ms, ok := articleTime(art); ok {
			days[i], dated[i] = local(ms), true
			if newest.IsZero() || days[i].After(newest) {
				newest = days[i]
			}
			if oldest.IsZero() || days[i].Before(oldest) {
				oldest = days[i]
			}
		}
	}
	byYear := newest.Sub(oldest) > 548*24*time.Hour
	group := func(i int) int {
		if !dated[i] {
			return -1
		}
		if byYear {
			return days[i].Year()
		}
		return days[i].Year()*100 + int(days[i].Month())
	}
	groups := 1
	for i := 1; i < n; i++ {
		if group(i) != group(i-1) {
			groups++
		}
	}
	// Ticks 3–10 apart; an author of more articles than the view holds so has them closer, and the groups' gaps too
	// once they would take half of it, so that the whole rail stays in the view, over the foot's 48, from where it
	// stands: under the head while that is in view.
	space, gap := view.H-railTop-down-railBottom, float32(railGap)
	if groups > 1 {
		gap = min(gap, space/2/float32(groups-1))
	}
	step := min(10, max(0, space-float32(groups-1)*gap)/float32(n-1))
	ys := make([]float32, n)
	starts := make([]bool, n)
	y := railTop + down
	for i := range items {
		if i > 0 && group(i) != group(i-1) {
			y += gap
		}
		starts[i] = i == 0 || group(i) != group(i-1)
		ys[i], y = y, y+step
	}
	// The article in view: the last whose entry has come up to a third of the
	// view; at the foot of the page, the last one shown whole.
	cur := 0
	for i, art := range items {
		if r := l.rows[art.ID]; r.H > 0 && r.Y <= view.Y+view.H/3 {
			cur = i
		}
	}
	if s := &l.scroll; s.MaxY > 0 && s.Y >= s.MaxY-1 {
		for i, art := range items {
			if r := l.rows[art.ID]; r.H > 0 && r.Y+r.H <= view.Y+view.H {
				cur = i
			}
		}
	}
	// Coming as a search is cleared, or going as one leaves one entry or none, it fades where it stands.
	strip := ui.Box(c.Key("rail")).Absolute().Top(0).Right(railRight).Width(railWide).Height(view.H).ZIndex(5).AccessHidden(true).
		Transition(a.fades(c))
	// It takes the pointer along its ticks alone: the entries its names and pill stand over keep theirs (the
	// favourite at the end of the date's line).
	lo, hi := ys[0]-12, ys[n-1]+12
	strip.HitTest(func(x, y float32, r ui.Rect) bool { return x > r.X+r.W-48 && y > r.Y+lo && y < r.Y+hi })
	_, py, over := strip.PointerPosition()
	// Held, it scrubs wherever the pointer goes, off the ticks too.
	button, pressing := strip.PressedButton()
	pressing = pressing && button == 0 && live
	over = over && live
	hov := -1
	if over || pressing && l.held {
		for i := range ys {
			if hov < 0 || math.Abs(float64(ys[i]-py)) < math.Abs(float64(ys[hov]-py)) {
				hov = i
			}
		}
	}
	// The page left keeps the tick the pointer was on, and its tag.
	if live {
		l.tick = hov
	} else if l.tick < n {
		hov = l.tick
	}
	// The tick under the pointer grows and brightens, the one it left goes back, each where it is (FadeIn, FadeOut);
	// under less motion it changes its length at once.
	lit, grow := make([]float32, n), make([]float32, n)
	for i, art := range items {
		on, d := float32(0), motion.FadeOut
		if i == hov {
			on, d = 1, motion.FadeIn
		}
		lit[i], grow[i] = strip.AnimateTo("tick:"+art.ID, on, a.ease(d)), on
		if !a.still(c) {
			grow[i] = lit[i]
		}
	}
	// A press goes to the tick under it, gliding; held, it scrubs.
	goTo := func(i int, glide bool) {
		r, s := l.rows[items[i].ID], &l.scroll
		to := max(0, min(s.MaxY, r.Y-view.Y+s.Y-24))
		if glide && !a.still(c) {
			s.ScrollTo(0, to, motion.Scroll)
		} else {
			s.Y = to
		}
	}
	switch {
	case pressing && hov >= 0:
		goTo(hov, !l.held)
		l.held = true
	case !pressing:
		l.held = false
	}
	pill := ys[cur]
	if a.kbd || a.still(c) || l.held {
		pill = strip.Jump("pill", pill)
	} else {
		pill = strip.AnimateTo("pill", pill, motion.Follow)
	}
	strip.Children(func() {
		// What it draws lets the pointer through, to the strip along its ticks and to the entries elsewhere.
		ui.Box(c.Key("ticks")).Absolute().Fill().IgnoreInput(true).Draw(func(pt *ui.Painter, box ui.Rect) {
			hair := 1 / pt.Scale()
			snap := func(v float32) float32 { return float32(math.Round(float64(v*pt.Scale()))) / pt.Scale() }
			right := box.X + box.W
			for i, y := range ys {
				w, ink := float32(6), float32(0.3)
				if starts[i] {
					w, ink = 10, 0.45
				}
				w, ink = w+4*grow[i], ink+(0.9-ink)*lit[i]
				pt.Fill(ui.Rect{X: right - w, Y: box.Y + snap(y), W: w, H: hair}, theme.RulerInk.Alpha(ink), 0)
			}
		})
		// Each group is named at its first tick, unless the pill or the name above is there.
		last := float32(-100)
		for i := range ys {
			if !starts[i] || !dated[i] || ys[i]-last < 18 || math.Abs(float64(ys[i]-pill)) < 16 {
				continue
			}
			last = ys[i]
			ui.Text(c.Key("g"+strconv.Itoa(i)), groupName(days[i], byYear)).Absolute().Right(18).Top(ys[i] - 8).FontSize(theme.Label).LineHeight(16.0 / 12).
				TextColor(theme.Muted).FontFeatures(theme.Numbers).NoWrap().IgnoreInput(true)
		}
		if day := articleDate(items[cur], false); day != "" {
			ui.Row(c.Key("pill")).Absolute().Right(0).Top(pill-10).Height(20).Padding(0, 8).Radius(10).Background(theme.Accent).AlignItems(ui.Center).
				IgnoreInput(true).Children(func() {
				ui.Text(c, day).FontSize(theme.Label).LineHeight(16.0 / 12).FontWeight(600).TextColor(theme.OnAccent).FontFeatures(theme.Numbers).NoWrap()
			})
		}
		if hov >= 0 && !l.held {
			// Up to 300 wide, past the rail's own width (a frame as wide, the tag in it hugging its words); over the
			// names, short of the ticks. It grows out of its tick and fades as it goes, as a tooltip does; on to another
			// tick, it slides there, going to the next words' width as they take the place of the last (swapWords).
			// Under less motion it only fades, where it is.
			still := a.still(c)
			come := a.tr(c, motion.Tip())
			if still {
				come = a.fades(c)
			}
			ui.Row(c.Key("peek")).Absolute().Right(18).Top(ys[hov]-14).Width(300).Height(28).Justify(ui.End).IgnoreInput(true).
				TransformOrigin(1, 0.5).Transition(come).Children(func() {
				tag := ui.Row(c.Key("tag")).Height(28).Padding(0, 10).Radius(6).AlignItems(ui.Center).Shrink(1).MinWidth(0).ClipX().
					Background(theme.Elevated).Border(1, theme.Line).Shadow(0, 0, 0, 1, theme.ShadowEdge).Shadow(0, 12, 32, 0, theme.ShadowFloat)
				if !still {
					follow := motion.Follow
					tag.Transition(a.tr(c, ui.ElementTransition{Animation: &follow, Position: true, Size: true}))
				}
				tag.Children(func() {
					ui.Row(c.Key(items[hov].ID)).Gap(8).AlignItems(ui.Center).Shrink(1).MinWidth(0).Transition(a.swapWords(c)).Children(func() {
						if d := articleDate(items[hov], false); d != "" {
							ui.Text(c, d).FontSize(theme.Label).TextColor(theme.Muted).FontFeatures(theme.Numbers).NoWrap()
						}
						ui.Text(c, titleOf(items[hov].Title)).FontSize(theme.Body).TextColor(theme.Text).SingleLine().Ellipsis("…").Shrink(1).MinWidth(0)
					})
				})
			})
		}
	})
}

// favButton keeps or lets go of an article (RowActions, the reader's fav):
// the orbit closes and lights amber.
func (a *App) favButton(c *ui.Context, art *library.Article, size, orbit float32) ui.Element {
	label := locales.CommonFavorite()
	if art.Favorite {
		label = locales.CommonRemoveFavorite()
	}
	b := ui.ButtonBase(c.Key("fav")).Label(label).Checked(art.Favorite).Role(ui.RoleToggleButton).KeyShortcuts(0, ui.KeyS).
		Size(size, size).Radius(6).Center().FocusRing(false)
	if b.Clicked() {
		a.toggleFav(art)
	}
	bg, fg := ui.Transparent, theme.Muted
	if b.Hovered() {
		bg, fg = theme.Selected, theme.Text
		if size == 32 {
			bg = theme.Hover
		}
	}
	b.Background(b.AnimateColor("bg", bg, a.ease(motion.FadeIn))).TextColor(fg)
	if b.FocusVisible() {
		b.FocusRing(true)
	}
	b.Children(func() { a.orbitIn(c, "orbit", orbit, art.Favorite, b) })
	a.tip(c, b, label+" · S", false)
	return b
}

func (a *App) toggleFav(art *library.Article) {
	id, letGo := art.ID, art.Favorite
	a.mutate(library.ToggleFavorite{ID: id}, func() {
		if letGo {
			a.favs().unpick(id) // let go of, it is chosen for no new direction
		}
	})
}

// moon is reading progress: a ring and what is left to
// read, lit on the left; an empty ring at the end.
func (a *App) moon(c *ui.Context, size, lit float32, label string) ui.Element {
	return drawMoon(ui.Box(c), size, lit, label)
}

// moonBack is a list's moon of the article whose reader was just left: it
// goes from where it was as the article was opened to where it was left,
// once its row is built.
type moonBack struct {
	id      string
	from    float32
	started bool
}

// moonOf is art's moon in a list, 10 across: going back from its reader by
// the pointer it wanes from where it was as the article was opened to where
// the reader left it, on the follow spring, under less motion too, as what
// is left to read changes rather than moves; from the keys it is simply
// there.
func (a *App) moonOf(c *ui.Context, art *library.Article, label string) ui.Element {
	box, lit := ui.Box(c.Key("moon")), litOf(art)
	if t := a.moonBack; t != nil && t.id == art.ID && !a.warming {
		if !t.started {
			t.started = true
			box.Jump("lit", t.from)
		}
		lit = box.AnimateTo("lit", lit, motion.NonMotion(motion.Follow))
		if box.Settled("lit") {
			a.moonBack = nil
		}
	}
	// Barely begun, a moon at most gibbous: a full one, a solid grey dot, would read as "unread", which no list says.
	return drawMoon(box, 10, min(lit, listMoonMax), label)
}

// listMoonMax is the most of a list's moon that is lit: its dark quarter stays.
const listMoonMax = 0.7

func drawMoon(box ui.Element, size, lit float32, label string) ui.Element {
	return box.Size(size, size).Shrink(0).Label(label).Draw(func(pt *ui.Painter, r ui.Rect) {
		cx, cy, rad := r.X+size/2, r.Y+size/2, size/2-1
		var ring ui.Path
		ring.Circle(cx, cy, rad)
		pt.StrokePath(&ring, 1, theme.MoonRing)
		if lit > 0.005 {
			pt.FillPath(moonPath(cx, cy, rad, lit), theme.Moon)
		}
	})
}

// moonPath is the moon's outline, waning: the left limb, and the
// terminator, an ellipse half rx wide, bulging right past half lit.
func moonPath(cx, cy, r, lit float32) *ui.Path {
	var p ui.Path
	const k = 0.5523
	p.MoveTo(cx, cy-r)
	// The limb: top to bottom round the left.
	p.CubeTo(cx-k*r, cy-r, cx-r, cy-k*r, cx-r, cy)
	p.CubeTo(cx-r, cy+k*r, cx-k*r, cy+r, cx, cy+r)
	if lit >= 0.995 {
		p.CubeTo(cx+k*r, cy+r, cx+r, cy+k*r, cx+r, cy)
		p.CubeTo(cx+r, cy-k*r, cx+k*r, cy-r, cx, cy-r)
		return p.Close()
	}
	rx := r * float32(math.Abs(float64(1-2*lit)))
	dir := float32(-1) // under half: the terminator bulges left, a crescent
	if lit > 0.5 {
		dir = 1
	}
	p.CubeTo(cx+dir*k*rx, cy+r, cx+dir*rx, cy+k*r, cx+dir*rx, cy)
	p.CubeTo(cx+dir*rx, cy-k*r, cx+dir*k*rx, cy-r, cx, cy-r)
	return p.Close()
}

// orbit is the favourite in the favorites icon's dots (DESIGN.md 收藏用轨道):
// a centre and an arc not closed; kept, the arc closes and it all turns
// amber, and the satellite comes round to the top 60 ms behind the arc's
// end, neither going past (460 ms; the colour over 200). Under less
// motion it simply changes, its colour fading.
func (a *App) orbit(c *ui.Context, key string, size float32, kept bool) ui.Element {
	return a.orbitIn(c, key, size, kept, ui.Element{})
}

// orbitIn is orbit in button b, whose pointer and presses light its dots.
func (a *App) orbitIn(c *ui.Context, key string, size float32, kept bool, b ui.Element) ui.Element {
	box := ui.Box(c.Key(key)).Size(size, size).Shrink(0).AccessHidden(true)
	target := float32(0)
	if kept {
		target = 1
	}
	var k, round float32
	if a.kbd || a.still(c) {
		k, round = box.Jump("k", target), box.Jump("round", target)
	} else {
		k = box.AnimateTo("k", target, ui.Animation{Duration: motion.Orbit, Ease: motion.Ease})
		round = box.AnimateTo("round", target, motion.Satellite)
	}
	color := theme.Muted
	if kept {
		color = theme.Star
	}
	dots := orbitDots(size, k, round, kept, box.AnimateColor("ink", color, a.ease(motion.FadeIn)))
	light, _ := a.lightOf(c, b, box)
	return box.Draw(func(p *ui.Painter, r ui.Rect) { paintDots(p, r, dots, light, 0) })
}

// emptyState is ui/states EmptyState centred on the page: the pictogram, a
// short title, a sentence when one is given, and a way on when there is one.
// Empty pages pass only the title; failures add the sentence.
func (a *App) emptyState(c *ui.Context, art, title, text string, action func()) {
	_, h := c.Size()
	ui.Column(c.Key("empty")).AlignItems(ui.Center).MaxWidth(360).AlignSelf(ui.Center).Margin(h*0.2, 0, 0, 0).Children(func() {
		if art != "" { // one line alone has no mark (没有匹配的收藏)
			a.pictogram(c, art).Margin(0, 0, 24, 0)
		}
		if title != "" {
			t := ui.Text(c, title).FontSize(theme.Item).LineHeight(22.0 / 15).FontWeight(600).TextColor(theme.Text).TextAlign(ui.Center)
			if text != "" {
				t.Margin(0, 0, 8, 0)
			}
		}
		if text != "" {
			// Centred, a sentence of two lines takes two of half its length each.
			ui.Text(c, text).FontSize(theme.Body).LineHeight(20.0 / 13).TextColor(theme.Muted).TextAlign(ui.Center).Balance()
		}
		if action != nil {
			ui.Row(c).Margin(12, 0, 0, 0).Children(action)
		}
	})
}
