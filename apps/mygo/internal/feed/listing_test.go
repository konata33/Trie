package feed

import (
	"encoding/json"
	"slices"
	"testing"
)

// A site with no feed that lists its entries itself is read from that list, in its order, undated; any other page is
// not a list.
func TestListing(t *testing.T) {
	card := func(issue, title string) string {
		return `<div class="card" data-issue="` + issue + `"><a class="card-link" href="/zh/` + issue + `-tip/"><span class="card-media"><picture>` +
			`<source type="image/webp" srcSet="/_app/` + issue + `-360.webp 360w"/><img src="/_app/` + issue + `.jpg" width="720" height="960" alt=""/></picture></span>` +
			`<span class="card-caption"><span class="card-title">` + title + `</span><span class="card-meta"><span class="card-issue">` + issue + `</span></span></span></a></div>`
	}
	page := `<!doctype html><html><head><title>Vibe Design Tips – 让你 Vibe 的产品更有质感</title><meta name="description" content="界面设计技巧。">` +
		`<meta property="og:site_name" content="Vibe Design Tips"></head><body><nav><a href="/zh/">全部</a></nav><main>` +
		card("022", "空状态的诊断与改造") + card("021", "景深环形卡片") + card("022", "空状态的诊断与改造") + `</main></body></html>`
	f, ok := Listing(page, "https://vibedesign.tips/zh/")
	if !ok {
		t.Fatal("the list was not read")
	}
	equal(t, f.Title, "Vibe Design Tips", "title")
	equal(t, f.HomeURL, "https://vibedesign.tips/zh/", "home")
	equal(t, len(f.Articles), 2, "entries")
	a := f.Articles[0]
	equal(t, []string{a.URL, a.Title}, []string{"https://vibedesign.tips/zh/022-tip/", "空状态的诊断与改造"}, "first entry")
	equal(t, *a.Image.Value, "https://vibedesign.tips/assets/posters/022.jpg", "its poster, not the film's first frame")
	equal(t, a.PublishedAt == nil && a.FeedBody != nil && a.FeedBody.HTML == `<img src="https://vibedesign.tips/assets/posters/022.jpg" alt="">`, true, "undated, its poster as its body")
	for _, other := range []struct{ page, url string }{
		{page, "https://elsewhere.example/"},
		{`<html><body><p>No issues yet.</p></body></html>`, "https://vibedesign.tips/zh/"},
	} {
		if _, ok := Listing(other.page, other.url); ok {
			t.Errorf("%s read as a list", other.url)
		}
	}
}

// Recent's list is the data its page carries, each entry dated; 60fps' is its posts, repeated for each width and
// undated, each shot once.
func TestListingRecentAnd60fps(t *testing.T) {
	recent := `<html><head><title>Recent — Design Inspiration</title></head><body><script>$R[20]=[` +
		`$R[21]={id:"tbkt6wk",slug:"type-flicker",title:"Type \u0026 Flicker",format:"tweet",media:$R[40]={poster:$R[51]={key:"k",url:"https://cdn.recent.design/items/tbkt6wk/0/poster/1056.webp",width:1056}},publishedAt:1795274141647,ogImageUrl:"x"},` +
		`$R[60]={id:"n6na4it",slug:"docker-rebrand",title:"Docker Rebrand",format:"image",media:$R[61]={url:"https://cdn.recent.design/items/n6na4it/0/image/df/2048.webp"},publishedAt:1795200000000}]</script></body></html>`
	f, ok := Listing(recent, "https://recent.design/?category=motion")
	if !ok || len(f.Articles) != 2 {
		t.Fatalf("Recent's list: %v %+v", ok, f)
	}
	equal(t, f.Title, "Recent", "its name, before the tagline")
	a, b := f.Articles[0], f.Articles[1]
	equal(t, []string{a.URL, a.Title, *a.Image.Value, *a.PublishedAt}, []string{"https://recent.design/i/tbkt6wk-type-flicker", "Type & Flicker",
		"https://cdn.recent.design/items/tbkt6wk/0/poster/1056.webp", "2026-11-21T15:15:41.000Z"}, "a film's entry")
	equal(t, *b.Image.Value, "https://cdn.recent.design/items/n6na4it/0/image/df/2048.webp", "a picture's entry")

	post := func(slug, title string) string {
		return `<div data-framer-name="Post"><p>2130</p><a href="./apps/brick">Brick</a><video poster="https://video.gumlet.example/` + slug + `.png"><source src="x.mp4"></video>` +
			`<a href="./shots/` + slug + `"><p>` + title + `</p></a></div>`
	}
	fps := `<html><head><title>60fps: UI animations from the best iOS apps</title></head><body><a href="./shots/filter/ai">AI</a>` +
		post("circle-splash", "Circle Splash") + post("cred-ticket", "CRED Ticket") + post("circle-splash", "Circle Splash") + `</body></html>`
	f, ok = Listing(fps, "https://60fps.design/")
	if !ok || len(f.Articles) != 2 {
		t.Fatalf("60fps' list: %v %+v", ok, f)
	}
	equal(t, f.Title, "60fps", "its name")
	a = f.Articles[0]
	equal(t, []string{a.URL, a.Title, *a.Image.Value}, []string{"https://60fps.design/shots/circle-splash", "Circle Splash", "https://video.gumlet.example/circle-splash.png"}, "a shot")
	equal(t, a.PublishedAt == nil, true, "undated")
}

