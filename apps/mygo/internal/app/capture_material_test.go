package app

import (
	"bytes"
	"context"
	"encoding/base64"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"trie/internal/explore"
	"trie/internal/library"
	"trie/internal/packstore"
)

// subjectApp is an app that has src and Explore's directory, as far as what a pack is of and written from goes.
func subjectApp(t *testing.T, src library.Source) *App {
	t.Helper()
	return &App{lib: library.LibraryState{Sources: []library.Source{src}}, ex: &exploreState{},
		opt: Options{Explore: explore.New(explore.Options{Resources: exploreResources, Cache: filepath.Join(t.TempDir(), "explore-cache.json"),
			Fetch: offline(), FetchFeed: func(context.Context, string) (library.ParsedFeed, error) { return library.ParsedFeed{}, errOffline }})}}
}

// A work's poster that its gallery gives no name has none in its pack, on a gallery of websites as on any other: the
// index lists it by its ID and size, and a name it has is the gallery's.
func TestAgentPosterUnnamed(t *testing.T) {
	var pic bytes.Buffer
	must(t, png.Encode(&pic, stripes(64, 40)))
	shot := "data:image/png;base64," + base64.StdEncoding.EncodeToString(pic.Bytes())
	for _, home := range []string{"https://land-book.com", "https://www.rebrand.gallery/"} {
		src := library.Source{SourceSnapshot: library.SourceSnapshot{ID: "feed:g", Title: "Gallery", HomeURL: home}}
		a := subjectApp(t, src)
		art := &library.Article{ArticleSnapshot: library.ArticleSnapshot{ID: "g1", SourceID: "feed:g", URL: home + "/lumen", Title: "Lumen"}}
		for _, named := range []string{"", "Hero"} {
			rp := &readerPage{work: &library.GalleryWork{Name: "Lumen", Poster: &shot, PosterName: named}, content: &library.ArticleContent{}}
			_, _, c := a.packSubject(rp, art)
			dir := filepath.Join(t.TempDir(), "lumen")
			_, err := explore.WriteContentPack(context.Background(), *c, dir, nil)
			must(t, err)
			m, err := packstore.ReadManifest(os.DirFS(dir))
			must(t, err)
			want := ""
			if named != "" {
				want = "gallery"
			}
			if len(m.Pictures) != 1 || m.Pictures[0].Name != named || m.Pictures[0].NameFrom != want || m.Pictures[0].W != 64 {
				t.Errorf("%s, a poster named %q: %+v", home, named, m.Pictures)
			}
		}
	}
}

// An article read from a subscription to a section of a site Explore splits by section is of that section's door,
// though it was not kept from Explore and Explore does not list it now: Codrops' tutorials and playground are motion,
// subscribed to by the section's page, its feed, or a feed whose page is the section's; its other articles are
// articles.
func TestAgentSectionSubscription(t *testing.T) {
	for _, tc := range []struct{ feed, home, want string }{
		{"https://tympanus.net/codrops/category/tutorials/", "https://tympanus.net/codrops/", explore.KindEffect},
		{"https://tympanus.net/codrops/category/tutorials/feed/", "https://tympanus.net/codrops/", explore.KindEffect},
		{"https://tympanus.net/codrops/feed/", "https://tympanus.net/codrops/category/playground/", explore.KindEffect},
		{"https://tympanus.net/codrops/feed/", "https://tympanus.net/codrops/", explore.KindArticle},
		{"https://tympanus.net/codrops/category/tutorials-old/feed/", "https://tympanus.net/codrops/", explore.KindArticle},
	} {
		feed := tc.feed
		src := library.Source{SourceSnapshot: library.SourceSnapshot{ID: "feed:c", Title: "Codrops", HomeURL: tc.home}, FeedURL: &feed}
		a := subjectApp(t, src)
		art := &library.Article{ArticleSnapshot: library.ArticleSnapshot{ID: "c1", SourceID: "feed:c",
			URL: "https://tympanus.net/codrops/2026/11/17/cloth-posters-webgpu/", Title: "An Infinite Carousel of Cloth Posters with WebGPU"}}
		rp := &readerPage{content: &library.ArticleContent{HTML: "<p>A tutorial.</p>"}}
		if _, kind, c := a.packSubject(rp, art); kind != tc.want || c.Work {
			t.Errorf("subscribed to %s (%s): %q, work %v; want %q", tc.feed, tc.home, kind, c.Work, tc.want)
		}
	}
}
