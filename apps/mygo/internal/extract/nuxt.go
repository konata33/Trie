package extract

import (
	"encoding/json"
	"html"
	"regexp"
	"strconv"
	"strings"

	"trie/internal/web"
)

// nuxtData is the data a Nuxt page carries for its scripts: devalue's flat array, in which an object's or a list's
// numbers are the places of their values.
var nuxtData = regexp.MustCompile(`(?s)<script[^>]*\bid="__NUXT_DATA__"[^>]*>(.*?)</script>`)

// devalue resolves the values of a Nuxt page's data.
type devalue struct {
	raw  []json.RawMessage
	memo map[int]any
	busy map[int]bool
}

// devalueWrappers wrap one value: [name, place].
var devalueWrappers = map[string]bool{"ShallowReactive": true, "Reactive": true, "Ref": true, "ShallowRef": true}

// at is the value at place i, its objects and lists resolved; nil past the data, for a value that holds itself, and
// below 40 levels.
func (d *devalue) at(i, depth int) any {
	if i < 0 || i >= len(d.raw) || depth > 40 || d.busy[i] {
		return nil
	}
	if v, ok := d.memo[i]; ok {
		return v
	}
	d.busy[i] = true
	defer delete(d.busy, i)
	var v any
	if json.Unmarshal(d.raw[i], &v) != nil {
		return nil
	}
	ref := func(x any) any {
		if n, ok := x.(float64); ok {
			return d.at(int(n), depth+1)
		}
		return nil
	}
	switch x := v.(type) {
	case map[string]any:
		m := make(map[string]any, len(x))
		for k, r := range x {
			m[k] = ref(r)
		}
		v = m
	case []any:
		if len(x) == 2 {
			if tag, ok := x[0].(string); ok && devalueWrappers[tag] {
				v = ref(x[1])
				break
			}
		}
		l := make([]any, 0, len(x))
		for _, r := range x {
			l = append(l, ref(r))
		}
		v = l
	}
	d.memo[i] = v
	return v
}

// NuxtObjects are the objects of a Nuxt page's data, each resolved; nil for a page with none.
func NuxtObjects(page string) []map[string]any {
	m := nuxtData.FindStringSubmatch(page)
	if m == nil {
		return nil
	}
	d := &devalue{memo: map[int]any{}, busy: map[int]bool{}}
	if json.Unmarshal([]byte(m[1]), &d.raw) != nil {
		return nil
	}
	var out []map[string]any
	for i, r := range d.raw {
		if len(r) > 0 && r[0] == '{' {
			if o, ok := d.at(i, 0).(map[string]any); ok {
				out = append(out, o)
			}
		}
	}
	return out
}

