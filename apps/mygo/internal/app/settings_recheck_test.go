package app

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"trie/internal/locales"
)

// Pressed, the first-run panel's 完成 stays 完成 where it is while the agents' first readings land; let go, it
// finishes, and connects nothing.
func TestWelcomeFootHeldWhilePressed(t *testing.T) {
	fakeAgents(t, "claude", "codex")
	a := emptyApp(t)
	tt := ui.NewTester(a.View, 1280, 850)
	tt.Frame()
	var pending []func()
	a.opt.Post = func(fn func()) { pending = append(pending, fn) }
	a.openWelcome()
	a.layers.welcome.step = 1
	tt.Frame()
	done, ok := tt.Find(locales.WelcomeDone())
	if !ok || len(pending) != len(agentKinds) {
		t.Fatalf("before the readings: %q, %d on their way", tt.Texts(), len(pending))
	}
	x, y := done.X+done.W/2, done.Y+done.H/2
	tt.Press(x, y)
	for _, fn := range pending {
		fn()
	}
	tt.Frame()
	if now, ok := tt.Find(locales.WelcomeDone()); !ok || now != done || says(tt, locales.ConnectButton()) {
		t.Fatalf("pressed, 完成 changed: %+v → %+v, %q", done, now, tt.Texts())
	}
	tt.Release(x, y)
	tt.Frame()
	if a.layers.welcome.showing() || !a.prefs.Welcomed || len(a.capture.changes.started) != 0 {
		t.Fatalf("let go: showing %v, welcomed %v, started %v", a.layers.welcome.showing(), a.prefs.Welcomed, a.capture.changes.started)
	}
}

// A reading that lands after the press on 完成, before the frame that shows it, turns the button into 连接 where it
// stood: letting go there connects nothing, 连接 being a control of its own.
func TestWelcomeDoneNeverLetsGoOnConnect(t *testing.T) {
	fakeAgents(t, "claude")
	a := emptyApp(t)
	tt := ui.NewTester(a.View, 1280, 850)
	tt.Frame()
	a.openWelcome()
	a.layers.welcome.step = 1
	a.capture.links = agentLinks{asked: true, state: map[string]linkState{"claude": linkOn, "codex": linkMissing}}
	tt.Frame()
	done, ok := tt.Find(locales.WelcomeDone())
	if !ok {
		t.Fatalf("no 完成: %q", tt.Texts())
	}
	a.waiting = append(a.waiting, func() { a.capture.links.state["claude"] = linkOff }) // run as the press's frame starts (View)
	x, y := done.X+done.W/2, done.Y+done.H/2
	tt.Press(x, y)
	if next, ok := tt.Find(locales.ConnectButton()); !ok || !next.Contains(x, y) {
		t.Fatalf("连接 did not take 完成's place: %+v, %q", next, tt.Texts())
	}
	tt.Release(x, y)
	tt.Frame()
	if n := a.capture.changes.started["claude"]; n != 0 {
		t.Fatalf("letting go of 完成 connected Claude Code (%d)", n)
	}
}

// A prefs.json there that cannot be read, or does not read as an object, is left as it is: keeping the first-run
// panel as seen fails, and says so.
func TestPrefsThatDoNotReadAreLeft(t *testing.T) {
	for _, c := range []struct {
		name, data string
		mode       os.FileMode
	}{{"unreadable", `{"futurePreference":1}`, 0}, {"broken", `{"futurePreference":1`, 0o644}} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, prefsFile)
			must(t, os.WriteFile(path, []byte(c.data), c.mode))
			t.Cleanup(func() { os.Chmod(path, 0o644) })
			if _, err := os.ReadFile(path); c.mode == 0 && err == nil {
				t.Skip("this user reads any file")
			}
			a := &App{opt: Options{DataDir: dir}}
			a.setWelcomed()
			must(t, os.Chmod(path, 0o644))
			data, err := os.ReadFile(path)
			must(t, err)
			if string(data) != c.data || a.prefs.Welcomed || a.errText != locales.WelcomeNotSaved() {
				t.Fatalf("kept %v, notice %q, prefs.json became %s", a.prefs.Welcomed, a.errText, data)
			}
		})
	}
}

