package extract

import (
	"encoding/base64"
	"encoding/json"
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/net/html"

	"trie/internal/web"
)

// Figures a page draws with its own elements: a <figure> of boxes, labels, buttons and icons laid out by the site's
// stylesheet (a component's diagram, antfu.me's) rather than a picture, a film, a table, code or a quote, and a block a
// script of the site fills once the page has loaded (Innei's dynamic components). The reader has no stylesheet or
// script to lay them out with, and their words alone are scattered labels: each becomes a picture of itself, its
// address the page's with the figure named in its fragment (FigureOf), which the read takes from the page as a browser
// shows it (reading's Figures). One the reader can interact with on the page gets a caption leading there.

// Figure is how a figure is found on its page.
type Figure struct {
	// Selector names the elements it is among.
	Selector string `json:"css"`
	// Text is the start of its words (figureStart), which tells it from the others; "" when it has none.
	Text string `json:"text,omitempty"`
	// Nth is which of those whose words start so it is, from 0.
	Nth int `json:"nth,omitempty"`
	// Wait is a block the page's script fills after it loads: it is waited for.
	Wait bool `json:"wait,omitempty"`
}

const (
	figureMark = "trie-figure-"
	// figureWords is how much of a figure's words find it.
	figureWords = 60
	// figureKey marks a picture of a figure the page draws, with the figure's place on the page: a figure to read,
	// which the reader shows as wide as the column however tall, not narrowed to be seen whole as a portrait photo is.
	figureKey = "data-reader-figure"
)

// figureAttr is a picture's figureKey as the sanitizer passes it on: a public address, nil for none.
func figureAttr(a attrs, base string) attrs {
	if f := publicURL(a.get(figureKey), base); f != "" {
		return attrs{{Key: figureKey, Val: f}}
	}
	return nil
}

// figureStart is the start of a figure's words that finds it: its first figureWords characters, spaces left out, as the
// page's script may put its elements together with other spaces between them.
func figureStart(text string) string {
	r := []rune(strings.Join(strings.FieldsFunc(text, web.JSSpace), ""))
	return string(r[:min(len(r), figureWords)])
}

// isFigure reports whether a picture's address names a figure a page draws (FigureOf).
func isFigure(src string) bool { return strings.Contains(src, "#"+figureMark) }

// figureURL is the address of the picture of f, a figure of the page at page.
func figureURL(page string, f Figure) string {
	data, _ := json.Marshal(f)
	return withoutHash(page) + "#" + figureMark + base64.RawURLEncoding.EncodeToString(data)
}

// FigureOf is the figure a picture's address names and the page it is on, for a picture of a figure the page draws.
func FigureOf(src string) (page string, f Figure, ok bool) {
	page, mark, found := strings.Cut(src, "#"+figureMark)
	if !found {
		return "", Figure{}, false
	}
	data, err := base64.RawURLEncoding.DecodeString(mark)
	if err != nil || json.Unmarshal(data, &f) != nil || f.Selector == "" {
		return "", Figure{}, false
	}
	return page, f, true
}

// figureFinders is how each <figure> of doc is found on the page as it stands: read before any rule changes the page,
// as the page's own script and stylesheet leave its words as they came.
func figureFinders(doc *html.Node) map[*html.Node]Figure {
	out := map[*html.Node]Figure{}
	seen := map[string]int{}
	for _, n := range queryAll(doc, "figure") {
		key := figureStart(textContent(n))
		out[n] = Figure{Selector: "figure", Text: key, Nth: seen[key]}
		seen[key]++
	}
	return out
}

// figureBoxes are the elements a stylesheet lays a figure out with, rather than text's own (p, li, strong).
var figureBoxes = set("div span button section header footer nav aside label i svg")

// drawnFigure reports whether figure is drawn with the page's own elements: no picture, film, table, code, quote or
// formula of its own, and laid out as boxes (six or more, its caption's left out) holding three labels or more, or
// controls holding two.
func drawnFigure(figure *html.Node) bool {
	if query(figure, "pre, table, blockquote, video, audio, iframe, object, embed, math, picture, canvas") != nil {
		return false
	}
	for _, img := range queryAll(figure, "img") {
		if picture(img) {
			return false
		}
	}
	boxes, labels := 0, 0
	var walk func(*html.Node)
	walk = func(p *html.Node) {
		for c := p.FirstChild; c != nil; c = c.NextSibling {
			if c.Type != html.ElementNode || htmlElement(c, "figcaption") {
				continue
			}
			if figureBoxes[c.Data] {
				boxes++
			}
			for t := c.FirstChild; t != nil; t = t.NextSibling {
				if t.Type == html.TextNode && web.JSTrim(t.Data) != "" {
					labels++
					break
				}
			}
			if c.Data != "svg" {
				walk(c)
			}
		}
	}
	walk(figure)
	controls := query(figure, `button, [role="button"], [role="tab"]`) != nil
	return boxes >= 6 && labels >= 3 || controls && labels >= 2
}

