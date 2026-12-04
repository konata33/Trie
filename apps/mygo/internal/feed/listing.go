package feed

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"trie/internal/extract"
	"trie/internal/fetch"
	"trie/internal/library"
	"trie/internal/web"

	"golang.org/x/net/html"
)

var (
	issueNumber  = regexp.MustCompile(`^\d+$`)
	titleTagline = regexp.MustCompile(` [—–|-] |: `)
	// A Recent entry in the data its list page carries: {id:"…",slug:"…",title:"…",format:…, then its poster and when
	// it was published, in milliseconds.
	recentEntry     = regexp.MustCompile(`\{id:"([a-z0-9]+)",slug:"([a-z0-9-]*)",title:("(?:[^"\\]|\\.)*"),format:`)
	recentPoster    = regexp.MustCompile(`poster:\$R\[\d+\]=\{key:"[^"]*",url:"(https://[^"]+)"`)
	recentPicture   = regexp.MustCompile(`url:"(https://cdn\.recent\.design/items/[a-z0-9]+/0/image/[^"]+)"`)
	recentPublished = regexp.MustCompile(`publishedAt:(\d{12,14})\b`)
	codropsDay      = regexp.MustCompile(`/codrops/(\d{4})/(\d{2})/(\d{2})/`)
	srcsetWidth     = regexp.MustCompile(`(\S+)\s+(\d+)w`)
	maxiBestOfPage  = regexp.MustCompile(`^/websites/\d+-[^/?#]+$`)
)

// listed is an entry a site's own list shows: its page, its name, its picture and, when the list says, when it came.
type listed struct{ url, title, picture, at string }

// Listing reads the page of a site that offers no feed but lists its entries itself, newest first, as that site's
// feed: Vibe Design Tips' issues, Recent's entries, 60fps' shots, Codrops' posts (its feed refuses readers), Rebrand
// Gallery's rebrands, the sites of an Awwwards category (its feed has the Sites of the Day alone), The Brand
// Identity's projects, Grilli Type's projects in use, Type Today's journal, TYPE01's posts (the data its WordPress
// serves for them, whose feed carries no pictures), the sites of a Land-book, Lapa Ninja or MaxiBestOf category (their
// feeds have every category at once) and Landingfolio's landing pages. ok is false for any other page. An entry is
// dated when its list dates it.
func Listing(page, pageURL string) (feed library.ParsedFeed, ok bool) {
	u, err := fetch.PublicURL(pageURL)
	if err != nil || len(page) > 5*1024*1024 {
		return library.ParsedFeed{}, false
	}
	base, doc := u.Href(), document(page)
	var items []listed
	switch strings.TrimPrefix(u.Hostname(), "www.") {
	case "vibedesign.tips":
		items = vibeDesignIssues(doc)
	case "recent.design":
		items = recentEntries(page)
	case "60fps.design":
		items = sixtyFPSShots(doc)
	case "tympanus.net":
		items = codropsPosts(doc)
	case "rebrand.gallery":
		items = rebrandEntries(page)
	case "awwwards.com":
		items = awwwardsSites(doc)
	case "the-brandidentity.com":
		items = brandIdentityProjects(page)
	case "grillitype.com":
		items = grilliInUse(page)
	case "type.today":
		items = typeTodayPosts(doc)
	case "type-01.com":
		items = type01Posts(page)
	case "land-book.com":
		items = landBookSites(doc)
	case "lapa.ninja":
		items = lapaNinjaPosts(doc)
	case "maxibestof.one":
		items = maxiBestOfSites(doc)
	case "landingfolio.com":
		items = landingfolioPosts(doc)
	}
	if len(items) == 0 {
		return library.ParsedFeed{}, false
	}
	title, description := "", ""
	if h := head(doc); h != nil {
		for _, m := range elements(h, "meta") {
			switch {
			case value(m, "property") == "og:site_name":
				title = plain(value(m, "content"))
			case value(m, "name") == "description":
				description = plain(value(m, "content"))
			}
		}
	}
	// Else the page's own title, before its tagline: "Recent — Design Inspiration", "60fps: UI animations…".
	if title == "" {
		if t := elements(doc, "title"); len(t) > 0 {
			title = plain(titleTagline.Split(text(t[0]), 2)[0])
		}
	}
	if title == "" {
		title = u.Hostname()
	}
	articles := []library.FeedEntry{}
	seen := map[string]bool{}
	for _, it := range items {
		at := address(it.url, base)
		if at == nil {
			continue
		}
		id, err := CanonicalFeedURL(*at)
		if err != nil || seen[id] {
			continue
		}
		seen[id] = true
		picture := address(it.picture, base)
		var body *library.FeedBody
		if picture != nil {
			h := `<img src="` + html.EscapeString(*picture) + `" alt="">`
			sum := sha256.Sum256([]byte("summary" + *at + h))
			body = &library.FeedBody{HTML: h, Kind: "summary", BaseURL: at, FeedURL: base, Version: hex.EncodeToString(sum[:])}
		}
		articles = append(articles, library.FeedEntry{ID: id, URL: *at, Title: it.title, Authors: []string{}, Aliases: []string{}, PublishedAt: feedDate(it.at),
			BodyStatus: "not_extracted", VerificationLabel: "来自网站自己的列表", FeedBody: body, Image: library.MaybeString{Set: true, Value: picture}})
	}
	if len(articles) == 0 {
		return library.ParsedFeed{}, false
	}
	return library.ParsedFeed{FeedURL: base, HomeURL: base, Title: title, Articles: articles, FetchedAt: web.Now(), Warnings: []string{},
		Description: library.MaybeString{Set: true, Value: SelfDescription(description, title)}}, true
}

