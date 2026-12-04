package reader

import (
	"math"
	"strconv"
	"strings"

	"trie/internal/motion"
	"trie/internal/theme"

	"github.com/egoist/mygo/ui"
)

// The body's selection, as the reader lays it under the words (DESIGN.md 正文里的选字). MyGo's own highlight draws in
// no colour; the reader draws one shape instead, as a text view fills its selection: from where it starts to the
// column's right edge on its first line, the column's width over the lines between and the room between blocks, and
// from the column's left edge to where it ends on its last line, its corners rounded as a control's. Pictures, films,
// code cards and what the app inserts cut across it: they are not words it copies, and code marks its own selection
// in its card. It fades in as it comes and out as it goes, follows a drag at once, glides to what a click makes of
// it (a word spreading to its paragraph, a shift-click), and stands at once where the keys put it. While the window,
// or the body, has not the keys, it is grey.
//
// A press on a link starts a selection as a press on any other word does: the links let the pointer through while its
// button is down (selState.down). A click, the pointer let go where it went down, follows the link under it.

// selRadius rounds the selection's corners: a control's.
const selRadius = 6

// clickSlop is how far the pointer may move between going down and letting go for a click.
const clickSlop = 4

// selEdge is where a selection starts or ends, in the body's axes: the x between two characters, and the top and
// bottom of their line.
type selEdge struct{ x, top, bottom float32 }

// selBand is a band of the selection: from x0 to x1, top to bottom, in the body's axes.
type selBand struct{ x0, x1, top, bottom float32 }

// selShape is a selection as its bands go: its first line (first), and its last (lastX, lastTop, lastBottom), from
// the column's left edge; the column's width between them. A selection on one line has a last line of no height
// under its first.
type selShape struct {
	first                      selBand
	lastX, lastTop, lastBottom float32
}

// selValues are the shape's numbers, as they glide one by one.
func (s selShape) values() [7]float32 {
	return [7]float32{s.first.x0, s.first.x1, s.first.top, s.first.bottom, s.lastX, s.lastTop, s.lastBottom}
}

func shapeOf(v [7]float32) selShape {
	return selShape{first: selBand{v[0], v[1], v[2], v[3]}, lastX: v[4], lastTop: v[5], lastBottom: v[6]}
}

// selState is the selection between builds.
type selState struct {
	shape   selShape // where it was measured last, kept as it fades out
	shown   selShape // as painted
	k       float32  // how far it shows, 0 to 1
	away    bool     // grey: the window or the body has not the keys
	key     string   // the stretch it was measured from, to tell a new selection from the same one moved
	gen     int      // the body's generation it was measured in
	spread  bool     // the last press spreads it: a double or triple click, or a shift-click
	gliding bool     // its sides are on their way to what a click made of it
	// The blocks it does not cover: top and bottom, in the body's axes, as the frame before laid them out; and the
	// same as this build finds them, in the window's.
	cuts, found [][2]float32
	ranges      map[uint64][2]int // each paragraph's selected stretch, in UTF-16
	// The pointer's primary button: just gone down on the body, until a build follows (the links let that press
	// through to the words); held there; where it went down in the body's box; and the click it made when it let go
	// there, until a build follows the link under it.
	down, held bool
	downAt     ui.Point
	click      *ui.Point
	// The link the button went down on, which a click must let go on to follow it; and that link lit while the press
	// stays a click, none once the press selects.
	downLink, pressLink linkRef
}

// linkRef is a link of the body: its href, its paragraph's block and where it starts in the paragraph
// (linkSpan.start), which tell it from another link to the same page. The block, unlike the paragraph's element, stays
// the same as the frames around it change (a selection going as a click lets go).
type linkRef struct {
	href  string
	para  *block
	start int
}

// selKey is a key of the selection's sides; selAlpha of how far it shows.
type selKey int

const selAlpha selKey = -1

