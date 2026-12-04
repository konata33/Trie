package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"

	"trie/internal/locales"
)

// The tests' app opens no first-run panel: it gives no SetLocale.
func TestWelcomeNotInTests(t *testing.T) {
	a, _ := newTestApp(t)
	tt := ui.NewTester(a.View, 1280, 850)
	settle(tt)
	if a.layers.welcome != nil || tt.HasText(locales.WelcomeLine()) {
		t.Fatal("the first-run panel showed in a test that did not ask for it")
	}
}

// The app's own (SetLocale given) opens it once for a library not yet welcomed,
// and not again once it is.
func TestWelcomeAtFirstRun(t *testing.T) {
	a, _ := newTestApp(t)
	a.opt.SetLocale = func(string) {}
	tt := ui.NewTester(a.View, 1280, 850)
	settle(tt)
	if !tt.HasText(locales.WelcomeLine()) {
		t.Fatalf("no first-run panel: %q", tt.Texts())
	}
	must(t, tt.Click(locales.WelcomeSkip()))
	settle(tt)
	if got := readPrefs(a.opt.DataDir); !got.Welcomed {
		t.Fatal("skipping was not kept")
	}
	// The next opening of the library does not welcome again.
	a.prefs, a.layers.asked, a.layers.welcome = readPrefs(a.opt.DataDir), false, nil
	settle(tt)
	if a.layers.welcome != nil {
		t.Fatal("welcomed again")
	}
}

// welcomeTester is the test app with the first-run panel asked for, and fake agents.
func welcomeTester(t *testing.T) (*App, *ui.Tester) {
	t.Helper()
	fakeAgents(t, "claude")
	a, _ := newTestApp(t)
	tt := ui.NewTester(a.View, 1280, 850)
	settle(tt)
	a.openWelcome()
	settle(tt)
	return a, tt
}

// 继续 goes on to the second step, where the agents' rows are; 完成 keeps it as seen and
// the panel goes back into the settings button, which lights as it lands.
func TestWelcomeContinueDone(t *testing.T) {
	a, tt := welcomeTester(t)
	for _, s := range []string{locales.WelcomeTitle(), locales.WelcomeLine(), "中文", "English", locales.WelcomeContinue(), locales.WelcomeSkip()} {
		if !tt.HasText(s) {
			t.Fatalf("step 1: no %q in %q", s, tt.Texts())
		}
	}
	must(t, tt.Click(locales.WelcomeContinue()))
	settle(tt)
	for _, s := range []string{locales.WelcomeConnectTitle(), locales.WelcomeConnectLine(), "Claude Code", locales.ConnectOff(),
		locales.ConnectButton(), locales.WelcomeLater()} {
		if !tt.HasText(s) {
			t.Fatalf("step 2: no %q in %q", s, tt.Texts())
		}
	}
	if tt.HasText(locales.WelcomeLine()) || tt.HasText(locales.WelcomeDone()) {
		t.Errorf("step 2 shows step 1's words or 完成 before connecting: %q", tt.Texts())
	}
	// 连接 connects every agent found at once; then the foot holds 完成 alone.
	must(t, tt.Click(locales.ConnectButton()))
	settle(tt)
	settle(tt)
	if !says(tt, locales.ConnectOn()) || !tt.HasText(locales.WelcomeDone()) || tt.HasText(locales.WelcomeLater()) {
		t.Fatalf("after 连接: %q", tt.Texts())
	}
	must(t, tt.Click(locales.WelcomeDone()))
	tt.Frame()
	if !a.prefs.Welcomed || a.layers.welcome.showing() {
		t.Fatal("完成 did not close and keep it")
	}
	if a.layers.land.key != "sheet" {
		t.Errorf("the settings button does not take it back: %+v", a.layers.land)
	}
	settle(tt)
	if tt.HasText(locales.WelcomeConnectTitle()) {
		t.Error("the panel stayed")
	}
}

func TestWelcomeLaterAndEsc(t *testing.T) {
	a, tt := welcomeTester(t)
	must(t, tt.Click(locales.WelcomeContinue()))
	settle(tt)
	must(t, tt.Click(locales.WelcomeLater()))
	settle(tt)
	if !a.prefs.Welcomed || tt.HasText(locales.WelcomeConnectTitle()) {
		t.Fatal("稍后 did not close and keep it")
	}

	b, tb := welcomeTester(t)
	tb.Key(0, ui.KeyEscape)
	settle(tb)
	if !b.prefs.Welcomed || tb.HasText(locales.WelcomeLine()) {
		t.Fatal("Esc did not skip it")
	}
	if b.page.kind != "home" {
		t.Errorf("Esc reached the page under it: %v", b.page)
	}
}