// vibeDesignIssues are the issues Vibe Design Tips lists, each a card linking to the issue, with its name and the
// first frame of its demo.
func vibeDesignIssues(doc *html.Node) []listed {
	var out []listed
	for _, a := range elements(doc, "a") {
		if !words(value(a, "class"), "card-link") {
			continue
		}
		it := listed{url: value(a, "href")}
		for _, s := range elements(a, "span") {
			if words(value(s, "class"), "card-title") {
				it.title = plain(text(s))
			}
		}
		// An issue's poster, a still of its demo at its fullest, which its own page declares; the card's picture is
		// the film's first frame, often bare.
		if a.Parent != nil && issueNumber.MatchString(value(a.Parent, "data-issue")) {
			it.picture = "/assets/posters/" + value(a.Parent, "data-issue") + ".jpg"
		} else if imgs := elements(a, "img"); len(imgs) > 0 {
			it.picture = value(imgs[0], "src")
		}
		if it.url != "" && it.title != "" {
			out = append(out, it)
		}
	}
	return out
}

// recentEntries are the entries Recent lists, read from the data its page carries: each one's page, name, poster (or
// its picture, when it has no film) and when it was published.
func recentEntries(page string) []listed {
	starts := recentEntry.FindAllStringSubmatchIndex(page, -1)
	var out []listed
	for i, m := range starts {
		end := len(page)
		if i+1 < len(starts) {
			end = starts[i+1][0]
		}
		span := page[m[0]:end]
		var title string
		if json.Unmarshal([]byte(page[m[6]:m[7]]), &title) != nil {
			continue
		}
		it := listed{url: "/i/" + page[m[2]:m[3]] + "-" + page[m[4]:m[5]], title: plain(title)}
		if p := recentPoster.FindStringSubmatch(span); p != nil {
			it.picture = p[1]
		} else if p := recentPicture.FindStringSubmatch(span); p != nil {
			it.picture = p[1]
		}
		if p := recentPublished.FindStringSubmatch(span); p != nil {
			if ms, err := strconv.ParseInt(p[1], 10, 64); err == nil {
				it.at = time.UnixMilli(ms).UTC().Format(time.RFC3339)
			}
		}
		if it.title != "" {
			out = append(out, it)
		}
	}
	return out
}

