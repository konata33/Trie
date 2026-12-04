package reader

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/png"
	"testing"

	"trie/internal/theme"

	"github.com/egoist/mygo/ui"
)

// A picture of a figure its page draws is read, not seen whole: as wide as the column however tall, where a portrait
// photo as tall is narrowed to four fifths of the reader's height.
func TestFigurePictureNotNarrowed(t *testing.T) {
	var b bytes.Buffer
	png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 12, 18)))
	tall := "data:image/png;base64," + base64.StdEncoding.EncodeToString(b.Bytes())
	html := `<p>Words.</p><figure><img src="` + tall + `" alt="photo" width="1200" height="1800"></figure>` +
		`<figure><img data-reader-figure="https://writer.example/post#map" src="` + tall + `" alt="drawn" width="688" height="1032"></figure><p>After.</p>`
	r := NewReader(&Article{ID: "figure", Title: "figure"}, &Content{Status: "ready"}, Prepare(&Content{Status: "ready", HTML: html}))
	th := theme.UI()
	tt := ui.NewTester(func(c *ui.Context) { c.SetTheme(th); r.View(c) }, 724, 900)
	tt.Frame()
	tt.Frame()
	boxes := map[string]ui.Rect{}
	for b, box := range r.picBox {
		if b.pic != nil {
			boxes[b.pic.alt] = box
		}
	}
	photo, drawn := boxes["photo"], boxes["drawn"]
	if photo.W == 0 || drawn.W == 0 {
		t.Fatalf("pictures laid out: %v", boxes)
	}
	if limit := float32(900) * tallPicture; photo.H > limit+0.5 {
		t.Errorf("the portrait photo shows %.0f high, want at most %.0f", photo.H, limit)
	}
	if col := r.width(); drawn.W < col-0.5 || drawn.H < 1.4*drawn.W {
		t.Errorf("the figure's picture shows %.0f×%.0f, want the column's %.0f wide at its own proportions", drawn.W, drawn.H, col)
	}
}
