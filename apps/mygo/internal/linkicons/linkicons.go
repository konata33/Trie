// Package linkicons keeps the icons of the websites an article's links go to: each site's icon is fetched once from
// its home page, fitted into 64 by 64 pixels and kept as a PNG, and a site that offers none is asked again after a
// week.
package linkicons

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"image"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/html"

	"trie/internal/fetch"
	"trie/internal/web"
)

const (
	// side is an icon's width and height in pixels.
	side = 64
	// workers is how many sites' icons are fetched at once; budget is how long one site's may take, its home page and
	// its icons, through a proxy that may take seconds to open each connection.
	workers = 4
	budget  = 45 * time.Second
	// maxHref is the longest address of an icon read: a page's longer ones are other things (data, styles).
	maxHref = 2048
	// longName is the longest host that names its files itself; a longer one is named by its hash, as a file's name
	// takes at most 255 bytes.
	longName = 200
)

// fileName is a host that can name its files in the directory.
var fileName = regexp.MustCompile(`^[a-z0-9-][a-z0-9.-]*$`)

// Service fetches websites' icons and keeps them in a directory: <host>.png for a host's icon, and an empty
// <host>.none for a host that offers none. Hosts are fetched in the order they are asked for, the article being read
// first (Want), the ones read in the background after (WantLater), a few at a time.
type Service struct {
	dir     string
	fetcher func() fetch.Fetch
	changed func()
	ctx     context.Context // ends with Stop
	stop    context.CancelFunc

	mu      sync.Mutex
	icons   map[string]*image.NRGBA  // icons read from dir; nil for a host with no file
	queue   []string                 // hosts waiting to be fetched, the next first
	running map[string]chan struct{} // hosts waiting or being fetched, each closed when its fetch ends
	failed  map[string]bool          // hosts whose fetch went unanswered in this run
	busy    int                      // workers fetching
}

// New makes the service. dir is where icons are kept, made on the first save. fetcher returns the fetch function for
// one host's requests; nil gives each host a fetch.New(12) of its own. changed, which may be nil, is called from any
// goroutine after each icon is saved. Hosts are as the reader names them (reader.LinkHosts).
func New(dir string, fetcher func() fetch.Fetch, changed func()) *Service {
	if fetcher == nil {
		fetcher = func() fetch.Fetch { return fetch.New(12).Fetch }
	}
	ctx, stop := context.WithCancel(context.Background())
	return &Service{dir: dir, fetcher: fetcher, changed: changed, ctx: ctx, stop: stop,
		icons: map[string]*image.NRGBA{}, running: map[string]chan struct{}{}, failed: map[string]bool{}}
}

// Icon is host's icon, a 64x64 *image.NRGBA, from memory, else read from dir the first time it is asked (no network,
// cheap enough for the UI thread); false when none is kept.
func (s *Service) Icon(host string) (image.Image, bool) {
	if !fileName.MatchString(host) {
		return nil, false
	}
	// The file is read under the lock, so a save, which forgets the host after its file is in place, is never
	// followed by a read from before it.
	s.mu.Lock()
	defer s.mu.Unlock()
	icon, seen := s.icons[host]
	if !seen {
		icon = read(s.file(host, ".png"))
		s.icons[host] = icon
	}
	if icon == nil {
		return nil, false
	}
	return icon, true
}

// Want fetches, in the background, the icons of hosts not kept yet, before those asked for later: the sites of the
// article being read. It returns at once.
func (s *Service) Want(hosts []string) { s.enqueue(hosts, true) }

// WantLater fetches, in the background, the icons of hosts not kept yet, after those asked for already: the sites of
// articles read in the background. It returns at once.
func (s *Service) WantLater(hosts []string) { s.enqueue(hosts, false) }

// Stop gives up the fetches under way and those waiting, and starts no more (the app is quitting).
func (s *Service) Stop() {
	if s == nil {
		return
	}
	s.stop()
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, host := range s.queue {
		close(s.running[host])
		delete(s.running, host)
	}
	s.queue = nil
}

// enqueue puts the hosts that are not being fetched, nor unanswered in this run, in the queue, first or last, and
// starts workers for it; it returns what is closed when each of hosts is done.
func (s *Service) enqueue(hosts []string, first bool) []chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ctx.Err() != nil {
		return nil
	}
	var waits []chan struct{}
	var adding []string
	asked := map[string]bool{}
	for _, host := range hosts {
		if !fileName.MatchString(host) || s.failed[host] || asked[host] || s.icons[host] != nil {
			continue
		}
		asked[host] = true
		if done, ok := s.running[host]; ok {
			waits = append(waits, done)
			continue
		}
		done := make(chan struct{})
		s.running[host] = done
		waits, adding = append(waits, done), append(adding, host)
	}
	if first {
		// Those already waiting move up with them.
		var up, rest []string
		for _, host := range s.queue {
			if asked[host] {
				up = append(up, host)
			} else {
				rest = append(rest, host)
			}
		}
		s.queue = slices.Concat(adding, up, rest)
	} else {
		s.queue = append(s.queue, adding...)
	}
	for s.busy < workers && s.busy < len(s.queue) {
		s.busy++
		go s.work()
	}
	return waits
}

