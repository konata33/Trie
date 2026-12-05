package app

import (
	"math"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"trie/internal/directions"
	"trie/internal/locales"
	"trie/internal/motion"
	"trie/internal/reader"
	"trie/internal/theme"
)

// A direction's page (PAGES.md 方向 一个方向): a column on the window's ground left of the board, top to foot, holding the
// rounds as a conversation down a scale: what the reader asked, set right, and under it, as one piece with it, what
// Claude Code did, beside a hairline with a tick where the reply begins, the amber light on the version the board shows;
// the next words are written at its foot. The panel folds to its scale, giving the board the room.

const (
	sheetW     = 340 // the sheet
	spineW     = 48  // the sheet folded
	boardLeast = 520 // narrower than this beside the sheet, the board has the sheet fold until the reader says
	paperMost  = 640 // 新建方向's paper at most; a window with less room has it 64 from its top and bottom

	sheetIn           = 12  // the sheet's margin: what it holds in from its edges, the way to fold it in its top right corner
	talkTop           = 8   // the conversation's top, under the top band
	gutter            = 24  // the scale's column, left of what Claude Code says; its hairline down the middle (railMid)
	railMid           = 12  // the hairline, in the gutter: as far in from the sheet's edge as the folded sheet's, spineW/2
	lineH     float32 = 20  // a line of the sheet's words, 13px: typed, so that lineH/theme.Body is the line's height to its size
	askGap            = 12  // what asked for a round, to its reply
	partGap           = 12  // between a reply's parts: its words, what it drew, its colophon, its foot
	turnGap           = 32  // between two rounds
	askedMost         = 252 // the reader's words at most: four fifths of the conversation
	refW              = 48  // a reference under the words that started the direction
	refH              = 36
	railInk           = 0.12 // the scale's hairline, in the ruler's ink: a device pixel of line-soft does not show
	swatch            = 16   // a colour of a finalized direction's colophon on its sheet
)

// sheetFolded tells whether direction id's sheet is folded: open while a note about a round of it needs the reader
// (noting), and for the direction 新建方向 just started until the reader folds or unfolds a sheet (foldSheet); else as
// the reader last left it; else when the board would be narrower than boardLeast beside it.
func (a *App) sheetFolded(id string) bool {
	if a.noting(id) != "" || id == a.dirs.openFor {
		return false
	}
	if a.dirs.fold.set {
		return a.dirs.fold.on
	}
	return boardRect(ui.Rect{W: a.area.W}, sheetW).W < boardLeast
}

// foldSheet folds the sheet beside a direction's board (on) or unfolds it, as the reader asks: from then on the sheets
// are as they left them, the one 新建方向 just started included.
func (a *App) foldSheet(on bool) { a.dirs.fold, a.dirs.openFor = dirFold{set: true, on: on}, "" }

// directionBand is a direction's top band: the way back, its name and where it stands, ··· (bandMore), and, once drawn,
// 定稿…, which opens the finalize panel under it and closes it again.
func (a *App) directionBand(c *ui.Context, id string, d *directions.Direction, p *dirPage, running, live bool) {
	if running || d.Rounds == 0 {
		p.final = false
	}
	back := a.backTo()
	if l := a.left; !live && l != nil { // the page left keeps the way back it showed, as it goes
		back = page{kind: "home"}
		if n := len(l.from); n > 0 {
			back = l.from[n-1]
		}
	}
	a.clearOfSide(c, ui.Row(c.Key("band")).MinHeight(52).FillWidth().Padding(14, 0, 6, 0)).Gap(12).AlignItems(ui.Center).Children(func() {
		a.foldToggle(c, id, live)
		a.backLink(c, backLabel(a, back))
		a.nameInBand(c, id, d, p, live)
		a.bandState(c, d)
		ui.Box(c).Grow(1)
		a.bandMore(c, id, d, p, live)
		if d.Rounds == 0 {
			return
		}
		// It opens a panel: secondary, as the one primary is 发送 (DESIGN.md Buttons); a check before its words, as 新建方向…
		// has its plus. 8 after ···, rather than the band's 12.
		fin := a.control(a.button(c, locales.DirectionFinalize(), btnOpt{kind: secondary, small: true, key: "finalize",
			disabled: running, lead: "check", open: p.final})).Margin(0, 0, 0, 8-12)
		if fin.Clicked() && live {
			p.final, p.name = !p.final, d.Name
		}
		if live {
			a.finalizePanel(c, fin, id, p)
		}
	})
}

// foldToggle is the way to fold the sheet beside the board, or to unfold it, at the top band's left, in line with the
// way back, its middle on the folded sheet's: a window with its side pane, named for what it does, its tip saying so
// with its shortcut, ⌘\. While a note about a round keeps the sheet open (noting), its place stays empty: it fades out
// where it is as the note comes, and in again as the note goes.
func (a *App) foldToggle(c *ui.Context, id string, live bool) {
	ui.Box(c.Key("fold-room")).Size(24, 24).Shrink(0).Children(func() {
		if a.noting(id) != "" {
			return
		}
		folded := a.sheetFolded(id)
		label, tip := locales.DirectionFold(), locales.DirectionFoldTip()
		if folded {
			label, tip = locales.DirectionUnfold(), locales.DirectionUnfoldTip()
		}
		b := a.iconBtn(c, "fold", iconOpt{icon: "sidebar", label: label, tip: tip, small: true}).KeyShortcuts(ui.Cmd, ui.KeyBackslash).
			Transition(a.fades(c))
		a.control(b)
		// The pointer coming to it, the sheet is about to fold or open, and the board cannot have changed since: its still
		// is taken again, ahead, whatever was taken before.
		if over := b.Hovered(); over != a.dirs.onFold {
			if a.dirs.onFold = over; over {
				a.dirs.touches++
				a.takeStill()
			}
		}
		if b.Clicked() && live {
			a.foldSheet(!folded)
		}
	})
}

// sheetRest is how wide direction id's sheet is at rest, open or folded.
func (a *App) sheetRest(id string) float32 {
	if a.sheetFolded(id) {
		return spineW
	}
	return sheetW
}

// sheetWidth is how wide direction id's sheet is, open or folded, its width moving between the two on the follow spring,
// kept by el; at once after a key and under less motion. Under less motion, folding by the pointer, it stays open while
// its words fade out where they are (directionSheet), then folds.
func (a *App) sheetWidth(c *ui.Context, id string, el ui.Element) float32 {
	w := a.sheetRest(id)
	t := &a.dirs.turn
	if t.rest != w {
		if t.rest != 0 { // set off, rather than first laid out
			t.at, t.keys = c.Now(), a.kbd
		}
		t.rest = w
	}
	if a.kbd || a.still(c) {
		if since := c.Now().Sub(t.at); w == spineW && !a.kbd && !t.keys && since < motion.FadeOut {
			c.After(motion.FadeOut - since)
			w = sheetW
		}
		return el.Jump("w", w)
	}
	return el.AnimateTo("w", w, motion.Follow)
}

// bandState is where the direction stands, after its name in the top band, folded sheet or not: its mark and a few
// words, 13px and muted. Drawn, what the round is doing, a light passing through it, and how long it has taken; its
// turn waiting; a round that did not finish; 已定稿. Between rounds the name stands alone: the sheet marks the version
// the board shows. Standing otherwise, the state there fades out where it is as the new one fades in.
func (a *App) bandState(c *ui.Context, d *directions.Direction) {
	state, doing := a.standing(d, a.finalized(d))
	words := ""
	switch state {
	case stateIdle:
		return
	case stateQueued:
		words = locales.DirectionQueued()
	case stateCut:
		words = locales.DirectionsUnfinished()
	case stateFinal:
		words = locales.DirectionsFinalized()
	}
	row := ui.Row(c.Key(state)).Gap(6).AlignItems(ui.Center).Shrink(0).Role(ui.RoleStatus).Transition(a.fades(c))
	if p := a.dirs.pages[d.ID]; p != nil && (state == stateDrawing || state == stateQueued) {
		a.landedOn(c, row, p) // after the words sent, as the round's steps
	}
	row.Children(func() {
		a.stateMark(c, state, 14)
		if state == stateDrawing {
			a.passingLight(c, doing, theme.Body)
			a.elapsed(c, a.dirs.run.began, theme.Body)
			return
		}
		ui.Text(c, words).FontSize(theme.Body).LineHeight(20.0 / 13).TextColor(theme.Muted).FontFeatures(theme.Numbers).NoWrap()
	})
}

// directionSheet is the sheet beside the board from the room's top to its foot, on the window's ground with no ground,
// edge or fall of its own, as agent products set their conversation, or, folded, its scale alone, as tall as that; w
// wide as it moves between the two (sheetWidth), what it holds laid out at its own width and uncovered or covered, its
// height following as its width does. Sent from 新建方向, it settles as the page comes into focus, by the pointer: from
// a little larger to its size (motion.LayDown).
func (a *App) directionSheet(c *ui.Context, id string, d *directions.Direction, p *dirPage, running, live bool, w float32) {
	folded := a.sheetFolded(id)
	// As tall as the column, folded or not, so that what stands at its foot stays there as it folds and opens.
	box := ui.Column(c.Key("sheet")).ClipX().ClipY().Grow(1)
	box.Width(w).Children(func() {
		if folded && w <= spineW {
			a.spine(c, id, d, live)
			return
		}
		open := a.sheet(c, id, d, p, running, live && !folded)
		// Folding, its words let go first (FadeOut), rather than the card's edge cutting through them; opening, they
		// come in as it opens (FadeIn); turned back on the way, from as far as they had gone. At once after a key.
		to, fade := float32(1), motion.FadeIn
		if folded {
			to, fade = 0, motion.FadeOut
		}
		if k := box.AnimateTo("words", to, a.ease(fade)); k < 1 {
			open.Opacity(k)
		}
		if folded {
			// Folding, what the sheet holds stays as it was laid out, under the scale, and the sheet narrowing to it covers
			// it: the two go as one, rather than the sheet first going blank.
			open.Absolute().Left(0).Top(0).Height(open.LayoutBounds().H).ZIndex(-1)
			a.spine(c, id, d, live)
		}
	})
	// The page left goes on settling as it was, rather than landing at once.
	m := a.came
	if laid := live && m != nil && !m.kbd && m.run == a.dirs.laid; (laid || !live && !box.Settled("laid")) && !a.still(c) {
		// 1 lifted as 新建方向, 0 laid down
		lift := box.Keyframes("laid", motion.LayDown, ui.KeyframeOptions{Run: a.dirs.laid, Delay: motion.Deep.Crossing().Wait})
		if s := 1 + (motion.Lifted-1)*lift; lift > 0 {
			box.Scale(s, s)
		}
	}
	box.Shrink(1).MinHeight(0)
}

