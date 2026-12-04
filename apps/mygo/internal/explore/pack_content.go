package explore

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/mail"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	nethtml "golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"trie/internal/extract"
	"trie/internal/fetch"
	"trie/internal/packstore"
)

// A content pack is the subject itself, rather than the site that publishes it: an article's text and pictures as the
// reader has them, or a work's pictures and facts as its gallery gives them. No page is opened: what the app has is
// written, and the pictures and films it holds only the addresses of are fetched, so a pack is made in seconds. What it
// holds and how its index speaks to the reader's AI go by its kind (HANDOFF.md 两种形态).

// The kinds of thing a pack is of (HANDOFF.md 两种形态), as PackContent.Kind and the app's items keep them.
const (
	KindWebsite = "website" // a work of a gallery of websites
	KindEffect  = "effect"  // a motion piece or a technique
	KindBrand   = "brand"   // a brand's visual identity
	KindType    = "type-in-use"
	KindArticle = "article" // anything else
)

// PackContent is what a content pack is made from.
type PackContent struct {
	Work bool // a work a gallery shows; else an article
	// Kind is what the pack is of (KindWebsite…); "" for an article, or a work's of no kind.
	Kind string
	// Title is the work's or article's; From the gallery's or publication's name; Page the address it was read at.
	Title, From, Page string
	Authors           []string
	Published         string
	// HTML is the article's body, or the gallery's text about the work, as the reader keeps it.
	HTML string
	// Site is a work's own site, if any; Facts are a work's, as its gallery labels them.
	Site     string
	Designer string
	Facts    []PackFact
	// Pictures are a work's, in its gallery's order (an article's are read from HTML); Films a work's recordings.
	Pictures []PackPicture
	Films    []PackFilm
	// Fetch reads the pictures and films held by address; nil reads them with a fetch.New of its own.
	Fetch fetch.Fetch
}

// PackFact is one of a work's facts.
type PackFact struct {
	Label  string
	Values []string
}

// PackPicture is a picture: Src is a data: URL or an address; Name is what its gallery calls it (a section's name), or
// the words the page gives it, its caption or alt text, as NameFrom tells ("caption", "alt"; "" for a gallery's name).
type PackPicture struct {
	Src, Name, NameFrom string
}

// packLink is an embed or an interactive figure of an article's body: its number, its words and where it goes.
type packLink struct {
	n          int
	text, href string
}

// factNames are the facts' labels as the manifest names them.
var factNames = map[string]string{"配色": "Palette", "字体": "Typefaces", "技术": "Technology", "评分": "Scores", "荣誉": "Awards",
	"标签": "Tags", "功能": "Features", "风格": "Styles", "分类": "Categories", "类别": "Categories", "平台": "Platforms",
	"字体类别": "Type collection", "收录": "Added", "颜色占比": "Colour usage", "提交者": "Submitted by", "截图视口": "Screenshot viewport"}

// storedWords are the words the reader keeps a work's facts in that are its own, not the gallery's: a score's name
// ("总分 7.33"), and the mark that joins a work's makers.
var storedWords = strings.NewReplacer("总分 ", "Overall ", "设计 ", "Design ", "可用性 ", "Usability ", "创意 ", "Creativity ",
	"内容 ", "Content ", "、", ", ")

// factValues are a fact's values in the index's words.
func factValues(values []string) []string {
	out := make([]string, len(values))
	for i, v := range values {
		out[i] = storedWords.Replace(v)
	}
	return out
}

