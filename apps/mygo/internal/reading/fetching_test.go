package reading

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/gif"
	encjpeg "image/jpeg"
	pngenc "image/png"
	"io"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"trie/internal/extract"
	"trie/internal/fetch"
	"trie/internal/library"
)

// Fetching a body's pictures and a work's late ones, and reading a page in the charset it names.

// The smallest whole picture of each kind a picture is checked as, which the other cases serve too (png, jpegish,
// jpeg): a picture is kept only when its file is whole (intact). The PNG is see-through, so it is never shrunk.
var (
	wholePNG  = encoded(func(w io.Writer) error { return pngenc.Encode(w, image.NewNRGBA(image.Rect(0, 0, 1, 1))) })
	wholeJPEG = encoded(func(w io.Writer) error { return encjpeg.Encode(w, image.NewGray(image.Rect(0, 0, 1, 1)), nil) })
	// Two frames, the first in the global colour table, the second in one of its own.
	wholeGIF = encoded(func(w io.Writer) error {
		frame := func(c color.Color) *image.Paletted {
			return image.NewPaletted(image.Rect(0, 0, 2, 2), color.Palette{color.Black, c})
		}
		return gif.EncodeAll(w, &gif.GIF{Image: []*image.Paletted{frame(color.White), frame(color.Gray{Y: 128})}, Delay: []int{10, 10},
			Config: image.Config{ColorModel: color.Palette{color.Black, color.White}, Width: 2, Height: 2}})
	})
	// libwebp's 16×16 white, as package reader's cases have it.
	wholeWebP, _ = base64.StdEncoding.DecodeString("UklGRiYAAABXRUJQVlA4IBoAAAAwAQCdASoQABAAAMASJaQAA3AA/v7deAAAAA==")
)

func encoded(write func(io.Writer) error) []byte {
	var b bytes.Buffer
	if err := write(&b); err != nil {
		panic(err)
	}
	return b.Bytes()
}

// a picture still coming in when the wait for pictures ends is given up with it, one asked again too, and counts as
// missing: a preview that waits 200 ms for its pictures gives its body then, with the pictures that came
func TestPictureWaitEndsItsRequests(t *testing.T) {
	var stalls atomic.Int32
	held := make(chan struct{})
	defer close(held)
	reader := New(nil, func() fetch.Fetch {
		return func(ctx context.Context, url string, _ func(string) bool, _ int) (*fetch.Response, error) {
			switch {
			case strings.HasSuffix(url, "/came.png"):
				return reply(url, 200, "image/png", wholePNG), nil
			case strings.HasSuffix(url, "/stalls.png") && stalls.Add(1) == 1:
				return nil, &fetch.NetError{Err: errors.New("the connection went silent")}
			case strings.HasSuffix(url, ".png"):
				select {
				case <-ctx.Done():
					return nil, ctx.Err()
				case <-held:
					return nil, errors.New("held to the end of the case")
				}
			}
			return htmlPage(`<article><p>`+long+`</p><img src="/came.png" alt="Came"><img src="/stalls.png" alt="Stalls"><img src="/slow.png" alt="Slow"></article>`)(url, nil, 0)
		}
	}, direct)
	done := make(chan library.ArticleContent, 1)
	go func() {
		done <- reader.Preview(context.Background(), Target{ID: "entry", URL: "https://writer.example/entry", HomeURL: "https://writer.example/", TrustedArticle: true}, "",
			200*time.Millisecond)
	}()
	select {
	case got := <-done:
		check(t, count(got.MissingImageCount) == 2 && strings.Count(got.HTML, "data:image/png") == 1 && stalls.Load() == 2, "%d missing, %d kept, the stalled one asked %d times",
			count(got.MissingImageCount), strings.Count(got.HTML, "data:image/png"), stalls.Load())
	case <-time.After(5 * time.Second):
		t.Fatal("a 200 ms wait for pictures still waited after 5 s")
	}
}

