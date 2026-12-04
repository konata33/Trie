package video

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/math/fixed"
)

// A film's stills are what an AI that reads pictures but cannot play a film reads it by: frames at the moments it
// changes, as JPEGs, and a contact sheet of them all. They are taken where the film changes most, as keyframe
// extraction picks shots: a quick transition gets several, a long hold one or two.

// A Still is one frame Frames saved: its file, relative to the folder, and the time in the film it shows.
type Still struct {
	File string
	At   time.Duration
}

// A Film is what Frames read of a film: its length, its frames' own size, and the stills it saved, at their own size.
type Film struct {
	Length         time.Duration
	W, H           int
	Stills         []Still
	StillW, StillH int
}

const (
	stillEdge    = 1280 // a still's longest side, at most
	cellEdge     = 480  // a contact sheet cell's longest side
	sheetCols    = 4
	sheetGap     = 4
	stillQuality = 80
	// StillsMost is the most stills a film gives.
	StillsMost = 16
	// thumbW is the width of the small grey copy each frame is compared by.
	thumbW = 96
	// moved is how far a spot's grey level goes, from 0 to 1, for it to count as changed rather than as the noise of
	// compression.
	moved = 0.04
	// timeShare is the share of the stills spread by time rather than by change, so that a long hold still shows.
	timeShare = 0.25
	// hardCut is how much of the picture a hard cut changes at once: half of it or more.
	hardCut = 0.5
)

// Frames saves the stills of the film at path in dir, made if missing: up to most frames, no more than stillEdge on
// their longest side, named by place and time (01-0.00s.jpg); and sheet.jpg, the stills in rows of four. It decodes
// the film twice, small to see when it changes, then at the stills' size; when that fails, or ctx ends, it removes
// what it wrote and returns the error.
func Frames(ctx context.Context, path, dir string, most int) (film Film, err error) {
	small, err := Open(path, thumbW, 1)
	if err != nil {
		return Film{}, err
	}
	var times []time.Duration
	var change []float64
	var last []float64
	var at time.Duration
	for {
		f, ferr := small.Next()
		if ferr == io.EOF {
			break
		}
		if ferr == nil {
			ferr = ctx.Err()
		}
		if ferr != nil {
			small.Close()
			return Film{}, ferr
		}
		g := grey(f.Image)
		d := 0.0
		if last != nil {
			d = distance(last, g)
		}
		times, change, last = append(times, at), append(change, d), g
		at += f.Duration
	}
	length := small.Length()
	small.Close()
	if len(times) == 0 {
		return Film{}, errors.New("video: no frame decodes")
	}
	keep := pickStills(times, change, length, max(2, most))

	d, ow, oh, err := openEdge(path, stillEdge)
	if err != nil {
		return Film{}, err
	}
	defer d.Close()
	w, h := d.Size()
	up := d.orientation() // the frames come as they are stored: turned upright, as the film shows
	ow, oh = up.size(ow, oh)
	w, h = up.size(w, h)
	film = Film{Length: length, W: ow, H: oh, StillW: w, StillH: h}
	s := newSheet(dir, "sheet.jpg", w, h, len(keep))
	defer func() {
		if err != nil {
			s.discard()
		}
	}()
	next := 0
	for i := 0; next < len(keep); i++ {
		f, ferr := d.Next()
		if ferr == nil {
			ferr = ctx.Err()
		}
		if ferr != nil {
			err = ferr
			if ferr == io.EOF {
				err = errors.New("video: the film ended early")
			}
			return Film{}, err
		}
		if i == keep[next] {
			if err = s.add(up.upright(f.Image), times[i]); err != nil {
				return Film{}, err
			}
			next++
		}
	}
	if err = s.finish(); err != nil {
		return Film{}, err
	}
	film.Stills = s.stills
	return film, nil
}

// openEdge opens the film at path, its frames no more than edge on their longest side, and tells its own size.
func openEdge(path string, edge int) (d *Decoder, w, h int, err error) {
	probe, err := Open(path, 0, 0)
	if err != nil {
		return nil, 0, 0, err
	}
	w, h = probe.Size()
	probe.Close()
	if h > w {
		d, err = Open(path, 1, edge)
	} else {
		d, err = Open(path, edge, 1)
	}
	return d, w, h, err
}

