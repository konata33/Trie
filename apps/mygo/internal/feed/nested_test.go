package feed

import (
	"slices"
	"strings"
	"testing"
)

// A page nested past what the parser takes is read as holding nothing, rather than taking the app down.
func TestDeeplyNestedPage(t *testing.T) {
	page := `<html><head><link rel="icon" href="/i.png"></head><body>` + strings.Repeat("<div>", 600) + `</body></html>`
	if got := DiscoverIcons(page, "https://example.com/"); !slices.Equal(got, []string{"https://example.com/favicon.ico"}) {
		t.Errorf("icons %q", got)
	}
	if feeds, err := DiscoverFeeds(page, "https://example.com/"); err != nil || len(feeds) != 0 {
		t.Errorf("feeds %q, %v", feeds, err)
	}
}