// talkScroll is where a sheet's conversation is scrolled to, and whether it rests at its end, which it keeps to as more
// comes: most is how far it scrolled as last laid out; held that it was held where it was as a round was drawn, from at
// (followEnd).
type talkScroll struct {
	st   ui.ScrollState
	end  bool
	most float32
	held bool
	at   float32
}

// followEnd keeps the conversation t at its end as more comes, while it rests there: at once, as a line of steps grows
// in on its own; gliding there on the follow spring as words just sent take their place under it (eased), rather than
// the whole conversation jumping a frame. As a round is drawn (held), what is above it stays where it is while its
// steps fold and its words come in, its end going on below; then, still following the end, it glides there, unless the
// reader scrolled meanwhile, and tells so (true).
func followEnd(t *talkScroll, held, eased bool) (caught bool) {
	switch {
	case t.st.Scrolling(): // on its way to the end, which it follows as it goes
		t.most = t.st.MaxY
	case held:
		if !t.held {
			t.held, t.at = true, t.st.Y
		}
		t.most = t.st.MaxY
	case t.st.MaxY != t.most || t.held:
		if t.held && t.st.Y < t.st.MaxY-1 && abs32(t.st.Y-t.at) > 1 {
			t.end = false // scrolled by the reader while it was held
		}
		switch {
		case !t.end || t.st.Y >= t.st.MaxY-1:
		case eased:
			t.st.ScrollTo(0, math.MaxFloat32, motion.Follow)
			caught = t.held
		default:
			t.st.Y = math.MaxFloat32 // what came, followed to the end
		}
		t.most, t.held = t.st.MaxY, false
	default:
		t.end = t.st.Y >= t.st.MaxY-1
	}
	return caught
}

// sheet is the sheet open, which it returns: the conversation, scrolling in it from its end, and the way to fold it in
// its top right corner over it, apart from the way back in the band above (the folded sheet has the way to unfold it
// over its scale); at its foot what needs the reader (dirNote) and the next words. While a note about a round keeps it open
// (noting) it has no way to fold; folding, under the scale, it leaves the way to the spine's.
func (a *App) sheet(c *ui.Context, id string, d *directions.Direction, p *dirPage, running, live bool) ui.Element {
	note := a.noteKind(d, p, running)
	// As the sheet's height moves the column fills it, the conversation taking what is over: what stands at its foot
	// goes with the sheet's edge, and a note leaving stays where it was as it goes.
	open := ui.Column(c.Key("open")).Width(sheetW).Grow(1).Shrink(1).MinHeight(0)
	return open.Children(func() {
		sc := ui.Scroll(c.Key("talk")).FillWidth().Scrollbars(false).Grow(1).Shrink(1).MinHeight(0)
		t := ui.Local(sc, "talk", func() talkScroll { return talkScroll{st: ui.ScrollState{Y: math.MaxFloat32}, end: true} })
		now := c.Now()
		held := p.done != 0 && now.Sub(p.doneAt) < motion.FollowFor+motion.FadeIn
		// Words just sent, by Enter too, and a round just drawn, which no key did, glide it.
		eased := !a.still(c) && (p.sent.words != "" && now.Sub(p.sent.at) < 2*motion.CarryFor ||
			p.done != 0 && now.Sub(p.doneAt) < time.Second)
		if followEnd(t, held, eased) {
			p.caught = now.Add(motion.FollowFor) // the light down the scale waits for it (rounds)
		}
		// Faded at an edge with more past it, as the index's rows are; at its top under the way to fold the sheet as well,
		// what scrolls there gone by that button's foot.
		fadeEdges(sc.TrackScroll(&t.st), t.st)
		sc.Children(func() { a.talk(c, id, d, p, running, live) })
		if note != "" {
			p.noteH, p.noteGone = a.dirNote(c, note, id, d, p, live), time.Time{}
		} else if p.noteH > 0 {
			a.noteRoom(c, p)
		}
		ui.Column(c.Key("next")).FillWidth().Padding(8, sheetIn, sheetIn, sheetIn).Children(func() {
			a.composer(c, id, d, p, running, live)
		})
		a.flyingWords(c, p, open)
	})
}

// noteRoom keeps the room of the note that just left the sheet while it fades where it was (FadeOut), the conversation
// above it still; then gives it up on the follow spring, the conversation, kept at its end, gliding down into it: the
// two never lie over each other. At once after a key; under less motion it goes at once once the note has faded.
func (a *App) noteRoom(c *ui.Context, p *dirPage) {
	now := c.Now()
	if p.noteGone.IsZero() {
		p.noteGone = now
	}
	since, still := now.Sub(p.noteGone), a.still(c)
	if a.kbd || since >= motion.FadeOut+motion.FollowFor || still && since >= motion.FadeOut {
		p.noteH = 0
		return
	}
	k := float32(0)
	if since > motion.FadeOut {
		k = float32(motion.Follow.Spring.Progress(since - motion.FadeOut))
	}
	ui.Box(c.Key("note-room")).FillWidth().Height(p.noteH * (1 - min(k, 1)))
	c.AnimationFrame()
}

// comeUp has el, the i-th of what a direction's conversation shows from its top, come up into place as its page comes
// into focus by the pointer: from 8 below on RiseIn, each a quarter of Reveal after the one before, all of them within
// Reveal, so that the column does not show all at once. What comes later, and everything after a key or under less
// motion, is there with the page. Not live (the page left, the sheet folding over it), it keeps the look it has: what
// is on its way up goes on, what is up stays.
func (a *App) comeUp(c *ui.Context, el ui.Element, i int, live bool) {
	m := a.came
	if m == nil || m.kbd {
		return
	}
	still := a.still(c)
	x := m.depth.Crossing()
	run := ui.Local(el, "came", func() uint64 { return 0 })
	up := motion.Carry
	up.NonMotion = still
	var k float32
	switch {
	case !live:
		k = el.AnimateTo("up", 1, up)
	case *run == m.run:
		up.Delay = x.Wait + time.Duration(min(i, 4))*30*time.Millisecond
		k = el.AnimateTo("up", 1, up)
	case c.Now().Sub(a.movedAt) > x.Wait:
		return // come later than the page
	default:
		*run = m.run
		k = el.Jump("up", 0)
		c.Invalidate()
	}
	if o, dy := comeUpLook(k, still); k < 1 {
		el.Opacity(o).Translate(0, dy)
	}
}

// comeUpLook is how something coming up into place shows k of the way there: its opacity, and how far below its place
// it is, 8 at first; under less motion (still) it fades in where it is.
func comeUpLook(k float32, still bool) (opacity, below float32) {
	if still {
		return k, 0
	}
	return k, 8 * (1 - k)
}

// firstAsked is what the reader first asked of direction d: the words that made it, or its first round's.
func firstAsked(d *directions.Direction) string {
	if d.Asked == "" && len(d.Notes) > 0 {
		return d.Notes[0].Words
	}
	return d.Asked
}

// talk is the sheet's conversation: what the reader first asked, set right, the references under it; the rounds down
// the scale; and what a round left said once it stopped short.
func (a *App) talk(c *ui.Context, id string, d *directions.Direction, p *dirPage, running, live bool) {
	asked := firstAsked(d)
	ui.Column(c.Key("talk")).FillWidth().Padding(talkTop, sheetIn, 16, sheetIn).Children(func() {
		if asked != "" {
			a.comeUp(c, a.readerWords(c, "asked", asked, nil), 0, live)
		}
		if len(d.Refs) > 0 {
			refs := ui.Row(c.Key("refs")).FillWidth().Wrap().Justify(ui.End).Gap(8).Margin(8, 0, 0, 0).Role(ui.RoleList).
				Label(locales.DirectionRefs())
			a.comeUp(c, refs, 1, live)
			refs.Children(func() {
				for _, r := range d.Refs {
					a.refChip(c, r, live, func() { a.removeReference(id, r.ID) })
				}
			})
		}
		pending, waiting := a.pendingNote(id)
		if len(d.Notes) > 0 || waiting {
			a.rounds(c, id, d, p, asked, pending, waiting, live)
		}
		// What a round left said once it stopped short; a round under way speaks on the scale, and one just drawn in its
		// reply (dirPage.ended).
		if !running && p.status != "" && p.fail.title == "" && (len(d.Notes) == 0 || d.Notes[len(d.Notes)-1].Said != p.status) &&
			(p.ended == nil || p.ended.Said != p.status) {
			ui.Text(c, p.status).FontSize(theme.Body).LineHeight(20.0/13).TextColor(theme.Muted).Margin(turnGap, 0, 0, gutter).
				Role(ui.RoleStatus)
		}
	})
}

// readerWords is what the reader wrote for a round, set right on a ground a step brighter than the sheet, as an agent's
// conversation sets the person's side: 13px in the words' own face (an English line in New York), on whole pixels a
// line, its lines balanced and the ground as wide as they are. Just sent (sent), the bubble flies in from the composer
// (flyingWords) and this one shows, ground and words at once, the moment it lands where this one was laid out. Under
// less motion the words and the ground come into focus here as they set off, over FadeIn.
func (a *App) readerWords(c *ui.Context, key any, words string, sent *sentWords) ui.Element {
	fam, k := reader.PassageFace(words)
	size := theme.Body * k
	line := float32(math.Ceil(float64(max(lineH, 1.4*size)))) / size
	b := ui.Row(c.Key(key)).AlignSelf(ui.End).Padding(8, 12)
	w := hugWidth(c, b, words, fam, size, askedMost-24)
	return b.Children(func() {
		ground := ui.Box(c.Key("ground")).Absolute().Fill().Radius(10).Background(theme.Selected).IgnoreInput(true)
		text := ui.Text(c.Key("words"), words).Width(w).Font(fam).FontSize(size).LineHeight(line).TextColor(theme.Text).Balance()
		if sent == nil {
			return
		}
		if r := text.LayoutBounds(); r.W > 0 {
			if sent.set.IsZero() {
				sent.set = c.Now()
			}
			sent.to = r
		}
		var show float32
		switch {
		case a.still(c) && !sent.set.IsZero():
			show = motion.Ease(clamp32(float32(c.Now().Sub(sent.set)) / float32(motion.FadeIn)))
			text.Blur(2 * (1 - show))
		case sent.landed:
			show = 1
		}
		ground.Opacity(show)
		text.Opacity(show)
		if show < 1 {
			c.AnimationFrame()
		}
	})
}

