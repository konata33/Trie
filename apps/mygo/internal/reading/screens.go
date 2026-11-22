package reading

import (
	"bytes"
	"encoding/base64"
	"image"
	encjpeg "image/jpeg"
	"strings"

	"trie/internal/library"

	// What galleries give whole pages in.
	_ "image/png"

	_ "golang.org/x/image/webp"
)

const (
	// longPage is how many times its width a picture of a work is tall to be a whole page (SaaS Landing Page, Lapa
	// Ninja), shown as screens rather than squeezed into one frame.
	longPage = 3
	// maxScreens is how many pictures a work page holds: its first screen and twelve screenshots.
	maxScreens = 13
)

// section is one of a work's screenshots, as library.GalleryWork keeps them.
type section = struct {
	Name   string              `json:"name"`
	Image  *string             `json:"image"`
	Source library.MaybeString `json:"source,omitzero"`
}

// pageScreens shows a work's whole pages screen by screen (PAGES.md 作品页): each screenshot that is a whole page as its
// top screen, and its first screen's page cut into the screens left room for after the screenshots, the rest leading
// them; with no room left, the page's top screen alone.
func pageScreens(w *library.GalleryWork) {
	for i := range w.Sections {
		if img := w.Sections[i].Image; img != nil {
			if top := screens(*img, 1); len(top) == 1 {
				w.Sections[i].Image = &top[0]
			}
		}
	}
	if w.Poster == nil {
		return
	}
	cut := screens(*w.Poster, max(1, maxScreens-len(w.Sections)))
	if len(cut) == 0 {
		return
	}
	pages := make([]section, 0, len(cut)-1+len(w.Sections))
	for i := range cut[1:] {
		pages = append(pages, section{Image: &cut[1+i]})
	}
	w.Poster, w.Sections = &cut[0], append(pages, w.Sections...)
}

// lateScreens is a work's picture that came after its read (WorkMedia) as it is shown: a whole page's top screen, and
// for the first screen the page's further screens, which follow the screenshots (an open page fetches those by their
// place, so nothing goes before them).
func lateScreens(w *library.GalleryWork, part Part, data *string) (*string, []string) {
	switch {
	case part == Poster:
		if cut := screens(*data, max(1, maxScreens-len(w.Sections))); len(cut) > 0 {
			return &cut[0], cut[1:]
		}
	case part >= 0:
		if top := screens(*data, 1); len(top) == 1 {
			return &top[0], nil
		}
	}
	return data, nil
}

// screens is a picture that is a whole page cut into screens of 16:10, top to bottom, at most most of them (taller
// screens when the page needs more), each a JPEG data URL; with most 1, the page's first screen alone. nil when it is
// no whole page or cannot be read. A sliver left at the foot, under a quarter of a screen, joins the screen above.
func screens(picture string, most int) []string {
	_, encoded, ok := strings.Cut(picture, ";base64,")
	if !ok || most < 1 {
		return nil
	}
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return nil
	}
	if c, _, err := image.DecodeConfig(bytes.NewReader(data)); err != nil || c.Width <= 0 || c.Height < longPage*c.Width {
		return nil
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil
	}
	sub, ok := img.(interface {
		SubImage(image.Rectangle) image.Image
	})
	if !ok {
		return nil
	}
	b := img.Bounds()
	h := b.Dx() * 10 / 16
	if most > 1 {
		h = max(h, (b.Dy()+most-1)/most)
	}
	var out []string
	for y := b.Min.Y; y < b.Max.Y && len(out) < most; y += h {
		end := min(y+h, b.Max.Y)
		if b.Max.Y-end < h/4 && most > 1 {
			end = b.Max.Y
		}
		var buf bytes.Buffer
		if encjpeg.Encode(&buf, sub.SubImage(image.Rect(b.Min.X, y, b.Max.X, end)), &encjpeg.Options{Quality: 88}) != nil {
			return nil
		}
		out = append(out, "data:image/jpeg;base64,"+base64.StdEncoding.EncodeToString(buf.Bytes()))
		if end == b.Max.Y {
			break
		}
	}
	return out
}
