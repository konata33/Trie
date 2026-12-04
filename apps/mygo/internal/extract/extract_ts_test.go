package extract

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"trie/internal/library"
	"trie/internal/web"
)

// Extraction and gallery-page cases, one Go test each.

const (
	tsBase  = "https://example.com/posts/story"
	tsProse = "This is a useful public article about reading and engineering. It contains enough actual prose to be read independently, with clear explanations and practical examples. "
)

var prose3 = strings.Repeat(tsProse, 3)

func tsPageHTML(content string, head ...string) string {
	return `<html><head><title>A useful story</title>` + strings.Join(head, "") + `</head><body><article><h1>A useful story</h1><p>` + prose3 + `</p>` + content + `</article></body></html>`
}

func must(t *testing.T, ok bool, format string, args ...any) {
	t.Helper()
	if !ok {
		t.Errorf(format, args...)
	}
}

func match(pattern, s string) bool { return regexp.MustCompile(pattern).MatchString(s) }

func TestLegacyArticleNeedsTrust(t *testing.T) {
	page := "<html><body><h1>Old essay</h1><p>" + strings.Repeat("A real public essay with substantial original prose and useful explanations. ", 20) + "</p></body></html>"
	must(t, ExtractPage(page, "https://writer.example/essay.html", false).Status == "unavailable", "untrusted legacy page read")
	r := ExtractPage(page, "https://writer.example/essay.html", true)
	must(t, r.Status == "ready" && r.TextLength > 500, "%+v", r)
}

func TestKeepsStructureCodeTablesImages(t *testing.T) {
	r := ExtractPage(tsPageHTML(`<pre><code class="language-ts noise">const a = 1</code></pre><table><caption>Results</caption><tr><th>Category</th><th>Value</th></tr><tr><td>Reading</td><td>42</td></tr></table><figure><img src="../picture.png"><figcaption>A picture</figcaption></figure><a href="/more">More</a>`), tsBase, false)
	must(t, r.Status == "ready", "status %s", r.Status)
	must(t, strings.Contains(r.HTML, `<code class="language-ts">`) && strings.Contains(r.HTML, "<table>"), "%s", r.HTML)
	must(t, slices.Equal(r.Images, []string{"https://example.com/picture.png"}) && slices.Equal(r.Links, []string{"https://example.com/more"}), "%v %v", r.Images, r.Links)
}

func TestStripsUnsafeContent(t *testing.T) {
	// Extraction runs no scripts, so the page's script cannot have run.
	r := ExtractPage(tsPageHTML(`<script>globalThis.extractExecuted = true</script><p onclick="alert(1)" style="color:red" class="noise">Visible words</p><svg><text>SVG secret</text></svg><iframe src="https://evil.example"></iframe><a href="javascript&#58;alert(1)">Bad</a><img src="data:image/png;base64,AAAA"><a href="http://0x7f000001/private">Loopback</a><img src="https://[::ffff:127.0.0.1]/a"><img src="https://user:pass@example.com/a"><a href="http://internal.local/a">Local</a><a href="https://%6cocalhost/a">Encoded host</a>`), tsBase, false)
	must(t, r.Status == "ready", "status %s", r.Status)
	must(t, !match(`(?i)script|onclick|style=|noise|svg|iframe|javascript:|data:|127\.0\.0\.1|0x7f|localhost|internal\.local|user:pass|SVG secret`, r.HTML), "%s", r.HTML)
	must(t, len(r.Images) == 0 && len(r.Links) == 0, "%v %v", r.Images, r.Links)
}

func TestHiddenContentExcluded(t *testing.T) {
	r := ExtractPage(tsPageHTML(`<p hidden>Hidden secret</p><div class="private">CSS secret</div><div style="display:none">Inline secret</div><script src="https://never-fetch.invalid/code.js"></script><script type="application/json">{"body":"Hydration secret"}</script><section class="comments">Comment secret</section>`, `<style>.private{display:none}</style>`), tsBase, false)
	must(t, r.Status == "ready" && !match(`Hidden secret|CSS secret|Inline secret|Hydration secret|Comment secret|never-fetch`, r.HTML), "%s %s", r.Status, r.HTML)
}

// Between two !important rules the more specific wins, a later one only at equal specificity, as a browser has it.
func TestImportantBySpecificity(t *testing.T) {
	r := ExtractPage(tsPageHTML(`<p class="row" id="kept">Shown by the more specific rule.</p><p class="a b">Shown by the later rule.</p><p class="c d">Hidden by the more specific rule.</p>`,
		`<style>#kept{display:block!important}.row{display:none!important}.a{display:none!important}.b{display:block!important}.c.d{display:none!important}.d{display:block!important}</style>`), tsBase, false)
	must(t, r.Status == "ready" && strings.Contains(r.HTML, "Shown by the more specific") && strings.Contains(r.HTML, "Shown by the later") && !strings.Contains(r.HTML, "Hidden by"), "%s", r.HTML)
}

func TestReactPlacementsRestoreSegments(t *testing.T) {
	page := `<html><body><template id="B:0"></template><div hidden id="S:0"><main><template id="P:1"></template></main></div><div hidden id="S:1"><div class="contents [&_[data-comment-gutter-host]]:lg:!pr-0"><article><h1>Streamed story</h1><p>` + prose3 + `</p><div hidden>Ordinary hidden secret</div></article></div></div><script>$RS=function(a,b){return a+b;};$RS("S:1","P:1")</script><script>$RC=function(a,b){return a+b;};$RC("B:0","S:0")</script></body></html>`
	r := ExtractPage(page, tsBase, false)
	must(t, r.Status == "ready" && strings.Contains(r.HTML, "useful public article") && !match(`Ordinary hidden secret|\$RS|\$RC|return a`, r.HTML), "%s %s", r.Status, r.HTML)
}

// A completed boundary's content replaces its fallback (innei.in's code blocks streamed in after "CodeBlock
// Loading..."); a nested boundary's markers do not end it early, and without the closing marker the fallback stays.
func TestReactBoundaryDropsFallback(t *testing.T) {
	page := `<html><body><article><p>` + prose3 + `</p><div><!--$?--><template id="B:3"></template><div class="h-[500px]">CodeBlock Loading...</div><!--$--><p>Nested fallback</p><!--/$--><!--/$--></div><p>After the code.</p></article>` +
		`<div hidden id="S:3"><pre><code>const styles = stylex.create({})</code></pre></div><script>$RC("B:3","S:3")</script></body></html>`
	r := ExtractPage(page, tsBase, false)
	must(t, r.Status == "ready" && strings.Contains(r.HTML, "stylex.create") && strings.Contains(r.HTML, "After the code.") && !match(`Loading|Nested fallback`, r.HTML), "%s %s", r.Status, r.HTML)
	open := strings.Replace(page, `<!--/$--><!--/$-->`, ``, 1)
	r = ExtractPage(open, tsBase, false)
	must(t, strings.Contains(r.HTML, "stylex.create") && strings.Contains(r.HTML, "CodeBlock Loading"), "an unclosed boundary lost its fallback: %s", r.HTML)
}

// A feed that wrote its h2s as bare lines between paragraphs (Smashing Magazine) gets them back, a level above its own
// h3s; a line ending as a sentence, or text running on in a paragraph, stays as it is.
func TestFeedLooseLinesAreHeadings(t *testing.T) {
	body := `<p>` + prose3 + `</p>
Finding The Break-even Line
<p>Every interface change costs the user something.</p>
<h3>Question 1: Does This Reduce The Effort?</h3>
<p>Count everything the task asks.</p>
This line ends as a sentence.
<p>More words.</p>`
	r := ExtractFeedBody(body, tsBase, "body")
	must(t, strings.Contains(r.HTML, "<h2>Finding The Break-even Line</h2>") && strings.Contains(r.HTML, "<h3>Question 1") &&
		!strings.Contains(r.HTML, "<h2>This line"), "%s", r.HTML)
}

