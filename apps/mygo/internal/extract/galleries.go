package extract

import (
	"encoding/json"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"trie/internal/web"

	"golang.org/x/net/html"
)

// The other galleries' entries, each read the way its gallery lays them out. A gallery whose entry page gives only
// its own blurb around the work ("X on Landbook - get inspired…") has no body: the work page is its pictures and facts.

var (
	// landBookCut is the part of the full-page screenshot a Land-book section shows: /image/<x>x<y>:<x2>x<y2>/.
	landBookCut   = regexp.MustCompile(`/image/\d+x(\d+):\d+x\d+/`)
	backgroundHex = regexp.MustCompile(`(?i)background(?:-color)?:` + sp + `*(#[0-9a-f]{3,8})\b`)
	fwaWinner     = regexp.MustCompile(`^/w/([^/?#]+)/?$`)
	fwaData       = regexp.MustCompile(`^/api/winners/([^/?#]+)$`)
	// nextPush is a string a Next.js page streams its data in: self.__next_f.push([1,"…"]).
	nextPush = regexp.MustCompile(`self\.__next_f\.push\(\[1,("(?:[^"\\]|\\.)*")\]\)`)
	typeface = regexp.MustCompile(`^/typeface/([^/?#]+)/?$`)
)

// flight is the data a Next.js page streams into its scripts, its strings joined.
func flight(doc *html.Node) string {
	var b strings.Builder
	for _, s := range queryAll(doc, "script") {
		b.WriteString(Flight(textContent(s)))
	}
	return b.String()
}

// Flight is the data a Next.js page (or a script of one) streams in self.__next_f.push([1,"…"]) calls, its strings
// joined.
func Flight(page string) string {
	var b strings.Builder
	for _, m := range nextPush.FindAllStringSubmatch(page, -1) {
		var part string
		if json.Unmarshal([]byte(m[1]), &part) == nil {
			b.WriteString(part)
		}
	}
	return b.String()
}

// flightValue is the first value of key in a page's streamed data that decodes into v (the same key may name other
// things elsewhere); false when there is none.
func flightValue(data, key string, v any) bool {
	for at, mark := 0, `"`+key+`":`; ; {
		i := strings.Index(data[at:], mark)
		if i < 0 {
			return false
		}
		at += i + len(mark)
		if json.NewDecoder(strings.NewReader(data[at:])).Decode(v) == nil {
			return true
		}
	}
}

// lapaNinja reads a Lapa Ninja entry from the data its page streams: the home page whole (the reader shows it screen
// by screen), the other pages it shows, the site, the description and the facts of its details. Its recording is
// refused to readers: the work has its address and its poster.
func lapaNinja(doc *html.Node) *gallery {
	data := flight(doc)
	var name, cdn, home, site, description string
	if !flightValue(data, "postTitle", &name) || !flightValue(data, "cdnBase", &cdn) || !flightValue(data, "mainImageName", &home) ||
		collapse(name) == "" || !httpPrefix.MatchString(cdn) || home == "" {
		return nil
	}
	picture := func(file string) *string { return ptr(strings.TrimSuffix(cdn, "/") + "/assets/images/1x/" + file) }
	var pages []struct {
		Label     string `json:"label"`
		ImageName string `json:"imageName"`
	}
	flightValue(data, "gallery", &pages)
	sections := []Shot{}
	for _, p := range pages {
		if p.ImageName != "" && len(sections) < 12 {
			sections = append(sections, Shot{Name: collapse(p.Label), Image: picture(p.ImageName)})
		}
	}
	var link *string
	if flightValue(data, "postLink", &site) && httpPrefix.MatchString(site) {
		link = withoutTracking(site)
	}
	var og string
	if flightValue(data, "ogImageName", &og) && og != "" && !strings.ContainsAny(og, "/?#") {
		sections = append(sections, Shot{Name: "OG Image", Image: ptr(strings.TrimSuffix(cdn, "/") + "/assets/og-images/" + og)})
	}
	// Its facts as its own details list them (Category, Color, Typeface, Collection): the page's menus and its similar
	// websites hold the same kinds of link for every other site. The typefaces named, not the families they fall back to.
	facts := []Fact{}
	var details *html.Node
	for _, h := range queryAll(doc, "h2, h3, h4") {
		if strings.EqualFold(collapse(textOfNode(h)), "website details") {
			details = h.Parent
			break
		}
	}
	if details != nil {
		for _, group := range queryAll(details, "div") {
			label := query(group, "span")
			if label == nil || label.Parent != group {
				continue
			}
			values := slices.DeleteFunc(unique(texts(queryAll(group, "a"))), func(v string) bool { return v == "" })
			if len(values) == 0 {
				continue
			}
			switch strings.ToLower(collapse(textOfNode(label))) {
			case "category":
				facts = append(facts, Fact{Label: "类别", Values: values})
			case "color", "colour":
				for i, c := range values {
					values[i] = strings.ToUpper(c[:1]) + c[1:]
				}
				facts = append(facts, Fact{Label: "配色", Values: values})
			case "typeface":
				facts = append(facts, Fact{Label: "字体", Values: values})
			case "collection":
				facts = append(facts, Fact{Label: "字体类别", Values: values})
			}
		}
	}
	flightValue(data, "postDescription", &description)
	// Its recording, refused to readers, is named by its address, its poster its picture.
	var film, poster string
	if flightValue(data, "videoFile", &film) && film != "" && !strings.ContainsAny(film, "/?#") {
		recording := ptr(strings.TrimSuffix(cdn, "/") + "/assets/videos/" + film)
		if flightValue(data, "posterUrl", &poster) && httpPrefix.MatchString(poster) {
			sections = append([]Shot{{Name: "Full website video recording", Image: ptr(poster), Film: recording}}, sections...)
		} else {
			return &gallery{html: prose(description), work: Work{Name: collapse(name), Site: link, Host: hostOf(link), Facts: facts, Sections: sections,
				Poster: picture(home), VideoURL: recording}}
		}
	}
	return &gallery{html: prose(description), work: Work{Name: collapse(name), Site: link, Host: hostOf(link), Facts: facts, Sections: sections,
		Poster: picture(home), PosterSecond: len(sections) > 0 && sections[0].Film != nil}}
}

