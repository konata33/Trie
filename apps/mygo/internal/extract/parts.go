package extract

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Rules that keep parts of an article a page's markup would otherwise lose on the way through Readability: a line in a
// box that also holds an icon, a list item's words in a box of their own, a tooltip's note, an old-style anchor, a
// scrollytelling's pictures beside their words, and the words a link says to screen readers alone. Like the rules in
// extract.go they run before what is hidden is taken out (removeHidden).

// inlineTags are the elements a line of words is made of.
var inlineTags = set("a abbr b bdi bdo br cite code data del dfn em i ins kbd label mark q s samp small span strong sub sup time u var wbr svg")

// mediaTags are the elements that show something without words.
var mediaTags = set("img picture video audio iframe canvas object embed")

// decorative tells whether n shows nothing a reader reads: no words and no picture, film or embed (an icon's empty box,
// an inline SVG icon).
func decorative(n *html.Node) bool {
	if n.Type != html.ElementNode || strings.TrimSpace(textContent(n)) != "" || mediaTags[n.Data] {
		return false
	}
	return query(n, "img, picture, video, audio, iframe, canvas, object, embed") == nil
}

// inline tells whether everything n holds is a line of words: inline elements and decorative ones, nothing in blocks.
func inline(n *html.Node) bool {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type != html.ElementNode || decorative(c) {
			continue
		}
		if !inlineTags[c.Data] || !inline(c) {
			return false
		}
	}
	return true
}

// inlineBoxes makes a box that holds a line of words a paragraph, as Readability does with a div of no blocks, where an
// icon's empty box in it keeps Readability from it and then drops the line as a box of links (antfu.me's "Cross-posted
// with …" note); and puts the words of a list item's or a table cell's box straight in the item, as Readability drops
// such a box when most of its words are a link (Josh Comeau's reading list, "CSS Tricks … Guide, by Juan Diego").
// A hidden box, page furniture and a box in a page's navigation, header, footer or sidebar are left as they are.
func inlineBoxes(doc *html.Node) {
	divs := queryAll(doc, "div")
	for i := len(divs) - 1; i >= 0; i-- { // the innermost first
		d := divs[i]
		if d.Parent == nil || hiddenHere(d) || furnitureAround(d) || closest(d, "nav, header, footer, aside, form, pre, code") != nil || !inline(d) {
			continue
		}
		words := len([]rune(collapse(textContent(d))))
		if words == 0 {
			continue
		}
		inItem := slices.Contains([]string{"li", "td", "th", "dd", "dt"}, d.Parent.Data)
		hasIcon := slices.ContainsFunc(elementsOf(d), func(c *html.Node) bool { return decorative(c) && !inlineTags[c.Data] })
		switch {
		case inItem:
			for c := d.FirstChild; c != nil; {
				next := c.NextSibling
				d.RemoveChild(c)
				if !(c.Type == html.ElementNode && decorative(c) && !inlineTags[c.Data]) {
					d.Parent.InsertBefore(c, d)
				}
				c = next
			}
			remove(d)
		case hasIcon && words >= 20 && linkShare(d) <= 0.6: // a line of links ("More: A · B") stays Readability's to judge
			for _, c := range elementsOf(d) {
				if decorative(c) && !inlineTags[c.Data] {
					remove(c)
				}
			}
			d.Data, d.DataAtom = "p", atom.P
		}
	}
}

// zoomButtons puts a picture a page wraps in a button (a "Zoom image" lightbox: Linear's figures) in the button's
// place, as Readability drops every button and the picture with it.
func zoomButtons(doc *html.Node) {
	for _, b := range queryAll(doc, "button") {
		if b.Parent == nil || query(b, "img, picture, video") == nil || collapse(textContent(b)) != "" {
			continue
		}
		for b.FirstChild != nil {
			c := b.FirstChild
			b.RemoveChild(c)
			b.Parent.InsertBefore(c, b)
		}
		remove(b)
	}
}

