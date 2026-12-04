package app

import (
	"math"
	"slices"
	"sync"

	"trie/internal/motion"
)

// ── directions (方向 with nothing yet): a pen plotter at work, seen from above
// at the doors' 2:1 slope. A sheet lies on its bed, its edge lighter than the
// bed, a plate pressing each corner, a faint grain on it and a browser's
// window printed on it; a gantry rides two round rails along the bed, its
// shadow on the sheet under it, and the carriage on its beam holds a pen
// standing down to the sheet, the pen's tip the one amber part. In the window
// it draws a page as a printer does, line by line from its foot up, each pass
// of the pen drawing all that lies on its line: in the left column the
// button, the text and the headline, in the right a halftone picture (light
// across from a corner, planes of four tones, or a lit arch, one each round),
// then the top bar's rule and its menu, and last the mark. So the gantry goes
// the sheet's length once, a line at a time, ahead of what it has drawn. All
// of the page waits as faint guides; each pass sets off, goes at an even pace
// and comes to rest, the pen down on the runs and lifting over the gaps, and
// the guides it passes take the ink, which glows a moment and settles. Between
// lines the pen lifts, its shadow showing under it, and the gantry and the
// carriage each take their own time over the move, the gantry first. The page
// drawn, the plotter goes home on the travel spring, shows the page a while,
// lets it pale back into its guides in the order it was drawn, and draws the
// next. The farther a dot, the smaller and dimmer. Still, the page whole, the
// plotter home and its pen lifted.

// The world, in its own units: x runs down to the right along the gantry's
// beam, y down to the left along the rails, z up from the bed's top.
const (
	plotBedW, plotBedD, plotBedT  = 68.0, 52.0, 4.5 // the bed
	plotRailX, plotRailZ          = 2.4, 1.6        // the rails: in from the bed's sides, and up
	plotSheetX, plotSheetY        = 5.0, 7.5        // the sheet's far corner,
	plotSheetW, plotSheetD        = 58.0, 38.0      // its size,
	plotSheetZ                    = 0.2             // and its face
	plotTop                       = 16.0            // the gantry's top
	plotReach                     = 3.7             // the pen ahead of the beam's middle
	plotPenR, plotPenTop, plotNib = 0.9, 20.5, 2.4  // the pen: its radius, its top over its tip, the tip's cone
	plotLift                      = 1.8             // how far the pen lifts
	plotHomeX, plotHomeY          = 34.0, 5.0       // the carriage and the gantry at rest
	plotMidY                      = 22.0            // the gantry where its parts are laid
)

// In scene units: dots along the machine's edges, their pitch and radius; the
// drawing's pitch along its strokes; its faint guides.
const (
	plotPitch, plotEdge    = 2.1, 0.7
	plotInkPitch           = 2.0
	plotGuideR, plotGuideB = 0.45, 0.3
)

// plotPics is how many pictures the page takes in turn, a round each.
const plotPics = 3

// plotDot is a dot at brightness b, 0 the window's to 1 the text's, as
// paintScene takes it: grey from muted to text by depth and light, darker by
// its opacity.
func plotDot(x, y, r, b, a float64) sceneDot {
	const muted = (0x8E - 0x14) / float64(0xE6-0x14)
	var z, g float64
	switch f := (b - muted) / (1 - muted); {
	case b < muted:
		z, a = -1, a*max(0, b)/muted
	case f <= 0.5:
		z = 2*f - 1
	default:
		g = min(1, 2*f-1)
	}
	return sceneDot{x: x, y: y, r: r / (1 + 0.3*z), z: z, g: g, a: a}
}

func plotAmber(p picPt, r float64) sceneDot {
	return sceneDot{x: p[0], y: p[1], r: r / 1.3, z: 1, a: 1, amber: true}
}

// plotNear is how near the world point q lies, 0 at the bed's far corner to 1
// at its near one.
func plotNear(q [3]float64) float64 {
	return clamp01((q[0] + q[1] + 0.894*q[2]) / (plotBedW + plotBedD))
}

// plotHull is a convex outline as its edges: inward normal and offset, inside
// where n·p ≥ c.
type plotHull [][3]float64

func plotHullOf(q []picPt) plotHull {
	area := 0.0
	for i := range q {
		a, b := q[i], q[(i+1)%len(q)]
		area += a[0]*b[1] - b[0]*a[1]
	}
	sg := math.Copysign(1, area)
	var h plotHull
	for i := range q {
		a, b := q[i], q[(i+1)%len(q)]
		if l := math.Hypot(b[0]-a[0], b[1]-a[1]); l > 0 {
			nx, ny := -sg*(b[1]-a[1])/l, sg*(b[0]-a[0])/l
			h = append(h, [3]float64{nx, ny, nx*a[0] + ny*a[1]})
		}
	}
	return h
}

// in is how far (x, y) lies inside, negative outside.
func (h plotHull) in(x, y float64) float64 {
	d := math.Inf(1)
	for _, e := range h {
		d = min(d, e[0]*x+e[1]*y-e[2])
	}
	return d
}

