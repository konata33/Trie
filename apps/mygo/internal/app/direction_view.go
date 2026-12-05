package app

import (
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"trie/internal/directions"
	"trie/internal/library"
	"trie/internal/locales"
	"trie/internal/motion"
	"trie/internal/reader"
	"trie/internal/theme"
)

// The pages of 方向 (PAGES.md 方向): the directions (direction_list.go), a direction (direction_sheet.go), and the
// dialog that starts one.

// directionsPage is the 方向 tab, set as a direction's page is (directionPage): the top band with 新建, and under it
// the index on the left (dirIndex) and, beside it, the board of the direction it shows (dirPreview); with none yet,
// the empty state's boards, one chosen. Left, it keeps the index as it last showed (indexShown).
func (a *App) directionsPage(c *ui.Context, live bool) {
	a.dirs.svc = c.Services()
	going, done := a.dirGroups()
	shown := a.peekDirection(slices.Concat(going, done))
	if live {
		a.scrolling = nil // the index scrolls in its sheet, as a direction's sheet does, under no ruler
		a.dirs.index = indexShown{going, done, shown, true}
	} else if i := a.dirs.index; i.set {
		going, done, shown = i.going, i.done, i.shown
	}
	ui.Column(c).Fill().Padding(0, 32, 24, 40).Children(func() {
		ui.Row(c.Key("band")).MinHeight(52).FillWidth().Padding(14, 0, 6, 0).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Grow(1)
			if b := a.control(a.button(c, locales.DirectionsCreate(), btnOpt{kind: secondary, key: "new", lead: "add"})); b.Clicked() && live {
				a.newDirection(b.Bounds(), nil, nil)
			}
		})
		// The last direction deleted, the index and the board beside it fade out as the empty state fades in; one put back,
		// the other way round.
		if shown == nil {
			ui.Column(c.Key("none")).FillWidth().Transition(a.fades(c)).Children(func() {
				a.emptyState(c, "directions", locales.DirectionsEmpty(), "", nil)
			})
			return
		}
		body := ui.Row(c.Key("body")).Grow(1).FillWidth().Gap(24).Margin(12, 0, 0, 0).AlignItems(ui.Stretch).Transition(a.fades(c))
		tall := body.LayoutBounds().H
		if tall <= 0 {
			tall = 1e4 // laid out in the next frame
			c.Invalidate()
		}
		body.Children(func() {
			a.dirIndex(c, going, done, shown.ID, tall, live)
			a.dirPreview(c, shown, !slices.Contains(going, shown), live)
		})
	})
}

// dirCover is a direction's board picture, w×h, standing as another's page does.
func (a *App) dirCover(c *ui.Context, d *directions.Direction, w, h float32) {
	ui.Box(c.Key("cover")).Size(w, h).Radius(4).Background(theme.Window).ClipX().ClipY().Shrink(0).
		Shadow(0, 0, 0, 1, theme.LineSoft).Shadow(0, 8, 16, -8, theme.ShadowShot).Children(func() {
		if bmp := a.directionCover(c, d.ID); bmp != nil {
			ui.Image(c, bmp).Fit(ui.Cover).ObjectPosition(0.5, 0).Fill() // framed when taken (coverFrame); else from its top
		}
	})
}

// dirWords are what was first asked of direction d, in the face of its words, or its name once renamed: one line.
func (a *App) dirWords(c *ui.Context, d *directions.Direction) ui.Element {
	asked := d.Asked
	if asked == "" && len(d.Notes) > 0 {
		asked = d.Notes[0].Words
	}
	if asked == "" || d.Name != directionName(asked) {
		return ui.Text(c, d.Name).FontSize(theme.Item).LineHeight(22.0 / 15).FontWeight(500).TextColor(theme.Text).SingleLine().
			Ellipsis("…")
	}
	fam, k := reader.PassageFace(asked)
	return ui.Text(c, asked).Font(fam).FontSize(theme.Item * k).LineHeight(22 / (theme.Item * k)).FontWeight(500).TextColor(theme.Text).
		SingleLine().Ellipsis("…")
}

// dirState is where a direction stands, as its row and its board's words show it (standing).
type dirState uint8

const (
	stateIdle    dirState = iota // in progress, between rounds
	stateDrawing                 // its round under way
	stateQueued                  // its round waiting for another's
	stateCut                     // a round that did not finish
	stateFinal                   // finalized, and not drawn on since
)

// standing is where direction d stands (final: it is in the finalized kind): its round under way, with what it is doing;
// its round waiting for another's; a round that did not finish; finalized; else between rounds.
func (a *App) standing(d *directions.Direction, final bool) (state dirState, doing string) {
	p := a.dirs.pages[d.ID] // nil for a direction not opened, nor run, since the window opened
	switch {
	case final:
		return stateFinal, ""
	case a.dirs.run != nil && a.dirs.run.job.id == d.ID:
		doing = locales.DirectionThinking()
		if p != nil && p.status != "" {
			doing = p.status
		}
		return stateDrawing, doing
	case a.running(d.ID):
		return stateQueued, ""
	case !d.Cut.IsZero() || p != nil && p.fail.title != "":
		return stateCut, ""
	}
	return stateIdle, ""
}

// directionPage is a direction (PAGES.md 方向 一个方向): the top band, and under it the room, the board's page filling
// it to the window's edges, the sheet or its spine floating over it; what needs the reader is on the sheet (dirNote).
// The sheet comes first to the keys and paints over the board.
func (a *App) directionPage(c *ui.Context, id string, live bool) {
	a.dirs.svc = c.Services()
	d := a.direction(id)
	if g := a.dirs.gone; d == nil && !live && g != nil && g.ID == id {
		d = g // deleted here, the page goes as it showed
	}
	if d == nil {
		return // gone
	}
	p := a.dirPage(id)
	running := a.running(id)
	if live {
		a.scrolling = nil // the sheet's writing scrolls in it, under no ruler, as the index does
		if m := a.came; m != nil && m.run != p.came {
			// Come to anew: a name being changed or the finalize panel, left by the keys, do not come back with it; nor
			// does the sheet open as 新建方向 left it, once the direction was left (sheetFolded).
			if a.dirs.openFor == id && p.came != 0 {
				a.dirs.openFor = ""
			}
			p.came, p.renaming, p.final = m.run, false, false
		}
		a.lookForTools() // whether the AI switch shows waits on them
		a.lookAtBoard(c, id)
		if v := a.dirs.web; p.link != "" && (a.dirs.webOf != p.link || v == nil || v.IsDestroyed()) {
			a.loadBoardView(id) // made again, too, when the window that had it closed
		}
	}
	ui.Column(c).Fill().Children(func() {
		// The band on the sheet's margins, its words in line with the sheet's.
		// Going with its board's web view, the page goes out of focus around it, the band and the sheet each (leave).
		var defocus float32
		if l := a.left; !live && l != nil && a.boardGoes(p) {
			defocus = motion.Defocus * motion.Ease(min(1, max(0, float32(c.Now().Sub(l.at))/float32(l.takes()))))
		}
		top := ui.Column(c.Key("top")).FillWidth().Padding(0, sheetIn, 0, sheetIn)
		if defocus > 0.01 {
			top.Blur(defocus)
		}
		top.Children(func() {
			a.directionBand(c, id, d, p, running, live)
		})
		room := ui.Box(c.Key("room")).Grow(1).FillWidth()
		w := a.sheetWidth(c, id, room)
		size := room.LayoutBounds()
		if size.W <= 0 { // laid out in the next frame: the content area under the top band meanwhile
			size = ui.Rect{W: a.area.W, H: a.area.H - topBand}
			c.Invalidate()
		}
		room.Children(func() {
			// The sheet stands on the window's ground from the room's top to its foot, its own margins keeping what it
			// holds in; the board beside it, the pointer reaching it past the sheet.
			float := ui.Column(c.Key("float")).Absolute().Left(0).Top(0).Bottom(0).PassThrough().ZIndex(2)
			if defocus > 0.01 {
				float.Blur(defocus)
			}
			float.Children(func() {
				p.pointed = ""
				a.directionSheet(c, id, d, p, running, live, w)
			})
			a.boardStage(c, d, p, live, boardOwn, boardRect(size, w), boardPageW(a.boardRoom(size)))
		})
		if live {
			rest, cut := a.sheetRest(id), a.restCut(id)
			a.fitBoard(c, cut)
			a.boardShows(c, cut, w, rest)
			a.sayOnBoard(id)
			a.lightBoard(p.pointed)
			a.drawingOnBoard(id)
		}
	})
}