// linkCards makes a link card (a link that holds a thumbnail, a title and a description: a bookmark card, ishadeed.com's
// link card) a line Readability keeps, as it drops the card for a box of nothing but a link: its pictures, then its
// title as the link, a dash and the rest of its words. A card in a page's navigation, header, footer or sidebar, or named as
// furniture, is left as it is.
func linkCards(doc *html.Node) {
	for _, a := range queryAll(doc, "a[href]") {
		if a.Parent == nil || closest(a.Parent, "p, li, h1, h2, h3, h4, h5, h6, nav, header, footer, aside, figure") != nil || furnitureAround(a) {
			continue
		}
		var blocks []string
		for _, b := range queryAll(a, "p, div, span, h2, h3, h4, h5, h6, strong") {
			if query(b, "p, div, h2, h3, h4, h5, h6") != nil {
				continue // only the innermost boxes of words
			}
			if w := collapse(textContent(b)); w != "" && !slices.Contains(blocks, w) {
				blocks = append(blocks, w)
			}
		}
		words := collapse(textContent(a))
		if len(blocks) < 2 || len([]rune(words)) < 20 || len([]rune(words)) > 400 {
			continue
		}
		// The card's title: a heading or a box named title, else its first line of words.
		title := blocks[0]
		if t := query(a, `h2, h3, h4, h5, h6, [class*="title"]`); t != nil && collapse(textContent(t)) != "" {
			title = collapse(textContent(t))
		}
		rest := slices.DeleteFunc(slices.Clone(blocks), func(b string) bool { return b == title })
		line, link := newElement("p"), newElement("a", "href", attr(a, "href"))
		link.AppendChild(textNode(title))
		line.AppendChild(link)
		if len(rest) > 0 {
			line.AppendChild(textNode(" — " + strings.Join(rest, " ")))
		}
		// Its pictures (a thumbnail, a preview) go before it; an icon (under 64 px) goes.
		var nodes []*html.Node
		for _, img := range queryAll(a, "img") {
			if w, err := strconv.Atoi(attr(img, "width")); err == nil && w < 64 {
				continue
			}
			remove(img)
			picture := newElement("p")
			picture.AppendChild(img)
			nodes = append(nodes, picture)
		}
		box := a
		for box.Parent != nil && box.Parent.Data == "div" && soleChild(box.Parent, box) {
			box = box.Parent
		}
		replaceWith(box, append(nodes, line)...)
	}
}

// dekClass names the lead an article's header holds under its title: a teaser, a standfirst, a dek.
var dekClass = regexp.MustCompile(`(?i)(?:^|[-_ ])(?:teaser|dek|lede|lead|standfirst|subtitle|summary|excerpt|intro|description)(?:$|[-_ ])`)

// articleDek puts the lead an article's header holds beside its title (Sara Soueidan's teaser) before the article's
// first paragraph of prose, as Readability leaves the header, the title and the lead with it, out: a paragraph of
// forty characters or more after the h1 in the same box, its class naming it a lead.
func articleDek(doc *html.Node) {
	h1 := query(doc, "h1")
	if h1 == nil || h1.Parent == nil {
		return
	}
	var dek *html.Node
	for n := h1.NextSibling; n != nil; n = n.NextSibling {
		if htmlElement(n, "p") && dekClass.MatchString(className(n)) && len([]rune(collapse(textContent(n)))) >= 40 {
			dek = n
			break
		}
	}
	if dek == nil {
		return
	}
	for _, p := range queryAll(doc, "p") {
		if p != dek && !contains(h1.Parent, p) && after(p, dek) && len([]rune(collapse(textContent(p)))) >= 80 {
			remove(dek)
			p.Parent.InsertBefore(dek, p)
			return
		}
	}
}

// furnitureAround tells whether n or a box round it is named as page furniture.
func furnitureAround(n *html.Node) bool {
	for a := n; a != nil && a.Type == html.ElementNode && a.Data != "body"; a = a.Parent {
		if furniture(a) {
			return true
		}
	}
	return false
}

// helperWords are what a link says to screen readers alone ("(opens in new tab)"), in a box of their own inside it.
var helperWords = regexp.MustCompile(`(?i)^[(（]?\s*(?:(?:opens?|link opens?) in (?:a )?new (?:tab|window)|external(?: link)?|在新(?:标签页|窗口)中?打开|外部链接)\s*[)）]?\.?$`)

// screenReaderClass is a class that hides an element from sight but not from screen readers.
var screenReaderClass = set("sr-only screen-reader-text screen-reader-only visually-hidden visuallyhidden u-visually-hidden a11y-hidden assistive-text element-invisible")