// fetchAll fetches the icons of hosts not kept yet, first, and returns when they are done or ctx ends.
func (s *Service) fetchAll(ctx context.Context, hosts []string) {
	for _, done := range s.enqueue(hosts, true) {
		select {
		case <-done:
		case <-ctx.Done():
			return
		}
	}
}

// work fetches the hosts in the queue, one after another, until it is empty or the service stops.
func (s *Service) work() {
	for {
		s.mu.Lock()
		if len(s.queue) == 0 || s.ctx.Err() != nil {
			s.busy--
			s.mu.Unlock()
			return
		}
		host := s.queue[0]
		s.queue = s.queue[1:]
		s.mu.Unlock()
		s.run(host)
	}
}

// run fetches host's icon unless one is kept, or a marker younger than a week says it has none, within budget and
// Stop, and keeps what it learned: the icon; a marker that the host has none; or, for a host that did not answer in
// time, that it is not asked again in this run. A fetch Stop gives up keeps nothing and redraws nothing.
func (s *Service) run(host string) {
	defer func() {
		s.mu.Lock()
		close(s.running[host])
		delete(s.running, host)
		s.mu.Unlock()
	}()
	if s.kept(host) {
		return
	}
	work, end := context.WithTimeout(s.ctx, budget)
	defer end()
	icon, unanswered := find(work, s.fetcher(), host)
	switch {
	case s.ctx.Err() != nil:
		// Given up as the app quits: the host is asked again next time.
	case icon != nil:
		if s.save(host, icon) == nil && s.changed != nil && s.ctx.Err() == nil {
			s.changed()
		}
	case unanswered || work.Err() != nil:
		s.mu.Lock()
		s.failed[host] = true
		s.mu.Unlock()
	default:
		_ = writeFile(s.file(host, ".none"), nil)
	}
}

// kept reports whether host's icon is in dir, or a marker younger than a week says it has none. A kept icon that does
// not read is removed: it is fetched again.
func (s *Service) kept(host string) bool {
	file := s.file(host, ".png")
	if _, err := os.Stat(file); err == nil {
		if read(file) != nil {
			return true
		}
		os.Remove(file)
	}
	info, err := os.Stat(s.file(host, ".none"))
	return err == nil && time.Since(info.ModTime()) < 7*24*time.Hour
}

// save keeps icon as host's PNG, which Icon reads next.
func (s *Service) save(host string, icon *image.NRGBA) error {
	var buf bytes.Buffer
	if err := png.Encode(&buf, icon); err != nil {
		return err
	}
	if err := writeFile(s.file(host, ".png"), buf.Bytes()); err != nil {
		return err
	}
	s.mu.Lock()
	delete(s.icons, host)
	s.mu.Unlock()
	return nil
}

// file is host's file with ext in dir: named by the host, or by its hash for a host too long to name a file.
func (s *Service) file(host, ext string) string {
	if len(host) > longName {
		sum := sha256.Sum256([]byte(host))
		host = hex.EncodeToString(sum[:])
	}
	return filepath.Join(s.dir, host+ext)
}

// read is the icon kept in file, as a 64x64 *image.NRGBA; nil when there is none, or it does not read.
func read(file string) *image.NRGBA {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil
	}
	if c, err := png.DecodeConfig(bytes.NewReader(data)); err != nil || c.Width != side || c.Height != side {
		return nil
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil
	}
	// An opaque icon is kept without alpha and reads back as RGBA.
	if n, ok := img.(*image.NRGBA); ok && n.Rect == image.Rect(0, 0, side, side) {
		return n
	}
	return fit(img)
}

// writeFile writes data to file whole, through a temporary file beside it: a reader sees no file or all of it.
func writeFile(file string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(file), ".icon-*")
	if err != nil {
		return err
	}
	_, err = tmp.Write(data)
	if err = errors.Join(err, tmp.Close()); err == nil {
		err = os.Rename(tmp.Name(), file)
	}
	if err != nil {
		os.Remove(tmp.Name())
	}
	return err
}

