package app

import (
	"cmp"
	"crypto/sha1"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"image"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"weak"

	"github.com/egoist/mygo/ui"

	"trie/internal/fetch"
	"trie/internal/library"
	"trie/internal/locales"
	"trie/internal/motion"
	"trie/internal/theme"
)

// A work's facts, after its words: a colophon of labelled rows between hairlines. Its colours nested as they cover its
// first screen, its typefaces each set in its own face, what it is built with, and the jury's marks against its overall score.

const (
	factsLabel      = 96  // the rows' names' column
	paletteSquare   = 120 // the nested squares' side
	paletteKeyLine  = 20  // a line of the colours' key
	paletteKeyWidth = 156
)

var (
	score = regexp.MustCompile(`^(.+?)\s+(\d+(?:\.\d+)?)$`)
	// hexColor is a palette value as a colour value, its name after it when the gallery gives one ("#7DA4DF (Chetwode
	// Blue)").
	hexColor = regexp.MustCompile(`^(#[\da-fA-F]{3}(?:[\da-fA-F]{3})?)(?:\s*\(.*\))?$`)
)

// creditOrder is the facts shown after the colours, in their order; a gallery's awards (a gallery of the day's every
// entry is one), categories, tags, styles and features are left out.
var creditOrder = []string{"字体", "技术", "评分"}

type workFact struct {
	label  string
	values []string
}

// workCredits is the work's facts shown after its colours.
func workCredits(w *library.GalleryWork) (credits []workFact) {
	for _, label := range creditOrder {
		for _, f := range w.Facts {
			if f.Label == label && len(f.Values) > 0 {
				credits = append(credits, workFact{label, f.Values})
				break
			}
		}
	}
	return credits
}

// givenColours is the leading paletteMost colours the gallery gives as values, in capitals and six digits; its colour
// words ("White", "Colorful") are left, as the first screen tells them better.
func givenColours(w *library.GalleryWork) (hexes []string) {
	for _, f := range w.Facts {
		if f.Label != "配色" {
			continue
		}
		for _, v := range f.Values {
			m := hexColor.FindStringSubmatch(v)
			if m == nil {
				continue
			}
			v = strings.ToUpper(m[1])
			if len(v) == 4 {
				v = string([]byte{'#', v[1], v[1], v[2], v[2], v[3], v[3]})
			}
			if !slices.Contains(hexes, v) && len(hexes) < paletteMost {
				hexes = append(hexes, v) // its leading colours: more would leave no room for their values on the band
			}
		}
		break
	}
	return hexes
}

// firstScreen is the picture a work's colours are measured on: its own first screen, or else its first shot.
func firstScreen(w *library.GalleryWork) *string {
	if w.Poster != nil && strings.HasPrefix(*w.Poster, "data:image/") {
		return w.Poster
	}
	for _, s := range w.Sections {
		if s.Image != nil && strings.HasPrefix(*s.Image, "data:image/") {
			return s.Image
		}
	}
	return nil
}

// hasWorkFacts reports whether a work has anything for workFacts to show.
func hasWorkFacts(w *library.GalleryWork) bool {
	return len(givenColours(w)) > 0 || firstScreen(w) != nil || len(workCredits(w)) > 0
}

// workColour is one of a work's colours, with the share of its first screen it covers; shares are 0 until measured.
type workColour struct {
	hex   string
	c     ui.Color
	share float64
}

// The palette measured: the colours the gallery gives keep their values and take the pixels near them; the screen's
// other colours, merged where close, join them if they cover enough of it, then the small ones that stand apart, up to
// six in all.
const (
	paletteMost   = 6
	paletteNear   = 20.0  // CIE76 ΔE within which a pixel is a colour the gallery gives
	paletteMerge  = 16.0  // within which two of the screen's own colours are one
	paletteLeast  = 0.03  // the share one of the screen's own colours needs to show
	paletteAccent = 0.004 // the share a small colour needs to show, if it stands apart
	paletteApart  = 24.0  // the ΔE a small colour keeps from every colour shown
	paletteMix    = 10.0  // within which of the mixes of two colours shown a small colour is their soft edge
	paletteSide   = 200   // the pixels measured across the picture
)

