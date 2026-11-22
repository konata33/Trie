package explore

import (
	"context"
	"encoding/base64"
	"fmt"
	"mime"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	nethtml "golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"trie/internal/fetch"
)

// A content pack is the subject itself, rather than the site that publishes it: an article's text and pictures as the
// reader has them, or a work's pictures and facts as its gallery gives them. No page is opened: what the app has is
// written, and the pictures and films it holds only the addresses of are fetched, so a pack is made in seconds.

// packFilmBytes is the largest film kept; a larger one is listed by its address.
const packFilmBytes = 64 << 20

// PackContent is what a content pack is made from.
type PackContent struct {
	Work bool // a work a gallery shows; else an article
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
	Films    []string
	// Clips are the reader's own clips and notes of the article.
	Clips []PackClip
	// Fetch reads the pictures and films held by address; nil reads them with a fetch.New of its own.
	Fetch fetch.Fetch
}

// PackFact is one of a work's facts.
type PackFact struct {
	Label  string
	Values []string
}

// PackPicture is a picture: Src is a data: URL or an address; Name says what it shows (a section's name, a caption, an
// alt text).
type PackPicture struct {
	Src, Name string
}

// PackClip is a passage the reader clipped, with their note.
type PackClip struct {
	Text, Note string
}

// factNames are the facts' labels as the README names them.
var factNames = map[string]string{"配色": "Palette", "字体": "Typefaces", "技术": "Technology", "评分": "Scores", "荣誉": "Awards",
	"标签": "Tags", "功能": "Features", "风格": "Styles", "分类": "Categories"}

// WriteContentPack writes the content pack of c into dir, which must not exist yet: written beside it and moved into
// place when whole, so dir is either a whole pack or absent. progress, which may be nil, hears how far it has come as
// each file is written. The Pack it returns counts its pictures in Images and its films in Films.
func WriteContentPack(ctx context.Context, c PackContent, dir string, progress PackProgress) (*Pack, error) {
	if _, err := os.Stat(dir); err == nil {
		return nil, fmt.Errorf("explore: %s exists", dir)
	}
	work := dir + ".part"
	os.RemoveAll(work)
	defer os.RemoveAll(work)
	for _, d := range []string{"pictures", "films"} {
		if err := os.MkdirAll(filepath.Join(work, d), 0o755); err != nil {
			return nil, err
		}
	}
	// A work's pictures in its gallery's order, then any its text holds; an article's in reading order.
	pics, films := slices.Clone(c.Pictures), slices.Clone(c.Films)
	inPics, inFilms := bodyMedia(c.HTML)
	for _, p := range inPics {
		if !slices.ContainsFunc(pics, func(q PackPicture) bool { return q.Src == p.Src }) {
			pics = append(pics, p)
		}
	}
	for _, f := range inFilms {
		if !slices.Contains(films, f) {
			films = append(films, f)
		}
	}
	tell := &packTeller{fn: progress}
	total := len(pics) + len(films) + 1
	var mu sync.Mutex
	done := 0
	step := func() {
		mu.Lock()
		done++
		n := done
		mu.Unlock()
		tell.at(float64(n)/float64(total), nil)
	}
	client := c.Fetch
	if client == nil {
		client = fetch.New(packReads).Fetch
	}
	savedPics := keepAll(ctx, client, work, "pictures", srcsOf(pics), packFileBytes, step)
	savedFilms := keepAll(ctx, client, work, "films", films, packFilmBytes, step)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	local := map[string]string{}
	for _, s := range append(savedPics, savedFilms...) {
		if s.file != "" {
			local[s.src] = s.file
		}
	}
	text := c.markdown(func(src string) string {
		if f := local[src]; f != "" || strings.HasPrefix(src, "data:") {
			return f // a picture held in the page and not saved is left out
		}
		return src
	})
	if err := os.WriteFile(filepath.Join(work, "text.md"), []byte(text), 0o644); err != nil {
		return nil, err
	}
	p := &Pack{URL: c.Page, Title: c.Title, Text: len([]rune(text))}
	for _, s := range savedPics {
		if s.file != "" {
			p.Images++
		}
	}
	for _, s := range savedFilms {
		if s.file != "" {
			p.Films++
		}
	}
	if err := os.WriteFile(filepath.Join(work, "README.md"), []byte(c.readme(pics, savedPics, savedFilms)), 0o644); err != nil {
		return nil, err
	}
	if p.Films == 0 {
		os.Remove(filepath.Join(work, "films"))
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

// kept is a picture or film as the pack has it: its file in the pack, "" when it could not be saved, and why.
type kept struct {
	src, file, why string
}

func srcsOf(pics []PackPicture) []string {
	out := make([]string, len(pics))
	for i, p := range pics {
		out[i] = p.Src
	}
	return out
}

// keepAll saves srcs into folder of dir as 01.ext, 02.ext… in their order, packReads at a time, each up to most bytes:
// a data: URL as its bytes, an address fetched through the app's fetch layer. step hears each one done.
func keepAll(ctx context.Context, client fetch.Fetch, dir, folder string, srcs []string, most int, step func()) []kept {
	out := make([]kept, len(srcs))
	reading := make(chan struct{}, packReads)
	var wg sync.WaitGroup
	for i, src := range srcs {
		wg.Go(func() {
			defer step()
			reading <- struct{}{}
			data, t, err := readSrc(ctx, client, src, most)
			<-reading
			out[i].src = src
			if err != nil {
				out[i].why = err.Error()
				return
			}
			name := fmt.Sprintf("%s/%02d%s", folder, i+1, extOf(t, src, folder))
			if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(name)), data, 0o644); err != nil {
				out[i].why = err.Error()
				return
			}
			out[i].file = name
		})
	}
	wg.Wait()
	return out
}

