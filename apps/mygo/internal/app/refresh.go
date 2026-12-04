package app

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"

	"trie/internal/library"
	"trie/internal/locales"
	"trie/internal/motion"
	"trie/internal/subscription"
	"trie/internal/theme"
	"trie/internal/web"
)

// aheadWait is how long a refresh holds the articles it brought while their
// pictures come (picturesAhead).
const aheadWait = 60 * time.Second

// refreshState is the subscriptions' refresh as the sidebar shows it: rows
// dim while their feed is read and brighten one by one as each settles. The
// app's own refresh each hour (refreshHourly) is quiet: only the icon turns,
// and a row changes once its feed is read.
type refreshState struct {
	busy    bool
	at      time.Time // when the last run began, by the clock (refreshHourly)
	pending map[string]bool
	failed  map[string]string
	since   map[string]time.Time // when feeds that read fine began failing in this run (failure)
	arrived map[string]time.Time

	// The refresh icon's turn.
	spinAt, stopAt time.Time
	from, rest     float64
}

// refreshEvery is how long after a refresh began the app reads every
// subscription again on its own while it stays open, as NetNewsWire does: a
// feed that failed is tried again without the reader retrying it row by row,
// and is marked only once it has failed every time for a day (failure).
const refreshEvery = time.Hour

// refreshHourly reads the subscriptions again, quietly, refreshEvery after the
// last refresh began. It goes by the clock, so a Mac woken after a night reads
// them at its first frame.
func (a *App) refreshHourly(c *ui.Context) {
	r := &a.refresh
	if !a.opt.Refresh || a.opt.Subscriptions == nil {
		return
	}
	now := c.Now().Round(0)
	if r.at.IsZero() {
		r.at = now
	}
	if wait := refreshEvery - now.Sub(r.at); wait > 0 {
		c.After(wait)
	} else if !r.busy && len(a.authors) > 0 {
		a.refreshFeeds(true)
	}
}

// failure is why an author's feed has not been read for over a day
// (staleAfter), as the library keeps it, if so. A refresh failing now and
// then, the network gone for a while, marks nothing: only a feed that keeps
// failing does (as Folo flags a feed after a day of errors). A feed that read
// fine until it failed in this run counts that day from the refresh it first
// failed in, not from its last read, as the app may have been closed since; one
// already failing as the app opened counts from its last read.
func (a *App) failure(au *author) string {
	id, now := au.src.ID, time.Now()
	if a.refresh.pending[id] || !stale(au.src, now) {
		return ""
	}
	if at, ok := a.refresh.since[id]; ok && now.Sub(at) <= staleAfter {
		return ""
	}
	if f, ok := a.refresh.failed[id]; ok {
		if f == "" {
			return subscription.FailedKept
		}
		return f
	}
	if !a.refresh.busy && au.src.LastError != nil && *au.src.LastError != "" {
		return *au.src.LastError
	}
	return ""
}

// staleAfter is how long a feed fails before its author is marked.
const staleAfter = 24 * time.Hour

// stale reports whether src's feed was last read well over staleAfter
// before now, or never.
func stale(src *library.Source, now time.Time) bool {
	if src.LastFetchedAt == nil {
		return true
	}
	at, ok := web.JSDateParse(*src.LastFetchedAt)
	return !ok || now.UnixMilli()-at > staleAfter.Milliseconds()
}

// failingSince is a failing name's tooltip, one line: why its feed fails
// (failure), when that is known, and since the day it last refreshed.
func failingSince(src *library.Source, failure string) string {
	why := locales.SidebarRefreshFailed()
	if _, known := storedTexts[failure]; known && failure != subscription.FailedKept {
		why = storedText(failure)
	}
	if day := dateText(src.LastFetchedAt); day != "" {
		return locales.SidebarFailingSince(why, day)
	}
	return why
}

