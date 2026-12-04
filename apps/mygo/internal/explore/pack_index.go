package explore

import (
	"cmp"
	"fmt"
	"strings"

	"trie/internal/packstore"
)

// A content pack's index (HANDOFF.md 材料) is its manifest.json, from which the agent interface builds what
// the reader's AI reads. The index describes; it gives no task, as the task is what the reader says to their AI.

// wordsInIndex is the most a work's gallery's words run to in its index; longer ones go in text.md.
const wordsInIndex = 1500

// categories are a work's categories in the index, by its kind.
var categories = map[string]string{KindWebsite: "website", KindEffect: "motion", KindBrand: "brand", KindType: "type-in-use"}

// manifest is c's manifest: its properties, then what the pack holds and what it does not.
func (c PackContent) manifest(pics []PackPicture, placedPics, films []placed, in media, text int, words string) packstore.Manifest {
	// An article in one of Explore's doors keeps the door's category: an article on type in use is still about type.
	m := packstore.Manifest{Shape: packstore.ShapeArticle, Category: categories[c.Kind], Name: c.Title, Source: c.Page, From: c.From,
		Site: c.Site, Authors: c.Authors, Captured: now().Format("2006-01-02"), Words: words}
	if c.Work {
		m.Shape = packstore.ShapeWork
		m.Designer = storedWords.Replace(c.Designer)
	}
	m.Published = c.published()
	for _, f := range c.Facts {
		if len(f.Values) > 0 {
			label := f.Label
			if n := factNames[label]; n != "" {
				label = n
			}
			m.Facts = append(m.Facts, packstore.Fact{Label: label, Values: factValues(f.Values)})
		}
	}
	if text > 0 {
		m.Text = &packstore.Text{File: "text.md", Chars: text}
	}
	for i, p := range placedPics {
		id := pictureID(i)
		if len(p.files) == 0 {
			if p.src != "" {
				where := p.src
				if strings.HasPrefix(where, "data:") {
					where = "" // a picture the page held, which did not decode or fit
				}
				m.Missing = append(m.Missing, packstore.Missing{What: "picture " + id + pictureName(pics[i]), Address: where, Why: p.why})
			}
			continue
		}
		q := packstore.Picture{ID: id, Files: p.files, W: p.w, H: p.h, OW: p.ow, OH: p.oh, LastH: p.lastH, Name: pics[i].Name,
			NameFrom: pics[i].NameFrom, Key: packstore.SourceKey(pics[i].Src)}
		if q.Name != "" && q.NameFrom == "" {
			q.NameFrom = "gallery"
		}
		if !strings.HasPrefix(p.src, "data:") {
			q.Src = p.src
		}
		m.Pictures = append(m.Pictures, q)
	}
	for i, f := range films {
		// A film whose own address is not known is given by the page it plays on.
		g := packstore.Film{ID: fmt.Sprintf("f%02d", i+1), Link: cmp.Or(f.link, c.Page), Poster: f.poster}
		if f.name != "Film" {
			g.Name = f.name
		}
		switch v := f.film; {
		case v != nil:
			g.Length, g.W, g.H = v.Length.Seconds(), v.W, v.H
			for _, s := range v.Stills {
				g.Stills = append(g.Stills, packstore.Still{File: f.dir + "/" + s.File, Time: s.At.Seconds()})
			}
			g.Sheet = f.dir + "/sheet.jpg"
		case f.remote:
			g.Note = "given by its address only; the film is not in this folder"
		case f.why != "":
			g.Note = "no stills: " + f.why
		}
		m.Films = append(m.Films, g)
	}
	for _, e := range in.embeds {
		m.Embeds = append(m.Embeds, packstore.Link{N: e.n, Text: e.text, Href: e.href})
	}
	for _, e := range in.examples {
		m.Interactive = append(m.Interactive, packstore.Link{N: e.n, Text: e.text, Href: e.href})
	}
	return m
}

// pictureName is a picture's name for a list of what is missing, after its ID; "" for one with none.
func pictureName(p PackPicture) string {
	if p.Name == "" {
		return ""
	}
	return ` ("` + p.Name + `")`
}