// find reads host's home page and tries the icons it names, best first; it returns the first that decodes, and
// whether a request went unanswered (the connection failed, or the site went silent). A site whose name without
// "www." (the name icons are kept by) does not answer is read at the name with it, which its links may have used.
func find(ctx context.Context, get fetch.Fetch, host string) (*image.NRGBA, bool) {
	anywhere := func(string) bool { return true }
	at := "https://" + host + "/"
	res, err := get(ctx, at, anywhere, 2_000_000)
	if err != nil && ctx.Err() == nil && !strings.HasPrefix(host, "www.") {
		www := "https://www." + host + "/"
		if again, err2 := get(ctx, www, anywhere, 2_000_000); err2 == nil {
			res, err, at = again, nil, www
		}
	}
	unanswered := err != nil && fetch.Unanswered(err)
	var page []byte
	if err == nil {
		at = cmp.Or(res.URL, at)
		if res.Status == 200 && strings.Contains(strings.ToLower(res.Type), "html") {
			page = res.Body
		}
	}
	for _, src := range candidates(page, at) {
		if ctx.Err() != nil {
			return nil, unanswered
		}
		res, err := get(ctx, src, anywhere, 512*1024)
		if err != nil {
			unanswered = unanswered || fetch.Unanswered(err)
			continue
		}
		if res.Status == 200 {
			if icon := decode(ctx, res.Body); icon != nil {
				return icon, false
			}
		}
	}
	return nil, unanswered
}

// candidates are the addresses of the icons a home page names, best first: SVG icons; other icons of 32 pixels or
// more, largest first; touch icons, largest first; smaller icons; then /favicon.ico. At most five the page names, and
// /favicon.ico, each once: an address's fragment is not sent, so it makes no other address. They are resolved against
// the page's base (its first <base href>), else at, the address it was read from; /favicon.ico against at. A
// one-colour mask-icon and a manifest are no icons, nor is a link in a <template>, which is no part of the page.
func candidates(page []byte, at string) []string {
	type link struct {
		href       string
		rank, size int
	}
	var links []link
	base, based := at, false
	inert := 0 // how deep the tags read are in <template>s
	// Tags are read one by one rather than parsed into a tree, which html.Parse refuses past 512 open elements.
	z := html.NewTokenizer(bytes.NewReader(page))
	for tt := z.Next(); tt != html.ErrorToken; tt = z.Next() {
		if tt != html.StartTagToken && tt != html.SelfClosingTagToken && tt != html.EndTagToken {
			continue
		}
		name, more := z.TagName()
		tag := string(name)
		if tag == "template" {
			switch tt {
			case html.StartTagToken:
				inert++
			case html.EndTagToken:
				inert = max(0, inert-1)
			}
			continue
		}
		if tt == html.EndTagToken || inert > 0 || tag != "link" && tag != "base" {
			continue
		}
		attrs := map[string]string{}
		for more {
			var k, v []byte
			k, v, more = z.TagAttr()
			if _, seen := attrs[string(k)]; !seen {
				attrs[string(k)] = string(v)
			}
		}
		href := strings.TrimSpace(attrs["href"])
		if href == "" || len(href) > maxHref {
			continue
		}
		if tag == "base" {
			if u, err := web.ResolveURL(href, at); err == nil && !based {
				base, based = u.Href(), true
			}
			continue
		}
		rel := strings.Fields(strings.ToLower(attrs["rel"]))
		icon := slices.Contains(rel, "icon")
		touch := slices.Contains(rel, "apple-touch-icon") || slices.Contains(rel, "apple-touch-icon-precomposed")
		if !icon && !touch {
			continue
		}
		path, _, _ := strings.Cut(href, "#")
		path, _, _ = strings.Cut(path, "?")
		svg := strings.Contains(strings.ToLower(attrs["type"]), "svg") || strings.HasSuffix(strings.ToLower(path), ".svg")
		size, sized := largest(attrs["sizes"])
		switch {
		case icon && svg:
			links = append(links, link{href, 1, 0})
		case icon && sized && size >= 32:
			links = append(links, link{href, 2, size})
		case touch:
			if !sized {
				size = 180
			}
			links = append(links, link{href, 3, size})
		default:
			if !sized {
				size = 31 // likely larger than one declared under 32
			}
			links = append(links, link{href, 4, size})
		}
	}
	slices.SortStableFunc(links, func(a, b link) int {
		return cmp.Or(cmp.Compare(a.rank, b.rank), cmp.Compare(b.size, a.size))
	})
	var out []string
	add := func(href, against string) {
		u, err := web.ResolveURL(href, against)
		if err != nil || u.Scheme != "http" && u.Scheme != "https" {
			return
		}
		if src, _, _ := strings.Cut(u.Href(), "#"); !slices.Contains(out, src) {
			out = append(out, src)
		}
	}
	for _, l := range links {
		if len(out) == 5 {
			break
		}
		add(l.href, base)
	}
	add("/favicon.ico", at)
	return out
}

// largest is the largest width a sizes attribute declares ("16x16 32x32"), "any" counting as the largest of all;
// false when it declares none.
func largest(sizes string) (int, bool) {
	most, ok := 0, false
	for _, s := range strings.Fields(strings.ToLower(sizes)) {
		if s == "any" {
			return math.MaxInt, true
		}
		if w, _, found := strings.Cut(s, "x"); found {
			if n, err := strconv.Atoi(w); err == nil && n > 0 {
				most, ok = max(most, n), true
			}
		}
	}
	return most, ok
}
