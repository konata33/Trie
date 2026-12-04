package extract

import (
	"strconv"
	"strings"
	"testing"
)

func landBookCrop(y0, y1 int) string {
	return "https://cdn.land-book.example/image/0x" + strconv.Itoa(y0) + ":2880x" + strconv.Itoa(y1) + "/1200x0/website/1/shot?signature=a,b"
}

func landBookItem(y0, y1 int, name string) string {
	return `<div class="website-item"><a class="website-item-link"><img src="` + landBookCrop(y0, y1) + `" srcset="` + landBookCrop(y0, y1) + ` 1200w"></a>
  <div class="website-item-details"><a href="/sections/` + strings.ToLower(name) + `">` + name + `</a></div></div>`
}

var landBookEntry = `<html><head><meta property="og:description" content="Trustly on Landbook - get inspired by landing design and more"></head><body>
<div class="website-content"><h1 class="mt-1 h2 mb-0">Smarter Payments with Trustly</h1>
<a href="https://www.trustly.example/?ref=land-book.com" class="btn" aria-label="Visit website">Visit</a>
<div class="w-100"><div><a href="/aron_mayo" class="h4">Aron Mayo</a></div><a href="/aron_mayo" class="btn" aria-label="View Aron Mayo's profile">View author</a></div>
<div id="website-tabpane-preview"><div class="website-img-container"><div class="position-relative"><div id="screenshots-root"></div>
  <img src="https://cdn.land-book.example/image/2000x0/website/1/shot" srcset="https://cdn.land-book.example/image/1000x0/website/1/shot 1000w"></div></div></div>
<div class="col-2"><img src="https://cdn.land-book.example/image/780x0/website/1/phone" srcset="https://cdn.land-book.example/image/400x0/website/1/phone 400w, https://cdn.land-book.example/image/780x0/website/1/phone 780w" alt="Smarter Payments with Trustly mobile view"></div>
<a class="color-palette-item" style="background-color:#18191a"></a><a class="color-palette-item" style="background-color:#767677"></a>
<a class="color-palette-item" style="background-color:#111111"></a><a class="color-palette-item" style="background-color:#222222"></a><a class="color-palette-item" style="background-color:#333333"></a>
<a class="color-palette-item" style="background-color:#444444"></a><a class="color-palette-item" style="background-color:#555555"></a>
<a href="/?style=pastel" aria-label="Filter websites by style: Pastel Colors">Pastel Colors</a>
<a href="/?platform=webflow" aria-label="Filter websites by platform: Webflow">Webflow</a>
<h1 class="mt-1 h3 mb-1">Sections</h1>
<div id="website-tabpane-sections">` + landBookItem(2700, 3110, "Footer") + landBookItem(0, 2700, "Hero") + landBookItem(3110, 3990, "Features") + `</div>
</div></body></html>`

// A Land-book entry is its sections top to bottom, the hero its first screen, whatever order the page lists them in,
// after the whole page on a phone; the gallery's own blurb is no body.
func TestLandBookAdapter(t *testing.T) {
	p := ExtractPage(landBookEntry, "https://land-book.com/websites/95848-smarter-payments-with-trustly", true)
	must(t, p.Status == "ready" && p.Work != nil && p.HTML == "", "a work with no words: %+v", p)
	if p.Work == nil {
		return
	}
	w := *p.Work
	must(t, *w.Poster == landBookCrop(0, 2700), "the hero first: %s", *w.Poster)
	must(t, jsonOf(w.Sections) == jsonOf([]Shot{{Name: "Mobile", Image: ptr("https://cdn.land-book.example/image/780x0/website/1/phone")},
		{Name: "Footer", Image: ptr(landBookCrop(2700, 3110))}, {Name: "Features", Image: ptr(landBookCrop(3110, 3990))}}), "%s", jsonOf(w.Sections))
	must(t, *w.Site == "https://www.trustly.example/" && *w.Host == "trustly.example" && *w.BuiltWith == "Webflow" && w.Designer != nil && *w.Designer == "Aron Mayo", "%s", jsonOf(w))
	must(t, jsonOf(w.Facts) == jsonOf([]Fact{{"配色", []string{"#18191A", "#767677", "#111111", "#222222", "#333333", "#444444", "#555555"}}, {"风格", []string{"Pastel Colors"}}}),
		"all its colours; the styles a fact of their own: %s", jsonOf(w.Facts))
	must(t, w.Video == nil, "no recording")

	// One not cut into sections is the whole page; its motion preview is the recording.
	whole := strings.Replace(landBookEntry, `<div id="website-tabpane-sections">`+landBookItem(2700, 3110, "Footer")+landBookItem(0, 2700, "Hero")+landBookItem(3110, 3990, "Features")+`</div>`, "", 1)
	whole = strings.Replace(whole, `<div id="website-tabpane-preview">`, `<div id="website-tabpane-preview"><div class="website-motion-preview"><video src="https://storage.land-book.example/motion/1-video-upload"></video></div>`, 1)
	p = ExtractPage(whole, "https://land-book.com/websites/1", true)
	must(t, p.Work != nil && *p.Work.Poster == "https://cdn.land-book.example/image/1000x0/website/1/shot" && len(p.Work.Sections) == 1 &&
		*p.Work.Video == "https://storage.land-book.example/motion/1-video-upload", "%s", jsonOf(p.Work))
}

