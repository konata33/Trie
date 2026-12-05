package app

import (
	"image"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"trie/internal/directions"
	"trie/internal/explore"
)

func TestDirectionChoiceReadFailurePreventsSubmit(t *testing.T) {
	a := &App{opt: Options{DataDir: t.TempDir()}}
	d, err := a.dirStore().New("Board", nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	base := t.TempDir()
	callLog := filepath.Join(base, "log")
	cli := filepath.Join(base, "adeck")
	script := "#!/bin/sh\n" +
		"printf '%s\\n' \"$2\" >> \"" + callLog + "\"\n" +
		"case \"$2\" in\n" +
		"choose|submit) echo '{\"outcome\":\"success\"}' ;;\n" +
		"list) exit 1 ;;\n" +
		"esac\n"
	if err := os.WriteFile(cli, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	posted := make(chan func(), 16)
	a.opt.Post = func(f func()) { posted <- f }
	a.dirs.tools = directions.Tools{Artideck: cli, Path: "/usr/bin:/bin"}
	a.chooseBoard(d.ID, "g1", "B")
	a.handOver(d.ID, "r1")
	get := func() {
		select {
		case fn := <-posted:
			fn()
		case <-time.After(3 * time.Second):
			t.Fatal("no callback")
		}
	}
	get()
	if a.dirPage(d.ID).submitting {
		get()
	}
	raw, _ := os.ReadFile(callLog)
	if strings.Contains(string(raw), "submit") {
		t.Fatalf("submitted without ever verifying the choice. CLI calls: %q", raw)
	}
}

func TestDirectionQueuedUndoAfterPredecessorStarts(t *testing.T) {
	q := []dirJob{{id: "A"}, {id: "B"}, {id: "C"}}
	jobs := takeJobs(&q, "B")
	q = q[1:]
	putJobs(&q, jobs)
	if !slices.EqualFunc(q, []string{"B", "C"}, func(j dirJob, id string) bool { return j.id == id }) {
		t.Fatalf("restored queue is %+v, want B then C", q)
	}
}

func choiceTestApp(t *testing.T, script string) (*App, *directions.Direction, chan func()) {
	t.Helper()
	a := &App{opt: Options{DataDir: t.TempDir()}}
	d, err := a.dirStore().New("Board", nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(a.opt.DataDir, "adeck")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+script), 0755); err != nil {
		t.Fatal(err)
	}
	posted := make(chan func(), 16)
	a.opt.Post = func(f func()) { posted <- f }
	a.dirs.tools = directions.Tools{Artideck: path, Path: "/usr/bin:/bin"}
	t.Cleanup(func() {
		p := a.dirPage(d.ID)
		if p.choosing != nil {
			<-p.choosing
		}
		if p.keeping != nil {
			<-p.keeping
		}
	})
	return a, d, posted
}

func receiveChoiceResult(t *testing.T, posted chan func()) {
	t.Helper()
	select {
	case fn := <-posted:
		fn()
	case <-time.After(3 * time.Second):
		t.Fatal("no callback")
	}
}

func TestDirectionRapidPicksStayInOrder(t *testing.T) {
	a, d, posted := choiceTestApp(t, `
case "$2" in
choose)
    if [ "$6" = B ]; then
        touch started
        until [ -f release ]; do sleep .02; done
    fi
    printf '%s' "$6" > choice
    echo '{"outcome":"success"}' ;;
list)
    b=$(cat choice)
    printf '{"command":"comment.list","outcome":"success","data":{"sections":{"groups":{"items":[{"id":"g1","kind":"choose","round":"r1","choice":"%s"}]},"rounds":{"items":[{"id":"r1","state":"open"}]}}}}\n' "$b" ;;
esac
`)
	a.chooseBoard(d.ID, "g1", "B")
	folder := a.dirStore().Folder(d.ID)
	release := filepath.Join(folder, "release")
	defer os.WriteFile(release, nil, 0644)
	for deadline := time.Now().Add(time.Second); ; {
		if _, err := os.Stat(filepath.Join(folder, "started")); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("first choice did not start")
		}
		time.Sleep(10 * time.Millisecond)
	}
	a.chooseBoard(d.ID, "g1", "C")
	if pending := a.dirPage(d.ID).picking["g1"]; pending != "C" {
		t.Fatalf("pending choice is %s, want C", pending)
	}
	if err := os.WriteFile(release, nil, 0644); err != nil {
		t.Fatal(err)
	}
	receiveChoiceResult(t, posted)
	receiveChoiceResult(t, posted)
	if got := a.boardChoices(d.ID).Groups["g1"].Board; got != "C" {
		t.Fatalf("after clicking B then C, board and card settled on %s", got)
	}
}

