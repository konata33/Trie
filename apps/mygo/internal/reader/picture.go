package reader

import (
	"bytes"
	_ "embed"
	"encoding/base64"
	"errors"
	"image"
	"image/color"
	"image/gif"
	"image/png"
	"io"
	"regexp"
	"runtime"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"
	"golang.org/x/image/webp"
)

// picture is an img of the body.
type picture struct {
	id       int // its place among the body's pictures, from 1
	src, alt string
	caption  string // its figure's caption
	// w and h are the size it shows at, in DIPs, unless the column is
	// narrower: the article's width and height, else the picture's own.
	w, h   float32
	img    ui.ImageSource
	player *ui.VideoPlayer // a GIF, which plays
	err    error           // why it shows as a picture that did not load
	// clear is whether the ring of pixels round its edge is all but see-through (clearEdges): a badge, a logo, a chart
	// on no ground, which a corner and an edge would frame as a canvas that is not there.
	clear bool
	// film is the address of the film it stands for (its poster, or nothing until it plays: film.go); guessed is
	// its size taken as 16:9, with neither the article's nor a poster's.
	film    string
	guessed bool
	// figure is whether it is a picture of a figure its page draws (data-reader-figure): to be read, it shows as wide
	// as the column however tall, not narrowed to be seen whole as a portrait photo is (Reader.fit).
	figure bool
}

//go:embed picture.svg
var pictureSVG []byte

// missingArt is DESIGN.md's picture pictogram, its
// first frame: a picture that did not load shows it over 重试.
var missingArt = ui.MustParseSVG(pictureSVG)

// dataImage is what readerImage accepts.
var dataImage = regexp.MustCompile(`^(?i)data:image/(png|jpeg|gif|webp|avif|svg\+xml);base64,([a-z\d+/=]+)$`)

var errRemote = errors.New("the picture was not saved with the article")

func (b *builder) picture(n *node, unit string) *block {
	p := &picture{src: n.prop("src"), alt: n.prop("alt"), w: float32(n.num("width")), h: float32(n.num("height")), film: n.prop("dataReaderFilm"),
		figure: n.prop("dataReaderFigure") != ""}
	if p.film != "" && p.src == "" && (p.w <= 0 || p.h <= 0) {
		p.w, p.h, p.guessed = filmW, filmH, true
	}
	if u := n.prop("dataReaderUnit"); u != "" {
		unit = u
	}
	b.pics = append(b.pics, p)
	p.id = len(b.pics)
	return &block{kind: Picture, unit: unit, pic: p}
}

// decodePictures decodes the pictures on as many goroutines as the machine
// has cores.
func decodePictures(pics []*picture) {
	var wg sync.WaitGroup
	slots := make(chan struct{}, runtime.NumCPU())
	for _, p := range pics {
		wg.Add(1)
		slots <- struct{}{}
		go func() {
			defer func() { <-slots; wg.Done() }()
			p.err = p.decode()
		}()
	}
	wg.Wait()
}

// decode decodes a picture saved in the body as a data: URI. A remote one
// shows as not loaded: fetching it is the main process's (not this spike's).
func (p *picture) decode() error {
	m := dataImage.FindStringSubmatch(p.src)
	if m == nil {
		return errRemote
	}
	data, err := base64.StdEncoding.DecodeString(m[2])
	if err != nil {
		return err
	}
	format := strings.ToLower(m[1])
	var img ui.ImageSource
	if w := WebP(data); w != nil {
		img = ui.NewBitmap(w)
	} else if img, err = ui.DecodeImage(data); err != nil { // PNG, JPEG, GIF, BMP or SVG: not AVIF
		return err
	}
	p.img = img
	p.clear = clearEdges(data, format)
	if format == "gif" {
		if d, err := ui.NewGIFDecoder(data); err == nil {
			if v, err := ui.NewVideoPlayer(d); err == nil {
				p.player = v.SetLoop(true)
			}
		}
	}
	w, h := ui.ImageSize(img)
	switch {
	case w <= 0 || h <= 0:
	case p.w > 0 && p.h == 0:
		p.h = p.w * h / w
	case p.h > 0 && p.w == 0:
		p.w = p.h * w / h
	case p.w == 0:
		p.w, p.h = w, h
	}
	return nil
}