// refreshFeeds reads every subscribed feed again. A quiet run, the app's own
// (refreshHourly), neither dims nor flares the rows nor says anything: a row
// changes once its feed is read, a failing name staying red until then.
func (a *App) refreshFeeds(quiet bool) {
	r := &a.refresh
	svc := a.opt.Subscriptions
	if svc == nil || r.busy {
		return
	}
	if r.pending == nil {
		r.pending, r.failed, r.since = map[string]bool{}, map[string]string{}, map[string]time.Time{}
	}
	var ids []string
	began, fine := time.Now(), map[string]bool{} // fine: the library keeps no failure of it, so one now is its first (failure)
	for _, au := range a.authors {
		ids = append(ids, au.src.ID)
		fine[au.src.ID] = au.src.LastError == nil || *au.src.LastError == ""
	}
	if len(ids) == 0 {
		return
	}
	fails := func(id, why string) {
		r.failed[id] = why
		if fine[id] {
			r.since[id] = began
		}
	}
	before := map[string]bool{}
	for i := range a.lib.Articles {
		before[a.lib.Articles[i].ID] = true
	}
	r.busy, r.at = true, a.frameAt.Round(0)
	clear(a.fresh)
	if !quiet {
		a.said = append(a.said, locales.RefreshChecking())
		for _, id := range ids {
			r.pending[id] = true
			delete(r.failed, id)
		}
	}
	settled := map[string]bool{}
	post := a.post
	a.do(func() func() {
		res, err := svc.Refresh(bg, "", func(p subscription.Progress) {
			if p.State == "start" {
				return
			}
			post(func() {
				if settled[p.SourceID] || !slices.Contains(ids, p.SourceID) {
					return
				}
				settled[p.SourceID] = true
				delete(r.pending, p.SourceID)
				if p.State == "failed" {
					fails(p.SourceID, p.Message)
				}
				if p.State == "done" {
					delete(r.failed, p.SourceID)
					delete(r.since, p.SourceID)
					if !quiet {
						a.arrive(p.SourceID)
					}
					if p.ImportedCount != nil && *p.ImportedCount > 0 {
						a.fresh[p.SourceID] = true
					}
				}
			})
		})
		if err == nil {
			a.picturesAhead(res.Library.Articles, before)
		}
		return func() {
			r.busy = false
			if err != nil {
				if !quiet {
					a.fail(err.Error())
				}
			} else {
				a.accept(res.Library)
				for _, art := range res.Library.Articles {
					if !before[art.ID] {
						for _, id := range memberships(&art) {
							if slices.Contains(ids, id) {
								a.fresh[id] = true
							}
						}
					}
				}
				var names []string
				for _, f := range res.Failures {
					fails(f.SourceID, f.Message)
					name := locales.RefreshUnnamedFeed()
					if i := slices.IndexFunc(res.Library.Sources, func(s library.Source) bool { return s.ID == f.SourceID }); i >= 0 && res.Library.Sources[i].DisplayName != "" {
						name = res.Library.Sources[i].DisplayName
					}
					names = append(names, name)
				}
				if !quiet {
					if len(names) > 0 {
						a.said = append(a.said, locales.RefreshSomeFailed(len(ids)-len(names), len(ids), strings.Join(names, locales.CommonListSeparator())))
					} else {
						a.said = append(a.said, locales.RefreshAllUpdated())
					}
					for _, id := range ids {
						if _, failed := r.failed[id]; !settled[id] && !failed {
							a.arrive(id)
						}
					}
				}
			}
			clear(r.pending)
		}
	})
}

// picturesAhead fetches the pictures of the articles a refresh brought, the
// ones not in before, four at a time, before the refresh shows them: a new
// article comes onto the pages with its picture, and the refresh's turn ends
// once they are in. It waits at most aheadWait; a picture still on its way
// then comes as pictures do.
func (a *App) picturesAhead(arts []library.Article, before map[string]bool) {
	if a.opt.Thumbs != nil || a.opt.Store == nil {
		return // the tests' thumbnails are bitmaps, without the picture to fetch
	}
	next := make(chan string, len(arts))
	for i := range arts {
		if pv := arts[i].Preview; !before[arts[i].ID] && pv != nil && pv.HasImage {
			next <- arts[i].ID
		}
	}
	close(next)
	done := make(chan struct{})
	go func() {
		var wg sync.WaitGroup
		for range min(4, len(next)) {
			wg.Go(func() {
				for id := range next {
					a.thumbImage(id, 0, 1200, true)
				}
			})
		}
		wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(aheadWait):
	}
}

// arrive flares a refreshed author's face once: light, not movement, so it
// stays under less motion (brightness 1.7 over 480 ms).
func (a *App) arrive(id string) {
	if a.refresh.arrived == nil {
		a.refresh.arrived = map[string]time.Time{}
	}
	a.refresh.arrived[id] = time.Time{} // timed from the next frame
}

// flare draws the flare over a chip, if one is under way.
func (a *App) flare(c *ui.Context, id string) {
	at, ok := a.refresh.arrived[id]
	if !ok {
		return
	}
	now := c.Now()
	if at.IsZero() {
		at = now
		a.refresh.arrived[id] = at
	}
	k := float32(now.Sub(at)) / float32(motion.Flare)
	if k >= 1 {
		delete(a.refresh.arrived, id)
		return
	}
	ease := 1 - (1-k)*(1-k)
	ui.Box(c).Absolute().Fill().Radius(9).Background(theme.Text).Opacity(0.45 * (1 - ease)).IgnoreInput(true)
	c.AnimationFrame()
}

func plural(n int, unit string) string { return fmt.Sprintf("%d %s", n, unit) }