// flyingWords are the words sent from a direction's composer on their way into the conversation (sentWords), drawn over
// the sheet, past the conversation's edge. From the frame they are sent in, the field empty under them, until where they
// land is laid out, they are the line the field laid them out as, where it was; then they are the bubble they land as, its words laid out as it lays them, its foot on that line's foot
// so that it covers nothing under the field, flying whole to where it lands along Flight over DialogIn, its ground
// growing in from 0.9 on the way; landed, the bubble there shows instead (readerWords). Under less motion they do not
// fly: the bubble comes into focus where it is. Words whose bubble does not show land at once.
func (a *App) flyingWords(c *ui.Context, p *dirPage, sheet ui.Element) {
	s := &p.sent
	if !s.flying() {
		return
	}
	now := c.Now()
	if s.set.IsZero() && now.Sub(s.at) > motion.FadeIn || !s.set.IsZero() && (a.still(c) || now.Sub(s.set) >= motion.CarryFor) {
		s.landed = true
		c.Invalidate()
		return
	}
	at := sheet.LayoutBounds()
	if s.set.IsZero() || s.to.W <= 0 {
		// As the field laid them out, where they were, in every frame until they set off.
		ui.Text(c.Key("flying-line"), s.words).Absolute().Left(s.from.X - at.X).Top(s.from.Y - at.Y).Width(s.from.W).
			FontSize(theme.Body).LineHeight(lineH / theme.Body).TextColor(theme.Text).IgnoreInput(true).AccessHidden(true).ZIndex(3)
		c.AnimationFrame()
		return
	}
	k := motion.TravelEase(clamp32(float32(now.Sub(s.set)) / float32(motion.CarryFor)))
	fam, scale := reader.PassageFace(s.words)
	size := theme.Body * scale
	line := float32(math.Ceil(float64(max(lineH, 1.4*size)))) / size
	x0, y0 := s.from.X, s.from.Y+s.from.H-s.to.H // its foot on the line's foot
	x, y := x0+(s.to.X-x0)*k, y0+(s.to.Y-y0)*k
	bubble := ui.Box(c.Key("flying")).Absolute().Left(x-12-at.X).Top(y-8-at.Y).Size(s.to.W+24, s.to.H+16).IgnoreInput(true).
		AccessHidden(true).ZIndex(3)
	bubble.Children(func() {
		ui.Box(c.Key("ground")).Absolute().Fill().Radius(10).Background(theme.Selected).Opacity(k).TransformOrigin(1, 1).
			Scale(0.9+0.1*k, 0.9+0.1*k)
		ui.Text(c.Key("words"), s.words).Absolute().Left(12).Top(8).Width(s.to.W).Font(fam).FontSize(size).LineHeight(line).
			TextColor(theme.Text).Balance()
	})
	if r := bubble.LayoutBounds(); r.H > 0 && r.Y+r.H < p.box.Y {
		s.left = true
	}
	c.AnimationFrame()
}

// landedOn has el, what follows words sent from the composer (the round's steps, the state in the top band), come up
// once they have landed: unseen while they fly, then up from 4 below on RiseIn, in place under less motion.
func (a *App) landedOn(c *ui.Context, el ui.Element, p *dirPage) {
	s := p.sent
	if s.words == "" || s.set.IsZero() && !s.landed {
		if s.words != "" {
			el.Opacity(0)
		}
		return
	}
	if !s.landed {
		el.Opacity(0)
		return
	}
	still := a.still(c)
	since := c.Now().Sub(s.landedAt(still))
	k := float32(motion.Carry.Spring.Progress(max(0, since)))
	if since > 0 && k >= 0.999 {
		return
	}
	el.Opacity(k)
	if !still {
		el.Translate(0, 4*(1-k))
	}
	c.AnimationFrame()
}

func clamp32(v float32) float32 { return min(1, max(0, v)) }

// askedBy is what asked for a round that the reader did not write: the board's comments, finalizing, going on with a
// round cut short (mark, the icon saying which). Set right without a ground, as an agent's timeline writes what
// happened: the mark, then the sheet's words for it, 12px in text-2.
func (a *App) askedBy(c *ui.Context, key any, words, mark string) {
	ui.Row(c.Key(key)).AlignSelf(ui.End).MaxWidth(askedMost).Gap(6).AlignItems(ui.Start).TextColor(theme.Text2).Children(func() {
		ui.Box(c).Size(12, 16).Shrink(0).Center().Children(func() { plainIcon(c, mark, 12) })
		ui.Text(c, words).FontSize(theme.Label).LineHeight(16.0 / 12).Balance().Shrink(1).MinWidth(0)
	})
}

// askOf is what asked for round n, numbered round, of direction id, set right: the reader's words on their ground, flying
// in as they are sent from the composer (sentFor), what else asked as its quiet line (askedBy); nothing for what the
// conversation opens with (asked), which stands at its top. It gives where the words were laid out.
func (a *App) askOf(c *ui.Context, id string, p *dirPage, n directions.Note, round int, asked string) ui.Rect {
	words := noteWords(n)
	switch {
	case words == "" || n.Kind == "" && words == asked:
	case n.Kind == "":
		return a.readerWords(c, "words", words, sentFor(p, round, words, c.Now(), a.still(c))).LayoutBounds()
	default:
		a.askedBy(c, "words", words, kindMark(n.Kind))
	}
	return ui.Rect{}
}

// sentFor is the words sent from the composer that round's words are, as they fly in and come into focus there; nil for
// words the round was not sent with, the same words asking for another round included.
func sentFor(p *dirPage, round int, words string, now time.Time, still bool) *sentWords {
	if s := &p.sent; s.round == round && s.words == words && (s.flying() || now.Sub(s.landedAt(still)) < motion.FadeIn) {
		return s
	}
	return nil
}

// hug is the width words were last measured to need (hugWidth).
type hug struct {
	words, face string
	size, most  float32
	w           float32
}

// hugWidth is how wide words need to be, in face at size, no wider than most: the narrowest width at which they take
// no more lines than at most, as balanced lines take, so that what holds them is no wider than they are. It is
// measured once for the words e holds.
func hugWidth(c *ui.Context, e ui.Element, words, face string, size, most float32) float32 {
	h := ui.Local(e, "hug", func() hug { return hug{} })
	if h.words == words && h.face == face && h.size == size && h.most == most {
		return h.w
	}
	s := ui.Span{Text: words, Font: face, Size: size}
	_, tall := c.MeasureText(most, s)
	lo, hi := float32(0), most
	for hi-lo > 0.5 {
		mid := (lo + hi) / 2
		if _, t := c.MeasureText(mid, s); t > tall {
			lo = mid
		} else {
			hi = mid
		}
	}
	w, _ := c.MeasureText(hi, s) // a word longer than the width keeps its own
	*h = hug{words, face, size, most, float32(math.Ceil(float64(max(hi, w))))}
	return h.w
}

// kindMark is the icon before what asked for a round the reader's words did not: the board's comments, a note;
// finalizing, a check; going on with a round cut short, play.
func kindMark(kind string) string {
	switch kind {
	case directions.NoteBoard:
		return "note"
	case directions.NoteFinal:
		return "check"
	case directions.NoteCarry:
		return "play"
	}
	return ""
}

// plainIcon is icon name at size in the colour of the words round it, its accent dots too: where the amber of an icon
// at rest would say more than the icon does.
func plainIcon(c *ui.Context, name string, size float32) ui.Element {
	cut, _ := dotCut(name, size)
	art := dotArt()[dotKey{name, cut}]
	return ui.Box(c).Size(size, size).Shrink(0).AccessHidden(true).Children(func() {
		for _, layer := range []*ui.SVG{art.accent, art.ink} {
			if layer != nil {
				ui.Icon(c, layer).Absolute().Left(0).Top(0).Size(size, size)
			}
		}
	})
}

// refChip is a reference under what the reader first asked, 48 × 36: its picture (a design's own, an article's
// writer's face), which opens what it is while live; pointed at, its name and where it is from on its tip, and in its
// corner the way to take it out, named for what it takes out.
func (a *App) refChip(c *ui.Context, r directions.Ref, live bool, remove func()) {
	name, tip := a.refName(r.ID), a.refTip(r.ID)
	cell := ui.Box(c.Key("ref:"+r.ID)).Size(refW, refH).Shrink(0).Role(ui.RoleListItem).Label(name)
	cell.Children(func() {
		b := ui.ButtonBase(c.Key("open")).Label(locales.DirectionOpenRef(name)).Size(refW, refH).Radius(6).ClipX().ClipY().FocusRing(false)
		if b.FocusVisible() {
			b.FocusRing(true).FocusRingOffset(2)
		}
		a.give(b, 0.97)
		if b.Clicked() && live && a.article(r.ID) != nil {
			a.open(c, r.ID, b.LayoutBounds())
		}
		b.Children(func() {
			a.refThumb(c, r.ID, refW, refH)
			ui.Box(c).Absolute().Fill().Radius(6).IgnoreInput(true).AccessHidden(true).InsetShadow(0, 0, 0, 1, theme.LineSoft)
		})
		rm := ui.ButtonBase(c.Key("remove")).Label(locales.DirectionRemoveRefNamed(tip)).Absolute().Top(4).Right(4).Size(16, 16).
			Radius(8).Background(theme.Shade).Center().FocusRing(false)
		if rm.FocusVisible() {
			rm.FocusRing(true)
		}
		show := float32(0)
		if cell.Hovered() || rm.FocusVisible() {
			show = 1
		}
		rm.Opacity(rm.AnimateTo("show", show, a.ease(motion.FadeIn)))
		if rm.Clicked() {
			remove()
		}
		rm.Children(func() { a.icon(c, "close", 12, false) })
	})
	a.tip(c, cell, tip, false)
}

