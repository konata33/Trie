package app

import (
	"cmp"
	"math"
	"slices"
	"sync"

	"github.com/egoist/mygo/ui"
)

// The first-run panel's illustration (PAGES.md 首次引导): a technical plate in the
// pictograms' ink dots (DESIGN.md Illustration), seen from above at a 2:1 slope. On a
// faint floor of dots and crosshairs stands the reader's library, an exploded stack of
// thin plates, each a halftone of a design work: an article, a site, a photograph, a
// motion curve. Above it floats the favourite, a poster, selected in amber with a
// handle at each corner, guides running down to the stack. To the right a terminal
// floats over its footprint: its title bar, rows of history, its prompt waiting.
// Between them a plotted arc rises, the farther the higher, its track on the floor
// below and chevrons for its way. Registration marks hold the corners and a ruler runs
// along the foot. On the second step the selection goes to the agent: its amber dots
// leave the favourite, those nearest the arc first, stream along the arc and form the
// favourite's copy after the prompt, and the terminal answers. While it shows, the
// favourite hovers, the cursor waits and a light runs along the arc now and then.

// onboardH is the scene's height, in units of its 200 across: the illustration's area.
const onboardH = 200.0 * artH / artW

// The world, in its own units: x runs down to the right, y down to the left, z up.
// The favourite was the stack's next plate; it is drawn out of its slot, up and to the
// right, towards the terminal.
const (
	obW, obD   = 28.0, 19.0 // a plate's footprint
	obGap      = 7.0        // from one plate of the stack to the next
	obThick    = 0.9        // a plate's thickness
	obPlates   = 3          // in the stack, the favourite besides
	obSlotZ    = obThick + obPlates*obGap
	obFX, obFY = 7.0, -7.0   // the favourite, out of its slot along the floor,
	obFavZ     = obSlotZ + 6 // and up
	obTX, obTY = 54.0, -20.0 // the terminal's face: its left edge, and where it stands
	obTW, obTH = 28.0, 30.0  // its width and height
	obTZ, obTD = 7.0, 1.8    // its foot above the floor, and its depth
	obPromptW  = 18.6        // the prompt's row, down from the face's top
	obChipU    = 5.0         // where the favourite's copy begins along it
	obChip     = 0.22        // that copy, to scale
	obReach    = 0.9         // how far the wire runs level out of each end, as a share of half its span
)

// In scene units: dots along lines; the margins round the drawing, the foot's holding
// the ruler.
const (
	obPitch          = 2.1
	obEdgeX, obEdgeY = 15.0, 8.0
	obFoot           = 13.0
)

// obCos and obSin set a 2:1 slope, along which each axis keeps its length on screen.
const obCos, obSin = 0.894427191, 0.447213595

// obIso maps the world onto the scene: s scene units to a world unit, the world's
// origin at (ox, oy).
type obIso struct{ s, ox, oy float64 }

func (f obIso) at(x, y, z float64) picPt {
	return picPt{f.ox + (x-y)*obCos*f.s, f.oy + (x+y)*obSin*f.s - z*f.s}
}

func (f obIso) of(p [3]float64) picPt { return f.at(p[0], p[1], p[2]) }

// boxHull is the outline on the scene of the box from (x0, y0, z0) to (x1, y1, z1).
func (f obIso) boxHull(x0, y0, z0, x1, y1, z1 float64) []picPt {
	var ps []picPt
	for _, x := range []float64{x0, x1} {
		for _, y := range []float64{y0, y1} {
			ps = append(ps, f.at(x, y, z0), f.at(x, y, z1))
		}
	}
	return obHull(ps)
}

// obDot is a dot at rest, in scene units: its place, radius, depth (sceneDot's z),
// light and opacity.
type obDot struct{ x, y, r, z, g, a float64 }

func (d obDot) scene(dy float64) sceneDot {
	return sceneDot{x: d.x, y: d.y + dy, r: d.r, z: d.z, g: d.g, a: d.a}
}

