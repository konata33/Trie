package reader

import (
	"embed"
	"image"
	"net"
	"net/url"
	"slices"
	"strings"
	"sync"

	"trie/internal/theme"

	"github.com/egoist/mygo/ui"
)

// Every link of the body to another site shows that site's mark before its words, in the mark's own colours: for the
// sites below, the app's own mark, from Simple Icons (CC0), each one path on a 24 grid filled with the maker's colour
// (theme.SiteMarks); for the others, the site's own icon, which the app keeps (Reader.SiteIcon, sitemark.go).
//
//go:embed glyphs
var glyphFiles embed.FS

// glyphHosts are the sites the app has its own mark of: a host, or the domain it ends in.
var glyphHosts = map[string]string{
	"github.com": "github", "x.com": "x", "twitter.com": "x", "youtube.com": "youtube", "youtu.be": "youtube",
	"wikipedia.org": "wikipedia", "npmjs.com": "npm", "npmx.dev": "npm", "developer.mozilla.org": "mdnwebdocs",
	"stackoverflow.com": "stackoverflow", "news.ycombinator.com": "ycombinator", "reddit.com": "reddit",
	"bsky.app": "bluesky", "mastodon.social": "mastodon", "t.me": "telegram", "discord.com": "discord",
	"discord.gg": "discord", "figma.com": "figma", "dribbble.com": "dribbble", "bilibili.com": "bilibili",
	"b23.tv": "bilibili", "zhihu.com": "zhihu", "xiaohongshu.com": "xiaohongshu", "opencollective.com": "opencollective",
}

// sitePrefix names a mark that is a site's own icon: the site's host after it; pageMark is the mark of a link to a
// place on the page.
const sitePrefix, pageMark = "site:", "page"

// glyphOf is the mark of the place href goes to: pageMark for one on the page; the app's own mark of a site by name,
// else sitePrefix and the site's host; empty for a link that leaves for no site (mail, this machine).
func glyphOf(href string) string {
	if strings.HasPrefix(href, "#") {
		return pageMark
	}
	u, err := url.Parse(href)
	if err != nil || u.Scheme != "http" && u.Scheme != "https" {
		return ""
	}
	host := siteHost(u)
	if host == "" {
		return ""
	}
	for at := host; ; {
		if g, ok := glyphHosts[at]; ok {
			return g
		}
		_, rest, _ := strings.Cut(at, ".")
		if !strings.Contains(rest, ".") {
			break
		}
		at = rest
	}
	return sitePrefix + host
}

// siteHost is the host a site's icon is kept by: in lower case, a leading "www." left out; empty for an address, this
// machine or one on the local network (localhost, .localhost, .local) and a name of one label.
func siteHost(u *url.URL) string {
	host := strings.TrimPrefix(strings.TrimSuffix(strings.ToLower(u.Hostname()), "."), "www.")
	if net.ParseIP(host) != nil || !strings.Contains(host, ".") || strings.HasSuffix(host, ".localhost") ||
		strings.HasSuffix(host, ".local") {
		return ""
	}
	return host
}

// LinkHosts are the hosts of the sites the links go to whose marks are their own icons, each once, in order: the
// icons an article's links want (Reader.SiteIcon).
func LinkHosts(links []string) []string {
	var out []string
	for _, l := range links {
		if host, ok := strings.CutPrefix(glyphOf(l), sitePrefix); ok && !slices.Contains(out, host) {
			out = append(out, host)
		}
	}
	return out
}

// SiteHosts are the hosts of the sites the body's links go to whose marks are their own icons, each once, in order:
// the icons a reader of it wants (Reader.SiteIcon).
func (b *Body) SiteHosts() []string {
	var out []string
	if b == nil {
		return nil
	}
	walkBlocks(b.blocks, func(bl *block) {
		for _, rn := range bl.runs {
			if host, ok := strings.CutPrefix(rn.glyph, sitePrefix); ok && !slices.Contains(out, host) {
				out = append(out, host)
			}
		}
	})
	return out
}

var glyphSVGs sync.Map // name → *ui.SVG

func glyphSVG(name string) *ui.SVG {
	if s, ok := glyphSVGs.Load(name); ok {
		return s.(*ui.SVG)
	}
	data, err := glyphFiles.ReadFile("glyphs/" + name + ".svg")
	if err != nil {
		return nil
	}
	s := ui.MustParseSVG(data)
	glyphSVGs.Store(name, s)
	return s
}