// prose is words as a work's body, "" for none.
func prose(paragraphs ...string) string {
	var b strings.Builder
	for _, p := range paragraphs {
		if p = collapse(p); p != "" {
			b.WriteString("<p>" + galleryQuote.Replace(p) + "</p>")
		}
	}
	return b.String()
}

// visit is a gallery's link to the work's own site, without its referral and tracking parameters; nil for none.
func visit(n *html.Node) *string {
	href := attr(n, "href")
	if !httpPrefix.MatchString(href) {
		return nil
	}
	return withoutTracking(href)
}

// landBookTags are the labels of Land-book's filters a work is tagged with.
var landBookTags = map[string]string{"category": "类别", "type": "类别", "style": "风格", "industry": "标签", "typography": "字体类别"}

// landBook reads a Land-book entry: the sections cut from its full-page screenshot, top to bottom, the first (the hero)
// as the work's first screen; an entry not cut into sections has the whole page as its first screen (the reader shows
// it screen by screen). Its whole page on a phone and the picture the site shares follow. Its motion preview, when it
// has one, is the recording; then the site, the palette, the platform it is built on and its tags.
func landBook(doc *html.Node) *gallery {
	name := collapse(textOfNode(query(doc, ".website-content h1")))
	type cut struct {
		y    int
		shot Shot
	}
	var cuts []cut
	for _, item := range queryAll(doc, "#website-tabpane-sections .website-item") {
		src, ok := bestSource(query(item, "img"))
		m := landBookCut.FindStringSubmatch(src)
		if !ok || m == nil {
			continue
		}
		y, _ := strconv.Atoi(m[1])
		cuts = append(cuts, cut{y, Shot{Name: collapse(textOfNode(query(item, `.website-item-details a[href^="/sections/"]`))), Image: ptr(src)}})
	}
	slices.SortStableFunc(cuts, func(a, b cut) int { return a.y - b.y })
	sections := []Shot{}
	var poster *string
	posterName := ""
	if len(cuts) > 0 {
		poster, posterName = cuts[0].shot.Image, cuts[0].shot.Name
		for _, c := range cuts[1:] {
			if len(sections) < 16 {
				sections = append(sections, c.shot)
			}
		}
	} else if page, ok := bestSource(query(doc, ".website-img-container .position-relative > img")); ok && page != "" {
		poster = &page
	}
	if name == "" || poster == nil {
		return nil
	}
	// The whole page on a phone, shown beside the desktop one; the picture the site shares.
	if phone, ok := bestSource(query(doc, `img[alt$=" mobile view"]`)); ok && httpPrefix.MatchString(phone) {
		sections = append([]Shot{{Name: "Mobile", Image: &phone}}, sections...)
	}
	if og, ok := bestSource(query(doc, `img[alt$=" - OG image"]`)); ok && httpPrefix.MatchString(og) {
		sections = append(sections, Shot{Name: "OG Image", Image: &og})
	}
	var video *string
	if recording := query(doc, ".website-motion-preview video"); recording != nil {
		if video = real(recording, "src"); video == nil {
			video = real(query(recording, "source"), "src")
		}
	}
	facts := []Fact{}
	var palette []string
	for _, a := range queryAll(doc, "a.color-palette-item") {
		if m := backgroundHex.FindStringSubmatch(attr(a, "style")); m != nil {
			palette = append(palette, strings.ToUpper(m[1]))
		}
	}
	// All its colours: the work page shows the leading ones.
	if palette = unique(palette); len(palette) > 0 {
		facts = append(facts, Fact{Label: "配色", Values: palette[:min(12, len(palette))]})
	}
	var platforms []string
	for _, a := range queryAll(doc, `a[aria-label^="Filter websites by platform: "]`) {
		platforms = append(platforms, collapse(strings.TrimPrefix(attr(a, "aria-label"), "Filter websites by platform: ")))
	}
	// Its tags, by the filters the page links them to.
	tagged := map[string][]string{}
	for _, a := range queryAll(doc, `a[aria-label^="Filter websites by "]`) {
		kind, value, ok := strings.Cut(strings.TrimPrefix(attr(a, "aria-label"), "Filter websites by "), ": ")
		if label := landBookTags[kind]; ok && label != "" && collapse(value) != "" {
			tagged[label] = append(tagged[label], collapse(value))
		}
	}
	for _, label := range []string{"类别", "风格", "标签", "字体类别"} {
		if v := unique(tagged[label]); len(v) > 0 {
			facts = append(facts, Fact{Label: label, Values: v})
		}
	}
	site := visit(query(doc, `a[aria-label="Visit website"]`))
	// Who made it, as the author card names them.
	var author *string
	if a := query(doc, `a[aria-label$="'s profile"]`); a != nil {
		if card := a.Parent; card != nil {
			author = optional(collapse(textOfNode(query(card, "a.h4"))))
		}
	}
	return &gallery{work: Work{Name: name, Designer: author, Site: site, Host: hostOf(site), BuiltWith: optional(strings.Join(unique(platforms), "、")),
		Facts: facts, Sections: sections, Poster: poster, PosterName: posterName, Video: video}}
}

