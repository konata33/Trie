package extract

import (
	"encoding/json"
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
// by screen), the other pages it shows, the site, the description and the typefaces named on the page. Its recording
// is refused to readers, so the work has none.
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
	// The typefaces the page names, not the families they fall back to.
	var faces []string
	for _, a := range queryAll(doc, `a[href^="/typeface/"]`) {
		if m := typeface.FindStringSubmatch(attr(a, "href")); m != nil && m[1] != "sans-serif" && m[1] != "serif" && m[1] != "monospace" && !strings.HasPrefix(m[1], "collection-") {
			faces = append(faces, collapse(textContent(a)))
		}
	}
	facts := []Fact{}
	if faces = slices.DeleteFunc(unique(faces), func(f string) bool { return f == "" }); len(faces) > 0 {
		facts = append(facts, Fact{Label: "字体", Values: faces})
	}
	flightValue(data, "postDescription", &description)
	return &gallery{html: prose(description), work: Work{Name: collapse(name), Site: link, Host: hostOf(link), Facts: facts, Sections: sections,
		Poster: picture(home)}}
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

// landBook reads a Land-book entry: the sections cut from its full-page screenshot, top to bottom, the first (the hero)
// as the work's first screen; an entry not cut into sections has the whole page as its first screen (the reader shows
// it screen by screen). Its motion preview, when it has one, is the recording; then the site, the palette and the
// platform it is built on.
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
	if len(cuts) > 0 {
		poster = cuts[0].shot.Image
		for _, c := range cuts[1:] {
			if len(sections) < 12 {
				sections = append(sections, c.shot)
			}
		}
	} else if page, ok := bestSource(query(doc, ".website-img-container .position-relative > img")); ok && page != "" {
		poster = &page
	}
	if name == "" || poster == nil {
		return nil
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
	// Its leading colours, as many as the other galleries give: ten would leave no room for their values on the band.
	if palette = unique(palette); len(palette) > 0 {
		facts = append(facts, Fact{Label: "配色", Values: palette[:min(6, len(palette))]})
	}
	var platforms []string
	for _, a := range queryAll(doc, `a[aria-label^="Filter websites by platform: "]`) {
		platforms = append(platforms, collapse(strings.TrimPrefix(attr(a, "aria-label"), "Filter websites by platform: ")))
	}
	site := visit(query(doc, `a[aria-label="Visit website"]`))
	return &gallery{work: Work{Name: name, Site: site, Host: hostOf(site), BuiltWith: optional(strings.Join(unique(platforms), "、")),
		Facts: facts, Sections: sections, Poster: poster, Video: video}}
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
	designers := unique(texts(queryAll(doc, ".meta-credits-list li a")))
	return &gallery{work: Work{Name: name, Designer: optional(strings.Join(designers, "、")), Site: site, Host: hostOf(site),
		Facts: []Fact{}, Sections: sections, Poster: ptr(desktop)}}
}

// saasLandingPage reads a SaaS Landing Page entry: the whole page in one long screenshot, the product's description,
// its typefaces, palette and stack.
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
		}
	}
	facts = slices.DeleteFunc(facts, func(f Fact) bool { return len(f.Values) == 0 })
	site := visit(query(article, `a[id^="ext-link-"]`))
	return &gallery{html: prose(texts(queryAll(article, "h1 + .text-sm p"))...),
		work: Work{Name: name, Site: site, Host: hostOf(site), Facts: facts, Sections: []Shot{}, Poster: ptr(shot)}}
}

