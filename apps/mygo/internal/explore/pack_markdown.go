package explore

import (
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode"

	nethtml "golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"trie/internal/extract"
)

// markdownOf is an article's body as the reader keeps it (cleaned HTML), in Markdown: headings, paragraphs, emphasis,
// links, lists, quotes, code blocks with their language, tables, and figures with their captions. local names a
// picture or film, given its src, as the text gives it: a picture by its ID in the index, a film by its address; ""
// leaves it out. films are the addresses of the pack's films in its order: a film among them is named by its place, as
// the index lists it ("Film 2"). A link to a part of the page (#x) keeps its target as an anchor where the body has it,
// else goes to that part of page; the reader's notes are footnotes; its embeds and interactive figures are numbered
// links.
func markdownOf(body, page string, local func(src string) string, films ...string) string {
	out, _ := markdownText(body, page, local, films...)
	return out
}

// markdownText is markdownOf's Markdown, and whether the body has any words of its own: text, code, a caption, a
// table's; not only pictures, films, embeds and interactive figures, which the index lists.
func markdownText(body, page string, local func(src string) string, films ...string) (string, bool) {
	root, err := nethtml.Parse(strings.NewReader("<body>" + body + "</body>"))
	if err != nil {
		return "", false
	}
	if b := findBody(root); b != nil {
		root = b
	}
	page, _, _ = strings.Cut(page, "#")
	m := &md{local: local, films: map[string]int{}, page: page, ids: map[string]bool{}, linked: map[string]bool{}}
	for i, f := range films {
		if _, ok := m.films[f]; !ok {
			m.films[f] = i + 1
		}
	}
	var walk func(*nethtml.Node)
	walk = func(n *nethtml.Node) {
		if n.Type == nethtml.ElementNode {
			if id := anchorID(n); id != "" {
				m.ids[id] = true
			}
			if x, ok := strings.CutPrefix(attrOf(n, "href"), "#"); ok && x != "" {
				m.linked[fragment(x)] = true
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(root)
	return keptCode.Replace(strings.Join(m.blocks(root), "\n\n")) + "\n", m.words
}

// fragment is a link's fragment, #x's x, as the id it goes to: percent-decoded. Whether the body has its target and
// which anchor is kept for it are both told by this form alone, so that a link never stays in the text with an anchor
// of another id.
func fragment(x string) string {
	if id, err := url.PathUnescape(x); err == nil {
		return id
	}
	return x
}

// keepCode stands in for the spaces of inline code, and keptCode gives them back once the Markdown is written, so that
// tidy, which makes runs of spaces one, keeps code's text as it is; keepPre for a code block's line breaks too, in a
// table's HTML, whose cells are written on one line. The HTML parser takes NUL out of a page's text.
var (
	keepCode = strings.NewReplacer(" ", "\x00s", "\t", "\x00t", "\u00a0", "\x00n")
	keepPre  = strings.NewReplacer(" ", "\x00s", "\t", "\x00t", "\u00a0", "\x00n", "\n", "\x00l")
	keptCode = strings.NewReplacer("\x00s", " ", "\x00t", "\t", "\x00n", "\u00a0", "\x00l", "\n")
)

// The reader's marks in the body: its notes (a reference in the text, a note at the end) and its embeds.
const (
	refPrefix   = "reader-ref-"
	notePrefix  = "reader-note-"
	notesID     = "reader-notes"
	embedPrefix = "reader-embed-"
)

// anchorID is the id a link within the page can go to on n: its id, or an a's name.
func anchorID(n *nethtml.Node) string {
	if id := attrOf(n, "id"); id != "" {
		return id
	}
	if n.DataAtom == atom.A {
		return attrOf(n, "name")
	}
	return ""
}

// anchor is the HTML anchor n is written with in Markdown, which drops ids: only when a link in the body goes to it,
// and not for the reader's notes, which are footnotes.
func (m *md) anchor(n *nethtml.Node) string {
	id := anchorID(n)
	if id == "" || !m.linked[id] || strings.HasPrefix(id, refPrefix) || strings.HasPrefix(id, notePrefix) {
		return ""
	}
	return `<a id="` + nethtml.EscapeString(id) + `"></a>`
}

// findBody is the parsed document's body.
func findBody(n *nethtml.Node) *nethtml.Node {
	if n.Type == nethtml.ElementNode && n.DataAtom == atom.Body {
		return n
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if b := findBody(c); b != nil {
			return b
		}
	}
	return nil
}

// firstElement is n's first element child; nil for none.
func firstElement(n *nethtml.Node) *nethtml.Node {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == nethtml.ElementNode {
			return c
		}
	}
	return nil
}

// elementsOf is n's element children.
func elementsOf(n *nethtml.Node) []*nethtml.Node {
	var out []*nethtml.Node
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == nethtml.ElementNode {
			out = append(out, c)
		}
	}
	return out
}

// calloutKinds are the kinds of callout the reader shows.
var calloutKinds = map[string]bool{"note": true, "tip": true, "important": true, "warning": true, "caution": true}

type md struct {
	local func(string) string
	films map[string]int
	// page is the page's address; ids are the anchors the body has, linked the ids its links go to (fragment).
	page        string
	ids, linked map[string]bool
	// embeds and examples count the embeds and interactive figures written so far.
	embeds, examples int
	// words: the body has words of its own, text a node of its gives (markdownText).
	words bool
	// html: inline content is written as HTML, as in a table with merged cells, where Markdown is not read.
	html bool
}

// film is the words of the link to the film at src: its name in the index when it has one.
func (m *md) film(src string) string {
	if n := m.films[src]; n > 0 {
		return "Film " + strconv.Itoa(n)
	}
	return "Film"
}

// blocks are n's children as Markdown blocks, a run of inline content making one paragraph.
func (m *md) blocks(n *nethtml.Node) []string {
	var out []string
	var run strings.Builder
	flush := func() {
		if p := tidy(run.String()); p != "" {
			out = append(out, p)
		}
		run.Reset()
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if b, ok := m.block(c); ok {
			flush()
			out = append(out, b...)
			continue
		}
		run.WriteString(m.inline(c))
	}
	flush()
	return out
}

// block is c as blocks, when it is a block; ok is false for inline content.
func (m *md) block(c *nethtml.Node) (out []string, ok bool) {
	if c.Type != nethtml.ElementNode {
		return nil, false
	}
	switch c.DataAtom {
	case atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6:
		level := int(c.Data[1] - '0')
		if t := tidy(m.inlines(c)); t != "" {
			out = []string{strings.Repeat("#", level) + " " + m.anchor(c) + strings.ReplaceAll(t, "\n", " ")}
		}
		return out, true
	case atom.P, atom.Figcaption, atom.Dt, atom.Dd:
		if n, ok := strings.CutPrefix(attrOf(c, "id"), embedPrefix); ok {
			m.embeds++
			if k, err := strconv.Atoi(n); err == nil {
				m.embeds = k
			}
			said := m.words // an embed's link is not the body's words: the index lists it
			out = []string{"Embed " + strconv.Itoa(m.embeds) + ": " + tidy(m.inlines(c))}
			m.words = said
			return out, true
		}
		if c.DataAtom == atom.Figcaption && firstElement(c) != nil && slices.ContainsFunc(elementsOf(c), func(e *nethtml.Node) bool { return e.DataAtom == atom.P }) {
			// A caption of several paragraphs keeps them apart, each in italics.
			for i, t := range m.blocks(c) {
				if i == 0 {
					t = m.anchor(c) + t
				}
				if !emphasized(t) {
					t = "_" + t + "_"
				}
				out = append(out, t)
			}
			return out, true
		}
		if t := tidy(m.inlines(c)); t != "" {
			t = m.anchor(c) + t
			if c.DataAtom == atom.Figcaption && !emphasized(t) {
				t = "_" + t + "_" // apart from the * of emphasis inside it
			}
			out = []string{t}
		}
		return out, true
	case atom.Pre:
		code := textOf(c)
		if visible(code) {
			m.words = true
		}
		if m.html { // a table's HTML, where Markdown is not read: an HTML code block, its spaces and lines as they are
			out = []string{"<pre><code>" + keepPre.Replace(htmlText.Replace(strings.TrimSuffix(code, "\n"))) + "</code></pre>"}
		} else {
			out = []string{fence(c)}
		}
	case atom.Blockquote:
		// A callout as GitHub writes one ("> [!NOTE]"), its title the kind's: the reader shows it so.
		kind := ""
		for _, name := range strings.Fields(attrOf(c, "class")) {
			if k, ok := strings.CutPrefix(name, "reader-"); ok && calloutKinds[k] {
				kind = strings.ToUpper(k)
			}
		}
		blocks := m.blocks(c)
		inner := strings.Join(blocks, "\n\n")
		if kind != "" {
			if first := firstElement(c); first != nil && slices.Contains(strings.Fields(attrOf(first, "class")), "reader-callout-title") && len(blocks) > 0 {
				blocks = blocks[1:] // its title, the kind's name
			}
			inner = "[!" + kind + "]\n" + strings.Join(blocks, "\n\n")
		}
		if inner != "" {
			out = []string{prefix(inner, "> ", "> ")}
		}
	case atom.Ul, atom.Ol:
		if attrOf(c, "id") == notesID {
			if n := m.notes(c); n != "" {
				out = []string{n}
			}
			return out, true
		}
		if l := m.list(c); l != "" {
			out = []string{l}
		}
	case atom.Table:
		if t := m.table(c); t != "" {
			out = []string{t}
		}
	case atom.Hr:
		out = []string{"---"}
	case atom.Button, atom.Script, atom.Style, atom.Noscript, atom.Template:
	case atom.Div, atom.Section, atom.Article, atom.Header, atom.Footer, atom.Main, atom.Aside, atom.Figure,
		atom.Details, atom.Summary, atom.Dl, atom.Nav:
		if attrOf(c, "class") == "reader-code-header" {
			return nil, true // the language and copy button over a code block, which its fence says
		}
		out = m.blocks(c)
	default:
		return nil, false
	}
	if a := m.anchor(c); a != "" {
		out = append([]string{a}, out...)
	}
	return out, true
}

// notes are the reader's notes as footnotes, each "[^N]: its words", its further lines indented under it.
func (m *md) notes(ol *nethtml.Node) string {
	var out []string
	at := 0
	for li := ol.FirstChild; li != nil; li = li.NextSibling {
		if li.DataAtom != atom.Li {
			continue
		}
		at++
		n := strconv.Itoa(at)
		if k, ok := strings.CutPrefix(attrOf(li, "id"), notePrefix); ok && k != "" {
			n = k
		}
		if body := strings.Join(m.blocks(li), "\n\n"); body != "" {
			out = append(out, prefix(body, "[^"+n+"]: ", "    "))
		}
	}
	return strings.Join(out, "\n")
}

// inlines is n's children as inline Markdown; a block among them goes in as its text on its own line.
func (m *md) inlines(n *nethtml.Node) string {
	var b strings.Builder
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if blocks, ok := m.block(c); ok {
			lines := strings.Join(blocks, "  \n")
			if m.html {
				lines = strings.NewReplacer("  \n", "<br>", "\n", "<br>").Replace(lines)
			}
			b.WriteString(" " + lines + " ")
			continue
		}
		b.WriteString(m.inline(c))
	}
	return b.String()
}

