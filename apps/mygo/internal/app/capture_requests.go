package app

import (
	"time"

	"trie/internal/explore"
	"trie/internal/library"
)

// 交给 AI (HANDOFF.md): an item an agent asks for is the one kept, the one being prepared, or a new one, whose page
// is read in the background, whether or not it is on screen, before it is written (capture.go).

// What an agent hears of an item that could not be prepared.
const (
	whyNotRead = "its page could not be read"
	whyRefused = "the site refused it"
	whyFailed  = "it could not be prepared"
	whyEmpty   = "nothing of it could be read: no text and no picture"
)

// packCategories are a pack kind's category in a manifest, as explore's index names them; "" for an article.
var packCategories = map[string]string{explore.KindWebsite: "website", explore.KindEffect: "motion",
	explore.KindBrand: "brand", explore.KindType: "type-in-use"}

// agentCapture is the item of art an agent asks for: the one kept, now read most recently; the one being prepared;
// else a new one, prepared once its page is read in the background and read again as opening it would (fillPack), as
// is one read before whose material is no longer kept.
func (a *App) agentCapture(art *library.Article, now time.Time) *packItem {
	h := &a.capture
	h.remember(art.ID) // readable again this session, whatever comes of it
	if it := h.keptOf(art.ID); it != nil {
		h.keep(it)
		return it
	}
	if it := a.packOf(art.ID); it != nil {
		return it
	}
	own := a.readers[art.ID] == nil
	if rp := a.readers[art.ID]; rp != nil && !rp.loading && rp.err != "" {
		a.loadReader(rp, false, "") // a page that could not be read is read again for it
	}
	_, name := a.packTarget(a.reading(art.ID), art)
	it := a.takeSubject(art.ID, art.URL, name, packArticle, nil, now)
	it.again, it.ownReader = true, own
	return it
}

// readAgain reads rp's page again, off the window's thread, as opening it would (internal/reading ReadBehind), and
// has it not count as read (pageRead) until that read is done and what it kept is read in: a page not on screen at
// once, one the reader has open as mended takes it in. It tells whether it reads it again: not a page of Explore's
// trial (trial.go), nor without the reading service.
func (a *App) readAgain(rp *readerPage) bool {
	svc, id := a.opt.Reading, rp.id
	if svc == nil || a.trials[id] != nil {
		return false
	}
	rp.behind = true
	a.do(func() func() {
		svc.ReadAgain(id)
		return func() {
			rp.behind = false
			if rp.left {
				a.loadReader(rp, false, "")
			} else {
				a.mended(id)
			}
		}
	})
	return true
}

// fillPack completes an item asked for before its page was read: once the page is read, in the background whether or
// not it is on screen, read again and a work's late pictures and recording fetched as opening it would (workLate), it
// is written as what the page is about; a page that could not be read is given up. It runs after each result the
// window's thread takes (App.post) as well as in each frame, so that each step's end moves it on.
func (a *App) fillPack(it *packItem) {
	if it.state != packWaiting || it.content != nil {
		return
	}
	rp := a.reading(it.Page)
	art := a.article(it.Page)
	switch {
	case rp.loading || rp.behind:
		return
	case art == nil || rp.err != "":
		a.dropItem(it, whyNotRead)
		return
	case !pageRead(rp):
		return
	}
	if it.again {
		it.again = false
		if a.readAgain(rp) {
			return
		}
	}
	if a.workLate(rp); len(rp.lateWait) > 0 {
		return
	}
	it.URL, it.Kind, it.content = a.packSubject(rp, art)
	a.nextPack()
}