func TestDirectionPendingHandoffSurvivesChoiceConfirmation(t *testing.T) {
	a, d, posted := choiceTestApp(t, `
case "$2" in
choose|submit) echo "$2" >> actions; echo '{"outcome":"success"}' ;;
list)
    echo '{"command":"comment.list","outcome":"success","data":{"sections":{"groups":{"items":[{"id":"g1","kind":"choose","round":"r1","choice":"A"}]},"rounds":{"items":[{"id":"r1","state":"open"}]}}}}' ;;
esac
`)
	a.chooseBoard(d.ID, "g1", "A")
	a.handOver(d.ID, "r1")
	receiveChoiceResult(t, posted)
	if a.dirPage(d.ID).submitting {
		receiveChoiceResult(t, posted)
	}
	raw, _ := os.ReadFile(filepath.Join(a.dirStore().Folder(d.ID), "actions"))
	if !strings.Contains(string(raw), "submit") {
		t.Fatalf("successful choice canceled pending handoff. Mutations: %q", raw)
	}
}

func TestDirectionDeleteKeyRequiresIndexFocus(t *testing.T) {
	noClaude(t)
	a, _ := newTestApp(t)
	d := drawnDirection(t, a, "Review Board", time.Now(), 1)
	a.reloadDirs()
	tt := ui.NewTester(a.View, 1280, 850)
	settle(tt)
	tt.Key(ui.Cmd, ui.Key4)
	settle(tt)
	// Focus the tab without visiting a direction row.
	if !tt.Focused("方向") {
		for range 6 {
			tt.Key(0, ui.KeyTab)
			tt.Frame()
			if tt.Focused("方向") || tt.Focused("Directions") {
				break
			}
		}
	}
	if !tt.Focused("方向") && !tt.Focused("Directions") {
		t.Fatal("could not focus side tab")
	}
	tt.Key(0, ui.KeyBackspace)
	tt.Frame()
	if a.direction(d.ID) == nil {
		t.Fatal("Backspace deleted the previewed direction while focus was on the sidebar tab")
	}
}
func TestDirectionRecommendationDoesNotConfirmChoice(t *testing.T) {
	a, d, posted := choiceTestApp(t, `
case "$2" in
choose) echo '{"outcome":"success"}' ;;
list)
    echo '{"command":"comment.list","outcome":"success","data":{"sections":{"groups":{"items":[{"id":"g1","kind":"choose","round":"r1","choice":"A","byRecommendation":true}]},"rounds":{"items":[{"id":"r1","state":"open"}]}}}}' ;;
esac
`)
	a.chooseBoard(d.ID, "g1", "A")
	receiveChoiceResult(t, posted)
	if len(a.toast.queue) == 0 && a.boardChoices(d.ID).Groups["g1"].Recommended {
		t.Fatal("no refusal surfaced though A is still only a recommendation")
	}
}

func TestDirectionSubmitHandsOffAfterLeavingPage(t *testing.T) {
	a, d, posted := choiceTestApp(t, `
case "$2" in
submit)
    mkdir -p .artideck/artifacts/artboard/direction
    touch .artideck/artifacts/artboard/direction/comments.json
    echo '{"outcome":"success"}' ;;
list)
    echo '{"command":"comment.list","outcome":"success","data":{"sections":{"groups":{"items":[{"id":"g1","kind":"choose","round":"r1","choice":"A"}]},"rounds":{"items":[{"id":"r1","state":"submitted","submitted":"2026-12-04T06:04:22Z"}]}}}}' ;;
esac
`)
	a.dirs.checked = true
	a.dirs.tools.Claude = "/bin/true"
	a.dirs.run = &dirRun{job: dirJob{id: "other"}}
	p := a.dirPage(d.ID)
	p.looking = true // an in-flight read begun before submit
	a.page = page{kind: "direction", id: d.ID}
	a.handOver(d.ID, "r1")
	a.page = page{kind: "directions"}
	receiveChoiceResult(t, posted)
	p.looking = false
	a.heardBoard(d.ID, time.Time{}, "", nil) // the older read saw no submitted round
	receiveChoiceResult(t, posted)
	if len(a.dirs.queue) == 0 {
		t.Fatal("Artideck marked the round submitted but the AI queue is empty")
	}
}

func TestExploreGroundKeepsOnlyPreviousSize(t *testing.T) {
	a, _, _ := fixApp(t, []explore.Entry{{ID: "writer", Kind: "blog", Name: "Writer",
		Posts: []explore.Post{{Title: "Post", URL: "https://writer.example/post"}}}}, page{kind: "explore"})
	e := &a.ex.entries[0]
	var p *exPic
	for i := range 10 {
		a.ground(e, groundCover, 400+16*float32(i), 200)
		p = a.ex.pics[a.ex.grounds["ground:0:"+shotKey(e)]]
		if p == nil {
			t.Fatal("new cache entry missing")
		}
		// Stand in for a bake that completed before the next resize frame.
		p.bmp = ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 1, 1)))
		p.done = true
	}
	n := 0
	for ; p != nil; p = p.was {
		if p.bmp != nil {
			n++
		}
	}
	if n > 2 {
		t.Fatalf("kept %d bitmaps after 10 size changes", n)
	}
}