// inline is n as inline Markdown, after its anchor if a link goes to it.
func (m *md) inline(n *nethtml.Node) string {
	if n.Type == nethtml.ElementNode {
		return m.anchor(n) + m.inlineOf(n)
	}
	return m.inlineOf(n)
}

func (m *md) inlineOf(n *nethtml.Node) string {
	switch n.Type {
	case nethtml.TextNode:
		if visible(n.Data) {
			m.words = true
		}
		if m.html {
			return spaced(htmlText.Replace(words(n.Data)), n.Data)
		}
		return escape(strings.Join(strings.FieldsFunc(n.Data, mdSpace), " "), n.Data)
	case nethtml.ElementNode:
	default:
		return ""
	}
	switch n.DataAtom {
	case atom.Strong, atom.B:
		return m.wrap(m.inlines(n), "**", "strong")
	case atom.Em, atom.I, atom.Cite:
		return m.wrap(m.inlines(n), "*", "em")
	case atom.Del, atom.S, atom.Strike:
		return m.wrap(m.inlines(n), "~~", "del")
	case atom.Code, atom.Kbd, atom.Samp:
		t := textOf(n)
		if visible(t) {
			m.words = true
		}
		if strings.TrimSpace(t) == "" && (t == "" || strings.Trim(t, " \t\u00a0") != "") {
			return t // none, or a line break between words: code of spaces, tabs or no-break spaces alone stays code
		}
		if m.html {
			return "<code>" + keepCode.Replace(htmlText.Replace(strings.ReplaceAll(t, "\n", " "))) + "</code>"
		}
		tick := "`"
		for strings.Contains(t, tick) {
			tick += "`"
		}
		if strings.HasPrefix(t, "`") || strings.HasSuffix(t, "`") {
			t = " " + t + " "
		}
		return tick + keepCode.Replace(t) + tick
	case atom.A:
		said := m.words
		text, href := tidy(m.inlines(n)), attrOf(n, "href")
		switch {
		case href == "":
			return text
		case text == "" && m.inlines(n) != "":
			return " " // a space in a link with no words: the space stays, the link goes
		case text == "":
			return "" // nothing to see on the page either
		case strings.HasPrefix(href, "#"+refPrefix):
			m.words = said
			return "" // a note's way back to its reference, which a footnote has of its own
		case words(textOf(n)) == extract.InteractiveExample:
			m.words = said // the reader's words for an interactive figure, not the body's: the index lists it
			m.examples++
			text = "Interactive figure " + strconv.Itoa(m.examples) + ": see it on the original page"
		}
		if x, ok := strings.CutPrefix(href, "#"); ok && x != "" && !m.ids[fragment(x)] && m.page != "" {
			href = m.page + href // its target is not in the body: the original's, on the page
		}
		return m.link(text, href)
	case atom.Br:
		if m.html {
			return "<br>"
		}
		return "  \n"
	case atom.Img:
		alt := attrOf(n, "alt")
		out := ""
		if src := m.local(attrOf(n, "src")); src != "" {
			if m.html {
				out = `<img src="` + htmlAttr.Replace(src) + `" alt="` + htmlAttr.Replace(words(alt)) + `">`
			} else {
				out = "![" + strings.ReplaceAll(escape(alt, ""), "\n", " ") + "](" + link(src) + ")"
			}
		}
		if src := attrOf(n, "data-reader-film"); src != "" {
			if film := m.local(src); film != "" {
				out += " " + m.link(m.film(src), film)
			}
		}
		return strings.TrimSpace(out)
	case atom.Video, atom.Audio:
		src := attrOf(n, "src")
		for c := n.FirstChild; c != nil && src == ""; c = c.NextSibling {
			if c.DataAtom == atom.Source {
				src = attrOf(c, "src")
			}
		}
		film := m.local(src)
		if film == "" {
			return ""
		}
		return m.link(m.film(src), film)
	case atom.Iframe:
		if src := attrOf(n, "src"); src != "" {
			return m.link("Embedded: "+src, src)
		}
		return ""
	case atom.Source, atom.Button, atom.Script, atom.Style, atom.Noscript, atom.Template:
		return ""
	case atom.Sup:
		if k, ok := strings.CutPrefix(attrOf(n, "id"), refPrefix); ok && k != "" {
			return "[^" + k + "]"
		}
		return "<sup>" + m.inlines(n) + "</sup>"
	case atom.Sub:
		return "<sub>" + m.inlines(n) + "</sub>"
	}
	return m.inlines(n)
}

