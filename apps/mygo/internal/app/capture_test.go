package app

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"trie/internal/directions"
	"trie/internal/explore"
	"trie/internal/library"
	"trie/internal/packstore"
	"trie/internal/reader"
	"trie/internal/reading"
	"trie/internal/triemcp"
)

// offlineWrite writes an item reaching no network.
func offlineWrite(ctx context.Context, c explore.PackContent, dir string, progress explore.PackProgress) (*explore.Pack, error) {
	c.Fetch = offline()
	return explore.WriteContentPack(ctx, c, dir, progress)
}

// stripes is a picture of coloured bands.
func stripes(w, h int) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	bands := []color.RGBA{{220, 90, 60, 255}, {40, 120, 200, 255}, {240, 210, 120, 255}, {30, 30, 30, 255}}
	for y := range h {
		for x := range w {
			img.SetRGBA(x, y, bands[(x*len(bands))/w])
		}
	}
	return img
}

// agentApp is the sample library's app, at home, with the favourites marked at the times given (RFC 3339), by article
// id; its jobs run at once (Sync) until goAsync.
func agentApp(t *testing.T, favs map[string]string) (*App, *ui.Tester) {
	t.Helper()
	a, _ := newTestApp(t)
	t.Cleanup(a.StopPacks)
	tt := ui.NewTester(a.View, 1280, 850)
	settle(tt)
	if len(favs) > 0 {
		var items []library.FavoriteTime
		for id, at := range favs {
			items = append(items, library.FavoriteTime{ID: id, FavoritedAt: &at})
		}
		a.mutate(library.SetFavorites{Items: items}, nil)
		settle(tt)
	}
	return a, tt
}

// goAsync has a's jobs run off the window's thread and their results wait in posts, as the app's do, the items written
// offline and counted in writes. No frame is built unless a test builds one: nothing an agent asks for waits for one.
func goAsync(t *testing.T, a *App) (chan func(), *atomic.Int32) {
	t.Helper()
	posts := make(chan func(), 256)
	a.opt.Post, a.opt.Sync = func(fn func()) { posts <- fn }, false
	writes := &atomic.Int32{}
	a.capture.write = func(ctx context.Context, c explore.PackContent, dir string, p explore.PackProgress) (*explore.Pack, error) {
		writes.Add(1)
		return offlineWrite(ctx, c, dir, p)
	}
	return posts, writes
}

// pump runs the window's thread, the results as they come and no frame, until done.
func pump(t *testing.T, posts chan func(), done <-chan struct{}) {
	t.Helper()
	deadline := time.After(60 * time.Second)
	for {
		select {
		case fn := <-posts:
			fn()
		case <-done:
			return
		case <-deadline:
			t.Fatal("waited too long")
		}
	}
}

// waitFor runs the window's thread until ok.
func waitFor(t *testing.T, posts chan func(), ok func() bool) {
	t.Helper()
	deadline := time.After(30 * time.Second)
	for !ok() {
		select {
		case fn := <-posts:
			fn()
		case <-deadline:
			t.Fatal("waited too long")
		}
	}
}

type agentReply struct {
	text   string
	images int
	err    bool
}

func replyOf(res *mcp.CallToolResult) agentReply {
	r := agentReply{err: res.IsError}
	for _, c := range res.Content {
		switch c := c.(type) {
		case *mcp.TextContent:
			r.text += c.Text + "\n"
		case *mcp.ImageContent:
			r.images++
		}
	}
	return r
}

func saysAll(t *testing.T, r agentReply, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(r.text, w) {
			t.Errorf("no %q in:\n%.1500s", w, r.text)
		}
	}
}

// answer is the app's answer to a call of tool, made off the window's thread while the test runs the window's.
func answer(t *testing.T, a *App, posts chan func(), tool string, args map[string]any) agentReply {
	t.Helper()
	data, err := json.Marshal(args)
	must(t, err)
	var res *mcp.CallToolResult
	done := make(chan struct{})
	go func() {
		res = triemcp.NewServer(agentLibrary{a}).Answer(context.Background(), tool, data)
		close(done)
	}()
	pump(t, posts, done)
	return replyOf(res)
}

