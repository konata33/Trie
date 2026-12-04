// Package explore is Explore, with the app's wiring of it (shell.go): Explore's catalog and the seed shipped with it,
// the writers upstream feeds recommend, the websites design galleries feature, their icons, the pictures that stand
// behind entries, and the first screens of design sites, captured in hidden windows (shots.go).
//
// What the window calls: List, Options.Changed, Work, Shot, Read, SourceShot; Intro is the line an author page shows.
// IconFor and NameFor go to subscription.New and library.Store.AdoptNames. The app builds it with Open:
//
//	var ex *explore.Service
//	subs := subscription.New(store, nil, func(home string) *string { return ex.IconFor(home) },
//		func(feedURL, home string) string { return ex.NameFor(&feedURL, home) })
//	resources, _ := mygo.App.Path(mygo.PathResources)
//	cache, _ := explore.CacheDir(dir) // kept apart from the library, in the system's caches folder
//	ex = explore.Open(filepath.Join(resources, "explore"), cache, store, subs, reader, func() { win.Update(reload) })
//	store.AdoptNames(ex.NameFor)
//	ex.Trim(explore.CacheLimit) // as the app opens, before Explore reads or writes a picture
//	ex.Start() // captures the design room's first screens behind anything Explore asks for
//
// Captures need MyGo's event loop: a window closing while one is under way is not the last window closing until it
// ends (about 11 s at most), and capture windows count as no visible window for App.OnActivate.
package explore

import (
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"trie/internal/feed"
	"trie/internal/fetch"
	"trie/internal/library"
	"trie/internal/locales"
	"trie/internal/reading"
	"trie/internal/web"
)

const (
	// version is STATS: bumped when stats gain a field the page relies on (2: post excerpts, 3 to 8: cleaner, longer
	// excerpts, 9: post pictures, 10: galleries' sites, 12: feedKept items); older stats are shown at once and read again
	// behind them.
	version = 12
	fresh   = 6 * 60 * 60_000
	retry   = 10 * 60_000
	// picksKept is PICKS: posts kept from each upstream feed, newest first.
	picksKept = 10
	// feedKept is how many of a feed's latest items an entry keeps, as posts and as works.
	feedKept = 30
	// thinText is THIN: a recommended post whose feed gives less text than this (a member teaser, a digest's
	// one-paragraph summary) is shown only once its page reads; the same bar the page read is held to (Open).
	thinText = 400
	// aheadWait is how long a background read holds what a feed adds while its pictures come (fetchAhead).
	aheadWait = 60 * time.Second
)

// platforms are sites where many writers publish: their picks are told apart by author, and there is no one feed to
// subscribe to.
var platforms = map[string]bool{"uxdesign.cc": true, "mp.weixin.qq.com": true, "medium.com": true, "x.com": true, "twitter.com": true, "youtube.com": true, "github.com": true}

// now is the clock; the replay check fixes it.
var now = time.Now

func nowMS() int64 { return now().UnixMilli() }

func errNotListed() error { return errors.New(locales.ExploreNotListed()) }

// catalogEntry is a site of catalog.json.
type catalogEntry struct {
	ID      string  `json:"id"`
	Name    string  `json:"name"`
	Kind    string  `json:"kind"` // blog or site
	HomeURL string  `json:"homeURL"`
	Host    string  `json:"host"`
	FeedURL *string `json:"feedURL"`
	Intro   string  `json:"intro"`
	Section string  `json:"section,omitempty"`
	Kinds   []Shelf `json:"kinds,omitempty"`
	// Sites tells a gallery that collects websites: a work's own site is what it shows.
	Sites bool `json:"sites,omitempty"`
}

// Shelf is one kind of thing a gallery is good for (landing, portfolio,
// motion, type or brand) and where its works of that kind come from: the
// feed of the gallery's own section for it; else its works whose title
// Match finds; else all its works.
type Shelf struct {
	Kind  string `json:"kind"`
	Feed  string `json:"feed,omitempty"`
	Match string `json:"match,omitempty"`
}

// shelfFeeds are the feeds of a gallery's own sections.
func (e catalogEntry) shelfFeeds() []string {
	var out []string
	for _, sh := range e.Kinds {
		if sh.Feed != "" && !slices.Contains(out, sh.Feed) {
			out = append(out, sh.Feed)
		}
	}
	return out
}

// shelved is a gallery's work with the kinds it is shelved under, the feed that lists it, and the pictures the other
// lists show of it (others).
type shelved struct {
	work
	kinds  []string
	feed   string
	others []string
}

// works are a gallery's works and its sections', each once, newest first, with the kinds they are shelved under.
// Work's pictures go by their place here. A work two of the lists show with different pictures stands on the first,
// and on the others when the first cannot be had (Work). s.mu is held.
func (s *Service) works(e catalogEntry) []shelved {
	var out []shelved
	at := map[string]int{}
	add := func(w work, feed, kind string) {
		i, ok := at[w.URL]
		if !ok {
			i = len(out)
			at[w.URL] = i
			out = append(out, shelved{work: w, feed: feed})
		} else if w.Image != "" && w.Image != out[i].Image && !slices.Contains(out[i].others, w.Image) {
			out[i].others = append(out[i].others, w.Image)
		}
		if kind != "" && !slices.Contains(out[i].kinds, kind) {
			out[i].kinds = append(out[i].kinds, kind)
		}
	}
	if st := s.stats[e.feed()]; e.feed() != "" && st != nil {
		for _, w := range st.Works {
			add(w, e.feed(), "")
			for _, sh := range e.Kinds {
				if sh.Holds(w.Title) {
					add(w, e.feed(), sh.Kind)
				}
			}
		}
	}
	for _, sh := range e.Kinds {
		if st := s.stats[sh.Feed]; sh.Feed != "" && st != nil {
			for _, w := range st.Works {
				add(w, sh.Feed, sh.Kind)
			}
		}
	}
	slices.SortStableFunc(out, func(x, y shelved) int { return cmp.Compare(parse(y.PublishedAt), parse(x.PublishedAt)) })
	return out
}

// Holds tells whether a work of the gallery's own feed titled title is on this shelf; a section's feed says so itself.
func (sh Shelf) Holds(title string) bool {
	return sh.Feed == "" && (sh.Match == "" || titled(sh.Match, title))
}

// titled tells whether title has what a shelf's Match looks for, in any case.
func titled(pattern, title string) bool {
	re, err := regexp.Compile("(?i)" + pattern)
	return err == nil && re.MatchString(title)
}

// gallery tells an inspiration gallery, which sells works; a showcase site's own page is its work.
func (e catalogEntry) gallery() bool {
	return e.Kind == "site" && strings.HasPrefix(e.Section, "设计灵感")
}

func (e catalogEntry) feed() string {
	if e.FeedURL == nil {
		return ""
	}
	return *e.FeedURL
}

// Entry is ExploreEntry: one site Explore shows.
type Entry struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Kind string `json:"kind"` // blog or site
	// The catalog shelf it sits on, such as 中文独立博客 or 设计灵感画廊; for a recommendation, who recommended it.
	Section string `json:"section"`
	// Hand-written one-line introduction in Chinese.
	Intro   string  `json:"intro"`
	HomeURL string  `json:"homeURL"`
	Host    string  `json:"host"`
	FeedURL *string `json:"feedURL"`
	// The site's captured first screen, 400 wide, as a data URL; nil until captured, and for writers.
	Thumb *string `json:"thumb"`
	// The site's icon as a data URL, when there is one.
	Icon *string `json:"icon"`
	// Latest posts from the feed; empty when there is no feed or it could not be read.
	Posts []Post `json:"posts"`
	// Posts published in the last 90 / 30 days according to the feed; nil when unknown.
	Last90   *int `json:"last90"`
	Recent30 *int `json:"recent30"`
	// The upstream that recommended this writer or website; nil for the catalog's own.
	Upstream *string `json:"upstream"`
	// When a design gallery featured this website; such a site sorts by it, having no posts. Set only for those.
	FeaturedAt library.MaybeString `json:"featuredAt,omitzero"`
	// Why the latest read of the feed failed; the posts shown are then the last good ones.
	FetchError *string `json:"fetchError"`
	// The library source that already subscribes to this feed, if any.
	SubscribedSourceID *string `json:"subscribedSourceID"`
	// A design gallery's latest featured works (at most feedKept), whose pictures Work gives. Empty for others.
	Works []Post `json:"works"`
	// What a design gallery is good for, and where its works of each kind come from.
	Shelves []Shelf `json:"shelves,omitempty"`
	// For a recommended writer, where each upstream recommending their posts ranks them: a post several recommend is
	// listed once (Posts), at its best place among them (Post.From and Rank).
	Ranks []Ranked `json:"-"`
}