// list is a ul or ol, its items' further lines indented under their marker.
func (m *md) list(n *nethtml.Node) string {
	ordered := n.DataAtom == atom.Ol
	at := 1
	if s, err := strconv.Atoi(attrOf(n, "start")); err == nil {
		at = s
	}
	var items []string
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.DataAtom != atom.Li {
			continue
		}
		mark := "- "
		if ordered {
			mark = strconv.Itoa(at) + ". "
			at++
		}
		body := m.anchor(c) + strings.Join(m.blocks(c), "\n\n")
		items = append(items, prefix(body, mark, strings.Repeat(" ", len(mark))))
	}
	return strings.Join(items, "\n")
}

// table is a table in Markdown, its caption in italics above it: a pipe table, its header the first row when that row
// is the table's head (in a thead, or all th), else an empty one; a table with merged cells (rowspan, colspan) as an
// HTML table instead, as a pipe table cannot hold them, its cells' content in HTML too.
func (m *md) table(n *nethtml.Node) string {
	type cell struct {
		n          *nethtml.Node
		text       string
		head       bool
		rows, cols string
	}
	var rows [][]cell
	caption, merged := "", false
	pending := "" // the anchors of a row group or row a link goes to, which land on its first cell
	var walk func(*nethtml.Node, bool)
	walk = func(x *nethtml.Node, inHead bool) {
		for c := x.FirstChild; c != nil; c = c.NextSibling {
			switch c.DataAtom {
			case atom.Tr:
				var row []cell
				pending += m.anchor(c)
				for d := c.FirstChild; d != nil; d = d.NextSibling {
					if d.DataAtom == atom.Td || d.DataAtom == atom.Th {
						rs, cs := attrOf(d, "rowspan"), attrOf(d, "colspan")
						merged = merged || rs != "" && rs != "1" || cs != "" && cs != "1"
						row = append(row, cell{d, pending + m.anchor(d), inHead || d.DataAtom == atom.Th, rs, cs})
						pending = ""
					}
				}
				rows = append(rows, row)
			case atom.Caption:
				caption = tidy(m.inlines(c))
			case atom.Thead:
				pending += m.anchor(c)
				walk(c, true)
			default:
				pending += m.anchor(c) // a tbody's or a tfoot's
				walk(c, inHead)
			}
		}
	}
	walk(n, false)
	// The cells' content once it is known whether the table is written in HTML.
	was := m.html
	m.html = merged
	for _, r := range rows {
		for i := range r {
			r[i].text += strings.ReplaceAll(tidy(m.inlines(r[i].n)), "\n", " ")
		}
	}
	m.html = was
	cols := 0
	for _, r := range rows {
		cols = max(cols, len(r))
	}
	if cols == 0 {
		return ""
	}
	var b strings.Builder
	if caption != "" {
		b.WriteString("*" + strings.Trim(caption, "*") + "*\n\n")
	}
	if merged {
		b.WriteString("<table>\n")
		for _, r := range rows {
			b.WriteString("<tr>")
			for _, c := range r {
				tag := map[bool]string{true: "th", false: "td"}[c.head]
				b.WriteString("<" + tag)
				if c.rows != "" && c.rows != "1" {
					b.WriteString(` rowspan="` + c.rows + `"`)
				}
				if c.cols != "" && c.cols != "1" {
					b.WriteString(` colspan="` + c.cols + `"`)
				}
				b.WriteString(">" + c.text + "</" + tag + ">")
			}
			b.WriteString("</tr>\n")
		}
		b.WriteString("</table>")
		return b.String()
	}
	line := func(r []cell) {
		texts := make([]string, cols)
		for i, c := range r {
			texts[i] = strings.ReplaceAll(c.text, "|", `\|`)
		}
		b.WriteString("| " + strings.Join(texts, " | ") + " |\n")
	}
	head := !slices.ContainsFunc(rows[0], func(c cell) bool { return !c.head })
	if head {
		line(rows[0])
		rows = rows[1:]
	} else {
		b.WriteString("|" + strings.Repeat("  |", cols) + "\n")
	}
	b.WriteString("|" + strings.Repeat(" --- |", cols) + "\n")
	for _, r := range rows {
		line(r)
	}
	return strings.TrimSuffix(b.String(), "\n")
}