// sixtyFPSShots are the shots 60fps lists, each a post with its recording's poster and a link to the shot by its
// name. The page repeats its list for each width it lays out for; the shots stay once.
func sixtyFPSShots(doc *html.Node) []listed {
	var out []listed
	for _, post := range elements(doc, "div") {
		if value(post, "data-framer-name") != "Post" {
			continue
		}
		var it listed
		// The shot's name is on its own link; a link round its film says nothing.
		for _, a := range elements(post, "a") {
			if href := value(a, "href"); strings.HasPrefix(href, "./shots/") && !strings.HasPrefix(href, "./shots/filter") {
				if title := plain(text(a)); title != "" {
					it.url, it.title = href, title
					break
				}
			}
		}
		if videos := elements(post, "video"); len(videos) > 0 {
			it.picture = value(videos[0], "poster")
		}
		if it.url != "" && it.title != "" {
			out = append(out, it)
		}
	}
	return out
}

// codropsPosts are the posts Codrops lists on its front page or on a section's page (a category's or a tag's): each
// one's page and name from its title, its featured picture (the largest size up to 1600 wide) and its day, which its
// address carries.
func codropsPosts(doc *html.Node) []listed {
	var out []listed
	for _, post := range elements(doc, "article") {
		var it listed
		archive := words(value(post, "class"), "ct-box--archive") // a section's page, its titles bare
		for _, h := range elements(post, "h2") {
			if links := elements(h, "a"); (archive || words(value(h, "class"), "ct-latest-title")) && len(links) > 0 && it.url == "" {
				it.url, it.title = value(links[0], "href"), plain(text(links[0]))
			}
		}
		if imgs := elements(post, "img"); len(imgs) > 0 {
			it.picture = value(imgs[0], "src")
			best := 0
			for _, m := range srcsetWidth.FindAllStringSubmatch(value(imgs[0], "srcset"), -1) {
				if w, _ := strconv.Atoi(m[2]); w <= 1600 && w > best {
					it.picture, best = strings.TrimPrefix(m[1], ","), w
				}
			}
		}
		if d := codropsDay.FindStringSubmatch(it.url); d != nil {
			it.at = d[1] + "-" + d[2] + "-" + d[3]
		}
		if it.url != "" && it.title != "" {
			out = append(out, it)
		}
	}
	return out
}

// rebrandEntries are the rebrands Rebrand Gallery lists, from the data its page streams: each one's name, address,
// still and when it was added. A rebrand is named again inside its shots, with less: those are passed over.
func rebrandEntries(page string) []listed {
	data, mark := extract.Flight(page), `"_id":"rebrand-`
	var out []listed
	for at := 0; ; {
		i := strings.Index(data[at:], mark)
		if i < 0 {
			return out
		}
		i += at
		at = i + len(mark)
		open := strings.LastIndex(data[:i], "{")
		if open < 0 {
			continue
		}
		var v struct {
			Name      string `json:"name"`
			Slug      string `json:"slug"`
			OgURL     string `json:"ogUrl"`
			CreatedAt string `json:"_createdAt"`
		}
		if json.NewDecoder(strings.NewReader(data[open:])).Decode(&v) == nil && v.Slug != "" && v.OgURL != "" && plain(v.Name) != "" {
			out = append(out, listed{url: "/rebrand/" + v.Slug, title: plain(v.Name), picture: v.OgURL, at: v.CreatedAt})
		}
	}
}

