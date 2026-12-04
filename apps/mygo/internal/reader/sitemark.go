package reader

import (
	"image"
	"image/draw"
	"math"

	"trie/internal/theme"

	"github.com/egoist/mygo/ui"
)

// A site's icon as a mark draws it, in its own colours, made to sit on the dark page as the site's own dark appearance
// would show it:
//   - an icon that fills its square (an app icon's kind, a touch icon) has its corners rounded, 22% of its side;
//   - a dark icon (most of it darker than #444) that is a shape, a logo on nothing, is drawn light: its lightness
//     turned over, its hues kept, no lighter than the text;
//   - a dark icon that fills its square keeps its colours, and a soft line round it shows its edge, as a dark picture
//     of the body has.
// A site whose icon is not kept shows the web page mark (drawGlobe).

// siteMark is a site's icon as a mark draws it: px, made into img.
type siteMark struct {
	px  *image.NRGBA
	img *ui.Bitmap
	// ring is a dark icon filling its square, whose edge a soft line shows; frame is that square, as parts of the
	// icon's own (0 to 1: left, top, right, bottom), and radius its corners', as a part of its side.
	ring   bool
	frame  [4]float32
	radius float32
}

const (
	tileRadius = 0.22
	// tileFill is how much of its square an icon covers to fill it: a square's outline is a shape, not a tile.
	tileFill = 0.9
	// darkLuminance is the relative luminance (#444) below which a part of an icon is dark; darkShare the part of its
	// opaque pixels that, dark, make the icon dark.
	darkLuminance = 0.058
	darkShare     = 0.6
)

// markOf is src as a mark draws it; nil for an icon with nothing to see. Readers keep what it makes (Reader.siteMark).
func markOf(src image.Image) *siteMark {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return nil
	}
	px := image.NewNRGBA(image.Rect(0, 0, w, h))
	draw.Draw(px, px.Bounds(), src, b.Min, draw.Src)
	// The icon's ink, the room round it left out: a mark is drawn as large as its box, as the app's own marks are.
	var ink image.Rectangle
	for y := range h {
		for x := range w {
			if px.Pix[px.PixOffset(x, y)+3] > 8 {
				ink = ink.Union(image.Rect(x, y, x+1, y+1))
			}
		}
	}
	if ink.Empty() {
		return nil
	}
	if ink != px.Rect {
		c := image.NewNRGBA(image.Rect(0, 0, ink.Dx(), ink.Dy()))
		draw.Draw(c, c.Bounds(), px, ink.Min, draw.Src)
		px, w, h = c, ink.Dx(), ink.Dy()
	}
	minX, minY, maxX, maxY := w, h, -1, -1
	opaque, dark := 0, 0
	for y := range h {
		for x := range w {
			i := px.PixOffset(x, y)
			if px.Pix[i+3] < 128 {
				continue
			}
			opaque++
			minX, minY, maxX, maxY = min(minX, x), min(minY, y), max(maxX, x), max(maxY, y)
			if luminance(px.Pix[i], px.Pix[i+1], px.Pix[i+2]) < darkLuminance {
				dark++
			}
		}
	}
	m := &siteMark{}
	if opaque == 0 {
		// Faint all over: drawn as it is, if there is anything to see.
		for i := 3; i < len(px.Pix); i += 4 {
			if px.Pix[i] != 0 {
				m.px, m.img = px, ui.NewBitmap(px)
				return m
			}
		}
		return nil
	}
	bw, bh := maxX-minX+1, maxY-minY+1
	solid := func(x0, y0 int) bool { // the 3 × 3 pixels from x0, y0 are all but opaque
		for y := y0; y < y0+3; y++ {
			for x := x0; x < x0+3; x++ {
				if x < 0 || y < 0 || x >= w || y >= h || px.Pix[px.PixOffset(x, y)+3] < 230 {
					return false
				}
			}
		}
		return true
	}
	aspect := float32(bw) / float32(bh)
	tile := bw >= 8 && bh >= 8 && aspect > 0.8 && aspect < 1.25 && float32(opaque) >= tileFill*float32(bw*bh) &&
		solid(minX, minY) && solid(maxX-2, minY) && solid(minX, maxY-2) && solid(maxX-2, maxY-2)
	isDark := float32(dark) >= darkShare*float32(opaque)
	switch {
	case tile:
		r := tileRadius * float32(min(bw, bh))
		roundCorners(px, minX, minY, bw, bh, r)
		m.ring = isDark
		m.frame = [4]float32{float32(minX) / float32(w), float32(minY) / float32(h), float32(maxX+1) / float32(w), float32(maxY+1) / float32(h)}
		m.radius = tileRadius
	case isDark:
		lighten(px)
	}
	m.px, m.img = px, ui.NewBitmap(px)
	return m
}

// draw draws the mark in box.
func (m *siteMark) draw(p *ui.Painter, box ui.Rect) {
	p.Image(m.img, box, ui.Contain)
	if m.ring {
		// The icon as Contain lays it in box, and the square it fills within it.
		w, h := float32(m.px.Rect.Dx()), float32(m.px.Rect.Dy())
		k := min(box.W/w, box.H/h)
		in := ui.Rect{X: box.X + (box.W-w*k)/2, Y: box.Y + (box.H-h*k)/2, W: w * k, H: h * k}
		f := ui.Rect{X: in.X + m.frame[0]*in.W, Y: in.Y + m.frame[1]*in.H, W: (m.frame[2] - m.frame[0]) * in.W, H: (m.frame[3] - m.frame[1]) * in.H}
		p.Stroke(ui.Rect{X: f.X + .5, Y: f.Y + .5, W: f.W - 1, H: f.H - 1}, theme.Line, m.radius*min(f.W, f.H)-.5, 1)
	}
}

