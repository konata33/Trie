package extract

import (
	"cmp"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/netip"
	"net/url"
	"path"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"trie/internal/locales"
	"trie/internal/web"

	readeck "codeberg.org/readeck/go-readability/v2"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Extraction: a fetched page (or a feed's body) read into the reader's cleaned HTML.

// Extracted is the result of reading a page or a feed's body.
type Extracted struct {
	Status     string   `json:"status"` // ready, summary, restricted or unavailable
	HTML       string   `json:"html"`
	TextLength int      `json:"textLength"`
	Links      []string `json:"links"`
	Images     []string `json:"images"`
	FeedURLs   []string `json:"feedURLs"`
	Message    *string  `json:"message"`
	Work       *Work    `json:"work,omitempty"`
	// The picture a page names for itself (og:image), also when it gives no body: a gallery's post that draws its page
	// with scripts still has it.
	Lead string `json:"lead,omitempty"`
	// Byline is the article's author as the page declares it (pageByline); "" when it names none.
	Byline string `json:"byline,omitempty"`
}

const (
	maxBytes      = 2_000_000
	maxElements   = 20_000
	embeddedBytes = 512 * 1024
)

var (
	trustedImage  = regexp.MustCompile(`^data:image/(?:png|jpeg|gif|webp|avif|svg\+xml);base64,[A-Za-z0-9+/]+={0,2}$`)
	embedded      = regexp.MustCompile(`(?is)^data:image/(png|jpeg|gif|webp|avif|svg\+xml)(?:;charset=[\w-]+)?(;base64)?,(.*)$`)
	srcsetSplit   = regexp.MustCompile(`,` + jsSpaces.String())
	srcsetPart    = regexp.MustCompile(`^([^\t\n\v\f\r \x{a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}\x{feff}]+)` + jsSpaces.String() + `(\d+)w$`)
	reservedHosts = regexp.MustCompile(`\.(?:localhost|local|internal|invalid|test)$`)
)

func ptr[T any](v T) *T { return &v }

// pictureSources are the attributes a picture's address is looked for in, its srcsets first, in order. A picture
// marked lazy (a class with "lazy", as Readability's _fixLazyImages takes it) keeps its address in data-* and a
// placeholder in src (Design Week's no_thumb.png). One with no address in src (none, or an empty inline picture) may keep
// it in data-load-src (Pangram Pangram's).
func pictureSources(class string) (sets, keys []string) {
	if strings.Contains(strings.ToLower(class), "lazy") {
		return []string{"data-srcset", "srcset"}, []string{"data-src", "data-load-src", "data-original", "src"}
	}
	return []string{"srcset", "data-srcset"}, []string{"src", "data-src", "data-load-src", "data-original"}
}

// sourceKind is a kind of picture a <picture>'s source may offer the reader: one it decodes.
var sourceKind = regexp.MustCompile(`(?i)^image/(?:png|jpeg|gif|webp|avif|svg\+xml)$`)

// withSourceSets gives the img of each <picture> the candidates of the picture's sources before its own srcset's (a WebP
// at full size beside a small JPEG fallback), for the srcset choice to weigh before the sanitizer drops the sources. A
// source for some screens alone (media) or of a kind the reader cannot decode is left out.
func withSourceSets(doc *html.Node) {
	for _, img := range queryAll(doc, "picture > img") {
		sets, _ := pictureSources(attr(img, "class"))
		var candidates []string
		for _, s := range elementsOf(img.Parent) {
			kind := web.JSTrim(attr(s, "type"))
			if set := cmpOr(attr(s, sets[0]), attr(s, sets[1])); htmlElement(s, "source") && set != "" && !hasAttr(s, "media") && (kind == "" || sourceKind.MatchString(kind)) {
				candidates = append(candidates, set)
			}
		}
		if len(candidates) > 0 {
			if own := cmpOr(attr(img, sets[0]), attr(img, sets[1])); own != "" {
				candidates = append(candidates, own)
			}
			setAttr(img, sets[0], strings.Join(candidates, ", "))
		}
	}
}

func empty(message string) Extracted {
	return Extracted{Status: "unavailable", HTML: "", Links: []string{}, Images: []string{}, FeedURLs: []string{}, Message: &message}
}

const unreadable = "未能提取可读正文"

// specialRanges are ipaddr.js's: an address in none of them is unicast.
var specialRanges = func() []netip.Prefix {
	var out []netip.Prefix
	for _, p := range strings.Fields(`0.0.0.0/8 255.255.255.255/32 224.0.0.0/4 169.254.0.0/16 127.0.0.0/8 100.64.0.0/10 10.0.0.0/8 172.16.0.0/12 192.168.0.0/16
		192.0.0.0/24 192.0.2.0/24 192.88.99.0/24 198.18.0.0/15 198.51.100.0/24 203.0.113.0/24 240.0.0.0/4 192.175.48.0/24 192.31.196.0/24 192.52.193.0/24
		::/128 fe80::/10 ff00::/8 ::1/128 fc00::/7 fec0::/10 100::/64 ::ffff:0:0:0/96 64:ff9b::/96 64:ff9b:1::/48 2002::/16 2001::/32 2001:2::/48
		2001:3::/32 2001:4:112::/48 2620:4f:8000::/48 2001:10::/28 2001:20::/28 2001:30::/28 5f00::/16 2001::/23 2001:db8::/32 3fff::/20`) {
		out = append(out, netip.MustParsePrefix(p))
	}
	return out
}()

// publicURL is an http(s) address without credentials on a public host, resolved against
// base ("" for none), or "". It validates addresses, not DNS.
func publicURL(value, base string) string {
	trimmed := web.JSTrim(value)
	if trimmed == "" || web.JSLen(value) > 8192 || strings.IndexFunc(trimmed, func(r rune) bool { return r <= 0x20 || r == 0x7f }) >= 0 {
		return ""
	}
	var u *web.URL
	var err error
	if base == "" {
		u, err = web.ParseURL(value, nil)
	} else {
		u, err = web.ResolveURL(value, base)
	}
	if err != nil || u.Scheme != "http" && u.Scheme != "https" || u.Username != "" || u.Password != "" {
		return ""
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	host = strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")
	if ip, err := netip.ParseAddr(host); err == nil {
		ip = ip.Unmap()
		for _, r := range specialRanges {
			if r.Contains(ip) {
				return ""
			}
		}
	} else if !strings.Contains(host, ".") || host == "localhost" || reservedHosts.MatchString(host) {
		return ""
	}
	return u.Href()
}

// withoutHash is a URL's href with its fragment cleared (url.hash = ”): the fragment starts at the first # of a serialized URL.
func withoutHash(href string) string { h, _, _ := strings.Cut(href, "#"); return h }

// fromSrcset is the size a reader column needs: the smallest candidate at least 1600 wide, else the largest.
func fromSrcset(srcset, base string) string {
	type candidate struct {
		url   string
		width float64
	}
	var cs []candidate
	for _, part := range srcsetSplit.Split(srcset, -1) {
		m := srcsetPart.FindStringSubmatch(web.JSTrim(part))
		if m == nil {
			continue
		}
		w, _ := strconv.ParseFloat(m[2], 64)
		if u := publicURL(m[1], base); u != "" {
			cs = append(cs, candidate{u, w})
		}
	}
	sort.SliceStable(cs, func(i, j int) bool { return cs[i].width < cs[j].width })
	for _, c := range cs {
		if c.width >= 1600 {
			return c.url
		}
	}
	if len(cs) > 0 {
		return cs[len(cs)-1].url
	}
	return ""
}

// nodeBase64 is Buffer.from(s, 'base64'): both alphabets, other characters skipped, stopping at the first '='.
func nodeBase64(s string) []byte {
	var out []byte
	bits, n := 0, 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		var v int
		switch {
		case c >= 'A' && c <= 'Z':
			v = int(c - 'A')
		case c >= 'a' && c <= 'z':
			v = int(c-'a') + 26
		case c >= '0' && c <= '9':
			v = int(c-'0') + 52
		case c == '+' || c == '-':
			v = 62
		case c == '/' || c == '_':
			v = 63
		case c == '=':
			return out
		default:
			continue
		}
		bits, n = bits<<6|v, n+6
		if n >= 8 {
			n -= 8
			out = append(out, byte(bits>>n))
			bits &= 1<<n - 1
		}
	}
	return out
}

// nodeUTF8 is Buffer.toString('utf8'): each byte that is not part of a character becomes U+FFFD.
func nodeUTF8(b []byte) string {
	if utf8.Valid(b) {
		return string(b)
	}
	var s strings.Builder
	for len(b) > 0 {
		r, size := utf8.DecodeRune(b)
		s.WriteRune(r)
		b = b[size:]
	}
	return s.String()
}

// embeddedImage is a picture the page carries inside itself as a data: URL, kept only once vetted: SVG through the same
// sanitizer as a downloaded one, any other picture only if its bytes are what its label says, whole as a downloaded
// one must be (Intact). "" when not kept.
func embeddedImage(value string) string {
	m := embedded.FindStringSubmatch(web.JSTrim(value))
	if m == nil || web.JSLen(m[3]) > embeddedBytes*2 {
		return ""
	}
	var body []byte
	if m[2] != "" {
		body = nodeBase64(strings.Join(strings.FieldsFunc(m[3], web.JSSpace), ""))
	} else {
		decoded, err := url.PathUnescape(m[3])
		if err != nil || !utf8.ValidString(decoded) {
			return ""
		}
		body = []byte(decoded)
	}
	if len(body) == 0 || len(body) > embeddedBytes {
		return ""
	}
	kind := strings.ToLower(m[1])
	if kind == "svg+xml" {
		if svg := SanitizeSVG(nodeUTF8(body)); svg != "" {
			return "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString([]byte(svg))
		}
		return ""
	}
	if ImageType(body) == "image/"+kind && Intact(body, "image/"+kind) {
		return "data:image/" + kind + ";base64," + base64.StdEncoding.EncodeToString(body)
	}
	return ""
}

// sanitizer is the extracted HTML's sanitizer: before caching (imageData nil) pictures keep their addresses; once cached
// every picture is a data: URL from imageData or has no source.
func sanitizer(base string, imageData map[string]string) *policy {
	schemes, imgSchemes := []string{"http", "https"}, []string{"http", "https", "data"}
	if imageData != nil {
		schemes, imgSchemes = []string{"http", "https", "data"}, []string{"data"}
	}
	return &policy{
		tags: readerTags,
		attributes: map[string][]string{"*": {"id"}, "a": {"href", "title"}, "img": {"src", "alt", "title", "width", "height", filmKey, figureKey}, "code": {"class"}, "pre": {"class"},
			"th": {"colspan", "rowspan", "scope"}, "td": {"colspan", "rowspan"}, "ol": {"start"}},
		classes:      map[string][]string{"code": nil, "pre": nil},
		classPattern: map[string]*regexp.Regexp{"code": languageClass, "pre": languageClass},
		schemes:      schemes, imgSchemes: imgSchemes,
		nonText: set("script style textarea option svg math iframe object embed template noscript form"),
		transform: map[string]func(attrs) (string, attrs, *string){
			// A link and a picture keep their anchor (a footnote's <a id>, a diagram's <img id>) as any element does.
			"a": func(a attrs) (string, attrs, *string) {
				href := a.get("href")
				if !strings.HasPrefix(href, "#") {
					href = publicURL(href, base)
				}
				out := anchorOf(a)
				if href != "" {
					out = append(out, html.Attribute{Key: "href", Val: href})
				}
				if t := a.get("title"); t != "" {
					out = append(out, html.Attribute{Key: "title", Val: t})
				}
				return "a", out, nil
			},
			"img": func(a attrs) (string, attrs, *string) {
				// A 1x1 picture is a view counter (Medium's feeds end with one), not part of the article.
				if imageData == nil && a.get("width") == "1" && a.get("height") == "1" {
					return "span", nil, ptr("")
				}
				src := embeddedImage(a.get("src"))
				if src == "" {
					sets, keys := pictureSources(a.get("class"))
					source := fromSrcset(cmpOr(a.get(sets[0]), a.get(sets[1])), base)
					for _, key := range keys {
						if source == "" {
							source = publicURL(a.get(key), base)
						}
					}
					if imageData == nil {
						src = source
					} else if data, ok := imageData[source]; ok && source != "" && trustedImage.MatchString(data) {
						src = data
					}
				}
				// A film without a poster keeps its place: the reader shows its first frame there.
				film, src := filmAttr(a, base, src)
				if src == "" && imageData == nil && film == nil {
					return "span", anchorOf(a), ptr(a.get("alt"))
				}
				// An image that could not be saved stays in place without a source; the reader shows it as failed there.
				out := append(append(anchorOf(a), film...), figureAttr(a, base)...)
				if src != "" {
					out = append(out, html.Attribute{Key: "src", Val: src})
				}
				for _, key := range []string{"alt", "title"} {
					if v := a.get(key); v != "" {
						out = append(out, html.Attribute{Key: key, Val: v})
					}
				}
				for _, key := range []string{"width", "height"} {
					if v := a.get(key); dimension.MatchString(v) {
						out = append(out, html.Attribute{Key: key, Val: v})
					}
				}
				return "img", out, nil
			},
		},
	}
}

// anchorOf is an element's id as the sanitizer passes it on, nil for none.
func anchorOf(a attrs) attrs {
	if id := a.get("id"); id != "" {
		return attrs{{Key: "id", Val: id}}
	}
	return nil
}

func cmpOr(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

// field is v's value under key, for an object (parseJS); nil otherwise.
func field(v any, key string) any {
	if o, ok := v.(*jsObject); ok {
		return o.get(key)
	}
	return nil
}

// truthyJS is JavaScript truthiness for a parseJS value: null, false, "" and 0 are false.
// (Real Excalidraw scenes mark every element "isDeleted": false; reading false as true drew no whiteboard.)
func truthyJS(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case string:
		return x != ""
	case json.Number:
		f, _ := x.Float64()
		return f != 0
	}
	return true
}

func domFor(page string) *html.Node {
	if page == "" || len(page) > maxBytes {
		return nil
	}
	doc := parseDocument(page)
	if doc == nil || len(elements(doc, nil)) > maxElements {
		return nil
	}
	return doc
}

// topLevelPrefix tells whether a script's code before its placement calls is only complete top-level statements:
// no open bracket, string or comment, and ending in a semicolon. Template literals and regex are refused.
func topLevelPrefix(source []uint16) bool {
	var stack []uint16
	var quote uint16
	comment := ""
	for i := 0; i < len(source); i++ {
		c := source[i]
		var next uint16
		if i+1 < len(source) {
			next = source[i+1]
		}
		switch {
		case comment == "//":
			if c == '\n' || c == '\r' {
				comment = ""
			}
			continue
		case comment == "/*":
			if c == '*' && next == '/' {
				comment = ""
				i++
			}
			continue
		case quote != 0:
			if c == '\\' {
				i++
			} else if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '"', '\'':
			quote = c
			continue
		case '`':
			return false
		case '/':
			if next == '/' || next == '*' {
				comment = string(rune(c)) + string(rune(next))
				i++
				continue
			}
			return false
		case '(', '{', '[':
			stack = append(stack, c)
		case ')', '}', ']':
			want := map[uint16]uint16{')': '(', '}': '{', ']': '['}[c]
			if len(stack) == 0 || stack[len(stack)-1] != want {
				return false
			}
			stack = stack[:len(stack)-1]
		}
	}
	rest := web.JSTrim(web.FromUnits(source))
	return quote == 0 && comment == "" && len(stack) == 0 && (rest == "" || strings.HasSuffix(rest, ";"))
}

var (
	placement     = `\$(RS|RC)\(` + sp + `*(["'])([SPB]:[A-Za-z0-9_-]{1,64})["']` + sp + `*,` + sp + `*(["'])([SPB]:[A-Za-z0-9_-]{1,64})["']` + sp + `*\)`
	placementCall = regexp.MustCompile(placement)
	placementTail = regexp.MustCompile(`(?:` + placement + sp + `*;?` + sp + `*)+$`)
)

// resolveReactSegments moves React's streamed segments into the places their direct $RS/$RC calls name. Runtime
// helpers, RSC and JavaScript strings are never evaluated.
func resolveReactSegments(doc *html.Node) {
	ids := map[string][]*html.Node{}
	for _, n := range queryAll(doc, "[id]") {
		ids[attr(n, "id")] = append(ids[attr(n, "id")], n)
	}
	calls := 0
	for _, script := range queryAll(doc, "script") {
		if t, ok := getAttr(script, "type"); hasAttr(script, "src") && attr(script, "src") != "" || ok && t != "" && t != "text/javascript" && t != "application/javascript" && t != "module" {
			continue
		}
		source := textContent(script)
		loc := lastTail(source)
		if loc < 0 || !topLevelPrefix(web.Units(source[:loc])) {
			continue
		}
		placements := placementCall.FindAllStringSubmatch(source[loc:], -1)
		if calls+len(placements) > 100 {
			break
		}
		calls += len(placements)
		for _, p := range placements {
			op, first, second := p[1], p[3], p[5]
			sourceID, targetID := second, first
			if op == "RS" {
				sourceID, targetID = first, second
			}
			want := "B:"
			if op == "RS" {
				want = "P:"
			}
			if !strings.HasPrefix(sourceID, "S:") || !strings.HasPrefix(targetID, want) || len(ids[sourceID]) != 1 || len(ids[targetID]) != 1 {
				continue
			}
			segment, target := ids[sourceID][0], ids[targetID][0]
			if !contains(doc, segment) || !contains(doc, target) || !htmlElement(segment, "div") || !hasAttr(segment, "hidden") || !htmlElement(target, "template") || contains(segment, target) {
				continue
			}
			// A completed boundary's content takes the place of its fallback, as $RC does: what follows the template up to the
			// boundary's <!--/$--> (a "Loading..." box) goes. Without the closing comment the fallback stays.
			if op == "RC" {
				for _, n := range fallback(target) {
					remove(n)
				}
			}
			replaceWith(target, children(segment)...)
			remove(segment)
		}
	}
}

// HasStandIn reports whether a body kept a streamed box's stand-in as words: a paragraph that only says it is loading
// ("CodeBlock Loading..."), as pages read before boundaries dropped their fallbacks did.
func HasStandIn(page string) bool { return loadingStandIn.MatchString(page) }

var loadingStandIn = regexp.MustCompile(`<p>[A-Za-z ]{0,24}Loading(?:\.\.\.|…)</p>`)

// fallback is what a Suspense boundary shows until its content comes: the siblings after its template up to the
// boundary's closing <!--/$--> comment, nested boundaries (<!--$-->, <!--$?-->, <!--$!-->) included; none when the
// comment is not there.
func fallback(template *html.Node) []*html.Node {
	var nodes []*html.Node
	depth := 0
	for n := template.NextSibling; n != nil; n = n.NextSibling {
		if n.Type == html.CommentNode {
			switch n.Data {
			case "$", "$?", "$!":
				depth++
			case "/$":
				if depth == 0 {
					return nodes
				}
				depth--
			}
		}
		nodes = append(nodes, n)
	}
	return nil
}

// headingsFromLooseLines gives back the headings a feed lost its tags for (Smashing Magazine's feed writes each h2 as
// bare text between the paragraphs): a lone line of text standing between blocks, short, and not ending as a sentence
// does. It becomes a heading a level above the body's own (h2 under h3s), at most h2.
func headingsFromLooseLines(root *html.Node) {
	loose, level := looseLines(root)
	tag := string([]byte{'h', byte('0' + max(2, level-1))})
	for _, c := range loose {
		h := &html.Node{Type: html.ElementNode, Data: tag}
		c.Parent.InsertBefore(h, c)
		c.Parent.RemoveChild(c)
		h.AppendChild(&html.Node{Type: html.TextNode, Data: web.JSTrim(c.Data)})
	}
}

// HasLooseLines reports whether a body has lines headingsFromLooseLines would make headings of: a feed's body kept
// before they were.
func HasLooseLines(page string) bool {
	doc := domFor(page)
	if doc == nil {
		return false
	}
	loose, _ := looseLines(body(doc))
	return len(loose) > 0
}

// looseLines are root's lone lines of text between blocks, and the highest level of its own headings (3 without).
func looseLines(root *html.Node) (loose []*html.Node, level int) {
	level = 3
	for c := root.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode && len(c.Data) == 2 && c.Data[0] == 'h' && c.Data[1] >= '1' && c.Data[1] <= '6' {
			level = min(level, int(c.Data[1]-'0'))
		}
		if c.Type != html.TextNode {
			continue
		}
		line := web.JSTrim(c.Data)
		if line == "" || strings.Contains(line, "\n") || web.JSLen(line) > 100 || lineEnd.MatchString(line) ||
			!isElement(nearElement(c, -1), looseBlocks...) || !isElement(nearElement(c, 1), looseBlocks...) {
			continue
		}
		loose = append(loose, c)
	}
	return loose, level
}

var (
	lineEnd     = regexp.MustCompile(`[.,;:!?。，；：！？、…）)」』"”]$`)
	looseBlocks = []string{"p", "ul", "ol", "pre", "figure", "blockquote", "table", "div", "hr", "h1", "h2", "h3", "h4", "h5", "h6"}
)

// nearElement is the element before (dir -1) or after (dir 1) n among its siblings, past whitespace; nil past text.
func nearElement(n *html.Node, dir int) *html.Node {
	for s := sibling(n, dir); s != nil; s = sibling(s, dir) {
		switch {
		case s.Type == html.ElementNode:
			return s
		case s.Type == html.TextNode && web.JSTrim(s.Data) != "":
			return nil
		}
	}
	return nil
}

func sibling(n *html.Node, dir int) *html.Node {
	if dir < 0 {
		return n.PrevSibling
	}
	return n.NextSibling
}

// labelCodeLanguages takes a code block's language from the label its site's code box shows above it ("TSX" over a
// pre, innei.in's boxes; a figure's caption, "Plain text" or "HTML, XML", over its code): a lone line just before the
// pre, or before the box holding only it, whose words (the first of a list) are one of Shiki's language names. The label
// goes and the code takes the language; a pre that names its own keeps it, and keeps a label that is a line of the page
// rather than the caption of the code's figure.
func labelCodeLanguages(doc *html.Node) {
	for _, pre := range queryAll(doc, "pre") {
		code := pre
		if c := query(pre, "code"); c != nil {
			code = c
		}
		// A pre that names its own language keeps it; a label over it naming a language still goes.
		named := languageClass.MatchString(firstLanguage(attr(pre, "class"))) || languageClass.MatchString(firstLanguage(attr(code, "class")))
		// The box: the pre, or a wrapper whose only element is the box below it, at most two levels up.
		box := pre
		for range 2 {
			if label := previousElement(box); label != nil {
				words := strings.ToLower(web.JSTrim(labelWords(label)))
				// "HTML, XML": a list of names, each one a language's, the first the code's.
				names := strings.Split(words, ",")
				for i := range names {
					names[i] = strings.TrimSpace(names[i])
				}
				words = names[0]
				languages := !slices.ContainsFunc(names, func(n string) bool { return !shikiLanguages[n] && !plainLabels[n] })
				// Over a pre that names its own language, only a caption is the box's label, not a line of the author's.
				if len(words) <= 20 && languages && query(label, "pre, img, a") == nil && (!named || htmlElement(label, "figcaption")) {
					if shikiLanguages[words] && !named {
						setAttr(code, "class", web.JSTrim(attr(code, "class")+" language-"+words))
					}
					remove(label)
					break
				}
			}
			if box.Parent == nil || !htmlElement(box.Parent, "div") || len(elementsOf(box.Parent)) != 1 {
				break
			}
			box = box.Parent
		}
	}
}

// plainLabels name code without a language (Shiki shows it as plain text): the label goes, the code stays plain.
var plainLabels = map[string]bool{"text": true, "plaintext": true, "plain": true, "txt": true, "plain text": true}

// labelWords is the words a code box's label shows, without its buttons (复制, Copy).
func labelWords(n *html.Node) string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			switch {
			case c.Type == html.TextNode:
				b.WriteString(c.Data)
			case c.Type == html.ElementNode && c.Data != "button":
				walk(c)
			}
		}
	}
	walk(n)
	return b.String()
}

