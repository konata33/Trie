package app

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/egoist/mygo/ui"

	"trie/internal/library"
	"trie/internal/locales"
)

// emptyApp is the app on an empty library of its own, under less motion.
func emptyApp(t *testing.T) *App {
	t.Helper()
	dir := t.TempDir()
	store, err := library.Open(filepath.Join(dir, "library.sqlite"), library.Snapshot{Version: 1, AsOf: "2026-11-09"})
	must(t, err)
	t.Cleanup(func() { store.Close() })
	a, err := New(Options{DataDir: dir, Store: store, Sync: true})
	must(t, err)
	a.Reduce = true
	return a
}

// dirBytes is what walkDisk counts at or under path, all kinds together; -1 for what cannot be read.
func dirBytes(path string) int64 {
	var n int64
	if err := walkDisk(path, func(_ string, b int64) { n += b }); err != nil {
		return -1
	}
	return n
}

// libraryOf is a library folder holding files of the sizes given, by their paths in it.
func libraryOf(t *testing.T, files map[string]int) string {
	t.Helper()
	dir := t.TempDir()
	for name, size := range files {
		p := filepath.Join(dir, name)
		must(t, os.MkdirAll(filepath.Dir(p), 0o755))
		must(t, os.WriteFile(p, make([]byte, size), 0o644))
	}
	return dir
}

// That the first-run panel was seen is on disk as soon as it is kept: a process that ends at once does not lose it.
func TestWelcomeSeenWrittenAtOnce(t *testing.T) {
	const data = "TRIE_TEST_WELCOMED_DIR"
	if dir := os.Getenv(data); dir != "" {
		a := &App{opt: Options{DataDir: dir}}
		a.setWelcomed()
		os.Exit(0)
	}
	dir := t.TempDir()
	cmd := exec.Command(os.Args[0], "-test.run=^TestWelcomeSeenWrittenAtOnce$")
	cmd.Env = append(os.Environ(), data+"="+dir, "GOMAXPROCS=1")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if !readPrefs(dir).Welcomed {
		t.Fatal("the process ended before the panel was kept as seen")
	}
}

// When that the panel was seen cannot be written, the panel closes, the notice says so, and the panel shows again as
// the library next opens.
func TestWelcomeSeenNotWrittenSaysSo(t *testing.T) {
	fakeAgents(t)
	a := emptyApp(t)
	path := filepath.Join(a.opt.DataDir, prefsFile)
	must(t, os.Mkdir(path, 0o755)) // a folder where prefs.json goes: it cannot be replaced
	must(t, os.WriteFile(filepath.Join(path, "block"), nil, 0o644))
	a.opt.SetLocale = func(string) {}
	tt := ui.NewTester(a.View, 1280, 850)
	tt.Frame()
	must(t, tt.Click(locales.WelcomeSkip()))
	tt.Frame()
	if a.layers.welcome.showing() || a.prefs.Welcomed || a.errText != locales.WelcomeNotSaved() {
		t.Fatalf("Skip that could not be kept: showing %v, welcomed %v, notice %q", a.layers.welcome.showing(), a.prefs.Welcomed, a.errText)
	}
	a.prefs, a.layers.asked, a.layers.welcome = readPrefs(a.opt.DataDir), false, nil // the library opened again
	tt.Frame()
	if !a.layers.welcome.showing() {
		t.Fatal("the panel did not show again")
	}
}

// Keeping the panel as seen changes only what this version knows of prefs.json: a later version's keys stay.
func TestPrefsKeepOtherKeys(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, prefsFile)
	must(t, os.WriteFile(path, []byte(`{"welcomed":false,"futurePreference":{"font":125}}`), 0o644))
	a := &App{opt: Options{DataDir: dir}, prefs: readPrefs(dir)}
	a.setWelcomed()
	data, err := os.ReadFile(path)
	must(t, err)
	var kept struct {
		Welcomed bool
		Future   *struct{ Font int } `json:"futurePreference"`
	}
	must(t, json.Unmarshal(data, &kept))
	if !kept.Welcomed || kept.Future == nil || kept.Future.Font != 125 {
		t.Fatalf("prefs.json became %s", data)
	}
}

