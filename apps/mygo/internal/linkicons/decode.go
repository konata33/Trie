package linkicons

import (
	"bytes"
	"cmp"
	"context"
	"encoding/binary"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"time"

	"github.com/egoist/mygo/ui"
	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp"

	"trie/internal/extract"
)

// maxPixels is the most pixels a picture may have to be decoded: a few kilobytes of a PNG can stand for gigabytes of
// them.
const maxPixels = 2048 * 2048

// maxAspect is how many times wider than high, or higher than wide, an icon's ink may be: a wordmark is twice as wide
// or more.
const maxAspect = 1.9

var pngSignature = []byte{137, 80, 78, 71, 13, 10, 26, 10}

// decode is the icon data holds, fitted into 64 by 64 pixels: a PNG, JPEG, GIF (its first frame), WebP, ICO (its
// largest picture) or SVG, as its bytes tell; nil for anything else, for a picture under 12 pixels either way, and
// for one with nothing to see.
func decode(ctx context.Context, data []byte) *image.NRGBA {
	var img image.Image
	switch kind := extract.ImageType(data); {
	case kind == "image/webp":
		img = webP(ctx, data)
	case kind != "":
		img = raster(data)
	case len(data) >= 6 && bytes.HasPrefix(data, []byte{0, 0, 1, 0}):
		img = ico(ctx, data)
	default:
		img = vector(data)
	}
	if img == nil || img.Bounds().Dx() < 12 || img.Bounds().Dy() < 12 {
		return nil
	}
	icon := fit(img)
	// Its ink, which a mark draws as large as it can: none, or a wordmark or a bar far wider than high (or the other
	// way), which shrinks to a scratch at a letter's size, is no icon.
	var ink image.Rectangle
	for y := range side {
		for x := range side {
			if icon.Pix[icon.PixOffset(x, y)+3] > 8 {
				ink = ink.Union(image.Rect(x, y, x+1, y+1))
			}
		}
	}
	w, h := float64(ink.Dx()), float64(ink.Dy())
	if ink.Empty() || w > maxAspect*h || h > maxAspect*w {
		return nil
	}
	return icon
}

// raster decodes a PNG, JPEG, GIF or WebP of at most maxPixels.
func raster(data []byte) image.Image {
	c, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || c.Width*c.Height > maxPixels {
		return nil
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil
	}
	return img
}

// webP decodes a WebP. A lossy one goes through sips: x/image/webp reads its studio-range colours as full range,
// black as 16 and white as 235 (see reader.WebP).
func webP(ctx context.Context, data []byte) image.Image {
	img := raster(data)
	switch img.(type) {
	case *image.YCbCr, *image.NYCbCrA:
		if c := converted(ctx, data, "webp"); c != nil {
			return c
		}
	}
	return img
}

// ico is the first of an ICO file's pictures, the ones with the most pixels first, that reads and shows anything: a
// PNG, a 32-bit bitmap, or another bitmap as sips reads it; at most four are tried.
func ico(ctx context.Context, data []byte) image.Image {
	type entry struct {
		data, head  []byte
		pixels, bit int
	}
	var entries []entry
	for i := range int(binary.LittleEndian.Uint16(data[4:])) {
		at := 6 + 16*i
		if at+16 > len(data) {
			break
		}
		d := data[at : at+16]
		w, h := cmp.Or(int(d[0]), 256), cmp.Or(int(d[1]), 256)
		size, offset := int(binary.LittleEndian.Uint32(d[8:])), int(binary.LittleEndian.Uint32(d[12:]))
		if size == 0 || offset < 0 || size > len(data) || offset > len(data)-size {
			continue
		}
		entries = append(entries, entry{data[offset : offset+size], d[:8], w * h, int(binary.LittleEndian.Uint16(d[6:]))})
	}
	slices.SortStableFunc(entries, func(a, b entry) int { return cmp.Or(cmp.Compare(b.pixels, a.pixels), cmp.Compare(b.bit, a.bit)) })
	for _, e := range entries[:min(len(entries), 4)] {
		var img image.Image
		switch {
		case bytes.HasPrefix(e.data, pngSignature):
			img = raster(e.data)
		default:
			if img = bitmap32(e.data); img == nil && bitmapFits(e.data) {
				// sips is given the picture as an ICO of its own, so it reads that picture and no other.
				one := append([]byte{0, 0, 1, 0, 1, 0}, e.head...)
				one = binary.LittleEndian.AppendUint32(one, uint32(len(e.data)))
				one = binary.LittleEndian.AppendUint32(one, 22)
				img = converted(ctx, append(one, e.data...), "ico")
			}
		}
		if img != nil && visible(img) {
			return img
		}
	}
	return nil
}