// noteWords is what asked for a round, as its note says it.
func noteWords(n directions.Note) string {
	switch n.Kind {
	case directions.NoteBoard:
		return locales.DirectionNoteBoard()
	case directions.NoteFinal:
		return locales.DirectionNoteFinal(n.Words)
	case directions.NoteCarry:
		return locales.DirectionNoteCarry()
	}
	return n.Words
}

// railMark is a round on a scale: the middle of its reply's first line down the scale, and its dot in ink, unless it
// has a mark of its own (the version shown, the round under way).
type railMark struct {
	y    float32
	tick bool
	ink  ui.Color
}

// railPass is the light passing down a scale as a round is drawn, from what asked for it to its reply (from, to; down
// the scale), from at, timed as a ground spreads (motion.RailLight).
type railPass struct {
	round    int
	from, to float32
	at       time.Time
	still    bool // under less motion: the way lights up and melts where it is, nothing travelling
}

// railDot is how wide a version's dot on a scale is: an ink dot, as the icons' dots are, where a tick stood.
const railDot = 5

// paintRail draws a scale x across r as the author's time rail and the scrollbar's ruler are drawn, its hairline a
// device pixel in the ruler's ink: the hairline from the first mark to the last; a dot, railDot across, on each mark's
// middle; the amber light, 7 across, at lit, unless it is negative; and the light passing (pass), as it lights up,
// travels its way on the travel spring and melts into the amber light where it stops.
func paintRail(p *ui.Painter, r ui.Rect, x float32, marks []railMark, lit float32, pass railPass) {
	s := p.Scale()
	hair := 1 / s
	snap := func(v float32) float32 { return float32(math.Round(float64(v*s))) / s }
	x = snap(r.X + x)
	mid := x + hair/2
	if n := len(marks); n > 1 {
		top := snap(r.Y + marks[0].y)
		p.Fill(ui.Rect{X: x, Y: top, W: hair, H: snap(r.Y+marks[n-1].y) - top}, theme.RulerInk.Alpha(railInk), 0)
	}
	for _, m := range marks {
		if m.tick {
			y := snap(r.Y + m.y)
			p.Fill(ui.Rect{X: mid - railDot/2, Y: y - railDot/2, W: railDot, H: railDot}, m.ink, railDot/2)
		}
	}
	if !pass.at.IsZero() {
		paintPass(p, r, mid, snap, pass)
	}
	if lit >= 0 {
		p.Fill(ui.Rect{X: mid - 3.5, Y: snap(r.Y + lit + hair/2 - 3.5), W: 7, H: 7}, theme.Accent, 3.5)
	}
}

// litRide is the amber light on a scale as last built: the round it is on, and where down the scale it showed.
type litRide struct {
	round int
	y     float32
}

// litFade is the amber light on a scale under less motion moving to another version: from where it was, at at; to is
// where it is, on round.
type litFade struct {
	from, to float32
	round    int
	at       time.Time
}

// litFades is where the amber light on the rail rests under less motion, at lit, on round: it does not slide; going to
// another round it fades out where it was and in where it goes over State, as litWas paints the one leaving. The
// conversation's layout moving under it, it rides on its line.
func (a *App) litFades(c *ui.Context, rail ui.Element, lit float32, round int) float32 {
	f := ui.Local(rail, "litFade", func() litFade { return litFade{from: lit, to: lit, round: round} })
	if f.round != round {
		*f = litFade{from: f.to, to: lit, round: round, at: c.Now()}
	}
	f.to = lit
	return lit
}

// litDot is a dot of the amber light as it paints: where down the scale, and its opacity.
type litDot struct{ y, a float32 }

// litWas is the amber light leaving where it was under less motion (litFades), faded k of its way out; none once gone.
func (a *App) litWas(c *ui.Context, rail ui.Element) litDot {
	f := ui.Local(rail, "litFade", func() litFade { return litFade{from: -1, to: -1, round: -1} })
	if f.at.IsZero() || f.from < 0 {
		return litDot{}
	}
	k := clamp32(float32(c.Now().Sub(f.at)) / float32(motion.FadeIn))
	if k < 1 {
		c.AnimationFrame()
	}
	return litDot{f.from, 1 - motion.Ease(k)}
}

// paintPass paints the light passing down a scale (railPass), its hairline's middle at mid across r, from at: it lights
// up where it sets off (Spread's Light), goes its way on the travel spring over Travel, a dot as bright as the version's
// with a tail fading back up the way it came, and melts where it stops (Melt); under less motion the way lights up and
// melts where it is. It asks for frames until it has gone, and waits unseen until at.
func paintPass(p *ui.Painter, r ui.Rect, mid float32, snap func(float32) float32, pass railPass) {
	g := motion.RailLight
	t := p.Now().Sub(pass.at)
	if t >= g.Light+g.Travel+g.Melt {
		return
	}
	p.AnimationFrame()
	if t < 0 {
		return
	}
	glow := float32(1)
	switch {
	case t < g.Light:
		glow = float32(t) / float32(g.Light)
	case t > g.Light+g.Travel:
		glow = 1 - float32(t-g.Light-g.Travel)/float32(g.Melt)
	}
	top, way := r.Y+pass.from, pass.to-pass.from
	if pass.still {
		p.Fill(ui.Rect{X: mid - 1, Y: snap(top), W: 2, H: way}, theme.Accent.Alpha(glow), 1)
		return
	}
	k := motion.TravelEase(clamp32(float32(t-g.Light) / float32(g.Travel)))
	head := top + way*k
	// The tail as long as the light is quick: 28 setting off, gone as it comes to rest on the dot, so that nothing stays
	// behind it once it has arrived but its melting.
	tail := 28 * (1 - k)
	for i := float32(0); i < tail && head-i >= top; i++ {
		p.Fill(ui.Rect{X: mid - 1, Y: snap(head - i), W: 2, H: 1}, theme.Accent.Alpha(glow*(1-i/tail)), 0)
	}
	p.Fill(ui.Rect{X: mid - railDot/2, Y: head - railDot/2, W: railDot, H: railDot}, theme.Accent.Alpha(glow), railDot/2)
}

// rounds are the rounds down the scale, read as the author's time rail and the scrollbar's ruler are: a hairline down
// the gutter from the first reply's first line to the last's, an ink dot where each begins, the amber light on the
// version the board shows, which moves along the hairline to another as it is shown, as the light that is one thing
// does (motion.Carry); sent, it comes down to the round under way, and, the round drawn, a light passes from what asked
// for it to its reply (railPass). A round waiting its turn has the loading mark there. Beside it, each round, what asked
// for it and its reply one piece, the rounds well apart; the round under way turns into its reply where it is, the round
// just drawn (dirPage.ended) shown so until the direction notes it.
func (a *App) rounds(c *ui.Context, id string, d *directions.Direction, p *dirPage, asked string, pending directions.Note, waiting, live bool) {
	notes, shown := d.Notes, d.Shown
	if e := p.ended; e != nil && (len(notes) == 0 || notes[len(notes)-1].Round < e.Round) {
		notes, shown = append(slices.Clone(notes), *e), e.Round
	}
	next := 1 // the round under way or waiting
	if n := len(notes); n > 0 {
		next = notes[n-1].Round + 1
	}
	// The first round goes on from what the conversation opens with, unless it was asked otherwise.
	first, top := pending, float32(askGap)
	if len(notes) > 0 {
		first = notes[0]
	}
	if w := noteWords(first); w != "" && (first.Kind != "" || w != asked) {
		top = turnGap
	}
	col := ui.Box(c.Key("scale")).FillWidth().Margin(top, 0, 0, 0).Role(ui.RoleList).Label(locales.DirectionRounds())
	at := col.LayoutBounds()
	running := a.running(id)
	col.Children(func() {
		var marks []railMark
		var ended turnAt
		lit, under := float32(-1), float32(-1) // the version shown, the round waiting
		litOn := 0                             // the round the light is on
		ui.Column(c).FillWidth().Gap(turnGap).Children(func() {
			final := a.finalized(d)
			for i, n := range notes {
				if n.Round == p.pending && !waiting && p.done != n.Round {
					p.done, p.doneAt = n.Round, c.Now() // the round under way, drawn: its reply comes a step at a time
				}
				t := a.roundTurn(c, id, d, p, n, asked, final && i == len(notes)-1, running, live)
				m := railMark{y: t.head.Y - at.Y + lineH/2, tick: n.Round != shown, ink: t.ink}
				if !m.tick {
					lit, litOn = m.y, n.Round
				}
				if n.Round == p.done {
					ended = t
				}
				marks = append(marks, m)
			}
			p.pending = 0
			if waiting {
				p.pending = next
				// Not laid out yet in the frame it comes, it has no place on the scale until the next.
				if t := a.pendingTurn(c, id, d, p, pending, asked, next); t.head.H > 0 {
					y := t.head.Y - at.Y + lineH/2
					marks = append(marks, railMark{y: y})
					if state, _ := a.standing(d, false); state == stateDrawing {
						lit, litOn = y, next // the light on the round being drawn
					} else {
						under = y
					}
				}
			}
		})
		if at.W == 0 {
			c.Invalidate() // not laid out yet: the light comes where it rests, rather than sliding in from the top
			return
		}
		rail := ui.Box(c.Key("rail")).Absolute().Fill().IgnoreInput(true).AccessHidden(true)
		// The light stays on its way where nothing new is known of where it goes, rather than going out for a frame.
		if to := ui.Local(rail, "litTo", func() litRide { return litRide{round: -1, y: -1} }); lit >= 0 {
			*to = litRide{litOn, lit}
		} else if to.y >= 0 && len(marks) > 0 {
			lit, litOn = to.y, to.round
		}
		// It rides on its round's line as the conversation's layout moves under it, steps opening or a reply coming in;
		// to another round it travels from where it shows, on Carry: what moves is how far it is from its line.
		ride := ui.Local(rail, "ride", func() litRide { return litRide{round: -1} })
		switch {
		case lit < 0:
		case a.keys(c):
			rail.Jump("off", 0)
		case a.still(c):
			lit = a.litFades(c, rail, lit, litOn)
		default:
			if ride.round >= 0 && ride.round != litOn {
				rail.Jump("off", ride.y-lit)
			}
			lit += rail.AnimateTo("off", 0, motion.Carry)
		}
		if lit >= 0 {
			*ride = litRide{litOn, lit}
		}
		// The round just drawn: once its words have come into focus, a light passes from what asked for it to its reply.
		pass := ui.Local(rail, "pass", func() railPass { return railPass{} })
		if p.done != 0 && pass.round != p.done && ended.head.H > 0 && live && c.Now().Sub(p.doneAt) < time.Second {
			*pass = railPass{round: p.done, to: ended.head.Y - at.Y + lineH/2, at: p.doneAt.Add(motion.FollowFor + motion.FadeIn),
				still: a.still(c)}
			pass.from = pass.to - askGap - lineH
			if ended.ask.H > 0 {
				pass.from = ended.ask.Y - at.Y + ended.ask.H/2
			}
		}
		marks, lit, shows, was := slices.Clone(marks), lit, *pass, a.litWas(c, rail)
		if p.caught.After(shows.at) && p.caught.Sub(p.doneAt) < 2*time.Second {
			shows.at = p.caught // the conversation gliding to its end first, one thing at a time
		}
		rail.Draw(func(pt *ui.Painter, r ui.Rect) {
			if was.a <= 0 {
				paintRail(pt, r, railMid, marks, lit, shows)
				return
			}
			// Under less motion, the light fading out where it was as it fades in where it goes.
			paintRail(pt, r, railMid, marks, -1, shows)
			for _, d := range []litDot{was, {lit, 1 - was.a}} {
				pt.Fill(ui.Rect{X: r.X + railMid + 0.5 - 3.5, Y: r.Y + d.y - 3.5, W: 7, H: 7}, theme.Accent.Alpha(d.a), 3.5)
			}
		})
		if under >= 0 {
			a.loading(c, 12).TextColor(theme.Text2).Absolute().Left(railMid + 0.5 - 6).Top(under - 6)
		}
	})
}

