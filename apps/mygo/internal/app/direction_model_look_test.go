package app

import (
	"fmt"
	"image"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"

	"trie/internal/directions"
	"trie/internal/locales"
	"trie/internal/reader"
)

// TestDirectionModelLook writes the AI switch and its menu as they show: a direction of three rounds with Claude Code
// alone and with both AIs, the menu open on each AI, the keys on the efforts, the switch pointed at and focused,
// 新建方向 with it, a round being drawn, a direction drawn with two models; in English at its longest, and at 1×. Each
// shot has a close-up of the switch beside it (-crop). Strips of frames show its motion: the menu growing out of it, an
// effort chosen, a model chosen, the other AI chosen (m…-NNNms, the menu's room over the switch):
// DIRMODEL=dir DIRMODEL_DIRS=folder go test -run DirectionModelLook, the direction seeded from folder/69a8e7ad.
func TestDirectionModelLook(t *testing.T) {
	out, from := os.Getenv("DIRMODEL"), os.Getenv("DIRMODEL_DIRS")
	if out == "" || from == "" {
		t.Skip("DIRMODEL or DIRMODEL_DIRS not set")
	}
	reader.RegisterSerif() // English words in New York, as the app sets them
	must(t, os.MkdirAll(out, 0o755))
	lang := func(en bool) {
		loc := "zh-Hans"
		if en {
			loc = "en"
		}
		i18n.SetLocaleFunc(func() string { return loc })
	}
	t.Cleanup(func() { lang(false) })
	now := time.Now()
	claude, _ := agentTools(t, true, false)
	both, _ := agentTools(t, true, true)
	both.CodexModels = []directions.Model{ // as this Mac's Codex lists them
		{ID: "gpt-6.2-sol", Name: "GPT-6.2-Sol", Efforts: directions.Efforts},
		{ID: "gpt-6.2-astra", Name: "GPT-6.2-Astra", Efforts: directions.Efforts},
		{ID: "gpt-6.1-terra", Name: "GPT-6.1 Terra", Efforts: directions.Efforts},
		{ID: "gpt-6.1-sol", Name: "GPT-6.1-Sol", Efforts: directions.Efforts},
	}
	type words struct{ asked, second, said1, said2, said3 string }
	zh := words{"做一个落地页", "A 的方向不错。导航再紧凑一点，主按钮试试琥珀色，再给一版窄屏的样子。", "",
		"在 A 的基础上画了两版：A1 把导航收成一行、主按钮换成琥珀色；A2 再加上窄屏的排法。我更推荐 A1，窄屏可以之后再细化。",
		"照画板上的两条评论改了 A1：首屏标题缩到两行，价格区三张卡片对齐到同一条基线。"}
	en := words{"Make a landing page", "A is close. Tighten the navigation, try an amber primary button, and show it on a narrow screen.",
		"I drew three landing page directions side by side: a paper magazine, a crisp product page and dark big type. Pick one, or tell me about your product on the board.",
		"Drew two takes on A: A1 puts the navigation on one line with an amber primary button; A2 adds the narrow layout. A1 is the one I'd pick.",
		"Changed A1 as the two comments on the board asked: the headline now takes two lines, and the three price cards share a baseline."}
	opus := directions.Note{Agent: directions.Claude, Model: "claude-opus-5-5", Effort: "high"}
	astra := directions.Note{Agent: directions.Codex, Model: "gpt-6.2-astra", Effort: "xhigh"}
	const id = "a0000003"
	// rounds seeds direction id with three rounds, drawn round by round as by says, its next round going to next.
	rounds := func(a *App, w words, by [3]directions.Note, next agentPick) {
		folder := a.dirStore().Folder(id)
		must(t, os.CopyFS(folder, os.DirFS(filepath.Join(from, "69a8e7ad"))))
		for _, n := range []string{"002", "003"} {
			must(t, os.CopyFS(filepath.Join(folder, "rounds", n), os.DirFS(filepath.Join(folder, "rounds", "001"))))
		}
		d, err := a.dirStore().Get(id)
		must(t, err)
		said1 := w.said1
		if said1 == "" {
			said1 = d.Notes[0].Said
		}
		d.Name, d.Asked, d.Rounds, d.Shown = w.asked, w.asked, 3, 3
		d.Agent, d.Model, d.Effort = next.agent, next.model, next.effort
		d.Notes = []directions.Note{
			{Round: 1, Words: w.asked, Said: said1, Began: now.Add(-3*time.Hour - 109*time.Second), At: now.Add(-3 * time.Hour)},
			{Round: 2, Words: w.second, Said: w.said2, Began: now.Add(-48*time.Minute - 151*time.Second), At: now.Add(-48 * time.Minute)},
			{Round: 3, Kind: directions.NoteBoard, Said: w.said3, Began: now.Add(-9*time.Minute - 118*time.Second), At: now.Add(-9 * time.Minute)},
		}
		for i := range d.Notes {
			d.Notes[i].Agent, d.Notes[i].Model, d.Notes[i].Effort = by[i].Agent, by[i].Model, by[i].Effort
		}
		must(t, a.dirStore().Save(d))
	}
	claudeNext := agentPick{directions.Claude, "opus", "high"}
	astraNext := agentPick{directions.Codex, "gpt-6.2-astra", "xhigh"}
	allOpus := [3]directions.Note{opus, opus, opus}
	switchAt := func(a *App, tt *ui.Tester) (ui.Rect, bool) {
		pk := a.pickFor(id)
		if f := a.dirs.form; f != nil {
			pk = a.formPick(f)
		}
		n, ok := tt.Access(a.switchLabel(pk))
		return n.Bounds, ok
	}
	focusSwitch := func(a *App, tt *ui.Tester) {
		name := a.switchLabel(a.pickFor(id))
		for range 120 {
			if tt.Focused(name) {
				return
			}
			tt.Key(0, ui.KeyTab)
			tt.Frame()
		}
		t.Errorf("Tab never reached the switch: %q", tt.Texts())
	}
	clickSwitch := func(a *App, tt *ui.Tester, _ string) { must(t, tt.Click(a.switchLabel(a.pickFor(id)))) }
	looks := []struct {
		name  string
		en    bool
		scale float32
		tools directions.Tools
		crop  string // the close-up: "composer", "menu", "card"
		set   func(a *App)
		act   func(a *App, tt *ui.Tester, id string)
		// frames, set, are the times after act the strip's frames are taken at, in place of the shot.
		frames []time.Duration
	}{
		{name: "1-claude-alone", scale: 2, tools: claude, crop: "composer", set: func(a *App) { rounds(a, zh, allOpus, claudeNext) }},
		{name: "2-both", scale: 2, tools: both, crop: "composer", set: func(a *App) { rounds(a, zh, allOpus, claudeNext) }},
		{name: "3-menu-claude", scale: 2, tools: both, crop: "menu", set: func(a *App) { rounds(a, zh, allOpus, claudeNext) },
			act: clickSwitch},
		{name: "4-menu-codex", scale: 2, tools: both, crop: "menu", set: func(a *App) {
			rounds(a, zh, [3]directions.Note{opus, opus, astra}, agentPick{directions.Codex, "gpt-6.2-astra", "high"})
		}, act: clickSwitch},
		{name: "5-menu-keys", scale: 2, tools: both, crop: "menu", set: func(a *App) { rounds(a, zh, allOpus, claudeNext) },
			act: func(a *App, tt *ui.Tester, _ string) {
				focusSwitch(a, tt)
				tt.Key(0, ui.KeyEnter)
				settle(tt)
				tt.Key(0, ui.KeyEnd) // down to the efforts, on the one chosen
				tt.Frame()
				tt.Key(0, ui.KeyRight) // and along them
			}},
		{name: "6-new", scale: 2, tools: both, crop: "card", set: func(a *App) {}, act: func(a *App, tt *ui.Tester, _ string) {
			var refs []directions.Ref
			for i := range a.lib.Articles {
				if art := &a.lib.Articles[i]; art.Favorite && len(refs) < 2 {
					refs = append(refs, refOf(art.ID))
				}
			}
			a.newDirection(ui.Rect{}, refs, nil)
			settle(tt)
			a.dirs.form.words = "照这几件的风格做一个深色、安静的设置页"
		}},
		{name: "7-two-models", scale: 2, tools: both, crop: "composer", set: func(a *App) {
			rounds(a, zh, [3]directions.Note{opus, opus, astra}, astraNext)
		}},
		{name: "8-drawing", scale: 2, tools: both, crop: "composer", set: func(a *App) {
			rounds(a, zh, allOpus, claudeNext)
			a.dirs.run = &dirRun{job: dirJob{id: id, words: "首屏标题再大一点", agent: directions.Claude}, began: now.Add(-83 * time.Second)}
			a.dirPage(id).doing(directions.Step{Do: directions.Thinking}, true)
			a.dirPage(id).doing(directions.Step{Do: directions.Drawing}, true)
		}},
		{name: "9-switch-hover", scale: 2, tools: both, crop: "composer", set: func(a *App) { rounds(a, zh, allOpus, claudeNext) },
			act: func(a *App, tt *ui.Tester, _ string) {
				if r, ok := switchAt(a, tt); ok {
					tt.Move(r.X+r.W/2, r.Y+r.H/2)
				}
			}},
		{name: "10-switch-focus", scale: 2, tools: both, crop: "composer", set: func(a *App) { rounds(a, zh, allOpus, claudeNext) },
			act: func(a *App, tt *ui.Tester, _ string) { focusSwitch(a, tt) }},
		{name: "en-2-both", en: true, scale: 2, tools: both, crop: "composer", set: func(a *App) { rounds(a, en, allOpus, claudeNext) }},
		{name: "en-4-menu-codex-long", en: true, scale: 2, tools: both, crop: "menu", set: func(a *App) {
			rounds(a, en, [3]directions.Note{opus, opus, astra}, astraNext)
		}, act: clickSwitch},
		{name: "en-6-new", en: true, scale: 2, tools: both, crop: "card", set: func(a *App) { a.prefs.Picks = map[directions.Agent]modelPick{} },
			act: func(a *App, tt *ui.Tester, _ string) {
				a.choosePick("", astraNext)
				a.newDirection(ui.Rect{}, nil, nil)
				settle(tt)
				a.dirs.form.words = "A quiet, dark settings page"
			}},
		{name: "m1-menu-grow", scale: 2, tools: both, set: func(a *App) { rounds(a, zh, allOpus, claudeNext) }, act: clickSwitch,
			frames: []time.Duration{0, 40 * time.Millisecond, 80 * time.Millisecond, 160 * time.Millisecond}},
		{name: "m2-effort", scale: 2, tools: both, set: func(a *App) { rounds(a, zh, allOpus, claudeNext) },
			act: func(a *App, tt *ui.Tester, _ string) {
				clickSwitch(a, tt, "")
				settle(tt)
				must(t, tt.Click(locales.DirectionEffortXHigh()))
			}, frames: []time.Duration{0, 120 * time.Millisecond, 250 * time.Millisecond, 600 * time.Millisecond}},
		{name: "m3-model-words", scale: 2, tools: both, set: func(a *App) { rounds(a, zh, allOpus, claudeNext) },
			act: func(a *App, tt *ui.Tester, _ string) {
				clickSwitch(a, tt, "")
				settle(tt)
				must(t, tt.Click("Sonnet 5.5"))
			}, frames: []time.Duration{0, 80 * time.Millisecond, 160 * time.Millisecond, 300 * time.Millisecond}},
		{name: "m4-ai", scale: 2, tools: both, set: func(a *App) { rounds(a, zh, allOpus, claudeNext) },
			act: func(a *App, tt *ui.Tester, _ string) {
				clickSwitch(a, tt, "")
				settle(tt)
				must(t, tt.Click(locales.DirectionCodex()))
			}, frames: []time.Duration{0, 80 * time.Millisecond, 160 * time.Millisecond, 400 * time.Millisecond}},
		{name: "1x-2-both", scale: 1, tools: both, crop: "composer", set: func(a *App) { rounds(a, zh, allOpus, claudeNext) }},
		{name: "1x-3-menu-claude", scale: 1, tools: both, crop: "menu", set: func(a *App) { rounds(a, zh, allOpus, claudeNext) },
			act: clickSwitch},
	}
	for _, l := range looks {
		if only := os.Getenv("DIRMODEL_ONLY"); only != "" && only != l.name {
			continue
		}
		standIn(t, l.tools)
		lang(l.en)
		a, _ := newTestApp(t)
		t.Cleanup(a.dirs.kept.Wait)
		tt := ui.NewTester(a.View, 1280, 850)
		tt.SetScale(l.scale)
		if l.en {
			tt.SetLocale("en")
		}
		settle(tt)                                                  // the library read, for the references
		a.prefs.Seen = map[string]string{"opus": "claude-opus-5-5"} // as after a round of Opus
		l.set(a)
		a.reloadDirs()
		if a.direction(id) != nil {
			a.Press("dir:" + id)
			settle(tt)
		}
		a.lookForTools() // as a direction's page and 新建方向 do
		whenDone(t, tt, func() bool { return a.dirs.known })
		settle(tt)
		tt.Move(1272, 842)
		before, _ := switchAt(a, tt)
		if l.act != nil {
			l.act(a, tt, id)
			tt.Frame()
		}
		if l.frames != nil {
			r := ui.Rect{X: a.area.X, Y: before.Y - 296, W: sheetW, H: 296 + before.H + 16}
			b := image.Rect(int(r.X*l.scale), int(r.Y*l.scale), int((r.X+r.W)*l.scale), int((r.Y+r.H)*l.scale))
			var at time.Duration
			for _, d := range l.frames {
				if d > at {
					tt.Advance(d - at)
					at = d
				}
				img := tt.Image()
				savePNG(t, filepath.Join(out, fmt.Sprintf("%s-%03dms.png", l.name, d.Milliseconds())), img.SubImage(b.Intersect(img.Bounds())))
			}
			continue
		}
		tt.Advance(2 * time.Second)
		if r := a.dirs.run; r != nil { // the stopwatch's digits rolled to the second's, rather than caught rolling
			tt.Advance(time.Second + 700*time.Millisecond - tt.Now().Sub(r.began)%time.Second)
		}
		tt.Frame()
		img := tt.Image()
		savePNG(t, filepath.Join(out, l.name+".png"), img)
		sw, ok := switchAt(a, tt)
		if !ok {
			t.Errorf("%s: no switch: %q", l.name, tt.Texts())
		} else {
			// The close-up, in points: the conversation's width under its words; the menu over the switch; the card.
			r := ui.Rect{X: a.area.X, Y: sw.Y - 104, W: sheetW, H: sw.H + 128}
			switch l.crop {
			case "menu":
				if m, ok := tt.Access(locales.DirectionAgentMenu()); ok {
					r.Y, r.H = m.Bounds.Y-24, sw.Y+sw.H+24-(m.Bounds.Y-24)
				}
			case "card":
				r = ui.Rect{X: sw.X - 14 - 24, Y: sw.Y - 220, W: composeW + 48, H: 220 + sw.H + 10 + 24}
			}
			s := l.scale
			b := image.Rect(int(r.X*s), int(r.Y*s), int((r.X+r.W)*s), int((r.Y+r.H)*s)).Intersect(img.Bounds())
			savePNG(t, filepath.Join(out, l.name+"-crop.png"), img.SubImage(b))
		}
		a.dirs.run = nil
	}
}
