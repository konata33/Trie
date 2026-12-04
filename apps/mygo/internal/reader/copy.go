package reader

import (
	"html"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

// What Copy puts on the clipboard for the body's selection: its words as plain text, broken as the browser's
// innerText breaks them (join), and as HTML, as a browser copies a page, so that a note or a mail it goes into keeps
// the links, the emphasis, the headings, the code and the tables. A site's mark is no word, and is left out of both.

func (r *Reader) copyData(sel []ui.SelectedText) transfer.Data {
	return transfer.New(transfer.NewItem(transfer.Bytes(transfer.Text, []byte(r.join(sel))),
		transfer.Bytes(transfer.HTML, []byte(r.html(sel)))))
}

// html is the selected parts as HTML: a paragraph each, a heading at its level, code as preformatted text, the
// cells of a table in its rows.
func (r *Reader) html(sel []ui.SelectedText) string {
	var sb strings.Builder
	sb.WriteString(`<meta charset="utf-8">`)
	row := 0 // the row of the table being written, 0 outside one
	for _, s := range sel {
		p := r.paras[s.ID]
		runes := []rune(s.Text)
		from, to := max(0, min(s.Start, len(runes))), max(0, min(s.End, len(runes)))
		if p == nil || from >= to {
			continue
		}
		if p.row != 0 {
			switch {
			case row == 0:
				sb.WriteString("<table><tr>")
			case p.row != row:
				sb.WriteString("</tr><tr>")
			}
			row = p.row
			sb.WriteString("<td>")
			r.inline(&sb, p, from, to)
			sb.WriteString("</td>")
			continue
		}
		if row != 0 {
			sb.WriteString("</tr></table>")
			row = 0
		}
		switch {
		case p.segs == nil: // code
			sb.WriteString("<pre><code>")
			sb.WriteString(html.EscapeString(string(runes[from:to])))
			sb.WriteString("</code></pre>")
		case p.b.kind == Heading:
			tag := "h" + strconv.Itoa(max(2, min(6, p.b.level)))
			sb.WriteString("<" + tag + ">")
			r.inline(&sb, p, from, to)
			sb.WriteString("</" + tag + ">")
		default:
			sb.WriteString("<p>")
			r.inline(&sb, p, from, to)
			sb.WriteString("</p>")
		}
	}
	if row != 0 {
		sb.WriteString("</tr></table>")
	}
	return sb.String()
}

// inline writes the runes from to to of paragraph p as HTML: its links, emphasis and code within the text.
func (r *Reader) inline(sb *strings.Builder, p *para, from, to int) {
	segs, at := p.segs, 0
	for i := 0; i < len(segs); {
		j := i + 1
		for j < len(segs) && segs[j].href == segs[i].href {
			j++
		}
		n := 0
		for _, sg := range segs[i:j] {
			n += utf8.RuneCountInString(sg.text)
		}
		if at+n <= from || at >= to {
			at, i = at+n, j
			continue
		}
		href := segs[i].href
		if href != "" {
			sb.WriteString(`<a href="` + html.EscapeString(r.absolute(href)) + `">`)
		}
		for k := i; k < j; k++ {
			sg := segs[k]
			m := utf8.RuneCountInString(sg.text)
			a, b := max(from, at), min(to, at+m)
			if b > a && sg.style&glyph == 0 {
				part := sg.run
				part.text = string([]rune(sg.text)[a-at : b-at])
				piece := html.EscapeString(part.word(a == at && k > 0 && segs[k-1].style&glyph != 0))
				for _, t := range [...]struct {
					on  style
					tag string
				}{{bold, "strong"}, {italic, "em"}, {strike, "s"}, {mono, "code"}, {sup, "sup"}, {sub, "sub"}} {
					if sg.style&t.on != 0 {
						piece = "<" + t.tag + ">" + piece + "</" + t.tag + ">"
					}
				}
				sb.WriteString(piece)
			}
			at += m
		}
		if href != "" {
			sb.WriteString("</a>")
		}
		i = j
	}
}

// absolute is href as it works away from the reader: an anchor of the body, on the article's page.
func (r *Reader) absolute(href string) string {
	if strings.HasPrefix(href, "#") && r.Article != nil && r.Article.URL != "" {
		base, _, _ := strings.Cut(r.Article.URL, "#")
		return base + href
	}
	return href
}
