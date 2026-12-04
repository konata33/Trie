package extract

import (
	"strings"
	"testing"
)

// partsPage is an article page whose body is words, then body, then more words.
func partsPage(head, body string) string {
	prose := strings.Repeat("<p>Anchoring a tooltip to its button used to take a library; now the browser does the positioning for us.</p>", 4)
	return `<html><head>` + head + `<meta property="og:type" content="article"></head><body><main><article><h1>Anchors</h1>` + prose + body + prose + `</article></main></body></html>`
}

// A line in a box with an icon is a paragraph; a list item's words in a box of their own stay in the item, even when
// most of them are a link; a box of links in the page's footer is not touched.
func TestInlineBoxes(t *testing.T) {
	p := ExtractPage(partsPage("", `<div class="note"><div class="i-arrows"></div><span>Cross-posted with </span><a href="https://x.example/docs">Devframe Documentation</a>.</div>`+
		`<p>Read more:</p><ul><li><span><svg><path d="M0 0"/></svg></span><div><a href="https://css-tricks.com/guide/">CSS Tricks Anchor Positioning Guide<span>(opens in new tab)</span></a>, by Juan Diego Rodríguez.</div></li>`+
		`<li><div><a href="https://web.dev/anchor/">web.dev introduction</a>, by Una Kravets.</div></li></ul>`), "https://x.example/anchors/", true)
	for _, want := range []string{"Cross-posted with", `CSS Tricks Anchor Positioning Guide</a>, by Juan Diego Rodríguez.`, "by Una Kravets."} {
		if !strings.Contains(p.HTML, want) {
			t.Errorf("no %q in %s", want, p.HTML)
		}
	}
	if strings.Contains(p.HTML, "opens in new tab") {
		t.Errorf("a link's words for screen readers kept: %s", p.HTML)
	}
}

// A tooltip beside a word is a note: the word stays, its mark goes, a numbered link leads to the note after the article.
func TestTooltipNotes(t *testing.T) {
	p := ExtractPage(partsPage("", `<p>I think the <button><span>Pareto principle<span>?</span></span></button><span role="tooltip" id="t1"><span>The 80/20 rule: 80% of outputs come from 20% of inputs.</span><svg></svg></span> applies here.</p>`+
		`<p>Our target will span across all three columns.<button><span>*</span></button><span role="tooltip"><span>We can also set <code>span-all</code>.</span></span></p>`), "https://x.example/anchors/", true)
	for _, want := range []string{`Pareto principle<sup id="reader-ref-1"><a href="#reader-note-1">1</a></sup> applies here`,
		`columns.<sup id="reader-ref-2"><a href="#reader-note-2">2</a></sup>`, `<li id="reader-note-1">`, "The 80/20 rule", `<li id="reader-note-2">`, "<code>span-all</code>"} {
		if !strings.Contains(p.HTML, want) {
			t.Errorf("no %q in %s", want, p.HTML)
		}
	}
	if strings.Contains(p.HTML, "principle?") || strings.Index(p.HTML, "The 80/20 rule") < strings.Index(p.HTML, "applies here") {
		t.Errorf("the note is in the sentence: %s", p.HTML)
	}
}

// An old-style anchor's name lands on its block as an id; a figure's own header stays; Prism's comments stay in code.
func TestAnchorsHeadersAndComments(t *testing.T) {
	p := ExtractPage(partsPage("", `<p><a href="#after-spoilers">Jump to after the spoilers.</a></p><p><a name="after-spoilers"></a> The lesson for AI might be similar to the film's.</p>`+
		`<figure><header><div>The same handler, mounted natively</div></header><pre><code class="language-ts">app.all(base, handler)</code></pre></figure>`+
		`<pre><code class="language-css"><span class="token comment">/* any animation goes here */</span>
.a { color: red; }</code></pre>`), "https://x.example/anchors/", true)
	for _, want := range []string{`id="after-spoilers"`, "The same handler, mounted natively", "/* any animation goes here */"} {
		if !strings.Contains(p.HTML, want) {
			t.Errorf("no %q in %s", want, p.HTML)
		}
	}
}

// An anchor a link of the article goes to stays on a link and on a picture as on any element (a footnote's empty
// <a id>, a diagram's <img id>), also once the pictures are saved.
func TestExtractedAnchors(t *testing.T) {
	got := ExtractFeedBody(`<p>See <a href="#fn1">the note</a> and <a href="#diagram">the diagram</a>.</p><img id="diagram" src="/large.png" alt="The diagram">`+
		`<ol><li><a id="fn1"></a>Author's note.</li></ol>`, "https://x.example/post/", "body")
	for _, html := range []string{got.HTML, CacheImages(got.HTML, map[string]string{})} {
		if !strings.Contains(html, `<a id="fn1"></a>`) || !strings.Contains(html, `<img id="diagram"`) {
			t.Errorf("anchors lost: %s", html)
		}
	}
}