// obAmber is a dot of the selection: where it rests on the favourite and where it ends
// on the terminal, its radius, and when it leaves, 0 first to 1 last.
type obAmber struct {
	from, to picPt
	r, order float64
}

// obScene is the illustration's dots and places.
type obScene struct {
	f      obIso
	still  []obDot   // what stays: floor, marks, ruler, stack, guides, the terminal, the arc's track
	fav    []obDot   // the favourite's grey dots, which hover with it
	amber  []obAmber // its selection
	cursor []obDot   // the prompt's cursor before the copy comes,
	after  []obDot   // and after
	answer []obDot   // the terminal's answer, in the order it is typed
}

// obArcStart is where the arc leaves the favourite at rest: its right corner, nearest
// the terminal.
var obArcStart = [3]float64{obFX + obW, obFY, obFavZ}

// obFace is the point u along the terminal's face and w down from its top.
func obFace(u, w float64) [3]float64 { return [3]float64{obTX + u, obTY, obTZ + obTH - w} }

// obArcEnd is where the arc lands: at the prompt, where the copy's left edge comes.
func obArcEnd() [3]float64 { return obFace(obChipU, obPromptW) }

// obArc is the wire's point e of the way from the favourite, bob above its place at
// rest, to the prompt: a cubic curve that leaves and arrives level on the screen, as
// the wires of a node editor do.
func obArc(e, bob float64) [3]float64 {
	a, b := obArcStart, obArcEnd()
	a[2] += bob
	reach := obReach * ((b[0] - a[0]) - (b[1] - a[1])) / 2
	p1 := [3]float64{a[0] + reach, a[1] - reach, a[2]}
	p2 := [3]float64{b[0] - reach, b[1] + reach, b[2]}
	var p [3]float64
	u := 1 - e
	for i := range 3 {
		p[i] = u*u*u*a[i] + 3*u*u*e*p1[i] + 3*u*e*e*p2[i] + e*e*e*b[i]
	}
	return p
}

// obFit is the projection that fits the stack, the terminal and the arc inside the
// scene's margins.
func obFit() obIso {
	var ps [][3]float64
	box := func(x0, y0, z0, x1, y1, z1 float64) {
		for _, x := range []float64{x0, x1} {
			for _, y := range []float64{y0, y1} {
				ps = append(ps, [3]float64{x, y, z0}, [3]float64{x, y, z1})
			}
		}
	}
	box(0, 0, 0, obW, obD, obSlotZ)
	box(obFX, obFY, obFavZ-obThick-0.6, obFX+obW, obFY+obD, obFavZ+0.6)
	box(obTX, obTY-obTD, 0, obTX+obTW, obTY, obTZ+obTH)
	for i := range 33 {
		ps = append(ps, obArc(float64(i)/32, 0))
	}
	unit := obIso{s: 1}
	minX, minY, maxX, maxY := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, p := range ps {
		q := unit.of(p)
		minX, maxX = min(minX, q[0]), max(maxX, q[0])
		minY, maxY = min(minY, q[1]), max(maxY, q[1])
	}
	h := onboardH - obEdgeY - obFoot
	s := min((200-2*obEdgeX)/(maxX-minX), h/(maxY-minY))
	return obIso{s: s, ox: 100 - s*(minX+maxX)/2, oy: obEdgeY + h/2 - s*(minY+maxY)/2}
}