// plotHide hides the dots within the outline moved by (ox, oy) and a band m
// round it, fading those within soft beyond that.
func plotHide(ds []sceneDot, h plotHull, m, soft, ox, oy float64) {
	for i := range ds {
		switch v := h.in(ds[i].x-ox, ds[i].y-oy) + m; {
		case v >= 0:
			ds[i].a = 0
		case v > -soft:
			ds[i].a *= picStep(-v / soft)
		}
	}
}

// plotLayer lays dots from the back to the front, each solid hiding what lies
// behind it; the farther a dot, the smaller and dimmer.
type plotLayer struct {
	f  doorIso
	ds []sceneDot
	zs []float64 // each dot's height in the world
}

func (l *plotLayer) dot(q [3]float64, r, b, a float64) {
	n, p := plotNear(q), l.f.at(q[0], q[1], q[2])
	l.ds, l.zs = append(l.ds, plotDot(p[0], p[1], r*(0.86+0.14*n), b*(0.8+0.2*n), a)), append(l.zs, q[2])
}

func (l *plotLayer) amber(q [3]float64, r float64) {
	l.ds, l.zs = append(l.ds, plotAmber(l.f.at(q[0], q[1], q[2]), r)), append(l.zs, q[2])
}

// even is points along the world polyline P, pitch apart on screen.
func (l *plotLayer) even(P [][3]float64, pitch float64, closed bool) [][3]float64 {
	if closed {
		P = append(slices.Clip(P), P[0])
	}
	S := make([]picPt, len(P))
	for i, q := range P {
		S[i] = l.f.at(q[0], q[1], q[2])
	}
	L := picLengths(S)
	T := L[len(L)-1]
	n := max(1, int(math.Round(T/pitch)))
	m := n + 1
	if closed {
		m = n
	}
	o := make([][3]float64, 0, m)
	for k := range m {
		s, i := T*float64(k)/float64(n), 1
		for i < len(L)-1 && L[i] < s {
			i++
		}
		f := (s - L[i-1]) / max(1e-9, L[i]-L[i-1])
		o = append(o, [3]float64{picLerp(P[i-1][0], P[i][0], f), picLerp(P[i-1][1], P[i][1], f), picLerp(P[i-1][2], P[i][2], f)})
	}
	return o
}

func (l *plotLayer) path(P [][3]float64, pitch, r, b float64, closed bool) {
	for _, q := range l.even(P, pitch, closed) {
		l.dot(q, r, b, 1)
	}
}

func (l *plotLayer) hull(x0, y0, z0, x1, y1, z1 float64) plotHull {
	var ps []picPt
	for _, x := range [2]float64{x0, x1} {
		for _, y := range [2]float64{y0, y1} {
			ps = append(ps, l.f.at(x, y, z0), l.f.at(x, y, z1))
		}
	}
	return plotHullOf(doorHull(ps))
}

// box is a solid box, as the doors': it hides what was laid behind it; its
// outline is the brightest, the edges within it a step fainter.
func (l *plotLayer) box(x0, y0, z0, x1, y1, z1, b float64) plotHull {
	h := l.hull(x0, y0, z0, x1, y1, z1)
	plotHide(l.ds, h, 1.1, 0, 0, 0)
	l.path([][3]float64{{x0, y0, z1}, {x1, y0, z1}, {x1, y0, z0}, {x1, y1, z0}, {x0, y1, z0}, {x0, y1, z1}}, plotPitch, plotEdge, b, true)
	for _, P := range [][][3]float64{{{x1, y0, z1}, {x1, y1, z1}, {x0, y1, z1}}, {{x1, y1, z1}, {x1, y1, z0}}} {
		if in := l.even(P, plotPitch, false); len(in) > 2 {
			for _, q := range in[1 : len(in)-1] {
				l.dot(q, plotEdge*0.85, b*0.74, 1)
			}
		}
	}
	return h
}

// faces shades the box's two upright faces in halftone, fading towards the
// floor: the one turned to the light (+y, on the left) at left, the other at
// right; a face at 0 is left bare.
func (l *plotLayer) faces(x0, y0, z0, x1, y1, z1, left, right float64) {
	step := plotPitch * 1.05 / l.f.s
	shade := func(at func(u, w float64) [3]float64, ul, wl, b float64) {
		var corners []picPt
		for _, c := range [4][2]float64{{0, 0}, {ul, 0}, {ul, wl}, {0, wl}} {
			q := at(c[0], c[1])
			corners = append(corners, l.f.at(q[0], q[1], q[2]))
		}
		face := plotHullOf(corners)
		for w := wl - step*0.75; w > 0; w -= step {
			for u := step * 0.75; u < ul; u += step {
				q := at(u, w)
				if p := l.f.at(q[0], q[1], q[2]); face.in(p[0], p[1]) > 1.35 {
					l.dot(q, picLerp(0.42, 0.22, w/wl), b, 1)
				}
			}
		}
	}
	if left > 0 {
		shade(func(u, w float64) [3]float64 { return [3]float64{x0 + u, y1, z0 + w} }, x1-x0, z1-z0, left)
	}
	if right > 0 {
		shade(func(u, w float64) [3]float64 { return [3]float64{x1, y0 + u, z0 + w} }, y1-y0, z1-z0, right)
	}
}

