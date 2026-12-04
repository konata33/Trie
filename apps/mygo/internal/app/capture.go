package app

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"io/fs"
	"log"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"trie/internal/explore"
	"trie/internal/library"
	"trie/internal/packstore"
	"trie/internal/triemcp"
)

// 交给 AI (HANDOFF.md): a reader's agent asks the app, through Trie mcp, for a favourite or the page open
// (capture_agents.go). The app prepares it from the library on the spot, one page at a time, the others waiting, out
// of sight: it writes it into a folder of this session's, reads back what its manifest names and deletes the folder at
// once, and keeps the items read last in memory for the agent's next asks. Nothing of it stays on disk.

type packState uint8

const (
	packWaiting packState = iota
	packTaking
	packTaken
	packFailed
)

const (
	// keptMost is how many prepared items stay in memory, read most recently first.
	// ponytail: a pack holds up to 12 MB, so eight hold up to about 100 MB in the worst case; measure before raising it.
	keptMost = 8
	// readyWait is how long a call waits for the items it asks for; one not ready by then is still being prepared.
	readyWait = 40 * time.Second
)

// packItem is one page prepared for the reader's agents, or being prepared.
type packItem struct {
	ID      string // its folder's name in the session's folder, while it is written (folderOf)
	URL     string // the page it is written from
	Page    string // the article it is of
	Name    string
	Created time.Time
	// Kind is packArticle until its page is read, then what packSubject says it is (capture_content.go).
	Kind    string
	content *explore.PackContent // what it is written from, once its page is read

	state  packState
	failed string // why it was not prepared, as an agent is told (whyNotRead…)
	cancel context.CancelFunc
	gone   bool // abandoned as the app quits
	// again: its page, once read, is read again as opening it would (readAgain) before it is written, so that a work
	// kept from its feed's card is written as the gallery's whole entry.
	again bool
	// ownReader: its reader page was made to prepare it, and goes once it is prepared, unless the reader opened it.
	ownReader bool
	ready     *triemcp.Prepared // its files and manifest, once prepared
	done      chan struct{}     // closed once it is prepared or given up
}

// captureState is the agents' side of the app: the items being prepared and those kept, where they are written, and
// the socket the reader's agents reach the app through.
type captureState struct {
	items []*packItem // being prepared or waiting their turn, newest first
	kept  []*packItem // prepared, read most recently first, at most keptMost
	// read are the articles the reader's agents read since Trie opened, by id, in the order first read: readable again
	// though their material is no longer kept (agentMayRead).
	read  []string
	root  string // this session's folder for the packs being written; "" until the first
	write func(ctx context.Context, c explore.PackContent, dir string, progress explore.PackProgress) (*explore.Pack, error)
	wait  time.Duration // how long a call waits for its items: readyWait, shorter in tests
	// agents is the socket's listener, nil without a library folder or when it cannot be opened; quit is closed, once,
	// as the app quits.
	agents  net.Listener
	quit    chan struct{}
	stopped bool
	// links are the settings' rows of agents (connect.go); changes the changes to the agents' registrations, which go on
	// and are kept whether or not a panel shows them.
	links   agentLinks
	changes linkChanges
}

// startAgents readies the agents' side as the app opens: what earlier versions kept for agents in the library's
// folder goes, and so do the session folders an earlier run left; the connections' launcher is kept up (connect.go)
// and the socket opened. In tests (Sync) nothing listens unless a test asks (listenAgents).
func (a *App) startAgents() {
	h := &a.capture
	h.write, h.wait, h.quit = explore.WriteContentPack, readyWait, make(chan struct{})
	if a.opt.DataDir == "" {
		return
	}
	lib := a.opt.DataDir
	clearLeft(lib) // at once, before a call can make this session's folder
	a.do(func() func() {
		if err := keepLauncher(launcher(lib)); err != nil {
			log.Print("trie: the reader's agents cannot start Trie: ", err)
		}
		forgetPacks(lib)
		return nil
	})
	a.loadLinks()
	if !a.opt.Sync {
		a.listenAgents()
	}
}

// listenAgents opens the socket the reader's agents reach the app through, and answers them.
func (a *App) listenAgents() {
	l, err := triemcp.Listen(a.opt.DataDir)
	if err != nil {
		log.Print("trie: the reader's agents cannot reach this library: ", err)
		return
	}
	a.capture.agents = l
	go triemcp.Serve(l, triemcp.NewServer(agentLibrary{a}))
}

// forgetPacks removes what earlier versions kept for agents in the library's folder: the packs, their list, and the
// files the app and Trie mcp told each other through. links.json and the launcher stay (connect.go).
// ponytail: drop this after a release or two, once no library holds them.
func forgetPacks(lib string) {
	for _, name := range []string{"packs", "packs.json"} {
		os.RemoveAll(filepath.Join(lib, name))
	}
	in := packstore.IntegrationDir(lib)
	for _, name := range []string{"state.json", "favorites.json", "requests", "used", "measured"} {
		os.RemoveAll(filepath.Join(in, name))
	}
}