// firstLanguage is the first language-* class of classes, or "".
func firstLanguage(classes string) string {
	for _, c := range strings.Fields(classes) {
		if strings.HasPrefix(c, "language-") {
			return c
		}
	}
	return ""
}

// elementsOf is n's element children.
func elementsOf(n *html.Node) []*html.Node {
	var out []*html.Node
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode {
			out = append(out, c)
		}
	}
	return out
}

// lastTail is where the run of placement calls ending the script starts, or -1. RE2 has no back-references, so the
// pattern takes either quote and each call of a run is checked to pair its own; a run holding one that does not starts
// again after it, as a back-referencing pattern's leftmost match would.
func lastTail(source string) int {
	for offset := 0; ; {
		loc := placementTail.FindStringIndex(source[offset:])
		if loc == nil {
			return -1
		}
		start, bad := offset+loc[0], -1
		for _, m := range placementCall.FindAllStringIndex(source[start:], -1) {
			if !quotesPair(source[start+m[0] : start+m[1]]) {
				bad = start + m[1]
			}
		}
		if bad < 0 {
			return start
		}
		offset = bad
	}
}

func quotesPair(call string) bool {
	var q []byte
	for i := 0; i < len(call); i++ {
		if call[i] == '"' || call[i] == '\'' {
			q = append(q, call[i])
		}
	}
	return len(q) == 4 && q[0] == q[1] && q[2] == q[3]
}