// readerOnlyWords takes out of links and headings the words they say to screen readers alone: they would be read as the
// link's or the heading's words.
func readerOnlyWords(doc *html.Node) {
	for _, n := range queryAll(doc, "a *, h1 *, h2 *, h3 *, h4 *, h5 *, h6 *") {
		if n.Parent == nil || !contains(doc, n) {
			continue
		}
		words := collapse(textContent(n))
		if words == "" {
			continue
		}
		if helperWords.MatchString(words) {
			remove(n)
			continue
		}
		// A class-hidden label goes only when the link or heading has words of its own left: an icon's only name stays.
		classes := strings.Fields(strings.ToLower(className(n)))
		owner := closest(n, "a, h1, h2, h3, h4, h5, h6")
		if slices.ContainsFunc(classes, func(c string) bool { return screenReaderClass[c] }) && len([]rune(words)) <= 40 && owner != nil &&
			strings.TrimSpace(strings.Replace(collapse(textContent(owner)), words, "", 1)) != "" {
			remove(n)
		}
	}
}

// inlineFootnotes takes out the copy of a footnote a page shows beside its mark on hover (Lea Verou's
// role="doc-footnote" popups), where the footnote itself is in the page's list of notes the mark links to: read as words
// of the sentence, the copy breaks it.
func inlineFootnotes(doc *html.Node) {
	for _, n := range queryAll(doc, `[role="doc-footnote"], .footnote-text, .footnote-popup, .footnote-tooltip`) {
		// Only a copy inside a line of words: the list's own items are marked as footnotes too.
		if n.Parent == nil || !inlineTags[n.Data] || closest(n.Parent, "p, li, td, dd, blockquote, h1, h2, h3, h4, h5, h6") == nil {
			continue
		}
		box := n.Parent
		if box.Data != "p" && box.Data != "li" {
			box = box.Parent
		}
		for _, a := range queryAll(box, `a[href^="#"]`) {
			if contains(n, a) {
				continue
			}
			if target := withAttr(doc, "id", strings.TrimPrefix(attr(a, "href"), "#")); target != nil && !contains(n, target) && !contains(box, target) {
				remove(n)
				break
			}
		}
	}
}

// notesMarker is the id of a note's place in the text (reader-ref-N) and of the note at the end (reader-note-N).
const notesMarker = "reader-note-"

// tooltipNotes makes each tooltip a page shows beside a word a note of the article: a button over a word ("Pareto
// principle?") or a mark ("*") with a role="tooltip" box after it, its words shown on hover (Josh Comeau's glossary
// and side notes). Readability drops the button, the word with it, and keeps the tooltip's words in the sentence. The
// word stays, the mark goes, a numbered link to the note takes its place, and the note's words are what notes gives
// back, by number from 1, for withNotes to put after the article. A tooltip inside a link (a legal note on a name) is
// no note; removeHidden takes it out.
func tooltipNotes(doc *html.Node) (notes []string) {
	for _, t := range queryAll(doc, `[role="tooltip"]`) {
		if t.Parent == nil || closest(t, "a") != nil {
			continue
		}
		trigger := nearElement(t, -1)
		if id := attr(t, "id"); trigger == nil || !htmlElement(trigger, "button") {
			trigger = nil
			if id != "" {
				for _, b := range queryAll(doc, "button[aria-describedby]") {
					if slices.Contains(strings.Fields(attr(b, "aria-describedby")), id) {
						trigger = b
					}
				}
			}
		}
		// A note marks running text: a word or a mark in a paragraph, not a code box's, a toolbar's or a menu's button.
		if trigger == nil || hiddenHere(trigger) || closest(trigger, "p, li, dd, td, blockquote, figcaption") == nil ||
			closest(trigger, `pre, code, nav, menu, [role="toolbar"], [role="menu"], [role="menubar"]`) != nil ||
			uiWords.MatchString(collapse(textContent(trigger))) || len([]rune(collapse(textContent(trigger)))) > 60 {
			continue
		}
		note := cloneNode(t)
		for _, x := range queryAll(note, "svg, button, script, style, template") {
			remove(x)
		}
		words := strings.TrimSpace(innerHTML(note))
		if collapse(textContent(note)) == "" {
			continue
		}
		notes = append(notes, words)
		n := strconv.Itoa(len(notes))
		ref, link := newElement("sup", "id", "reader-ref-"+n), newElement("a", "href", "#"+notesMarker+n)
		link.AppendChild(textNode(n))
		ref.AppendChild(link)
		parent := trigger.Parent
		if label := strings.TrimRight(collapse(textContent(trigger)), " ?*†‡§¶"); label != "" {
			parent.InsertBefore(textNode(label), trigger)
		}
		parent.InsertBefore(ref, trigger)
		remove(trigger)
		remove(t)
	}
	return notes
}