var minimalEntry = `<html><body><div class="single-post-header"><h1>The Brink Agency</h1>
<div class="buttons"><a class="button" href="https://www.brink.example/?ref=minimal.gallery">brink.example</a></div></div>
<ul class="meta-tags-list"><li><a href="https://minimal.gallery/tag/agency/">Agency</a></li><li><a href="https://minimal.gallery/tag/branding/">Branding</a></li></ul>
<div class="single-post-meta"><div class="meta meta-tags"><div class="meta-col"><h4>Type</h4></div><div class="meta-col"><ul class="meta-tags-list"></ul></div></div>
<div class="meta meta-submitter"><div class="meta-col"><h4>Submitter</h4></div><div class="meta-col"> Gleb Kuznetsov </div></div>
<div class="meta meta-date"><div class="meta-col"><h4>Published</h4></div><div class="meta-col"> November 21, 2026 </div></div></div>
<div id="single-post-gallery-meta"><span>Viewport: <em class="viewport">1440x800</em></span> <span>DPR: <em class="dpr">1.33</em></span></div>
<ul class="meta-credits-list"><li><strong>Design, Development</strong> <a href="https://www.brink.example/">The Brink Agency</a></li></ul>
<div class="single-post-gallery-actions"><a href="https://www.brink.example/?ref=minimal.gallery" title="Visit website"></a></div>
<a class="single-post-gallery-slide desktop show"><img src="https://minimal.example/brink.jpg" srcset="https://minimal.example/brink.jpg 1920w, https://minimal.example/brink-1536.jpg 1536w"></a>
<a class="single-post-gallery-slide mobile"><img src="https://minimal.example/brink-mobile.jpg"></a>
</body></html>`

// A Minimal Gallery entry is the site on a desktop, then on a phone, who made it and what for, its type, who sent it in,
// the date the page gives it and the window its pictures were taken in.
func TestMinimalGalleryAdapter(t *testing.T) {
	p := ExtractPage(minimalEntry, "https://minimal.gallery/the-brink-agency/", true)
	must(t, p.Status == "ready" && p.Work != nil, "%+v", p)
	if p.Work == nil {
		return
	}
	w := p.Work
	must(t, *w.Poster == "https://minimal.example/brink-1536.jpg" && jsonOf(w.Sections) == jsonOf([]Shot{{Name: "Mobile", Image: ptr("https://minimal.example/brink-mobile.jpg")}}), "%s", jsonOf(w))
	must(t, *w.Site == "https://www.brink.example/" && *w.Designer == "The Brink Agency (Design, Development)", "%s", jsonOf(w))
	must(t, jsonOf(w.Facts) == jsonOf([]Fact{{"类别", []string{"Agency", "Branding"}}, {"提交者", []string{"Gleb Kuznetsov"}}, {"收录", []string{"November 21, 2026"}},
		{"截图视口", []string{"1440x800, DPR 1.33"}}}), "%s", jsonOf(w.Facts))
	must(t, w.PosterName == "Desktop", "the poster as the page's tab names it: %q", w.PosterName)
}

var saasEntry = `<html><body><article><div><a id="ext-link-1" href="https://www.symmetry.example/?via=slp">Visit Website</a>
<div><h1>Symmetry</h1><div class="text-sm"><p>An AI-native workspace assistant.</p></div>
<div class="text-sm"><div class="flex"><div class="w-24">Fonts</div><div><a href="/font/geist/">Geist Sans</a>, <a href="/font/inter/">Inter</a></div></div>
<div class="flex"><div class="w-24">Palette</div><div class="flex"><button class="color-box"><span class="color-hex">4ba852</span></button><button class="color-box"><span class="color-hex">fac95c</span></button></div></div>
<div class="flex"><div class="w-24">Stacks</div><div><a href="/technology/next-js/">Next.js</a></div></div>
<div class="flex"><div class="w-24">Tags</div><div><a href="/tag/ai/">AI</a></div></div>
<div class="flex"><div class="w-24">Categories</div><div><a href="/">Landing page</a></div></div></div></div></div>
<div><img class="rounded shadow-sm" src="https://saas.example/symmetry-830x6044.png" srcset="https://saas.example/symmetry.png 2x"></div></article></body></html>`