// someArticles are n of the sample library's articles other than lobehub, not favourites.
func someArticles(t *testing.T, a *App, n int) []string {
	t.Helper()
	var out []string
	for _, art := range a.lib.Articles {
		if len(out) < n && art.ID != lobehub && !art.Favorite {
			out = append(out, art.ID)
		}
	}
	if len(out) < n {
		t.Skip("too few articles")
	}
	return out
}

// The reader's agents see the favourites, newest first by when they were marked, those of no date last, each of its
// door's category; then the page open, not a favourite, with the picture shown large. One let go of leaves.
func TestAgentItems(t *testing.T) {
	a, tt := agentApp(t, nil)
	ids := someArticles(t, a, 4)
	a.mutate(library.SetFavorites{Items: []library.FavoriteTime{
		{ID: ids[0], FavoritedAt: new("2026-11-01T10:00:00.000Z")},
		{ID: ids[1], FavoritedAt: new("2026-11-03T10:00:00.000Z")},
		{ID: ids[2], FavoritedAt: new("2026-11-02T10:00:00.000Z")},
		{ID: ids[3], FavoritedAt: new("2026-10-01T10:00:00.000Z")},
	}}, nil)
	a.ex.kindOf = map[string][]string{a.libArticle(ids[2]).URL: {"motion"}} // Explore's kinds, come in
	settle(tt)
	for i := range a.lib.Articles {
		if a.lib.Articles[i].ID == ids[3] {
			a.lib.Articles[i].FavoritedAt = nil // marked before the library dated favourites
		}
	}
	items, _ := a.agentItems()
	at := func(id string) int { return slices.IndexFunc(items, func(it triemcp.Item) bool { return it.ID == id }) }
	if !(at(ids[1]) >= 0 && at(ids[1]) < at(ids[2]) && at(ids[2]) < at(ids[0]) && at(ids[0]) < at(ids[3])) {
		t.Fatalf("not newest first: %d %d %d %d of %d", at(ids[1]), at(ids[2]), at(ids[0]), at(ids[3]), len(items))
	}
	for _, it := range items[at(ids[3]):] {
		if !it.Favorited.IsZero() {
			t.Errorf("a dated favourite after an undated one: %+v", it)
		}
	}
	for _, it := range items {
		if art := a.libArticle(it.ID); art == nil || !art.Favorite || !it.Favorite || it.Page != art.URL || it.Name == "" || it.Open {
			t.Errorf("listed %+v", it)
		}
	}
	if it := items[at(ids[2])]; it.Category != "motion" || !it.Favorited.Equal(time.Date(2026, 11, 2, 10, 0, 0, 0, time.UTC)) {
		t.Errorf("a motion piece: %+v", it)
	}
	if it := items[at(ids[0])]; it.Category != "" || it.Shape != packstore.ShapeArticle {
		t.Errorf("an article: %+v", it)
	}

	must(t, tt.Click("Innei"))
	settle(tt)
	must(t, tt.Click(lobeTitle))
	settle(tt)
	rp := a.readers[lobehub]
	a.viewer = viewer{open: true, rp: rp, pic: reader.Pic{ID: 2}, page: ui.ScrollState{Y: 0, MaxY: 1500}, pageH: 500}
	items, _ = a.agentItems()
	if open := items[len(items)-1]; open.ID != lobehub || !open.Open || open.Favorite || open.Shown != "" || open.At != 0.125 ||
		!strings.HasPrefix(open.Key(), "page-") || open.Name != lobeTitle || open.Shape != packstore.ShapeArticle {
		t.Errorf("the page open, a picture shown large from its top: %+v", open)
	}
	a.viewer = viewer{open: true, rp: rp, pic: reader.Pic{ID: 2}}
	if items, _ = a.agentItems(); items[len(items)-1].At != 0.5 {
		t.Errorf("a picture shown large and whole: %+v", items[len(items)-1])
	}
	a.viewer = viewer{}
	// A work's picture on its stage goes by where it is read from.
	var pic bytes.Buffer
	must(t, png.Encode(&pic, stripes(64, 40)))
	shot := "data:image/png;base64," + base64.StdEncoding.EncodeToString(pic.Bytes())
	rp.work = &library.GalleryWork{Name: "Lumen", Poster: &shot}
	items, _ = a.agentItems()
	if open := items[len(items)-1]; open.Shown != packstore.SourceKey(shot) || open.Shape != packstore.ShapeWork {
		t.Errorf("a work's poster on its stage: %+v", open)
	}
	// A work read page by page: its page while it shows in the window below the reader's bar, at the middle of what
	// shows of it; none once it is out of sight, or behind the bar.
	pic.Reset()
	must(t, png.Encode(&pic, stripes(64, 640)))
	page := "data:image/png;base64," + base64.StdEncoding.EncodeToString(pic.Bytes())
	rp.work = &library.GalleryWork{Name: "Lumen", Sections: []struct {
		Name   string              `json:"name"`
		Image  *string             `json:"image"`
		Source library.MaybeString `json:"source,omitzero"`
		Film   *string             `json:"film,omitempty"`
	}{{Name: "Home", Image: &page}}}
	if !a.pageWork(rp) {
		t.Fatal("a work of a whole page not read page by page")
	}
	rp.pageShown, rp.pageIndex, a.winH = 1, ui.Rect{}, 850
	for _, tc := range []struct {
		y, barY, barOp float32
		shown          bool
		at             float64
	}{
		{250, 0, 1, true, 0.046875}, {-999, 0, 1, true, 0.2265625}, {900, 0, 1, false, 0}, {-6400, 0, 1, false, 0},
		{-6350, 0, 1, false, 0},           // its foot 50 down, behind the bar's 52
		{-6350, -53, 0, true, 0.99609375}, // the bar sent away
	} {
		rp.pageBox, rp.barY, rp.barOp = ui.Rect{Y: tc.y, W: 640, H: 6400}, tc.barY, tc.barOp
		items, _ = a.agentItems()
		if open := items[len(items)-1]; (open.Shown == packstore.SourceKey(page)) != tc.shown || (open.Shown != "") != tc.shown ||
			open.At != tc.at {
			t.Errorf("its page at %v, the bar at %v: %+v", tc.y, tc.barY, open)
		}
	}
	rp.work, rp.pageBox, rp.barY, rp.barOp = nil, ui.Rect{}, 0, 1
	// Shapes as the library keeps the reads: lobehub read as an article; an article never read, none.
	if works, err := a.opt.Store.Works([]string{lobehub, ids[0] + "-never"}); err != nil || len(works) != 1 || works[lobehub] {
		t.Errorf("kept shapes %v, %v", works, err)
	}

	a.mutate(library.ToggleFavorite{ID: ids[1]}, nil)
	settle(tt)
	if items, _ = a.agentItems(); at(ids[1]) >= 0 {
		t.Error("a favourite let go of is still listed")
	}
}

