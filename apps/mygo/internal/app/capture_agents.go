package app

import (
	"context"
	"encoding/base64"
	"errors"
	"image"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"trie/internal/directions"
	"trie/internal/library"
	"trie/internal/packstore"
	"trie/internal/triemcp"
	"trie/internal/web"
)

// 交给 AI (HANDOFF.md): what the app gives its reader's agents through Trie mcp (triemcp.Library): the favourites, the
// page open and the items prepared this session, each looked up on the window's thread.

// What an agent hears of a call the app could not answer, or of an item it could not read.
var (
	errQuit        = errors.New("Trie quit before it was ready")
	errLate        = errors.New("Trie did not get to it in time; ask again in a moment")
	errNotReadable = errors.New("only the reader's favourites and the page open in Trie can be read")
)

// agentLibrary is the app as its reader's agents read it.
type agentLibrary struct{ a *App }

// onWindow runs fn on the window's thread and waits for it, at most until ctx ends or the app quits.
func (a *App) onWindow(ctx context.Context, fn func()) error {
	done := make(chan struct{})
	a.post(func() {
		fn()
		close(done)
	})
	select {
	case <-done:
		return nil
	case <-a.capture.quit:
		return errQuit
	case <-ctx.Done():
		return errLate
	}
}

func (l agentLibrary) Items(ctx context.Context) ([]triemcp.Item, error) {
	var out []triemcp.Item
	var known []bool
	if err := l.a.onWindow(ctx, func() { out, known = l.a.agentItems() }); err != nil {
		return nil, err // out is the window's still, should it get to it
	}
	// The others' shapes as the library keeps their reads: a gallery's work kept with it. One it keeps no read of yet
	// keeps its guess.
	var ids []string
	for i := range out {
		if !known[i] {
			ids = append(ids, out[i].ID)
		}
	}
	if works, err := l.a.opt.Store.Works(ids); err == nil {
		for i := range out {
			if work, ok := works[out[i].ID]; ok && !known[i] {
				out[i].Shape = packstore.ShapeArticle
				if work {
					out[i].Shape = packstore.ShapeWork
				}
			}
		}
	}
	return out, nil
}

// Text is the text the library keeps of article id, its page's or its gallery's, its code too, as plain text; a
// direction's, its description.
func (l agentLibrary) Text(id string) string {
	if d, ok := strings.CutPrefix(id, dirItem); ok {
		data, _ := os.ReadFile(filepath.Join(directions.Open(l.a.opt.DataDir).Folder(d), directions.Description))
		return string(data)
	}
	c, err := l.a.opt.Store.Content(id)
	if err != nil || c == nil {
		return ""
	}
	return library.SearchText(c.HTML)
}

// Cover is the first picture the library holds of article id, whole, as its page or work keeps it; nil for one it
// keeps only the address of; a direction's, its board as finalized. Nothing is fetched or written.
func (l agentLibrary) Cover(id string) image.Image {
	if d, ok := strings.CutPrefix(id, dirItem); ok {
		data, err := os.ReadFile(filepath.Join(directions.Open(l.a.opt.DataDir).Folder(d), "cover.png"))
		if err != nil {
			return nil
		}
		return decodeAny(data)
	}
	src, err := l.a.opt.Store.Picture(id, 0)
	if err != nil || !strings.HasPrefix(src, "data:") {
		return nil
	}
	_, data, _ := strings.Cut(src, ",")
	body, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		return nil
	}
	return decodeAny(body)
}

// Prepare has items ids prepared: a direction's at once, from its folder; articles' as prepareArticles has them.
func (l agentLibrary) Prepare(ctx context.Context, ids []string) []triemcp.Outcome {
	out := make([]triemcp.Outcome, len(ids))
	var rest []string
	var at []int
	for i, id := range ids {
		if d, ok := strings.CutPrefix(id, dirItem); ok {
			out[i] = l.directionPack(ctx, d)
			continue
		}
		rest, at = append(rest, id), append(at, i)
	}
	if len(rest) > 0 {
		for j, o := range l.prepareArticles(ctx, rest) {
			out[at[j]] = o
		}
	}
	return out
}

