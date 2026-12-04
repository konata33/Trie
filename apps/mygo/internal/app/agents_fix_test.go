package app

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"trie/internal/triemcp"
)

// A find looks in the code an article keeps too, and measures the first picture the library holds whole, a long page
// below its first screen too, writing nothing.
func TestAgentFindsInCodeAndWholeCover(t *testing.T) {
	a, _ := newTestApp(t)
	page := image.NewRGBA(image.Rect(0, 0, 64, 640))
	draw.Draw(page, page.Bounds(), image.NewUniform(color.RGBA{30, 180, 30, 255}), image.Point{}, draw.Src)
	draw.Draw(page, image.Rect(0, 0, 64, 40), image.NewUniform(color.RGBA{210, 50, 50, 255}), image.Point{}, draw.Src)
	var data bytes.Buffer
	must(t, png.Encode(&data, page))
	src := "data:image/png;base64," + base64.StdEncoding.EncodeToString(data.Bytes())
	kept, err := a.opt.Store.Content(lobehub)
	must(t, err)
	kept.HTML = `<p>Palette test</p><img width="64" height="640" src="` + src + `"><pre><code>useDeferredValue()</code></pre>`
	kept.Document = nil
	must(t, a.opt.Store.SaveContent(*kept))
	if got, err := a.opt.Store.Picture(lobehub, 0); err != nil || got != src {
		t.Fatalf("the page's picture is not its first: %v", err)
	}
	a.libArticle(lobehub).Favorite = true
	posts, _ := goAsync(t, a)
	r := answer(t, a, posts, "trie_find", map[string]any{"query": "useDeferredValue"})
	saysAll(t, r, triemcp.Item{ID: lobehub, Favorite: true}.Key(), "Found in its text: palette test usedeferredvalue()",
		"Colours Trie measured in its first picture: #1EB41E 9")
	if !strings.Contains(r.text, "#D23232") {
		t.Errorf("not the whole picture:\n%s", r.text)
	}
	if left, _ := os.ReadDir(filepath.Join(a.opt.DataDir, "thumbs")); len(left) != 0 {
		t.Errorf("a find wrote %d files", len(left))
	}
}

// A page read this session, neither a favourite nor open now, stays readable by its id once the items read after it
// have pushed its material out of memory: it is prepared again.
func TestAgentReadsWhatItRead(t *testing.T) {
	a, tt := agentApp(t, nil)
	must(t, tt.Click("Innei"))
	settle(tt)
	must(t, tt.Click(lobeTitle))
	settle(tt)
	posts, writes := goAsync(t, a)
	key := triemcp.Item{ID: lobehub}.Key()
	saysAll(t, answer(t, a, posts, "trie_read", map[string]any{"targets": []string{"current"}, "pictures": []string{}}),
		"Open in Trie now: "+lobeTitle)
	a.page = page{kind: "home"}
	for i := range keptMost {
		a.capture.keep(&packItem{Page: fmt.Sprint("other-", i), ready: &triemcp.Prepared{}})
	}
	if a.capture.keptOf(lobehub) != nil {
		t.Fatal("still kept")
	}
	saysAll(t, answer(t, a, posts, "trie_read", map[string]any{"targets": []string{key}, "pictures": []string{}}),
		"# "+lobeTitle)
	if writes.Load() != 2 {
		t.Errorf("%d written", writes.Load())
	}
}