// obHull is the convex hull of ps.
func obHull(ps []picPt) []picPt {
	ps = slices.Clone(ps)
	slices.SortFunc(ps, func(a, b picPt) int {
		if c := cmp.Compare(a[0], b[0]); c != 0 {
			return c
		}
		return cmp.Compare(a[1], b[1])
	})
	cross := func(o, a, b picPt) float64 { return (a[0]-o[0])*(b[1]-o[1]) - (a[1]-o[1])*(b[0]-o[0]) }
	var lo, hi []picPt
	for _, p := range ps {
		for len(lo) >= 2 && cross(lo[len(lo)-2], lo[len(lo)-1], p) <= 0 {
			lo = lo[:len(lo)-1]
		}
		lo = append(lo, p)
	}
	for i := len(ps) - 1; i >= 0; i-- {
		for len(hi) >= 2 && cross(hi[len(hi)-2], hi[len(hi)-1], ps[i]) <= 0 {
			hi = hi[:len(hi)-1]
		}
		hi = append(hi, ps[i])
	}
	return append(lo[:len(lo)-1], hi[:len(hi)-1]...)
}

// obInside tells whether p lies in the convex polygon q, at least m inside each edge;
// a negative m takes in a band round it as well.
func obInside(p picPt, q []picPt, m float64) bool {
	area := 0.0
	for i := range q {
		a, b := q[i], q[(i+1)%len(q)]
		area += a[0]*b[1] - b[0]*a[1]
	}
	for i := range q {
		a, b := q[i], q[(i+1)%len(q)]
		l := math.Hypot(b[0]-a[0], b[1]-a[1])
		if l > 0 && math.Copysign(1, area)*((b[0]-a[0])*(p[1]-a[1])-(b[1]-a[1])*(p[0]-a[0]))/l < m {
			return false
		}
	}
	return true
}

// paintOnboardArt paints the scene over r, scaled to its width and centred in its
// height, t seconds after it first showed and j of the way through the journey.
func paintOnboardArt(p *ui.Painter, r ui.Rect, t, j float64, still bool) {
	buf := sceneBuffers.Get().(*[]sceneDot)
	*buf = onboardDots(t, j, still, (*buf)[:0])
	h := float32(onboardH) * r.W / 200
	paintScene(p, ui.Rect{X: r.X, Y: r.Y + (r.H-h)/2, W: r.W, H: h}, *buf)
	sceneBuffers.Put(buf)
}