// fence is a pre as a fenced code block, with the language its code is marked with.
func fence(pre *nethtml.Node) string {
	lang := ""
	for _, n := range []*nethtml.Node{pre, pre.FirstChild} {
		if n == nil || n.Type != nethtml.ElementNode {
			continue
		}
		for _, cl := range strings.Fields(attrOf(n, "class")) {
			if l, ok := strings.CutPrefix(cl, "language-"); ok {
				lang = l
			}
		}
		if l := attrOf(n, "data-language"); lang == "" && l != "" {
			lang = l
		}
	}
	code := strings.TrimSuffix(textOf(pre), "\n")
	tick := "```"
	for strings.Contains(code, tick) {
		tick += "`"
	}
	return tick + lang + "\n" + code + "\n" + tick
}

// prefix puts first before text's first line and rest before each other one; a blank line takes rest trimmed.
func prefix(text, first, rest string) string {
	lines := strings.Split(text, "\n")
	for i, l := range lines {
		p := rest
		if i == 0 {
			p = first
		}
		if l == "" {
			p = strings.TrimRight(p, " ")
		}
		lines[i] = p + l
	}
	return strings.Join(lines, "\n")
}

// wrap puts open and end round s, the spaces at its ends left outside, as Markdown wants them.
func wrap(s, open, end string) string {
	t := strings.TrimSpace(s)
	if t == "" {
		return s
	}
	lead, trail := s[:strings.Index(s, t)], s[strings.Index(s, t)+len(t):]
	return lead + open + t + end + trail
}