// uiWords are the words of a button that does something rather than marks a note.
var uiWords = regexp.MustCompile(`(?i)^(?:copy|copied|copy code|copy to clipboard|share|menu|more|close|open|expand|collapse|show|hide|toggle|play|pause|edit|delete|reply|like|复制|分享|菜单|更多|关闭|展开|收起)$`)

// noteRef is a note's place in the text as tooltipNotes writes it, with whatever attributes the extraction has marked
// it with meanwhile.
var noteRef = regexp.MustCompile(`<sup id="reader-ref-(\d+)"[^>]*><a href="#` + notesMarker + `\d+"[^>]*>\d+</a></sup>`)

// withNotes puts the notes tooltipNotes took after the article, as a list each of whose items its place in the text
// links to, numbered again from 1 in the order the places stand; a note whose place Readability did not keep goes with
// it.
func withNotes(content string, notes []string) string {
	var b strings.Builder
	k := 0
	content = noteRef.ReplaceAllStringFunc(content, func(ref string) string {
		i, _ := strconv.Atoi(noteRef.FindStringSubmatch(ref)[1])
		if i < 1 || i > len(notes) {
			return ref
		}
		k++
		n := strconv.Itoa(k)
		fmt.Fprintf(&b, `<li id="%s%s">%s</li>`, notesMarker, n, notes[i-1])
		return `<sup id="reader-ref-` + n + `"><a href="#` + notesMarker + n + `">` + n + `</a></sup>`
	})
	if k == 0 {
		return content
	}
	return content + `<ol id="reader-notes">` + b.String() + `</ol>`
}

// namedAnchors gives an old-style anchor's name (<a name="after-spoilers">) to the block it stands in, as an id, so that
// a link to it still lands there: the reader keeps ids, not names.
func namedAnchors(doc *html.Node) {
	for _, a := range queryAll(doc, "a[name]") {
		name := strings.TrimSpace(attr(a, "name"))
		if name == "" || hasAttr(a, "href") || withAttr(doc, "id", name) != nil {
			continue
		}
		block := a.Parent
		for block != nil && block.Type == html.ElementNode && inlineTags[block.Data] {
			block = block.Parent
		}
		// An anchor standing alone between blocks marks the block after it, not the box round them all.
		if block != nil && containerTags[block.Data] && strings.TrimSpace(textContent(a)) == "" {
			block = nearElement(a, 1)
		}
		if block == nil || block.Type != html.ElementNode || attr(block, "id") != "" || block.Data == "body" {
			continue
		}
		setAttr(block, "id", name)
		if strings.TrimSpace(textContent(a)) == "" && query(a, "img") == nil {
			remove(a)
		}
	}
}

// containerTags are boxes that hold blocks rather than a line of words.
var containerTags = set("div section article main body aside header footer")

// slidePairs are the attributes by which a scrollytelling page ties a picture to the words it stands beside: the picture
// says which step it is for, the words which step they are.
var slidePairs = [][2]string{{"data-for-slide", "data-slide"}, {"data-for-step", "data-step"}}