var (
	hiddenStyle  = regexp.MustCompile(`(?i)display` + sp + `*:` + sp + `*none|visibility` + sp + `*:` + sp + `*hidden|content-visibility` + sp + `*:` + sp + `*hidden`)
	hiddenMarker = regexp.MustCompile(`(?i)^(?:comments?(?:-(?:list|section|container|area))?|share-buttons|related(?:[-_](?:posts?|articles?|stories|content|links))?|(?:next|more|recent|similar|other|push|popular|latest)[-_]?(?:posts?|articles?|stories|reads)|read[-_]?next|reactions?|webmentions?|bluesky-likes|likes)$`)
	// tooltipMarker is the class of what a page shows under the pointer (a tooltip's content).
	tooltipMarker = regexp.MustCompile(`(?i)^tooltip-(?:content|wrapper|text|inner)$`)
	// narrowOnly is a class a page shows on narrow screens alone, beside its own copy for wide ones (Bootstrap's
	// d-md-none and visible-xs, Tailwind's md:hidden, Foundation's show-for-small-only, mobile-only).
	narrowOnly     = regexp.MustCompile(`(?i)^(?:(?:mobile|phone)[-_]?only|only[-_]?(?:mobile|phone)|(?:show|visible)[-_](?:on[-_])?(?:mobile|phone|xs)|(?:hide|hidden)[-_](?:on[-_])?desktop|is-hidden-desktop|d-(?:sm|md|lg)-none|visible-xs|show-for-small-only|(?:sm|md|lg):hidden)$`)
	hiddenSelector = `script, template, noscript, iframe, object, embed, svg, math, nav, header, footer, aside, [hidden], [inert], [aria-hidden="true"], [role="navigation"], [role="banner"], [role="contentinfo"], ` +
		`[role="slider"], [role="timer"], [role="progressbar"]` // a media player's controls
	styledSelector = `article, main, section, div, p, span, figure, img, form, dialog`
)

// className is Element.className as a string; an SVG element's is an SVGAnimatedString.
func className(n *html.Node) string {
	if n.Namespace == "svg" {
		return "[object SVGAnimatedString]"
	}
	return attr(n, "class")
}

// narrow reports whether n's classes mark it shown on narrow screens alone: one of them says so (narrowOnly), or "only"
// and "mobile" stand among them without "desktop" (Nielsen Norman Group's "only mobile"). A heading so marked is not:
// it names a section the page folds on a phone, at times its only name; a copy of the wide screens' heading goes later
// as a repeated heading.
func narrow(n *html.Node) bool {
	if headingTag.MatchString(n.Data) {
		return false
	}
	words := jsSpaces.Split(strings.ToLower(className(n)), -1)
	return slices.ContainsFunc(words, narrowOnly.MatchString) ||
		slices.Contains(words, "only") && slices.Contains(words, "mobile") && !slices.Contains(words, "desktop")
}

// removeHidden drops what is not shown: hydration payloads, previews, page chrome, and what inline or author CSS hides.
func removeHidden(doc *html.Node) {
	for _, n := range queryAll(doc, hiddenSelector) {
		// A figure's or a quote's own header and footer (a figure's title, a quote's attribution) are the article's.
		if (n.Data == "header" || n.Data == "footer") && n.Parent != nil && closest(n.Parent, "figure, blockquote, details, table") != nil {
			continue
		}
		remove(n)
	}
	for _, n := range queryAll(doc, "*") {
		marker := attr(n, "id") + " " + className(n)
		// Inside code a class names a part of the code (Prism's "token comment"), not of the page.
		named := closest(n, "pre, code") == nil && slices.ContainsFunc(jsSpaces.Split(marker, -1), hiddenMarker.MatchString)
		if hiddenStyle.MatchString(attr(n, "style")) || named || narrow(n) {
			remove(n)
		}
	}
	// A tooltip inside a link (Type Today's legal note on a name) is not the link's words; read as them, it makes a
	// paragraph a run of links that Readability drops. One beside a word (a glossary's) is kept.
	for _, n := range queryAll(doc, "a *") {
		if contains(doc, n) && (attr(n, "role") == "tooltip" || slices.ContainsFunc(jsSpaces.Split(className(n), -1), tooltipMarker.MatchString)) {
			remove(n)
		}
	}
	// Author CSS can hide content without inline styles; inspect it before discarding it.
	styles := newCascade(doc)
	for _, n := range queryAll(doc, styledSelector) {
		if !contains(doc, n) || rulesOff["hidden-css"] {
			continue
		}
		if styles.display(n) == "none" || styles.visibility(n) == "hidden" {
			remove(n)
		}
	}
	for _, n := range queryAll(doc, "style, link") {
		remove(n)
	}
	// A heading of the page's reactions or comments left with nothing under it once they went; a section of other
	// posts to read next, nothing under its heading but links.
	for _, h := range queryAll(doc, "h2, h3, h4") {
		words := collapse(textContent(h))
		related := relatedHeading.MatchString(words)
		if !related && !furnitureHeading.MatchString(words) {
			continue
		}
		var under []*html.Node
		empty, links := true, true
		for s := nearElement(h, 1); s != nil && !headingTag.MatchString(s.Data); s = nearElement(s, 1) {
			under = append(under, s)
			if strings.TrimSpace(textContent(s)) != "" || query(s, "img, video") != nil {
				empty = false
			}
			if linkShare(s) < 0.8 {
				links = false
			}
		}
		switch {
		case empty:
			remove(h)
		case related && links && len(under) > 0:
			remove(h)
			for _, s := range under {
				remove(s)
			}
		}
	}
}

// relatedHeading is a heading of other posts to read.
var relatedHeading = regexp.MustCompile(`(?i)^(?:read next|read more|up next|more posts|related (?:posts|articles|reading)|you (?:may|might) also (?:like|enjoy)|keep reading|推荐阅读|相关阅读|相关文章|延伸阅读|往期回顾)$`)

// furnitureHeading is a heading of a page's reactions, likes, mentions or comments.
var furnitureHeading = regexp.MustCompile(`(?i)^(?:reactions?|webmentions?|mentions|likes|responses|comments?|discussion|评论|留言|讨论)$`)

var (
	paidType     = regexp.MustCompile(`(?:Article|BlogPosting|NewsArticle)$`)
	safeSelector = regexp.MustCompile(`^[.#a-zA-Z0-9_\t\n\v\f\r \x{a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}\x{feff},>+~*-]+$`)
)

