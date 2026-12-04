package explore

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/jpeg"
	"image/png"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	xdraw "golang.org/x/image/draw"

	// What pictures come in.
	_ "image/gif"

	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/webp"

	"trie/internal/fetch"
	"trie/internal/video"
)

// A content pack's media (HANDOFF.md 材料): its pictures, as many as fit its budget, and an account of each
// film with stills to read it by, never the film itself. What the library already holds is written without reaching
// the network; what it holds only the address of is read for packFetchTime at most, a few at a time, as a browser
// reads a page's pictures, and what is not in by then is listed by its address. A film is never read from the network:
// the stills of one the library holds are taken from that copy; one known only by its address is linked, with how the
// reader's AI can take its stills itself, as taking them a range at a time reads as much as the film.

const (
	// packPictureBytes is the largest picture read from the network.
	packPictureBytes = 8 << 20
	// packFetchTime is how long the pictures held only by address are read for.
	packFetchTime = 30 * time.Second
	// heldBytes is the largest picture or film the library holds that the pack reads.
	heldBytes = 64 << 20
	// pictureEdge is the longest side a picture is kept at, as an AI looks at no more: a larger one is scaled down.
	pictureEdge = 2560
	// pictureBytes is the size past which a picture is written again (encode), kept only when that is smaller.
	pictureBytes = 1536 << 10
	// screenWidth is the widest a whole page's screens are kept.
	screenWidth = 1920
	// stillsBudget is the most stills all of a pack's films give together.
	stillsBudget = 48
)

// packBudget is the most a content pack holds, its text, pictures and stills together: past it a picture is listed by
// its address instead.
var packBudget = 12 << 20

// PackFilm is a film of a work or an article: Src is what its stills are read from, the copy the library holds (a
// data: URL) or its address; Link is the address the pack gives for it, "" when none is known, and then the index gives
// the page it plays on.
type PackFilm struct {
	Src, Link string
	// Name is what the gallery calls it ("Contact Page"), "" for none.
	Name string
	// Poster is the address of the picture the article shows for it, "" for none.
	Poster string
}

// placed is a picture or film as the pack has it.
type placed struct {
	src string
	// files are a picture's file, or a whole page's screens from the top; empty when it is not in the pack, and why.
	files []string
	why   string
	// w and h are a picture's (a screen's, for a cut page) size; ow and oh its own when it was scaled down or cut;
	// lastH a cut page's last screen's height, when it is not h.
	w, h, ow, oh, lastH int
	// film is a film's account, its stills in dir.
	film *video.Film
	dir  string
	link string
	// name is what the gallery calls the film.
	name string
	// remote tells a film known only by its address, which is not read.
	remote bool
	// poster is the ID of the picture that is its poster frame, "" when the pack holds none.
	poster string
}

// read is what reading a picture gave: its bytes and the extension it is kept with (checkPicture), or why it is not kept.
type read struct {
	data []byte
	ext  string
	err  error
}

// readPictures reads the pictures at srcs: what the library holds (a data: URL) at once; an address through client, in
// order, packReads at a time, as a browser reads a page's pictures, so that the first ones, a work's first screen among
// them, come first; each up to packPictureBytes, all within packFetchTime, and none begun once twice packBudget has come
// in from the network, as more could not be kept. What comes that is not a picture, or does not decode, is an error.
// step hears each one done.
func readPictures(ctx context.Context, client fetch.Fetch, srcs []string, step func()) []read {
	out := make([]read, len(srcs))
	ctx, cancel := context.WithTimeout(ctx, packFetchTime)
	defer cancel()
	// check is what came, checked (checkPicture) one picture at a time: decoded whole, a long page takes hundreds of MB.
	var decoding sync.Mutex
	check := func(data []byte, err error) read {
		if err == nil {
			decoding.Lock()
			ext, bad := checkPicture(data)
			decoding.Unlock()
			if err = bad; err == nil {
				return read{data: data, ext: ext}
			}
		}
		return read{err: err}
	}
	next := make(chan int, len(srcs))
	for i, src := range srcs {
		if rest, held := strings.CutPrefix(src, "data:"); held {
			out[i] = check(readSrc(ctx, nil, "data:"+rest, heldBytes))
			step()
		} else {
			next <- i
		}
	}
	close(next)
	var mu sync.Mutex
	came := 0
	var wg sync.WaitGroup
	for range min(packReads, len(next)) {
		wg.Go(func() {
			for i := range next {
				mu.Lock()
				full := came > 2*packBudget
				mu.Unlock()
				switch {
				case ctx.Err() != nil:
					out[i].err = errors.New("not read in time")
				case full:
					out[i].err = fmt.Errorf("past the %d MB Trie gives one item", packBudget>>20)
				default:
					data, err := readSrc(ctx, client, srcs[i], packPictureBytes)
					if err != nil && ctx.Err() == context.DeadlineExceeded {
						err = errors.New("not read in time")
					}
					mu.Lock()
					came += len(data)
					mu.Unlock()
					out[i] = check(data, err)
				}
				step()
			}
		})
	}
	wg.Wait()
	return out
}

