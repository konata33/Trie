package explore

import (
	"bytes"
	"image"
	"image/png"
	"slices"
	"strings"

	"github.com/egoist/mygo"

	"trie/internal/fetch"
	"trie/internal/library"
	"trie/internal/web"
)

// packReads is how many pictures are read at once: as many connections to a host as the fetch layer keeps open, so
// that none it sets up is thrown away, as setting one up often costs more than the file.
const packReads = 6

// Pack is what WriteContentPack wrote.
type Pack struct {
	URL   string
	Title string
	// Text is the length of text.md in characters, 0 when none is written.
	Text int
	// Images are the pictures saved; Films the films given stills of.
	Images, Films int
}

// PackProgress hears how far WriteContentPack has come, from 0 to 1, as it goes.
type PackProgress func(done float64, first image.Image)

// packTeller passes a pack's progress on, never going back.
type packTeller struct {
	fn   PackProgress
	done float64
}

func (t *packTeller) at(done float64, first image.Image) {
	if t.fn == nil || done < t.done && first == nil {
		return
	}
	t.done = max(t.done, done)
	t.fn(t.done, first)
}

// capturePNG is win's page as Window.CapturePage gives it, decoded.
func capturePNG(win *mygo.Window) (image.Image, error) {
	data, err := win.CapturePage()
	if err != nil {
		return nil, err
	}
	return png.Decode(bytes.NewReader(data))
}

// anyPublic lets a file's read be redirected to any public address, as a CDN's are.
func anyPublic(link string) bool {
	_, err := fetch.PublicURL(link)
	return err == nil
}

// SectionKinds are the kinds of the gallery sections that src, a subscription, reads (HANDOFF.md 两种形态): of a site
// only some of whose articles are in a door, by their section's page or feed (Codrops' tutorials), a subscription to
// the section, its feed or its page being the section's address or under it, reads that door's.
func (s *Service) SectionKinds(src library.Source) []string {
	catalog, err := s.catalogEntries()
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range catalog {
		for _, sh := range e.Kinds {
			if sh.Feed != "" && !slices.Contains(out, sh.Kind) && (src.FeedURL != nil && under(*src.FeedURL, sh.Feed) || under(src.HomeURL, sh.Feed)) {
				out = append(out, sh.Kind)
			}
		}
	}
	return out
}

// under tells whether address is page, or under it, as a section's feed is under its page.
func under(address, page string) bool {
	a, err := web.URLKey(address)
	if err != nil {
		return false
	}
	p, err := web.URLKey(page)
	return err == nil && (a == p || strings.HasPrefix(a, strings.TrimSuffix(p, "/")+"/"))
}