// Ranked is a recommended post's place in one upstream's list.
type Ranked struct {
	URL, From string
	Rank      int
}

// siteInfo is what stands behind an entry. A design site shows its own first screen, captured from
// HomeURL; a writer the pictures of their latest post, best first (possibly none), never their site.
type siteInfo struct {
	HomeURL, Host string
	Writer        bool
	Pictures      []string
}

// Options are what Explore runs on: what the service reads with, then what the app's handlers (shell.go) use.
type Options struct {
	// Resources holds catalog.json, seed.json and icons/<id>.png (resources/explore).
	Resources string
	// Cache is explore-cache.json; explore-icons.json, explore-works/ and explore-shots/ are kept beside it.
	Cache     string
	FetchFeed func(ctx context.Context, url string) (library.ParsedFeed, error)
	// Sources are the library's sources, for the entries already subscribed to.
	Sources func() []library.Source
	// Changed is told that Explore was read again in the background, so an open Explore page reads the list again.
	// It is called on a goroutine of its own; nil tells nobody.
	Changed func()
	// Upstreams are feeds recommending posts by writers outside the catalog.
	Upstreams []Upstream
	// FindIcon is a recommended writer's or featured site's icon as a data URL, nil when the site offers none it can
	// read; an error when the site could not be reached, so it is asked again next launch. Nil looks for none.
	FindIcon func(ctx context.Context, homeURL string) (*string, error)
	// ReadPage is a recommended post's page, read as the reader would show it, for the text its upstream did not give:
	// the article's HTML, "" when the page yields no full article. Nil reads none.
	ReadPage func(ctx context.Context, url, homeURL string) string

	// Preview reads one of an entry's posts for Read; nil reads none.
	Preview func(ctx context.Context, t reading.Target, source string) library.ArticleContent
	// Site is where a library source lives, for SourceShot.
	Site func(sourceID string) (*library.Site, error)
	// Shots takes sites' first screens; nil takes none, and only those on disk show.
	Shots *Shots
	// Fetch reads the pictures Work and Shot show, and the snapshot; nil reads each with a fetch.New(6) of its own.
	Fetch fetch.Fetch
	// Snapshot is where a published snapshot of Explore is pulled from (SnapshotURL), before the feeds' own sites and
	// before pictures and first screens are fetched or taken; "" pulls none.
	Snapshot string
}

// Service is Explore, with the app's handlers (shell.go). Its methods may be called from any goroutine.
type Service struct {
	o                                        Options
	iconsPath, shotsDir, worksDir, movedPath string

	mu      sync.Mutex
	catalog []catalogEntry // nil until read
	stats   map[string]*stats
	// Where a catalog feed's reads ended, by the address the catalog gives it, for one that redirected elsewhere: the
	// library keeps a subscription at the address its read ended at alone, and List matches it to the catalog by either.
	// Kept in explore-moved.json and published with the snapshot.
	moved map[string]string
	// Recommended writers' and featured sites' icons by site, as data URLs; nil when a site offers none the shell can
	// read. Kept in explore-icons.json.
	icons    map[string]*string
	images   map[string]*string // catalog icons, by file
	captures map[string]capture // captured first screens, by file
	inflight map[string]chan struct{}
	// Feed entries behind the posts on screen, so a preview can start from the feed's own body. Memory only.
	shown map[string]library.FeedEntry
	// Feed bodies live in memory only, so the first visit after launch refreshes everything once in the background,
	// unless a pull of the snapshot did (pull); a preview then reads the feed again for its body (ReadTarget).
	warmed                        bool
	pulling                       chan struct{} // a pull of the snapshot under way (pullDue)
	pulledAt                      time.Time
	hostedFiles                   map[string]bool // the pictures and first screens the snapshot holds (held)
	lookingForIcons, readingPages bool
	readingWriters                bool
	// Sites whose icon could not be reached this session; they are asked again next launch.
	unreached map[string]bool
	// Catalog writers' posts whose page was read this session for an opening (lookForWriterOpenings); again next launch.
	pageRead map[string]bool
	// Each recommended writer's site and latest pictures, and each website a gallery featured, by entry.
	pickSites, featuredSites map[string]siteInfo
	bg                       sync.WaitGroup // reads behind the list, for tests to wait for
	saving                   sync.Mutex     // one write of a file at a time, the latest state last
	// life ends at Stop: the reads and fetches it started give up then.
	life context.Context
	end  context.CancelFunc

	shell
}

// capture is a first screen read from disk, as of the file's modification time.
type capture struct {
	mod  time.Time
	data string
}

// New makes a Service from o, the shell's own options included.
func New(o Options) *Service {
	dir := filepath.Dir(o.Cache)
	s := &Service{o: o, iconsPath: filepath.Join(dir, "explore-icons.json"), shotsDir: filepath.Join(dir, "explore-shots"), worksDir: filepath.Join(dir, "explore-works"),
		movedPath: filepath.Join(dir, movedFile), moved: map[string]string{},
		icons: map[string]*string{}, images: map[string]*string{}, captures: map[string]capture{}, inflight: map[string]chan struct{}{},
		shown: map[string]library.FeedEntry{}, unreached: map[string]bool{}, pageRead: map[string]bool{}, pickSites: map[string]siteInfo{}, featuredSites: map[string]siteInfo{}}
	s.life, s.end = context.WithCancel(context.Background())
	s.shell.init()
	if o.Shots != nil {
		o.Shots.hosted, o.Shots.life = s.hostedShot, s.life
	}
	if data, err := os.ReadFile(s.iconsPath); err == nil {
		var icons map[string]*string
		if json.Unmarshal(data, &icons) == nil && icons != nil {
			s.icons = icons
		}
	}
	if data, err := os.ReadFile(s.movedPath); err == nil {
		var moved map[string]string
		if json.Unmarshal(data, &moved) == nil && moved != nil {
			s.moved = moved
		}
	}
	// A seed shipped with the catalog makes the first visit instant; it is refreshed in the background like any stale
	// cache. What the cache keeps of a feed stands over the seed's when it is the later read (fresher): a feed the
	// catalog added since the cache was written still shows the seed's.
	s.stats = map[string]*stats{}
	for _, file := range []string{filepath.Join(o.Resources, "seed.json"), o.Cache} {
		data, err := os.ReadFile(file)
		var m map[string]*stats
		if err != nil || json.Unmarshal(data, &m) != nil {
			continue
		}
		for url, st := range m {
			if fresher(s.stats[url], st) {
				s.stats[url] = st
			}
		}
	}
	return s
}

// load is the catalog, read once. s.mu is held.
func (s *Service) load() ([]catalogEntry, error) {
	if s.catalog != nil {
		return s.catalog, nil
	}
	data, err := os.ReadFile(filepath.Join(s.o.Resources, "catalog.json"))
	if err != nil {
		return nil, err
	}
	var c []catalogEntry
	if err := json.Unmarshal(data, &c); err != nil {
		return nil, err
	}
	s.catalog = append([]catalogEntry{}, c...)
	return s.catalog, nil
}

func (s *Service) catalogEntries() ([]catalogEntry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.load()
}

func find(catalog []catalogEntry, id string) *catalogEntry {
	for i := range catalog {
		if catalog[i].ID == id {
			return &catalog[i]
		}
	}
	return nil
}

func dataURL(mime string, data []byte) string {
	return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data)
}

