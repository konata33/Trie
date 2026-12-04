// Package reading reads an article whole: its page fetched, its body extracted and formatted, its pictures downloaded
// and kept inside it, and the result kept in the library. Extraction runs one job at a time under a time limit
// (worker.go).
package reading

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"trie/internal/extract"
	"trie/internal/fetch"
	"trie/internal/library"
	"trie/internal/locales"
	"trie/internal/web"

	"golang.org/x/text/encoding/unicode"
)

const (
	// imageCacheVersion is the version of the rules a body is read by, kept with it (ArticleContent.ImageCacheVersion).
	// 3: pictures beside a page's words are kept, and a gallery's post read from the library stands as its work.
	// 4: a page's copies of its parts for narrow screens are left out (pages kept before are read again: ReadBehind).
	imageCacheVersion = 4
	// pictureRules is the first version whose pictures are kept as they are now: a body kept before, with pictures
	// missing, is read again; one kept since, with none missing, is not given up for a read with some missing.
	pictureRules      = 3
	imageBytes        = 8 * 1024 * 1024
	articleImageBytes = 15 * 1024 * 1024
	videoBytes        = 16 * 1024 * 1024
	pageBytes         = 2_000_000
	// A feed body shorter than this may be the whole article (a note) or only a lead-in: a publisher's opening paragraph, or a recommender's
	// picture and one-paragraph summary (Hacker News digests). The page is read too, and whichever gives more of the article is kept.
	shortFeedText = 1500
	// Below this a body is a picture with at most a caption (a gallery's screenshot, a photo post), not a lead-in to an article: it stays as it
	// is, because general extraction on a gallery page reads its navigation, related sites and advertising as text (minimal.gallery).
	pictureText = 40
	// A page shorter than this is a caption or a card, not an article; a feed's lone picture, or a gallery's work, stands instead.
	articleText = 600
	// A preview is a first look: it waits a few seconds for images, not the full 45 (none when only its text is wanted).
	PreviewWait = 6 * time.Second
	readWait    = 45 * time.Second
)

// Short feed bodies saved before they were checked against the page are read once more (fetchedAt older than this).
var shortFeedChecked = time.Date(2026, 11, 8, 12, 30, 0, 0, time.UTC).UnixMilli()

// Pages saved before a streamed box's stand-in gave way to its content are read once more (fetchedAt older than this).
var standInChecked = time.Date(2026, 11, 13, 4, 0, 0, 0, time.UTC).UnixMilli()

// Pages saved with a whiteboard's stand-in before a scene held in the page's data was drawn are read once more.
var whiteboardChecked = time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC).UnixMilli()

// Pages kept with a figure the page draws as only a line leading to it, before such figures were taken as pictures,
// and feeds' bodies kept without the site's components they left unrendered, before such bodies gave way to the page,
// are read again behind the reader (flatFigures, partialFeed).
var figuresChecked = time.Date(2026, 12, 3, 2, 30, 0, 0, time.UTC).UnixMilli()

// Target is ReadTarget: everything retrieval needs to know about an article, whether or not it is in the library.
type Target struct {
	ID             string            `json:"id"`
	URL            string            `json:"url"`
	Aliases        []string          `json:"aliases"`
	HomeURL        string            `json:"homeURL"`
	FeedBody       *library.FeedBody `json:"feedBody"`
	TrustedArticle bool              `json:"trustedArticle"`
	// A design gallery's item as its feed knows it. When the item's page gives no work page of its own (only some galleries
	// have an adapter) and no fuller article, the reader shows this as one: the featured picture, the name and the site,
	// with whatever words were read.
	Work *Card `json:"work,omitempty"`
}

// Card is ReadTarget's work.
type Card struct {
	Name    string  `json:"name"`
	Site    *string `json:"site"`
	Picture *string `json:"picture"`
}

// Part is which of a work page's pictures WorkMedia fetches: a section's screenshot by its index, Poster or Video.
type Part int

const (
	Poster Part = -1
	Video  Part = -2
)

// Service reads articles and keeps them in the library.
type Service struct {
	store   *library.Store
	fetcher func() fetch.Fetch
	x       Extractors

	mu      sync.Mutex
	pending map[string]*call
	// Explore previews are not saved, so their work pages keep their sources here for the pictures fetched afterwards.
	previews map[string]library.ArticleContent
	order    []string // the previews' keys, oldest first
	// saving makes each look at the library and the write that follows it one step.
	saving sync.Mutex

	// Gallery is the work a library article stands as when its page gives none (Target.Work), for a design gallery's
	// post; nil for other sources. Set once, before the first read.
	Gallery func(src library.Source, a library.Article, body *library.FeedBody) *Card
	// Mended is told, from another goroutine, of an article whose kept page a read in the background replaced
	// (mendBehind), so that a reader showing it can take the new body. Set once, before the first read.
	Mended func(id string)
	// Figures takes from the page at page, as a browser shows it, the pictures of the figures it draws with its own
	// elements (extract.FigureOf), by until: one Shot each in order, an empty one for a figure not taken. Nil takes
	// none, and they count as missing. Set once, before the first read.
	Figures func(ctx context.Context, page string, figures []extract.Figure, until time.Time) []Shot
	// Icons is told of the links of a body read with its pictures (Extracted.Links), so that the icons of the sites
	// they go to, which a reader shows before their words, come along with it. It returns at once, the icons fetched
	// on their own; a read does not wait for them. Nil fetches none. Set once, before the first read.
	Icons func(links []string)
}

// Shot is the picture of a figure a page draws itself: a JPEG, and the size in CSS pixels the page shows it at.
type Shot struct {
	JPEG          []byte
	Width, Height int
}

type call struct {
	done    chan struct{}
	content library.ArticleContent
	err     error
}

// New makes a Service on store. A nil fetcher reads with fetch.New(160), a fresh budget for
// every read; the app's extraction is Worker.
func New(store *library.Store, fetcher func() fetch.Fetch, x Extractors) *Service {
	if fetcher == nil {
		fetcher = func() fetch.Fetch { return fetch.New(160).Fetch }
	}
	return &Service{store: store, fetcher: fetcher, x: x, pending: map[string]*call{}, previews: map[string]library.ArticleContent{}}
}

// once runs work for key, or waits for the run already under way and returns its result.
func (s *Service) once(key string, work func() (library.ArticleContent, error)) (library.ArticleContent, error) {
	s.mu.Lock()
	if c, ok := s.pending[key]; ok {
		s.mu.Unlock()
		<-c.done
		return c.content, c.err
	}
	c := &call{done: make(chan struct{})}
	s.pending[key] = c
	s.mu.Unlock()
	c.content, c.err = work()
	s.mu.Lock()
	delete(s.pending, key)
	s.mu.Unlock()
	close(c.done)
	return c.content, c.err
}

// sizedUpload is a WordPress upload's size variant, name-<w>x<h>.<ext>; $1$2 is the upload as it was sent.
var sizedUpload = regexp.MustCompile(`^(.*/wp-content/uploads/.+|.*/uploads/\d{4}/\d{2}/.+)-\d{2,5}x\d{2,5}(\.[a-zA-Z0-9]+)(?:\?.*)?$`)