// pickStills are the indexes of at most n of the frames at times to keep, changing by change[i] from the one before:
// the first, the last, and between them as many as equal shares of change and time make, most of the share going to
// change (1 - timeShare), so that the stills crowd where the film moves; a cut keeps the frame before it and the one
// after, not a run of frames after it, a cut to the last frame too. A film that hardly changes keeps its first and last.
func pickStills(times []time.Duration, change []float64, length time.Duration, n int) []int {
	if len(times) <= n {
		out := make([]int, len(times))
		for i := range out {
			out[i] = i
		}
		return out
	}
	var total float64
	for _, c := range change {
		total += c
	}
	if total < 0.02 || n < 2 {
		return []int{0, len(times) - 1}
	}
	end := length
	if end <= times[len(times)-1] {
		end = times[len(times)-1] + time.Millisecond
	}
	perSecond := total / (1 - timeShare) * timeShare / end.Seconds()
	weight := make([]float64, len(times))
	sum := 0.0
	for i := range times {
		dt := 0.0
		if i > 0 {
			dt = (times[i] - times[i-1]).Seconds()
		}
		weight[i] = change[i] + perSecond*dt
		sum += weight[i]
	}
	step := sum / float64(n-1)
	last := len(times) - 1
	// A cut to the last frame keeps the frame before it as any cut does: its place is kept from the start. A hard cut
	// counts whatever the share of the stills, which long motion makes larger than any frame's change.
	cutAtEnd := n > 2 && change[last] >= min(step, hardCut)
	most := n - 1
	if cutAtEnd {
		most--
	}
	out := []int{0}
	acc := 0.0
	for i := 1; i < last && len(out) < most; i++ {
		acc += weight[i]
		if acc < step {
			continue
		}
		// A cut or a jump: the frame before it too, the state it leaves.
		if change[i] >= step && i-1 > out[len(out)-1] && len(out) < most-1 {
			out = append(out, i-1)
		}
		out = append(out, i)
		// What a jump weighs past a step is not spent on the frames right after it, which show the same.
		acc = min(acc-step, step/2)
	}
	if cutAtEnd && last-1 > out[len(out)-1] {
		out = append(out, last-1)
	}
	return append(out, last)
}

// turn is how a film's frames are turned to show upright, as its track's matrix says (a phone's film held upright is
// stored on its side): each pixel at (x, y) shows at (a·x + c·y, b·x + d·y), moved back into the picture. Only a quarter
// turn or a mirror is applied; any other, as the zero turn, leaves the frames as they are.
type turn struct{ a, b, c, d int }

// turns tells whether t turns or mirrors a frame.
func (t turn) turns() bool {
	unit := func(v int) bool { return v == 1 || v == -1 }
	straight := unit(t.a) && unit(t.d) && t.b == 0 && t.c == 0
	across := unit(t.b) && unit(t.c) && t.a == 0 && t.d == 0
	return across || straight && (t.a != 1 || t.d != 1)
}

// size is the size of a frame of w×h as t shows it.
func (t turn) size(w, h int) (int, int) {
	if t.turns() && t.a == 0 {
		return h, w
	}
	return w, h
}