// ── the pen's way through a round

// A plotLeg is a stretch of the pen's way: from t0 for d seconds along P
// (world x and y), the pen down and drawing, lifting over the gaps between its
// runs (from and to how far along); or up, going straight to the next line,
// the gantry over ty, the carriage over tx after it, within w.
type plotLeg struct {
	t0, d     float64
	P         []picPt
	L         []float64
	down      bool
	gaps      [][2]float64
	tx, ty, w float64
}

// plotInk is a dot of the drawing: where it lies on the scene and in the
// world; how large and bright it waits as a guide, and the ink makes it in
// each picture's round; and when in a round the pen inks it.
type plotInk struct {
	x, y, gr, gb float64
	at           picPt
	r, b         [plotPics]float64
	t            float64
}

// plotRun is how far the pen is u into a stroke of length l lasting d:
// setting off and coming to rest over ramp each, at an even pace between.
func plotRun(u, d, l, ramp float64) float64 {
	r := min(ramp, d/2)
	v := l / (d - r)
	set := func(x float64) float64 { return v * r * (x*x*x - x*x*x*x/2) }
	switch {
	case u <= 0:
		return 0
	case u >= d:
		return l
	case u < r:
		return set(u / r)
	case u > d-r:
		return l - set((d-u)/r)
	}
	return v * (u - r/2)
}

// plotPlan lays out a round: the pen's legs and the dots it inks.
type plotPlan struct {
	f    doorIso
	legs []plotLeg
	ink  []plotInk
	t    float64
	at   picPt
}

// plotFastest is the most a part goes in a second, in scene units: three a
// frame at the pictograms' rate.
const plotFastest = 3 * 30

// travel lifts the pen and takes it to to: the gantry sets off first, the
// carriage a moment after, each in its own time for how far it goes, and
// together no faster than plotFastest.
func (p *plotPlan) travel(to picPt) {
	dx, dy := math.Abs(to[0]-p.at[0]), math.Abs(to[1]-p.at[1])
	if dx+dy < 1e-6 {
		return
	}
	pm := motion.Plotter
	hop, cross, lift := pm.Hop.Seconds(), pm.Cross.Seconds(), pm.Lift.Seconds()
	tx, ty := max(hop, cross*dx/plotSheetW), max(hop, 1.15*cross*dy/plotSheetW)
	if k := 1.5 * p.f.s * (dx/tx + dy/ty) / plotFastest; k > 1 { // an S's peak is half again its mean
		tx, ty = tx*k, ty*k
	}
	w := max(ty, pm.Lag.Seconds()+tx)
	d := lift + w + lift
	p.legs = append(p.legs, plotLeg{t0: p.t, d: d, P: []picPt{p.at, to}, tx: tx, ty: ty, w: w})
	p.t += d
	p.at = to
}

// draw puts the pen down along P (world x and y), and returns when in the
// round it is s along it.
func (p *plotPlan) draw(P []picPt) func(s float64) float64 {
	p.travel(P[0])
	pm := motion.Plotter
	ramp := pm.Ramp.Seconds()
	L := picLengths(P)
	l := L[len(L)-1]
	t0, d := p.t, l*pm.Across.Seconds()/plotSheetW+ramp
	p.legs = append(p.legs, plotLeg{t0: t0, d: d, P: P, L: L, down: true})
	p.t += d
	p.at = P[len(P)-1]
	return func(s float64) float64 {
		lo, hi := 0.0, d
		for range 40 {
			if mid := (lo + hi) / 2; plotRun(mid, d, l, ramp) < s {
				lo = mid
			} else {
				hi = mid
			}
		}
		return t0 + hi
	}
}

// A plotSeg is a run of dots along a line of the page, across the sheet from
// u0 to u1: each dot's place, how large and bright it waits as a guide, and
// how large and bright the ink makes it in each picture's round.
type plotSeg struct {
	u0, u1 float64
	dots   []plotSegDot
}

type plotSegDot struct {
	u, gr, gb float64
	r, b      [plotPics]float64
}

// text is a run of dots evenly spaced from u0 to u1, each inked r large and b
// bright.
func (p *plotPlan) text(u0, u1, r, b float64) plotSeg {
	n := max(1, int(math.Round(math.Abs(u1-u0)*p.f.s/plotInkPitch)))
	sg := plotSeg{u0: u0, u1: u1}
	for k := range n + 1 {
		d := plotSegDot{u: picLerp(u0, u1, float64(k)/float64(n)), gr: plotGuideR, gb: plotGuideB}
		for i := range plotPics {
			d.r[i], d.b[i] = r, b
		}
		sg.dots = append(sg.dots, d)
	}
	return sg
}

