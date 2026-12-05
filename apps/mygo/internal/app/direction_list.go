package app

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/egoist/mygo/ui"

	"trie/internal/directions"
	"trie/internal/locales"
	"trie/internal/motion"
	"trie/internal/reader"
	"trie/internal/theme"
)

// The 方向 tab (PAGES.md 方向页) is set as a direction's own page is: the sheet on the left, here the index of the
// directions; the board on the right, here the board of the one the index shows, with where it stands and, for one
// finalized, its colophon.

const (
	refTileW, refTileH = 160, 120 // a reference under the board (refTiles)
)

const (
	indexThumbW, indexThumbH = 56, 35 // a row's board picture
	indexFade                = 32     // the index, or a direction's sheet, fading at an edge with more past it
	previewRatio             = 1.6    // the shown board's width to its height
)

// indexShown is the 方向 tab's index as it last showed: the directions in progress and those finalized, and the one shown
// beside them. The tab left keeps it as it goes (DESIGN.md The Leaving Page Rule), a direction just made or opened
// changing nothing on it.
type indexShown struct {
	going, done []*directions.Direction
	shown       *directions.Direction // nil for none: the empty state
	set         bool
}

// peekDirection is the direction the board beside the index shows: the one last pointed at, reached or opened while
// it is still there, else the first, the round under way's when there is one (dirGroups).
func (a *App) peekDirection(order []*directions.Direction) *directions.Direction {
	if i := slices.IndexFunc(order, func(d *directions.Direction) bool { return d.ID == a.dirs.peek }); i >= 0 {
		return order[i]
	}
	if len(order) == 0 {
		return nil
	}
	return order[0]
}

// dirIndex is the index: the paper a direction's sheet is on, as wide, as tall as its rows and no taller than tall,
// the page's room. The directions in progress, then those finalized, each kind under its name in small type and a list
// of its own. Past its height it scrolls, fading at an edge with more past it. The selected light rests under the row
// shown beside it and slides to the next one shown (slideGround). A row deleted, or a kind's last, shrinks and fades
// where it stood as the rest close up; put back, it grows out of its place as they make room (listMove); the paper's
// height goes with them, at once as the window changes size.
func (a *App) dirIndex(c *ui.Context, going, done []*directions.Direction, shown string, tall float32, live bool) {
	sheet := ui.Column(c.Key("index")).Width(sheetW).MaxHeight(tall).AlignSelf(ui.Start).Shrink(0).Radius(12).Background(theme.Surface).
		InsetShadow(0, 0, 0, 1, theme.LineSoft).ClipX().ClipY()
	was := ui.Local(sheet, "tall", func() float32 { return tall })
	grows := ui.ElementTransition{Animation: &motion.Carry, Height: true}
	if a.kbd || *was != tall {
		grows = motion.Instant(grows)
	}
	*was = tall
	sheet.Transition(a.tr(c, grows))
	// The pointer moved over the sheet, rather than the rows scrolling under it where it rests.
	px, py, over := sheet.PointerPosition()
	moved := over && [2]float32{px, py} != a.dirs.pointer
	if over && live {
		a.dirs.pointer = [2]float32{px, py}
	}
	sheet.Children(func() {
		a.aura(c)
		// Filling the paper as its height goes to the rows', so that a row on its way is not cut short of it.
		sc := ui.Scroll(c.Key("rows")).TrackScroll(&a.dirs.scroll).Grow(1).Shrink(1).MinHeight(0).FillWidth().Scrollbars(false)
		fadeEdges(sc, a.dirs.scroll)
		sc.Children(func() {
			col := ui.Column(c.Key("groups")).FillWidth().Padding(8, 8, 12, 8)
			col.Children(func() {
				var at ui.Rect
				moves := a.listMove(c, a.kbd)
				group := func(key, name string, list []*directions.Direction, final bool, top float32) {
					rows := func() {
						ui.Column(c.Key(key)).FillWidth().Role(ui.RoleList).Label(name).Transition(moves).Children(func() {
							for _, d := range list {
								if r := a.indexRow(c, d, final, d.ID == shown, moved, live); d.ID == shown {
									at = r
								}
							}
						})
					}
					drawing := !final && a.dirs.run != nil && slices.ContainsFunc(list, func(d *directions.Direction) bool {
						return d.ID == a.dirs.run.job.id
					})
					// The kind's name heads its rows with how many there are, the loading mark after while one is drawn.
					ui.Row(c.Key(key+":head")).Gap(8).Margin(top+2, 0, 8, 10).AlignItems(ui.Center).AccessHidden(true).Transition(moves).
						Children(func() {
							ui.Text(c, name).FontSize(theme.Item).LineHeight(22.0 / 15).FontWeight(600).TextColor(theme.Text)
							ui.Text(c, strconv.Itoa(len(list))).FontSize(theme.Item).LineHeight(22.0 / 15).TextColor(theme.Muted).
								FontFeatures(theme.Numbers)
							if drawing {
								a.loading(c, 12).TextColor(theme.Text2)
							}
						})
					rows()
				}
				if len(going) > 0 {
					group("going", locales.DirectionsInProgress(), going, false, 8)
				}
				if len(done) > 0 {
					top := float32(8)
					if len(going) > 0 {
						top = 24
					}
					group("done", locales.DirectionsFinalized(), done, true, top)
				}
				a.slideGround(c, col, dirIndexGround{}, at, true)
			})
		})
	})
}