// scrollySlides puts each picture of a scrollytelling page beside the words it belongs to (Maggie Appleton's talks): the
// page keeps every picture twice, once in a sticky stack beside the text for wide screens, out of the words' order, and
// once more for narrow screens, hidden on wide ones and laid among the words by CSS. The narrow copy goes right before its
// words and is shown; the stack's copy of the same picture or film goes, a copy in a box of pictures with no words of
// its own. It takes three such pairs, or nothing changes.
func scrollySlides(doc *html.Node) {
	for _, pair := range slidePairs {
		type move struct{ picture, words *html.Node }
		var moves []move
		for _, p := range queryAll(doc, "["+pair[0]+"]") {
			words := withAttr(doc, pair[1], attr(p, pair[0]))
			if words != nil && words.Parent != nil && !contains(words, p) && !contains(p, words) && query(p, "img, video") != nil {
				moves = append(moves, move{p, words})
			}
		}
		if len(moves) < 3 {
			continue
		}
		shown := map[string]bool{}
		for _, m := range moves {
			remove(m.picture)
			m.words.Parent.InsertBefore(m.picture, m.words)
			setAttr(m.picture, "style", "display:block")
			m.picture.Attr = slices.DeleteFunc(m.picture.Attr, func(a html.Attribute) bool { return a.Key == "class" })
			for _, x := range queryAll(m.picture, "img, video") {
				shown[mediaKey(x)] = true
			}
		}
		for _, x := range queryAll(doc, "img, video") {
			if !shown[mediaKey(x)] || slices.ContainsFunc(moves, func(m move) bool { return contains(m.picture, x) }) {
				continue
			}
			copy := x
			if pic := closest(x, "picture"); pic != nil {
				copy = pic
			}
			if stack := copy.Parent; stack != nil && query(stack, "p, h1, h2, h3, h4, h5, h6, li, figcaption") == nil &&
				strings.TrimSpace(textContent(stack)) == "" {
				remove(copy)
			}
		}
	}
}

// withAttr is the first element under n whose attribute key is value; nil for none.
func withAttr(n *html.Node, key, value string) *html.Node {
	for _, e := range queryAll(n, "["+key+"]") {
		if attr(e, key) == value {
			return e
		}
	}
	return nil
}

// samePage tells whether two addresses are one page, but for a fragment, a query and a closing slash.
func samePage(a, b string) bool {
	clean := func(s string) string {
		s, _, _ = strings.Cut(s, "#")
		s, _, _ = strings.Cut(s, "?")
		s = strings.TrimPrefix(strings.TrimPrefix(s, "https://"), "http://")
		return strings.TrimSuffix(strings.TrimPrefix(s, "www."), "/")
	}
	return a != "" && clean(a) == clean(b)
}

// articleType tells whether a JSON-LD @type, a name or a list of them, is an article's (Article, BlogPosting,
// NewsArticle, TechArticle…).
func articleType(t any) bool {
	switch t := t.(type) {
	case string:
		return strings.HasSuffix(t, "Article") || strings.HasSuffix(t, "Posting")
	case []any:
		return slices.ContainsFunc(t, articleType)
	}
	return false
}

// mediaKey is what tells a picture or film apart: its address, or a film's poster.
func mediaKey(n *html.Node) string {
	first, _, _ := strings.Cut(strings.TrimSpace(attr(n, "srcset")), " ")
	return cmpOr(attr(n, "src"), attr(n, "data-src"), attr(n, "poster"), first)
}