// pass draws the line at w, its runs in the order given: the pen goes along
// the line at an even pace from the first run's start to the last run's end,
// down on the runs and lifting over the gaps between them. It returns when in
// the round the pen is over u.
func (p *plotPlan) pass(w float64, runs ...plotSeg) func(u float64) float64 {
	u0, u1 := runs[0].u0, runs[len(runs)-1].u1
	when := p.draw(plotOn(picPt{u0, w}, picPt{u1, w}))
	leg := &p.legs[len(p.legs)-1]
	for i, sg := range runs {
		if i > 0 {
			leg.gaps = append(leg.gaps, [2]float64{math.Abs(runs[i-1].u1 - u0), math.Abs(sg.u0 - u0)})
		}
		for _, d := range sg.dots {
			p.inkAt(plotOn(picPt{d.u, w})[0], d.gr, d.gb, func(i int) (float64, float64) { return d.r[i], d.b[i] }, when(math.Abs(d.u-u0)))
		}
	}
	return func(u float64) float64 { return when(math.Abs(u - u0)) }
}

// inkAt adds a dot of the drawing at q, inked in each picture's round as ink
// says, a little smaller and dimmer the farther it lies.
func (p *plotPlan) inkAt(q picPt, gr, gb float64, ink func(pic int) (r, b float64), t float64) {
	xy, n := p.f.at(q[0], q[1], plotSheetZ), plotNear([3]float64{q[0], q[1], plotSheetZ})
	d := plotInk{x: xy[0], y: xy[1], gr: gr, gb: gb, at: q, t: t}
	for i := range plotPics {
		r, b := ink(i)
		d.r[i], d.b[i] = r*(0.9+0.1*n), b*(0.88+0.12*n)
	}
	p.ink = append(p.ink, d)
}

// plotOn is the points (u, w) of the sheet, across and down it, in the
// world's x and y.
func plotOn(P ...picPt) []picPt {
	o := make([]picPt, len(P))
	for i, q := range P {
		o[i] = picPt{plotSheetX + q[0], plotSheetY + q[1]}
	}
	return o
}

// The picture's box on the sheet: its corner, its screen's steps across and
// down, and how many of them.
const plotPicU, plotPicW, plotPicDU, plotPicDW, plotPicCols, plotPicRows = 29.5, 15.2, 2.0, 2.0, 12, 9

// plotPictures are the page's pictures, one a round, each a whole block of
// halftone, as its ink over the picture's box, a across and b down it, 0 to
// 1: light falling across from its top left; planes of four tones; an arch,
// lit from above, in a dark wall.
var plotPictures = [plotPics]func(a, b float64) float64{
	func(a, b float64) float64 { return 0.14 + 0.82*(1-picStep(math.Hypot(a, 0.9*b)/1.25)) },
	func(a, b float64) float64 {
		switch {
		case a < 0.42 && b < 0.56:
			return 0.62
		case a < 0.42:
			return 0.16
		case b < 0.4:
			return 0.95
		}
		return 0.4
	},
	func(a, b float64) float64 {
		if math.Abs(a-0.5) < 0.25 && (b > 0.42 || math.Hypot((a-0.5)/0.25, (b-0.42)/0.3) < 1) {
			return 0.95 - 0.35*b
		}
		return 0.2 + 0.08*b
	},
}

// page plans the page, a line at a time from its foot up, each line the other
// way from the last: in the left column the button, the text and the
// headline, beside them the picture's rows; then the top bar's rule, its menu,
// and last the mark.
func (p *plotPlan) page() {
	rev := func(sg plotSeg) plotSeg {
		sg.u0, sg.u1 = sg.u1, sg.u0
		sg.dots = slices.Clone(sg.dots)
		slices.Reverse(sg.dots)
		return sg
	}
	// A row of the picture, left to right.
	pic := func(w float64) plotSeg {
		sg := plotSeg{u0: plotPicU, u1: plotPicU + (plotPicCols-1)*plotPicDU}
		for c := range plotPicCols {
			d := plotSegDot{u: plotPicU + float64(c)*plotPicDU, gr: 0.4, gb: 0.28}
			for i := range plotPics {
				k := plotPictures[i](float64(c)/(plotPicCols-1), (w-plotPicW)/((plotPicRows-1)*plotPicDW))
				d.r[i], d.b[i] = picLerp(0.45, 1.38, k), picLerp(0.42, 0.96, k)
			}
			sg.dots = append(sg.dots, d)
		}
		return sg
	}
	// A row of the button, a filled capsule two lines high.
	button := func() plotSeg {
		sg := p.text(7, 15, 1.15, 0.9)
		for _, j := range []int{0, len(sg.dots) - 1} {
			for i := range plotPics {
				sg.dots[j].r[i] = 0.8
			}
		}
		return sg
	}
	const lineR, lineB, headR, headB = 0.74, 0.86, 1.02, 0.96
	p.pass(31.2, rev(pic(31.2)), rev(button()))
	p.pass(29.2, button(), pic(29.2))
	p.pass(27.2, rev(pic(27.2)))
	p.pass(25.2, p.text(6.5, 18.5, lineR, lineB), pic(25.2))
	p.pass(23.2, rev(pic(23.2)), p.text(25, 6.5, lineR, lineB))
	p.pass(21.2, p.text(6.5, 27, lineR, lineB), pic(21.2))
	p.pass(19.2, rev(pic(19.2)))
	p.pass(17.2, p.text(6.5, 20.5, headR, headB), pic(17.2))
	p.pass(15.2, rev(pic(15.2)), p.text(26, 6.5, headR, headB))
	p.pass(11.4, p.text(6.5, 51.5, 0.58, 0.72))
	p.pass(9.4, p.text(51, 48.6, 0.66, 0.8), p.text(47, 44.6, 0.66, 0.8), p.text(43, 40.6, 0.66, 0.8), p.text(10, 6.5, 0.98, 0.96))
}

