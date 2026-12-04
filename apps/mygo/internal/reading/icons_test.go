package reading

import (
	"slices"
	"testing"
)

// A body read with its pictures tells Icons of its links, so that the icons of their sites come along with it.
func TestLinkIconsAsked(t *testing.T) {
	page := `<html><body><article><h1>Post</h1><p>` + long + ` See <a href="https://vite.dev/guide">Vite</a> and` +
		` <a href="#notes">the notes</a>.</p></article></body></html>`
	var asked []string
	reader := New(nil, serve(htmlPage(page)), direct)
	reader.Icons = func(links []string) { asked = links }
	preview(reader, Target{ID: "entry", URL: "https://writer.example/entry", HomeURL: "https://writer.example/", TrustedArticle: true}, "")
	check(t, slices.Equal(asked, []string{"https://vite.dev/guide"}), "icons asked for %q", asked)
}
