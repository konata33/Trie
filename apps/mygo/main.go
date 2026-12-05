// Command trie is Trie, the native window on the library, shown with
// MyGo's own UI: run from source, a copy at TRIE_DATA_DIR; built as
// Trie.app, the real library (dataDir).
//
//	TRIE_DATA_DIR=/tmp/trie-copy go run .
package main

import (
	"context"
	_ "embed"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"trie/internal/app"
	"trie/internal/explore"
	"trie/internal/library"
	"trie/internal/linkicons"
	// The interface in English and Chinese: English, the app's own, for any
	// reader whose system is not in Chinese (DESIGN.md, Copy).
	"trie/internal/locales"
	"trie/internal/reader"
	"trie/internal/reading"
	"trie/internal/subscription"
	"trie/internal/triemcp"
)

// icon is the app icon. A plain executable (go run) has no bundle to take
// it from, so the Dock shows it only when the app sets it.
//
//go:embed resources/icon.png
var icon []byte

// dataDir is the library's folder. A release build (mygo build, Trie.app)
// opens the real library, ~/Library/Application Support/Trie, unless
// TRIE_DATA_DIR names another. Run from
// source, the app opens only TRIE_DATA_DIR, which must be absolute and
// must not be that library: development works on copies.
func dataDir(env string, home string, release bool) (string, error) {
	real := filepath.Join(home, "Library", "Application Support", "Trie")
	if env == "" {
		if release {
			return real, nil
		}
		return "", errors.New("TRIE_DATA_DIR is not set: point it at a copy of the library, as an absolute path")
	}
	if !filepath.IsAbs(env) {
		return "", fmt.Errorf("TRIE_DATA_DIR must be absolute: %q", env)
	}
	dir := filepath.Clean(env)
	// The folder, or its database linked to the real one's, wherever that lies.
	if within(dir, real) || within(database(dir), real) || sameFile(database(dir), database(real)) {
		return "", fmt.Errorf("TRIE_DATA_DIR is the real library (%s): run from source, the app opens only a copy of it", real)
	}
	return dir, nil
}

// database is the library file in dir.
func database(dir string) string { return filepath.Join(dir, "library.sqlite") }

// sameFile tells whether paths a and b are one file, through their links; false when either is missing.
func sameFile(a, b string) bool {
	x, err := os.Stat(a)
	y, err2 := os.Stat(b)
	return err == nil && err2 == nil && os.SameFile(x, y)
}

// release tells a build made for release (mygo build), which opens the real library by default: by the mark mygo build
// links in alone. MyGo also takes MYGO_ENV=production as one; set, it makes no run from source one, nor keeps a release
// build from being one. Asked as the app starts, before anything else reads the environment.
func release() bool {
	if v, set := os.LookupEnv("MYGO_ENV"); set {
		os.Unsetenv("MYGO_ENV")
		defer os.Setenv("MYGO_ENV", v)
	}
	return !mygo.IsDev()
}

// errHeld is why a library stays closed: another window of this app has it
// open (lockLibrary).
var errHeld = errors.New("another window of this app has the library open")