type labColour struct{ l, a, b float64 }

func toLab(r, g, b uint8) labColour {
	lin := func(v uint8) float64 {
		s := float64(v) / 255
		if s <= 0.04045 {
			return s / 12.92
		}
		return math.Pow((s+0.055)/1.055, 2.4)
	}
	R, G, B := lin(r), lin(g), lin(b)
	x := (0.4124*R + 0.3576*G + 0.1805*B) / 0.95047
	y := 0.2126*R + 0.7152*G + 0.0722*B
	z := (0.0193*R + 0.1192*G + 0.9505*B) / 1.08883
	f := func(t float64) float64 {
		if t > 0.008856 {
			return math.Cbrt(t)
		}
		return 7.787*t + 16.0/116
	}
	return labColour{116*f(y) - 16, 500 * (f(x) - f(y)), 200 * (f(y) - f(z))}
}

func (p labColour) dist(q labColour) float64 {
	return math.Sqrt((p.l-q.l)*(p.l-q.l) + (p.a-q.a)*(p.a-q.a) + (p.b-q.b)*(p.b-q.b))
}

// toward is how far p is from the nearest of the mixes of a and b.
func (p labColour) toward(a, b labColour) float64 {
	dl, da, db := b.l-a.l, b.a-a.a, b.b-a.b
	t := 0.0
	if n := dl*dl + da*da + db*db; n > 0 {
		t = min(1, max(0, ((p.l-a.l)*dl+(p.a-a.a)*da+(p.b-a.b)*db)/n))
	}
	return p.dist(labColour{a.l + t*dl, a.a + t*da, a.b + t*db})
}

// measureColours is the work's palette as its first screen shows it: given's colours and the screen's own, largest
// share first, the shares adding up to 1. Without a picture it is given's colours, unmeasured.
func measureColours(given []string, img image.Image) []workColour {
	type group struct {
		lab     labColour
		n       int
		r, g, b int // sums, for the screen's own colours' value
		hex     string
	}
	anchors := make([]*group, len(given))
	for i, h := range given {
		c := ui.Hex(h)
		anchors[i] = &group{lab: toLab(c.R, c.G, c.B), hex: h}
	}
	if img == nil {
		out := make([]workColour, len(given))
		for i, h := range given {
			out[i] = workColour{hex: h, c: ui.Hex(h)}
		}
		return out
	}
	// Pixels in bins of 5 bits a channel, each bin a mean colour.
	bins := map[int]*group{}
	bd := img.Bounds()
	step := max(1, bd.Dx()/paletteSide)
	total := 0
	for y := bd.Min.Y; y < bd.Max.Y; y += step {
		for x := bd.Min.X; x < bd.Max.X; x += step {
			r, g, b, _ := img.At(x, y).RGBA()
			r8, g8, b8 := int(r>>8), int(g>>8), int(b>>8)
			k := r8>>3<<10 | g8>>3<<5 | b8>>3
			bin := bins[k]
			if bin == nil {
				bin = &group{}
				bins[k] = bin
			}
			bin.n++
			bin.r, bin.g, bin.b = bin.r+r8, bin.g+g8, bin.b+b8
			total++
		}
	}
	if total == 0 {
		return measureColours(given, nil)
	}
	sorted := make([]*group, 0, len(bins))
	for _, bin := range bins {
		bin.lab = toLab(uint8(bin.r/bin.n), uint8(bin.g/bin.n), uint8(bin.b/bin.n))
		sorted = append(sorted, bin)
	}
	slices.SortFunc(sorted, func(p, q *group) int { return cmp.Compare(q.n, p.n) })
	nearest := func(gs []*group, l labColour) (*group, float64) {
		var best *group
		d := math.Inf(1)
		for _, g := range gs {
			if e := g.lab.dist(l); e < d {
				best, d = g, e
			}
		}
		return best, d
	}
	var own []*group
	for _, bin := range sorted {
		if g, d := nearest(anchors, bin.lab); d < paletteNear {
			g.n += bin.n
			continue
		}
		if g, d := nearest(own, bin.lab); d < paletteMerge {
			// The larger keeps its place; the mean moves by the pixels' weight.
			k := float64(bin.n) / float64(g.n+bin.n)
			g.lab = labColour{g.lab.l + (bin.lab.l-g.lab.l)*k, g.lab.a + (bin.lab.a-g.lab.a)*k, g.lab.b + (bin.lab.b-g.lab.b)*k}
			g.n, g.r, g.g, g.b = g.n+bin.n, g.r+bin.r, g.g+bin.g, g.b+bin.b
			continue
		}
		own = append(own, &group{lab: bin.lab, n: bin.n, r: bin.r, g: bin.g, b: bin.b})
	}
	slices.SortFunc(own, func(p, q *group) int { return cmp.Compare(q.n, p.n) })
	kept := slices.Clone(anchors)
	keep := func(g *group) {
		g.hex = fmt.Sprintf("#%02X%02X%02X", g.r/g.n, g.g/g.n, g.b/g.n)
		kept = append(kept, g)
	}
	var small []*group
	for _, g := range own {
		if len(kept) < paletteMost && float64(g.n)/float64(total) >= paletteLeast {
			keep(g)
		} else {
			small = append(small, g)
		}
	}
	// Then the small colours that stand apart, an accent or the words' ink, largest first; not the mixes of two kept
	// colours that their soft edges make.
	for _, g := range small {
		if len(kept) >= paletteMost || float64(g.n)/float64(total) < paletteAccent {
			break
		}
		apart := true
		for i, p := range kept {
			if g.lab.dist(p.lab) < paletteApart {
				apart = false
			}
			for _, q := range kept[i+1:] {
				if g.lab.toward(p.lab, q.lab) < paletteMix {
					apart = false
				}
			}
		}
		if apart {
			keep(g)
		}
	}
	sum := 0
	for _, g := range kept {
		sum += g.n
	}
	out := make([]workColour, 0, len(kept))
	for _, g := range kept {
		share := 0.0
		if sum > 0 {
			share = float64(g.n) / float64(sum)
		}
		out = append(out, workColour{hex: g.hex, c: ui.Hex(g.hex), share: share})
	}
	slices.SortStableFunc(out, func(p, q workColour) int { return cmp.Compare(q.share, p.share) })
	return out
}

