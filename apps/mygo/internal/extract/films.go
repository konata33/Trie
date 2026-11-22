package extract

import (
	"net/url"
	"path"
	"regexp"
	"strings"

	"golang.org/x/net/html"
)

// Films: a <video> of the body whose film is a plain file the app decodes (H.264 or HEVC in an MP4 or QuickTime file)
// becomes a picture of the body: its poster as the picture, saved like any other, and the film's address in filmKey,
// which the reader plays over it. A WebM-only, blob: or HLS video, and players embedded from other sites, go as before.

const filmKey = "data-reader-film"

var (
	filmExt = set(".mp4 .m4v .mov")
	// A source type the decoder plays; one naming another codec (AV1, VP8, VP9) is passed over for the next source.
	filmType   = regexp.MustCompile(`(?i)^\s*video/(?:mp4|quicktime|x-m4v)\s*(?:;|$)`)
	otherCodec = regexp.MustCompile(`(?i)av01|vp0?[89]|theora|opus|vorbis`)
)

// filmOf is the address of video's film, its first source the app plays; "" when it has none.
func filmOf(video *html.Node, base string) string {
	var sources []*html.Node
	for c := video.FirstChild; c != nil; c = c.NextSibling {
		if htmlElement(c, "source") {
			sources = append(sources, c)
		}
	}
	for _, n := range append(sources, video) {
		kind := attr(n, "type")
		if kind != "" && (!filmType.MatchString(kind) || otherCodec.MatchString(kind)) {
			continue
		}
		u := publicURL(cmpOr(attr(n, "src"), attr(n, "data-src")), base)
		if u == "" {
			continue
		}
		parsed, err := url.Parse(u)
		if err != nil {
			continue
		}
		// No extension: the file's own bytes tell once it is fetched.
		if ext := strings.ToLower(path.Ext(parsed.Path)); filmExt[ext] || ext == "" || kind != "" {
			return u
		}
	}
	return ""
}

// placeFilms turns each video of doc with a film the app plays into a picture of the body (see filmKey).
func placeFilms(doc *html.Node, base string) {
	for _, v := range queryAll(doc, "video") {
		film := filmOf(v, base)
		if film == "" {
			continue
		}
		// Without a poster the film's own address stands in as its source, as Readability drops a picture without one;
		// the sanitizer takes it away again (filmAttr).
		poster := cmpOr(publicURL(cmpOr(attr(v, "poster"), attr(v, "data-poster")), base), film)
		img := newElement("img", "src", poster, filmKey, film)
		if alt := cmpOr(attr(v, "title"), attr(v, "aria-label")); alt != "" {
			setAttr(img, "alt", alt)
		}
		for _, key := range []string{"width", "height"} {
			if d := attr(v, key); dimension.MatchString(d) {
				setAttr(img, key, d)
			}
		}
		replaceWith(v, img)
	}
}

// filmAttr is the film of an img the sanitizer passes on, as an attribute, and its source src without the film's
// address standing in for a poster; no film for an img without one.
func filmAttr(a attrs, base, src string) (attrs, string) {
	f := publicURL(a.get(filmKey), base)
	if f == "" {
		return nil, src
	}
	if src == f {
		src = ""
	}
	return attrs{{Key: filmKey, Val: f}}, src
}
