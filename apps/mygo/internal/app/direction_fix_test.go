package app

import (
	"bytes"
	"errors"
	"image"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"

	"trie/internal/directions"
	"trie/internal/locales"
	"trie/internal/motion"
)

// stubTools writes a stand-in for Artideck answering with a board on this Mac, and one for Claude Code running round,
// a shell script's body, in folder.
func stubTools(t *testing.T, folder, board, round string) directions.Tools {
	t.Helper()
	write := func(name, body string) string {
		path := filepath.Join(folder, name)
		if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body), 0o755); err != nil {
			t.Fatal(err)
		}
		return path
	}
	return directions.Tools{Artideck: write("artideck", board), Claude: write("claude", round), Path: "/usr/bin:/bin"}
}

const boardStarts = `echo '{"data":{"localUrl":"http://127.0.0.1:9/board"}}'` + "\n"

// Undoing a change of rounds while a round draws leaves the board to that round.
func TestDirectionUndoLeavesRoundsBoard(t *testing.T) {
	a := &App{opt: Options{DataDir: t.TempDir()}}
	store := a.dirStore()
	d, err := store.New("Board", nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	folder := store.Folder(d.ID)
	board := directions.BoardFolder(folder)
	if err := os.MkdirAll(board, 0o755); err != nil {
		t.Fatal(err)
	}
	canvas := filepath.Join(board, "canvas.json")
	write := func(data string) {
		t.Helper()
		if err := os.WriteFile(canvas, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for n, data := range []string{"one", "two"} {
		write(data)
		if err := directions.KeepRound(folder, n+1); err != nil {
			t.Fatal(err)
		}
	}
	d.Rounds, d.Shown = 2, 2
	if err := store.Save(d); err != nil {
		t.Fatal(err)
	}
	a.showRound(d.ID, 1)
	undo := a.toast.queue[len(a.toast.queue)-1].onUndo
	if undo == nil {
		t.Fatal("changing rounds offered no undo")
	}
	a.dirs.run = &dirRun{job: dirJob{id: d.ID}}
	write("new work")
	undo()
	if data, err := os.ReadFile(canvas); err != nil || string(data) != "new work" {
		t.Fatalf("undone while a round drew, the board became %q, read error %v", data, err)
	}
}

// A round whose version could not be kept is not the direction's: not counted, shown or finalized, and trying again
// keeps it again.
func TestDirectionUnkeptRoundNotCounted(t *testing.T) {
	posts := make(chan func(), 16)
	a := &App{opt: Options{DataDir: t.TempDir(), Post: func(fn func()) { posts <- fn }}}
	store := a.dirStore()
	d, err := store.New("Board", nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	folder := store.Folder(d.ID)
	board := directions.BoardFolder(folder)
	if err := os.MkdirAll(board, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(board, "canvas.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	// A file where the rounds are kept: no round can be.
	if err := os.WriteFile(filepath.Join(folder, "rounds"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	r := &dirRun{job: dirJob{id: d.ID, kind: finalizeJob, words: d.Name}, began: time.Now()}
	a.dirs.run = r
	a.dirPage(d.ID).link = "http://127.0.0.1:9/board" // its board started: none is started for it
	a.dirEvent(r, directions.Event{Done: true})
	select {
	case fn := <-posts:
		fn()
	case <-time.After(time.Second):
		t.Fatal("keeping the version did not end")
	}
	got, err := store.Get(d.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Rounds != 0 || got.Shown != 0 || !got.Final.IsZero() || len(got.Notes) != 0 {
		t.Fatalf("an unkept version counted: round %d, shown %d, final %v, notes %d", got.Rounds, got.Shown, got.Final, len(got.Notes))
	}
	if p := a.dirPage(d.ID); p.fail.title == "" || p.fail.retry == nil {
		t.Errorf("no note to try again on: %+v", p.fail)
	}
}

// Trie quit before Claude Code had a round: going on sends it as it was.
func TestDirectionUnsentRoundGoesOn(t *testing.T) {
	const words = "make the new navigation narrower"
	folder := t.TempDir()
	a := &App{opt: Options{DataDir: folder}}
	store := a.dirStore()
	d, err := store.New("Board", nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	d.Session, d.Rounds, d.Shown = "old-session", 1, 1
	if err := store.Save(d); err != nil {
		t.Fatal(err)
	}
	a.dirs.run = &dirRun{job: dirJob{id: d.ID, message: words, kind: finalizeJob, words: words}, began: time.Now()}
	a.StopDirections() // its board still starting: no Claude Code had it

	again := &App{opt: Options{DataDir: folder}}
	again.dirs.keeping = true // what goes on waits, to be looked at
	again.continueCut(d.ID)
	if q := again.dirs.queue; len(q) != 1 || q[0].message != words || q[0].kind != finalizeJob || q[0].words != words {
		t.Fatalf("going on sent %+v", q)
	}
	if got, _ := again.dirStore().Get(d.ID); !got.Cut.IsZero() || got.Pending != nil {
		t.Errorf("gone on, it is still cut short: cut %v, pending %+v", got.Cut, got.Pending)
	}
}

// Going back from a first round cut short leaves the board as before it: empty.
func TestDirectionGoBackBeforeFirstRound(t *testing.T) {
	a := &App{opt: Options{DataDir: t.TempDir()}}
	store := a.dirStore()
	d, err := store.New("Board", nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	d.Cut = time.Now()
	if err := store.Save(d); err != nil {
		t.Fatal(err)
	}
	board := directions.BoardFolder(store.Folder(d.ID))
	if err := os.MkdirAll(board, 0o755); err != nil {
		t.Fatal(err)
	}
	canvas := filepath.Join(board, "canvas.json")
	if err := os.WriteFile(canvas, []byte("unfinished"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.dirPage(d.ID).written = true // as its page saw it
	a.dropCut(d.ID)
	if a.dirPage(d.ID).written {
		t.Error("gone back from its only round, the page still takes the board as having a canvas")
	}
	if data, err := os.ReadFile(canvas); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("gone back from its only round, the board kept %q, read error %v", data, err)
	}
	if got, _ := store.Get(d.ID); !got.Cut.IsZero() {
		t.Error("gone back, it is still cut short")
	}
}

// Going back from a round cut short puts the board back as the last kept round left it.
func TestDirectionGoBackToLastRound(t *testing.T) {
	a := &App{opt: Options{DataDir: t.TempDir()}}
	store := a.dirStore()
	d, err := store.New("Board", nil, time.Now())
	must(t, err)
	folder := store.Folder(d.ID)
	canvas := filepath.Join(directions.BoardFolder(folder), "canvas.json")
	must(t, os.MkdirAll(filepath.Dir(canvas), 0o755))
	must(t, os.WriteFile(canvas, []byte("kept"), 0o644))
	must(t, directions.KeepRound(folder, 1))
	must(t, os.WriteFile(canvas, []byte("cut short"), 0o644))
	d.Rounds, d.Shown, d.Cut = 1, 1, time.Now()
	must(t, store.Save(d))
	a.dropCut(d.ID)
	if data, err := os.ReadFile(canvas); err != nil || string(data) != "kept" {
		t.Fatalf("gone back, the board is %q, read error %v", data, err)
	}
	if got, _ := store.Get(d.ID); !got.Cut.IsZero() {
		t.Error("gone back, it is still cut short")
	}
}

// The note leaving the sheet goes as one piece where it was, the conversation above it still meanwhile; then the
// conversation, at its end, glides down into its room on the follow spring: in no frame does it move into the note as
// it fades, nor jump.
func TestDirectionNoteLeavesWhole(t *testing.T) {
	fakeTools(t)
	a, _ := newTestApp(t)
	store := a.dirStore()
	d, err := store.New("墨色设置页", nil, time.Now())
	must(t, err)
	folder := store.Folder(d.ID)
	canvas := filepath.Join(directions.BoardFolder(folder), "canvas.json")
	must(t, os.MkdirAll(filepath.Dir(canvas), 0o755))
	now := time.Now()
	for n := 1; n <= 3; n++ {
		must(t, os.WriteFile(canvas, []byte(strconv.Itoa(n)), 0o644))
		must(t, directions.KeepRound(folder, n))
		d.Notes = append(d.Notes, directions.Note{Round: n, Words: "首屏标题再大一点，价格区去掉第三档。",
			Said:  "画好了三个方向：纸本杂志、清爽产品、暗色大字。我更推荐 A，它最接近参考里那本杂志的节奏。",
			Began: now.Add(-time.Duration(4-n) * time.Hour), At: now.Add(-time.Duration(4-n)*time.Hour + time.Minute)})
	}
	last := "照画板上的两条评论改了 A1：首屏标题缩到两行。"
	d.Notes[2].Said = last
	d.Asked, d.Rounds, d.Shown, d.Cut = "照这个风格做一个深色的设置页", 3, 3, now.Add(-8*time.Minute)
	must(t, store.Save(d))
	a.reloadDirs()
	a.dirs.fold = dirFold{set: true}
	tt := ui.NewTester(a.View, 1280, 600)
	settle(tt)
	a.Press("dir:" + d.ID)
	settle(tt)
	before, ok := tt.Find(last)
	if !ok {
		t.Fatalf("no last reply: %q", tt.Texts())
	}
	room := a.dirPage(d.ID).noteH
	if room < 40 {
		t.Fatalf("the note is %.1f tall", room)
	}
	must(t, tt.Click(locales.DirectionGoBack()))
	start, prev, moved := tt.Now(), before.Y, 0
	for tt.Now().Sub(start) < motion.FadeOut+motion.FollowFor+200*time.Millisecond {
		tt.Advance(time.Second / 60)
		r, ok := tt.Find(last)
		if !ok {
			t.Fatalf("%v after 退回一轮, the last reply is gone", tt.Now().Sub(start))
		}
		since := tt.Now().Sub(start)
		if since < motion.FadeOut-20*time.Millisecond && abs32(r.Y-before.Y) > 0.5 {
			t.Errorf("%v after 退回一轮, as the note fades, the conversation moved %.1f", since, r.Y-before.Y)
		}
		if r.Y-prev > room/3 {
			t.Errorf("%v after 退回一轮, the conversation jumped %.1f in a frame", since, r.Y-prev)
		}
		if abs32(r.Y-prev) > 0.5 {
			moved++
		}
		prev = r.Y
	}
	if got := prev - before.Y; abs32(got-room) > 2 {
		t.Errorf("the conversation came down %.1f, not the note's %.1f", got, room)
	}
	if moved < 6 {
		t.Errorf("the conversation came down over %d frames", moved)
	}
}

// The round just drawn has shown it was once the light down the scale has passed: from when its words have come into
// focus, or from when the conversation has glided to its end if that came later, over RailLight.
func TestDirectionPassedBy(t *testing.T) {
	now := time.Now()
	g := motion.RailLight
	pass := g.Light + g.Wait + g.Travel + g.Melt
	p := &dirPage{done: 3, doneAt: now}
	if got, want := passedBy(p), now.Add(motion.FollowFor+motion.FadeIn+pass); !got.Equal(want) {
		t.Errorf("passed by %v, not %v", got.Sub(now), want.Sub(now))
	}
	p.caught = now.Add(900 * time.Millisecond) // the conversation glided to its end first
	if got, want := passedBy(p), p.caught.Add(pass); !got.Equal(want) {
		t.Errorf("after gliding, passed by %v, not %v", got.Sub(now), want.Sub(now))
	}
	if !passedBy(&dirPage{}).IsZero() {
		t.Error("no round drawn, yet a light to wait for")
	}
}

// A finalized direction drawn on since wants its cover as it was last drawn, not as it was finalized.
func TestDirectionCoverAfterFinalDrawnOn(t *testing.T) {
	a := &App{opt: Options{DataDir: t.TempDir()}}
	store := a.dirStore()
	final := time.Now().Add(-2 * time.Hour)
	d, err := store.New("Board", nil, final)
	if err != nil {
		t.Fatal(err)
	}
	d.Final, d.Updated, d.Rounds, d.Shown = final, final.Add(time.Hour), 2, 2
	d.Notes = []directions.Note{{Round: 1, At: final}, {Round: 2, At: d.Updated}}
	if err := store.Save(d); err != nil {
		t.Fatal(err)
	}
	folder := store.Folder(d.ID)
	cover := filepath.Join(folder, "cover.png")
	if err := os.WriteFile(cover, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, "cover.json"), []byte(`{"frame":[0,0,0,0]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(cover, final.Add(time.Minute), final.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(folder, "thumbs"), 0o755); err != nil { // its boards' pictures taken with it
		t.Fatal(err)
	}
	if !a.coverDue(d) {
		t.Fatal("the cover from before its second round stands")
	}
}

// Trie quitting as a round has just started, before the window had it, stops its Claude Code.
func TestDirectionQuitStopsStartingRound(t *testing.T) {
	folder := t.TempDir()
	posts := make(chan func(), 32)
	a := &App{opt: Options{DataDir: folder, Post: func(fn func()) { posts <- fn }}}
	a.dirs.checked = true
	a.dirs.tools = stubTools(t, folder, boardStarts, "cat >/dev/null\nprintf '%s\\n' \"$$\" > worker.pid\nexec /bin/sleep 15\n")
	d, err := a.dirStore().New("Board", nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	a.enqueue(dirJob{id: d.ID, message: "draw"})
	var pid int
	for end := time.Now().Add(3 * time.Second); pid == 0 && time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		data, _ := os.ReadFile(filepath.Join(a.dirStore().Folder(d.ID), "worker.pid"))
		pid, _ = strconv.Atoi(strings.TrimSpace(string(data)))
	}
	if pid == 0 {
		t.Fatal("the round did not start")
	}
	t.Cleanup(func() { syscall.Kill(-pid, syscall.SIGKILL) })
	for end := time.Now().Add(3 * time.Second); len(posts) < 2 && time.Now().Before(end); {
		time.Sleep(10 * time.Millisecond)
	}
	if len(posts) < 2 {
		t.Fatal("the board's link and the round were not posted")
	}
	a.StopDirections() // the posts not run: the window does not have the round yet
	if syscall.Kill(pid, 0) == nil {
		t.Fatal("Claude Code outlived Trie")
	}
}

// A round stopped while its board starts does not start.
func TestDirectionStopWhileBoardStarts(t *testing.T) {
	folder := t.TempDir()
	posts := make(chan func(), 32)
	a := &App{opt: Options{DataDir: folder, Post: func(fn func()) { posts <- fn }}}
	a.dirs.checked = true
	a.dirs.tools = stubTools(t, folder, `: > board-started
for i in 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15 16 17 18 19 20; do
  [ -e board-release ] && break
  /bin/sleep 0.1
done
`+boardStarts, ": > round-started\ncat >/dev/null\n")
	d, err := a.dirStore().New("Board", nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	work := a.dirStore().Folder(d.ID)
	a.enqueue(dirJob{id: d.ID, message: "draw"})
	seen := func(name string, within time.Duration) bool {
		for end := time.Now().Add(within); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
			if _, err := os.Stat(filepath.Join(work, name)); err == nil {
				return true
			}
		}
		return false
	}
	if !seen("board-started", time.Second) {
		t.Fatal("the board did not start")
	}
	a.stopDirection(d.ID)
	if err := os.WriteFile(filepath.Join(work, "board-release"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if seen("round-started", time.Second) {
		t.Fatal("the round started after it was stopped")
	}
	// It ends as stopped, its board shown.
	for end := time.Now().Add(time.Second); a.dirs.run != nil && time.Now().Before(end); {
		select {
		case fn := <-posts:
			fn()
		case <-time.After(10 * time.Millisecond):
		}
	}
	if a.dirs.run != nil || a.dirPage(d.ID).link == "" {
		t.Errorf("stopped as its board started: run %v, board %q", a.dirs.run, a.dirPage(d.ID).link)
	}
}

// A direction whose board's web view went with the window that had it makes it again.
func TestDirectionWebViewMadeAgain(t *testing.T) {
	made := 0
	a := &App{opt: Options{DataDir: t.TempDir(), NewWebView: func(mygo.WebViewOptions) (*mygo.WebView, error) {
		made++
		return nil, errors.New("no window in the tests")
	}}}
	d, err := a.dirStore().New("Board", nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	d.Rounds, d.Shown = 1, 1
	if err := a.dirStore().Save(d); err != nil {
		t.Fatal(err)
	}
	a.page = page{kind: "direction", id: d.ID}
	link := "http://127.0.0.1:9/board"
	a.dirPage(d.ID).link, a.dirs.webOf = link, link // as the closed window left them
	ui.NewTester(func(c *ui.Context) { a.directionPage(c, d.ID, true) }, 1200, 800).Frame()
	if made == 0 {
		t.Fatal("no web view was made for the board")
	}
}

// What follows a board's drawing before its page loaded again leaves the board held still for that load.
func TestDirectionOldDrawLeavesNewStill(t *testing.T) {
	a := &App{opt: Options{DataDir: t.TempDir()}}
	at := boardShown{link: "http://127.0.0.1:9/board", run: 1}
	// Loading again since at was drawn (reloadBoard): held still until this load has drawn.
	a.dirs.webOf, a.dirs.stillOf, a.dirs.reloaded = at.link, at.link, true
	a.dirs.still = ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 1, 1)))
	a.dirs.loads = 1
	a.afterDrawn(at, true)
	if a.dirs.still == nil || !a.dirs.reloaded {
		t.Fatal("the last load's drawing let go of the board held still for this one")
	}
	now := boardShown{link: at.link, run: 1, gen: 1}
	a.dirs.drawn = now
	a.afterDrawn(now, false)
	if a.dirs.still != nil || a.dirs.reloaded {
		t.Error("this load drawn, the board is still held still")
	}
}

// The board held still as another version was put on it is let go once that version has drawn: the still and what it
// was for, so that the next version is held by a still of its own.
func TestDirectionSwapStillLetGo(t *testing.T) {
	a := &App{opt: Options{DataDir: t.TempDir()}}
	at := boardShown{link: "http://127.0.0.1:9/board", run: 1, gen: 2}
	a.dirs.webOf, a.dirs.stillOf, a.dirs.reloaded, a.dirs.swapped, a.dirs.drawn = at.link, at.link, true, true, at
	a.dirs.still = ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 1, 1)))
	a.afterDrawn(at, true)
	if a.dirs.still != nil || a.dirs.reloaded || a.dirs.swapped {
		t.Fatal("the version drawn, the board is still held still")
	}
}

// Enter on the index's row with the focus, the pointer having shown another since, opens the one shown.
func TestDirectionsEnterOnFocusOpensShown(t *testing.T) {
	noClaude(t)
	a, _ := newTestApp(t)
	now := time.Now()
	pointed := drawnDirection(t, a, "Settings", now, 1)
	focused := drawnDirection(t, a, "Landing page", now.Add(-time.Hour), 1)
	a.reloadDirs()
	a.dirPage(pointed.ID).starting = true
	a.dirPage(focused.ID).starting = true
	tt := ui.NewTester(a.View, 1280, 850)
	settle(tt)
	tt.Key(ui.Cmd, ui.Key4)
	settle(tt)
	for range 40 {
		if tt.Focused(focused.Name) {
			break
		}
		tt.Key(0, ui.KeyTab)
	}
	r, ok := tt.Find(pointed.Name)
	if !ok || !tt.Focused(focused.Name) {
		t.Fatal("the second row did not take the focus, or the first is not there")
	}
	tt.Move(r.X+r.W/2, r.Y+r.H/2)
	settle(tt)
	if a.dirs.peek != pointed.ID {
		t.Fatal("the pointer did not show the row it is on")
	}
	tt.Key(0, ui.KeyEnter)
	settle(tt)
	if a.page != (page{kind: "direction", id: pointed.ID}) {
		t.Fatalf("Enter opened %+v, not the direction shown", a.page)
	}
}

// 新建方向 with more references than the smallest window holds: the card keeps 64 clear above its seat and below it,
// its references scroll in it to their last, and the field and the button to send stay where they are.
func TestDirectionNewFitsManyReferences(t *testing.T) {
	noClaude(t)
	a, _ := newTestApp(t)
	a.Reduce = true
	var refs []directions.Ref
	for _, art := range a.lib.Articles {
		if refs = append(refs, refOf(art.ID)); len(refs) == 60 {
			break
		}
	}
	if len(refs) < 60 {
		t.Skip("the sample library has too few articles")
	}
	tt := ui.NewTester(a.View, 1100, 700)
	settle(tt)
	a.newDirection(ui.Rect{}, refs, nil)
	settle(tt)
	tt.Type(strings.Repeat("A settings page, quiet and dark.\n", 12))
	settle(tt)
	card, ok := tt.AccessByRole(ui.RoleDialog, locales.DirectionNewTitle())
	if !ok {
		t.Fatal("no card")
	}
	if above, below := card.Bounds.Y-seatD/2, 700-card.Bounds.Y-card.Bounds.H; above < 63.5 || below < 63.5 {
		t.Errorf("%.1f clear over the seat and %.1f under the card, not 64", above, below)
	}
	sc := a.dirs.form.scroll
	if sc.MaxY <= 0 {
		t.Fatalf("%d references fit unscrolled", len(refs))
	}
	field, _ := tt.Find(locales.DirectionComposer())
	send, _ := tt.Find(locales.DirectionSend())
	tt.Scroll(card.Bounds.X+card.Bounds.W/2, send.Y-40, 0, 5000)
	settle(tt)
	if a.dirs.form.scroll.Y < a.dirs.form.scroll.MaxY-1 {
		t.Errorf("the references scrolled to %.0f of %.0f", a.dirs.form.scroll.Y, a.dirs.form.scroll.MaxY)
	}
	field2, _ := tt.Find(locales.DirectionComposer())
	send2, ok := tt.Find(locales.DirectionSend())
	if !ok || send2 != send || field2.Y != field.Y {
		t.Errorf("scrolled, the field went from %v to %v and Send from %v to %v", field, field2, send, send2)
	}
}

// The stand-in over the board takes the pointer: what it covers is not clicked.
func TestDirectionStandInTakesPointer(t *testing.T) {
	noClaude(t)
	a, _ := newTestApp(t)
	d := drawnDirection(t, a, "Settings", time.Now(), 1)
	p := a.dirPage(d.ID)
	clicked := false
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Fill().Children(func() {
			// Standing for the board's own controls under it.
			if ui.Button(c.Key("board-control"), "Submit").Absolute().Left(500).Top(500).Size(100, 30).Clicked() {
				clicked = true
			}
			a.standIn(c, d, p, ui.Rect{W: 900, H: 600}, boardOwn, true, false)
		})
	}, 900, 600)
	settle(tt)
	tt.ClickAt(550, 515)
	if clicked {
		t.Fatal("a click on the stand-in reached the board under it")
	}
}

// The settings closed over a direction's page, the stand-in gives way only once the page is in focus again: the web
// view does not show under a blur.
func TestDirectionStandInWaitsForFocus(t *testing.T) {
	noClaude(t)
	a, _ := newTestApp(t)
	p := &dirPage{link: "offline-board", written: true}
	a.dirs.drawn = boardShown{link: p.link}
	var web, fades bool
	tt := ui.NewTester(func(c *ui.Context) {
		a.View(c)
		web, _, fades = a.standsIn(c, "", p, true)
	}, 1100, 700)
	settle(tt)
	a.Press("sheet")
	settle(tt)
	if web {
		t.Fatal("the settings open, the board still shows")
	}
	a.Press("sheet")
	tt.Frame()
	tt.Advance(motion.FollowFor / 2)
	if web && fades {
		t.Fatal("the stand-in fades with the page still out of focus")
	}
	settle(tt)
	if !web {
		t.Error("the page in focus again, the board does not show")
	}
}

// ⌘\ held folds the sheet once.
func TestDirectionFoldKeyHeld(t *testing.T) {
	noClaude(t)
	a, _ := newTestApp(t)
	d := drawnDirection(t, a, "Settings", time.Now(), 1)
	a.reloadDirs()
	a.dirPage(d.ID).starting = true
	a.dirs.fold = dirFold{set: true}
	tt := ui.NewTester(a.View, 1280, 850)
	settle(tt)
	a.Press("dir:" + d.ID)
	settle(tt)
	tt.Key(ui.Cmd, ui.KeyBackslash)
	if !a.sheetFolded(d.ID) {
		t.Fatal("⌘\\ did not fold the sheet")
	}
	tt.KeyRepeat(ui.Cmd, ui.KeyBackslash)
	if !a.sheetFolded(d.ID) {
		t.Fatal("held, ⌘\\ unfolded the sheet again")
	}
}

// Esc held stops the round waiting, and does not go on to leave the direction.
func TestDirectionEscapeHeld(t *testing.T) {
	noClaude(t)
	a, _ := newTestApp(t)
	d := drawnDirection(t, a, "Settings", time.Now(), 1)
	a.reloadDirs()
	a.dirPage(d.ID).starting = true
	tt := ui.NewTester(a.View, 1280, 850)
	settle(tt)
	a.Press("dir:" + d.ID)
	settle(tt)
	a.dirs.queue = []dirJob{{id: d.ID}}
	tt.Frame()
	tt.KeyDown(ui.KeyEscape)
	if a.running(d.ID) || a.page.kind != "direction" {
		t.Fatal("Esc did not stop the round waiting, or left the direction")
	}
	tt.KeyRepeat(0, ui.KeyEscape)
	tt.KeyUp(ui.KeyEscape)
	settle(tt)
	if a.page != (page{kind: "direction", id: d.ID}) {
		t.Fatalf("Esc held left the direction for %+v", a.page)
	}
}

// 新建方向's references are pictures, not buttons that do nothing: Tab goes from the field past them to the way to take
// one out.
func TestDirectionNewPlatesNoButton(t *testing.T) {
	noClaude(t)
	a, _ := newTestApp(t)
	ref := refOf(a.lib.Articles[0].ID)
	tt := ui.NewTester(a.View, 1100, 700)
	settle(tt)
	a.newDirection(ui.Rect{}, []directions.Ref{ref}, nil)
	settle(tt)
	tt.Key(0, ui.KeyTab)
	if label := locales.DirectionOpenRef(a.refName(ref.ID)); tt.Focused(label) {
		t.Fatalf("Tab stopped on %q, which opens nothing here", label)
	}
	if way := locales.DirectionRemoveRefNamed(a.refTip(ref.ID)); !tt.Focused(way) {
		t.Errorf("Tab from the field did not come to %q", way)
	}
}

// The stopwatch of a round is read out as it shows.
func TestDirectionElapsedReadOut(t *testing.T) {
	a := &App{}
	tt := ui.NewTester(func(c *ui.Context) { a.elapsed(c, c.Now().Add(-42*time.Second), 13) }, 1100, 700)
	tt.Frame()
	for _, n := range tt.AccessAll() {
		if strings.Contains(n.Name, "0:42") || strings.Contains(n.Value, "0:42") {
			return
		}
	}
	t.Fatalf("no one reads the stopwatch: %+v", tt.AccessAll())
}

// Leaving a direction whose board has not drawn, the loading scene goes with the page.
func TestDirectionLeftKeepsLoading(t *testing.T) {
	noClaude(t)
	a, _ := newTestApp(t)
	a.Reduce = true
	d := drawnDirection(t, a, "Settings", time.Now(), 0)
	a.dirs.run = &dirRun{job: dirJob{id: d.ID}, began: time.Now()}
	p := a.dirPage(d.ID)
	p.link = "offline-board" // started, nothing drawn on it yet
	live := true
	tt := ui.NewTester(func(c *ui.Context) {
		a.standIn(c, d, p, ui.Rect{W: 900, H: 600}, boardOwn, live, false)
	}, 900, 600)
	settle(tt)
	shown := bytes.Clone(tt.Image().Pix)
	live = false
	settle(tt)
	if !bytes.Equal(shown, tt.Image().Pix) {
		t.Fatal("the loading scene went before the page")
	}
}

// The sheet 新建方向 opened is open on that visit only: the direction come to again, it is as the reader keeps sheets.
func TestDirectionNewSheetOpenOnce(t *testing.T) {
	noClaude(t)
	a, _ := newTestApp(t)
	d := drawnDirection(t, a, "Settings", time.Now(), 1)
	a.reloadDirs()
	a.dirPage(d.ID).starting = true
	a.dirs.fold = dirFold{set: true, on: true}
	a.dirs.openFor = d.ID // as 新建方向 leaves it, sent
	tt := ui.NewTester(a.View, 1280, 850)
	settle(tt)
	a.Press("dir:" + d.ID)
	settle(tt)
	if a.sheetFolded(d.ID) {
		t.Fatal("the new direction's sheet is folded")
	}
	a.Press("back")
	settle(tt)
	a.Press("dir:" + d.ID)
	settle(tt)
	if _, ok := tt.Find(locales.DirectionUnfold()); !ok {
		t.Fatal("come to again, the sheet is open, though the reader keeps sheets folded")
	}
}

// 新建方向's field, empty, is as tall as its example set in it: the example shows whole, and the field is no taller, in
// either language.
func TestDirectionNewExampleWhole(t *testing.T) {
	noClaude(t)
	t.Cleanup(func() { i18n.SetLocaleFunc(func() string { return "zh-Hans" }) })
	for _, loc := range []string{"zh-Hans", "en"} {
		i18n.SetLocaleFunc(func() string { return loc })
		a, _ := newTestApp(t)
		refs := []directions.Ref{refOf(a.lib.Articles[0].ID), refOf(a.lib.Articles[1].ID), refOf(a.lib.Articles[2].ID)}
		tt := ui.NewTester(a.View, 1100, 700)
		tt.SetLocale(loc)
		settle(tt)
		a.newDirection(ui.Rect{}, refs, nil)
		settle(tt)
		empty, ok := tt.Find(locales.DirectionComposer())
		if !ok {
			t.Fatalf("%s: no field", loc)
		}
		tt.Type(wordsHint(len(refs)))
		settle(tt)
		set, _ := tt.Find(locales.DirectionComposer())
		if d := empty.H - set.H; d < -1 || d > 1 {
			t.Errorf("%s: empty, the field is %.0f tall; its example written in it, %.0f", loc, empty.H, set.H)
		}
	}
}

// A first round's board before Claude Code writes its canvas has nothing to show but Artideck saying it has none: the
// stand-in holds its place, past the while it waits for a board to draw; the canvas written, it gives way that while
// after.
func TestDirectionBoardWaitsForCanvas(t *testing.T) {
	a := &App{opt: Options{DataDir: t.TempDir()}}
	d, err := a.dirStore().New("Board", nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	p := a.dirPage(d.ID)
	p.link = "offline-board"
	a.dirs.webOf = p.link
	var web, stands bool
	tt := ui.NewTester(func(c *ui.Context) { web, stands, _ = a.standsIn(c, d.ID, p, true) }, 900, 600)
	tt.Frame()
	tt.Advance(boardMost + time.Second)
	tt.Frame()
	if !web || !stands {
		t.Fatalf("no canvas yet, %v after the page showed: web view %v, stand-in %v", boardMost+time.Second, web, stands)
	}
	board := directions.BoardFolder(a.dirStore().Folder(d.ID))
	must(t, os.MkdirAll(board, 0o755))
	must(t, os.WriteFile(filepath.Join(board, "canvas.json"), []byte("{}"), 0o644))
	tt.Advance(time.Second)
	tt.Frame()
	if !stands {
		t.Fatal("the canvas just written, the stand-in gave way before the board could draw")
	}
	tt.Advance(boardMost)
	tt.Frame()
	if stands {
		t.Error("the canvas written, the stand-in still holds the board's place")
	}
}

// Between a round's end and its board drawing again on its page, before any cover, the stand-in keeps the loading
// scene: a board with no canvas, no round running, shows none.
func TestDirectionStandInWhileBoardLoads(t *testing.T) {
	a := &App{opt: Options{DataDir: t.TempDir()}, Reduce: true}
	d, err := a.dirStore().New("Board", nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	d.Rounds, d.Shown = 1, 1
	must(t, a.dirStore().Save(d))
	p := a.dirPage(d.ID)
	p.link = "offline-board"
	a.dirs.webOf = p.link
	bare := func() bool { // the window's ground alone
		tt := ui.NewTester(func(c *ui.Context) { a.standIn(c, d, p, ui.Rect{W: 900, H: 600}, boardOwn, true, false) }, 900, 600)
		tt.Frame()
		img := tt.Image()
		for y := 0; y < 600; y += 3 {
			for x := 0; x < 900; x += 3 {
				if img.RGBAAt(x, y) != img.RGBAAt(0, 0) {
					return false
				}
			}
		}
		return true
	}
	if !bare() {
		t.Error("no canvas and no round running, the stand-in shows the loading scene")
	}
	p.written = true
	if bare() {
		t.Error("its board loading to show what was drawn, the stand-in shows nothing")
	}
}
