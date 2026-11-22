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
<div id="website-tabpane-preview"><div class="website-img-container"><div class="position-relative"><div id="screenshots-root"></div>
  <img src="https://cdn.land-book.example/image/2000x0/website/1/shot" srcset="https://cdn.land-book.example/image/1000x0/website/1/shot 1000w"></div></div></div>
<a class="color-palette-item" style="background-color:#18191a"></a><a class="color-palette-item" style="background-color:#767677"></a>
<a class="color-palette-item" style="background-color:#111111"></a><a class="color-palette-item" style="background-color:#222222"></a><a class="color-palette-item" style="background-color:#333333"></a>
<a class="color-palette-item" style="background-color:#444444"></a><a class="color-palette-item" style="background-color:#555555"></a>
<a href="/?style=pastel" aria-label="Filter websites by style: Pastel Colors">Pastel Colors</a>
<a href="/?platform=webflow" aria-label="Filter websites by platform: Webflow">Webflow</a>
<h1 class="mt-1 h3 mb-1">Sections</h1>
<div id="website-tabpane-sections">` + landBookItem(2700, 3110, "Footer") + landBookItem(0, 2700, "Hero") + landBookItem(3110, 3990, "Features") + `</div>
</div></body></html>`

// A Land-book entry is its sections top to bottom, the hero its first screen, whatever order the page lists them in;
// the gallery's own blurb is no body.
func TestLandBookAdapter(t *testing.T) {
	p := ExtractPage(landBookEntry, "https://land-book.com/websites/95848-smarter-payments-with-trustly", true)
	must(t, p.Status == "ready" && p.Work != nil && p.HTML == "", "a work with no words: %+v", p)
	if p.Work == nil {
		return
	}
	w := *p.Work
	must(t, *w.Poster == landBookCrop(0, 2700), "the hero first: %s", *w.Poster)
	must(t, jsonOf(w.Sections) == jsonOf([]Shot{{"Footer", ptr(landBookCrop(2700, 3110))}, {"Features", ptr(landBookCrop(3110, 3990))}}), "%s", jsonOf(w.Sections))
	must(t, *w.Site == "https://www.trustly.example/" && *w.Host == "trustly.example" && *w.BuiltWith == "Webflow", "%s", jsonOf(w))
	must(t, jsonOf(w.Facts) == jsonOf([]Fact{{"配色", []string{"#18191A", "#767677", "#111111", "#222222", "#333333", "#444444"}}}), "the leading six colours, not the styles: %s", jsonOf(w.Facts))
	must(t, w.Video == nil, "no recording")

	// One not cut into sections is the whole page; its motion preview is the recording.
	whole := strings.Replace(landBookEntry, `<div id="website-tabpane-sections">`+landBookItem(2700, 3110, "Footer")+landBookItem(0, 2700, "Hero")+landBookItem(3110, 3990, "Features")+`</div>`, "", 1)
	whole = strings.Replace(whole, `<div id="website-tabpane-preview">`, `<div id="website-tabpane-preview"><div class="website-motion-preview"><video src="https://storage.land-book.example/motion/1-video-upload"></video></div>`, 1)
	p = ExtractPage(whole, "https://land-book.com/websites/1", true)
	must(t, p.Work != nil && *p.Work.Poster == "https://cdn.land-book.example/image/1000x0/website/1/shot" && len(p.Work.Sections) == 0 &&
		*p.Work.Video == "https://storage.land-book.example/motion/1-video-upload", "%s", jsonOf(p.Work))
}

var minimalEntry = `<html><body><div class="single-post-header"><h1>The Brink Agency</h1>
<div class="buttons"><a class="button" href="https://www.brink.example/?ref=minimal.gallery">brink.example</a></div></div>
<ul class="meta-credits-list"><li><strong>Design, Development</strong> <a href="https://www.brink.example/">The Brink Agency</a></li></ul>
<div class="single-post-gallery-actions"><a href="https://www.brink.example/?ref=minimal.gallery" title="Visit website"></a></div>
<a class="single-post-gallery-slide desktop show"><img src="https://minimal.example/brink.jpg" srcset="https://minimal.example/brink.jpg 1920w, https://minimal.example/brink-1536.jpg 1536w"></a>
<a class="single-post-gallery-slide mobile"><img src="https://minimal.example/brink-mobile.jpg"></a>
</body></html>`

// A Minimal Gallery entry is the site on a desktop, then on a phone, and who made it.
func TestMinimalGalleryAdapter(t *testing.T) {
	p := ExtractPage(minimalEntry, "https://minimal.gallery/the-brink-agency/", true)
	must(t, p.Status == "ready" && p.Work != nil, "%+v", p)
	if p.Work == nil {
		return
	}
	w := p.Work
	must(t, *w.Poster == "https://minimal.example/brink-1536.jpg" && jsonOf(w.Sections) == jsonOf([]Shot{{"Mobile", ptr("https://minimal.example/brink-mobile.jpg")}}), "%s", jsonOf(w))
	must(t, *w.Site == "https://www.brink.example/" && *w.Designer == "The Brink Agency", "%s", jsonOf(w))
}

var saasEntry = `<html><body><article><div><a id="ext-link-1" href="https://www.symmetry.example/">Visit Website</a>
<div><h1>Symmetry</h1><div class="text-sm"><p>An AI-native workspace assistant.</p></div>
<div class="text-sm"><div class="flex"><div class="w-24">Fonts</div><div><a href="/font/geist/">Geist Sans</a>, <a href="/font/inter/">Inter</a></div></div>
<div class="flex"><div class="w-24">Palette</div><div class="flex"><button class="color-box"><span class="color-hex">4ba852</span></button><button class="color-box"><span class="color-hex">fac95c</span></button></div></div>
<div class="flex"><div class="w-24">Stacks</div><div><a href="/technology/next-js/">Next.js</a></div></div>
<div class="flex"><div class="w-24">Tags</div><div><a href="/tag/ai/">AI</a></div></div></div></div></div>
<div><img class="rounded shadow-sm" src="https://saas.example/symmetry-830x6044.png" srcset="https://saas.example/symmetry.png 2x"></div></article></body></html>`

// A SaaS Landing Page entry is the long screenshot, the product's description and its typefaces, palette and stack;
// its tags are left out.
func TestSaasLandingPageAdapter(t *testing.T) {
	p := ExtractPage(saasEntry, "https://saaslandingpage.com/symmetry/", true)
	must(t, p.Status == "ready" && p.Work != nil && p.HTML == "<p>An AI-native workspace assistant.</p>", "%+v", p)
	if p.Work == nil {
		return
	}
	w := p.Work
	must(t, *w.Poster == "https://saas.example/symmetry-830x6044.png" && *w.Site == "https://www.symmetry.example/", "%s", jsonOf(w))
	must(t, jsonOf(w.Facts) == jsonOf([]Fact{{"字体", []string{"Geist Sans", "Inter"}}, {"配色", []string{"#4ba852", "#fac95c"}}, {"技术", []string{"Next.js"}}}), "%s", jsonOf(w.Facts))
}

// A Vibe Design Tips issue is its demo's recording (the H.264 one) from the issue's own card, over the poster the issue
// declares, and the tip: summary, notes and the prompt it comes with.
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
		`{"name":"Whale symbol","mediaKind":"image","fullResolutionUrl":"https://cdn.sanity.io/images/x/whale.png","color":[{"hex":"#000000"},{"hex":"#EEEEEE"}]},` +
		`{"name":"Giant whale close-up","mediaKind":"video","fullResolutionUrl":"https://cdn.rebrand.gallery/shots/docker/whale.mp4","image":{"asset":{"url":"https://cdn.sanity.io/images/x/whale-still.jpg"}},"color":[{"hex":"#4F46E5"},{"hex":"#000000"}]}]}}`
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
	must(t, jsonOf(w.Sections) == jsonOf([]Shot{{"Whale symbol", ptr("https://cdn.sanity.io/images/x/whale.png")}, {"Giant whale close-up", ptr("https://cdn.sanity.io/images/x/whale-still.jpg")}}), "%s", jsonOf(w.Sections))
	must(t, jsonOf(w.Facts) == jsonOf([]Fact{{"配色", []string{"#000000", "#EEEEEE", "#4F46E5"}}, {"字体", []string{"GT Standard", "GT Planar"}}}), "%s", jsonOf(w.Facts))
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
	must(t, jsonOf(p.Work.Sections) == jsonOf([]Shot{{"Boot reveal", ptr("https://assets.awwwards.example/element/boot_static.jpeg")}, {"Case grid", ptr("https://assets.awwwards.example/element/grid.png")}}),
		"%s", jsonOf(p.Work.Sections))
}

// The FWA draws its winners with scripts: a winner is read from its data, its pictures the first screen and the
// screenshots, its film (on Vimeo) left out.
func TestFWAWinner(t *testing.T) {
	must(t, WorkData("https://thefwa.com/w/your-perfect-partner") == "https://thefwa.com/api/winners/your-perfect-partner", "%q", WorkData("https://thefwa.com/w/your-perfect-partner"))
	must(t, WorkData("https://thefwa.com/w/x/y") == "" && WorkData("https://example.com/w/x") == "", "other pages are read as they are")
	data := `{"title":"Your Perfect Partner","project_url":"https://hyundai.example/partner?utm_source=fwa","description":"Find your car like a life partner.",
"images":["submissions/a/1.webp","submissions/a/2.webp","submissions/a/3.webp"],"video_url":"https://player.vimeo.com/video/1","video_poster":"https://i.vimeocdn.example/1.jpg",
"credits":[{"name":"Parallel"},{"name":"INNOCEAN MEA"}]}`
	p := ExtractPage(data, "https://thefwa.com/api/winners/your-perfect-partner", true)
	must(t, p.Status == "ready" && p.Work != nil && p.HTML == "<p>Find your car like a life partner.</p>", "%+v", p)
	if p.Work == nil {
		return
	}
	w := p.Work
	must(t, *w.Poster == "https://thefwa.com/img/submissions/a/1.webp?w=1600" && len(w.Sections) == 2 && *w.Sections[1].Image == "https://thefwa.com/img/submissions/a/3.webp?w=1600", "%s", jsonOf(w))
	must(t, *w.Site == "https://hyundai.example/partner" && *w.Designer == "Parallel、INNOCEAN MEA" && w.Video == nil, "%s", jsonOf(w))
	must(t, ExtractPage(`{"title":""}`, "https://thefwa.com/api/winners/x", true).Work == nil, "no winner, no work")
}

// A Lapa Ninja entry is read from the data its page streams: the home page and the other pages it shows, the site
// without its referral, the description, and the typefaces named rather than the families they fall back to.
func TestLapaNinjaAdapter(t *testing.T) {
	data := `{"gallery":3,"x":[{"videoFile":"exe.mp4","postLink":"https://exe.example/?ref=lapaninja","postTitle":"exe.dev","cdnBase":"https://cdn.lapa.example"}],` +
		`"y":{"mainImageName":"exe.png","gallery":[{"label":"Pricing","imageName":"exe-1.png"},{"label":"Blog","imageName":"exe-2.png"}]},"postDescription":"A private computer for your agents."}`
	// The data streams in two pushes, split mid-value.
	page := `<html><body><nav><a href="/typeface/">Fonts</a></nav><a href="/typeface/gt-alpina/">GT Alpina</a><a href="/typeface/sans-serif/">Sans-Serif</a>