// A code box's language label above its pre becomes the code's language, the first of a list of names; a pre naming its
// own keeps it and a line above it, but not its figure's caption naming a language.
func TestCodeBoxLabelIsLanguage(t *testing.T) {
	page := `<html><body><article><p>` + prose3 + `</p><div><div><div><span>TSX</span><button type="button">复制</button></div><div><pre><code>const a = 1</code></pre></div></div></div>` +
		`<div><p>CSS</p><pre><code class="language-scss">.a{}</code></pre></div>` +
		`<figure><figcaption><span>Plain text</span></figcaption><pre><code class="language-text">a → b</code></pre></figure>` +
		`<figure><figcaption>HTML, XML</figcaption><pre><code>&lt;p&gt;</code></pre></figure></article></body></html>`
	r := ExtractPage(page, tsBase, false)
	must(t, strings.Contains(r.HTML, `class="language-tsx"`) && !match(`TSX|复制|Plain text|HTML, XML`, r.HTML) && strings.Contains(r.HTML, "language-scss") &&
		strings.Contains(r.HTML, ">CSS<") && strings.Contains(r.HTML, `class="language-html"`), "%s", r.HTML)
}

func TestReactPlacementsIgnoredUnlessDirect(t *testing.T) {
	for _, script := range []string{``, `if(false)$RS("S:1","P:1");`, `$RS=function(){};if(false)$RS("S:1","P:1");`, `if(false){noop();$RS("S:1","P:1");}`, `setTimeout(()=>{$RS("S:1","P:1")},0)`, `const text='$RS("S:1","P:1");';`, `function later(){noop();$RS("S:1","P:1");}`, strings.Repeat(`$RS("S:1","P:1");`, 101)} {
		page := `<template id="P:1"></template><div hidden id="S:1"><article><p>` + prose3 + `</p></article></div><script>` + script + `</script>`
		must(t, ExtractPage(page, tsBase, false).Status == "unavailable", "placed by %q", script)
	}
	duplicates := `<template id="P:1"></template><template id="P:1"></template><div hidden id="S:1"><article><p>` + prose3 + `</p></article></div><script>$RS("S:1","P:1")</script>`
	must(t, ExtractPage(duplicates, tsBase, false).Status == "unavailable", "placed into a duplicate target")
	for _, pair := range [][2]string{{"span", "template"}, {"div", "div"}} {
		invalid := fmt.Sprintf(`<%[2]s id="P:1"></%[2]s><%[1]s hidden id="S:1"><article><p>%[3]s</p></article></%[1]s><script>$RS("S:1","P:1")</script>`, pair[0], pair[1], prose3)
		must(t, ExtractPage(invalid, tsBase, false).Status == "unavailable", "placed %v", pair)
	}
}

func TestStreamedRestrictedStaysRestricted(t *testing.T) {
	page := `<head><meta name="description" content="A public introduction."><script type="application/ld+json">{"@type":"Article","isAccessibleForFree":false}</script></head><body><template id="B:0"></template><div hidden id="S:0"><article><p>` + prose3 + `</p><p>Paid streamed chapter.</p></article></div><script>$RC("B:0","S:0")</script></body>`
	r := ExtractPage(page, tsBase, false)
	must(t, r.Status == "restricted" && strings.Contains(r.HTML, "A public introduction") && !match(`useful public article|Paid streamed`, r.HTML), "%s %s", r.Status, r.HTML)
}

func TestSemanticEvidenceAndTinyPages(t *testing.T) {
	must(t, ExtractPage(`<div>`+prose3+`</div>`, tsBase, false).Status == "unavailable", "a bare div")
	must(t, ExtractPage(`<main><article><p>`+prose3+`</p></article><article><p>`+prose3+`</p></article></main>`, tsBase, false).Status == "unavailable", "two articles")
	must(t, ExtractPage(`<article><h1>Short</h1><p>No body.</p></article>`, tsBase, false).Status == "unavailable", "a tiny article")
	must(t, ExtractPage(`<article><h1>A photo essay</h1><figure><img src="/picture.jpg"><figcaption>A distant mountain</figcaption></figure></article>`, tsBase, false).Status == "ready", "a photo essay")
}

func TestRestrictedSchemaKeepsExcerpt(t *testing.T) {
	r := ExtractPage(tsPageHTML(`<div hidden>Paid private text</div>`, `<meta name="description" content="Public publisher introduction."><script type="application/ld+json">{"@type":"BlogPosting","isAccessibleForFree":false,"articleBody":"Private schema body"}</script>`), tsBase, false)
	must(t, r.Status == "restricted" && strings.Contains(r.HTML, "Public publisher introduction") && !match(`Paid private|Private schema`, r.HTML), "%s %s", r.Status, r.HTML)
	wall := ExtractPage(tsPageHTML(`<div class="paywall"><p>Subscribe to continue reading</p><button>Subscribe</button></div>`), tsBase, false)
	must(t, wall.Status == "restricted" && !strings.Contains(wall.HTML, "Subscribe"), "%s %s", wall.Status, wall.HTML)
	must(t, ExtractPage(tsPageHTML(`<form class="paywall"><input type="password">Log in to read</form>`), tsBase, false).Status == "restricted", "a login form")
	must(t, ExtractPage(tsPageHTML(`<p>The article explains how to subscribe and log in to a service.</p>`), tsBase, false).Status == "ready", "prose about subscribing")
}

func TestPaidRegionsRemoved(t *testing.T) {
	head := `<script type="application/ld+json">{"@type":"NewsArticle","isAccessibleForFree":false,"articleBody":"Schema private body","hasPart":{"@type":"WebPageElement","isAccessibleForFree":false,"cssSelector":".protected-section"}}</script>`
	r := ExtractPage(tsPageHTML(`<section class="protected-section"><p>Paid chapter never shown.</p></section>`, head), tsBase, false)
	must(t, r.Status == "restricted" && strings.Contains(r.HTML, "useful public article") && !match(`Paid chapter|Schema private body`, r.HTML), "%s %s", r.Status, r.HTML)
	for _, selector := range []string{"[broken", strings.Repeat("x", 513), ":has(.private)"} {
		schema, _ := json.Marshal(map[string]any{"@type": "Article", "isAccessibleForFree": false, "hasPart": map[string]any{"@type": "WebPageElement", "isAccessibleForFree": false, "cssSelector": selector}})
		invalid := ExtractPage(tsPageHTML(`<p>Paid chapter never shown.</p>`, `<script type="application/ld+json">`+string(schema)+`</script>`), tsBase, false)
		must(t, invalid.Status == "restricted" && invalid.HTML == "", "%q: %s %s", selector[:min(10, len(selector))], invalid.Status, invalid.HTML)
	}
}

func TestRestrictedWithoutBoundaryShowsNoDOM(t *testing.T) {
	schema := `<script type="application/ld+json">{"@type":"Article","isAccessibleForFree":false}</script>`
	blurred := `<div style="filter:blur(8px)"><p>Premium blurred body never shown.</p></div>`
	none := ExtractPage(tsPageHTML(blurred, schema), tsBase, false)
	must(t, none.Status == "restricted" && none.HTML == "", "%s %s", none.Status, none.HTML)
	description := "Publisher &lt;intro&gt; &amp; " + strings.Repeat("public ", 200)
	with := ExtractPage(tsPageHTML(blurred, schema+`<meta property="og:description" content="`+description+`">`), tsBase, false)
	must(t, with.Status == "restricted" && strings.Contains(with.HTML, "Publisher &lt;intro&gt; &amp;") && with.TextLength <= 1000 && !match(`Premium blurred|useful public article|<intro>`, with.HTML), "%s %d %s", with.Status, with.TextLength, with.HTML[:min(200, len(with.HTML))])
	unmatched := `<script type="application/ld+json">{"@type":"Article","isAccessibleForFree":false,"hasPart":{"@type":"WebPageElement","isAccessibleForFree":false,"cssSelector":".missing-protected-section"}}</script>`
	must(t, ExtractPage(tsPageHTML(blurred, unmatched), tsBase, false).HTML == "", "an unmatched boundary shows the DOM")
}

func TestArchiveLinksUnavailable(t *testing.T) {
	var links strings.Builder
	for i := range 20 {
		fmt.Fprintf(&links, `<a href="/post/%d">Some archived article title number %d</a>`, i, i)
	}
	must(t, ExtractPage(`<main><h1>Archive</h1>`+links.String()+`</main>`, tsBase, false).Status == "unavailable", "an archive read as an article")
}

func TestSanitizedExpansionBounded(t *testing.T) {
	encoded := strings.Repeat("&", 410_000)
	r := ExtractFeedBody(`<p>`+encoded+`</p>`, tsBase, "body")
	must(t, r.Status == "unavailable" && r.HTML == "", "%s", r.Status)
	restricted := ExtractPage(tsPageHTML(`<p>`+encoded+`</p><div class="paid">Private text.</div>`, `<script type="application/ld+json">{"@type":"Article","isAccessibleForFree":false,"hasPart":{"@type":"WebPageElement","isAccessibleForFree":false,"cssSelector":".paid"}}</script>`), tsBase, false)
	must(t, restricted.Status == "restricted" && restricted.HTML == "", "%s %d", restricted.Status, len(restricted.HTML))
}