var (
	galleryBlocks = regexp.MustCompile(`<h2\b[^>]*>页面区块</h2>`)
	fragmentPart  = regexp.MustCompile(`#.`)
	pictureMarkup = regexp.MustCompile(`(?i)<figure\b[\s\S]*?</figure>|<img\b[^>]*>`)
	paragraphs    = regexp.MustCompile(`(?i)<p\b[^>]*>([\s\S]*?)</p>`)
	tags          = regexp.MustCompile(`<[^>]+>`)
	spaces        = regexp.MustCompile(`[` + web.Space + `]+`)
	svgType       = regexp.MustCompile(`\bimage/svg\+xml\b`)
)

// lower is toLowerCase for ASCII only, so a lowercase pattern matches as JavaScript's /i does.
func lower(s string) string { return strings.Map(web.LowerASCII, s) }

// decode is a body as text, in the charset its Content-Type names; an HTML page that names none there, in the one
// its byte order mark or a <meta> near its top gives (fetch.PageCharset); a feed, in the one its XML declaration
// names (fetch.FeedCharset).
func decode(body []byte, contentType string) string {
	if strings.Contains(lower(contentType), "html") {
		return fetch.Decode(body, fetch.PageCharset(contentType, body))
	}
	return fetch.Decode(body, fetch.FeedCharset(contentType, body))
}

// utf8Text is body.toString('utf8'): ill-formed sequences read as U+FFFD, a byte order mark kept.
func utf8Text(body []byte) string {
	out, _ := unicode.UTF8.NewDecoder().Bytes(body)
	return string(out)
}

func plain(html string) string {
	return web.JSTrim(spaces.ReplaceAllString(strings.ReplaceAll(tags.ReplaceAllString(html, " "), "&nbsp;", " "), " "))
}

// holdsWords is whether outer carries the text of inner, word for word: inner's longest paragraph, and paragraphs that
// make up two thirds of inner's text or more. A feed description that holds the article the page gives, not an excerpt
// sharing its opening paragraph.
func holdsWords(outer, inner string) bool {
	text := plain(outer)
	longest, held := "", 0
	for _, m := range paragraphs.FindAllStringSubmatch(inner, -1) {
		p := plain(m[1])
		if web.JSLen(p) > web.JSLen(longest) {
			longest = p
		}
		if strings.Contains(text, p) {
			held += web.JSLen(p)
		}
	}
	return web.JSLen(longest) >= 80 && strings.Contains(text, longest) && float64(held)*1.5 >= float64(web.JSLen(plain(inner)))
}

func hasWork(work json.RawMessage) bool { return len(work) > 0 && string(work) != "null" }

func str(s string) *string { return &s }

func withError(c library.ArticleContent, message string) library.ArticleContent {
	c.RefreshError = &message
	return c
}

func unavailable(id, url string) library.ArticleContent {
	return library.ArticleContent{ArticleID: id, Status: "unavailable", Links: []string{}, SourceURL: url, SourceKind: "page",
		Message: str(locales.ReaderCantReadText())}
}

// Kept, as Read's source, is a read ahead of the click (the pointer resting on a row): what is kept, as it is, or
// ErrNotKept when nothing is kept or what is kept is to be read again, which waits for the article to be opened.
const Kept = "kept"

// ErrNotKept is a read ahead's (Kept) when the body could only come from the network.
var ErrNotKept = errors.New("nothing kept to read ahead")

// Read is read: the article's body, from the library while what is kept is current, else read and kept. refresh reads
// the page again; source is "page" or "feed" for the source chosen in the reading options, "" to decide, Kept to read
// ahead without the network. A read that fails gives what is kept with a RefreshError, or an unavailable body; the
// error is for an article not in the library, or the library failing.
func (s *Service) Read(ctx context.Context, id string, refresh bool, source string) (library.ArticleContent, error) {
	state, err := s.store.Library()
	if err != nil {
		return library.ArticleContent{}, err
	}
	at := slices.IndexFunc(state.Articles, func(a library.Article) bool { return a.ID == id })
	if at < 0 {
		// A page open on a post since moved, or on another spelling of its address, reads the one the library keeps.
		if now, err := s.store.Current(id); err == nil {
			id = now
			at = slices.IndexFunc(state.Articles, func(a library.Article) bool { return a.ID == id })
		}
	}
	if at < 0 {
		return library.ArticleContent{}, errors.New(locales.ReaderNotInLibrary())
	}
	articleURL := state.Articles[at].URL
	cached, err := s.store.Content(id)
	if err != nil {
		return library.ArticleContent{}, err
	}
	feedBody, err := s.store.FeedContent(id)
	if err != nil {
		return library.ArticleContent{}, err
	}
	// mending is a read only to mend what was kept (staleBody): failing, it keeps what was kept and says nothing.
	var oldImages, staleTeaser, staleGallery, staleShort, staleBody, mending bool
	if c := cached; c != nil {
		oldImages = (c.ImageCacheVersion == nil || *c.ImageCacheVersion < pictureRules) &&
			(c.Message != nil && strings.Contains(*c.Message, "部分图片暂未保存") || c.MissingImageCount != nil && *c.MissingImageCount != 0)
		// A cached feed lead-in from before teasers were recognised is read again, so the page behind it can replace it.
		snapshot := c.HTML
		if c.SourceSnapshot != nil {
			snapshot = c.SourceSnapshot.HTML
		}
		staleTeaser = c.SourceKind == "feed" && c.Status == "ready" && extract.IsTeaser(snapshot)
		// So is a gallery entry saved as plain text before work pages existed.
		staleGallery = !hasWork(c.Work) && (c.Message != nil && strings.HasPrefix(*c.Message, "这是设计画廊的作品页") || galleryBlocks.MatchString(c.HTML))
		// And so is a short feed body kept before the page was compared with it.
		fetched, ok := web.JSDateParse(c.FetchedAt)
		staleShort = c.SourceKind == "feed" && c.Status == "ready" && c.TextLength < shortFeedText && c.TextLength >= pictureText && !(ok && fetched >= shortFeedChecked)
		// And so is a body read before its lost headings or a streamed box's stand-in were mended: a feed's body with bare
		// heading lines (Smashing Magazine), a page that kept "CodeBlock Loading..." for its code, or "Whiteboard" for a
		// drawing its data held (innei.in).
		staleBody = c.Status == "ready" && (c.SourceKind == "feed" && extract.HasLooseLines(snapshot) ||
			c.SourceKind == "page" && extract.HasStandIn(snapshot) && !(ok && fetched >= standInChecked) ||
			c.SourceKind == "page" && extract.HasBlankWhiteboard(snapshot) && !(ok && fetched >= whiteboardChecked))
		// A page read by older rules, and a gallery's post kept before it stood as its work, are read again behind
		// the reader when it is opened (ReadBehind), not here: a read ahead must not reach the network.
		current := feedBody == nil || readFor(*c, feedBody.Version)
		if !refresh && (source == "" || source == Kept) && !oldImages && !staleTeaser && !staleGallery && !staleShort && !staleBody && current {
			return s.formatCached(*c), nil
		}
		mending = !refresh && source == "" && !oldImages && !staleTeaser && !staleGallery && !staleShort && current
	}
	if source == Kept {
		return library.ArticleContent{}, ErrNotKept
	}
	version := "page"
	if feedBody != nil && feedBody.Version != "" {
		version = feedBody.Version
	}
	return s.once(id+":"+version+":"+strconv.FormatBool(refresh)+":"+source, func() (library.ArticleContent, error) {
		// Updating a body kept from the page reads the page again, as before; one kept from the feed, or none, is read
		// as any read decides (a feed's long body is taken as it is); a chosen source is read as chosen.
		from := source
		if from == "" {
			from = "auto"
			if (refresh || oldImages) && cached != nil && cached.SourceKind == "page" {
				from = "page"
			}
		}
		content, err := s.retrieve(ctx, id, from)
		// 「重试」 that reads the text kept already and brings back none of the pictures it misses changed nothing: what
		// was kept stays, and the reader says so.
		if err == nil && refresh && cached != nil && cached.Status == "ready" && content.Status == "ready" &&
			missingCount(cached.MissingImageCount) > 0 && missingCount(content.MissingImageCount) >= missingCount(cached.MissingImageCount) && sameText(*cached, content) {
			return s.stay(*cached, content, locales.ReaderNewImagesIncomplete(), false), nil
		}
		if err == nil {
			content, _, err = s.settle(id, cached, content, from, false)
		}
		// A mending read that fails, or reads nothing better than what was kept, leaves it as it was.
		if mending && (err != nil || content.RefreshError != nil) {
			if err != nil {
				log.Print("Article read failed: ", err)
			}
			return s.formatCached(*cached), nil
		}
		if err != nil {
			log.Print("Article read failed: ", err)
			if cached != nil {
				return withError(s.formatCached(*cached), locales.ReaderLatestUnavailable()), nil
			}
			return unavailable(id, articleURL), nil
		}
		return content, nil
	})
}