// Codrops' front page lists its posts, each dated by its address, its picture the largest size up to 1600 wide; a
// section's page lists them too, its titles bare.
func TestListingCodrops(t *testing.T) {
	post := func(day, slug, title string) string {
		return `<article class="post"><div class="ct-latest-thumb"><a href="https://tympanus.net/codrops/` + day + `/` + slug + `/"><img src="https://tympanus.net/codrops/wp-content/uploads/` + slug + `-400x300.jpg?x1" ` +
			`srcset="https://tympanus.net/codrops/wp-content/uploads/` + slug + `-400x300.jpg 400w, https://tympanus.net/codrops/wp-content/uploads/` + slug + `-1536x1152.jpg 1536w, https://tympanus.net/codrops/wp-content/uploads/` + slug + `.jpg 2400w"></a></div>` +
			`<header><h2 class="ct-latest-title"><a href="https://tympanus.net/codrops/` + day + `/` + slug + `/">` + title + `</a></h2></header></article>`
	}
	page := `<html><head><meta property="og:site_name" content="Codrops"><link rel="alternate" type="application/rss+xml" href="https://tympanus.net/codrops/feed/"></head><body>` +
		post("2026/11/20", "propagande", "Further Together") + post("2026/11/17", "cloth", "Cloth Posters") + `</body></html>`
	f, ok := Listing(page, "https://tympanus.net/codrops/")
	if !ok || len(f.Articles) != 2 {
		t.Fatalf("Codrops' list: %v %+v", ok, f)
	}
	a := f.Articles[0]
	equal(t, []string{f.Title, a.URL, a.Title, *a.Image.Value, *a.PublishedAt}, []string{"Codrops", "https://tympanus.net/codrops/2026/11/20/propagande/", "Further Together",
		"https://tympanus.net/codrops/wp-content/uploads/propagande-1536x1152.jpg", "2026-11-20"}, "a post")
	section := `<html><body><article class="ct-box ct-box--archive post category-tutorials"><div class="ct-latest-thumb-archive"><a href="https://tympanus.net/codrops/2026/11/10/kinetic/"><img src="https://tympanus.net/codrops/wp-content/uploads/kinetic.png"></a></div>` +
		`<div class="ct-latest-description"><h2><a href="https://tympanus.net/codrops/2026/11/10/kinetic/">Kinetic Typography</a></h2></div></article></body></html>`
	f, ok = Listing(section, "https://tympanus.net/codrops/category/tutorials/")
	if !ok || len(f.Articles) != 1 || f.Articles[0].Title != "Kinetic Typography" || *f.Articles[0].PublishedAt != "2026-11-10" {
		t.Fatalf("Codrops' section: %v %+v", ok, f)
	}
}