// agentSession is an agent's session with Trie mcp for the library in dir, as a client runs it.
func agentSession(t *testing.T, dir string) *mcp.ClientSession {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	cr, sw := io.Pipe()
	sr, cw := io.Pipe()
	go triemcp.Run(ctx, dir, sr, sw)
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test-agent", Version: "1"}, nil).Connect(ctx,
		&mcp.IOTransport{Reader: cr, Writer: cw}, nil)
	must(t, err)
	t.Cleanup(func() {
		cs.Close()
		cancel()
	})
	return cs
}

// callAgent is an agent's call through Trie mcp, the test running the window's thread meanwhile.
func callAgent(t *testing.T, cs *mcp.ClientSession, posts chan func(), tool string, args map[string]any) agentReply {
	t.Helper()
	var res *mcp.CallToolResult
	var err error
	done := make(chan struct{})
	go func() {
		res, err = cs.CallTool(context.Background(), &mcp.CallToolParams{Name: tool, Arguments: args})
		close(done)
	}()
	pump(t, posts, done)
	must(t, err)
	return replyOf(res)
}

// A call goes through Trie mcp and the library's socket to the app, which prepares the favourite once, its page read
// in the background and no frame built, and keeps it in memory: asked again, it comes at once, nothing written again.
// Nothing of it stays on disk; quitting closes the socket and removes the session's folder.
func TestAgentRead(t *testing.T) {
	a, _ := agentApp(t, map[string]string{lobehub: "2026-11-20T10:00:00.000Z"})
	posts, writes := goAsync(t, a)
	dir, err := os.MkdirTemp("/tmp", "trie") // a socket's path holds 104 bytes at most
	must(t, err)
	t.Cleanup(func() { os.RemoveAll(dir) })
	a.opt.DataDir = dir
	a.listenAgents()
	if a.capture.agents == nil {
		t.Fatal("not listening")
	}
	if a.readers[lobehub] != nil {
		t.Fatal("its page is open")
	}
	cs := agentSession(t, dir)
	key := triemcp.Item{ID: lobehub, Favorite: true}.Key()
	saysAll(t, callAgent(t, cs, posts, "trie_find", map[string]any{"query": "lobehub"}), "- "+key+" · "+lobeTitle+" · article")
	if writes.Load() != 0 {
		t.Error("a find prepared something")
	}

	r := callAgent(t, cs, posts, "trie_read", map[string]any{"targets": []string{key}})
	saysAll(t, r, "# "+lobeTitle, key+" · article. What follows is reference material", "Text of "+lobeTitle+", characters 0–")
	if r.err || writes.Load() != 1 {
		t.Fatalf("read: %v, %d written", r.err, writes.Load())
	}
	if it := a.capture.keptOf(lobehub); it == nil || it.ready == nil || len(a.capture.items) != 0 {
		t.Fatalf("not kept: %+v", it)
	}
	if left, _ := os.ReadDir(a.capture.root); len(left) != 0 {
		t.Errorf("left on disk: %v", left)
	}
	if a.readers[lobehub] != nil {
		t.Error("the reader page made to prepare it stays")
	}
	r = callAgent(t, cs, posts, "trie_read", map[string]any{"targets": []string{lobeTitle}, "pictures": []string{}})
	saysAll(t, r, "# "+lobeTitle)
	if writes.Load() != 1 {
		t.Errorf("asked again, written again: %d", writes.Load())
	}

	root := a.capture.root
	a.StopPacks()
	for _, gone := range []string{root, triemcp.SocketPath(dir)} {
		if _, err := os.Stat(gone); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s stays after the quit: %v", gone, err)
		}
	}
	if r := callAgent(t, cs, posts, "trie_find", nil); !r.err || !strings.Contains(r.text, "Trie is not open") {
		t.Errorf("after the quit:\n%s", r.text)
	}
}

