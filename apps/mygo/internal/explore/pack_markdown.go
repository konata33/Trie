package explore

import (
	"strconv"
	"strings"

	nethtml "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// markdownOf is an article's body as the reader keeps it (cleaned HTML), in Markdown: headings, paragraphs, emphasis,
// links, lists, quotes, code blocks with their language, tables, and figures with their captions. local names the file
// a picture or film is saved as, given its address; it answers the address itself for one not saved, "" to leave it out.
func markdownOf(body string, local func(src string) string) string {
	root, err := nethtml.Parse(strings.NewReader("<body>" + body + "</body>"))
	if err != nil {
		return ""
	}
	if b := findBody(root); b != nil {
		root = b
	}
	m := md{local: local}
	return strings.Join(m.blocks(root), "\n\n") + "\n"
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

type md struct{ local func(string) string }

// blocks are n's children as Markdown blocks, a run of inline content making one paragraph.
func (m md) blocks(n *nethtml.Node) []string {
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
func (m md) block(c *nethtml.Node) (out []string, ok bool) {
	if c.Type != nethtml.ElementNode {
		return nil, false
	}
	switch c.DataAtom {
	case atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6:
		level := int(c.Data[1] - '0')
		if t := tidy(m.inlines(c)); t != "" {
			out = []string{strings.Repeat("#", level) + " " + strings.ReplaceAll(t, "\n", " ")}
		}
	case atom.P, atom.Figcaption, atom.Dt, atom.Dd:
		if t := tidy(m.inlines(c)); t != "" {
			if c.DataAtom == atom.Figcaption {
				t = "_" + t + "_" // apart from the * of emphasis inside it
			}
			out = []string{t}
		}
	case atom.Pre:
		out = []string{fence(c)}
	case atom.Blockquote:
		if inner := strings.Join(m.blocks(c), "\n\n"); inner != "" {
			out = []string{prefix(inner, "> ", "> ")}
		}
	case atom.Ul, atom.Ol:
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
	return out, true
}

// inlines is n's children as inline Markdown; a block among them goes in as its text on its own line.
func (m md) inlines(n *nethtml.Node) string {
	var b strings.Builder
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if blocks, ok := m.block(c); ok {
			b.WriteString(" " + strings.Join(blocks, "  \n") + " ")
			continue
		}
		b.WriteString(m.inline(c))
	}
	return b.String()
}

// inline is n as inline Markdown.
func (m md) inline(n *nethtml.Node) string {
	switch n.Type {
	case nethtml.TextNode:
		return escape(strings.Join(strings.FieldsFunc(n.Data, mdSpace), " "), n.Data)
	case nethtml.ElementNode:
	default:
		return ""
	}
	switch n.DataAtom {
	case atom.Strong, atom.B:
		return wrap(m.inlines(n), "**")
	case atom.Em, atom.I, atom.Cite:
		return wrap(m.inlines(n), "*")
	case atom.Del, atom.S, atom.Strike:
		return wrap(m.inlines(n), "~~")
	case atom.Code, atom.Kbd, atom.Samp:
		t := textOf(n)
		tick := "`"
		for strings.Contains(t, tick) {
			tick += "`"
		}
		if strings.TrimSpace(t) == "" {
			return t
		}
		if strings.HasPrefix(t, "`") || strings.HasSuffix(t, "`") {
			t = " " + t + " "
		}
		return tick + t + tick
	case atom.A:
		text, href := tidy(m.inlines(n)), attrOf(n, "href")
		switch {
		case href == "":
			return text
		case text == "":
			return "<" + href + ">"
		}
		return "[" + text + "](" + link(href) + ")"
	case atom.Br:
		return "  \n"
	case atom.Img:
		alt := strings.ReplaceAll(escape(attrOf(n, "alt"), ""), "\n", " ")
		out := ""
		if src := m.local(attrOf(n, "src")); src != "" {
			out = "![" + alt + "](" + link(src) + ")"
		}
		if film := m.local(attrOf(n, "data-reader-film")); film != "" {
			out += " [Film](" + link(film) + ")"
		}
		return strings.TrimSpace(out)
	case atom.Video, atom.Audio:
		src := attrOf(n, "src")
		for c := n.FirstChild; c != nil && src == ""; c = c.NextSibling {
			if c.DataAtom == atom.Source {
				src = attrOf(c, "src")
			}
		}
		if src = m.local(src); src == "" {
			return ""
		}
		return "[Film](" + link(src) + ")"
	case atom.Iframe:
		if src := attrOf(n, "src"); src != "" {
			return "[Embedded: " + src + "](" + link(src) + ")"
		}
		return ""
	case atom.Source, atom.Button, atom.Script, atom.Style, atom.Noscript, atom.Template:
		return ""
	case atom.Sup:
		return "<sup>" + m.inlines(n) + "</sup>"
	case atom.Sub:
		return "<sub>" + m.inlines(n) + "</sub>"
	}
	return m.inlines(n)
}

// list is a ul or ol, its items' further lines indented under their marker.
func (m md) list(n *nethtml.Node) string {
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
		body := strings.Join(m.blocks(c), "\n\n")
		items = append(items, prefix(body, mark, strings.Repeat(" ", len(mark))))
	}
	return strings.Join(items, "\n")
}

// table is a table as a pipe table, its first row the header.
func (m md) table(n *nethtml.Node) string {
	var rows [][]string
	var walk func(*nethtml.Node)
	walk = func(x *nethtml.Node) {
		for c := x.FirstChild; c != nil; c = c.NextSibling {
			switch c.DataAtom {
			case atom.Tr:
				var row []string
				for d := c.FirstChild; d != nil; d = d.NextSibling {
					if d.DataAtom == atom.Td || d.DataAtom == atom.Th {
						cell := strings.ReplaceAll(tidy(m.inlines(d)), "\n", " ")
						row = append(row, strings.ReplaceAll(cell, "|", `\|`))
					}
				}
				rows = append(rows, row)
			case atom.Caption:
			default:
				walk(c)
			}
		}
	}
	walk(n)
	cols := 0
	for _, r := range rows {
		cols = max(cols, len(r))
	}
	if cols == 0 {
		return ""
	}
	var b strings.Builder
	for i, r := range rows {
		for len(r) < cols {
			r = append(r, "")
		}
		b.WriteString("| " + strings.Join(r, " | ") + " |\n")
		if i == 0 {
			b.WriteString("|" + strings.Repeat(" --- |", cols) + "\n")
		}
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

// wrap puts mark round s, the spaces at its ends left outside, as Markdown wants them.
func wrap(s, mark string) string {
	t := strings.TrimSpace(s)
	if t == "" {
		return s
	}
	lead, trail := s[:strings.Index(s, t)], s[strings.Index(s, t)+len(t):]
	return lead + mark + t + mark + trail
}

// tidy is inline Markdown with its runs of spaces made one, and no spaces at its ends or round its line breaks.
func tidy(s string) string {
	lines := strings.Split(s, "  \n")
	for i, l := range lines {
		lines[i] = strings.Join(strings.Fields(l), " ")
	}
	return strings.Trim(strings.Join(lines, "  \n"), " \n")
}

// escape is text with the characters Markdown reads as marks escaped; its ends keep the spaces raw has there.
func escape(text, raw string) string {
	text = strings.NewReplacer(`\`, `\\`, "*", `\*`, "_", `\_`, "`", "\\`", "[", `\[`, "]", `\]`, "<", "&lt;").Replace(text)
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

func mdSpace(r rune) bool { return r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '\f' }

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
