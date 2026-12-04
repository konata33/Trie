package app

import (
	"context"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"trie/internal/directions"
	"trie/internal/locales"
	"trie/internal/reader"
	"trie/internal/triemcp"
)

// TestDirectionPolishFrames writes a direction's motions frame by frame, a folder each, a picture a moment, named by
// its milliseconds: DIRPOLISH=dir DIRPOLISH_DIRS=folder go test -run DirectionPolishFrames, the direction made from
// the drawn round in folder/69a8e7ad. send: words sent by the pointer; steps: a round's steps coming; done: the round
// drawn; version: another version put on the board; open: the direction opened from the 方向 tab; hover: a reply
// pointed at. The same harness runs on the code before a change, for the pictures to set side by side.
func TestDirectionPolishFrames(t *testing.T) {
	out, from := os.Getenv("DIRPOLISH"), os.Getenv("DIRPOLISH_DIRS")
	if out == "" || from == "" {
		t.Skip("DIRPOLISH or DIRPOLISH_DIRS not set")
	}
	reader.RegisterSerif()
	dir := t.TempDir()
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		must(t, os.WriteFile(p, []byte(body), 0o755))
		return p
	}
	// The AI on this Mac stands still once it has the words; Artideck starts at once.
	tools := directions.Tools{Claude: write("claude", "#!/bin/sh\ncat >/dev/null\nsleep 60\n"),
		Artideck: write("adeck", "#!/bin/sh\necho '{\"data\":{\"localUrl\":\"http://127.0.0.1:9/board\"}}'\n"), Path: "/usr/bin:/bin"}
	real := checkTools
	checkTools = func(context.Context) (directions.Tools, directions.Problem) { return tools, directions.Ready }
	t.Cleanup(func() { checkTools = real })
	now := time.Now()
	// open is the app on a direction of three rounds, the third shown, its page open, its tools known.
	open := func(id string, words ...string) (*App, *ui.Tester) {
		a, _ := newTestApp(t)
		t.Cleanup(a.dirs.kept.Wait)
		folder := a.dirStore().Folder(id)
		must(t, os.CopyFS(folder, os.DirFS(filepath.Join(from, "69a8e7ad"))))
		d, err := a.dirStore().Get(id)
		must(t, err)
		said := []string{d.Notes[0].Said, "在 A 的基础上画了两版：A1 把导航收成一行、主按钮换成琥珀色；A2 再加上窄屏的排法。", "照画板上的两条评论改了 A1：首屏标题缩到两行。"}
		asked := []string{d.Asked, "A 的方向不错。导航再紧凑一点，主按钮试试琥珀色。", ""}
		d.Notes = nil
		for i := range 3 {
			n := directions.Note{Round: i + 1, Words: asked[i], Said: said[i], Began: now.Add(-time.Duration(3-i)*time.Hour - 100*time.Second),
				At: now.Add(-time.Duration(3-i) * time.Hour)}
			if i == 2 {
				n.Kind = directions.NoteBoard
			}
			d.Notes = append(d.Notes, n)
			round := filepath.Join(folder, "rounds", fmt.Sprintf("%03d", i+1))
			if i > 0 {
				must(t, os.CopyFS(round, os.DirFS(filepath.Join(folder, "rounds", "001"))))
			}
		}
		d.Rounds, d.Shown = 3, 3
		must(t, a.dirStore().Save(d))
		a.reloadDirs()
		a.setTools(tools)
		a.dirs.checked, a.dirs.fold = true, dirFold{set: true}
		tt := ui.NewTester(a.View, 1280, 850)
		tt.SetScale(2)
		settle(tt)
		if len(words) == 0 {
			a.Press("dir:" + id)
			settle(tt)
		}
		return a, tt
	}
	// save writes the window's crop, in points, as folder/<ms>.png.
	save := func(tt *ui.Tester, folder string, crop image.Rectangle, ms int64) {
		img := tt.Image()
		r := image.Rect(crop.Min.X*2, crop.Min.Y*2, crop.Max.X*2, crop.Max.Y*2).Intersect(img.Bounds())
		savePNG(t, filepath.Join(folder, fmt.Sprintf("%04d.png", ms)), img.SubImage(r))
	}
	// shoot runs act and writes the frames at as name/<ms>.png, of the sheet's column on the window: crop, in points; and
	// the frame before act as -017.png.
	shoot := func(a *App, tt *ui.Tester, name string, crop image.Rectangle, at []time.Duration, act func()) {
		folder := filepath.Join(out, name)
		must(t, os.MkdirAll(folder, 0o755))
		save(tt, folder, crop, -17)
		act()
		tt.Frame()
		var was time.Duration
		for _, ms := range at {
			if ms > was {
				tt.Advance(ms - was)
				was = ms
			}
			img := tt.Image()
			r := image.Rect(crop.Min.X*2, crop.Min.Y*2, crop.Max.X*2, crop.Max.Y*2).Intersect(img.Bounds())
			savePNG(t, filepath.Join(folder, fmt.Sprintf("%04d.png", ms.Milliseconds())), img.SubImage(r))
		}
		t.Logf("%s: %d frames", name, len(at))
	}
	ms := func(v ...int) []time.Duration {
		out := make([]time.Duration, len(v))
		for i, x := range v {
			out[i] = time.Duration(x) * time.Millisecond
		}
		return out
	}
	column := image.Rect(232, 300, 600, 850) // the sheet's lower part: the last rounds and the composer
	// frames runs act, which builds its own frames, and writes the n frames after it, each a refresh later, as shoot.
	frames := func(tt *ui.Tester, name string, crop image.Rectangle, n int, act func()) {
		folder := filepath.Join(out, name)
		must(t, os.MkdirAll(folder, 0o755))
		save(tt, folder, crop, -17)
		act()
		save(tt, folder, crop, 0)
		for i := 1; i <= n; i++ {
			tt.Advance(time.Second / 60)
			save(tt, folder, crop, (time.Duration(i) * time.Second / 60).Milliseconds())
		}
		t.Logf("%s: %d frames", name, n+1)
	}
	stop := func(a *App, id string) {
		a.stopDirection(id)
		if r := a.dirs.run; r != nil {
			r.halt()
		}
	}

	// send-start: the first frames after words are sent with Enter, a refresh apart.
	a, tt := open("a0000007")
	a.dirPage("a0000007").draft = "首屏标题再大一点，价格区去掉第三档。"
	must(t, tt.Click(locales.DirectionComposer()))
	tt.Key(0, ui.KeyRight) // the caret at the end of the words, as after writing them, nothing selected
	tt.Move(1270, 840)
	settle(tt)
	frames(tt, "send-start", column, 6, func() { tt.Key(0, ui.KeyEnter) })
	stop(a, "a0000007")

	// send: words written, sent with Enter, as they mostly are.
	a, tt = open("a0000001")
	a.dirPage("a0000001").draft = "首屏标题再大一点，价格区去掉第三档。"
	must(t, tt.Click(locales.DirectionComposer()))
	tt.Key(0, ui.KeyRight)
	tt.Move(1270, 840)
	settle(tt)
	shoot(a, tt, "send", column, ms(0, 67, 133, 200, 300, 400, 500, 700), func() { tt.Key(0, ui.KeyEnter) })
	// steps: the round's steps coming, a reference read, a direction drawn, the board checked.
	ref := "fav-00000000"
	if refs := a.direction("a0000001").Refs; len(refs) > 0 {
		ref = triemcp.Item{ID: refs[0].ID}.Key()
	} else if len(a.lib.Articles) > 0 {
		ref = triemcp.Item{ID: a.lib.Articles[0].ID}.Key()
	}
	step := func(st directions.Status, target string) func() {
		return func() {
			if r := a.dirs.run; r != nil {
				a.dirEvent(r, polishStep(st, target))
			}
		}
	}
	settle(tt)
	step(directions.Reading, ref)()
	settle(tt)
	shoot(a, tt, "steps", column, ms(0, 50, 100, 150, 250, 400, 750), step(directions.Drawing,
		".artideck/artifacts/artboard/direction/pages/landing/editorial.html"))
	step(polishChecking, "adeck check --artifact artboard/direction")()
	settle(tt)
	// done: the round drawn.
	shoot(a, tt, "done", column, ms(0, 150, 300, 500, 650, 800, 1100, 1500), func() {
		if r := a.dirs.run; r != nil {
			a.dirEvent(r, directions.Event{Done: true, Said: "首屏标题放大到三行以内，价格区只留两档，并把按钮改成描边的样子。"})
			time.Sleep(100 * time.Millisecond) // its version kept
		}
	})
	stop(a, "a0000001")

	// version: the first round put back on the board from its reply.
	a, tt = open("a0000002")
	n := a.direction("a0000002").Notes[0]
	show := locales.DirectionShowVersionAt(ago(n.At))
	if b, ok := tt.AccessByRole(ui.RoleButton, show); ok {
		tt.Move(b.Bounds.X+b.Bounds.W/2, b.Bounds.Y+b.Bounds.H/2)
		settle(tt)
	}
	shoot(a, tt, "version", image.Rect(232, 52, 600, 600), ms(0, 50, 100, 200, 300, 500), func() { must(t, tt.Click(show)) })

	// open: the direction opened from the 方向 tab, by the pointer.
	a, tt = open("a0000003", "tab")
	tt.Key(ui.Cmd, ui.Key4)
	settle(tt)
	tt.Move(1270, 840)
	shoot(a, tt, "open", image.Rect(232, 0, 600, 850), ms(0, 100, 200, 260, 320, 400, 500, 700), func() { a.Press("dir:a0000003") })

	// same: the words of the second round sent again, word for word, with Enter.
	a, tt = open("a0000006")
	a.dirPage("a0000006").draft = a.direction("a0000006").Notes[1].Words
	must(t, tt.Click(locales.DirectionComposer()))
	tt.Key(0, ui.KeyRight)
	tt.Move(1270, 840)
	settle(tt)
	shoot(a, tt, "same", column, ms(0, 67, 133, 200, 300, 400, 500, 700), func() { tt.Key(0, ui.KeyEnter) })
	stop(a, "a0000006")

	// fold, unfold: the sheet folded to its scale by the pointer, then opened again.
	a, tt = open("a0000005")
	tt.Move(1270, 840)
	settle(tt)
	page := image.Rect(232, 0, 1280, 850)
	shoot(a, tt, "fold", page, ms(0, 33, 67, 100, 150, 200, 300, 450), func() { must(t, tt.Click(locales.DirectionFold())) })
	tt.Move(1270, 840)
	settle(tt)
	shoot(a, tt, "unfold", page, ms(0, 33, 67, 100, 150, 200, 300, 450), func() { must(t, tt.Click(locales.DirectionUnfold())) })

	// hover: the pointer comes to rest on the second round's reply.
	a, tt = open("a0000004")
	tt.Move(1270, 840)
	settle(tt)
	said := a.direction("a0000004").Notes[1].Said
	shoot(a, tt, "hover", image.Rect(232, 52, 600, 600), ms(0, 100, 200, 300, 350, 400, 500), func() {
		if r, ok := tt.Find(said); ok {
			tt.Move(r.X+r.W/2, r.Y+r.H/2)
		}
	})

	// cut: a round cut short let go of from its note, 退回一轮, by the pointer; the window low, the conversation, longer
	// than it, at its end.
	a, tt = open("a0000008")
	cut, err := a.dirStore().Get("a0000008")
	must(t, err)
	cut.Cut = time.Now().Add(-8 * time.Minute)
	must(t, a.dirStore().Save(cut))
	a.reloadDirs()
	tt.SetSize(1280, 560)
	tt.Move(1270, 550)
	settle(tt)
	shoot(a, tt, "cut", image.Rect(232, 40, 600, 560), ms(0, 33, 67, 100, 150, 183, 217, 250, 300, 400, 550), func() {
		must(t, tt.Click(locales.DirectionGoBack()))
	})
}