// A scrollytelling page's pictures go beside their words, once; the sticky stack's copies go.
func TestScrollySlides(t *testing.T) {
	var stack, text strings.Builder
	for _, n := range []string{"1", "2", "3"} {
		stack.WriteString(`<picture><img src="/slide-` + n + `.jpg" alt=""></picture>`)
		text.WriteString(`<div class="mobile-image" data-for-slide="` + n + `"><picture><img src="/slide-` + n + `.jpg" alt=""></picture></div>`)
	}
	for _, n := range []string{"1", "2", "3"} {
		text.WriteString(`<div data-slide="` + n + `"><p>Slide ` + n + ` says something about planning with agents, at some length.</p></div>`)
	}
	page := partsPage(`<style>.mobile-image{display:none}</style>`, `<div class="scrolly"><div class="scrolly-images">`+stack.String()+`</div><div class="scrolly-text">`+text.String()+`</div></div>`)
	p := ExtractPage(page, "https://x.example/talk/", true)
	if strings.Count(p.HTML, "slide-2.jpg") != 1 || strings.Index(p.HTML, "slide-2.jpg") > strings.Index(p.HTML, "Slide 2 says") ||
		strings.Index(p.HTML, "slide-2.jpg") < strings.Index(p.HTML, "Slide 1 says") {
		t.Errorf("slides out of place: %s", p.HTML)
	}
}

// The byline is the author the page declares: its article's author in its structured data, by @id when need be, else
// its meta author; a site's address is no author.
func TestPageByline(t *testing.T) {
	for _, c := range []struct{ head, want string }{
		{`<script type="application/ld+json">{"@graph":[{"@type":"BlogPosting","author":{"@id":"#me"}},{"@type":"Person","@id":"#me","name":"Albert Zhang"}]}</script>`, "Albert Zhang"},
		{`<script type="application/ld+json">{"@type":["Article"],"author":[{"name":"Megan Chan"},{"name":"Rachel Banawa"}]}</script>`, "Megan Chan, Rachel Banawa"},
		{`<meta name="author" content="Josh W. Comeau">`, "Josh W. Comeau"},
		{`<script type="application/ld+json">{"@type":"BlogPosting","author":{"@id":"https://x.example/#author"}}</script>` +
			`<script type="application/ld+json">{"@type":"Person","@id":"https://x.example/#author","name":"东坡肘子 (徐杨)"}</script>`, "东坡肘子 (徐杨)"},
		{`<meta property="article:author" content="https://x.example/about">`, ""},
	} {
		if got := ExtractPage(partsPage(c.head, ""), "https://x.example/a/", true).Byline; got != c.want {
			t.Errorf("byline %q, want %q", got, c.want)
		}
	}
}

