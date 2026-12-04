package app

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"trie/internal/fetch"
	"trie/internal/linkicons"
)

// A reader read ahead of the click, as the pointer rests on a row, draws the icons kept of its links' sites and asks
// the network for none: they are asked for as it shows.
func TestReadAheadFetchesNoIcons(t *testing.T) {
	a, store := newTestApp(t)
	var requests atomic.Int32
	icons := linkicons.New(t.TempDir(), func() fetch.Fetch {
		return func(context.Context, string, func(string) bool, int) (*fetch.Response, error) {
			requests.Add(1)
			return &fetch.Response{Status: 404}, nil
		}
	}, nil)
	t.Cleanup(icons.Stop)
	a.opt.LinkIcons = icons
	for _, art := range a.lib.Articles {
		if art.BodyStatus != "ready" {
			continue
		}
		kept, err := store.Content(art.ID)
		if err != nil || kept == nil || kept.Status != "ready" {
			continue
		}
		version := 4
		kept.HTML = `<p>Read <a href="https://hover.example/other">the reference</a> for details.</p>`
		kept.Document, kept.SourceSnapshot = nil, nil
		kept.Links = []string{"https://hover.example/other"}
		kept.Status, kept.SourceKind, kept.FetchedAt = "ready", "page", time.Now().UTC().Format(time.RFC3339)
		kept.ImageCacheVersion = &version
		must(t, store.SaveContent(*kept))
		a.readAhead(art.ID)
		for _, apply := range a.waiting {
			apply()
		}
		rp := a.readers[art.ID]
		if rp == nil || rp.r == nil || !rp.ahead {
			t.Fatalf("not read ahead from the library: %+v", rp)
		}
		if rp.r.SiteIcon == nil {
			t.Error("a reader read ahead draws no kept icons")
		}
		time.Sleep(50 * time.Millisecond)
		if n := requests.Load(); n != 0 || rp.iconsFor != nil {
			t.Errorf("a reader read ahead asked for its icons: %d requests", n)
		}
		return
	}
	t.Fatal("no kept article to read ahead")
}