// prepareArticles has the items of articles ids prepared, or taken from those kept, and waits for them as long as a
// call may (readyWait); one not ready by then is still being prepared, and is kept once it is.
func (l agentLibrary) prepareArticles(ctx context.Context, ids []string) []triemcp.Outcome {
	a := l.a
	its := make([]*packItem, len(ids))
	var wait time.Duration
	stopped := false
	err := a.onWindow(ctx, func() {
		if wait, stopped = a.capture.wait, a.capture.stopped; stopped {
			return // quitting: nothing more is prepared
		}
		now := time.Now()
		for i, id := range ids {
			if art := a.article(id); art != nil && a.agentMayRead(art) {
				its[i] = a.agentCapture(art, now)
			}
		}
	})
	if err == nil && stopped {
		err = errQuit
	}
	if err != nil {
		out := make([]triemcp.Outcome, len(ids))
		for i := range out {
			out[i].Err = err
		}
		return out
	}
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	return awaitItems(ctx, a.capture.quit, its)
}

// awaitItems is how each of its stands once it is done, the app quits or ctx ends, whichever comes first: one not done
// by then is still being prepared; one done is told as done, though the wait ran out on another.
func awaitItems(ctx context.Context, quit <-chan struct{}, its []*packItem) []triemcp.Outcome {
	out := make([]triemcp.Outcome, len(its))
	for i, it := range its {
		if it == nil {
			out[i].Err = errNotReadable
			continue
		}
		select {
		case <-it.done:
		case <-quit:
		case <-ctx.Done():
		}
		// As it stands then: done before the quit, the quit before the wait run out.
		switch {
		case !closed(it.done) && closed(quit):
			out[i].Err = errQuit
		case !closed(it.done):
			// still being prepared: the reply says so
		case it.ready != nil:
			out[i].Ready = it.ready
		case it.gone:
			out[i].Err = errQuit
		default:
			out[i].Err = errors.New(it.failed)
		}
	}
	return out
}

func closed(ch <-chan struct{}) bool {
	select {
	case <-ch:
		return true
	default:
		return false
	}
}

// agentItems are what the reader's agents may read: the favourites, newest first by when they were marked, those the
// library did not date last; then the page open in Trie and the items read since Trie opened, when not favourites.
// known tells, for each, whether its shape is as its pack or its page has it, else a guess (Items).
func (a *App) agentItems() (out []triemcp.Item, known []bool) {
	add := func(art *library.Article) {
		it, k := a.agentItem(art)
		out, known = append(out, it), append(known, k)
	}
	for i := range a.lib.Articles {
		if art := &a.lib.Articles[i]; art.Favorite {
			add(art)
		}
	}
	// The directions the reader finalized, among the favourites by when they were (HANDOFF.md 方向).
	for _, d := range a.dirList() {
		if !d.Final.IsZero() {
			out = append(out, triemcp.Item{ID: dirItem + d.ID, Name: d.Name, Shape: packstore.ShapeDirection, From: "Trie",
				Favorited: d.Final})
			known = append(known, true)
		}
	}
	order := make([]int, len(out))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(i, j int) int {
		x, y := out[i].Favorited, out[j].Favorited
		if x.IsZero() != y.IsZero() {
			if x.IsZero() {
				return 1
			}
			return -1
		}
		return y.Compare(x)
	})
	sorted, sk := make([]triemcp.Item, len(out)), make([]bool, len(out))
	for to, from := range order {
		sorted[to], sk[to] = out[from], known[from]
	}
	out, known = sorted, sk
	if art := a.openArticle(); art != nil {
		i := slices.IndexFunc(out, func(it triemcp.Item) bool { return it.ID == art.ID })
		if i < 0 {
			add(art)
			i = len(out) - 1
		}
		rp := a.readers[art.ID]
		out[i].Open = true
		if src := a.shownSource(rp); src != "" {
			out[i].Shown = packstore.SourceKey(src)
		}
		out[i].At = a.shownAt(rp)
	}
	read := slices.Clone(a.capture.read)
	for _, it := range slices.Concat(a.capture.items, a.capture.kept) {
		read = append(read, it.Page)
	}
	for _, id := range read {
		if slices.ContainsFunc(out, func(o triemcp.Item) bool { return o.ID == id }) {
			continue
		}
		if art := a.article(id); art != nil {
			add(art)
		}
	}
	// And the references of the reader's directions, which their rounds read (HANDOFF.md 交给 AI 读).
	for _, d := range a.dirList() {
		for _, r := range d.Refs {
			if slices.ContainsFunc(out, func(o triemcp.Item) bool { return o.ID == r.ID }) {
				continue
			}
			if art := a.article(r.ID); art != nil {
				add(art)
			}
		}
	}
	return out, known
}