// fadeEdges fades sc, what scrolls on a sheet, scrolled as st says, over indexFade at an edge with more past it, as
// much as there is past it up to indexFade (fadeOut).
func fadeEdges(sc ui.Element, st ui.ScrollState) {
	if vh := sc.LayoutBounds().H; st.MaxY > 0 && vh > 0 {
		fadeOut(sc, min(1, st.Y/indexFade), min(1, (st.MaxY-st.Y)/indexFade), indexFade/vh, false)
	}
}

// dirIndexGround names the index's selected light (slideGround).
type dirIndexGround struct{}

// indexRow is a direction on the index, an item of its kind's list round the button that opens it: its board's
// picture, small, standing as another's page does; what was first asked (its name, once renamed) and under it where it
// stands, the loading mark before a round under way's. Pointed at, or reached from the keys, it is the one the board
// beside the index shows; the whole row opens it. Right-clicked, its menu has 删除 alone (deleteItem). It returns where it
// was laid out, for the light under the one shown.
func (a *App) indexRow(c *ui.Context, d *directions.Direction, final, shown, moved, live bool) (at ui.Rect) {
	ui.Box(c.Key("dir:" + d.ID)).FillWidth().Role(ui.RoleListItem).Transition(a.listMove(c, a.kbd)).Children(func() {
		b := ui.ButtonBase(c.Key("open")).Label(d.Name).FillWidth().Row().Gap(12).Padding(8, 10).Radius(6).AlignItems(ui.Center).
			FocusRing(false).AccessSelected(shown)
		if b.FocusVisible() {
			b.FocusRing(true).FocusRingOffset(-2)
		}
		if live {
			if a.layers.dialog == nil && a.dirs.form == nil && !a.layers.sheet && a.layers.menu == "" && (b.Shortcut(0, ui.KeyBackspace) || b.Shortcut(0, ui.KeyDelete)) && !c.ShortcutRepeated() {
				a.deleteDirection(c, d.ID)
				return
			}
			if a.dirs.focus == d.ID {
				b.Focus()
				a.dirs.focus = ""
			}
			// Taken when the pointer moves onto it or the keys bring it the focus, not when the index scrolls under a
			// resting pointer, nor while the focus only stays on it: the pointer moved onto another row keeps that one.
			ring := ui.Local(b, "ring", func() bool { return false })
			came := b.FocusVisible() && !*ring
			*ring = b.FocusVisible()
			if (b.Hovered() && moved || came) && !shown {
				a.dirs.peek = d.ID
				c.Invalidate()
			}
		}
		a.give(b, 0.99)
		a.control(b)
		if b.Clicked() && live {
			// From the keys, on the row with the focus, another shown since the pointer took it: the one shown.
			open := d.ID
			if b.FocusVisible() && a.dirs.peek != d.ID && a.direction(a.dirs.peek) != nil {
				open = a.dirs.peek
			}
			a.openDirection(c, open)
		}
		if live {
			slot := "dir-row:" + d.ID
			open := a.layers.menu == slot
			m := ui.ContextMenuBase(c, b, &open)
			m.Popup(func(panel ui.Element) {
				a.menuPanel(c, panel)
				// One Esc closes it, before the tip on a 删除 that cannot be chosen, the layer on top, would take it.
				if panel.Shortcut(0, ui.KeyEscape) {
					open = false
				}
				a.deleteItem(c, m, d.ID)
			})
			a.layers.menu = keepOpen(a.layers.menu, slot, open)
		}
		state, doing := a.standing(d, final)
		when := ago(d.Updated)
		if final {
			when = ago(d.Final)
		}
		b.Children(func() {
			a.dirCover(c, d, indexThumbW, indexThumbH)
			ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(4).Children(func() {
				// Its words, and at the line's end when it last changed, or was finalized: what its kind does not say.
				ui.Row(c.Key("head")).Gap(10).AlignItems(ui.Baseline).Children(func() {
					a.dirWords(c, d).Grow(1).Shrink(1).MinWidth(0)
					if state == stateDrawing {
						a.elapsed(c, a.dirs.run.began, theme.Label)
					} else {
						ui.Text(c, when).FontSize(theme.Label).LineHeight(16.0 / 12).TextColor(theme.Muted).FontFeatures(theme.Numbers).NoWrap().
							Shrink(0)
					}
				})
				a.rowState(c, d, state, doing)
			})
		})
		at = b.LayoutBounds()
	})
	return at
}

