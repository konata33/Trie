package extract

import (
	"cmp"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/net/html"
	"trie/internal/web"
)

// Readability scores text, so a post that sets its pictures in boxes beside its words (It's Nice That, Minimalissimo,
// a portfolio's case study) comes out as the words alone. The pictures are put back: the article's area is widened to
// the largest box around what Readability kept that adds pictures but hardly any words, and each picture of that box
// goes in after the block that comes before it on the page.

const markKey = "data-trie-at"

var (
	notPicture  = regexp.MustCompile(`(?i)logo|avatar|icon|emoji|sprite|badge|spinner|gravatar|placeholder|button|anchor|permalink`)
	srcsetWidth = regexp.MustCompile(`\s(\d+)w(?:\s*,|\s*$)`)
	// A Tailwind class that sets a width or a height: its variant (md, hover), what it sets, and its value, with
	// Tailwind's ! before or after it; and a value in px: N × 4, px, [Npx], [Nrem] at 16 px a rem.
	sizeClass   = regexp.MustCompile(`^(?:(.*?):)?!?(w|h|size)-(.+?)!?$`)
	sizeValue   = regexp.MustCompile(`^(?:(\d+(?:\.\d+)?)|px|\[(\d+(?:\.\d+)?)(px|rem)\])$`)
	furnitureOf = `nav, header, footer, aside, [role="navigation"], [role="banner"], [role="contentinfo"], [role="complementary"]`
	// Blocks a picture can be set after: not inside a paragraph, a list, a table, a figure, a quotation or a heading.
	settable = set("p div section article figure ul ol blockquote pre table h1 h2 h3 h4 h5 h6 hr")
	wrappers = `p, li, table, figure, blockquote, pre, h1, h2, h3, h4, h5, h6, a`
)

// markElements numbers the elements under n in document order, as markKey, so what Readability keeps can be found on
// the page again; the numbering is the elements by number.
func markElements(n *html.Node) []*html.Node {
	var marked []*html.Node
	var walk func(*html.Node)
	walk = func(p *html.Node) {
		for c := p.FirstChild; c != nil; c = c.NextSibling {
			if c.Type == html.ElementNode {
				setAttr(c, markKey, strconv.Itoa(len(marked)))
				marked = append(marked, c)
				walk(c)
			}
		}
	}
	walk(n)
	return marked
}

func markOf(n *html.Node) int {
	v, ok := getAttr(n, markKey)
	if !ok {
		return -1
	}
	i, err := strconv.Atoi(v)
	if err != nil {
		return -1
	}
	return i
}

// address is where img's picture is: src, or a lazy picture's data-* where src has none or an inline placeholder.
func address(img *html.Node) string {
	src := attr(img, "src")
	if src == "" || strings.HasPrefix(src, "data:") {
		return cmpOr(attr(img, "data-src"), attr(img, "data-load-src"), attr(img, "data-original"), src)
	}
	return src
}

// chosen is the address img's picture is read from, which tells it from the page's other pictures: the candidate its
// srcset gives, else the first address of the others, a lazy picture's data-* first (pictureSources), as the sanitizer
// picks them; else src, an inline picture. A srcset alone, or a placeholder shared by lazy pictures, tells none apart.
// Addresses resolve against a stand-in for the page's own, which resolves them alike.
func chosen(img *html.Node) string {
	const page = "https://page.example/"
	sets, keys := pictureSources(attr(img, "class"))
	address := fromSrcset(cmpOr(attr(img, sets[0]), attr(img, sets[1])), page)
	for _, key := range keys {
		if address == "" {
			address = publicURL(attr(img, key), page)
		}
	}
	return cmpOr(address, attr(img, "src"))
}

// picture reports whether img is a picture of the post: not a drawing, a logo, an avatar or an icon, nor marked small
// by its attributes or its classes.
func picture(img *html.Node) bool {
	src := address(img)
	srcset := cmpOr(attr(img, "srcset"), attr(img, "data-srcset"))
	if attr(img, filmKey) != "" || isFigure(src) {
		return true // a film, which a poster may stand for, or a figure the page draws (figures.go)
	}
	if src == "" && srcset == "" || strings.HasPrefix(src, "data:") && srcset == "" {
		return false
	}
	if strings.HasSuffix(strings.ToLower(strings.SplitN(src, "?", 2)[0]), ".svg") {
		return false
	}
	if notPicture.MatchString(src + " " + attr(img, "alt") + " " + className(img) + " " + attr(img, "id")) {
		return false
	}
	width, _ := strconv.Atoi(attr(img, "width"))
	height, _ := strconv.Atoi(attr(img, "height"))
	for _, m := range srcsetWidth.FindAllStringSubmatch(srcset+" ", -1) {
		if w, _ := strconv.Atoi(m[1]); w > width {
			width = w
		}
	}
	// A picture with no size of its own shows at the one its Tailwind classes set; one with its width or height given is
	// held to that, since a site's own stylesheet may give the same class names other sizes.
	w, h := float64(width), float64(height)
	if attr(img, "width") == "" && attr(img, "height") == "" {
		cw, ch := classSize(img)
		w, h = cmp.Or(cw, w), cmp.Or(ch, h)
	}
	return !(w > 0 && w < 300 || h > 0 && h < 200)
}