// schemaRestricted reads JSON-LD for paid articles and paid regions, removing the regions it can locate; a region it
// cannot locate safely empties the body.
func schemaRestricted(doc *html.Node) (restricted, verifiedBoundary bool) {
	uncertain := false
	var paidSelectors []string
	for _, script := range queryAll(doc, `script[type="application/ld+json"]`) {
		root, err := parseJS(textContent(script))
		if err != nil {
			continue // malformed metadata is not an extraction source
		}
		type item struct {
			value   any
			hasPart bool
		}
		queue := []item{{root, false}}
		for i := 0; i < len(queue) && i < maxElements; i++ {
			it := queue[i]
			switch v := it.value.(type) {
			case []any:
				for _, x := range v {
					if len(queue) < maxElements {
						queue = append(queue, item{x, it.hasPart})
					}
				}
			case *jsObject:
				types := []any{v.get("@type")}
				if list, ok := v.get("@type").([]any); ok {
					types = list
				}
				paid := v.get("isAccessibleForFree") == false || v.get("isAccessibleForFree") == "false"
				if paid && slices.ContainsFunc(types, func(t any) bool { s, ok := t.(string); return ok && paidType.MatchString(s) }) {
					restricted = true
				}
				if paid && it.hasPart {
					restricted = true
					selector, ok := v.get("cssSelector").(string)
					if !ok || web.JSTrim(selector) == "" || web.JSLen(selector) > 512 || !safeSelector.MatchString(selector) || len(paidSelectors) >= 16 {
						uncertain = true
					} else {
						paidSelectors = append(paidSelectors, selector)
					}
				}
				for _, key := range v.entries() {
					switch x := v.get(key); x.(type) {
					case *jsObject, []any:
						if len(queue) < maxElements {
							queue = append(queue, item{x, it.hasPart || key == "hasPart"})
						}
					}
				}
			}
		}
	}
	matched := 0
	for _, selector := range paidSelectors {
		m := sel(selector)
		if m == nil {
			uncertain = true
			continue
		}
		regions := elements(doc, m.Match)
		if len(regions) > 0 {
			matched++
		}
		for _, n := range regions {
			if n == body(doc) || n == documentElement(doc) {
				clearChildren(n)
			} else {
				remove(n)
			}
		}
	}
	if b := body(doc); uncertain && b != nil {
		clearChildren(b)
	}
	return restricted, !uncertain && len(paidSelectors) > 0 && matched == len(paidSelectors)
}

func finish(page, base, status string, feeds []string, message *string, allowShort bool) Extracted {
	cleaned := sanitizer(base, nil).run(page)
	if feeds == nil {
		feeds = []string{}
	}
	if len(cleaned) > maxBytes {
		e := empty(locales.ReaderTextTooLarge())
		if status == "restricted" {
			e.Status = "restricted"
		}
		e.FeedURLs = feeds
		return e
	}
	fragment := parseInto(cleaned, "template")
	textLength := web.JSLen(collapse(textContent(fragment)))
	links := []string{}
	for _, a := range queryAll(fragment, "a[href]") {
		if href := attr(a, "href"); !strings.HasPrefix(href, "#") && !slices.Contains(links, href) {
			links = append(links, href)
		}
	}
	// Addresses still to fetch; an embedded picture is already here, and a film without a poster has none to fetch. All
	// count as the article's pictures.
	var pictures []string
	images := []string{}
	for _, img := range queryAll(fragment, "img[src], img["+filmKey+"]") {
		src := attr(img, "src")
		pictures = append(pictures, src)
		if src != "" && !strings.HasPrefix(src, "data:") && !slices.Contains(images, src) {
			images = append(images, src)
		}
	}
	imageArticle := len(pictures) > 0 && query(fragment, "figcaption, h1, h2") != nil && textLength >= 10
	proseLength := proseOf(fragment)
	short := !allowShort && (textLength < 120 || proseLength < 120) && !imageArticle && !rulesOff["short"]
	if status != "restricted" && (short || textLength == 0 && len(pictures) == 0) {
		e := empty(unreadable)
		e.FeedURLs = feeds
		return e
	}
	return Extracted{Status: status, HTML: cleaned, TextLength: textLength, Links: links, Images: images, FeedURLs: feeds, Message: message}
}

const (
	month = `(?:jan|feb|mar|apr|may|jun|jul|aug|sep|sept|oct|nov|dec)[a-z]*\.?`
	sp    = `[\t\n\v\f\r \x{a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}\x{feff}]`
	date  = `\b\d{1,2}(?:st|nd|rd|th)?` + sp + `+` + month + `,?` + sp + `+\d{4}\b|\b` + month + sp + `+\d{1,2}(?:st|nd|rd|th)?,?` + sp + `+\d{4}\b|` +
		`\b\d{4}[-/.]\d{1,2}[-/.]\d{1,2}\b|\d{4}` + sp + `*年` + sp + `*\d{1,2}` + sp + `*月(?:` + sp + `*\d{1,2}` + sp + `*日)?|\d{1,2}` + sp + `*月` + sp + `*\d{1,2}` + sp + `*日`
)

var (
	dateLine     = regexp.MustCompile(`(?i)` + date)
	hashTag      = regexp.MustCompile(`#[\p{L}\p{N}_-]+`)
	separators   = regexp.MustCompile(`[·•|/,–—-]`)
	squashStart  = regexp.MustCompile(`^["'“”‘’「」『』]+`)
	squashEnd    = regexp.MustCompile(`["'“”‘’「」『』.:：!！?？]+$`)
	magazineLbl  = regexp.MustCompile(`(?i)^(?:info|share|share this(?: article| post)?|tags?|categories|category|author` + sp + `.+)$`)
	tagsLabel    = regexp.MustCompile(`(?i)^(?:tags?|categories|category)$`)
	sentenceEnd  = regexp.MustCompile(`[.!?。！？]`)
	headingTag   = regexp.MustCompile(`^h[1-6]$`)
	tocHeading   = regexp.MustCompile(`(?i)^(?:table of contents|contents|on this page|toc|目录|本文目录)$`)
	titleDivider = regexp.MustCompile(sp + `+[|–—-]` + sp + `+`)
)

func squash(text string) string {
	s := web.FromUnits(web.EncodeUnits(web.JSLower([]rune(collapse(text)))))
	return squashEnd.ReplaceAllString(squashStart.ReplaceAllString(s, ""), "")
}

func isHeading(n *html.Node) bool {
	return n.Type == html.ElementNode && headingTag.MatchString(n.Data)
}

// withoutFurniture removes, in place, page furniture that is not the article: a table of contents whose every entry is
// only a link to a heading of the same page, and an interactive figure flattened into labels (a <figure> holding
// section headings and nothing the reader shows but words), which becomes one line leading to it on the original page.
// A figure under a heading of its own that shows a picture, a film, a table or code (a chart with its title) stays.
func withoutFurniture(root *html.Node, pageURL string) {
	page := ""
	if u, err := web.ParseURL(pageURL, nil); err == nil {
		page = withoutHash(u.Href())
	}
	inPage := func(href string, ok bool) bool {
		if !ok {
			return false
		}
		if strings.HasPrefix(href, "#") {
			return len(href) > 1
		}
		u, err := web.ResolveURL(href, page)
		if err != nil {
			return false
		}
		full := u.Href()
		bare, hash, _ := strings.Cut(full, "#")
		return hash != "" && bare == page
	}
	for _, list := range queryAll(root, "ul, ol") {
		if !contains(root, list) || parentElement(list) != nil && closest(parentElement(list), "ul, ol") != nil {
			continue
		}
		links := queryAll(list, "a")
		words := strings.Join(strings.FieldsFunc(textContent(list), web.JSSpace), "")
		var joined strings.Builder
		every := true
		for _, a := range links {
			joined.WriteString(strings.Join(strings.FieldsFunc(textContent(a), web.JSSpace), ""))
			if !inPage(getAttr(a, "href")) {
				every = false
			}
		}
		if len(links) < 3 || !every || words != joined.String() {
			continue
		}
		if h := previousElement(list); h != nil && isHeading(h) && tocHeading.MatchString(web.JSTrim(textContent(h))) {
			remove(h)
		}
		remove(list)
	}
	for _, figure := range queryAll(root, "figure") {
		// A widget's own pictures are its icons (picture leaves them out); a film is a picture with filmKey.
		if !contains(root, figure) || query(figure, "h1, h2, h3, h4, h5, h6") == nil || query(figure, "table, pre") != nil ||
			slices.ContainsFunc(queryAll(figure, "img"), picture) {
			continue
		}
		href := page
		if anchor := query(figure, "[id]"); anchor != nil {
			if id := attr(anchor, "id"); id != "" {
				href += "#" + id
			}
		}
		link := newElement("a", "href", href)
		link.AppendChild(textNode(InteractiveExample))
		line := newElement("p")
		line.AppendChild(link)
		replaceWith(figure, line)
	}
}

// demoLink is the words of a link to a piece's demo or its code, as a page puts them under its title.
var demoLink = regexp.MustCompile(`(?i)^(?:live |view )?(?:demo|code|source(?: code)?|github)$`)

// keepDemoLinks makes a line of links to a piece's demo and its code (Codrops' "Demo · Code" under its title) a
// paragraph, as Readability drops a block of links alone: one to three links whose words are all a demo's or code's,
// and no other words. One in a page's header, footer, navigation or sidebar is the site's own.
func keepDemoLinks(doc *html.Node) {
	for _, n := range queryAll(doc, "div, p, ul") {
		links := queryAll(n, "a[href]")
		if len(links) == 0 || len(links) > 3 || closest(n, "header, footer, nav, aside") != nil {
			continue
		}
		rest := collapse(textContent(n))
		for _, a := range links {
			words := collapse(textContent(a))
			if !demoLink.MatchString(words) {
				rest = "x"
				break
			}
			rest = strings.Replace(rest, words, "", 1)
		}
		if strings.Trim(rest, " ·•|/-") != "" {
			continue
		}
		line := newElement("p")
		for i, a := range links {
			if i > 0 {
				line.AppendChild(textNode(" · "))
			}
			link := newElement("a", "href", attr(a, "href"))
			link.AppendChild(textNode(collapse(textContent(a))))
			line.AppendChild(link)
		}
		replaceWith(n, line)
	}
}

// The rules below turn parts of an article that would be lost into what the reader keeps. They run once the paid
// part of a page is known and before what is hidden is taken out (removeHidden), and leave alone whatever is hidden
// (hiddenHere) or is page furniture (furniture).

// hiddenHere tells whether n or a box round it says it is not shown: hidden, inert, aria-hidden or an inline style that
// hides it.
func hiddenHere(n *html.Node) bool {
	for a := n; a != nil && a.Type == html.ElementNode; a = a.Parent {
		if hasAttr(a, "hidden") || hasAttr(a, "inert") || attr(a, "aria-hidden") == "true" || hiddenStyle.MatchString(attr(a, "style")) {
			return true
		}
	}
	return false
}

// furnitureWords are the words of an id or class that name page furniture rather than a part of an article.
var furnitureWords = set("sidebar widget toc contents related share sharing social newsletter subscribe signup promo " +
	"sponsor sponsored advert ad ads author bio comment comments menu breadcrumb breadcrumbs cta")

// furniture tells whether n's id or classes name it page furniture: one of their words does (split at spaces, - and _)
// and none says it is a note or a callout ("author-note" is the author's note).
func furniture(n *html.Node) bool {
	words := strings.FieldsFunc(strings.ToLower(attr(n, "id")+" "+className(n)), func(r rune) bool { return r == '-' || r == '_' || unicode.IsSpace(r) })
	return slices.ContainsFunc(words, func(w string) bool { return furnitureWords[w] }) && !slices.Contains(words, "note") && !slices.Contains(words, "callout")
}