// dirPreview is the board of the direction the index shows, where its page has the board: its picture, the board as it
// last showed, framed as another's page is, as wide as the pane and no taller than leaves its words their room; under
// it its name, large, and where it stands; under a hairline, for one in progress the references it was given, for one
// finalized its colophon as a work's: its palette, its typefaces, the code other projects call it by. Shown another, it
// changes in place (DESIGN.md 原地换内容): the picture's frame stays, going to its new size on the follow spring, and
// what it shows, the words and what is under them fade out where they are as the new ones fade in. The picture opens
// the direction, by a button of the direction's own over it: a press on one direction's picture opens nothing once
// another is shown.
func (a *App) dirPreview(c *ui.Context, d *directions.Direction, final, live bool) {
	pane := ui.Column(c.Key("preview")).Grow(1).Shrink(1).MinWidth(0)
	pb := pane.LayoutBounds()
	// The picture's frame goes to a new size on the follow spring once the page has come; at once as it comes, and while
	// its pane is not laid out yet.
	moves := pb.W > 0 && c.Now().Sub(a.movedAt) >= crossingTime && !a.still(c)
	if pb.W <= 0 {
		c.Invalidate() // laid out in the next frame, the picture sized to the pane
		pb = ui.Rect{W: 600, H: 760}
	}
	a.dirs.paneW = pb.W
	var r dirRecipe
	refs := slices.DeleteFunc(slices.Clone(d.Refs), func(ref directions.Ref) bool { return a.article(ref.ID) == nil })
	// What stands under the picture: its words, as tall as they were the frame before, then the colophon's rows.
	words := a.dirs.wordsH
	if words <= 0 {
		words = 120
	}
	switch {
	case final:
		r = a.recipe(d.ID)
		words += 64
		if len(r.colours) > 0 {
			words += paletteSquare + 24
		}
		if len(r.fonts) > 0 {
			words += 52
		}
	case len(refs) > 0:
		words += 24 + 20 + refTileH
	}
	h := min(pb.W/previewRatio, pb.H-words)
	w := min(pb.W, h*previewRatio)
	under := a.dirs.run != nil && a.dirs.run.job.id == d.ID
	pane.Children(func() {
		pic := ui.Box(c.Key("board")).Size(w, h).Radius(10).Background(theme.Window).ClipX().ClipY()
		if moves {
			pic.Transition(a.tr(c, ui.ElementTransition{Animation: &motion.Follow, Size: true}))
		}
		edge := theme.LineSoft
		pic.Children(func() {
			ui.Box(c.Key(d.ID)).Absolute().Fill().Transition(a.fades(c)).Children(func() {
				if bmp := a.directionCover(c, d.ID); bmp != nil {
					ui.Image(c, bmp).Fit(ui.Cover).ObjectPosition(0.5, 0).Fill() // framed when taken (coverFrame); else from its top
				}
			})
			b := ui.ButtonBase(c.Key("open:" + d.ID)).Label(d.Name).Absolute().Fill().FocusRing(false).TabStop(false).
				AccessHidden(true) // the row opens it from the keys
			if b.Hovered() {
				edge = theme.Line
			}
			a.giveBy(pic, b, 0.99)
			if b.Clicked() && live {
				a.openDirection(c, d.ID)
			}
		})
		pic.Shadow(0, 0, 0, 1, pic.AnimateColor("edge", edge, a.ease(motion.FadeIn))).Shadow(0, 16, 32, -16, theme.ShadowShot)
		ui.Column(c.Key("about:" + d.ID)).FillWidth().Transition(a.fades(c)).Children(func() {
			a.previewWords(c, d, final, under)
			if !final && len(refs) == 0 {
				return
			}
			ui.Box(c.Key("rule")).FillWidth().Height(1).Margin(24, 0, 0, 0).Background(theme.Line).AccessHidden(true)
			ui.Column(c.Key("colophon")).FillWidth().Padding(20, 0, 0, 0).Gap(24).Children(func() {
				if final {
					a.colophon(c, d.ID, r)
					return
				}
				colophonRow(c, locales.DirectionRefs(), func() { a.refTiles(c, refs, pb.W, live) })
			})
		})
	})
}

// colophon is finalized direction id's colophon as a work's, r its recipe: its palette, its typefaces, the code other
// projects call it by; under its board on the 方向 tab, on its sheet on its page.
func (a *App) colophon(c *ui.Context, id string, r dirRecipe) {
	if len(r.colours) > 0 {
		colophonRow(c, locales.WorkPalette(), func() { a.workPalette(c, r.colours) })
	}
	if len(r.fonts) > 0 {
		colophonRow(c, locales.WorkFactTypefaces(), func() { a.workFaces(c, r.fonts) })
	}
	colophonRow(c, locales.DirectionsCode(), func() { a.dirCode(c, id) })
}

// colophonRow is a row of a colophon, which tells what it is by what it shows, its name left to assistive technology.
func colophonRow(c *ui.Context, label string, body func()) {
	ui.Column(c.Key("row:" + label)).FillWidth().Role(ui.RoleGroup).Label(label).Children(body)
}

