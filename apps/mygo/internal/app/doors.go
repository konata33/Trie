package app

import (
	"cmp"
	"math"
	"slices"
	"sync"

	"github.com/egoist/mygo/ui"

	"trie/internal/motion"
	"trie/internal/theme"
)

// A door's drawing (PAGES.md 探索, 门): the thing its kind is, in the
// pictograms' ink dots (DESIGN.md Illustration), seen from above at a 2:1
// slope over a scene doorSceneW × doorSceneH units. A kind's scene lays its
// dots from the back to the front, each solid thing hiding what was laid
// behind it; act, 0 at rest to 1, is how far it has gone into its act under
// the pointer, and fade how strong a pass still is (doorAct).

const doorSceneW, doorSceneH = 200.0, 124.0

const (
	// The box every scene fits its drawing into, centred across, its lowest
	// dot on doorFoot: the row's one line above the names.
	doorFitW, doorFitH = 176.0, 112.0
	doorFoot           = doorSceneH - 5
	// How much of a door's width the scene spans, and the room the drawing
	// keeps from the door's top, in points.
	doorSpan, doorMargin = 0.84, 16
	// Under the drawings: the gap to the name, the name's line, its gap to
	// the door's foot.
	doorUnder = 14 + 20 + 18
)

// doorArtBox is where a door's scene lies on a door w×h: doorSpan of its
// width, centred, the drawings' foot on the row's line above the name;
// smaller where the door is too short for the drawings to keep doorMargin
// from its top.
func doorArtBox(w, h float32) ui.Rect {
	shelf := h - doorUnder
	k := min(w*doorSpan/doorSceneW, (shelf-doorMargin)/doorFitH)
	return ui.Rect{X: (w - doorSceneW*k) / 2, Y: shelf - doorFoot*k, W: doorSceneW * k, H: doorSceneH * k}
}

// doorAct is how a door's drawing stands in its act as the door is lit (on
// 1) or not, the way things with weight move (motion.DoorAct). A state goes
// in and back on the travel spring, turning from where it is at the speed it
// has. A pass runs once from its start at an even pace, and again when the
// door is come back to; left, it runs on while what it moves settles where
// it is, fade going to 0. From the keys the drawing is at the end of its act
// at once; under less motion it keeps its rest and only the light changes.
func (a *App) doorAct(c *ui.Context, b ui.Element, k string, on float32) (act, fade float32) {
	still := a.still(c)
	switch pass := doorPasses[k]; {
	case !pass && still:
		return 0, 1
	case !pass && a.kbd:
		return b.Jump("act", on), 1
	case !pass:
		to := motion.DoorAct
		if on == 0 {
			to = motion.DoorActBack
		}
		return b.AnimateTo("act", on, to), 1
	case still || a.kbd:
		// A pass's end is its rest; the pointer coming starts it from its beginning.
		b.Jump("fade", 0)
		return 0, 0
	}
	fade = b.AnimateTo("fade", on, motion.DoorSettle)
	run := ui.Animation{Duration: motion.DoorPass, Ease: motion.Even}
	act = b.AnimateTo("act", 1, run)
	// The pointer coming onto the door starts a pass from its beginning, whether the last one has settled or not.
	was := ui.Local(b, "on", func() float32 { return on })
	if on == 1 && *was != 1 {
		b.Jump("act", 0)
		act = b.AnimateTo("act", 1, run)
	}
	*was = on
	return act, fade
}

// doorPasses are the kinds whose act is a pass, run through once, rather
// than a state gone into and back out of.
var doorPasses = map[string]bool{"portfolio": true, "motion": true}

// doorLit is how a door's drawing stands: lit light of the way, gone act of
// the way into its act, a pass at fade of its strength.
type doorLit struct{ light, act, fade float32 }

// doorDrawing is kind k's drawing over a box w×h on its door, standing as l
// says.
func doorDrawing(c *ui.Context, k string, w, h float32, l doorLit) {
	ui.Box(c).Absolute().Left(0).Top(0).Size(w, h).Draw(func(p *ui.Painter, r ui.Rect) {
		paintDoor(p, r, doorDots(k, float64(l.act), float64(l.fade)), float64(l.light))
	})
}