// icon is a catalog site's icon, shipped with the catalog. s.mu is held.
func (s *Service) icon(id string) *string {
	file := filepath.Join(s.o.Resources, "icons", id+".png")
	if v, ok := s.images[file]; ok {
		return v
	}
	var v *string
	if data, err := os.ReadFile(file); err == nil {
		d := dataURL("image/png", data)
		v = &d
	}
	s.images[file] = v
	return v
}

// captured is a site's captured first screen at one of the widths the page draws it, nil until it has been captured;
// a fresh capture replaces the one held in memory. s.mu is held.
func (s *Service) captured(site string, width int) *string {
	file := ShotFile(s.shotsDir, site, width)
	info, err := os.Stat(file)
	if err != nil {
		return nil
	}
	c, ok := s.captures[file]
	if !ok || !c.mod.Equal(info.ModTime()) {
		data, err := os.ReadFile(file)
		if err != nil {
			return nil
		}
		shown(file)
		c = capture{info.ModTime(), dataURL("image/jpeg", data)}
		s.captures[file] = c
	}
	return &c.data
}

// designSites is the design room's sites, whose first screens are captured before Explore is opened: the sites galleries
// featured (newest first, they fill the room's list), then the catalog's. Writers are shown by their posts' pictures,
// never by their sites. Reads only what is cached.
func (s *Service) designSites() []siteInfo {
	s.mu.Lock()
	defer s.mu.Unlock()
	catalog, err := s.load()
	if err != nil {
		return nil
	}
	var out []siteInfo
	for _, e := range s.featured(catalog) {
		out = append(out, siteInfo{HomeURL: e.HomeURL, Host: host(e.HomeURL)})
	}
	for _, e := range catalog {
		if e.Kind == "site" {
			out = append(out, siteInfo{HomeURL: e.HomeURL, Host: host(e.HomeURL)})
		}
	}
	return out
}

// designHosts are the design room's sites' hosts (designSites) from the cached stats alone: no first screen read, no
// icon looked for, as designSites's list of entries does.
func (s *Service) designHosts() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	catalog, err := s.load()
	if err != nil {
		return nil
	}
	var out []string
	for _, site := range s.featuredList(catalog) {
		out = append(out, site.host)
	}
	for _, e := range catalog {
		if e.Kind == "site" {
			out = append(out, host(e.HomeURL))
		}
	}
	return out
}

// IconFor is iconFor: the catalog icon for a site, so a source subscribed from Explore keeps its face in the sidebar.
func (s *Service) IconFor(homeURL string) *string {
	s.mu.Lock()
	defer s.mu.Unlock()
	catalog, err := s.load()
	if err != nil {
		return nil
	}
	for _, e := range catalog {
		if host(e.HomeURL) == host(homeURL) {
			return s.icon(e.ID)
		}
	}
	return nil
}

// NameFor is nameFor: the catalog's name for a feed (feed titles are often taglines, "NN/g latest articles and
// announcements"; the catalog names the site), or for a site it lists once; "" when it has none.
func (s *Service) NameFor(feedURL *string, homeURL string) string {
	catalog, err := s.catalogEntries()
	if err != nil {
		return ""
	}
	if feedURL != nil && *feedURL != "" {
		for _, e := range catalog {
			if e.feed() != "" && sameFeed(e.feed(), *feedURL) {
				return e.Name
			}
		}
	}
	var site []catalogEntry
	for _, e := range catalog {
		if host(e.HomeURL) == host(homeURL) {
			site = append(site, e)
		}
	}
	if len(site) == 1 {
		return site[0].Name
	}
	return ""
}

// CardFor is the work a design gallery's post stands as when its page gives none, as ReadTarget gives it to the reader,
// for a post read from the library: its title, the site it features and the first picture its feed body holds. nil for
// a source that is not one of the catalog's galleries.
func (s *Service) CardFor(src library.Source, a library.Article, body *library.FeedBody) *reading.Card {
	catalog, err := s.catalogEntries()
	if err != nil {
		return nil
	}
	if !slices.ContainsFunc(catalog, func(e catalogEntry) bool {
		return e.gallery() && (src.FeedURL != nil && e.feed() != "" && sameFeed(e.feed(), *src.FeedURL) || host(e.HomeURL) == host(src.HomeURL))
	}) {
		return nil
	}
	entry := library.FeedEntry{URL: a.URL, Title: a.Title, FeedBody: body}
	return &reading.Card{Name: a.Title, Site: featuredSite(entry, src.HomeURL), Picture: firstImage(entry)}
}

func sameFeed(a, b string) bool {
	x, err := feed.CanonicalFeedURL(a)
	if err != nil {
		return false
	}
	y, err := feed.CanonicalFeedURL(b)
	return err == nil && x == y
}

// movedFile keeps moved, beside the cache and in the snapshot.
const movedFile = "explore-moved.json"

// Subscribed tells Explore where a feed subscribed to at asked, an entry's FeedURL, is kept: the address the
// subscription's read of it ended at. List then stands the entry for that subscription, after a restart too.
func (s *Service) Subscribed(asked, at string) { s.ended(asked, at) }

// ended keeps where a read of a catalog feed asked for at asked ended, at, when that is another address (moved); an
// address it once moved to stays matched, as a subscription may still be kept there.
func (s *Service) ended(asked, at string) {
	catalog, _ := s.catalogEntries()
	s.mu.Lock()
	changed := at != "" && s.moved[asked] != at && !sameFeed(asked, at) && feedEntry(catalog, asked) != nil
	if changed {
		s.moved[asked] = at
	}
	s.mu.Unlock()
	if changed {
		s.save(s.movedPath, func() any { return s.moved })
	}
}

// changed tells Options.Changed, as the reads behind the page and the captures land (tell); after Stop it tells
// nobody, as what was under way was given up.
func (s *Service) changed() {
	if s.o.Changed != nil && s.life.Err() == nil {
		s.o.Changed()
	}
}

func (s *Service) subscribed() []library.Source {
	var out []library.Source
	if s.o.Sources != nil {
		for _, src := range s.o.Sources() {
			if src.Subscribed {
				out = append(out, src)
			}
		}
	}
	return out
}

// batch is a refresh's feeds: those it reads, and those another read has in flight already.
type batch struct {
	queue  []string
	others []chan struct{}
}

// claim counts urls as in flight from now on, queued or being read, so a later request for one (and settled) waits for
// this read. s.mu is held.
func (s *Service) claim(urls []string) batch {
	var b batch
	mine := map[string]bool{}
	for _, url := range urls {
		if _, busy := s.inflight[url]; !busy && !mine[url] {
			mine[url] = true
			b.queue = append(b.queue, url)
		}
	}
	for _, url := range b.queue {
		s.inflight[url] = make(chan struct{})
	}
	for _, url := range urls {
		if ch, ok := s.inflight[url]; ok && !mine[url] {
			b.others = append(b.others, ch)
		}
	}
	return b
}

// refresh reads feeds six at a time. A failed read keeps the last good stats, records why, and is read again after
// retry; feeds another refresh is reading are waited for.
func (s *Service) refresh(urls []string) {
	s.mu.Lock()
	b := s.claim(urls)
	s.mu.Unlock()
	s.readAll(b, false)
}

// readAll reads b's feeds; ahead, as behind the list, what a feed adds waits for its pictures (fetchAhead).
func (s *Service) readAll(b batch, ahead bool) {
	next := make(chan string, len(b.queue))
	for _, url := range b.queue {
		next <- url
	}
	close(next)
	var wg sync.WaitGroup
	for range min(6, len(b.queue)) {
		wg.Go(func() {
			for url := range next {
				s.read(url, ahead)
			}
		})
	}
	wg.Wait()
	for _, ch := range b.others {
		<-ch
	}
	s.save(s.o.Cache, func() any { return s.stats })
}

func (s *Service) read(url string, ahead bool) {
	feed, err := s.o.FetchFeed(s.life, url)
	if err == nil {
		s.ended(url, feed.FeedURL)
		if ahead {
			s.fetchAhead(url, feed)
		}
		s.remember(url, feed)
		if ahead {
			// What a feed adds shows once its pictures are in, not after the slowest feed's.
			s.tell()
		}
	}
	s.mu.Lock()
	// A read Stop gave up says nothing of the feed: its stats stay as they were.
	if err != nil && s.life.Err() == nil {
		next := stats{Posts: []Post{}, Works: []work{}}
		if prev := s.stats[url]; prev != nil {
			next = *prev
		}
		next.At, next.Error, next.V = float64(nowMS()-fresh+retry), err.Error(), version
		s.stats[url] = &next
	}
	ch := s.inflight[url]
	delete(s.inflight, url)
	s.mu.Unlock()
	close(ch)
}