// nameInBand is the direction's name in its top band. Chosen, it is changed in place, as an author's in the sidebar:
// Enter or leaving the field keeps the new name, Esc the old one. Left, the field keeps the new name at once and gives
// way to it in the next frame: a page left in the same frame, as a press on another page's tab both takes the focus and
// leaves, goes as it showed, the field and its words still there (DESIGN.md The Leaving Page Rule); come to anew, it
// shows the name (directionPage).
func (a *App) nameInBand(c *ui.Context, id string, d *directions.Direction, p *dirPage, live bool) {
	if p.renaming && !live {
		ui.Row(c.Key("renamed")).Width(280).Height(28).Padding(0, 8).Margin(0, 0, 0, -8).Radius(6).Background(theme.Field).
			AlignItems(ui.Center).Children(func() {
			ui.Text(c, p.name).FontSize(theme.Item).FontWeight(600).TextColor(theme.Text).SingleLine().Ellipsis("…")
		})
		return
	}
	if p.renaming {
		in := ui.TextInputBase(c.Key("rename"), &p.name).Label(locales.DirectionName()).MaxLength(60).Width(280).Height(28).
			Padding(0, 8).Margin(0, 0, 0, -8).Radius(6).Background(theme.Field).FontSize(theme.Item).FontWeight(600).TextColor(theme.Text).
			CaretColor(theme.Accent).AutoFocus().FocusRing(true).FocusRingOffset(0)
		a.control(in)
		left := ui.Local(in, "left", func() time.Time { return time.Time{} }) // the frame the focus left it in
		switch {
		case !left.IsZero() && c.Now().After(*left):
			p.renaming = false
			c.Invalidate()
		case in.Submitted():
			a.renameDirection(id, p.name)
		case in.OverlayShortcut(0, ui.KeyEscape):
			p.renaming = false
		case in.FocusLeft():
			a.renameDirection(id, p.name)
			p.renaming, *left = true, c.Now()
			c.AnimationFrame()
		}
		return
	}
	b := ui.ButtonBase(c.Key("name")).Label(locales.DirectionRename(d.Name)).Height(28).Padding(0, 8).Margin(0, 0, 0, -8).Radius(6).
		AlignItems(ui.Center).Shrink(1).MinWidth(0).FocusRing(false)
	bg := ui.Transparent
	if b.Hovered() {
		bg = theme.Hover
	}
	if a.pressing(b) {
		bg = theme.Selected
	}
	b.Background(b.AnimateColor("bg", bg, a.ease(motion.FadeIn)))
	if b.FocusVisible() {
		b.FocusRing(true)
	}
	a.control(b)
	if b.Clicked() && live {
		p.renaming, p.name = true, d.Name
	}
	b.Children(func() {
		ui.Text(c, d.Name).FontSize(theme.Item).FontWeight(600).TextColor(theme.Text).SingleLine().Ellipsis("…")
	})
}

// bandMore is ··· in a direction's top band, 8 before 定稿…, as an author's page has it (sourceMenu): 24 square, muted,
// on the hover ground and in text while pointed at, its middle dot amber while its menu is open. The menu, under it and
// in line with its right edge, has 重命名, which changes the name in place as a click on it does (nameInBand), and 删除
// (deleteItem), the page going back to the 方向 tab.
func (a *App) bandMore(c *ui.Context, id string, d *directions.Direction, p *dirPage, live bool) {
	slot := "dir-band:" + id
	open := a.layers.menu == slot
	m := ui.MenuBase(c.Key("more"), &open)
	t := m.Trigger.Label(locales.DirectionActions(d.Name)).Size(24, 24).Radius(6).Center().Shrink(0).FocusRing(false)
	if t.FocusVisible() {
		t.FocusRing(true).FocusRingOffset(-2)
	}
	ink := theme.Muted
	if t.Hovered() {
		ink = theme.Text
		t.Background(theme.Hover)
	}
	a.control(t)
	t.Children(func() { a.dotIcon(c, t, "more", 16, iconLook{lit: open, ink: ink}) })
	m.Popup(func(panel ui.Element) {
		a.menuPanel(c, panel)
		panel.AttachTo(m.Trigger, ui.AnchorBottomRight, ui.AnchorTopRight).Margin(8, 0, 0, 0)
		if panel.Shortcut(0, ui.KeyEscape) { // one Esc closes it, the tip of a 删除 that cannot be chosen showing or not
			open = false
		}
		if a.menuItem(c, m.Item(), locales.DirectionRenameItem(), false, "").Clicked() && live {
			p.renaming, p.name = true, d.Name
		}
		ui.Box(c).Height(1).Margin(4, 8).Background(theme.Line).AccessHidden(true)
		a.deleteItem(c, m, id)
	})
	if live {
		a.layers.menu = keepOpen(a.layers.menu, slot, open)
	}
}

// boardFoldLook keeps the layers and opacities of the last live frame for the page's exit.
type boardFoldLook struct {
	still        *ui.Bitmap
	cut, opacity float32
	web          float32
}