// cloudflareEmails writes out the addresses Cloudflare hides in a page ("[email protected]" over the address, its first
// byte the key the others are XORed with, in data-cfemail): a link to it, or the words, as the page shows them to a
// reader once its script has run.
func cloudflareEmails(doc *html.Node) {
	// A link may keep the address after its #, its words being the page's own ("邮件联系"): the reader keeps no mailto:
	// links, so its words stay and the address follows them.
	for _, a := range queryAll(doc, `a[href*="/cdn-cgi/l/email-protection#"]`) {
		_, key, _ := strings.Cut(attr(a, "href"), "/cdn-cgi/l/email-protection#")
		if addr := cfDecode(key); addr != "" && a.Parent != nil && query(a, "[data-cfemail]") == nil {
			addressAfter(a, addr)
		}
	}
	for _, n := range queryAll(doc, "[data-cfemail]") {
		addr := cfDecode(attr(n, "data-cfemail"))
		if addr == "" || n.Parent == nil {
			continue
		}
		if a := closest(n, "a"); a != nil && strings.Contains(attr(a, "href"), "/cdn-cgi/l/email-protection") {
			setAttr(a, "href", "mailto:"+string(addr))
		}
		if n.Data == "a" {
			for n.FirstChild != nil {
				n.RemoveChild(n.FirstChild)
			}
			n.AppendChild(textNode(string(addr)))
			continue
		}
		replaceWith(n, textNode(string(addr)))
	}
}

// wordsOnlyLink is an address the reader keeps no link to: an e-mail address, a phone number, a browser's own page.
var wordsOnlyLink = regexp.MustCompile(`(?i)^(?:mailto:|tel:|(?:chrome|edge|brave|about):)`)

// addressLinks writes the address of each link the reader cannot keep after the link's words, as a reader of the page
// sees it on hover: "the experimental web platform features flag (chrome://flags#enable-…)", "write to me (a@b.c)".
func addressLinks(doc *html.Node) {
	for _, a := range queryAll(doc, "a[href]") {
		href := strings.TrimSpace(attr(a, "href"))
		if a.Parent == nil || !wordsOnlyLink.MatchString(href) || strings.EqualFold(href, "about:blank") {
			continue
		}
		addr := href
		if scheme, rest, _ := strings.Cut(href, ":"); strings.EqualFold(scheme, "mailto") || strings.EqualFold(scheme, "tel") {
			addr, _, _ = strings.Cut(rest, "?")
			if u, err := url.PathUnescape(addr); err == nil {
				addr = u
			}
		}
		if addr = strings.TrimSpace(addr); addr != "" {
			addressAfter(a, addr)
		}
	}
}

// addressAfter puts link a's words in its place, addr after them in brackets, unless the line already shows addr
// ("邮件联系（[email protected]）" needs it once).
func addressAfter(a *html.Node, addr string) {
	after := " (" + addr + ")"
	if eastAsian.MatchString(textContent(a)) {
		after = "（" + addr + "）"
	}
	block := closest(a, "p, li, td, dd, blockquote, figcaption, h1, h2, h3, h4, h5, h6")
	if block == nil {
		block = a.Parent
	}
	if strings.Contains(textContent(block), addr) || slices.ContainsFunc(queryAll(block, "[data-cfemail]"), func(n *html.Node) bool {
		return cfDecode(attr(n, "data-cfemail")) == addr
	}) {
		after = ""
	}
	for a.FirstChild != nil {
		c := a.FirstChild
		a.RemoveChild(c)
		a.Parent.InsertBefore(c, a)
	}
	if after != "" {
		replaceWith(a, textNode(after))
	} else {
		remove(a)
	}
}

// cfDecode is the address Cloudflare hides as hex, its first byte the key the others are XORed with; "" when it is no
// address.
func cfDecode(key string) string {
	b, err := hex.DecodeString(key)
	if err != nil || len(b) < 2 {
		return ""
	}
	addr := make([]byte, len(b)-1)
	for i, c := range b[1:] {
		addr[i] = c ^ b[0]
	}
	if !strings.Contains(string(addr), "@") || !utf8.Valid(addr) {
		return ""
	}
	return string(addr)
}

// codeEditors makes the code in a page's code editor a code block: an editor drawn as a textarea typed over its own
// highlighted copy (react-simple-code-editor, Josh Comeau's playgrounds) would lose both, the copy hidden from readers
// (aria-hidden) and the textarea a form field. The textarea's text is the code, kept with the copy's language; the copy
// goes, and the label round the editor when its words are only the field's name for screen readers ("Code editor:").
// The copy must be the textarea's one aria-hidden pre beside it.
func codeEditors(doc *html.Node) {
	for _, ta := range queryAll(doc, "textarea") {
		code := textContent(ta)
		if ta.Parent == nil || strings.TrimSpace(code) == "" || hiddenHere(ta) {
			continue
		}
		var copies []*html.Node
		for c := ta.Parent.FirstChild; c != nil; c = c.NextSibling {
			if c.Type == html.ElementNode && c.Data == "pre" && attr(c, "aria-hidden") == "true" {
				copies = append(copies, c)
			}
		}
		if len(copies) != 1 {
			continue
		}
		copy := copies[0]
		block, c := newElement("pre"), newElement("code")
		lang := firstLanguage(className(copy))
		if inner := query(copy, "code"); lang == "" && inner != nil {
			lang = firstLanguage(className(inner))
		}
		if lang != "" {
			setAttr(c, "class", lang)
		}
		c.AppendChild(textNode(code))
		block.AppendChild(c)
		if l := closest(ta, "label"); l != nil {
			other := 0
			for x := l.FirstChild; x != nil; x = x.NextSibling {
				if !contains(x, ta) {
					other += len([]rune(collapse(textContent(x))))
				}
			}
			if other <= 40 {
				replaceWith(l, block)
				continue
			}
		}
		replaceWith(copy, block)
		remove(ta)
	}
}

// articleAsides makes an aside of an article a note, a blockquote the reader shows as one: its author's remark (Sara
// Soueidan's and Josh Comeau's notes), which would otherwise go with the page chrome's asides. One is the article's when
// it says it is a note (role="note"), or when it stands in the article's body (among its paragraphs) and is words of
// thirty characters or more rather than links; neither when it is hidden or named as furniture.
func articleAsides(doc *html.Node) {
	for _, a := range queryAll(doc, "aside") {
		if a.Parent == nil || hiddenHere(a) || furniture(a) || closest(a.Parent, "nav, header, footer, aside, form") != nil ||
			strings.TrimSpace(textContent(a)) == "" {
			continue
		}
		if attr(a, "role") != "note" && (len([]rune(collapse(textContent(a)))) < 30 || linkShare(a) > 0.5 || !inBody(a)) {
			continue
		}
		note, mark := newElement("blockquote"), newElement("p")
		if id := attr(a, "id"); id != "" {
			setAttr(note, "id", id)
		}
		mark.AppendChild(textNode("[!NOTE]"))
		note.AppendChild(mark)
		for c := a.FirstChild; c != nil; {
			next := c.NextSibling
			a.RemoveChild(c)
			note.AppendChild(c)
			c = next
		}
		replaceWith(a, note)
	}
}

// inBody tells whether n stands among an article's paragraphs: its parent holds two of forty characters or more.
func inBody(n *html.Node) bool {
	paragraphs := 0
	for c := n.Parent.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode && c.Data == "p" && len([]rune(collapse(textContent(c)))) >= 40 {
			paragraphs++
		}
	}
	return paragraphs >= 2
}

// loneParagraphs puts a paragraph that a bare div holds alone (the slides of Maggie Appleton's scrollytelling) in the
// div's place: Readability takes a div whose words are over a fifth links for a box of links and drops it, a paragraph
// with two links among them, where it keeps a paragraph whatever its links. A div is bare with no attributes but an id
// and data-*; the paragraph must be prose, 25 characters or more and mostly its own words; the div's id goes with it.
func loneParagraphs(doc *html.Node) {
	for _, d := range queryAll(doc, "div") {
		if d.Parent == nil || hiddenHere(d) || slices.ContainsFunc(d.Attr, func(a html.Attribute) bool { return a.Key != "id" && !strings.HasPrefix(a.Key, "data-") }) {
			continue
		}
		var only *html.Node
		n := 0
		for c := d.FirstChild; c != nil; c = c.NextSibling {
			switch {
			case c.Type == html.ElementNode:
				n, only = n+1, c
			case c.Type == html.TextNode && strings.TrimSpace(c.Data) != "":
				n = 2
			}
		}
		if n != 1 || only.Data != "p" || len([]rune(collapse(textContent(only)))) < 25 || linkShare(only) > 0.5 {
			continue
		}
		if id := attr(d, "id"); id != "" && attr(only, "id") == "" {
			setAttr(only, "id", id)
		}
		replaceWith(d, only)
	}
}

// headingSelfLinks takes out of a heading the link to its own place beside its words (a "#", or "Link to this heading"
// for screen readers, as Josh Comeau's and many blogs' headings have), whose words would be read as the heading's. A
// link to words elsewhere on the page (a term's explanation) is the heading's own, whatever it says.
func headingSelfLinks(doc *html.Node) {
	byID := map[string]*html.Node{}
	for _, n := range queryAll(doc, "[id]") {
		if id := attr(n, "id"); id != "" && byID[id] == nil {
			byID[id] = n
		}
	}
	for _, h := range queryAll(doc, "h1, h2, h3, h4, h5, h6") {
		for _, a := range queryAll(h, `a[href^="#"]`) {
			if to := byID[strings.TrimPrefix(attr(a, "href"), "#")]; to != nil && !contains(to, h) && !contains(h, to) && collapse(textContent(to)) != "" {
				continue
			}
			link := collapse(textContent(a))
			rest := strings.TrimSpace(strings.Replace(collapse(textContent(h)), link, "", 1))
			switch {
			case rest != "" && (link == "" || selfLinkWords.MatchString(link)):
				remove(a)
			// A heading that is all a link to itself (markdown-it's header-anchor) keeps its words, not the link.
			case rest == "" && link != "" && strings.TrimPrefix(attr(a, "href"), "#") == attr(h, "id"):
				for a.FirstChild != nil {
					c := a.FirstChild
					a.RemoveChild(c)
					a.Parent.InsertBefore(c, a)
				}
				remove(a)
			}
		}
	}
}

// selfLinkWords are the words of a heading's link to its own place.
var selfLinkWords = regexp.MustCompile(`(?i)^(?:#|¶|§|🔗|link|permalink|anchor(?: link)?|(?:direct )?link to (?:this )?(?:heading|section))$`)