// WriteContentPack writes the content pack of c into dir, which must not exist yet: written beside it and moved into
// place when whole, so dir is either a whole pack or absent. progress, which may be nil, hears how far it has come.
// The Pack it returns counts its pictures in Images and the films it gives stills of in Films.
func WriteContentPack(ctx context.Context, c PackContent, dir string, progress PackProgress) (*Pack, error) {
	if _, err := os.Stat(dir); err == nil {
		return nil, fmt.Errorf("explore: %s exists", dir)
	}
	work := dir + ".part"
	os.RemoveAll(work)
	defer os.RemoveAll(work)
	c.Authors = authorNames(c.Authors)
	if err := os.MkdirAll(filepath.Join(work, "pictures"), 0o755); err != nil {
		return nil, err
	}
	// A work's pictures in its gallery's order, then any its text holds; an article's in reading order.
	pics, films := slices.Clone(c.Pictures), slices.Clone(c.Films)
	in := bodyMedia(c.HTML)
	for _, p := range in.pics {
		if !slices.ContainsFunc(pics, func(q PackPicture) bool { return q.Src == p.Src }) {
			pics = append(pics, p)
		}
	}
	for _, f := range in.films {
		if !slices.ContainsFunc(films, func(g PackFilm) bool { return g.Src == f.Src }) {
			films = append(films, f)
		}
	}
	// The text names a picture by its ID in the index, which says too why the pack does not hold one it lacks, and a
	// film by its address; so it is written first, and what it weighs comes off packBudget before the pictures do.
	ids := map[string]string{}
	for i, p := range pics {
		if _, ok := ids[p.Src]; !ok && p.Src != "" {
			ids[p.Src] = pictureID(i)
		}
	}
	filmSrcs := make([]string, len(films))
	for i, f := range films {
		filmSrcs[i] = f.Src
	}
	where := func(src string) string {
		if id := ids[src]; id != "" || strings.HasPrefix(src, "data:") {
			return id // a film held in the page is left out: the index lists it
		}
		return src
	}
	text, hasText := c.markdown(where, filmSrcs)
	// A work's gallery says little of it, as a rule, and the index has its facts: short words go in the index, not a
	// text.md.
	words := ""
	if c.Work {
		w, said := markdownText(c.HTML, c.Page, where, filmSrcs...)
		if w = strings.TrimSpace(w); len([]rune(w)) <= wordsInIndex {
			if !said {
				w = "" // the marks of pictures and films alone, which the index lists
			}
			words, hasText = w, false
		}
	}
	// A text past packBudget alone is cut there, at a character's start; the index says where the whole is.
	cut := hasText && len(text) > packBudget
	if cut {
		n := packBudget
		for n > 0 && !utf8.RuneStart(text[n]) {
			n--
		}
		text = text[:n]
	}
	room := packBudget // what the pictures and stills may weigh
	if hasText {
		room -= len(text)
	}
	tell := &packTeller{fn: progress}
	total := len(pics) + len(films) + 1
	var mu sync.Mutex
	done := 0
	// step hears a picture or a film done; progress hears of it one call at a time.
	step := func() {
		mu.Lock()
		defer mu.Unlock()
		done++
		tell.at(float64(done)/float64(total), nil)
	}
	client := c.Fetch
	if client == nil {
		client = fetch.New(2*len(pics) + 8).Fetch // a request a picture, again once, and their redirects
	}
	// The films' stills while the pictures are read; the stills come first in the budget, as they are few and small.
	used := 0
	shots := make([]placed, len(films))
	var filming sync.WaitGroup
	filming.Go(func() {
		held := 0
		for _, f := range films {
			if strings.HasPrefix(f.Src, "data:") {
				held++
			}
		}
		each := stillsEach(held)
		var u int
		for i, f := range films {
			if ctx.Err() == nil {
				shots[i] = placeFilm(ctx, work, i, f, each, room, &u)
			}
			step()
		}
		mu.Lock()
		used += u
		mu.Unlock()
	})
	srcs := make([]string, len(pics))
	for i, p := range pics {
		srcs[i] = p.Src
	}
	reads := readPictures(ctx, client, srcs, step)
	filming.Wait()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	placedPics := make([]placed, len(pics))
	fits := fitPictures(reads, room-used)
	for i, r := range reads {
		placedPics[i] = placePicture(work, i, srcs[i], r, fits[i], room, &used)
	}
	for i, f := range films {
		if j := slices.IndexFunc(pics, func(p PackPicture) bool { return p.Src == f.Poster }); f.Poster != "" && j >= 0 && len(placedPics[j].files) > 0 {
			shots[i].poster = pictureID(j)
		}
	}
	// No empty folder: one with nothing in it is not removed by Remove.
	os.Remove(filepath.Join(work, "pictures"))
	os.Remove(filepath.Join(work, "frames"))
	p := &Pack{URL: c.Page, Title: c.Title}
	if hasText {
		if err := os.WriteFile(filepath.Join(work, "text.md"), []byte(text), 0o644); err != nil {
			return nil, err
		}
		p.Text = len([]rune(text))
	}
	for _, s := range placedPics {
		if len(s.files) > 0 {
			p.Images++
		}
	}
	for _, s := range shots {
		if s.film != nil {
			p.Films++
		}
	}
	m := c.manifest(pics, placedPics, shots, in, p.Text, words)
	if cut {
		m.Missing = append(m.Missing, packstore.Missing{What: "the rest of the text", Address: c.Page,
			Why: fmt.Sprintf("past the %d MB Trie gives one item", packBudget>>20)})
	}
	if err := packstore.WriteManifest(work, m); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := os.Rename(work, dir); err != nil {
		return nil, err
	}
	tell.at(1, nil)
	return p, nil
}