// ── the machine

// A plotSolid is a moving part laid as it stands with the gantry at plotMidY,
// the carriage at plotHomeX and the pen down: what it hides, and its dots. It
// moves with the gantry; with the carriage too; or, the pen, lifting as well.
type plotSolid struct {
	hull  plotHull
	ds    []sceneDot
	zs    []float64 // each dot's height in the world
	moves int
}

// plotCarTop is the height of the carriage's top: what of the pen stands over
// it shows over the carriage.
const plotCarTop = plotTop + 0.8

// plotGrain is a dot of the sheet's grain: where it lies on the scene and in
// the world, and how near.
type plotGrain struct{ x, y, wx, wy, n float64 }

type plotMachine struct {
	f      doorIso
	fixed  []sceneDot // the floor's shadow, the bed and its rails, the sheet's edge and its plates
	grain  []plotGrain
	ink    []plotInk
	shadow [5]picPt // the pen's shadow, under it where it stands at plotHomeX, plotMidY
	parts  []plotSolid
	legs   []plotLeg
	drawn  float64   // when in a round the drawing is done
	span   float64   // and how long from its first dot to its last
	starts []float64 // when each round of the schedule starts; the last, when it starts over
	shows  []float64 // how long each shows its page
	still  float64   // the still's moment in its round
}

// plotFit sets the plotter in the scene as large as 184 by 130 holds the bed
// and the gantry anywhere on its way, centred across, the bed's near corner on
// 151.
func plotFit() doorIso {
	var ps [][3]float64
	doorCorners(&ps, 0, 0, -plotBedT, plotBedW, plotBedD, 0)
	for _, gy := range []float64{plotHomeY, plotSheetY + 31 - plotReach} {
		doorCorners(&ps, 0.6, gy-2.6, 0, plotBedW-0.6, gy+2.6, plotTop)
		for _, cx := range []float64{plotSheetX + 4, plotSheetX + 54} {
			ps = append(ps, [3]float64{cx, gy + plotReach, plotSheetZ + plotPenTop + plotLift})
		}
	}
	unit := doorIso{s: 1}
	minX, minY, maxX, maxY := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, p := range ps {
		q := unit.at(p[0], p[1], p[2])
		minX, maxX = min(minX, q[0]), max(maxX, q[0])
		minY, maxY = min(minY, q[1]), max(maxY, q[1])
	}
	s := min(184/(maxX-minX), 130/(maxY-minY))
	return doorIso{s: s, ox: 100 - s*(minX+maxX)/2, oy: 151 - s*maxY}
}