// embedLinks puts a link where an article embeds a film, a demo or a page (an iframe of YouTube, Vimeo, Bilibili,
// CodePen… or of the site itself), as the reader cannot show the embed: to the film's or the pen's own page, its start,
// list or part kept, else to the embedded page, named by the embed's title after its provider's name. A hidden embed,
// one named or held as furniture and one of the site's own forms (a newsletter's, a comment box) go as other iframes
// (advertising, widgets) do. The link's paragraph is numbered by its id (embedMarker).
func embedLinks(doc *html.Node, base string) {
	page, _ := url.Parse(base)
	n := 0
	// A title the page gives several embeds names none of them (Sara Soueidan's three demos all "CSS Scrollspy
	// experiment"): each is named by its address instead.
	titles := map[string]int{}
	for _, f := range queryAll(doc, "iframe") {
		titles[collapse(attr(f, "title"))]++
	}
	for _, f := range queryAll(doc, "iframe") {
		raw := attr(f, "src")
		if raw == "" || raw == "about:blank" {
			raw = attr(f, "data-src")
		}
		src := publicURL(raw, base)
		u, err := url.Parse(src)
		if src == "" || err != nil || f.Parent == nil || hiddenHere(f) || closest(f, "nav, header, footer, aside, form") != nil {
			continue
		}
		if w, err := strconv.Atoi(attr(f, "width")); err == nil && w < 200 {
			continue
		}
		box := f // the boxes that hold the embed alone go with it, as Readability drops a box of nothing but a link
		for box.Parent != nil && (box.Parent.Data == "div" || box.Parent.Data == "span") && soleChild(box.Parent, box) {
			box = box.Parent
		}
		if furniture(f) || furniture(box) || box != f && furniture(box.Parent) {
			continue
		}
		link, provider := embedTarget(u)
		own := page != nil && strings.TrimPrefix(u.Hostname(), "www.") == strings.TrimPrefix(page.Hostname(), "www.")
		if link == "" && (!own || ownForm.MatchString(u.Path)) {
			continue
		}
		if link == "" {
			link = src
		}
		name := collapse(attr(f, "title"))
		if genericEmbed.MatchString(name) || titles[name] > 1 {
			name = ""
		}
		name = cmpOr(name, collapse(u.Query().Get("pen-title")))
		switch {
		case provider != "" && name != "":
			name = provider + ": " + name
		case provider != "":
			name = provider
		case name == "":
			name = path.Base(u.Path)
		}
		n++
		a, p := newElement("a", "href", link), newElement("p", "id", embedMarker+strconv.Itoa(n))
		a.AppendChild(textNode(name))
		p.AppendChild(a)
		replaceWith(box, p)
	}
}

// embedMarker begins the id of the paragraph that stands for an embed (reader-embed-1, …): a capture lists them.
const embedMarker = "reader-embed-"

// ownForm is the address of a site's own embedded form rather than a page of the article.
var ownForm = regexp.MustCompile(`(?i)subscribe|newsletter|signup|sign-up|comment|form|/ads?/`)

// soleChild tells whether c is all that n holds, but for spaces.
func soleChild(n, c *html.Node) bool {
	for x := n.FirstChild; x != nil; x = x.NextSibling {
		if x != c && (x.Type == html.ElementNode || x.Type == html.TextNode && strings.TrimSpace(x.Data) != "") {
			return false
		}
	}
	return true
}

// genericEmbed is an embed's title that names its kind rather than it.
var genericEmbed = regexp.MustCompile(`(?i)^(?:(?:youtube|vimeo|bilibili|embedded)?\s*(?:video\s*)?(?:player|content|embed|iframe|video))?$`)

// embedTarget is the page an embed of a known provider shows, and the provider's name; "" for another embed. What
// chooses the film or the part (a start, a list, a private link's key, a part) is kept.
func embedTarget(u *url.URL) (link, provider string) {
	host := strings.TrimPrefix(u.Hostname(), "www.")
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	q := u.Query()
	switch {
	case (host == "youtube.com" || host == "youtube-nocookie.com") && len(parts) == 2 && parts[0] == "embed":
		v := url.Values{"v": {parts[1]}}
		if list := q.Get("list"); list != "" {
			v.Set("list", list)
		}
		if t := cmpOr(q.Get("start"), q.Get("t")); t != "" {
			v.Set("t", strings.TrimSuffix(t, "s")+"s")
		}
		return "https://www.youtube.com/watch?" + v.Encode(), "YouTube"
	case host == "player.vimeo.com" && len(parts) == 2 && parts[0] == "video":
		link := "https://vimeo.com/" + url.PathEscape(parts[1])
		if h := q.Get("h"); h != "" {
			link += "/" + url.PathEscape(h)
		}
		return link, "Vimeo"
	case host == "player.bilibili.com" && q.Get("bvid") != "":
		link := "https://www.bilibili.com/video/" + url.PathEscape(q.Get("bvid"))
		if p := q.Get("p"); p != "" && p != "1" {
			link += "?p=" + url.QueryEscape(p)
		}
		return link, "Bilibili"
	case host == "codepen.io":
		if i := slices.Index(parts, "embed"); i > 0 && i+1 < len(parts) {
			return "https://codepen.io/" + url.PathEscape(parts[i-1]) + "/pen/" + url.PathEscape(parts[i+1]), "CodePen"
		}
	case host == "codesandbox.io" && len(parts) == 2 && parts[0] == "embed":
		return "https://codesandbox.io/s/" + url.PathEscape(parts[1]), "CodeSandbox"
	case host == "stackblitz.com":
		v := *u
		vq := v.Query()
		vq.Del("embed")
		v.RawQuery = vq.Encode()
		return v.String(), "StackBlitz"
	case host == "loom.com" && len(parts) == 2 && parts[0] == "embed":
		return "https://www.loom.com/share/" + url.PathEscape(parts[1]), "Loom"
	case host == "figma.com" && parts[0] == "embed" && q.Get("url") != "":
		return q.Get("url"), "Figma"
	case host == "open.spotify.com" && len(parts) > 1 && parts[0] == "embed":
		return "https://open.spotify.com/" + strings.Join(parts[1:], "/"), "Spotify"
	case host == "w.soundcloud.com" && q.Get("url") != "":
		return q.Get("url"), "SoundCloud"
	}
	return "", ""
}

// linkShare is the share of n's words that are links' words.
func linkShare(n *html.Node) float64 {
	all := len([]rune(collapse(textContent(n))))
	if all == 0 {
		return 0
	}
	linked := 0
	for _, a := range queryAll(n, "a") {
		linked += len([]rune(collapse(textContent(a))))
	}
	return float64(linked) / float64(all)
}

// InteractiveExample is the words of the link that stands in the body for an interactive example, to its place on the
// original page.
const InteractiveExample = "互动示例，在原网页查看"

// creditKey keeps the address of a credit under a picture while Readability reads the page (creditLinks).
const creditKey = "data-trie-credit"

// creditLinks turns a picture's credit, a caption that is one link to another site (an open call's posters, each
// under its author's name), into words keeping the link's address: Readability reads a grid of such captions as a
// list of links and drops the pictures with it. withCredits makes them links again.
func creditLinks(doc *html.Node, base string) {
	page, err := web.ParseURL(base, nil)
	if err != nil {
		return
	}
	for _, a := range queryAll(doc, "a[href]") {
		caption := parentElement(a)
		text := collapse(textContent(a))
		if caption == nil || text == "" || web.JSLen(text) > 60 || collapse(textContent(caption)) != text {
			continue
		}
		// Under a picture: a figure's caption, or the block right after a picture (an image, or a box holding one
		// image and no words).
		before := nearElement(caption, -1)
		under := caption.Data == "figcaption" || before != nil && (before.Data == "img" ||
			len(queryAll(before, "img")) == 1 && collapse(textContent(before)) == "")
		to, err := web.ParseURL(attr(a, "href"), page)
		if !under || err != nil || strings.TrimPrefix(to.Hostname(), "www.") == strings.TrimPrefix(page.Hostname(), "www.") {
			continue
		}
		// One going where the picture itself links (Codrops' "Visit" under a demo's cover) is its button, not a credit.
		if before != nil && slices.ContainsFunc(append(queryAll(before, "a[href]"), before), func(l *html.Node) bool {
			u, err := web.ParseURL(attr(l, "href"), page)
			return l.Data == "a" && err == nil && u.Href() == to.Href()
		}) {
			continue
		}
		a.Data, a.DataAtom = "span", atom.Span
		a.Attr = slices.DeleteFunc(a.Attr, func(x html.Attribute) bool { return x.Key == "href" })
		setAttr(a, creditKey, to.Href())
	}
}

// withCredits is content with the credits creditLinks kept as words made links again.
func withCredits(content string) string {
	if !strings.Contains(content, creditKey) {
		return content
	}
	box := parseInto(content, "div")
	for _, n := range queryAll(box, "["+creditKey+"]") {
		n.Data, n.DataAtom = "a", atom.A
		setAttr(n, "href", attr(n, creditKey))
		n.Attr = slices.DeleteFunc(n.Attr, func(a html.Attribute) bool { return a.Key == creditKey })
	}
	return innerHTML(box)
}

func previousElement(n *html.Node) *html.Node {
	for p := n.PrevSibling; p != nil; p = p.PrevSibling {
		if p.Type == html.ElementNode {
			return p
		}
	}
	return nil
}

// withoutRepeatedHeader drops the page's own header where the extractor kept it at the top of the body: a block
// repeating the title the reader already shows, and a short line that is only the date (with tags, a byline or a reading
// time beside it), and a magazine's labels. Only a run at the very start goes.
func withoutRepeatedHeader(page string, titles []string, pageURL string) string {
	wanted := map[string]bool{}
	for _, t := range titles {
		if s := squash(t); web.JSLen(s) >= 2 {
			wanted[s] = true
		}
	}
	box := parseInto(page, "div")
	before := innerHTML(box)
	if !rulesOff["furniture"] {
		withoutFurniture(box, pageURL)
	}
	tidied := innerHTML(box) != before
	var blocks []*html.Node
	for _, n := range queryAll(box, "h1,h2,h3,h4,h5,h6,p,div,header,time") {
		if query(n, "h1,h2,h3,h4,h5,h6,p,div,header,ul,ol,pre,blockquote,figure,table,img,picture,video") == nil {
			blocks = append(blocks, n)
		}
	}
	removed, tags := 0, false
	for _, n := range blocks {
		text := collapse(textContent(n))
		if text == "" {
			continue
		}
		title := wanted[squash(text)]
		prose := !(len(n.Data) == 2 && n.Data[0] == 'h' && n.Data[1] >= '0' && n.Data[1] <= '9')
		length := web.JSLen(text)
		dated := prose && dateOnly(text)
		label := prose && length <= 48 && magazineLbl.MatchString(text)
		tag := prose && tags && length <= 24 && !sentenceEnd.MatchString(text)
		if removed >= 8 || removed >= 3 && !label && !tag || !title && !dated && !label && !tag {
			break
		}
		tags = tagsLabel.MatchString(text)
		gone := n
		for p := parentElement(gone); p != nil && p != box && web.JSTrim(strings.Replace(textContent(p), text, "", 1)) == "" && query(p, "img,picture,video") == nil; p = parentElement(gone) {
			gone = p
		}
		remove(gone)
		removed++
	}
	if removed > 0 || tidied {
		return innerHTML(box)
	}
	return page
}

