package extract

import (
	"slices"
	"strings"
	"testing"
)

// A picture its Tailwind classes mark small (a control's icon: h-7! w-7!, !size-7, w-[28px] h-[1.75rem], w-px) is no
// picture of the post: a headed figure that holds only such is an interactive example, read as the link to it. One
// whose classes set no length (w-full h-auto, max-w-*), set it for a screen size (md:w-full), or are Bootstrap's share
// of the box (w-50), is a picture, and its figure stays.
func TestClassSizedIcons(t *testing.T) {
	widget := func(class string) string {
		return `<figure><div><p>Hover on a framework to preview how modules compose.</p></div><div><h3 id="kit-general">General</h3><div>` +
			`<p><img src="https://example.com/images/tanstack.png" alt="" class="` + class + `"><span>TanStack</span></p></div></div></figure>`
	}
	for class, icon := range map[string]bool{
		"m-0! h-7! w-7!": true, "!size-7": true, "w-[28px] h-[1.75rem]": true, "w-px": true, "h-1.5 w-96": true,
		"w-full h-auto": false, "max-w-[120px] max-h-8": false, "h-7 w-7 md:w-full": false, "w-50": false, "": false,
	} {
		r := ExtractPage(tsPageHTML(widget(class)), tsBase, false)
		link := strings.Contains(r.HTML, `<a href="https://example.com/posts/story#kit-general">`+InteractiveExample+`</a>`)
		must(t, link == icon && strings.Contains(r.HTML, "tanstack.png") != icon, "%q: %s", class, r.HTML)
	}
	// A picture that gives its own size is held to it: a site's stylesheet may make w-64 64rem.
	r := ExtractPage(tsPageHTML(strings.Replace(widget("w-64"), `alt=""`, `alt="" width="1024"`, 1)), tsBase, false)
	must(t, strings.Contains(r.HTML, "tanstack.png") && !strings.Contains(r.HTML, InteractiveExample), "width given: %s", r.HTML)
}

// A picture inside a button is the control's own (a demo's dishes), not put back into the words; one a zoom button
// wraps, no words beside it, is the post's and is.
func TestControlPicturesStayOut(t *testing.T) {
	demo := `<div class="demo"><button><img src="https://cdn.example/dish.jpg" width="1600" height="1000"><span>Dish</span></button></div>` +
		`<div class="gallery"><button aria-label="Zoom image"><img src="https://cdn.example/shot.jpg" width="1600" height="1000"></button></div>`
	r := ExtractPage(`<html><body><article><h1>A useful story</h1><p>`+prose3+`</p>`+demo+`<p>The words after the demo. `+prose3+`</p></article></body></html>`, tsBase, true)
	must(t, slices.Equal(r.Images, []string{"https://cdn.example/shot.jpg"}), "%v in %s", r.Images, r.HTML)
}
