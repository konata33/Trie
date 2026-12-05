package app

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"trie/internal/directions"
	"trie/internal/locales"
	"trie/internal/theme"
)

// optionsBoard is a stand-in for Artideck answering for a board whose first round asks one question, g1, of three
// boards in round r1, a recommended: it notes what it is asked in log, keeps a board chosen with comment choose and a
// round submitted with comment submit, each changing the board's comments, and tells them as comment list does. And
// a Claude Code that is there.
func optionsBoard(t *testing.T) (tools directions.Tools, dir string) {
	t.Helper()
	dir = t.TempDir()
	write := func(name, body string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body), 0o755); err != nil {
			t.Fatal(err)
		}
		return path
	}
	adeck := write("adeck", `dir=$(dirname "$0")
eval folder=\${$#}
echo "$*" >> "$dir/log"
comments="$folder/.artideck/artifacts/artboard/direction/comments.json"
case "$1 $2" in
"comment choose")
	echo "$6" > "$dir/choice"; touch "$comments"
	echo '{"command":"comment.choose","outcome":"success"}' ;;
"comment submit")
	echo "2026-12-04T06:04:22Z" > "$dir/submitted"; touch "$comments"
	echo '{"command":"comment.submit","outcome":"success"}' ;;
"comment list")
	state=open; sub=''
	[ -f "$dir/submitted" ] && state=submitted && sub=',"submitted":"'$(cat "$dir/submitted")'"'
	if [ "$4" = all ]; then
		echo '{"command":"comment.list","outcome":"success","data":{"sections":{"threads":{"items":[]},"rounds":{"items":[{"id":"r1","state":"'$state'"}]}}}}'
	else
		choice=$(cat "$dir/choice" 2>/dev/null); rec=false
		[ -z "$choice" ] && choice=a && rec=true
		echo '{"command":"comment.list","outcome":"success","data":{"sections":{"groups":{"items":[{"id":"g1","kind":"choose","round":"r1","choice":"'$choice'","byRecommendation":'$rec'}]},"rounds":{"items":[{"id":"r1","state":"'$state'"'$sub'}]}}}}'
	fi ;;
*) echo '{"data":{"localUrl":"http://127.0.0.1:9/board"}}' ;;
esac
`)
	return directions.Tools{Artideck: adeck, Claude: write("claude", "exec /bin/sleep 30\n"), Path: "/usr/bin:/bin"}, dir
}

// optionsDirection is a direction whose rounds each drew a question of three boards, the first round's in group g1 and
// those after in g2, g3…, each recommending its first: kept as rounds, the last on the board.
func optionsDirection(t *testing.T, a *App, rounds int) *directions.Direction {
	t.Helper()
	d := drawnDirection(t, a, "落地页", time.Now(), rounds)
	folder := a.dirStore().Folder(d.ID)
	boards, groups := map[string]any{}, map[string]any{}
	var canvas []byte
	for n := 1; n <= rounds; n++ {
		g, ids := "g"+string(rune('0'+n)), []string{"a", "b", "c"}
		if n > 1 {
			for i := range ids {
				ids[i] += string(rune('0' + n))
			}
		}
		for i, id := range ids {
			boards[id] = map[string]any{"title": []string{"A · 纸本杂志", "B · 清爽产品", "C · 暗色大字"}[i], "x": 1360 * i, "y": 3000 * n}
		}
		groups[g] = map[string]any{"title": "落地页走哪种气质？", "boards": ids, "choose": true, "recommend": ids[0]}
		var err error
		if canvas, err = json.Marshal(map[string]any{"boards": boards, "groups": groups}); err != nil {
			t.Fatal(err)
		}
		dir := filepath.Join(folder, "rounds", "00"+string(rune('0'+n)))
		must(t, os.MkdirAll(dir, 0o755))
		must(t, os.WriteFile(filepath.Join(dir, "canvas.json"), canvas, 0o644))
	}
	board := directions.BoardFolder(folder)
	must(t, os.MkdirAll(board, 0o755))
	must(t, os.WriteFile(filepath.Join(board, "canvas.json"), canvas, 0o644))
	return d
}

