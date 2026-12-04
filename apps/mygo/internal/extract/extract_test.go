package extract

import (
	"net/url"
	"strings"
	"testing"
)

const sample = `<!doctype html><html><head><title>A small post – Site</title><meta property="og:site_name" content="Site"></head><body>
<nav><a href="/">Home</a></nav>
<article><h1>A small post</h1>
<p>` + "Readability keeps the paragraphs of an article and drops what is around them. " + `It needs enough text to be sure, so this paragraph says the same thing twice. Readability keeps the paragraphs of an article and drops what is around them.</p>
<p>A second paragraph with a <a href="/next">link</a> and a picture: <img src="small.png" srcset="a-800.png 800w, a-1600.png 1600w, a-3200.png 3200w" alt="a"></p>
<pre><code class="language-go hl">fmt.Println("hi")</code></pre>
</article><footer>© Site</footer></body></html>`

func TestReadeck(t *testing.T) {
	base, _ := url.Parse("https://example.com/posts/small")
	a := Readeck(sample, base)
	if !a.OK || a.Title != "A small post – Site" || a.SiteName != "Site" || !strings.Contains(a.Content, "A second paragraph") || strings.Contains(a.Content, "Home") {
		t.Errorf("%+v", a)
	}
}

func TestSimpleClean(t *testing.T) {
	base, _ := url.Parse("https://example.com/posts/small")
	got, images := SimpleClean(`<div class="x" style="color:red"><script>alert(1)</script><p>Hi <a href="javascript:alert(1)">x</a> <a href="#n">n</a>`+
		`<img src="s.png" srcset="a-800.png 800w, a-1600.png 1600w, a-3200.png 3200w"><img src="t.gif" width="1" height="1"><img alt="gone"></p>`+
		`<pre class="language-js other"><code>1</code></pre><section>kept text</section></div>`, base)
	want := `<div><p>Hi <a>x</a> <a href="#n">n</a><img src="https://example.com/posts/a-1600.png">gone</p><pre class="language-js"><code>1</code></pre>kept text</div>`
	if got != want || len(images) != 1 || images[0] != "https://example.com/posts/a-1600.png" {
		t.Errorf("got %s %v", got, images)
	}
}

func TestMeasure(t *testing.T) {
	a := Measured(`<p>Hello, world.</p><div class="reader-code-block"><div class="reader-code-header"><span>纯文本</span><button>复制</button></div><pre><code>x := 1</code></pre></div><p>中文<b>段落</b></p><table><tr><td>1</td></tr></table>`)
	b := Measured(`<p>hello world</p><pre>x := 1</pre><p>中文段落</p><table><tr><td>1</td></tr></table>`)
	if Similarity(a, b) != 1 || a.Paragraphs != 2 || a.Pre != 1 || a.Tables != 1 || strings.Contains(strings.Join(a.Blocks, " "), "复制") {
		t.Errorf("a=%+v b=%+v sim=%v", a, b, Similarity(a, b))
	}
	if c := Measured(`<p>hello there</p>`); Similarity(b, c) >= 0.5 || len(Unmatched(b.Blocks, c.Blocks)) != 4 {
		t.Errorf("sim=%v unmatched=%v", Similarity(b, c), Unmatched(b.Blocks, c.Blocks))
	}
}

// A line of links to a piece's demo and code under its title stays in the body; the site's own GitHub link in its
// footer, and a line of other links, do not.
func TestDemoLinks(t *testing.T) {
	prose := strings.Repeat("<p>The cloth drapes behind the poster as the strip scrolls, and each sheet folds with the text on it.</p>", 6)
	page := `<html><head><meta property="og:type" content="article"></head><body><article><h1>Cloth Posters</h1>` +
		`<div class="ct-demo-links"><a href="https://x.example/demo/">Demo</a> <a href="https://github.com/x/cloth">Code</a></div>` + prose +
		`<div class="share"><a href="https://x.example/a">Twitter</a> <a href="https://x.example/b">Code</a></div></article>` +
		`<footer><ul><li><a href="https://github.com/site">GitHub</a></li></ul></footer></body></html>`
	p := ExtractPage(page, "https://x.example/cloth/", true)
	for _, want := range []string{`<a href="https://x.example/demo/">Demo</a> · <a href="https://github.com/x/cloth">Code</a>`} {
		if !strings.Contains(p.HTML, want) {
			t.Errorf("no %q in %s", want, p.HTML)
		}
	}
	for _, gone := range []string{"github.com/site", "Twitter"} {
		if strings.Contains(p.HTML, gone) {
			t.Errorf("%q kept in %s", gone, p.HTML)
		}
	}
}