// percents is each colour's share in whole percents that add up to 100, the largest remainders rounded up.
func percents(cols []workColour) []int {
	out, rest := make([]int, len(cols)), 100
	order := make([]int, len(cols))
	for i, c := range cols {
		out[i] = int(c.share * 100)
		rest -= out[i]
		order[i] = i
	}
	frac := func(i int) float64 { return cols[i].share*100 - float64(out[i]) }
	slices.SortStableFunc(order, func(i, j int) int { return cmp.Compare(frac(j), frac(i)) })
	for k := 0; k < rest && k < len(order); k++ {
		out[order[k]]++
	}
	return out
}

// workPalette is a work's colours as measured on one first screen.
type workPalette struct {
	colours []workColour
	done    bool
}

// workColours is the work's palette: the gallery's colours at once, measured on its first screen off the window's
// thread, once a first screen and the gallery's colours.
func (a *App) workColours(w *library.GalleryWork) []workColour {
	given, shot := givenColours(w), firstScreen(w)
	if shot == nil {
		return measureColours(given, nil)
	}
	key := shotSum(shot) + "\x00" + strings.Join(given, ",")
	if a.palettes == nil {
		a.palettes = map[string]*workPalette{}
	}
	p, ok := a.palettes[key]
	if !ok {
		p = &workPalette{}
		a.palettes[key] = p
		data := *shot
		a.do(func() func() {
			var img image.Image
			if _, b64, ok := strings.Cut(data, ";base64,"); ok {
				if b, err := base64.StdEncoding.DecodeString(b64); err == nil {
					img = decodeAny(b)
				}
			}
			cols := measureColours(given, pageTop(img))
			return func() { p.colours, p.done = cols, true }
		})
	}
	if !p.done {
		return measureColours(given, nil)
	}
	return p.colours
}