// a work's late picture (a screenshot, the first screen, the recording) is kept in its place while the place waits for
// it; read again meanwhile with another picture there, the work stays as read
func TestLateWorkPictureKeptInItsPlace(t *testing.T) {
	work := func(at string) json.RawMessage {
		return json.RawMessage(`{"name":"Gallery","designer":null,"site":null,"host":null,"builtWith":null,"facts":[],"poster":null,` +
			`"posterSource":"https://writer.example/` + at + `.png","video":null,"videoSource":"https://writer.example/` + at + `.mp4",` +
			`"sections":[{"name":"Hero","image":null,"source":"https://writer.example/` + at + `.png"}]}`)
	}
	for _, again := range []bool{false, true} {
		for _, part := range []Part{0, Poster, Video} {
			store := open(t, ":memory:", formatSnapshot)
			kept := cached("<p>Gallery words</p>")
			kept.Work = work("a")
			save(t, store, kept)
			asked, release := make(chan struct{}), make(chan struct{})
			reader := New(store, serve(func(url string, _ func(string) bool, _ int) (*fetch.Response, error) {
				close(asked)
				<-release
				if strings.HasSuffix(url, ".mp4") {
					return reply(url, 200, "video/mp4", mp4), nil
				}
				return reply(url, 200, "image/png", wholePNG), nil
			}), direct)
			done := make(chan error, 1)
			go func() { _, err := reader.WorkMedia(context.Background(), kept.ArticleID, part); done <- err }()
			select {
			case <-asked:
			case <-time.After(5 * time.Second):
				t.Fatalf("part %d was never asked for", part)
			}
			if again {
				read := kept
				read.Work = work("b")
				save(t, store, read)
			}
			close(release)
			noErr(t, <-done)
			w := workOf(t, *content(t, store, kept.ArticleID))
			place, source := w.Sections[0].Image, w.Sections[0].Source.Value
			switch part {
			case Poster:
				place, source = w.Poster, w.PosterSource.Value
			case Video:
				place, source = w.Video, w.VideoSource.Value
			}
			if again {
				check(t, place == nil && strings.HasPrefix(value(source), "https://writer.example/b."), "part %d: the picture asked for before took the place of %s", part, value(source))
			} else {
				check(t, place != nil && source == nil, "part %d was not kept: %s", part, value(source))
			}
		}
	}
}

// a picture cut short, its file stopping before its format's end, counts as missing in its place, whatever its kind:
// a thumbnail inside a JPEG's header does not end it, and a JPEG with more after its end (a phone's motion photo) is
// whole; a work's late picture cut short is not kept
func TestCutPictureCountsMissing(t *testing.T) {
	exif := append([]byte("Exif\x00\x00"), wholeJPEG...)
	thumbed := slices.Concat([]byte{0xff, 0xd8, 0xff, 0xe1, byte((len(exif) + 2) >> 8), byte(len(exif) + 2)}, exif, wholeJPEG[2:])
	pictures := map[string][]byte{
		"png": wholePNG, "jpeg": wholeJPEG, "gif": wholeGIF, "webp": wholeWebP, "thumbed": thumbed,
		"motion":   slices.Concat(wholeJPEG, []byte("\x00\x00\x00\x18ftypmp42\xff\xda\x00\x08")),
		"png-cut":  wholePNG[:len(wholePNG)-12],
		"jpeg-cut": thumbed[:len(thumbed)-2],
		"gif-cut":  wholeGIF[:len(wholeGIF)-1],
		"webp-cut": wholeWebP[:len(wholeWebP)-4],
	}
	var tags strings.Builder
	for name := range pictures {
		tags.WriteString(`<img src="https://images.example.com/` + name + `.pic" alt="` + name + `">`)
	}
	reader := New(nil, serve(func(url string, _ func(string) bool, _ int) (*fetch.Response, error) {
		if name, ok := strings.CutSuffix(strings.TrimPrefix(url, "https://images.example.com/"), ".pic"); ok {
			return reply(url, 200, "image/png", pictures[name]), nil
		}
		return htmlPage(strings.Replace(page, "</article>", tags.String()+"</article>", 1))(url, nil, 0)
	}), direct)
	got := preview(reader, Target{ID: "entry", URL: "https://writer.example/entry", HomeURL: "https://writer.example/", TrustedArticle: true}, "")
	check(t, count(got.MissingImageCount) == 4, "%d missing", count(got.MissingImageCount))
	for _, tag := range regexp.MustCompile(`<img\b[^>]*>`).FindAllString(got.HTML, -1) {
		name := regexp.MustCompile(`alt="([^"]*)"`).FindStringSubmatch(tag)
		check(t, name != nil && strings.Contains(tag, `src="data:`) == !strings.HasSuffix(name[1], "-cut"), "%s", tag)
	}
	store := open(t, ":memory:", formatSnapshot)
	kept := cached("<p>Gallery words</p>")
	kept.Work = json.RawMessage(`{"name":"Gallery","designer":null,"site":null,"host":null,"builtWith":null,"facts":[],"poster":null,"video":null,` +
		`"sections":[{"name":"Hero","image":null,"source":"https://writer.example/cut.png"}]}`)
	save(t, store, kept)
	late := New(store, serve(func(url string, _ func(string) bool, _ int) (*fetch.Response, error) {
		return reply(url, 200, "image/png", pictures["png-cut"]), nil
	}), direct)
	data := must[string](t)(late.WorkMedia(context.Background(), kept.ArticleID, 0))
	shot := workOf(t, *content(t, store, kept.ArticleID)).Sections[0]
	check(t, data == "" && shot.Image == nil && value(shot.Source.Value) == "https://writer.example/cut.png", "a late picture cut short was kept: %+v", shot)
}