// Rebrand Gallery's list is the data its page streams: each rebrand once, by its own entry, not the one named inside
// a shot.
func TestListingRebrand(t *testing.T) {
	data := `{"items":[{"_createdAt":"2026-11-21T00:19:32Z","_id":"rebrand-docker","name":"Docker","slug":"docker","ogUrl":"https://cdn.sanity.io/docker.jpg",` +
		`"shots":[{"parents":[{"_id":"rebrand-docker","name":"Docker","slug":"docker"}]}]},` +
		`{"_createdAt":"2026-11-11T13:43:06Z","_id":"rebrand-caixa","name":"Caixa","slug":"caixa","ogUrl":"https://cdn.sanity.io/caixa.jpg"}]}`
	quoted, _ := json.Marshal(data)
	page := `<html><head><title>Rebrand Gallery</title></head><body><script>self.__next_f.push([1,` + string(quoted) + `])</script></body></html>`
	f, ok := Listing(page, "https://www.rebrand.gallery/")
	if !ok || len(f.Articles) != 2 {
		t.Fatalf("Rebrand Gallery's list: %v %+v", ok, f)
	}
	a := f.Articles[0]
	equal(t, []string{a.URL, a.Title, *a.Image.Value, *a.PublishedAt}, []string{"https://www.rebrand.gallery/rebrand/docker", "Docker", "https://cdn.sanity.io/docker.jpg", "2026-11-21T00:19:32.000Z"}, "a rebrand")
}

// A feed writing HTML's named characters where XML has none (Design Week: STUDIO HERRSTR&Ouml;M) is read, the
// characters as they are meant.
func TestFeedHTMLEntities(t *testing.T) {
	f, err := Parse(`<rss><channel><title>Brand Identity &#8211; Design Week</title><link>https://www.designweek.co.uk/</link>`+
		`<item><title>STUDIO HERRSTR&Ouml;M rebrands a milkshake&nbsp;bar</title><link>https://www.designweek.co.uk/herrstrom/</link></item></channel></rss>`,
		"https://www.designweek.co.uk/category/brand-identity/feed/")
	if err != nil || len(f.Articles) != 1 {
		t.Fatalf("%v %+v", err, f)
	}
	equal(t, f.Articles[0].Title, "STUDIO HERRSTRÖM rebrands a milkshake bar", "title")
}

// An Awwwards category lists its sites as JSON on each card: name, page, picture and when it was sent in.
func TestListingAwwwards(t *testing.T) {
	card := `<li class="col-3 js-collectable" data-collectable-model-value="{&quot;slug&quot;:&quot;studio-loum&quot;,&quot;title&quot;:&quot;Studio Loum&quot;,` +
		`&quot;createdAt&quot;:1795287471,&quot;images&quot;:{&quot;thumbnail&quot;:&quot;submissions\/2026\/11\/loum.jpg&quot;},&quot;type&quot;:&quot;submission&quot;}"><a href="/sites/studio-loum">Studio Loum</a></li>`
	f, ok := Listing(`<html><head><title>Best Portfolio Websites</title></head><body><ul>`+card+`<li class="col-3">ad</li></ul></body></html>`, "https://www.awwwards.com/websites/portfolio/")
	if !ok || len(f.Articles) != 1 {
		t.Fatalf("%v %+v", ok, f)
	}
	a := f.Articles[0]
	equal(t, []string{a.URL, a.Title, *a.Image.Value, *a.PublishedAt}, []string{"https://www.awwwards.com/sites/studio-loum", "Studio Loum",
		"https://assets.awwwards.com/awards/media/cache/thumb_880_660/submissions/2026/11/loum.jpg", "2026-11-21T18:57:51.000Z"}, "a site")
}