// boardStage is the board, Artideck's own page, on a card at in the room under the top band (boardRect), on the surface
// ground with a fine edge; what stands on it stands in from its edges by in. The page is page wide (boardPageW), at the
// card's right edge, the card's rounded corners cutting away what of it lies past its left edge. The stand-in holds
// the board's place (standIn) while the page crosses in, the web view not shown, as it cannot come into focus with the
// page; then the web view is under it until what shows of the board has drawn (watchDrawn), and the stand-in fades
// over the board. The page left shows the stand-in as it goes. The board held still is the page as it showed, where
// the page is.
func (a *App) boardStage(c *ui.Context, d *directions.Direction, p *dirPage, live bool, in boardInset, at ui.Rect, pageWidth float32) {
	v := a.dirs.web
	board := live && v != nil && !v.IsDestroyed() && p.link != "" && a.dirs.webOf == p.link
	web, stands, fades := a.standsIn(c, d.ID, p, board)
	leaving := !live && a.boardGoes(p)
	var look boardFoldLook
	if !live && a.left != nil && a.left.page == (page{kind: "direction", id: d.ID}) {
		look = a.left.board
	}
	if live {
		if a.dirs.held != nil && a.dirs.heldOf == p.link {
			look.still, look.cut, look.opacity = a.dirs.held, a.dirs.heldCut, 1
			if !a.dirs.letGo.IsZero() {
				k := clamp32(float32(c.Now().Sub(a.dirs.letGo)) / float32(motion.Freeze.Show))
				look.opacity = 1 - motion.Ease(k)
				if k >= 1 {
					a.dirs.held, a.dirs.letGo = nil, time.Time{}
					look.still = nil
				} else {
					c.AnimationFrame()
				}
			}
		}
	} else if leaving {
		web, stands, fades = true, false, false
	} else if look.still != nil && look.opacity == 1 {
		// A fully covered board can leave with its last still even when the live view is needed elsewhere.
		stands, fades = false, false
	} else {
		look = boardFoldLook{}
	}
	held := look.still != nil
	// While the board is held still as the card's edge moves, its still draws the card's corners itself and the card cuts
	// square: cutting round, MyGo draws all the card holds apart, a whole card of pixels, in every frame of the move.
	stage := ui.Box(c.Key("stage")).Absolute().Left(at.X).Top(at.Y).Size(at.W, at.H).ClipX().ClipY()
	if !held || look.opacity < 1 {
		stage.Radius(cardCorner)
	}
	// A still of the board taken ahead of the sheet moving (takeStill): once it has rested, the pointer away from it.
	if live && board && a.dirs.drawn.link == p.link && a.dirs.hide.IsZero() {
		if stage.Hovered() {
			a.dirs.touches++
			a.dirs.quiet = c.Now()
		} else if !a.running(d.ID) || a.dirs.run == nil || a.dirs.run.job.id != d.ID {
			// Not while the round just drawn shows it was (passedBy): taking it then holds up that motion's frames.
			if left := max(motion.PositionSave-c.Now().Sub(a.dirs.quiet), passedBy(p).Sub(c.Now())); left > 0 {
				c.After(left)
			} else {
				a.takeStill()
			}
		}
	}
	stage.Children(func() {
		ui.Box(c.Key("ground")).Absolute().Fill().Radius(cardCorner).Background(theme.Surface).IgnoreInput(true).AccessHidden(true)
		if web {
			// Its page cut to the card's corners, out of sight while the sheet beside it moves (boardShows): under its still,
			// which covers it as it shows, at once, and whole again as the still fades over it; else fading.
			view := ui.WebView(c, v).Absolute().Top(0).Right(0).Size(pageWidth, at.H).Radius(cardCorner)
			shows := a.dirs.hide.IsZero()
			switch {
			case leaving:
				view.Jump("shows", look.web)
			case held:
				look.web = view.Jump("shows", map[bool]float32{true: 1}[!a.dirs.letGo.IsZero()])
			default:
				look.web = view.AnimateTo("shows", map[bool]float32{true: 1}[shows], a.boardFade(shows))
			}
			view.Opacity(look.web)
		}
		if stands || fades {
			a.standIn(c, d, p, ui.Rect{W: at.W, H: at.H}, in, live, fades)
		}
		// The board held still as it was while its cover is taken (captureCover); while it stands in, standIn shows it.
		if s := a.dirs.still; board && s != nil && a.dirs.stillOf == p.link && !a.dirs.reloaded && !stands && !fades {
			ui.Box(c.Key("still")).Absolute().Fill().ClipX().ClipY().AccessHidden(true).Opacity(a.stillShows(c)).Children(func() {
				pageShot(c, s)
			})
		}
		// The board's canvas held still as the sheet or the sidebar beside it moves (its still taken ahead, takeStill),
		// going with the card's left edge as the page's canvas does once it is laid out at the new cut: at the card's left,
		// past the cut it was taken at, the canvas's ground wherever it does not reach. Laid out, the page shows under it
		// whole and it fades over it, the tools coming in. The still is one picture cut to the card by where it shows in
		// its box, with the card's corners of its own, on the card's ground with them: nothing cuts it round.
		if s, o := look.still, look.opacity; held {
			if o > 0 {
				ui.Box(c.Key("held")).Absolute().Fill().Radius(cardCorner).Background(theme.Surface).Opacity(o).IgnoreInput(true).
					AccessHidden(true)
				// As tall as the card, the still is as wide as the page; shown from the cut it was taken at on, as far as
				// the card reaches.
				iw, ih := s.Size()
				wide := float32(iw) * at.H / float32(max(ih, 1))
				if shown := min(at.W, wide-look.cut); shown > 0 {
					x := float32(0)
					if room := wide - shown; room > 0.01 {
						x = look.cut / room
					}
					ui.Image(c, s).Fit(ui.Cover).ObjectPosition(x, 0).Absolute().Left(0).Top(0).Size(shown, at.H).Radius(cardCorner).
						Opacity(o).IgnoreInput(true).AccessHidden(true)
				}
			}
		}
		if live {
			a.dirs.foldLook = look
		}
		// The card's fine edge, over its page too, and a light along its top inside it, as the composer and the menus
		// have.
		ui.Box(c.Key("edge")).Absolute().Fill().Radius(cardCorner).InsetShadow(0, 0, 0, 1, theme.Line).InsetShadow(0, 1, 0, 0, theme.Hover).
			IgnoreInput(true).AccessHidden(true)
	})
}

// boardGoes tells whether the page left, p's, goes with its board as the web view showed it, tools and all, fading as
// the page does, as MyGo fades a web view with what holds it: the board was drawn there, no cover is being taken, and
// the page come to shows no board of its own.
func (a *App) boardGoes(p *dirPage) bool {
	v := a.dirs.web
	return v != nil && !v.IsDestroyed() && p.link != "" && a.dirs.webOf == p.link && a.dirs.drawn.link == p.link &&
		a.dirs.drawn.run == p.came && a.dirs.still == nil && a.page.kind != "direction"
}

