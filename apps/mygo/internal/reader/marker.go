package reader

import (
	"slices"
	"unicode"
	"unicode/utf16"

	"trie/internal/theme"

	"github.com/egoist/mygo/ui"
)

// A link of the body is its site's mark and its words in amber (theme.LinkInk). Lit, pointed at, focused, pressed or
// its menu open, its words brighten (theme.LinkLit) and a line lies under them, from its first word to its last: the
// text's own underline, which breaks where descenders cross it; under a selection the line gives way to it.

// The line under a lit link, in ems of the text: how far below the baseline its top lies, and how thick it is, at
// least a pixel; and how strong it is, lit through, a shade under its words.
const lineDrop, lineWeight, lineAlpha = .22, .05, .9

// linkSpan is a link's stretch of its paragraph's text, in UTF-16: from its site's mark when it has one, to its last
// word.
type linkSpan struct {
	start, end int
	href       string
}

// linkSpans are the links of segs, as the paragraph builds them: runs of the same href, a link's mark the first.
func linkSpans(segs []segment) []linkSpan {
	var out []linkSpan
	at := 0
	for i := 0; i < len(segs); {
		j := i + 1
		for j < len(segs) && segs[j].href == segs[i].href {
			j++
		}
		n := 0
		for _, sg := range segs[i:j] {
			n += utf16Len([]rune(sg.text))
		}
		if segs[i].href != "" {
			out = append(out, linkSpan{start: at, end: at + n, href: segs[i].href})
		}
		at += n
		i = j
	}
	return out
}

// markerShape is a paragraph's layout as the selection and the links measure it: shaped again only at another width
// or size.
type markerShape struct {
	w, size float32
	layout  *ui.TextLayout
}

// markerLayout is b's layout at width w.
func (b *block) markerLayout(w, size float32, sp []ui.Span, font ui.Font, shape ui.TextShape) *ui.TextLayout {
	if m := b.marker; m != nil && m.w == w && m.size == size {
		return m.layout
	}
	shape.Width = w
	b.marker = &markerShape{w: w, size: size, layout: ui.ShapeRichTextWith(sp, font, shape)}
	return b.marker.layout
}

// litSpans is a link's spans sp, text of size size, in its words' colour ink and lit to k (0 to 1): its words, from the
// first to the last, its mark and the spaces at its ends left out, underlined with the line (lineDrop, lineWeight,
// lineAlpha) as strong as it is lit, and fainter under the selection, sel (its stretch of the link's text, in UTF-16),
// as far as the selection shows (shown).
func litSpans(sp []ui.Span, ink ui.Color, k, size float32, sel [2]int, shown float32) []ui.Span {
	for i := range sp {
		if sp[i].ObjectWidth == 0 {
			sp[i].Color = ink
		}
	}
	if k <= .004 {
		return sp
	}
	text := utf16Of(sp)
	whole := linkSpan{end: len(text)}
	a, z := wordsStart(whole, text), trimmedEnd(whole, text)
	sa, sb := max(a, sel[0]), min(z, sel[1])
	if shown <= 0 || sb <= sa {
		sa, sb = z, z
	}
	sp = splitSpans(sp, a, sa, sb, z)
	at := 0
	for i := range sp {
		if sp[i].ObjectWidth == 0 && at >= a && at < z {
			alpha := lineAlpha * k
			if at >= sa && at < sb {
				alpha *= 1 - shown
			}
			if alpha > .004 {
				sp[i].Underline, sp[i].DecorationColor = true, theme.LinkLit.Alpha(alpha)
				sp[i].DecorationThickness, sp[i].UnderlineOffset = max(1, lineWeight*size), lineDrop*size
			}
		}
		at += utf16Len([]rune(sp[i].Text))
	}
	return sp
}

// splitSpans is sp split at the UTF-16 offsets at of their text, each piece of a span in its style; an object is not
// split.
func splitSpans(sp []ui.Span, at ...int) []ui.Span {
	slices.Sort(at)
	out := make([]ui.Span, 0, len(sp)+len(at))
	pos := 0
	for _, s := range sp {
		u := utf16.Encode([]rune(s.Text))
		from := 0
		for _, c := range at {
			if s.ObjectWidth == 0 && c-pos > from && c-pos < len(u) {
				part := s
				part.Text = string(utf16.Decode(u[from : c-pos]))
				out = append(out, part)
				from = c - pos
			}
		}
		s.Text = string(utf16.Decode(u[from:]))
		out = append(out, s)
		pos += len(u)
	}
	return out
}

// wordsStart is where the link's words start: its site's mark, the joiner after it and any space left out.
func wordsStart(s linkSpan, text []uint16) int {
	a := s.start
	for a < s.end && a < len(text) && (text[a] == 0xFFFC || text[a] == 0x2060 || blank(text[a])) {
		a++
	}
	return a
}

// trimmedEnd is where the link's words end, the spaces after them left out.
func trimmedEnd(s linkSpan, text []uint16) int {
	b := s.end
	for b > s.start && b-1 < len(text) && blank(text[b-1]) {
		b--
	}
	return b
}

// blank reports whether a UTF-16 unit of the text is white space: a line breaks there, or it is no word (a no-break
// or an ideographic space), which a link's line leaves out at its ends.
func blank(u uint16) bool { return unicode.IsSpace(rune(u)) }

// utf16Of is the text of sp in UTF-16, as a layout of them counts it.
func utf16Of(sp []ui.Span) []uint16 {
	var out []uint16
	for _, s := range sp {
		out = append(out, utf16.Encode([]rune(s.Text))...)
	}
	return out
}