var plotParts = sync.OnceValue(func() *plotMachine {
	f := plotFit()
	m := &plotMachine{f: f}
	const bw, bd, bt, top, sz = plotBedW, plotBedD, plotBedT, plotTop, plotSheetZ
	const sx, sy, sw, sd = plotSheetX, plotSheetY, plotSheetW, plotSheetD

	// The drawing first: the grain keeps clear of it.
	p := &plotPlan{f: f, at: picPt{plotHomeX, plotHomeY + plotReach}}
	p.page()
	m.legs, m.ink, m.drawn = p.legs, p.ink, p.t
	for _, k := range m.ink {
		m.span = max(m.span, k.t-m.ink[0].t)
	}

	// What stands still: the floor's shadow, the bed, the far rail, the
	// sheet's edge and its plates, the near rail.
	l := &plotLayer{f: f}
	const spill, grid = 5.5, 2.3
	nx, ny := math.Round((bw+2*spill)/grid), math.Round((bd+2*spill)/grid)
	for i := 0.0; i <= nx; i++ {
		for j := 0.0; j <= ny; j++ {
			x, y := -spill+i*(bw+2*spill)/nx, -spill+j*(bd+2*spill)/ny
			q := f.at(x, y, -bt)
			// Densest at the bed, fading out before the scene's sides and foot.
			k := (1 - math.Hypot(max(-x, 0, x-bw)/spill, max(-y, 0, y-bd)/spill)) *
				picStep((q[0]-2)/10) * picStep((198-q[0])/10) * picStep((158-q[1])/4)
			if k > 0.05 {
				l.dot([3]float64{x, y, -bt}, 0.66*k, 0.4, 0.6*k)
			}
		}
	}
	l.box(0, 0, -bt, bw, bd, 0, 0.58)
	l.faces(0, 0, -bt, bw, bd, 0, 0.42, 0.32)
	// A rail: a round rod on a foot at either end, lit along its top.
	rail := func(x float64) {
		l.box(x-1.3, 0.5, 0, x+1.3, 2.3, 2.4, 0.62)
		l.path([][3]float64{{x, 3.4, plotRailZ - 0.7}, {x, bd - 3.4, plotRailZ - 0.7}}, plotPitch, 0.44, 0.34, false)
		l.path([][3]float64{{x, 3.4, plotRailZ + 0.25}, {x, bd - 3.4, plotRailZ + 0.25}}, plotPitch, 0.5, 0.8, false)
		l.box(x-1.3, bd-2.3, 0, x+1.3, bd-0.5, 2.4, 0.62)
	}
	rail(plotRailX)
	l.path([][3]float64{{sx, sy, sz}, {sx + sw, sy, sz}, {sx + sw, sy + sd, sz}, {sx, sy + sd, sz}}, plotPitch, 0.56, 0.7, true)
	// The window printed on it: its frame, its title bar, the bar's three lights.
	var frame [][3]float64
	for _, q := range picRoundRect(3.5, 3, 54.5, 35.6, 1.6) {
		frame = append(frame, [3]float64{sx + q[0], sy + q[1], sz})
	}
	l.path(frame, plotPitch, 0.56, 0.62, true)
	l.path([][3]float64{{sx + 4.8, sy + 6.6, sz}, {sx + 53.2, sy + 6.6, sz}}, plotPitch, 0.5, 0.54, false)
	for _, u := range []float64{6, 8.5, 11} {
		l.dot([3]float64{sx + u, sy + 4.8, sz}, 0.95, 0.8, 1)
	}
	plates := [4][2]float64{{sx, sy}, {sx + sw, sy}, {sx + sw, sy + sd}, {sx, sy + sd}}
	for _, c := range plates {
		l.box(c[0]-1.6, c[1]-1.6, sz, c[0]+1.6, c[1]+1.6, sz+0.6, 0.76)
		l.dot([3]float64{c[0], c[1], sz + 0.6}, 0.5, 0.8, 1) // its screw
	}
	rail(bw - plotRailX)
	for _, d := range l.ds {
		if d.a > 0 {
			m.fixed = append(m.fixed, d)
		}
	}

	// The sheet's grain: a faint screen over it, clear of the drawing, the
	// edge and the plates.
	for j := 0.0; 1.3+j*2.2 < sd-1; j++ {
		for i := 0.0; 1.3+i*2.6 < sw-1; i++ {
			u, w := 1.3+i*2.6+1.3*math.Mod(j, 2), 1.3+j*2.2
			x, y := sx+u, sy+w
			if u > sw-1 || slices.ContainsFunc(plates[:], func(c [2]float64) bool { return math.Abs(x-c[0]) < 2.8 && math.Abs(y-c[1]) < 2.8 }) ||
				slices.ContainsFunc(m.ink, func(k plotInk) bool { return math.Hypot(k.at[0]-x, k.at[1]-y) < 1.05 }) ||
				math.Abs(u-3.5) < 0.9 || math.Abs(u-54.5) < 0.9 || math.Abs(w-3) < 0.9 || math.Abs(w-35.6) < 0.9 || math.Abs(w-6.6) < 0.9 && u > 3.5 && u < 54.5 ||
				w < 6.6 && w > 3 && u > 3.5 && u < 12.5 {
				continue
			}
			q := f.at(x, y, sz)
			m.grain = append(m.grain, plotGrain{q[0], q[1], x, y, plotNear([3]float64{x, y, sz})})
		}
	}

	// What moves, laid with the gantry at plotMidY and the carriage at
	// plotHomeX, from the back: the far upright, the beam and its belt, the
	// pen, the carriage it runs through, the near upright.
	const gy, cx = plotMidY, plotHomeX
	solid := func(moves int, lay func(l *plotLayer) plotHull) {
		l := &plotLayer{f: f}
		h := lay(l)
		m.parts = append(m.parts, plotSolid{hull: h, ds: l.ds, zs: l.zs, moves: moves})
	}
	upright := func(x0, x1 float64) func(l *plotLayer) plotHull {
		return func(l *plotLayer) plotHull {
			h := l.box(x0, gy-2.6, 0.6, x1, gy+2.6, top, 0.76)
			l.faces(x0, gy-2.6, 0.6, x1, gy+2.6, top, 0.5, 0.38)
			return h
		}
	}
	solid(0, upright(0.6, 4.2))
	solid(0, func(l *plotLayer) plotHull {
		h := l.box(4.2, gy-1.8, top-3.4, bw-4.2, gy+1.8, top, 0.76)
		l.path([][3]float64{{5.6, gy + 1.8, top - 1.7}, {bw - 5.6, gy + 1.8, top - 1.7}}, 1.6, 0.4, 0.56, false) // the belt
		return h
	})
	solid(2, func(l *plotLayer) plotHull {
		const r, ptop, nib, py = plotPenR, sz + plotPenTop, sz + plotNib, gy + plotReach
		side := [2]picPt{{cx + 0.707*r, py - 0.707*r}, {cx - 0.707*r, py + 0.707*r}}
		var ps []picPt
		for i := range 8 {
			a := float64(i) * math.Pi / 4
			ps = append(ps, f.at(cx+r*math.Cos(a), py+r*math.Sin(a), nib), f.at(cx+r*math.Cos(a), py+r*math.Sin(a), ptop))
		}
		ps = append(ps, f.at(cx, py, sz))
		for _, q := range side {
			l.path([][3]float64{{q[0], q[1], nib}, {q[0], q[1], ptop}}, 1.9, 0.7, 0.95, false)
		}
		var cap [][3]float64
		for _, q := range picArc(cx, py, r, 0, 2*math.Pi, 24) {
			cap = append(cap, [3]float64{q[0], q[1], ptop})
		}
		l.path(cap, 1.4, 0.5, 0.9, true)
		// The tip: a cone from the barrel's foot down to the sheet, in amber.
		for _, q := range side {
			for _, k := range []float64{0.35, 0.7} {
				l.amber([3]float64{picLerp(q[0], cx, k), picLerp(q[1], py, k), picLerp(nib, sz, k)}, 1)
			}
		}
		l.amber([3]float64{cx, py, sz}, 1.5)
		return plotHullOf(doorHull(ps))
	})
	solid(1, func(l *plotLayer) plotHull {
		h := l.box(cx-3, gy+1.8, top-7, cx+3, gy+5.6, plotCarTop, 0.84)
		l.faces(cx-3, gy+1.8, top-7, cx+3, gy+5.6, plotCarTop, 0, 0.42)
		for _, d := range []float64{-1.9, 1.9} {
			l.dot([3]float64{cx + d, gy + 5.6, top - 0.9}, 0.52, 0.86, 1) // its screws
		}
		return h
	})
	solid(0, upright(bw-4.2, bw-0.6))
	for i, d := range [5][2]float64{{-0.9, 0}, {0, 0}, {0.9, 0}, {0, -0.8}, {0, 0.8}} {
		m.shadow[i] = f.at(cx+d[0], gy+plotReach+d[1], sz)
	}

	// The still: the page whole, the plotter home and its pen lifted.
	pm := motion.Plotter
	m.still = m.drawn + (pm.Lift + pm.Lag + pm.Home).Seconds()
	// The schedule: rounds that each show their page for a while of their
	// own, then start over.
	T := 0.0
	for i := range 3 * plotPics {
		show := pm.Show.Seconds() * (1 + 0.26*(picHash(float64(i), 171)-0.5))
		m.starts, m.shows = append(m.starts, T), append(m.shows, show)
		T += m.drawn + (pm.Lift + pm.Lag + pm.Home).Seconds() + show + 1.15*pm.Pale.Seconds()
	}
	m.starts = append(m.starts, T)
	return m
})

