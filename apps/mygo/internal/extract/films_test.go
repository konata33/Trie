package extract

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"trie/internal/library"
)

// TestFilmsKept: a body's video whose film is an mp4 is kept as a picture with the film's address, its poster saved as a
// picture, through extraction, saving and the reader's document; a YouTube player is a link to its film; a WebM-only
// video and a blob: one go.
func TestFilmsKept(t *testing.T) {
	const poster = "https://tympanus.net/codrops/wp-content/uploads/2026/11/poster-showreel.jpg"
	const png = "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="
	words := strings.Repeat("Propagande builds sites for studios and brands that move. ", 12)
	page := `<html><head><meta property="og:type" content="article"><title>Further together</title></head><body><article>
<p>` + words + `</p>
<figure class="wp-block-video"><video height="1080" style="aspect-ratio: 1920 / 1080;" width="1920" autoplay loop muted poster="` + poster + `" src="https://tympanus.net/codrops/wp-content/uploads/2026/11/PRPG_REEL_V11-1-optimized.mp4" playsinline></video></figure>
<p>` + words + `</p>
<div class="video"><video data-src="https://fls.laravel.cloud/articles/2026/11/Carnilove-Ashfall-Studio-16.mp4" playsinline muted loop autoplay preload="none"></video></div>
<p>` + words + `</p>
<video autoplay muted loop><source src="https://example.com/a.webm" type="video/webm"><source src="https://example.com/a-av1.mp4" type='video/mp4; codecs="av01.0.05M.08"'><source src="https://example.com/a-h264.mp4" type="video/mp4">Your browser does not play this.</video>
<p>` + words + `</p>
<video src="https://example.com/only.webm" autoplay muted loop>webm only</video>
<video src="blob:https://example.com/5f1c" autoplay muted loop>blob</video>
<video src="https://example.com/live.m3u8" autoplay muted loop>hls</video>
<iframe src="https://www.youtube.com/embed/abc" width="560" height="315"></iframe>
<p>` + words + `</p>
</article></body></html>`
	x := ExtractPage(page, "https://tympanus.net/codrops/2026/11/20/further-together-inside-propagande/", true)
	must(t, x.Status == "ready", "status %s %v", x.Status, x.Message)
	frag := parseInto(x.HTML, "template")
	var films []string
	for _, img := range queryAll(frag, "img["+filmKey+"]") {
		films = append(films, attr(img, filmKey))
	}
	must(t, strings.Join(films, " ") == "https://tympanus.net/codrops/wp-content/uploads/2026/11/PRPG_REEL_V11-1-optimized.mp4 "+
		"https://fls.laravel.cloud/articles/2026/11/Carnilove-Ashfall-Studio-16.mp4 https://example.com/a-h264.mp4", "films %q\n%s", films, x.HTML)
	for _, gone := range []string{"youtube.com/embed", ".webm", "blob:", "m3u8", "Your browser"} {
		must(t, !strings.Contains(x.HTML, gone), "%s kept:\n%s", gone, x.HTML)
	}
	must(t, strings.Contains(x.HTML, `<a href="https://www.youtube.com/watch?v=abc">YouTube</a>`), "the YouTube embed is no link to its film:\n%s", x.HTML)
	first := query(frag, "img["+filmKey+"]")
	must(t, attr(first, "src") == poster && attr(first, "width") == "1920" && attr(first, "height") == "1080", "first film %v", first.Attr)
	// The poster is fetched like any picture; a film without one has nothing to fetch, and so nothing missing.
	must(t, strings.Join(x.Images, " ") == poster, "pictures to fetch %q", x.Images)

	saved := CacheImages(x.HTML, map[string]string{poster: png})
	f, err := FormatArticleHTML(saved, &library.ReaderSourceSnapshot{HTML: x.HTML, Provenance: "source"})
	must(t, err == nil, "format: %v", err)
	must(t, library.IsReaderDocument(f.Document), "the document does not pass:\n%s", f.Document)
	var doc struct{ Root json.RawMessage }
	must(t, json.Unmarshal(f.Document, &doc) == nil, "document")
	must(t, strings.Count(string(doc.Root), `"dataReaderFilm"`) == 3, "films in the document: %s", doc.Root)
	must(t, strings.Count(f.HTML, filmKey+`="`) == 3, "films in the HTML:\n%s", f.HTML)

	// A document holding a film anywhere but an img, or one that is not a web address, does not pass.
	bad := strings.Replace(string(f.Document), `"dataReaderFilm":"https://example.com/a-h264.mp4"`, `"dataReaderFilm":"javascript:alert(1)"`, 1)
	must(t, bad != string(f.Document) && !library.IsReaderDocument([]byte(bad)), "a javascript: film passes")
}

// A feed's body that is a film alone, without a poster, is read: the reader shows the film's first frame in its place.
func TestFilmAloneInFeedBody(t *testing.T) {
	r := ExtractFeedBody(`<video src="/demo.mp4" width="640" height="360"></video>`, "https://x.example/post/", "body")
	must(t, r.Status == "ready" && strings.Contains(r.HTML, filmKey+`="https://x.example/demo.mp4"`) && len(r.Images) == 0, "%+v", r)
}

// A picture marked lazy keeps its address in data-src and a placeholder in src (Design Week's no_thumb.png): its
// address is taken; one not marked keeps its src.
func TestLazyPictureSource(t *testing.T) {
	words := strings.Repeat("A paragraph of the article that is long enough to be read as one. ", 12)
	page := `<html><body><article><h1>Identity</h1><p>` + words + `</p>` +
		`<img class="lazy alignnone size-large" src="/content/themes/dw/no_thumb.png" data-src="https://cdn.example.com/uploads/frame.jpg" width="1024" height="573" alt="A frame">` +
		`<p>` + words + `</p><img src="https://cdn.example.com/uploads/plain.jpg" data-src="https://cdn.example.com/uploads/other.jpg" alt="Plain"><p>` + words + `</p>` +
		`<img data-load-src="https://cdn.example.com/files/loaded.jpg" src="data:;base64,&lt;svg%20xmlns='http://www.w3.org/2000/svg'&gt;&lt;/svg&gt;"><p>` + words + `</p></article></body></html>`
	p := ExtractPage(page, "https://www.designweek.example/identity/", true)
	if !slices.Contains(p.Images, "https://cdn.example.com/uploads/frame.jpg") || !slices.Contains(p.Images, "https://cdn.example.com/uploads/plain.jpg") ||
		!slices.Contains(p.Images, "https://cdn.example.com/files/loaded.jpg") ||
		slices.ContainsFunc(p.Images, func(s string) bool { return strings.Contains(s, "no_thumb") || strings.Contains(s, "other.jpg") }) {
		t.Fatalf("pictures %v", p.Images)
	}
}