// From the keys: Return presses the primary button, at once; Tab reaches the buttons.
func TestWelcomeKeyboard(t *testing.T) {
	a, tt := welcomeTester(t)
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if a.layers.welcome.step != 1 || !tt.HasText(locales.WelcomeConnectTitle()) || tt.HasText(locales.WelcomeLine()) {
		t.Fatalf("Return did not go on at once: step %d, %q", a.layers.welcome.step, tt.Texts())
	}
	seen := map[string]bool{}
	for range 8 {
		tt.Key(0, ui.KeyTab)
		tt.Frame()
		for _, s := range []string{locales.ConnectButton(), locales.WelcomeLater()} {
			if tt.Focused(s) {
				seen[s] = true
			}
		}
	}
	if !seen[locales.ConnectButton()] || !seen[locales.WelcomeLater()] {
		t.Errorf("Tab reached %v", seen)
	}
	// Return connects, then finishes.
	tt.Key(0, ui.KeyEnter)
	settle(tt)
	if !tt.HasText(locales.WelcomeDone()) {
		t.Fatalf("Return did not connect: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	tt.Frame()
	if !a.prefs.Welcomed || tt.HasText(locales.WelcomeConnectTitle()) {
		t.Fatal("Return did not finish it at once")
	}
	if a.layers.land.key != "" {
		t.Error("from the keys the settings button should not play its landing")
	}
}

// Under less motion the panel fades where it is: its title does not move as it goes.
func TestWelcomeReduced(t *testing.T) {
	a, tt := welcomeTester(t)
	a.Reduce = true
	must(t, tt.Click(locales.WelcomeContinue()))
	tt.Frame()
	if a.layers.welcome.step != 1 {
		t.Fatal("继续 did nothing")
	}
	settle(tt)
	was, _ := tt.Find(locales.WelcomeConnectTitle())
	must(t, tt.Click(locales.WelcomeLater()))
	tt.Advance(60 * time.Millisecond)
	if now, ok := tt.Find(locales.WelcomeConnectTitle()); ok && (now.X != was.X || now.Y != was.Y || now.W != was.W) {
		t.Errorf("moved under less motion: %v → %v", was, now)
	}
	settle(tt)
	if !a.prefs.Welcomed || tt.HasText(locales.WelcomeConnectTitle()) {
		t.Fatal("not closed")
	}
}

// The panel in the interface's language: switching it re-renders the panel.
func TestWelcomeEnglish(t *testing.T) {
	i18n.SetLocaleFunc(func() string { return "en" })
	t.Cleanup(func() { i18n.SetLocaleFunc(func() string { return "zh-Hans" }) })
	_, tt := welcomeTester(t)
	tt.SetLocale("en")
	settle(tt)
	for _, s := range []string{"Trie", "Continue", "Skip", "Language"} {
		if !tt.HasText(s) {
			t.Errorf("no %q in %q", s, tt.Texts())
		}
	}
}

// openSettings opens the settings at section i, from the keys.
func openSettings(t *testing.T, tt *ui.Tester, section string) {
	t.Helper()
	tt.Key(ui.Cmd, ui.KeyComma)
	settle(tt)
	must(t, tt.Click(section))
	settle(tt)
}

// The settings' three sections: each shows its own, the others' gone.
func TestSettingsSections(t *testing.T) {
	fakeAgents(t)
	a, _ := newTestApp(t)
	tt := ui.NewTester(a.View, 1280, 850)
	settle(tt)
	tt.Key(ui.Cmd, ui.KeyComma)
	settle(tt)
	if !tt.HasText(locales.SettingsLanguage()) || tt.HasText("Claude Code") {
		t.Fatalf("通用: %q", tt.Texts())
	}
	must(t, tt.Click(locales.SettingsConnections()))
	settle(tt)
	if !tt.HasText(locales.ConnectNone()) || tt.HasText("Codex") || tt.HasText(locales.SettingsLanguage()) {
		t.Fatalf("集成: %q", tt.Texts())
	}
	must(t, tt.Click(locales.SettingsStorage()))
	settle(tt)
	for _, s := range []string{locales.StorageLibrary(), locales.StoragePictures()} {
		if !tt.HasText(s) {
			t.Fatalf("存储: no %q in %q", s, tt.Texts())
		}
	}
	// Opened again, it shows the section it was left at.
	tt.Key(0, ui.KeyEscape)
	settle(tt)
	tt.Key(ui.Cmd, ui.KeyComma)
	settle(tt)
	if !tt.HasText(locales.StoragePictures()) {
		t.Error("the section left was not kept")
	}
}

// The connection rows, on the fake commands: one not on this Mac is not listed; the one button connects the others and they say so, with
// a ··· that holds 断开; with nothing left to connect, the button goes.
func TestSettingsConnections(t *testing.T) {
	home := fakeAgents(t, "claude")
	a, _ := newTestApp(t)
	tt := ui.NewTester(a.View, 1280, 850)
	settle(tt)
	openSettings(t, tt, locales.SettingsConnections())
	if !says(tt, locales.ConnectOff()) || says(tt, locales.ConnectOn()) || tt.HasText("Codex") {
		t.Fatalf("rows (the agent not installed is not listed): %q", tt.Texts())
	}
	must(t, tt.Click(locales.ConnectButton()))
	settle(tt)
	settle(tt)
	if !says(tt, locales.ConnectOn()) || !strings.Contains(calls(home), " add ") {
		t.Fatalf("connected: %q\n%s", tt.Texts(), calls(home))
	}
	if _, ok := tt.Access(locales.ConnectButton()); ok {
		t.Error("连接 stays with nothing left to connect")
	}
	if _, ok := tt.Access(locales.ConnectMore("Claude Code")); !ok {
		t.Fatal("no ··· once connected")
	}
	// The ··· shows under the pointer, as a pack's tools do.
	row, _ := tt.Find("Claude Code")
	tt.Move(row.X+row.W/2, row.Y+row.H/2)
	settle(tt)
	must(t, tt.Click(locales.ConnectMore("Claude Code")))
	settle(tt)
	must(t, tt.Click(locales.DisconnectAgent("Claude Code")))
	settle(tt)
	settle(tt)
	if !says(tt, locales.ConnectOff()) || !strings.Contains(calls(home), " remove ") {
		t.Fatalf("disconnected: %q\n%s", tt.Texts(), calls(home))
	}
}

// Shares and sizes as the page writes them.
func TestStorageFigures(t *testing.T) {
	for _, c := range []struct {
		v, total int64
		want     string
	}{{0, 10, "0%"}, {6_000, 310_800_000, "<1%"}, {159_200_000, 310_800_000, "51%"}, {999, 1000, ">99%"}, {10, 10, "100%"}} {
		if got := shareText(c.v, c.total); got != c.want {
			t.Errorf("shareText(%d, %d) = %q, want %q", c.v, c.total, got, c.want)
		}
	}
	for n, want := range map[int64]string{0: "0 KB", 300: "1 KB", 40_000: "40 KB", 2_500_000: "2.5 MB", 1_234_000_000: "1.2 GB"} {
		if got := sizeText(n); got != want {
			t.Errorf("sizeText(%d) = %q", n, got)
		}
	}
}

// TestSettingsShots writes the first-run panel and the settings to SETTINGS_SHOTS:
// SETTINGS_SHOTS=dir go test -run SettingsShots.
func TestSettingsShots(t *testing.T) {
	dir := os.Getenv("SETTINGS_SHOTS")
	if dir == "" {
		t.Skip("SETTINGS_SHOTS not set")
	}
	must(t, os.MkdirAll(dir, 0o755))
	for _, lang := range []string{"zh-Hans", "en"} {
		i18n.SetLocaleFunc(func() string { return lang })
		_, tt := welcomeTester(t)
		tt.SetLocale(lang)
		tt.SetScale(2)
		settle(tt)
		savePNG(t, filepath.Join(dir, lang+"-welcome-1.png"), tt.Image())
		tt.Key(0, ui.KeyEnter)
		settle(tt)
		savePNG(t, filepath.Join(dir, lang+"-welcome-2.png"), tt.Image())
		tt.Key(0, ui.KeyEscape)
		settle(tt)
		for i, s := range []string{locales.SettingsGeneral(), locales.SettingsConnections(), locales.SettingsStorage()} {
			if i == 0 {
				tt.Key(ui.Cmd, ui.KeyComma)
				settle(tt)
			}
			must(t, tt.Click(s))
			settle(tt)
			settle(tt)
			savePNG(t, filepath.Join(dir, lang+"-settings-"+[]string{"general", "connections", "storage"}[i]+".png"), tt.Image())
			if i == 1 {
				must(t, tt.Click(locales.ConnectButton()))
				settle(tt)
				settle(tt)
				savePNG(t, filepath.Join(dir, lang+"-settings-connected.png"), tt.Image())
				if r, ok := tt.Find("Claude Code"); ok {
					tt.Move(r.X, r.Y+r.H/2)
					settle(tt)
					savePNG(t, filepath.Join(dir, lang+"-settings-connected-hover.png"), tt.Image())
					tt.Move(1, 1)
				}
			}
		}
		tt.Key(0, ui.KeyEscape)
		settle(tt)
	}
	i18n.SetLocaleFunc(func() string { return "zh-Hans" })
}

// says tells whether tt shows s to the reader: the state words share one cell, the others
// there but transparent, which HasText counts.
func says(tt *ui.Tester, s string) bool {
	_, ok := tt.Access(s)
	return ok
}