// remember keeps what a feed now says as its stats, and the entries behind the posts it lists.
func (s *Service) remember(url string, feed library.ParsedFeed) {
	var up *Upstream
	for i := range s.o.Upstreams {
		if s.o.Upstreams[i].FeedURL == url {
			up = &s.o.Upstreams[i]
			break
		}
	}
	if up != nil {
		picks := up.Picks(feed)
		picks = picks[:min(picksKept, len(picks))]
		made, thin := make([]*pickRecord, len(picks)), make([]bool, len(picks))
		for i, p := range picks {
			made[i] = &pickRecord{URL: p.URL, Title: p.Title, Author: p.Author, HomeURL: p.HomeURL, PublishedAt: p.PublishedAt, Excerpt: excerpt(p.Entry), Pictures: postPictures(p.Entry)}
			thin[i] = web.JSLen(plain(bodyOf(p.Entry))) < thinText
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		// A post already looked up on its page keeps what was found, so reading the upstream again does not hide it
		// until it is looked up anew. One whose page gave no article is looked up again with this read of the upstream
		// (at most every fresh): the page may only have failed for a moment.
		before := map[string]*pickRecord{}
		if prev := s.stats[url]; prev != nil && prev.V == version {
			for _, p := range prev.Picks {
				before[p.URL] = p
			}
		}
		for i, p := range made {
			was := before[p.URL]
			if p.Excerpt == "" && thin[i] && was != nil {
				p.Excerpt = was.Excerpt
			}
			p.Thin = thin[i] && (was == nil || was.Thin)
		}
		s.stats[url] = &stats{At: float64(nowMS()), Posts: []Post{}, V: version, Picks: made}
		for _, p := range picks {
			s.shown[p.URL] = p.Entry
		}
		return
	}
	catalog, _ := s.catalogEntries()
	gallery := false
	for _, e := range catalog {
		if e.feed() == url || slices.Contains(e.shelfFeeds(), url) {
			gallery = e.gallery()
			break
		}
	}
	st := feedStats(feed, nowMS(), gallery)
	st.At, st.V = float64(nowMS()), version
	s.mu.Lock()
	defer s.mu.Unlock()
	// An opening read off a post's page stays while the feed still gives none.
	if prev := s.stats[url]; prev != nil {
		for i, p := range st.Posts {
			if j := slices.IndexFunc(prev.Posts, func(q Post) bool { return q.URL == p.URL && q.Opened }); j >= 0 && p.Excerpt == "" {
				st.Posts[i].Excerpt, st.Posts[i].Opened = prev.Posts[j].Excerpt, true
			}
		}
	}
	s.stats[url] = &st
	for _, p := range st.Posts {
		s.keepShown(feed, p.URL)
	}
	for _, w := range st.Works {
		s.keepShown(feed, w.URL)
	}
}

// unknownEntry keeps the entry behind a post a preview read its feed again for, unless one is known: the preview takes
// the post's body from it and leaves the stats to the refreshes, as a slow preview's read may be older than theirs.
// s.mu is held.
func (s *Service) unknownEntry(url string, entry library.FeedEntry) {
	if _, ok := s.shown[url]; !ok {
		s.shown[url] = entry
	}
}

func (s *Service) keepShown(feed library.ParsedFeed, url string) {
	for _, a := range feed.Articles {
		if a.URL == url {
			s.shown[url] = a
			return
		}
	}
}

// fetchAhead fetches, before a feed's new read is shown, the pictures of what it adds: a gallery's new works and the
// first screens of the sites it newly features, a writer's new latest post's picture, an upstream's new posts'
// pictures. What is new thus comes onto the page with its picture; a feed with nothing shown yet (the page's first
// fill) waits for none. It waits at most aheadWait; what is not in by then comes as it is.
func (s *Service) fetchAhead(url string, feed library.ParsedFeed) {
	s.ahead(url, s.peek(url, feed))
}

// peek is what remember will keep of a feed's read, as far as ahead looks: an upstream's picks and their pictures, a
// feed's stats.
func (s *Service) peek(url string, feed library.ParsedFeed) *stats {
	if i := slices.IndexFunc(s.o.Upstreams, func(up Upstream) bool { return up.FeedURL == url }); i >= 0 {
		picks := s.o.Upstreams[i].Picks(feed)
		out := &stats{}
		for _, p := range picks[:min(picksKept, len(picks))] {
			out.Picks = append(out.Picks, &pickRecord{URL: p.URL, Pictures: postPictures(p.Entry)})
		}
		return out
	}
	catalog, _ := s.catalogEntries()
	entry := feedEntry(catalog, url)
	st := feedStats(feed, nowMS(), entry != nil && entry.gallery())
	return &st
}

// feedEntry is the catalog entry a feed belongs to, as its own feed or a shelf's; nil for none.
func feedEntry(catalog []catalogEntry, url string) *catalogEntry {
	for i, e := range catalog {
		if e.feed() == url || slices.Contains(e.shelfFeeds(), url) {
			return &catalog[i]
		}
	}
	return nil
}

// ahead fetches the pictures of what read adds to the stats on the page for url, as fetchAhead tells: read is a
// feed's read, or what a pull of the snapshot brought for it.
func (s *Service) ahead(url string, read *stats) {
	s.mu.Lock()
	prev := s.stats[url]
	catalog, _ := s.load()
	s.mu.Unlock()
	if prev == nil {
		return
	}
	was := map[string]bool{}
	for _, p := range prev.Posts {
		was[p.URL] = true
	}
	for _, w := range prev.Works {
		was[w.URL] = true
	}
	for _, p := range prev.Picks {
		was[p.URL] = true
	}
	for _, site := range prev.Sites {
		was[site.URL] = true
	}
	var jobs []func(ctx context.Context)
	// A writer stands on the first of a post's pictures wide enough for a card, as Shot takes it.
	standOn := func(pictures []string) {
		if len(pictures) > 0 {
			jobs = append(jobs, func(ctx context.Context) {
				for _, src := range pictures {
					if s.picture(ctx, src, 600) != "" || ctx.Err() != nil {
						return
					}
				}
			})
		}
	}
	if slices.ContainsFunc(s.o.Upstreams, func(up Upstream) bool { return up.FeedURL == url }) {
		for _, p := range read.Picks {
			if !was[p.URL] {
				standOn(p.Pictures)
			}
		}
	} else {
		entry := feedEntry(catalog, url)
		for _, w := range read.Works {
			if !was[w.URL] && w.Image != "" {
				jobs = append(jobs, func(ctx context.Context) { s.picture(ctx, w.Image, 0) })
			}
		}
		if entry != nil && entry.Kind == "blog" && len(read.Posts) > 0 && !was[read.Posts[0].URL] {
			standOn(read.Pictures[read.Posts[0].URL])
		}
		for _, site := range read.Sites {
			if name := host(site.URL); s.o.Shots != nil && name != "" && !was[site.URL] && s.o.Shots.Stale(name) {
				jobs = append(jobs, func(ctx context.Context) { s.o.Shots.Capture(name, []string{site.URL}, false)(ctx) })
			}
		}
	}
	if len(jobs) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(s.life, aheadWait)
	defer cancel()
	next := make(chan func(context.Context), len(jobs))
	for _, j := range jobs {
		next <- j
	}
	close(next)
	var wg sync.WaitGroup
	for range min(4, len(jobs)) {
		wg.Go(func() {
			for j := range next {
				if ctx.Err() == nil {
					j(ctx)
				}
			}
		})
	}
	wg.Wait()
}

// ReadTarget is readTarget: what the reader needs to preview one of an entry's latest posts. After a restart the posts
// are known from the cache but not their feed's copy; the feed is read again for it, and when that read fails the
// post's page is still read on its own.
func (s *Service) ReadTarget(ctx context.Context, entryID, postURL string) (reading.Target, error) {
	if strings.HasPrefix(entryID, "pick:") {
		s.mu.Lock()
		var from *Upstream
		var found pickRecord
		for i := range s.o.Upstreams {
			if st := s.stats[s.o.Upstreams[i].FeedURL]; st != nil {
				if j := slices.IndexFunc(st.Picks, func(p *pickRecord) bool { return p.URL == postURL }); j >= 0 {
					from, found = &s.o.Upstreams[i], *st.Picks[j]
					break
				}
			}
		}
		_, isShown := s.shown[postURL]
		s.mu.Unlock()
		if from == nil {
			return reading.Target{}, errNotListed()
		}
		if !isShown {
			if f, err := s.o.FetchFeed(ctx, from.FeedURL); err == nil {
				picks := from.Picks(f)
				s.mu.Lock()
				for _, p := range picks {
					s.unknownEntry(p.URL, p.Entry)
				}
				s.mu.Unlock()
			}
		}
		s.mu.Lock()
		entry := s.shown[postURL]
		s.mu.Unlock()
		return reading.Target{ID: "explore:" + postURL, URL: postURL, Aliases: []string{}, HomeURL: found.HomeURL, FeedBody: entry.FeedBody, TrustedArticle: true}, nil
	}
	s.mu.Lock()
	catalog, err := s.load()
	if err != nil {
		s.mu.Unlock()
		return reading.Target{}, err
	}
	entry := find(catalog, entryID)
	var st *stats
	var shelf *shelved // a gallery's work, from its own feed or a section's
	feedURL := ""
	if entry != nil && entry.feed() != "" {
		st, feedURL = s.stats[entry.feed()], entry.feed()
	}
	listed := st != nil && slices.ContainsFunc(st.Posts, func(p Post) bool { return p.URL == postURL })
	if entry != nil && entry.gallery() {
		for _, w := range s.works(*entry) {
			if w.URL == postURL {
				listed, feedURL, shelf = true, w.feed, &w
				break
			}
		}
	}
	_, isShown := s.shown[postURL]
	s.mu.Unlock()
	if !listed {
		return reading.Target{}, errNotListed()
	}
	if !isShown {
		if f, err := s.o.FetchFeed(ctx, feedURL); err == nil {
			s.mu.Lock()
			for _, a := range f.Articles {
				s.unknownEntry(a.URL, a)
			}
			s.mu.Unlock()
		}
	}
	s.mu.Lock()
	post, hasPost := s.shown[postURL]
	s.mu.Unlock()
	t := reading.Target{ID: "explore:" + postURL, URL: postURL, Aliases: post.Aliases, HomeURL: entry.HomeURL, FeedBody: post.FeedBody, TrustedArticle: true}
	if t.Aliases == nil {
		t.Aliases = []string{}
	}
	// A gallery's work carries what its feed knows, for the reader to stand it as a work page when the gallery's own
	// page gives none. Its work is looked up in the stats as they were before the feed was read again.
	if entry.gallery() {
		var w *work
		if shelf != nil {
			w = &shelf.work
		}
		card := reading.Card{}
		if hasPost && post.Title != "" {
			card.Name = post.Title
		} else if w != nil {
			card.Name = w.Title
		}
		if hasPost {
			card.Site = featuredSite(post, entry.HomeURL)
		}
		if w != nil {
			card.Picture = &w.Image
		} else if hasPost {
			card.Picture = firstImage(post)
		}
		t.Work = &card
	}
	return t, nil
}

// links are the addresses Explore shows, which the app may open in the browser.
func (s *Service) links() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	catalog, err := s.load()
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range catalog {
		out = append(out, e.HomeURL)
	}
	for _, st := range s.stats {
		for _, p := range st.Posts {
			out = append(out, p.URL)
		}
		for _, w := range st.Works {
			out = append(out, w.URL)
		}
		for _, p := range st.Picks {
			out = append(out, p.URL, p.HomeURL)
		}
		for _, site := range st.Sites {
			out = append(out, site.URL)
		}
	}
	return out
}

