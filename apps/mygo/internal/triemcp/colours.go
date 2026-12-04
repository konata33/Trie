package triemcp

import (
	"fmt"
	"image"
	"math"
	"slices"
	"strings"

	"golang.org/x/image/draw"
)

// The palette, as reference libraries measure one from a picture: the pictures sampled at sampleEdge on their long
// edge, median cut into colourBoxes groups, groups within mergeWithin of each other merged, those of at least
// leastShare kept, at most mostColours.
const (
	sampleEdge  = 96
	colourBoxes = 16
	mergeWithin = 24
	leastShare  = 0.02
	mostColours = 8
)

// px is a sampled pixel and its weight: the area it stands for.
type px struct {
	c [3]float64
	w float64
}

// shade is a group of near colours: their mean as hex, and their share of the area.
type shade struct {
	hex   string
	share float64
}

// shades are colours as a palette line gives them: "#F5F5F1 39 %, #1E1A1A 25 %".
func shades(ss []shade) string {
	out := make([]string, len(ss))
	for i, s := range ss {
		out[i] = fmt.Sprintf("%s %d %%", s.hex, int(math.Round(s.share*100)))
	}
	return strings.Join(out, ", ")
}

// palette is the colours of the item's pictures by area, largest first, measured the first time it is read and kept
// with it while Trie keeps it ready.
func (p *pack) palette() []shade {
	p.prep.once.Do(func() { p.prep.colours = p.measure() })
	return p.prep.colours
}

// measure is the colours of all the pack's pictures that decode, by area. A website's pictures count at their widths
// beside its widest, so a phone page beside a desktop page counts less; other pictures count alike.
func (p *pack) measure() []shade {
	var imgs []image.Image
	widest := 0
	for _, pic := range p.m.Pictures {
		for _, f := range pic.Files {
			if viewable(f) != "raster" || !p.files[f] {
				continue
			}
			if img, err := p.decode(f); err == nil && !img.Bounds().Empty() {
				imgs = append(imgs, img)
				widest = max(widest, img.Bounds().Dx())
			}
		}
	}
	var all []px
	for _, img := range imgs {
		b := img.Bounds()
		w := 1000
		if p.m.Category == "website" {
			w = max(1, b.Dx()*1000/widest)
		}
		all = sample(img, sampleEdge, float64(w*max(1, b.Dy()*w/b.Dx())), all)
	}
	if len(all) == 0 {
		return nil
	}
	return byArea(all)
}

// shrink is img scaled down to edge on its long edge, never enlarged.
func shrink(img image.Image, edge int) *image.NRGBA {
	b := img.Bounds()
	scale := min(1, float64(edge)/float64(max(b.Dx(), b.Dy())))
	small := image.NewNRGBA(image.Rect(0, 0, max(1, int(float64(b.Dx())*scale)), max(1, int(float64(b.Dy())*scale))))
	draw.ApproxBiLinear.Scale(small, small.Bounds(), img, b, draw.Src, nil)
	return small
}

// sample adds img's pixels, scaled down to edge on its long edge, sharing weight; fully transparent ones are left out.
func sample(img image.Image, edge int, weight float64, out []px) []px {
	small := shrink(img, edge)
	per := weight / float64(small.Rect.Dx()*small.Rect.Dy())
	for i := 0; i < len(small.Pix); i += 4 {
		if small.Pix[i+3] == 0 {
			continue
		}
		out = append(out, px{[3]float64{float64(small.Pix[i]), float64(small.Pix[i+1]), float64(small.Pix[i+2])}, per})
	}
	return out
}

// byArea are the pixels' colours by share: median cut into colourBoxes boxes, boxes whose mean colours lie within
// mergeWithin merged, those of at least leastShare, most first.
func byArea(pxs []px) []shade {
	boxes := [][]px{pxs}
	for len(boxes) < colourBoxes {
		bi, ch, widest := -1, 0, 0.0
		for i, bx := range boxes {
			if len(bx) < 2 {
				continue
			}
			for c := range 3 {
				lo, hi := math.Inf(1), math.Inf(-1)
				for _, x := range bx {
					lo, hi = min(lo, x.c[c]), max(hi, x.c[c])
				}
				if hi-lo > widest {
					bi, ch, widest = i, c, hi-lo
				}
			}
		}
		if bi < 0 {
			break
		}
		bx := boxes[bi]
		slices.SortFunc(bx, func(a, b px) int { return int(a.c[ch] - b.c[ch]) })
		total, acc, k := 0.0, 0.0, 1
		for _, x := range bx {
			total += x.w
		}
		for i, x := range bx {
			if acc += x.w; acc >= total/2 {
				k = i + 1
				break
			}
		}
		// The split falls between two values, never inside a run of one.
		for k < len(bx) && bx[k].c[ch] == bx[k-1].c[ch] {
			k++
		}
		if k == len(bx) {
			for k = len(bx) - 1; k > 1 && bx[k-1].c[ch] == bx[k].c[ch]; k-- {
			}
		}
		boxes = append(boxes, bx[k:])
		boxes[bi] = bx[:k]
	}
	type cluster struct {
		mean [3]float64
		w    float64
	}
	var cs []cluster
	total := 0.0
	for _, bx := range boxes {
		var cl cluster
		for _, x := range bx {
			for c := range 3 {
				cl.mean[c] += x.c[c] * x.w
			}
			cl.w += x.w
		}
		if cl.w == 0 {
			continue
		}
		for c := range 3 {
			cl.mean[c] /= cl.w
		}
		cs, total = append(cs, cl), total+cl.w
	}
	slices.SortFunc(cs, func(a, b cluster) int { return int(math.Copysign(1, b.w-a.w)) })
	var kept []cluster
	for _, cl := range cs {
		i := slices.IndexFunc(kept, func(k cluster) bool {
			d := 0.0
			for c := range 3 {
				d += (k.mean[c] - cl.mean[c]) * (k.mean[c] - cl.mean[c])
			}
			return math.Sqrt(d) <= mergeWithin
		})
		if i < 0 {
			kept = append(kept, cl)
			continue
		}
		k := &kept[i]
		for c := range 3 {
			k.mean[c] = (k.mean[c]*k.w + cl.mean[c]*cl.w) / (k.w + cl.w)
		}
		k.w += cl.w
	}
	slices.SortFunc(kept, func(a, b cluster) int { return int(math.Copysign(1, b.w-a.w)) })
	var out []shade
	for _, k := range kept {
		if share := k.w / total; share >= leastShare && len(out) < mostColours {
			out = append(out, shade{fmt.Sprintf("#%02X%02X%02X", int(math.Round(k.mean[0])), int(math.Round(k.mean[1])),
				int(math.Round(k.mean[2]))), share})
		}
	}
	return out
}