// refTiles are the references on one line under the board: each its picture alone, refTileW by refTileH (refTile); as
// many as room holds, the last place saying how many more there are.
func (a *App) refTiles(c *ui.Context, refs []directions.Ref, room float32, live bool) {
	const gap = 12
	fit, more := max(1, int((room+gap)/(refTileW+gap))), 0
	if len(refs) > fit {
		refs, more = refs[:fit-1], len(refs)-(fit-1)
	}
	ui.Row(c.Key("tiles")).Gap(gap).Role(ui.RoleList).Children(func() {
		for _, ref := range refs {
			a.refTile(c, ref.ID, live)
		}
		if more > 0 {
			ui.Box(c.Key("more")).Size(refTileW, refTileH).Radius(10).Background(theme.Surface).Center().
				InsetShadow(0, 0, 0, 1, theme.LineSoft).AccessHidden(true).Children(func() {
				ui.Text(c, "+"+strconv.Itoa(more)).FontSize(theme.Subtitle).LineHeight(28.0 / 20).FontWeight(600).TextColor(theme.Text2).
					FontFeatures(theme.Numbers)
			})
		}
	})
}

// refTile is reference id under the board, an item of their list round the button that opens it: a design's own
// picture, an article's writer's face on the tile's ground, its name and source told when pointed at; a click opens
// it, as on the direction's sheet.
func (a *App) refTile(c *ui.Context, id string, live bool) {
	art := a.article(id)
	if art == nil {
		return
	}
	src := a.sourceOf(art)
	var bmp *ui.Bitmap
	if src == nil || a.gallery(src) {
		if pic := a.wallPic(id); pic != nil {
			bmp = pic.bmp
		}
	}
	name := a.refName(id)
	ui.Box(c.Key(id)).Shrink(0).Role(ui.RoleListItem).Children(func() {
		b := ui.ButtonBase(c.Key("open")).Label(locales.DirectionOpenRef(name)).Size(refTileW, refTileH).Shrink(0).Radius(10).
			Background(theme.Surface).ClipX().ClipY().FocusRing(false)
		if b.FocusVisible() {
			b.FocusRing(true).FocusRingOffset(2)
		}
		a.give(b, 0.98)
		if b.Clicked() && live {
			a.open(c, id, b.LayoutBounds())
		}
		b.Children(func() {
			switch {
			case bmp != nil:
				ui.Image(c, bmp).Fit(ui.Cover).ObjectPosition(0.5, 0).Fill()
			case src != nil:
				ui.Box(c).Fill().Center().Children(func() { a.avatar(c, nameOf(src), a.iconOf(src), 48) })
			}
			ui.Box(c).Absolute().Fill().Radius(10).IgnoreInput(true).InsetShadow(0, 0, 0, 1, theme.LineSoft)
		})
		tip := name
		if from := a.refFrom(id); from != "" {
			tip += " · " + from
		}
		a.tip(c, b, tip, false)
	})
}

// previewWords are the direction's words under its board: its name at the headline's size, or, not renamed, what was
// first asked, in its own face, a rung above the sheet's size for it (coverSize); under them where it stands, the
// loading mark before a round under way's. Their height is kept for the next frame's picture (dirPreview).
func (a *App) previewWords(c *ui.Context, d *directions.Direction, final, under bool) {
	asked := d.Asked
	if asked == "" && len(d.Notes) > 0 {
		asked = d.Notes[0].Words
	}
	state, doing := a.standing(d, final)
	col := ui.Column(c.Key("words")).FillWidth().Gap(10).Margin(28, 0, 0, 0)
	if b := col.LayoutBounds(); b.H > 0 && b.H+28 != a.dirs.wordsH {
		a.dirs.wordsH = b.H + 28
		c.Invalidate()
	}
	col.Children(func() {
		if asked == "" || d.Name != directionName(asked) {
			s := titleSize(d.Name, 1, a.dirs.paneW)
			ui.Text(c, d.Name).FontSize(s).LineHeight(titleLine(d.Name)).FontWeight(600).
				LetterSpacing(-0.015 * s).TextColor(theme.Text).MaxLines(2).Balance().Ellipsis("…")
		} else {
			fam, k := reader.PassageFace(asked)
			s := titleSize(asked, k, a.dirs.paneW)
			ui.Text(c, asked).Font(fam).FontSize(s * k).LineHeight(titleLine(asked)).FontWeight(600).LetterSpacing(-0.01 * s).
				TextColor(theme.Text).MaxLines(2).Balance().Ellipsis("…")
		}
		a.boardState(c, d, state, doing)
	})
}