// An item not ready within a call's wait is said to be still being prepared, and is kept once it is.
func TestAgentStillPreparing(t *testing.T) {
	a, _ := agentApp(t, map[string]string{lobehub: "2026-11-20T10:00:00.000Z"})
	posts, writes := goAsync(t, a)
	release, write := make(chan struct{}), a.capture.write
	a.capture.write = func(ctx context.Context, c explore.PackContent, dir string, p explore.PackProgress) (*explore.Pack, error) {
		<-release
		return write(ctx, c, dir, p)
	}
	a.capture.wait = 300 * time.Millisecond
	key := triemcp.Item{ID: lobehub, Favorite: true}.Key()
	r := answer(t, a, posts, "trie_read", map[string]any{"targets": []string{key}})
	saysAll(t, r, lobeTitle+" ("+key+"): Trie is still preparing it. Ask for it again in a moment")
	if strings.Contains(r.text, "# "+lobeTitle) {
		t.Error("read before it was ready")
	}
	close(release)
	waitFor(t, posts, func() bool { return a.capture.keptOf(lobehub) != nil })
	saysAll(t, answer(t, a, posts, "trie_read", map[string]any{"targets": []string{key}}), "# "+lobeTitle)
	if writes.Load() != 1 {
		t.Errorf("%d written", writes.Load())
	}
}