// doorDot is one dot of a door's drawing, in scene units: tone from dim (0)
// to the drawing's brightest (1), a its opacity; amber, the one amber part.
type doorDot struct {
	x, y, r, tone, a float64
	amber            bool
}

// paintDoor paints ds over r, lit light of the way: as an icon's, the grey
// goes from icon to text, the amber from icon-fill to the accent.
func paintDoor(p *ui.Painter, r ui.Rect, ds []doorDot, light float64) {
	k := float64(r.W) / doorSceneW
	hi := theme.Icon.Mix(theme.Text, float32(light))
	lo := theme.Muted.Mix(theme.Window, 0.45)
	am := theme.IconFill.Mix(theme.Accent, float32(light))
	for _, d := range ds {
		col := lo.Mix(hi, float32(clamp01(d.tone))).Alpha(float32(clamp01(d.a)))
		if d.amber {
			col = am.Alpha(float32(am.A) / 255 * float32(clamp01(d.a)))
		}
		rad := float32(max(0.3, d.r*k))
		at := ui.Scaling(rad, rad).Then(ui.Translation(r.X+float32(d.x*k), r.Y+float32(d.y*k)))
		p.Transform(at, 0, 0, func() { p.Fill(sceneUnit, col, 1) })
	}
}

var doorScenes = map[string]func(act, fade float64) []doorDot{
	"landing": landingDoor, "portfolio": portfolioDoor, "motion": motionDoor, "type": typeDoor, "brand": brandDoor,
}

// doorDots is kind k's drawing gone act of the way into its act, a pass at
// fade of its strength; at rest and at the end of its act, worked out once.
func doorDots(k string, act, fade float64) []doorDot {
	switch {
	case act == 0 || fade == 0:
		return doorEnds()[k][0]
	case act == 1:
		return doorEnds()[k][1]
	}
	if scene := doorScenes[k]; scene != nil {
		return scene(act, fade)
	}
	return nil
}

var doorEnds = sync.OnceValue(func() map[string][2][]doorDot {
	out := map[string][2][]doorDot{}
	for k, scene := range doorScenes {
		out[k] = [2][]doorDot{scene(0, 1), scene(1, 1)}
	}
	return out
})

// ── the slope and the pieces a scene is laid from

// doorCos and doorSin set a 2:1 slope, along which each axis keeps its
// length on screen.
const doorCos, doorSin = 0.894427191, 0.447213595

// doorIso maps the world onto a scene: x runs down to the right, y down to
// the left, z up; s scene units to a world unit, the world's origin at
// (ox, oy).
type doorIso struct{ s, ox, oy float64 }

func (f doorIso) at(x, y, z float64) picPt {
	return picPt{f.ox + (x-y)*doorCos*f.s, f.oy + (x+y)*doorSin*f.s - z*f.s}
}

// doorFit is the projection that sets the world points ps in the scene as
// large as doorFitW by doorFitH holds them, centred across, standing on
// doorFoot.
func doorFit(ps [][3]float64) doorIso {
	unit := doorIso{s: 1}
	minX, minY, maxX, maxY := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, p := range ps {
		q := unit.at(p[0], p[1], p[2])
		minX, maxX = min(minX, q[0]), max(maxX, q[0])
		minY, maxY = min(minY, q[1]), max(maxY, q[1])
	}
	s := min(doorFitW/(maxX-minX), doorFitH/(maxY-minY))
	return doorIso{s: s, ox: doorSceneW/2 - s*(minX+maxX)/2, oy: doorFoot - s*maxY}
}

// doorCorners adds the corners of the box from (x0, y0, z0) to (x1, y1, z1).
func doorCorners(ps *[][3]float64, x0, y0, z0, x1, y1, z1 float64) {
	for _, x := range []float64{x0, x1} {
		for _, y := range []float64{y0, y1} {
			*ps = append(*ps, [3]float64{x, y, z0}, [3]float64{x, y, z1})
		}
	}
}

