package app

import (
	"slices"
	"strings"

	"trie/internal/explore"
	"trie/internal/library"
)

// What Trie prepares for an agent (HANDOFF.md): the thing the page is about, by its kind, written from what the reader
// has without opening a page: a website, an effect, a brand, type in use or an article.

// packArticle is an item's kind until its page is read and its content's kind is known (explore.KindWebsite…).
const packArticle = explore.KindArticle

// packSubject is what the reader's page captures: the page the reader has open, the pack's kind and the content it is
// written from.
func (a *App) packSubject(rp *readerPage, art *library.Article) (link, kind string, content *explore.PackContent) {
	c := a.packContent(rp, art)
	c.Kind = a.packKind(art)
	return art.URL, c.Kind, c
}

// packKind is what art's page is about (HANDOFF.md 两种形态): a website on a gallery of websites, whichever
// door it came through; else an effect, a brand or type in use by the first of its doors that is one, the sections its
// subscriptions read last; else an article.
func (a *App) packKind(art *library.Article) string {
	if a.collectsSites(art) {
		return explore.KindWebsite
	}
	for _, k := range append(a.kindsOf(art), a.sectionKinds(art)...) {
		switch k {
		case "motion":
			return explore.KindEffect
		case "brand":
			return explore.KindBrand
		case "type":
			return explore.KindType
		}
	}
	return explore.KindArticle
}

// collectsSites tells whether art's gallery collects websites, whose works' sites are the works themselves.
func (a *App) collectsSites(art *library.Article) bool {
	src := a.sourceOf(art)
	return src != nil && a.opt.Explore != nil && a.opt.Explore.CollectsSites(*src)
}

// sectionKinds are the kinds of the gallery sections that art's subscriptions read (explore.Service.SectionKinds):
// an article read from a section's feed is of that section's door whether or not Explore lists it now.
func (a *App) sectionKinds(art *library.Article) []string {
	if a.opt.Explore == nil {
		return nil
	}
	var out []string
	for _, id := range memberships(art) {
		if src := a.source(id); src != nil {
			out = append(out, a.opt.Explore.SectionKinds(*src)...)
		}
	}
	return out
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
		if len(c.Authors) == 0 && rp.content.Byline != "" {
			c.Authors = []string{rp.content.Byline} // the feed names no author; the page does
		}
	}
	w := rp.work
	if w == nil {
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
	for _, s := range workPictureStages(w) {
		if s == 0 {
			c.Pictures = append(c.Pictures, explore.PackPicture{Src: held(w.Poster, w.PosterSource), Name: w.PosterName}) // none when the gallery gives none
		} else {
			sec := w.Sections[s-1]
			c.Pictures = append(c.Pictures, explore.PackPicture{Src: held(sec.Image, sec.Source), Name: sec.Name})
		}
	}
	// The recording is given by its address, with stills read from the copy the library holds; one the gallery refuses to
	// readers by its address alone, with the gallery's poster as its poster.
	if src := held(w.Video, w.VideoSource); src == "" && w.VideoURL != nil {
		c.Films = append(c.Films, explore.PackFilm{Src: *w.VideoURL, Link: *w.VideoURL, Poster: held(w.Poster, w.PosterSource)})
	} else if src != "" {
		f := explore.PackFilm{Src: src}
		switch {
		case w.VideoURL != nil:
			f.Link = *w.VideoURL
		case !strings.HasPrefix(src, "data:"):
			f.Link = src
		}
		c.Films = append(c.Films, f)
	}
	// The clips its pictures are stills of (Awwwards' elements), by their address, each still its poster.
	for _, s := range w.Sections {
		if s.Film != nil && *s.Film != "" {
			c.Films = append(c.Films, explore.PackFilm{Src: *s.Film, Link: *s.Film, Name: s.Name, Poster: held(s.Image, s.Source)})
		}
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