// measureSelection is where the selection the last frame held starts and ends, and a key of the stretch; ok is false
// for none.
func (r *Reader) measureSelection() (s selShape, key string, ok bool) {
	// Its first and last parts with words the body copies (a callout's label is none), measured where they start
	// and end.
	words := func(part ui.SelectedText) bool { return part.Start < part.End && r.paras[part.ID] != nil }
	first, last := -1, -1
	for i, part := range r.selected {
		if words(part) {
			first = i
			break
		}
	}
	for i := len(r.selected) - 1; i >= first && first >= 0; i-- {
		if words(r.selected[i]) {
			last = i
			break
		}
	}
	if first < 0 {
		return selShape{}, "", false
	}
	a, b := r.selected[first], r.selected[last]
	from, ok1 := r.edge(a, true)
	to, ok2 := r.edge(b, false)
	if !ok1 || !ok2 {
		return selShape{}, "", false
	}
	key = strconv.FormatUint(a.ID, 36) + ":" + strconv.Itoa(a.Start) + "-" + strconv.FormatUint(b.ID, 36) + ":" + strconv.Itoa(b.End)
	w := r.body.W
	if to.top-from.top < 1 {
		// On one line: from where it starts to where it ends, and a last line of no height under it.
		s = selShape{first: selBand{from.x, max(from.x, to.x), from.top, max(from.bottom, to.bottom)}, lastX: to.x,
			lastTop: max(from.bottom, to.bottom), lastBottom: max(from.bottom, to.bottom)}
	} else {
		s = selShape{first: selBand{from.x, w, from.top, min(from.bottom, to.top)}, lastX: to.x, lastTop: to.top, lastBottom: to.bottom}
	}
	return s, key, true
}

// edge is where part of the selection starts (start) or ends, in the body's axes.
func (r *Reader) edge(part ui.SelectedText, start bool) (selEdge, bool) {
	p := r.paras[part.ID]
	box := p.box
	box.X, box.Y = box.X-r.body.X, box.Y-r.body.Y
	l := p.layout()
	if l == nil {
		// Code, whose card cuts the selection: from its top, or to its bottom.
		if start {
			return selEdge{0, box.Y, box.Y}, true
		}
		y := box.Y + box.H
		return selEdge{r.body.W, y, y}, true
	}
	at, aff := part.End, ui.TextUpstream
	if start {
		at, aff = part.Start, ui.TextDownstream
	}
	i := utf16At(part.Text, at)
	lines := l.Lines()
	if len(lines) == 0 {
		return selEdge{}, false
	}
	// A start at a soft break is on the next line, an end at one on the line before.
	ln := lines[len(lines)-1]
	for _, x := range lines {
		if start && i < x.End || !start && i <= x.End {
			ln = x
			break
		}
	}
	c := l.CaretAt(ui.TextCaretPosition{Index: i, Affinity: aff})
	return selEdge{box.X + c.X, box.Y + ln.Rect.Y, box.Y + ln.Rect.Y + ln.Rect.H}, true
}

// utf16At is the UTF-16 offset of the rune at runes in s.
func utf16At(s string, runes int) int {
	n, i := 0, 0
	for _, c := range s {
		if i == runes {
			break
		}
		n++
		if c >= 0x10000 {
			n++
		}
		i++
	}
	return n
}

// layout is the paragraph's text laid out as the body lays it out, at its width; nil for code.
func (p *para) layout() *ui.TextLayout {
	if p.segs == nil || p.box.W <= 0 {
		return nil
	}
	if m := p.b.marker; m != nil && m.w == p.box.W && m.size == p.font.Size {
		return m.layout
	}
	return p.b.markerLayout(p.box.W, p.font.Size, spans(p.segs, p.font.Size), p.font, p.shape)
}