// A SaaS Landing Page entry is the long screenshot, at the size its srcset gives for 2x, the product's description and
// its typefaces, palette, stack, tags and categories; its referral (via) is left out of the site's address.
func TestSaasLandingPageAdapter(t *testing.T) {
	p := ExtractPage(saasEntry, "https://saaslandingpage.com/symmetry/", true)
	must(t, p.Status == "ready" && p.Work != nil && p.HTML == "<p>An AI-native workspace assistant.</p>", "%+v", p)
	if p.Work == nil {
		return
	}
	w := p.Work
	must(t, *w.Poster == "https://saas.example/symmetry.png" && *w.Site == "https://www.symmetry.example/", "%s", jsonOf(w))
	must(t, jsonOf(w.Facts) == jsonOf([]Fact{{"字体", []string{"Geist Sans", "Inter"}}, {"配色", []string{"#4ba852", "#fac95c"}}, {"技术", []string{"Next.js"}}, {"标签", []string{"AI"}}, {"类别", []string{"Landing page"}}}), "%s", jsonOf(w.Facts))
}

// A Vibe Design Tips issue is its demo's recording (the H.264 one) from the issue's own card, the one its address links
// to or else the one its label numbers, over the poster the issue declares, and the tip: summary, notes and the prompt
// it comes with.
func TestVibeDesignTipsAdapter(t *testing.T) {
	card := func(issue, jpg, mp4 string) string {
		return `<div class="card" data-issue="` + issue + `"><a class="card-link" href="/zh/` + issue + `-x/"><span class="card-media"><picture><img src="/_app/` + jpg + `"></picture>` +
			`<video><source src="/_app/` + issue + `.av1.mp4" type="video/mp4; codecs=&quot;av01.0.05M.08&quot;"/><source src="/_app/` + mp4 + `" type="video/mp4"/></video></span></a></div>`
	}
	page := `<html><head><meta property="og:image" content="https://vibedesign.tips/assets/posters/021.jpg"></head><body><main>` + card("022", "022-a.jpg", "022-b.mp4") + card("021", "021-a.jpg", "021-b.mp4") + `</main>
<article class="sheet-article"><p class="sheet-issue">021 Ring Cards</p><h1 class="sheet-title">景深环形卡片</h1><div class="sheet-meta"><span class="sheet-tag">动效</span></div>
<p class="sheet-summary">一圈卡片，从里面看和从外面看。</p><section class="sheet-notes"><h2>做法</h2><p>卡片排成一圈。</p></section>
<div class="sheet-folds"><section class="sheet-fold"><header><span class="sheet-fold-title">Prompt</span><span class="sheet-fold-note">复制后发给 Agent</span></header>
<div class="sheet-fold-body"><pre class="sheet-code">Build a ring of cards.</pre></div></section></div></article></body></html>`
	p := ExtractPage(page, "https://vibedesign.tips/zh/021-ring-cards/", true)
	must(t, p.Status == "ready" && p.Work != nil, "%+v", p)
	if p.Work == nil {
		return
	}
	w := p.Work
	must(t, w.Name == "景深环形卡片" && *w.Poster == "https://vibedesign.tips/assets/posters/021.jpg" && *w.Video == "https://vibedesign.tips/_app/021-b.mp4" &&
		w.Site == nil && len(w.Sections) == 0 && len(w.Facts) == 0, "%s", jsonOf(w))
	for _, words := range []string{"一圈卡片，从里面看和从外面看。", "卡片排成一圈。", "Prompt", "Build a ring of cards."} {
		must(t, strings.Contains(p.HTML, words), "%q is not in %s", words, p.HTML)
	}
	must(t, !strings.Contains(p.HTML, "复制后发给") && !strings.Contains(p.HTML, "021 Ring Cards"), "the page's own labels are no words: %s", p.HTML)
	// The label no longer numbers the issue; the page's address finds its card.
	page = strings.Replace(strings.Replace(page, "021 Ring Cards", "Ring Cards", 1), "<head>", `<head><link rel="canonical" href="https://vibedesign.tips/zh/021-x/">`, 1)
	p = ExtractPage(page, "https://vibedesign.tips/zh/021-x/", true)
	must(t, p.Work != nil && p.Work.Video != nil && *p.Work.Video == "https://vibedesign.tips/_app/021-b.mp4", "by its address: %+v", p.Work)
	// A source that names its codec is the H.264 one by it.
	page = strings.Replace(page, `src="/_app/021-b.mp4" type="video/mp4"`, `src="/_app/021-b.mp4" type='video/mp4; codecs="avc1.42E01E"'`, 1)
	p = ExtractPage(page, "https://vibedesign.tips/zh/021-x/", true)
	must(t, p.Work != nil && p.Work.Video != nil && *p.Work.Video == "https://vibedesign.tips/_app/021-b.mp4", "by its codec: %+v", p.Work)
}