// An agent found missing, then installed with settings that do not read, is listed once 集成 is opened again, saying
// they cannot be read.
func TestIntegrationsListInstalledUnread(t *testing.T) {
	home := fakeAgents(t)
	a := emptyApp(t)
	tt := ui.NewTester(a.View, 1280, 850)
	a.layers.sheet, a.layers.section = true, connectionsSection
	settle(tt)
	if a.capture.links.state["claude"] != linkMissing {
		t.Fatalf("first reading %v", a.capture.links.state)
	}
	must(t, os.WriteFile(filepath.Join(home, ".local", "bin", "claude"), []byte(fakeClaude), 0o755))
	unreadable(t, home, claudeAgent)
	a.layers.section = generalSection
	tt.Frame()
	a.layers.section = connectionsSection
	settle(tt)
	if !says(tt, "Claude Code") || !says(tt, locales.ConnectUnread("Claude Code")) || says(tt, locales.ConnectNone()) {
		t.Fatalf("installed meanwhile, read as %v, shown as %q", a.capture.links.state, tt.Texts())
	}
}

// A job the login shell's profile leaves running, holding the shell's output open, does not keep the agents waiting:
// the PATH probe ends within its 5 s.
func TestLoginShellJobDoesNotHoldPath(t *testing.T) {
	const probe = "TRIE_TEST_SHELL_PATH"
	if os.Getenv(probe) != "" {
		if shellPath() == "" {
			t.Fatal("no PATH")
		}
		return
	}
	home := t.TempDir()
	must(t, os.WriteFile(filepath.Join(home, ".zprofile"), []byte("sleep 8 &\n"), 0o600))
	cmd := exec.Command(os.Args[0], "-test.run=^TestLoginShellJobDoesNotHoldPath$")
	cmd.Env = append(os.Environ(), probe+"=1", "HOME="+home, "ZDOTDIR="+home)
	start := time.Now()
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Fatalf("the PATH probe took %v", took)
	}
}

// A disconnection that fails leaves the agent connected: its row says it failed and keeps its ···, and 连接 is not
// offered for it.
func TestFailedDisconnectOffersNoConnect(t *testing.T) {
	fakeAgents(t, "claude")
	a := emptyApp(t)
	tt := ui.NewTester(a.View, 1280, 850)
	tt.Frame()
	a.layers.sheet, a.layers.section = true, connectionsSection
	a.capture.links = agentLinks{asked: true, state: map[string]linkState{"claude": linkOn, "codex": linkMissing}}
	tt.Frame()
	a.changeLink(claudeAgent, false, func() (linkState, error) { return linkOn, errors.New("settings file read-only") })
	settle(tt)
	if _, ok := tt.Find(locales.ConnectButton()); ok || !says(tt, locales.ConnectFailed("Claude Code")) || !says(tt, locales.ConnectMore("Claude Code")) {
		t.Fatalf("after a failed disconnection: %q", tt.Texts())
	}
}

// The window closed with the app kept in the Dock, 存储 and 集成 read again as they show in the next one, the last
// readings shown meanwhile.
func TestSettingsReadAgainInNextWindow(t *testing.T) {
	home := fakeAgents(t)
	a := emptyApp(t)
	tt := ui.NewTester(a.View, 1280, 850)
	a.layers.sheet, a.layers.section = true, storageSection
	settle(tt)
	s := &a.layers.store
	if !s.read {
		t.Fatal("存储 did not read")
	}
	a.forgetSettingsReadings() // as the window closes (App.WindowClosed)
	must(t, os.WriteFile(filepath.Join(a.opt.DataDir, "added"), make([]byte, 40000), 0o600))
	var pending []func()
	a.opt.Post = func(fn func()) { pending = append(pending, fn) }
	tt = ui.NewTester(a.View, 1280, 850)
	tt.Frame()
	if !s.read || len(pending) == 0 {
		t.Fatalf("存储 in the next window: last reading shown %v, %d asked for", s.read, len(pending))
	}
	for _, fn := range pending {
		fn()
	}
	if want := libraryUse(a.opt.DataDir); s.use != want {
		t.Fatalf("存储 in the next window: %+v, the library takes %+v", s.use, want)
	}

	a.opt.Post = nil
	a.layers.section = connectionsSection
	settle(tt)
	if a.capture.links.state["claude"] != linkMissing {
		t.Fatalf("集成 first read %v", a.capture.links.state)
	}
	a.forgetSettingsReadings()
	must(t, os.WriteFile(filepath.Join(home, ".local", "bin", "claude"), []byte(fakeClaude), 0o755))
	tt = ui.NewTester(a.View, 1280, 850)
	settle(tt)
	if !says(tt, "Claude Code") || !says(tt, locales.ConnectOff()) {
		t.Fatalf("集成 in the next window, read as %v: %q", a.capture.links.state, tt.Texts())
	}
}

