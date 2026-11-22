package extract

import (
	"encoding/json"
	"html"
	"regexp"
	"slices"
	"strings"

	"trie/internal/web"
)

// Grilli Type's projects in use: a Next.js page whose markup lazy-loads its pictures and draws its films with a
// script, all of it in the data the page carries. Every picture and film of the project carries one caption ("Deutsche
// Oper am Rhein, set in GT Sectra"); those of the projects it recommends and of the site's own showcase carry others.

var (
	ogImage   = regexp.MustCompile(`<meta[^>]+property="og:image"[^>]+content="([^"?]+)`)
	firstH1   = regexp.MustCompile(`<h1[^>]*>([^<]+)`)
	flightRef = regexp.MustCompile(`^\$(undefined|[A-Za-z]?[0-9a-f]+(:.*)?|@.*)$`)
)

// grilliMedia is a picture or a film in a Grilli Type page's data.
type grilliMedia struct {
	Alt   string `json:"alt"`
	Kind  string `json:"mediaType"`
	Image *struct {
		URL string `json:"url"`
	} `json:"image"`
	Mux        string `json:"muxPlaybackId"`
	Renditions []struct {
		Name   string `json:"name"`
		Height int    `json:"height"`
	} `json:"muxStaticRenditions"`
}

// grilliArticle is the article of a project Grilli Type shows in use (grillitype.com/in-use/…): its name, its first
// picture, its words, the typefaces it is set in, its other pictures and films, and who made it. "" for any other page.
func grilliArticle(page, pageURL string) string {
	u, err := web.ParseURL(pageURL, nil)
	if err != nil || strings.TrimPrefix(u.Hostname(), "www.") != "grillitype.com" || !strings.HasPrefix(u.Pathname(), "/in-use/") {
		return ""
	}
	data := Flight(page)
	var media []grilliMedia
	for at := 0; ; {
		i := strings.Index(data[at:], `"media":{`)
		if i < 0 {
			break
		}
		at += i + len(`"media":`)
		var m grilliMedia
		if json.NewDecoder(strings.NewReader(data[at:])).Decode(&m) == nil {
			media = append(media, m)
		}
	}
	// The project's caption is its first picture's, the one the page is shared with.
	caption := ""
	if m := ogImage.FindStringSubmatch(page); m != nil {
		for _, x := range media {
			if x.Image != nil && x.Image.URL == html.UnescapeString(m[1]) {
				caption = x.Alt
				break
			}
		}
	}
	if caption == "" {
		return ""
	}
	var figures []string
	seen := map[string]bool{}
	for _, x := range media {
		if x.Alt != caption {
			continue
		}
		if f := grilliFigure(x); f != "" && !seen[f] {
			seen[f] = true
			figures = append(figures, f)
		}
	}
	title := strings.TrimSpace(strings.Split(caption, ", set in ")[0])
	if m := firstH1.FindStringSubmatch(page); m != nil {
		title = collapse(html.UnescapeString(m[1]))
	}
	var b strings.Builder
	// Its name as the page's title too: the reader shows it, and drops the heading that repeats it.
	b.WriteString(`<html><head><title>` + escapeHTML(title, false) + `</title><meta property="og:type" content="article"></head><body><article><h1>` +
		escapeHTML(title, false) + `</h1>`)
	if len(figures) > 0 {
		b.WriteString(figures[0])
	}
	for _, p := range flightNodes(data, `["$","p","sb-b`) {
		b.WriteString("<p>" + flightInline(p) + "</p>")
	}
	// The typefaces: the item's label ("Typeface", "Typefaces"), then their names.
	if items := flightNodes(data, `["$","li","typefaces"`); len(items) > 0 {
		if words := flightWords(items[0]); len(words) > 1 {
			b.WriteString("<p><strong>" + escapeHTML(words[0], false) + "</strong> " + escapeHTML(strings.Join(words[1:], ", "), false) + "</p>")
		}
	}
	for _, f := range figures[min(1, len(figures)):] {
		b.WriteString(f)
	}
	if credits := flightNodes(data, `["$","p","cr-b`); len(credits) > 0 {
		b.WriteString("<h2>Credits</h2>")
		for _, p := range credits {
			b.WriteString("<p>" + flightInline(p) + "</p>")
		}
	}
	b.WriteString("</article></body></html>")
	return b.String()
}