// agentItem is art as the reader's agents know it: named and shaped as its pack has it, else as its page reads, else
// as it would read before; known tells its shape is not a guess.
func (a *App) agentItem(art *library.Article) (it triemcp.Item, known bool) {
	rp := a.readers[art.ID]
	if rp == nil {
		rp = &readerPage{}
	}
	_, name := a.packTarget(rp, art)
	it = triemcp.Item{ID: art.ID, Name: name, Shape: packstore.ShapeArticle, Category: packCategories[a.packKind(art)],
		Page: art.URL, Favorite: art.Favorite}
	src := a.sourceOf(art)
	if src != nil {
		it.From = nameOf(src)
	}
	switch kept := a.capture.keptOf(art.ID); {
	case kept != nil && kept.ready != nil:
		it.Shape, known = kept.ready.Manifest.Shape, true
		if n := kept.ready.Manifest.Name; n != "" {
			it.Name = n // the name its reply gave
		}
	case rp.content != nil || rp.work != nil:
		known = true
		if rp.work != nil {
			it.Shape = packstore.ShapeWork
		}
	case src != nil && a.gallery(src):
		it.Shape = packstore.ShapeWork // a gallery's entry, before it is read
	}
	if art.FavoritedAt != nil {
		if ms, ok := web.JSDateParse(*art.FavoritedAt); ok {
			it.Favorited = time.UnixMilli(ms)
		}
	}
	return it, known
}

// openArticle is the article the reader has open, nil for none.
func (a *App) openArticle() *library.Article {
	if a.page.kind != "reader" {
		return nil
	}
	return a.article(a.page.id)
}

// agentMayRead tells whether the reader's agents may read art: a favourite, the page open, one read since Trie opened,
// its material kept or not, or being prepared, or a reference of one of the reader's directions, which their rounds
// read (HANDOFF.md 读).
func (a *App) agentMayRead(art *library.Article) bool {
	open := a.openArticle()
	return art.Favorite || open != nil && open.ID == art.ID || slices.Contains(a.capture.read, art.ID) ||
		a.capture.keptOf(art.ID) != nil || a.packOf(art.ID) != nil ||
		slices.ContainsFunc(a.dirList(), func(d *directions.Direction) bool {
			return slices.ContainsFunc(d.Refs, func(r directions.Ref) bool { return r.ID == art.ID })
		})
}

// shownSource is where the picture the reader looks at on rp's page is read from: the one the viewer shows large, else
// the page of a work read page by page while it shows in the window, else the one its work's stage shows; "" for none.
// It is matched to the picture the pack writer read from the same place (packstore.SourceKey), whatever the order or
// the repeats of either.
func (a *App) shownSource(rp *readerPage) string {
	if rp == nil {
		return ""
	}
	v := &a.viewer
	if !v.open || v.rp != rp {
		switch {
		case rp.work == nil:
			return ""
		case a.pageWork(rp):
			if _, _, ok := a.pageInView(rp); ok {
				return stageSource(rp.work, rp.pageShown)
			}
			return "" // its page out of sight: no picture of it is looked at
		}
		return stageSource(rp.work, a.staged(rp))
	}
	if rp.work == nil || v.shot == 0 {
		return v.pic.Src() // a picture of the body: an article's, or one the gallery's words hold
	}
	return stageSource(rp.work, v.shot-1) // the viewer counts the work's pictures from its first screen, as the stage does
}

// shownAt is the share of the picture the reader looks at on rp's page that stands in the middle of what shows of it:
// shown large, the middle of the viewer's box, a picture shown whole its own middle; a work's page read page by page
// (workPages), the middle of what shows of it in the window, as turnPage takes it; 0 for any other.
func (a *App) shownAt(rp *readerPage) float64 {
	if rp == nil {
		return 0
	}
	if v := &a.viewer; v.open && v.rp == rp {
		if v.page.MaxY <= 0 {
			return 0.5 // shown whole
		}
		return float64(min(1, max(0, (v.page.Y+v.pageH/2)/(v.page.MaxY+v.pageH))))
	}
	if top, foot, ok := a.pageInView(rp); ok {
		pic := rp.pageBox
		return float64(min(1, max(0, ((top+foot)/2-pic.Y)/pic.H)))
	}
	return 0
}

