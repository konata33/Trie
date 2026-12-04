package app

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"trie/internal/explore"
	"trie/internal/fetch"
	"trie/internal/library"
	"trie/internal/packstore"
)

// Agents connected at once each make the launcher: every one ends with it leading to the program, and none leaves a
// file of its making beside it.
func TestLauncherMadeByTwoAtOnce(t *testing.T) {
	p := launcher(t.TempDir())
	for i := range 200 {
		start := make(chan struct{})
		errs := make(chan error, 2)
		var group sync.WaitGroup
		for range 2 {
			group.Go(func() { <-start; errs <- keepLauncher(p) })
		}
		close(start)
		group.Wait()
		close(errs)
		for err := range errs {
			if err != nil {
				t.Fatalf("round %d, two agents connecting: %v", i+1, err)
			}
		}
		must(t, os.Remove(p))
	}
	if left, _ := os.ReadDir(filepath.Dir(p)); len(left) != 0 {
		t.Errorf("left beside the launcher: %v", left)
	}
}

// A gallery's recording known only by its address names the gallery's poster as its poster.
func TestRemoteRecordingNamesGalleryPoster(t *testing.T) {
	a, _ := newTestApp(t)
	poster, recording := "https://gallery.example/poster.png", "https://gallery.example/blocked.mp4"
	c := a.packContent(&readerPage{work: &library.GalleryWork{Poster: &poster, VideoURL: &recording}}, a.libArticle(lobehub))
	var img bytes.Buffer
	must(t, png.Encode(&img, image.NewRGBA(image.Rect(0, 0, 80, 40))))
	c.Fetch = func(_ context.Context, link string, _ func(string) bool, _ int) (*fetch.Response, error) {
		return &fetch.Response{URL: link, Status: 200, Type: "image/png", Body: img.Bytes()}, nil
	}
	dir := filepath.Join(t.TempDir(), "pack")
	if _, err := explore.WriteContentPack(t.Context(), *c, dir, nil); err != nil {
		t.Fatal(err)
	}
	m, err := packstore.ReadManifest(os.DirFS(dir))
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Pictures) != 1 || m.Pictures[0].Src != poster || len(m.Films) != 1 || m.Films[0].Link != recording ||
		!strings.HasPrefix(m.Films[0].Note, "given by its address") || m.Films[0].Poster != m.Pictures[0].ID {
		t.Errorf("a recording by its address, with a poster: pictures %+v, films %+v", m.Pictures, m.Films)
	}
}