// refuse says in a dialog why the library stays closed, and quits.
func refuse(err error) {
	title, detail := locales.ErrorLibraryCantOpen(), err.Error()
	if errors.Is(err, errHeld) {
		title, detail = locales.ErrorLibraryInUse(), locales.ErrorLibraryInUseDetail()
	}
	mygo.App.SetName("Trie")
	mygo.App.WhenReady(func() {
		_, _ = mygo.Dialog.Message(mygo.MessageOptions{Type: mygo.MessageWarning, Message: title, Detail: detail})
		mygo.App.Quit()
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

// within reports whether dir is real or inside it, as the file system sees
// them: through symbolic links, and without telling case apart, as APFS does
// by default.
func within(dir, real string) bool {
	d, r := strings.ToLower(resolve(dir)), strings.ToLower(resolve(real))
	return d == r || strings.HasPrefix(d, r+string(filepath.Separator))
}

// resolve follows p's symbolic links; a folder not made yet is its nearest
// existing parent, resolved, and the rest.
func resolve(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	if parent := filepath.Dir(p); parent != p {
		return filepath.Join(resolve(parent), filepath.Base(p))
	}
	return p
}

// serveMCP is `Trie mcp`: the agent interface over stdin and stdout, on the
// library mcpDir names. It takes no lock and opens no database.
func serveMCP(args []string) error {
	home, _ := os.UserHomeDir()
	dir, err := mcpDir(args, home, release())
	if err != nil {
		return err
	}
	return triemcp.Run(context.Background(), dir, os.Stdin, os.Stdout)
}

// mcpDir is the library `Trie mcp` reads: --data-dir, as an absolute path. Without
// it a release build reads the real library; a development build needs it, and
// reads only a copy of the real one.
func mcpDir(args []string, home string, release bool) (string, error) {
	real := filepath.Join(home, "Library", "Application Support", "Trie")
	fs := flag.NewFlagSet("mcp", flag.ContinueOnError)
	lib := fs.String("data-dir", "", "the library to read, as an absolute path")
	if err := fs.Parse(args); err != nil {
		return "", err
	}
	switch {
	case *lib == "" && release:
		return real, nil
	case *lib == "":
		return "", errors.New("--data-dir is not set: point it at a copy of the library, as an absolute path")
	case !filepath.IsAbs(*lib):
		return "", fmt.Errorf("--data-dir must be absolute: %q", *lib)
	case !release && within(*lib, real):
		return "", fmt.Errorf("--data-dir is the real library (%s): a development build reads only a copy of it", real)
	}
	return filepath.Clean(*lib), nil
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "mcp" {
		if err := serveMCP(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "trie mcp:", err)
			os.Exit(1)
		}
		return
	}
	home, _ := os.UserHomeDir()
	dir, err := dataDir(os.Getenv("TRIE_DATA_DIR"), home, release())
	if err != nil {
		log.Fatal("trie: ", err)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		log.Fatal("trie: ", err)
	}
	held, err := lockLibrary(dir)
	if err != nil {
		refuse(err)
		return
	}
	defer held.Close()
	seed := library.Snapshot{Version: 1, AsOf: time.Now().Format("2006-01-02")}
	store, err := library.Open(database(dir), seed)
	if err != nil {
		refuse(err)
		return
	}
	defer store.Close()
	// English articles are set in New York, which macOS hides from apps by
	// name (DESIGN.md Typography); before any text is laid out.
	reader.RegisterSerif()
	// win is the window while it is open: closed, the app stays in the Dock (keepOpen).
	var win atomic.Pointer[mygo.Window]
	// post runs fn on the main thread, where the window builds, and redraws the window if it is open.
	post := func(fn func()) {
		if w := win.Load(); w != nil {
			w.Update(fn)
		} else {
			go mygo.RunOnMain(fn)
		}
	}
	var a *app.App
	// Explore names and draws the sources subscribed from it: the catalog's
	// name for a feed, the catalog's icon for a site.
	var ex *explore.Service
	reader := reading.New(store, nil, reading.Worker)
	subs := subscription.New(store, nil, func(home string) *string { return ex.IconFor(home) },
		func(feedURL, home string) string { return ex.NameFor(&feedURL, home) })
	resources, err := mygo.App.Path(mygo.PathResources)
	if err != nil {
		log.Fatal("trie: ", err)
	}
	// What Explore downloads is kept apart from the library, in the system's caches folder; a publishing run keeps it
	// in its library, which the snapshot's job keeps from run to run.
	exDir := dir
	if os.Getenv("TRIE_PUBLISH_EXPLORE") == "" {
		if cache, err := explore.CacheDir(dir); err != nil {
			log.Print("trie: ", err)
		} else {
			exDir = cache
		}
	}
	ex = explore.Open(filepath.Join(resources, "explore"), exDir, store, subs, reader, func() {
		post(func() {
			// Publishing, there is no app to tell.
			if a != nil {
				a.ExploreChanged()
			}
		})
	})
	// A design gallery's post reads from the library as it does from Explore.
	reader.Gallery = ex.CardFor
	// TRIE_PUBLISH_EXPLORE=<dir> reads all of Explore into the library and writes the snapshot copies of the app pull
	// into dir (explore.Publish), with no window, then quits: what the project's site publishes.
	if out := os.Getenv("TRIE_PUBLISH_EXPLORE"); out != "" {
		if err := publish(ex, out); err != nil {
			log.Fatal("trie: ", err)
		}
		return
	}
	// The figures an article's page draws with its own elements are taken from the page in hidden windows, as Explore
	// takes sites' first screens.
	reader.Figures = ex.Figures
	// The icons of the sites articles' links go to are kept beside what Explore downloads, in the system's caches
	// folder, never in the library: without that folder there are none. One that comes in redraws.
	var linkIcons *linkicons.Service
	if exDir != dir {
		linkIcons = linkicons.New(filepath.Join(exDir, "link-icons"), nil, func() { post(func() {}) })
	}
	// Sources subscribed before subscriptions took the catalog's name take it now.
	if err := store.AdoptNames(ex.NameFor); err != nil {
		log.Print("trie: ", err)
	}
	// What Explore keeps is trimmed as the app opens, before Explore reads or writes a picture.
	ex.Trim(explore.CacheLimit)
	steps := os.Getenv("TRIE_PLAY")
	// The View menu's way to fold the sidebar away or bring it back, ⌃⌘S, as Mac apps' Hide Sidebar, named for what it
	// does next, in the interface's language; the rest of the menu bar is MyGo's own.
	var side *mygo.MenuItem
	sideLabel := func() string {
		if a.SideHidden() {
			return locales.SidebarExpand()
		}
		return locales.SidebarCollapse()
	}
	nameSide := func() {
		if side != nil {
			side.SetLabel(sideLabel())
		}
	}
	a, err = app.New(app.Options{
		DataDir:       dir,
		Store:         store,
		Reading:       reader,
		Subscriptions: subs,
		Explore:       ex,
		LinkIcons:     linkIcons,
		Post:          post,
		Refresh:       os.Getenv("TRIE_NO_REFRESH") == "",
		SetLocale:     func(tag string) { mygo.App.SetLocale(tag); nameSide() },
		SideChanged:   nameSide,
		Play:          steps != "",
		NewWebView: func(o mygo.WebViewOptions) (*mygo.WebView, error) {
			if w := win.Load(); w != nil {
				return w.NewWebView(o)
			}
			return nil, errors.New("Trie's window is closed")
		},
		Raise: func() {
			if w := win.Load(); w != nil {
				if w.IsMinimized() {
					w.Restore()
				}
				w.Show()
				w.Focus()
			}
		},
	})
	if err != nil {
		log.Fatal("trie: ", err)
	}
	mygo.App.SetName("Trie")
	side = &mygo.MenuItem{ID: "sidebar", Label: sideLabel(), Accelerator: "Ctrl+Cmd+S",
		Click: func(*mygo.MenuItem, *mygo.Window) { a.FoldSidebar(menuKeyEvent()) }}
	mygo.App.SetMenu(mygo.NewMenu([]*mygo.MenuItem{
		{Role: mygo.RoleAppMenu},
		{Role: mygo.RoleFileMenu},
		{Role: mygo.RoleEditMenu},
		{Role: mygo.RoleViewMenu, Submenu: []*mygo.MenuItem{
			side,
			mygo.Separator(),
			{Role: mygo.RoleReload},
			{Role: mygo.RoleForceReload},
			{Role: mygo.RoleToggleDevTools},
			mygo.Separator(),
			{Role: mygo.RoleResetZoom},
			{Role: mygo.RoleZoomIn},
			{Role: mygo.RoleZoomOut},
			mygo.Separator(),
			{Role: mygo.RoleToggleFullScreen},
		}},
		{Role: mygo.RoleWindowMenu},
	}))
	mygo.App.WhenReady(func() {
		if !mygo.App.IsPackaged() {
			if err := mygo.App.Dock.SetIcon(icon); err != nil {
				log.Print("trie: ", err)
			}
		}
		open := func() {
			w := mygo.NewWindow(mygo.WindowOptions{
				Title: "Trie", Width: 1280, Height: 850, MinWidth: 1100, MinHeight: 700,
				BackgroundColor: "#141414",
				// The page fills the window under the traffic lights, which keep the line through the middle of the
				// pages' top bands, 30 down, as the sidebar's button does (internal/app/side.go).
				TitleBarStyle:        mygo.TitleBarHiddenInset,
				TrafficLightPosition: &mygo.Point{X: 16, Y: 22},
				Content:              ui.View(a.View),
				// Played through, the window shows without taking the focus.
				Hidden: steps != "",
			})
			win.Store(w)
			// Closed, the app stays in the Dock: what plays lets go (App.WindowClosed).
			w.OnClosed(func() { win.CompareAndSwap(w, nil); a.WindowClosed() })
		}
		open()
		keepOpen(func() {
			if w := win.Load(); w == nil {
				open()
			} else if w.IsMinimized() {
				w.Restore()
			}
		}, func() { a.Quitting(); ex.Stop(); linkIcons.Stop(); a.StopPacks(); a.StopDirections() })
		if steps != "" {
			// On the display that draws finest, so that runs time the same pixels wherever the pointer is.
			d := mygo.Display{ScaleFactor: 0}
			for _, o := range mygo.Screen.Displays() {
				if o.ScaleFactor > d.ScaleFactor {
					d = o
				}
			}
			w := win.Load()
			w.SetPosition(d.WorkArea.X+40, d.WorkArea.Y+40)
			log.Printf("trie: play at scale %g", d.ScaleFactor)
			w.ShowInactive()
			go play(w, a, strings.Split(steps, ","))
		}
		// The design room's first screens are captured behind anything Explore asks for; not in a play, whose frames
		// are timed: the captures load sites in web views of their own, in hidden windows.
		if steps == "" {
			ex.Start()
		}
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

// publish runs explore.Publish into out under MyGo's event loop, which the captures' hidden windows need, and quits
// once it is done.
func publish(ex *explore.Service, out string) error {
	var err error
	mygo.App.SetName("Trie")
	// The captures' windows closing is not the app's last window closing.
	mygo.App.OnWindowAllClosed(func() {})
	mygo.App.WhenReady(func() {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 40*time.Minute)
			defer cancel()
			err = ex.Publish(ctx, out)
			ex.Stop()
			mygo.RunOnMain(mygo.App.Quit)
		}()
	})
	if runErr := mygo.App.Run(); runErr != nil {
		return runErr
	}
	return err
}

// keepOpen keeps the app running with its window closed, in the Dock, as Mac apps do: a click on its icon
// brings the window back (activate: reopen), whatever the hidden windows
// that capture sites for Explore are doing. Quitting, as ⌘Q does, stops the captures under way first (stop), which
// close their windows at once rather than keep the app until they are done.
func keepOpen(reopen func(), stop func()) {
	mygo.App.OnWindowAllClosed(func() {})
	mygo.App.OnActivate(func(bool) { reopen() })
	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) { stop() })
}

// play presses through steps once the window shows, 1.2 s apart, so that
// MYGO_FRAME_STATS=all logs how long their frames take on the GPU; then the
// app quits. A step is a name App.Press takes, shot:<file> or screen:<file>.
func play(win *mygo.Window, a *app.App, steps []string) {
	time.Sleep(2 * time.Second) // the first frames
	for _, s := range steps {
		log.Printf("trie: %s", s)
		// screen:<file> writes the window's frame as the screen shows it, drawn by the GPU, to file: the window must be
		// in front there.
		if file, ok := strings.CutPrefix(s, "screen:"); ok {
			b := win.Bounds()
			rect := fmt.Sprintf("-R%d,%d,%d,%d", b.X, b.Y, b.Width, b.Height)
			if out, err := exec.Command("screencapture", "-x", "-o", rect, file).CombinedOutput(); err != nil {
				log.Printf("trie: %v %s", err, out)
			}
			continue
		}
		// shot:<file> writes the window to file as the screen shows it, whatever lies over it (shoot).
		if file, ok := strings.CutPrefix(s, "shot:"); ok {
			if err := shoot(win, file); err != nil {
				log.Print("trie: ", err)
			}
			continue
		}
		win.Update(func() { a.Press(s) })
		time.Sleep(1200 * time.Millisecond)
	}
	log.Print("trie: done")
	mygo.App.Quit()
}
