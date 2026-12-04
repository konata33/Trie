package reading

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	encjpeg "image/jpeg"
	"strings"

	"trie/internal/library"

	xdraw "golang.org/x/image/draw"

	// What galleries give whole pages in.
	_ "image/png"

	_ "golang.org/x/image/webp"
)

// maxPageTall is the tallest a work's picture is kept: a longer page is scaled down to it, so that it can be drawn at
// once.
const maxPageTall = 16000

// wholePages keeps a work's whole pages whole (PAGES.md 作品页), each one picture: its frame and the strip show a page's
// top, the viewer the whole of it, scrolled. A page taller than maxPageTall is scaled down to that height.
func wholePages(w *library.GalleryWork) {
	w.Poster = wholePage(w.Poster)
	for i := range w.Sections {
		w.Sections[i].Image = wholePage(w.Sections[i].Image)
	}
	w.Whole = true
}

// cutWork tells a work read from its gallery's page before its whole pages were kept whole, when they were cut into
// screens: it is read again (ReadBehind).
func cutWork(c library.ArticleContent) bool {
	var w library.GalleryWork
	return hasWork(c.Work) && json.Unmarshal(c.Work, &w) == nil && w.FromPage && !w.Whole
}

// wholePage is picture as it is kept: as it is, unless it is taller than maxPageTall, then scaled down to that height,
// as a JPEG.
func wholePage(picture *string) *string {
	if picture == nil {
		return nil
	}
	_, encoded, ok := strings.Cut(*picture, ";base64,")
	if !ok {
		return picture
	}
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return picture
	}
	if c, _, err := image.DecodeConfig(bytes.NewReader(data)); err != nil || c.Height <= maxPageTall {
		return picture
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return picture
	}
	b := img.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, max(1, b.Dx()*maxPageTall/b.Dy()), maxPageTall))
	xdraw.BiLinear.Scale(dst, dst.Bounds(), img, b, xdraw.Src, nil)
	var buf bytes.Buffer
	if encjpeg.Encode(&buf, dst, &encjpeg.Options{Quality: 88}) != nil {
		return picture
	}
	kept := "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
	return &kept
}