// A mark stands in its link's text as an inline object (glyphSpan): a little room before it, or as much as a space
// after a word it would touch (apart), the mark 0.8em square, standing a little below the baseline as capitals'
// middles sit, then less room before the words than before the mark, so that it goes with them.
const (
	glyphLead, glyphApart, glyphSize, glyphGap, glyphDescent = 0.04, 0.25, 0.8, 0.2, 0.1
	// glyphLang marks an object span as a mark, its name after it: the span's language, which an object does not
	// use, goes with it wherever its text is cut (the flow's pieces).
	glyphLang = "x-glyph-"
)

func glyphSpan(name string, size float32, apart bool) ui.Span {
	lead := float32(glyphLead)
	if apart {
		lead = glyphApart
	}
	return ui.Span{Text: "￼", ObjectWidth: (lead + glyphSize + glyphGap) * size, ObjectHeight: (glyphSize - glyphDescent) * size,
		ObjectDescent: glyphDescent * size, Lang: glyphLang + name}
}

// drawGlyph draws the mark whose object is at: a link within the page's, the app's own in its maker's colour, a site's
// icon in its own colours (siteMark), or, for a site whose icon is not kept, the web page mark. It stands its gap
// before the object's end, whatever room it keeps before it.
func (r *Reader) drawGlyph(p *ui.Painter, name string, at ui.Rect) {
	size := at.H
	box := ui.Rect{X: at.X + at.W - size*(1+glyphGap/glyphSize), Y: at.Y, W: size, H: size}
	if name == pageMark {
		drawHash(p, box, theme.Muted)
		return
	}
	host, site := strings.CutPrefix(name, sitePrefix)
	if !site {
		if s := glyphSVG(name); s != nil {
			p.Icon(s, box, cmpColor(theme.SiteMarks[name], theme.Text))
		}
		return
	}
	if r.SiteIcon != nil {
		if src, ok := r.SiteIcon(host); ok {
			if m := r.siteMark(host, src); m != nil {
				m.draw(p, box)
				return
			}
		}
	}
	drawGlobe(p, box, theme.Muted)
}

// keptMark is a site's icon as the reader was given it, and its mark (markOf).
type keptMark struct {
	src  image.Image
	mark *siteMark
}

// siteMark is host's icon src as a mark draws it, made again only when the icon changes. The reader keeps them, for
// the sites of its article; they go with it.
func (r *Reader) siteMark(host string, src image.Image) *siteMark {
	if k, ok := r.marks[host]; ok && k.src == src {
		return k.mark
	}
	if r.marks == nil {
		r.marks = map[string]keptMark{}
	}
	m := markOf(src)
	r.marks[host] = keptMark{src, m}
	return m
}

// cmpColor is c, or fallback for the zero colour.
func cmpColor(c, fallback ui.Color) ui.Color {
	if c == (ui.Color{}) {
		return fallback
	}
	return c
}

// glyphsOf gives the marks of spans by the rune they stand at in their text, for DrawObjects.
func glyphsOf(sp []ui.Span) map[int]string {
	var out map[int]string
	at := 0
	for _, s := range sp {
		if name, ok := strings.CutPrefix(s.Lang, glyphLang); ok && s.ObjectWidth > 0 {
			if out == nil {
				out = map[int]string{}
			}
			out[at] = name
		}
		at += len([]rune(s.Text))
	}
	return out
}

// drawGlyphs is a DrawObjects that draws the marks of sp.
func (r *Reader) drawGlyphs(sp []ui.Span) func(p *ui.Painter, at int, rect ui.Rect) {
	marks := glyphsOf(sp)
	return func(p *ui.Painter, at int, rect ui.Rect) {
		if name, ok := marks[at]; ok {
			r.drawGlyph(p, name, rect)
		}
	}
}

// glyphsAt gives the marks of sp by the UTF-16 offset of their objects in its text, as a layout's Objects names
// them: in the order of the line, which right-to-left words change, not of the text.
func glyphsAt(sp []ui.Span) map[int]string {
	var out map[int]string
	at := 0
	for _, s := range sp {
		if name, ok := strings.CutPrefix(s.Lang, glyphLang); ok && s.ObjectWidth > 0 {
			if out == nil {
				out = map[int]string{}
			}
			out[at] = name
		}
		at += utf16Len([]rune(s.Text))
	}
	return out
}
