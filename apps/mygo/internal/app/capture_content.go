package app

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"trie/internal/explore"
	"trie/internal/library"
	"trie/internal/locales"
	"trie/internal/theme"
)

// What 拓本 takes (PAGES.md 拓本): the thing the page is about. A work of a gallery that collects websites, with a site
// of its own, is that site, taken live, its gallery's account of it at the foot of its README; anything else (an
// article, a work of another gallery, a site's work without a site) is its own content, written from what the reader
// has without opening a page.

// Kinds of pack, as packItem.Kind keeps them: a live page, a work's content, an article's content.
const (
	packLive    = ""
	packWork    = "work"
	packArticle = "article"
)

// packSubject is what the reader's page captures: the address taken live (or, for content, the page the reader has
// open), the pack's kind, and the content it is written from or, for a live site, its gallery's account of it.
func (a *App) packSubject(rp *readerPage, art *library.Article) (link, kind string, content *explore.PackContent) {
	c := a.packContent(rp, art)
	if w := rp.work; w != nil && w.Site != nil && strings.TrimSpace(*w.Site) != "" && a.collectsSites(art) {
		return strings.TrimSpace(*w.Site), packLive, c
	}
	kind = packArticle
	if rp.work != nil {
		kind = packWork
	}
	return art.URL, kind, c
}

// collectsSites tells whether art's gallery collects websites, whose works' sites are the works themselves.
func (a *App) collectsSites(art *library.Article) bool {
	src := a.sourceOf(art)
	return src != nil && a.opt.Explore != nil && a.opt.Explore.CollectsSites(*src)
}

// packContent is what the reader has of the page, as a content pack is written from it.
func (a *App) packContent(rp *readerPage, art *library.Article) *explore.PackContent {
	c := &explore.PackContent{Work: rp.work != nil, Title: titleOf(art.Title), Page: art.URL, Authors: art.Authors}
	if src := a.sourceOf(art); src != nil {
		c.From = nameOf(src)
	}
	if art.PublishedAt != nil {
		c.Published, _, _ = strings.Cut(*art.PublishedAt, "T")
	}
	if rp.content != nil {
		c.HTML = rp.content.HTML
	}
	w := rp.work
	if w == nil {
		for _, cl := range a.lib.Clips {
			if cl.ArticleID == art.ID {
				c.Clips = append(c.Clips, explore.PackClip{Text: cl.Text, Note: cl.Note})
			}
		}
		return c
	}
	if w.Name != "" {
		c.Title = w.Name
	}
	if w.Site != nil {
		c.Site = strings.TrimSpace(*w.Site)
	}
	if w.Designer != nil {
		c.Designer = *w.Designer
	}
	for _, f := range w.Facts {
		c.Facts = append(c.Facts, explore.PackFact{Label: f.Label, Values: f.Values})
	}
	if w.BuiltWith != nil && *w.BuiltWith != "" && !slices.ContainsFunc(c.Facts, func(f explore.PackFact) bool { return f.Label == "技术" }) {
		c.Facts = append(c.Facts, explore.PackFact{Label: "技术", Values: []string{*w.BuiltWith}})
	}
	if src := held(w.Poster, w.PosterSource); src != "" {
		c.Pictures = append(c.Pictures, explore.PackPicture{Src: src, Name: "First screen"})
	}
	for _, s := range w.Sections {
		if src := held(s.Image, s.Source); src != "" {
			c.Pictures = append(c.Pictures, explore.PackPicture{Src: src, Name: s.Name})
		}
	}
	if src := held(w.Video, w.VideoSource); src != "" {
		c.Films = append(c.Films, src)
	}
	return c
}

// held is a work's picture or film as it is held: its data URL or address, else its source's address; "" for none.
func held(v *string, source library.MaybeString) string {
	if v != nil && strings.TrimSpace(*v) != "" {
		return strings.TrimSpace(*v)
	}
	if source.Value != nil {
		return strings.TrimSpace(*source.Value)
	}
	return ""
}

// packCover is the file a pack's first picture is read from: a live pack's first screen, a content pack's first
// picture; "" for none.
func packCover(dir string) string {
	if f := filepath.Join(dir, "screens", "00.jpg"); fileThere(f) {
		return f
	}
	if pics := packPictures(dir); len(pics) > 0 {
		return filepath.Join(dir, filepath.FromSlash(pics[0]))
	}
	return ""
}