// openChoices opens direction d's page with the reader's tools as given, its board started by them.
func openChoices(t *testing.T, a *App, tools directions.Tools, d *directions.Direction) *ui.Tester {
	t.Helper()
	a.setTools(tools)
	a.reloadDirs()
	tt := ui.NewTester(a.View, 1280, 850)
	settle(tt)
	a.Press("dir:" + d.ID)
	settle(tt)
	return tt
}

// option finds the row of the board titled title in the card of what a round drew.
func option(t *testing.T, tt *ui.Tester, title string) ui.AccessInfo {
	t.Helper()
	for _, name := range []string{title, locales.DirectionOptionRecommended(title)} {
		if o, ok := tt.AccessByRole(ui.RoleRadio, name); ok {
			return o
		}
	}
	t.Fatalf("no option %q", title)
	return ui.AccessInfo{}
}

func asked(dir string) string {
	data, _ := os.ReadFile(filepath.Join(dir, "log"))
	return string(data)
}

// The options a round drew are a card: the question over a row for each board 76 tall, 4 apart, its picture 48 × 64 at
// its left, 10 in, and a radio 16 across at its end; under them the keys that choose and the way to go on, a small
// primary button 24 tall, not yet to be pressed. Before a board's picture is taken, its place is held; taken, it shows there, the row the same
// height.
func TestDirectionOptionsLook(t *testing.T) {
	noClaude(t)
	a, _ := newTestApp(t)
	tools, _ := optionsBoard(t)
	d := optionsDirection(t, a, 1)
	tt := openChoices(t, a, tools, d)
	card, ok := tt.AccessByRole(ui.RoleRadioGroup, "落地页走哪种气质？")
	if !ok {
		t.Fatal("no card for the question")
	}
	rows := []ui.AccessInfo{option(t, tt, "A · 纸本杂志"), option(t, tt, "B · 清爽产品"), option(t, tt, "C · 暗色大字")}
	for i, r := range rows {
		if r.Bounds.H != 76 || r.Bounds.X != card.Bounds.X+12 || r.Bounds.W != card.Bounds.W-24 {
			t.Errorf("row %d at %+v in the card at %+v", i, r.Bounds, card.Bounds)
		}
		if i > 0 && r.Bounds.Y-(rows[i-1].Bounds.Y+rows[i-1].Bounds.H) != 4 {
			t.Errorf("row %d %.1f under the one before", i, r.Bounds.Y-(rows[i-1].Bounds.Y+rows[i-1].Bounds.H))
		}
		if r.Checked {
			t.Errorf("row %d chosen with nothing chosen", i)
		}
	}
	keys, ok := tt.Find(locales.DirectionChooseKeys(strings.Join([]string{"A", "B", "C"}, locales.CommonListSeparator())))
	if !ok || keys.Y < rows[2].Bounds.Y+rows[2].Bounds.H+20 {
		t.Errorf("the keys at %+v, %v", keys, ok)
	}
	if b, ok := tt.AccessByRole(ui.RoleButton, locales.DirectionChooseOne()); !ok || !b.Disabled || b.Bounds.H != 24 {
		t.Errorf("with none chosen, the way on is %+v, %v", b, ok)
	}
	// The picture's place: the surface, 48 × 64, 10 in from the row's left and amid its height.
	r := rows[1].Bounds
	at := func(x, y float32) color.RGBA {
		img := tt.Image()
		s := float32(img.Bounds().Dx()) / 1280
		return img.RGBAAt(int(x*s), int(y*s))
	}
	if got := at(r.X+10+24, r.Y+38); got != (color.RGBA{theme.Surface.R, theme.Surface.G, theme.Surface.B, 255}) {
		t.Errorf("the picture's place shows %v, not the surface", got)
	}
	if got := at(r.X+10+48+4, r.Y+38); got == (color.RGBA{theme.Surface.R, theme.Surface.G, theme.Surface.B, 255}) {
		t.Error("the picture's place is wider than 48")
	}
	// Its picture taken, it comes in there, the row as tall as it was.
	pic := image.NewRGBA(image.Rect(0, 0, 96, 128))
	for i := range pic.Pix {
		pic.Pix[i] = 0xF0
	}
	var buf bytes.Buffer
	must(t, png.Encode(&buf, pic))
	path := directions.Thumb(a.dirStore().Folder(d.ID), "b")
	must(t, os.MkdirAll(filepath.Dir(path), 0o755))
	must(t, os.WriteFile(path, buf.Bytes(), 0o644))
	tt.Advance(1100 * time.Millisecond)
	whenDone(t, tt, func() bool { th := a.dirs.thumbs[path]; return th != nil && th.bmp != nil })
	settle(tt)
	if got := at(r.X+10+24, r.Y+38); got.R < 0xE0 {
		t.Errorf("the picture taken, its place shows %v", got)
	}
	if b := option(t, tt, "B · 清爽产品").Bounds; b != r {
		t.Errorf("the picture came, the row went from %+v to %+v", r, b)
	}
}