// The Brand Identity lists its projects in the data its /feed page carries: each project once, its film's still for a
// film; its interviews and other data left out.
func TestListingBrandIdentity(t *testing.T) {
	data, _ := json.Marshal([]any{
		[]any{"ShallowReactive", 1},
		[]any{2, 8},
		map[string]any{"__typename": 3, "title": 4, "slug": 5, "categoryHandle": 6, "featuredImage": 7},
		"project_Entry", "Omoi’s identity for Eclipse Space", "omois-eclipse", "project",
		map[string]any{"kind": 13, "src": 14, "thumbnail": 15},
		map[string]any{"__typename": 9, "title": 10, "slug": 11, "categoryHandle": 12},
		"interview_Entry", "A talk", "a-talk", "interview",
		"video", "https://cdn.tbi.example/omoi.mp4", "https://cdn.tbi.example/thumbs/omoi.jpg",
	})
	page := `<html><head><title>Features — The Brand Identity – Home of the Greatest in Graphic &amp; Brand Design</title></head><body>` +
		`<script type="application/json" id="__NUXT_DATA__">` + string(data) + `</script></body></html>`
	f, ok := Listing(page, "https://the-brandidentity.com/feed")
	if !ok || len(f.Articles) != 1 {
		t.Fatalf("%v %+v", ok, f)
	}
	a := f.Articles[0]
	equal(t, []string{a.URL, a.Title, *a.Image.Value}, []string{"https://the-brandidentity.com/project/omois-eclipse", "Omoi’s identity for Eclipse Space", "https://cdn.tbi.example/thumbs/omoi.jpg"}, "a project")
}

// Grilli Type lists its projects in use in the data its page carries: each card's page, and its picture captioned
// "<name>, set in <typefaces>", the name the entry's; the list dates nothing.
func TestListingGrilli(t *testing.T) {
	card := func(slug, alt, url string) string {
		return `["$","$L14","inUse-` + slug + `",{"href":"/in-use/` + slug + `","children":[["$","div",null,{"children":["$","$L69",null,{"media":{"alt":"` + alt +
			`","image":{"url":"` + url + `"},"mediaType":"image"}}]}],"$L6a"]}]`
	}
	data := `[` + card("deutsche-oper-design", "Deutsche Oper am Rhein, set in GT Sectra", "https://cdn.sanity.io/images/x/a-3000x1875.jpg") + `,` +
		card("shelby-storage-design", "Shelby Storage, set in GT Planar and GT America", "https://cdn.sanity.io/images/x/b-783x1088.jpg") + `]`
	quoted, _ := json.Marshal(data)
	page := `<html><head><meta property="og:site_name" content="Grilli Type"></head><body><script>self.__next_f.push([1,` + string(quoted) + `])</script></body></html>`
	f, ok := Listing(page, "https://www.grillitype.com/blog?filter=in-use")
	if !ok || len(f.Articles) != 2 || f.Title != "Grilli Type" {
		t.Fatalf("Grilli Type's list: %v %+v", ok, f)
	}
	a := f.Articles[1]
	equal(t, []string{a.URL, a.Title, *a.Image.Value}, []string{"https://www.grillitype.com/in-use/shelby-storage-design", "Shelby Storage", "https://cdn.sanity.io/images/x/b-783x1088.jpg?w=1200&fit=max"}, "a project")
	if a.PublishedAt != nil {
		t.Errorf("dated %v", *a.PublishedAt)
	}
}