// standsIn tells, for the page p of direction id is built for (boardStage), whether the web view shows the board, whether the stand-in
// holds the board's place over it, and whether, having given way, it still fades over it, over Freeze.Clear. On the page
// left the stand-in alone; on its page, while it crosses in by the pointer, the stand-in alone, then the web view under
// it until what shows of the board has drawn, after its page has loaded (boardLoaded). A board without its canvas yet
// (dirPage.written) has nothing to show but Artideck saying so: the stand-in holds its place, the web view under it
// for Artideck to look at the board as it comes, and what shows of it is waited for from when the canvas is there.
func (a *App) standsIn(c *ui.Context, id string, p *dirPage, board bool) (web, stands, fades bool) {
	if !p.written {
		p.written = directions.BoardWritten(a.dirStore().Folder(id))
	}
	m := a.came
	// A layer that takes the page out of focus takes the board too: its stand-in goes out of focus with the page, and
	// gives way once the page is in focus again, as the web view does not show under a blur.
	web = board && a.layers.dialog == nil && !a.layers.sheet && !a.layers.welcome.showing() && a.behind <= 0.01
	if web && m != nil && !m.kbd {
		x := m.depth.Crossing()
		if left := x.Wait + x.In - c.Now().Sub(a.movedAt); left > 0 {
			web = false
			c.After(left) // in focus: the web view comes under the stand-in
		}
	}
	at := boardShown{link: p.link, gen: a.dirs.loads}
	if m != nil {
		at.run = m.run
	}
	if !p.written {
		// What was waited for of the board, or drawn of it, was not of a canvas: it is waited for anew once there is one.
		for _, s := range []*boardShown{&a.dirs.watching, &a.dirs.shown, &a.dirs.drawn} {
			if s.link == p.link {
				*s = boardShown{}
			}
		}
	}
	drawable := web && p.written
	if drawable && a.dirs.loaded == p.link && a.dirs.watching != at {
		a.watchDrawn(at, "")
	}
	// However its page goes, the board shows boardMost after the web view first shows its canvas under its stand-in.
	if drawable && a.dirs.drawn != at {
		if a.dirs.shown != at {
			a.dirs.shown, a.dirs.shownAt = at, c.Now()
		}
		if left := boardMost - c.Now().Sub(a.dirs.shownAt); left > 0 {
			c.After(left)
		} else {
			a.giveWay(at, false)
		}
	}
	switch stands = !drawable || a.dirs.drawn != at; {
	case stands:
		p.stood = time.Time{}
	case p.stood.IsZero():
		p.stood = c.Now()
	}
	if fades = !stands && c.Now().Sub(p.stood) < motion.Freeze.Clear; fades {
		c.After(motion.Freeze.Clear - c.Now().Sub(p.stood)) // gone: the board alone
	}
	return web, stands, fades
}

// standIn holds the place of direction d's board in its stage, on the surface ground as the board's page is: the board
// as it showed, held still while its page loads again (reloadBoard); when the room is as it was when the cover was cut
// from the page (coverPlace), the page as it showed whole then (boardWhole),
// else the cover there, so that the board comes in its place unmoved and leaves so; else the cover where the page fits
// what is drawn, inside in, 16:10 as its picture beside the 方向 tab's index, as large as fits. Without a cover, while a
// round is drawn or its board, drawn on, loads to show it, the loading scene, which the page left keeps unless its
// board had drawn there, and for a direction not drawn yet, the line where it will be. Fading, it gives way to the board, the board's tools coming with it; until
// then the pointer does not reach the board under it.
func (a *App) standIn(c *ui.Context, d *directions.Direction, p *dirPage, room ui.Rect, in boardInset, live, fades bool) {
	e := ui.Box(c.Key("stand-in")).Absolute().Fill().Background(theme.Surface).IgnoreInput(fades)
	shows := float32(1)
	if fades {
		shows = 0
	}
	// A still over the board gives way as it came over it (layStill): at once after a key, else over Freeze.Clear, keys pressed
	// since or not, as a round's ending, which lays one as the page loads again, is no key's doing.
	held := a.dirs.still != nil && a.dirs.stillOf == p.link && p.link != ""
	away := a.ease(motion.Freeze.Clear)
	if f := a.dirs.fade; held && f.of == a.dirs.still {
		away = ui.Animation{Duration: time.Nanosecond}
		if f.in > 0 {
			away = ui.Animation{Duration: motion.Freeze.Clear, Ease: motion.Ease, NonMotion: true}
		}
	}
	o := e.AnimateTo("shows", shows, away)
	if held {
		o *= a.stillShows(c) // the board held still, coming over it
	}
	e.Opacity(o)
	cover := a.directionCover(c, d.ID)
	e.Children(func() {
		if s := a.dirs.still; s != nil && a.dirs.stillOf == p.link && p.link != "" { // as it showed, as it loads again
			ui.Box(c.Key("held")).Absolute().Fill().AccessHidden(true).Children(func() { pageShot(c, s) })
			return
		}
		at, placed := a.coverPlaceOf(d.ID).at(room, in)
		if whole := a.boardWhole(d.ID); placed && whole != nil {
			ui.Box(c.Key("whole")).Absolute().Fill().AccessHidden(true).Children(func() { pageShot(c, whole) })
			return
		}
		if cover != nil {
			fw, fh := max(0, room.W-in.left-in.right), max(0, room.H-in.top-in.bottom)
			w := min(fw, fh*previewRatio)
			h := w / previewRatio
			r := ui.Rect{X: in.left + (fw-w)/2, Y: in.top + (fh-h)/2, W: w, H: h}
			if placed {
				r = at
			}
			ui.Box(c.Key("cover")).Absolute().Left(r.X).Top(r.Y).Size(r.W, r.H).ClipX().ClipY().AccessHidden(true).Children(func() {
				ui.Image(c, cover).Fit(ui.Cover).ObjectPosition(0.5, 0).Fill() // as the picture beside the index shows it
			})
			return
		}
		ui.Column(c.Key("scene")).Absolute().Fill().AlignItems(ui.Center).Justify(ui.Center).
			Padding(in.top, in.right, in.bottom, in.left).Children(func() {
			drew := p.link != "" && a.dirs.drawn.link == p.link && a.dirs.drawn.run == p.came
			coming := live && p.written && p.link != "" && a.dirs.webOf == p.link // its board loads to show what is drawn
			switch state, _ := a.standing(d, false); {
			case state == stateDrawing && (live || !drew), coming:
				a.pictogram(c, "loading")
			case d.Rounds == 0 && state != stateDrawing:
				ui.Text(c, locales.DirectionBoardEmpty()).FontSize(theme.Body).TextColor(theme.Muted)
			}
		})
	})
}

// pageShot is a picture of the board's page where the page is (boardStage): as tall as its card, at the card's right,
// the card cutting away what of it lay past its left edge.
func pageShot(c *ui.Context, shot *ui.Bitmap) ui.Element {
	return ui.Image(c, shot).Fit(ui.Cover).ObjectPosition(1, 0).Fill()
}

// refName is the name a reference shows: its title, or 无标题.
func (a *App) refName(id string) string {
	if art := a.article(id); art != nil && art.Title != "" {
		return art.Title
	}
	return locales.CommonUntitled()
}

// refFrom is where a reference is from: its writer or gallery; "" when the library no longer has it.
func (a *App) refFrom(id string) string {
	if art := a.article(id); art != nil {
		if src := a.sourceOf(art); src != nil {
			return nameOf(src)
		}
	}
	return ""
}

// refThumb is a reference's picture, w × h: a design's own, an article's writer's face.
func (a *App) refThumb(c *ui.Context, id string, w, h float32) {
	frame := ui.Box(c.Key("thumb")).Size(w, h).Radius(4).Background(theme.Selected).ClipX().ClipY().Shrink(0).Center().AccessHidden(true)
	art := a.article(id)
	if art == nil {
		frame.Children(func() {})
		return
	}
	src := a.sourceOf(art)
	frame.Children(func() {
		if src != nil && !a.gallery(src) {
			a.avatar(c, nameOf(src), a.iconOf(src), min(w, h)*0.66)
			return
		}
		if pic := a.wallPic(id); pic != nil && pic.bmp != nil {
			ui.Image(c, pic.bmp).Fit(ui.Cover).ObjectPosition(0.5, 0).Fill()
			return
		}
		if src != nil { // a work without a picture yet, or none at all: its gallery's face
			a.avatar(c, nameOf(src), a.iconOf(src), min(w, h)*0.66)
		}
	})
}