// minimalGallery reads a Minimal Gallery entry: the site's first screen on a desktop, then on a phone; the site and
// who made it.
func minimalGallery(doc *html.Node) *gallery {
	name := collapse(textOfNode(query(doc, ".single-post-header h1")))
	desktop, ok := bestSource(query(doc, ".single-post-gallery-slide.desktop img"))
	if name == "" || !ok || desktop == "" {
		return nil
	}
	sections := []Shot{}
	if mobile, ok := bestSource(query(doc, ".single-post-gallery-slide.mobile img")); ok && mobile != "" {
		sections = append(sections, Shot{Name: "Mobile", Image: ptr(mobile)})
	}
	site := visit(query(doc, `.single-post-gallery-actions a[title="Visit website"]`))
	if site == nil {
		site = visit(query(doc, ".single-post-header .buttons a.button"))
	}
	// Each credit with its role ("The Brink Agency (Design, Development)"); the site's type.
	var designers []string
	for _, li := range queryAll(doc, ".meta-credits-list li") {
		for _, a := range queryAll(li, "a") {
			if n := collapse(textOfNode(a)); n != "" {
				if role := collapse(textOfNode(query(li, "strong"))); role != "" {
					n += " (" + role + ")"
				}
				designers = append(designers, n)
			}
		}
	}
	facts := []Fact{}
	if kinds := unique(texts(queryAll(doc, ".meta-tags-list a"))); len(kinds) > 0 {
		facts = append(facts, Fact{Label: "类别", Values: kinds})
	}
	// Who sent it in, when it was published, and the window its pictures were taken in, as the page gives them.
	for _, m := range queryAll(doc, ".single-post-meta .meta") {
		label, value := strings.ToLower(collapse(textOfNode(query(m, "h4")))), ""
		if cols := queryAll(m, ".meta-col"); len(cols) > 1 {
			value = collapse(textOfNode(cols[1]))
		}
		switch {
		case value == "":
		case label == "submitter":
			facts = append(facts, Fact{Label: "提交者", Values: []string{value}})
		case label == "published":
			facts = append(facts, Fact{Label: "收录", Values: []string{value}})
		}
	}
	if v := collapse(textOfNode(query(doc, "#single-post-gallery-meta .viewport"))); v != "" {
		if dpr := collapse(textOfNode(query(doc, "#single-post-gallery-meta .dpr"))); dpr != "" {
			v += ", DPR " + dpr
		}
		facts = append(facts, Fact{Label: "截图视口", Values: []string{v}})
	}
	return &gallery{work: Work{Name: name, Designer: optional(strings.Join(unique(designers), "、")), Site: site, Host: hostOf(site),
		Facts: facts, Sections: sections, Poster: ptr(desktop), PosterName: "Desktop"}}
}

// saasLandingPage reads a SaaS Landing Page entry: the whole page in one long screenshot, the product's description,
// its typefaces, palette, stack, tags and categories.
func saasLandingPage(doc *html.Node) *gallery {
	article := query(doc, "article")
	if article == nil {
		return nil
	}
	name := collapse(textOfNode(query(article, "h1")))
	shot, ok := bestSource(query(article, "img.rounded"))
	if name == "" || !ok || shot == "" {
		return nil
	}
	facts := []Fact{}
	for _, label := range queryAll(article, "div.flex > div.w-24") {
		values := parentElement(label)
		var v []string
		switch collapse(textContent(label)) {
		case "Fonts":
			v = texts(queryAll(values, "a"))
			facts = append(facts, Fact{Label: "字体", Values: unique(v)})
		case "Palette":
			for _, hex := range texts(queryAll(values, ".color-hex")) {
				v = append(v, "#"+strings.TrimPrefix(hex, "#"))
			}
			facts = append(facts, Fact{Label: "配色", Values: unique(v)})
		case "Stacks":
			facts = append(facts, Fact{Label: "技术", Values: unique(texts(queryAll(values, "a")))})
		case "Tags":
			facts = append(facts, Fact{Label: "标签", Values: unique(texts(queryAll(values, "a")))})
		case "Categories":
			facts = append(facts, Fact{Label: "类别", Values: unique(texts(queryAll(values, "a")))})
		}
	}
	facts = slices.DeleteFunc(facts, func(f Fact) bool { return len(f.Values) == 0 })
	site := visit(query(article, `a[id^="ext-link-"]`))
	return &gallery{html: prose(texts(queryAll(article, "h1 + .text-sm p"))...),
		work: Work{Name: name, Site: site, Host: hostOf(site), Facts: facts, Sections: []Shot{}, Poster: ptr(shot)}}
}