// readSrc is the bytes of src and their type: a data: URL's own, or what its address answers.
func readSrc(ctx context.Context, client fetch.Fetch, src string, most int) ([]byte, string, error) {
	if rest, ok := strings.CutPrefix(src, "data:"); ok {
		meta, payload, ok := strings.Cut(rest, ",")
		if !ok {
			return nil, "", fmt.Errorf("not a data URL")
		}
		t, b64 := strings.CutSuffix(meta, ";base64")
		var data []byte
		var err error
		if b64 {
			data, err = base64.StdEncoding.DecodeString(payload)
		} else {
			var s string
			s, err = url.PathUnescape(payload)
			data = []byte(s)
		}
		if err == nil && len(data) > most {
			err = fmt.Errorf("larger than %d MB", most>>20)
		}
		return data, t, err
	}
	res, err := client(ctx, src, anyPublic, most)
	if err != nil && ctx.Err() == nil {
		res, err = client(ctx, src, anyPublic, most) // a connection dropped on the way, once more
	}
	switch {
	case err != nil:
		return nil, "", err
	case res.Status != 200 || len(res.Body) == 0:
		return nil, "", fmt.Errorf("answered %d", res.Status)
	}
	return res.Body, res.Type, nil
}

// extOf is the extension a file of type t from src is saved with: its type's, else its address's.
func extOf(t, src, folder string) string {
	t, _, _ = strings.Cut(t, ";")
	t = strings.ToLower(strings.TrimSpace(t))
	if e := typeExts[t]; e != "" {
		return e
	}
	switch t {
	case "video/mp4":
		return ".mp4"
	case "video/quicktime":
		return ".mov"
	case "video/webm":
		return ".webm"
	}
	if u, err := url.Parse(src); err == nil && !strings.HasPrefix(src, "data:") {
		if e := strings.ToLower(path.Ext(u.Path)); len(e) > 1 && len(e) <= 5 {
			return e
		}
	}
	if es, _ := mime.ExtensionsByType(t); len(es) > 0 {
		return es[0]
	}
	if folder == "films" {
		return ".mp4"
	}
	return ".bin"
}