func TestFeedCandidatesFromHead(t *testing.T) {
	r := ExtractPage(tsPageHTML(`<a href="/fake.xml">RSS</a>`, `<link rel="alternate" type="application/rss+xml" href="/feed.xml"><link rel="alternate" type="application/atom+xml" href="http://192.168.1.1/feed"><link rel="alternate" type="text/html" href="/other">`), tsBase, false)
	must(t, slices.Equal(r.FeedURLs, []string{"https://example.com/feed.xml"}), "%v", r.FeedURLs)
}

func TestOversizedPageRefused(t *testing.T) {
	must(t, ExtractPage(strings.Repeat("x", 2_000_001), tsBase, false).Status == "unavailable", "an oversized page")
}

func TestLazyImagesAndCaching(t *testing.T) {
	x := ExtractPage(tsPageHTML(`<img src="data:image/gif;base64,AAAA" data-src="/lazy.jpg" alt="Lazy picture"><img src="/missing.jpg" alt="Missing &lt;picture&gt;"><a href="/more">More</a>`), tsBase, false)
	must(t, slices.Equal(x.Images, []string{"https://example.com/lazy.jpg", "https://example.com/missing.jpg"}), "%v", x.Images)
	cached := CacheImages(x.HTML, map[string]string{"https://example.com/lazy.jpg": "data:image/jpeg;base64,AAAA"})
	must(t, strings.Contains(cached, `src="data:image/jpeg;base64,AAAA"`) && !match(`src="https?:|missing\.jpg`, cached), "%s", cached)
	must(t, strings.Contains(cached, "Missing &lt;picture&gt;") && strings.Contains(cached, `href="https://example.com/more"`), "%s", cached)
	got := CacheImages(`<img src="https://example.com/x" alt="fallback"><script>bad()</script>`, map[string]string{"https://example.com/x": "data:image/svg+xml;base64,AAAA"})
	must(t, got == `<img alt="fallback" />`, "an image that could not be kept stays as a sourceless placeholder: %s", got)
}

func TestRepeatedHeaderDropped(t *testing.T) {
	body := func(content string, title ...string) Extracted {
		name := "Goodbye Claude, Hello Pi"
		if len(title) > 0 {
			name = title[0]
		}
		return ExtractPage(`<html><head><title>`+name+` – Caleb</title></head><body><main><div class="post">`+content+`<p>`+prose3+`</p></div></main></body></html>`, tsBase, true)
	}
	repeated := body(`<p>Goodbye Claude, Hello Pi</p><p>21 September 2026 <a href="/tags/pi">#pi</a> <a href="/tags/claude">#claude</a></p>`)
	must(t, repeated.Status == "ready" && !match(`Goodbye Claude|21 September|#pi`, repeated.HTML) && strings.Contains(repeated.HTML, "useful public article"), "the title and the date line are already in the reader header: %s", repeated.HTML)
	must(t, !strings.Contains(body(`<p>07 Nov, 2026</p>`, "Person of Interest").HTML, "07 Nov"), "a date line alone")
	must(t, !strings.Contains(body(`<p>2026年11月4日 · 阅读 5 分钟</p>`, "十个月").HTML, "2026年11月4日"), "a Chinese date line")
	must(t, strings.Contains(body(`<h2>Logos I designed</h2>`, "Logos").HTML, "Logos I designed"), "a heading that says more")
	must(t, strings.Contains(body(`<p>On 21 September 2026 I finally moved my whole setup to a new tool, after a year of small frustrations.</p>`).HTML, "On 21 September 2026"), "a paragraph opening with a date")
	must(t, strings.Contains(body(`<p>It began on May 8, 2024.</p>`).HTML, "It began on May 8, 2024."), "a short sentence holding a date (TestDateLines)")
	must(t, strings.Contains(body(`<h2>2026年11月4日</h2>`, "日记").HTML, "2026年11月4日"), "a diary's date heading")
	labelled := body(`<div><p>INFO</p><div><p><span>Date</span> <span>November 9, 2026</span></p><p><span>Author</span> <span>ibby</span></p><div><p>Share</p></div><div><p>Tags</p></div></div></div><div><p> BLOG </p></div>`, "Scentury")
	must(t, !match(`INFO|November 9|ibby|Share|Tags|BLOG`, labelled.HTML) && strings.Contains(labelled.HTML, "useful public article"), "a magazine's labels: %s", labelled.HTML)
	must(t, !strings.Contains(body(`<div><p>Share</p></div><div><p>Share</p></div>`, "Starting out").HTML, "Share"), "two share labels")
	must(t, strings.Contains(body(`<p>Share what you learn.</p>`, "Notes").HTML, "Share what you learn"), "a sentence that starts like a label stays")
}