// workImages are where the pictures of one of a gallery's works live, the one it stands on first, as its lists now
// show them (works); the shell fetches and keeps each.
func (s *Service) workImages(entryID string, index int) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	catalog, err := s.load()
	if err != nil {
		return nil, err
	}
	if e := find(catalog, entryID); e != nil && e.gallery() {
		if ws := s.works(*e); index >= 0 && index < len(ws) && ws[index].Image != "" {
			return append([]string{ws[index].Image}, ws[index].others...), nil
		}
	}
	return nil, nil
}

// alternates are the other pictures of the gallery's work that stands on src first, as its lists now show them
// (works): those of the first such work that has any.
func (s *Service) alternates(src string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	catalog, err := s.load()
	if err != nil {
		return nil
	}
	for _, e := range catalog {
		if !e.gallery() {
			continue
		}
		for _, w := range s.works(e) {
			if w.Image == src && len(w.others) > 0 {
				return w.others
			}
		}
	}
	return nil
}

// workAlternates are the pictures of gallery entryID's work at url other than src, as its lists now show them (works):
// the one it stands on first, when that is no longer src, then the others; never another work's.
func (s *Service) workAlternates(entryID, url, src string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	catalog, err := s.load()
	if err != nil {
		return nil
	}
	if e := find(catalog, entryID); e != nil && e.gallery() {
		for _, w := range s.works(*e) {
			if w.URL == url {
				return slices.DeleteFunc(append([]string{w.Image}, w.others...), func(p string) bool { return p == "" || p == src })
			}
		}
	}
	return nil
}

// site is what stands behind an entry; nil for none. A writer stands on the pictures of their post at post, as the page
// lists them ("" their latest): a feed read since may list a newer post first, whose pictures are not that one's.
func (s *Service) site(entryID, post string) (*siteInfo, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if p, ok := s.pickSites[entryID]; ok {
		if post != "" {
			p.Pictures = s.pickPictures(post)
		}
		return &p, nil
	}
	if f, ok := s.featuredSites[entryID]; ok {
		return &siteInfo{HomeURL: f.HomeURL, Host: f.Host, Pictures: []string{}}, nil
	}
	catalog, err := s.load()
	if err != nil {
		return nil, err
	}
	e := find(catalog, entryID)
	if e == nil {
		return nil, nil
	}
	out := &siteInfo{HomeURL: e.HomeURL, Host: host(e.HomeURL), Writer: e.Kind == "blog", Pictures: []string{}}
	if st := s.stats[e.feed()]; e.feed() != "" && st != nil && len(st.Posts) > 0 {
		if post == "" {
			post = st.Posts[0].URL
		}
		if pics := st.Pictures[post]; post != "" && len(pics) > 0 {
			out.Pictures = pics
		}
	}
	return out, nil
}

// pickPictures is the pictures of a post an upstream recommends, by its address; none for one no upstream lists now.
// s.mu is held.
func (s *Service) pickPictures(post string) []string {
	for _, up := range s.o.Upstreams {
		if st := s.stats[up.FeedURL]; st != nil {
			for _, p := range st.Picks {
				if p.URL == post && len(p.Pictures) > 0 {
					return p.Pictures
				}
			}
		}
	}
	return []string{}
}

// settled waits for a background read of the feeds behind an entry (its own, or the upstreams' for a recommended
// writer), so a first look sees what they now say.
func (s *Service) settled(entryID string) {
	s.mu.Lock()
	catalog, err := s.load()
	if err != nil {
		s.mu.Unlock()
		return
	}
	entry := find(catalog, entryID)
	var feeds []string
	if entry == nil {
		for _, up := range s.o.Upstreams {
			feeds = append(feeds, up.FeedURL)
		}
	} else if entry.feed() != "" {
		feeds = []string{entry.feed()}
	}
	var waits []chan struct{}
	for _, url := range feeds {
		if ch, ok := s.inflight[url]; ok {
			waits = append(waits, ch)
		}
	}
	s.mu.Unlock()
	for _, ch := range waits {
		<-ch
	}
	// Recommended writers are drawn from the upstreams' latest read.
	if entry == nil {
		sources := s.subscribed()
		s.mu.Lock()
		s.picked(catalog, sources)
		s.mu.Unlock()
	}
}