// What the rules must leave alone (each a page that could fool them): a picture an article shows again at its end, a
// slide rule short of three pairs, a caption that begins with a language's name, a line of links with an icon, a copy
// button's tooltip, a heading whose only words are for screen readers, a heading's link to another place; and where a
// lone anchor lands, how notes are numbered when one is lost, and whose byline is the page's.
func TestPartsLeaveAlone(t *testing.T) {
	var stack, text strings.Builder
	for _, n := range []string{"1", "2", "3"} {
		stack.WriteString(`<picture><img src="/slide-` + n + `.jpg" alt=""></picture>`)
		text.WriteString(`<div class="m" data-for-slide="` + n + `"><img src="/slide-` + n + `.jpg" alt=""></div><div data-slide="` + n + `"><p>Slide ` + n + `.</p></div>`)
	}
	doc := domFor(`<div><div class="stack">` + stack.String() + `</div><div>` + text.String() + `</div></div><figure><img src="/slide-1.jpg"><figcaption>The first slide again.</figcaption></figure>`)
	scrollySlides(doc)
	if html := outerHTML(doc); strings.Count(html, "slide-1.jpg") != 2 || strings.Count(html, "slide-2.jpg") != 1 {
		t.Errorf("slides: %s", html)
	}
	doc = domFor(`<div class="stack"><img src="/a.jpg"><img src="/b.jpg"></div><div class="m" data-for-slide="1"><img src="/a.jpg"></div><div data-slide="1"><p>One.</p></div>`)
	scrollySlides(doc)
	if html := outerHTML(doc); strings.Count(html, "a.jpg") != 2 || !strings.Contains(html, `class="m"`) {
		t.Errorf("one pair changed the page: %s", html)
	}

	p := ExtractPage(partsPage("", `<figure><figcaption>Go, unlike the previous example, requires explicit cleanup.</figcaption><pre><code class="language-go">defer f.Close()</code></pre></figure>`), "https://x.example/a/", true)
	if !strings.Contains(p.HTML, "requires explicit cleanup") {
		t.Errorf("a caption beginning with a language went: %s", p.HTML)
	}

	doc = domFor(`<article><div><div class="icon"></div>More: <a href="/a">First useful guide</a> · <a href="/b">Second useful guide</a></div></article>`)
	inlineBoxes(doc)
	if query(doc, "article > div") == nil {
		t.Errorf("a line of links became a paragraph: %s", outerHTML(doc))
	}

	doc = domFor(`<p>Run it:</p><div class="code"><button>Copy</button><span role="tooltip">Copy to clipboard</span><pre><code>go run .</code></pre></div>`)
	if notes := tooltipNotes(doc); len(notes) != 0 {
		t.Errorf("a copy button's tooltip is a note: %q", notes)
	}

	doc = domFor(`<h2><svg></svg><span class="sr-only">Warning</span></h2><p><a href="/x">Read it<span class="sr-only">, the guide</span></a></p>`)
	readerOnlyWords(doc)
	if html := outerHTML(doc); !strings.Contains(html, "Warning") || strings.Contains(html, "the guide") {
		t.Errorf("screen-reader words: %s", html)
	}

	doc = domFor(`<article><p>Before.</p><a name="after"></a><h2>After</h2><p>Words.</p></article>`)
	namedAnchors(doc)
	if query(doc, `h2[id="after"]`) == nil {
		t.Errorf("a lone anchor: %s", outerHTML(doc))
	}

	doc = domFor(`<p>Read <a href="#tip">this section</a> first.</p><h2 id="tip"><a href="#reference">Link</a> relationship semantics</h2><p id="reference">The linked explanation.</p>` +
		`<section id="setup"><h2>Setup<a href="#setup">¶</a></h2></section>`)
	headingSelfLinks(doc)
	if query(doc, `h2 a[href="#reference"]`) == nil || query(doc, `h2 a[href="#setup"]`) != nil {
		t.Errorf("a heading's link to another place went, or one to its own section stayed: %s", outerHTML(doc))
	}

	got := withNotes(`<p>Only the second<sup id="reader-ref-2"><a href="#reader-note-2">2</a></sup>.</p>`, []string{"First.", "Second."})
	if !strings.Contains(got, `<sup id="reader-ref-1"><a href="#reader-note-1">1</a></sup>`) || !strings.Contains(got, `<li id="reader-note-1">Second.</li>`) || strings.Contains(got, "First.") {
		t.Errorf("notes numbered again: %s", got)
	}

	related := `<script type="application/ld+json">[{"@type":"Article","url":"https://x.example/other/","author":{"name":"Bob"}},` +
		`{"@type":"Article","url":"https://x.example/a/","author":{"name":"Alice"}}]</script>`
	if b := ExtractPage(partsPage(related, ""), "https://x.example/a/", true).Byline; b != "Alice" {
		t.Errorf("byline %q, want the page's own article's", b)
	}
	unsure := `<script type="application/ld+json">[{"@type":"Article","author":{"name":"Bob"}},{"@type":"Article","author":{"name":"Alice"}}]</script><meta name="author" content="Carol">`
	if b := ExtractPage(partsPage(unsure, ""), "https://x.example/a/", true).Byline; b != "Carol" {
		t.Errorf("byline %q, want the meta author when the articles disagree", b)
	}
}