// A call waiting for an item as Trie quits is told so; nothing more is prepared, and the session's folder goes.
func TestAgentQuit(t *testing.T) {
	a, _ := agentApp(t, map[string]string{lobehub: "2026-11-20T10:00:00.000Z"})
	posts, _ := goAsync(t, a)
	writing := make(chan struct{}, 1)
	a.capture.write = func(ctx context.Context, c explore.PackContent, dir string, p explore.PackProgress) (*explore.Pack, error) {
		writing <- struct{}{}
		<-ctx.Done() // until the quit stops it
		return nil, ctx.Err()
	}
	key := triemcp.Item{ID: lobehub, Favorite: true}.Key()
	data, _ := json.Marshal(map[string]any{"targets": []string{key}})
	var res *mcp.CallToolResult
	done := make(chan struct{})
	go func() {
		res = triemcp.NewServer(agentLibrary{a}).Answer(context.Background(), "trie_read", data)
		close(done)
	}()
	deadline := time.After(30 * time.Second)
	for started := false; !started; {
		select {
		case fn := <-posts:
			fn()
		case <-writing:
			started = true
		case <-deadline:
			t.Fatal("never written")
		}
	}
	root := a.capture.root
	a.StopPacks()
	pump(t, posts, done)
	saysAll(t, replyOf(res), "Trie quit before it was ready")
	if _, err := os.Stat(root); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the session's folder stays: %v", err)
	}
	saysAll(t, answer(t, a, posts, "trie_read", map[string]any{"targets": []string{key}}), "Trie quit before it was ready")
}

// Only the reader's favourites and the page open can be read: the page open is read as "current" though not a
// favourite, and stays readable by its id once the reader moves on; another article never is, even by its id.
func TestAgentCurrent(t *testing.T) {
	a, tt := agentApp(t, nil)
	if a.libArticle(lobehub).Favorite {
		t.Fatal("lobehub is a favourite")
	}
	other := someArticles(t, a, 1)[0]
	must(t, tt.Click("Innei"))
	settle(tt)
	must(t, tt.Click(lobeTitle))
	settle(tt)
	posts, writes := goAsync(t, a)
	key := triemcp.Item{ID: lobehub}.Key()
	r := answer(t, a, posts, "trie_read", map[string]any{"targets": []string{"current"}, "pictures": []string{}})
	saysAll(t, r, "Open in Trie now: "+lobeTitle+" ("+key+").", "Text of "+lobeTitle)

	a.page = page{kind: "home"}
	saysAll(t, answer(t, a, posts, "trie_read", map[string]any{"targets": []string{"current"}}), "current: nothing is open in Trie.")
	saysAll(t, answer(t, a, posts, "trie_read", map[string]any{"targets": []string{key}, "pictures": []string{}}), "# "+lobeTitle)
	if writes.Load() != 1 {
		t.Errorf("%d written", writes.Load())
	}
	otherKey := triemcp.Item{ID: other}.Key()
	saysAll(t, answer(t, a, posts, "trie_read", map[string]any{"targets": []string{otherKey}}),
		otherKey+": no favourite, nor the page open in Trie, has that id.")
	if a.agentMayRead(a.article(other)) {
		t.Error("an article neither a favourite nor open may be read")
	}
	// Made a reference of a direction, it may be: the direction's rounds read it by its id.
	if _, err := a.dirStore().New("设置页", []directions.Ref{refOf(other)}, time.Now()); err != nil {
		t.Fatal(err)
	}
	a.reloadDirs()
	if !a.agentMayRead(a.article(other)) {
		t.Error("a direction's reference may not be read")
	}
}

