package reading

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	pngenc "image/png"
	"strings"
	"testing"
)

func pngData(t *testing.T, w, h int) string {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, color.RGBA{uint8(y), uint8(x), 200, 255})
		}
	}
	var buf bytes.Buffer
	if err := pngenc.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
}

// A work's whole page is kept whole, one picture, however long: only one taller than can be drawn at once is scaled
// down to maxPageTall, as wide as keeps its shape. A picture that is no picture stays as it is.
func TestWholePage(t *testing.T) {
	size := func(p *string) (int, int, string) {
		_, enc, _ := strings.Cut(*p, ";base64,")
		data, _ := base64.StdEncoding.DecodeString(enc)
		c, format, err := image.DecodeConfig(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		return c.Width, c.Height, format
	}
	long := pngData(t, 160, 4000)
	if got := wholePage(&long); got != &long {
		t.Error("a page that can be drawn at once was changed")
	}
	tall := pngData(t, 40, maxPageTall+4000)
	if w, h, f := size(wholePage(&tall)); h != maxPageTall || w != 40*maxPageTall/(maxPageTall+4000) || f != "jpeg" {
		t.Errorf("a page too tall to draw: %d×%d %s", w, h, f)
	}
	bad := "data:image/png;base64,!!"
	if wholePage(&bad) != &bad || wholePage(nil) != nil {
		t.Error("no picture was changed")
	}
}
