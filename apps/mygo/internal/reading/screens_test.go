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

// A whole page in one picture is cut into 16:10 screens covering all of it, at most as many as asked, a sliver at the
// foot joining the screen above, or into its first screen alone; a picture no taller than a page's first screens is
// left whole.
func TestScreens(t *testing.T) {
	heights := func(cut []string) (hs []int) {
		for _, s := range cut {
			_, enc, _ := strings.Cut(s, ";base64,")
			data, _ := base64.StdEncoding.DecodeString(enc)
			c, format, err := image.DecodeConfig(bytes.NewReader(data))
			if err != nil || format != "jpeg" || c.Width != 160 {
				t.Fatalf("a screen is a JPEG as wide as the page: %v %s %d", err, format, c.Width)
			}
			hs = append(hs, c.Height)
		}
		return hs
	}
	sum := func(hs []int) (n int) {
		for _, h := range hs {
			n += h
		}
		return n
	}
	// 160 wide: screens of 100; 1010 tall leaves a foot of 10, under a quarter, joined to the last.
	long := pngData(t, 160, 1010)
	hs := heights(screens(long, maxScreens))
	if len(hs) != 10 || hs[0] != 100 || hs[9] != 110 || sum(hs) != 1010 {
		t.Fatalf("screens of a page: %v", hs)
	}
	// 160×4000 needs more than thirteen 16:10 screens: thirteen taller ones; with room for four, four.
	if hs := heights(screens(pngData(t, 160, 4000), maxScreens)); len(hs) != 13 || sum(hs) != 4000 {
		t.Fatalf("a very long page: %v", hs)
	}
	if hs := heights(screens(pngData(t, 160, 4000), 4)); len(hs) != 4 || sum(hs) != 4000 {
		t.Fatalf("a page with room for four screens: %v", hs)
	}
	if hs := heights(screens(long, 1)); len(hs) != 1 || hs[0] != 100 {
		t.Fatalf("a page's first screen: %v", hs)
	}
	if screens(pngData(t, 160, 400), maxScreens) != nil || screens("data:image/png;base64,!!", maxScreens) != nil || screens(long, 0) != nil {
		t.Fatal("a picture that is no whole page, no picture, or no room, stays as it is")
	}
}