// vibeDesignTips reads a Vibe Design Tips issue: its demo's recording, from the issue's own card in the list every page
// carries (the card whose link is the page's own address, or else whose number the issue's label begins with), over
// the issue's poster, and the tip: its summary, its notes and the prompt it comes with.
// A tip is no website, so the work has neither site nor screenshots.
func vibeDesignTips(doc *html.Node) *gallery {
	article := query(doc, "article.sheet-article")
	if article == nil {
		return nil
	}
	name := collapse(textOfNode(query(article, ".sheet-title")))
	var card *html.Node
	if u, err := url.Parse(attr(query(doc, `head link[rel="canonical"]`), "href")); err == nil && u.Path != "" {
		if link := query(doc, `.card .card-link[href="`+u.Path+`"]`); link != nil {
			card = link.Parent
		}
	}
	if issue, _, _ := strings.Cut(collapse(textOfNode(query(article, ".sheet-issue"))), " "); card == nil && issue != "" {
		card = query(doc, `.card[data-issue="`+issue+`"]`)
	}
	if name == "" || card == nil {
		return nil
	}
	// The issue's poster, a still of the demo at its fullest; the card's picture is the film's first frame, often bare.
	poster := attr(query(doc, `head meta[property="og:image"]`), "content")
	if poster == "" {
		poster = attr(query(card, "img"), "src")
	}
	if poster == "" {
		return nil
	}
	var video *string
	for _, s := range queryAll(card, "video source") {
		// The H.264 one, with its codec named or not: the other is AV1, which the reader cannot play.
		if kind := attr(s, "type"); filmType.MatchString(kind) && !otherCodec.MatchString(kind) {
			video = optional(attr(s, "src"))
			break
		}
	}
	var words strings.Builder
	words.WriteString(prose(textOfNode(query(article, ".sheet-summary"))))
	if notes := query(article, ".sheet-notes"); notes != nil {
		words.WriteString(innerHTML(notes))
	}
	for _, fold := range queryAll(article, ".sheet-fold") {
		if code := query(fold, "pre"); code != nil {
			words.WriteString("<h2>" + galleryQuote.Replace(collapse(textOfNode(query(fold, ".sheet-fold-title")))) + "</h2>" + outerHTML(code))
		}
	}
	return &gallery{html: words.String(), work: Work{Name: name, Facts: []Fact{}, Sections: []Shot{}, Poster: ptr(poster), Video: video}}
}

var (
	// recentItem is a Recent entry's address, /i/<id>-<slug>; recentFilm one size of its film, <width>x<height>.mp4.
	recentItem    = regexp.MustCompile(`^/i/([a-z0-9]+)-`)
	recentFilm    = regexp.MustCompile(`https://cdn\.recent\.design/items/([a-z0-9]+)/0/(\d+)x\d+\.mp4`)
	recentCreator = regexp.MustCompile(`creator:\$R\[\d+\]=\{id:"[^"]*",isVerified:![01],name:("(?:[^"\\]|\\.)*")`)
	recentSource  = regexp.MustCompile(`source:\$R\[\d+\]=\{id:"[^"]*",type:"[^"]*",url:("(?:[^"\\]|\\.)*")`)
	recentColours = regexp.MustCompile(`colours:\$R\[\d+\]=\[((?:\$R\[\d+\]=\{hex:"#[0-9a-fA-F]{6}",proportion:[\d.e-]+\},?)*)\]`)
	hexValue      = regexp.MustCompile(`hex:"(#[0-9a-fA-F]{6})"`)
	appLogo       = regexp.MustCompile(`^This is the logo of (.+?) app\.?$`)
)

// quoted is a string as a page's script data writes it, "" when it is not one.
func quoted(s string) string {
	var v string
	if json.Unmarshal([]byte(s), &v) != nil {
		return ""
	}
	return collapse(v)
}

// recentDesign reads a Recent (formerly Godly) entry: its film over its poster, its words, who made it, the post it
// was found in, and its palette. The page carries the entry's data in its scripts: the film in five sizes, of which the
// largest up to 1080 wide, the maker, the source and the colours.
func recentDesign(doc *html.Node, pageURL string) *gallery {
	u, err := web.ParseURL(pageURL, nil)
	if err != nil {
		return nil
	}
	m := recentItem.FindStringSubmatch(u.Pathname())
	if m == nil {
		return nil
	}
	id, own := m[1], "/items/"+m[1]+"/"
	name := collapse(strings.TrimSuffix(attr(query(doc, `head meta[property="og:title"]`), "content"), " — Recent"))
	var poster *string
	for _, v := range queryAll(doc, "video[poster]") {
		if p := attr(v, "poster"); strings.Contains(p, own) {
			poster = &p
			break
		}
	}
	// The entry's pictures, one for each of its media, from the picture that offers sizes (the other is a small one
	// blurred behind it): the first its poster when it has no film.
	var order []string
	pictures := map[string]string{}
	for _, img := range queryAll(doc, "img") {
		src, ok := bestSource(img)
		at := strings.Index(src, own)
		if !ok || at < 0 {
			continue
		}
		media, _, _ := strings.Cut(src[at+len(own):], "/")
		if _, seen := pictures[media]; !seen {
			order = append(order, media)
		} else if attr(img, "srcset") == "" {
			continue
		}
		pictures[media] = src
	}
	sections := []Shot{}
	for _, media := range order {
		switch {
		case poster == nil:
			poster = ptr(pictures[media])
		case media != "0" && len(sections) < 12:
			sections = append(sections, Shot{Image: ptr(pictures[media])})
		}
	}
	if name == "" || poster == nil {
		return nil
	}
	var data strings.Builder
	for _, s := range queryAll(doc, "script") {
		data.WriteString(textContent(s))
	}
	script := data.String()
	if at := strings.Index(script, `{id:"`+id+`",slug:`); at >= 0 {
		script = script[at:]
	}
	// The largest size up to 1080 wide, else the smallest above it.
	var video *string
	fits, over := 0, 0
	for _, f := range recentFilm.FindAllStringSubmatch(script, -1) {
		w, _ := strconv.Atoi(f[2])
		switch {
		case f[1] != id:
		case w <= 1080 && w > fits:
			video, fits = ptr(f[0]), w
		case w > 1080 && fits == 0 && (over == 0 || w < over):
			video, over = ptr(f[0]), w
		}
	}
	// Else the page's film of the entry's own item, known by its address as its pictures are: the others are related items'.
	if video == nil {
		for _, v := range queryAll(doc, "video[src]") {
			if src := attr(v, "src"); strings.Contains(src, own) {
				video = &src
				break
			}
		}
	}
	var designer, site *string
	if c := recentCreator.FindStringSubmatch(script); c != nil {
		designer = optional(quoted(c[1]))
	}
	if s := recentSource.FindStringSubmatch(script); s != nil && httpPrefix.MatchString(quoted(s[1])) {
		site = withoutTracking(quoted(s[1]))
	}
	facts := []Fact{}
	if c := recentColours.FindStringSubmatch(script); c != nil {
		var palette []string
		for _, h := range hexValue.FindAllStringSubmatch(c[1], -1) {
			palette = append(palette, strings.ToUpper(h[1]))
		}
		if palette = unique(palette); len(palette) > 0 {
			facts = append(facts, Fact{Label: "配色", Values: palette[:min(12, len(palette))]})
		}
	}
	return &gallery{html: prose(attr(query(doc, `head meta[name="description"]`), "content")),
		work: Work{Name: name, Designer: designer, Site: site, Host: hostOf(site), Facts: facts, Sections: sections, Poster: poster, Video: video}}
}

