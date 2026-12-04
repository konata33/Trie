package explore

import (
	"strings"
	"testing"
)

func TestMarkdownOf(t *testing.T) {
	local := func(src string) string {
		switch src {
		case "data:image/png;base64,AAAA":
			return "pictures/01.png"
		case "https://x.example/film.mp4":
			return "films/01.mp4"
		}
		return src
	}
	for _, tc := range []struct{ name, in, want string }{
		{"heading and paragraph", `<h2 id="h">A  title</h2><p>Some <strong>bold</strong> and <em>soft</em> words.</p>`,
			"## A title\n\nSome **bold** and *soft* words."},
		{"spaces outside marks", `<p>a<strong> b </strong>c</p>`, "a **b** c"},
		{"link and code", `<p>See <a href="https://x.example/a b">the <code>go</code> docs</a>.</p>`,
			"See [the `go` docs](<https://x.example/a b>)."},
		{"escapes", `<p>2 * 3 = [six] and snake_case</p>`, `2 \* 3 = \[six\] and snake\_case`},
		{"angles and zero widths", `<p>p &lt; 0.001 in a &lt;div&gt;​, <a href="https://x.example/gone"></a><a href="https://x.example/b">here</a> and<a href="https://x.example/c"> </a><a href="https://x.example/d">there</a></p>`,
			`p < 0.001 in a \<div>, [here](https://x.example/b) and [there](https://x.example/d)`},
		{"caption in italics", `<figure><img src="data:image/png;base64,AAAA" alt=""><figcaption><em>All of it</em></figcaption></figure>`,
			"![](pictures/01.png)\n\n*All of it*"},
		{"lists", `<ul><li>one</li><li>two<ol start="3"><li>three</li><li>four</li></ol></li></ul>`,
			"- one\n- two\n\n  3. three\n  4. four"},
		{"quote", `<blockquote><p>first</p><p>second</p></blockquote>`, "> first\n>\n> second"},
		{"code block", `<div class="reader-code-block"><div class="reader-code-header"><span>json</span><button>复制</button></div><pre tabindex="0"><code class="language-json"><span>{</span>
  "a": 1
<span>}</span>
</code></pre></div>`, "```json\n{\n  \"a\": 1\n}\n```"},
		{"table", `<table><thead><tr><th>Name</th><th>Size</th></tr></thead><tbody><tr><td>a|b</td><td>2</td></tr></tbody></table>`,
			"| Name | Size |\n| --- | --- |\n| a\\|b | 2 |"},
		{"table without a head, captioned", `<table><caption>Sizes</caption><tr><td>a</td><td>1</td></tr><tr><td>b</td><td>2</td></tr></table>`,
			"*Sizes*\n\n|  |  |\n| --- | --- |\n| a | 1 |\n| b | 2 |"},
		{"table cell a link goes to", `<p><a href="#c">see the cell</a></p><table><tr><th>A</th></tr><tr><td id="c">X</td></tr></table>`,
			"[see the cell](#c)\n\n| A |\n| --- |\n| <a id=\"c\"></a>X |"},
		{"table with merged cells", `<table><tr><th>Task</th><th>Score</th></tr><tr><td rowspan="2">Raw</td><td>69.5</td></tr><tr><td>70.1</td></tr></table>`,
			"<table>\n<tr><th>Task</th><th>Score</th></tr>\n<tr><td rowspan=\"2\">Raw</td><td>69.5</td></tr>\n<tr><td>70.1</td></tr>\n</table>"},
		{"figure", `<figure><img src="data:image/png;base64,AAAA" alt="A zine"><figcaption>Cover, <em>1994</em></figcaption></figure>`,
			"![A zine](pictures/01.png)\n\n_Cover, *1994*_"},
		{"picture not saved", `<p><img src="https://x.example/p.jpg" alt=""></p>`, "![](https://x.example/p.jpg)"},
		{"film", `<img src="https://x.example/poster.jpg" data-reader-film="https://x.example/film.mp4">`,
			"![](https://x.example/poster.jpg) [Film 2](films/01.mp4)"},
		{"film not in the pack", `<video src="https://x.example/other.mp4"></video>`, "[Film](https://x.example/other.mp4)"},
		{"callout", `<blockquote class="reader-callout reader-note"><p class="reader-callout-title">Note</p><p>The caret is a focus indicator.</p><p>Keep it visible.</p></blockquote>`,
			"> [!NOTE]\n> The caret is a focus indicator.\n>\n> Keep it visible."},
		{"line break and rule", `<p>one<br>two</p><hr><p>three</p>`, "one  \ntwo\n\n---\n\nthree"},
		{"anchors kept where a link goes", `<p><a href="#safe">Skip spoilers</a>, <a href="#fn1" id="r1">1</a>, <a href="#gone">gone</a></p><h2 id="safe">After</h2><p id="quiet">Unlinked.</p><ul><li id="fn1">A note <a href="#r1">back</a></li></ul>`,
			"[Skip spoilers](#safe), <a id=\"r1\"></a>[1](#fn1), [gone](https://x.example/post#gone)\n\n## <a id=\"safe\"></a>After\n\nUnlinked.\n\n- <a id=\"fn1\"></a>A note [back](#r1)"},
		{"reader's notes as footnotes", `<p>Words<sup id="reader-ref-1"><a href="#reader-note-1">1</a></sup> more<sup id="reader-ref-2"><a href="#reader-note-2">2</a></sup>.</p><ol id="reader-notes"><li id="reader-note-1">First note.</li><li id="reader-note-2">Second <a href="#reader-ref-2">↩</a></li></ol>`,
			"Words[^1] more[^2].\n\n[^1]: First note.\n[^2]: Second"},
		{"embeds", `<p id="reader-embed-1"><a href="https://youtu.be/x">YouTube: A talk</a></p><p id="reader-embed-2"><a href="https://codepen.io/a/pen/b">CodePen: Tilt</a></p>`,
			"Embed 1: [YouTube: A talk](https://youtu.be/x)\n\nEmbed 2: [CodePen: Tilt](https://codepen.io/a/pen/b)"},
		{"interactive figures", `<p><a href="https://x.example/post#demo">互动示例，在原网页查看</a></p><p><a href="https://x.example/post#demo2">互动示例，在原网页查看</a></p>`,
			"[Interactive figure 1: see it on the original page](https://x.example/post#demo)\n\n[Interactive figure 2: see it on the original page](https://x.example/post#demo2)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := strings.TrimSuffix(markdownOf(tc.in, "https://x.example/post", local, "https://x.example/a.mp4", "https://x.example/film.mp4"), "\n"); got != tc.want {
				t.Errorf("got\n%s\nwant\n%s", got, tc.want)
			}
		})
	}
}