// TYPE01's posts are read from the data its WordPress serves for them: each one's page, its title (HTML's characters
// undone), the largest size made of its cover up to 1200 wide (the upload where none was), and when it was published,
// in UTC.
func TestListingType01(t *testing.T) {
	data := `[{"date_gmt":"2026-11-09T14:05:00","link":"https://type-01.com/the-latinotype-archive/","title":{"rendered":"The Latinotype Archive"},` +
		`"_embedded":{"wp:featuredmedia":[{"source_url":"https://type-01.com/wp-content/uploads/2026/11/ltt.jpg","media_details":{"sizes":{` +
		`"medium":{"width":240,"source_url":"https://type-01.com/wp-content/uploads/2026/11/ltt-240x300.jpg"},` +
		`"large":{"width":1024,"source_url":"https://type-01.com/wp-content/uploads/2026/11/ltt-1024x1280.jpg"},` +
		`"2048x2048":{"width":2048,"source_url":"https://type-01.com/wp-content/uploads/2026/11/ltt-2048x2560.jpg"},` +
		`"full":{"width":1080,"source_url":"https://type-01.com/wp-content/uploads/2026/11/ltt.jpg"}}}}]}},` +
		`{"date_gmt":"2026-11-01T08:00:00","link":"https://type-01.com/small/","title":{"rendered":"Small"},"_embedded":{"wp:featuredmedia":[{"source_url":"https://type-01.com/wp-content/uploads/small.png",` +
		`"media_details":{"sizes":{"full":{"width":900,"source_url":"https://type-01.com/wp-content/uploads/small.png"},"2048x2048":{"width":2048,"source_url":"https://type-01.com/wp-content/uploads/x.png"}}}}]}},` +
		`{"date_gmt":"2026-10-29T08:00:00","link":"https://type-01.com/silverstag/","title":{"rendered":"Silverstag: Alen Kapetanovic On Running A &#8220;One-Man Band&#8221;"},"_embedded":{}}]`
	f, ok := Listing(data, "https://type-01.com/wp-json/wp/v2/posts?per_page=20&_embed=wp:featuredmedia")
	if !ok || len(f.Articles) != 3 {
		t.Fatalf("TYPE01's posts: %v %+v", ok, f)
	}
	a, small, b := f.Articles[0], f.Articles[1], f.Articles[2]
	equal(t, []string{a.URL, a.Title, *a.Image.Value, *a.PublishedAt}, []string{"https://type-01.com/the-latinotype-archive/", "The Latinotype Archive",
		"https://type-01.com/wp-content/uploads/2026/11/ltt-1024x1280.jpg", "2026-11-09T14:05:00.000Z"}, "a post")
	equal(t, *small.Image.Value, "https://type-01.com/wp-content/uploads/small.png", "the upload where no size up to 1200 was made")
	equal(t, b.Title, "Silverstag: Alen Kapetanovic On Running A “One-Man Band”", "a title with HTML's characters")
	if b.Image.Value != nil {
		t.Errorf("a post without a cover has %s", *b.Image.Value)
	}
	if _, ok := Listing(`{"code":"rest_no_route"}`, "https://type-01.com/wp-json/wp/v2/posts"); ok {
		t.Error("an error from the site read as its posts")
	}
}

// A Land-book, Lapa Ninja or MaxiBestOf category and Landingfolio's landing pages are read from their cards, undated:
// each site's page, name and picture.
func TestListingCategoryCards(t *testing.T) {
	for _, c := range []struct{ page, url, want, title, picture string }{
		{`<div class="website-item"><a href="/websites/102381-mayo" data-website-path="/websites/102381-mayo" class="website-item-link">` +
			`<img src="https://cdn.land-book.example/600.webp" srcset="https://cdn.land-book.example/600.webp 600w, https://cdn.land-book.example/1200.webp 1200w, https://cdn.land-book.example/2400.webp 2400w" ` +
			`alt="Mayo — Fearless brand &amp; product design - Portfolio design inspiration"></a><a href="/aron">Aron</a></div>`,
			"https://land-book.com/design/portfolio", "https://land-book.com/websites/102381-mayo", "Mayo — Fearless brand & product design", "https://cdn.land-book.example/1200.webp"},
		{`<a href="/post/">Browse All</a><div><div class="relative"><img src="https://cdn.lapa.example/1x/joyco-thumb.jpg" alt=""/><a title="JOYCO" href="/post/joyco/"></a></div>` +
			`<div><h3><a title="JOYCO" href="/post/joyco/">JOYCO</a></h3></div></div>`,
			"https://www.lapa.ninja/category/portfolio/", "https://www.lapa.ninja/post/joyco/", "JOYCO", "https://cdn.lapa.example/1x/joyco-thumb.jpg"},
		{`<div class="website-card group"><a href="/websites/94327-antimetal"><img src="https://assets.maxibestof.example/antimetal.jpg" alt=""></a>` +
			`<a href="/websites/portfolio/sections/hero">Hero</a><div><a href="/websites/94327-antimetal">✦Antimetal</a></div></div>`,
			"https://maxibestof.one/websites/landing-page", "https://maxibestof.one/websites/94327-antimetal", "Antimetal", "https://assets.maxibestof.example/antimetal.jpg"},
		{`<div class="group" data-testid="inspiration-card" data-slug="loaf"><a href="/inspiration/post/loaf"><img data-testid="inspiration-card-image" ` +
			`src="https://imgix.example/inspiration/loaf-desktop.jpg?q=75&amp;fit=crop&amp;w=600&amp;h=800"></a><a href="/inspiration/post/loaf"><h3>Loaf</h3></a></div>`,
			"https://www.landingfolio.com/inspiration/landing-page", "https://www.landingfolio.com/inspiration/post/loaf", "Loaf",
			"https://imgix.example/inspiration/loaf-desktop.jpg?q=75&auto=format&fit=crop&crop=top,left&w=1200&h=750"},
	} {
		f, ok := Listing(`<html><body>`+c.page+`</body></html>`, c.url)
		if !ok || len(f.Articles) != 1 {
			t.Fatalf("%s: %v %+v", c.url, ok, f.Articles)
		}
		a := f.Articles[0]
		equal(t, []string{a.URL, a.Title, *a.Image.Value}, []string{c.want, c.title, c.picture}, c.url)
		equal(t, a.PublishedAt == nil, true, c.url+" undated")
	}
}