// pen is where the pen is u into round n: over (x, y) on the bed, lifted lift
// of the way.
func (m *plotMachine) pen(u float64) (x, y, lift float64) {
	pm := motion.Plotter
	up := pm.Lift.Seconds()
	if u >= m.drawn {
		last := m.legs[len(m.legs)-1].P
		end, v := last[len(last)-1], u-m.drawn-up
		home := func(after float64) float64 {
			return float64(motion.TravelEase(float32((v - after) / pm.Home.Seconds())))
		}
		return picLerp(end[0], plotHomeX, home(pm.Lag.Seconds())), picLerp(end[1], plotHomeY+plotReach, home(0)), picStep((u - m.drawn) / up)
	}
	i, _ := slices.BinarySearchFunc(m.legs, u, func(g plotLeg, u float64) int {
		if g.t0+g.d <= u {
			return -1
		}
		return 1
	})
	g := m.legs[min(i, len(m.legs)-1)]
	v := u - g.t0
	if g.down {
		l := g.L[len(g.L)-1]
		s := plotRun(v, g.d, l, pm.Ramp.Seconds())
		q := picAlong(g.P, g.L, s)
		// Over a gap the pen lifts and comes down again, as high as the time
		// over it lets.
		for _, gp := range g.gaps {
			if span := gp[1] - gp[0]; s > gp[0] && s < gp[1] {
				lift = min(1, span/(l/(g.d-pm.Ramp.Seconds()))/(2*up)) * math.Sin(math.Pi*(s-gp[0])/span)
			}
		}
		return q[0], q[1], lift
	}
	a, b := g.P[0], g.P[1]
	ey := picStep((v - up) / g.ty)
	ex := picStep((v - up - pm.Lag.Seconds()) / g.tx)
	lift = 1 - picStep((v-(g.d-up))/up)
	if i > 0 {
		lift *= picStep(v / up)
	}
	return picLerp(a[0], b[0], ex), picLerp(a[1], b[1], ey), lift
}