// doorHull is the convex hull of ps.
func doorHull(ps []picPt) []picPt {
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

// doorInside tells whether p lies in the convex polygon q, at least m inside
// each edge; a negative m takes in a band round it as well.
func doorInside(p picPt, q []picPt, m float64) bool {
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

// doorScene is a drawing being laid: its projection and its dots so far.
type doorScene struct {
	f  doorIso
	ds []doorDot
}

// Dots along edges and lines: their pitch and radius, in scene units; a
// halftone's grid and its largest dot.
const (
	doorPitch, doorEdge = 2.1, 0.7
	doorStep, doorInk   = 2.55, 1.22
)

func (s *doorScene) dot(p picPt, r, tone, a float64) {
	s.ds = append(s.ds, doorDot{x: p[0], y: p[1], r: r, tone: tone, a: a})
}

func (s *doorScene) amber(p picPt, r, a float64) {
	s.ds = append(s.ds, doorDot{x: p[0], y: p[1], r: r, a: a, amber: true})
}

func (s *doorScene) of(p [3]float64) picPt { return s.f.at(p[0], p[1], p[2]) }

// hide drops what was laid so far inside the hull, m inside its edge.
func (s *doorScene) hide(hull []picPt, m float64) {
	out := s.ds[:0]
	for _, d := range s.ds {
		if !doorInside(picPt{d.x, d.y}, hull, m) {
			out = append(out, d)
		}
	}
	s.ds = out
}

func (s *doorScene) hull(pts ...[3]float64) []picPt {
	var ps []picPt
	for _, p := range pts {
		ps = append(ps, s.of(p))
	}
	return doorHull(ps)
}

func (s *doorScene) boxHull(x0, y0, z0, x1, y1, z1 float64) []picPt {
	var ps [][3]float64
	doorCorners(&ps, x0, y0, z0, x1, y1, z1)
	return s.hull(ps...)
}

// path lays dots pitch apart along the world polyline.
func (s *doorScene) path(pts [][3]float64, pitch, r, tone, a float64, closed bool) {
	var P []picPt
	for _, q := range pts {
		P = append(P, s.of(q))
	}
	for _, p := range picEven(P, pitch, closed) {
		s.dot(p, r, tone, a)
	}
}

// box is a solid box: it hides what lies behind it; its outline is the
// brightest, the edges within it a step fainter.
func (s *doorScene) box(x0, y0, z0, x1, y1, z1, tone float64) {
	s.hide(s.boxHull(x0, y0, z0, x1, y1, z1), -1.1)
	s.path([][3]float64{{x0, y0, z1}, {x1, y0, z1}, {x1, y0, z0}, {x1, y1, z0}, {x0, y1, z0}, {x0, y1, z1}}, doorPitch, doorEdge, tone, 1, true)
	inner := 0.72
	if z1-z0 < 2.5 {
		inner = 0.9 // a thin plate's near edges are nearly its outline
	}
	s.path([][3]float64{{x1, y0, z1}, {x1, y1, z1}, {x0, y1, z1}}, doorPitch, doorEdge*0.85, tone*inner, 1, false)
	if z1-z0 >= 2.5 {
		s.path([][3]float64{{x1, y1, z1}, {x1, y1, z0}}, doorPitch, doorEdge*0.85, tone*inner, 1, false)
	}
}

// slab is a thin plate lying with its top at z over (x0, y0)–(x1, y1), t
// thick; its top is the face returned.
func (s *doorScene) slab(x0, y0, x1, y1, z, t, tone float64) doorFace {
	s.box(x0, y0, z-t, x1, y1, z, tone)
	return doorLying(x0, y0, z)
}

// shadow lays a soft patch of dots on the floor under the footprint,
// densest under it, spilling out by spill but not past the drawing's foot
// or the scene's sides; ink of its full strength.
func (s *doorScene) shadow(x0, y0, x1, y1, spill, step, ink float64) {
	for x := x0 - spill; x <= x1+spill; x += step {
		for y := y0 - spill; y <= y1+spill; y += step {
			k := 1 - math.Hypot(max(x0-x, 0, x-x1)/spill, max(y0-y, 0, y-y1)/spill)
			if p := s.f.at(x, y, 0); k > 0.05 && p[1] <= doorFoot && p[0] >= 1 && p[0] <= doorSceneW-1 {
				s.dot(p, 0.75*k*ink, 0.2, 0.75*k*ink)
			}
		}
	}
}

// doorFace maps a face's own u across and w down onto the world.
type doorFace func(u, w float64) [3]float64

// doorUpright is the face standing in the plane y = y0, facing +y, its
// top-left corner at (x0, z1).
func doorUpright(x0, y0, z1 float64) doorFace {
	return func(u, w float64) [3]float64 { return [3]float64{x0 + u, y0, z1 - w} }
}

// doorLying is the face lying at height z, its far corner at (x0, y0): u
// along x, w along y.
func doorLying(x0, y0, z float64) doorFace {
	return func(u, w float64) [3]float64 { return [3]float64{x0 + u, y0 + w, z} }
}

func (s *doorScene) on(fc doorFace, u, w float64) picPt { return s.of(fc(u, w)) }

// outline lays dots round a rounded rectangle on a face.
func (s *doorScene) outline(fc doorFace, u0, w0, u1, w1, rad, pitch, r, tone, a float64) {
	var P []picPt
	for _, q := range picRoundRect(u0, w0, u1, w1, rad) {
		P = append(P, s.on(fc, q[0], q[1]))
	}
	for _, p := range picEven(P, pitch, true) {
		s.dot(p, r, tone, a)
	}
}

// row is a line of text: dots step apart from u0 to u1 at w.
func (s *doorScene) row(fc doorFace, w, u0, u1, step, r, tone, a float64) {
	for u := u0; u <= u1+0.01; u += step {
		s.dot(s.on(fc, u, w), r, tone, a)
	}
}

// halftone fills a box on a face with dots on a grid step apart, each as
// large and bright as ink(u, w) says, 0 to 1.
func (s *doorScene) halftone(fc doorFace, u0, w0, u1, w1, step, rmax float64, ink func(u, w float64) float64) {
	for w := w0; w <= w1+0.01; w += step {
		for u := u0; u <= u1+0.01; u += step {
			if k := ink(u, w); k > 0.06 {
				s.dot(s.on(fc, u, w), picLerp(0.32, rmax, k), 0.3+0.7*k, 1)
			}
		}
	}
}

// ballInk is a lit ball's ink at (dx, dy) from its centre, in its radii,
// lit from the top left; 0 outside it.
func ballInk(dx, dy float64) float64 {
	d := dx*dx + dy*dy
	if d >= 1 {
		return 0
	}
	return clamp01(0.18 + 0.82*(-0.42*dx-0.5*dy+0.76*math.Sqrt(1-d)))
}

// ── 落地页: a landing page taken apart into its sections, one above
// another, guides running down from the corners of each: on top the first
// screen, its headline, its button in amber and its picture; under it the
// cards; at the bottom the foot. Its act closes the sections up into one
// page: the cards come down onto the foot, and the first screen, a little
// behind, onto the cards; parting, the other way round.

func landingDoor(act, _ float64) []doorDot {
	const W, D, T = 50.0, 32.0, 1.2
	low, high := 13-9*picStep(act/0.75), 13-9*picStep((act-0.25)/0.75)
	var ps [][3]float64
	doorCorners(&ps, 0, 0, 0, W, D, 2*13+T)
	s := &doorScene{f: doorFit(ps)}
	s.shadow(0, 0, W, D, 5, 2.4, 1)
	guides := func(z0, z1 float64) {
		for _, c := range [][2]float64{{W, 0}, {W, D}, {0, D}} {
			s.path([][3]float64{{c[0], c[1], z0}, {c[0], c[1], z1}}, 1.7, 0.38, 0.45, 0.8, false)
		}
	}
	z := T
	f := s.slab(0, 0, W, D, z, T, 0.75)
	for _, w := range []float64{8, 12, 16} {
		s.row(f, w, 5, 22, 2.2, 0.5, 0.5, 0.9)
		s.row(f, w, 28, 40, 2.2, 0.5, 0.5, 0.9)
	}
	guides(z, z+low-T)
	z += low
	f = s.slab(0, 0, W, D, z, T, 0.85)
	for i := range 3 {
		u0, tone := 4+float64(i)*15, 0.25+0.3*float64(i%2)
		s.outline(f, u0, 6, u0+12, 26, 1.2, 2, 0.5, 0.65, 1)
		s.halftone(f, u0+2, 8, u0+10, 15, 2.3, 0.85, func(u, w float64) float64 { return tone })
		s.row(f, 19, u0+2, u0+9, 2, 0.45, 0.55, 1)
		s.row(f, 22.5, u0+2, u0+6, 2, 0.45, 0.55, 1)
	}
	guides(z, z+high-T)
	z += high
	f = s.slab(0, 0, W, D, z, T, 1)
	for i := range 3 {
		s.dot(s.on(f, 3.5+2.6*float64(i), 3.2), 0.85, 0.8, 1)
	}
	s.row(f, 9.5, 4, 26, 2.4, 1.1, 1, 1)
	s.row(f, 13.4, 4, 20, 2.4, 1.1, 1, 1)
	s.row(f, 17, 4, 23, 1.8, 0.45, 0.55, 1)
	for _, w := range []float64{21.5, 23.6} {
		for u := 4.0; u <= 13.7; u += 2.2 {
			s.amber(s.on(f, u, w), 0.95, 1)
		}
	}
	// The picture: a lit ball over a ground.
	s.halftone(f, 28, 5, W-3, D-3, 2.3, 1.1, func(u, w float64) float64 {
		if k := ballInk((u-38)/9, (w-14)/9); k > 0 {
			return k
		}
		if w > 21 {
			return 0.12 + 0.4*(w-21)/8
		}
		return 0
	})
	return s.ds
}

// ── 作品集: works laid out on the floor, three by two, a picture on each;
// the middle one's sun is amber. Its act, a pass, lifts them in turn from
// the far corner: each rises from rest and comes down as softly, its shadow
// on the floor paling as it rises.

func portfolioDoor(act, fade float64) []doorDot {
	const C, R, tw, td, g = 3, 2, 17.0, 13.0, 3.6
	var ps [][3]float64
	doorCorners(&ps, 0, 0, 0, C*tw+(C-1)*g, R*td+(R-1)*g, 12)
	s := &doorScene{f: doorFit(ps)}
	pics := [C * R]func(u, w float64) float64{
		func(u, w float64) float64 { return ballInk((u-8.5)/5.5, (w-6.5)/5.5) },
		func(u, w float64) float64 { // dunes
			if w > 6+1.5*math.Sin(u/2.2) {
				return 0.3 + 0.4*(w-6)/7
			}
			return 0.05
		},
		func(u, w float64) float64 { // stripes
			if int(math.Floor((u+w)/3.4))%2 == 0 {
				return 0.55
			}
			return 0.08
		},
		func(u, w float64) float64 { return 0.15 + 0.6*u/tw },
		func(u, w float64) float64 { // hills under the sun
			if w > 7.5+1.2*math.Sin(u/2.5+1) {
				return 0.3 + 0.4*(w-7.5)/6
			}
			return 0.04
		},
		func(u, w float64) float64 { // a face's oval
			if d := math.Hypot((u-8.5)/6, (w-6.5)/4.5); d < 1 {
				return 0.6 * (1 - d*d)
			}
			return 0.12
		},
	}
	for r := range R {
		for c := range C {
			i := r*C + c
			x0, y0 := float64(c)*(tw+g), float64(r)*(td+g)
			// Its turn comes 0.11 of the pass after the one behind; it rises over 0.28, comes down over 0.39.
			lift := 0.0
			switch t := act - 0.11*float64(c+r); {
			case t > 0 && t < 0.28:
				lift = picStep(t / 0.28)
			case t >= 0.28 && t < 0.67:
				lift = 1 - picStep((t-0.28)/0.39)
			}
			lift *= 6 * fade
			s.shadow(x0, y0, x0+tw, y0+td, 1.6, 2.4, 1-lift/11)
			f := s.slab(x0, y0, x0+tw, y0+td, 1.2+lift, 1.2, 0.95)
			pic := pics[i]
			s.halftone(f, 1.5, 1.5, tw-1.5, td-1.5, 1.85, 0.92, func(u, w float64) float64 { return min(1, 0.12+1.1*pic(u, w)) })
			if i == 4 {
				for w := -4.8; w <= 4.81; w += 1.85 {
					for u := -4.8; u <= 4.81; u += 1.85 {
						if d := u*u + w*w; d <= 24 {
							s.amber(s.on(f, 11+u, 5.2+w), picLerp(1, 0.55, d/24), 1)
						}
					}
				}
			}
		}
	}
	return s.ds
}

// ── 动效: an animation's frames, clear, standing one behind another; in
// each the ball where it was at that moment, taken at equal steps of time,
// close together at either end of its way and far apart in the middle; the
// last frame's ball in amber. Its act, a pass, runs a light through the
// frames from the back at an even pace: a frame lights up over the third of
// a frame before the light comes, and dies away over the 1.8 after it, the
// frames just passed still glowing behind it.

func motionDoor(act, fade float64) []doorDot {
	const W, H, n, gap, R = 32.0, 27.0, 5, 9.0, 4.2
	const lead, trail = 0.35, 1.8
	var ps [][3]float64
	doorCorners(&ps, 0, -(n-1)*gap, 0, W, 0.8, H)
	s := &doorScene{f: doorFit(ps)}
	s.shadow(0, -(n-1)*gap, W, 0.8, 4, 2.4, 1)
	at := act*(n-1+lead+trail) - lead // where the light is, in frames from the back one
	for i := range n {
		e := picEase(float64(i) / (n - 1))
		near := float64(i) / (n - 1)
		light := 0.0
		switch d := at - float64(i); {
		case d > -lead && d <= 0:
			light = fade * picStep(1+d/lead)
		case d > 0 && d < trail:
			light = fade * (1 - d/trail) * (1 - d/trail)
		}
		fc := doorUpright(0, -float64(n-1-i)*gap, H)
		var P []picPt
		for _, q := range picRoundRect(0, 0, W, H, 1.2) {
			P = append(P, s.on(fc, q[0], q[1]))
		}
		for _, p := range picEven(P, doorPitch, true) {
			s.dot(p, doorEdge*(1+0.25*light), picLerp(0.45, 0.95, near)+0.5*light, 1)
		}
		s.row(fc, H-5, 4, W-4, 2.1, 0.38, 0.4, 0.8) // the ball's way across the frame
		c := s.on(fc, 5+e*(W-10), H-5-R)
		rr := R * s.f.s
		s.hide(picEven(picArc(c[0], c[1], rr+0.8, 0, 2*math.Pi, 32), 1, true), 0)
		for v := -rr; v <= rr; v += 2 {
			for u := -rr; u <= rr; u += 2 {
				k := ballInk(u/rr, v/rr)
				if k <= 0.05 {
					continue
				}
				pt := picPt{c[0] + u, c[1] + v}
				if i == n-1 {
					s.amber(pt, picLerp(0.32, 1.05, k)*(1+0.12*light), 1)
				} else {
					s.dot(pt, picLerp(0.3, 1, k), 0.3+0.6*k+0.3*light, 0.5+0.5*near)
				}
			}
		}
	}
	return s.ds
}

// ── 字体: a lowercase a cut from a slab, standing before a card of its
// guides (the baseline, the x-height and their middle, running out past the
// card's edges); the foot of its bowl in amber. Its act fills the bowl.

func typeDoor(act, _ float64) []doorDot {
	const D, CW, CH, G = 5.0, 66.0, 70.0, 58.0 // the slab's depth, the card, the letter's box
	var ps [][3]float64
	doorCorners(&ps, 0, -10, 0, CW, -9, CH)
	doorCorners(&ps, 7, 0, 0, 7+46, D, G)
	ps = append(ps, [3]float64{-5, -9, 8}, [3]float64{CW + 5, -9, 58})
	s := &doorScene{f: doorFit(ps)}
	s.box(0, -10, 0, CW, -9, CH, 0.6)
	for _, z := range []float64{8, 58, 33} {
		s.path([][3]float64{{-5, -9, z}, {CW + 5, -9, z}}, 2.2, 0.5, 0.62, 0.95, false)
	}
	s.shadow(7, -1, 51, D, 5, 2.4, 1)
	glyph := doorGlyph()
	var box [][3]float64
	doorCorners(&box, 7, 0, 8, 7+46, D, G)
	s.hide(s.hull(box...), 2)
	// The slab's depth: dots where the letter, set back, shows past its face.
	for k := 1.0; k <= 4; k++ {
		du, dw := D*k/4*doorCos, -D*k/4*doorSin
		s.halftone(doorUpright(7, D*(1-k/4), G), 0, 0, 46, G, 1.5, 0.55, func(u, w float64) float64 {
			if a, _ := glyph.at(u, w); a > 0.5 {
				if b, _ := glyph.at(u+du, w+dw); b < 0.5 {
					return 0.35 + 0.1*k
				}
			}
			return 0
		})
	}
	fill := 0.3 + 0.7*act
	front := doorUpright(7, D, G)
	for w := 0.0; w <= G; w += 1.55 {
		for u := 0.0; u <= 46; u += 1.55 {
			k, bowl := glyph.at(u, w)
			switch {
			case k < 0.5:
			case bowl > 0.5 && (G-w)/28 < fill:
				s.amber(s.on(front, u, w), 0.66, 1)
			default:
				s.dot(s.on(front, u, w), 0.62, 0.62+0.38*clamp01(1-w/G-0.3*u/46), 1)
			}
		}
	}
	return s.ds
}

// doorStroke is a piece of a letter's stroke, from a to b, w0 to w1 wide.
type doorStroke struct {
	a, b   [2]float64
	w0, w1 float64
}

// doorStrokes are the a's strokes in its own units, x across, y up from the
// baseline, the x-height 50: its stem and tail, its arch; and its bowl,
// thick at its left, thin where it meets the stem.
var doorStrokes = sync.OnceValues(func() (body, bowl []doorStroke) {
	add := func(to *[]doorStroke, pts [][2]float64, w0, w1 float64) {
		for i := 1; i < len(pts); i++ {
			t0, t1 := float64(i-1)/float64(len(pts)-1), float64(i)/float64(len(pts)-1)
			*to = append(*to, doorStroke{pts[i-1], pts[i], picLerp(w0, w1, t0), picLerp(w0, w1, t1)})
		}
	}
	arc := func(cx, cy, rx, ry, a0, a1 float64, n int) [][2]float64 {
		var o [][2]float64
		for i := range n + 1 {
			a := a0 + (a1-a0)*float64(i)/float64(n)
			o = append(o, [2]float64{cx + rx*math.Cos(a), cy + ry*math.Sin(a)})
		}
		return o
	}
	add(&body, [][2]float64{{35, 38}, {35, 6}, {36.5, 2}, {40.5, 0.9}, {43, 2.2}}, 7.4, 3.2)
	add(&body, arc(22, 37, 13, 12.5, 0, math.Pi*0.84, 22), 7, 3.6)
	add(&bowl, arc(22, 15, 13, 13, math.Pi*0.3, math.Pi*0.62, 8), 3.2, 6)
	add(&bowl, arc(22, 15, 13, 13, math.Pi*0.62, math.Pi*1.35, 16), 6, 7.8)
	add(&bowl, arc(22, 15, 13, 13, math.Pi*1.35, math.Pi*1.85, 10), 7.8, 3.4)
	return body, bowl
})

// doorGlyphInk tells how far (gx, gy) lies inside the a, 0 to 1, and inside
// its bowl.
func doorGlyphInk(gx, gy float64) (ink, bowl float64) {
	in := func(strokes []doorStroke) float64 {
		best := 0.0
		for _, sg := range strokes {
			dx, dy := sg.b[0]-sg.a[0], sg.b[1]-sg.a[1]
			t := clamp01(((gx-sg.a[0])*dx + (gy-sg.a[1])*dy) / max(dx*dx+dy*dy, 1e-9))
			w := picLerp(sg.w0, sg.w1, t) / 2
			best = max(best, clamp01((w-math.Hypot(gx-sg.a[0]-t*dx, gy-sg.a[1]-t*dy))/0.8+0.5))
		}
		return best
	}
	body, bowls := doorStrokes()
	ink, bowl = in(body), in(bowls)
	// the terminal's ball, at the arch's end
	tx, ty := 22+13*math.Cos(math.Pi*0.84), 37+12.5*math.Sin(math.Pi*0.84)-1.2
	if d := math.Hypot(gx-tx, gy-ty); d < 4.4 {
		ink = max(ink, clamp01((4.4-d)/0.8+0.5))
	}
	return max(ink, bowl), bowl
}

// doorGlyphGrid is the a sampled on a grid step apart over its box, w down
// from 58 above the baseline.
type doorGlyphGrid struct {
	step      float64
	nu, nw    int
	ink, bowl []float64
}

func (g *doorGlyphGrid) at(u, w float64) (ink, bowl float64) {
	i, j := int(math.Round(u/g.step)), int(math.Round(w/g.step))
	if i < 0 || j < 0 || i >= g.nu || j >= g.nw {
		return 0, 0
	}
	return g.ink[j*g.nu+i], g.bowl[j*g.nu+i]
}

var doorGlyph = sync.OnceValue(func() *doorGlyphGrid {
	g := &doorGlyphGrid{step: 0.5, nu: 95, nw: 119}
	for j := range g.nw {
		for i := range g.nu {
			k, b := doorGlyphInk(float64(i)*g.step, 58-float64(j)*g.step)
			g.ink, g.bowl = append(g.ink, k), append(g.bowl, b)
		}
	}
	return g
})

// ── 品牌: six colour swatches lying fanned out from one pin, each a tone at
// its head, from pale to deep; the top one's is amber, the brand's own. Its
// act opens the fan wider, each gap in turn from the top strip's out, the
// strips beyond riding along.

func brandDoor(act, _ float64) []doorDot {
	const L, Wd, T, n = 44.0, 12.0, 0.8, 6
	// spread is how far strip i has turned from the top one, act of the way open.
	spread := func(i int, act float64) float64 {
		a := 0.0
		for m := range n - 1 - i {
			a += 0.21 + 0.08*picStep((act-0.06*float64(m))/0.76)
		}
		return a
	}
	at := func(i int, spread, l, w float64) [3]float64 {
		ang := -0.15 - spread // from the x axis, towards -y
		dx, dy := math.Cos(ang), math.Sin(ang)
		return [3]float64{dx*l - dy*(w-Wd/2), dy*l + dx*(w-Wd/2), float64(i+1) * T}
	}
	var ps [][3]float64
	for i := range n {
		for _, open := range []float64{0, 1} {
			for _, q := range [][2]float64{{0, 0}, {L, 0}, {L, Wd}, {0, Wd}} {
				ps = append(ps, at(i, spread(i, open), q[0], q[1]))
			}
		}
	}
	s := &doorScene{f: doorFit(ps)}
	s.shadow(-2, -4, 8, 4, 6, 2.4, 1)
	for i := range n {
		turned := spread(i, act)
		corner := func(l, w float64) [3]float64 { return at(i, turned, l, w) }
		s.hide(s.hull(corner(0, 0), corner(L, 0), corner(L, Wd), corner(0, Wd)), -0.7)
		var P [][3]float64
		for _, q := range picRoundRect(0, 0, L, Wd, 1.6) {
			P = append(P, corner(q[0], q[1]))
		}
		s.path(P, doorPitch, doorEdge, 0.95, 1, true)
		strip := func(u, w float64) [3]float64 { return corner(L-u, w) }
		if i == n-1 {
			for u := 2.6; u <= 17; u += 2.1 {
				for w := 2.4; w <= Wd-2.3; w += 2.1 {
					s.amber(s.of(strip(u, w)), 0.92, 1)
				}
			}
		} else {
			tone := []float64{0.18, 0.32, 0.48, 0.64, 0.82}[i]
			s.halftone(strip, 2.6, 2.4, 17, Wd-2.3, 2.1, 1, func(u, w float64) float64 { return tone })
		}
		s.row(strip, 3.4, 21, 30, 1.9, 0.42, 0.55, 1)
		s.row(strip, 6.4, 21, 26, 1.9, 0.42, 0.55, 1)
	}
	for _, q := range picEven(picArc(0, 0, 1.6, 0, 2*math.Pi, 16), 0.9, true) {
		s.dot(s.f.at(q[0], q[1], n*T+1), 0.5, 1, 1)
	}
	return s.ds
}