// rowState is a row's second line, only where there is more to say than its kind and its date, its mark first: the
// round under way's doing, a light passing through the words; its turn waiting; a round that did not finish; that it
// has been drawn on since it was finalized.
func (a *App) rowState(c *ui.Context, d *directions.Direction, state dirState, doing string) {
	marked := func(body func()) {
		ui.Row(c.Key("state")).Gap(6).AlignItems(ui.Center).Children(func() {
			a.stateMark(c, state, 14)
			body()
		})
	}
	words := func(s string) {
		ui.Text(c, s).FontSize(theme.Label).LineHeight(16.0 / 12).TextColor(theme.Text2).SingleLine().Ellipsis("…").Shrink(1).MinWidth(0)
	}
	switch state {
	case stateDrawing:
		marked(func() { a.passingLight(c, doing, theme.Label) })
	case stateQueued:
		marked(func() { words(locales.DirectionQueued()) })
	case stateCut:
		marked(func() { words(locales.DirectionsUnfinished()) })
	case stateIdle:
		if !d.Final.IsZero() {
			ui.Text(c.Key("state"), locales.DirectionsChangedSinceFinal()).FontSize(theme.Label).LineHeight(16.0 / 12).
				TextColor(theme.Muted).SingleLine().Ellipsis("…")
		}
	}
}

// boardState is where the shown direction stands, one quiet line under its name, as an issue tracker or an agent's
// run reads: its mark, then what it is doing (a light passing through the words) and how long it has taken, its turn
// waiting, a round that did not finish, that it is finalized and when; else how long ago it last changed.
func (a *App) boardState(c *ui.Context, d *directions.Direction, state dirState, doing string) {
	said := func(s string) {
		ui.Text(c, s).FontSize(theme.Body).LineHeight(20.0 / 13).TextColor(theme.Text2).FontFeatures(theme.Numbers).NoWrap()
	}
	then := func(s string) {
		ui.Text(c, "·").FontSize(theme.Body).LineHeight(20.0 / 13).TextColor(theme.Muted).AccessHidden(true)
		ui.Text(c, s).FontSize(theme.Body).LineHeight(20.0 / 13).TextColor(theme.Muted).FontFeatures(theme.Numbers).SingleLine().
			Ellipsis("…").Shrink(1).MinWidth(0)
	}
	ui.Row(c.Key("state")).Gap(6).AlignItems(ui.Center).Children(func() {
		a.stateMark(c, state, 18)
		switch state {
		case stateFinal:
			said(locales.DirectionsFinalized())
			then(ago(d.Final))
		case stateDrawing:
			a.passingLight(c, doing, theme.Body)
			a.elapsed(c, a.dirs.run.began, theme.Body)
		case stateQueued:
			said(locales.DirectionQueued())
		case stateCut:
			said(locales.DirectionsUnfinished())
		default:
			said(ago(d.Updated))
			if !d.Final.IsZero() {
				then(locales.DirectionsChangedSinceFinal())
			}
		}
	})
}

// stateMark is where a direction stands as a mark, size across, as issue trackers mark state: between rounds a ring half
// filled; its turn waiting, a dashed ring; its round under way, the loading mark; a round that did not finish, a ring
// round a dot in the attention colour; finalized, a disc in the success colour, checked. A round under way is a pen at
// work (penMark).
func (a *App) stateMark(c *ui.Context, state dirState, size float32) {
	if state == stateDrawing {
		a.penMark(c, size)
		return
	}
	size -= 2 // the ring as wide as the pen's stroke is tall
	mark := ui.Box(c.Key("mark")).Size(size, size).Radius(size / 2).Shrink(0).Center().AccessHidden(true)
	inner := size - 6
	switch state {
	case stateIdle:
		mark.Border(1.5, theme.Text2).Children(func() {
			ui.Box(c).Size(inner, inner).Radius(inner / 2).ConicGradient(ui.ConicGradient{Stops: []ui.GradientStop{
				{Color: ui.Transparent, At: 0}, {Color: ui.Transparent, At: 0.5}, {Color: theme.Text2, At: 0.5}, {Color: theme.Text2, At: 1}}})
		})
	case stateQueued:
		mark.Border(1.5, theme.Muted).BorderStyle(ui.BorderDashed)
	case stateCut:
		mark.Border(1.5, theme.Attention).Children(func() {
			ui.Box(c).Size(inner-2, inner-2).Radius((inner - 2) / 2).Background(theme.Attention)
		})
	case stateFinal:
		mark.Background(theme.Success).Children(func() {
			ui.Icon(c, checkMark()).Size(size*0.7, size*0.7).TextColor(theme.Window)
		})
	}
}

