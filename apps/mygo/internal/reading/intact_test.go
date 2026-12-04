package reading

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"trie/internal/fetch"
)

// a PNG cut inside its IEND chunk, its CRC not all there, is not kept: downloaded it counts as missing in its place,
// embedded in the page as data it is left out as any picture whose bytes do not pass, and a work's late picture cut so
// is not kept
func TestPNGCutInItsEndNotKept(t *testing.T) {
	cut := wholePNG[:len(wholePNG)-4]
	embedded := dataURL("image/png", cut)
	reader := New(nil, serve(func(url string, _ func(string) bool, _ int) (*fetch.Response, error) {
		if strings.HasSuffix(url, "/cut.png") {
			return reply(url, 200, "image/png", cut), nil
		}
		return htmlPage(strings.Replace(page, "</article>", `<img src="/cut.png" alt="Downloaded"><img src="`+embedded+`" alt="Embedded"></article>`, 1))(url, nil, 0)
	}), direct)
	got := preview(reader, Target{ID: "entry", URL: "https://writer.example/entry", HomeURL: "https://writer.example/", TrustedArticle: true}, "")
	check(t, count(got.MissingImageCount) == 1 && !strings.Contains(got.HTML, `src="data:`) && strings.Contains(got.HTML, `alt="Downloaded"`),
		"%d missing: %s", count(got.MissingImageCount), got.HTML)

	store := open(t, ":memory:", formatSnapshot)
	kept := cached("<p>Gallery words</p>")
	kept.Work = json.RawMessage(`{"name":"Gallery","designer":null,"site":null,"host":null,"builtWith":null,"facts":[],"poster":null,"video":null,` +
		`"sections":[{"name":"Hero","image":null,"source":"https://writer.example/cut.png"}]}`)
	save(t, store, kept)
	late := New(store, serve(func(url string, _ func(string) bool, _ int) (*fetch.Response, error) {
		return reply(url, 200, "image/png", cut), nil
	}), direct)
	data := must[string](t)(late.WorkMedia(context.Background(), kept.ArticleID, 0))
	check(t, data == "" && workOf(t, *content(t, store, kept.ArticleID)).Sections[0].Image == nil, "a late picture cut in its IEND was kept")
}