// On an author's page, Return opens what the cursor is on among the articles shown, the first when the search has
// left the cursor's out.
func TestAuthorReturnOpensShownArticle(t *testing.T) {
	fakeAgents(t)
	a := emptyApp(t)
	a.opt.Thumbs = func(string, int) (*ui.Bitmap, error) { return nil, errOffline }
	x := library.Article{ArticleSnapshot: library.ArticleSnapshot{ID: "old", URL: "https://example.org/old", Title: "Previous article", SourceID: "writer"}}
	y := library.Article{ArticleSnapshot: library.ArticleSnapshot{ID: "match", URL: "https://example.org/match", Title: "Filtered article", SourceID: "writer"}}
	a.lib.Articles = []library.Article{x, y}
	a.authors = []*author{{src: &library.Source{SourceSnapshot: library.SourceSnapshot{ID: "writer", HomeURL: "https://example.org"}, DisplayName: "Writer"},
		arts: []*library.Article{&a.lib.Articles[0], &a.lib.Articles[1]}}}
	a.page = page{"author", "writer"}
	a.readerOf("old").err, a.readerOf("match").err = "offline", "offline"
	tt := ui.NewTester(a.View, 1280, 850)
	tt.Frame()
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if l := a.list("writer"); l.cursor != "old" {
		t.Fatalf("Down did not select the first article: %q", l.cursor)
	}
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Frame()
	tt.Type("Filtered")
	tt.Frame()
	tt.ClickAt(1120, 720) // the page, out of the search field
	tt.Frame()
	if tt.HasText("Previous article") || tt.Focused(locales.AuthorSearchLabel()) {
		t.Fatalf("the search did not leave the cursor's article out, or kept the keys: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if a.page != (page{"reader", "match"}) {
		t.Fatalf("Return opened %+v, not the one article shown", a.page)
	}
}

// Disconnected from the keys in the first-run panel, the keys go back to 连接, as in 集成: Return does not close it.
func TestWelcomeDisconnectFocusesConnect(t *testing.T) {
	fakeAgents(t)
	a := emptyApp(t)
	tt := ui.NewTester(a.View, 1280, 850)
	tt.Frame()
	a.openWelcome()
	a.layers.welcome.step = 1
	a.capture.links = agentLinks{asked: true, state: map[string]linkState{"claude": linkOn, "codex": linkMissing}}
	tt.Frame()
	tt.Key(0, ui.KeyTab)
	tt.Frame()
	if !tt.Focused(locales.ConnectMore("Claude Code")) {
		t.Fatal("Tab did not reach the connected agent's ···")
	}
	// What a Disconnect pressed from the keys leaves, without a command run.
	a.capture.links.refocus = "connect"
	a.capture.links.state["claude"] = linkOff
	tt.Frame()
	if !tt.Focused(locales.ConnectButton()) || a.capture.links.refocus != "" {
		t.Fatalf("the keys did not go back to 连接 (pending %q)", a.capture.links.refocus)
	}
}

// Until the agents are read, the first-run panel and 集成 say they are being looked for: no agent is listed, nothing
// is offered to connect. Read, those on this Mac are listed and 连接 connects them.
func TestWelcomeWaitsForDetection(t *testing.T) {
	fakeAgents(t, "claude")
	a := emptyApp(t)
	tt := ui.NewTester(a.View, 1280, 850)
	tt.Frame()
	a.openWelcome()
	tt.Frame()
	var pending []func()
	a.opt.Post = func(fn func()) { pending = append(pending, fn) }
	must(t, tt.Click(locales.WelcomeContinue()))
	tt.Frame()
	if len(pending) != len(agentKinds) {
		t.Fatalf("%d readings on their way, want %d", len(pending), len(agentKinds))
	}
	for _, s := range []string{"Claude Code", "Codex", locales.ConnectButton()} {
		if tt.HasText(s) {
			t.Errorf("%q before the agents were read", s)
		}
	}
	if !tt.HasText(locales.ConnectReading()) || !tt.HasText(locales.WelcomeDone()) {
		t.Errorf("while reading: %q", tt.Texts())
	}
	for _, fn := range pending {
		fn()
	}
	a.opt.Post = nil
	settle(tt)
	if !says(tt, "Claude Code") || says(tt, "Codex") || !says(tt, locales.ConnectButton()) || says(tt, locales.ConnectReading()) {
		t.Fatalf("once read: %q", tt.Texts())
	}

	b := emptyApp(t)
	tb := ui.NewTester(b.View, 1280, 850)
	tb.Frame()
	b.opt.Post = func(func()) {} // the readings never come
	b.layers.sheet, b.layers.section = true, connectionsSection
	tb.Frame()
	if tb.HasText("Claude Code") || tb.HasText(locales.ConnectButton()) || !tb.HasText(locales.ConnectReading()) {
		t.Fatalf("集成 while reading: %q", tb.Texts())
	}
}

// A reading asked for before 存储 closed does not land as the reading of its next opening, which reads again.
func TestStorageReadingOfEarlierOpeningDropped(t *testing.T) {
	fakeAgents(t)
	a := emptyApp(t)
	tt := ui.NewTester(a.View, 1280, 850)
	settle(tt)
	var pending []func()
	a.opt.Post = func(fn func()) { pending = append(pending, fn) }
	s := &a.layers.store
	a.layers.sheet, a.layers.section = true, storageSection
	tt.Frame()
	early := pending
	pending = nil
	a.layers.sheet = false // closed
	tt.Frame()
	must(t, os.WriteFile(filepath.Join(a.opt.DataDir, "more"), make([]byte, 5000), 0o644))
	a.layers.sheet = true // and opened again
	tt.Frame()
	for _, fn := range early {
		fn()
	}
	if s.read {
		t.Fatalf("the earlier opening's reading landed: %+v", s.use)
	}
	for _, fn := range pending {
		fn()
	}
	if want := libraryUse(a.opt.DataDir); !s.read || s.use != want {
		t.Fatalf("this opening's reading %+v, the library takes %+v", s.use, want)
	}
}

// What the app's writers are putting together counts once it is in its place, not before: packstore's, keepFile's,
// writeWhole's, a direction's record's and its board's copies. SQLite's -wal and -shm are the library's.
func TestStorageLeavesOutFilesBeingWritten(t *testing.T) {
	got := libraryUse(libraryOf(t, map[string]int{
		"library.sqlite": 64, "library.sqlite-wal": 32, "library.sqlite-shm": 16, ".prefs.json.1-2.tmp": 128,
		"integration/.links.json.3-4.tmp": 100, "recordings/films/42.part": 4096, "recordings/films/ready.mp4": 512,
		"faces/5.part": 300, "directions/one/direction.json.77": 90, "directions/one/.cover.png-88": 2000,
		"directions/one/.board.png-9": 3000, "directions/one/.cover.json-1": 10, "directions/one/.empty-2/x": 20,
		"directions/one/rounds/.keep-123/assets/board.png": 8192, "directions/one/rounds/.show-5/canvas.json": 40,
	}))
	if got != (storageUse{Library: 112, Pictures: 512}) {
		t.Fatalf("counted what is being written: %+v", got)
	}
}

// A direction's cover, and the board it was taken from, are pictures; its record is the library's.
func TestStorageDirectionCoversArePictures(t *testing.T) {
	got := libraryUse(libraryOf(t, map[string]int{
		"library.sqlite": 64, "recordings/ready.mp4": 512, "directions/one/direction.json": 80,
		"directions/one/cover.png": 2048, "directions/one/board.png": 1024, "directions/one/cover.json": 20,
	}))
	if got != (storageUse{Library: 164, Pictures: 3584}) {
		t.Fatalf("a direction's pictures counted as its data: %+v", got)
	}
}

// A sparse file counts by what the disk gave it, not by its length.
func TestStorageCountsAllocatedBlocks(t *testing.T) {
	dir := libraryOf(t, map[string]int{"library.sqlite": 64})
	path := filepath.Join(dir, "recordings", "sparse.mp4")
	must(t, os.MkdirAll(filepath.Dir(path), 0o755))
	f, err := os.Create(path)
	must(t, err)
	_, err = f.Write([]byte{1})
	must(t, err)
	must(t, f.Truncate(4<<30))
	must(t, f.Close())
	fi, err := os.Stat(path)
	must(t, err)
	given := fi.Sys().(*syscall.Stat_t).Blocks * 512
	if given >= fi.Size() {
		t.Skip("the temporary folder's disk did not make the file sparse")
	}
	if got := libraryUse(dir); got != (storageUse{Library: 64, Pictures: given}) {
		t.Fatalf("counted %+v, the disk gave the film %d", got, given)
	}
}

// A library folder, or a folder in it, that cannot be read is not a reading of nothing: 存储 says it could not
// measure the library while there has been no reading, and keeps showing the last one once there has.
func TestStorageUnreadableIsNotNothing(t *testing.T) {
	lib := filepath.Join(t.TempDir(), "library")
	a := &App{opt: Options{DataDir: lib, Sync: true, Post: func(fn func()) { fn() }}}
	s := &a.layers.store
	tt := ui.NewTester(a.storagePage, 600, 400)
	tt.Frame()
	if s.read || !s.failed || !tt.HasText(locales.StorageUnread()) {
		t.Fatalf("a library folder that cannot be read: read %v, failed %v, %q", s.read, s.failed, tt.Texts())
	}
	must(t, os.MkdirAll(filepath.Join(lib, "thumbs"), 0o755))
	must(t, os.WriteFile(filepath.Join(lib, "thumbs", "a.jpg"), make([]byte, 3000), 0o644))
	s.fresh = false // opened again
	tt.Frame()
	if !s.read || s.failed || s.use.Pictures != 3000 || tt.HasText(locales.StorageUnread()) {
		t.Fatalf("readable again: read %v, failed %v, %+v, %q", s.read, s.failed, s.use, tt.Texts())
	}
	locked := filepath.Join(lib, "thumbs", "locked")
	must(t, os.Mkdir(locked, 0))
	t.Cleanup(func() { os.Chmod(locked, 0o755) })
	if _, err := os.ReadDir(locked); err == nil {
		t.Skip("this user reads any folder")
	}
	if u := libraryUse(lib); u.Err == nil {
		t.Fatalf("a folder that cannot be read was left out: %+v", u)
	}
	s.fresh = false
	tt.Frame()
	if !s.read || !s.failed || s.use.Pictures != 3000 || tt.HasText(locales.StorageUnread()) {
		t.Fatalf("the reading before was not kept: read %v, failed %v, %+v", s.read, s.failed, s.use)
	}
}

// Back on Integrations from another section, the tools are looked for again.
func TestIntegrationsLookAgainOnReturn(t *testing.T) {
	fakeAgents(t)
	a := emptyApp(t)
	tt := ui.NewTester(a.View, 1280, 850)
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyComma)
	tt.Frame()
	must(t, tt.Click(locales.SettingsConnections()))
	tt.Frame()
	if !tt.HasText(locales.ConnectNone()) {
		t.Fatal("the first look did not end")
	}
	gen := a.capture.links.gen
	must(t, tt.Click(locales.SettingsGeneral()))
	tt.Frame()
	must(t, tt.Click(locales.SettingsConnections()))
	tt.Frame()
	if a.capture.links.gen == gen {
		t.Fatal("not looked for again")
	}
}

// A run pressed through (TRIE_PLAY) opens on its own steps, with no first-run panel over them.
func TestPlayHasNoWelcome(t *testing.T) {
	a := emptyApp(t)
	a.opt.SetLocale, a.opt.Play = func(string) {}, true
	tt := ui.NewTester(a.View, 1280, 850)
	tt.Frame()
	a.Press("sheet")
	tt.Frame()
	if a.layers.welcome.showing() || !a.layers.sheet {
		t.Fatalf("welcome %v, settings %v", a.layers.welcome.showing(), a.layers.sheet)
	}
}