// A Recent entry is its film, the largest size up to 1080 wide, over its poster; its words, its maker, the post it
// was found in and its palette come from the data its page carries.
func TestRecentAdapter(t *testing.T) {
	film := func(w, h string) string {
		return `{url:"https://cdn.recent.design/items/tbkt6wk/0/` + w + `x` + h + `.mp4",width:` + w + `}`
	}
	page := `<html><head><meta property="og:title" content="Type Flicker Animation — Recent"><meta name="description" content="Text flickers in neon."></head><body>
<video src="https://cdn.recent.design/items/tbkt6wk/0/480x544.mp4" poster="https://cdn.recent.design/items/tbkt6wk/0/poster/1056.webp"></video>
<img src="https://cdn.recent.design/items/tbkt6wk/0/poster/1056.webp" srcset="https://cdn.recent.design/items/tbkt6wk/0/poster/1056.webp 1056w">
<img src="https://cdn.recent.design/items/other/0/poster/1056.webp">
<script>$R[21]={id:"tbkt6wk",slug:"type-flicker-animation",title:"Type Flicker Animation",source:$R[23]={id:"s",type:"twitter",url:"https://x.com/iamnotsrc/status/1?utm_source=recent",` +
		`account:$R[24]={}},creator:$R[30]={id:"c",isVerified:!1,name:"src \u0026 co"},media:$R[40]={renditions:$R[41]=[` + film("320", "362") + `,` + film("1080", "1226") + `,` + film("1900", "2160") + `]},` +
		`colours:$R[50]=[$R[51]={hex:"#0a0a0a",proportion:0.5},$R[52]={hex:"#ff00aa",proportion:0.2}],cover:$R[60]={}}</script></body></html>`
	p := ExtractPage(page, "https://recent.design/i/tbkt6wk-type-flicker-animation", true)
	must(t, p.Status == "ready" && p.Work != nil && p.HTML == "<p>Text flickers in neon.</p>", "%+v", p)
	if p.Work == nil {
		return
	}
	w := p.Work
	must(t, w.Name == "Type Flicker Animation" && *w.Poster == "https://cdn.recent.design/items/tbkt6wk/0/poster/1056.webp" &&
		*w.Video == "https://cdn.recent.design/items/tbkt6wk/0/1080x1226.mp4" && len(w.Sections) == 0, "%s", jsonOf(w))
	must(t, *w.Designer == "src & co" && *w.Site == "https://x.com/iamnotsrc/status/1" && jsonOf(w.Facts) == jsonOf([]Fact{{"配色", []string{"#0A0A0A", "#FF00AA"}}}), "%s", jsonOf(w))
	// Without the film in its data, the entry's film is the page's video of its own item, not a related item's.
	still := `<html><head><meta property="og:title" content="The Still — Recent"></head><body><img src="https://cdn.recent.design/items/still/0/720x720.webp">` +
		`<video src="https://cdn.recent.design/items/other/0/720x720.mp4" poster="https://cdn.recent.design/items/other/0/720x720.webp"></video></body></html>`
	p = ExtractPage(still, "https://recent.design/i/still-the-still", true)
	must(t, p.Work != nil && p.Work.Video == nil && *p.Work.Poster == "https://cdn.recent.design/items/still/0/720x720.webp", "a related item's film: %+v", p.Work)
	own := strings.Replace(still, "</body>", `<video src="https://cdn.recent.design/items/still/0/720x720.mp4"></video></body>`, 1)
	p = ExtractPage(own, "https://recent.design/i/still-the-still", true)
	must(t, p.Work != nil && p.Work.Video != nil && *p.Work.Video == "https://cdn.recent.design/items/still/0/720x720.mp4", "its own film: %+v", p.Work)
}

