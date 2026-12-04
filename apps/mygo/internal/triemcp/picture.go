package triemcp

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	"image/jpeg"
	"image/png"
	"math"
	"path"
	"strings"

	_ "golang.org/x/image/bmp"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

var errNotNamed = errors.New("the manifest does not name it")

// viewable is how a file is sent: "raster" as an image, "svg" as its source, "" not at all (AVIF and the rest). A pack
// names a picture that decodes by the kind it decodes as, the kinds this package decodes.
func viewable(file string) string {
	switch strings.ToLower(path.Ext(file)) {
	case ".jpg", ".jpeg", ".png", ".gif", ".webp", ".bmp":
		return "raster"
	case ".svg":
		return "svg"
	}
	return ""
}

func (p *pack) decode(file string) (image.Image, error) {
	f, err := p.fsys.Open(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	return img, err
}

// sent is a picture as an agent gets it: its original size, the size sent, the encoded file, and whether it was
// scaled down further than the long-edge limit to fit its share of a call's bytes.
type sent struct {
	data         []byte
	mime         string
	w, h, sw, sh int
	squeezed     bool
}

// qualities are the JPEG qualities a picture steps down through to fit its share of a call's bytes, before it is made
// smaller.
var qualities = []int{85, 75, 65, 55}

// picture is the file, which the manifest must name, at most maxLongEdge on its long edge and never enlarged, in at
// most most bytes: JPEG, or PNG when it has transparency.
func (p *pack) picture(file string, most int) (sent, error) {
	if !p.files[file] {
		return sent{}, errNotNamed
	}
	img, err := p.decode(file)
	if err != nil {
		return sent{}, err
	}
	b := img.Bounds()
	alpha := false
	if o, ok := img.(interface{ Opaque() bool }); ok {
		alpha = !o.Opaque()
	}
	return squeeze(img, min(1, float64(maxLongEdge)/float64(max(b.Dx(), b.Dy()))), alpha, most)
}

// squeeze encodes img at scale in at most most bytes: as PNG when alpha, else as JPEG down through qualities; smaller
// still when that is not enough.
func squeeze(img image.Image, scale float64, alpha bool, most int) (sent, error) {
	b := img.Bounds()
	s := sent{w: b.Dx(), h: b.Dy()}
	for range 8 {
		s.sw, s.sh = max(1, int(float64(s.w)*scale)), max(1, int(float64(s.h)*scale))
		out := img
		if s.sw != s.w || s.sh != s.h {
			small := image.NewNRGBA(image.Rect(0, 0, s.sw, s.sh))
			draw.CatmullRom.Scale(small, small.Bounds(), img, b, draw.Src, nil)
			out = small
		}
		var buf bytes.Buffer
		if alpha {
			s.mime = "image/png"
			if err := png.Encode(&buf, out); err != nil {
				return sent{}, err
			}
		} else {
			s.mime = "image/jpeg"
			for _, q := range qualities {
				buf.Reset()
				if err := jpeg.Encode(&buf, out, &jpeg.Options{Quality: q}); err != nil {
					return sent{}, err
				}
				if buf.Len() <= most {
					break
				}
			}
		}
		s.data = buf.Bytes()
		if len(s.data) <= most {
			return s, nil
		}
		// Bytes go with the area: shrink both edges by the square root of how far over it is, and a little more.
		scale *= math.Sqrt(float64(most)/float64(len(s.data))) * 0.9
		s.squeezed = true
	}
	return sent{}, fmt.Errorf("it does not fit in %d KB", most>>10)
}