// ReadBehind reads again, in the background, the page an article was kept from when it was read by older rules
// (imageCacheVersion) or with a figure the page draws kept as a line leading to it (flatFigures), a feed's body kept
// without the site's components (partialFeed), a gallery's post kept before it stood as its work, and a work whose
// whole pages were cut into screens (cutWork), one read at a time; another feed's body, a
// work page and a page read by the current rules are left as they are. The reader calls it when the article is
// opened, after Read gave what was kept, never for a read ahead (the pointer resting on a row), since it reaches the
// network. A full body with no more pictures missing (a work read from its page, by one read from its page) replaces
// what was kept while it is still what is kept, and Mended is told once it is saved; a read that fails, or gives less,
// leaves it as it was, to be tried again the next time the article is opened.
func (s *Service) ReadBehind(id string) { s.readAgain(id, true) }

// ReadAgain is ReadBehind waited for, as a capture of a page that is not open wants it: it returns once the page is
// read again (Mended told before), or at once when the page needs no reading again.
func (s *Service) ReadAgain(id string) { s.readAgain(id, false) }

func (s *Service) readAgain(id string, behind bool) {
	kept, err := s.store.Content(id)
	if err != nil || kept == nil || kept.Status != "ready" {
		return
	}
	feed, err := s.store.FeedContent(id)
	partial := err == nil && partialFeed(*kept, feed)
	if !cardWork(*kept) && !cutWork(*kept) && !stockPalette(*kept) && !flatFigures(*kept) && !partial &&
		(hasWork(kept.Work) || kept.ImageCacheVersion != nil && *kept.ImageCacheVersion >= imageCacheVersion) {
		return
	}
	// A page is read from the page; a gallery's post as Read would, its feed's words and its card together; a feed's
	// body lacking the site's components so too, which reads the page.
	from := "page"
	if kept.SourceKind != "page" {
		if !partial {
			state, err := s.store.Library()
			at := slices.IndexFunc(state.Articles, func(a library.Article) bool { return a.ID == id })
			if err != nil || at < 0 || s.cardOf(state, state.Articles[at], nil) == nil {
				return
			}
		}
		from = "auto"
	}
	read := func() {
		s.once("behind:"+id, func() (library.ArticleContent, error) {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			defer cancel()
			content, err := s.retrieve(ctx, id, from)
			if err != nil {
				log.Print("Article read again failed: ", err)
				return *kept, nil
			}
			// Less than the full text, more pictures missing, a work no longer read from its page, or a card read again
			// into a card again is nothing better: kept as it was, and tried again next time.
			if content.Status != "ready" || missingCount(content.MissingImageCount) > missingCount(kept.MissingImageCount) ||
				pageWork(*kept) && !pageWork(content) || cardWork(*kept) && cardWork(content) {
				return *kept, nil
			}
			content, whole := s.keepPictures(ctx, *kept, content)
			if !whole {
				return *kept, nil
			}
			// Saved only over what was kept when the read began: read anew meanwhile (「重试」, another source chosen in
			// the reading options, a picture of its work fetched late), what is kept now stays, and the reader is not told.
			content, saved, err := s.settle(id, kept, content, from, true)
			if err != nil || !saved {
				return *kept, err
			}
			if s.Mended != nil {
				s.Mended(id)
			}
			return content, nil
		})
	}
	if behind {
		go read()
		return
	}
	read()
}

// cardWork reports whether a body is a work stood from its feed's card alone (a picture, no screenshots, recording or
// facts), not read from the gallery's own entry page: read again behind the reader, it may be the gallery's whole
// work page now.
func cardWork(c library.ArticleContent) bool {
	if !hasWork(c.Work) {
		return false
	}
	var w library.GalleryWork
	if json.Unmarshal(c.Work, &w) != nil {
		return false
	}
	return !w.FromPage && len(w.Sections) == 0 && w.Video == nil && w.VideoSource.Value == nil && len(w.Facts) == 0 && w.Designer == nil && w.BuiltWith == nil
}

// stockPalette reports whether a body is a Rebrand Gallery work whose palette was kept as the stock values the gallery
// gives its colour words rather than as the words: they are not the brand's own colours. Read again behind the reader,
// it keeps the words.
func stockPalette(c library.ArticleContent) bool {
	u, err := web.ParseURL(c.SourceURL, nil)
	var w library.GalleryWork
	if err != nil || strings.TrimPrefix(u.Hostname(), "www.") != "rebrand.gallery" || !hasWork(c.Work) || json.Unmarshal(c.Work, &w) != nil {
		return false
	}
	for _, f := range w.Facts {
		if f.Label == "配色" {
			return len(f.Values) > 0 && strings.HasPrefix(f.Values[0], "#")
		}
	}
	return false
}

// flatFigures reports whether a body kept from a page holds a figure the page draws with its own elements as only a
// line leading to it, as reads before such figures were taken as pictures (figuresChecked) left one: read again, the
// figure is a picture.
func flatFigures(c library.ArticleContent) bool {
	snapshot := c.HTML
	if c.SourceSnapshot != nil {
		snapshot = c.SourceSnapshot.HTML
	}
	fetched, ok := web.JSDateParse(c.FetchedAt)
	return c.SourceKind == "page" && !hasWork(c.Work) && !(ok && fetched >= figuresChecked) && extract.HasFlatFigure(snapshot)
}

// partialFeed reports whether a body kept from a feed lacks the site's components the feed's body left unrendered
// (extract.HasComponents), as reads before such bodies gave way to the page (figuresChecked) kept it: read again, it
// is the page.
func partialFeed(c library.ArticleContent, feed *library.FeedBody) bool {
	fetched, ok := web.JSDateParse(c.FetchedAt)
	return c.SourceKind == "feed" && feed != nil && !(ok && fetched >= figuresChecked) && extract.HasComponents(feed.HTML)
}

// pageWork reports whether a body is a work read from its gallery's own entry page (GalleryWork.FromPage).
func pageWork(c library.ArticleContent) bool {
	var w library.GalleryWork
	return hasWork(c.Work) && json.Unmarshal(c.Work, &w) == nil && w.FromPage
}