// turnAt is where a round on the scale was laid out: its reply, whose first line its dot and the amber light are
// beside, and what the reader asked for it; and its dot's ink.
type turnAt struct {
	head, ask ui.Rect
	ink       ui.Color
}

// roundTurn is a round on the scale, an item of its list, by its number, as the round was while it was drawn
// (pendingTurn), which turns into it where it is: what asked for it, set right (askOf); 12 under it the AI's reply, its
// dot beside its first line: the steps it took on one line (doneSteps); what it said, whole, coming into focus as the
// round ends (FadeIn); the boards it drew anew, by the question they answer; for the round that finalized the
// direction, its colophon; and its foot (replyFoot). Its dot is brighter while the reply is pointed at.
func (a *App) roundTurn(c *ui.Context, id string, d *directions.Direction, p *dirPage, n directions.Note, asked string, final, running, live bool) turnAt {
	var t turnAt
	turn := ui.Column(c.Key(n.Round)).FillWidth().Gap(askGap).Role(ui.RoleListItem)
	a.comeUp(c, turn, 1+n.Round, live)
	turn.Children(func() {
		t.ask = a.askOf(c, id, p, n, n.Round, asked)
		reply := ui.Column(c.Key("reply")).FillWidth().Padding(0, 0, 0, gutter).Gap(partGap)
		t.head = reply.LayoutBounds()
		tick := theme.Faint
		if reply.Hovered() {
			tick = theme.Text2
		}
		t.ink = reply.AnimateColor("tick", tick, a.ease(motion.FadeIn))
		reply.Children(func() {
			if len(n.Steps) > 0 {
				a.doneSteps(c, p, n)
			}
			// What it said, drew and finalized, and its foot, as one: just drawn, unseen where it rests while the steps
			// fold, then coming into focus there (FadeIn), without moving.
			words := ui.Column(c.Key("said")).FillWidth().Gap(partGap)
			if since := c.Now().Sub(p.doneAt) - motion.FollowFor; n.Round == p.done && since < motion.FadeIn {
				k := motion.Ease(clamp32(float32(since) / float32(motion.FadeIn)))
				words.Opacity(k).Blur(2 * (1 - k))
				c.AnimationFrame()
			}
			words.Children(func() {
				if n.Said != "" {
					ui.Text(c.Key("said"), n.Said).FontSize(theme.Body).LineHeight(lineH / theme.Body).TextColor(theme.Text)
				}
				if drawn := a.roundBoards(id, n.Round); len(drawn) > 0 {
					a.drawnList(c, id, d, p, n.Round, drawn, live)
				}
				if final {
					a.sheetColophon(c, id, a.recipe(id))
				}
				a.replyFoot(c, id, n, reply, n.Round != d.Shown && !running && p.ended == nil, live)
			})
		})
	})
	return t
}

// doneSteps are a drawn round's steps at the top of its reply, the steps it was drawn with folded to one line: how many
// there were and how long the round took (8 步 · 用时 0:39), 12px and muted, brighter pointed at, and a chevron; a click
// shows the steps under it, a line each, and hides them again, the reply under it going with the list's height
// (Follow), as it went as the round's steps folded to it.
func (a *App) doneSteps(c *ui.Context, p *dirPage, n directions.Note) {
	open := p.open[n.Round]
	rows := 1
	if open {
		rows += len(n.Steps)
	}
	box, h := a.stepsBox(c, rows)
	// Just drawn, the steps stay as they were while the box folds over them, cut by its foot; the first step's line lets
	// go of its words (FadeOut), then the summary comes in there (FadeIn), the two never at once.
	since := c.Now().Sub(p.doneAt)
	fresh := n.Round == p.done && since < motion.FadeOut+motion.FadeIn
	folding := n.Round == p.done && !open && h > lineH+0.5
	box.Children(func() {
		said := locales.DirectionSteps(len(n.Steps))
		if t := took(n); t != "" {
			said += " · " + t
		}
		b := ui.ButtonBase(c.Key("sum")).Label(said).Height(lineH).AlignSelf(ui.Start).Row().Gap(4).AlignItems(ui.Center).
			FocusRing(false).AccessSelected(open)
		if b.FocusVisible() {
			b.FocusRing(true).FocusRingOffset(2)
		}
		a.give(b, motion.Pressed)
		if folding {
			b.Absolute().Left(0).Top(0)
		}
		if fresh {
			b.Opacity(motion.Ease(clamp32(float32(since-motion.FadeOut) / float32(motion.FadeIn))))
			c.AnimationFrame()
		}
		if b.Clicked() {
			if p.open == nil {
				p.open = map[int]bool{}
			}
			p.open[n.Round] = !open
		}
		ink := theme.Muted
		if b.Hovered() || b.FocusVisible() {
			ink = theme.Text2
		}
		turn := float32(0)
		if open {
			turn = 90
		}
		b.TextColor(b.AnimateColor("ink", ink, a.ease(motion.FadeIn))).Children(func() {
			ui.Text(c, said).FontSize(theme.Label).LineHeight(16.0 / 12).FontFeatures(theme.Numbers).NoWrap()
			chevron := ui.Box(c.Key("chevron")).Size(12, 12).TransformOrigin(0.5, 0.5).Children(func() { plainIcon(c, "forward", 12) })
			if a.kbd || a.still(c) {
				chevron.Rotate(chevron.Jump("turn", turn))
			} else {
				chevron.Rotate(chevron.AnimateTo("turn", turn, motion.Follow))
			}
		})
		if open || folding {
			for i, s := range n.Steps {
				row := a.stepRow(c, s, stepWords(s, n.Round > 1), false, time.Time{})
				if folding && i == 0 {
					row.Opacity(1 - motion.Ease(clamp32(float32(since)/float32(motion.FadeOut))))
				}
			}
		}
		if folding {
			c.AnimationFrame()
		}
	})
}

// stepsBox is a round's steps in its reply, as it is drawn and once drawn, as tall as rows of them: its height follows
// them on Follow, clipping what it holds, as steps come and as they fold to one line; at once under less motion. The
// same box, in the round under way and in its reply, so that it folds where it is.
func (a *App) stepsBox(c *ui.Context, rows int) (ui.Element, float32) {
	box := ui.Column(c.Key("steps")).FillWidth().ClipY()
	want := float32(rows) * lineH
	var h float32
	if a.still(c) {
		h = box.Jump("h", want)
	} else {
		h = box.AnimateTo("h", want, motion.Follow)
	}
	return box.Height(h), h
}

// stepRow is a step of a round in its reply, a line, keyed by the step: done, a check before it and its words in muted;
// the step the round is on (now), the pen at work before it, a light passing through its words and, 6 after them, how
// long the round has taken (began). It comes up from 4 below as it is taken (RiseIn), and fades where it is as its list
// folds.
func (a *App) stepRow(c *ui.Context, s directions.Step, words string, now bool, began time.Time) ui.Element {
	row := ui.Row(c.Key(s)).FillWidth().Height(lineH).Gap(8).AlignItems(ui.Center)
	rise := ui.ElementTransition{Animation: &motion.Carry, Colors: true, Enter: &ui.Motion{Y: 4}, Exit: &ui.Motion{}, ExitDuration: motion.FadeOut}
	if a.still(c) {
		rise = motion.Still(rise)
	}
	return row.Transition(rise).Children(func() {
		a.stepMark(c, !now)
		if !now {
			ui.Text(c, strings.TrimSuffix(words, "…")).FontSize(theme.Body).LineHeight(lineH / theme.Body).TextColor(theme.Muted).
				SingleLine().Ellipsis("…").Shrink(1).MinWidth(0)
			return
		}
		ui.Row(c.Key("now")).Gap(6).AlignItems(ui.Center).Shrink(1).MinWidth(0).Children(func() {
			a.passingLight(c, words, theme.Body)
			a.elapsed(c, began, theme.Body)
		})
	})
}