// A body has words of its own when it shows any: not when all it holds are pictures, films, embeds, interactive
// figures and invisible characters, which the index lists.
func TestMarkdownWords(t *testing.T) {
	zw := string(rune(0x200b))
	for in, want := range map[string]bool{
		`<p>Hello.</p>`:                    true,
		`<p>Embed 1: use this syntax.</p>`: true,
		`<pre><code>++</code></pre>`:       true,
		`<figure><img src="data:image/png;base64,AAAA" alt=""><figcaption>Cover</figcaption></figure>`:    true,
		`<p id="reader-embed-1"><a href="https://youtu.be/x">YouTube: A talk</a></p>`:                     false,
		`<p><a href="https://x.example/post#demo">互动示例，在原网页查看</a></p>`:                                    false,
		`<p>` + zw + `<img src="data:image/png;base64,AAAA" alt="A zine"></p>`:                            false,
		`<p><a href="https://x.example/big.png"><img src="https://x.example/gone.png" alt="[1]"></a></p>`: false,
		`<p> </p><video src="https://x.example/other.mp4"></video>`:                                       false,
	} {
		if _, got := markdownText(in, "https://x.example/post", func(src string) string { return src }); got != want {
			t.Errorf("%s: words %v, want %v", in, got, want)
		}
	}
}