// onboardScene works the illustration out, once.
var onboardScene = sync.OnceValue(func() *obScene {
	f := obFit()
	o := &obScene{f: f}
	plates := make([][]picPt, obPlates)
	for k := range plates {
		z := obThick + float64(k)*obGap
		plates[k] = f.boxHull(0, 0, z-obThick, obW, obD, z)
	}
	fav := f.boxHull(obFX, obFY, obFavZ-obThick, obFX+obW, obFY+obD, obFavZ)
	stack := f.boxHull(0, 0, 0, obW, obD, obSlotZ-obGap)
	term := f.boxHull(obTX, obTY-obTD, obTZ, obTX+obTW, obTY, obTZ+obTH)
	// What stands on the floor hides it, and a narrow band round itself.
	behind := func(p picPt) bool {
		return obInside(p, stack, -1) || obInside(p, fav, -1.4) || obInside(p, term, -1)
	}
	dot := func(ds *[]obDot, p picPt, r, z, a float64) { *ds = append(*ds, obDot{p[0], p[1], r, z, 0, a}) }

	// The floor: a dot at each crossing of a grid, a crosshair at every third, fading
	// away from the middle.
	const grid = 5.0
	for i := -9; i <= 22; i++ {
		for k := -12; k <= 14; k++ {
			x, y := float64(i)*grid, float64(k)*grid
			p := f.at(x, y, 0)
			fade := 1 - picStep((math.Hypot((p[0]-100)/92, (p[1]-onboardH/2)/50)-0.62)/0.38)
			if fade < 0.04 || p[0] < 4 || p[0] > 196 || p[1] < 3 || p[1] > onboardH-obFoot+3 || behind(p) {
				continue
			}
			dot(&o.still, p, 0.26, -0.75, 0.55*fade)
			if i%3 == 0 && k%3 == 0 {
				for _, d := range [][2]float64{{1, 0}, {-1, 0}, {0, 1}, {0, -1}} {
					dot(&o.still, f.at(x+0.95*d[0], y+0.95*d[1], 0), 0.2, -0.75, 0.5*fade)
				}
			}
		}
	}

	// Registration marks at the corners, a ruler along the foot.
	for _, c := range []picPt{{7, 7}, {193, 7}, {7, onboardH - 7}, {193, onboardH - 7}} {
		for _, p := range picEven(picArc(c[0], c[1], 2.1, 0, 2*math.Pi, 24), 1.1, true) {
			dot(&o.still, p, 0.2, -0.4, 0.6)
		}
		for d := -3.6; d <= 3.61; d += 0.9 {
			dot(&o.still, picPt{c[0] + d, c[1]}, 0.2, -0.4, 0.6)
			dot(&o.still, picPt{c[0], c[1] + d}, 0.2, -0.4, 0.6)
		}
	}
	for i := 0; i <= 75; i++ {
		n := 1
		if i%5 == 0 {
			n = 2
		}
		if i%25 == 0 {
			n = 3
		}
		for k := range n {
			dot(&o.still, picPt{25 + 2*float64(i), onboardH - 5.5 - 1.05*float64(k)}, 0.2, -0.45, 0.55)
		}
	}

	// The stack, from the bottom: what the plate above covers is hidden.
	for k := range obPlates {
		over := fav
		if k+1 < obPlates {
			over = plates[k+1]
		}
		o.plate(&o.still, 0, 0, obThick+float64(k)*obGap, 0.02+0.1*float64(k), obArts[k],
			func(p picPt) bool { return !obInside(p, over, -0.9) })
	}
	// Guides from the top plate's near corners to the favourite's, as it was drawn out.
	clear := func(p picPt) bool { return !obInside(p, fav, -0.9) }
	top := obThick + (obPlates-1)*obGap
	for _, c := range [][2]float64{{0, obD}, {obW, obD}, {obW, 0}} {
		for _, p := range picEven([]picPt{f.at(c[0], c[1], top), f.at(c[0]+obFX, c[1]+obFY, obFavZ-obThick-0.8)}, 1.6, false)[1:] {
			if clear(p) {
				dot(&o.still, p, 0.22, -0.4, 0.55)
			}
		}
	}

	o.terminal(dot)

	// The favourite, grey under its selection: the selection's edge in amber over the
	// grey one, and a handle at each corner; each dot's place on the copy after the
	// prompt, and when it leaves, by how far it lies from the arc.
	o.plate(&o.fav, obFX, obFY, obFavZ, 0.22, obPoster, nil)
	a := f.of(obArcStart)
	sel := func(u, v, r float64) {
		p := f.at(obFX+u, obFY+v, obFavZ)
		to := f.of(obFace(obChipU+u*obChip, obPromptW+(v-obD/2)*obChip))
		o.amber = append(o.amber, obAmber{from: p, to: to, r: r, order: math.Hypot(p[0]-a[0], p[1]-a[1])})
	}
	for _, q := range obEdge(f) {
		sel(q[0], q[1], 0.46)
	}
	for _, c := range [][2]float64{{0, 0}, {obW, 0}, {obW, obD}, {0, obD}} {
		for _, d := range [][2]float64{{-1, -1}, {0, -1}, {1, -1}, {1, 0}, {1, 1}, {0, 1}, {-1, 1}, {-1, 0}} {
			sel(c[0]+0.85*d[0], c[1]+0.85*d[1], 0.34)
		}
	}
	far := 0.0
	for _, m := range o.amber {
		far = max(far, m.order)
	}
	for i := range o.amber {
		o.amber[i].order /= far
	}

	// The arc's track on the floor.
	var track []picPt
	for i := range 41 {
		p := obArc(float64(i)/40, 0)
		track = append(track, f.at(p[0], p[1], 0))
	}
	for _, p := range picEven(track, 1.7, false) {
		if !behind(p) {
			dot(&o.still, p, 0.22, -0.6, 0.5)
		}
	}
	return o
})