// penMark is a round under way, size across, as a pen at work: ink dots laid one after another along a rising stroke,
// the newest amber, the pen's tip (DESIGN.md 点会走); drawn, the stroke rests a moment, fades and is drawn again. It
// paints itself, without building the view, while it shows. Under less motion: the stroke drawn, its tip amber.
func (a *App) penMark(c *ui.Context, size float32) ui.Element {
	box := ui.Box(c.Key("pen")).Size(size, size).Shrink(0).AccessHidden(true)
	still := a.still(c)
	since := *ui.Local(box, "since", func() time.Time { return c.Now() })
	return box.Draw(func(p *ui.Painter, r ui.Rect) {
		const n = 7 // the dots
		lay, rest, fade := motion.PenDot.Seconds(), motion.PenRest.Seconds(), motion.PenFade.Seconds()
		u := math.Mod(p.Now().Sub(since).Seconds(), n*lay+rest+fade)
		if still {
			u = n*lay + rest/2
		}
		gone := clamp01((u - n*lay - rest) / fade)
		tip := min(n-1, int(u/lay))
		for i := range n {
			in := clamp01((u - float64(i)*lay) / lay)
			alpha := in * (1 - gone)
			if alpha <= 0 {
				continue
			}
			f := float64(i) / (n - 1)
			x := 0.14 + 0.72*f
			y := 0.7 - 0.4*f - 0.12*math.Sin(f*math.Pi) // rising, bowed
			col := theme.Text2
			if i == tip {
				col = theme.Accent
			}
			rad := r.W * 0.085 * float32(0.5+0.5*in)
			cx, cy := r.X+r.W*float32(x), r.Y+r.H*float32(y)
			p.Fill(ui.Rect{X: cx - rad, Y: cy - rad, W: 2 * rad, H: 2 * rad}, col.Alpha(float32(alpha)), rad)
		}
		if !still {
			p.AnimationFrameRate(pictogramFPS)
		}
	})
}

// elapsed is how long the round that began at began has been drawn, as a stopwatch reads it, m:ss, h:mm:ss past an
// hour, in muted tabular figures, each digit rolling to its next as it changes (count); it asks for the next build at
// the next second. It is read out whole, as it shows, its digits not each alone.
func (a *App) elapsed(c *ui.Context, began time.Time, size float32) {
	since := c.Now().Sub(began)
	if began.IsZero() || since < 0 {
		since = 0
	}
	c.After(time.Second - since%time.Second)
	s, lh := int(since/time.Second), size*1.5
	digits := func(key string, v, places int) {
		for i := places - 1; i >= 0; i-- {
			d := v
			for range i {
				d /= 10
			}
			ui.Box(c.Key(key + strconv.Itoa(i))).AccessHidden(true).Children(func() { a.count(c, d%10, lh) })
		}
	}
	colon := func() { ui.Text(c, ":").LineHeight(1.5).AccessHidden(true) }
	ui.Row(c.Key("elapsed")).Shrink(0).FontSize(size).TextColor(theme.Muted).FontFeatures(theme.Numbers).Role(ui.RoleText).
		Label(stopwatch(since)).Children(func() {
		if h := s / 3600; h > 0 {
			digits("h", h, len(strconv.Itoa(h)))
			colon()
			digits("m", s/60%60, 2)
		} else {
			digits("m", s/60, len(strconv.Itoa(s/60)))
		}
		colon()
		digits("s", s%60, 2)
	})
}

// stopwatch is d as a stopwatch reads it: m:ss, h:mm:ss past an hour.
func stopwatch(d time.Duration) string {
	s := int(d / time.Second)
	if h := s / 3600; h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, s/60%60, s%60)
	}
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

// checkMark is the tick in a finalized direction's mark: one stroke, rounded, as trackers draw it.
var checkMark = sync.OnceValue(func() *ui.SVG {
	m, _ := ui.ParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16"><path d="M4.4 8.3 6.9 10.7 11.6 5.5" ` +
		`fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/></svg>`))
	return m
})

// sendDots are the send button's arrow, pointing up, in ink dots, in its 16 across: a tip, two arms of three running
// down from it at 45°, and a shaft of four whose dots fall between the arms' rows, so that no row reads as a bar across
// it; each with the dot of the stop button's square it walks to (stopDots), the shaft's two by two.
var sendDots = [11][2]float32{{8, 2.2}, {6, 4.2}, {4, 6.2}, {2, 8.2}, {10, 4.2}, {12, 6.2}, {14, 8.2},
	{8, 5.1}, {8, 8}, {8, 10.9}, {8, 13.8}}

// stopDots are the stop button's square, ink dots three by three, 10 across and nearly touching, in the middle of the
// arrow's 16: for each of the arrow's dots, where it goes.
var stopDots = [11][2]float32{{8, 4.3}, {4.3, 4.3}, {4.3, 8}, {4.3, 11.7}, {11.7, 4.3}, {11.7, 8}, {11.7, 11.7},
	{8, 8}, {8, 8}, {8, 11.7}, {8, 11.7}}

// sendTurn is when the round button last turned from 发送 to 停下 or back.
type sendTurn struct {
	stop bool
	at   time.Time
}

// markDot is a dot of a mark as it paints, in its 16 across: its centre, radius and opacity.
type markDot struct{ x, y, r, a float32 }