// sessionPrefix starts the names of the folders the library lib's sessions write packs in, in the temporary folder: no
// other library's, nor anything else's.
func sessionPrefix(lib string) string {
	sum := sha1.Sum([]byte(filepath.Clean(lib)))
	return "trie-" + hex.EncodeToString(sum[:16]) + "-"
}

// clearLeft removes the session folders of library lib that an earlier run left, as one that did not quit leaves its
// own; a Trie with another library beside it has folders of another prefix.
func clearLeft(lib string) {
	left, _ := filepath.Glob(filepath.Join(os.TempDir(), sessionPrefix(lib)+"*"))
	for _, d := range left {
		os.RemoveAll(d)
	}
}

// sessionDir is this session's folder for the packs being written, made the first time one is.
func (a *App) sessionDir() (string, error) {
	h := &a.capture
	if h.root == "" {
		dir, err := os.MkdirTemp("", sessionPrefix(a.opt.DataDir))
		if err != nil {
			return "", err
		}
		h.root = dir
	}
	return h.root, nil
}

// StopPacks abandons the items being prepared and those waiting as the app quits, answers the calls waiting for them,
// closes the agents' socket and removes the session's folder.
func (a *App) StopPacks() {
	h := &a.capture
	if h.stopped || h.quit == nil {
		return
	}
	h.stopped = true
	if h.agents != nil {
		h.agents.Close()
		h.agents = nil
	}
	close(h.quit)
	for _, it := range h.items {
		it.gone = true
		if it.cancel != nil {
			it.cancel() // its writer stops, and packTaken closes it
		} else {
			close(it.done)
		}
	}
	h.items = nil
	if h.root != "" {
		os.RemoveAll(h.root)
	}
}

// packOf is the item being prepared of article id, nil for none.
func (a *App) packOf(id string) *packItem {
	for _, it := range a.capture.items {
		if it.Page == id {
			return it
		}
	}
	return nil
}

// keptOf is the prepared item of article id kept in memory, nil for none.
func (h *captureState) keptOf(id string) *packItem {
	for _, it := range h.kept {
		if it.Page == id {
			return it
		}
	}
	return nil
}

// remember keeps that article id was read since Trie opened.
func (h *captureState) remember(id string) {
	if !slices.Contains(h.read, id) {
		h.read = append(h.read, id)
	}
}

// keep has it be the item read most recently; the oldest beyond keptMost are forgotten, their material, not that they
// were read.
func (h *captureState) keep(it *packItem) {
	h.remember(it.Page)
	h.kept = slices.DeleteFunc(h.kept, func(o *packItem) bool { return o == it || o.Page == it.Page })
	h.kept = append([]*packItem{it}, h.kept...)
	if len(h.kept) > keptMost {
		clear(h.kept[keptMost:])
		h.kept = h.kept[:keptMost]
	}
}

// folderOf is the folder an item of article id is written in, inside the session's folder: the id hashed, so that no
// title or address a feed gives can name a path (an item of an article is prepared one at a time).
func folderOf(id string) string {
	sum := sha1.Sum([]byte(id))
	return hex.EncodeToString(sum[:8])
}

// packTarget is the address a work or article stands at, its own site or its
// page, which its pack's name falls back on (packSubject says what is taken). name is the work's, or the
// article's title, so that two pieces by one writer tell apart; else the site's.
func (a *App) packTarget(rp *readerPage, art *library.Article) (link, name string) {
	link = art.URL
	if w := rp.work; w != nil {
		if w.Site != nil && strings.TrimSpace(*w.Site) != "" {
			link = *w.Site
		}
		if w.Name != "" {
			return link, w.Name
		}
	} else if t := strings.TrimSpace(art.Title); t != "" {
		return link, t
	} else if src := a.sourceOf(art); src != nil && nameOf(src) != "" {
		return link, nameOf(src)
	}
	if u, err := url.Parse(link); err == nil && u.Hostname() != "" {
		return link, strings.TrimPrefix(u.Hostname(), "www.")
	}
	return link, link
}

// takeSubject prepares page (an article's ID) at link, named name, as a pack of kind, written from content (nil until
// its page is read); it waits for the packs before it.
func (a *App) takeSubject(page, link, name, kind string, content *explore.PackContent, now time.Time) *packItem {
	h := &a.capture
	it := &packItem{ID: folderOf(page), URL: link, Page: page, Name: name, Created: now, Kind: kind,
		content: content, done: make(chan struct{})}
	h.items = append([]*packItem{it}, h.items...)
	a.nextPack()
	return it
}