// plate adds the plate at (dx, dy) whose top is at z: its edge and its work, at depth
// shade; only what keep lets stay, when there is a keep. One with nothing to keep out,
// the favourite, floats: the foot of its front shows its thickness.
func (o *obScene) plate(ds *[]obDot, dx, dy, z, shade float64, art func(func(u, v, ink float64)), keep func(picPt) bool) {
	f := o.f
	add := func(p picPt, r, dz, a float64) {
		if keep == nil || keep(p) {
			*ds = append(*ds, obDot{p[0], p[1], r, shade + dz, 0, a})
		}
	}
	for _, q := range obEdge(f) {
		add(f.at(dx+q[0], dy+q[1], z), 0.42, 0.2, 1)
	}
	for _, q := range picEven([]picPt{{1.1, obD}, {obW, obD}, {obW, 1.1}}, obPitch/f.s, false) {
		if keep == nil {
			add(f.at(dx+q[0], dy+q[1], z-obThick), 0.26, -0.1, 0.5)
		}
	}
	art(func(u, v, ink float64) {
		if ink >= 0.05 {
			add(f.at(dx+u, dy+v, z), picLerp(0.18, 0.58, ink), 0.32*ink, picLerp(0.45, 1, ink))
		}
	})
}

// obEdge is a plate's edge, as dots in the plate's own units.
func obEdge(f obIso) []picPt { return picEven(picRoundRect(0, 0, obW, obD, 1.1), obPitch/f.s, true) }

// terminal adds the terminal: its footprint and the guides down to it, the edges of
// its depth, its frame, title bar, history and prompt; its cursor, before and after
// the copy comes; and its answer.
func (o *obScene) terminal(dot func(ds *[]obDot, p picPt, r, z, a float64)) {
	f := o.f
	x1 := obTX + obTW
	face := func(u, w float64) picPt { return f.of(obFace(u, w)) }
	for _, p := range picEven([]picPt{f.at(obTX, obTY, 0), f.at(x1, obTY, 0), f.at(x1, obTY-obTD, 0), f.at(obTX, obTY-obTD, 0)}, 1.7, true) {
		dot(&o.still, p, 0.22, -0.6, 0.45)
	}
	for _, x := range []float64{obTX, x1} {
		for _, p := range picEven([]picPt{f.at(x, obTY, obTZ-1), f.at(x, obTY, 0.8)}, 1.6, false) {
			dot(&o.still, p, 0.2, -0.55, 0.45)
		}
	}
	for _, p := range picEven([]picPt{f.at(obTX+1.6, obTY-obTD, obTZ+obTH), f.at(x1, obTY-obTD, obTZ+obTH), f.at(x1, obTY-obTD, obTZ+1.6)}, obPitch, false) {
		dot(&o.still, p, 0.3, -0.15, 0.6)
	}
	for _, q := range picEven(picRoundRect(0, 0, obTW, obTH, 1.6), obPitch/f.s, true) {
		dot(&o.still, face(q[0], q[1]), 0.44, 0.15, 1)
	}
	for i := range 3 {
		dot(&o.still, face(2+1.7*float64(i), 2), 0.52, 0.25, 0.9)
	}
	for _, q := range picEven([]picPt{{0.9, 3.9}, {obTW - 0.9, 3.9}}, 1.5/f.s, false) {
		dot(&o.still, face(q[0], q[1]), 0.2, -0.3, 0.45)
	}
	for w := 6.0; w <= 10.6; w += 0.9 { // a scroll bar's thumb
		dot(&o.still, face(obTW-1.1, w), 0.22, -0.2, 0.5)
	}
	// Rows of code, each a few spans at their inks.
	row := func(ds *[]obDot, w float64, spans ...[3]float64) {
		for _, s := range spans {
			for u := s[0]; u <= s[1]+0.01; u += 1.05 {
				dot(ds, face(u, w), picLerp(0.28, 0.44, s[2]), -0.1+0.5*s[2], picLerp(0.55, 1, s[2]))
			}
		}
	}
	for _, r := range []struct {
		w     float64
		spans [][3]float64
	}{
		{6, [][3]float64{{2.2, 2.25, 0.9}, {3.6, 9, 0.95}, {10.2, 16.2, 0.5}}},
		{7.8, [][3]float64{{3.6, 12.6, 0.4}, {13.8, 20.4, 0.7}}},
		{9.6, [][3]float64{{3.6, 7.8, 0.7}, {9, 25.8, 0.35}}},
		{11.4, [][3]float64{{3.6, 15, 0.45}, {16.2, 19.8, 0.8}}},
		{13.2, [][3]float64{{2.2, 2.25, 0.9}, {3.6, 18, 0.55}}},
		{15, [][3]float64{{3.6, 10.2, 0.35}}},
		{obTH - 1.7, [][3]float64{{2.2, 9, 0.3}, {obTW - 8.5, obTW - 2.2, 0.3}}}, // a status line
	} {
		row(&o.still, r.w, r.spans...)
	}
	for _, q := range [][2]float64{{2.2, -1.05}, {2.9, -0.52}, {3.6, 0}, {2.9, 0.52}, {2.2, 1.05}} {
		dot(&o.still, face(q[0], obPromptW+q[1]), 0.4, 0.3, 1)
	}
	cursor := func(ds *[]obDot, u float64) {
		for _, du := range []float64{0, 0.8} {
			for _, dw := range []float64{-0.85, 0, 0.85} {
				dot(ds, face(u+du, obPromptW+dw), 0.36, 0.3, 1)
			}
		}
	}
	cursor(&o.cursor, 5)
	cursor(&o.after, obChipU+obW*obChip+1.5)
	w := obPromptW + obD*obChip/2 + 2.2
	row(&o.answer, w, [][3]float64{{2.2, 2.25, 0.95}, {4.3, 21, 0.7}}...)
	row(&o.answer, w+1.9, [][3]float64{{4.3, 15.6, 0.5}}...)
}