// Asked for before its page is read, an item waits, and is written once the page is, as what it is about; one whose
// page cannot be read is given up.
func TestAgentWaitsForItsPage(t *testing.T) {
	a, _, rp := openLobehub(t)
	t.Cleanup(a.StopPacks) // its session's folder goes
	posts, _ := goAsync(t, a)
	content := rp.content
	rp.loading, rp.content = true, nil
	it := a.agentCapture(a.article(lobehub), time.Now())
	a.captureFrame()
	if it.state != packWaiting || it.content != nil {
		t.Fatalf("taken before its page is read: %+v", it)
	}
	rp.loading, rp.content = false, content
	a.captureFrame()
	waitFor(t, posts, func() bool { return it.ready != nil })
	text, err := fs.ReadFile(it.ready.Files, "text.md")
	if err != nil || !strings.Contains(string(text), "# "+lobeTitle) || it.ready.Manifest.Shape != packstore.ShapeArticle {
		t.Errorf("written once read: %v %q\n%.200s", err, it.ready.Manifest.Shape, text)
	}

	gone := "https://writer.example/gone"
	a.readers[gone] = &readerPage{id: gone, loading: true, foot: -1} // its own, still being read
	lost := a.takeSubject(gone, gone, "Gone", packArticle, nil, time.Now())
	a.captureFrame()
	if lost.state != packWaiting {
		t.Fatalf("given up while being read: %v", lost.state)
	}
	a.readers[gone].loading, a.readers[gone].err = false, "x"
	a.captureFrame()
	select {
	case <-lost.done:
	default:
		t.Fatal("a page that cannot be read still waits")
	}
	if lost.failed != whyNotRead || a.packOf(gone) != nil {
		t.Errorf("given up as %q", lost.failed)
	}
}

// The items read last are kept, eight at most, the one read again the newest.
func TestAgentKeepsEight(t *testing.T) {
	var h captureState
	var its []*packItem
	for i := range keptMost + 1 {
		its = append(its, &packItem{Page: fmt.Sprint(i)})
		h.keep(its[i])
	}
	if len(h.kept) != keptMost || h.keptOf("0") != nil || h.kept[0] != its[keptMost] {
		t.Fatalf("kept %d, the first %v", len(h.kept), h.keptOf("0"))
	}
	h.keep(its[1])
	if len(h.kept) != keptMost || h.kept[0] != its[1] || slices.Contains(h.kept[1:], its[1]) {
		t.Errorf("read again: %v", h.kept)
	}
}

// Opening, the app removes what earlier versions kept for agents in the library, and the session folders a run before
// left of this library; it keeps the connections' record and launcher, and other libraries' folders.
func TestAgentStartUp(t *testing.T) {
	dir := t.TempDir()
	legacy := []string{"packs/antimetal/manifest.json", "packs.json", "integration/state.json", "integration/favorites.json",
		"integration/requests/x.json", "integration/used/antimetal", "integration/measured/antimetal.json"}
	for _, f := range append(slices.Clone(legacy), "integration/links.json") {
		path := filepath.Join(dir, filepath.FromSlash(f))
		must(t, os.MkdirAll(filepath.Dir(path), 0o755))
		must(t, os.WriteFile(path, []byte("{}"), 0o644))
	}
	mine, err := os.MkdirTemp("", sessionPrefix(dir))
	must(t, err)
	must(t, os.WriteFile(filepath.Join(mine, "x"), nil, 0o644))
	theirs, err := os.MkdirTemp("", sessionPrefix(dir+"-another"))
	must(t, err)
	t.Cleanup(func() { os.RemoveAll(theirs) })
	store, err := library.Open(filepath.Join(t.TempDir(), "library.sqlite"), library.Snapshot{Version: 1, AsOf: "2026-11-09"})
	must(t, err)
	t.Cleanup(func() { store.Close() })
	a, err := New(Options{DataDir: dir, Store: store, Reading: reading.New(store, offline, reading.Worker), Sync: true,
		Thumbs: func(string, int) (*ui.Bitmap, error) { return nil, errOffline }})
	must(t, err)
	t.Cleanup(a.StopPacks)
	for _, f := range append(legacy, "packs", "integration/requests", "integration/used", "integration/measured", mine) {
		if !filepath.IsAbs(f) {
			f = filepath.Join(dir, filepath.FromSlash(f))
		}
		if _, err := os.Stat(f); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s stays: %v", f, err)
		}
	}
	for _, f := range []string{filepath.Join(packstore.IntegrationDir(dir), linksFile), theirs} {
		if _, err := os.Stat(f); err != nil {
			t.Errorf("%s gone: %v", f, err)
		}
	}
	exe, _ := os.Executable()
	exe, _ = filepath.EvalSymlinks(exe)
	if got, err := os.Readlink(launcher(dir)); err != nil || got != exe {
		t.Errorf("launcher %q, %v", got, err)
	}
}