// pageByline is the article's author as the page declares it: the name of the author of its Article, BlogPosting or
// NewsArticle in its structured data (JSON-LD, following an author given by @id to the person it names; of several
// articles, the one whose address is the page's, base), else its <meta name="author">, else its article:author when
// that is a name rather than an address. "" for none.
func pageByline(doc *html.Node, base string) string {
	var nodes []map[string]any // every object of every JSON-LD block of the page: an @id may name one in another block
	var walk func(any)
	walk = func(x any) {
		switch x := x.(type) {
		case []any:
			for _, y := range x {
				walk(y)
			}
		case map[string]any:
			nodes = append(nodes, x)
			walk(x["@graph"])
		}
	}
	for _, script := range queryAll(doc, `script[type="application/ld+json"]`) {
		var v any
		if json.Unmarshal([]byte(textContent(script)), &v) == nil {
			walk(v)
		}
	}
	byID := map[string]map[string]any{}
	for _, n := range nodes {
		if id, ok := n["@id"].(string); ok {
			byID[id] = n
		}
	}
	var bylines []string
	here := ""
	for _, n := range nodes {
		if !articleType(n["@type"]) {
			continue
		}
		var names []string
		var add func(any)
		add = func(a any) {
			switch a := a.(type) {
			case string:
				names = append(names, a)
			case []any:
				for _, b := range a {
					add(b)
				}
			case map[string]any:
				name, _ := a["name"].(string)
				if id, ok := a["@id"].(string); ok && name == "" {
					if p := byID[id]; p != nil {
						name, _ = p["name"].(string)
					}
				}
				names = append(names, name)
			}
		}
		add(n["author"])
		names = slices.DeleteFunc(names, func(s string) bool { return collapse(s) == "" || strings.Contains(s, "://") })
		for i := range names {
			names[i] = collapse(names[i])
		}
		if len(names) == 0 {
			continue
		}
		byline := strings.Join(slices.Compact(names), ", ")
		bylines = append(bylines, byline)
		for _, key := range []string{"url", "@id", "mainEntityOfPage"} {
			v := n[key]
			if m, ok := v.(map[string]any); ok {
				v = m["@id"]
			}
			if s, ok := v.(string); ok && samePage(s, base) {
				here = byline
			}
		}
	}
	switch {
	case here != "":
		return here
	case len(slices.Compact(slices.Clone(bylines))) == 1:
		return bylines[0]
	}
	for _, sel := range []string{`meta[name="author"]`, `meta[property="article:author"]`, `meta[name="dc.creator"]`} {
		if v := collapse(attr(query(doc, sel), "content")); v != "" && !strings.Contains(v, "://") {
			return v
		}
	}
	return shownByline(doc)
}

// shownByline is the author the page shows under the article's title, as Readability finds a byline: a microformat's
// author name (.vcard.author .fn, .p-author .p-name), schema.org's itemprop="author", a rel="author" link, a link to an
// author's page (/author/…), or a line marked byline or author, past the first h1 and before the first paragraph of
// prose, outside comments; its name without "By", "Written by", "作者：" or the date after it. "" for none.
func shownByline(doc *html.Node) string {
	h1 := query(doc, "h1")
	var prose *html.Node
	for _, p := range queryAll(doc, "p") {
		if len([]rune(collapse(textContent(p)))) >= 80 {
			prose = p
			break
		}
	}
	for _, sel := range []string{`.vcard.author .fn`, `.p-author .p-name`, `.h-card.p-author`, `[itemprop="author"] [itemprop="name"]`, `[itemprop="author"]`,
		`a[rel="author"]`, `a[href*="/author/"]`, `a[href*="/authors/"]`, `.byline`, `.author`, `.post-author`, `.entry-author`, `.article-author`} {
		for _, n := range queryAll(doc, sel) {
			if h1 != nil && !after(n, h1) || prose != nil && after(n, prose) ||
				closest(n, `nav, footer, aside, [class*="comment"], [id*="comment"]`) != nil {
				continue
			}
			if name := bylineName(textContent(n)); name != "" {
				return name
			}
		}
	}
	return ""
}

// byPrefix and byDate are what a byline says round its name.
var (
	byPrefix = regexp.MustCompile(`(?i)^(?:(?:written|posted|words|story|text)\s+)?by\s+|^(?:作者|文|撰文)\s*[:：]\s*`)
	byDate   = regexp.MustCompile(`(?i)\s+(?:on|at)\s+.*$|\s*[·|•,，].*$|\s*\d{4}\s*[-/.年].*$`)
)

// bylineName is the name in a byline's words; "" when they hold none that looks like a name.
func bylineName(words string) string {
	name := strings.TrimSpace(byDate.ReplaceAllString(byPrefix.ReplaceAllString(collapse(words), ""), ""))
	if n := len([]rune(name)); n < 2 || n > 60 || strings.ContainsAny(name, "@:：") || dateLine.MatchString(name) {
		return ""
	}
	return name
}

// after tells whether n comes after m in the document.
func after(n, m *html.Node) bool {
	seen := false
	var walk func(*html.Node) bool
	walk = func(x *html.Node) bool {
		if x == m {
			seen = true
		}
		if x == n {
			return true
		}
		for c := x.FirstChild; c != nil; c = c.NextSibling {
			if walk(c) {
				return true
			}
		}
		return false
	}
	root := n
	for root.Parent != nil {
		root = root.Parent
	}
	walk(root)
	return seen && n != m && !contains(m, n)
}