// trackSelection measures the selection this build saw and sets how it is painted, on host's animated values: at
// once from the keys, under less motion, while the text is laid out anew and as a drag makes it; gliding to what a
// click made of it; fading in as it comes and out as it goes.
func (r *Reader) trackSelection(c *ui.Context, host ui.Element) {
	st := &r.sel
	s, key, ok := r.measureSelection()
	// The blocks the selection does not cover, as this build found them, in the body's axes, with the room around them
	// up to the words above and below: only while one shows.
	st.cuts = st.cuts[:0]
	if !ok && st.k < 0.004 {
		st.found = st.found[:0]
	}
	for _, f := range st.found {
		top, bottom := f[0]-r.body.Y, f[1]-r.body.Y
		above, below := float32(math.Inf(-1)), float32(math.Inf(1))
		for _, p := range r.paras {
			if p.segs == nil {
				continue // code: a card, not words in the column
			}
			if y := p.box.Y + p.box.H - r.body.Y; y <= top+0.5 && y > above {
				above = y
			}
			if y := p.box.Y - r.body.Y; y >= bottom-0.5 && y < below {
				below = y
			}
		}
		if !math.IsInf(float64(above), 0) {
			top = above
		}
		if !math.IsInf(float64(below), 0) {
			bottom = below
		}
		st.cuts = append(st.cuts, [2]float32{top, bottom})
	}
	st.found = st.found[:0]
	// The stretches the links' light gives way under; a selection going keeps them as it fades, so that the light
	// comes back as it goes.
	if ok || st.k < 0.01 {
		clear(st.ranges)
	}
	if ok {
		if st.ranges == nil {
			st.ranges = map[uint64][2]int{}
		}
		for _, part := range r.selected {
			if part.Start < part.End {
				st.ranges[part.ID] = [2]int{utf16At(part.Text, part.Start), utf16At(part.Text, part.End)}
			}
		}
	}
	at := r.Instant || c.Preferences().ReduceMotion || r.Settling() || r.flow.on || r.gen != st.gen
	st.gen = r.gen
	moved := key != st.key
	st.key = key
	// The press that went down has found what it presses: the links take the pointer again.
	st.down = false
	if ok {
		st.pressLink = linkRef{} // a press that selects is no click
	}
	// What a double or triple click or a shift-click makes of it spreads from what it was; the next change, a
	// drag's, follows the pointer.
	spread := moved && st.spread
	if moved {
		st.spread = false
	}
	st.away = !c.WindowActive() || !r.bodyKeys
	k := st.k
	switch {
	case !ok:
		// It fades where it was; at once where the words moved under it.
		st.gliding = false
		if at {
			k = host.Jump(selAlpha, 0)
		} else {
			k = host.AnimateTo(selAlpha, 0, ui.Animation{Duration: motion.FadeOut, Ease: motion.Ease})
		}
	case k < 0.01 || at || moved && !spread || !moved && !st.gliding:
		// Coming, dragged, from the keys, or the words moving under it: where it is now.
		st.shape, st.shown, st.gliding = s, s, false
		for i, v := range s.values() {
			host.Jump(selKey(i), v)
		}
		if at {
			k = host.Jump(selAlpha, 1)
		} else {
			k = host.AnimateTo(selAlpha, 1, ui.Animation{Duration: motion.FadeIn, Ease: motion.Ease})
		}
	default:
		// A click made it anew: its sides glide from where they were.
		st.shape = s
		var v [7]float32
		st.gliding = false
		for i, t := range s.values() {
			v[i] = host.AnimateTo(selKey(i), t, motion.Follow)
			st.gliding = st.gliding || abs(v[i]-t) > 0.25
		}
		st.shown = shapeOf(v)
		k = host.AnimateTo(selAlpha, 1, ui.Animation{Duration: motion.FadeIn, Ease: motion.Ease})
	}
	st.k = k
}