// nextPack starts writing the oldest item waiting whose page is read, while none is being written.
func (a *App) nextPack() {
	h := &a.capture
	if h.stopped {
		return // quitting: its folder is gone
	}
	var it *packItem
	for _, o := range h.items {
		switch o.state {
		case packTaking:
			return
		case packWaiting:
			if o.content != nil { // one without waits for its page to be read (fillPack)
				it = o
			}
		}
	}
	if it == nil {
		return
	}
	root, err := a.sessionDir()
	if err != nil {
		a.packTaken(it, nil, err)
		return
	}
	it.state = packTaking
	ctx, cancel := context.WithCancel(bg)
	it.cancel = cancel
	write, content, dir := h.write, *it.content, filepath.Join(root, it.ID)
	it.content = nil // the writer's now: kept, the item holds its pack alone, not the page's body and films
	a.do(func() func() {
		prep, err := writePrepared(ctx, write, content, dir)
		return func() { a.packTaken(it, prep, err) }
	})
}

// errNothing is a pack that holds nothing to give: no text, no gallery's words, no picture, no still.
var errNothing = errors.New("nothing of it could be read")

// writePrepared writes content as a pack into dir, reads what its manifest names back into memory, and removes dir;
// one that holds nothing to give fails, to be prepared again when it is asked for again (HANDOFF.md 失败与缺失).
func writePrepared(ctx context.Context, write func(context.Context, explore.PackContent, string, explore.PackProgress) (*explore.Pack, error),
	content explore.PackContent, dir string) (*triemcp.Prepared, error) {
	defer func() {
		os.RemoveAll(dir)
		if ctx.Err() != nil {
			os.Remove(filepath.Dir(dir)) // quitting (StopPacks): the session's folder goes as its last write ends
		}
	}()
	if _, err := write(ctx, content, dir, nil); err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	m, err := packstore.ReadManifest(root.FS())
	if err != nil {
		return nil, err
	}
	files := triemcp.Files{}
	for _, f := range m.Files() {
		if data, err := fs.ReadFile(root.FS(), f); err == nil { // one gone is said not to be readable when asked for
			files[f] = data
		}
	}
	text := m.Words != "" || m.Text != nil && files[m.Text.File] != nil
	pictures := slices.ContainsFunc(m.Files(), func(f string) bool { return files[f] != nil && (m.Text == nil || f != m.Text.File) })
	if !text && !pictures {
		return nil, errNothing
	}
	return &triemcp.Prepared{Files: files, Manifest: m}, nil
}

// packTaken takes what writing it came to, and starts the next.
func (a *App) packTaken(it *packItem, prep *triemcp.Prepared, err error) {
	h := &a.capture
	it.cancel = nil
	switch {
	case it.gone:
		close(it.done)
	case err != nil:
		a.dropItem(it, packFailure(err))
		return
	default:
		h.items = slices.DeleteFunc(h.items, func(o *packItem) bool { return o == it })
		it.state, it.ready = packTaken, prep
		h.keep(it)
		close(it.done)
		a.letReaderGo(it)
	}
	a.nextPack()
}

// dropItem gives up it, which could not be prepared for why, as an agent is told; the next is started.
func (a *App) dropItem(it *packItem, why string) {
	h := &a.capture
	h.items = slices.DeleteFunc(h.items, func(o *packItem) bool { return o == it })
	it.state, it.failed = packFailed, why
	close(it.done)
	a.letReaderGo(it)
	a.nextPack()
}

// letReaderGo forgets the reader page made to prepare it, its body, pictures and recording, unless the reader has it
// open: what an agent reads of it is the item's now, and the items kept are few (keptMost).
func (a *App) letReaderGo(it *packItem) {
	rp := a.readers[it.Page]
	if !it.ownReader || rp == nil || !rp.left || a.viewer.rp == rp || a.page.kind == "reader" && a.page.id == it.Page {
		return
	}
	delete(a.readers, it.Page)
}

// packFailure is why a pack was not written, as an agent is told.
func packFailure(err error) string {
	switch s := err.Error(); {
	case errors.Is(err, errNothing):
		return whyEmpty
	case strings.Contains(s, "did not load"):
		return whyNotRead
	case strings.Contains(s, "answered"):
		return whyRefused
	}
	return whyFailed
}

// pageRead tells whether the reader has rp's page: its article's content or its work, as read, with none of the
// work's pictures still on their way (workLate), so that the pack takes them as the page has them rather than reading
// them again.
func pageRead(rp *readerPage) bool {
	return !rp.loading && !rp.behind && (rp.content != nil || rp.work != nil) && len(rp.lateWait) == 0
}

// captureFrame is the agents' part of each frame: items asked for before their page was read are filled once it is.
// Nothing of it shows.
func (a *App) captureFrame() {
	for _, it := range slices.Clone(a.capture.items) {
		a.fillPack(it)
	}
}