// stepMark is the mark before a step, 12 across: the pen at work (penMark) while the round is on it; done, a check in
// the words' muted, the pen's dots drawing into it over Flow as the round leaves the step, as copy's dots flow into
// theirs (DESIGN.md 点会走); at once under less motion.
func (a *App) stepMark(c *ui.Context, done bool) {
	box := ui.Box(c.Key("mark")).Size(12, 12).Shrink(0).AccessHidden(true)
	to := float32(0)
	if done {
		to = 1
	}
	var k float32
	if a.still(c) || !done {
		k = box.Jump("done", to)
	} else {
		k = box.AnimateTo("done", 1, ui.Animation{Duration: motion.Flow, Ease: ui.Linear})
	}
	if k <= 0 {
		box.Children(func() { a.penMark(c, 12) })
		return
	}
	dots := flowed(penDots(), k, theme.Muted)
	box.Draw(func(p *ui.Painter, r ui.Rect) { paintDots(p, r, dots, dotLight{}, 0) })
}

// penDots are the pen's stroke laid whole (penMark), its newest dot amber, in its unit box.
func penDots() []inkDot {
	const n = 7
	out := make([]inkDot, n)
	for i := range out {
		f := float64(i) / (n - 1)
		out[i] = inkDot{x: float32(0.14 + 0.72*f), y: float32(0.7 - 0.4*f - 0.12*math.Sin(f*math.Pi)), r: 0.085, a: 1, c: theme.Text2}
	}
	out[n-1].c, out[n-1].acc = theme.Accent, true
	return out
}

// replyFoot is a reply's last line, 12px and muted: when its round was drawn and how long it took, as agents' runs are
// dated (48 分钟前 · 用时 2:31), a round noted without its start its date alone; in a direction drawn with more than one
// model, the model last (· Opus 5.5). A version the board does not show
// (offer) has at the line's end, while its reply is pointed at or the keys reach it, the way to show it on the board,
// named for when it was drawn.
func (a *App) replyFoot(c *ui.Context, id string, n directions.Note, reply ui.Element, offer, live bool) {
	var said []string
	if !n.At.IsZero() {
		said = append(said, ago(n.At))
	}
	if s := took(n); s != "" && len(n.Steps) == 0 { // a round with its steps says it on their line
		said = append(said, s)
	}
	if s := a.drawnWith(a.direction(id))[n.Round]; s != "" { // the direction drawn with more than one model
		said = append(said, s)
	}
	ui.Row(c.Key("foot")).FillWidth().Height(16).Gap(4).AlignItems(ui.Center).Children(func() {
		for i, s := range said {
			if i > 0 {
				ui.Text(c.Key(i), "·").FontSize(theme.Label).LineHeight(16.0 / 12).TextColor(theme.Muted).AccessHidden(true)
			}
			ui.Text(c, s).FontSize(theme.Label).LineHeight(16.0 / 12).FontFeatures(theme.Numbers).TextColor(theme.Muted).NoWrap()
		}
		if !offer {
			return
		}
		ui.Box(c).Grow(1)
		label := locales.DirectionShowVersion()
		if !n.At.IsZero() {
			label = locales.DirectionShowVersionAt(ago(n.At))
		}
		// No longer offered, its version shown, it fades where it is.
		b := ui.ButtonBase(c.Key("show")).Label(label).Radius(4).Shrink(0).FocusRing(false).Transition(a.fades(c))
		if b.FocusVisible() {
			b.FocusRing(true).FocusRingOffset(2)
		}
		a.give(b, 0.97)
		if b.Clicked() && live {
			a.showRound(id, n.Round)
		}
		// Offered once the pointer has rested on the reply (FollowFor), at once to the keys; gone as soon as it leaves.
		show, ink := float32(0), theme.Text2
		rested := ui.Local(b, "rested", func() time.Time { return time.Time{} })
		switch {
		case b.FocusVisible():
			show = 1
		case !reply.Hovered():
			*rested = time.Time{}
		case rested.IsZero():
			*rested = c.Now()
			c.After(motion.FollowFor)
		case c.Now().Sub(*rested) >= motion.FollowFor:
			show = 1
		default:
			c.After(motion.FollowFor - c.Now().Sub(*rested))
		}
		if b.Hovered() || b.FocusVisible() {
			ink = theme.Text
		}
		b.Opacity(b.AnimateTo("show", show, a.ease(motion.FadeIn)))
		b.Children(func() {
			ui.Text(c, locales.DirectionShowVersion()).FontSize(theme.Label).LineHeight(16.0 / 12).NoWrap().
				TextColor(b.AnimateColor("ink", ink, a.ease(motion.FadeIn)))
		})
	})
}

// took is how long round n took to draw, as a stopwatch reads it (用时 1:49); "" for a round noted without its start.
func took(n directions.Note) string {
	if n.Began.IsZero() || n.At.Before(n.Began) {
		return ""
	}
	return locales.DirectionTook(stopwatch(n.At.Sub(n.Began)))
}

// drawnList is what round n of direction d drew anew (PAGES.md 方向 回复): a card for each question its boards answer
// (drawnCard).
func (a *App) drawnList(c *ui.Context, id string, d *directions.Direction, p *dirPage, n int, drawn []directions.Drawn, live bool) {
	ui.Column(c.Key("drawn")).FillWidth().Gap(partGap).Children(func() {
		for i, q := range drawn {
			a.drawnCard(c, id, d, p, n, i, q, live)
		}
	})
}

// cardState is where a card of what a round drew stands, as the board tells it (cardOf): the board chosen in it, ""
// for none; the board's round it is in, "" until Artideck has told; open while the reader can choose in it and hand it
// over; handed once that round was submitted, or is being submitted from the card.
type cardState struct {
	chosen, round string
	open, handed  bool
}

// cardOf is where the card of question q, of round n of direction d, stands: its group's choice on the board, the one
// being made from the card meanwhile (picking); once handed over, what was handed, the board the group recommends where
// the reader chose none. Not yet told by Artideck, the latest round's card is open, those before it are not.
func (a *App) cardOf(d *directions.Direction, p *dirPage, n int, q directions.Drawn) cardState {
	if !q.Choose || q.Group == "" {
		return cardState{}
	}
	ch := a.boardChoices(d.ID)
	g, told := ch.Groups[q.Group]
	if !told {
		return cardState{open: n == d.Rounds}
	}
	submitted := !ch.Rounds[g.Round].Submitted.IsZero()
	s := cardState{round: g.Round, chosen: g.Board, handed: submitted || p.handing != "" && p.handing == g.Round}
	if g.Recommended && !submitted {
		s.chosen = ""
	}
	if pick, ok := p.picking[q.Group]; ok && !submitted {
		s.chosen = pick
	}
	s.open = ch.Rounds[g.Round].Open && !s.handed
	return s
}

// drawnCard is question q of round n's boards as a card of options, as agents offer a choice: a fine edge, 12 in; the
// question, 13px and heavier; 8 under it the boards, a row each, 4 apart (drawnRow). A question the reader chooses in
// on the board has its foot under them (cardFoot). While it is open on the board's latest version, a click on a row,
// or its letter with the focus in the card, chooses it there (pickBoard).
func (a *App) drawnCard(c *ui.Context, id string, d *directions.Direction, p *dirPage, n, key int, q directions.Drawn, live bool) {
	s := a.cardOf(d, p, n, q)
	choose := s.open && s.round != "" && live && p.link != "" && d.Shown == d.Rounds
	card := ui.Column(c.Key(key)).FillWidth().Padding(12).Radius(10).InsetShadow(0, 0, 0, 1, theme.LineSoft).Role(ui.RoleList)
	if q.Choose {
		card.Role(ui.RoleRadioGroup)
	}
	if q.Question != "" {
		card.Label(q.Question)
	}
	card.Children(func() {
		if q.Question != "" {
			ui.Text(c, q.Question).FontSize(theme.Body).FontWeight(600).LineHeight(lineH/theme.Body).TextColor(theme.Text).
				AccessHidden(true).Margin(0, 0, 8, 0)
		}
		ui.Column(c.Key("rows")).FillWidth().Gap(4).Children(func() {
			for j, b := range q.Boards {
				a.drawnRow(c, id, p, q, s, j, b, choose, live)
			}
		})
		if q.Choose && (s.open || s.handed) {
			a.cardFoot(c, id, p, q, s, choose, live)
		}
	})
	if !choose {
		return
	}
	for j, b := range q.Boards {
		if tag, _ := boardTag(b.Title, j); len(tag) == 1 && b.ID != "" {
			card.OnShortcut(0, ui.KeyA+ui.Key(tag[0]-'A'), func() {
				if !c.ShortcutRepeated() { // held, it chooses once
					a.pickBoard(id, p, q.Group, b.ID, true)
				}
			})
		}
	}
}