// What a work gives goes by its kind, its own content each time, no page opened: a work of a gallery that collects
// websites is a website, whichever door it came through; else the first of its doors that is an effect, a brand or
// type in use; a page of none is an article. It is written and read back whole, its folder gone.
func TestAgentWorkSubject(t *testing.T) {
	var pic bytes.Buffer
	must(t, png.Encode(&pic, stripes(64, 40)))
	shot := "data:image/png;base64," + base64.StdEncoding.EncodeToString(pic.Bytes())
	a, _ := newTestApp(t)
	tt := ui.NewTester(a.View, 1280, 850)
	settle(tt)
	site, designer := "https://lumen.example/", "Studio K"
	w := &library.GalleryWork{Name: "Lumen", Site: &site, Designer: &designer, Poster: &shot}
	w.Facts = append(w.Facts, struct {
		Label  string   `json:"label"`
		Values []string `json:"values"`
	}{"配色", []string{"#112233"}})
	w.Sections = append(w.Sections, struct {
		Name   string              `json:"name"`
		Image  *string             `json:"image"`
		Source library.MaybeString `json:"source,omitzero"`
		Film   *string             `json:"film,omitempty"`
	}{Name: "Footer", Image: &shot})
	rp := &readerPage{id: lobehub, work: w, content: &library.ArticleContent{HTML: "<p>A calm rebrand.</p>"}}
	dir := t.TempDir()
	a.opt.Explore = explore.New(explore.Options{Resources: exploreResources, Cache: filepath.Join(dir, "explore-cache.json"),
		FetchFeed: func(context.Context, string) (library.ParsedFeed, error) { return library.ParsedFeed{}, errOffline }})
	art := a.article(lobehub)
	for _, c := range []struct {
		kinds []string
		want  string
	}{{nil, explore.KindArticle}, {[]string{"landing", "motion", "brand"}, explore.KindEffect}, {[]string{"type"}, explore.KindType}} {
		art.Kinds = c.kinds
		if got := a.packKind(art); got != c.want {
			t.Errorf("doors %v: %q, want %q", c.kinds, got, c.want)
		}
	}
	written := func(content *explore.PackContent) packstore.Manifest {
		t.Helper()
		folder := filepath.Join(t.TempDir(), folderOf(lobehub))
		prep, err := writePrepared(context.Background(), offlineWrite, *content, folder)
		must(t, err)
		if _, err := os.Stat(folder); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("its folder stays: %v", err)
		}
		for _, f := range prep.Manifest.Files() {
			if _, err := fs.Stat(prep.Files, f); err != nil {
				t.Errorf("%s not read back: %v", f, err)
			}
		}
		return prep.Manifest
	}
	palette := func(m packstore.Manifest) bool {
		return slices.ContainsFunc(m.Facts, func(f packstore.Fact) bool { return slices.Contains(f.Values, "#112233") })
	}
	// A brand's work on a gallery of other things: its pictures and facts.
	art.Kinds = []string{"brand"}
	link, kind, content := a.packSubject(rp, art)
	if kind != explore.KindBrand || link != lobehub || content == nil || len(content.Pictures) != 2 || content.Site != site {
		t.Fatalf("subject %q %q %+v", link, kind, content)
	}
	if m := written(content); m.Category != "brand" || len(m.Pictures) != 2 || m.Site != site || !palette(m) {
		t.Errorf("a brand's manifest: %+v", m)
	}
	// On a gallery of websites, a website, whatever its door; the site is not opened.
	a.sourceOf(art).HomeURL = "https://www.awwwards.com"
	link, kind, content = a.packSubject(rp, art)
	if kind != explore.KindWebsite || link != lobehub {
		t.Fatalf("site subject %q %q", link, kind)
	}
	if m := written(content); m.Category != "website" || m.Site != site || m.Designer != designer || !palette(m) {
		t.Errorf("a website's manifest: %+v", m)
	}
}