// missingCount is a body's missing picture count, none when it gives no count.
func missingCount(n *int) int {
	if n == nil {
		return 0
	}
	return *n
}

// sameText reports whether c, read again, gives the text kept gives: the same words from the same source (its
// snapshot), or the same feed's body of the same version.
func sameText(kept, c library.ArticleContent) bool {
	switch {
	case kept.SourceKind != c.SourceKind:
		return false
	case kept.SourceSnapshot != nil && c.SourceSnapshot != nil && kept.SourceSnapshot.HTML == c.SourceSnapshot.HTML:
		return true
	}
	return c.SourceKind == "feed" && kept.SourceURL == c.SourceURL && kept.FeedVersion != nil && c.FeedVersion != nil && *kept.FeedVersion == *c.FeedVersion
}

// keepPictures is c, a work read again in the background, with each picture kept saved that c still waits for (its
// first screen, its recording, the screenshot at the same place under the same name) fetched now, nobody waiting,
// else taken from kept: a read in the background never gives up a picture kept has. whole is false when a picture of
// a work whose pages were cut into screens (cutWork) could not be had: its cut screen has no place among whole pages,
// and the work is read again next time.
func (s *Service) keepPictures(ctx context.Context, kept, c library.ArticleContent) (_ library.ArticleContent, whole bool) {
	var k, w library.GalleryWork
	if !hasWork(kept.Work) || !hasWork(c.Work) || json.Unmarshal(kept.Work, &k) != nil || json.Unmarshal(c.Work, &w) != nil {
		return c, true
	}
	get, until := retrying(s.fetcher()), time.Now().Add(60*time.Second)
	cut, whole := cutWork(kept), true
	fill := func(had, data *string, source *library.MaybeString, kind string) *string {
		if had == nil || !strings.HasPrefix(*had, "data:") || data != nil && *data != "" || source.Value == nil || *source.Value == "" {
			return data
		}
		if got := s.media(ctx, get, source.Value, kind, until); got != nil {
			had = got
			if kind != "video" {
				had = wholePage(had)
			}
		} else if cut && kind != "video" {
			whole = false
		}
		source.Value = nil
		return had
	}
	w.Poster = fill(k.Poster, w.Poster, &w.PosterSource, "poster")
	w.Video = fill(k.Video, w.Video, &w.VideoSource, "video")
	for i := range min(len(w.Sections), len(k.Sections)) {
		if w.Sections[i].Name == k.Sections[i].Name {
			w.Sections[i].Image = fill(k.Sections[i].Image, w.Sections[i].Image, &w.Sections[i].Source, "image")
		}
	}
	c.Work, _ = json.Marshal(w)
	return c, whole
}

// readFor reports whether a kept body was read for the feed's body of version v, or a read for v was tried and gave
// nothing better (TriedFeedVersion).
func readFor(c library.ArticleContent, v string) bool {
	return c.FeedVersion != nil && *c.FeedVersion == v || c.TriedFeedVersion != nil && *c.TriedFeedVersion == v
}

// settle is what read does with a body it has read from source from (page, feed or auto): keeps what was saved when
// the new one is worse, formats and saves it, and tells whether it saved it. behind is a read made only to replace
// cached (readAgain): its body is saved only while cached is still what is kept, and not with a layout that failed.
func (s *Service) settle(id string, cached *library.ArticleContent, content library.ArticleContent, from string, behind bool) (library.ArticleContent, bool, error) {
	// Only a read that chose its source read the feed's version as an opening reads it: it is noted when it gives less.
	note := from == "auto"
	if cached != nil && cached.Status == "ready" && (cached.HTML != "" || hasWork(cached.Work)) && content.Status != "ready" {
		message := locales.ReaderNoNewerText()
		if content.Message != nil && *content.Message != "" {
			message = *content.Message
		}
		return s.stay(*cached, content, message, note), false, nil
	}
	// What stands in for a page that could not be read does not replace a kept body that holds more, half as much text
	// again or more; nor does a read not from a gallery's page replace a work that was, but the feed chosen in the
	// reading options.
	if cached != nil && cached.Status == "ready" && (content.StandsIn && cached.TextLength > 0 && 2*cached.TextLength >= 3*content.TextLength ||
		from != "feed" && pageWork(*cached) && !pageWork(content)) {
		return s.stay(*cached, content, locales.ReaderLatestUnavailable(), note), false, nil
	}
	if cached != nil && cached.Status == "ready" && cached.ImageCacheVersion != nil && *cached.ImageCacheVersion >= pictureRules &&
		cached.MissingImageCount != nil && *cached.MissingImageCount == 0 && content.MissingImageCount != nil && *content.MissingImageCount != 0 {
		return s.stay(*cached, content, locales.ReaderNewImagesIncomplete(), note), false, nil
	}
	if formatted, err := s.formatContent(content); err == nil {
		content = formatted
	} else if cached != nil && (cached.HTML != "" || behind) {
		return s.stay(*cached, content, locales.ReaderNewLayoutUnavailable(), note), false, nil
	} else {
		content = withError(content, locales.ReaderLayoutUnavailable())
	}
	s.saving.Lock()
	defer s.saving.Unlock()
	current, err := s.store.FeedContent(id)
	if err != nil {
		return content, false, err
	}
	same := current == nil && content.FeedVersion == nil || current != nil && content.FeedVersion != nil && current.Version == *content.FeedVersion
	// A work page may have no words: its pictures and facts are kept all the same.
	if web.JSTrim(content.HTML) == "" && !hasWork(content.Work) || !same {
		return content, false, nil
	}
	if behind {
		saved, err := s.store.SaveContentOver(content, *cached)
		return content, saved, err
	}
	return content, true, s.store.SaveContent(content)
}

// stay is what settle gives when what was kept stays, the body read being worse: the kept body, with message. With
// note, the feed's version that body was read for is noted on what is kept (TriedFeedVersion), so that opening the
// article does not read the same version again; a newer version, or 「重试」, does.
func (s *Service) stay(cached, content library.ArticleContent, message string, note bool) library.ArticleContent {
	if v := content.FeedVersion; note && v != nil && !readFor(cached, *v) {
		s.saving.Lock()
		err := s.store.TriedFeed(cached, *v)
		s.saving.Unlock()
		if err != nil {
			log.Print("Article read not noted: ", err)
		}
	}
	return withError(s.formatCached(cached), message)
}

func (s *Service) formatContent(c library.ArticleContent) (library.ArticleContent, error) {
	if c.HTML == "" || s.x.Format == nil || c.FormatVersion == extract.FormatVersion && library.IsReaderDocument(c.Document) {
		return c, nil
	}
	// Legacy caches have no independent source; do not duplicate their cached photo bytes.
	var snapshot *library.ReaderSourceSnapshot
	if c.SourceSnapshot != nil && c.SourceSnapshot.Provenance == "source" {
		snapshot = c.SourceSnapshot
	}
	f, err := s.x.Format(c.HTML, snapshot)
	if err != nil {
		return c, err
	}
	if web.JSTrim(f.HTML) == "" && c.Status != "restricted" {
		return c, errors.New("未取得可显示的正文")
	}
	c.HTML, c.FormatVersion, c.Headings, c.CodeBlocks, c.HighlightStyles, c.Document = f.HTML, f.FormatVersion, f.Headings, f.CodeBlocks, f.HighlightStyles, f.Document
	c.SourceSnapshot = snapshot
	return c, nil
}