// A click on a row chooses it on the board, as the board's own choosing does; the letter of another, the focus in the
// card, chooses that one, the focus going to its row. Chosen on the board itself, the card follows.
func TestDirectionOptionsChoose(t *testing.T) {
	noClaude(t)
	a, _ := newTestApp(t)
	tools, dir := optionsBoard(t)
	d := optionsDirection(t, a, 1)
	tt := openChoices(t, a, tools, d)
	b := option(t, tt, "B · 清爽产品")
	tt.ClickAt(b.Bounds.X+b.Bounds.W/2, b.Bounds.Y+b.Bounds.H/2)
	whenDone(t, tt, func() bool { return option(t, tt, "B · 清爽产品").Checked && len(a.dirPage(d.ID).picking) == 0 })
	if !strings.Contains(asked(dir), "comment choose --group g1 --board b --artifact artboard/direction") {
		t.Fatalf("the board was not asked to choose b:\n%s", asked(dir))
	}
	if go_, ok := tt.AccessByRole(ui.RoleButton, locales.DirectionGoOn("B")); !ok || go_.Disabled {
		t.Errorf("B chosen, the way on is %+v, %v", go_, ok)
	}
	for range 120 { // to a row of the card, past the sidebar, the top band and the conversation before it
		if option(t, tt, "B · 清爽产品").Focused {
			break
		}
		tt.Key(0, ui.KeyTab)
		tt.Frame()
	}
	tt.Key(0, ui.KeyC)
	whenDone(t, tt, func() bool { return option(t, tt, "C · 暗色大字").Checked && len(a.dirPage(d.ID).picking) == 0 })
	if !strings.Contains(asked(dir), "--group g1 --board c") || !option(t, tt, "C · 暗色大字").Focused {
		t.Errorf("C pressed: asked\n%s\nC's row focused %v", asked(dir), option(t, tt, "C · 暗色大字").Focused)
	}
	if option(t, tt, "B · 清爽产品").Checked {
		t.Error("two chosen")
	}
	// Chosen on the board: the card shows it within a second or so.
	must(t, os.WriteFile(filepath.Join(dir, "choice"), []byte("a\n"), 0o644))
	comments := filepath.Join(directions.BoardFolder(a.dirStore().Folder(d.ID)), "comments.json")
	later := time.Now().Add(2 * time.Second)
	must(t, os.WriteFile(comments, []byte("{}"), 0o644))
	must(t, os.Chtimes(comments, later, later))
	tt.Advance(1100 * time.Millisecond)
	whenOn(t, tt, func() bool { return option(t, tt, "A · 纸本杂志").Checked })
}

// whenOn is whenDone with the clock running on, for what the page does each second.
func whenOn(t *testing.T, tt *ui.Tester, ok func() bool) {
	t.Helper()
	whenDone(t, tt, func() bool { tt.Advance(100 * time.Millisecond); return ok() })
}