// dataArticle is the article a page draws with scripts from data it carries, as plain markup for the reader to take
// as any article; "" for a page that is not one. The Brand Identity keeps a project's words, pictures and films in
// its Nuxt data, and lays only some of them out on the page.
func dataArticle(page, pageURL string) string {
	u, err := web.ParseURL(pageURL, nil)
	if err != nil || strings.TrimPrefix(u.Hostname(), "www.") != "the-brandidentity.com" || !strings.HasPrefix(u.Pathname(), "/project/") {
		return ""
	}
	for _, o := range NuxtObjects(page) {
		blocks, ok := o["content"].([]any)
		title, _ := o["title"].(string)
		if !ok || collapse(title) == "" {
			continue
		}
		var b strings.Builder
		// Its name as the page's title too: the reader shows it, and drops the heading that repeats it.
		b.WriteString(`<html><head><title>` + escapeHTML(collapse(title), false) + `</title><meta property="og:type" content="article"></head><body><article><h1>` +
			escapeHTML(collapse(title), false) + `</h1>`)
		if f, ok := o["featuredImage"].(map[string]any); ok {
			b.WriteString(dataAsset(f))
		}
		for _, x := range blocks {
			block, _ := x.(map[string]any)
			switch block["type"] {
			case "paragraph":
				b.WriteString("<p>" + dataInline(block["content"]) + "</p>")
			case "heading":
				level := 2
				if attrs, ok := block["attrs"].(map[string]any); ok {
					if n, ok := attrs["level"].(float64); ok && n >= 2 && n <= 4 {
						level = int(n)
					}
				}
				h, words := "h"+string(rune('0'+level)), dataInline(block["content"])
				// A long one is the standfirst, set as a heading on the page: it reads as the opening paragraph.
				if web.JSLen(collapse(anyTag.ReplaceAllString(words, ""))) > 100 {
					h = "p"
				}
				b.WriteString("<" + h + ">" + words + "</" + h + ">")
			default:
				if assets, ok := block["assets"].([]any); ok {
					for _, a := range assets {
						if m, ok := a.(map[string]any); ok {
							b.WriteString(dataAsset(m))
						}
					}
				}
			}
		}
		// Who made it: each role, then its names (the data writes them as paragraphs).
		if credits, ok := o["credits"].([]any); ok && len(credits) > 0 {
			b.WriteString("<h2>Credits</h2>")
			for _, x := range credits {
				c, _ := x.(map[string]any)
				label, _ := c["label"].(string)
				text, _ := c["text"].(string)
				var names []string
				for _, line := range strings.Split(anyTag.ReplaceAllString(strings.ReplaceAll(text, "</p>", "\n"), ""), "\n") {
					if line = collapse(html.UnescapeString(line)); line != "" {
						names = append(names, line)
					}
				}
				if label != "" && len(names) > 0 {
					b.WriteString("<p><strong>" + escapeHTML(collapse(label), false) + "</strong> " + escapeHTML(strings.Join(names, ", "), false) + "</p>")
				}
			}
		}
		b.WriteString("</article></body></html>")
		return b.String()
	}
	return ""
}

// dataInline is a run of rich text as markup: its words, and the links on them.
func dataInline(content any) string {
	nodes, _ := content.([]any)
	var b strings.Builder
	for _, x := range nodes {
		n, _ := x.(map[string]any)
		switch n["type"] {
		case "text":
			text, _ := n["text"].(string)
			s := escapeHTML(text, false)
			marks, _ := n["marks"].([]any)
			for _, mx := range marks {
				m, _ := mx.(map[string]any)
				attrs, _ := m["attrs"].(map[string]any)
				switch href, _ := attrs["href"].(string); {
				case m["type"] == "link" && httpPrefix.MatchString(href):
					s = `<a href="` + escapeHTML(href, true) + `">` + s + "</a>"
				case m["type"] == "bold":
					s = "<strong>" + s + "</strong>"
				case m["type"] == "italic":
					s = "<em>" + s + "</em>"
				}
			}
			b.WriteString(s)
		case "hardBreak":
			b.WriteString("<br>")
		}
	}
	return b.String()
}

// dataAsset is one of a project's pictures or films as markup, a film over its still.
func dataAsset(a map[string]any) string {
	src, _ := a["src"].(string)
	picture := DataPicture(a)
	if !httpPrefix.MatchString(src) || picture == "" {
		return ""
	}
	if a["kind"] == "video" {
		return `<figure><video autoplay loop muted src="` + escapeHTML(src, true) + `" poster="` + escapeHTML(picture, true) + `"></video></figure>`
	}
	return `<figure><img src="` + escapeHTML(picture, true) + `"></figure>`
}

// DataPicture is the picture that stands for one of The Brand Identity's assets: a film's still; a picture at its
// largest WebP up to 1600 wide (the uploads are PNGs of several MB), else as uploaded. "" for none.
func DataPicture(a map[string]any) string {
	if a["kind"] == "video" {
		if still, _ := a["thumbnail"].(string); httpPrefix.MatchString(still) {
			return still
		}
		return ""
	}
	src, _ := a["src"].(string)
	if webp, _ := a["srcset_webp"].(string); webp != "" {
		best := 0
		for _, m := range srcsetEntry.FindAllStringSubmatch(webp, -1) {
			if w, _ := strconv.Atoi(m[2]); w <= 1600 && w > best && httpPrefix.MatchString(strings.TrimPrefix(m[1], ",")) {
				src, best = strings.TrimPrefix(m[1], ","), w
			}
		}
	}
	if !httpPrefix.MatchString(src) {
		return ""
	}
	return src
}