// Type Today's data names a post twice (the journal's list and a post's related reading): it is one entry, with the
// picture either gives, whatever order the data is walked in.
func TestTypeTodayPostNamedTwice(t *testing.T) {
	page := `<script id="__NEXT_DATA__" type="application/json">{"props":{"pageProps":{
	  "data":[{"type":"posts","attributes":{"slug":"letterforms","title":"Letterforms in use","date":"2026-11-02","preview_image":{"url":"https://type.today/main.jpg"}}}],
	  "related":[{"type":"posts","attributes":{"slug":"letterforms","title":"Letterforms in use","date":"2026-11-02"}}]}}}</script>`
	for range 100 { // the data is a map, walked in a new order each time: often enough to meet the order that fails
		f, ok := Listing(page, "https://type.today/en/journal")
		if !ok || len(f.Articles) != 1 || f.Articles[0].Image.Value == nil || *f.Articles[0].Image.Value != "https://type.today/main.jpg" {
			t.Fatalf("one post with its picture: %+v", f.Articles)
		}
	}
}

// A 60fps post links its shot twice, round its film and by its name: it is read by the name.
func TestSixtyFPSShotNamedOnItsSecondLink(t *testing.T) {
	page := `<div data-framer-name="Post">
	  <a href="./shots/swipe" aria-hidden="true"><video poster="https://60fps.design/cover.jpg"></video></a>
	  <a href="./shots/swipe">Swipe between pages</a>
	</div>`
	f, ok := Listing(page, "https://60fps.design/")
	if !ok || len(f.Articles) != 1 || f.Articles[0].Title != "Swipe between pages" {
		t.Fatalf("the shot by its name: %+v", f.Articles)
	}
}

// Type Today's journal names posts its related reading names too, each with a title and a picture: the journal's own
// record stands, and takes from the related one only what it lacks, whatever order the data is walked in.
func TestTypeTodayJournalRecordStands(t *testing.T) {
	page := `<script id="__NEXT_DATA__" type="application/json">{"props":{"pageProps":{
	  "data":[{"type":"posts","attributes":{"slug":"a","title":"Journal A","date":"2026-11-02","preview_image":{"url":"https://type.today/a.jpg"}}},
	    {"type":"posts","attributes":{"slug":"b","title":"Journal B","date":"2026-11-02"}}],
	  "related":[{"type":"posts","attributes":{"slug":"a","title":"Related A","date":"2026-11-02","preview_image":{"url":"https://type.today/related-a.jpg"}}},
	    {"type":"posts","attributes":{"slug":"b","title":"Related B","date":"2026-11-02","preview_image":{"url":"https://type.today/related-b.jpg"}}}]}}}</script>`
	for range 100 { // the data is a map, walked in a new order each time; the related list comes first now and then
		f, ok := Listing(page, "https://type.today/en/journal")
		var got []string
		for _, a := range f.Articles {
			got = append(got, a.Title)
			if a.Image.Value != nil {
				got = append(got, *a.Image.Value)
			}
		}
		if want := []string{"Journal A", "https://type.today/a.jpg", "Journal B", "https://type.today/related-b.jpg"}; !ok || !slices.Equal(got, want) {
			t.Fatalf("the journal's own records: %v, want %v", got, want)
		}
	}
}
