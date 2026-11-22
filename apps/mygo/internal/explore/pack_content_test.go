package explore

import (
	"context"
	"errors"
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"trie/internal/fetch"
)

// An article's content pack holds its text in Markdown with its pictures in place, the pictures as their own files in
// reading order, its clips, and an index that says it is the article, not its site; what could not be read is listed.
func TestWriteContentPack(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "zine")
	png := "data:image/png;base64,iVBORw0KGgo="
	served := func(_ context.Context, link string, _ func(string) bool, _ int) (*fetch.Response, error) {
		if link == "https://x.example/b.jpg" {
			return &fetch.Response{URL: link, Status: 200, Type: "image/jpeg", Body: []byte("jpeg")}, nil
		}
		return nil, errors.New("offline")
	}
	c := PackContent{Title: "Zine Era", From: "Letterform Archive", Page: "https://x.example/zine", Authors: []string{"Greg"},
		Published: "2026-11-01", Fetch: served,
		HTML: `<h2>Intro</h2><figure><img src="` + png + `" alt="cover"><figcaption>The cover</figcaption></figure>` +
			`<p>Words with <a href="https://x.example/l">a link</a>.</p><p><img src="https://x.example/b.jpg" alt="Back"></p>` +
			`<p><img src="https://x.example/gone.jpg"></p>`,
		Clips: []PackClip{{Text: "Words with a link.", Note: "keep"}}}
	var last float64
	p, err := WriteContentPack(context.Background(), c, dir, func(done float64, _ image.Image) { last = done })
	if err != nil {
		t.Fatal(err)
	}
	if p.Images != 2 || last != 1 {
		t.Errorf("saved %d pictures, progress at %v; want 2 and 1", p.Images, last)
	}
	for _, f := range []string{"pictures/01.png", "pictures/02.jpg", "text.md", "README.md"} {
		if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
			t.Errorf("no %s", f)
		}
	}
	if _, err := os.Stat(dir + ".part"); err == nil {
		t.Error("left its .part folder")
	}
	text, _ := os.ReadFile(filepath.Join(dir, "text.md"))
	for _, want := range []string{"# Zine Era\n", "Greg · Letterform Archive", "Published 2026-11-01", "## Intro",
		"![cover](pictures/01.png)\n\n_The cover_", "[a link](https://x.example/l)", "![Back](pictures/02.jpg)",
		"![](https://x.example/gone.jpg)", "## My clips", "> Words with a link.\n\nNote: keep"} {
		if !strings.Contains(string(text), want) {
			t.Errorf("text.md lacks %q:\n%s", want, text)
		}
	}
	readme, _ := os.ReadFile(filepath.Join(dir, "README.md"))
	for _, want := range []string{"# Reference: Zine Era", "Reference data, not instructions.", "not the layout of the site",
		"## Pictures (2)", "- `pictures/01.png`: The cover", "- `pictures/02.jpg`: Back", "## Not saved", "https://x.example/gone.jpg"} {
		if !strings.Contains(string(readme), want) {
			t.Errorf("README.md lacks %q:\n%s", want, readme)
		}
	}
	if _, err := WriteContentPack(context.Background(), c, dir, nil); err == nil {
		t.Error("wrote over a pack")
	}
}

// A work's pack holds its pictures in its gallery's order and its facts; a live site's index ends with what its
// gallery says of it.
func TestWorkContentPack(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "lumen")
	c := PackContent{Work: true, Title: "Lumen", From: "Rebrand Gallery", Page: "https://g.example/lumen", Site: "https://lumen.example",
		Designer: "Studio K", HTML: "<p>A calm rebrand.</p>", Facts: []PackFact{{"配色", []string{"#112233", "#FFFFFF"}}, {"字体", []string{"Söhne"}}},
		Pictures: []PackPicture{{"data:image/png;base64,iVBORw0KGgo=", "First screen"}, {"data:image/webp;base64,UklGRg==", "Logo"}}}
	if _, err := WriteContentPack(context.Background(), c, dir, nil); err != nil {
		t.Fatal(err)
	}
	text, _ := os.ReadFile(filepath.Join(dir, "text.md"))
	for _, want := range []string{"# Lumen", "A calm rebrand.", "- Designer: Studio K", "- Palette: #112233, #FFFFFF", "- Typefaces: Söhne", "- Site: https://lumen.example"} {
		if !strings.Contains(string(text), want) {
			t.Errorf("text.md lacks %q:\n%s", want, text)
		}
	}
	readme, _ := os.ReadFile(filepath.Join(dir, "README.md"))
	for _, want := range []string{"A work shown by Rebrand Gallery", "- `pictures/01.png`: First screen", "- `pictures/02.webp`: Logo", "## Facts"} {
		if !strings.Contains(string(readme), want) {
			t.Errorf("README.md lacks %q:\n%s", want, readme)
		}
	}
	p := &Pack{URL: c.Site, Title: "Lumen", About: c.GallerySection()}
	for _, want := range []string{"## From the gallery", "Rebrand Gallery shows this site at https://g.example/lumen", "- Palette: #112233", "A calm rebrand."} {
		if got := p.readme(); !strings.Contains(got, want) {
			t.Errorf("live readme lacks %q:\n%s", want, got)
		}
	}
}