// awwwardsSites are the sites an Awwwards category lists, each card carrying its site as JSON in
// data-collectable-model-value: its name, its page /sites/<slug>, its picture and when it was sent in (seconds).
func awwwardsSites(doc *html.Node) []listed {
	var out []listed
	for _, li := range elements(doc, "li") {
		raw := value(li, "data-collectable-model-value")
		if raw == "" {
			continue
		}
		var v struct {
			Title     string      `json:"title"`
			Slug      string      `json:"slug"`
			CreatedAt json.Number `json:"createdAt"`
			Images    struct {
				Thumbnail string `json:"thumbnail"`
			} `json:"images"`
		}
		if json.Unmarshal([]byte(raw), &v) != nil || v.Slug == "" || plain(v.Title) == "" || v.Images.Thumbnail == "" {
			continue
		}
		it := listed{url: "/sites/" + v.Slug, title: plain(v.Title), picture: "https://assets.awwwards.com/awards/media/cache/thumb_880_660/" + v.Images.Thumbnail}
		if secs, err := v.CreatedAt.Int64(); err == nil && secs > 0 {
			it.at = time.Unix(secs, 0).UTC().Format(time.RFC3339)
		}
		out = append(out, it)
	}
	return out
}

// grilliInUse are the projects Grilli Type lists in use (its /blog?filter=in-use page), from the data the page carries:
// each one's page /in-use/<slug>, its name and picture, the picture captioned "<name>, set in <typefaces>". The list
// dates nothing.
func grilliInUse(page string) []listed {
	data, mark := extract.Flight(page), `"href":"/in-use/`
	var out []listed
	for at := 0; ; {
		i := strings.Index(data[at:], mark)
		if i < 0 {
			return out
		}
		at += i
		slug := data[at+len(mark):]
		slug = slug[:max(0, strings.IndexByte(slug, '"'))]
		at += len(mark)
		// The card's picture comes next, before the next card's.
		card := data[at:]
		if next := strings.Index(card, mark); next >= 0 {
			card = card[:next]
		}
		m := strings.Index(card, `"media":`)
		if slug == "" || m < 0 {
			continue
		}
		var v struct {
			Alt   string `json:"alt"`
			Image struct {
				URL string `json:"url"`
			} `json:"image"`
		}
		if json.NewDecoder(strings.NewReader(card[m+len(`"media":`):])).Decode(&v) != nil || !strings.HasPrefix(v.Image.URL, "https://") {
			continue
		}
		if name := plain(strings.Split(v.Alt, ", set in ")[0]); name != "" {
			out = append(out, listed{url: "/in-use/" + slug, title: name, picture: v.Image.URL + "?w=1200&fit=max"})
		}
	}
}

// type01Posts are the posts of TYPE01's site as its WordPress serves them (/wp-json/wp/v2/posts with each one's featured
// picture embedded): its page, title, cover (the largest size made of it up to 1200 wide) and when it was published.
func type01Posts(page string) []listed {
	type size struct {
		Width  int    `json:"width"`
		Source string `json:"source_url"`
	}
	var posts []struct {
		Date  string `json:"date_gmt"`
		Link  string `json:"link"`
		Title struct {
			Rendered string `json:"rendered"`
		} `json:"title"`
		Embedded struct {
			Media []struct {
				Source  string `json:"source_url"`
				Details struct {
					Sizes map[string]size `json:"sizes"`
				} `json:"media_details"`
			} `json:"wp:featuredmedia"`
		} `json:"_embedded"`
	}
	if json.Unmarshal([]byte(page), &posts) != nil {
		return nil
	}
	var out []listed
	for _, p := range posts {
		it := listed{url: p.Link, title: plain(p.Title.Rendered)}
		if p.Date != "" {
			it.at = p.Date + "Z" // date_gmt is UTC, written without its zone
		}
		if len(p.Embedded.Media) > 0 {
			m := p.Embedded.Media[0]
			// A size WordPress made, a few hundred KB, rather than the upload itself (often several MB): the upload only
			// when no size up to 1200 wide was made.
			best := size{Source: m.Source}
			for name, s := range m.Details.Sizes {
				if name != "full" && s.Width <= 1200 && s.Source != "" && (s.Width > best.Width || s.Width == best.Width && s.Source < best.Source) {
					best = s
				}
			}
			it.picture = best.Source
		}
		if it.url != "" && it.title != "" {
			out = append(out, it)
		}
	}
	return out
}