// obArts are the stack's works, from the bottom: an article, a motion curve and a
// site. Each lays its dots on its plate, u along x and v along y, at inks from 0 to 1.
var obArts = [obPlates]func(func(u, v, ink float64)){obArticle, obMotion, obSite}

// obArticle: a heading over two paragraphs, their lines ragged on the right.
func obArticle(dot func(u, v, ink float64)) {
	for i := range 7 {
		if i == 2 {
			continue
		}
		end, ink := obW-3-7*picHash(float64(i), 31), 0.5
		if i == 0 {
			end, ink = obW-11, 0.95
		}
		for u := 3.0; u <= end; u += 1.2 {
			dot(u, 3+float64(i)*2.1, ink)
		}
	}
}

// obMotion: the standard curve plotted at equal steps of time, close at its ends and
// far apart in its middle, over its two axes and their ticks.
func obMotion(dot func(u, v, ink float64)) {
	const u0, u1, v0, v1 = 3.0, obW - 3, 3.0, obD - 3
	for v := v0; v <= v1+0.01; v += 1.2 {
		dot(u0, v, 0.4)
	}
	for u := u0; u <= u1+0.01; u += 1.2 {
		dot(u, v1, 0.4)
	}
	for u := u0; u <= u1+0.01; u += (u1 - u0) / 6 {
		dot(u, v1+1.3, 0.55)
	}
	for u := u0 + 2.4; u <= u1+0.01; u += 2.4 {
		dot(u, v0, 0.22)
	}
	for i := range 17 {
		x := float64(i) / 16
		dot(u0+(u1-u0)*x, v1-(v1-v0)*picEase(x), 0.95)
	}
}

