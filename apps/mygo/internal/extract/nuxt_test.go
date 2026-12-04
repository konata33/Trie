package extract

import (
	"encoding/json"
	"strings"
	"testing"
)

// nuxtPage is a page carrying data in Nuxt's devalue form: a flat array whose objects and lists point at their values.
func nuxtPage(t *testing.T, values ...any) string {
	t.Helper()
	data, err := json.Marshal(values)
	if err != nil {
		t.Fatal(err)
	}
	return `<html><head><meta property="og:title" content="Project"></head><body><div id="__nuxt"><p>Loading</p></div>` +
		`<script type="application/json" id="__NUXT_DATA__" data-ssr="true">` + string(data) + `</script></body></html>`
}

// A project The Brand Identity draws from its data is read whole: its standfirst (a long heading) as a paragraph, its
// words with their links, its pictures at their WebP up to 1600 wide, its films over their stills, and who made it.
func TestBrandIdentityProject(t *testing.T) {
	words := strings.Repeat("The studio built the identity around a single mark and a careful system. ", 8)
	page := nuxtPage(t,
		[]any{"ShallowReactive", 1}, // 0
		map[string]any{"title": 2, "content": 3, "credits": 20, "featuredImage": 25}, // 1
		"Ashfall Studio extends Carnilove’s identity",                                // 2
		[]any{4, 9, 12, 15}, // 3
		map[string]any{"type": 5, "attrs": 6, "content": 7}, // 4
		"heading",                              // 5
		map[string]any{"level": 30},            // 6
		[]any{8},                               // 7
		map[string]any{"type": 31, "text": 32}, // 8
		map[string]any{"type": 10, "content": 11}, // 9
		"paragraph",                              // 10
		[]any{33, 34},                            // 11
		map[string]any{"type": 13, "assets": 14}, // 12
		"asset-single",                           // 13
		[]any{16},                                // 14
		map[string]any{"type": 13, "assets": 17}, // 15
		map[string]any{"kind": 18, "src": 19, "srcset_webp": 26}, // 16
		[]any{21}, // 17
		"image",   // 18
		"https://cdn.tbi.example/a/Carnilove-02.png", // 19
		[]any{22}, // 20
		map[string]any{"kind": 23, "src": 24, "thumbnail": 27},   // 21
		map[string]any{"label": 28, "text": 29},                  // 22
		"video",                                                  // 23
		"https://cdn.tbi.example/a/Carnilove-16.mp4",             // 24
		map[string]any{"kind": 18, "src": 19, "srcset_webp": 26}, // 25
		"https://cdn.tbi.example/a/_600x/02.webp 600w, https://cdn.tbi.example/a/_1200x/02.webp 1200w, https://cdn.tbi.example/a/_2000x/02.webp 2000w", // 26
		"https://cdn.tbi.example/thumbs/16.jpg", // 27
		"Typography",                            // 28
		"<p>Spark CL by Design Bridge</p><p>Matter by Displaay</p>", // 29
		2,      // 30
		"text", // 31
		"Carnilove is a premium pet-food brand sold in more than 80 markets, with an identity built around the tension between pet and instinct.", // 32
		map[string]any{"type": 31, "text": 35},              // 33
		map[string]any{"type": 31, "text": 36, "marks": 37}, // 34
		words,                                   // 35
		"Ashfall Studio",                        // 36
		[]any{38},                               // 37
		map[string]any{"type": 39, "attrs": 40}, // 38
		"link",                                  // 39
		map[string]any{"href": 41},              // 40
		"https://ashfall.example/",              // 41
	)
	p := ExtractPage(page, "https://the-brandidentity.com/project/ashfall-carnilove", true)
	if p.Status != "ready" {
		t.Fatalf("%+v", p)
	}
	for _, want := range []string{"<p>Carnilove is a premium", `<a href="https://ashfall.example/">Ashfall Studio</a>`, "https://cdn.tbi.example/a/_1200x/02.webp",
		`data-reader-film="https://cdn.tbi.example/a/Carnilove-16.mp4"`, "https://cdn.tbi.example/thumbs/16.jpg", "<strong>Typography</strong> Spark CL by Design Bridge, Matter by Displaay"} {
		if !strings.Contains(p.HTML, want) {
			t.Errorf("%q is not in %s", want, p.HTML)
		}
	}
	if strings.Contains(p.HTML, "Loading") || strings.Contains(p.HTML, "Carnilove-02.png") || strings.Contains(p.HTML, ">Ashfall Studio extends") {
		t.Errorf("the page's own shell or the upload in place of its WebP: %s", p.HTML)
	}
}

// The page is counted as any page is before the project rebuilt from its data stands for it: one of more than 20,000
// elements is not read.
func TestBrandIdentityPageLimit(t *testing.T) {
	page := nuxtPage(t, map[string]any{"title": 1, "content": 2}, "Title", []any{3}, map[string]any{"type": 4, "content": 5}, "paragraph", []any{6},
		map[string]any{"type": 7, "text": 8}, "text", strings.Repeat("The artwork is a study in rhythm and scale; the type sets the pace. ", 4))
	const u = "https://the-brandidentity.com/project/project"
	if p := ExtractPage(page, u, true); p.Status != "ready" {
		t.Fatalf("the project: %+v", p)
	}
	big := strings.Replace(page, "</body>", strings.Repeat("<span></span>", maxElements)+"</body>", 1)
	if p := ExtractPage(big, u, true); p.Status != "unavailable" {
		t.Errorf("a page of more than %d elements was read: %s", maxElements, p.Status)
	}
}