// drawnRow is board b, the j-th of card q, a row 6 by 10 in: its picture (boardPicture); 10 after it its letter on a tag
// 18 square with a fine edge, 8 after that its name, 13px, and on the one its group recommends, 8 after the name, 推荐 in
// a pill; in a choice, a radio at its end. Pointed at or reached by the keys it is lit, and lights its board on the
// board (p.pointed, lightBoard). Chosen, it lies on a ground of amber with an amber line inside its edge, its tag amber
// and its radio filled; the card no longer open, the other rows are faint. A click chooses it where the card is open,
// and moves the board to it (pickBoard, goToBoard). Its colours change over FadeIn, back over FadeOut.
func (a *App) drawnRow(c *ui.Context, id string, p *dirPage, q directions.Drawn, s cardState, j int, b directions.DrawnBoard, choose, live bool) {
	tag, name := boardTag(b.Title, j)
	on := q.Choose && b.ID != "" && b.ID == s.chosen
	label := locales.DirectionShowBoard(b.Title)
	if q.Choose {
		label = b.Title
		if b.Recommended {
			label = locales.DirectionOptionRecommended(b.Title)
		}
	}
	row := ui.ButtonBase(c.Key(j)).Label(label).FillWidth().Row().Gap(10).AlignItems(ui.Center).Padding(6, 10).Radius(6).
		FocusRing(false).Role(ui.RoleListItem)
	if q.Choose {
		row.Role(ui.RoleRadio).Checked(on)
	}
	if row.FocusVisible() {
		row.FocusRing(true)
	}
	if live && p.rowFocus != "" && p.rowFocus == q.Group+"/"+b.ID {
		row.Focus()
		p.rowFocus = ""
	}
	a.give(row, motion.Pressed)
	lit := row.Hovered() || row.FocusVisible()
	if lit && b.ID != "" {
		p.pointed = b.ID
	}
	if row.Clicked() && live && b.ID != "" {
		if choose {
			a.pickBoard(id, p, q.Group, b.ID, false)
		} else {
			a.goToBoard(b.ID)
		}
	}
	ease := a.ease(motion.FadeIn)
	if !on && !lit {
		ease = a.ease(motion.FadeOut)
	}
	ground, line, fill, edge, ink, weight := ui.Transparent, ui.Transparent, ui.Transparent, theme.Line, theme.Text2, 400
	switch {
	case on:
		ground, line, fill, edge, ink, weight = theme.Accent.Alpha(0.07), theme.Accent, theme.Accent, theme.Accent, theme.OnAccent, 600
	case lit:
		ground, edge = theme.Hover, theme.Muted
	}
	shown := float32(1)
	if q.Choose && !s.open && s.chosen != "" && !on {
		shown = 0.4
	}
	row.Background(row.AnimateColor("ground", ground, ease)).InsetShadow(0, 0, 0, 1.5, row.AnimateColor("line", line, ease)).
		Opacity(row.AnimateTo("shown", shown, ease)).Children(func() {
		a.boardPicture(c, id, b.ID)
		ui.Row(c.Key("words")).Grow(1).Shrink(1).MinWidth(0).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Box(c.Key("tag")).Height(18).MinWidth(18).Padding(0, 4).Radius(6).Shrink(0).Center().
				Background(row.AnimateColor("fill", fill, ease)).InsetShadow(0, 0, 0, 1, row.AnimateColor("edge", edge, ease)).
				Children(func() {
					ui.Text(c, tag).FontSize(theme.Label).LineHeight(16.0 / 12).FontFeatures(theme.Numbers).FontWeight(weight).
						TextColor(row.AnimateColor("ink", ink, ease)).NoWrap()
				})
			ui.Text(c, name).FontSize(theme.Body).FontWeight(500).LineHeight(lineH / theme.Body).TextColor(theme.Text).SingleLine().
				Ellipsis("…").Shrink(1).MinWidth(0)
			if b.Recommended {
				ui.Text(c, locales.DirectionRecommended()).FontSize(theme.Label).LineHeight(16.0/12).TextColor(theme.Text2).NoWrap().Shrink(0).
					Padding(0, 6).Radius(8).InsetShadow(0, 0, 0, 1, theme.Line)
			}
		})
		if !q.Choose {
			return
		}
		// The radio: a ring 1.5 wide, brighter lit; chosen, filled amber round a dot of the amber's ink.
		ring, dot := theme.Faint, ui.Transparent
		switch {
		case on:
			ring, dot = theme.Accent, theme.OnAccent
		case lit:
			ring = theme.Muted
		}
		ui.Box(c.Key("radio")).Size(16, 16).Radius(8).Shrink(0).Center().AccessHidden(true).
			Background(row.AnimateColor("disc", fill, ease)).InsetShadow(0, 0, 0, 1.5, row.AnimateColor("ring", ring, ease)).
			Children(func() { ui.Box(c.Key("dot")).Size(6, 6).Radius(3).Background(row.AnimateColor("dot", dot, ease)) })
	})
}

// boardPicture is board's picture in its row, thumbW × thumbH from its top (boardThumbs), with a fine edge: the surface
// until it is read, then the picture coming in over it (PictureIn), over the one before when it changed.
func (a *App) boardPicture(c *ui.Context, id, board string) {
	th := a.boardThumb(c, id, board)
	ui.Box(c.Key("pic")).Size(thumbW, thumbH).Radius(6).Background(theme.Surface).ClipX().ClipY().Shrink(0).AccessHidden(true).
		Children(func() {
			if th != nil && th.bmp != nil {
				if th.came.IsZero() {
					th.came = c.Now()
				}
				k := clamp32(float32(c.Now().Sub(th.came)) / float32(motion.PictureIn))
				if k < 1 && th.was != nil {
					ui.Image(c.Key("was"), th.was).Fit(ui.Cover).ObjectPosition(0.5, 0).Absolute().Fill()
				} else if k >= 1 {
					th.was = nil
				}
				pic := ui.Image(c.Key("now"), th.bmp).Fit(ui.Cover).ObjectPosition(0.5, 0).Absolute().Fill()
				if k < 1 {
					pic.Opacity(motion.Ease(k))
					c.AnimationFrame()
				}
			}
			ui.Box(c.Key("edge")).Absolute().Fill().Radius(6).IgnoreInput(true).InsetShadow(0, 0, 0, 1, theme.LineSoft)
		})
}

// cardFoot is the foot of card q, a choice on the board, 10 under a rule 10 under its rows: a line 24 tall. While the
// card is open, the keys that choose (按 A、B、C 选), 12px and muted, and at its end the way to hand the choice to the AI,
// a small primary pill, 按 A 接着画, its words changing in place with the choice and its width following them; it cannot
// be pressed with none chosen (选一个方向), nor while a round of the direction is drawn or waits. Handed over, what was
// handed takes their place, 已按 A 接着画, 12px and muted.
func (a *App) cardFoot(c *ui.Context, id string, p *dirPage, q directions.Drawn, s cardState, choose, live bool) {
	ui.Box(c.Key("rule")).FillWidth().Height(1).Margin(10, 0, 10, 0).Background(theme.LineSoft).AccessHidden(true)
	tagOf := func(board string) string {
		for j, b := range q.Boards {
			if b.ID == board {
				tag, _ := boardTag(b.Title, j)
				return tag
			}
		}
		return ""
	}
	ui.Row(c.Key("foot")).FillWidth().Height(24).Gap(8).AlignItems(ui.Center).Children(func() {
		if s.handed {
			said := locales.DirectionSubmitted()
			if tag := tagOf(s.chosen); tag != "" {
				said = locales.DirectionWentOn(tag)
			}
			ui.Text(c.Key("went"), said).FontSize(theme.Label).LineHeight(16.0 / 12).TextColor(theme.Muted).NoWrap().
				Transition(a.fades(c))
			return
		}
		var keys []string
		for j, b := range q.Boards {
			if tag, _ := boardTag(b.Title, j); len(tag) == 1 && b.ID != "" {
				keys = append(keys, tag)
			}
		}
		if len(keys) > 0 {
			ui.Text(c.Key("keys"), locales.DirectionChooseKeys(strings.Join(keys, locales.CommonListSeparator()))).
				FontSize(theme.Label).LineHeight(16.0 / 12).TextColor(theme.Muted).SingleLine().Ellipsis("…").Shrink(1).MinWidth(0).
				Transition(a.fades(c))
		}
		ui.Box(c).Grow(1)
		tag := tagOf(s.chosen)
		label := locales.DirectionChooseOne()
		if tag != "" {
			label = locales.DirectionGoOn(tag)
		}
		ready := choose && tag != "" && !a.running(id)
		b := a.button(c, label, btnOpt{kind: primary, small: true, key: "go", disabled: !ready, words: func(ink ui.Color, weight int) {
			ui.Text(c.Key(label), label).TextColor(ink).FontWeight(weight).NoWrap().Transition(a.swapWords(c))
		}}).
			Transition(a.tr(c, ui.ElementTransition{Animation: &motion.Follow, Size: true, Colors: true, Exit: &ui.Motion{},
				ExitDuration: motion.FadeOut, ExitEase: motion.Ease}))
		if b.Clicked() && ready && live {
			if b.FocusVisible() {
				p.rowFocus = q.Group + "/" + s.chosen // the pill goes: the focus to what it handed over
			}
			a.handOver(id, s.round)
		}
	})
}

// pickBoard chooses board in group on direction id's board from a card of what a round drew (chooseBoard), unless it
// is chosen, and moves the board to it; from the keys, the focus comes to its row.
func (a *App) pickBoard(id string, p *dirPage, group, board string, keys bool) {
	cur, picking := p.picking[group]
	if g := a.boardChoices(id).Groups[group]; !picking && !g.Recommended {
		cur = g.Board
	}
	if cur != board {
		a.chooseBoard(id, group, board)
	}
	if keys {
		p.rowFocus = group + "/" + board
	}
	a.goToBoard(board)
}

// boardTag splits a board's title into the letter it goes by on the board and its name, as rounds title them
// ("A · 纸本杂志", or "A 安静墨色" where the letter is the board's own by its place, so that an English name opening with
// "A", as "A quiet room", keeps it); a title without one goes by its place in its group, A for the first.
func boardTag(title string, at int) (tag, name string) {
	own := string(rune('A' + at%26))
	if m := tagged.FindStringSubmatch(title); m != nil {
		return m[1], m[2]
	}
	if m := spaced.FindStringSubmatch(title); m != nil && m[1] == own && (m[2][0] < 'a' || m[2][0] > 'z') {
		return m[1], m[2]
	}
	return own, title
}

var (
	tagged = regexp.MustCompile(`^\s*([A-Z][0-9]{0,2})\s*[·.:：、|-]\s*(.+)$`)
	spaced = regexp.MustCompile(`^\s*([A-Z])\s+(\S.*)$`)
)

// sheetColophon is finalized direction id's colophon on its sheet, r its recipe, small as the reply's words are: its
// colours (sheetPalette); its typefaces a line each, the name and a sample set in the face itself at 15px; the code
// other projects call it by, 12px, a click copying it.
func (a *App) sheetColophon(c *ui.Context, id string, r dirRecipe) {
	ui.Column(c.Key("colophon")).FillWidth().Gap(partGap).Children(func() {
		if len(r.colours) > 0 {
			colophonRow(c, locales.WorkPalette(), func() { a.sheetPalette(c, r.colours) })
		}
		if len(r.fonts) > 0 {
			colophonRow(c, locales.WorkFactTypefaces(), func() { a.sheetFaces(c, r.fonts) })
		}
		colophonRow(c, locales.DirectionsCode(), func() { a.dirCode(c, id) })
	})
}