<script>self.__next_f.push([1,` + jsonOf(data[:60]) + `])</script><script>self.__next_f.push([1,` + jsonOf(data[60:]) + `])</script></body></html>`
	p := ExtractPage(page, "https://www.lapa.ninja/post/exe-dev/", true)
	must(t, p.Status == "ready" && p.Work != nil && p.HTML == "<p>A private computer for your agents.</p>", "%+v", p)
	if p.Work == nil {
		return
	}
	w := p.Work
	must(t, w.Name == "exe.dev" && *w.Poster == "https://cdn.lapa.example/assets/images/1x/exe.png" && *w.Site == "https://exe.example/", "%s", jsonOf(w))
	must(t, jsonOf(w.Sections) == jsonOf([]Shot{{"Pricing", ptr("https://cdn.lapa.example/assets/images/1x/exe-1.png")}, {"Blog", ptr("https://cdn.lapa.example/assets/images/1x/exe-2.png")}}), "%s", jsonOf(w.Sections))
	must(t, jsonOf(w.Facts) == jsonOf([]Fact{{"字体", []string{"GT Alpina"}}}) && w.Video == nil, "%s", jsonOf(w))
}

// A page a gallery's adapter does not recognise is read as any page, never as a broken work.
func TestGalleryAdaptersLeaveOtherPages(t *testing.T) {
	for _, u := range []string{"https://land-book.com/blog/x", "https://minimal.gallery/about/", "https://saaslandingpage.com/deals", "https://vibedesign.tips/zh/privacy/",
		"https://recent.design/jobs", "https://60fps.design/apps/circle", "https://www.rebrand.gallery/studios/motto"} {
		p := ExtractPage(`<html><body><main><p>Just some words about the gallery.</p></main></body></html>`, u, true)
		must(t, p.Work == nil, "%s read as a work", u)
	}
}

// A MaxiBestOf entry is the site's data: first screen, phone, sections, site, description, typefaces, stack, palette
// and makers; the same site named in a section with less is not the entry.
func TestMaxiBestOfAdapter(t *testing.T) {
	data := `[["ShallowReactive",1],{"site":2,"other":23},` +
		`{"id":3,"url":4,"title":5,"description":6,"image_mobile_preview":7,"published_at":8,"fonts":9,"technologies":12,"color_palette":15,"profiles":18,"sections":20},` +
		`93464,"https://borisov.example/?ref=maxibestof","Sergey Borisov","Art director.","/api/websites/93464/preview?device=mobile","2026-11-13 15:34:00",` +
		`[10],{"name":11},"Review",[13],{"name":14},"Readymag",[16],{"hex":17},"e5d79b",[19],{"fullname":5},[21],{"image":22,"name":24},"a.png",` +
		`{"id":3,"title":5,"published_at":8},"Hero"]`
	page := `<html><body><h1>Sergey Borisov</h1><script type="application/json" id="__NUXT_DATA__">` + data + `</script></body></html>`
	p := ExtractPage(page, "https://maxibestof.one/websites/93464-sergey-borisov", true)
	must(t, p.Status == "ready" && p.Work != nil && p.HTML == "<p>Art director.</p>", "%+v", p)
	if p.Work == nil {
		return
	}
	w := p.Work
	must(t, *w.Poster == "https://maxibestof.one/api/websites/93464/preview?width=1400" && jsonOf(w.Sections) == jsonOf([]Shot{
		{"Mobile", ptr("https://maxibestof.one/api/websites/93464/preview?device=mobile")},
		{"Hero", ptr("https://assets.maxibestof.one/cdn-cgi/image/width=1400,quality=80,format=auto/sections/a.png")}}), "%s", jsonOf(w))
	must(t, *w.Site == "https://borisov.example/" && *w.Designer == "Sergey Borisov", "%s", jsonOf(w))
	must(t, jsonOf(w.Facts) == jsonOf([]Fact{{"字体", []string{"Review"}}, {"技术", []string{"Readymag"}}, {"配色", []string{"#E5D79B"}}}), "%s", jsonOf(w.Facts))
}

// A Landingfolio entry is the long screenshot, the picture the site shares, its palette, site and description.
func TestLandingfolioAdapter(t *testing.T) {
	page := `<html><body><div><h1 data-testid="post-title">Agent Reports</h1></div><p data-testid="post-description">One place to report.</p>` +
		`<a data-testid="post-url" href="https://agentreports.example/?ref=landingfolio">Visit site</a>` +
		`<a href="#og-images" data-testid="post-og-thumb"><img src="https://imgix.example/og/agent.png?w=560&amp;h=294"></a>` +
		`<div class="flex"><div><span style="background-color:#eca738;"></span><span>ECA738</span></div><div><span style="background-color:#9a671f;"></span></div></div>` +
		`<img data-testid="post-screenshot" src="https://imgix.example/agent-desktop.jpg"></body></html>`
	p := ExtractPage(page, "https://www.landingfolio.com/inspiration/post/agent-reports", true)
	must(t, p.Status == "ready" && p.Work != nil && p.HTML == "<p>One place to report.</p>", "%+v", p)
	if p.Work == nil {
		return
	}
	w := p.Work
	must(t, *w.Poster == "https://imgix.example/agent-desktop.jpg?q=80&auto=format&w=1440" && *w.Site == "https://agentreports.example/" &&
		jsonOf(w.Sections) == jsonOf([]Shot{{"OG Image", ptr("https://imgix.example/og/agent.png?q=75&auto=format&w=1200")}}), "%s", jsonOf(w))
	must(t, jsonOf(w.Facts) == jsonOf([]Fact{{"配色", []string{"#ECA738", "#9A671F"}}}), "%s", jsonOf(w.Facts))
}
