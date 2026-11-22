package reading

import (
	"bytes"
	"image"
	pngenc "image/png"
	"strings"
	"sync/atomic"
	"testing"

	"trie/internal/fetch"
)

// A body's films are kept by their addresses, not fetched with the article: a film's poster is saved like any
// picture, and a film without one is no missing picture.
func TestFilmsSavedByAddress(t *testing.T) {
	var poster bytes.Buffer
	if err := pngenc.Encode(&poster, image.NewRGBA(image.Rect(0, 0, 32, 18))); err != nil {
		t.Fatal(err)
	}
	store := open(t, ":memory:", snapshot(t))
	var films atomic.Int32
	service := New(store, serve(func(url string, _ func(string) bool, _ int) (*fetch.Response, error) {
		switch {
		case strings.HasSuffix(url, ".mp4"):
			films.Add(1)
			return reply(url, 200, "video/mp4", []byte("\x00\x00\x00\x18ftypmp42")), nil
		case strings.HasSuffix(url, "/poster.png"):
			return reply(url, 200, "image/png", poster.Bytes()), nil
		}
		return reply(url, 200, "text/html", []byte(strings.Replace(page, "</article>",
			`<figure><video autoplay loop muted src="/a.mp4" poster="/poster.png" width="1920" height="1080"></video></figure>`+
				`<div><video data-src="/b.mp4" muted loop autoplay preload="none"></video></div></article>`, 1))), nil
	}), direct)
	result := read(t, service, first(t, store).ID, false)
	check(t, strings.Count(result.HTML, `data-reader-film="https://`) == 2 && strings.Count(result.HTML, "data:image/png") == 1, "%s", result.HTML)
	check(t, count(result.MissingImageCount) == 0, "missing %d", count(result.MissingImageCount))
	check(t, films.Load() == 0, "films fetched with the article: %d", films.Load())
}