// sixtyFPS reads a 60fps shot: its recording (the page's first, the shot's own; the rest are other shots') over its
// poster, the shot's words and the app it was recorded from.
func sixtyFPS(doc *html.Node) *gallery {
	name := collapse(textOfNode(query(doc, "h1")))
	film := query(doc, "video")
	if name == "" || film == nil {
		return nil
	}
	poster := attr(film, "poster")
	video := attr(query(film, "source"), "src")
	if poster == "" || video == "" {
		return nil
	}
	// The shot's words: the first paragraph of some length after its name.
	var words string
	after := false
	for _, n := range queryAll(doc, "h1, p") {
		if n.Data == "h1" {
			after = true
		} else if t := collapse(textContent(n)); after && len([]rune(t)) >= 40 {
			words = t
			break
		}
	}
	var app *string
	if m := appLogo.FindStringSubmatch(attr(query(doc, `img[alt^="This is the logo of "]`), "alt")); m != nil {
		app = optional(collapse(m[1]))
	}
	return &gallery{html: prose(words), work: Work{Name: name, Designer: app, Facts: []Fact{}, Sections: []Shot{}, Poster: ptr(poster), Video: ptr(video)}}
}

var (
	rebrandItem  = regexp.MustCompile(`^/rebrand/([^/?#]+)/?$`)
	rebrandFaces = regexp.MustCompile(`colors and (.+?) typography in use`)
)

// rebrand is a Rebrand Gallery entry as its page's data gives it.
type rebrand struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Media       string `json:"media"`
	OgURL       string `json:"ogUrl"`
	Agency      struct {
		Name string `json:"name"`
	} `json:"agency"`
	Company struct {
		Website string `json:"website"`
	} `json:"company"`
	Shots []struct {
		Name              string `json:"name"`
		FullResolutionURL string `json:"fullResolutionUrl"`
		PreviewURL        string `json:"previewUrl"`
		MediaKind         string `json:"mediaKind"`
		Image             struct {
			Asset struct {
				URL string `json:"url"`
			} `json:"asset"`
		} `json:"image"`
		Color []struct {
			Hex  string `json:"hex"`
			Name string `json:"name"`
		} `json:"color"`
	} `json:"shots"`
}

