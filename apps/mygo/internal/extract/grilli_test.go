package extract

import (
	"encoding/json"
	"strings"
	"testing"
)

// grilliPage is a Grilli Type page whose data streams in data, shared with the picture og.
func grilliPage(t *testing.T, og, data string) string {
	t.Helper()
	quoted, err := json.Marshal(data)
	if err != nil {
		t.Fatal(err)
	}
	return `<html><head><meta property="og:image" content="` + og + `?rect=0,151,3000,1575&amp;w=1200"></head><body><h1 class="cut">Alpha Museum</h1>` +
		`<main><p>Short.</p></main><script>self.__next_f.push([1,` + string(quoted) + `])</script></body></html>`
}

// A project Grilli Type shows in use is read whole from its data: its pictures (those captioned as the one it is
// shared with) at 1600 wide, a PNG as WebP, its films as MP4s over their stills, its words with their links, its typefaces and who
// made it; the projects it recommends stay out.
func TestGrilliInUse(t *testing.T) {
	const hero = "https://cdn.sanity.io/images/x/hero-3000x1875.jpg"
	media := func(alt, url, extra string) string {
		return `{"media":{"alt":` + strings.ReplaceAll(`"`+alt+`"`, `""`, `null`) + `,"image":{"url":"` + url + `"},"mediaType":"image"` + extra + `}}`
	}
	own := "Alpha Museum, set in GT Sectra"
	data := `0:["$","div",null,` + media(own, hero, "") + `]
1:["$","li","credits",{"children":"$2a:props:children"}]
2:["$","p","sb-b0",{"children":["Alpha Museum opened its new wing."]}]
3:["$","p","sb-b1",{"children":["Its identity, by ",["$","a","x",{"href":"https://studio.example/","children":["Studio"]}],", uses GT Sectra."]}]
4:["$","li","typefaces",{"children":[["$","span",null,{"aria-hidden":true,"children":"⚐"}],["$","div",null,{"children":[["$","div",null,{"children":"Typefaces"}],["$","div",null,{"children":"GT Sectra"}],["$","div",null,{"children":"GT America"}]]}]]}]
5:["$","$L14","inUse-beta",{"href":"/in-use/beta","children":` + media("Beta, set in GT Planar", "https://cdn.sanity.io/images/x/beta-800x600.jpg", "") + `}]
6:["$","div",null,` + media(own, "https://cdn.sanity.io/images/x/two-2159x3000.png", "") + `]
7:["$","div",null,{"media":{"alt":"` + own + `","image":null,"mediaType":"video","muxPlaybackId":"abc123","muxStaticRenditions":[{"height":1600,"name":"highest.mp4"},{"height":1080,"name":"1080p.mp4"},{"height":720,"name":"720p.mp4"}]}}]
8:["$","div",null,{"media":{"alt":null,"image":null,"mediaType":"video","muxPlaybackId":"site999","muxStaticRenditions":[{"height":1080,"name":"1080p.mp4"}]}}]
2a:["$","div",null,{"children":[["$","p","cr-b0",{"children":["Designed by ",["$","a","y",{"href":"https://studio.example/","children":["Studio"]}],"."]}],["$","p","cr-b1",{"children":["Photos: Ana B."]}]]}]
`
	p := ExtractPage(grilliPage(t, hero, data), "https://www.grillitype.com/in-use/alpha-museum", true)
	if p.Status != "ready" {
		t.Fatalf("%+v", p)
	}
	for _, want := range []string{hero + "?w=1600&amp;fit=max", "two-2159x3000.png?w=1600&amp;fit=max&amp;fm=webp&amp;q=85", `data-reader-film="https://stream.mux.com/abc123/1080p.mp4"`,
		"https://image.mux.com/abc123/thumbnail.jpg?width=1600", "<p>Alpha Museum opened its new wing.</p>", `<a href="https://studio.example/">Studio</a>, uses GT Sectra.`,
		"<strong>Typefaces</strong> GT Sectra, GT America", "<p>Photos: Ana B.</p>"} {
		if !strings.Contains(p.HTML, want) {
			t.Errorf("%q is not in %s", want, p.HTML)
		}
	}
	for _, gone := range []string{"beta-800x600", "site999", "Short.", "⚐", ">Alpha Museum<"} {
		if strings.Contains(p.HTML, gone) {
			t.Errorf("%q is in %s", gone, p.HTML)
		}
	}
	if strings.Index(p.HTML, "Typefaces") > strings.Index(p.HTML, "two-2159x3000") {
		t.Error("the typefaces come after the pictures, not with the words")
	}
}