var (
	excalidraw  = regexp.MustCompile(`"type":"excalidraw"`)
	blockID     = regexp.MustCompile(`"blockId":"([\w-]{4,64})"`)
	sceneFile   = regexp.MustCompile(`"snapshot":"(https://[^"\t\n\v\f\r \x{a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}\x{feff}]{1,500}?\.(?:json|excalidraw))"`)
	jsonQuoteEs = strings.NewReplacer(`\"`, `"`)
	// sceneHeld is a whiteboard's scene held in its document data itself, as a JSON string; dynamicBlock a block a
	// script of the site draws (a component's script and its props), which the page leaves an empty box for.
	sceneHeld    = regexp.MustCompile(`"snapshot":"\{`)
	dynamicBlock = regexp.MustCompile(`"type":"dynamic","version":\d+,"\$":\{"blockId":"([\w-]{4,64})"\},"url":"https://`)
	// blankWhiteboard is a whiteboard's stand-in kept as words: its block saying only "Whiteboard".
	blankWhiteboard = regexp.MustCompile(`<p><span>Whiteboard</span></p>`)
)

// placeWhiteboards turns each empty "Whiteboard" block of Innei's blog into a picture of the Excalidraw scene its
// document data names: a picture whose source is the scene's file, which the reader draws when it saves the article's
// pictures (whiteboard.go), or, for a scene the data holds itself, the scene drawn here. A block a script of the site
// draws, left an empty box, becomes the link to an interactive example, to the page at the heading above it.
func placeWhiteboards(doc *html.Node, page, base string) {
	data := jsonQuoteEs.Replace(page)
	units := web.Units(data)
	for _, loc := range excalidraw.FindAllStringIndex(data, -1) {
		start := web.JSLen(data[:loc[0]])
		near := web.FromUnits(units[start:min(len(units), start+400)])
		id, scene := blockID.FindStringSubmatch(near), sceneFile.FindStringSubmatch(near)
		if id == nil || scene == nil {
			continue
		}
		block := blankBlock(doc, id[1])
		if block == nil {
			continue
		}
		placeWhiteboard(block, scene[1])
	}
	streamed := Flight(page)
	for _, loc := range excalidraw.FindAllStringIndex(streamed, -1) {
		near := streamed[loc[0]:min(len(streamed), loc[0]+400)]
		id, held := blockID.FindStringSubmatch(near), sceneHeld.FindStringIndex(near)
		var scene string
		if id == nil || held == nil || json.NewDecoder(strings.NewReader(streamed[loc[0]+held[0]+len(`"snapshot":`):])).Decode(&scene) != nil {
			continue
		}
		block := blankBlock(doc, id[1])
		if block == nil {
			continue
		}
		// The node says it is a whiteboard: a scene saved without its own type is one.
		var named struct{ Type *string }
		if json.Unmarshal([]byte(scene), &named) == nil && named.Type == nil {
			scene = `{"type":"excalidraw",` + strings.TrimPrefix(strings.TrimSpace(scene), "{")
		}
		if svg := SanitizeSVG(RenderWhiteboard(scene)); svg != "" {
			placeWhiteboard(block, "data:image/svg+xml;base64,"+base64.StdEncoding.EncodeToString([]byte(svg)))
		}
	}
	for _, m := range dynamicBlock.FindAllStringSubmatch(streamed, -1) {
		block := blankBlock(doc, m[1])
		if block == nil || web.JSTrim(textContent(block)) != "" {
			continue
		}
		f := Figure{Selector: `[data-block-id="` + m[1] + `"]`, Wait: true}
		placeFigure(block, figureURL(base, f), "", true, sectionOf(doc, block, base))
	}
}

// placeWhiteboard puts a picture of src in place of a whiteboard's block. A paragraph holding the stand-in's box is cut
// in two as the page is read (a box cannot stand in a paragraph), the box after it: that box goes too.
func placeWhiteboard(block *html.Node, src string) {
	words := web.JSTrim(textContent(block))
	if words == "" {
		if next := nearElement(block, 1); next != nil && query(next, "img, picture, video, svg") == nil &&
			web.JSTrim(textContent(next)) == "Whiteboard" {
			remove(next)
		}
	}
	picture := newElement("img", "src", src, "alt", cmpOr(words, "Whiteboard"))
	figure := newElement("figure")
	figure.AppendChild(picture)
	replaceWith(block, figure)
}

// blankBlock is the block of the page with the id of a block of its document data, when it shows no picture and at
// most a few words in its place: a stand-in.
func blankBlock(doc *html.Node, id string) *html.Node {
	block := query(doc, `[data-block-id="`+id+`"]`)
	if block == nil || query(block, "img, picture, video, svg") != nil || web.JSLen(web.JSTrim(textContent(block))) > 40 {
		return nil
	}
	return block
}

// sectionOf is where block stands on the page at base: at the last heading with an id before it, else the page.
func sectionOf(doc, block *html.Node, base string) string {
	at := ""
	for _, n := range queryAll(doc, "*") {
		if n == block {
			break
		}
		if isHeading(n) && attr(n, "id") != "" {
			at = attr(n, "id")
		}
	}
	if at == "" {
		return base
	}
	page, _, _ := strings.Cut(base, "#")
	return page + "#" + at
}

// HasBlankWhiteboard reports whether a body kept a whiteboard's stand-in as words, as pages read before a scene held
// in the page's own data was drawn did.
func HasBlankWhiteboard(page string) bool { return blankWhiteboard.MatchString(page) }

var (
	feedType = regexp.MustCompile(`(?i)^application/(?:rss|atom)\+xml$`)
	paywall  = regexp.MustCompile(`(?i)(?:^|[\t\n\v\f\r \x{a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}\x{feff}_-])(?:paywall|login-wall|subscription-wall|subscribe-wall|metered-wall|registration-wall)(?:$|[\t\n\v\f\r \x{a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}\x{feff}_-])`)
	loginAsk = regexp.MustCompile(`(?i)(?:sign in|log in|subscribe|登录|订阅).{0,40}(?:read|continue|阅读|继续)`)
)

// workPage is a gallery's entry read into a work, its addresses resolved against base. A work with no words of its
// own is still a page: its pictures and facts.
func workPage(g *gallery, base string, feeds []string) Extracted {
	if feeds == nil {
		feeds = []string{}
	}
	p := Extracted{Status: "ready", Links: []string{}, Images: []string{}, FeedURLs: feeds}
	if g.html != "" {
		if p = finish(g.html, base, "ready", feeds, nil, true); p.Status != "ready" {
			return p
		}
	}
	w := g.work
	u := func(v *string) *string {
		if v == nil {
			return nil
		}
		if s := publicURL(*v, base); s != "" {
			return &s
		}
		return nil
	}
	w.Site, w.Poster, w.Video = u(w.Site), u(w.Poster), u(w.Video)
	for i := range w.Sections {
		w.Sections[i].Image = u(w.Sections[i].Image)
	}
	// No gallery's page makes a work the library would not load again.
	w.Facts = fitFacts(w.Facts)
	w.FromPage = true
	p.Work = &w
	return p
}

// ExtractPage reads the article of a fetched page. trustedArticle is a page a feed links
// to as an article, which may be read without semantic article markup.
func ExtractPage(page, pageURL string, trustedArticle bool) (result Extracted) {
	base := publicURL(pageURL, "")
	if base == "" {
		return empty("无效的原文地址")
	}
	defer func() {
		if recover() != nil {
			result = empty(unreadable)
		}
	}()
	if g := galleryData(page, base); g != nil && !rulesOff["gallery"] {
		return workPage(g, base, nil)
	}
	if a := cmp.Or(dataArticle(page, base), grilliArticle(page, base)); a != "" {
		// The page is held to the limits of any page before the article rebuilt from its data stands for it.
		if domFor(page) == nil {
			return empty(unreadable)
		}
		page = a
	}
	doc := domFor(page)
	if doc == nil {
		return empty(unreadable)
	}
	var finders map[*html.Node]Figure
	if !rulesOff["figures"] {
		finders = figureFinders(doc)
	}
	if strings.Contains(page, "excalidraw") && !rulesOff["whiteboard"] {
		placeWhiteboards(doc, page, base)
	}
	feeds := []string{}
	if h := head(doc); h != nil {
		for _, n := range queryAll(h, `link[rel~="alternate"][href]`) {
			if feedType.MatchString(attr(n, "type")) {
				if u := publicURL(attr(n, "href"), base); u != "" && !slices.Contains(feeds, u) {
					feeds = append(feeds, u)
				}
			}
		}
	}
	description := ""
	if h := head(doc); h != nil {
		description = attr(query(h, `meta[property="og:description"][content]`), "content")
		if description == "" {
			description = attr(query(h, `meta[name="description"][content]`), "content")
		}
	}
	description = web.FromUnits(truncateUnits(web.Units(collapse(description)), 1000))
	if h := head(doc); h != nil {
		lead := cmpOr(attr(query(h, `meta[property="og:image"][content]`), "content"), attr(query(h, `meta[name="twitter:image"][content]`), "content"))
		if lead = publicURL(lead, base); lead != "" {
			defer func() { result.Lead = lead }()
		}
	}
	if gallery := galleryPage(doc, base); gallery != nil && !rulesOff["gallery"] {
		return workPage(gallery, base, feeds)
	}
	if byline := pageByline(doc, base); byline != "" {
		defer func() { result.Byline = byline }()
	}
	if !rulesOff["react"] {
		resolveReactSegments(doc)
	}
	labelCodeLanguages(doc)
	restricted, verified := false, false
	if !rulesOff["paywall"] {
		restricted, verified = schemaRestricted(doc)
	}
	var notes []string
	if !rulesOff["flow"] {
		cloudflareEmails(doc)
		addressLinks(doc)
		inlineFootnotes(doc)
		codeEditors(doc)
		notes = tooltipNotes(doc)
		readerOnlyWords(doc)
		namedAnchors(doc)
		scrollySlides(doc)
		zoomButtons(doc)
		linkCards(doc)
		articleDek(doc)
		articleAsides(doc)
		loneParagraphs(doc)
		inlineBoxes(doc)
		embedLinks(doc, base)
		headingSelfLinks(doc)
	}
	if !rulesOff["hidden"] {
		removeHidden(doc)
	}
	if finders != nil {
		drawnFigures(doc, base, finders)
	}
	if !rulesOff["demo"] {
		keepDemoLinks(doc)
	}
	placeFilms(doc, base)
	withSourceSets(doc)
	var widgets []*html.Node
	for _, n := range queryAll(doc, `[id], [class], [role="dialog"]`) {
		if paywall.MatchString(attr(n, "id")+" "+className(n)) || attr(n, "role") == "dialog" && loginAsk.MatchString(textContent(n)) {
			widgets = append(widgets, n)
		}
	}
	restricted = restricted || len(widgets) > 0 && !rulesOff["paywall"]
	for _, n := range widgets {
		remove(n)
	}
	if !rulesOff["forms"] {
		for _, n := range queryAll(doc, "form") {
			remove(n)
		}
	}
	root := articleRoot(doc)
	if rulesOff["root"] {
		root = nil
	}
	if restricted {
		if verified {
			inner := ""
			if root != nil {
				inner = innerHTML(root)
			}
			return finish(inner, base, "restricted", feeds, ptr("原文需要登录或订阅；仅保存公开可见的内容"), false)
		}
		// A visible DOM can still contain blurred or clipped paid text. Only metadata is safe without a verified boundary.
		escaped := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&#39;").Replace(description)
		if escaped != "" {
			escaped = "<p>" + escaped + "</p>"
		}
		return finish(escaped, base, "restricted", feeds, ptr("原文需要登录或订阅；仅显示发布者提供的公开简介"), false)
	}
	if root == nil && query(doc, `meta[property="og:type"][content="article"]`) == nil && !trustedArticle {
		e := empty(unreadable)
		e.FeedURLs = feeds
		return e
	}
	if !rulesOff["credits"] {
		creditLinks(doc, base)
	}
	// Restrict fallback to one semantic article container, never the arbitrary page body.
	limit := body(doc)
	if root != nil {
		limit = root
	}
	var marked []*html.Node
	if limit != nil && !rulesOff["pictures"] {
		marked = markElements(limit)
	}
	clone := cloneNode(doc)
	if root != nil {
		if b := body(clone); b != nil {
			clearChildren(b)
			b.AppendChild(cloneNode(root))
		}
	}
	content, title := parseArticle(clone, base)
	if content == "" && root != nil {
		content = innerHTML(root)
	}
	if content != "" && marked != nil {
		content = withPictures(content, marked, limit)
	}
	content = withCredits(content)
	content = withNotes(content, notes)
	// The title as the page names it, with and without the site's name after a separator ("Person of Interest – Wilson
	// Tovar"); not the page's <h1>, which may say more than the feed's title the reader shows.
	var titles []string
	for _, t := range []string{title, attr(query(doc, `meta[property="og:title"]`), "content"), documentTitle(doc)} {
		if web.JSTrim(t) != "" {
			parts := titleDivider.Split(t, -1)
			titles = append(titles, t, parts[0], parts[len(parts)-1]) // "第290期 - 见到李志": either part may head the page
		}
	}
	if !rulesOff["header"] {
		content = withoutRepeatedHeader(content, titles, base)
	}
	r := finish(content, base, "ready", feeds, nil, false)
	// Few words read are a fragment, the rest of the body missed, where the page has much more to read; where it has
	// hardly more (a short post, an open call's posters under one line), they are the whole post.
	if r.Status == "unavailable" && limit != nil && !rulesOff["short"] {
		if read := proseOf(parseInto(content, "div")); read >= 20 && proseOf(limit) < 3*read+300 {
			return finish(content, base, "ready", feeds, nil, true)
		}
	}
	return r
}