// 按 A 接着画 submits the board's round, as its 提交 bar does, and the AI is told in a round, as for a round submitted on
// the board; the card then shows what went, the other rows faint, and chooses no more. While a round of the direction is
// drawn, the way on cannot be pressed.
func TestDirectionOptionsHandOver(t *testing.T) {
	noClaude(t)
	a, _ := newTestApp(t)
	tools, dir := optionsBoard(t)
	d := optionsDirection(t, a, 1)
	tt := openChoices(t, a, tools, d)
	t.Cleanup(func() { a.dirs.run, a.dirs.queue = nil, nil })
	a.dirs.run = &dirRun{job: dirJob{id: d.ID}} // this direction drawn
	b := option(t, tt, "A · 纸本杂志")
	tt.ClickAt(b.Bounds.X+b.Bounds.W/2, b.Bounds.Y+b.Bounds.H/2)
	whenDone(t, tt, func() bool { return option(t, tt, "A · 纸本杂志").Checked && len(a.dirPage(d.ID).picking) == 0 })
	if go_, ok := tt.AccessByRole(ui.RoleButton, locales.DirectionGoOn("A")); !ok || !go_.Disabled {
		t.Fatalf("drawn, the way on is %+v, %v", go_, ok)
	}
	a.dirs.run = &dirRun{job: dirJob{id: "another"}} // another drawn: what this one is told waits its turn
	settle(tt)
	go_, ok := tt.AccessByRole(ui.RoleButton, locales.DirectionGoOn("A"))
	if !ok || go_.Disabled {
		t.Fatalf("A chosen, the way on is %+v, %v", go_, ok)
	}
	tt.ClickAt(go_.Bounds.X+go_.Bounds.W/2, go_.Bounds.Y+go_.Bounds.H/2)
	tt.Frame()
	if _, ok := tt.Find(locales.DirectionWentOn("A")); !ok {
		t.Error("pressed, the card does not show at once what went")
	}
	whenOn(t, tt, func() bool { return len(a.dirs.queue) > 0 })
	if j := a.dirs.queue[0]; j.id != d.ID || j.kind != feedbackJob || j.mark != "round:r1" {
		t.Errorf("told the AI %+v", j)
	}
	if !strings.Contains(asked(dir), "comment submit --round r1 --artifact artboard/direction") {
		t.Errorf("the board was not asked to submit r1:\n%s", asked(dir))
	}
	settle(tt)
	if _, ok := tt.Find(locales.DirectionWentOn("A")); !ok {
		t.Error("submitted, the card does not say what went")
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, locales.DirectionGoOn("A")); ok {
		t.Error("submitted, the way on is still there")
	}
	c := option(t, tt, "C · 暗色大字")
	tt.ClickAt(c.Bounds.X+c.Bounds.W/2, c.Bounds.Y+c.Bounds.H/2)
	settle(tt)
	if strings.Contains(asked(dir), "--board c") || !option(t, tt, "A · 纸本杂志").Checked {
		t.Errorf("submitted, a click chose again:\n%s", asked(dir))
	}
}

// An earlier round's card, and any card whose round of the board was handed over, shows what was handed over then,
// read from what the direction kept, whatever the board tells now or with no board to ask; the latest open round's
// card chooses.
func TestDirectionOptionsHandedEarlier(t *testing.T) {
	noClaude(t)
	a, _ := newTestApp(t)
	d := optionsDirection(t, a, 2)
	at := time.Date(2026, 12, 4, 6, 4, 22, 0, time.UTC)
	must(t, directions.KeepChoices(a.dirStore().Folder(d.ID), directions.Choices{
		Groups: map[string]directions.Choice{"g1": {Round: "r1", Board: "b"}, "g2": {Round: "r2", Board: "a2", Recommended: true}},
		Rounds: map[string]directions.BoardRound{"r1": {Submitted: at}, "r2": {Open: true}},
	}))
	a.dirPage(d.ID).starting = true // no board to ask
	a.reloadDirs()
	tt := ui.NewTester(a.View, 1280, 850)
	settle(tt)
	a.Press("dir:" + d.ID)
	settle(tt)
	var first, second []ui.AccessInfo
	for _, info := range tt.AccessAll() {
		if info.Role != ui.RoleRadio {
			continue
		}
		if len(first) < 3 {
			first = append(first, info)
		} else {
			second = append(second, info)
		}
	}
	if len(first) != 3 || len(second) != 3 {
		t.Fatalf("rows %d and %d", len(first), len(second))
	}
	if first[0].Checked || !first[1].Checked || first[2].Checked {
		t.Errorf("the first round's handed over with B: %v %v %v", first[0].Checked, first[1].Checked, first[2].Checked)
	}
	if _, ok := tt.Find(locales.DirectionWentOn("B")); !ok {
		t.Error("the first round's card does not say what went")
	}
	for _, r := range second {
		if r.Checked {
			t.Errorf("the open round's card has %q chosen by its recommendation alone", r.Name)
		}
	}
	if b, ok := tt.AccessByRole(ui.RoleButton, locales.DirectionChooseOne()); !ok || !b.Disabled {
		t.Errorf("the open round's way on: %+v, %v", b, ok)
	}
}