// pageInView is what shows in the window of the page of rp's work read page by page (workPages): from top to foot, the
// part below the reader's bar and the index held under it and above the window's foot; false when none of it shows,
// scrolled out of sight, behind the bar, or not laid out yet.
func (a *App) pageInView(rp *readerPage) (top, foot float32, ok bool) {
	pic := rp.pageBox
	if rp.work == nil || pic.H <= 0 || !a.pageWork(rp) {
		return 0, 0, false
	}
	bar := 52 * max(0, min(1, (53+rp.barY)/53)) * rp.barOp // its ground, as far as it is down and shown (stoneView)
	top, foot = max(pic.Y, bar, rp.pageIndex.Y+rp.pageIndex.H), min(pic.Y+pic.H, a.winH)
	return top, foot, top < foot
}

// stageSource is where w's picture s is read from, by stagePic's numbers (0 the poster, s section s); "" for none.
func stageSource(w *library.GalleryWork, s int) string {
	switch {
	case s == 0:
		return held(w.Poster, w.PosterSource)
	case s > 0 && s <= len(w.Sections):
		return held(w.Sections[s-1].Image, w.Sections[s-1].Source)
	}
	return ""
}

// workPictureStages are the pictures of w its pack holds, in the pack's order, by
// stagePic's numbers (0 the poster, s section s): the gallery's order, its
// recording above its poster when it shows them so.
func workPictureStages(w *library.GalleryWork) []int {
	var out []int
	if held(w.Poster, w.PosterSource) != "" {
		out = append(out, 0)
	}
	for i, s := range w.Sections {
		if held(s.Image, s.Source) != "" {
			out = append(out, i+1)
		}
	}
	if w.PosterSecond && len(out) > 1 && out[0] == 0 && out[1] == 1 {
		out[0], out[1] = out[1], out[0]
	}
	return out
}

// dirItem marks a direction's id among the items the reader's agents read.
const dirItem = "dir:"

// errNotFinal is what an agent hears of a direction not finalized.
var errNotFinal = errors.New("the direction is not finalized yet")

// directionPack is direction id as its agents read it (HANDOFF.md 方向): its name and references, its description as
// its text, the board as finalized as its picture; read from its folder, nothing kept.
func (l agentLibrary) directionPack(ctx context.Context, id string) triemcp.Outcome {
	store := directions.Open(l.a.opt.DataDir)
	d, err := store.Get(id)
	if err != nil {
		return triemcp.Outcome{Err: err}
	}
	if d.Final.IsZero() {
		return triemcp.Outcome{Err: errNotFinal}
	}
	folder := store.Folder(id)
	m := packstore.Manifest{Version: packstore.ManifestVersion, Shape: packstore.ShapeDirection, Name: d.Name, From: "Trie",
		Captured: d.Final.UTC().Format(time.RFC3339)}
	var notes []directions.RefNote
	if err := l.a.onWindow(ctx, func() { notes = l.a.refNotes(d.Refs) }); err != nil {
		return triemcp.Outcome{Err: err}
	}
	if len(notes) > 0 {
		f := packstore.Fact{Label: "References"}
		for _, n := range notes {
			f.Values = append(f.Values, n.Line())
		}
		m.Facts = append(m.Facts, f)
	}
	if text, err := os.ReadFile(filepath.Join(folder, directions.Description)); err == nil && len(text) > 0 {
		m.Text = &packstore.Text{File: directions.Description, Chars: utf8.RuneCount(text)}
	}
	if f, err := os.Open(filepath.Join(folder, "cover.png")); err == nil {
		cfg, _, err := image.DecodeConfig(f)
		f.Close()
		if err == nil {
			m.Pictures = append(m.Pictures, packstore.Picture{ID: "p01", Files: []string{"cover.png"}, W: cfg.Width, H: cfg.Height,
				Name: "The board as finalized"})
		}
	}
	if m.Text == nil && len(m.Pictures) == 0 {
		return triemcp.Outcome{Err: errors.New("the direction has neither its description nor its board yet")}
	}
	return triemcp.Outcome{Ready: &triemcp.Prepared{Files: os.DirFS(folder), Manifest: m}}
}