// Disconnected from the keys while another agent can be connected, the keys stay on the ··· until it is done, and
// then go to 连接.
func TestDisconnectFromKeysFocusesConnectOnceDone(t *testing.T) {
	fakeAgents(t, "claude", "codex")
	a := emptyApp(t)
	r := ourRegistration(a.opt.DataDir, mygo.IsDev())
	byHand(t, claudeAgent, append([]string{"mcp", "add", r.name, "--"}, r.args...)...)
	launch(t, r)
	tt := ui.NewTester(a.View, 1280, 850)
	a.layers.sheet, a.layers.section = true, connectionsSection
	settle(tt)
	if a.capture.links.state["claude"] != linkOn || a.capture.links.state["codex"] != linkOff {
		t.Fatalf("read as %v", a.capture.links.state)
	}
	a.capture.links.refocus = "menu" // the keys on Claude Code's ···, as connecting from them leaves them
	tt.Frame()
	tt.Key(0, ui.KeyEnter) // its menu
	tt.Frame()
	var pending []func()
	a.opt.Post = func(fn func()) { pending = append(pending, fn) }
	tt.Key(0, ui.KeyEnter) // 断开
	tt.Frame()
	if len(pending) != 1 || !a.capture.changes.busy["claude"] || tt.Focused(locales.ConnectButton()) {
		t.Fatalf("disconnecting: %d on its way, busy %v, keys on 连接 %v", len(pending), a.capture.changes.busy, tt.Focused(locales.ConnectButton()))
	}
	pending[0]()
	tt.Frame()
	if !tt.Focused(locales.ConnectButton()) {
		t.Fatalf("disconnected, the keys are not on 连接: %q", tt.Texts())
	}
}

// Only the app's writers' own names in their own folders are left out of 存储: a board's files named like them count.
func TestStorageCountsAssetsNamedLikeStaging(t *testing.T) {
	got := libraryUse(libraryOf(t, map[string]int{
		"library.sqlite": 64, "recordings/7.part": 1000, "faces/8.part": 1000, "thumbs/9.part": 32,
		"directions/one/rounds/001/assets/show.part": 512, "directions/one/rounds/001/assets/.keep-123/cover.png": 2048,
		"directions/one/rounds/001/assets/.draft.tmp":                                256,
		"directions/one/.artideck/artifacts/artboard/direction/assets/.cover.png-12": 128,
	}))
	if got != (storageUse{Library: 64 + 512 + 2048 + 256 + 128, Pictures: 32}) {
		t.Fatalf("counted %+v", got)
	}
}

// Kept as seen, prefs.json holds the key this version knows once, in its own case, which a later reading takes.
func TestPrefsKnownKeyOnce(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, prefsFile)
	must(t, os.WriteFile(path, []byte(`{"Welcomed":"an older value","WELCOMED":false,"futurePreference":123}`), 0o644))
	a := &App{opt: Options{DataDir: dir}, prefs: readPrefs(dir)}
	a.setWelcomed()
	data, err := os.ReadFile(path)
	must(t, err)
	var kept map[string]json.RawMessage
	must(t, json.Unmarshal(data, &kept))
	if len(kept) != 2 || string(kept["welcomed"]) != "true" || string(kept["futurePreference"]) != "123" || !readPrefs(dir).Welcomed {
		t.Fatalf("prefs.json became %s", data)
	}
}

// A prefs.json that is not a plain file, as a FIFO, is not waited on: the library opens with the first-run panel to
// show, and keeping it as seen fails, says so, and leaves the FIFO.
func TestPrefsFIFONotWaitedOn(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, prefsFile)
	must(t, syscall.Mkfifo(path, 0o600))
	a := &App{opt: Options{DataDir: dir}}
	read := make(chan prefs, 1)
	go func() {
		p := readPrefs(dir)
		a.prefs = p
		a.setWelcomed()
		read <- p
	}()
	select {
	case p := <-read:
		if p.Welcomed || a.prefs.Welcomed || a.errText != locales.WelcomeNotSaved() {
			t.Fatalf("read %+v, kept %v, notice %q", p, a.prefs.Welcomed, a.errText)
		}
		if fi, err := os.Lstat(path); err != nil || fi.Mode().Type() != fs.ModeNamedPipe {
			t.Fatalf("the FIFO was replaced (%v)", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("waited on a prefs.json that is a FIFO")
	}
}