// rebrandGallery reads a Rebrand Gallery entry from the data its page streams: the reveal film over its still, the
// shots it shows for free with their names, their colours as the palette, the studio, the brand's own site, the
// description, and the typefaces its summary names. The same entry is named elsewhere in the data with less (a shot's
// parent): the one with the film or the shots is the entry.
func rebrandGallery(doc *html.Node, pageURL string) *gallery {
	u, err := web.ParseURL(pageURL, nil)
	if err != nil {
		return nil
	}
	m := rebrandItem.FindStringSubmatch(u.Pathname())
	if m == nil {
		return nil
	}
	data, mark := flight(doc), `"_id":"rebrand-`+m[1]+`"`
	var r rebrand
	found := false
	for at := 0; !found; {
		i := strings.Index(data[at:], mark)
		if i < 0 {
			return nil
		}
		i += at
		at = i + len(mark)
		if open := strings.LastIndex(data[:i], "{"); open >= 0 {
			var v rebrand
			if json.NewDecoder(strings.NewReader(data[open:])).Decode(&v) == nil && collapse(v.Name) != "" && (v.Media != "" || len(v.Shots) > 0) {
				r, found = v, true
			}
		}
	}
	sections := []Shot{}
	var palette []string
	for _, sh := range r.Shots {
		src := cmpOr(sh.FullResolutionURL, sh.PreviewURL)
		if sh.MediaKind == "video" { // its film's still: the strip holds pictures
			src = cmpOr(sh.Image.Asset.URL, sh.PreviewURL)
		}
		if httpPrefix.MatchString(src) && len(sections) < 12 {
			sections = append(sections, Shot{Name: collapse(sh.Name), Image: ptr(src)})
		}
		// A shot's colours are the gallery's colour words, each with a stock value rather than the brand's own: the
		// words are given, and the work's first screen tells the values.
		for _, c := range sh.Color {
			palette = append(palette, cmpOr(collapse(c.Name), strings.ToUpper(c.Hex)))
		}
	}
	var poster *string
	switch {
	case httpPrefix.MatchString(r.OgURL):
		poster = ptr(r.OgURL)
	case len(sections) > 0:
		poster, sections = sections[0].Image, sections[1:]
	default:
		return nil
	}
	facts := []Fact{}
	if palette = slices.DeleteFunc(unique(palette), func(c string) bool { return c == "" }); len(palette) > 0 {
		facts = append(facts, Fact{Label: "配色", Values: palette[:min(12, len(palette))]})
	}
	if f := rebrandFaces.FindStringSubmatch(attr(query(doc, `head meta[property="og:description"]`), "content")); f != nil && f[1] != "custom" {
		var faces []string
		for _, face := range strings.Split(strings.ReplaceAll(f[1], " and ", ", "), ",") {
			if face = collapse(face); face != "" {
				faces = append(faces, face)
			}
		}
		facts = append(facts, Fact{Label: "字体", Values: faces})
	}
	var site *string
	if httpPrefix.MatchString(r.Company.Website) {
		site = withoutTracking(r.Company.Website)
	}
	return &gallery{html: prose(r.Description), work: Work{Name: collapse(r.Name), Designer: optional(collapse(r.Agency.Name)), Site: site, Host: hostOf(site),
		Facts: facts, Sections: sections, Poster: poster, Video: optional(r.Media)}}
}

// WorkData is where a gallery that draws its entry pages with scripts keeps the entry's data, read in place of the
// page: The FWA's winner at /w/<slug> is /api/winners/<slug>. "" for any other page.
func WorkData(pageURL string) string {
	u, err := web.ParseURL(pageURL, nil)
	if err != nil || strings.TrimPrefix(u.Hostname(), "www.") != "thefwa.com" {
		return ""
	}
	m := fwaWinner.FindStringSubmatch(u.Pathname())
	if m == nil {
		return ""
	}
	return u.Scheme + "://" + u.Hostname() + "/api/winners/" + m[1]
}

// galleryData reads an entry's data (WorkData) into a work; nil when page is not one.
func galleryData(page, pageURL string) *gallery {
	u, err := web.ParseURL(pageURL, nil)
	if err != nil || strings.TrimPrefix(u.Hostname(), "www.") != "thefwa.com" || !fwaData.MatchString(u.Pathname()) {
		return nil
	}
	return fwa(page)
}

// fwa reads an FWA winner's data: its pictures, the first the work's first screen, its site, credits and description,
// its category, award and jury; its film, on YouTube or Vimeo, which the reader cannot play, is its poster with the
// film's own page.
func fwa(data string) *gallery {
	var w struct {
		Title       string   `json:"title"`
		ProjectURL  string   `json:"project_url"`
		Description string   `json:"description"`
		Images      []string `json:"images"`
		VideoURL    string   `json:"video_url"`
		VideoPoster string   `json:"video_poster"`
		Category    string   `json:"category"`
		AwardedOn   string   `json:"awarded_on"`
		Credits     []struct {
			Name string `json:"name"`
		} `json:"credits"`
		Jury *struct {
			Pct float64 `json:"pct"`
		} `json:"jury"`
		AI *struct {
			Score   float64 `json:"score"`
			Verdict string  `json:"verdict"`
		} `json:"ai"`
	}
	if json.Unmarshal([]byte(data), &w) != nil || collapse(w.Title) == "" {
		return nil
	}
	var pictures []string
	for _, key := range w.Images {
		if key = strings.TrimPrefix(key, "/"); key != "" && !strings.Contains(key, "..") {
			pictures = append(pictures, "/img/"+key+"?w=1600")
		}
	}
	if len(pictures) == 0 && httpPrefix.MatchString(w.VideoPoster) {
		pictures = append(pictures, w.VideoPoster)
	}
	if len(pictures) == 0 {
		return nil
	}
	// Each picture as the page names it ("Image 2").
	sections := []Shot{}
	for i, p := range pictures[1:] {
		if len(sections) < 12 {
			sections = append(sections, Shot{Name: "Image " + strconv.Itoa(i+2), Image: ptr(p)})
		}
	}
	if u, err := url.Parse(w.VideoURL); err == nil && httpPrefix.MatchString(w.VideoURL) && httpPrefix.MatchString(w.VideoPoster) && len(pictures) > 1 {
		film := w.VideoURL
		if link, _ := embedTarget(u); link != "" {
			film = link
		}
		sections = append(sections, Shot{Name: "Film", Image: ptr(w.VideoPoster), Film: ptr(film)})
	}
	facts := []Fact{}
	if c := collapse(w.Category); c != "" {
		facts = append(facts, Fact{Label: "类别", Values: []string{c}})
	}
	var awards []string
	if d := collapse(w.AwardedOn); d != "" {
		awards = append(awards, "FWA winner · "+d)
	}
	if w.Jury != nil && w.Jury.Pct > 0 {
		awards = append(awards, "Jury "+strconv.FormatFloat(w.Jury.Pct, 'f', -1, 64)+"% yes")
	}
	// Its first-pass critic's score; its verdict is the gallery's words.
	verdict := ""
	if w.AI != nil && w.AI.Score > 0 {
		awards = append(awards, "FWAi "+strconv.FormatFloat(w.AI.Score, 'f', -1, 64))
		if v := collapse(w.AI.Verdict); v != "" {
			verdict = "FWAi: " + v
		}
	}
	if len(awards) > 0 {
		facts = append(facts, Fact{Label: "荣誉", Values: awards})
	}
	var credits []string
	for _, c := range w.Credits {
		if n := collapse(c.Name); n != "" {
			credits = append(credits, n)
		}
	}
	var site *string
	if httpPrefix.MatchString(w.ProjectURL) {
		site = withoutTracking(w.ProjectURL)
	}
	return &gallery{html: prose(w.Description, verdict), work: Work{Name: collapse(w.Title), Designer: optional(strings.Join(unique(credits), "、")),
		Site: site, Host: hostOf(site), Facts: facts, Sections: sections, Poster: ptr(pictures[0]), PosterName: "Image 1"}}
}