// vibeDesignTips reads a Vibe Design Tips issue: its demo's recording, from the issue's own card in the list every page
// carries, over the issue's poster, and the tip: its summary, its notes and the prompt it comes with.
// A tip is no website, so the work has neither site nor screenshots.
func vibeDesignTips(doc *html.Node) *gallery {
	article := query(doc, "article.sheet-article")
	if article == nil {
		return nil
	}
	name := collapse(textOfNode(query(article, ".sheet-title")))
	issue, _, _ := strings.Cut(collapse(textOfNode(query(article, ".sheet-issue"))), " ")
	card := query(doc, `.card[data-issue="`+issue+`"]`)
	if name == "" || issue == "" || card == nil {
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
		// The H.264 one: the other is AV1, which the reader cannot play.
		if attr(s, "type") == "video/mp4" {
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
	if video == nil {
		video = optional(attr(query(doc, "video[src]"), "src"))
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
			facts = append(facts, Fact{Label: "配色", Values: palette[:min(6, len(palette))]})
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
			Hex string `json:"hex"`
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
		for _, c := range sh.Color {
			palette = append(palette, strings.ToUpper(c.Hex))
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
	if palette = slices.DeleteFunc(unique(palette), func(h string) bool { return !strings.HasPrefix(h, "#") }); len(palette) > 0 {
		facts = append(facts, Fact{Label: "配色", Values: palette[:min(6, len(palette))]})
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

// fwa reads an FWA winner's data: its pictures, the first the work's first screen, its site, credits and description.
// Its film is on Vimeo, which the reader cannot play, so the work has no recording.
func fwa(data string) *gallery {
	var w struct {
		Title       string   `json:"title"`
		ProjectURL  string   `json:"project_url"`
		Description string   `json:"description"`
		Images      []string `json:"images"`
		VideoPoster string   `json:"video_poster"`
		Credits     []struct {
			Name string `json:"name"`
		} `json:"credits"`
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
	sections := []Shot{}
	for _, p := range pictures[1:] {
		if len(sections) < 12 {
			sections = append(sections, Shot{Image: ptr(p)})
		}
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
	return &gallery{html: prose(w.Description), work: Work{Name: collapse(w.Title), Designer: optional(strings.Join(unique(credits), "、")),
		Site: site, Host: hostOf(site), Facts: []Fact{}, Sections: sections, Poster: ptr(pictures[0])}}
}

var maxiBestOfItem = regexp.MustCompile(`^/websites/(\d+)-`)

// maxiBestOf reads a MaxiBestOf entry from the data its page carries: the site's first screen on a desktop, then on a
// phone, then its sections with their names; the site, its description, typefaces, stack, palette and who made it.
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
	for _, s := range list("sections") {
		if file, _ := s["image"].(string); file != "" && !strings.Contains(file, "/") && len(sections) < 12 {
			name, _ := s["name"].(string)
			sections = append(sections, Shot{Name: collapse(name), Image: ptr("https://assets.maxibestof.one/cdn-cgi/image/width=1400,quality=80,format=auto/sections/" + file)})
		}
	}
	facts := []Fact{}
	if faces := names("fonts", "name"); len(faces) > 0 {
		facts = append(facts, Fact{Label: "字体", Values: faces})
	}
	if stack := names("technologies", "name"); len(stack) > 0 {
		facts = append(facts, Fact{Label: "技术", Values: stack})
	}
	var palette []string
	for _, h := range names("color_palette", "hex") {
		palette = append(palette, "#"+strings.ToUpper(strings.TrimPrefix(h, "#")))
	}
	if len(palette) > 0 {
		facts = append(facts, Fact{Label: "配色", Values: palette[:min(6, len(palette))]})
	}
	var site *string
	if s, _ := o["url"].(string); httpPrefix.MatchString(s) {
		site = withoutTracking(s)
	}
	description, _ := o["description"].(string)
	return &gallery{html: prose(description), work: Work{Name: collapse(title), Designer: optional(strings.Join(names("profiles", "fullname"), "、")),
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
		sections = append(sections, Shot{Name: "OG Image", Image: ptr(og + "?q=75&auto=format&w=1200")})
	}
	facts := []Fact{}
	var palette []string
	for _, s := range queryAll(doc, `a[data-testid="post-og-thumb"] + div span[style]`) {
		if m := backgroundHex.FindStringSubmatch(attr(s, "style")); m != nil {
			palette = append(palette, strings.ToUpper(m[1]))
		}
	}
	if palette = unique(palette); len(palette) > 0 {
		facts = append(facts, Fact{Label: "配色", Values: palette[:min(6, len(palette))]})
	}
	site := visit(query(doc, `a[data-testid="post-url"]`))
	return &gallery{html: prose(textOfNode(query(doc, `p[data-testid="post-description"]`))),
		work: Work{Name: name, Site: site, Host: hostOf(site), Facts: facts, Sections: sections, Poster: ptr(shot + "?q=80&auto=format&w=1440")}}
}