// typeTodayPosts are the posts Type Today's journal lists (/en/journal), from the data its page carries (__NEXT_DATA__):
// each one's page /en/journal/<slug>, title, picture and day, newest first.
func typeTodayPosts(doc *html.Node) []listed {
	var data any
	for _, s := range elements(doc, "script") {
		if value(s, "id") == "__NEXT_DATA__" {
			_ = json.Unmarshal([]byte(text(s)), &data)
		}
	}
	var out []listed
	// A post the data names twice (the journal's list, and a post's related reading) is one: the journal's own record
	// (pageProps.data) stands for it, else the record nearest the top of the data, and fills in what it lacks from the
	// others, whatever order the map is walked in.
	at, depth := map[string]int{}, map[string]int{}
	var walk func(any, int)
	walk = func(v any, d int) {
		switch v := v.(type) {
		case map[string]any:
			if a, ok := v["attributes"].(map[string]any); ok && v["type"] == "posts" {
				slug, _ := a["slug"].(string)
				title, _ := a["title"].(string)
				day, _ := a["date"].(string)
				picture := ""
				if img, ok := a["preview_image"].(map[string]any); ok {
					picture, _ = img["url"].(string)
				}
				if slug != "" && plain(title) != "" {
					it := listed{url: "/en/journal/" + slug, title: plain(title), picture: picture, at: day}
					i, known := at[slug]
					switch {
					case !known:
						at[slug], depth[slug] = len(out), d
						out = append(out, it)
					case d < depth[slug]:
						depth[slug] = d
						it.picture, it.at = cmp.Or(it.picture, out[i].picture), cmp.Or(it.at, out[i].at)
						out[i] = it
					default:
						out[i].picture, out[i].at = cmp.Or(out[i].picture, it.picture), cmp.Or(out[i].at, it.at)
					}
				}
			}
			for _, x := range v {
				walk(x, d+1)
			}
		case []any:
			for _, x := range v {
				walk(x, d+1)
			}
		}
	}
	journal := data
	for _, key := range []string{"props", "pageProps", "data"} {
		m, _ := journal.(map[string]any)
		journal = m[key]
	}
	walk(journal, 0)
	for slug := range depth {
		depth[slug] = -1 // nearer the top than any record walked next
	}
	walk(data, 0)
	// The data is a map: the day orders them, and the address those of one day.
	slices.SortFunc(out, func(x, y listed) int { return cmp.Or(strings.Compare(y.at, x.at), strings.Compare(x.url, y.url)) })
	return out
}

// brandIdentityProjects are the projects The Brand Identity lists (its /feed page), from the data the page carries:
// each one's name, page /<category>/<slug> and picture, a film's still for a film. The list dates nothing.
func brandIdentityProjects(page string) []listed {
	var out []listed
	for _, o := range extract.NuxtObjects(page) {
		title, _ := o["title"].(string)
		slug, _ := o["slug"].(string)
		category, _ := o["categoryHandle"].(string)
		if o["__typename"] != "project_Entry" || plain(title) == "" || slug == "" || category == "" {
			continue
		}
		it := listed{url: "/" + category + "/" + slug, title: plain(title)}
		if f, ok := o["featuredImage"].(map[string]any); ok {
			it.picture = extract.DataPicture(f)
		}
		out = append(out, it)
	}
	return out
}

// landBookDesign is the words Land-book adds after a site's name in its picture's description: "Mayo - Portfolio design
// inspiration".
var landBookDesign = regexp.MustCompile(`\s+-\s+[^-]+ design inspiration$`)