// classSize is the width and height, in px, img's Tailwind classes set: w-7, h-1.5 and size-7 (N × 4 px), w-px,
// w-[28px], h-[1.75rem]; 0 for one they do not set, or set as no length (w-full, h-auto, w-1/2). None when a variant
// sets one (md:w-1/2, sm:h-auto): the picture's size changes with the screen. w-25, w-50, w-75, w-100 and their h- are
// left out too: Bootstrap's, shares of the box (w-50 is half of it).
func classSize(img *html.Node) (width, height float64) {
	for _, c := range strings.Fields(className(img)) {
		m := sizeClass.FindStringSubmatch(c)
		if m == nil {
			continue
		}
		if m[1] != "" {
			return 0, 0
		}
		v := sizeValue.FindStringSubmatch(m[3])
		if v == nil || m[3] == "25" || m[3] == "50" || m[3] == "75" || m[3] == "100" {
			continue
		}
		px := 1.0 // w-px
		if v[1] != "" {
			n, _ := strconv.ParseFloat(v[1], 64)
			px = n * 4
		} else if v[2] != "" {
			px, _ = strconv.ParseFloat(v[2], 64)
			if v[3] == "rem" {
				px *= 16
			}
		}
		if m[2] != "h" {
			width = px
		}
		if m[2] != "w" {
			height = px
		}
	}
	return width, height
}

// pictures are the pictures under n not in page furniture, nor in a control: a button's are its own (a demo's), and a
// zoom button's picture is out of it by now (zoomButtons).
func pictures(n *html.Node) []*html.Node {
	var out []*html.Node
	for _, img := range queryAll(n, "img") {
		if picture(img) && closest(img, furnitureOf+", button") == nil {
			out = append(out, img)
		}
	}
	return out
}

// withPictures is content, Readability's article from a page whose elements markElements numbered (marked), with the
// pictures of the article's area put back; limit is the box it may not widen past.
func withPictures(content string, marked []*html.Node, limit *html.Node) string {
	box := parseInto(content, "div")
	kept := map[int]*html.Node{}
	var area *html.Node
	for _, n := range queryAll(box, "["+markKey+"]") {
		i := markOf(n)
		if i < 0 || i >= len(marked) {
			continue
		}
		kept[i] = n
		if area == nil {
			area = marked[i]
		} else {
			for !contains(area, marked[i]) {
				area = parentElement(area)
			}
		}
	}
	if area == nil {
		return content
	}
	has := func(img *html.Node) bool { _, ok := kept[markOf(img)]; return ok }
	// A box's words, and the pictures in it that Readability left out.
	measure := func(p *html.Node) (n, missing int) {
		for _, img := range pictures(p) {
			if !has(img) {
				missing++
			}
		}
		return web.JSLen(collapse(textContent(p))), missing
	}
	// The first box with more pictures may add a quarter more words, and a line for each picture; a box beyond it must
	// add next to none, so the next posts' cards around an article stay out.
	words := web.JSLen(collapse(textContent(box)))
	most, wider, widerWords := 0, (*html.Node)(nil), 0
	for p := parentElement(area); p != nil && p.Data != "body" && p.Data != "html" && contains(limit, p); p = parentElement(p) {
		n, missing := measure(p)
		// It may add a line for each picture it adds too (a credit, a caption): a short post among many pictures, as a
		// foundry's showcase, comes with its credits.
		if n > words*5/4+100+40*missing || wider != nil && n > widerWords+40 {
			break
		}
		if missing > most {
			most, wider, widerWords = missing, p, n
		}
	}
	if wider == nil {
		// No box around what Readability kept adds pictures (one would hold its pictures too): its own box may, those
		// it left out between its blocks; as above, the page's body is not one.
		n, missing := 0, 0
		if area.Data != "body" && area.Data != "html" {
			n, missing = measure(area)
		}
		if missing == 0 || n > words*5/4+100+40*missing {
			return content
		}
		wider = area
	}
	seen := map[string]bool{}
	for _, img := range queryAll(box, "img") {
		seen[chosen(img)] = true
	}
	// Where a picture goes: after the last block before it that it is not inside.
	var blocks []*html.Node
	for i, n := range kept {
		if settable[n.Data] && (parentElement(n) == nil || closest(parentElement(n), wrappers) == nil) {
			blocks = append(blocks, marked[i])
		}
	}
	slices.SortFunc(blocks, func(a, b *html.Node) int { return markOf(a) - markOf(b) })
	if len(blocks) == 0 {
		return content
	}
	type placed struct{ piece, before *html.Node }
	var places []placed
	leading := 0
	for _, img := range pictures(wider) {
		src := chosen(img)
		if has(img) || seen[src] {
			continue
		}
		seen[src] = true
		unit := img
		if f := closest(img, "figure"); f != nil && contains(wider, f) && len(queryAll(f, "img")) == 1 {
			unit = f
		}
		var before *html.Node
		for _, b := range blocks {
			if markOf(b) < markOf(unit) && !contains(b, unit) {
				before = b
			}
		}
		if before == nil {
			leading++
		}
		piece := cloneNode(unit)
		if piece.Data != "figure" {
			figure := newElement("figure")
			figure.AppendChild(piece)
			piece = figure
		}
		places = append(places, placed{piece, before})
	}
	after := map[*html.Node]*html.Node{} // the last picture set after each block
	last := blocks[len(blocks)-1]
	for _, p := range places {
		if p.before == nil {
			// A cover leads the words. More than three pictures ahead of them stand beside the words on the page (a
			// photo column next to a short text, a talk's slides that change as the words scroll by): set ahead one after
			// another they would bury the text, so they follow it.
			if leading <= 3 {
				first := kept[markOf(blocks[0])]
				first.Parent.InsertBefore(p.piece, first)
				continue
			}
			p.before = last
		}
		at := kept[markOf(p.before)]
		if last := after[p.before]; last != nil {
			at = last
		}
		at.Parent.InsertBefore(p.piece, at.NextSibling)
		after[p.before] = p.piece
	}
	return innerHTML(box)
}