// A 60fps shot is its recording, the page's first, over its poster, the words after its name and the app it was
// recorded from.
func TestSixtyFPSAdapter(t *testing.T) {
	page := `<html><body><div><video poster="https://video.gumlet.example/a/thumbnail.png?width=800"><source src="https://video.gumlet.example/a/main.mp4" type="video/mp4"></video></div>
<p>2131</p><h1>Circle Splash Bubbles Pop Interaction</h1><h1>Circle Splash Bubbles Pop Interaction</h1>
<p dir="auto">On the splash screen of Circle, avatar bubbles pop and scale in an ongoing sequence.</p>
<a href="../apps/circle"><img alt="This is the logo of Circle app." src="https://framer.example/circle.jpg"></a>
<video poster="https://video.gumlet.example/b/thumbnail.png"><source src="https://video.gumlet.example/b/main.mp4"></video></body></html>`
	p := ExtractPage(page, "https://60fps.design/shots/circle-splash-bubbles-pop-interaction", true)
	must(t, p.Status == "ready" && p.Work != nil && p.HTML == "<p>On the splash screen of Circle, avatar bubbles pop and scale in an ongoing sequence.</p>", "%+v", p)
	if p.Work == nil {
		return
	}
	w := p.Work
	must(t, w.Name == "Circle Splash Bubbles Pop Interaction" && *w.Video == "https://video.gumlet.example/a/main.mp4" &&
		*w.Poster == "https://video.gumlet.example/a/thumbnail.png?width=800" && *w.Designer == "Circle" && w.Site == nil, "%s", jsonOf(w))
}

// A Rebrand Gallery entry is read from the data its page streams: its film over its still, the shots it shows (a
// moving one by its still), their colours, the studio, the brand's site, its words and the typefaces its summary names.
// The entry named again inside a shot, with less, is passed over.
func TestRebrandGalleryAdapter(t *testing.T) {
	data := `{"x":{"_id":"rebrand-docker","name":"Docker","type":"rebrand"},"rebrand":{"_createdAt":"2026-11-21T00:19:32Z","_id":"rebrand-docker","agency":{"name":"Motto","website":"https://wearemotto.com/"},` +
		`"company":{"name":"Docker","website":"https://www.docker.com?utm_source=rebrand"},"description":"Docker makes the tools developers use.","media":"https://cdn.rebrand.gallery/rebrands/docker/docker.mp4",` +
		`"name":"Docker","ogUrl":"https://cdn.sanity.io/images/x/docker-1200x630.jpg","shots":[` +
		`{"name":"Whale symbol","mediaKind":"image","fullResolutionUrl":"https://cdn.sanity.io/images/x/whale.png","color":[{"hex":"#000000","name":"Black"},{"hex":"#EEEEEE","name":"Off-White"}]},` +
		`{"name":"Giant whale close-up","mediaKind":"video","fullResolutionUrl":"https://cdn.rebrand.gallery/shots/docker/whale.mp4","image":{"asset":{"url":"https://cdn.sanity.io/images/x/whale-still.jpg"}},"color":[{"hex":"#4F46E5","name":"Indigo"},{"hex":"#000000","name":"Black"}]}]}}`
	page := `<html><head><meta property="og:description" content="Explore the 2026 Docker rebrand by Motto: watch the reveal film, then see the brand identity&#x27;s colors and GT Standard and GT Planar typography in use."></head>` +
		`<body><script>self.__next_f.push([1,` + jsonOf(data) + `])</script></body></html>`
	p := ExtractPage(page, "https://www.rebrand.gallery/rebrand/docker", true)
	must(t, p.Status == "ready" && p.Work != nil && p.HTML == "<p>Docker makes the tools developers use.</p>", "%+v", p)
	if p.Work == nil {
		return
	}
	w := p.Work
	must(t, w.Name == "Docker" && *w.Designer == "Motto" && *w.Site == "https://www.docker.com/" && *w.Video == "https://cdn.rebrand.gallery/rebrands/docker/docker.mp4" &&
		*w.Poster == "https://cdn.sanity.io/images/x/docker-1200x630.jpg", "%s", jsonOf(w))
	must(t, jsonOf(w.Sections) == jsonOf([]Shot{{Name: "Whale symbol", Image: ptr("https://cdn.sanity.io/images/x/whale.png")}, {Name: "Giant whale close-up", Image: ptr("https://cdn.sanity.io/images/x/whale-still.jpg")}}), "%s", jsonOf(w.Sections))
	must(t, jsonOf(w.Facts) == jsonOf([]Fact{{"配色", []string{"Black", "Off-White", "Indigo"}}, {"字体", []string{"GT Standard", "GT Planar"}}}), "%s", jsonOf(w.Facts))
}