// fitPictures are the pictures read, each as the pack keeps it (fitPicture); when they would not all fit what is left of
// packBudget, room, they are kept smaller, a step at a time (smallerEdges), rather than the last of them left out.
func fitPictures(reads []read, room int) []fit {
	fits := make([]fit, len(reads))
	size := func() int {
		n := 0
		for _, f := range fits {
			n += f.bytes()
		}
		return n
	}
	for i, r := range reads {
		if r.err == nil {
			fits[i] = fitPicture(r.data, r.ext, pictureEdge)
		}
	}
	for _, edge := range smallerEdges {
		if size() <= room {
			break
		}
		for i, r := range reads {
			if r.err == nil && max(fits[i].w, fits[i].h) > edge {
				if f := fitPicture(r.data, r.ext, edge); f.bytes() < fits[i].bytes() {
					fits[i] = f // kept only when smaller: a PNG written at a smaller size can be larger
				}
			}
		}
	}
	return fits
}

// smallerEdges are the longest sides pictures are kept at, in turn, when at pictureEdge they are past the budget: no
// smaller than an AI reads a screenshot's words at.
var smallerEdges = []int{2048, 1600, 1280}

// placePicture writes picture i, r, read from src, into work's pictures as fitted, within room, the part of packBudget
// the text leaves, of which *used is taken.
func placePicture(work string, i int, src string, r read, fitted fit, room int, used *int) placed {
	p := placed{src: src}
	if r.err != nil {
		p.why = r.err.Error()
		return p
	}
	files := fitted.files
	size := 0
	for _, f := range files {
		size += len(f.data)
	}
	if *used+size > room {
		p.why = fmt.Sprintf("past the %d MB Trie gives one item", packBudget>>20)
		return p
	}
	for k, f := range files {
		name := fmt.Sprintf("pictures/%02d%s", i+1, f.ext)
		if len(files) > 1 {
			name = fmt.Sprintf("pictures/%02d-%02d%s", i+1, k+1, f.ext)
		}
		if err := os.WriteFile(filepath.Join(work, filepath.FromSlash(name)), f.data, 0o644); err != nil {
			p.why, p.files = err.Error(), nil
			return p
		}
		p.files = append(p.files, name)
	}
	*used += size
	p.w, p.h, p.ow, p.oh, p.lastH = fitted.w, fitted.h, fitted.ow, fitted.oh, fitted.lastH
	return p
}

// checkPicture is the extension a picture is kept with, by what its data is, or why it is not kept. A JPEG, a PNG, a
// GIF, a WebP or a BMP, which decode here, must decode whole and is named by its kind: one cut short does not, nor
// another file under such a signature. An icon, an SVG, an AVIF or a HEIC, which do not, is known by its signature.
// Anything else is what came instead, as a sign-in page a server answers with in a picture's place.
func checkPicture(data []byte) (string, error) {
	switch _, format, err := image.Decode(bytes.NewReader(data)); {
	case err == nil && format == "jpeg":
		return ".jpg", nil
	case err == nil:
		return "." + format, nil
	case !errors.Is(err, image.ErrFormat):
		return "", fmt.Errorf("a %s that does not decode: %v", strings.ToUpper(format), err)
	}
	t := http.DetectContentType(data)
	switch {
	case t == "image/x-icon":
		return ".ico", nil
	case isSVG(data):
		return ".svg", nil
	case len(data) >= 12 && string(data[4:8]) == "ftyp" && slices.Contains([]string{"avif", "avis", "heic", "heix", "mif1", "msf1"}, string(data[8:12])):
		// An AVIF lists itself among the brands of its file type box, which its first four bytes measure.
		box := data[8:min(len(data), max(12, int(binary.BigEndian.Uint32(data))))]
		if bytes.Contains(box, []byte("avif")) || bytes.Contains(box, []byte("avis")) {
			return ".avif", nil
		}
		return ".heic", nil
	}
	t, _, _ = strings.Cut(t, ";")
	return "", fmt.Errorf("not a picture: %s", t)
}