// obSite: a page with its mark and links, a picture growing darker to the right, and
// three cards.
func obSite(dot func(u, v, ink float64)) {
	for u := 3.0; u <= 6.6; u += 1.2 {
		dot(u, 2.6, 0.95)
	}
	for _, sp := range [][2]float64{{12.6, 15.6}, {16.8, 19.8}, {21, obW - 3}} {
		for u := sp[0]; u <= sp[1]+0.01; u += 1.2 {
			dot(u, 2.6, 0.45)
		}
	}
	for v := 5.0; v <= 10.1; v += 1.2 {
		for u := 3.0; u <= obW-2.99; u += 1.2 {
			dot(u, v, 0.18+0.62*(u-3)/(obW-6))
		}
	}
	for c := range 3 {
		u := 3 + 7.8*float64(c)
		for _, p := range picEven([]picPt{{u, 12.2}, {u + 6.4, 12.2}, {u + 6.4, 16.4}, {u, 16.4}}, 1.25, true) {
			dot(p[0], p[1], 0.55)
		}
	}
}

// obPoster, the favourite: a disc darkest at its middle, a ring round it, a headline
// over its lines, and a palette of three swatches.
func obPoster(dot func(u, v, ink float64)) {
	const cu, cv, cr = 9.5, 9.5, 6.0
	for v := cv - cr; v <= cv+cr+0.01; v += 1.05 {
		for u := cu - cr; u <= cu+cr+0.01; u += 1.05 {
			if d := math.Hypot(u-cu, v-cv); d <= cr {
				dot(u, v, 0.95-0.55*math.Pow(d/cr, 2))
			}
		}
	}
	for _, p := range picEven(picArc(cu, cv, cr+1.8, 0, 2*math.Pi, 48), 1.4, true) {
		dot(p[0], p[1], 0.32)
	}
	for u := 18.0; u <= 25.01; u += 1.0 {
		dot(u, 4, 0.95)
	}
	for i, end := range []float64{24.6, 23.2, 25.2, 21} {
		for u := 18.0; u <= end; u += 1.1 {
			dot(u, 6.5+1.8*float64(i), 0.45)
		}
	}
	for i, ink := range []float64{0.95, 0.62, 0.3} {
		u := 18.4 + 2.6*float64(i)
		for _, q := range [][2]float64{{0, 0}, {1, 0}, {0, 1}, {1, 1}} {
			dot(u+q[0], 14.6+q[1], ink)
		}
	}
}

// onboardJourney is how long, in seconds, the selection takes to reach the terminal and
// the terminal to answer.
const onboardJourney = 1.9

// onboardDots appends the scene's dots t seconds after it first showed and j of the way
// through the second step's journey (0 before it, 1 once done); its still at j under
// less motion.
func onboardDots(t, j float64, still bool, ds []sceneDot) []sceneDot {
	o := onboardScene()
	bob := 0.0
	if still {
		t = 0
	} else {
		bob = 0.5 * math.Sin(2*math.Pi*t/4.2)
	}
	for _, d := range o.still {
		ds = append(ds, d.scene(0))
	}
	for _, d := range o.fav {
		ds = append(ds, d.scene(-bob*o.f.s))
	}
	ds = o.arcDots(t, j, bob, still, ds)
	ds = o.amberDots(j, bob, ds)
	return o.termDots(t, j, still, ds)
}

// obLeave is how far dot order of the selection has come, 0 at the favourite to 1 at
// the terminal, j of the way through the journey: the first leaves at once, the last a
// third of the way on.
func obLeave(j, order float64) float64 { return picEase((j - 0.04 - 0.34*order) / 0.5) }