// sendStopDots are the round button's mark k of the way from the arrow (0) to the square (1): the arrow's dots walking
// to the square's, growing as they go (DESIGN.md 点会走); still, under less motion, the arrow fading where it is as the
// square comes in where it is.
func sendStopDots(k float32, still bool) []markDot {
	var out []markDot
	if still {
		for i := range sendDots {
			out = append(out, markDot{sendDots[i][0], sendDots[i][1], 0.95, 1 - k}, markDot{stopDots[i][0], stopDots[i][1], 1.3, k})
		}
		return out
	}
	for i, from := range sendDots {
		to := stopDots[i]
		out = append(out, markDot{from[0] + (to[0]-from[0])*k, from[1] + (to[1]-from[1])*k, 0.95 + (1.3-0.95)*k, 1})
	}
	return out
}

// paintSendStop paints the round button's mark in r, 16 across, in ink, k of the way to the square (sendStopDots).
func paintSendStop(p *ui.Painter, r ui.Rect, k float32, still bool, ink ui.Color) {
	u := r.W / 16
	for _, d := range sendStopDots(k, still) {
		if d.a > 0.001 {
			rad := d.r * u
			p.Fill(ui.Rect{X: r.X + d.x*u - rad, Y: r.Y + d.y*u - rad, W: 2 * rad, H: 2 * rad}, ink.Alpha(d.a), rad)
		}
	}
}

// passingLight is what a round under way is doing, size large, a light passing through its characters one after another
// (DESIGN.md 点会走，光会传): each brightens from muted to text as the light reaches it and dims behind it, the light
// crossing them in motion.LightPass and setting off again; the words still, in text-2, while motion is reduced.
func (a *App) passingLight(c *ui.Context, words string, size float32) {
	box := ui.Box(c.Key("light")).Shrink(1).MinWidth(0)
	rs := []rune(words)
	at, base := float32(-8), theme.Text2
	if !a.still(c) {
		base = theme.Muted
		at = box.Loop("pass", motion.LightPass, ui.Linear)*float32(len(rs)+8) - 4 // from four before the first to four past the last
	}
	spans := make([]ui.Span, len(rs))
	for i, r := range rs {
		d := float32(i) - at
		if d < 0 {
			d = -d
		}
		spans[i] = ui.Span{Text: string(r), Size: size, Color: base.Mix(theme.Text, max(0, 1-d/2.5))}
	}
	box.Children(func() {
		ui.RichText(c, spans...).LineHeight(1.5).NoWrap()
	})
}

// titleSize is the size a direction's words are set at under its board, w wide, in a face k times the system's: the
// largest of 32, 24 and 20 at which they fill no more than two lines, a Chinese or Japanese character an em and any
// other about half; past that, 20, the second line ending in an ellipsis.
func titleSize(s string, k, w float32) float32 {
	if w <= 0 {
		w = 600
	}
	var ems float32
	for _, r := range s {
		if unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul) || r >= 0x3000 && r <= 0x303F ||
			r >= 0xFF00 && r <= 0xFFEF {
			ems++
		} else {
			ems += 0.55
		}
	}
	for _, size := range []float32{theme.Headline, theme.Title} {
		if ems*size*k <= 1.8*w {
			return size
		}
	}
	return theme.Subtitle
}

// titleLine is the line height of a large title: PingFang's own 1.4 for Chinese and Japanese, 1.25 otherwise.
func titleLine(s string) float32 {
	if strings.IndexFunc(s, func(r rune) bool { return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana) }) >= 0 {
		return 1.4
	}
	return 1.25
}

// dirCode is the code other projects call a finalized direction by (HANDOFF.md 在 Trie 里新建方向), set as data is; a
// click, or Enter or Space on it, copies it and says so in its place for a while, as a colour's value does.
func (a *App) dirCode(c *ui.Context, id string) {
	code := "dir-" + id
	b := ui.ButtonBase(c.Key("code")).Label(locales.DirectionsCopyCode()).Row().AlignSelf(ui.Start).Radius(4).FocusRing(false).
		Cursor(ui.CursorPointer)
	held := ui.Local(b, "copied", func() time.Time { return time.Time{} })
	if b.FocusVisible() {
		b.FocusRing(true).FocusRingOffset(2)
	}
	if b.Clicked() {
		c.Services().WriteClipboard(code)
		*held = c.Now()
	}
	copied := false
	if left := motion.Copied - c.Now().Sub(*held); !held.IsZero() && left > 0 {
		copied = true
		c.After(left)
	}
	ink := theme.Text2
	if b.Hovered() || b.FocusVisible() || copied {
		ink = theme.Text
	}
	b.Children(func() {
		value := ui.Text(c, code).Font(theme.Mono)
		if copied {
			value = ui.Text(c, locales.CommonCopied())
		}
		value.FontSize(theme.Label).LineHeight(16.0 / 12).NoWrap().TextColor(b.AnimateColor("ink", ink, a.ease(motion.FadeIn)))
	})
	a.tip(c, b, locales.DirectionsCopyCode(), false)
}