// An Awwwards site sent in and not yet judged shows its highlights alone: each clip by its still, each picture, named.
func TestAwwwardsSubmissionHighlights(t *testing.T) {
	page := `<html><head><meta property="og:image" content="https://assets.awwwards.example/og.png"></head><body><div class="head-site"><h1><a href="https://danielneath.example/">Daniel Neath</a></h1>
<ul class="gallery-site"><li><a href="https://danielneath.example/"><img class="gallery-site__img" src="https://assets.awwwards.example/submissions/home.png"></a></li></ul></div>
<div class="anchor-section" id="elements"><div class="grid-elements-fit">
<figure class="figure-rollover js-collectable"><a aria-label="Boot reveal" href="/inspiration/boot"><video class="figure-rollover__file lazy" poster="data:image/png;base64,iVBOR" data-poster="https://assets.awwwards.example/element/boot_static.jpeg">
<source src="https://assets.awwwards.example/assets/videos/blank.mp4" data-src="https://assets.awwwards.example/element/boot.mp4"></video></a></figure>
<figure class="figure-rollover js-collectable"><a aria-label="Case grid" href="/inspiration/grid"><img class="lazy" src="data:image/png;base64,iVBOR" data-src="https://assets.awwwards.example/element/grid.png"></a></figure>
</div></div></body></html>`
	p := ExtractPage(page, "https://www.awwwards.com/sites/daniel-neath", true)
	must(t, p.Work != nil && *p.Work.Poster == "https://assets.awwwards.example/submissions/home.png", "%+v", p)
	if p.Work == nil {
		return
	}
	must(t, jsonOf(p.Work.Sections) == jsonOf([]Shot{{Name: "Boot reveal", Image: ptr("https://assets.awwwards.example/element/boot_static.jpeg"), Film: ptr("https://assets.awwwards.example/element/boot.mp4")}, {Name: "Case grid", Image: ptr("https://assets.awwwards.example/element/grid.png")}}),
		"%s", jsonOf(p.Work.Sections))
}

// The FWA draws its winners with scripts: a winner is read from its data, its pictures the first screen and the
// screenshots, its film (on Vimeo, which the reader cannot play) its poster with the film's page, its category, award
// and jury.
func TestFWAWinner(t *testing.T) {
	must(t, WorkData("https://thefwa.com/w/your-perfect-partner") == "https://thefwa.com/api/winners/your-perfect-partner", "%q", WorkData("https://thefwa.com/w/your-perfect-partner"))
	must(t, WorkData("https://thefwa.com/w/x/y") == "" && WorkData("https://example.com/w/x") == "", "other pages are read as they are")
	data := `{"title":"Your Perfect Partner","project_url":"https://hyundai.example/partner?utm_source=fwa","description":"Find your car like a life partner.",
"images":["submissions/a/1.webp","submissions/a/2.webp","submissions/a/3.webp"],"video_url":"https://player.vimeo.com/video/1","video_poster":"https://i.vimeocdn.example/1.jpg",
"credits":[{"name":"Parallel"},{"name":"INNOCEAN MEA"}],"category":"Website","awarded_on":"2026-11-17","jury":{"yes":8,"pct":80},"ai":{"score":88,"verdict":"A catalogue of impossible architecture."}}`
	p := ExtractPage(data, "https://thefwa.com/api/winners/your-perfect-partner", true)
	must(t, p.Status == "ready" && p.Work != nil && p.HTML == "<p>Find your car like a life partner.</p><p>FWAi: A catalogue of impossible architecture.</p>", "%+v", p)
	if p.Work == nil {
		return
	}
	w := p.Work
	must(t, *w.Poster == "https://thefwa.com/img/submissions/a/1.webp?w=1600" && len(w.Sections) == 3 && *w.Sections[1].Image == "https://thefwa.com/img/submissions/a/3.webp?w=1600", "%s", jsonOf(w))
	must(t, w.PosterName == "Image 1" && w.Sections[0].Name == "Image 2", "pictures named as the page names them: %s", jsonOf(w))
	must(t, jsonOf(w.Sections[2]) == jsonOf(Shot{Name: "Film", Image: ptr("https://i.vimeocdn.example/1.jpg"), Film: ptr("https://vimeo.com/1")}), "%s", jsonOf(w.Sections))
	must(t, jsonOf(w.Facts) == jsonOf([]Fact{{"类别", []string{"Website"}}, {"荣誉", []string{"FWA winner · 2026-11-17", "Jury 80% yes", "FWAi 88"}}}), "%s", jsonOf(w.Facts))
	must(t, *w.Site == "https://hyundai.example/partner" && *w.Designer == "Parallel、INNOCEAN MEA" && w.Video == nil, "%s", jsonOf(w))
	must(t, ExtractPage(`{"title":""}`, "https://thefwa.com/api/winners/x", true).Work == nil, "no winner, no work")
}