// grilliFigure is a picture at 1600 wide at most, or a film (the largest of its MP4s up to 1080 high) over its still.
func grilliFigure(m grilliMedia) string {
	if m.Mux != "" && len(m.Renditions) > 0 {
		best := m.Renditions[0]
		for _, r := range m.Renditions {
			if r.Height <= 1080 && (best.Height > 1080 || r.Height > best.Height) {
				best = r
			}
		}
		src := "https://stream.mux.com/" + m.Mux + "/" + best.Name
		still := "https://image.mux.com/" + m.Mux + "/thumbnail.jpg?width=1600"
		return `<figure><video autoplay loop muted src="` + escapeHTML(src, true) + `" poster="` + escapeHTML(still, true) + `"></video></figure>`
	}
	if m.Image == nil || !httpPrefix.MatchString(m.Image.URL) {
		return ""
	}
	// A PNG is often a photograph of several MB even at 1600 wide: it comes as WebP, which keeps its transparency.
	src := m.Image.URL
	switch ext := strings.ToLower(src[strings.LastIndex(src, ".")+1:]); {
	case ext == "png":
		src += "?w=1600&fit=max&fm=webp&q=85"
	case slices.Contains([]string{"jpg", "jpeg", "webp"}, ext):
		src += "?w=1600&fit=max"
	}
	return `<figure><img src="` + escapeHTML(src, true) + `" alt="` + escapeHTML(m.Alt, true) + `"></figure>`
}

// flightNodes are the elements of a page's streamed data that begin open, as `["$","p","sb-b`, decoded, each once by
// its key, in the order they first come.
func flightNodes(data, open string) [][]any {
	var out [][]any
	keys := map[string]bool{}
	for at := 0; ; {
		i := strings.Index(data[at:], open)
		if i < 0 {
			return out
		}
		at += i
		var n []any
		err := json.NewDecoder(strings.NewReader(data[at:])).Decode(&n)
		at += len(open)
		if err != nil || len(n) < 4 {
			continue
		}
		key, _ := n[2].(string)
		// A copy whose content is only a pointer to another element (its children "$2a:props:…") adds nothing.
		if keys[key] || len(flightWords(n)) == 0 {
			continue
		}
		keys[key] = true
		out = append(out, n)
	}
}

// flightInline is the words of an element of the streamed data as markup, with the links on them.
func flightInline(n any) string {
	switch v := n.(type) {
	case string:
		if flightRef.MatchString(v) {
			return ""
		}
		return escapeHTML(v, false)
	case []any:
		if len(v) == 4 && v[0] == "$" {
			props, _ := v[3].(map[string]any)
			inner := flightInline(props["children"])
			if href, _ := props["href"].(string); v[1] == "a" && httpPrefix.MatchString(href) {
				return `<a href="` + escapeHTML(href, true) + `">` + inner + `</a>`
			}
			return inner
		}
		var b strings.Builder
		for _, x := range v {
			b.WriteString(flightInline(x))
		}
		return b.String()
	}
	return ""
}

// flightWords are the words in an element of the streamed data, each run on its own, its marks (a lone symbol, as
// "⚐") left out.
func flightWords(n any) []string {
	var out []string
	var walk func(any)
	walk = func(n any) {
		switch v := n.(type) {
		case string:
			if s := collapse(v); s != "" && !flightRef.MatchString(s) && web.JSLen(s) > 1 {
				out = append(out, s)
			}
		case []any:
			if len(v) == 4 && v[0] == "$" {
				props, _ := v[3].(map[string]any)
				walk(props["children"])
				return
			}
			for _, x := range v {
				walk(x)
			}
		}
	}
	walk(n)
	return out
}