// directionsKeys: J and ↓, K and ↑ walk the index, the board beside it following; Enter opens the direction shown, a
// row with the focus taking it through its button. Row deletion is scoped to that button (indexRow).
func (a *App) directionsKeys(c *ui.Context) {
	step, enter := 0, false
	switch {
	case c.Shortcut(0, ui.KeyJ), c.Shortcut(0, ui.KeyDown):
		step = 1
	case c.Shortcut(0, ui.KeyK), c.Shortcut(0, ui.KeyUp):
		step = -1
	case c.Shortcut(0, ui.KeyEnter):
		enter = true
	}
	going, done := a.dirGroups()
	order := slices.Concat(going, done)
	if step == 0 && !enter || len(order) == 0 {
		return
	}
	shown := a.peekDirection(order)
	switch {
	case enter:
		a.openDirection(c, shown.ID)
		return
	}
	at := slices.Index(order, shown) + step
	at = max(0, min(len(order)-1, at))
	a.dirs.peek, a.dirs.focus = order[at].ID, order[at].ID
}

// dirRecipe is what a finalized direction's description settles: its colours, up to a palette's most, as a line of
// its colour section gives them, and up to two typefaces, the first a line of its type section names; read at, the
// file's time.
type dirRecipe struct {
	colours []workColour
	fonts   []string
	at      time.Time
}

var (
	recipeHex  = regexp.MustCompile(`#[0-9a-fA-F]{6}\b`)
	quotedFace = regexp.MustCompile(`"([^"]+)"`)
)

// recipe is direction id's recipe, read from its description as it last changed; zero without one.
func (a *App) recipe(id string) dirRecipe {
	path := filepath.Join(a.dirStore().Folder(id), directions.Description)
	fi, err := os.Stat(path)
	if err != nil {
		return dirRecipe{}
	}
	if r, ok := a.dirs.recipes[id]; ok && r.at.Equal(fi.ModTime()) {
		return r
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return dirRecipe{}
	}
	r := parseRecipe(string(data))
	r.at = fi.ModTime()
	if a.dirs.recipes == nil {
		a.dirs.recipes = map[string]dirRecipe{}
	}
	a.dirs.recipes[id] = r
	return r
}

// parseRecipe reads a description's colours and typefaces: under the first ## heading naming colour, the hex colours
// in order; under the one naming type, the first typeface each line quotes, its generic families left out.
func parseRecipe(doc string) dirRecipe {
	section := func(words ...string) []string {
		var out []string
		in := false
		for _, l := range strings.Split(doc, "\n") {
			if strings.HasPrefix(l, "## ") {
				if in {
					break
				}
				low := strings.ToLower(l)
				in = slices.ContainsFunc(words, func(w string) bool { return strings.Contains(low, w) })
				continue
			}
			if in {
				out = append(out, l)
			}
		}
		return out
	}
	var r dirRecipe
	seen := map[string]bool{}
	for _, l := range section("颜色", "配色", "color", "colour") {
		for _, h := range recipeHex.FindAllString(l, -1) {
			if h = strings.ToUpper(h); !seen[h] && len(r.colours) < paletteMost {
				seen[h] = true
				r.colours = append(r.colours, workColour{hex: h, c: ui.Hex(h)})
			}
		}
	}
	for _, l := range section("字体", "type", "font") {
		if m := quotedFace.FindStringSubmatch(l); m != nil && len(r.fonts) < 2 && !slices.Contains(r.fonts, m[1]) {
			r.fonts = append(r.fonts, m[1])
		}
	}
	return r
}

// aura is the soft grey halo resting at the top of the 方向 tab's index, as Explore's covers glow. The index cuts it
// at its rounded corners: a clip of its own there would reach into them, and be drawn as a mask on the CPU again
// wherever the sheet moves.
func (a *App) aura(c *ui.Context) {
	ui.Box(c.Key("aura")).Absolute().Fill().ZIndex(-1).IgnoreInput(true).AccessHidden(true).Children(func() {
		a.halo(c, "near", [3]float32{-240, -120, 400}, 0.3, grey[0])
		a.halo(c, "far", [3]float32{-260, 180, 320}, 0.18, grey[1])
	})
}

// halo is a disc of colour blurred by 34 (top and right of its box, and its size, in at), as alpha opaque, drawn as
// the radial gradient a blur leaves of a disc, rather than blurred on the GPU every frame.
func (a *App) halo(c *ui.Context, key string, at [3]float32, alpha float32, color ui.Color) {
	const s = 34
	r := at[2] / 2
	reach := r + 3*s
	d := ui.Box(c.Key(key)).Absolute().Top(at[0]-3*s).Right(at[1]-3*s).Size(2*reach, 2*reach)
	// A disc's edge blurred by a Gaussian: its colour to r−2σ, half at r, gone past r+3σ.
	var stops []ui.GradientStop
	for _, p := range [][2]float32{{-reach, 1}, {-2 * s, 1}, {-s, 0.84}, {0, 0.5}, {s, 0.16}, {2 * s, 0.02}, {3 * s, 0}} {
		stops = append(stops, ui.GradientStop{Color: color.Alpha(alpha * p[1]), At: max(0, (r+p[0])/reach)})
	}
	d.RadialGradient(ui.RadialGradient{Radius: reach, Stops: stops})
}