// sheetPalette is a finalized direction's colours on its sheet: a row of them, swatch across, and after them the value of
// the one pointed at or reached by the keys, 12px, said there rather than on a tip over what is under the row; a click, or
// Enter or Space, copies it and says so in its place for a while, as a work's colours do.
func (a *App) sheetPalette(c *ui.Context, cols []workColour) {
	row := ui.Row(c.Key("palette")).FillWidth().Height(swatch).Gap(12).AlignItems(ui.Center)
	lit := ui.Local(row, "lit", func() int { return -1 })
	type copyAt struct {
		i  int
		at time.Time
	}
	copied := ui.Local(row, "copied", func() copyAt { return copyAt{i: -1} })
	held := -1
	if left := motion.Copied - c.Now().Sub(copied.at); copied.i >= 0 && left > 0 {
		held = copied.i
		c.After(left)
	}
	next := -1
	row.Children(func() {
		ui.Row(c.Key("chips")).Gap(4).Shrink(0).Children(func() {
			for i, col := range cols {
				b := ui.ButtonBase(c.Key(i)).Label(locales.WorkCopyColor(col.hex)).Size(swatch, swatch).Radius(4).Background(col.c).
					FocusRing(false).Cursor(ui.CursorPointer)
				if edge, ok := swatchEdge(col.c); ok {
					b.InsetShadow(0, 0, 0, 1, edge)
				}
				if b.FocusVisible() {
					b.FocusRing(true).FocusRingOffset(2)
				}
				if b.Hovered() || b.FocusVisible() {
					next = i
				}
				if b.Clicked() {
					c.Services().WriteClipboard(col.hex)
					*copied = copyAt{i, c.Now()}
				}
			}
		})
		say := *lit
		if held >= 0 {
			say = held
		}
		if say < 0 || say >= len(cols) {
			return
		}
		value := ui.Text(c, cols[say].hex).Font(theme.Mono)
		if held == say {
			value = ui.Text(c, locales.CommonCopied())
		}
		value.FontSize(theme.Label).LineHeight(16.0 / 12).TextColor(theme.Text).NoWrap().AccessHidden(true)
	})
	if next != *lit {
		*lit = next
		c.AnimationFrame()
	}
}

// sheetFaces are a finalized direction's typefaces on its sheet, a line each: a face the app has, its name and a sample
// set in it at 15px, coming in out of a blur if it came late; a face it has not, its name alone, quieter, in the app's
// face, so that only what is shown in its own face looks it.
func (a *App) sheetFaces(c *ui.Context, names []string) {
	ui.Column(c.Key("faces")).FillWidth().Gap(4).Children(func() {
		for _, name := range names {
			f := a.faceOf(name)
			if f.family == "" {
				ui.Text(c.Key(name), name).FontSize(theme.Item).LineHeight(22.0 / 15).TextColor(theme.Text2).SingleLine().Ellipsis("…")
				continue
			}
			face := ui.Row(c.Key(name)).AlignItems(ui.Baseline).Gap(8).Font(f.family).FontSize(theme.Item).LineHeight(22.0 / 15).
				Label(name).Children(func() {
				ui.Text(c, name).TextColor(theme.Text).NoWrap().AccessHidden(true)
				ui.Text(c, faceSample).TextColor(theme.Text2).NoWrap().AccessHidden(true)
			})
			if !f.at.IsZero() && !a.still(c) {
				if k := float32(c.Now().Sub(f.at)) / float32(motion.PictureIn); k < 1 {
					e := motion.Ease(max(0, k))
					face.Opacity(e).Blur(4 * (1 - e))
					c.AnimationFrame()
				}
			}
		}
	})
}

// pendingNote is the note direction id's round under way or waiting will have: what asked for it, the reader's words or
// what else; false when none is.
func (a *App) pendingNote(id string) (directions.Note, bool) {
	j, ok := dirJob{}, false
	if r := a.dirs.run; r != nil && r.job.id == id {
		j, ok = r.job, true
	}
	for _, q := range a.dirs.queue {
		if !ok && q.id == id {
			j, ok = q, true
		}
	}
	if !ok {
		return directions.Note{}, false
	}
	return directions.Note{Kind: noteKind(j), Words: j.words}, true
}

// pendingTurn is the round under way on the scale, an item of its list by the number it will have (round), which
// turns into its reply where it is (roundTurn): what asked for it, set right (askOf); 12 under it, being drawn, the
// steps it went through, a line each, each coming up as it is taken, a check before the done and the pen before the
// one it is on, last, a light passing through its words and how long the round has taken (stepRow), the list growing
// to hold them (Follow); waiting its turn, that it waits.
func (a *App) pendingTurn(c *ui.Context, id string, d *directions.Direction, p *dirPage, n directions.Note, asked string, round int) turnAt {
	state, _ := a.standing(d, false)
	var t turnAt
	ui.Column(c.Key(round)).FillWidth().Gap(askGap).Role(ui.RoleListItem).Children(func() {
		t.ask = a.askOf(c, id, p, n, round, asked)
		reply := ui.Column(c.Key("reply")).FillWidth().Padding(0, 0, 0, gutter).Gap(partGap).Role(ui.RoleStatus)
		t.head = reply.LayoutBounds()
		a.landedOn(c, reply, p)
		reply.Children(func() {
			if state != stateDrawing {
				ui.Text(c.Key("queued"), locales.DirectionQueued()).FontSize(theme.Body).LineHeight(lineH / theme.Body).TextColor(theme.Muted)
				return
			}
			steps := p.steps
			if len(steps) == 0 {
				steps = []directions.Step{{Do: directions.Thinking}}
			}
			box, _ := a.stepsBox(c, len(steps))
			box.Children(func() {
				for i, s := range steps {
					a.stepRow(c, s, stepWords(s, round > 1), i == len(steps)-1, a.dirs.run.began)
				}
			})
		})
	})
	return t
}

// versionTip is what the folded sheet's tick for round n says pointed at: what the reader wrote for it, or, for a round
// they did not ask in words, when it was drawn; one line.
func versionTip(n directions.Note) string {
	if n.Kind == "" && strings.TrimSpace(n.Words) != "" {
		return strings.Join(strings.Fields(n.Words), " ")
	}
	if n.At.IsZero() {
		return ""
	}
	return ago(n.At)
}

// clipLine is s cut to what one line w wide holds at size in the interface's face, an ellipsis at its end where it is
// cut.
func clipLine(c *ui.Context, s string, size, w float32) string {
	fits := func(t string) bool { tw, _ := c.MeasureText(0, ui.Span{Text: t, Size: size}); return tw <= w }
	if fits(s) {
		return s
	}
	rs := []rune(s)
	lo, hi := 0, len(rs)
	for lo < hi {
		mid := (lo + hi + 1) / 2
		if fits(string(rs[:mid]) + "…") {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	return strings.TrimRight(string(rs[:lo]), " ") + "…"
}

// spine is the sheet folded to its scale: the way to unfold it where the open sheet has the way to fold it, then the
// hairline with a tick a version, the amber light on the version the board shows and, for a round under way, the pen at
// work while it is drawn, the loading mark while it waits its turn; a tick chosen puts its version back on the board,
// and pointed at says, on one line, what the reader asked for it. Past the room the ticks scroll, fading at an edge with
// more past it as the conversation does, the newest in view as the spine shows and as a round comes.
func (a *App) spine(c *ui.Context, id string, d *directions.Direction, live bool) {
	ui.Column(c.Key("spine")).Width(spineW).Shrink(1).MinHeight(0).Padding(talkTop, 0, sheetIn, 0).AlignItems(ui.Center).Children(func() {
		running := a.running(id)
		n := len(d.Notes)
		if n == 0 && !running {
			return
		}
		sc := ui.Scroll(c.Key("rounds")).FillWidth().Shrink(1).MinHeight(0).Scrollbars(false)
		st := ui.Local(sc, "scroll", func() ui.ScrollState { return ui.ScrollState{} })
		ticks := n
		if running {
			ticks++ // the pen or the loading mark
		}
		if seen := ui.Local(sc, "ticks", func() int { return -1 }); *seen != ticks {
			*seen, st.Y = ticks, math.MaxFloat32 // the end
		}
		fadeEdges(sc.TrackScroll(st), *st)
		sc.Children(func() {
			ui.Box(c.Key("scale")).FillWidth().Children(func() {
				var marks []railMark
				lit := float32(-1)
				ui.Column(c).FillWidth().AlignItems(ui.Center).Role(ui.RoleList).Label(locales.DirectionRounds()).Children(func() {
					for i, note := range d.Notes {
						shown := note.Round == d.Shown
						label := locales.DirectionShowVersion()
						if !note.At.IsZero() {
							label = locales.DirectionShowVersionAt(ago(note.At))
						}
						t := ui.ButtonBase(c.Key(note.Round)).Label(label).Size(spineW, 20).FocusRing(false).AccessSelected(shown)
						if t.FocusVisible() {
							t.FocusRing(true)
						}
						if t.Clicked() && live && !shown && !running {
							a.showRound(id, note.Round)
						}
						if tip := versionTip(note); tip != "" {
							a.tip(c, t, clipLine(c, tip, theme.Label, 240), true)
						}
						tick := theme.Faint
						if t.Hovered() {
							tick = theme.Text2
						}
						y := float32(i*20 + 10)
						if shown {
							lit = y
						}
						marks = append(marks, railMark{y: y, tick: !shown, ink: t.AnimateColor("tick", tick, a.ease(motion.FadeIn))})
					}
					switch {
					case a.dirs.run != nil && a.dirs.run.job.id == id:
						a.penMark(c, 14).Margin(4, 0, 0, 0) // the hairline ending in its middle dot
					case running:
						a.loading(c, 12).TextColor(theme.Text2).Margin(2, 0, 0, 0)
					}
				})
				if running {
					marks = append(marks, railMark{y: float32(n*20 + 10)})
				}
				ui.Box(c.Key("rail")).Absolute().Fill().IgnoreInput(true).AccessHidden(true).
					Draw(func(pt *ui.Painter, r ui.Rect) { paintRail(pt, r, spineW/2, marks, lit, railPass{}) })
			})
		})
	})
}