// shotSums are the digests of the first screens workColours measured, by the string each is held in, worked out once a
// string as a page builds again and again: weak, they keep no picture.
var shotSums = map[weak.Pointer[string]]string{}

// shotSum is the digest of the picture shot holds.
func shotSum(shot *string) string {
	k := weak.Make(shot)
	if s, ok := shotSums[k]; ok {
		return s
	}
	sum := sha1.Sum([]byte(*shot))
	s := hex.EncodeToString(sum[:])
	shotSums[k] = s
	return s
}

// workFacts is the work's colophon between two hairlines: a row for each kind of fact, its name in a narrow column on
// the baseline of the row's first words, the rows apart by space alone. It returns its top and bottom margins, which
// collapse with the body's: 40 clear of the words before it.
func (a *App) workFacts(c *ui.Context, w *library.GalleryWork) (top, bottom float32) {
	colours, credits := a.workColours(w), workCredits(w)
	if len(colours) == 0 && len(credits) == 0 {
		return 0, 0
	}
	ui.Column(c.Key("facts")).FillWidth().Font(theme.Sans).Role(ui.RoleGroup).Label(locales.WorkDetails()).Children(func() {
		ui.Box(c.Key("top")).FillWidth().Height(1).Background(theme.Line).AccessHidden(true)
		ui.Column(c.Key("rows")).FillWidth().Padding(24, 0, 24, 0).Gap(32).Children(func() {
			// at is where a row's name sits when the row's first words are not its first line: that far down, on
			// a line of 12 like its own.
			row := func(label string, at float32, body func()) { factRow(c, label, at, body) }
			if len(colours) > 0 {
				row(locales.WorkPalette(), (paletteKeyLine-16)/2, func() { a.workPalette(c, colours) })
			}
			for _, f := range credits {
				switch f.label {
				case "字体":
					row(storedText(f.label), -1, func() { a.workFaces(c, f.values) })
				case "技术":
					row(storedText(f.label), -1, func() { workTech(c, f.values) })
				case "评分":
					row(storedText(f.label), -1, func() { a.workScore(c, f.values) })
				}
			}
		})
		ui.Box(c.Key("bottom")).FillWidth().Height(1).Background(theme.Line).AccessHidden(true)
	})
	return 40, 0
}

// factRow is a row of a colophon: its name in a narrow column, on the baseline of the row's first words, or at down
// from its top when those are not its first line (on a line of 12 like its own, -1 for the baseline); its body beside it.
func factRow(c *ui.Context, label string, at float32, body func()) {
	ui.Row(c.Key("row:" + label)).FillWidth().AlignItems(ui.Baseline).Role(ui.RoleGroup).Label(label).Children(func() {
		name := ui.Text(c, label).Width(factsLabel).Shrink(0).FontSize(theme.Label).LineHeight(16.0 / 12).TextColor(theme.Muted).
			NoWrap().AccessHidden(true)
		if at >= 0 {
			name.AlignSelf(ui.Start).Margin(at, 0, 0, 0)
		}
		ui.Column(c.Key("body")).Grow(1).MinWidth(0).Children(body)
	})
}

// swatchEdge is the hairline round a colour that would otherwise melt into the window's dark, or glare off it: light
// round the darkest, dark round the lightest; none for the rest.
func swatchEdge(c ui.Color) (ui.Color, bool) {
	switch l := toLab(c.R, c.G, c.B).l; {
	case l < 15:
		return theme.SwatchEdgeDark, true
	case l > 90:
		return theme.SwatchEdgeLight, true
	}
	return ui.Color{}, false
}