// arcDots appends the wire and its chevrons:
// faint while it waits, a light running along it now and then; lit under the
// selection as it goes, and brighter once it has gone.
func (o *obScene) arcDots(t, j, bob float64, still bool, ds []sceneDot) []sceneDot {
	f := o.f
	var line []picPt
	for i := range 49 {
		line = append(line, f.of(obArc(float64(i)/48, bob)))
	}
	pts := picEven(line, obPitch, false)
	n := float64(len(pts) - 1)
	alpha := 0.75 + 0.25*picStep((j-0.3)/0.6)
	head, tail := obLeave(j, 0), obLeave(j, 1)
	pass := -1.0
	if !still && j == 0 {
		pass = math.Mod(t, 4.6) / 1.5
	}
	marks := []int{int(0.3 * n), int(0.55 * n), int(0.8 * n)}
	for i, p := range pts {
		if slices.Contains(marks, i+1) {
			continue // room for the chevron ahead
		}
		e, g := float64(i)/n, 0.0
		if pass >= 0 && pass <= 1.2 {
			g += 0.8 * math.Exp(-math.Pow((e-pass)/0.07, 2))
		}
		if j > 0 && j < 1 {
			g += 0.7 * picStep((e-tail)/0.06+1) * (1 - picStep((e-head)/0.06))
		}
		ds = append(ds, sceneDot{x: p[0], y: p[1], r: 0.44, z: 0.45, g: g, a: alpha + 0.4*g})
	}
	for _, i := range marks {
		if i < 1 || i >= len(pts)-1 {
			continue
		}
		tx, ty := pts[i+1][0]-pts[i-1][0], pts[i+1][1]-pts[i-1][1]
		l := math.Hypot(tx, ty)
		tx, ty = tx/l, ty/l
		for _, k := range []float64{-1, 1} {
			for _, d := range []float64{1, 2} {
				ds = append(ds, sceneDot{x: pts[i][0] - 0.8*d*(tx+k*ty), y: pts[i][1] - 0.8*d*(ty-k*tx), r: 0.38, z: 0.45, a: alpha})
			}
		}
	}
	return ds
}

// amberDots appends the selection: each dot on its way from the favourite along the
// arc to its place on the copy, drawn in towards the arc while it travels.
func (o *obScene) amberDots(j, bob float64, ds []sceneDot) []sceneDot {
	f := o.f
	a, b := f.of(obArc(0, bob)), f.of(obArcEnd())
	for _, m := range o.amber {
		e := obLeave(j, m.order)
		from := picPt{m.from[0], m.from[1] - bob*f.s}
		p := from
		switch {
		case e >= 1:
			p = m.to
		case e > 0:
			c, k := f.of(obArc(e, bob)), 1-0.86*math.Sin(math.Pi*e)
			for i := range p {
				p[i] = c[i] + k*picLerp(from[i]-a[i], m.to[i]-b[i], picStep(e))
			}
		}
		w := math.Sin(math.Pi * e)
		ds = append(ds, sceneDot{x: p[0], y: p[1], r: m.r * picLerp(1, 0.8, e) * (1 + 0.35*w), z: 0.7 + 0.3*w, a: 1, amber: true})
	}
	return ds
}

// termDots appends the terminal's cursor, waiting for the selection and then past its
// copy, and its answer, typed once the copy is there.
func (o *obScene) termDots(t, j float64, still bool, ds []sceneDot) []sceneDot {
	blink := 1.0
	if !still {
		blink = 0.55 + 0.45*math.Cos(2*math.Pi*t/1.1)
	}
	before, after := 1-picStep((j-0.66)/0.1), picStep((j-0.84)/0.06)
	for _, d := range o.cursor {
		s := d.scene(0)
		s.a *= blink * before
		ds = append(ds, s)
	}
	for _, d := range o.after {
		s := d.scene(0)
		s.a *= blink * after
		ds = append(ds, s)
	}
	n := float64(len(o.answer))
	for i, d := range o.answer {
		s := d.scene(0)
		if s.a *= picStep((j - 0.84 - 0.14*float64(i)/n) / 0.015); s.a > 0 {
			ds = append(ds, s)
		}
	}
	return ds
}