// The notes a direction's sheet holds for the reader, one at a time (noteKind).
const (
	noteSetup = "setup" // what the reader's tools lack
	noteFail  = "fail"  // a round that failed
	noteQuiet = "quiet" // the round under way quiet for long
	noteCut   = "cut"   // the round Trie quit in the middle of
)

// noteKind is what holds direction d's round up or waits on the reader, as its note on the sheet says it (dirNote);
// "" for nothing.
func (a *App) noteKind(d *directions.Direction, p *dirPage, running bool) string {
	switch {
	case p.fail.title == "" && (a.dirs.installing || a.lacking(d.ID)):
		return noteSetup
	case p.fail.title != "":
		return noteFail
	case p.quiet && running:
		return noteQuiet
	case !d.Cut.IsZero() && !running:
		return noteCut
	}
	return ""
}

// noting is the note that keeps direction id's sheet open as its page stands now: one about a round of it (noteKind),
// what the tools lack only while a round of it waits for them; "" for none.
func (a *App) noting(id string) string {
	d := a.direction(id)
	if d == nil {
		return ""
	}
	p := a.dirPage(id)
	if k := a.noteKind(d, p, a.running(id)); k != noteSetup || p.held != nil || a.waitingFor(id) {
		return k
	}
	return ""
}

// dirNote is what needs the reader, on the sheet just above the composer, as an agent's question sits above its reply
// box (PAGES.md 方向 一个方向): as wide as the composer's box and 8 above it, its corners, its fine edge alone on the sheet;
// its mark and title, what to do, the pills that do it, or for what the tools lack, a row each. It rises into place as a
// notice does and leaves as one piece where it was, its room kept meanwhile (noteRoom); at once after a key, in place
// under less motion. The keys reach its pills before the composer. It returns how tall it is, with the room above it.
func (a *App) dirNote(c *ui.Context, kind, id string, d *directions.Direction, p *dirPage, live bool) float32 {
	t := motion.Toast()
	t.Colors = true       // its place follows the sheet's layout at once; only its coming and going move it
	t.Exit = &ui.Motion{} // it leaves where it is, as one piece
	box := ui.Column(c.Key("note")).Margin(8, sheetIn, 0, sheetIn).ZIndex(1).Gap(4).Padding(12).Radius(10).
		InsetShadow(0, 0, 0, 1, theme.LineSoft).Transition(a.tr(c, t))
	mark := func() { a.statusDot(c, theme.Attention) }
	title, body := "", ""
	var rows, pills func()
	switch kind {
	case noteSetup:
		lacks := a.setupLacks(id) // as found before an install began, until it ends
		title = locales.DirectionSetup(len(lacks))
		rows = func() {
			for _, lack := range lacks {
				a.setupRow(c, id, p, lack, live)
			}
		}
	case noteFail:
		f := p.fail
		mark = func() { a.statusDot(c, theme.Danger) }
		title, body = f.title, f.body
		if f.action != "" || f.retry != nil {
			pills = func() {
				if f.action != "" && a.button(c, f.action, btnOpt{kind: secondary, small: true, key: "act"}).Clicked() && live && f.act != nil {
					f.act()
				}
				if f.retry != nil && a.button(c, locales.CommonTryAgain(), btnOpt{kind: secondary, small: true, key: "retry"}).Clicked() && live {
					f.retry()
				}
			}
		}
	case noteQuiet: // the composer's button stops it
		title = locales.DirectionQuiet(agentName(a.runAgent(id)))
		body = locales.DirectionQuietBody(int(directions.QuietAfter / time.Minute))
		pills = func() {
			if a.button(c, locales.DirectionKeepWaiting(), btnOpt{kind: secondary, small: true, key: "wait"}).Clicked() && live {
				a.keepWaiting(id)
			}
		}
	case noteCut: // the top band says the round did not finish
		mark = func() { a.stateMark(c, stateCut, 14) }
		title, body = locales.DirectionCut(cutAt(d.Cut)), locales.DirectionCutBody()
		pills = func() {
			if a.button(c, locales.DirectionContinue(), btnOpt{kind: secondary, small: true, key: "continue"}).Clicked() && live {
				a.continueCut(id)
			}
			if a.button(c, locales.DirectionGoBack(), btnOpt{kind: ghost, small: true, key: "drop"}).Clicked() && live {
				a.dropCut(id)
			}
		}
	}
	if kind == noteSetup {
		box.Role(ui.RoleGroup).Label(title)
	} else {
		box.Role(ui.RoleAlert)
	}
	box.Children(func() {
		// The mark on the title's first line, as a state's mark stands before its words on the top band.
		ui.Row(c.Key("head")).FillWidth().Gap(6).AlignItems(ui.Start).Children(func() {
			ui.Box(c.Key("mark")).Size(12, 20).Shrink(0).Center().Children(mark)
			ui.Text(c, title).FontSize(theme.Body).LineHeight(20.0 / 13).FontWeight(600).TextColor(theme.Text).Shrink(1).MinWidth(0)
		})
		if body != "" {
			ui.Text(c, body).FontSize(theme.Body).LineHeight(20.0 / 13).TextColor(theme.Text2).MaxLines(3).Ellipsis("…").Balance()
		}
		if rows != nil {
			ui.Column(c.Key("rows")).FillWidth().Gap(12).Margin(4, 0, 0, 0).Children(rows)
		}
		if pills != nil {
			ui.Row(c.Key("pills")).Gap(8).Margin(8, 0, 0, 0).Children(pills)
		}
	})
	return box.LayoutBounds().H + 8
}

// statusDot is a state that is not a direction's own, as a light: a dot of color, 6 across, in a mark's 12.
func (a *App) statusDot(c *ui.Context, color ui.Color) {
	ui.Box(c.Key("dot")).Size(12, 12).Shrink(0).Center().AccessHidden(true).Children(func() {
		ui.Box(c).Size(6, 6).Radius(3).Background(color)
	})
}

// cutAt is when a round was cut short: its time that day, else its date and time.
func cutAt(t time.Time) string {
	t = t.In(time.Local)
	if daysSince(t, dateNow()) == 0 {
		return cldr(t, "jm")
	}
	return cldr(t, "MMMdjm")
}