var maxiBestOfItem = regexp.MustCompile(`^/websites/(\d+)-`)

// addedOn is Landingfolio's date an entry was added, its words run together as the page sets them ("Nov 2026added").
var addedOn = regexp.MustCompile(`(?i)^(.+?)\s*added$`)

// maxiBestOf reads a MaxiBestOf entry from the data its page carries: the site's first screen on a desktop, then on a
// phone, then its sections with their names; the site, its description, typefaces with their foundries, stack, palette
// with its colours' names, the colours measured on the site by share, its tags, and who made it.
// The same site is named elsewhere in the data with less (a section's parent): the one with its address is the entry.
func maxiBestOf(doc *html.Node, pageURL string) *gallery {
	u, err := web.ParseURL(pageURL, nil)
	if err != nil {
		return nil
	}
	m := maxiBestOfItem.FindStringSubmatch(u.Pathname())
	data := query(doc, `script[id="__NUXT_DATA__"]`)
	if m == nil || data == nil {
		return nil
	}
	id, _ := strconv.Atoi(m[1])
	var o map[string]any
	for _, x := range NuxtObjects(outerHTML(data)) {
		if n, _ := x["id"].(float64); int(n) == id && x["published_at"] != nil {
			if _, ok := x["url"].(string); ok {
				o = x
				break
			}
		}
	}
	title, _ := o["title"].(string)
	if collapse(title) == "" {
		return nil
	}
	own := u.Scheme + "://" + u.Hostname() + "/api/websites/" + m[1] + "/preview"
	sections := []Shot{}
	if mobile, _ := o["image_mobile_preview"].(string); strings.HasPrefix(mobile, "/api/websites/"+m[1]+"/") {
		sections = append(sections, Shot{Name: "Mobile", Image: ptr(u.Scheme + "://" + u.Hostname() + mobile)})
	}
	list := func(key string) []map[string]any {
		var out []map[string]any
		items, _ := o[key].([]any)
		for _, x := range items {
			if v, ok := x.(map[string]any); ok {
				out = append(out, v)
			}
		}
		return out
	}
	names := func(key, field string) []string {
		var out []string
		for _, v := range list(key) {
			if s, _ := v[field].(string); collapse(s) != "" {
				out = append(out, collapse(s))
			}
		}
		return unique(out)
	}
	// Each section under the kind the page labels it with ("Feature"), then its own name.
	for _, s := range list("sections") {
		if file, _ := s["image"].(string); file != "" && !strings.Contains(file, "/") && len(sections) < 24 {
			name, _ := s["name"].(string)
			name = collapse(name)
			kinds, _ := s["categories"].([]any)
			for _, k := range kinds {
				if k, ok := k.(map[string]any); ok {
					if c, _ := k["category"].(map[string]any); c != nil {
						if kind, _ := c["name"].(string); collapse(kind) != "" && !strings.EqualFold(collapse(kind), name) {
							name = collapse(kind) + ": " + name
						}
					}
				}
				break
			}
			sections = append(sections, Shot{Name: strings.TrimSuffix(name, ": "), Image: ptr("https://assets.maxibestof.one/cdn-cgi/image/width=1400,quality=80,format=auto/sections/" + file)})
		}
	}
	facts := []Fact{}
	// Each typeface with its foundry, as the page credits it.
	var faces []string
	for _, f := range list("fonts") {
		name, _ := f["name"].(string)
		if name = collapse(name); name == "" {
			continue
		}
		if by, _ := f["profile"].(map[string]any); by != nil {
			if foundry, _ := by["fullname"].(string); collapse(foundry) != "" {
				name += " (" + collapse(foundry) + ")"
			}
		}
		faces = append(faces, name)
	}
	if faces = unique(faces); len(faces) > 0 {
		facts = append(facts, Fact{Label: "字体", Values: faces})
	}
	if stack := names("technologies", "name"); len(stack) > 0 {
		facts = append(facts, Fact{Label: "技术", Values: stack})
	}
	// The palette with the names the page gives its colours; then the colours the page measured on the site, by share.
	named := map[string]string{}
	if entry, _ := o["color_palette_entry"].(map[string]any); entry != nil {
		colors, _ := entry["colors"].([]any)
		for _, c := range colors {
			if c, ok := c.(map[string]any); ok {
				hex, _ := c["hex"].(string)
				name, _ := c["name"].(string)
				named[strings.ToUpper(strings.TrimPrefix(hex, "#"))] = collapse(name)
			}
		}
	}
	var palette []string
	for _, h := range names("color_palette", "hex") {
		hex := strings.ToUpper(strings.TrimPrefix(h, "#"))
		if n := named[hex]; n != "" {
			palette = append(palette, "#"+hex+" ("+n+")")
		} else {
			palette = append(palette, "#"+hex)
		}
	}
	if len(palette) > 0 {
		facts = append(facts, Fact{Label: "配色", Values: palette[:min(12, len(palette))]})
	}
	// The data holds more than one measure in a row; the first, the whole page's, ends where a colour comes again.
	var usage []string
	seen := map[string]bool{}
	for _, c := range list("website_colors") {
		hex, _ := c["color"].(string)
		share, _ := c["usage"].(float64)
		if hex = strings.ToUpper(strings.TrimPrefix(hex, "#")); hex == "" || seen[hex] {
			break
		}
		seen[hex] = true
		if share >= 0.1 && len(usage) < 8 {
			usage = append(usage, "#"+hex+" "+strconv.FormatFloat(share, 'f', 1, 64)+"%")
		}
	}
	if len(usage) > 0 {
		facts = append(facts, Fact{Label: "颜色占比", Values: usage})
	}
	if kinds := names("tags", "name"); len(kinds) > 0 {
		facts = append(facts, Fact{Label: "类别", Values: kinds})
	}
	var site *string
	if s, _ := o["url"].(string); httpPrefix.MatchString(s) {
		site = withoutTracking(s)
	}
	description, _ := o["description"].(string)
	// The caption the page gives its palette ("Blueprint’s grey and black color palette"), the gallery's words too.
	caption := ""
	for _, sp := range queryAll(doc, "a span") {
		if t := collapse(textOfNode(sp)); strings.HasSuffix(strings.ToLower(t), "color palette") {
			caption = t
			break
		}
	}
	return &gallery{html: prose(description, caption), work: Work{Name: collapse(title), Designer: optional(strings.Join(names("profiles", "fullname"), "、")),
		Site: site, Host: hostOf(site), Facts: facts, Sections: sections, Poster: ptr(own + "?width=1400")}}
}