// lookForOpenings reads, four at a time, the pages of recommended posts whose feed gives less than an article, for the
// article; a page that cannot be read marks its post unreadable, not shown until the upstream's next read looks it up
// again (remember). A post is shown only once it is known to read, so nothing reaches the page that opens to a teaser.
// s.mu is held.
func (s *Service) lookForOpenings() {
	if s.readingPages || s.o.ReadPage == nil {
		return
	}
	var waiting []*pickRecord
	for _, up := range s.o.Upstreams {
		if st := s.stats[up.FeedURL]; st != nil {
			for _, p := range st.Picks {
				if p.Thin && !p.Unreadable {
					waiting = append(waiting, p)
				}
			}
		}
	}
	if len(waiting) == 0 {
		return
	}
	s.readingPages = true
	s.bg.Go(func() {
		next := make(chan *pickRecord, len(waiting))
		for _, p := range waiting {
			next <- p
		}
		close(next)
		var wg sync.WaitGroup
		for range min(4, len(waiting)) {
			wg.Go(func() {
				for p := range next {
					// A record's address, home and title never change; its excerpt and marks do, under s.mu.
					html := s.o.ReadPage(s.life, p.URL, p.HomeURL)
					opening := ""
					if html != "" {
						opening = excerpt(library.FeedEntry{Title: p.Title, URL: p.URL, FeedBody: &library.FeedBody{HTML: html}})
					}
					s.mu.Lock()
					if opening != "" {
						if p.Excerpt == "" {
							p.Excerpt = opening
						}
						p.Thin = false
					} else if s.life.Err() == nil { // a read Stop gave up says nothing of the page
						p.Unreadable = true
					}
					s.mu.Unlock()
				}
			})
		}
		wg.Wait()
		s.save(s.o.Cache, func() any { return s.stats })
		s.mu.Lock()
		s.readingPages = false
		s.mu.Unlock()
		s.changed()
	})
}

// lookForWriterOpenings reads, one at a time and once a session, the page of each catalog writer's latest post whose
// feed gives no opening, for the opening its card shows (Post.Opened). It waits for the feeds being read to land, so
// the post is the latest. s.mu is held.
func (s *Service) lookForWriterOpenings(catalog []catalogEntry) {
	if s.readingWriters || s.o.ReadPage == nil || len(s.inflight) > 0 {
		return
	}
	type page struct{ feed, url, home, title string }
	var waiting []page
	for _, e := range catalog {
		st := s.stats[e.feed()]
		if e.Kind != "blog" || st == nil || len(st.Posts) == 0 || st.Posts[0].Excerpt != "" || s.pageRead[st.Posts[0].URL] {
			continue
		}
		s.pageRead[st.Posts[0].URL] = true
		waiting = append(waiting, page{e.feed(), st.Posts[0].URL, e.HomeURL, st.Posts[0].Title})
	}
	if len(waiting) == 0 {
		return
	}
	s.readingWriters = true
	s.bg.Go(func() {
		for _, p := range waiting {
			opening := ""
			if html := s.o.ReadPage(s.life, p.url, p.home); html != "" {
				opening = excerpt(library.FeedEntry{Title: p.title, URL: p.url, FeedBody: &library.FeedBody{HTML: html}})
			}
			s.mu.Lock()
			// The feed may have been read again meanwhile; the post is found by its address.
			if st := s.stats[p.feed]; st != nil && opening != "" {
				if i := slices.IndexFunc(st.Posts, func(q Post) bool { return q.URL == p.url }); i >= 0 && st.Posts[i].Excerpt == "" {
					st.Posts[i].Excerpt, st.Posts[i].Opened = opening, true
				}
			}
			s.mu.Unlock()
		}
		s.save(s.o.Cache, func() any { return s.stats })
		s.mu.Lock()
		s.readingWriters = false
		s.mu.Unlock()
		s.changed()
	})
}

// lookForIcons finds, four at a time, the icons of recommended writers' and featured sites not looked for yet, then
// tells an open Explore page to read the list again. homes are sites and their home pages. s.mu is held.
func (s *Service) lookForIcons(homes [][2]string) {
	if s.lookingForIcons || s.o.FindIcon == nil || len(homes) == 0 {
		return
	}
	s.lookingForIcons = true
	s.bg.Go(func() {
		next := make(chan [2]string, len(homes))
		for _, h := range homes {
			next <- h
		}
		close(next)
		var wg sync.WaitGroup
		for range min(4, len(homes)) {
			wg.Go(func() {
				// ponytail: a site that answered with no readable icon is remembered as nil and never asked again;
				// clear explore-icons.json to retry.
				for h := range next {
					icon, err := s.o.FindIcon(s.life, h[1])
					s.mu.Lock()
					if err != nil {
						s.unreached[h[0]] = true
					} else {
						s.icons[h[0]] = icon
					}
					s.mu.Unlock()
				}
			})
		}
		wg.Wait()
		s.save(s.iconsPath, func() any { return s.icons })
		s.mu.Lock()
		s.lookingForIcons = false
		s.mu.Unlock()
		s.changed()
	})
}

// save writes what value gives, taken under s.mu, to file; the cache only saves time, so a failure is let go.
func (s *Service) save(file string, value func() any) {
	s.saving.Lock()
	defer s.saving.Unlock()
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	s.mu.Lock()
	err := enc.Encode(value())
	s.mu.Unlock()
	if err == nil {
		_ = writeFile(file, bytes.TrimSuffix(buf.Bytes(), []byte("\n")))
	}
}

// writeFile writes data to file whole: a reader sees the old file or the new one.
func writeFile(file string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(file), "."+filepath.Base(file)+".*")
	if err != nil {
		return err
	}
	_, err = tmp.Write(data)
	if err = errors.Join(err, tmp.Chmod(0o644), tmp.Close()); err == nil {
		err = os.Rename(tmp.Name(), file)
	}
	if err != nil {
		os.Remove(tmp.Name())
	}
	return err
}