func TestEmbeddedPictureVetted(t *testing.T) {
	diagram := base64.StdEncoding.EncodeToString([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 10 10" style="--_s:#f3f3f3"><rect width="10" height="10" fill="var(--_s)"/><text>Label</text><script>alert(1)</script></svg>`))
	r := ExtractPage(tsPageHTML(`<p><img alt="Mermaid diagram" width="865" height="287" src="data:image/svg+xml;base64,`+diagram+`"></p><p><img alt="Not a picture" src="data:image/png;base64,PGh0bWw+"></p>`), tsBase, false)
	must(t, r.Status == "ready", "status %s", r.Status)
	kept := regexp.MustCompile(`<img[^>]*alt="Mermaid diagram"[^>]*>`).FindString(r.HTML)
	m := regexp.MustCompile(`src="data:image/svg\+xml;base64,([^"]+)"`).FindStringSubmatch(kept)
	must(t, m != nil, "no picture: %s", kept)
	if m != nil {
		svg, _ := base64.StdEncoding.DecodeString(m[1])
		must(t, strings.Contains(string(svg), `fill="#f3f3f3"`) && strings.Contains(string(svg), "Label") && !match(`script|var\(`, string(svg)), "%s", svg)
	}
	must(t, !strings.Contains(r.HTML, "data:image/png"), "a data: URL whose bytes are not the picture it claims is dropped (its alt stays as words)")
	must(t, len(r.Images) == 0, "nothing to download: %v", r.Images)
	cached := regexp.MustCompile(`<img[^>]*alt="Mermaid diagram"[^>]*>`).FindString(CacheImages(r.HTML, map[string]string{}))
	must(t, strings.Contains(cached, `src="data:image/svg+xml;base64,`), "the caching pass keeps it too: %s", cached)
}

func TestFeedTeaserLosesMoreLink(t *testing.T) {
	r := ExtractFeedBody(`<p><img src="https://gallery.example/shot.png"></p><p>A portfolio that looks like its owner did at ten, with doodles and a drawing wall.</p><p><a href="https://gallery.example/tobi">Full Review</a></p>`, "https://gallery.example/tobi", "body")
	must(t, r.Status == "summary" && !strings.Contains(r.HTML, "Full Review"), "%s %s", r.Status, r.HTML)
	must(t, strings.Contains(ExtractFeedBody(`<p>Read more about it <a href="https://x.example/a">here</a>.</p>`, "https://x.example/a", "body").HTML, "here"), "an ordinary link in the text stays")
}

func TestWhiteboardPlaceholders(t *testing.T) {
	scene := "https://object.example/versions/3178f182.json"
	page := `<html><head><title>Migrating</title></head><body><article><p>` + prose3 + `</p><div class="rich-block-anchor" data-block-id="8e2bcf85"><div class="aspect"><span>Whiteboard</span></div></div><p>` + prose3 + `</p></article>` +
		`<script>self.__next_f.push([1,"{\"type\":\"excalidraw\",\"version\":1,\"$\":{\"blockId\":\"8e2bcf85\"},\"snapshot\":\"` + scene + `\"}"])</script></body></html>`
	r := ExtractPage(page, "https://innei.example/posts/tech/migrating", true)
	must(t, r.Status == "ready" && slices.Equal(r.Images, []string{scene}), "the scene file is fetched like a picture and drawn there: %s %v", r.Status, r.Images)
	must(t, match(`<img[^>]*alt="Whiteboard"`, r.HTML) && !strings.Contains(r.HTML, "<span>Whiteboard</span>"), "%s", r.HTML)
}

// The other ways Innei's posts keep a whiteboard: the scene held in the document's data, with its type or without, and
// a scene file named .excalidraw; a stand-in box the page put in a paragraph, which reading the page cuts out of it. A
// block a script of the site draws, an empty box on the page, links to the page at the heading above it.
func TestWhiteboardsHeldInData(t *testing.T) {
	rect := `{"id":"a","type":"rectangle","x":0,"y":0,"width":120,"height":40,"angle":0,"strokeColor":"#1e1e1e","backgroundColor":"transparent","fillStyle":"solid","strokeWidth":1,"strokeStyle":"solid","roughness":0,"opacity":100,"seed":3}`
	held := `{"type":"excalidraw","version":2,"elements":[` + rect + `]}`
	untyped := `{"elements":[` + rect + `],"appState":{}}`
	file := "https://object.example/mx-space/2026/1010/scene.excalidraw"
	// The document's nodes as the editor writes them: their type first.
	node := func(id, snapshot string) string {
		s, _ := json.Marshal(snapshot)
		return `{"type":"excalidraw","version":1,"$":{"blockId":"` + id + `"},"snapshot":` + string(s) + `}`
	}
	data := `{"children":[` + node("held0001", held) + `,` + node("untyped1", untyped) + `,` + node("file0001", file) +
		`,{"type":"dynamic","version":1,"$":{"blockId":"dynamic1"},"url":"https://object.example/demo.js","props":{}}]}`
	push, _ := json.Marshal(data)
	stand := `<div class="aspect"><span>Whiteboard</span></div>`
	page := `<html><head><title>Migrating</title></head><body><article><h2 id="layers">Layers</h2><p>` + prose3 + `</p>` +
		`<div data-block-id="held0001">` + stand + `</div><p>` + prose3 + `</p><div data-block-id="untyped1">` + stand + `</div><p>` + prose3 + `</p>` +
		`<p data-block-id="file0001">` + stand + `</p><p>` + prose3 + `</p><div data-block-id="dynamic1"><div style="min-height:690px"></div></div><p>` + prose3 + `</p>` +
		`</article><script>self.__next_f.push([1,` + string(push) + `])</script></body></html>`
	r := ExtractPage(page, "https://innei.example/posts/tech/migrating", true)
	must(t, r.Status == "ready" && !strings.Contains(r.HTML, ">Whiteboard<"), "a stand-in is left: %s", r.HTML)
	must(t, len(regexp.MustCompile(`<img src="data:image/svg\+xml;base64,[^"]+" alt="Whiteboard"`).FindAllString(r.HTML, -1)) == 2, "the held scenes are not drawn: %s", r.HTML)
	must(t, slices.Contains(r.Images, file), "the .excalidraw file is not fetched like a picture: %v", r.Images)
	must(t, strings.Contains(r.HTML, `<a href="https://innei.example/posts/tech/migrating#layers">`+InteractiveExample+`</a>`), "%s", r.HTML)
	var drawn []Figure
	for _, src := range r.Images {
		if _, f, ok := FigureOf(src); ok {
			drawn = append(drawn, f)
		}
	}
	must(t, len(drawn) == 1 && drawn[0] == Figure{Selector: `[data-block-id="dynamic1"]`, Wait: true}, "the block the site's script fills is not taken from the page: %+v", drawn)
	must(t, HasBlankWhiteboard(`<div><p><span>Whiteboard</span></p></div>`) && !HasBlankWhiteboard(r.HTML), "a kept stand-in is not told apart")
}

func TestPageFurniture(t *testing.T) {
	toc := `<div><ul><li><a href="#one">One</a><ul><li><a href="#one-a">One A</a></li></ul></li><li><a href="#two">Two</a></li><li><a href="#three">Three</a></li></ul></div>`
	widget := `<figure><div><p>Hover on a framework to preview how modules compose.</p></div><div><h3 id="kit-general">General</h3><div><p><span>A11y</span></p><p><img src="https://example.com/vitest.svg"><span>Vitest</span></p></div></div><p>This is for demonstration.</p></figure>`
	r := ExtractPage(`<html><head><title>DevTools</title></head><body><article>`+toc+`<h2 id="one">One</h2><p>`+prose3+`</p>`+widget+`<p>`+prose3+`</p><ul><li><a href="#one">See one</a> and the rest of this real list item</li><li>Second</li><li>Third</li></ul></article></body></html>`, tsBase, true)
	must(t, r.Status == "ready", "status %s", r.Status)
	must(t, !match(`href="#one-a"|>Three<`, r.HTML), "the table of contents is gone (the reader has its own)")
	must(t, !match(`Hover on a framework|A11y|vitest\.svg`, r.HTML), "the flattened widget is gone")
	must(t, strings.Contains(r.HTML, `<a href="https://example.com/posts/story#kit-general">互动示例，在原网页查看</a>`), "%s", r.HTML)
	must(t, strings.Contains(r.HTML, "See one</a> and the rest of this real list item"), "a list with words of its own stays")
}

// A figure under a heading of its own that shows what the reader can show (a chart with its caption, a table) is the
// article's, not an interactive example.
func TestHeadedFiguresKept(t *testing.T) {
	r := ExtractPage(tsPageHTML(`<figure><header><h3>Baseline comparison</h3></header><img src="/baseline.png" width="800" height="500"><figcaption>The chart's own caption.</figcaption></figure>`+
		`<figure><h3>Runs</h3><table><tr><th>Run</th><th>Time</th></tr><tr><td>First</td><td>12 seconds</td></tr></table></figure>`), tsBase, false)
	must(t, strings.Contains(r.HTML, "baseline.png") && strings.Contains(r.HTML, "The chart's own caption") && strings.Contains(r.HTML, "12 seconds") &&
		!strings.Contains(r.HTML, InteractiveExample), "%s", r.HTML)
}

func TestSrcsetSizeAndViewCounters(t *testing.T) {
	srcset := "/up/a.png 4000w, /up/a-300x200.png 300w, /up/a-1024x683.png 1024w, /up/a-2048x1365.png 2048w, /up/a-1600x1067.png 1600w"
	small := "/up/b.jpg 1024w, /up/b-768x512.jpg 768w"
	r := ExtractPage(tsPageHTML(`<figure><img src="/up/a.png" srcset="`+srcset+`"></figure><img src="/up/b.jpg" srcset="`+small+`"><img src="https://medium.example/_/stat?event=viewed" width="1" height="1" alt="">`), tsBase, false)
	must(t, slices.Equal(r.Images, []string{"https://example.com/up/a-1600x1067.png", "https://example.com/up/b.jpg"}) && !strings.Contains(r.HTML, "_/stat"), "%v", r.Images)
}

// A picture's sources (a full-size WebP beside a small JPEG) are weighed with its own srcset, in a feed's body as on a
// page; a source for some screens alone, or of a kind the reader cannot read, is not.
func TestPictureSources(t *testing.T) {
	photo := `<picture><source media="(max-width: 600px)" srcset="/crop.jpg 1600w"><source srcset="/photo.jxl 1600w" type="image/jxl">` +
		`<source srcset="/photo-800.webp 800w, /photo.webp 1600w" type="image/webp"><img src="/tiny.jpg" alt="Photo"></picture>`
	body := ExtractFeedBody(`<p>Here is a photo of the site with responsive image variants.</p>`+photo, tsBase, "body")
	page := ExtractPage(tsPageHTML(photo), tsBase, false)
	for _, r := range []Extracted{body, page} {
		must(t, slices.Equal(r.Images, []string{"https://example.com/photo.webp"}), "%v %s", r.Images, r.HTML)
	}
}

func TestSyndicationNotice(t *testing.T) {
	notice := `<p>by <a href="https://writer.example/">writer</a> from <a href="https://writer.example/?p=1">https://writer.example/?p=1</a><br />本文可全文转载，但需要保留原作者、出处以及文中链接，商用请联系授权。</p>`
	r := ExtractFeedBody(notice+`<h3>一、还在 mousedown</h3><p>`+prose3+`</p>`, "https://writer.example/?p=1", "body")
	must(t, !match(`from|转载`, r.HTML) && strings.Contains(r.HTML, "还在 mousedown"), "%s", r.HTML)
	must(t, strings.Contains(ExtractFeedBody(`<p>By the river from dawn I watched the boats, as https://writer.example/boats describes.</p><p>`+prose3+`</p>`, "https://writer.example/?p=2", "body").HTML, "By the river"), "a first paragraph that mentions a source stays")
}

// Gallery pages

func cdn(trim string, w int) string {
	return fmt.Sprintf("https://assets.example/cdn-cgi/image/trim=%s,width=%d,height=351,fit=cover,format=jpg/shot.jpg", trim, w)
}

var galleryEntry = `<html><head><meta property="og:description" content="A brand strategist's site with cinematic transitions."></head><body>
  <span class="review-name"><h1>Pete Sena</h1></span><span class="review-credits"><a class="credit-text" href="/authors/ds">Digital Surgeons</a></span>
  <div class="review-by-rob"><p>A brand strategist's site with cinematic transitions. We spotlighted this site in <a href="/letters/97">Love Letter #97</a>.</p></div>
  <div class="review-platform__title"><span>Built with</span><a href="https://onepagelove.example/go/webflow">Webflow <span aria-hidden="true">↗</span></a></div>
  <div class="review-screenshot"><video src="https://onepagelove.example/rec/full.mp4" poster="https://onepagelove.example/rec/poster.jpg" muted loop></video></div>
  <div id="opl-mob-float"><img srcset="https://assets.example/w=280/phone.png 1x, https://assets.example/w=560/phone.png 2x" src="https://assets.example/w=280/phone.png" alt="Pete Sena Mobile Preview" width="280"><span id="opl-mob-label">Mobile hero view</span></div>
  <div class="review-cta-button"><a href="#screenshot" title="View the website screenshot">Screenshot</a></div>
  <div class="review-cta-button"><a href="https://site.example?ref=onepagelove" title="Visit Pete Sena Website">Visit Website</a></div>
  <div class="inspo-links"><span class="link-type">Tech</span> <span class="link-list"><a>GSAP</a><i>,</i> <a>Three.js</a></span></div>
  <div class="inspo-links inspo-links--typefaces"><span class="link-type">Typefaces</span> <span class="link-list"><a>Inter</a></span></div>
  <div class="review-tags__row inspo-features"><a>Hero Banner</a><a>Client Logo Row</a></div>
  <div class="opl-sections"><figure class="opl-sections__item"><a class="opl-sections__link" aria-label="Hero Banner on Pete Sena">
    <img srcset="` + cdn("21;0;23339;0", 640) + ` 640w, ` + cdn("21;0;23339;0", 1280) + ` 1280w" src="` + cdn("21;0;23339;0", 640) + `"></a>
    <figcaption><a>Hero Banner</a></figcaption></figure>
    <figure class="opl-sections__item"><a class="opl-sections__link" aria-label="Sliver on Pete Sena"><img src="https://assets.example/sliver.jpg" width="640" height="36"></a></figure></div>
</body></html>`

func jsonOf(v any) string { b, _ := json.Marshal(v); return string(b) }

func TestGalleryEntryWork(t *testing.T) {
	g := galleryPage(parseDocument(galleryEntry), "")
	must(t, g != nil, "no work")
	if g == nil {
		return
	}
	must(t, match(`^<p>A brand strategist(?:&#39;|')s site with cinematic transitions\. We spotlighted this site in Love Letter #97\.</p>$`, g.html), "the body is the review in full: %s", g.html)
	must(t, jsonOf(g.work.Sections) == jsonOf([]Shot{{Name: "Pete Sena Mobile Preview", Image: ptr("https://assets.example/w=560/phone.png")}, {Name: "Hero Banner", Image: ptr(cdn("21;0;23339;0", 1280))}}),
		"the phone view first; the widest srcset candidate, commas in the address intact; the sliver is left out: %s", jsonOf(g.work.Sections))
	w := g.work
	w.Facts, w.Sections = nil, nil
	must(t, jsonOf(w) == jsonOf(Work{Name: "Pete Sena", Designer: ptr("Digital Surgeons"), Site: ptr("https://site.example"), Host: ptr("site.example"), BuiltWith: ptr("Webflow"),
		Poster: ptr("https://onepagelove.example/rec/poster.jpg"), Video: ptr("https://onepagelove.example/rec/full.mp4")}), "the visit link, not the screenshot button, without the referral tag: %s", jsonOf(w))
	must(t, jsonOf(g.work.Facts) == jsonOf([]Fact{{"技术", []string{"GSAP", "Three.js"}}, {"字体", []string{"Inter"}}, {"功能", []string{"Hero Banner", "Client Logo Row"}}}), "%s", jsonOf(g.work.Facts))
	must(t, !strings.Contains(g.html, "Sliver"), "a section too thin to show anything is left out")
	must(t, galleryPage(parseDocument(`<article><p>An ordinary post.</p></article>`), "") == nil, "an ordinary post read as a work")
	p := ExtractPage(galleryEntry, "https://onepagelove.example/pete-sena", true)
	must(t, p.Status == "ready" && p.Work != nil && len(p.Work.Sections) == 2 && *p.Work.Video == "https://onepagelove.example/rec/full.mp4", "%+v", p)
}

func TestTeaser(t *testing.T) {
	teaser := `<p><a href="https://g.example/x"><img src="https://g.example/x.jpg"></a></p><p>A brand strategist's site.</p><p><a href="https://g.example/x">Full Review</a></p>`
	must(t, IsTeaser(teaser), "a lead-in")
	must(t, !IsTeaser(`<p>`+strings.Repeat("A long real post. ", 60)+`</p><p><a href="/x">Read more</a></p>`), "long bodies stay bodies")
	must(t, !IsTeaser(`<p>A short note with a <a href="/y">link</a> in it.</p>`), "short posts without a read-more link stay bodies")
	must(t, IsTeaser(`<p>今天的短讯。<a href="/z">阅读全文</a></p>`), "阅读全文")
	must(t, ExtractFeedBody(teaser, "https://g.example/x", "body").Status == "summary", "a teaser body")
	middle := `<p><a href="https://x.example/spec">Read more about the specification</a> for context.</p><p>This is the entire post; the author ends by explaining the solution.</p>`
	must(t, !IsTeaser(middle) && ExtractFeedBody(middle, "https://x.example/a", "body").Status == "ready", "a read-more link the post goes on after")
}

// TestFeedLeadInPageIsWork is the extraction half of "a cached feed lead-in is read again from the page behind it": the
// lead-in reads as a summary and the entry page as a work. Re-reading a cached body and saving the media belong to
// internal/reading, tested there.
func TestFeedLeadInPageIsWork(t *testing.T) {
	teaser := `<p>A brand strategist's site.</p><p><a href="https://onepagelove.example/pete-sena">Full Review</a></p>`
	must(t, IsTeaser(teaser) && ExtractFeedBody(teaser, "https://onepagelove.example/pete-sena", "body").Status == "summary", "the lead-in")
	p := ExtractPage(galleryEntry, "https://onepagelove.example/pete-sena", false)
	must(t, p.Status == "ready" && p.Work != nil && p.Work.Name == "Pete Sena" && *p.Work.Poster == "https://onepagelove.example/rec/poster.jpg" && *p.Work.Video == "https://onepagelove.example/rec/full.mp4", "%+v", p.Work)
}

func shot(id string) string { return "https://assets.awwwards.example/awards/element/2026/09/" + id }

const blankPNG = "data:image/png;base64,iVBORw0KGgo="

var awardPage = `<html><head><meta property="og:description" content="An immersive web journey through Agrumea Farm."><meta property="og:image" content="https://assets.awwwards.example/og.jpg"></head><body>
<div class="anchor-section" id="creator"><div class="head-site">
  <div class="box-score"><div class="box-score__top"><strong>SOTD</strong></div><div class="box-score__note"><strong>7.33</strong><sub>/10</sub></div></div>
  <div class="c-heading"><div class="c-heading__top"><h2 class="text-default">Site of the Day - Nov 5, 2026</h2></div>
  <div class="c-heading__middle"><h1 class="heading-1"><a href="https://agrumea.example/en">Agrumea Farm</a></h1></div>
  <div class="c-heading__bottom"><div class="head-site__credits"><div class="users-credits"><ul class="users-credits__details">
    <li><div class="users-credits__item"><figure class="avatar-name"><a class="avatar-name__link" href="/studio_k95/" aria-label="Studio K95"><figcaption class="avatar-name__name"><strong>Studio K95</strong></figcaption></a></figure></div></li>
    <li><div class="users-credits__item"><figure class="avatar-name"><a class="avatar-name__link" href="/ada/" aria-label="Ada"><figcaption class="avatar-name__name"><strong>Ada</strong></figcaption></a></figure></div></li>
  </ul></div></div></div></div>
  <ul class="gallery-site"><li><div class="box-figure"><img class="gallery-site__img lazy" src="` + blankPNG + `" data-src="https://assets.awwwards.example/awards/submissions/2026/09/agrumea.jpg" alt="Agrumea Farm"></div></li></ul>
</div>
<ul class="gallery-site gallery-site--two-cols"><li><div class="card-slide"><div class="box-figure"><figure class="figure-rollover">
  <a aria-label="Hero - Home" href="/inspiration/hero-home-agrumea-farm" class="figure-rollover__link"><video class="figure-rollover__file lazy" poster="` + blankPNG + `" data-poster="` + shot("hero_static.jpeg") + `" muted loop preload="none">
    <source src="https://assets.awwwards.example/assets/videos/blank.mp4" data-src="` + shot("hero.mp4") + `" type="video/mp4"></video></a></figure></div>
  <div class="card-slide__info"><h3 class="card-slide__title"><a href="/inspiration/hero-home-agrumea-farm">Hero - Home</a></h3><div class="card-slide__data"><small>from</small><a href="/elements/scroll/">Scroll</a></div></div></div></li></ul>
</div>
<div class="anchor-section" id="typography"><ul class="list-palette"><li><div class="list-palette__item" style="background: #762530;"><div class="list-palette__name"><strong>HEX</strong> #762530</div></div></li></ul></div>
<div class="anchor-section" id="details">
  <a target="_blank" href="https://agrumea.example/en?utm_source=awwwards&amp;lang=it" class="button" data-controller="visit-count">Visit Site</a>
  <ul class="list-tags">
      <li><strong><a href="/websites/food-drink/" class="button button--tag">Food &amp; Drink</a></strong></li>
          <li><strong><a href="/websites/animation/" class="button button--tag">Animation</a></strong></li>
      <li><strong><a href="/websites/3d/" class="button button--tag">3D</a></strong></li>
          <li><strong><a href="/websites/gsap/" class="button button--tag">GSAP</a></strong></li>
      <li><strong><a href="/websites/three-js/" class="button button--tag">Three.js</a></strong></li>
  </ul>
  <ul class="gallery-site gallery-site--two-cols">
    <li><div class="card-slide"><a aria-label="" href="/inspiration/mobile-agrumea-farm" class="figure-rollover__link"><img class="figure-rollover__file lazy" src="` + blankPNG + `" data-src="` + shot("mobile.jpg") + `" alt=""></a>
      <div class="card-slide__info"><h3 class="card-slide__title"><a href="/inspiration/mobile-agrumea-farm">Great element</a></h3><div class="card-slide__data"><small>from</small><a href="/elements/mobile_thumbnail/">Mobile thumbnail</a></div></div></div></li>
    <li><div class="card-slide"><a aria-label="" href="/inspiration/desktop-agrumea-farm" class="figure-rollover__link"><img class="figure-rollover__file lazy" src="` + blankPNG + `" data-src="" alt=""></a></div></li>
  </ul>
</div>
<div class="anchor-section" id="score"><div class="layout-overall">
  <div class="layout-overall__type">Design<strong>40%</strong></div><div class="layout-overall__type">Usability<strong>30%</strong></div><div class="layout-overall__type">Creativity<strong>20%</strong></div><div class="layout-overall__type">Content<strong>10%</strong></div>
  <div class="layout-overall__score"><strong>7.4 / 10</strong></div><div class="layout-overall__score"><strong>7.29 / 10</strong></div><div class="layout-overall__score"><strong>7.23 / 10</strong></div><div class="layout-overall__score"><strong>7.4 / 10</strong></div>
</div><div class="layout-overall"><div class="layout-overall__type">Accessibility</div><div class="layout-overall__score"><strong>7.60 / 10</strong></div></div></div>
<div class="block"><div class="c-heading-score"><h2 class="heading-2"> DEV AWARD <span class="c-heading-score__note">→ 7.56<sup>/ 10</sup></span></h2></div>
<div class="layout-overall layout-overall--dev"><div class="layout-overall__type">Semantics / SEO</div><div class="layout-overall__type">WPO</div>
<div class="layout-overall__chart"><div class="layout-overall__progressbar js-chart-bar" data-note="7.20"></div></div><div class="layout-overall__chart"><div class="layout-overall__progressbar js-chart-bar" data-note="8.60"></div></div></div></div>
<div id="details"><div class="c-heading__middle"><h3 class="heading-6">An immersive web journey through Agrumea Farm, its citrus groves and its kitchen.</h3></div></div>
</body></html>`

const awardURL = "https://www.awwwards.com/sites/agrumea-farm"

func TestAwwwardsAdapter(t *testing.T) {
	g := galleryPage(parseDocument(awardPage), awardURL)
	must(t, g != nil, "no work")
	if g == nil {
		return
	}
	w := g.work
	facts, sections := w.Facts, w.Sections
	w.Facts, w.Sections = nil, nil
	must(t, jsonOf(w) == jsonOf(Work{Name: "Agrumea Farm", Designer: ptr("Studio K95、Ada"), Site: ptr("https://agrumea.example/en?lang=it"), Host: ptr("agrumea.example"),
		Poster: ptr("https://assets.awwwards.example/awards/submissions/2026/09/agrumea.jpg")}), "no recording of its own: the lazy screenshot, not the placeholder or og:image: %s", jsonOf(w))
	want := []Fact{{"荣誉", []string{"Site of the Day · 2026-11-05", "DEV Award 7.56 / 10", "DEV Award · Semantics / SEO 7.20", "DEV Award · WPO 8.60"}}, {"评分", []string{"总分 7.33", "设计 7.4", "可用性 7.29", "创意 7.23", "内容 7.4"}},
		{"类别", []string{"Food & Drink"}}, {"标签", []string{"Animation", "3D"}}, {"技术", []string{"GSAP", "Three.js"}}, {"配色", []string{"#762530"}}}
	must(t, jsonOf(facts) == jsonOf(want), "%s", jsonOf(facts))
	must(t, g.html == "<p>An immersive web journey through Agrumea Farm, its citrus groves and its kitchen.</p>", "the description in full, not the meta's: %s", g.html)
	must(t, jsonOf(sections) == jsonOf([]Shot{{Name: "Hero - Home", Image: ptr(shot("hero_static.jpeg")), Film: ptr(shot("hero.mp4"))}, {Name: "Mobile thumbnail", Image: ptr(shot("mobile.jpg"))}}),
		"element frames with their clips' addresses, then screenshots; empty lazy slots are skipped: %s", jsonOf(sections))
	must(t, galleryPage(parseDocument(`<html><body><h1>Winning websites</h1><ul class="list-tags"><li>GSAP</li></ul></body></html>`), "https://www.awwwards.com/websites/") == nil, "a list page read as a work")
	other := galleryPage(parseDocument(awardPage), "")
	must(t, other == nil || other.work.Name == "", "other hosts keep the One Page Love reading")
}

// TestAwwwardsEntryPage is the extraction half of "an Awwwards feed item, one sentence under a picture, is read from
// its entry page"; choosing the page over the feed item and caching its media belong to internal/reading.
func TestAwwwardsEntryPage(t *testing.T) {
	p := ExtractPage(awardPage, awardURL, true)
	must(t, p.Status == "ready" && p.Work != nil && p.Work.Facts[0].Values[0] == "Site of the Day · 2026-11-05" && *p.Work.Poster == "https://assets.awwwards.example/awards/submissions/2026/09/agrumea.jpg" && p.Work.Video == nil, "%+v", p.Work)
}

// A developer award's marks are values of their own, so that long criteria keep the work within what the library keeps
// of one (check.go) and it is there when the library is opened again; whatever a gallery gives, a work's facts are cut
// to fit: 16 facts of at most 64 values, labels of 64 characters and values of 128.
func TestWorkFactsFitTheLibrary(t *testing.T) {
	long := "Performance review across desktop and mobile (including load time and interaction responsiveness)"
	page := `<div class="head-site"><h1>Studio Sample</h1></div><div class="layout-overall layout-overall--dev">` +
		`<div class="c-heading-score"><h2>DEV Award <span class="c-heading-score__note">8.3</span></h2></div>` +
		`<div class="layout-overall__type">` + long + `</div><div class="layout-overall__type">` + long + ` again</div>` +
		`<div class="js-chart-bar" data-note="8"></div><div class="js-chart-bar" data-note="8.1"></div></div>`
	p := ExtractPage(page, awardURL, true)
	must(t, p.Work != nil && jsonOf(p.Work.Facts) == jsonOf([]Fact{{"荣誉", []string{"DEV Award 8.3 / 10", "DEV Award · " + long + " 8", "DEV Award · " + long + " again 8.1"}}}), "%+v", p.Work)
	s, err := library.Open(filepath.Join(t.TempDir(), "library.sqlite"), formatSnapshot)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.SaveContent(library.ArticleContent{ArticleID: "article", Status: "ready", HTML: p.HTML, Links: []string{}, SourceURL: awardURL, SourceKind: "page",
		Work: json.RawMessage(jsonOf(p.Work))}); err != nil {
		t.Fatal(err)
	}
	c, err := s.Content("article")
	must(t, err == nil && c != nil && len(c.Work) > 0, "the library did not keep the work: %v", err)

	values := make([]string, 70)
	for i := range values {
		values[i] = strings.Repeat("a", 127) + "😀"
	}
	facts := make([]Fact, 20)
	for i := range facts {
		facts[i] = Fact{Label: strings.Repeat("l", 70), Values: values}
	}
	fitted := fitFacts(facts)
	must(t, len(fitted) == 16 && len(fitted[15].Values) == 64 && web.JSLen(fitted[15].Label) == 64 && web.JSLen(fitted[15].Values[63]) <= 128,
		"%d facts, %d values", len(fitted), len(fitted[15].Values))
}

// The intended difference: a single <article> holding little of the page (a note box) is not the root, and the page is
// read whole; an <article> holding the post still is.
func TestRootHoldsPageText(t *testing.T) {
	long := strings.Repeat("<p>"+prose3+"</p>", 6)
	note := `<html><head><title>Dark mode toggles</title></head><body><div class="post">` + long + `<article class="note"><p>A note beside the post, short.</p></article>` + long + `</div></body></html>`
	r := ExtractPage(note, tsBase, true)
	must(t, r.Status == "ready" && r.TextLength > 5000, "the post was cut to its note: %s %d", r.Status, r.TextLength)
	post := `<html><head><title>A useful story</title></head><body><nav>` + strings.Repeat("<a href='/x'>Menu item</a>", 3) + `</nav><div class="aside-ish">Sidebar words that are not the article.</div><article><h1>A useful story</h1>` + long + `</article></body></html>`
	r = ExtractPage(post, tsBase, true)
	must(t, r.Status == "ready" && strings.Contains(r.HTML, "useful public article") && !strings.Contains(r.HTML, "Sidebar words"), "the article root was not used: %s", r.HTML[:min(300, len(r.HTML))])
}

// Pictures a post sets in boxes beside its words, which Readability's text scoring leaves out, are put back where the
// page has them; the next posts' cards around the article stay out.
func TestPicturesBesideWords(t *testing.T) {
	shot := func(name string) string {
		return `<div class="module-image"><div class="ratio"><img src="https://cdn.example/` + name + `.jpg?class=w1080" width="1600" height="1200" alt="` + name + `"></div></div>`
	}
	words := func(n int) string {
		return `<div class="module-text"><div class="px4"><div class="max-line-length"><div class="rich-text"><p>` + strings.Repeat(tsProse, n) + `</p><p>` +
			strings.Repeat(tsProse, n) + `</p></div></div></div></div>`
	}
	page := `<html><head><title>A photo series</title></head><body><nav><img src="https://cdn.example/logo.png" alt="logo"><a href="/">Home</a></nav>` +
		`<div class="page"><div class="col">` + shot("one") + words(2) + shot("two") + shot("three") + shot("four") + `</div>` +
		`<div class="more"><a href="/next-1"><img src="https://cdn.example/next-1.jpg" width="800">A different story about posters</a>` +
		`<a href="/next-2"><img src="https://cdn.example/next-2.jpg" width="800">Another story about type in public places</a></div></div></body></html>`
	rulesOff = map[string]bool{"pictures": true}
	before := ExtractPage(page, tsBase, true)
	rulesOff = nil
	must(t, before.Status == "ready" && len(before.Images) == 0, "Readability keeps the pictures by itself now: %v", before.Images)
	r := ExtractPage(page, tsBase, true)
	order := regexp.MustCompile(`cdn\.example/(\w+)\.jpg|(useful public article)`).FindAllStringSubmatch(r.HTML, -1)
	var seq []string
	for _, m := range order {
		if m[1] != "" {
			seq = append(seq, m[1])
		} else if len(seq) == 0 || seq[len(seq)-1] != "words" {
			seq = append(seq, "words")
		}
	}
	must(t, strings.Join(seq, " ") == "one words two three four", "%v in %s", seq, r.HTML)
	must(t, !strings.Contains(r.HTML, "next-") && !strings.Contains(r.HTML, "logo"), "%s", r.HTML)
}

// A short post among many pictures, its credits closing it (a foundry's showcase of its fonts in use), keeps its
// pictures, lazy ones whose address is in data-load-src too; a tooltip inside a link is no part of the words, and does
// not leave the post read as a run of links; one beside a word, a glossary's, is.
func TestShortPostAmongPictures(t *testing.T) {
	section := func(inner string) string {
		return `<div class="c-section"><div class="o-container">` + inner + `</div></div>`
	}
	shot := func(i int) string {
		return section(fmt.Sprintf(`<figure class="o-image"><img data-load-src="https://cdn.example/files/use-%d.jpg?v=1"></figure>`, i))
	}
	text := section(`<div class="o-wysiwyg"><p>For this identity, I wanted to mix iconic glamour with the energy of contemporary nightlife: ` +
		`deep burgundy gradients, a shiny metallic emblem, flash photography and editorial layouts with expressive type.</p></div>`)
	credits := section(`<div class="o-wysiwyg"><p>This feature is part of our ongoing effort to spotlight smaller creators who use our fonts ` +
		`in their design work. Tag us for a chance to be featured on our website!</p><p>All images © of their respective owners. Content taken from the studio.</p></div>`)
	page := `<html><head><title>GROTTO</title></head><body><article><div class="main-article__content"><div class="u-wrapper">` + text + shot(1) + shot(2) +
		shot(3) + shot(4) + shot(5) + credits + `</div></div></article><div class="more"><a href="/next"><img src="https://cdn.example/next.jpg" width="800">Next</a></div></body></html>`
	r := ExtractPage(page, tsBase, true)
	for i := 1; i <= 5; i++ {
		must(t, slices.Contains(r.Images, fmt.Sprintf("https://cdn.example/files/use-%d.jpg?v=1", i)), "use-%d is not kept: %v", i, r.Images)
	}
	must(t, !strings.Contains(r.HTML, "next.jpg"), "%s", r.HTML)
	note := `<p>The <a href="https://review.example/issue-1/">first issue</a> of <a href="" class="tooltip">Tamizdat Review <span class="tooltip-wrapper">` +
		`<span class="tooltip-content">` + strings.Repeat("A note the publisher must show under the pointer, by law. ", 4) + `</span></span></a>, a journal, came out. ` + tsProse + `</p>` +
		`<p>I think the Pareto principle<span role="tooltip">The 80/20 rule: most outputs come from a few inputs.</span> applies. ` + tsProse + `</p>`
	r = ExtractPage(`<html><head><title>Retiler in use</title></head><body><section class="journal"><div class="content"><div>`+note+
		`<img src="https://cdn.example/cover.jpg" width="1600" height="1000"><p>`+tsProse+`</p></div></div></section></body></html>`, tsBase, true)
	must(t, r.Status == "ready" && strings.Contains(r.HTML, "Tamizdat Review") && !strings.Contains(r.HTML, "by law") && strings.Contains(r.HTML, "80/20 rule"), "%s %s", r.Status, r.HTML)
}

// A grid of pictures each captioned by one link to its author's page elsewhere is the post's pictures and their
// credits, not a list of links: the posters stay, under their authors' names, still links; a caption linking within
// the site (the next posts' cards) is no credit.
func TestCreditsUnderPictures(t *testing.T) {
	var grid strings.Builder
	for i := range 24 {
		fmt.Fprintf(&grid, `<div class="grid-item"><img src="https://cdn.example/posters/%d.png"><p class="caption"><a href="https://www.instagram.com/author%d/" target="_blank">Author Number %d</a></p></div>`, i, i, i)
	}
	page := `<html><head><title>Type posters 05</title></head><body><header><a href="/">Home</a></header><div id="app"><section class="journal"><div class="content"><div>` +
		`<p>In April, we launched a series of open calls. Every month, we share a trial version of one of our typefaces and invite people to make a poster with it.</p>` +
		`<p>This article features the results of the fourth open call. Its typeface was <a href="/en/collection/crimp">Crimp</a>, and the theme was journey.</p>` +
		`<div class="grid">` + grid.String() + `</div></div></div></section></div></body></html>`
	r := ExtractPage(page, tsBase, true)
	must(t, r.Status == "ready" && len(r.Images) == 24, "%s %d pictures", r.Status, len(r.Images))
	must(t, strings.Contains(r.HTML, `<a href="https://www.instagram.com/author7/">Author Number 7</a>`) && !strings.Contains(r.HTML, creditKey), "%s", r.HTML)
	own := ExtractPage(`<html><body><article><p>`+tsProse+`</p><div class="card"><img src="https://cdn.example/next.jpg"><p><a href="/next-post">The next post</a></p></div></article></body></html>`, tsBase, true)
	must(t, !strings.Contains(own.HTML, creditKey), "%s", own.HTML)
	// A link going where the picture above it links is the picture's button, not a credit.
	doc := domFor(`<html><body><p><a href="https://studio.example/"><img src="https://cdn.example/cover.jpg"></a></p><p><a href="https://studio.example/">Visit</a></p>` +
		`<p><img src="https://cdn.example/poster.jpg"></p><p><a href="https://www.instagram.com/someone/">Someone</a></p></body></html>`)
	creditLinks(doc, tsBase)
	must(t, len(queryAll(doc, "a[href]")) == 2 && len(queryAll(doc, "["+creditKey+"]")) == 1 && attr(queryAll(doc, "["+creditKey+"]")[0], creditKey) == "https://www.instagram.com/someone/",
		"%d links, %d credits", len(queryAll(doc, "a[href]")), len(queryAll(doc, "["+creditKey+"]")))
}

// A short post whose few words are all its page has (an open call's posters under one line, each named by its
// author's link) is read whole; a sentence that is not all its page has to read is a fragment, and a page with less
// than a sentence has no body (TestSemanticEvidenceAndTinyPages).
func TestPostOfPictures(t *testing.T) {
	var posters strings.Builder
	for i := range 12 {
		fmt.Fprintf(&posters, `<img src="https://cdn.example/posters/%d.jpg" width="1200" height="1700"><a href="https://author.example/%d">Author %d</a>`, i, i, i)
	}
	r := ExtractPage(`<html><head><title>Type posters 05</title></head><body><section class="journal"><div class="content"><div><p>The results of our fourth open call.</p>`+
		posters.String()+`</div></div></section></body></html>`, tsBase, true)
	must(t, r.Status == "ready" && len(r.Images) == 12, "%s %d", r.Status, len(r.Images))
}

// A page names its own picture even when it gives no body, as a gallery's page drawn by scripts does.
func TestLeadPicture(t *testing.T) {
	r := ExtractPage(`<html><head><meta property="og:type" content="article"><meta property="og:image" content="/shots/a.webp"></head><body><div id="app"></div></body></html>`, tsBase, true)
	must(t, r.Status == "unavailable" && r.Lead == "https://example.com/shots/a.webp", "%+v", r)
}

// A cover before the words is kept ahead of them; more pictures beside the words (a photo column, a stack of slides
// the page shows one at a time as the words scroll by) follow the text instead of burying it.
func TestPicturesAheadOfWords(t *testing.T) {
	stack := func(n int) string {
		var b strings.Builder
		for i := range n {
			fmt.Fprintf(&b, `<img src="https://cdn.example/slide-%d.jpg" width="1920" height="1080">`, i)
		}
		return `<div class="images"><div class="stack">` + b.String() + `</div></div>`
	}
	words := `<div class="text"><div class="steps"><div class="step"><p>` + prose3 + `</p><p>` + prose3 + `</p></div></div></div>`
	page := func(n int) string {
		return `<html><body><div class="talk">` + stack(n) + words + `</div></body></html>`
	}
	cover := ExtractPage(page(1), tsBase, true)
	must(t, len(cover.Images) == 1 && strings.Index(cover.HTML, "slide-0") < strings.Index(cover.HTML, "useful public article"), "%s", cover.HTML)
	slides := ExtractPage(page(12), tsBase, true)
	must(t, slides.Status == "ready" && len(slides.Images) == 12, "%v", slides.Images)
	must(t, strings.Index(slides.HTML, "useful public article") < strings.Index(slides.HTML, "slide-0") &&
		strings.Index(slides.HTML, "slide-0") < strings.Index(slides.HTML, "slide-11"), "%s", slides.HTML)
}

// Pictures Readability leaves out from between the blocks it keeps (a gallery of figures in the page's one article)
// are put back where the page has them.
func TestPicturesBetweenBlocks(t *testing.T) {
	gallery := `<div class="gallery"><figure><img src="https://cdn.example/one.jpg" width="1600" height="1000"></figure><figure><img src="https://cdn.example/two.jpg" width="1600" height="1000"></figure></div>`
	page := `<html><body><article><h1>A useful story</h1><p>` + prose3 + `</p>` + gallery + `<p>The words after the gallery. ` + prose3 + `</p></article></body></html>`
	rulesOff = map[string]bool{"pictures": true}
	before := ExtractPage(page, tsBase, true)
	rulesOff = nil
	must(t, before.Status == "ready" && len(before.Images) == 0, "Readability keeps the gallery by itself now: %v", before.Images)
	r := ExtractPage(page, tsBase, true)
	one, two := strings.Index(r.HTML, "one.jpg"), strings.Index(r.HTML, "two.jpg")
	must(t, len(r.Images) == 2 && strings.Index(r.HTML, "useful public article") < one && one < two && two < strings.Index(r.HTML, "The words after"), "%v in %s", r.Images, r.HTML)
}

// Pictures are told apart by the address each is read from: given by srcset alone, or lazy ones sharing a placeholder,
// each is put back, a copy of one only once.
func TestPicturesByTheirAddress(t *testing.T) {
	images := `<img srcset="/a-800.jpg 800w, /a-1600.jpg 1600w"><img srcset="/b-800.jpg 800w, /b-1600.jpg 1600w"><img srcset="/b-800.jpg 800w, /b-1600.jpg 1600w">` +
		`<img class="lazyload" src="/blank.gif" data-srcset="/c-1600.jpg 1600w"><img class="lazyload" src="/blank.gif" data-srcset="/d-1600.jpg 1600w">`
	r := ExtractPage(`<html><body><div class="talk"><div class="images">`+images+`</div><div class="text"><p>`+prose3+`</p><p>`+prose3+`</p></div></div></body></html>`, tsBase, true)
	must(t, slices.Equal(r.Images, []string{"https://example.com/a-1600.jpg", "https://example.com/b-1600.jpg", "https://example.com/c-1600.jpg", "https://example.com/d-1600.jpg"}), "%v", r.Images)
}

// A page's copy of a part for narrow screens alone goes, the wide screens' copy stays; so does a heading for narrow
// screens, which names a folded section.
func TestNarrowScreenCopiesExcluded(t *testing.T) {
	r := ExtractPage(tsPageHTML(`<h2 class="heading-large only mobile collapse-link">Time &amp; Format</h2>`+
		`<div class="collapsable mobile collapsed"><p>`+strings.Repeat("Each course meets for two half days of live sessions. ", 4)+`</p></div>`+
		`<h3 class="only small large desktop">Monday &amp; Tuesday</h3><p class="only mobile"><span>Mon &amp; Tue</span></p>`+
		`<p class="md:hidden">Tailwind copy</p><div class="d-md-none">Bootstrap copy</div><span class="mobile-only">Plain copy</span>`), tsBase, false)
	must(t, r.Status == "ready" && match(`Time &(amp;|#x26;) Format`, r.HTML) && strings.Contains(r.HTML, "Each course meets") && strings.Contains(r.HTML, "Monday"), "%s %s", r.Status, r.HTML)
	must(t, !match(`Mon &(amp;|#x26;) Tue<|Tailwind copy|Bootstrap copy|Plain copy`, r.HTML), "%s", r.HTML)
}