// landingfolio reads a Landingfolio entry: the whole page in one long screenshot (the reader shows it screen by
// screen), the picture the site shares on social media, the site, its description and palette.
func landingfolio(doc *html.Node) *gallery {
	name := collapse(textOfNode(query(doc, `h1[data-testid="post-title"]`)))
	shot, _, _ := strings.Cut(attr(query(doc, `img[data-testid="post-screenshot"]`), "src"), "?")
	if name == "" || !httpPrefix.MatchString(shot) {
		return nil
	}
	sections := []Shot{}
	if og, _, _ := strings.Cut(attr(query(doc, `a[data-testid="post-og-thumb"] img`), "src"), "?"); httpPrefix.MatchString(og) {
		sections = append(sections, Shot{Name: cmpOr(collapse(textOfNode(query(doc, "#og-images h2"))), "OG Image"), Image: ptr(og + "?q=75&auto=format&w=1600")})
	}
	facts := []Fact{}
	var palette []string
	for _, s := range queryAll(doc, `a[data-testid="post-og-thumb"] + div span[style]`) {
		if m := backgroundHex.FindStringSubmatch(attr(s, "style")); m != nil {
			palette = append(palette, strings.ToUpper(m[1]))
		}
	}
	if palette = unique(palette); len(palette) > 0 {
		facts = append(facts, Fact{Label: "配色", Values: palette[:min(12, len(palette))]})
	}
	if kinds := unique(texts(queryAll(doc, `dl + div a[href^="/inspiration/landing-page/"]`))); len(kinds) > 0 {
		facts = append(facts, Fact{Label: "类别", Values: kinds})
	}
	// When it was added, as the page dates it ("Nov 2026 added").
	for _, dd := range queryAll(doc, "dl dd") {
		if m := addedOn.FindStringSubmatch(collapse(textOfNode(dd))); m != nil {
			facts = append(facts, Fact{Label: "收录", Values: []string{m[1]}})
		}
	}
	// The site's own headline, as the page quotes it.
	headline := ""
	for _, f := range queryAll(doc, "figure") {
		if strings.EqualFold(collapse(textOfNode(query(f, "figcaption"))), "their headline") {
			if q := collapse(textOfNode(query(f, "blockquote"))); q != "" {
				headline = "Their headline: " + q
			}
		}
	}
	// The site's link preview as the page shows it: its title and description.
	preview := ""
	if card := query(doc, "#og-images .border-l-4"); card != nil {
		if ps := texts(queryAll(card, "p")); len(ps) >= 3 {
			preview = "Link preview: " + ps[1] + ". " + ps[2]
		}
	}
	site := visit(query(doc, `a[data-testid="post-url"]`))
	return &gallery{html: prose(textOfNode(query(doc, `p[data-testid="post-description"]`)), headline, preview),
		work: Work{Name: name, Site: site, Host: hostOf(site), Facts: facts, Sections: sections, Poster: ptr(shot),
			PosterName: collapse(textOfNode(query(doc, "#full-page h2")))}}
}
