package app

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/gif"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"trie/internal/locales"
)

const filmSrc = "https://magazine.example/uploads/reel.mp4"

// moving is a GIF of four colours, a film's stand-in: the system's player needs the main thread's run loop, which a
// test has not.
func moving(t *testing.T) []byte {
	t.Helper()
	g := &gif.GIF{}
	for _, c := range []color.RGBA{{255, 0, 0, 255}, {0, 255, 0, 255}, {0, 0, 255, 255}, {255, 255, 255, 255}} {
		img := image.NewPaletted(image.Rect(0, 0, 16, 9), color.Palette{c})
		g.Image, g.Delay = append(g.Image, img), append(g.Delay, 10)
	}
	var b bytes.Buffer
	must(t, gif.EncodeAll(&b, g))
	return b.Bytes()
}

// filmTester opens an article whose body holds a film without a poster; the films open through opener, given the
// relayed address, which it records.
func filmTester(t *testing.T, opt ui.TesterOptions, fail bool) (*App, *ui.Tester, *[]string) {
	t.Helper()
	a, store := newTestApp(t)
	var opened []string
	clip := moving(t)
	a.films.open = func(url string) (*ui.VideoPlayer, error) {
		opened = append(opened, url)
		if fail {
			return nil, errors.New("not a film")
		}
		d, err := ui.NewGIFDecoder(clip)
		if err != nil {
			return nil, err
		}
		return ui.NewVideoPlayer(d)
	}
	kept, err := store.Content(lobehub)
	must(t, err)
	kept.HTML = `<p>A film of the body.</p><figure><img data-reader-film="` + filmSrc + `" alt="Reel" width="640" height="360"></figure><p>Words after it.</p>`
	kept.Document = nil
	must(t, store.SaveContent(*kept))
	tt := ui.NewTesterWith(a.View, 1280, 850, opt)
	settle(tt)
	a.Press("author:innei")
	settle(tt)
	a.Press("open:" + lobehub)
	tt.Frame()
	return a, tt, &opened
}

// colours is the colours seen at the middle of what is named name, as the clock runs on, until n differ.
func colours(t *testing.T, tt *ui.Tester, name string, n int) {
	t.Helper()
	seen := map[color.RGBA]bool{}
	until(t, tt, name+" does not play", func() bool {
		if r, ok := tt.Find(name); ok {
			seen[tt.Image().RGBAAt(int(r.X+r.W/2), int(r.Y+r.H/2))] = true
		}
		return len(seen) >= n
	})
}

// A film showing opens once, at its relayed address on the loopback, muted, and plays in its place, looping; nothing
// of it is kept on disk.
func TestFilmPlays(t *testing.T) {
	a, tt, opened := filmTester(t, ui.TesterOptions{}, false)
	until(t, tt, "the film does not open", func() bool { f := a.films.films[filmSrc]; return f != nil && f.player != nil })
	colours(t, tt, locales.ReaderViewLargerAlt("Reel"), 3)
	p := a.films.films[filmSrc].player
	if len(*opened) != 1 || !strings.HasPrefix((*opened)[0], "http://127.0.0.1:") || !strings.HasSuffix((*opened)[0], ".mp4") || !p.Playing() || !p.Muted() {
		t.Errorf("opened %v, playing %v, muted %v", *opened, p.Playing(), p.Muted())
	}
	if files, _ := filepath.Glob(filepath.Join(a.opt.DataDir, "recordings", "films", "*")); len(files) > 0 {
		t.Errorf("kept on disk: %v", files)
	}
}

// Under less motion the film does not play by itself; shown large, it plays there with its sound, and stops when
// the viewer closes.
func TestFilmStillPlaysLarge(t *testing.T) {
	a, tt, opened := filmTester(t, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}}, false)
	settle(tt)
	tt.Advance(time.Second)
	if f := a.films.films[filmSrc]; f != nil && f.player != nil || len(*opened) != 0 {
		t.Fatalf("under less motion the film opened by itself: %v", *opened)
	}
	must(t, tt.Click(locales.ReaderViewLargerAlt("Reel")))
	tt.Frame()
	if !a.viewer.open || a.viewer.pic.Film != filmSrc {
		t.Fatalf("the film is not shown large: %+v", a.viewer)
	}
	colours(t, tt, "Reel", 3)
	if l := a.films.large.player; l == nil || l.Muted() {
		t.Fatalf("large, the film plays without its sound: %v", l)
	}
	must(t, tt.Click(locales.CommonClose()))
	settle(tt)
	if a.films.large.player != nil {
		t.Error("closed, the viewer's film plays on")
	}
}

// A film that does not open stays on its place, saying nothing, and is not asked for again.
func TestFilmBroken(t *testing.T) {
	a, tt, opened := filmTester(t, ui.TesterOptions{}, true)
	until(t, tt, "the broken film is not given up", func() bool { f := a.films.films[filmSrc]; return f != nil && f.failed })
	settle(tt)
	if _, ok := tt.Find(locales.ReaderViewLargerAlt("Reel")); !ok {
		t.Error("the film's place went")
	}
	if _, ok := tt.Find(locales.ReaderImageFailedAlt("Reel")); ok {
		t.Error("a film that does not play shows as a picture that did not load")
	}
	tt.Advance(time.Second)
	if len(*opened) != 1 {
		t.Errorf("opened %d times", len(*opened))
	}
}