// interactive reports whether n has controls of its own: what the page does with them shows only there.
func interactive(n *html.Node) bool {
	return query(n, `button, input, select, textarea, summary, [role="button"], [role="tab"], [role="slider"], [tabindex]:not([tabindex="-1"])`) != nil
}

// titleOf is the element of figure called by its aria-labelledby, nil for none: the line a component titles it with.
func titleOf(figure *html.Node) *html.Node {
	if id := attr(figure, "aria-labelledby"); id != "" {
		return query(figure, `[id="`+strings.ReplaceAll(id, `"`, `\"`)+`"]`)
	}
	return nil
}

// figureTitle is what a figure is called: its label, the words of its title, else the line its first words are in.
func figureTitle(figure *html.Node) string {
	title := attr(figure, "aria-label")
	if n := titleOf(figure); title == "" && n != nil {
		title = textContent(n)
	}
	for _, t := range textNodes(figure) {
		if title != "" {
			break
		}
		if web.JSTrim(t.Data) == "" || closest(t.Parent, "figcaption") != nil {
			continue
		}
		line := t.Parent
		for line != figure && inlineTags[line.Data] && parentElement(line) != nil {
			line = parentElement(line)
		}
		title = textContent(line)
	}
	return web.FromUnits(truncateUnits(web.Units(collapse(title)), 120))
}

// textNodes are n's text nodes in tree order.
func textNodes(n *html.Node) []*html.Node {
	var out []*html.Node
	var walk func(*html.Node)
	walk = func(p *html.Node) {
		for c := p.FirstChild; c != nil; c = c.NextSibling {
			if c.Type == html.TextNode {
				out = append(out, c)
			} else if c.Type == html.ElementNode && content(c) {
				walk(c)
			}
		}
	}
	walk(n)
	return out
}

// drawnFigures turns each figure of doc the page draws with its own elements into a picture of it (see Figure), found
// as finders tell; a figure inside one is part of its picture.
func drawnFigures(doc *html.Node, base string, finders map[*html.Node]Figure) {
	for _, figure := range queryAll(doc, "figure") {
		f, ok := finders[figure]
		if !ok || !contains(doc, figure) || !drawnFigure(figure) {
			continue
		}
		// Its place on the page: the figure, its title, else the first anchor in it, else the section it is in.
		at := sectionOf(doc, figure, base)
		for _, n := range []*html.Node{figure, titleOf(figure), query(figure, "[id]")} {
			if n != nil && attr(n, "id") != "" {
				at = withoutHash(base) + "#" + attr(n, "id")
				break
			}
		}
		placeFigure(figure, figureURL(base, f), figureTitle(figure), interactive(figure), at)
	}
}

// SizePictures gives the pictures of page whose addresses sizes names the size they show at, in CSS pixels: a figure's
// picture, taken at twice its pixels.
func SizePictures(page string, sizes map[string][2]int) string {
	box := parseInto(page, "div")
	for _, img := range queryAll(box, "img[src]") {
		if size, ok := sizes[attr(img, "src")]; ok && size[0] > 0 && size[1] > 0 {
			setAttr(img, "width", strconv.Itoa(size[0]))
			setAttr(img, "height", strconv.Itoa(size[1]))
		}
	}
	return innerHTML(box)
}

// component is a tag of a site's own component left in a body as its source writes it (MDX's, Vue's:
// <UniversalDevToolsEcosystem />, <GitHubLink>, <PhotoHelloTokyo1 />): a name of two words or more run together, each
// capitalised, which HTML does not have. What the page draws there (a figure, a photo, a link) is missing from it.
var component = regexp.MustCompile(`<[A-Z][a-z0-9]+[A-Z][A-Za-z0-9]*[\s/>]`)

// HasComponents reports whether a body, as a feed carries it, holds a site's components unrendered (component).
func HasComponents(body string) bool { return component.MatchString(body) }

// flatFigure is the line reads put in place of a figure the page draws before it was taken as a picture: a paragraph
// of only the link to it on the page.
var flatFigure = regexp.MustCompile(`<p><a href="[^"]*">` + regexp.QuoteMeta(InteractiveExample) + `</a></p>`)

// HasFlatFigure reports whether a body kept a figure its page draws as only a line leading to it.
func HasFlatFigure(page string) bool { return flatFigure.MatchString(page) }

// placeFigure puts in place of n a picture of it from src, called title, with a caption leading to it on the page at
// at when the page lets the reader interact with it there.
func placeFigure(n *html.Node, src, title string, interactive bool, at string) {
	figure := newElement("figure")
	figure.AppendChild(newElement("img", "src", src, "alt", cmpOr(title, InteractiveExample), figureKey, at))
	if interactive {
		link := newElement("a", "href", at)
		link.AppendChild(textNode(InteractiveExample))
		caption := newElement("figcaption")
		caption.AppendChild(link)
		figure.AppendChild(caption)
	}
	replaceWith(n, figure)
}
