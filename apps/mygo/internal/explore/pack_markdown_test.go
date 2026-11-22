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
		{"lists", `<ul><li>one</li><li>two<ol start="3"><li>three</li><li>four</li></ol></li></ul>`,
			"- one\n- two\n\n  3. three\n  4. four"},
		{"quote", `<blockquote><p>first</p><p>second</p></blockquote>`, "> first\n>\n> second"},
		{"code block", `<div class="reader-code-block"><div class="reader-code-header"><span>json</span><button>复制</button></div><pre tabindex="0"><code class="language-json"><span>{</span>
  "a": 1
<span>}</span>
</code></pre></div>`, "```json\n{\n  \"a\": 1\n}\n```"},
		{"table", `<table><thead><tr><th>Name</th><th>Size</th></tr></thead><tbody><tr><td>a|b</td><td>2</td></tr></tbody></table>`,
			"| Name | Size |\n| --- | --- |\n| a\\|b | 2 |"},
		{"figure", `<figure><img src="data:image/png;base64,AAAA" alt="A zine"><figcaption>Cover, <em>1994</em></figcaption></figure>`,
			"![A zine](pictures/01.png)\n\n_Cover, *1994*_"},
		{"picture not saved", `<p><img src="https://x.example/p.jpg" alt=""></p>`, "![](https://x.example/p.jpg)"},
		{"film", `<img src="https://x.example/poster.jpg" data-reader-film="https://x.example/film.mp4">`,
			"![](https://x.example/poster.jpg) [Film](films/01.mp4)"},
		{"line break and rule", `<p>one<br>two</p><hr><p>three</p>`, "one  \ntwo\n\n---\n\nthree"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := strings.TrimSuffix(markdownOf(tc.in, local), "\n"); got != tc.want {
				t.Errorf("got\n%s\nwant\n%s", got, tc.want)
			}
		})
	}
}