// bands are the shape's bands, cut where the blocks that are not words lie, across a column w wide.
func (s selShape) bands(w float32, cuts [][2]float32) []selBand {
	var out []selBand
	add := func(b selBand) {
		if b.bottom-b.top < 0.5 || b.x1-b.x0 < 0.5 {
			return
		}
		pieces := []selBand{b}
		for _, cut := range cuts {
			var next []selBand
			for _, p := range pieces {
				if cut[1] <= p.top || cut[0] >= p.bottom {
					next = append(next, p)
					continue
				}
				if cut[0] > p.top {
					next = append(next, selBand{p.x0, p.x1, p.top, cut[0]})
				}
				if cut[1] < p.bottom {
					next = append(next, selBand{p.x0, p.x1, cut[1], p.bottom})
				}
			}
			pieces = next
		}
		for _, p := range pieces {
			if p.bottom-p.top >= 0.5 {
				out = append(out, p)
			}
		}
	}
	add(s.first)
	add(selBand{0, w, s.first.bottom, s.lastTop})
	add(selBand{0, s.lastX, s.lastTop, s.lastBottom})
	return out
}

// paintSelection paints the selection under the body's words (its Draw), box being the body's.
func (r *Reader) paintSelection(p *ui.Painter, box ui.Rect) {
	st := &r.sel
	if st.k < 0.004 {
		return
	}
	color := theme.TextSelection
	if st.away {
		color = theme.TextSelectionAway
	}
	color = color.Alpha(st.k)
	for _, stack := range stacks(st.shown.bands(box.W, st.cuts)) {
		p.FillPath(rounded(stack, box.X, box.Y, selRadius), color)
	}
}

// stacks are the bands in groups that touch, one shape each: a band joins the one above when it starts where that
// ends and they share some width.
func stacks(bands []selBand) [][]selBand {
	var out [][]selBand
	for _, b := range bands {
		if n := len(out); n > 0 {
			last := out[n-1][len(out[n-1])-1]
			if math.Abs(float64(b.top-last.bottom)) < 0.5 && b.x0 < last.x1 && b.x1 > last.x0 {
				out[n-1] = append(out[n-1], b)
				continue
			}
		}
		out = append(out, []selBand{b})
	}
	return out
}

// rounded is the outline of bands stacked one under another, moved by (dx, dy), its corners rounded by radius at
// most: those that stand out and those that step in.
func rounded(bands []selBand, dx, dy, radius float32) *ui.Path {
	var pts [][2]float32
	add := func(x, y float32) {
		x, y = x+dx, y+dy
		if n := len(pts); n > 0 && math.Abs(float64(pts[n-1][0]-x)) < 0.01 && math.Abs(float64(pts[n-1][1]-y)) < 0.01 {
			return
		}
		pts = append(pts, [2]float32{x, y})
	}
	add(bands[0].x0, bands[0].top)
	for _, b := range bands {
		add(b.x1, b.top)
		add(b.x1, b.bottom)
	}
	for i := len(bands) - 1; i >= 0; i-- {
		add(bands[i].x0, bands[i].bottom)
		add(bands[i].x0, bands[i].top)
	}
	if n := len(pts); n > 1 && math.Abs(float64(pts[n-1][0]-pts[0][0])) < 0.01 && math.Abs(float64(pts[n-1][1]-pts[0][1])) < 0.01 {
		pts = pts[:n-1]
	}
	// Points on a straight run are no corners.
	var corners [][2]float32
	for i, v := range pts {
		a, b := pts[(i+len(pts)-1)%len(pts)], pts[(i+1)%len(pts)]
		if (a[0]-v[0])*(b[1]-v[1])-(a[1]-v[1])*(b[0]-v[0]) != 0 {
			corners = append(corners, v)
		}
	}
	path := &ui.Path{}
	n := len(corners)
	if n < 3 {
		return path
	}
	// A quarter circle as a cubic: its handles 0.5523 of the radius long.
	const kappa = 0.5523
	for i, v := range corners {
		a, b := corners[(i+n-1)%n], corners[(i+1)%n]
		da, db := dist(a, v), dist(b, v)
		rad := min(radius, da/2, db/2)
		p0 := [2]float32{v[0] + (a[0]-v[0])/da*rad, v[1] + (a[1]-v[1])/da*rad}
		p1 := [2]float32{v[0] + (b[0]-v[0])/db*rad, v[1] + (b[1]-v[1])/db*rad}
		if i == 0 {
			path.MoveTo(p0[0], p0[1])
		} else {
			path.LineTo(p0[0], p0[1])
		}
		path.CubeTo(p0[0]+(v[0]-p0[0])*kappa, p0[1]+(v[1]-p0[1])*kappa, p1[0]+(v[0]-p1[0])*kappa, p1[1]+(v[1]-p1[1])*kappa, p1[0], p1[1])
	}
	return path.Close()
}