// pictureID is the ID the index gives the pack's picture i, and the text names it by.
func pictureID(i int) string { return fmt.Sprintf("p%02d", i+1) }

// authorNames are authors as a feed gives them, each written as a name: an address with its owner's name in it, as
// RSS writes them ("hi@antfu.me (Anthony Fu)"), as the name; several names in one ("Megan Chan, Rachel Banawa"), each
// on its own, when each is a whole name (two to four words, each capitalised), so that "Chan, Megan" stays one.
func authorNames(authors []string) []string {
	var out []string
	for _, s := range authors {
		if a, err := mail.ParseAddress(s); err == nil && a.Name != "" {
			s = a.Name
		}
		parts := nameSeparators.Split(s, -1)
		if len(parts) > 1 && !slices.ContainsFunc(parts, func(p string) bool { return !wholeName.MatchString(strings.TrimSpace(p)) }) {
			for _, p := range parts {
				out = append(out, strings.TrimSpace(p))
			}
			continue
		}
		out = append(out, s)
	}
	return out
}

var (
	// nameSeparators part the names of several authors given as one.
	nameSeparators = regexp.MustCompile(`\s*(?:,|;|&|\band\b)\s*`)
	// wholeName is a person's whole name: two to four capitalised words.
	wholeName = regexp.MustCompile(`^\p{Lu}[\p{L}'’.-]*(?:\s+\p{Lu}[\p{L}'’.-]*){1,3}$`)
)

// readSrc is the bytes of src: a data: URL's own, or what its address answers. What they are is read from them, not
// from the type they are given as (checkPicture).
func readSrc(ctx context.Context, client fetch.Fetch, src string, most int) ([]byte, error) {
	if rest, ok := strings.CutPrefix(src, "data:"); ok {
		meta, payload, ok := strings.Cut(rest, ",")
		if !ok {
			return nil, fmt.Errorf("not a data URL")
		}
		var data []byte
		var err error
		if strings.HasSuffix(meta, ";base64") {
			data, err = base64.StdEncoding.DecodeString(payload)
		} else {
			var s string
			s, err = url.PathUnescape(payload)
			data = []byte(s)
		}
		if err == nil && len(data) > most {
			err = fmt.Errorf("larger than %d MB", most>>20)
		}
		return data, err
	}
	res, err := client(ctx, src, anyPublic, most)
	if err != nil && ctx.Err() == nil && fetch.Unanswered(err) {
		res, err = client(ctx, src, anyPublic, most) // a connection dropped on the way, once more
	}
	switch {
	case err != nil:
		return nil, err
	case res.Status != 200 || len(res.Body) == 0:
		return nil, fmt.Errorf("answered %d", res.Status)
	}
	return res.Body, nil
}

// media is what an article's body shows besides its words.
type media struct {
	pics             []PackPicture
	films            []PackFilm
	embeds, examples []packLink
}