// bitmapFits reports whether an ICO's bitmap says it is at most 256 pixels each way, as an ICO's pictures are: one
// that says more is not handed to sips.
func bitmapFits(b []byte) bool {
	if len(b) < 40 {
		return false
	}
	w := int(int32(binary.LittleEndian.Uint32(b[4:])))
	h := int(int32(binary.LittleEndian.Uint32(b[8:]))) / 2
	return w > 0 && w <= 256 && h != 0 && h >= -256 && h <= 256
}

// visible reports whether any pixel of img shows.
func visible(img image.Image) bool {
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if _, _, _, a := img.At(x, y).RGBA(); a != 0 {
				return true
			}
		}
	}
	return false
}

// bitmap32 is a 32-bit uncompressed bitmap as an ICO keeps it: a BITMAPINFOHEADER, BGRA rows from the bottom up, and
// after them the AND mask (the height counts both), which says what is see-through when no pixel has alpha. Nil for
// any other bitmap.
func bitmap32(b []byte) image.Image {
	if len(b) < 40 {
		return nil
	}
	header := int(binary.LittleEndian.Uint32(b))
	w := int(int32(binary.LittleEndian.Uint32(b[4:])))
	h := int(int32(binary.LittleEndian.Uint32(b[8:]))) / 2
	if header < 40 || binary.LittleEndian.Uint16(b[14:]) != 32 || binary.LittleEndian.Uint32(b[16:]) != 0 ||
		w <= 0 || h <= 0 || w*h > maxPixels || header+w*h*4 > len(b) {
		return nil
	}
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	rows, mask := b[header:], b[header+w*h*4:]
	alpha := false
	for y := range h {
		src, dst := rows[(h-1-y)*w*4:], img.Pix[y*img.Stride:]
		for x := range w {
			p := src[x*4:]
			dst[x*4], dst[x*4+1], dst[x*4+2], dst[x*4+3] = p[2], p[1], p[0], p[3]
			alpha = alpha || p[3] != 0
		}
	}
	if !alpha {
		stride := (w + 31) / 32 * 4
		for y := range h {
			row := mask[min(len(mask), (h-1-y)*stride):]
			for x := range w {
				a := uint8(255)
				if i := x / 8; i < len(row) && row[i]>>(7-x%8)&1 == 1 {
					a = 0
				}
				img.Pix[y*img.Stride+x*4+3] = a
			}
		}
	}
	return img
}

// converted is data, in the format ext names, turned into a PNG by macOS's sips and decoded, as reading.FromAVIF
// runs sips; nil when sips cannot read it.
func converted(ctx context.Context, data []byte, ext string) image.Image {
	dir, err := os.MkdirTemp("", "trie-icon-")
	if err != nil {
		return nil
	}
	defer os.RemoveAll(dir)
	in, out := filepath.Join(dir, "in."+ext), filepath.Join(dir, "out.png")
	if os.WriteFile(in, data, 0o600) != nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if exec.CommandContext(ctx, "sips", "-s", "format", "png", in, "--out", out).Run() != nil {
		return nil
	}
	// What it writes is read only at a size a picture of maxPixels may have.
	if info, err := os.Stat(out); err != nil || info.Size() > 4*maxPixels {
		return nil
	}
	body, err := os.ReadFile(out)
	if err != nil {
		return nil
	}
	return raster(body)
}

// vector draws an SVG, cleaned by extract.SanitizeSVG, at 128 by 128 pixels in its dark colour scheme.
// ponytail: SanitizeSVG leaves style sheets' media queries out, so a site's prefers-color-scheme: dark colours never
// reach WithDark; keep those rules there to draw a site's dark icon.
func vector(data []byte) image.Image {
	clean := extract.SanitizeSVG(string(data))
	if clean == "" {
		return nil
	}
	svg, err := ui.ParseSVG([]byte(clean))
	if err != nil {
		return nil
	}
	return svg.WithDark(true).Image(128, 128, nil)
}

// fit draws img in a transparent 64 by 64 square, as large as it fits with its aspect kept, centred.
func fit(img image.Image) *image.NRGBA {
	b := img.Bounds()
	scale := float64(side) / float64(max(b.Dx(), b.Dy()))
	w := max(1, int(math.Round(float64(b.Dx())*scale)))
	h := max(1, int(math.Round(float64(b.Dy())*scale)))
	out := image.NewNRGBA(image.Rect(0, 0, side, side))
	at := image.Pt((side-w)/2, (side-h)/2)
	xdraw.CatmullRom.Scale(out, image.Rectangle{Min: at, Max: at.Add(image.Pt(w, h))}, img, b, xdraw.Src, nil)
	return out
}