func dist(a, b [2]float32) float32 {
	return float32(math.Hypot(float64(a[0]-b[0]), float64(a[1]-b[1])))
}

// cutAt notes a block that is not words, laid out at box in the window: the selection does not cover it.
func (r *Reader) cutAt(box ui.Rect) {
	if box.H > 0 {
		r.sel.found = append(r.sel.found, [2]float32{box.Y, box.Y + box.H})
	}
}

// observe watches the pointer's primary button on the body: down, the links let it through to the words, so that a
// press on one starts a selection; let go where it went down, it is a click, which the next build follows.
func (r *Reader) observe(ev ui.InputEvent) {
	st := &r.sel
	if ev.Button != 0 {
		return
	}
	switch ev.Kind {
	case ui.InputPointerDown:
		st.down, st.held, st.downAt, st.click = true, true, ui.Point{X: ev.X, Y: ev.Y}, nil
		st.spread = ev.Clicks > 1 || ev.Mods&ui.Shift != 0
		st.downLink, st.pressLink = linkRef{}, linkRef{}
		if l := r.linkAt(st.downAt); l.href != "" && !st.spread {
			st.downLink, st.pressLink = l, l
		}
	case ui.InputPointerUp:
		if st.held && !ev.Canceled && ev.Clicks <= 1 && ev.Mods&ui.Shift == 0 &&
			abs(ev.X-st.downAt.X) <= clickSlop && abs(ev.Y-st.downAt.Y) <= clickSlop {
			st.click = &ui.Point{X: ev.X, Y: ev.Y}
		}
		st.down, st.held = false, false
	}
}

func abs(x float32) float32 { return max(x, -x) }

// followClick follows the link a click let go on, if it went down on that link too.
func (r *Reader) followClick(c *ui.Context) {
	st := &r.sel
	at := st.click
	st.click = nil
	if at == nil {
		return
	}
	if l := r.linkAt(*at); l.href != "" && l == st.downLink {
		r.follow(c, l.href)
	}
}

// linkAt is the link at pt, in the body's box, as the frame before laid it out; none (an empty href) for none.
func (r *Reader) linkAt(pt ui.Point) linkRef {
	for _, p := range r.paras {
		box := p.box
		box.X, box.Y = box.X-r.body.X, box.Y-r.body.Y
		if p.segs == nil || !hasLink(p.segs) || !box.Contains(pt.X, pt.Y) {
			continue
		}
		l := p.layout()
		if l == nil {
			continue
		}
		local := ui.Point{X: pt.X - box.X, Y: pt.Y - box.Y}
		for _, s := range linkSpans(p.segs) {
			for _, q := range l.SelectionRects(ui.TextInputRange{Start: s.start, End: s.end}) {
				if q.Contains(local.X, local.Y) {
					return linkRef{s.href, p.b, s.start}
				}
			}
		}
	}
	return linkRef{}
}

// follow opens href: an anchor of the body by jumping to it, else as the app does (OnLink), else in the browser.
func (r *Reader) follow(c *ui.Context, href string) {
	switch {
	case strings.HasPrefix(href, "#"):
		r.jump = href[1:]
		if s, err := urlUnescape(r.jump); err == nil {
			r.jump = s
		}
	case r.OnLink != nil:
		r.OnLink(href)
	default:
		c.Services().OpenURL(href)
	}
}

// selectedIn is paragraph id's selected stretch, in UTF-16, and how far the selection shows; false for none.
func (r *Reader) selectedIn(id uint64) ([2]int, float32, bool) {
	s, ok := r.sel.ranges[id]
	return s, r.sel.k, ok && r.sel.k > 0.004
}