// proseOf is how long the running text under n is: its words without its links and headings.
func proseOf(n *html.Node) int {
	prose := cloneNode(n)
	for _, x := range queryAll(prose, "a, h1, h2, h3, h4, h5, h6") {
		remove(x)
	}
	return web.JSLen(collapse(textContent(prose)))
}

// articleRoot is the page's one <article>, or with none its one <main>, when it holds the page's text.
//
// Intended difference from the bench's reference outputs (2026-11-09): a root with under a tenth of the body's text is a box in a
// longer page, not the article (lea.verou.me's <article class="note">: 158 of 24,088 characters), and the page is read
// whole instead. On the bench's 193 pages such roots hold 0 to 2.8% of the text and real ones from 22.9% up (short pages
// whose chrome outweighs the post), so a tenth leaves every other page as it was; half would change ten more.
func articleRoot(doc *html.Node) *html.Node {
	articles := queryAll(doc, "article")
	mains := queryAll(doc, `main, [role="main"]`)
	var root *html.Node
	switch {
	case len(articles) == 1:
		root = articles[0]
	case len(articles) == 0 && len(mains) == 1:
		root = mains[0]
	}
	if b := body(doc); root != nil && b != nil && !rulesOff["root-share"] {
		if page := web.JSLen(collapse(textContent(b))); web.JSLen(collapse(textContent(root)))*10 < page {
			return nil
		}
	}
	return root
}

func truncateUnits(u []uint16, n int) []uint16 { return u[:min(len(u), n)] }

// rulesOff switches rules off for the bench's progress table (the patches of .context/mygo/extract-spike/ablate.ts, by
// name); nil in the app.
var rulesOff map[string]bool

// parseArticle is the Readability layer; the bench swaps in Mozilla's own output to tell its differences from readeck's.
var parseArticle = readability

// readability is new Readability(clone, { maxElemsToParse, charThreshold: 120, keepClasses: true }).parse(): the
// article's HTML (Readability's content, its page <div> included) and title; "" when it finds none.
func readability(doc *html.Node, base string) (string, string) {
	pageURL, err := url.Parse(base)
	if err != nil {
		return "", ""
	}
	p := readeck.NewParser()
	p.MaxElemsToParse, p.CharThresholds, p.KeepClasses = maxElements, 120, true
	holdHeadings(doc)
	a, err := p.ParseAndMutate(doc, pageURL)
	if err != nil {
		panic(err) // Readability throws over maxElemsToParse; extractPage's catch makes it unavailable
	}
	if a.Node == nil {
		return "", ""
	}
	releaseHeadings(a.Node)
	return outerHTML(a.Node), a.Title()
}

// heldLevel marks a heading kept from Readability's check for the title's repeat (holdHeadings), with its own tag.
const heldLevel = "data-reader-held"

// holdHeadings keeps Readability from dropping a heading in Chinese, Japanese or Korean as a repeat of the page's title:
// it compares the two by their Latin words alone, so that "认知错位：大众为什么普遍误读 AI" repeats a title with "AI"
// in it. A heading in those scripts whose letters and digits, in order, are not within the title's, and an h2 after the
// article's first paragraph of prose (ishadeed.com's "Introducing Site Seeing", the second half of its title), are h3s
// while Readability reads the page, its check being for h1 and h2; releaseHeadings gives them their tags back.
func holdHeadings(doc *html.Node) {
	title := ""
	if t := query(doc, "title"); t != nil {
		title = lettersOf(textContent(t))
	}
	var prose *html.Node // the article's first paragraph of prose: a heading after it heads a section, not the article
	for _, p := range queryAll(doc, "p") {
		if len([]rune(collapse(textContent(p)))) >= 80 {
			prose = p
			break
		}
	}
	for _, h := range queryAll(doc, "h1, h2") {
		words := textContent(h)
		if eastAsian.MatchString(words) && !strings.Contains(title, lettersOf(words)) || h.Data == "h2" && prose != nil && after(h, prose) {
			setAttr(h, heldLevel, h.Data)
			h.Data, h.DataAtom = "h3", atom.H3
		}
	}
}

// lettersOf is s's letters and digits, in lower case.
func lettersOf(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, s)
}

// releaseHeadings gives the headings holdHeadings held their tags back, an h1 an h2, as Readability makes the h1s it
// keeps.
func releaseHeadings(n *html.Node) {
	for _, h := range queryAll(n, "["+heldLevel+"]") {
		tag := attr(h, heldLevel)
		if tag == "h1" {
			tag = "h2"
		}
		h.Data, h.DataAtom = tag, atom.Lookup([]byte(tag))
		h.Attr = slices.DeleteFunc(h.Attr, func(a html.Attribute) bool { return a.Key == heldLevel })
	}
}

// eastAsian matches a character of Chinese, Japanese or Korean.
var eastAsian = regexp.MustCompile(`[\p{Han}\p{Hiragana}\p{Katakana}\p{Hangul}]`)

// CacheImages returns the extracted HTML with each picture's address replaced by its saved
// copy (a data: URL, SVG sanitized again), or left without a source.
func CacheImages(page string, imageData map[string]string) string {
	if len(page) > maxBytes {
		return ""
	}
	safe := map[string]string{}
	for u, data := range imageData {
		if !strings.HasPrefix(data, "data:image/svg+xml;") {
			safe[u] = data
			continue
		}
		m := svgData.FindStringSubmatch(data)
		if m == nil || len(m[1]) > 350_000 {
			continue
		}
		raw, _ := base64.StdEncoding.DecodeString(m[1])
		if raw == nil {
			raw = nodeBase64(m[1])
		}
		if svg := SanitizeSVG(nodeUTF8(raw)); svg != "" {
			safe[u] = "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString([]byte(svg))
		}
	}
	return sanitizer("https://invalid.invalid/", safe).run(page)
}

var svgData = regexp.MustCompile(`^data:image/svg\+xml;base64,([A-Za-z0-9+/]+={0,2})$`)

var (
	syndication = regexp.MustCompile(`(?i)^by` + sp + `+[^\t\n\v\f\r \x{a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}\x{feff}]+` + sp + `+from` + sp + `+https?://[^\t\n\v\f\r \x{a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}\x{feff}]+`)
)

// ExtractFeedBody reads a body a feed carries, read like a page's. kind is "body" or
// "summary".
func ExtractFeedBody(page, base, kind string) Extracted {
	u := publicURL(base, "")
	if u == "" {
		return empty("无效的正文来源地址")
	}
	doc := domFor(page)
	if doc == nil {
		return empty(unreadable)
	}
	if restricted, _ := schemaRestricted(doc); restricted {
		return ExtractPage(`<html><head><meta property="og:type" content="article"></head><body>`+page+`</body></html>`, u, false)
	}
	removeHidden(doc)
	placeFilms(doc, u)
	withSourceSets(doc)
	b := body(doc)
	withoutFurniture(b, u)
	headingsFromLooseLines(b)
	// A syndication notice opening the post ("by zhangxinxu from <the post's address> / 本文可全文转载…"): the reader names
	// the author and links the original itself.
	for c := b.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode && web.JSTrim(textContent(c)) != "" {
			if notice := collapse(textContent(c)); htmlElement(c, "p") && web.JSLen(notice) <= 240 && syndication.MatchString(notice) {
				remove(c)
			}
			break
		}
	}
	// The feed's own "Full Review" / "Read more" link at the end: the reader offers the original itself (阅读原文).
	if blocks := queryAll(b, "p, div"); len(blocks) > 0 {
		last := blocks[len(blocks)-1]
		if link := query(last, "a"); link != nil && web.JSTrim(textContent(last)) == web.JSTrim(textContent(link)) && moreLink.MatchString(web.JSTrim(textContent(link))) {
			remove(last)
		}
	}
	if kind == "summary" || IsTeaser(page) {
		return finish(innerHTML(b), u, "summary", nil, ptr("订阅源提供的是摘要，可打开原文继续阅读"), true)
	}
	return finish(innerHTML(b), u, "ready", nil, ptr("正文由订阅源提供"), true)
}
