package reading

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	pngenc "image/png"
	"math/rand/v2"
	"regexp"
	"strings"
	"testing"

	"trie/internal/fetch"
)

// pictures over the article's budget are shrunk rather than left out: an opaque picture becomes a smaller JPEG, a
// see-through one stays as it came; pictures within the budget are kept as they came
func TestPicturesFitBudget(t *testing.T) {
	noise := func(see bool) []byte {
		img := image.NewNRGBA(image.Rect(0, 0, 1200, 1000))
		r := rand.New(rand.NewPCG(1, 2))
		for i := range img.Pix {
			img.Pix[i] = uint8(r.IntN(256))
		}
		if !see {
			for i := 3; i < len(img.Pix); i += 4 {
				img.Pix[i] = 255
			}
		} else {
			img.Set(0, 0, color.NRGBA{})
		}
		var b bytes.Buffer
		if err := pngenc.Encode(&b, img); err != nil {
			t.Fatal(err)
		}
		return b.Bytes()
	}
	opaque, see := noise(false), noise(true)
	for _, n := range []int{2, 6} {
		store := open(t, ":memory:", snapshot(t))
		number := regexp.MustCompile(`/(\d+)\.png$`)
		service := New(store, serve(func(url string, _ func(string) bool, _ int) (*fetch.Response, error) {
			m := number.FindStringSubmatch(url)
			if m == nil {
				var tags strings.Builder
				for i := range n {
					fmt.Fprintf(&tags, `<img src="https://images.example.com/%d.png">`, i)
				}
				return reply(url, 200, "text/html", []byte(strings.Replace(page, "</article>", tags.String()+"</article>", 1))), nil
			}
			if m[1] == "0" {
				return reply(url, 200, "image/png", see), nil
			}
			return reply(url, 200, "image/png", opaque), nil
		}), direct)
		result := read(t, service, first(t, store).ID, false)
		jpegs, pngs := strings.Count(result.HTML, "data:image/jpeg;base64,"), strings.Count(result.HTML, "data:image/png;base64,")
		if n == 2 {
			check(t, count(result.MissingImageCount) == 0 && pngs == 2 && jpegs == 0, "within the budget: %d missing, %d PNG, %d JPEG", count(result.MissingImageCount), pngs, jpegs)
		} else {
			check(t, len(opaque)*(n-1)+len(see) > articleImageBytes && count(result.MissingImageCount) == 0 && jpegs > 0 && pngs >= 1 && len(result.HTML) < 24*1024*1024,
				"over the budget: %d missing, %d PNG, %d JPEG, %d bytes", count(result.MissingImageCount), pngs, jpegs, len(result.HTML))
		}
	}
}

// a size of a WordPress upload its media store never made is read as the upload itself
func TestMissingUploadSize(t *testing.T) {
	store := open(t, ":memory:", snapshot(t))
	sized, whole := "https://cdn.example.com/uploads/2026/11/frame-1920x1080.jpg", "https://cdn.example.com/uploads/2026/11/frame.jpg"
	service := New(store, serve(func(url string, _ func(string) bool, _ int) (*fetch.Response, error) {
		switch url {
		case sized:
			return reply(url, 403, "application/xml", []byte("<Error>AccessDenied</Error>")), nil
		case whole:
			return reply(url, 200, "image/png", png), nil
		}
		return reply(url, 200, "text/html", []byte(strings.Replace(page, "</article>", `<img src="`+sized+`"></article>`, 1))), nil
	}), direct)
	result := read(t, service, first(t, store).ID, false)
	check(t, count(result.MissingImageCount) == 0 && strings.Contains(result.HTML, "data:image/png"), "%d missing", count(result.MissingImageCount))
}
