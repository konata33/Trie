package extract

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/png"
	"testing"
)

// A PNG is whole only with its IEND chunk all there, its CRC too; one cut inside it, or before it, is not. A picture
// the page embeds as data is held to the same: a cut one is not kept, a whole one is.
func TestPNGWholeToItsEnd(t *testing.T) {
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewNRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	whole := b.Bytes()
	for name, c := range map[string]struct {
		body []byte
		want bool
	}{
		"whole":          {whole, true},
		"more after it":  {append(bytes.Clone(whole), "trailing bytes"...), true},
		"cut in its CRC": {whole[:len(whole)-4], false},
		"its last byte":  {whole[:len(whole)-1], false},
		"cut before it":  {whole[:len(whole)-12], false},
	} {
		if got := Intact(c.body, "image/png"); got != c.want {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
		data := "data:image/png;base64," + base64.StdEncoding.EncodeToString(c.body)
		if got := embeddedImage(data) != ""; got != c.want {
			t.Errorf("%s, embedded: kept %v, want %v", name, got, c.want)
		}
	}
}