// wrap marks s as emphasis, strong or struck through: with mark in Markdown, else in a tag.
func (m *md) wrap(s, mark, tag string) string {
	if m.html {
		return wrap(s, "<"+tag+">", "</"+tag+">")
	}
	return wrap(s, mark, mark)
}

// link is a link of inline content text to href.
func (m *md) link(text, href string) string {
	if m.html {
		return `<a href="` + htmlAttr.Replace(href) + `">` + text + "</a>"
	}
	return "[" + text + "](" + link(href) + ")"
}

// htmlText and htmlAttr escape text, and an attribute's value, written in HTML.
var (
	htmlText = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")
	htmlAttr = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;")
)

// tidy is inline Markdown with its runs of spaces made one, and no spaces at its ends or round its line breaks.
func tidy(s string) string {
	lines := strings.Split(s, "  \n")
	for i, l := range lines {
		lines[i] = strings.Join(strings.Fields(l), " ")
	}
	return strings.Trim(strings.Join(lines, "  \n"), " \n")
}

// escape is text with the characters Markdown reads as marks escaped, a < only where it could open a tag, and no
// zero-width spaces; its ends keep the spaces raw has there.
func escape(text, raw string) string {
	text = strings.NewReplacer(`\`, `\\`, "*", `\*`, "_", `\_`, "`", "\\`", "[", `\[`, "]", `\]`, "\u200b", "", "\ufeff", "").Replace(text)
	if strings.Contains(text, "<") {
		var b strings.Builder
		for i := 0; i < len(text); i++ {
			if c := text[i]; c == '<' && i+1 < len(text) && opensTag(text[i+1]) {
				b.WriteByte('\\')
			}
			b.WriteByte(text[i])
		}
		text = b.String()
	}
	return spaced(text, raw)
}

// spaced is text with a space at each end raw has one at; " " for raw of spaces only.
func spaced(text, raw string) string {
	if text != "" && raw != "" {
		if mdSpace(rune(raw[0])) {
			text = " " + text
		}
		if mdSpace(rune(raw[len(raw)-1])) {
			text += " "
		}
	} else if raw != "" && strings.TrimFunc(raw, mdSpace) == "" {
		return " "
	}
	return text
}

// opensTag tells whether c after a < makes it read as the start of a tag, a comment or an autolink.
func opensTag(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '/' || c == '!' || c == '?'
}

// emphasized tells whether inline Markdown t is all one emphasis (*…*), as a caption set in italics is.
func emphasized(t string) bool {
	return len(t) > 2 && t[0] == '*' && t[1] != '*' && t[len(t)-1] == '*' && !strings.Contains(t[1:len(t)-1], "*")
}

func mdSpace(r rune) bool { return r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '\f' }

// visible tells whether s shows anything: a letter, a mark, a number, punctuation or a symbol; not spaces, nor a
// zero-width space and the like.
func visible(s string) bool {
	return strings.ContainsFunc(s, func(r rune) bool { return unicode.IsGraphic(r) && !unicode.IsSpace(r) })
}

// link is an address as a Markdown link's target: one with spaces or brackets goes in angle brackets.
func link(href string) string {
	if strings.ContainsAny(href, " ()<>") {
		return "<" + strings.NewReplacer("<", "%3C", ">", "%3E").Replace(href) + ">"
	}
	return href
}

func attrOf(n *nethtml.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

// textOf is all the text under n, as it stands, a line break as a new line.
func textOf(n *nethtml.Node) string {
	var b strings.Builder
	var walk func(*nethtml.Node)
	walk = func(x *nethtml.Node) {
		switch {
		case x.Type == nethtml.TextNode:
			b.WriteString(x.Data)
		case x.DataAtom == atom.Br:
			b.WriteString("\n")
		}
		for c := x.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return b.String()
}
