package reader

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"trie/internal/theme"
)

// filmReader shows a body of two films without posters, the second a long way down, and records what the reader
// last asked of each.
func filmReader(t *testing.T, o ui.TesterOptions) (*Reader, *ui.Tester, map[string]bool) {
	t.Helper()
	words := "<p>" + strings.Repeat("A film of the body plays where it shows, and holds where it does not. ", 40) + "</p>"
	html := "<p>Two films.</p>" + `<img data-reader-film="https://example.com/near.mp4" width="640" height="360" alt="near">` + words + words + words +
		`<img data-reader-film="https://example.com/far.mp4" alt="far">` + words
	r := NewReader(&Article{ID: "films", Title: "films"}, &Content{Status: "ready"}, Prepare(&Content{Status: "ready", HTML: html}))
	r.OnRetry = func() {}
	play := map[string]bool{}
	r.Film = func(src string, w, h float32, on bool) *ui.VideoPlayer {
		if w <= 0 || h <= 0 {
			t.Errorf("%s asked for at %v×%v", src, w, h)
		}
		play[src] = on
		return nil
	}
	th := theme.UI()
	tt := ui.NewTesterWith(func(c *ui.Context) { c.SetTheme(th); r.View(c) }, 724, 900, o)
	tt.Frame()
	return r, tt, play
}

// A film plays while it shows, and holds off screen; scrolled to, the far one plays and the near one holds. Waiting for
// their first frames, neither shows as a picture that did not load.
func TestFilmsPlayOnScreen(t *testing.T) {
	_, tt, play := filmReader(t, ui.TesterOptions{})
	if !play["https://example.com/near.mp4"] || play["https://example.com/far.mp4"] {
		t.Fatalf("asked to play %v, want the near film alone", play)
	}
	if all := strings.Join(tt.Texts(), "\n"); strings.Contains(all, "重试") || strings.Contains(all, "图片没能载入") {
		t.Errorf("a film waiting shows as a picture that did not load:\n%s", all)
	}
	if _, ok := tt.Find("near"); !ok {
		t.Error("the near film has no place named for it")
	}
	for range 40 {
		tt.Scroll(362, 450, 0, 400)
		tt.Frame()
		if play["https://example.com/far.mp4"] {
			break
		}
	}
	if play["https://example.com/near.mp4"] || !play["https://example.com/far.mp4"] {
		t.Fatalf("scrolled down, asked to play %v, want the far film alone", play)
	}
}

// Under less motion no film plays by itself.
func TestFilmsStillUnderLessMotion(t *testing.T) {
	_, _, play := filmReader(t, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	if _, asked := play["https://example.com/near.mp4"]; !asked || play["https://example.com/near.mp4"] {
		t.Fatalf("under less motion asked %v, want the near film asked and not to play", play)
	}
}