// workPalette is the work's colours: nested squares, the colour that covers most of its first screen outside and each
// next one inside the last, and beside them a key of each colour's value and share. Pointing at a colour in either
// leaves its square alone and lights its value; a click, or Enter or Space on its value, copies the value and says so
// in its place for a while.
func (a *App) workPalette(c *ui.Context, cols []workColour) {
	measured := cols[0].share > 0
	shares := percents(cols)
	host := ui.Row(c.Key("palette")).FillWidth().Gap(28).AlignItems(ui.Start)
	lit := ui.Local(host, "lit", func() int { return -1 })
	type copyAt struct {
		i  int
		at time.Time
	}
	copied := ui.Local(host, "copied", func() copyAt { return copyAt{i: -1} })
	held := -1
	if left := motion.Copied - c.Now().Sub(copied.at); copied.i >= 0 && left > 0 {
		held = copied.i
		c.After(left)
	}
	take := func(i int) {
		c.Services().WriteClipboard(cols[i].hex)
		*copied = copyAt{i, c.Now()}
	}
	next := -1
	host.Children(func() {
		// Each square a step smaller than the one round it, sitting low in it: a quarter of the step below it, half
		// each side, three quarters above; the innermost two fifths of the outermost.
		ui.Box(c.Key("squares")).Size(paletteSquare, paletteSquare).Shrink(0).AccessHidden(true).Children(func() {
			step := float32(0)
			if len(cols) > 1 {
				step = paletteSquare * 0.6 / float32(len(cols)-1)
			}
			x, y, side := float32(0), float32(0), float32(paletteSquare)
			for i, col := range cols {
				radius := float32(6)
				if i > 0 {
					x, y, side, radius = x+step/2, y+step*3/4, side-step, 3
				}
				sq := ui.Box(c.Key(i)).Absolute().Left(x).Top(y).Size(side, side).Radius(radius).Cursor(ui.CursorPointer)
				sq.Background(sq.AnimateColor("fill", col.c, a.ease(motion.FadeIn)))
				if edge, ok := swatchEdge(col.c); ok && i == 0 {
					sq.InsetShadow(0, 0, 0, 1, edge)
				}
				if sq.Hovered() {
					next = i // the innermost under the pointer, drawn last
				}
				if sq.Clicked() {
					take(i)
				}
				// The rest all but gone, so that the one pointed at stands alone where it sits.
				dim := float32(1)
				if *lit >= 0 && *lit != i {
					dim = 0.1
				}
				sq.Opacity(sq.AnimateTo("dim", dim, a.ease(motion.FadeIn)))
			}
		})
		ui.Column(c.Key("key")).Width(paletteKeyWidth).Children(func() {
			for i, col := range cols {
				label := locales.WorkCopyColor(col.hex)
				if measured {
					label = locales.WorkCopyColorShare(col.hex, sharePercent(shares[i]))
				}
				b := ui.ButtonBase(c.Key("c" + strconv.Itoa(i))).Label(label).Row().Height(paletteKeyLine).Gap(10).AlignItems(ui.Center).
					Radius(4).FocusRing(false).Cursor(ui.CursorPointer)
				if b.FocusVisible() {
					b.FocusRing(true).FocusRingOffset(2)
				}
				if b.Hovered() || b.FocusVisible() {
					next = i
				}
				if b.Clicked() {
					take(i)
				}
				on := *lit == i || held == i
				b.Children(func() {
					dot := ui.Box(c.Key("chip")).Size(12, 12).Radius(3).Background(col.c).Shrink(0)
					if edge, ok := swatchEdge(col.c); ok {
						dot.InsetShadow(0, 0, 0, 1, edge)
					}
					value := ui.Text(c, col.hex).Font(theme.Mono)
					if held == i {
						value = ui.Text(c, locales.CommonCopied())
					}
					value.Grow(1).FontSize(theme.Label).LineHeight(16.0 / 12).NoWrap().
						TextColor(value.AnimateColor("ink", map[bool]ui.Color{true: theme.Text, false: theme.Text2}[on], a.ease(motion.FadeIn)))
					if measured {
						ui.Text(c, sharePercent(shares[i])).Width(36).TextAlign(ui.End).FontSize(theme.Label).LineHeight(16.0 / 12).
							FontFeatures(theme.Numbers).TextColor(theme.Muted).NoWrap()
					}
				})
				a.tip(c, b, locales.WorkCopyColorTip(), false)
			}
		})
	})
	if next != *lit {
		*lit = next
		c.AnimationFrame()
	}
}