func (s *Service) formatCached(cached library.ArticleContent) library.ArticleContent {
	// A work page with no words has nothing to lay out.
	if s.x.Format == nil || web.JSTrim(cached.HTML) == "" || cached.FormatVersion == extract.FormatVersion && library.IsReaderDocument(cached.Document) {
		return cached
	}
	snapshot, provenance := "", "legacy-cache"
	if cached.SourceSnapshot != nil {
		snapshot = cached.SourceSnapshot.HTML
		if cached.SourceSnapshot.Provenance != "" {
			provenance = cached.SourceSnapshot.Provenance
		}
	}
	sum := sha256.Sum256([]byte(cached.HTML + "\x00" + snapshot + "\x00" + provenance))
	content, _ := s.once("format:"+cached.ArticleID+":"+hex.EncodeToString(sum[:]), func() (library.ArticleContent, error) {
		formatted, err := s.formatContent(cached)
		if err == nil {
			s.saving.Lock()
			defer s.saving.Unlock()
			var current *library.ArticleContent
			if current, err = s.store.Content(cached.ArticleID); err == nil {
				if current == nil || current.HTML != cached.HTML || !sameSnapshot(current.SourceSnapshot, cached.SourceSnapshot) {
					return formatted, nil
				}
				upgraded := *current
				upgraded.HTML, upgraded.FormatVersion, upgraded.Headings, upgraded.CodeBlocks, upgraded.HighlightStyles, upgraded.Document, upgraded.SourceSnapshot =
					formatted.HTML, formatted.FormatVersion, formatted.Headings, formatted.CodeBlocks, formatted.HighlightStyles, formatted.Document, formatted.SourceSnapshot
				if err = s.store.SaveContent(upgraded); err == nil {
					return upgraded, nil
				}
			}
		}
		return withError(cached, locales.ReaderLayoutNotUpdated()), nil
	})
	return content
}

func sameSnapshot(a, b *library.ReaderSourceSnapshot) bool {
	return a == nil && b == nil || a != nil && b != nil && a.HTML == b.HTML && a.Provenance == b.Provenance
}

// WorkMedia is workMedia: a work-page picture the read did not save in time (a screenshot by index, the first screen
// or the recording), fetched now, kept with the article while its place there still waits for it (withPart), and
// returned as a data URL; "" when it cannot be had.
func (s *Service) WorkMedia(ctx context.Context, id string, part Part) (string, error) {
	c, err := s.stored(id)
	if err != nil || c == nil || !hasWork(c.Work) {
		return "", err
	}
	var w library.GalleryWork
	if err := json.Unmarshal(c.Work, &w); err != nil {
		return "", err
	}
	var saved, source *string
	kind := "image"
	switch {
	case part == Poster:
		saved, source, kind = w.Poster, w.PosterSource.Value, "poster"
	case part == Video:
		saved, source, kind = w.Video, w.VideoSource.Value, "video"
	case part >= 0 && int(part) < len(w.Sections):
		saved, source = w.Sections[part].Image, w.Sections[part].Source.Value
	}
	if saved != nil && *saved != "" || source == nil || *source == "" {
		if saved == nil {
			return "", nil
		}
		return *saved, nil
	}
	data := s.media(ctx, s.fetcher(), source, kind, time.Now().Add(60*time.Second))
	if data == nil {
		return "", nil
	}
	if part != Video {
		data = wholePage(data)
	}
	s.saving.Lock()
	defer s.saving.Unlock()
	s.mu.Lock()
	if p, ok := s.previews[id]; ok {
		if next, ok := withPart(p, part, *source, data); ok {
			s.previews[id] = next
		}
		s.mu.Unlock()
		return *data, nil
	}
	s.mu.Unlock()
	current, err := s.store.Content(id)
	if err == nil && current != nil {
		if next, ok := withPart(*current, part, *source, data); ok {
			err = s.store.SaveContent(next)
		}
	}
	if err != nil {
		return "", err
	}
	return *data, nil
}

func (s *Service) stored(id string) (*library.ArticleContent, error) {
	s.mu.Lock()
	p, ok := s.previews[id]
	s.mu.Unlock()
	if ok {
		return &p, nil
	}
	return s.store.Content(id)
}

// withPart is c with one picture of its work saved and its source cleared, when that part still waits for the picture
// at source. ok is false, and c is as it was, when it does not: the work was read again meanwhile and holds another
// picture there, or this one was saved already.
func withPart(c library.ArticleContent, part Part, source string, data *string) (_ library.ArticleContent, ok bool) {
	var w library.GalleryWork
	if !hasWork(c.Work) || json.Unmarshal(c.Work, &w) != nil {
		return c, false
	}
	waits := func(s library.MaybeString) bool { return s.Value != nil && *s.Value == source }
	cleared := library.MaybeString{Set: true}
	switch {
	case part == Poster && waits(w.PosterSource):
		w.Poster, w.PosterSource = data, cleared
	case part == Video && waits(w.VideoSource):
		w.Video, w.VideoSource = data, cleared
	case part >= 0 && int(part) < len(w.Sections) && waits(w.Sections[part].Source):
		w.Sections[part].Image, w.Sections[part].Source = data, cleared
	default:
		return c, false
	}
	c.Work, _ = json.Marshal(w)
	return c, true
}

// Preview is preview: an article not in the library, such as an Explore post, read without saving anything. imageWait
// is how long its pictures are waited for (PreviewWait; none when only its text is wanted).
func (s *Service) Preview(ctx context.Context, t Target, source string, imageWait time.Duration) library.ArticleContent {
	if source == "" {
		source = "auto"
	}
	content, err := s.fetchContent(ctx, t, source, imageWait)
	if err != nil {
		content = unavailable(t.ID, t.URL)
	}
	if hasWork(content.Work) {
		s.mu.Lock()
		if _, ok := s.previews[t.ID]; !ok {
			s.order = append(s.order, t.ID)
		}
		s.previews[t.ID] = content
		for len(s.order) > 8 {
			delete(s.previews, s.order[0])
			s.order = s.order[1:]
		}
		s.mu.Unlock()
	}
	formatted, err := s.formatContent(content)
	if err != nil {
		if content.HTML != "" {
			return withError(content, locales.ReaderLayoutUnavailable())
		}
		return content
	}
	return formatted
}

func (s *Service) retrieve(ctx context.Context, id, from string) (library.ArticleContent, error) {
	state, err := s.store.Library()
	if err != nil {
		return library.ArticleContent{}, err
	}
	at := slices.IndexFunc(state.Articles, func(a library.Article) bool { return a.ID == id })
	if at < 0 {
		return library.ArticleContent{}, errors.New(locales.ReaderNotInLibrary())
	}
	article := state.Articles[at]
	source := func(id string) *library.Source {
		if i := slices.IndexFunc(state.Sources, func(s library.Source) bool { return s.ID == id }); i >= 0 {
			return &state.Sources[i]
		}
		return nil
	}
	home := source(article.SourceID)
	if home == nil {
		return library.ArticleContent{}, errors.New("文章的来源不在当前阅读库中")
	}
	feedBody, err := s.store.FeedContent(id)
	if err != nil {
		return library.ArticleContent{}, err
	}
	trusted := slices.ContainsFunc(article.SourceIDs, func(id string) bool {
		src := source(id)
		return src != nil && src.FeedURL != nil && *src.FeedURL != ""
	})
	t := Target{ID: id, URL: article.URL, Aliases: article.Aliases, HomeURL: home.HomeURL, FeedBody: feedBody, TrustedArticle: trusted,
		Work: s.cardOf(state, article, feedBody)}
	return s.fetchContent(ctx, t, from, readWait)
}

