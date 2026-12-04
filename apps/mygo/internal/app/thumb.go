package app

import (
	"bytes"
	"crypto/sha1"
	"encoding/base64"
	"encoding/hex"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo/ui"
	xdraw "golang.org/x/image/draw"

	"trie/internal/fetch"
)

// thumb is a work's picture as its page shows it (workThumb): its size, read from its header before it is decoded; once
// decoded, a small copy for the strip and its edges' colours, which stay, and the picture whole while it shows
// (keepWorkPictures).
type thumb struct {
	img   *ui.Bitmap // whole
	small *ui.Bitmap // the strip's: its top screen for a whole page (pageTop), at most smallW wide
	// edges are the colours of the picture's top, right, bottom and left edges, each where it is one colour (a page's
	// ground going on), for the room a picture shown whole leaves in its frame; zero where it is not, as a photograph's.
	edges  [4]ui.Color
	size   [2]int
	busy   bool        // being decoded off the window's thread
	whole  atomic.Bool // wanted whole by the decode on its way, though it was asked for the small copy alone (workImage)
	failed bool        // it does not decode
	of     string      // the reader page whose work it is a picture of
	used   time.Time   // the frame that last showed it whole
}

// ok says whether t is a picture to show: one whose header reads, which has not failed to decode.
func (t *thumb) ok() bool { return t != nil && t.size[0] > 0 && t.size[1] > 0 && !t.failed }

// thumbImage is an article's picture at most size wide, kept on disk by
// article and source; 1200 for the cards of 收藏 and the author pages, whose
// file names carry their width (240 has none).
func (a *App) thumbImage(id string, index, size int, fetching bool) (image.Image, error) {
	src, err := a.opt.Store.Picture(id, index)
	if err != nil || src == "" {
		return nil, err
	}
	sum := sha1.Sum([]byte(id + src[:min(len(src), 4096)]))
	name, quality := hex.EncodeToString(sum[:]), 78
	if size != 240 {
		name, quality = name+"-"+strconv.Itoa(size), 82
	}
	file := filepath.Join(a.opt.DataDir, "thumbs", name+".jpg")
	if data, err := os.ReadFile(file); err == nil {
		return decodeAny(data), nil
	}
	if !fetching && !strings.HasPrefix(src, "data:") {
		return nil, os.ErrNotExist
	}
	var body []byte
	if strings.HasPrefix(src, "data:") {
		_, data, _ := strings.Cut(src, ",")
		if body, err = base64.StdEncoding.DecodeString(data); err != nil {
			return nil, err
		}
	} else {
		res, err := fetch.New(6).Fetch(bg, src, func(string) bool { return true }, 8*1024*1024)
		if err != nil {
			return nil, err
		}
		if res.Status < 200 || res.Status >= 300 {
			return nil, nil
		}
		body = res.Body
	}
	img := pageTop(decodeAny(body))
	if img == nil {
		return nil, nil
	}
	img = shrink(img, size, xdraw.CatmullRom)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: quality}); err != nil {
		return nil, err
	}
	if os.MkdirAll(filepath.Dir(file), 0o755) == nil {
		os.WriteFile(file, buf.Bytes(), 0o644)
	}
	return decodeAny(buf.Bytes()), nil
}

// shrink is img at most w wide, scaled down whole by k.
func shrink(img image.Image, w int, k xdraw.Interpolator) image.Image {
	b := img.Bounds()
	if b.Dx() <= w {
		return img
	}
	small := image.NewRGBA(image.Rect(0, 0, w, max(1, b.Dy()*w/b.Dx())))
	k.Scale(small, small.Bounds(), img, b, xdraw.Src, nil)
	return small
}