// sharePercent writes a share in whole percents; a colour that shows but covers less than one is under 1%.
func sharePercent(p int) string {
	if p < 1 {
		return "<1%"
	}
	return strconv.Itoa(p) + "%"
}

// faceSample is what a face sets after its name: the letters and figures that tell one face from another.
const faceSample = "Aa 123"

// workFaces is the work's typefaces side by side on one baseline: a face the app has, its name and a sample set in
// it at 20, coming in out of a blur if it came late; a face it has not, its name alone, smaller and quieter, in the
// app's face, so that only what is shown in its own face looks it.
func (a *App) workFaces(c *ui.Context, names []string) {
	ui.Row(c.Key("faces")).FillWidth().Wrap().GapX(32).GapY(12).AlignItems(ui.Baseline).Children(func() {
		for _, name := range names {
			f := a.faceOf(name)
			if f.family == "" {
				ui.Text(c, name).FontSize(theme.Item).LineHeight(20.0 / 15).TextColor(theme.Text2).NoWrap()
				continue
			}
			face := ui.Row(c.Key(name)).AlignItems(ui.Baseline).Gap(12).Font(f.family).FontSize(theme.Subtitle).LineHeight(28.0 / 20).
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

// face is a typeface a gallery names as the app has it: the family to set it in, "" while it has none; came is when a
// face from the network was registered, for it to come in.
type face struct {
	family string
	at     time.Time
}

// systemFaces are names galleries give the system's own face, the app's.
var systemFaces = map[string]bool{"san francisco": true, "sf pro": true, "sf pro display": true, "sf pro text": true,
	"-apple-system": true, "system-ui": true, "apple system": true}

// faceOf is the face for the typeface a gallery names: the app's own for the system's, the desktop's where it has one
// by that name, else one kept from an earlier visit, else one asked of Google Fonts, cut to the name's letters (a few
// KB), kept in the library's folder; a face nobody has stays "", the name set in the app's.
func (a *App) faceOf(name string) *face {
	key := strings.ToLower(strings.TrimSpace(name))
	if f, ok := a.faces[key]; ok {
		return f
	}
	if a.faces == nil {
		a.faces = map[string]*face{}
	}
	f := &face{}
	a.faces[key] = f
	if systemFaces[key] {
		f.family = theme.Sans
		return f
	}
	for _, fam := range ui.FontFamilies() {
		if !fam.Registered && strings.EqualFold(fam.Name, key) {
			f.family = fam.Name
			return f
		}
	}
	slug := faceSlug(key)
	family, file := "trie-face-"+slug, filepath.Join(a.opt.DataDir, "faces", slug+".ttf")
	if data, err := os.ReadFile(file); err == nil {
		if ui.RegisterFont(data, family) == nil {
			now := time.Now()
			os.Chtimes(file, now, now) // used last, for keepNewest
			f.family = family
			return f
		}
		os.Remove(file) // kept broken: asked for afresh
	}
	if a.opt.Thumbs != nil || a.warming {
		return f // the tests' stand-in: nothing from the network
	}
	a.do(func() func() {
		data := googleFace(name)
		if data == nil || ui.RegisterFont(data, family) != nil {
			return nil
		}
		if keepFile(filepath.Dir(file), file, data) == nil {
			keepNewest(filepath.Dir(file), "*.ttf", facesKept)
		}
		return func() { f.family, f.at = family, time.Now() }
	})
	return f
}

// faceSlug is what a face asked for by its name, key (lower case, trimmed), is kept and registered as: the name's
// letters and figures, the rest as -, and a digest of the whole name, as names apart in the rest alone share the rest.
func faceSlug(key string) string {
	sum := sha1.Sum([]byte(key))
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			return r
		}
		return '-'
	}, key) + "-" + hex.EncodeToString(sum[:4])
}

// facesKept is how many typefaces the library's folder keeps, those used last; a face let go is asked for again when
// a work names it. Each is a few KB.
const facesKept = 64

// keepNewest removes the files matching pattern in dir past the n modified last.
func keepNewest(dir, pattern string, n int) {
	files, err := filepath.Glob(filepath.Join(dir, pattern))
	if err != nil || len(files) <= n {
		return
	}
	at := map[string]time.Time{}
	for _, f := range files {
		if info, err := os.Stat(f); err == nil {
			at[f] = info.ModTime()
		}
	}
	slices.SortFunc(files, func(x, y string) int { return at[y].Compare(at[x]) })
	for _, f := range files[n:] {
		os.Remove(f)
	}
}

var (
	googleFontsScope = func(u string) bool {
		return strings.HasPrefix(u, "https://fonts.googleapis.com/") || strings.HasPrefix(u, "https://fonts.gstatic.com/")
	}
	// The face in a stylesheet Google Fonts gives a client it does not know: TrueType.
	trueTypeURL = regexp.MustCompile(`url\((https://fonts\.gstatic\.com/[^)\s]+)\)\s*format\('(?:truetype|opentype)'\)`)
)

// googleFace is the regular face of the family named, with only the letters of its name and its sample, from Google Fonts; nil for a
// family it does not have.
func googleFace(name string) []byte {
	get := fetch.New(6).Fetch
	q := url.Values{"family": {name}, "text": {name + faceSample}}
	css, err := get(bg, "https://fonts.googleapis.com/css2?"+q.Encode(), googleFontsScope, 64*1024)
	if err != nil || css.Status != 200 {
		return nil
	}
	m := trueTypeURL.FindSubmatch(css.Body)
	if m == nil {
		return nil
	}
	font, err := get(bg, string(m[1]), googleFontsScope, 2*1024*1024)
	if err != nil || font.Status != 200 || len(font.Body) == 0 {
		return nil
	}
	return font.Body
}

// workTech is what the work is built with, side by side on the names' baseline: each with its brand mark where the
// mark is a sign, the name alone where there is none.
func workTech(c *ui.Context, values []string) {
	ui.Row(c.Key("tech")).FillWidth().Wrap().GapX(24).GapY(10).AlignItems(ui.Baseline).Children(func() {
		for _, v := range values {
			ui.Row(c.Key(v)).Gap(8).AlignItems(ui.Baseline).FontSize(theme.Body).LineHeight(20.0 / 13).TextColor(theme.Text2).Children(func() {
				if mark := techMark(v); mark != nil {
					ui.Icon(c, mark).Size(16, 16).AlignSelf(ui.Center).TextColor(theme.Text).Opacity(0.85).Shrink(0)
				}
				ui.Text(c, v).NoWrap()
			})
		}
	})
}

// techMark is the brand mark of a technology as a gallery names it ("Nuxt.js", "GSAP", "three.js"), nil when there is none.
func techMark(name string) *ui.SVG {
	key := techAliases[strings.NewReplacer(" ", "", ".", "", "-", "", "_", "").Replace(strings.ToLower(name))]
	if key == "" {
		return nil
	}
	if m, ok := techMarks[key]; ok {
		return m
	}
	m, err := ui.ParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><path fill="currentColor" d="` + techPaths[key] + `"/></svg>`))
	if err != nil {
		m = nil
	}
	techMarks[key] = m
	return m
}

var techMarks = map[string]*ui.SVG{}

// The score as points out of ten, read the way a level meter is: a segment for each point.
const (
	scoreSegments = 10
	scoreGap      = 2  // between segments
	scoreBar      = 4  // a segment's height
	scoreLine     = 24 // a line's height
	scoreName     = 64 // the names' column
	scoreValue    = 48 // the values' column
)

// workScore is the jury's score in points out of ten: the overall score first, in full amber, then each mark, in a
// quieter amber, a line each. A line is its name, a meter of ten segments and its value; the segments up to the score are full, the one
// under way filled from the left as far as the score's tenths and hundredths, so where the marks part shows in the
// one segment they share. Pointing at a line leaves the others dim.
func (a *App) workScore(c *ui.Context, values []string) {
	type mark struct {
		name, n string
		v       float64
		all     bool // the overall score
	}
	var marks []mark
	for _, v := range values {
		m := score.FindStringSubmatch(v)
		if m == nil {
			continue
		}
		n, err := strconv.ParseFloat(m[2], 64)
		if err != nil {
			continue
		}
		two := strconv.FormatFloat(n, 'f', 2, 64)
		if m[1] == "总分" {
			marks = slices.Insert(marks, 0, mark{locales.WorkScoreOverall(), two, n, true})
		} else {
			marks = append(marks, mark{storedText(m[1]), two, n, false})
		}
	}
	host := ui.Column(c.Key("score")).FillWidth()
	lit := ui.Local(host, "lit", func() int { return -1 })
	next := -1
	host.Children(func() {
		for i, m := range marks {
			// Amber, the overall score's full and its value too; the marks' quieter, their values grey.
			ink, bar := theme.Text2, theme.Accent.Alpha(0.6)
			if m.all {
				ink, bar = theme.Accent, theme.Accent
			}
			line := ui.Row(c.Key(i)).FillWidth().Height(scoreLine).AlignItems(ui.Center).Label(m.name + " " + m.n)
			if m.all && len(marks) > 1 {
				line.Margin(0, 0, 8, 0) // the overall score stands apart from the marks it is made of
			}
			if line.Hovered() {
				next = i
			}
			dim := float32(1)
			if *lit >= 0 && *lit != i {
				dim = 0.4
			}
			line.Opacity(line.AnimateTo("dim", dim, a.ease(motion.FadeIn)))
			line.Children(func() {
				ui.Text(c, m.name).Width(scoreName).Shrink(0).FontSize(theme.Label).LineHeight(16.0 / 12).TextColor(theme.Muted).NoWrap().
					AccessHidden(true)
				v := m.v
				ui.Box(c.Key("meter")).Grow(1).Height(scoreBar).AccessHidden(true).
					Draw(func(p *ui.Painter, r ui.Rect) { scoreMeterDraw(p, r, v, bar) })
				t := ui.Text(c, m.n).Width(scoreValue).Shrink(0).TextAlign(ui.End).FontSize(theme.Body).LineHeight(20.0 / 13).
					FontFeatures(theme.Numbers).TextColor(ink).NoWrap().AccessHidden(true)
				if m.all {
					t.FontWeight(600)
				}
			})
		}
	})
	if next != *lit {
		*lit = next
		c.AnimationFrame()
	}
}

// scoreMeterDraw draws v as ten segments across r: full up to v, the next filled from its left as far as v's
// fraction, the rest empty. The segments scored brighten one by one towards the score, from a quarter of base's
// strength at the first to all of it at the one the score stops in.
func scoreMeterDraw(p *ui.Painter, r ui.Rect, v float64, base ui.Color) {
	head := float32(max(1, min(scoreSegments, math.Ceil(v))))
	w := (r.W - scoreGap*(scoreSegments-1)) / scoreSegments
	rad := r.H / 2
	for k := range scoreSegments {
		seg := ui.Rect{X: r.X + float32(k)*(w+scoreGap), Y: r.Y, W: w, H: r.H}
		f := float32(min(1, max(0, v-float64(k))))
		ink := base.Alpha(0.25 + 0.75*float32(k+1)/head)
		if f >= 1 {
			p.Fill(seg, ink, rad)
			continue
		}
		p.Fill(seg, theme.ScoreDotEmpty, rad)
		if f > 0 {
			p.ClipPath(roundRect(seg, rad), func() {
				p.Fill(ui.Rect{X: seg.X, Y: seg.Y, W: seg.W * f, H: seg.H}, ink, 0)
			})
		}
	}
}

// roundRect is r with round ends of radius rad as a path, for clipping.
func roundRect(r ui.Rect, rad float32) *ui.Path {
	var g ui.Path
	g.MoveTo(r.X+rad, r.Y).LineTo(r.X+r.W-rad, r.Y)
	g.QuadTo(r.X+r.W, r.Y, r.X+r.W, r.Y+rad).QuadTo(r.X+r.W, r.Y+r.H, r.X+r.W-rad, r.Y+r.H)
	g.LineTo(r.X+rad, r.Y+r.H).QuadTo(r.X, r.Y+r.H, r.X, r.Y+rad).QuadTo(r.X, r.Y, r.X+rad, r.Y)
	return g.Close()
}
