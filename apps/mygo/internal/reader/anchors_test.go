package reader

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	"trie/internal/theme"

	"github.com/egoist/mygo/ui"
)

// showBody shows a body of html in a reader 724 wide, laid out.
func showBody(t *testing.T, html string) (*Reader, *ui.Tester) {
	t.Helper()
	c := &Content{Status: "ready", HTML: html}
	r := NewReader(&Article{ID: "anchors", Title: "Anchors"}, c, Prepare(c))
	th := theme.UI()
	tt := ui.NewTester(func(ctx *ui.Context) { ctx.SetTheme(th); r.View(ctx) }, 724, 2400)
	tt.Frame()
	tt.Frame()
	return r, tt
}

// An element in the words that has an id (a footnote's reference, <a id="fnref1">) is a place #links go to, at the top
// of its block, a paragraph holding several; one before the words goes with them, no space ahead of them; a picture is
// at its own id. Without those ids the body lays out as it does with them.
func TestInlineIDsAreAnchors(t *testing.T) {
	const pic = "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="
	body := `<p>Intro words of the article.</p><p id="para">Nude deps<sup><a id="fnref1" href="#fn1">1</a></sup> and more<span id="two">.</span></p>` +
		`<p><a id="lead"></a> <span id="also"> Words after an empty anchor.</span></p><img id="diagram" src="` + pic + `" alt="Diagram" width="600" height="400">` +
		`<ol><li id="fn1">The note itself. <a href="#fnref1">↩</a></li></ol>`
	r, tt := showBody(t, body)
	at := func(id string) float32 {
		t.Helper()
		y, ok := r.AnchorY(id)
		if !ok {
			t.Fatalf("#%s goes nowhere", id)
		}
		return y
	}
	para, lead, diagram, note := at("para"), at("lead"), at("diagram"), at("fn1")
	if at("fnref1") != para || at("two") != para || at("also") != lead || !(para < lead && lead < diagram && diagram < note) {
		t.Errorf("para %v, fnref1 %v, two %v, lead %v, also %v, diagram %v, fn1 %v", para, at("fnref1"), at("two"), lead, at("also"), diagram, note)
	}
	if x, ok := text(tt, "Words after"); !ok || !strings.HasPrefix(x, "Words after") {
		t.Errorf("the words after the empty anchor: %q", x)
	}

	plain, pt := showBody(t, regexp.MustCompile(` id="(?:fnref1|two|lead|also|diagram)"`).ReplaceAllString(body, ""))
	walkBlocks(plain.Body.blocks, func(b *block) {
		if len(b.ids) > 0 || b.kind == Picture && b.anchor != "" {
			t.Errorf("a body without inline ids has %v %q", b.ids, b.anchor)
		}
	})
	for _, id := range []string{"para", "fn1"} {
		if y, _ := plain.AnchorY(id); y != at(id) {
			t.Errorf("#%s at %v without the inline ids, %v with them", id, y, at(id))
		}
	}
	if !slices.Equal(pt.Texts(), tt.Texts()) {
		t.Errorf("without the inline ids %q, with them %q", pt.Texts(), tt.Texts())
	}
}

// An id waiting for its block's first piece, an empty anchor's or a container's own, goes with the first block that
// comes: the paragraph after it, the one a box starts with, a section's heading
func TestAnchorsBeforeBlocks(t *testing.T) {
	r, _ := showBody(t, `<p>Intro words of the article.</p><a id="ref"></a><p id="body">Words after an empty anchor.</p>`+
		`<div id="box"><p>The words a box starts with.</p></div><p><a id="lone"></a></p><section id="part"><h2 id="title">A heading</h2><p>Its words.</p></section>`)
	at := func(id string) float32 {
		t.Helper()
		y, ok := r.AnchorY(id)
		if !ok {
			t.Fatalf("#%s goes nowhere", id)
		}
		return y
	}
	if at("ref") != at("body") || at("part") != at("title") || at("lone") != at("title") || !(at("body") < at("box") && at("box") < at("title")) {
		t.Errorf("ref %v body %v box %v lone %v part %v title %v", at("ref"), at("body"), at("box"), at("lone"), at("part"), at("title"))
	}
}