func directionsScene(t float64, still bool, ds []sceneDot) []sceneDot {
	m := plotParts()
	n, u, stir := 0, m.still, 0.0
	if !still {
		tw := picWrap(t, 0, m.starts[len(m.starts)-1])
		for n+2 < len(m.starts) && tw >= m.starts[n+1] {
			n++
		}
		u, stir = tw-m.starts[n], 1
	}
	pm := motion.Plotter
	px, py, lift := m.pen(u)
	gy, s := py-plotReach, m.f.s
	base := len(ds)
	ds = append(ds, m.fixed...)
	// The grain, its dots fuller in the gantry's shadow: a band under the
	// beam, and the carriage's under it.
	for _, g := range m.grain {
		sh := picStep(1-math.Abs(g.wy-gy)/3.2) + picStep(1-math.Hypot((g.wx-px)/3.6, (g.wy-gy-plotReach)/3))
		sh = clamp01(sh)
		ds = append(ds, plotDot(g.x, g.y, picLerp(0.26, 0.66, sh)*(0.86+0.14*g.n), picLerp(0.2, 0.44, sh)*(0.8+0.2*g.n), 1))
	}
	// The drawing: a guide until the pen comes, the ink glowing while fresh,
	// paling back in the order it went down once the page has shown.
	glow, pale := pm.Glow.Seconds(), pm.Pale.Seconds()
	fade, pic := m.drawn+pm.Lift.Seconds()+pm.Lag.Seconds()+pm.Home.Seconds()+m.shows[n], n%plotPics
	for i, k := range m.ink {
		fi := float64(i)
		on := picStep((u - k.t) / (glow / 6))
		off := picStep((u - fade - pale*(0.55*(k.t-m.ink[0].t)/m.span+0.05*picHash(fi, 160+float64(n)))) / (0.4 * pale))
		lvl, fresh := on*(1-off), 0.0
		switch {
		case still:
			lvl = 1 // the page whole, every dot of it settled
		case u > k.t:
			fresh = (1 - picStep((u-k.t)/glow)) * (1 - off) // back to settled within Glow
		}
		gb := k.gb * (1 + 0.3*stir*picNoise(t*0.4+fi*0.37, 161))
		sp := 0.22 + 0.3*picHash(fi, 162)
		ds = append(ds, plotDot(k.x+0.14*stir*picNoise(t*sp+fi*1.3, 163), k.y+0.14*stir*picNoise(t*sp*0.9+fi*2.1, 164),
			picLerp(k.gr, k.r[pic], lvl)*(1+0.15*fresh), picLerp(gb, k.b[pic], lvl)+0.22*fresh, 1))
	}
	// The machine, from the back, each part hiding what it stands before; the
	// pen's shadow first, under it on the sheet, where the pen down covers it.
	ox, oy := (px-plotHomeX)*doorCos*s-(gy-plotMidY)*doorCos*s, (px-plotHomeX)*doorSin*s+(gy-plotMidY)*doorSin*s
	for _, q := range m.shadow {
		ds = append(ds, plotDot(q[0]+ox, q[1]+oy, 0.55, 0.5, 1))
	}
	pen, penZ := -1, []float64(nil) // where the pen's dots begin, and how high each stands
	for _, part := range m.parts {
		dx, dy := -(gy-plotMidY)*doorCos*s, (gy-plotMidY)*doorSin*s
		if part.moves >= 1 {
			dx, dy = ox, oy
		}
		if part.moves == 2 {
			dy -= lift * plotLift * s
		}
		if part.moves == 1 && pen >= 0 {
			// The carriage hides what lies behind it, but not the pen where it
			// stands up out of its top.
			plotHide(ds[base:pen], part.hull, 1.1, 0.6, dx, dy)
			for i, z := range penZ {
				if z+lift*plotLift < plotCarTop {
					plotHide(ds[pen+i:pen+i+1], part.hull, 1.1, 0.6, dx, dy)
				}
			}
		} else {
			plotHide(ds[base:], part.hull, 1.1, 0.6, dx, dy)
		}
		if part.moves == 2 {
			pen, penZ = len(ds), part.zs
		}
		for _, d := range part.ds {
			d.x, d.y = d.x+dx, d.y+dy
			ds = append(ds, d)
		}
	}
	return ds
}