// A section's h2 after the article's first paragraph stays though it repeats part of the title; the title's own
// repeat at the top still goes. A picture in a zoom button, a link card, the lead beside the title stay; a related
// posts box and a heading's link to itself go, the heading's words staying.
func TestMorePartsKept(t *testing.T) {
	prose := "<p>Responsive design is about more than resizing a browser window, and few of us test the other contexts.</p>"
	page := `<html><head><title>Beyond the viewport: Introducing Site Seeing</title><meta property="og:type" content="article"></head><body>` +
		`<header class="post-header"><h1>Beyond the viewport: Introducing Site Seeing</h1><p class="article__teaser">Why testing for the viewport size is not enough, and a look at a tool.</p></header>` +
		`<main><article><h2>Beyond the viewport: Introducing Site Seeing</h2>` + prose + prose +
		`<h2 id="intro">Introducing Site Seeing</h2>` + prose +
		`<figure><button type="button" aria-label="Zoom image"><img src="/diagram.png" alt="A diagram of teams"></button></figure>` +
		`<div class="linkCard"><a href="https://lab.example/site-seeing/"><img src="/thumb.jpg" alt=""><div><p class="t">Site Seeing</p><p class="d">See how a page behaves in docked tools and split views.</p></div></a></div>` +
		prose + `<h3 id="who"><a class="header-anchor" href="#who">我们是谁？</a></h3>` + prose +
		`<div class="next-posts"><div class="title">相关文章</div><div class="list"><a href="/p/223">设计素材周刊 223 期</a></div></div></article></main></body></html>`
	p := ExtractPage(page, "https://x.example/beyond/", true)
	for _, want := range []string{`<h2 id="intro">Introducing Site Seeing</h2>`, "Why testing for the viewport size", `src="https://x.example/diagram.png"`,
		`<a href="https://lab.example/site-seeing/">Site Seeing</a> — See how a page behaves`, "我们是谁？"} {
		if !strings.Contains(p.HTML, want) {
			t.Errorf("no %q in %s", want, p.HTML)
		}
	}
	for _, gone := range []string{"相关文章", "header-anchor", `href="#who"`} {
		if strings.Contains(p.HTML, gone) {
			t.Errorf("%q kept in %s", gone, p.HTML)
		}
	}
	if strings.Count(p.HTML, "Beyond the viewport") > 0 {
		t.Errorf("the title's repeat at the top kept: %s", p.HTML)
	}
	doc := domFor(`<nav><div><a href="/x"><img src="/t.jpg"><div><p>Home page</p><p>Back to the start of the site.</p></div></a></div></nav>`)
	linkCards(doc)
	if query(doc, "nav a img") == nil {
		t.Errorf("a card in the navigation changed: %s", outerHTML(doc))
	}
}

// A footnote's copy shown on hover beside its mark goes; the footnote in the page's list stays.
func TestInlineFootnotes(t *testing.T) {
	p := ExtractPage(partsPage("", `<p><a href="https://nudeps.dev">Nudeps</a><span class="footnote-container"><sup class="footnote-ref"><a href="#fn1" id="fnref1" role="doc-noteref">1</a></sup>`+
		`<span role="doc-footnote" class="footnote-text">Read it as nude deps or new deps.</span></span> is a lightweight build tool that vendors dependencies locally for you.</p>`+
		`<section class="footnotes"><details><summary>1 footnote</summary><ol class="footnotes-list" role="doc-endnotes">`+
		`<li id="fn1" class="footnote-item" role="doc-footnote"><p>Read it as nude deps or new deps. <a href="#fnref1" class="footnote-backref">↩︎</a></p></li></ol></details></section>`), "https://x.example/nudeps/", true)
	if strings.Count(p.HTML, "Read it as nude deps") != 1 || strings.Contains(p.HTML, "new deps.</span> is") {
		t.Errorf("footnote copies: %s", p.HTML)
	}
}

// A section of other posts to read next goes, heading and links; a section of the article whose heading says the same
// but holds words stays.
func TestReadNextGoes(t *testing.T) {
	p := ExtractPage(partsPage("", `<h2>Read next</h2><ul><li><a href="/a">Using Ghost as a CMS</a></li><li><a href="/b">The side project prophecy</a></li></ul>`+
		`<h2>Further reading</h2><p>Lucy Suchman's book is the place to start, and it reads well even forty years on.</p>`), "https://x.example/post/", true)
	if strings.Contains(p.HTML, "Read next") || strings.Contains(p.HTML, "Using Ghost") || !strings.Contains(p.HTML, "Lucy Suchman") {
		t.Errorf("read next: %s", p.HTML)
	}
}

// A link the reader keeps no link to keeps its address after its words, once.
func TestAddressLinks(t *testing.T) {
	p := ExtractPage(partsPage("", `<p>Turn on <a href="chrome://flags#enable-experimental-web-platform-features">the experimental web platform features flag</a> first, then reload the demo page in the browser.</p>`+
		`<p>Questions are welcome: <a href="mailto:sara%40example.com?subject=Hi">write to me</a>, or mail <a href="mailto:me@example.com">me@example.com</a> directly, any day.</p>`+
		`<p>有问题请<a href="mailto:yf@example.com">邮件联系</a>，我会尽快回复每一封来信，谢谢大家的支持。</p>`), "https://x.example/post/", true)
	for _, want := range []string{"features flag (chrome://flags#enable-experimental-web-platform-features) first", "write to me (sara@example.com),", "邮件联系（yf@example.com）"} {
		if !strings.Contains(p.HTML, want) {
			t.Errorf("%q missing: %s", want, p.HTML)
		}
	}
	if strings.Count(p.HTML, "me@example.com") != 1 {
		t.Errorf("an address the line shows is not repeated: %s", p.HTML)
	}
}
