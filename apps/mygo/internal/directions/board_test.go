package directions

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// artideck start's JSON gives the board's local link, whatever else it printed.
func TestStartLink(t *testing.T) {
	out := `npm warn Unknown user config "home".
{"schema":"ryugi.cli/v1","command":"start","outcome":"success","data":{"status":"running","url":"http://localhost:27319/artboard/abc?k=1","localUrl":"http://localhost:27319/artboard/abc"}}
`
	if got := startLink([]byte(out)); got != "http://localhost:27319/artboard/abc" {
		t.Errorf("link %q", got)
	}
	if got := startLink([]byte("nothing\n")); got != "" {
		t.Errorf("link from nothing: %q", got)
	}
}

// The mark of the board's feedback names the threads waiting on Claude Code, with how many messages each holds, and
// the rounds the reader submitted; it changes when a message comes, and is empty when nothing waits.
func TestFeedbackMark(t *testing.T) {
	list := func(threads, rounds string) []byte {
		waiting := strings.Count(threads, `"waitingOn":"agent"`)
		return []byte(`{"schema":"ryugi.cli/v1","command":"comment.list","outcome":"success","data":{"artifact":"artboard/direction",` +
			`"sections":{"threads":{"items":[` + threads + `],"summary":{"open":2,"waitingOnAgent":` + string(rune('0'+waiting)) + `}},` +
			`"groups":{"items":[],"summary":{"chosen":1}},"rounds":{"items":[` + rounds + `]}}}}` + "\n")
	}
	one := `{"id":"T1","status":"open","waitingOn":"agent","messageCount":1},{"id":"T2","status":"open","waitingOn":"human","messageCount":3}`
	a, ok := feedbackMark(list(one, `{"id":"r1","state":"open"}`))
	if !ok || a != "T1:1" {
		t.Errorf("mark %q, %v", a, ok)
	}
	two := strings.Replace(one, `"messageCount":1`, `"messageCount":2`, 1)
	if b, _ := feedbackMark(list(two, `{"id":"r1","state":"submitted"}`)); b != "T1:2,round:r1" {
		t.Errorf("mark %q", b)
	}
	if c, ok := feedbackMark(list(`{"id":"T2","status":"open","waitingOn":"human","messageCount":3}`, "")); !ok || c != "" {
		t.Errorf("nothing waiting: %q, %v", c, ok)
	}
	if _, ok := feedbackMark([]byte("npm warn\n")); ok {
		t.Error("a mark from no list")
	}
}

// A round's version keeps the board's own files; showing it again puts them back and leaves later versions and the
// server's comments alone.
func TestRounds(t *testing.T) {
	folder := t.TempDir()
	board := BoardFolder(folder)
	write := func(rel, s string) {
		p := filepath.Join(board, rel)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	read := func(rel string) string {
		b, _ := os.ReadFile(filepath.Join(board, rel))
		return string(b)
	}
	write("canvas.json", "one")
	write("pages/a/index.html", "a one")
	write("comments.json", "comments")
	if err := KeepRound(folder, 1); err != nil {
		t.Fatal(err)
	}
	write("canvas.json", "two")
	write("pages/a/index.html", "a two")
	write("pages/b/index.html", "b two")
	if err := KeepRound(folder, 2); err != nil {
		t.Fatal(err)
	}
	if err := ShowRound(folder, 1); err != nil {
		t.Fatal(err)
	}
	if read("canvas.json") != "one" || read("pages/a/index.html") != "a one" || read("pages/b/index.html") != "" {
		t.Errorf("round 1 back: %q %q %q", read("canvas.json"), read("pages/a/index.html"), read("pages/b/index.html"))
	}
	if read("comments.json") != "comments" {
		t.Error("the server's comments were touched")
	}
	if err := ShowRound(folder, 2); err != nil || read("pages/b/index.html") != "b two" {
		t.Errorf("round 2 again: %v %q", err, read("pages/b/index.html"))
	}
	if err := ShowRound(folder, 3); err == nil {
		t.Error("a round never kept was shown")
	}
}

// A round's boards are those its kept board has that the round before's had not: by the questions their groups ask,
// the group's recommendation marked, the question highest on the board first, boards in no group last; a round that
// only changed what was drawn drew none, nor does one whose board was not kept.
func TestRoundBoards(t *testing.T) {
	folder := t.TempDir()
	keep := func(n int, canvas string) {
		dir := roundFolder(folder, n)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "canvas.json"), []byte(canvas), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	first := `"a":{"title":"A · 纸本杂志","x":0,"y":0},"b":{"title":"B · 清爽产品","x":1360,"y":0},"c":{"title":"C · 暗色大字","x":2720,"y":0}`
	keep(1, `{"boards":{`+first+`},"groups":{"r1":{"title":"落地页走哪种气质？","boards":["b","a","c"],"recommend":"a"}}}`)
	keep(2, `{"boards":{`+first+`,"f":{"title":"","x":0,"y":6000},"d":{"title":"A1","x":0,"y":3000},"e":{"title":"A2","x":1360,"y":3000}},`+
		`"groups":{"r1":{"title":"落地页走哪种气质？","boards":["a","b","c"],"recommend":"a"},`+
		`"r2":{"title":"选哪一版？","boards":["e","d"],"recommend":"d"}}}`)
	keep(3, `{"boards":{`+first+`},"groups":{}}`)
	keep(5, `{"boards":`)
	keep(6, `{"boards":{`+first+`}}`)
	got := func(n int) string {
		var b strings.Builder
		for _, d := range RoundBoards(folder, n) {
			b.WriteString(d.Question + ":")
			for _, x := range d.Boards {
				b.WriteString(" " + x.Title)
				if x.Recommended {
					b.WriteString("*")
				}
			}
			b.WriteString(";")
		}
		return b.String()
	}
	for n, want := range map[int]string{
		1: "落地页走哪种气质？: B · 清爽产品 A · 纸本杂志* C · 暗色大字;",
		2: "选哪一版？: A2 A1*;: f;",
		3: "",
		4: "", // not kept
		5: "", // not read
		6: "", // the round before not read
	} {
		if g := got(n); g != want {
			t.Errorf("round %d drew %q, not %q", n, g, want)
		}
	}
}
