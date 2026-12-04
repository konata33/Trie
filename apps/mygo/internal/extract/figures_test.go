package extract

import (
	"regexp"
	"strings"
	"testing"
)

// A figure the page draws with its own elements stands as a picture of itself, its address the page's with the figure
// named, found by the start of its words; one with controls gets a caption leading to it on the page. A figure showing a
// picture or code of its own stays as it is.
func TestDrawnFigures(t *testing.T) {
	box := func(label string) string {
		return `<div class="chip"><span class="icon"></span><span>` + label + `</span></div>`
	}
	diagram := `<figure aria-labelledby="mount-title"><header><div id="mount-title">Define once, mount anywhere</div>` +
		`<div>One stable boundary</div></header><div>` + box("Hono") + box("Nitro") + box("Vite") + `</div></figure>`
	tabs := `<figure><div><button type="button">Nuxt</button><button type="button">Vue</button></div><div><span>Modules</span>` +
		`<span>Vitest</span></div></figure>`
	same := `<figure><div>` + box("Twin") + box("Twin") + box("Twin") + `</div></figure>`
	photo := `<figure><div><div><div><span>A</span></div><span>B</span></div></div><img src="/shot.png" width="800" height="500"><figcaption>The shot</figcaption></figure>`
	code := `<figure><div><span>The same handler</span><span>mounted</span><span>natively</span></div><div></div><div></div><div></div><pre><code>app.all(h)</code></pre></figure>`
	r := ExtractPage(tsPageHTML(diagram+`<p>`+prose3+`</p>`+tabs+`<p>`+prose3+`</p>`+same+same+photo+code), tsBase, false)
	must(t, r.Status == "ready", "status %s", r.Status)
	var figs []Figure
	var pages []string
	for _, src := range r.Images {
		if page, f, ok := FigureOf(src); ok {
			figs, pages = append(figs, f), append(pages, page)
		}
	}
	must(t, len(figs) == 4, "drawn figures: %+v in %s", figs, r.HTML)
	must(t, pages[0] == tsBase && figs[0] == Figure{Selector: "figure", Text: "Defineonce,mountanywhereOnestableboundaryHonoNitroVite"}, "%+v", figs[0])
	must(t, figs[2].Text == "TwinTwinTwin" && figs[2].Nth == 0 && figs[3].Text == "TwinTwinTwin" && figs[3].Nth == 1, "%+v", figs[2:])
	must(t, regexp.MustCompile(`<figure><img data-reader-figure="`+regexp.QuoteMeta(tsBase)+`#mount-title" src="[^"]*#trie-figure-[^"]*" alt="Define once, mount anywhere" /></figure>`).MatchString(r.HTML),
		"a picture without controls has no caption, and is marked with its place on the page: %s", r.HTML)
	must(t, strings.Contains(r.HTML, `<figcaption><a href="`+tsBase+`">`+InteractiveExample+`</a></figcaption>`), "a figure with controls leads to the page: %s", r.HTML)
	must(t, !strings.Contains(r.HTML, ">Hono<") && !strings.Contains(r.HTML, ">Nuxt<"), "a drawn figure's labels are left: %s", r.HTML)
	must(t, strings.Contains(r.HTML, "shot.png") && strings.Contains(r.HTML, "The shot") && strings.Contains(r.HTML, "app.all(h)"), "a figure of its own picture or code is kept: %s", r.HTML)

	sized := SizePictures(`<figure><img src="`+r.Images[0]+`" alt="x" /></figure><img src="/other.png" />`, map[string][2]int{r.Images[0]: {688, 406}})
	must(t, strings.Contains(sized, `width="688" height="406"`) && strings.Count(sized, "width=") == 1, "%s", sized)
	must(t, HasFlatFigure(`<p><a href="https://example.com/posts/story#kit">`+InteractiveExample+`</a></p>`) && !HasFlatFigure(r.HTML),
		"a figure kept as a line is not told from one kept as a picture")
}