// A board's picture is the top of it as the board's page showed it, its width or its height's three quarters, about its
// middle, at twice the picture's size at most; a board whose top did not show whole has none.
func TestDirectionBoardThumbs(t *testing.T) {
	shot := image.NewRGBA(image.Rect(0, 0, 2000, 1000)) // a page 1000 × 500 at two pixels a point
	paint := func(r image.Rectangle, c color.RGBA) {
		for y := r.Min.Y; y < r.Max.Y; y++ {
			for x := r.Min.X; x < r.Max.X; x++ {
				shot.SetRGBA(x, y, c)
			}
		}
	}
	paint(image.Rect(200, 100, 600, 900), color.RGBA{200, 0, 0, 255}) // a: 200 × 400 points at 100, 50
	paint(image.Rect(200, 100, 600, 140), color.RGBA{0, 0, 200, 255}) // its top band
	var buf bytes.Buffer
	must(t, png.Encode(&buf, shot))
	laid := map[string]any{"page": 1000, "high": 500, "canvas": []float32{50, 20, 900, 460}, "boards": []any{
		map[string]any{"id": "a", "rect": []float32{100, 50, 200, 400}},
		map[string]any{"id": "wide", "rect": []float32{700, 50, 600, 100}},   // its top's middle past the canvas's right
		map[string]any{"id": "under", "rect": []float32{0, 50, 200, 400}},    // left of the canvas
		map[string]any{"id": "tiny", "rect": []float32{400, 300, 10, 20}},    // too small to make out
		map[string]any{"id": "", "rect": []float32{400, 50, 100, 100}},       // no id
		map[string]any{"id": "wide2", "rect": []float32{350, 200, 300, 100}}, // 75 × 100 about its middle
	}}
	got := boardThumbs(buf.Bytes(), laid)
	if len(got) != 2 || got["a"] == nil || got["wide2"] == nil {
		t.Fatalf("pictures of %v", func() (ids []string) {
			for id := range got {
				ids = append(ids, id)
			}
			return
		}())
	}
	img, err := png.Decode(bytes.NewReader(got["a"]))
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != 96 || b.Dy() != 128 {
		t.Errorf("a's picture is %v, not 96 × 128", b)
	}
	if r, _, bl, _ := img.At(48, 2).RGBA(); bl>>8 < 150 || r>>8 > 50 {
		t.Errorf("a's picture does not start at its top: %v", img.At(48, 2))
	}
	if r, _, _, _ := img.At(48, 100).RGBA(); r>>8 < 150 {
		t.Errorf("a's picture is not of it: %v", img.At(48, 100))
	}
}

// A board goes by the letter its title opens with, after a mark or a space, as rounds title them; an English name that
// opens with "A" keeps it, and a letter other than the board's own place after a space stays in the name.
func TestBoardTagReadsTheLetter(t *testing.T) {
	for _, c := range []struct {
		title     string
		at        int
		tag, name string
	}{
		{"A · 纸本杂志", 0, "A", "纸本杂志"},
		{"B: Clean product", 1, "B", "Clean product"},
		{"A 安静墨色", 0, "A", "安静墨色"},
		{"C 石墨网格", 2, "C", "石墨网格"},
		{"A quiet room", 0, "A", "A quiet room"},
		{"B 暖墨纸页", 0, "A", "B 暖墨纸页"},
		{"暗色大字", 2, "C", "暗色大字"},
	} {
		if tag, name := boardTag(c.title, c.at); tag != c.tag || name != c.name {
			t.Errorf("boardTag(%q, %d) = %q, %q; want %q, %q", c.title, c.at, tag, name, c.tag, c.name)
		}
	}
}