// cardOf is Gallery's card for a library article; nil without one.
func (s *Service) cardOf(state library.LibraryState, a library.Article, body *library.FeedBody) *Card {
	i := slices.IndexFunc(state.Sources, func(src library.Source) bool { return src.ID == a.SourceID })
	if s.Gallery == nil || i < 0 {
		return nil
	}
	return s.Gallery(state.Sources[i], a, body)
}

func anywhere(string) bool { return true }

// retrying is a read's fetch: a reset connection is tried again after a pause, twice. While the app starts it reads
// every Explore source and captures sites at once, and a proxy then drops new connections in bursts that an immediate
// retry falls into too.
func retrying(once fetch.Fetch) fetch.Fetch {
	return func(ctx context.Context, url string, scope func(string) bool, maxBytes int) (*fetch.Response, error) {
		for _, pause := range []time.Duration{400 * time.Millisecond, 1200 * time.Millisecond} {
			res, err := once(ctx, url, scope, maxBytes)
			var ne *fetch.NetError
			if !errors.As(err, &ne) || !ne.Transient {
				return res, err
			}
			select {
			case <-time.After(pause):
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		return once(ctx, url, scope, maxBytes)
	}
}

func (s *Service) fetchContent(ctx context.Context, t Target, from string, imageWait time.Duration) (library.ArticleContent, error) {
	get := retrying(s.fetcher())
	var result, summary *extract.Extracted
	picture, lead, byline := false, "", ""
	payload := t.FeedBody
	sourceURL, sourceKind := t.URL, "page"
	fromFeed := func(x *extract.Extracted) { result, sourceKind, sourceURL = x, "feed", payload.FeedURL }
	// partial is a feed's body holding the site's components unrendered (extract.HasComponents), which lacks what the
	// page draws there: the page is read and kept when it reads, the feed's body standing in when it does not; a feed
	// chosen in the reading options is read as chosen.
	partial := payload != nil && from != "feed" && extract.HasComponents(payload.HTML)
	if payload != nil && s.x.Fragment != nil && from != "page" {
		base := t.URL
		if payload.BaseURL != nil && *payload.BaseURL != "" {
			base = *payload.BaseURL
		}
		embedded, err := s.x.Fragment(payload.HTML, base, payload.Kind)
		if err != nil {
			return library.ArticleContent{}, err
		}
		// Complete as the feed gives it: a picture with at most a caption, or one section of a bigger page (tonsky.me/design/#2026-07-squawkbox
		// is one logo; the page is the whole portfolio).
		// A body that is only a picture may be the whole post (a photo, a logo) or a magazine's lead picture for an article on the page
		// (It's Nice That, Abduzeedo): the page is read, and kept only when it is an article (articleText) rather than the picture's page.
		picture = embedded.Status == "ready" && len(embedded.Images) > 0 && embedded.TextLength < pictureText
		section := fragmentPart.MatchString(t.URL) || payload.BaseURL != nil && fragmentPart.MatchString(*payload.BaseURL)
		// A feed chosen in the reading options is read as chosen, a summary too.
		if embedded.Status == "restricted" || embedded.Status == "ready" && (embedded.TextLength >= shortFeedText || section) && !partial ||
			from == "feed" && (embedded.Status == "ready" || embedded.Status == "summary") {
			fromFeed(&embedded)
		} else if embedded.Status == "ready" || embedded.Status == "summary" {
			// A short body waits for the page, and stands in for it when the page cannot be read.
			summary = &embedded
		}
	}
	// pageErr is why the page gave nothing, unreached or not extracted, with no feed body to stand in: the publisher's
	// feeds are tried as for a page that answers 404, and the read ends with it when they give nothing either.
	var pageErr error
	// standsIn is whether the body stands in for a page that could not be read (ArticleContent.StandsIn).
	standsIn := false
	fail := func(err error) (library.ArticleContent, error) {
		if pageErr != nil {
			err = pageErr
		}
		return library.ArticleContent{}, err
	}
	if result == nil {
		// A post may also move to its publisher's own site: an old domain the feed still links to (paco.sh → paco.me).
		post, err := fetch.PublisherScope(t.URL)
		var home func(string) bool
		if err == nil {
			home, err = fetch.PublisherScope(t.HomeURL)
		}
		var page *fetch.Response
		// A gallery that draws its entries with scripts is read from the entry's data (The FWA).
		at, data := t.URL, extract.WorkData(t.URL)
		if data != "" {
			at = data
		}
		if err == nil {
			page, err = get(ctx, at, func(u string) bool { return post(u) || home(u) }, pageBytes)
		}
		if err == nil {
			sourceURL = page.URL
			if data != "" {
				sourceURL = t.URL
			}
			switch {
			case page.Status == 401 || page.Status == 402 || page.Status == 403:
				if summary == nil {
					status, message := "restricted", locales.ReaderSiteNeedsSignIn()
					if page.Status == 403 {
						status, message = "unavailable", locales.ReaderSiteRefused()
					}
					refused := library.ArticleContent{ArticleID: t.ID, Status: status, Links: []string{}, FetchedAt: web.Now(), SourceURL: page.URL, SourceKind: "page", Message: &message}
					// Read for the feed's version as any read is, so that a version tried and refused is noted.
					if payload != nil {
						refused.FeedVersion = str(payload.Version)
					}
					return refused, nil
				}
			case page.Status >= 200 && page.Status < 300 && (strings.Contains(lower(page.Type), "html") || data != "" && strings.Contains(lower(page.Type), "json")):
				var x extract.Extracted
				if x, err = s.x.Page(decode(page.Body, page.Type), page.URL, t.TrustedArticle); err == nil {
					result, lead, byline = &x, x.Lead, x.Byline
				}
			}
		}
		if err != nil && summary == nil {
			pageErr = err
		}
		switch {
		// A page that cannot be read, or one judged members-only that shows less than the feed gave (Mindsparkle), leaves the feed's version.
		case summary != nil && (result == nil || result.Status == "unavailable" || result.Status == "restricted" && result.TextLength < summary.TextLength):
			fromFeed(summary)
			standsIn = true
		case picture && summary != nil && result != nil && result.Status == "ready" && result.Work == nil && result.TextLength < articleText:
			fromFeed(summary)
		// A feed's description that already holds the page's words (word for word: holdsWords) and pictures the page's extraction left behind
		// is the whole article and the fuller body (Fonts In Use keeps a post's pictures outside the text the extractor keeps, so the page gives words only).
		// Never for a work page: a gallery entry's recording, first screen and screenshots live outside its text, so the feed's one picture
		// would always look like more (One Page Love lost its recordings to this).
		case summary != nil && !partial && result != nil && result.Status == "ready" && result.Work == nil && len(summary.Images) > len(result.Images) && holdsWords(summary.HTML, result.HTML):
			whole := *summary
			whole.Status, whole.Message = "ready", str("正文由订阅源提供")
			fromFeed(&whole)
		// The page replaces a short feed body only when it clearly holds more (half as much again): the same post with a date line or a
		// caption around it is no reason to leave the feed's version, which keeps its pictures where the author placed them.
		case summary != nil && !partial && summary.Status == "ready" && result != nil && result.Status == "ready" && result.Work == nil && float64(summary.TextLength)*1.5 >= float64(result.TextLength):
			fromFeed(summary)
		}
	}
	// A gallery's item with no work page and no fuller article stands as a work built from its feed; the words read stay as its body.
	// Its picture is the one its feed gives, else the one its page names for itself (The FWA draws its page with scripts).
	var card *Card
	if t.Work != nil {
		c := *t.Work
		if (c.Picture == nil || *c.Picture == "") && lead != "" {
			c.Picture = &lead
		}
		card = &c
	}
	// A body with pictures of its own (two or more) is a picture post and stays one; the work would keep only the first.
	if card != nil && (result == nil || result.Work == nil) &&
		(result == nil || result.Status != "ready" || len(result.Images) < 2 && (result.TextLength < articleText || len(result.Images) == 0 && card.Picture != nil && *card.Picture != "")) {
		standsIn = standsIn || result == nil || result.Status != "ready"
		words := ""
		if result != nil && result.Status != "unavailable" {
			words = result.HTML
		} else if summary != nil {
			words = summary.HTML
		}
		words = pictureMarkup.ReplaceAllString(words, "")
		var site, host *string
		if card.Site != nil && *card.Site != "" {
			if u, err := web.ParseURL(*card.Site, nil); err == nil {
				host = str(strings.TrimPrefix(u.Hostname(), "www."))
				if *host != "" {
					site = card.Site
				}
			}
		}
		length := web.JSLen(web.JSTrim(spaces.ReplaceAllString(tags.ReplaceAllString(words, " "), " ")))
		// Markup left with no words (an empty link around the shot) is no body; the work page shows its picture alone.
		if length == 0 {
			words = ""
		}
		links := []string{}
		if result != nil && result.Links != nil {
			links = result.Links
		}
		result = &extract.Extracted{Status: "ready", HTML: words, TextLength: length, Links: links, Images: []string{}, FeedURLs: []string{},
			Work: &extract.Work{Name: card.Name, Site: site, Host: host, Facts: []extract.Fact{}, Sections: []extract.Shot{}, Poster: card.Picture}}
	}
	if result == nil || result.Status == "unavailable" {
		var feeds []string
		if result != nil {
			feeds = slices.Clone(result.FeedURLs)
		}
		if len(feeds) == 0 {
			scope, err := fetch.PublisherScope(t.HomeURL)
			if err != nil {
				return fail(err)
			}
			home, err := get(ctx, t.HomeURL, scope, pageBytes)
			if err != nil {
				return fail(err)
			}
			if home.Status == 200 && strings.Contains(lower(home.Type), "html") {
				x, err := s.x.Page(decode(home.Body, home.Type), home.URL, false)
				if err != nil {
					return fail(err)
				}
				feeds = x.FeedURLs
			}
		}
		feeds = unique(feeds)
		for _, feed := range feeds[:min(2, len(feeds))] {
			// Another publisher-declared source may still be readable when one fails.
			if _, err := fetch.PublicURL(feed); err != nil {
				continue
			}
			scope, err := fetch.PublisherScope(feed)
			if err != nil {
				continue
			}
			res, err := get(ctx, feed, scope, pageBytes)
			if err != nil || res.Status != 200 {
				continue
			}
			found, err := s.x.Feed(decode(res.Body, res.Type), res.URL, append([]string{t.ID, t.URL}, t.Aliases...))
			if err == nil && found != nil && found.Status != "unavailable" {
				result, sourceURL, sourceKind, standsIn = found, res.URL, "feed", true
				break
			}
		}
	}
	if result == nil || result.Status == "unavailable" {
		return fail(errors.New("未找到可读正文"))
	}
	if s.Icons != nil && imageWait > 0 {
		s.Icons(result.Links)
	}
	urls := unique(result.Images)
	// Past the first 64 a picture is not fetched and counts as missing.
	total := len(urls)
	// The pictures of figures the page draws with its own elements are not fetched: they are taken from the page, all
	// at once (Figures).
	var drawn []string
	var figures []extract.Figure
	drawnOn := ""
	urls = slices.DeleteFunc(urls, func(u string) bool {
		at, f, ok := extract.FigureOf(u)
		if ok && (drawnOn == "" || at == drawnOn) {
			drawn, figures, drawnOn = append(drawn, u), append(figures, f), at
		}
		return ok
	})
	urls = urls[:min(len(urls), 64)]
	fetched := map[string]kept{}
	sizes := map[string][2]int{} // the figures' pictures, at the size the page shows them
	var mu sync.Mutex
	got, next := 0, 0
	again := map[string]bool{} // pictures already put back at the end of the queue
	deadline := time.Now().Add(imageWait)
	var taking sync.WaitGroup
	if len(drawn) > 0 && s.Figures != nil && imageWait > 0 {
		taking.Go(func() {
			shots := s.Figures(ctx, drawnOn, figures, deadline)
			mu.Lock()
			defer mu.Unlock()
			for i, shot := range shots[:min(len(shots), len(drawn))] {
				if len(shot.JPEG) > 0 {
					fetched[drawn[i]], sizes[drawn[i]] = kept{shot.JPEG, "image/jpeg"}, [2]int{shot.Width, shot.Height}
					got += len(shot.JPEG)
				}
			}
		})
	}
	// Bound work and cached bytes while allowing photo-heavy posts to load in parallel: six at a time, as a browser opens to one site,
	// since a slow picture CDN (Medium's, one to five seconds a picture through a proxy) otherwise fills a preview's few seconds with half the pictures.
	var wg sync.WaitGroup
	for range 6 {
		wg.Go(func() {
			for {
				mu.Lock()
				// Up to four budgets' worth is fetched, to be fitted to one (fitPictures).
				if next >= len(urls) || got >= 4*articleImageBytes || !time.Now().Before(deadline) {
					mu.Unlock()
					return
				}
				url := urls[next]
				next++
				mu.Unlock()
				// A failed image must not erase the article text.
				body, kind, failed := s.image(ctx, get, url, deadline)
				mu.Lock()
				if kind != "" {
					fetched[url] = kept{body, kind}
					got += len(body)
				}
				// A picture whose connection stalled or dropped is tried once more after the others, while there is time:
				// through a proxy one request in a burst sometimes stalls, and the same picture asked again arrives at once.
				if failed && !again[url] {
					again[url] = true
					urls = append(urls, url)
				}
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	taking.Wait()
	images := fitPictures(fetched, articleImageBytes)
	html := result.HTML
	if len(sizes) > 0 {
		html = extract.SizePictures(html, sizes)
	}
	html, err := s.x.Images(html, images)
	if err != nil {
		return library.ArticleContent{}, err
	}
	// A work page's recording, first screen and screenshots are kept like its images, so the reader never reaches the network.
	// They share one short wait so a slow gallery CDN does not hold the page back; whatever misses it keeps its
	// source and is fetched on its own once the page is showing (WorkMedia).
	var work json.RawMessage
	if found := result.Work; found != nil {
		until := deadline
		if soon := time.Now().Add(8 * time.Second); soon.Before(until) {
			until = soon
		}
		var w library.GalleryWork
		raw, _ := json.Marshal(found)
		if err := json.Unmarshal(raw, &w); err != nil {
			return library.ArticleContent{}, err
		}
		for i := range w.Sections {
			w.Sections[i].Source = library.MaybeString{Set: true, Value: w.Sections[i].Image}
		}
		var wg sync.WaitGroup
		wg.Go(func() { w.Poster = s.media(ctx, get, found.Poster, "poster", until) })
		wg.Go(func() { w.Video = s.media(ctx, get, found.Video, "video", until) })
		var mu sync.Mutex
		nextShot := 0
		// Three at a time, like the body's images: a CDN answering a dozen at once lets some run past the wait.
		for range 3 {
			wg.Go(func() {
				for {
					mu.Lock()
					if nextShot >= len(w.Sections) {
						mu.Unlock()
						return
					}
					shot := &w.Sections[nextShot]
					nextShot++
					mu.Unlock()
					if shot.Image = s.media(ctx, get, shot.Source.Value, "image", until); shot.Image != nil {
						shot.Source.Value = nil
					}
				}
			})
		}
		wg.Wait()
		wholePages(&w)
		w.PosterSource, w.VideoSource = library.MaybeString{Set: true}, library.MaybeString{Set: true}
		if w.Poster == nil {
			w.PosterSource.Value = found.Poster
		}
		if w.Video == nil {
			w.VideoSource.Value = found.Video
		}
		if found.Video != nil && (strings.HasPrefix(*found.Video, "https://") || strings.HasPrefix(*found.Video, "http://")) {
			w.VideoURL = found.Video
		}
		work, _ = json.Marshal(w)
	}
	// A work page is its pictures and facts; it may have no words at all (I/O 3000 gives only the shot).
	if web.JSTrim(html) == "" && result.Status != "restricted" && result.Work == nil {
		return library.ArticleContent{}, errors.New("未取得可显示的正文")
	}
	links := result.Links
	if links == nil {
		links = []string{}
	}
	version, missing := imageCacheVersion, total-len(images)
	content := library.ArticleContent{ArticleID: t.ID, Status: result.Status, HTML: html, TextLength: result.TextLength,
		SourceSnapshot: &library.ReaderSourceSnapshot{HTML: result.HTML, Provenance: "source"},
		Links:          links, FetchedAt: web.Now(), SourceURL: sourceURL, SourceKind: sourceKind, Message: result.Message,
		ImageCacheVersion: &version, MissingImageCount: &missing, Work: work, Byline: byline, StandsIn: standsIn}
	if payload != nil {
		content.FeedVersion = str(payload.Version)
	}
	return content, nil
}

func unique(values []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, v := range values {
		if !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	return out
}

// image is one of a body's pictures as it is kept, its kind from its first bytes; no kind when it cannot be had by
// until, the end of the read's wait for pictures. failed is a request that ended without an answer (stalled, dropped),
// which may be asked again.
func (s *Service) image(ctx context.Context, get fetch.Fetch, url string, until time.Time) (body []byte, kind string, failed bool) {
	// Every request for the picture, the one for its upload too, ends with the wait.
	wait, cancel := context.WithDeadline(ctx, until)
	defer cancel()
	res, err := get(wait, url, anywhere, imageBytes)
	if err != nil {
		return nil, "", wait.Err() == nil && fetch.Unanswered(err)
	}
	// A size a WordPress srcset names but its media store never made (Design Week's -1920x1080 answers 403): the
	// picture as uploaded, its name without the size.
	if (res.Status == 403 || res.Status == 404) && sizedUpload.MatchString(url) {
		if whole, err := get(wait, sizedUpload.ReplaceAllString(url, "$1$2"), anywhere, imageBytes); err == nil && whole.Status == 200 {
			res = whole
		}
	}
	if res.Status != 200 || len(res.Body) > imageBytes {
		return nil, "", false
	}
	body, kind = res.Body, extract.ImageType(res.Body)
	if !extract.Intact(body, kind) {
		return nil, "", false
	}
	// A whiteboard's scene file (extract-content placeWhiteboards) is drawn into a picture here: JSON, or a .excalidraw
	// file sent as bytes of no kind.
	if kind == "" && s.x.Whiteboard != nil && len(body) <= 2*1024*1024 &&
		(strings.Contains(lower(res.Type), "json") || bytes.HasPrefix(bytes.TrimSpace(body), []byte(`{"type":"excalidraw"`))) {
		svg, err := s.x.Whiteboard(utf8Text(body))
		if err != nil {
			return nil, "", false
		}
		if svg != "" {
			body, kind = []byte(svg), "image/svg+xml"
		}
	}
	if kind == "" && svgType.MatchString(lower(res.Type)) && len(body) <= 256*1024 && s.x.SVG != nil {
		svg, err := s.x.SVG(utf8Text(body))
		if err != nil {
			return nil, "", false
		}
		if svg != "" {
			body, kind = []byte(svg), "image/svg+xml"
		}
	}
	if kind == "image/avif" {
		// The picture is in; converting it is not held to the wait.
		body, kind = FromAVIF(ctx, body)
	}
	return body, kind, false
}

// media is one of a work page's pictures as a data URL, or nil when it cannot be had by until.
func (s *Service) media(ctx context.Context, get fetch.Fetch, url *string, kind string, until time.Time) *string {
	if url == nil || *url == "" || !time.Now().Before(until) {
		return nil
	}
	limit := imageBytes
	if kind == "video" {
		limit = videoBytes
	}
	ctx, cancel := context.WithDeadline(ctx, until)
	defer cancel()
	type got struct {
		res *fetch.Response
		err error
	}
	done := make(chan got, 1)
	go func() {
		res, err := get(ctx, *url, anywhere, limit)
		done <- got{res, err}
	}()
	var r got
	select {
	case r = <-done:
	case <-ctx.Done():
		select {
		case r = <-done:
		default:
			return nil
		}
	}
	if r.err != nil || r.res.Status != 200 || len(r.res.Body) > limit {
		return nil
	}
	body, mime := r.res.Body, ""
	if kind == "video" {
		if len(body) >= 8 && string(body[4:8]) == "ftyp" {
			mime = "video/mp4"
		}
	} else if mime = extract.ImageType(body); mime == "image/avif" {
		// The picture is in; converting it is not held to the wait.
		body, mime = FromAVIF(context.WithoutCancel(ctx), body)
	} else if !extract.Intact(body, mime) {
		mime = ""
	}
	if mime == "" {
		return nil
	}
	return str("data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(body))
}

// FromAVIF is an AVIF picture converted by macOS's own sips, since the native interface cannot decode AVIF: PNG when
// it has transparency, else JPEG. No kind when sips is missing or cannot read it, and the picture counts as not loaded.
// Explore's pictures take the same way.
func FromAVIF(ctx context.Context, body []byte) ([]byte, string) {
	dir, err := os.MkdirTemp("", "trie-avif-")
	if err != nil {
		return nil, ""
	}
	defer os.RemoveAll(dir)
	in := filepath.Join(dir, "in.avif")
	if os.WriteFile(in, body, 0o600) != nil {
		return nil, ""
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	probe, err := exec.CommandContext(ctx, "sips", "-g", "hasAlpha", in).Output()
	if err != nil {
		return nil, ""
	}
	format, kind := "jpeg", "image/jpeg"
	if bytes.Contains(probe, []byte("hasAlpha: yes")) {
		format, kind = "png", "image/png"
	}
	out := filepath.Join(dir, "out."+format)
	if exec.CommandContext(ctx, "sips", "-s", "format", format, in, "--out", out).Run() != nil {
		return nil, ""
	}
	converted, err := os.ReadFile(out)
	if err != nil || extract.ImageType(converted) != kind {
		return nil, ""
	}
	return converted, kind
}