// isSVG tells whether data is an SVG: an XML document whose first element is svg.
func isSVG(data []byte) bool {
	d := xml.NewDecoder(bytes.NewReader(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))))
	d.Strict = false
	d.CharsetReader = func(_ string, r io.Reader) (io.Reader, error) { return r, nil } // only the element's name is read
	for {
		t, err := d.RawToken()
		if err != nil {
			return false
		}
		if e, ok := t.(xml.StartElement); ok {
			return e.Name.Local == "svg"
		}
	}
}

// file is a file's bytes and the extension it is written with.
type file struct {
	data []byte
	ext  string
}

// fit is a picture as the pack keeps it: its files, a file's size in pixels (a screen's, for a page's screens; 0 when
// it does not decode here), the size it came at when it was scaled down or cut, and a cut page's last screen's height
// when it is not h.
type fit struct {
	files  []file
	w, h   int
	ow, oh int
	lastH  int
}

// bytes is the size of f's files.
func (f fit) bytes() int {
	n := 0
	for _, file := range f.files {
		n += len(file.data)
	}
	return n
}

// fitPicture is a picture, of extension ext (checkPicture), as the pack keeps it: a whole page (a desktop's 1.6 times as
// tall as wide or more, a phone's two and a half times; a phone's screen is not one) as its screens from the top, each
// 16:10 and at most screenWidth (or edge) wide, as an AI reads a page; one larger than edge or pictureBytes scaled down
// and written again; any other, and one that does not decode here (SVG, AVIF), as it is.
func fitPicture(data []byte, ext string, edge int) fit {
	as := fit{files: []file{{data, ext}}}
	c, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || c.Width <= 0 || c.Height <= 0 {
		return as
	}
	as.w, as.h = c.Width, c.Height
	long := max(c.Width, c.Height)
	page := 2*c.Height >= 5*c.Width || c.Width >= phoneWidth && 5*c.Height >= 8*c.Width
	if format == "gif" || !page && long <= edge && len(data) <= pictureBytes {
		return as
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return as
	}
	if page {
		screens, w, h, last := pageScreens(img, min(screenWidth, edge))
		f := fit{files: screens, w: w, h: h, ow: c.Width, oh: c.Height}
		switch {
		case len(screens) == 1: // one screen, the foot joined on: the page as tall as it is, its own size only when scaled
			f.h = last
			if w == c.Width {
				f.ow, f.oh = 0, 0
			}
		case last != h:
			f.lastH = last
		}
		return f
	}
	k := min(1, float64(edge)/float64(long))
	sw, sh := max(1, int(float64(c.Width)*k)), max(1, int(float64(c.Height)*k))
	out, ok := encode(scaleTo(img, img.Bounds(), sw, sh), format == "png")
	if !ok || long <= edge && len(out.data) >= len(data) {
		return as // written again at its size, it is no smaller
	}
	f := fit{files: []file{out}, w: sw, h: sh}
	if sw != c.Width {
		f.ow, f.oh = c.Width, c.Height
	}
	return f
}