// A Lapa Ninja entry is read from the data its page streams: the home page and the other pages it shows, the site
// without its referral, the description, the facts of its details, and its recording's address and poster.
func TestLapaNinjaAdapter(t *testing.T) {
	data := `{"gallery":3,"x":[{"videoFile":"exe.mp4","posterUrl":"https://cdn.lapa.example/assets/videos-poster/exe-poster.png","postLink":"https://exe.example/?ref=lapaninja","postTitle":"exe.dev","cdnBase":"https://cdn.lapa.example"}],` +
		`"y":{"mainImageName":"exe.png","gallery":[{"label":"Pricing","imageName":"exe-1.png"},{"label":"Blog","imageName":"exe-2.png"}]},"postDescription":"A private computer for your agents."}`
	// The data streams in two pushes, split mid-value.
	page := `<html><body><nav><a href="/typeface/">Fonts</a><a href="/category/saas/">SaaS ⭐691</a><a href="/color/blue/">Blue1179</a></nav>
<div><h3>Website Details</h3><div><div class="flex flex-col"><span>Category</span><div><a href="/category/studio/">Studio</a><a href="/category/3d-websites/">3D Websites</a></div></div>
<div class="flex flex-col"><span>Color</span><div><a href="/color/white/">white</a><a href="/color/blue/">blue</a></div></div>
<div class="grid"><div class="flex flex-col"><span>Typeface</span><div><a href="/typeface/gt-alpina/">GT Alpina</a></div></div><div class="flex flex-col"><span>Collection</span><div><a href="/typeface/sans-serif/">Sans-Serif</a></div></div></div></div></div>
<section><h2>Similar websites</h2><a href="/category/portfolio/">Portfolio</a></section>
<script>self.__next_f.push([1,` + jsonOf(data[:60]) + `])</script><script>self.__next_f.push([1,` + jsonOf(data[60:]) + `])</script></body></html>`
	p := ExtractPage(page, "https://www.lapa.ninja/post/exe-dev/", true)
	must(t, p.Status == "ready" && p.Work != nil && p.HTML == "<p>A private computer for your agents.</p>", "%+v", p)
	if p.Work == nil {
		return
	}
	w := p.Work
	must(t, w.Name == "exe.dev" && *w.Poster == "https://cdn.lapa.example/assets/images/1x/exe.png" && *w.Site == "https://exe.example/", "%s", jsonOf(w))
	must(t, w.PosterSecond, "its recording shown above its poster")
	must(t, jsonOf(w.Sections) == jsonOf([]Shot{{Name: "Full website video recording", Image: ptr("https://cdn.lapa.example/assets/videos-poster/exe-poster.png"), Film: ptr("https://cdn.lapa.example/assets/videos/exe.mp4")},
		{Name: "Pricing", Image: ptr("https://cdn.lapa.example/assets/images/1x/exe-1.png")}, {Name: "Blog", Image: ptr("https://cdn.lapa.example/assets/images/1x/exe-2.png")}}), "the film first, as the page shows it: %s", jsonOf(w.Sections))
	// Its facts are its details' alone, not the menus' or the similar websites'; its recording, refused to readers, is named
	// by its address with its poster, and not played.
	must(t, jsonOf(w.Facts) == jsonOf([]Fact{{"类别", []string{"Studio", "3D Websites"}}, {"配色", []string{"White", "Blue"}}, {"字体", []string{"GT Alpina"}}, {"字体类别", []string{"Sans-Serif"}}}) &&
		w.Video == nil && w.VideoURL == nil, "%s", jsonOf(w))
}

// A page a gallery's adapter does not recognise is read as any page, never as a broken work.
func TestGalleryAdaptersLeaveOtherPages(t *testing.T) {
	for _, u := range []string{"https://land-book.com/blog/x", "https://minimal.gallery/about/", "https://saaslandingpage.com/deals", "https://vibedesign.tips/zh/privacy/",
		"https://recent.design/jobs", "https://60fps.design/apps/circle", "https://www.rebrand.gallery/studios/motto"} {
		p := ExtractPage(`<html><body><main><p>Just some words about the gallery.</p></main></body></html>`, u, true)
		must(t, p.Work == nil, "%s read as a work", u)
	}
}