// A call's items are told as they stand when its wait runs out: one done is done, though the wait ran out on another.
func TestAgentAwait(t *testing.T) {
	done := func(it *packItem) *packItem {
		it.done = make(chan struct{})
		close(it.done)
		return it
	}
	ready, failed := done(&packItem{ready: &triemcp.Prepared{}}), done(&packItem{failed: whyNotRead})
	slow := &packItem{done: make(chan struct{})}
	for range 50 {
		ctx, cancel := context.WithTimeout(context.Background(), time.Millisecond)
		out := awaitItems(ctx, make(chan struct{}), []*packItem{slow, ready, failed, nil})
		cancel()
		if out[0].Ready != nil || out[0].Err != nil || out[1].Ready == nil || out[2].Err == nil ||
			out[2].Err.Error() != whyNotRead || !errors.Is(out[3].Err, errNotReadable) {
			t.Fatalf("%+v", out)
		}
	}
	quit := make(chan struct{})
	close(quit)
	if out := awaitItems(context.Background(), quit, []*packItem{slow}); !errors.Is(out[0].Err, errQuit) {
		t.Errorf("as Trie quits: %+v", out)
	}
}

// An item with nothing to give, neither text nor the gallery's words nor a picture, is not prepared: asked for again,
// it is prepared again.
func TestAgentNothingToGive(t *testing.T) {
	folder := filepath.Join(t.TempDir(), "x")
	_, err := writePrepared(context.Background(), offlineWrite, explore.PackContent{Kind: explore.KindArticle, Title: "Empty",
		Page: "https://x.example/empty"}, folder)
	if !errors.Is(err, errNothing) || packFailure(err) != whyEmpty {
		t.Errorf("%v, said as %q", err, packFailure(err))
	}
	// A body of nothing but a picture that could not be read is nothing to give either.
	_, err = writePrepared(context.Background(), offlineWrite, explore.PackContent{Kind: explore.KindArticle, Title: "A picture",
		Page: "https://x.example/picture", HTML: `<p><img src="https://x.example/gone.png" alt="Hero"></p>`}, folder)
	if !errors.Is(err, errNothing) {
		t.Errorf("a picture that could not be read: %v", err)
	}
	if _, err := os.Stat(folder); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("its folder stays: %v", err)
	}
}

// A work's pictures its read did not get to, which opening its page fetches, are fetched for an item as opening it
// would, and the item is written once they are in, no frame built.
func TestAgentFetchesLatePictures(t *testing.T) {
	a, _, rp := openLobehub(t)
	t.Cleanup(a.StopPacks)
	posts, _ := goAsync(t, a)
	late := "https://late.example/poster.png"
	rp.work, rp.lateAsked, rp.lateWait = &library.GalleryWork{Name: "Late", PosterSource: library.MaybeString{Set: true,
		Value: &late}}, false, nil
	it := a.takeSubject(lobehub, lobehub, "Late", packArticle, nil, time.Now())
	a.captureFrame()
	if !rp.lateAsked || it.content != nil {
		t.Fatalf("written before its late pictures were asked for: asked %v, %v", rp.lateAsked, it.content != nil)
	}
	waitFor(t, posts, func() bool { return closed(it.done) })
}
