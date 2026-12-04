package reader

import (
	"math"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
)

// join gives the selected parts' text as Copy writes it, broken between
// blocks as the browser's innerText breaks them (a blank line around a
// paragraph, a line break around other blocks, a tab between the cells of
// a row).
func (r *Reader) join(sel []ui.SelectedText) string {
	var sb strings.Builder
	var prev *para
	for _, s := range sel {
		p := r.paras[s.ID]
		runes := []rune(s.Text)
		from, to := max(0, min(s.Start, len(runes))), max(0, min(s.End, len(runes)))
		if p == nil || from >= to {
			continue
		}
		if prev != nil {
			sep := prev.sep
			switch {
			case p.row != 0 && p.row == prev.row:
				sep = "\t"
			case len(p.sep) > len(prev.sep):
				sep = p.sep
			}
			sb.WriteString(sep)
		}
		sb.WriteString(p.words(runes, from, to))
		prev = p
	}
	return sb.String()
}

// words is the runes from to to of p's text as words: without the site's marks the reader puts before links and the
// joiner after each (run.word). Code, which has none, is its runes as they are.
func (p *para) words(runes []rune, from, to int) string {
	if p.segs == nil {
		return string(runes[from:to])
	}
	var sb strings.Builder
	at := 0
	for i, sg := range p.segs {
		n := utf8.RuneCountInString(sg.text)
		if a, b := max(from, at), min(to, at+n); b > a {
			part := sg.run
			part.text = string([]rune(sg.text)[a-at : b-at])
			sb.WriteString(part.word(a == at && i > 0 && p.segs[i-1].style&glyph != 0))
		}
		at += n
	}
	return sb.String()
}

// Position is a reading position: library.ReadingPositionInput, which
// SaveReadingPosition stores.
type Position struct {
	ArticleID      string  `json:"articleID"`
	ContentVersion string  `json:"contentVersion"`
	UnitID         *string `json:"unitID"`
	Offset         float32 `json:"offset"`
	ScrollTop      float32 `json:"scrollTop"`
	Progress       float32 `json:"progress"`
	// Page is the page of a work read page by page the place is on, which the app keeps with it; 0 for its first one
	// and for an article. The reader neither measures nor restores it.
	Page int `json:"page,omitempty"`
}

// ContentVersion is what a reading position is kept for: the document's
// revision, or the legacy version of a body from HTML.
func (r *Reader) ContentVersion() string {
	v := r.Body.Revision
	if v == "" {
		v = r.Content.FeedVersion
		if v == "" {
			v = r.Content.FetchedAt
		}
		v = "legacy:" + v
	}
	return v[:min(len(v), 256)]
}

// Position measures where the reader is: the
// unit at a guide 110 DIPs below the top, how far into it, and how far
// through the body, as of the last frame.
func (r *Reader) Position() Position {
	pos := Position{ArticleID: r.Article.ID, ContentVersion: r.ContentVersion(), ScrollTop: r.Scroll.Y}
	if r.body.H <= 0 {
		return pos
	}
	relative := r.Scroll.Y + guide - r.bodyTop()
	var unit *unitTop
	for i := range r.units { // in document order, and so by top
		if r.units[i].top > relative {
			break
		}
		unit = &r.units[i]
	}
	if unit != nil {
		id := unit.id
		pos.UnitID, pos.Offset = &id, relative-unit.top
	} else {
		pos.Offset = relative
	}
	pos.Offset = max(-1e7, min(1e7, pos.Offset))
	pos.Progress = max(0, min(1, relative/max(1, r.body.H-r.view.H+guide)))
	return pos
}

// RestorePosition puts the reader back at p, a position of this content
// version, once the body has been laid out: the unit's place, else the
// offset it was scrolled to.
func (r *Reader) RestorePosition(p Position) {
	if p.ContentVersion == r.ContentVersion() {
		r.restore = &p
	}
}

func (r *Reader) restoreNow(c *ui.Context) {
	p := r.restore
	if p == nil {
		return
	}
	if r.body.H <= 0 || len(r.units) == 0 && p.UnitID != nil {
		c.Invalidate() // laid out in the next frame
		return
	}
	y := p.ScrollTop
	if p.UnitID != nil {
		for _, u := range r.units {
			if u.id == *p.UnitID {
				y = r.bodyTop() + u.top - guide + p.Offset
				break
			}
		}
	}
	if y := float32(math.Max(0, float64(y))); math.Abs(float64(y-r.Scroll.Y)) >= 1 {
		r.Scroll.Y, r.sending = y, true
	}
	r.restore = nil
}

func urlUnescape(s string) (string, error) { return url.PathUnescape(s) }

func utf16Len(rs []rune) int {
	n := 0
	for _, r := range rs {
		n++
		if r >= 0x10000 {
			n++
		}
	}
	return n
}

// Restoring reports whether a reading position waits to be restored, as it
// does until the body is laid out.
func (r *Reader) Restoring() bool { return r.restore != nil }

// ClearSelection lets go of the selection.
func (r *Reader) ClearSelection() { r.gen++; clear(r.menus) }

// UnitY is where the block of a unit starts in the scrolled content, as the
// frame before laid it out.
func (r *Reader) UnitY(id string) (float32, bool) {
	for _, u := range r.units {
		if u.id == id {
			return r.bodyTop() + u.top, true
		}
	}
	return 0, false
}

// Units are the units of the body in order.
func (r *Reader) Units() []string {
	out := make([]string, len(r.units))
	for i, u := range r.units {
		out[i] = u.id
	}
	return out
}
