package triemcp

import (
	"strings"
	"testing"

	"trie/internal/packstore"
)

// The index names a picture as it comes (the gallery's name as it is, a caption or the page's alternative text as
// such), gives a cut page's last screen its own size, and for a film known by no address of its own the page it plays on
func TestIndexAsItComes(t *testing.T) {
	m := packstore.Manifest{Name: "Work", Source: "https://gallery.example/work",
		Pictures: []packstore.Picture{
			{ID: "p01", Files: []string{"pictures/01.jpg"}, W: 1440, H: 900, Name: "Hero", NameFrom: "gallery"},
			{ID: "p02", Files: []string{"pictures/02.jpg"}, W: 800, H: 600, Name: "The cover", NameFrom: "caption"},
			{ID: "p03", Files: []string{"pictures/03.jpg"}, W: 800, H: 600, Name: "A zine", NameFrom: "alt"},
			{ID: "p04", Files: []string{"pictures/04-01.jpg", "pictures/04-02.jpg"}, W: 543, H: 1175, LastH: 725, OW: 543, OH: 1900},
		},
		Films: []packstore.Film{{ID: "f01", Link: "https://gallery.example/work"}, {ID: "f02", Link: "https://cdn.example/f.mp4"}}}
	p := &pack{m: m, fsys: Files{}, prep: &Prepared{Files: Files{}, Manifest: m}}
	body := p.body()
	for _, want := range []string{"- p01 · Hero · 1440×900\n", "- p02 · caption: \"The cover\" · 800×600\n",
		"- p03 · alt text on the page: \"A zine\" · 800×600\n",
		"- p04 · 543×1175 · cut into 2 screens from a page of 543×1900, the last 543×725; ask for screen k as p04:k\n",
		"- f01 · plays on https://gallery.example/work", "- f02 · https://cdn.example/f.mp4"} {
		if !strings.Contains(body, want) {
			t.Errorf("no %q in\n%s", want, body)
		}
	}
}