// An embed in an article is a link to what it shows, named by its title after its provider; an embed of the site's own
// page is a link to it; an advertising iframe goes.
func TestEmbedLinks(t *testing.T) {
	prose := strings.Repeat("<p>The talk goes through the history of generative music and the tools that came out of it.</p>", 6)
	page := `<html><head><meta property="og:type" content="article"></head><body><article><h1>Machines</h1>` + prose +
		`<iframe width="560" height="315" src="https://www.youtube-nocookie.com/embed/kOTPjh6oA84?si=x" title="YouTube video player"></iframe>` + prose +
		`<iframe src="https://codepen.io/editor/davatron5000/embed/myWKNOm?height=500&pen-title=Pseudo%20states" width="790"></iframe>` +
		`<iframe src="/assets/code/caret-shape.html" title="Caret shape demo" width="800"></iframe>` +
		`<iframe src="https://ads.example/slot" width="300"></iframe></article></body></html>`
	p := ExtractPage(page, "https://x.example/machines/", true)
	for _, want := range []string{`<p id="reader-embed-1"><a href="https://www.youtube.com/watch?v=kOTPjh6oA84">YouTube</a>`, `id="reader-embed-3"`,
		`<a href="https://codepen.io/davatron5000/pen/myWKNOm">CodePen: Pseudo states</a>`, `<a href="https://x.example/assets/code/caret-shape.html">Caret shape demo</a>`} {
		if !strings.Contains(p.HTML, want) {
			t.Errorf("no %q in %s", want, p.HTML)
		}
	}
	if strings.Contains(p.HTML, "ads.example") {
		t.Errorf("an advertising iframe kept: %s", p.HTML)
	}
}

// Parts of an article that page rules would lose are kept: an author's notes in asides, a code editor's code, a
// paragraph alone in a bare div with links in it, a Chinese heading with a Latin word of the title in it; a heading's
// link to its own place goes. A sidebar's aside, a hidden note and the heading that repeats the title are not kept.
func TestArticleParts(t *testing.T) {
	para := func(s string) string {
		return "<p>" + s + " The caret is how a reader finds their place in a field, and browsers let them style it.</p>"
	}
	page := `<html><head><title>对AI的一些观察 | 森林</title><meta property="og:type" content="article"></head><body><main><article>` +
		`<h2>对AI的一些观察</h2>` + para("One.") + para("Two.") +
		`<aside role="note"><p>Short note.</p></aside>` + para("Three.") +
		`<aside class="author-note"><p>I wrote this after a long talk with Adrian about carets in Safari.</p></aside>` + para("Four.") +
		`<aside hidden><p>A hidden note that nobody sees on the page at all, ever, in any browser.</p></aside>` +
		`<div><div class="ed"><label><span class="sr-only">Code editor:</span><div><pre aria-hidden="true"><span>.a { color: red; }</span></pre>` +
		`<textarea spellcheck="false">.a { color: red; }</textarea></div></label></div></div>` + para("Five.") +
		`<div data-slide="1"><p>I found this in the opening of <a href="https://x.example/s">Lucy Suchman</a>'s book <a href="https://x.example/p">Plans</a>.</p></div>` +
		`<h2 id="mis">认知错位：大众为什么普遍误读 AI<a href="#mis"><span class="sr-only">Link to this heading</span></a></h2>` + para("Six.") + para("Seven.") +
		`</article><aside class="sidebar"><p>Subscribe to the newsletter for more posts like this one, every single week.</p></aside></main></body></html>`
	p := ExtractPage(page, "https://x.example/caret/", true)
	for _, want := range []string{"Short note.", "I wrote this after a long talk", "[!NOTE]", "<code>.a { color: red; }</code>",
		`<a href="https://x.example/s">Lucy Suchman</a>`, "认知错位：大众为什么普遍误读 AI"} {
		if !strings.Contains(p.HTML, want) {
			t.Errorf("no %q in %s", want, p.HTML)
		}
	}
	for _, gone := range []string{"Subscribe to the newsletter", "A hidden note", "Code editor:", "Link to this heading", "<h2>对AI的一些观察</h2>"} {
		if strings.Contains(p.HTML, gone) {
			t.Errorf("%q kept in %s", gone, p.HTML)
		}
	}
}

// An address Cloudflare hides is written out: the link's words, and a span's.
func TestCloudflareEmails(t *testing.T) {
	prose := strings.Repeat("<p>We are hiring someone to answer our readers and keep the books in order, every day of the week.</p>", 5)
	page := `<html><head><meta property="og:type" content="article"></head><body><article>` + prose +
		`<p>Write to <a href="/cdn-cgi/l/email-protection" class="__cf_email__" data-cfemail="d7bda2a4a397bda2a4a3b1b8b9a3f9b4b8ba">[email&#160;protected]</a>.</p>` +
		`<p>Or to <span class="__cf_email__" data-cfemail="a8c2dddbdce8c2dddbdccec7c6dc86cbc7c5">[email&#160;protected]</span> with your name.</p>` +
		`<p>Or <a href="/cdn-cgi/l/email-protection#e69f8f80838881c894938788a6818b878f8ac885898b">write to the editor</a> for anything else.</p></article></body></html>`
	p := ExtractPage(page, "https://x.example/hiring/", true)
	if strings.Count(p.HTML, "@justfont.com") != 2 || strings.Contains(p.HTML, "protected") || !strings.Contains(p.HTML, "write to the editor (yifeng.ruan@gmail.com)") {
		t.Errorf("hidden addresses: %s", p.HTML)
	}
}