// composer is where the reader writes the next round, at the sheet's foot, as agent products draw it: one row on the
// field's ground, a step over the window's, its edge brighter while the words have the focus. The words on the left,
// 14 in, two lines high at least and 14 from the box's top and 12 from its foot, growing upward to eight lines; on the
// right the one button that sends them or stops the round under way (sendOrStop), level with their last line, 10 from
// the box's right edge and its foot. With an AI on this Mac the box has two rows, as Claude's and Cursor's do: the
// words over the full width, and 12 under them a foot with the switch of what the next round goes to on the left, its
// mark in line with the words over it, and the button on the right. The words stay where they were in it, the focus with them, as the switch comes. The switch
// changes while a round is drawn, for the next. Its height follows what it holds (Follow), a line written or sent, the
// switch's row coming; at once under less motion. The words sent show where they were written in the frame they are
// sent in, from where they fly into the conversation (readerWords).
func (a *App) composer(c *ui.Context, id string, d *directions.Direction, p *dirPage, running, live bool) {
	both := a.anyAgent()
	box := ui.Column(c.Key("composer")).FillWidth().Radius(12).Background(theme.Field)
	if !a.still(c) {
		box.Transition(ui.ElementTransition{Animation: &motion.Follow, Height: true})
	}
	var in ui.Element
	box.Children(func() {
		top := ui.Row(c.Key("top")).FillWidth().AlignItems(ui.End).Gap(8)
		if !both {
			top.Padding(0, 10, 0, 0)
		}
		top.Children(func() {
			// The field takes the box's left and its height, so that a click anywhere there writes.
			in = a.wordsField(c, id, d, p, running, live).Grow(1).Shrink(1).MinWidth(0)
			if both {
				in.Padding(14, 14, 12, 14)
				p.fieldIn = [4]float32{14, 14, 12, 14}
				return
			}
			in.Padding(14, 0, 12, 14)
			p.fieldIn = [4]float32{14, 0, 12, 14}
			ui.Box(c.Key("round")).Shrink(0).Margin(0, 0, 10, 0).Children(func() { a.sendOrStop(c, id, p, running, live) })
		})
		if both {
			// The switch's mark in line with the words over it, its ground reaching past them; the switch gives way, the
			// round button not.
			ui.Row(c.Key("foot")).FillWidth().AlignItems(ui.Center).Gap(8).Padding(0, 10, 10, 14-switchLead).Children(func() {
				a.agentSwitch(c, id, a.pickFor(id), func(pk agentPick) { a.choosePick(id, pk) })
				ui.Box(c).Grow(1)
				a.sendOrStop(c, id, p, running, live)
			})
		}
	})
	p.box = box.LayoutBounds()
	edge := theme.LineSoft
	if in.Focused() {
		edge = theme.Line
	}
	// Its fine edge, then a light along its top inside it; no fall, as nothing floats here.
	box.InsetShadow(0, 0, 0, 1, box.AnimateColor("edge", edge, a.ease(motion.FadeIn))).InsetShadow(0, 1, 0, 0, theme.Hover)
}

// wordsField is where the reader writes the next round, in the composer: Enter sends, ⇧Enter starts a line.
func (a *App) wordsField(c *ui.Context, id string, d *directions.Direction, p *dirPage, running, live bool) ui.Element {
	hint := locales.DirectionRevisePlaceholder()
	if d.Rounds == 0 {
		hint = wordsHint(len(d.Refs))
	}
	in := ui.TextAreaBase(c.Key("words"), &p.draft).Label(locales.DirectionComposer()).Placeholder(hint).MaxLength(4000).
		Lines(2, 8).FontSize(theme.Body).LineHeight(lineH / theme.Body).TextColor(theme.Text).PlaceholderColor(theme.Muted).CaretColor(theme.Accent).
		OnTextKey(enterSends(&p.draft, &p.enter))
	if p.enter {
		p.enter = false
		if !running && live {
			a.sendFrom(c, id, p)
		}
	}
	p.field = in.LayoutBounds()
	// Sent, the words leave the field at once, flying (flyingWords): no caret meanwhile, and the example back, fading in,
	// once they have left the box.
	if s := p.sent; s.flying() {
		in.TextColor(ui.Transparent).CaretColor(ui.Transparent)
	}
	// Gone in the frame they are sent in, rather than a frame later, under the words where they were.
	var ph float32
	if s := p.sent; s.flying() && !s.left {
		ph = in.Jump("example", 0)
	} else {
		ph = in.AnimateTo("example", 1, a.ease(motion.FadeIn))
	}
	in.PlaceholderColor(theme.Muted.Alpha(ph))
	return in
}

// sendFrom sends what the reader wrote in direction id's composer, which flies from there into the conversation as it
// goes (sentWords).
func (a *App) sendFrom(c *ui.Context, id string, p *dirPage) {
	// Sending what is written is writing, not finding one's way with the keys: it moves as it does by the pointer (keys).
	a.dirs.sentAt = c.Now()
	if words := strings.TrimSpace(p.draft); words != "" {
		// Where they were written: the field's words, its padding in; and the round they ask for, which their bubble is
		// known by, as the same words may have asked for another.
		f, in := p.field, p.fieldIn
		from := ui.Rect{X: f.X + in[3], Y: f.Y + in[0], W: max(0, f.W-in[1]-in[3]), H: max(0, f.H-in[0]-in[2])}
		round := 1
		if d := a.direction(id); d != nil && len(d.Notes) > 0 {
			round = d.Notes[len(d.Notes)-1].Round + 1
		}
		if e := p.ended; e != nil && e.Round >= round {
			round = e.Round + 1
		}
		p.sent = sentWords{words: words, at: c.Now(), n: p.sent.n + 1, from: from, round: round}
	}
	a.sendDirection(id)
}

// sendOrStop is the composer's round button (sendButton): while a round of the direction runs it stops it, else it sends
// what is written.
func (a *App) sendOrStop(c *ui.Context, id string, p *dirPage, running, live bool) {
	if a.sendButton(c, running, !running && blank(p.draft)).Clicked() && live {
		if running {
			a.stopDirection(id)
		} else {
			a.sendFrom(c, id, p)
		}
	}
}

// sendButton is the round button 28 across that sends what is written, in the composer and in 新建方向, telling what it
// does on its tip: 发送, an arrow pointing up on the accent, the same button resting on the selected ground, its arrow
// faint, while nothing is written (idle); in the composer while a round runs, 停下 (stop), a square of ink dots on the
// selected ground. Its ground goes up a step pointed at and another pressed, as the pills' do (DESIGN.md Buttons).
func (a *App) sendButton(c *ui.Context, stop, idle bool) ui.Element {
	label := locales.DirectionSend()
	if stop {
		label = locales.DirectionStop()
	}
	// Idle, it is drawn as idle (its ground and arrow below), not dimmed besides.
	b := ui.ButtonBase(c.Key("send")).Label(label).Size(28, 28).Radius(14).Center().Shrink(0).FocusRing(false).Disabled(idle).
		DimDisabled(false)
	hover, down := b.Hovered() && !idle, a.pressing(b) && !idle
	ground, ink := theme.Accent, theme.OnAccent
	switch {
	case idle:
		ground, ink = theme.Selected, theme.Faint
	case stop && down:
		ground, ink = theme.Pressed, theme.Text
	case stop && hover:
		ground, ink = theme.FollowHover, theme.Text
	case stop:
		ground, ink = theme.Selected, theme.Text
	case down:
		ground = brighten(ground, 1.12)
	case hover:
		ground = brighten(ground, 1.06)
	}
	// Turning from 发送 to 停下 and back, its ground and ink go over State with its dots; pointed at or pressed, over
	// Hover.
	turned := ui.Local(b, "turned", func() sendTurn { return sendTurn{stop: stop} })
	if turned.stop != stop {
		*turned = sendTurn{stop: stop, at: c.Now()}
	}
	keys := a.keys(c)
	paint := ui.Animation{Duration: motion.FadeIn, Ease: motion.Ease, NonMotion: true}
	if since := c.Now().Sub(turned.at); !turned.at.IsZero() && since < motion.FadeIn {
		paint.Duration = motion.FadeIn
	}
	if keys {
		paint = ui.Animation{Duration: time.Nanosecond}
	}
	fg := b.AnimateColor("fg", ink, paint)
	b.Background(b.AnimateColor("bg", ground, paint)).TextColor(fg)
	if b.FocusVisible() {
		b.FocusRing(true)
	}
	// The arrow's dots walk into the square, and back as the round ends (State); under less motion the two cross-fade
	// where they are; at once after a key.
	to := float32(0)
	if stop {
		to = 1
	}
	still := a.still(c)
	var k float32
	if keys {
		k = b.Jump("stop", to)
	} else {
		k = b.AnimateTo("stop", to, motion.NonMotion(motion.Follow))
	}
	b.Children(func() {
		ui.Box(c.Key("mark")).Size(16, 16).AccessHidden(true).Draw(func(p *ui.Painter, r ui.Rect) { paintSendStop(p, r, k, still, fg) })
	})
	if !idle {
		a.tip(c, b, label, false)
	}
	return b
}