// clearEdges reports whether the ring of pixels round a picture's edge is all but see-through: nine in ten of them
// at most a tenth opaque. Only a PNG, a GIF or a WebP with an alpha channel can be; a screenshot whose rounded corners
// alone are see-through is not.
func clearEdges(data []byte, format string) bool {
	var config func(io.Reader) (image.Config, error)
	var decode func(io.Reader) (image.Image, error)
	switch format {
	case "png":
		config, decode = png.DecodeConfig, png.Decode
	case "gif":
		config, decode = gif.DecodeConfig, gif.Decode
	case "webp":
		config, decode = webp.DecodeConfig, webp.Decode
	default:
		return false
	}
	c, err := config(bytes.NewReader(data))
	if err != nil {
		return false
	}
	switch c.ColorModel {
	case color.RGBAModel, color.RGBA64Model, color.GrayModel, color.Gray16Model, color.YCbCrModel, color.CMYKModel:
		// No alpha channel, unless a PNG's grey or colour is made see-through by a tRNS chunk, which its config,
		// read only to the header, does not tell.
		if format != "png" || !pngTransparent(data) {
			return false
		}
	}
	m, err := decode(bytes.NewReader(data))
	if err != nil {
		return false
	}
	b := m.Bounds()
	if b.Dx() < 3 || b.Dy() < 3 {
		return false
	}
	clear, all := 0, 0
	see := func(x, y int) {
		all++
		if _, _, _, a := m.At(x, y).RGBA(); a < 0xffff/10 {
			clear++
		}
	}
	for x := b.Min.X; x < b.Max.X; x++ {
		see(x, b.Min.Y)
		see(x, b.Max.Y-1)
	}
	for y := b.Min.Y + 1; y < b.Max.Y-1; y++ {
		see(b.Min.X, y)
		see(b.Max.X-1, y)
	}
	return clear*10 >= all*9
}

// WebP is the picture of data when it is a lossy WebP, in the colours
// libwebp, and so a browser, gives it; nil for anything else. A lossy WebP
// keeps BT.601 YCbCr in studio range (luma 16 to 235), which package
// x/image/webp hands over as an image.YCbCr, whose colour model takes it
// for JFIF's full range: white would show as 235 and black as 16. Its
// chroma is taken as Go takes it, the nearest sample for each pixel,
// where libwebp blends the nearest four.
func WebP(data []byte) image.Image {
	if len(data) < 16 || string(data[:4]) != "RIFF" || string(data[8:12]) != "WEBP" {
		return nil
	}
	m, err := webp.Decode(bytes.NewReader(data))
	if err != nil {
		return nil
	}
	var y *image.YCbCr
	var alpha *image.NYCbCrA
	switch m := m.(type) {
	case *image.YCbCr:
		y = m
	case *image.NYCbCrA:
		y, alpha = &m.YCbCr, m
	default:
		return nil // lossless: RGB already
	}
	b := y.Rect
	out := image.NewNRGBA(b)
	for py := b.Min.Y; py < b.Max.Y; py++ {
		o := out.PixOffset(b.Min.X, py)
		for px := b.Min.X; px < b.Max.X; px++ {
			l, ci := mulHi(int(y.Y[y.YOffset(px, py)]), 19077), y.COffset(px, py)
			u, v := int(y.Cb[ci]), int(y.Cr[ci])
			// libwebp's VP8YUVToR, G and B (src/dsp/yuv.h).
			out.Pix[o] = clip8(l + mulHi(v, 26149) - 14234)
			out.Pix[o+1] = clip8(l - mulHi(u, 6419) - mulHi(v, 13320) + 8708)
			out.Pix[o+2] = clip8(l + mulHi(u, 33050) - 17685)
			out.Pix[o+3] = 255
			if alpha != nil {
				out.Pix[o+3] = alpha.A[alpha.AOffset(px, py)]
			}
			o += 4
		}
	}
	return out
}

func mulHi(v, c int) int { return v * c >> 8 }

// clip8 takes a colour with 6 bits of fraction to 0 to 255.
func clip8(v int) uint8 {
	switch {
	case v&^(256<<6-1) == 0:
		return uint8(v >> 6)
	case v < 0:
		return 0
	}
	return 255
}

// pngTransparent reports whether a PNG has a tRNS chunk before its pixels.
func pngTransparent(data []byte) bool {
	head := data
	if i := bytes.Index(data, []byte("IDAT")); i > 0 {
		head = data[:i]
	}
	return bytes.Contains(head, []byte("tRNS"))
}
