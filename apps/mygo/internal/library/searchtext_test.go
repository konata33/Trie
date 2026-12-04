package library

import (
	"strings"
	"testing"
)

// A find looks in a page's words and its code, not in its scripts, styles, buttons or the pictures it holds inline.
func TestSearchText(t *testing.T) {
	html := `<p>Use it <b>so</b>:</p><div class="reader-code-header">TypeScript<button>Copy</button></div>` +
		`<pre><code><span>useDeferred</span>Value()</code></pre><script>tracker()</script><style>p{}</style>` +
		`<img src="data:image/png;base64,` + strings.Repeat("A", 400) + `"><p>a&lt;b</p>`
	equal(t, SearchText(html), "Use it so: useDeferredValue() a<b", "search text")
}