// enterSends is a field's keys that send: Enter takes what is written into text and has sent tell the next build to
// send it; ⇧Enter starts a new line, and an input method's Enter is its own.
func enterSends(text *string, sent *bool) func(ui.TextKey) bool {
	return func(k ui.TextKey) bool {
		if k.Key != ui.KeyEnter || k.Mods != 0 {
			return false
		}
		*text, *sent = k.Text(), true
		return true
	}
}

func blank(s string) bool { return strings.TrimSpace(s) == "" }

// setupRow is one thing the reader's tools lack, on 还差 n 步's note (PAGES.md 方向 准备), the AI's first: its name and
// the pill that sets it up, and under them where it stands, 12px and muted. Artideck, and the Node.js it runs on, Trie
// installs, in percent while Node.js comes, a hairline of the accent filling as it does; the AI the reader sets up as
// its row says, then tries again. Neither AI on this Mac is one row, the ways to each one's install page and 重试 under
// its words, as they have no room beside its name.
func (a *App) setupRow(c *ui.Context, id string, p *dirPage, lack directions.Problem, live bool) {
	if lack == directions.NoClaude || lack == directions.NoCodex {
		lack = noAgent // the other one is not here either, or it would draw (usable)
	}
	name, state := locales.DirectionClaude(), ""
	switch lack {
	case noAgent:
		name, state = locales.DirectionAgents(), locales.DirectionNoAgentBody()
	case directions.OldClaude:
		state = locales.DirectionOldClaudeBody()
	case directions.SignedOut:
		state = signInBody(directions.Claude)
	case directions.OldCodex:
		name, state = locales.DirectionCodex(), locales.DirectionOldCodexBody()
	case directions.CodexSignedOut:
		name, state = locales.DirectionCodex(), signInBody(directions.Codex)
	default:
		name, state = locales.DirectionArtideck(), locales.DirectionNotInstalled()
		switch {
		case a.dirs.installing && a.dirs.progress > 0:
			state = locales.DirectionPreparing(a.dirs.progress)
		case a.dirs.installing:
			state = locales.DirectionInstalling()
		case lack == directions.OldArtideck:
			state = locales.DirectionOldArtideckBody(a.dirs.tools.ArtideckVersion)
		}
	}
	retry := func() {
		if a.button(c, locales.CommonTryAgain(), btnOpt{kind: secondary, small: true, key: "retry"}).Clicked() && live {
			a.retryDirection(id)
		}
	}
	get := func(label, page string) {
		if a.button(c, label, btnOpt{kind: secondary, small: true, key: page}).Clicked() && live {
			a.dirs.svc.OpenURL(page)
		}
	}
	ui.Column(c.Key(int(lack))).FillWidth().Gap(2).Children(func() {
		ui.Row(c.Key("name")).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, name).FontSize(theme.Body).LineHeight(20.0 / 13).TextColor(theme.Text).Grow(1).Shrink(1).MinWidth(0)
			switch lack {
			case noAgent: // its pills are under its words
			case directions.OldClaude, directions.SignedOut, directions.OldCodex, directions.CodexSignedOut:
				retry()
			default:
				label := locales.DirectionInstall()
				if lack == directions.OldArtideck {
					label = locales.DirectionUpdate()
				}
				if a.button(c, label, btnOpt{kind: primary, small: true, key: "install", loading: a.dirs.installing}).Clicked() && live {
					a.setUp(id)
				}
			}
		})
		ui.Text(c, state).FontSize(theme.Label).LineHeight(16.0 / 12).TextColor(theme.Muted).Balance().Role(ui.RoleStatus)
		if lack == noAgent {
			ui.Row(c.Key("pills")).Gap(8).Margin(8, 0, 0, 0).Children(func() {
				get(locales.DirectionGetClaude(), getClaude)
				get(locales.DirectionGetCodex(), getCodex)
				retry()
			})
		}
		if a.dirs.installing && a.dirs.progress > 0 && artideckLack(lack) {
			ui.Box(c.Key("progress")).FillWidth().Height(2).Margin(6, 0, 0, 0).Radius(1).Background(theme.Line).AccessHidden(true).
				Children(func() {
					ui.Box(c).Height(2).WidthPercent(float32(min(a.dirs.progress, 100))).Radius(1).Background(theme.Text2) // not amber: amber is the reader's
				})
		}
	})
}

// finalizePanel is 定下这个方向, a popover grown out of 定稿… (at) under it, and gone back into it: the
// name the direction is finalized under, 取消 and 定稿. Enter finalizes; Esc, 取消 or a click elsewhere puts it away.
func (a *App) finalizePanel(c *ui.Context, at ui.Element, id string, p *dirPage) {
	ui.PopoverBase(c.Key("final"), at, &p.final, func(panel ui.Element) {
		panel.AttachTo(at, ui.AnchorBottomRight, ui.AnchorTopRight).Margin(8, 0, 0, 0).AttachedOrigin().
			Transition(a.tr(c, motion.Dialog())).ObserveInput(a.observe).Label(locales.DirectionFinalizeTitle()).
			Width(320).Padding(16).Radius(12).Background(theme.Elevated).Border(1, theme.Line).
			Shadow(0, 0, 0, 1, theme.ShadowEdge).Shadow(0, 12, 32, 0, theme.ShadowFloat)
		ui.Column(c.Key("body")).FillWidth().Gap(12).Children(func() {
			ui.Text(c, locales.DirectionFinalizeTitle()).FontSize(theme.Item).LineHeight(22.0 / 15).FontWeight(600).TextColor(theme.Text)
			in := ui.TextInputBase(c.Key("name"), &p.name).Label(locales.DirectionName()).MaxLength(60).FillWidth().Height(32).
				Padding(0, 12).Radius(6).Background(theme.Field).InsetShadow(0, 0, 0, 1, theme.Line).FontSize(theme.Body).
				TextColor(theme.Text).CaretColor(theme.Accent).AutoFocus()
			if in.Focused() {
				in.FocusRing(true).FocusRingOffset(-2)
			}
			if in.Submitted() && !blank(p.name) {
				a.finalizeDirection(id, p.name)
			}
			ui.Row(c.Key("act")).FillWidth().Justify(ui.End).Gap(8).Margin(4, 0, 0, 0).Children(func() {
				if a.button(c, locales.CommonCancel(), btnOpt{kind: ghost, small: true, key: "cancel-final"}).Clicked() {
					p.final = false
				}
				if a.button(c, locales.DirectionFinalizeAction(), btnOpt{kind: primary, small: true, key: "do-final",
					disabled: blank(p.name)}).Clicked() {
					a.finalizeDirection(id, p.name)
				}
			})
		})
	})
}