// pageScreens is a whole page cut into its screens from the top, each 16:10 at the width it is kept at, w×h, or a
// phone's screen (390:844) for a page narrower than phoneWidth, as a PNG when it has transparency, else as a JPEG: a
// page is cut into many screens, which as PNGs would leave the item's other pictures no room. A sliver at the foot,
// under a quarter of a screen, joins the screen above. last is the last screen's height.
func pageScreens(img image.Image, widest int) (out []file, w, h, last int) {
	b := img.Bounds()
	w = min(b.Dx(), widest)
	k := float64(w) / float64(b.Dx())
	h = w * 10 / 16
	if b.Dx() < phoneWidth {
		h = w * 844 / 390
	}
	step := int(float64(h) / k) // a screen's height on the page
	for y := b.Min.Y; y < b.Max.Y; y += step {
		end := min(y+step, b.Max.Y)
		if b.Max.Y-end < step/4 {
			end = b.Max.Y
		}
		r := image.Rect(b.Min.X, y, b.Max.X, end)
		last = h
		if r.Dy() != step {
			last = max(1, int(math.Round(float64(r.Dy())*k)))
		}
		f, _ := encode(scaleTo(img, r, w, last), false)
		out = append(out, f)
		if end == b.Max.Y {
			break
		}
	}
	return out, w, h, last
}

// phoneWidth is the width under which a whole page is a phone's.
var phoneWidth = 800

// scaleTo is the part r of img at w×h.
func scaleTo(img image.Image, r image.Rectangle, w, h int) *image.RGBA {
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	if w == r.Dx() && h == r.Dy() {
		draw.Draw(dst, dst.Bounds(), img, r.Min, draw.Src)
		return dst
	}
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), img, r, xdraw.Src, nil)
	return dst
}

// encode is img written again: as a PNG when it has transparency, or was a PNG (sharp edges, as a screenshot's) and
// still fits pictureBytes; else as a JPEG.
func encode(img *image.RGBA, wasPNG bool) (file, bool) {
	clear := !img.Opaque()
	if clear || wasPNG {
		var b bytes.Buffer
		if png.Encode(&b, img) != nil {
			return file{}, false
		}
		if clear || b.Len() <= pictureBytes {
			return file{b.Bytes(), ".png"}, true
		}
	}
	return encodeJPEG(img)
}

func encodeJPEG(img image.Image) (file, bool) {
	var b bytes.Buffer
	if jpeg.Encode(&b, img, &jpeg.Options{Quality: 82}) != nil {
		return file{}, false
	}
	return file{b.Bytes(), ".jpg"}, true
}

// placeFilm takes the stills of film i, f, into work's frames, at most most of them, from the copy the library holds;
// one known only by its address is linked (remote). Its stills and sheets count against room, the part of packBudget
// the text leaves, of which *used is taken: past it they are not kept.
func placeFilm(ctx context.Context, work string, i int, f PackFilm, most, room int, used *int) placed {
	p := placed{src: f.Src, link: f.Link, name: f.Name, dir: fmt.Sprintf("frames/%02d", i+1)}
	rest, held := strings.CutPrefix(f.Src, "data:")
	if !held {
		p.remote = true
		if p.link == "" {
			p.link = f.Src
		}
		return p
	}
	dir := filepath.Join(work, filepath.FromSlash(p.dir))
	film, err := heldFilm(ctx, rest, dir, most)
	if err != nil {
		os.RemoveAll(dir)
		p.why = err.Error()
		return p
	}
	size := 0
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if info, err := e.Info(); err == nil {
			size += int(info.Size())
		}
	}
	if *used+size > room {
		os.RemoveAll(dir)
		p.why = fmt.Sprintf("past the %d MB Trie gives one item", packBudget>>20)
		return p
	}
	*used += size
	p.film = &film
	return p
}

// heldFilm takes the stills of a film the library holds, its data: URL's rest, into dir, by way of a file of its own
// beside dir, inside the pack being written, that goes once they are taken, or with the pack's folder.
func heldFilm(ctx context.Context, rest, dir string, most int) (video.Film, error) {
	data, err := readSrc(ctx, nil, "data:"+rest, heldBytes)
	if err != nil {
		return video.Film{}, err
	}
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		return video.Film{}, err
	}
	tmp, err := os.CreateTemp(filepath.Dir(dir), ".film-*.mp4")
	if err != nil {
		return video.Film{}, err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(data)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return video.Film{}, err
	}
	return video.Frames(ctx, tmp.Name(), dir, most)
}

// stillsEach is how many stills each of n films gives: StillsMost, fewer for many films, so that together they keep
// to stillsBudget; the first and last at least.
func stillsEach(n int) int {
	if n == 0 {
		return 0
	}
	return max(2, min(video.StillsMost, stillsBudget/n))
}