// bodyMedia is what an article's body shows: its pictures in reading order, each named by its caption or alt text; its
// films, with the picture each is shown by; and its embeds and interactive figures, numbered as text.md numbers them.
func bodyMedia(body string) (out media) {
	root, err := nethtml.Parse(strings.NewReader("<body>" + body + "</body>"))
	if err != nil {
		return out
	}
	seen := map[string]bool{}
	var walk func(n *nethtml.Node, caption string)
	walk = func(n *nethtml.Node, caption string) {
		if n.Type == nethtml.ElementNode {
			switch n.DataAtom {
			case atom.Figure:
				for c := n.FirstChild; c != nil; c = c.NextSibling {
					if c.DataAtom == atom.Figcaption {
						caption = words(textOf(c))
					}
				}
			case atom.P:
				if k, ok := strings.CutPrefix(attrOf(n, "id"), embedPrefix); ok {
					e := packLink{n: len(out.embeds) + 1, text: words(textOf(n))}
					if len(out.embeds) > 0 {
						e.n = out.embeds[len(out.embeds)-1].n + 1
					}
					if v, err := strconv.Atoi(k); err == nil {
						e.n = v
					}
					for c := n.FirstChild; c != nil && e.href == ""; c = c.NextSibling {
						if c.DataAtom == atom.A {
							e.href = attrOf(c, "href")
						}
					}
					out.embeds = append(out.embeds, e)
				}
			case atom.A:
				if words(textOf(n)) == extract.InteractiveExample {
					out.examples = append(out.examples, packLink{n: len(out.examples) + 1, href: attrOf(n, "href")})
				}
			case atom.Img:
				src := attrOf(n, "src")
				if src != "" && !seen[src] {
					seen[src] = true
					p := PackPicture{Src: src, Name: caption, NameFrom: "caption"}
					if p.Name == "" {
						p.Name, p.NameFrom = words(attrOf(n, "alt")), "alt"
					}
					if p.Name == "" {
						p.NameFrom = ""
					}
					out.pics = append(out.pics, p)
				}
				if f := attrOf(n, "data-reader-film"); f != "" && !seen[f] {
					seen[f] = true
					out.films = append(out.films, PackFilm{Src: f, Link: f, Poster: src})
				}
			case atom.Video, atom.Source:
				if f := attrOf(n, "src"); f != "" && !seen[f] {
					seen[f] = true
					out.films = append(out.films, PackFilm{Src: f, Link: f})
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c, caption)
		}
	}
	walk(root, "")
	return out
}

// zeroWidth takes out the zero-width spaces a page leaves in its words.
var zeroWidth = strings.NewReplacer("\u200b", "", "\ufeff", "")

// words is s on one line, its runs of spaces one and its zero-width spaces gone.
func words(s string) string {
	return strings.Join(strings.Fields(zeroWidth.Replace(s)), " ")
}

// markdown is text.md: the title and where it is from, then the article, or what the page says of the work. hasText
// tells there is any of those, past the title: a work's facts are the index's.
func (c PackContent) markdown(local func(string) string, films []string) (text string, hasText bool) {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n", c.Title)
	var by []string
	if len(c.Authors) > 0 {
		by = append(by, strings.Join(c.Authors, ", "))
	}
	if c.From != "" && !slices.Contains(c.Authors, c.From) { // a writer's own blog is named after them
		by = append(by, c.From)
	}
	if len(by) > 0 {
		fmt.Fprintf(&b, "%s  \n", strings.Join(by, " · "))
	}
	if d := c.published(); d != "" {
		fmt.Fprintf(&b, "Published %s  \n", d)
	}
	fmt.Fprintf(&b, "%s\n\n", c.Page)
	body, said := markdownText(c.HTML, c.Page, local, films...)
	body = strings.TrimSpace(body)
	if body != "" {
		b.WriteString(body + "\n\n")
	}
	return strings.TrimRight(b.String(), "\n") + "\n", said
}

// published is the date the pack gives c, in its index and its text alike: the feed's, unless the gallery dates the
// entry on its page, in its own time, which its facts give (the feed's date, in UTC, may be a day off).
func (c PackContent) published() string {
	if slices.ContainsFunc(c.Facts, func(f PackFact) bool { return f.Label == "收录" && len(f.Values) > 0 }) {
		return ""
	}
	return c.Published
}
