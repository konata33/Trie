package directions

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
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
	keep(7, `{"boards":{`+first+`},"groups":{"r1":{"title":"选哪个？","boards":["a","b"],"choose":true},"r9":{"title":"状态","boards":["c"]}}}`)
	for _, d := range RoundBoards(folder, 7) {
		if want := d.Question == "选哪个？"; d.Group != map[bool]string{true: "r1", false: "r9"}[want] || d.Choose != want {
			t.Errorf("%q: group %q, choose %v", d.Question, d.Group, d.Choose)
		}
	}
}

// The reader's choices are read off comment list's choice groups and rounds: a group's board, chosen or standing in as
// recommended, and its round; a round open, or submitted when.
func TestChoicesOf(t *testing.T) {
	out := `npm warn
{"schema":"ryugi.cli/v1","command":"comment.list","outcome":"success","data":{"sections":{"groups":{"items":[` +
		`{"id":"r1","kind":"choose","round":"one","choice":"b","byRecommendation":false},` +
		`{"id":"r2","kind":"choose","round":"two","recommend":"x","choice":"x","byRecommendation":true},` +
		`{"id":"r3","kind":"choose","round":"two","choice":null},{"id":"v","kind":"verify","round":"two"}]},` +
		`"rounds":{"items":[{"id":"one","state":"closed","submitted":"2026-12-04T06:04:22.168Z"},{"id":"two","state":"open"}]}}}}`
	ch, ok := choicesOf([]byte(out))
	at, _ := time.Parse(time.RFC3339, "2026-12-04T06:04:22.168Z")
	want := Choices{Groups: map[string]Choice{"r1": {Round: "one", Board: "b"}, "r2": {Round: "two", Board: "x", Recommended: true},
		"r3": {Round: "two"}}, Rounds: map[string]BoardRound{"one": {Submitted: at}, "two": {Open: true}}}
	if !ok || !reflect.DeepEqual(ch, want) {
		t.Errorf("read %+v, %v", ch, ok)
	}
	if _, ok := choicesOf([]byte(`{"command":"comment.list","outcome":"error","error":{"message":"no server"}}`)); ok {
		t.Error("choices from a list that failed")
	}
}

// Kept choices take what Artideck tells now, but a group submitted keeps the choice it was handed over with, as long as
// that submission stands; what is gone from the board stays, closed.
func TestChoicesMerge(t *testing.T) {
	at := time.Date(2026, 12, 4, 6, 4, 22, 0, time.UTC)
	kept := Choices{Groups: map[string]Choice{"r1": {Round: "one", Board: "a"}, "r2": {Round: "two", Board: "x"}, "old": {Round: "zero", Board: "q"}},
		Rounds: map[string]BoardRound{"one": {Submitted: at}, "two": {Open: true}, "zero": {Open: true}}}
	read := Choices{Groups: map[string]Choice{"r1": {Round: "one", Board: "b"}, "r2": {Round: "two", Board: "y"}},
		Rounds: map[string]BoardRound{"one": {Submitted: at}, "two": {Open: true}}}
	got := kept.Merge(read)
	if got.Groups["r1"].Board != "a" || got.Groups["r2"].Board != "y" || got.Groups["old"].Board != "q" {
		t.Errorf("merged groups %+v", got.Groups)
	}
	if got.Rounds["zero"].Open || !got.Rounds["two"].Open {
		t.Errorf("merged rounds %+v", got.Rounds)
	}
	// Withdrawn, then submitted again: the choice it was submitted with this time.
	read.Rounds["one"] = BoardRound{Submitted: at.Add(time.Minute)}
	if g := kept.Merge(read).Groups["r1"].Board; g != "b" {
		t.Errorf("submitted again with b, kept %q", g)
	}
	if g := (Choices{}).Merge(read); g.Groups["r1"].Board != "b" || len(g.Rounds) != 2 {
		t.Errorf("nothing kept: %+v", g)
	}
	folder := t.TempDir()
	if err := KeepChoices(folder, got); err != nil {
		t.Fatal(err)
	}
	if back := KeptChoices(folder); !reflect.DeepEqual(back, got) {
		t.Errorf("kept %+v, read back %+v", got, back)
	}
	if none := KeptChoices(t.TempDir()); none.Groups != nil {
		t.Errorf("kept nothing, read %+v", none)
	}
}

// Choosing and submitting are Artideck's own commands on the direction's board, and what they say went wrong is
// told.
func TestChooseSubmit(t *testing.T) {
	dir := t.TempDir()
	log := filepath.Join(dir, "log")
	adeck := filepath.Join(dir, "adeck")
	body := `#!/bin/sh
echo "$*" >> "` + log + `"
case "$2" in
choose) echo '{"command":"comment.choose","outcome":"success","data":{"status":"recorded"}}' ;;
*) echo '{"command":"comment.submit","outcome":"error","error":{"message":"round one is closed"}}'; exit 1 ;;
esac
`
	if err := os.WriteFile(adeck, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	tools := Tools{Artideck: adeck, Path: "/usr/bin:/bin"}
	folder := t.TempDir()
	if err := Choose(t.Context(), tools, folder, "r1", "b"); err != nil {
		t.Errorf("choose: %v", err)
	}
	if err := Submit(t.Context(), tools, folder, "one"); err == nil || !strings.Contains(err.Error(), "round one is closed") {
		t.Errorf("submit to a closed round: %v", err)
	}
	got, _ := os.ReadFile(log)
	want := "comment choose --group r1 --board b --artifact " + Board + " --format json --project-dir " + folder + "\n" +
		"comment submit --round one --artifact " + Board + " --format json --project-dir " + folder + "\n"
	if string(got) != want {
		t.Errorf("ran\n%s\nnot\n%s", got, want)
	}
}

// A board's picture is named by its id, and only an id that names a file in the folder has one.
func TestThumb(t *testing.T) {
	if got := Thumb("/d", "dir-a"); got != filepath.Join("/d", "thumbs", "dir-a.png") {
		t.Errorf("thumb %q", got)
	}
	for _, id := range []string{"", "../x", "a/b", ".hidden", `a\b`} {
		if got := Thumb("/d", id); got != "" {
			t.Errorf("board %q has a picture at %q", id, got)
		}
	}
}

func TestBoardInChoiceGroup(t *testing.T) {
	folder := t.TempDir()
	dir := BoardFolder(folder)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	canvas := `{"boards":{"A":{},"B":{},"C":{}},"groups":{
		"first":{"choose":true,"boards":["A","B"]},
		"second":{"choose":true,"boards":["B","C"]},
		"label":{"boards":["A"]}}}`
	if err := os.WriteFile(filepath.Join(dir, "canvas.json"), []byte(canvas), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		group, board string
		want         bool
	}{{"first", "A", true}, {"second", "C", true}, {"first", "B", false}, {"first", "C", false}, {"label", "A", false}} {
		if got := BoardInChoiceGroup(folder, tc.group, tc.board); got != tc.want {
			t.Errorf("group %q, board %q: got %v, want %v", tc.group, tc.board, got, tc.want)
		}
	}
}