// upright is img as t shows it.
func (t turn) upright(img image.Image) image.Image {
	if !t.turns() {
		return img
	}
	src, ok := img.(*image.RGBA)
	if !ok {
		src = image.NewRGBA(img.Bounds())
		draw.Draw(src, src.Bounds(), img, img.Bounds().Min, draw.Src)
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	ow, oh := t.size(w, h)
	out := image.NewRGBA(image.Rect(0, 0, ow, oh))
	// Where the corner furthest up and left lands, before the frame is moved back into the picture.
	ox, oy := min(0, t.a*(w-1))+min(0, t.c*(h-1)), min(0, t.b*(w-1))+min(0, t.d*(h-1))
	for y := range h {
		row := src.Pix[src.PixOffset(b.Min.X, b.Min.Y+y):]
		for x := range w {
			at := out.PixOffset(t.a*x+t.c*y-ox, t.b*x+t.d*y-oy)
			copy(out.Pix[at:at+4], row[4*x:4*x+4])
		}
	}
	return out
}

// grey is img as a small grid of grey levels, from 0 to 1.
func grey(img image.Image) []float64 {
	b := img.Bounds()
	w, h := thumbW, max(1, thumbW*b.Dy()/max(1, b.Dx()))
	out := make([]float64, w*h)
	for y := range h {
		for x := range w {
			r, g, bl, _ := img.At(b.Min.X+x*b.Dx()/w, b.Min.Y+y*b.Dy()/h).RGBA()
			out[y*w+x] = (0.299*float64(r) + 0.587*float64(g) + 0.114*float64(bl)) / 65535
		}
	}
	return out
}

// distance is how far two grey grids are apart: the share of their spots that changed, from 0 to 1, so that a small
// thing moving on a still ground counts for as much as it covers.
func distance(a, b []float64) float64 {
	n := min(len(a), len(b))
	if n == 0 {
		return 0
	}
	changed := 0
	for i := range n {
		if v := a[i] - b[i]; v > moved || v < -moved {
			changed++
		}
	}
	return float64(changed) / float64(n)
}

// sheet writes a film's stills into dir and lays them out on its contact sheet, file.
type sheet struct {
	dir, file    string
	img          *image.RGBA
	cellW, cellH int
	cols         int
	stills       []Still
	wrote        bool
}

// newSheet is the sheet file of n stills of a film whose frames are w×h.
func newSheet(dir, file string, w, h, n int) *sheet {
	cw, ch := cellEdge, max(1, cellEdge*h/max(1, w))
	if h > w {
		cw, ch = max(1, cellEdge*w/max(1, h)), cellEdge
	}
	cols := max(1, min(sheetCols, n))
	rows := (n + cols - 1) / cols
	img := image.NewRGBA(image.Rect(0, 0, cols*cw+(cols-1)*sheetGap, max(1, rows*ch+(rows-1)*sheetGap)))
	draw.Draw(img, img.Bounds(), image.NewUniform(color.RGBA{24, 24, 24, 255}), image.Point{}, draw.Src)
	return &sheet{dir: dir, file: file, img: img, cellW: cw, cellH: ch, cols: cols}
}

// add saves img as the next still, showing at, and draws it into its cell.
func (s *sheet) add(img image.Image, at time.Duration) error {
	if !s.wrote {
		if err := os.MkdirAll(s.dir, 0o755); err != nil {
			return err
		}
		s.wrote = true
	}
	i := len(s.stills)
	st := Still{File: fmt.Sprintf("%02d-%.2fs.jpg", i+1, at.Seconds()), At: at}
	s.stills = append(s.stills, st) // before writing, so a half-written file is removed too
	if err := writeJPEG(filepath.Join(s.dir, st.File), img); err != nil {
		return err
	}
	s.place(i, img, at)
	return nil
}

// place draws img into cell i, its time in its corner.
func (s *sheet) place(i int, img image.Image, at time.Duration) {
	x, y := i%s.cols*(s.cellW+sheetGap), i/s.cols*(s.cellH+sheetGap)
	cell := image.Rect(x, y, x+s.cellW, y+s.cellH)
	draw.CatmullRom.Scale(s.img, cell, img, img.Bounds(), draw.Src, nil)
	label(s.img, cell.Min, fmt.Sprintf("%.2fs", at.Seconds()))
}

// finish writes the sheet.
func (s *sheet) finish() error {
	if len(s.stills) == 0 {
		return errors.New("video: no still")
	}
	return writeJPEG(filepath.Join(s.dir, s.file), s.img)
}

// discard removes what the sheet wrote.
func (s *sheet) discard() {
	for _, st := range s.stills {
		os.Remove(filepath.Join(s.dir, st.File))
	}
	os.Remove(filepath.Join(s.dir, s.file))
	os.Remove(s.dir) // only if it is empty
	s.stills = nil
}

// label writes s in white on a dark translucent box at the top left of a cell, the font doubled to read at a glance.
func label(dst *image.RGBA, at image.Point, s string) {
	face := basicfont.Face7x13
	small := image.NewRGBA(image.Rect(0, 0, font.MeasureString(face, s).Ceil()+8, face.Height+4))
	draw.Draw(small, small.Bounds(), image.NewUniform(color.RGBA{0, 0, 0, 160}), image.Point{}, draw.Src)
	(&font.Drawer{Dst: small, Src: image.White, Face: face, Dot: fixed.P(4, face.Ascent+2)}).DrawString(s)
	r := image.Rect(0, 0, small.Rect.Dx()*2, small.Rect.Dy()*2).Add(at.Add(image.Pt(8, 8)))
	draw.NearestNeighbor.Scale(dst, r, small, small.Bounds(), draw.Over, nil)
}

func writeJPEG(path string, img image.Image) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	if err := jpeg.Encode(f, img, &jpeg.Options{Quality: stillQuality}); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}