// shot is a large capture of a design site's home page, for Explore's stage; the list itself only carries the small one.
func (s *Service) shot(entryID string) string {
	site, err := s.site(entryID, "")
	if err != nil || site == nil || site.Writer {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if data := s.captured(site.Host, 1280); data != nil {
		return *data
	}
	return ""
}

// List is loadExplore (list()): the catalog's entries, then the writers the upstreams recommend, then the websites the
// design galleries feature. Feeds never read yet are read first; the others are shown at once and read again behind
// the list when stale, or on the first visit after launch, and Changed is told once they have been. With a snapshot
// (Options.Snapshot) the feeds are first pulled from it, at most every pullEvery, and only what it does not hold
// fresh is read from the sites.
func (s *Service) List(ctx context.Context) ([]Entry, error) {
	s.mu.Lock()
	catalog, err := s.load()
	if err != nil {
		s.mu.Unlock()
		return nil, err
	}
	pulling := s.pullDue()
	missing := s.missing(catalog)
	// The feeds to read behind the list are counted now, before the missing ones are read; with a pull under way, once
	// it is in.
	var behind []string
	if pulling == nil {
		behind = s.behind(catalog)
	}
	s.mu.Unlock()
	if len(missing) > 0 && pulling != nil {
		select {
		case <-pulling:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		s.mu.Lock()
		missing = s.missing(catalog)
		s.mu.Unlock()
	}
	if len(missing) > 0 {
		done := make(chan struct{})
		go func() { s.refresh(missing); close(done) }()
		select {
		case <-done:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	sources := s.subscribed()
	s.mu.Lock()
	// Stale feeds are read again behind the list, upstreams first: their writers lead the writing room. They are in
	// flight from here on, and land once the list is made from what was known before.
	var claimed *batch
	if len(behind) > 0 {
		b := s.claim(behind)
		claimed = &b
	}
	// The subscriptions that are a catalog feed, an entry's own or one of its sections', at the catalog's address or
	// the one its reads ended at (moved): none stands for another entry by their shared site (entry).
	canon := func(u string) string {
		c, err := feed.CanonicalFeedURL(u)
		if err != nil {
			return ""
		}
		return c
	}
	feeds := map[string]bool{}
	for _, e := range catalog {
		for _, f := range append([]string{e.feed()}, e.shelfFeeds()...) {
			for _, at := range []string{f, s.moved[f]} {
				if c := canon(at); c != "" {
					feeds[c] = true
				}
			}
		}
	}
	listed := map[string]bool{} // by source ID
	for _, src := range sources {
		if src.FeedURL != nil && *src.FeedURL != "" && feeds[canon(*src.FeedURL)] {
			listed[src.ID] = true
		}
	}
	out := make([]Entry, 0, len(catalog))
	for _, e := range catalog {
		if e.Kind != "site" || e.gallery() || !s.failedShot(host(e.HomeURL)) {
			out = append(out, s.entry(e, catalog, sources, listed))
		}
	}
	out = append(out, s.picked(catalog, sources)...)
	for _, f := range s.featured(catalog) {
		if !s.failedShot(f.Host) {
			out = append(out, f)
		}
	}
	s.mu.Unlock()
	if claimed != nil || pulling != nil {
		s.bg.Go(func() {
			if pulling != nil {
				<-pulling
				s.mu.Lock()
				b := s.claim(s.behind(catalog))
				s.mu.Unlock()
				claimed = &b
			}
			s.readAll(*claimed, true)
			s.changed()
		})
	}
	return out, nil
}

// missing are the feeds never read yet, which the page waits for. s.mu is held.
func (s *Service) missing(catalog []catalogEntry) []string {
	var out []string
	for _, e := range catalog {
		// Stats saved before works were kept are read again at once for the galleries, whose page is built from them.
		if url := e.feed(); url != "" {
			if st := s.stats[url]; st == nil || e.gallery() && st.Works == nil {
				out = append(out, url)
			}
		}
	}
	return out
}

// behind are the feeds to read again behind the list, upstreams first (their writers lead the writing room): the
// stale ones, and on the first visit after launch all those read before (warmed). s.mu is held.
func (s *Service) behind(catalog []catalogEntry) []string {
	t := float64(nowMS())
	var stale, upstream []string
	for _, e := range catalog {
		for _, f := range e.shelfFeeds() {
			if st := s.stats[f]; st == nil || !s.warmed || t-st.At > fresh || st.V != version {
				stale = append(stale, f)
			}
		}
		if url := e.feed(); url != "" {
			if st := s.stats[url]; st != nil && (!s.warmed || t-st.At > fresh || st.V != version) {
				stale = append(stale, url)
			}
		}
	}
	s.warmed = true
	// Upstreams never hold the page, and are read at most every fresh: they are large and some refuse frequent readers.
	for _, up := range s.o.Upstreams {
		if st := s.stats[up.FeedURL]; st == nil || t-st.At > fresh || st.V != version {
			upstream = append(upstream, up.FeedURL)
		}
	}
	return append(upstream, stale...)
}

// failedShot tells a design site whose first screen could not be taken: it stays off the walls until a capture lands
// (Shots.Failed). Galleries and writers stand on pictures of their own.
func (s *Service) failedShot(site string) bool {
	return s.o.Shots != nil && s.o.Shots.Failed(site)
}

// entry is a catalog site as List shows it, subscribed by its feed, at the catalog's address or the one its reads ended
// at (moved); one without a feed by its site, through a subscription that is no catalog feed (listed, by source ID:
// another entry's, or a section's) and is its own on a site several entries share (ownSite). s.mu is held.
func (s *Service) entry(e catalogEntry, catalog []catalogEntry, sources []library.Source, listed map[string]bool) Entry {
	out := Entry{ID: e.ID, Name: e.Name, Kind: e.Kind, Section: e.Section, Intro: e.Intro, HomeURL: e.HomeURL, Host: e.Host, FeedURL: e.FeedURL,
		Icon: s.icon(e.ID), Posts: []Post{}, Works: []Post{}}
	if e.Kind == "site" {
		out.Thumb = s.captured(host(e.HomeURL), 400)
	}
	if st := s.stats[e.feed()]; e.feed() != "" && st != nil {
		if st.Posts != nil {
			out.Posts = slices.Clone(st.Posts)
		}
		out.Last90, out.Recent30 = st.Last90, st.Recent30
		if st.Error != "" {
			msg := st.Error
			out.FetchError = &msg
		}
	}
	if e.gallery() {
		out.Shelves = e.Kinds
		for _, w := range s.works(e) {
			out.Works = append(out.Works, Post{Title: w.Title, URL: w.URL, PublishedAt: w.PublishedAt, Kinds: w.kinds, Image: w.Image})
		}
	}
	var match *library.Source
	for i, src := range sources {
		if f := e.feed(); f != "" && src.FeedURL != nil && *src.FeedURL != "" &&
			(sameFeed(*src.FeedURL, f) || s.moved[f] != "" && sameFeed(*src.FeedURL, s.moved[f])) {
			match = &sources[i]
			break
		}
	}
	// By its site: an entry without a feed; one with a feed only as its site's one entry, where a subscription by
	// another of the site's feeds (Atom for the RSS listed) is its own; where entries share a host, feeds tell them apart.
	for i, src := range sources {
		if match == nil && (e.feed() == "" || alone(catalog, e)) && !listed[src.ID] && ownSite(catalog, e, src.HomeURL) {
			match = &sources[i]
		}
	}
	if match != nil && match.ID != "" {
		id := match.ID
		out.SubscribedSourceID = &id
	}
	return out
}

// ownSite tells whether a subscription whose site is at home is entry e's by its site: on e's host, and, where several
// catalog entries share that host, under e's address more nearly than under any other's (writers told apart by path).
func ownSite(catalog []catalogEntry, e catalogEntry, home string) bool {
	h, p := host(home), sitePath(home)
	if h == "" || h != host(e.HomeURL) {
		return false
	}
	owner, longest, there := "", -1, 0
	for _, c := range catalog {
		if host(c.HomeURL) != h {
			continue
		}
		there++
		if q := sitePath(c.HomeURL); (p == q || strings.HasPrefix(p, q+"/")) && len(q) > longest {
			owner, longest = c.ID, len(q)
		}
	}
	return there == 1 || owner == e.ID
}

// alone tells whether e is its site's one feed: the only catalog entry on its host, without sections that have feeds
// of their own.
func alone(catalog []catalogEntry, e catalogEntry) bool {
	for _, k := range e.Kinds {
		if k.Feed != "" {
			return false
		}
	}
	h, n := host(e.HomeURL), 0
	for _, c := range catalog {
		if host(c.HomeURL) == h {
			n++
		}
	}
	return n == 1
}

// sitePath is an address's path without its trailing slash, "" for a site's root.
func sitePath(value string) string {
	u, err := web.ParseURL(value, nil)
	if err != nil {
		return ""
	}
	return strings.TrimRight(u.Pathname(), "/")
}

// published is a time a post sorts by: Date.parse(value) || 0.
func published(at *string) float64 {
	if t := parse(at); t == t {
		return t
	}
	return 0
}

// picked is the writers the upstreams recommend, one entry per site (per author on shared platforms); writers in the
// catalog keep only their own feed. Their icons and the pages of posts whose feed gives a teaser are looked for behind
// it. s.mu is held.
func (s *Service) picked(catalog []catalogEntry, sources []library.Source) []Entry {
	writers, pictures, unknown := s.writers(catalog, sources)
	s.pickSites = map[string]siteInfo{}
	for _, w := range writers {
		found := pictures[w.Posts[0].URL]
		if found == nil {
			found = []string{}
		}
		s.pickSites[w.ID] = siteInfo{HomeURL: w.HomeURL, Host: w.Host, Writer: true, Pictures: found}
	}
	s.lookForIcons(unknown)
	s.lookForOpenings()
	s.lookForWriterOpenings(catalog)
	return writers
}

// writers is picked's entries, the pictures of their posts by address, and the sites whose icons have not been looked
// for. s.mu is held.
func (s *Service) writers(catalog []catalogEntry, sources []library.Source) ([]Entry, map[string][]string, [][2]string) {
	known := map[string]bool{}
	for _, e := range catalog {
		known[host(e.HomeURL)] = true
	}
	at, unknownAt := map[string]int{}, map[string]int{}
	type place struct{ writer, post int }
	listed := map[string]place{} // where a post stands, by its address
	var writers []Entry
	var unknown [][2]string
	pictures := map[string][]string{}
	for _, up := range s.o.Upstreams {
		st := s.stats[up.FeedURL]
		if st == nil {
			continue
		}
		for rank, p := range st.Picks {
			site := host(p.HomeURL)
			post, _, _ := strings.Cut(p.URL, "?")
			post, _, _ = strings.Cut(post, "#")
			post = strings.TrimRight(post, "/")
			if site == "" || known[site] {
				continue
			}
			// A post listed already, by an earlier upstream, stays listed once as it came first; this upstream's place for
			// it is kept too (Ranks; its first, where it lists the post twice), and the post stands at its best place.
			if was, ok := listed[post]; ok {
				w := &writers[was.writer]
				q := &w.Posts[was.post]
				if !slices.ContainsFunc(w.Ranks, func(r Ranked) bool { return r.URL == q.URL && r.From == up.Name }) {
					w.Ranks = append(w.Ranks, Ranked{URL: q.URL, From: up.Name, Rank: rank})
					if rank < q.Rank {
						q.From, q.Rank = up.Name, rank
					}
				}
				continue
			}
			// A post with no opening yet waits for its page to be read; one whose page cannot be read is left out.
			if p.Excerpt == "" || p.Thin {
				continue
			}
			onPlatform, key := platforms[site], site
			if onPlatform {
				key = site + ":" + p.Author
			}
			i, ok := at[key]
			if !ok {
				name := up.Name
				w := Entry{ID: "pick:" + key, Name: p.Author, Kind: "blog", Section: up.Name, Intro: locales.ExploreFeaturedOn(up.Name), HomeURL: p.HomeURL, Host: site,
					Icon: s.icons[site], Posts: []Post{}, Upstream: &name, Works: []Post{}}
				if !onPlatform {
					// Subscribing reads the writer's home page and finds the feed it declares.
					home := p.HomeURL
					w.FeedURL = &home
					if j := slices.IndexFunc(sources, func(src library.Source) bool { return host(src.HomeURL) == site }); j >= 0 && sources[j].ID != "" {
						id := sources[j].ID
						w.SubscribedSourceID = &id
					}
				}
				i, at[key] = len(writers), len(writers)
				writers = append(writers, w)
			}
			listed[post] = place{i, len(writers[i].Posts)}
			writers[i].Posts = append(writers[i].Posts, Post{Title: p.Title, URL: p.URL, PublishedAt: p.PublishedAt, Excerpt: p.Excerpt, From: up.Name, Rank: rank})
			writers[i].Ranks = append(writers[i].Ranks, Ranked{URL: p.URL, From: up.Name, Rank: rank})
			if len(p.Pictures) > 0 {
				pictures[p.URL] = p.Pictures
			}
			if _, looked := s.icons[site]; !looked && !s.unreached[site] {
				if j, ok := unknownAt[site]; ok {
					unknown[j][1] = p.HomeURL
				} else {
					unknownAt[site] = len(unknown)
					unknown = append(unknown, [2]string{site, p.HomeURL})
				}
			}
		}
	}
	for _, w := range writers {
		sort.SliceStable(w.Posts, func(i, j int) bool { return published(w.Posts[i].PublishedAt) > published(w.Posts[j].PublishedAt) })
	}
	return writers, pictures, unknown
}

// featured is the websites the design galleries featured, one entry each (the newest feature wins), as design sites of
// their own; the catalog's own sites keep theirs. Each stands on its captured first screen and sorts by when it was
// featured. s.mu is held.
func (s *Service) featured(catalog []catalogEntry) []Entry {
	found, unknown := s.features(catalog)
	s.featuredSites = map[string]siteInfo{}
	for _, e := range found {
		s.featuredSites[e.ID] = siteInfo{HomeURL: e.HomeURL, Host: e.Host}
	}
	s.lookForIcons(unknown)
	return found
}

// featuredItem is a site a gallery featured (from), by its host.
type featuredItem struct {
	featuredRecord
	from, host string
}

// featuredList is the sites galleries featured, newest first, each once, none the catalog has: what features lists,
// from the cached stats alone. s.mu is held.
func (s *Service) featuredList(catalog []catalogEntry) []featuredItem {
	known := map[string]bool{}
	for _, e := range catalog {
		known[host(e.HomeURL)] = true
	}
	var all []featuredItem
	for _, g := range catalog {
		if st := s.stats[g.feed()]; g.gallery() && g.feed() != "" && st != nil {
			for _, site := range st.Sites {
				// Records kept before featuredSite left out the gallery's subdomains and the articles it cites.
				if u, err := web.ParseURL(site.URL, nil); err != nil || within(host(site.URL), host(g.HomeURL)) || datedPath.MatchString(u.Pathname()) {
					continue
				}
				all = append(all, featuredItem{featuredRecord: site, from: g.Name})
			}
		}
	}
	sort.SliceStable(all, func(i, j int) bool { return published(all[i].PublishedAt) > published(all[j].PublishedAt) })
	var out []featuredItem
	seen := map[string]bool{}
	for _, site := range all {
		name := host(site.URL)
		if name == "" || known[name] || seen[name] {
			continue
		}
		seen[name] = true
		site.host = name
		out = append(out, site)
	}
	return out
}

// features is featured's entries and the sites whose icons have not been looked for. s.mu is held.
func (s *Service) features(catalog []catalogEntry) ([]Entry, [][2]string) {
	var found []Entry
	var unknown [][2]string
	for _, site := range s.featuredList(catalog) {
		name := site.host
		// A gallery that titles its items with a sentence about the project (Mindsparkle) names the site by its address instead.
		title, from := site.Title, site.from
		if web.JSLen(title) > 32 {
			title = name
		}
		found = append(found, Entry{ID: "featured:" + name, Name: title, Kind: "site", Section: from, Intro: locales.ExploreFeaturedOn(from), HomeURL: site.URL, Host: name,
			Thumb: s.captured(name, 400), Icon: s.icons[name], Posts: []Post{}, Upstream: &from, FeaturedAt: library.MaybeString{Set: true, Value: site.PublishedAt},
			Works: []Post{}})
		if _, looked := s.icons[name]; !looked && !s.unreached[name] {
			o, _ := origin(site.URL)
			unknown = append(unknown, [2]string{name, o + "/"})
		}
	}
	return found, unknown
}

// CollectsSites tells whether src is a gallery that collects websites, whose work's own site is the work itself; for
// the other galleries a work's site is its maker's homepage or a source link.
func (s *Service) CollectsSites(src library.Source) bool {
	catalog, err := s.catalogEntries()
	if err != nil {
		return false
	}
	return slices.ContainsFunc(catalog, func(e catalogEntry) bool {
		return e.Sites && (src.FeedURL != nil && e.feed() != "" && sameFeed(e.feed(), *src.FeedURL) || host(e.HomeURL) == host(src.HomeURL))
	})
}

// Intro is the line Explore has about a source's site, for its author page when the source's feed says nothing about
// itself: that of the first entry, as List orders them, on the source's host; "" when there is none.
// It reads only what is known already.
func (s *Service) Intro(source library.Source) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	catalog, err := s.load()
	if err != nil {
		return ""
	}
	hostOf := func(value string) string {
		u, err := web.ParseURL(value, nil)
		if err != nil {
			return ""
		}
		return strings.TrimPrefix(u.Hostname(), "www.")
	}
	on := func(entryHost, homeURL string) bool {
		return entryHost == source.Host || hostOf(homeURL) == hostOf(source.HomeURL)
	}
	for _, e := range catalog {
		if on(e.Host, e.HomeURL) {
			return e.Intro
		}
	}
	writers, _, _ := s.writers(catalog, nil)
	features, _ := s.features(catalog)
	for _, e := range append(writers, features...) {
		if on(e.Host, e.HomeURL) {
			return e.Intro
		}
	}
	return ""
}