// A MaxiBestOf entry is the site's data: first screen, phone, sections, site, description, typefaces with their foundry,
// stack, palette with its colours' names, the colours measured on the site, tags and makers; the same site named in a
// section with less is not the entry.
func TestMaxiBestOfAdapter(t *testing.T) {
	data := `[["ShallowReactive",1],{"site":2,"other":23},` +
		`{"id":3,"url":4,"title":5,"description":6,"image_mobile_preview":7,"published_at":8,"fonts":9,"technologies":12,"color_palette":15,"profiles":18,"sections":20,"color_palette_entry":27,"website_colors":31,"tags":35},` +
		`93464,"https://borisov.example/?ref=maxibestof","Sergey Borisov","Art director.","/api/websites/93464/preview?device=mobile","2026-11-13 15:34:00",` +
		`[10],{"name":11,"profile":25},"Review",[13],{"name":14},"Readymag",[16],{"hex":17},"e5d79b",[19],{"fullname":5},[21],{"image":22,"name":24,"categories":43},"a.png",` +
		`{"id":3,"title":5,"published_at":8},"Hero product shot",{"fullname":26},"Displaay Type Foundry",{"colors":28},[29],{"hex":17,"name":30},"Sand",` +
		`[32,38],{"color":33,"usage":34},"f7f5f2",96.8879,[36],{"name":37},"Technology",{"color":33,"usage":39},14.07,{"category":41},{"name":42},"Hero",[40]]`
	page := `<html><body><h1>Sergey Borisov</h1><a href="/palettes/x"><span class="group-hover:underline">Sergey Borisov’s sand color palette</span></a><script type="application/json" id="__NUXT_DATA__">` + data + `</script></body></html>`
	p := ExtractPage(page, "https://maxibestof.one/websites/93464-sergey-borisov", true)
	must(t, p.Status == "ready" && p.Work != nil && p.HTML == "<p>Art director.</p><p>Sergey Borisov’s sand color palette</p>", "the description and the palette's caption: %+v", p)
	if p.Work == nil {
		return
	}
	w := p.Work
	must(t, *w.Poster == "https://maxibestof.one/api/websites/93464/preview?width=1400" && jsonOf(w.Sections) == jsonOf([]Shot{
		{Name: "Mobile", Image: ptr("https://maxibestof.one/api/websites/93464/preview?device=mobile")},
		{Name: "Hero: Hero product shot", Image: ptr("https://assets.maxibestof.one/cdn-cgi/image/width=1400,quality=80,format=auto/sections/a.png")}}), "%s", jsonOf(w))
	must(t, *w.Site == "https://borisov.example/" && *w.Designer == "Sergey Borisov", "%s", jsonOf(w))
	must(t, jsonOf(w.Facts) == jsonOf([]Fact{{"字体", []string{"Review (Displaay Type Foundry)"}}, {"技术", []string{"Readymag"}}, {"配色", []string{"#E5D79B (Sand)"}},
		{"颜色占比", []string{"#F7F5F2 96.9%"}}, {"类别", []string{"Technology"}}}), "%s", jsonOf(w.Facts))
}

// A Landingfolio entry is the long screenshot, the picture the site shares, each named as the page heads it, its
// palette, categories, when it was added, its site and description, and the site's headline as the page quotes it.
func TestLandingfolioAdapter(t *testing.T) {
	page := `<html><body><div><h1 data-testid="post-title">Agent Reports</h1></div><p data-testid="post-description">One place to report.</p>` +
		`<a data-testid="post-url" href="https://agentreports.example/?ref=landingfolio">Visit site</a>` +
		`<figure><figcaption>Their headline</figcaption><blockquote>“Agents work everywhere. They report here.”</blockquote></figure>` +
		`<dl><div><dd><span>Nov 2026</span>added</dd></div></dl><div><a href="/inspiration/landing-page/saas">Saas</a><a href="/inspiration/landing-page/business">Business</a></div>` +
		`<section id="full-page"><span>Full page</span><h2>Landing Page</h2></section><section id="og-images"><span>OG Images</span><h2>Link preview</h2>` +
		`<div class="border-l-4 pl-3"><p>Agent Reports</p><p>Agent Reports: Agents work everywhere</p><p>One place for your agents' reports.</p></div></section>` +
		`<a href="#og-images" data-testid="post-og-thumb"><img src="https://imgix.example/og/agent.png?w=560&amp;h=294"></a>` +
		`<div class="flex"><div><span style="background-color:#eca738;"></span><span>ECA738</span></div><div><span style="background-color:#9a671f;"></span></div></div>` +
		`<img data-testid="post-screenshot" src="https://imgix.example/agent-desktop.jpg"></body></html>`
	p := ExtractPage(page, "https://www.landingfolio.com/inspiration/post/agent-reports", true)
	must(t, p.Status == "ready" && p.Work != nil && strings.HasPrefix(p.HTML, "<p>One place to report.</p><p>Their headline: ") && strings.Contains(p.HTML, "Agents work everywhere. They report here.") &&
		strings.HasSuffix(p.HTML, "<p>Link preview: Agent Reports: Agents work everywhere. One place for your agents' reports.</p>"), "%+v", p)
	if p.Work == nil {
		return
	}
	w := p.Work
	must(t, *w.Poster == "https://imgix.example/agent-desktop.jpg" && *w.Site == "https://agentreports.example/" &&
		jsonOf(w.Sections) == jsonOf([]Shot{{Name: "Link preview", Image: ptr("https://imgix.example/og/agent.png?q=75&auto=format&w=1600")}}) && w.PosterName == "Landing Page", "%s", jsonOf(w))
	must(t, jsonOf(w.Facts) == jsonOf([]Fact{{"配色", []string{"#ECA738", "#9A671F"}}, {"类别", []string{"Saas", "Business"}}, {"收录", []string{"Nov 2026"}}}), "%s", jsonOf(w.Facts))
}