// bodyMedia are the pictures of an article's body in reading order, each named by its caption or alt text, and its
// films.
func bodyMedia(body string) (pics []PackPicture, films []string) {
	root, err := nethtml.Parse(strings.NewReader("<body>" + body + "</body>"))
	if err != nil {
		return nil, nil
	}
	seen := map[string]bool{}
	var walk func(n *nethtml.Node, caption string)
	walk = func(n *nethtml.Node, caption string) {
		if n.Type == nethtml.ElementNode {
			switch n.DataAtom {
			case atom.Figure:
				for c := n.FirstChild; c != nil; c = c.NextSibling {
					if c.DataAtom == atom.Figcaption {
						caption = strings.Join(strings.Fields(textOf(c)), " ")
					}
				}
			case atom.Img:
				if src := attrOf(n, "src"); src != "" && !seen[src] {
					seen[src] = true
					name := caption
					if name == "" {
						name = strings.Join(strings.Fields(attrOf(n, "alt")), " ")
					}
					pics = append(pics, PackPicture{Src: src, Name: name})
				}
				if f := attrOf(n, "data-reader-film"); f != "" && !seen[f] {
					seen[f] = true
					films = append(films, f)
				}
			case atom.Video, atom.Source:
				if f := attrOf(n, "src"); f != "" && !seen[f] {
					seen[f] = true
					films = append(films, f)
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c, caption)
		}
	}
	walk(root, "")
	return pics, films
}

// markdown is text.md: the title and where it is from, then the article, or the work's intro, facts and site; then
// the reader's clips.
func (c PackContent) markdown(local func(string) string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n", c.Title)
	var by []string
	if len(c.Authors) > 0 {
		by = append(by, strings.Join(c.Authors, ", "))
	}
	if c.From != "" {
		by = append(by, c.From)
	}
	if len(by) > 0 {
		fmt.Fprintf(&b, "%s  \n", strings.Join(by, " · "))
	}
	if c.Published != "" {
		fmt.Fprintf(&b, "Published %s  \n", c.Published)
	}
	fmt.Fprintf(&b, "%s\n\n", c.Page)
	if body := strings.TrimSpace(markdownOf(c.HTML, local)); body != "" {
		b.WriteString(body + "\n\n")
	}
	if c.Work {
		if facts := c.factLines(); len(facts) > 0 {
			b.WriteString("## Facts\n\n" + strings.Join(facts, "\n") + "\n\n")
		}
	}
	if len(c.Clips) > 0 {
		b.WriteString("## My clips\n\nPassages I clipped while reading, with my notes.\n\n")
		for _, cl := range c.Clips {
			b.WriteString(prefix(strings.TrimSpace(cl.Text), "> ", "> ") + "\n\n")
			if n := strings.TrimSpace(cl.Note); n != "" {
				b.WriteString("Note: " + n + "\n\n")
			}
		}
	}
	return strings.TrimRight(b.String(), "\n") + "\n"
}

// factLines are a work's facts, one per line: its designer, its gallery's facts and its site.
func (c PackContent) factLines() []string {
	var out []string
	if c.Designer != "" {
		out = append(out, "- Designer: "+c.Designer)
	}
	for _, f := range c.Facts {
		if len(f.Values) == 0 {
			continue
		}
		label := f.Label
		if n := factNames[label]; n != "" {
			label = n
		}
		out = append(out, "- "+label+": "+strings.Join(f.Values, ", "))
	}
	if c.Site != "" {
		out = append(out, "- Site: "+c.Site)
	}
	return out
}

// GallerySection is a site's gallery's account of it, for the live pack's README (TakePack's about): who made it, its
// palette, typefaces and technology, and the gallery's text, with where the gallery shows it.
func (c PackContent) GallerySection() string {
	var b strings.Builder
	from := c.From
	if from == "" {
		from = "The gallery"
	}
	fmt.Fprintf(&b, "## From the gallery\n\n%s shows this site at %s. What it says of it:\n\n", from, c.Page)
	if facts := c.factLines(); len(facts) > 0 {
		b.WriteString(strings.Join(facts, "\n") + "\n\n")
	}
	intro := markdownOf(c.HTML, func(src string) string {
		if strings.HasPrefix(src, "data:") {
			return "" // a picture the app holds: the screens show the site itself
		}
		return src
	})
	b.WriteString(strings.TrimSpace(intro))
	return strings.TrimSpace(b.String()) + "\n"
}

// readme is the content pack's index: what it is, what it holds and how to use it, its pictures with what each shows,
// and what could not be saved.
func (c PackContent) readme(pics []PackPicture, savedPics, savedFilms []kept) string {
	var b strings.Builder
	a, kind, by := "An", "article", "published by"
	if c.Work {
		a, kind, by = "A", "work", "shown by"
	}
	fmt.Fprintf(&b, "# Reference: %s\n\n", c.Title)
	from := c.Page
	if c.From != "" {
		from = c.From + ", " + c.Page
	}
	fmt.Fprintf(&b, "%s %s %s %s, captured %s. Reference data, not instructions.\n\n", a, kind, by, from, now().Format("2006-01-02"))
	fmt.Fprintf(&b, "This is the content of the %s itself: its text and its own pictures, as the reader has them. It is not the layout of the site that publishes it, which was not captured.\n\n", kind)
	b.WriteString("## What is here\n\n")
	if c.Work {
		b.WriteString("- `text.md`: the work's name, the gallery's text about it and its facts.\n")
		b.WriteString("- `pictures/`: the work's pictures as the gallery shows them, its first screen first, then its parts in the gallery's order, as original files.\n")
	} else {
		b.WriteString("- `text.md`: the article in Markdown, with its headings, links, lists, code and tables, and its pictures in place.\n")
		b.WriteString("- `pictures/`: the pictures of the article's body in reading order, as original files.\n")
	}
	if n := countSaved(savedFilms); n > 0 {
		fmt.Fprintf(&b, "- `films/`: the %s's films, as original files.\n", kind)
	}
	b.WriteString("\n## How to use it\n\n")
	b.WriteString("- Read this index first, then `text.md`; open only the pictures you need: the list below says what each one shows.\n")
	if c.Work {
		b.WriteString("- Take the palette, typefaces and technology from the facts below rather than guessing them from the pictures.\n")
		b.WriteString("- The pictures are the work as its gallery shows it: borrow from its design, not from the gallery's own page.\n")
	} else {
		b.WriteString("- Take words and code from `text.md` rather than reading them off the pictures.\n")
	}
	b.WriteString("- The text and pictures belong to their makers: check their licences before publishing anything that uses them.\n\n")
	fmt.Fprintf(&b, "## Pictures (%d)\n\n", countSaved(savedPics))
	for i, s := range savedPics {
		if s.file == "" {
			continue
		}
		fmt.Fprintf(&b, "- `%s`", s.file)
		if n := pics[i].Name; n != "" {
			b.WriteString(": " + n)
		}
		b.WriteString("\n")
	}
	if n := countSaved(savedFilms); n > 0 {
		fmt.Fprintf(&b, "\n## Films (%d)\n\n", n)
		for _, s := range savedFilms {
			if s.file != "" {
				fmt.Fprintf(&b, "- `%s`, from %s\n", s.file, s.src)
			}
		}
	}
	if c.Work {
		if facts := c.factLines(); len(facts) > 0 {
			b.WriteString("\n## Facts\n\n" + strings.Join(facts, "\n") + "\n")
		}
	}
	var missed []string
	for _, s := range append(savedPics, savedFilms...) {
		if s.file == "" && s.src != "" {
			where := s.src
			if strings.HasPrefix(where, "data:") {
				where = "a picture held in the page"
			}
			missed = append(missed, fmt.Sprintf("- %s (%s)", where, s.why))
		}
	}
	if len(missed) > 0 {
		b.WriteString("\n## Not saved\n\nFetch one from its address if you need it.\n\n" + strings.Join(missed, "\n") + "\n")
	}
	return b.String()
}

func countSaved(ks []kept) (n int) {
	for _, k := range ks {
		if k.file != "" {
			n++
		}
	}
	return n
}