// landBookSites are the sites a Land-book category lists (/design/<category>), each card a link to the site's page
// around its picture, the picture described by the site's name. The list dates nothing.
func landBookSites(doc *html.Node) []listed {
	var out []listed
	for _, a := range elements(doc, "a") {
		href := value(a, "data-website-path")
		imgs := elements(a, "img")
		if !strings.HasPrefix(href, "/websites/") || len(imgs) == 0 {
			continue
		}
		it := listed{url: href, title: plain(landBookDesign.ReplaceAllString(value(imgs[0], "alt"), "")), picture: value(imgs[0], "src")}
		best := 0
		for _, m := range srcsetWidth.FindAllStringSubmatch(value(imgs[0], "srcset"), -1) {
			if w, _ := strconv.Atoi(m[2]); w <= 1200 && w > best {
				it.picture, best = strings.TrimPrefix(m[1], ","), w
			}
		}
		if it.title != "" && it.picture != "" {
			out = append(out, it)
		}
	}
	return out
}

// lapaNinjaPosts are the sites a Lapa Ninja category lists (/category/<category>/): each card's picture sits beside a
// link to the site's page /post/<slug>/ titled with its name. The list dates nothing.
func lapaNinjaPosts(doc *html.Node) []listed {
	var out []listed
	for _, a := range elements(doc, "a") {
		href, title := value(a, "href"), plain(value(a, "title"))
		if a.Parent == nil || title == "" || !strings.HasPrefix(href, "/post/") || len(href) <= len("/post/") {
			continue
		}
		if imgs := elements(a.Parent, "img"); len(imgs) > 0 && value(imgs[0], "src") != "" {
			out = append(out, listed{url: href, title: title, picture: value(imgs[0], "src")})
		}
	}
	return out
}

// maxiBestOfSites are the sites a MaxiBestOf category lists (/websites/<category>), newest first: each card links to the
// site's page /websites/<id>-<slug> around its first screen, then by its name. The list dates nothing.
func maxiBestOfSites(doc *html.Node) []listed {
	var out []listed
	for _, card := range elements(doc, "div") {
		if !words(value(card, "class"), "website-card") {
			continue
		}
		var it listed
		for _, a := range elements(card, "a") {
			if href := value(a, "href"); maxiBestOfPage.MatchString(href) {
				if imgs := elements(a, "img"); len(imgs) > 0 && it.picture == "" {
					it.url, it.picture = href, value(imgs[0], "src")
				} else if t := plain(strings.TrimLeft(text(a), "✦ ")); t != "" && href == it.url { // ✦ marks the gallery's favourites
					it.title = t
				}
			}
		}
		if it.title != "" && it.picture != "" {
			out = append(out, it)
		}
	}
	return out
}

// landingfolioPosts are the landing pages Landingfolio lists (/inspiration/landing-page), each card a link to the
// page /inspiration/post/<slug> around the top of its full-page screenshot, its name the card's heading. The list
// dates nothing.
func landingfolioPosts(doc *html.Node) []listed {
	var out []listed
	for _, card := range elements(doc, "div") {
		slug := value(card, "data-slug")
		if value(card, "data-testid") != "inspiration-card" || slug == "" {
			continue
		}
		it := listed{url: "/inspiration/post/" + slug}
		if h := elements(card, "h3"); len(h) > 0 {
			it.title = plain(text(h[0]))
		}
		for _, img := range elements(card, "img") {
			if value(img, "data-testid") == "inspiration-card-image" {
				// The screenshot's top as wide as a card shows it, not the list's tall crop.
				shot, _, _ := strings.Cut(value(img, "src"), "?")
				it.picture = shot + "?q=75&auto=format&fit=crop&crop=top,left&w=1200&h=750"
			}
		}
		if it.title != "" && strings.HasPrefix(it.picture, "https://") {
			out = append(out, it)
		}
	}
	return out
}