// a page whose Content-Type names no charset is read in the one its <meta> names, in either of its forms
func TestPageReadInItsMetaCharset(t *testing.T) {
	for _, c := range []struct{ head, words, want string }{
		{`<meta charset=windows-1252>`, "caf\xe9s", "cafés"},
		{`<meta http-equiv="Content-Type" content="text/html; charset=gbk">`, "\xc4\xe3\xba\xc3", "你好"},
	} {
		raw := c.head + "<article><p>We wrote about " + c.words + " and their changing role in the neighborhood this year.</p></article>"
		reader := New(nil, serve(func(url string, _ func(string) bool, _ int) (*fetch.Response, error) {
			return reply(url, 200, "text/html", []byte(raw)), nil
		}), direct)
		got := preview(reader, Target{ID: "entry", URL: "https://writer.example/entry", HomeURL: "https://writer.example/", TrustedArticle: true}, "")
		check(t, strings.Contains(got.HTML, c.want), "%s: %s", c.head, got.HTML)
	}
}

// a whiteboard's .excalidraw scene file, sent as bytes of no kind, is drawn into the picture of its place
func TestWhiteboardFileOfNoKindDrawn(t *testing.T) {
	scene := `{"type":"excalidraw","version":2,"source":"https://excalidraw.com","elements":[{"id":"a","type":"rectangle","x":0,"y":0,` +
		`"width":120,"height":40,"angle":0,"strokeColor":"#1e1e1e","backgroundColor":"transparent","fillStyle":"solid","strokeWidth":1,` +
		`"strokeStyle":"solid","roughness":0,"opacity":100,"seed":3}],"appState":{"viewBackgroundColor":"#ffffff"}}`
	data, _ := json.Marshal(`{"type":"excalidraw","version":1,"$":{"blockId":"board001"},"snapshot":"https://files.example/2026/board.excalidraw"}`)
	page := `<article><p>` + long + `</p><div data-block-id="board001"><div><span>Whiteboard</span></div></div><p>` + long + `</p></article>` +
		`<script>self.__next_f.push([1,` + string(data) + `])</script>`
	x := direct
	x.Whiteboard = func(source string) (string, error) {
		if svg := extract.RenderWhiteboard(source); svg != "" {
			return extract.SanitizeSVG(svg), nil
		}
		return "", nil
	}
	reader := New(nil, serve(func(url string, _ func(string) bool, _ int) (*fetch.Response, error) {
		if strings.HasSuffix(url, ".excalidraw") {
			return reply(url, 200, "application/octet-stream", []byte(scene)), nil
		}
		return reply(url, 200, "text/html", []byte(page)), nil
	}), x)
	got := preview(reader, Target{ID: "entry", URL: "https://writer.example/entry", HomeURL: "https://writer.example/", TrustedArticle: true}, "")
	check(t, strings.Contains(got.HTML, `<img src="data:image/svg+xml;base64,`) && count(got.MissingImageCount) == 0 && !strings.Contains(got.HTML, ">Whiteboard<"),
		"%d missing: %s", count(got.MissingImageCount), got.HTML)
}