// luminance is the relative luminance of an sRGB colour.
func luminance(r, g, b uint8) float64 {
	lin := func(v uint8) float64 {
		c := float64(v) / 255
		if c <= 0.04045 {
			return c / 12.92
		}
		return math.Pow((c+0.055)/1.055, 2.4)
	}
	return 0.2126*lin(r) + 0.7152*lin(g) + 0.0722*lin(b)
}

// roundCorners leaves out of px what lies past corners of radius r of the square from x0, y0, w by h, its edges
// softened over a pixel.
func roundCorners(px *image.NRGBA, x0, y0, w, h int, r float32) {
	for y := y0; y < y0+h; y++ {
		for x := x0; x < x0+w; x++ {
			// The centre of the corner's arc the pixel lies against, if it lies in a corner.
			cx, cy := float32(x)+.5, float32(y)+.5
			ax, ay := cx, cy
			left, top := float32(x0)+r, float32(y0)+r
			right, bottom := float32(x0+w)-r, float32(y0+h)-r
			switch {
			case cx < left:
				ax = left
			case cx > right:
				ax = right
			}
			switch {
			case cy < top:
				ay = top
			case cy > bottom:
				ay = bottom
			}
			if ax == cx || ay == cy {
				continue
			}
			d := float32(math.Hypot(float64(cx-ax), float64(cy-ay)))
			cover := max(0, min(1, r+.5-d))
			i := px.PixOffset(x, y)
			px.Pix[i+3] = uint8(float32(px.Pix[i+3])*cover + .5)
		}
	}
}

// lighten turns the lightness of px over, its hues and their strength kept, no lighter than the text: a black logo is
// light, as a site's dark appearance draws it.
func lighten(px *image.NRGBA) {
	_, _, top := rgbToHSL(theme.Text.R, theme.Text.G, theme.Text.B)
	for i := 0; i+3 < len(px.Pix); i += 4 {
		if px.Pix[i+3] == 0 {
			continue
		}
		h, s, l := rgbToHSL(px.Pix[i], px.Pix[i+1], px.Pix[i+2])
		px.Pix[i], px.Pix[i+1], px.Pix[i+2] = hslToRGB(h, s, min(1-l, top))
	}
}

func rgbToHSL(r8, g8, b8 uint8) (h, s, l float64) {
	r, g, b := float64(r8)/255, float64(g8)/255, float64(b8)/255
	hi, lo := max(r, g, b), min(r, g, b)
	l = (hi + lo) / 2
	if hi == lo {
		return 0, 0, l
	}
	d := hi - lo
	if l > 0.5 {
		s = d / (2 - hi - lo)
	} else {
		s = d / (hi + lo)
	}
	switch hi {
	case r:
		h = (g - b) / d
		if g < b {
			h += 6
		}
	case g:
		h = (b-r)/d + 2
	default:
		h = (r-g)/d + 4
	}
	return h / 6, s, l
}

func hslToRGB(h, s, l float64) (uint8, uint8, uint8) {
	if s == 0 {
		v := uint8(math.Round(l * 255))
		return v, v, v
	}
	q := l * (1 + s)
	if l >= 0.5 {
		q = l + s - l*s
	}
	p := 2*l - q
	hue := func(t float64) uint8 {
		t -= math.Floor(t)
		var v float64
		switch {
		case t < 1.0/6:
			v = p + (q-p)*6*t
		case t < 0.5:
			v = q
		case t < 2.0/3:
			v = p + (q-p)*(2.0/3-t)*6
		default:
			v = p
		}
		return uint8(math.Round(max(0, min(1, v)) * 255))
	}
	return hue(h + 1.0/3), hue(h), hue(h - 1.0/3)
}

// drawHash draws the mark of a link within the page in box, in c: a hash, the sign of a place on a page, in the
// globe's strokes.
func drawHash(p *ui.Painter, box ui.Rect, c ui.Color) {
	w := max(1, box.W*0.075)
	at := func(x, y float32) (float32, float32) { return box.X + x*box.W, box.Y + y*box.H }
	line := func(x0, y0, x1, y1 float32) {
		ax, ay := at(x0, y0)
		bx, by := at(x1, y1)
		p.StrokePath((&ui.Path{}).MoveTo(ax, ay).LineTo(bx, by), w, c)
	}
	line(0.43, 0.14, 0.33, 0.86)
	line(0.67, 0.14, 0.57, 0.86)
	line(0.18, 0.37, 0.82, 0.37)
	line(0.18, 0.63, 0.82, 0.63)
}

// drawGlobe draws the web page mark in box, in c: a globe's outline, a meridian and the equator, the mark a site whose
// icon is not kept shows.
func drawGlobe(p *ui.Painter, box ui.Rect, c ui.Color) {
	w := max(1, box.W*0.075)
	r := box.W*0.42 - w/2
	cx, cy := box.X+box.W/2, box.Y+box.H/2
	ellipse := func(rx, ry float32) *ui.Path {
		const k = 0.5523
		return (&ui.Path{}).MoveTo(cx+rx, cy).CubeTo(cx+rx, cy+ry*k, cx+rx*k, cy+ry, cx, cy+ry).
			CubeTo(cx-rx*k, cy+ry, cx-rx, cy+ry*k, cx-rx, cy).CubeTo(cx-rx, cy-ry*k, cx-rx*k, cy-ry, cx, cy-ry).
			CubeTo(cx+rx*k, cy-ry, cx+rx, cy-ry*k, cx+rx, cy).Close()
	}
	p.StrokePath(ellipse(r, r), w, c)
	p.StrokePath(ellipse(r*0.42, r), w, c)
	p.StrokePath((&ui.Path{}).MoveTo(cx-r, cy).LineTo(cx+r, cy), w, c)
}
