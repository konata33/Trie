package reading

import (
	"bytes"
	"cmp"
	"encoding/base64"
	"image"
	encjpeg "image/jpeg"
	_ "image/png" // decoded to be shrunk
	"slices"

	"golang.org/x/image/draw"
)

// kept is a picture of a body as fetched, before it is fitted to the article's budget.
type kept struct {
	body []byte
	kind string
}

// fitPictures keeps a body's pictures within budget bytes, as data URLs by address. Pictures that fit together are
// kept as they came. When they take more, the largest are shrunk first (shrunk), as many as it takes; when that is
// not enough, the largest left are left out and count as missing.
func fitPictures(pics map[string]kept, budget int) map[string]string {
	total := 0
	for _, p := range pics {
		total += len(p.body)
	}
	largest := func() []string {
		urls := make([]string, 0, len(pics))
		for u := range pics {
			urls = append(urls, u)
		}
		slices.SortFunc(urls, func(a, b string) int {
			return cmp.Or(cmp.Compare(len(pics[b].body), len(pics[a].body)), cmp.Compare(a, b))
		})
		return urls
	}
	if total > budget {
		for _, u := range largest() {
			if total <= budget {
				break
			}
			if small := shrunk(pics[u]); small != nil {
				total -= len(pics[u].body) - len(small)
				pics[u] = kept{small, "image/jpeg"}
			}
		}
	}
	if total > budget {
		for _, u := range largest() {
			if total <= budget {
				break
			}
			total -= len(pics[u].body)
			delete(pics, u)
		}
	}
	out := make(map[string]string, len(pics))
	for u, p := range pics {
		out[u] = "data:" + p.kind + ";base64," + base64.StdEncoding.EncodeToString(p.body)
	}
	return out
}

// shrunk is a picture made to take less room: at most 1600 wide (the reading column at twice the pixels), as a JPEG
// of quality 85. Nil for one that cannot be: not a PNG or JPEG (a GIF moves, an SVG is drawn, a WebP's colours would
// shift), see-through, or no smaller that way.
func shrunk(p kept) []byte {
	if p.kind != "image/png" && p.kind != "image/jpeg" {
		return nil
	}
	img, _, err := image.Decode(bytes.NewReader(p.body))
	if err != nil {
		return nil
	}
	if o, ok := img.(interface{ Opaque() bool }); !ok || !o.Opaque() {
		return nil
	}
	if b := img.Bounds(); b.Dx() > 1600 {
		dst := image.NewRGBA(image.Rect(0, 0, 1600, max(1, b.Dy()*1600/b.Dx())))
		draw.CatmullRom.Scale(dst, dst.Bounds(), img, b, draw.Src, nil)
		img = dst
	}
	var out bytes.Buffer
	if encjpeg.Encode(&out, img, &encjpeg.Options{Quality: 85}) != nil || out.Len() >= len(p.body) {
		return nil
	}
	return out.Bytes()
}