// wordsHint is the example a new direction's field shows, of n references.
func wordsHint(n int) string {
	switch n {
	case 0:
		return locales.DirectionPlaceholderNone()
	case 1:
		return locales.DirectionPlaceholder()
	}
	return locales.DirectionPlaceholderMany()
}

// directionButton is the reader's 方向 button: a new direction drawn from art; while some are in progress, a menu of
// a new one and of adding art to one of them (加到「名字」), the last changed first.
func (a *App) directionButton(c *ui.Context, art *library.Article) {
	refs := []directions.Ref{refOf(art.ID)}
	ongoing := a.inProgress()
	if len(ongoing) == 0 {
		b := a.iconBtn(c, "direction", iconOpt{icon: "directions", label: locales.DirectionsButton(), tip: locales.DirectionsButton(),
			lit: a.dirs.form != nil})
		a.control(b)
		if b.Clicked() {
			a.newDirection(b.Bounds(), refs, nil)
		}
		return
	}
	open := a.dirs.menu
	m := ui.MenuBase(c.Key("direction-menu"), &open)
	t := m.Trigger.Label(locales.DirectionsButton()).Size(32, 32).Radius(6).Center().Shrink(0).FocusRing(false)
	color, ground := theme.Icon, ui.Transparent
	if t.Hovered() || open {
		color, ground = theme.Text, theme.Hover
	}
	fg := t.AnimateColor("fg", color, a.ease(motion.FadeIn))
	t.Background(t.AnimateColor("bg", ground, a.ease(motion.FadeIn))).TextColor(fg)
	if t.FocusVisible() {
		t.FocusRing(true)
	}
	a.control(t)
	if a.dirs.backTo == art.ID && a.dirs.form == nil {
		t.Focus() // 新建方向, opened from its menu, put away
		if t.Focused() {
			a.dirs.backTo = ""
		}
	}
	at := t.Bounds()
	t.Children(func() { a.dotIcon(c, t, "directions", 16, iconLook{lit: open || a.dirs.form != nil, ink: fg}) })
	m.Popup(func(panel ui.Element) {
		a.menuPanel(c, panel).Width(240)
		panel.AttachTo(m.Trigger, ui.AnchorBottomRight, ui.AnchorTopRight).Margin(8, 0, 0, 0)
		if a.menuItem(c, m.Item(), locales.DirectionsNew(), false, "").Clicked() {
			a.newDirection(at, refs, nil)
			a.dirs.form.menuOf = art.ID
		}
		ui.Box(c).Height(1).Margin(4, 8).Background(theme.Line).AccessHidden(true)
		for i, d := range ongoing {
			if i == 5 {
				break
			}
			if a.menuItem(c, m.Item(), locales.DirectionsAddTo(d.Name), false, "").Clicked() {
				a.addReference(d.ID, art.ID)
			}
		}
	})
	if a.dirs.form == nil {
		a.dirs.menu = open
	}
}

// directionLayer is 新建方向's dialog, grown out of the button that opened it: a card to write in, as agent tools draw
// their input boxes (newForm). Closed, it goes back into the button; sent, it does not: it goes out of focus where it
// is, with its shade (motion.Sent), as agent tools close theirs, and the direction's page comes with its sheet laid down
// on its board (directionSheet). The frame that closes a layer keeps the transition of the frame before: sent, it is
// built once more set to go so, then sent.
func (a *App) directionLayer(c *ui.Context) {
	f := a.dirs.form
	open := f != nil
	t := motion.Dialog()
	if f != nil && f.enter {
		f.enter = false
		if !blank(f.words) {
			delete(a.layers.grows, "direction")
			t, a.layers.out = motion.Sent(), motion.FollowFor
			defer a.startDirection(c, f)
		}
	}
	a.centred(c, "direction", &open, t, func(panel ui.Element) {
		// The card: elevated, its fine edge, the dialog's fall. What stands over its top edge (newForm) is room it keeps
		// over itself, centred with it; so that it shows, the card does not clip, what it holds clipping itself. Its
		// height follows what it holds, on the follow spring.
		_, h := c.Size()
		panel.Width(composeW).MaxHeight(min(paperMost, h-128-seatD/2)).Margin(seatD/2, 0, 0, 0).InsetShadow(0, 0, 0, 1, theme.LineSoft).
			Shadow(0, 24, 64, 0, theme.ShadowDialog).Label(locales.DirectionNewTitle()).
			Transition(a.tr(c, ui.ElementTransition{Animation: &motion.Follow, Height: true}))
	}, func() {
		if f != nil {
			a.newForm(c, f)
		}
	})
	if !open && f != nil {
		a.putAway(f)
	}
}

// putAway closes 新建方向 unsent, the focus going back to the menu's button it was opened from: the focus goes back
// to where it was otherwise.
func (a *App) putAway(f *dirForm) {
	a.dirs.form, a.dirs.backTo = nil, f.menuOf
}

// newForm is 新建方向's card (direction_compose.go): what the reader writes, in its own face, 17px (New York's 20), the
// example muted; the references under it as attachments, scrolling in the card past its height; at its foot the send
// button; the way to close it at its top right. Over its top edge, in its seat, the
// agent's mark listens as the reader writes. Enter sends, ⇧Enter starts a new line; Esc closes.
func (a *App) newForm(c *ui.Context, f *dirForm) {
	const top = seatD/2 + 14 // 14 under the seat, and so under the way to close it
	a.lookForTools()         // whether the AI switch shows waits on them
	hint := wordsHint(len(f.refs))
	set := f.words
	if blank(set) {
		set = hint
	}
	fam, k := reader.PassageFace(set)
	size, line := theme.ReadingSize*k, max(1.4, 1.5/k)
	// Empty, the field is as tall as its example's lines, which it does not count itself.
	least := 1
	if blank(f.words) {
		example := ui.Span{Text: hint, Font: fam, Size: size}
		_, all := c.MeasureText(composeW-2*composePad, example)
		example.Text = "x"
		if _, one := c.MeasureText(0, example); one > 0 {
			least = min(8, max(1, int(all/one+0.5)))
		}
	}
	body := ui.Column(c.Key("body")).FillWidth().Grow(1).Shrink(1).MinHeight(0).Padding(top, composePad, 10, composePad).
		Radius(12).ClipX().ClipY()
	body.Children(func() {
		field := ui.TextAreaBase(c.Key("words"), &f.words).Label(locales.DirectionComposer()).Placeholder(hint).MaxLength(4000).Lines(least, 8).
			AlignSelf(ui.Stretch).Font(fam).FontSize(size).LineHeight(line).TextColor(theme.Text).
			PlaceholderColor(theme.Muted).CaretColor(theme.Accent).AutoFocus().OnTextKey(enterSends(&f.words, &f.enter)).Shrink(0)
		if f.focus == "field" {
			field.Focus()
			f.focus = ""
		}
		a.attachments(c, f)
		a.composeFoot(c, f)
	})
	if a.iconBtn(c, "close", iconOpt{icon: "close", label: locales.CommonClose(), tip: locales.CommonCloseTip(), small: true}).
		Absolute().Top(12).Right(12).Clicked() {
		a.putAway(f)
	}
	a.seat(c, f.words) // last, so that it hears the words as this build has them
}