// packPictures are a content pack's pictures in order, as paths in it.
func packPictures(dir string) []string {
	entries, _ := os.ReadDir(filepath.Join(dir, "pictures"))
	var out []string
	for _, e := range entries {
		if !e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			out = append(out, "pictures/"+e.Name())
		}
	}
	return out // os.ReadDir sorts by name: 01, 02…
}

// The proof an article of words alone keeps as its picture, at the card's dots and the thumbnail's, one pixel a dot,
// hidden in its pack: not the article's, so not listed for the reader's AI.
const proofCard, proofThumb = ".proof.png", ".proof-thumb.png"

// saveProof keeps g in the pack at dir.
func saveProof(dir string, g *dotPic) {
	for name, grid := range map[string]*dotGrid{proofCard: g.card, proofThumb: g.thumb} {
		if grid == nil {
			continue
		}
		img := image.NewNRGBA(image.Rect(0, 0, grid.cols, grid.rows))
		for i, c := range grid.c {
			img.SetNRGBA(i%grid.cols, i/grid.cols, color.NRGBA{c.R, c.G, c.B, c.A})
		}
		var b bytes.Buffer
		if png.Encode(&b, img) == nil {
			_ = os.WriteFile(filepath.Join(dir, name), b.Bytes(), 0o644)
		}
	}
}

// readProof is the proof kept in the pack at dir; nil for none.
func readProof(dir string) *dotPic {
	read := func(name string) *dotGrid {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return nil
		}
		img, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			return nil
		}
		b := img.Bounds()
		g := &dotGrid{cols: b.Dx(), rows: b.Dy(), c: make([]ui.Color, b.Dx()*b.Dy())}
		for i := range g.c {
			c := color.NRGBAModel.Convert(img.At(b.Min.X+i%g.cols, b.Min.Y+i/g.cols)).(color.NRGBA)
			g.c[i] = ui.Color{R: c.R, G: c.G, B: c.B, A: c.A}
		}
		return g
	}
	card := read(proofCard)
	if card == nil {
		return nil
	}
	return &dotPic{card: card, thumb: read(proofThumb)}
}

// proofImage is the proof g as the card shows it developed, w px wide at 16:10: each dot a round dot of its colour on
// the window's ground. nil for no proof.
func proofImage(g *dotPic, w int) image.Image {
	if g == nil || g.card == nil || g.card.cols == 0 {
		return nil
	}
	d := g.card
	h := w * 10 / 16
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	ground := color.NRGBA{theme.Window.R, theme.Window.G, theme.Window.B, 255}
	for i := range img.Pix {
		img.Pix[i] = [4]uint8{ground.R, ground.G, ground.B, ground.A}[i%4]
	}
	cell := float64(w) / float64(d.cols)
	top := (float64(h) - cell*float64(d.rows)) / 2
	r := cell * 0.32
	for i, c := range d.c {
		cx, cy := (float64(i%d.cols)+0.5)*cell, top+(float64(i/d.cols)+0.5)*cell
		for y := int(cy - r - 1); y <= int(cy+r+1); y++ {
			for x := int(cx - r - 1); x <= int(cx+r+1); x++ {
				if x < 0 || y < 0 || x >= w || y >= h {
					continue
				}
				dx, dy := float64(x)+0.5-cx, float64(y)+0.5-cy
				if k := r + 0.5 - math.Sqrt(dx*dx+dy*dy); k > 0 {
					a := min(1, k) * float64(c.A) / 255
					o := img.PixOffset(x, y)
					for j, v := range [3]uint8{c.R, c.G, c.B} {
						img.Pix[o+j] = uint8(float64(img.Pix[o+j])*(1-a) + float64(v)*a + 0.5)
					}
				}
			}
		}
	}
	return img
}

func fileThere(f string) bool {
	st, err := os.Stat(f)
	return err == nil && !st.IsDir()
}

// packBrief is what 复制 gives the reader's AI for it, its folder at dir: rebuild a live page; borrow from a work's
// design; draw on an article.
func packBrief(it *packItem, dir string) string {
	switch it.Kind {
	case packWork:
		return locales.CaptureBriefWork(it.Name, it.URL, dir)
	case packArticle:
		return locales.CaptureBriefArticle(it.Name, it.URL, dir)
	}
	return locales.CaptureBrief(it.Name, it.URL, dir)
}
