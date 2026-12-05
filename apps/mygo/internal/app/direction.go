package app

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"log"
	"maps"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"
	xdraw "golang.org/x/image/draw"

	"trie/internal/directions"
	"trie/internal/explore"
	"trie/internal/locales"
	"trie/internal/motion"
	"trie/internal/theme"
	"trie/internal/triemcp"
	"trie/internal/web"
)

// 方向 (PAGES.md 方向): the reader's directions, drawn by their own Claude Code or Codex on an Artideck board that shows
// in the content area (HANDOFF.md 在 Trie 里新建方向). This file keeps the app's side of them: the directions, the round
// under way and those waiting, the reader's tools and the board's web view. direction_view.go draws them.

// dirs is the app's side of the reader's directions.
type dirs struct {
	store   *directions.Store
	list    []*directions.Direction // the last changed first: read as they are first wanted, and after each change
	read    bool
	pages   map[string]*dirPage // a direction's page, by id
	form    *dirForm            // 新建方向's dialog, nil while it is not open
	backTo  string              // the article whose 方向 menu button the focus goes back to (dirForm.menuOf)
	fold    dirFold             // the sheet beside the board
	openFor string              // the direction 新建方向 just started, whose sheet stays open whatever the fold
	covers  map[string]*dirCover
	whole   dirWhole
	recipes map[string]dirRecipe // a finalized direction's colours and typefaces, as its description last read
	scroll  ui.ScrollState       // the 方向 tab's index, kept while the window is open, as a direction is opened and left
	peek    string               // the direction the board beside the index shows (peekDirection)
	index   indexShown           // the index as the 方向 tab last showed it, which the tab keeps as it is left
	focus   string               // a row of the index to take the focus in the next build, reached from the keys
	pointer [2]float32           // where the pointer last was over the index, to tell it moving from the index scrolling under it
	wordsH  float32              // how tall the words under the shown board were, with the room above them (previewWords)
	paneW   float32              // how wide the shown board's pane is, for its words' size (titleSize)

	gone *directions.Direction // the direction deleted on its own page, which goes as it showed (deleteDirection)

	boards   map[dirRound][]directions.Drawn // what each kept round drew anew, as read (roundBoards)
	thumbs   map[string]*dirThumb            // the pictures of the boards they drew, by file (boardThumb)
	foldLook boardFoldLook                   // the latest live board frame, given to the page as it leaves

	laid     uint64     // the crossing sending 新建方向 started, on which the direction's sheet is laid down (directionSheet)
	loaded   string     // the board link the web view's page has loaded (boardLoaded)
	watching boardShown // the board being watched as it draws in view, on the page a crossing came to (watchDrawn)
	shown    boardShown // the board the web view last showed under its stand-in, since shownAt (standsIn)
	shownAt  time.Time
	drawn    boardShown // the board the web view drew in view there, its stand-in gone (boardStage)
	loads    uint64     // the board pages the web view has started to load, each load's gen (boardShown)

	tools      directions.Tools
	checked    bool // the tools were looked for, since the window opened or since the reader tried again
	known      bool // they were looked for, or are as last found (prefs.Tools): the AI switch shows by them (bothAgents)
	looked     bool // they were looked for once since the window opened
	looking    bool // they are being looked for in the background (lookForTools)
	installing bool // Artideck, or the Node.js it runs on, is being set up
	progress   int  // how much of Node.js has come, in percent, while it does; -1 while it starts, 0 for none

	run      *dirRun        // the round under way, nil for none
	queue    []dirJob       // the rounds waiting for it, the first first
	waiting  []dirJob       // the rounds held until the reader's tools are ready, the first first (hold)
	quitting atomic.Bool    // Trie quits: no round starts (StopDirections)
	keeping  bool           // the last round's version is being kept: no round starts, nor is another shown, meanwhile
	kept     sync.WaitGroup // the versions being kept, which quitting waits for

	menu  bool          // the reader's 方向 menu is open
	web   *mygo.WebView // the boards' web view: one for the window, showing the board of the direction open
	webOf string        // the board link it last loaded, as its canvas (boardEmbed)
	// still is the board as it showed, held over it while its cover is taken (captureCover), its page loads again
	// (reloadBoard, reloaded), or another version is put on it (swapBoard, reloaded and swapped); stillOf the board's
	// link; fade how it comes over the board and goes (layStill). swaps are the versions waiting to be put on the board
	// while it is taken for that and comes over it, nil while they are not.
	still    *ui.Bitmap
	stillOf  string
	reloaded bool
	swapped  bool
	fade     stillFade
	swaps    []func() bool
	said     string // what its 提交 bar was last told to say (sayOnBoard); "" as the page loads
	lit      string // the board it was last told to light (lightBoard)
	drawTold int8   // whether it was last told a round is drawn (drawingOnBoard): 1, 0, or -1 as the page loads
	// cut is how much of its page it was last told lies past its card's left edge (fitBoard), -1 as the page loads; told
	// counts what it was told, for the page to take the last, and heard is the telling it has laid out at. hide is when
	// it began to fade as the sheet beside it set off, zero while it shows (boardShows).
	cut         float32
	told, heard uint64
	hide        time.Time
	// held is the board's canvas as it showed when the sheet set off (its still taken ahead, takeStill), its tools
	// masked, of the board at heldOf, taken at the cut heldCut: held over its card, going with its left edge, until the
	// page has laid out at the new cut and the sheet rests; then it gives way, from letGo, over Freeze.Show.
	held    *ui.Bitmap
	heldOf  string
	heldCut float32
	letGo   time.Time
	turn    sheetTurn // the sheet beside it setting off to fold or open
	// pre is its still taken ahead (takeStill), taking while one is taken; touches counts what may have changed the board
	// since (the pointer on it, a round drawing), quiet from when it last did.
	pre     boardStill
	missed  boardStill // the board as a still of it could not be taken, not tried again until it changes
	taking  uint64     // the touches the still being taken was taken at, plus one; 0 while none is
	touches uint64
	quiet   time.Time
	onFold  bool      // the pointer is on the way to fold or open the sheet
	sentAt  time.Time // words last sent from a direction's composer (keys)
	svc     ui.Services
}

// dirPage is the state of a direction's page.
type dirPage struct {
	draft    string            // what the reader is writing
	enter    bool              // Enter was pressed in the field: the next build sends
	unsent   []string          // the references added or changed since the last round, told with the next words
	link     string            // the board's local link, once Artideck's server runs for it
	starting bool              // the board is being started
	status   string            // the status line; "" for none
	steps    []directions.Step // what the round under way has done, the step it is on last (doing)
	// ended is the round just drawn, shown where it was drawn until its version is kept and the direction notes it
	// (keepRound); nil for none.
	ended *directions.Note
	// sent is the words the reader last sent from the composer, which fly into the conversation (readerWords).
	sent sentWords
	// field and box are the composer's field and box as last laid out, in the window; fieldIn the field's padding, top,
	// right, bottom and left.
	field, box ui.Rect
	fieldIn    [4]float32
	// pending is the round shown under way in the last build, 0 for none; done is the round last seen to end on the page,
	// at doneAt, whose reply comes in a step at a time (roundTurn).
	pending, done int
	doneAt        time.Time
	// caught is when the conversation has glided to its end after the round last drawn held it (followEnd).
	caught time.Time
	// noteH is how tall the note over the composer was as last laid out, with the room above it; noteGone when it left,
	// its room kept while it fades where it was, then given up (noteRoom).
	noteH    float32
	noteGone time.Time
	// open are the rounds whose steps the reader opened under their reply's first line.
	open map[int]bool
	// pointed is the board whose row in what a round drew is pointed at, as the sheet was last built; "" for none.
	pointed  string
	quiet    bool      // the round under way has said nothing for a while
	fail     dirFail   // what went wrong; zero for nothing
	held     *dirJob   // a round its board did not start for, which trying again sends
	seen     time.Time // the board's change last looked at for the AI
	nextLook time.Time
	looking  bool
	// board is what the reader chose on the board, as Artideck last told it, kept in the direction's folder for when it
	// cannot be asked (boardChoices); boardRead that the kept ones were read; boardAt when what it shows was asked for;
	// boardSeen the board's change it was read at (lookAtBoard); keeping the last of them being kept in its folder, which
	// the next waits for. picking are the choices being made from the replies, a group's board until Artideck has it
	// (chooseBoard), picks how many were made in each group, choosing the last on its way to Artideck, which the next
	// waits for; handing the board's round being submitted from them (handOver), submitting while it goes to Artideck,
	// until what Artideck tells from handedAt on shows it. rowFocus is the row of a reply's card, group/board, to take the
	// focus in the next build, reached from the keys.
	board      directions.Choices
	boardRead  bool
	boardAt    time.Time
	boardSeen  time.Time
	keeping    chan struct{}
	picking    map[string]string
	picks      map[string]int
	choosing   chan struct{}
	handing    string
	submitting bool
	handedAt   time.Time
	rowFocus   string
	final      bool      // the finalize panel is open
	came       uint64    // the crossing the page was last come to on (directionPage)
	renaming   bool      // the name in the top band is being changed
	name       string    // the name written in the finalize panel, or in the top band
	stood      time.Time // when its cover last stopped standing in for its board (standsIn); zero while it stands
	// written is that the board has its canvas (directions.BoardWritten): once seen, kept, as a round shown again
	// moves the canvas aside a moment as it puts the round's in its place; going back to before a first round (dropCut)
	// takes it away.
	written bool
	// agent is the AI the reader chose on the switch for the next round; "" for the one that drew it.
	agent directions.Agent
}

// doing has p's round under way say it is on step s, in a round after the first when revising: what it did before
// stays in its order, s moved to the end when it comes again; its status line says it (stepWords).
func (p *dirPage) doing(s directions.Step, revising bool) {
	p.status = stepWords(s, revising)
	p.steps = append(slices.DeleteFunc(p.steps, func(x directions.Step) bool { return x == s }), s)
}

// stepWords is step s as a direction's status and its steps say it, in a round after the first when revising: with
// what it acts on when that is known, a reference by its name, a direction on the board by its title.
func stepWords(s directions.Step, revising bool) string {
	switch s.Do {
	case directions.Reading:
		if s.What != "" {
			return locales.DirectionReadingRef(s.What)
		}
		return locales.DirectionReading()
	case directions.Drawing:
		switch {
		case revising && s.What != "":
			return locales.DirectionRevisingBoard(s.What)
		case revising:
			return locales.DirectionRevising()
		case s.What != "":
			return locales.DirectionDrawingBoard(s.What)
		}
		return locales.DirectionDrawing()
	case directions.Writing:
		return locales.DirectionWriting()
	case directions.Checking:
		return locales.DirectionChecking()
	}
	return locales.DirectionThinking()
}

// sentWords are words sent from a direction's composer: what, when (the frame they were sent in, in which they show
// where they were written), and which sending of the page it was, which their flight is matched by.
type sentWords struct {
	words string
	at    time.Time
	n     uint64
	// from is where they were written, the composer's words in the window, a line as the field laid them out; to where
	// they land, their words in the bubble as last laid out, zero until known; set when they set off, the first frame
	// where they land is known. round is the round they ask for, by which their bubble is known.
	from, to ui.Rect
	round    int
	set      time.Time
	// left is that they have left the composer's box; landed that they are in their bubble.
	left, landed bool
}

// flying tells whether words sent are on their way, from the frame they were sent in until they land.
func (s sentWords) flying() bool { return s.words != "" && !s.landed }

// landedAt is when words sent landed in their bubble: DialogIn after they set off, or as they set off under less
// motion, where they do not fly.
func (s sentWords) landedAt(still bool) time.Time {
	if still {
		return s.set
	}
	return s.set.Add(motion.CarryFor)
}

// refByKey is the name of the reference an AI read in direction id by key, the id Trie mcp gave it (fav-…, page-…):
// one of the direction's references, else any in the library; "" for none.
func (a *App) refByKey(id, key string) string {
	_, hash, ok := strings.Cut(strings.ToLower(strings.TrimSpace(key)), "-")
	if !ok || hash == "" {
		return ""
	}
	is := func(art string) bool { return strings.HasSuffix(triemcp.Item{ID: art}.Key(), "-"+hash) }
	if d := a.direction(id); d != nil {
		for _, r := range d.Refs {
			if is(r.ID) {
				return a.refName(r.ID)
			}
		}
	}
	for i := range a.lib.Articles {
		if is(a.lib.Articles[i].ID) {
			return a.refName(a.lib.Articles[i].ID)
		}
	}
	return ""
}

// dirRound is a round of a direction: its id, and the round's number.
type dirRound struct {
	id string
	n  int
}

// roundBoards is what round n of direction id drew anew (directions.RoundBoards), read the first time it is wanted: a
// kept round does not change unless it is kept again (keepRound).
func (a *App) roundBoards(id string, n int) []directions.Drawn {
	k := dirRound{id, n}
	if b, ok := a.dirs.boards[k]; ok {
		return b
	}
	if a.dirs.boards == nil {
		a.dirs.boards = map[dirRound][]directions.Drawn{}
	}
	b := directions.RoundBoards(a.dirStore().Folder(id), n)
	a.dirs.boards[k] = b
	return b
}

// dirThumb is the picture of a board a round drew, as read (boardThumb): nil bitmap until it is, and for none; was the
// one read before, which it comes in over from the frame it first shows in (came). at is its file's time as read,
// checked when the file was last looked at.
type dirThumb struct {
	bmp, was    *ui.Bitmap
	came        time.Time
	at, checked time.Time
	reading     bool
}

// boardThumb is the picture of board on direction id's board, taken with its cover (boardThumbs): read in the
// background the first time it is wanted, and again once its file changes, which is looked at once a second at most;
// nil for a board whose id names no file.
func (a *App) boardThumb(c *ui.Context, id, board string) *dirThumb {
	path := directions.Thumb(a.dirStore().Folder(id), board)
	if path == "" {
		return nil
	}
	if a.dirs.thumbs == nil {
		a.dirs.thumbs = map[string]*dirThumb{}
	}
	th := a.dirs.thumbs[path]
	if th == nil {
		th = &dirThumb{}
		a.dirs.thumbs[path] = th
	}
	if now := c.Now(); !th.reading && now.Sub(th.checked) >= time.Second {
		th.checked = now
		if fi, err := os.Stat(path); err == nil && !fi.ModTime().Equal(th.at) {
			th.reading = true
			at := fi.ModTime()
			go func() {
				data, err := os.ReadFile(path)
				var bmp *ui.Bitmap
				if err == nil {
					bmp, _ = ui.DecodeBitmap(data)
				}
				a.post(func() {
					th.reading, th.at = false, at
					if bmp != nil {
						th.was, th.bmp, th.came = th.bmp, bmp, time.Time{}
					}
				})
			}()
		}
	}
	return th
}

// dirForm is 新建方向's dialog (PAGES.md 方向 新建): the new direction's references and the reader's first words.
type dirForm struct {
	refs   []directions.Ref
	words  string
	sent   func()         // run once it is sent, as clearing what was chosen in 收藏
	enter  bool           // Enter was pressed in the field: the next build sends
	scroll ui.ScrollState // its references, scrolling in the paper past its height
	// menuOf is the article whose 方向 menu opened it: put away unsent, the focus goes back to that button, the menu
	// item that had it gone. focus is what takes the focus in the next build: a reference's way out (its id), or the
	// field ("field").
	menuOf, focus string
	// agent is the AI the reader chose on the card's switch; "" for the one last chosen (formAgent).
	agent directions.Agent
}

// dirFold is whether the sheet beside a direction's board is folded to its spine, once the reader folded or unfolded
// it (set); until then it folds when the board would be too narrow beside it (sheetFolded).
type dirFold struct{ set, on bool }

// dirFail is what went wrong on a direction's page: a title, what to do, and the buttons that do it.
type dirFail struct {
	title, body string
	action      string // a button of its own, "" for none
	act         func()
	retry       func() // 重试, nil for none
}

type dirJobKind int

const (
	askJob      dirJobKind = iota // the reader's words, and the references added since
	feedbackJob                   // the board has new comments or choices
	finalizeJob                   // the direction's description
)

// dirJob is a round to run: its direction, what the AI is told and why, and the reader's own words that asked for it
// ("" for the board's comments).
type dirJob struct {
	id, message string
	kind        dirJobKind
	words       string
	mark        string           // for the board's comments, what of them it tells, kept as told once the round has them
	agent       directions.Agent // the AI it goes to, as sent (enqueue); the one on this Mac once it starts (startJob)
	// model and effort are what it draws with, once it starts (startJob): chosen for the direction until then, as the
	// reader may change them while it waits.
	model, effort string
}

// dirRun is the round under way: nil round while the tools are looked for and the board starts.
type dirRun struct {
	job   dirJob
	round *directions.Round
	ev    directions.Event
	stop  bool // stopped before its round began
	began time.Time
	// What its goroutine shares with stopping it and with Trie quitting, under mu: halted, it starts no round; started,
	// the round it started.
	mu      sync.Mutex
	halted  bool
	started *directions.Round
}

// halt has r start no round from now on and stops the one it started, which it gives; nil when it started none.
func (r *dirRun) halt() *directions.Round {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.halted = true
	if r.started != nil {
		r.started.Stop()
	}
	return r.started
}

// dirCover is a direction's cover, as read: nil bitmap for none.
type dirCover struct {
	bmp     *ui.Bitmap
	place   *coverPlace // where it was cut from its board's page; nil when that is not known
	reading bool
	at      time.Time // the cover's file time it was read at
}

// dirWhole is a direction's board's page as it showed whole when its cover was cut from it (boardWhole): for one
// direction at a time, its page's stand-in.
type dirWhole struct {
	id      string
	bmp     *ui.Bitmap
	reading bool
	at      time.Time
}

// coverPlace is where a direction's cover was cut from its board's page (coverFrame), in points from its card's left
// edge, past what of the page lay beyond it (boardCut), with the card's size and the room the board stood in then
// (boardInset): on a card of that size and room, the board shows what the cover shows there again, and its cover stands
// in for it there (boardStandIn).
type coverPlace struct {
	Page  [2]float32 `json:"page"`
	Inset [4]float32 `json:"inset"`
	Frame [4]float32 `json:"frame"`
}

// at is where the cover shows on a board's page of size room standing in, when the page is as it was cut from.
func (pl *coverPlace) at(room ui.Rect, in boardInset) (ui.Rect, bool) {
	near := func(x, y float32) bool { return x-y < 0.5 && y-x < 0.5 }
	if pl == nil || pl.Frame[2] <= 0 || !near(pl.Page[0], room.W) || !near(pl.Page[1], room.H) ||
		!near(pl.Inset[0], in.left) || !near(pl.Inset[1], in.top) || !near(pl.Inset[2], in.right) || !near(pl.Inset[3], in.bottom) {
		return ui.Rect{}, false
	}
	return ui.Rect{X: pl.Frame[0], Y: pl.Frame[1], W: pl.Frame[2], H: pl.Frame[3]}, true
}

// Where Claude Code and Codex are installed from: their makers' own pages.
const (
	getClaude = "https://code.claude.com/docs/en/setup"
	getCodex  = "https://developers.openai.com/codex/cli"
)

func (a *App) dirStore() *directions.Store {
	if a.dirs.store == nil {
		a.dirs.store = directions.Open(a.opt.DataDir)
		a.dirs.pages, a.dirs.covers = map[string]*dirPage{}, map[string]*dirCover{}
		// What the bin holds was deleted as Trie last ran, its notice gone with it (deleteDirection).
		// ponytail: emptied on the window's thread, as the directions are first wanted: no more than was deleted within a
		// notice's time of quitting; in the background should that grow.
		a.dirs.store.PurgeAll()
	}
	return a.dirs.store
}

// dirList is the reader's directions, the last changed first.
func (a *App) dirList() []*directions.Direction {
	if !a.dirs.read {
		a.reloadDirs()
	}
	return a.dirs.list
}

func (a *App) reloadDirs() {
	list, err := a.dirStore().List()
	if err != nil {
		a.fail(err.Error())
	}
	a.dirs.list, a.dirs.read = list, true
}

// direction is direction id as last read, nil for none.
func (a *App) direction(id string) *directions.Direction {
	for _, d := range a.dirList() {
		if d.ID == id {
			return d
		}
	}
	return nil
}

func (a *App) dirPage(id string) *dirPage {
	a.dirStore()
	p := a.dirs.pages[id]
	if p == nil {
		p = &dirPage{}
		a.dirs.pages[id] = p
	}
	return p
}

// inProgress are the directions not standing as finalized (settled), the last changed first.
func (a *App) inProgress() []*directions.Direction {
	var out []*directions.Direction
	for _, d := range a.dirList() {
		if !settled(d) {
			out = append(out, d)
		}
	}
	return out
}

// settled tells whether direction d stands as last finalized: finalized, and no round drawn since.
func settled(d *directions.Direction) bool {
	n := len(d.Notes)
	return !d.Final.IsZero() && (n == 0 || !d.Notes[n-1].At.After(d.Final))
}

// finalized tells whether direction d stands as finalized, as the 方向 tab groups it: settled, its last round finished,
// and no round of it under way or waiting.
func (a *App) finalized(d *directions.Direction) bool {
	return settled(d) && d.Cut.IsZero() && !a.running(d.ID)
}

// dirGroups are the directions as the 方向 tab has them (PAGES.md 方向页): in progress, the round under way first, then
// those waiting their turn, then the last changed; and finalized, those settled and not being worked on, the last
// finalized first.
func (a *App) dirGroups() (going, done []*directions.Direction) {
	turn := func(id string) int {
		if r := a.dirs.run; r != nil && r.job.id == id {
			return 0
		}
		if i := slices.IndexFunc(a.dirs.queue, func(j dirJob) bool { return j.id == id }); i >= 0 {
			return 1 + i
		}
		return len(a.dirs.queue) + 1
	}
	for _, d := range a.dirList() {
		if a.finalized(d) {
			done = append(done, d)
		} else {
			going = append(going, d)
		}
	}
	slices.SortStableFunc(going, func(x, y *directions.Direction) int { return turn(x.ID) - turn(y.ID) })
	slices.SortStableFunc(done, func(x, y *directions.Direction) int { return y.Final.Compare(x.Final) })
	return going, done
}

// running tells whether a round of direction id is under way or waiting.
func (a *App) running(id string) bool {
	if r := a.dirs.run; r != nil && r.job.id == id {
		return true
	}
	return slices.ContainsFunc(a.dirs.queue, func(j dirJob) bool { return j.id == id })
}

// agentName is AI ag's name, as the interface writes it.
func agentName(ag directions.Agent) string {
	if ag == directions.Codex {
		return locales.DirectionCodex()
	}
	return locales.DirectionClaude()
}

// signInBody is how the reader signs AI ag in again, as a note says it.
func signInBody(ag directions.Agent) string {
	if ag == directions.Codex {
		return locales.DirectionCodexSignedOutBody()
	}
	return locales.DirectionSignedOutBody()
}

// otherAgent is the AI that is not ag.
func otherAgent(ag directions.Agent) directions.Agent {
	if ag == directions.Codex {
		return directions.Claude
	}
	return directions.Codex
}

// usable is ag, or the other AI when it alone is on this Mac, as the tools were last looked for: with one of them only,
// the reader does not choose (bothAgents), and it draws.
func (a *App) usable(ag directions.Agent) directions.Agent {
	if t := a.dirs.tools; a.dirs.known && !t.Has(ag) && t.Has(otherAgent(ag)) {
		return otherAgent(ag)
	}
	if ag != directions.Codex {
		return directions.Claude
	}
	return ag
}

// bothAgents tells whether both AIs are on this Mac, as the tools were last looked for: only then the reader chooses
// between them (agentMenu). Not yet looked for, neither is.
func (a *App) bothAgents() bool {
	t := a.dirs.tools
	return a.dirs.known && t.Has(directions.Claude) && t.Has(directions.Codex)
}

// anyAgent tells whether an AI is on this Mac, as the tools were last looked for: then the switch shows, the model and
// effort being the reader's to choose (agentSwitch). Not yet looked for, none is.
func (a *App) anyAgent() bool {
	t := a.dirs.tools
	return a.dirs.known && (t.Has(directions.Claude) || t.Has(directions.Codex))
}

// agentFor is the AI that draws direction id's next round: the one the reader chose on its switch, else the one that
// drew it, on this Mac (usable).
func (a *App) agentFor(id string) directions.Agent {
	ag := directions.Claude
	if d := a.direction(id); d != nil {
		ag = d.DrawnBy()
	}
	if p := a.dirPage(id); p.agent != "" {
		ag = p.agent
	}
	return a.usable(ag)
}

// formAgent is the AI 新建方向 sends to: the one chosen on its switch, else the one the reader last chose, on this Mac.
func (a *App) formAgent(f *dirForm) directions.Agent {
	return a.usable(cmp.Or(f.agent, a.prefs.Agent, directions.Claude))
}

// adopt has ag draw direction id from its next round, with the model and effort last chosen for it. Another AI than the
// one that drew it has its own session, a new one, told what the direction is so far as the round starts (startJob).
func (a *App) adopt(id string, ag directions.Agent) {
	d, err := a.dirStore().Get(id)
	if err != nil || d.DrawnBy() == ag {
		return
	}
	pk := a.lastPick(ag)
	d.Agent, d.Session, d.Model, d.Effort = ag, "", pk.model, pk.effort
	if err := a.dirStore().Save(d); err != nil {
		a.fail(err.Error())
		return
	}
	a.reloadDirs()
}

// runAgent is the AI drawing direction id's round under way, else the one its next round goes to.
func (a *App) runAgent(id string) directions.Agent {
	if r := a.dirs.run; r != nil && r.job.id == id && r.job.agent != "" {
		return r.job.agent
	}
	return a.agentFor(id)
}

// setTools keeps the reader's tools as just looked for.
func (a *App) setTools(t directions.Tools) {
	a.dirs.tools, a.dirs.checked, a.dirs.known, a.dirs.looked = t, true, true, true
	a.rememberTools(t)
}

// lookForTools looks for the reader's tools in the background, once, when they were not since the window opened. The
// AI switch shows by them; meanwhile by what they were last found to be (prefs.Tools), so that it shows from the first
// frame and changes only as they did. Never found before, whether it shows waits on them, so that it does not show and
// then go. They say nothing of what a round lacks until one is sent (checked, lacking).
func (a *App) lookForTools() {
	if s := a.prefs.Tools; s != nil && !a.dirs.known {
		a.dirs.tools, a.dirs.known = s.tools(), true
	}
	if a.dirs.looked || a.dirs.looking {
		return
	}
	a.dirs.looking = true
	go func() {
		t, _ := checkTools(context.Background())
		a.post(func() {
			a.dirs.looking, a.dirs.looked = false, true
			if !a.dirs.checked { // a round's own look since is the newer
				a.dirs.tools, a.dirs.known = t, true
				a.rememberTools(t)
			}
		})
	}()
}

// newDirection opens 新建方向 for a direction drawn from refs, grown out of the button at from; sent runs once it is
// sent.
func (a *App) newDirection(from ui.Rect, refs []directions.Ref, sent func()) {
	a.openForm(from, &dirForm{refs: refs, sent: sent})
}

// openForm opens f, grown out of the button at from; opened from the keys, it is simply there.
func (a *App) openForm(from ui.Rect, f *dirForm) {
	a.dirStore()
	a.dirs.form, a.dirs.menu, a.dirs.backTo = f, false, ""
	a.layers.opener, a.layers.in, a.layers.out = from, motion.CarryFor, motion.FollowFor
	if a.kbd {
		a.layers.opener = ui.Rect{}
	}
	a.growFrom("direction", motion.DialogGrow, 24, theme.ShadowDialog)
}

// startDirection makes a direction of what 新建方向 holds, sends its words and goes to it.
func (a *App) startDirection(c *ui.Context, f *dirForm) {
	words := strings.TrimSpace(f.words)
	if words == "" {
		return
	}
	d, err := a.dirStore().New(directionName(words), f.refs, time.Now())
	if err == nil {
		pk := a.formPick(f)
		d.Asked, d.Agent, d.Model, d.Effort = words, pk.agent, pk.model, pk.effort
		err = a.dirStore().Save(d)
	}
	if err != nil {
		a.fail(err.Error())
		return
	}
	a.dirs.form = nil
	if f.sent != nil {
		f.sent()
	}
	a.reloadDirs()
	a.enqueue(dirJob{id: d.ID, message: directions.Ask(words, a.refNotes(d.Refs)), kind: askJob, words: words})
	a.dirs.openFor = d.ID // its sheet open, with the words just written
	if m := a.openDirection(c, d.ID); m != nil {
		a.dirs.laid = m.run
	}
}

// openDirection goes to direction id's page, its board started when it has one; it returns the move, nil for none.
func (a *App) openDirection(c *ui.Context, id string) *move {
	a.dirs.peek = id // shown beside the index on the way back
	m := a.goTo(c, page{kind: "direction", id: id}, motion.Deep, append(a.from[:len(a.from):len(a.from)], a.page))
	a.ensureBoard(id)
	return m
}

// pickedRefs are the keeps chosen with ⌘ in 收藏 that are still kept, as references of a new direction.
func (a *App) pickedRefs() []directions.Ref {
	var out []directions.Ref
	for _, id := range a.favs().picked {
		if art := a.article(id); art != nil && art.Favorite {
			out = append(out, refOf(id))
		}
	}
	return out
}

// refOf is article id as a reference.
func refOf(id string) directions.Ref { return directions.Ref{ID: id, Added: time.Now()} }

// addReference adds article id to direction to's references (加到「名字」); told with the next words.
func (a *App) addReference(to, id string) {
	d, err := a.dirStore().Get(to)
	if err != nil {
		a.fail(err.Error())
		return
	}
	if !slices.ContainsFunc(d.Refs, func(x directions.Ref) bool { return x.ID == id }) {
		d.Refs, d.Updated = append(d.Refs, refOf(id)), time.Now()
		if err := a.dirStore().Save(d); err != nil {
			a.fail(err.Error())
			return
		}
	}
	if p := a.dirPage(to); !slices.Contains(p.unsent, id) {
		p.unsent = append(p.unsent, id)
	}
	a.reloadDirs()
	a.notify(locales.DirectionAddedTo(d.Name), nil, nil)
}

// removeReference takes ref out of direction id's references.
func (a *App) removeReference(id, ref string) {
	d, err := a.dirStore().Get(id)
	if err != nil {
		return
	}
	d.Refs = slices.DeleteFunc(d.Refs, func(r directions.Ref) bool { return r.ID == ref })
	a.dirStore().Save(d)
	p := a.dirPage(id)
	p.unsent = slices.DeleteFunc(p.unsent, func(s string) bool { return s == ref })
	a.reloadDirs()
}

// directionName is a new direction's name: the reader's first sentence, at most its first 20 characters, on one line.
func directionName(words string) string {
	if i := strings.IndexAny(words, "。！？!?\n"); i > 0 {
		words = words[:i]
	}
	r := []rune(strings.TrimRight(strings.Join(strings.Fields(words), " "), ".，,、；;：: "))
	if len(r) > 20 {
		r = r[:20]
	}
	return string(r)
}

// refNotes are refs as a round is told of them: Trie mcp's ids, names and sources.
func (a *App) refNotes(refs []directions.Ref) []directions.RefNote {
	var out []directions.RefNote
	for _, r := range refs {
		n := directions.RefNote{Key: triemcp.Item{ID: r.ID}.Key()}
		if art := a.article(r.ID); art != nil {
			n.Key = triemcp.Item{ID: art.ID, Favorite: art.Favorite}.Key()
			n.Name = a.refName(art.ID)
			if src := a.sourceOf(art); src != nil {
				n.From = nameOf(src)
			}
		}
		out = append(out, n)
	}
	return out
}

// sendDirection sends what the reader wrote on direction id's page, with the references added or changed since.
func (a *App) sendDirection(id string) {
	p := a.dirPage(id)
	words := strings.TrimSpace(p.draft)
	d := a.direction(id)
	if words == "" || d == nil || a.running(id) {
		return
	}
	var refs []directions.Ref
	for _, r := range d.Refs {
		if slices.Contains(p.unsent, r.ID) || d.Rounds == 0 { // no round has had them yet
			refs = append(refs, r)
		}
	}
	p.draft, p.unsent = "", nil
	a.enqueue(dirJob{id: id, message: directions.Ask(words, a.refNotes(refs)), kind: askJob, words: words})
}

// enqueue runs j, or has it wait for the round under way. Sent, a round goes to the AI chosen for its direction's next
// round (agentFor), which draws the direction from then on (adopt).
func (a *App) enqueue(j dirJob) {
	if j.agent == "" {
		j.agent = a.agentFor(j.id)
	}
	a.adopt(j.id, j.agent)
	p := a.dirPage(j.id)
	p.fail, p.held = dirFail{}, nil
	if a.dirs.run != nil || a.dirs.keeping { // after the round under way, and the last one's version kept
		a.dirs.queue = append(a.dirs.queue, j)
		p.status = locales.DirectionQueued()
		return
	}
	a.startJob(j)
}

// nextRound starts the round waiting first, if any.
func (a *App) nextRound() {
	if a.dirs.run != nil || a.dirs.keeping || len(a.dirs.queue) == 0 {
		return
	}
	j := a.dirs.queue[0]
	a.dirs.queue = a.dirs.queue[1:]
	a.startJob(j)
}

// relay is Trie mcp's command line for this library: this program, which is it too.
func (a *App) relay() []string {
	exe, err := os.Executable()
	if err != nil {
		exe = "trie"
	}
	return []string{exe, "mcp", "--data-dir", a.opt.DataDir}
}

// lang is the language the reader reads Trie in, which the AI writes to them in.
func lang() string {
	if strings.HasPrefix(i18n.Locale(), "zh") {
		return "zh"
	}
	return "en"
}

// startJob runs j: the tools looked for first when they were not, or lacked what its AI needs; then, with the AI on this
// Mac it goes to (usable), the board started and the round. A round in a new session of a direction drawn before, its
// earlier session gone or its AI changed, is told what the direction is so far: this is the one place it is.
func (a *App) startJob(j dirJob) {
	p := a.dirPage(j.id)
	p.fail, p.quiet, p.held, p.steps = dirFail{}, false, nil, nil
	if j.kind == finalizeJob {
		p.doing(directions.Step{Do: directions.Writing}, false)
	} else {
		p.doing(directions.Step{Do: directions.Thinking}, false)
	}
	r := &dirRun{job: j, began: time.Now()}
	a.dirs.run = r
	if !a.dirs.checked || a.dirs.tools.Problem(a.usable(j.agent)) != directions.Ready {
		go func() {
			tools, _ := checkTools(context.Background())
			a.post(func() {
				a.setTools(tools)
				switch {
				case a.dirs.run != r: // Trie quits
				case r.stop:
					a.dirEvent(r, directions.Event{Done: true, Err: directions.ErrStopped})
				case tools.Problem(a.usable(j.agent)) != directions.Ready:
					a.hold(r)
				default:
					a.dirs.run = nil
					a.startJob(j) // ready: it goes on
				}
			})
		}()
		return
	}
	ag := a.usable(j.agent)
	a.adopt(j.id, ag) // the one sent to is gone from this Mac: the one that is draws it
	r.job.agent = ag
	store := a.dirStore()
	folder := store.Folder(j.id)
	session, message := "", j.message
	if d := a.direction(j.id); d != nil {
		session = d.Session
		if session == "" && d.Rounds > 0 {
			message = directions.Resumed(message, d.Name, d.Rounds, !d.Final.IsZero(), a.refNotes(d.Refs))
		}
	}
	tools := a.dirs.tools
	// What the direction draws with, as chosen until now: the same AI goes on with its session in another model or
	// effort. For development, a model that costs little for Claude Code.
	pk := a.pickOf(j.id, ag)
	if m := os.Getenv("TRIE_DIRECTION_MODEL"); m != "" && ag != directions.Codex {
		pk.model = m
	}
	r.job.model, r.job.effort = pk.model, pk.effort
	opts := directions.Options{Agent: ag, Folder: folder, Session: session, Relay: a.relay(), System: directions.SystemFor(ag, lang()),
		Log: filepath.Join(folder, "rounds.jsonl"), Model: pk.model, Effort: pk.effort}
	go func() {
		ctx := context.Background()
		link, err := directions.StartBoard(ctx, tools, folder)
		if err != nil {
			a.post(func() { a.boardFailed(r, err) })
			return
		}
		a.post(func() { a.boardLink(j.id, link) })
		opts.Tools = tools
		// Started under r's lock, which stopping it and Trie quitting take: they find it started and stop it, or it does
		// not start, and ends as stopped.
		r.mu.Lock()
		if r.halted || a.dirs.quitting.Load() {
			r.mu.Unlock()
			a.post(func() { a.dirEvent(r, directions.Event{Done: true, Err: directions.ErrStopped}) })
			return
		}
		round, err := directions.Start(opts, message, func(e directions.Event) { a.post(func() { a.dirEvent(r, e) }) })
		r.started = round
		r.mu.Unlock()
		if err != nil {
			// The AI gone since it was found: what is missing is said, as the first time.
			if again, _ := checkTools(ctx); again.Problem(ag) != directions.Ready {
				a.post(func() {
					a.setTools(again)
					a.hold(r)
				})
				return
			}
			a.post(func() { a.dirEvent(r, directions.Event{Done: true, Err: err}) })
			return
		}
		a.post(func() { r.round = round })
	}()
}

// stopDirection stops direction id's round, under way, waiting its turn or held for the tools.
func (a *App) stopDirection(id string) {
	a.dirs.queue = slices.DeleteFunc(a.dirs.queue, func(j dirJob) bool { return j.id == id })
	a.dirs.waiting = slices.DeleteFunc(a.dirs.waiting, func(j dirJob) bool { return j.id == id })
	if r := a.dirs.run; r != nil && r.job.id == id {
		r.stop = true
		r.halt()
	}
	if p := a.dirPage(id); !a.running(id) {
		p.status = ""
	}
}

// StopDirections stops the round under way as Trie quits, and marks it cut short, for the reader to go on with, in the
// session it ran in; a round the AI never had is kept as it was, to send so (continueCut). The round's own end,
// posted as it stops and run as the window closes, then finds no round under way and leaves the mark be; a round still
// starting does not start (startJob). A round the reader stopped is not marked.
func (a *App) StopDirections() {
	a.dirs.quitting.Store(true)
	// A round's version being kept is kept whole, as it would be if Trie stayed.
	done := make(chan struct{})
	go func() { a.dirs.kept.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
	}
	r := a.dirs.run
	if r == nil || a.dirs.store == nil {
		return
	}
	a.dirs.run, a.dirs.queue = nil, nil
	started := r.halt()
	if d, err := a.dirs.store.Get(r.job.id); err == nil && !r.stop {
		d.Cut, d.Session, d.Pending = r.began, cmp.Or(r.ev.Session, d.Session), nil
		if j := r.job; started == nil {
			d.Pending = &directions.Pending{Message: j.message, Words: j.words, Kind: int(j.kind), Mark: j.mark}
		}
		a.dirs.store.Save(d)
	}
	if started != nil {
		select {
		case <-started.Done():
		case <-time.After(directions.StopWait + time.Second):
		}
	}
}

// hold keeps r's round, unless it was stopped, and those waiting, whatever their directions, until the tools are
// ready; the setup card says what they lack, and trying again on any of them sends them all, in turn.
func (a *App) hold(r *dirRun) {
	if a.dirs.run == r {
		a.dirs.run = nil
	}
	if !r.stop {
		a.dirs.waiting = append(a.dirs.waiting, r.job)
	}
	a.dirs.waiting = append(a.dirs.waiting, a.dirs.queue...)
	a.dirs.queue = nil
	for _, j := range a.dirs.waiting {
		p := a.dirPage(j.id)
		p.status, p.fail = "", dirFail{}
	}
}

// waitingFor tells whether a round of direction id is held until the reader's tools are ready.
func (a *App) waitingFor(id string) bool {
	return slices.ContainsFunc(a.dirs.waiting, func(j dirJob) bool { return j.id == id })
}

// lacking tells whether the reader's tools, as last looked for, lack something direction id is drawn with: the setup
// card shows.
func (a *App) lacking(id string) bool { return a.dirs.checked && len(a.setupLacks(id)) > 0 }

// noAgent is neither AI on this Mac, as 还差 n 步 lists it: one row for both (setupRow).
const noAgent directions.Problem = -1

// setupLacks are what direction id's next round lacks, as 还差 n 步 lists them: its AI's (agentFor), or neither AI at all
// as one row, then Artideck's.
func (a *App) setupLacks(id string) []directions.Problem {
	lacks := a.dirs.tools.LacksFor(a.agentFor(id))
	if len(lacks) > 0 && (lacks[0] == directions.NoClaude || lacks[0] == directions.NoCodex) {
		lacks[0] = noAgent // the one there would have been chosen (usable)
	}
	return lacks
}

// retryDirection looks for the tools again and sends what was held: direction id's round its board did not start
// for, and every round held for the tools.
func (a *App) retryDirection(id string) {
	a.dirs.checked = false
	p := a.dirPage(id)
	p.fail = dirFail{}
	jobs := a.dirs.waiting
	if j := p.held; j != nil {
		p.held, jobs = nil, append([]dirJob{*j}, jobs...)
	}
	a.dirs.waiting = nil
	if len(jobs) == 0 {
		a.ensureBoard(id)
		return
	}
	for _, j := range jobs {
		a.enqueue(j)
	}
}

// setUp sets up what Artideck needs on direction id's behalf: Node.js when the reader has none, then Artideck itself;
// what was held goes on once they are ready.
func (a *App) setUp(id string) {
	if a.dirs.installing {
		return
	}
	a.dirs.installing = true
	p := a.dirPage(id)
	p.fail, a.dirs.progress = dirFail{}, -1
	cache := runtimeDir()
	go func() {
		ctx := context.Background()
		path := directions.LoginPath(ctx)
		tools, _ := directions.Check(ctx, path, ownNode())
		lacks := func(p directions.Problem) bool { return slices.Contains(tools.Lacks, p) }
		var err error
		if lacks(directions.NoNode) {
			_, err = directions.GetNode(ctx, cache, func(percent int) { a.post(func() { a.dirs.progress = percent }) })
			a.post(func() { a.dirs.progress = -1 })
			if err == nil {
				tools, _ = directions.Check(ctx, path, ownNode())
			}
		}
		if err == nil && (lacks(directions.NoArtideck) || lacks(directions.OldArtideck)) {
			err = directions.InstallArtideck(ctx, tools)
			tools, _ = directions.Check(ctx, path, ownNode())
		}
		a.post(func() {
			a.dirs.installing = false
			a.setTools(tools)
			a.dirs.progress = 0
			switch {
			case tools.Problem(a.agentFor(id)) == directions.Ready:
				a.retryDirection(id)
			case err != nil || slices.ContainsFunc(tools.Lacks, artideckLack):
				p.fail = dirFail{title: locales.DirectionSetupFailed(), body: locales.DirectionSetupFailedBody(),
					retry: func() { a.setUp(id) }}
			}
			// What the AI lacks the setup card goes on saying.
		})
	}()
}

// artideckLack tells a problem Trie sets up itself: Artideck, or the Node.js it runs on.
func artideckLack(p directions.Problem) bool {
	return p == directions.NoNode || p == directions.NoArtideck || p == directions.OldArtideck
}

// boardReady tells whether t has what a board starts with: Artideck found, lacking nothing.
func boardReady(t directions.Tools) bool {
	return t.Artideck != "" && !slices.ContainsFunc(t.Lacks, artideckLack)
}

// runtimeDir is where Trie keeps the Node.js it sets up: the caches, outside the library, which copies of it leave out.
func runtimeDir() string {
	dir, err := os.UserCacheDir()
	if err != nil {
		dir = os.TempDir()
	}
	return filepath.Join(dir, "Trie", "runtime")
}

// checkTools looks for the reader's tools on their login PATH, and logs how long that took; the tests stand in for it.
var checkTools = func(ctx context.Context) (directions.Tools, directions.Problem) {
	start := time.Now()
	path := directions.LoginPath(ctx)
	found := time.Since(start)
	t, p := directions.Check(ctx, path, ownNode())
	log.Printf("trie: looked for the tools in %v, the login PATH in %v of it", time.Since(start).Round(time.Millisecond),
		found.Round(time.Millisecond))
	return t, p
}

// ownNode is the Node.js Trie set up, "" for none.
func ownNode() string { return directions.OwnNode(runtimeDir()) }

// ensureBoard starts direction id's board when it has rounds and is not started, and shows it: Artideck is all it
// needs, whatever the reader's AI lacks.
func (a *App) ensureBoard(id string) {
	d := a.direction(id)
	p := a.dirPage(id)
	if d == nil || d.Rounds == 0 || p.starting {
		return
	}
	if p.link != "" {
		a.loadBoardView(id)
		return
	}
	p.starting = true
	tools := a.dirs.tools
	ready := a.dirs.checked && boardReady(tools)
	folder := a.dirStore().Folder(id)
	go func() {
		ctx := context.Background()
		if !ready {
			tools, _ = checkTools(ctx)
			a.post(func() { a.setTools(tools) })
			if !boardReady(tools) {
				a.post(func() { p.starting = false }) // the setup card says what is missing
				return
			}
		}
		link, err := directions.StartBoard(ctx, tools, folder)
		a.post(func() {
			p.starting = false
			if err != nil {
				p.fail = dirFail{title: locales.DirectionBoardFailed(), body: locales.DirectionBoardFailedBody(),
					retry: func() { a.retryDirection(id) }}
				return
			}
			a.boardLink(id, link)
		})
	}()
}

// boardFailed ends r, its board not started.
func (a *App) boardFailed(r *dirRun, err error) {
	if a.dirs.run == r {
		a.dirs.run = nil
	}
	j := r.job
	p := a.dirPage(j.id)
	p.status, p.held = "", nil
	if !r.stop {
		p.held = &j // trying again sends it
	}
	p.fail = dirFail{title: locales.DirectionBoardFailed(), body: locales.DirectionBoardFailedBody(),
		retry: func() { a.retryDirection(j.id) }}
	a.nextRound()
}

// boardLink keeps direction id's board link and shows it while its page is open: the reader watches it drawn, and
// Artideck's check has the page it looks at.
func (a *App) boardLink(id, link string) {
	a.dirPage(id).link = link
	if a.page == (page{kind: "direction", id: id}) {
		a.loadBoardView(id)
	}
}

// loadBoardView shows direction id's board in the boards' web view, made the first time: its canvas without
// Artideck's own top bar (boardEmbed). The view is known by the board's link.
func (a *App) loadBoardView(id string) {
	p := a.dirPage(id)
	if p.link == "" || a.opt.NewWebView == nil {
		return
	}
	cut := a.restCut(id)
	if v := a.dirs.web; v != nil && !v.IsDestroyed() {
		if a.dirs.webOf != p.link {
			// The page coming lays out at the cut its card has from its start (boardStyle): kept for it first, on the
			// board's server, which every board's page is on; then it loads, unless another board is wanted by then.
			link := p.link
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), coverMost)
				v.Page().EvalContext(ctx, keepCut(cut))
				cancel()
				a.post(func() {
					if a.dirs.web == v && a.dirs.webOf == link && !v.IsDestroyed() {
						v.Page().LoadURL(boardEmbed(link))
					}
				})
			}()
			a.dirs.webOf, a.dirs.loaded, a.dirs.drawn = p.link, "", boardShown{}
			a.dirs.loads++
		}
		return
	}
	v, err := a.opt.NewWebView(mygo.WebViewOptions{
		URL:             boardEmbed(p.link),
		BackgroundColor: cssColor(theme.Surface),
		// The board's page is Artideck's, not Trie's: it calls nothing of the app and stays on its own server. It is on
		// Trie's own ground from its first frame, so that the board's first fit already fits the room it has.
		Page: mygo.PageOptions{Untrusted: true, PreloadScript: boardStyle(boardOwn, cut) + boardWords() + boardWatch},
	})
	if err != nil {
		p.fail = dirFail{title: locales.DirectionBoardFailed(), body: locales.DirectionBoardFailedBody(),
			retry: func() { a.retryDirection(id) }}
		return
	}
	// What the board leads away from itself to, as its Cloud sign-in and share links, opens in the browser; going
	// about the board's own server stays in the board.
	pg := v.Page()
	pg.SetWindowOpenHandler(func(r mygo.WindowOpenRequest) *mygo.WindowOptions {
		a.boardOut(r.URL, r.UserInitiated)
		return nil
	})
	pg.OnWillNavigate(func(e *mygo.NavigateEvent) {
		if !sameOrigin(e.URL, a.dirs.webOf) {
			e.PreventDefault()
			a.boardOut(e.URL, e.UserInitiated)
		}
	})
	pg.OnDidFinishLoad(func() { a.post(a.boardLoaded) })
	pg.OnDidFailLoad(func(e *mygo.LoadError) {
		if e.Code == -999 || e.Code == 102 {
			return // given up for another load, or turned away to the browser (boardOut)
		}
		a.post(func() {
			if sameOrigin(e.URL, a.dirs.webOf) {
				a.boardGone()
			}
		})
	})
	// Its web process gone, the page loads again, the stand-in over it until it has drawn.
	pg.OnRenderProcessGone(func(string) {
		a.post(func() {
			if !v.IsDestroyed() {
				a.dirs.loaded, a.dirs.watching, a.dirs.drawn, a.dirs.shown = "", boardShown{}, boardShown{}, boardShown{}
				a.dirs.loads++
				v.Page().Reload()
			}
		})
	})
	// A page loaded again has its 提交 bar name Claude Code, and the cut it kept: it is told the AI (sayOnBoard) and
	// the cut it has (fitBoard).
	pg.OnDOMReady(func() { a.post(func() { a.dirs.said, a.dirs.cut, a.dirs.drawTold, a.dirs.lit = "", -1, -1, "" }) })
	a.dirs.web, a.dirs.webOf, a.dirs.loaded, a.dirs.drawn, a.dirs.cut, a.dirs.drawTold = v, p.link, "", boardShown{}, -1, -1
	a.dirs.loads++
}

// boardInset is how far in from the edges of the board's card (boardRect) its page keeps its tools and fits what is
// drawn.
type boardInset struct{ left, top, right, bottom float32 }

// boardOwn is the board's inset: its tools, and what it fits, 16 in from the card's edges.
var boardOwn = boardInset{left: floatIn, top: floatIn, right: floatIn, bottom: floatIn}

const cardCorner = 12 // the board's card: its corners, and how far it stands clear of the room's edges

// boardRect is where the board's card is in a direction's room, room big, beside the sheet w wide on its left
// (directionPage): on the window's ground, 12 clear of the room's top, right and foot, its left on the sheet's edge, as
// the sheet holds its own 12 in from there.
func boardRect(room ui.Rect, w float32) ui.Rect {
	return ui.Rect{X: w, Y: cardCorner, W: max(0, room.W-w-cardCorner), H: max(0, room.H-2*cardCorner)}
}

// boardPageW is how wide the board's page is, room big: as wide as its card beside the folded sheet, whatever the sheet
// does, at the card's right. Beside the sheet open or moving, the card cuts away what lies past its left edge
// (boardCut), and the page stands its canvas and tools in from that edge (fitBoard): it is not laid out again as the
// sheet folds or unfolds.
func boardPageW(room ui.Rect) float32 { return boardRect(room, spineW).W }

// boardCut is how much of the board's page lies past its card's left edge beside the sheet w wide (boardPageW).
func boardCut(w float32) float32 { return max(0, w-spineW) }

// restCut is how much of the board's page lies past its card's left edge at rest: beside direction id's sheet at rest
// (boardCut), and the sidebar's room at rest, as the page is as wide as it lies with the sidebar folded away (boardRoom).
func (a *App) restCut(id string) float32 { return boardCut(a.sheetRest(id)) + a.sideRest() }

// sideRest is the room the sidebar takes at rest: its width, none folded away.
func (a *App) sideRest() float32 {
	if a.prefs.SideHidden {
		return 0
	}
	return sideW
}

// boardRoom is a direction's room, room as the content area lays it out, as wide as it is with the sidebar folded away:
// the board's page is as wide as its card lies there (boardPageW), whatever the sidebar does, so that folding or
// bringing back the sidebar moves the card's edge over the page as the sheet does, rather than laying the page out anew
// at every step. The room and the content area's left are both as the frame before laid them out.
func (a *App) boardRoom(room ui.Rect) ui.Rect {
	room.W += a.area.X
	return room
}

// boardArea is the content area as the board's page is sized from it (boardRoom): what a still taken of the page
// (boardStill) is kept for.
func (a *App) boardArea() ui.Rect { return ui.Rect{W: a.area.X + a.area.W, H: a.area.H} }

// fitBoard tells the board's page how much of it lies past its card's left edge beside the sheet at rest (cut,
// boardCut), when that changed since the page last heard (tellBoard): the page stands its canvas and tools in from the
// card's edge there, which has Artideck lay its board out again. Told, the page answers once it has laid out, two of its
// frames later, or as the telling times out: laid, it shows again once the sheet rests (boardShows).
func (a *App) fitBoard(c *ui.Context, cut float32) {
	v := a.dirs.web
	if v == nil || v.IsDestroyed() {
		return
	}
	js := a.tellBoard(c, cut)
	if js == "" {
		return
	}
	n := a.dirs.told
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), coverMost)
		v.Page().EvalContext(ctx, js)
		cancel()
		a.post(func() {
			if a.dirs.told == n {
				a.dirs.heard = n
			}
		})
	}()
}

// tellBoard is what the board's page is told of cut (tellCut), "" for nothing now: at once as the page loads and after
// a key; else, the sheet setting off, once the page has faded (boardShows, motion.Freeze.Hide), so that Artideck lays its
// board out where no one sees it. The page's own motion is too slow to go with the card's edge: drawing pages within it,
// it paints some 15 to 36 frames a second.
func (a *App) tellBoard(c *ui.Context, cut float32) string {
	if cut == a.dirs.cut {
		return ""
	}
	if a.dirs.cut >= 0 && !a.kbd {
		if a.dirs.hide.IsZero() {
			a.dirs.hide, a.dirs.held = c.Now(), nil
			if s := a.dirs.pre; a.boardStillFresh() { // taken ahead: it holds the board still from the first frame
				a.dirs.held, a.dirs.heldOf, a.dirs.heldCut, a.dirs.letGo = s.bmp, a.dirs.webOf, s.cut, time.Time{}
			}
		}
		// Held still, it is told at once; else once it has faded.
		if left := motion.Freeze.Hide - c.Now().Sub(a.dirs.hide); left > 0 && a.dirs.held == nil {
			c.After(left)
			return ""
		}
	}
	a.dirs.cut = cut
	a.dirs.told++
	return tellCut(a.dirs.told, cut)
}

// keys tells whether the keys moved the page last, as finding one's way with them, which shows changes at once: not as
// words were just sent from a direction's composer with Enter, which is writing, and moves as it does by the pointer.
// A key is seen in every build of the frame it came in, after the composer heard it too.
func (a *App) keys(c *ui.Context) bool {
	return a.kbd && c.Now().Sub(a.dirs.sentAt) > motion.CarryFor
}

// sheetTurn is the sheet beside the board setting off to rest at rest wide, at at, after a key or not.
type sheetTurn struct {
	rest float32
	at   time.Time
	keys bool
}

// boardStill is the board's page as it showed, taken in the background ahead of the sheet folding or opening
// (takeStill), with what it was taken of: the board's link and load, the cut it lay at, the content area as the page is
// sized from it (boardArea, the same whatever the sidebar does), and how many times the board had been touched
// (dirs.touches). It is fresh while all of them are still so: anything else, as the reader working on the board, a round
// drawing on it, its page loading again, the sheet or the sidebar resting elsewhere or the window resized, may have
// changed what shows, and it is not used (boardStillFresh).
type boardStill struct {
	bmp     *ui.Bitmap
	link    string
	loads   uint64
	cut     float32
	area    ui.Rect
	touches uint64
}

// boardStillFresh tells whether the still taken ahead (dirs.pre) shows the board as it shows now.
func (a *App) boardStillFresh() bool {
	s := a.dirs.pre
	return s.bmp != nil && s.link == a.dirs.webOf && s.loads == a.dirs.loads && s.cut == a.dirs.cut && s.area == a.boardArea() &&
		s.touches == a.dirs.touches
}

// takeStill has the board's page as it shows taken in the background, for the sheet's next set-off to hold still over
// the card (tellBoard), unless a fresh one is kept or one is being taken: once the board has rested PositionSave, the
// pointer gone from it, and as the pointer comes to the way to fold or open the sheet. It keeps the canvas alone: where
// Artideck's tools float over it, as the page says just before it is taken (boardTools), it is the canvas's ground
// (maskTools), as the tools keep their own places while the canvas goes with the card's edge. Taken, it is kept only if
// nothing touched the board meanwhile.
func (a *App) takeStill() {
	v := a.dirs.web
	want := boardStill{link: a.dirs.webOf, loads: a.dirs.loads, cut: a.dirs.cut, area: a.boardArea(), touches: a.dirs.touches}
	if v == nil || v.IsDestroyed() || a.dirs.taking == a.dirs.touches+1 || a.boardStillFresh() || a.dirs.cut < 0 ||
		a.dirs.missed == want {
		return
	}
	a.dirs.taking = a.dirs.touches + 1
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), coverMost)
		raw, err := v.Page().EvalContext(ctx, boardTools)
		cancel()
		var tools toolRects
		if js, ok := raw.(string); err != nil || !ok || json.Unmarshal([]byte(js), &tools) != nil || tools.W <= 0 {
			a.post(func() {
				if a.dirs.taking == want.touches+1 {
					a.dirs.taking = 0
				}
				a.dirs.missed = want
			})
			return // without its tools' places, no still: the board fades instead
		}
		var bmp *ui.Bitmap
		if img, err := boardShot(v, want.link); err == nil {
			bmp = ui.NewBitmap(maskTools(img, tools))
		}
		a.post(func() {
			if a.dirs.taking == want.touches+1 {
				a.dirs.taking = 0
			}
			got := want
			got.bmp = bmp
			if bmp == nil {
				a.dirs.missed = want
			}
			if bmp != nil && got.link == a.dirs.webOf && got.loads == a.dirs.loads && got.cut == a.dirs.cut && got.area == a.boardArea() &&
				got.touches == a.dirs.touches {
				a.dirs.pre = got
			}
		})
	}()
}

// toolRects are the places of Artideck's tools over the board's page, in the page's points: the page's width, and a
// rectangle a tool, left, top, width and height (boardTools).
type toolRects struct {
	W     float64      `json:"w"`
	Tools [][4]float64 `json:"tools"`
}

// boardTools gives the board's page's tools as toolRects, in JSON: what floats over its canvas and keeps its place as
// the canvas moves, as its bars, its map and its 提交 bar; not the labels on the canvas, nor what is hidden.
const boardTools = `const shows = e => e.checkVisibility ? e.checkVisibility({ opacityProperty: true, visibilityProperty: true }) : ` +
	`getComputedStyle(e).visibility !== 'hidden'; ` +
	`const tools = [...document.querySelectorAll('[data-chrome], [data-minimap], [data-submit-bar]')]` +
	`.filter(e => !['board-label', 'group-label'].includes(e.getAttribute('data-chrome')) && !e.closest('[data-canvas-world]') && shows(e))` +
	`.map(e => e.getBoundingClientRect()).filter(r => r.width > 0 && r.height > 0).map(r => [r.left, r.top, r.width, r.height]); ` +
	`return JSON.stringify({ w: innerWidth, tools });`

// floatFall and floatBlur are the fall of a floating layer's shadow, as Trie lays it under the board's tools
// (boardStyle): its offset down and its blur, in points.
const floatFall, floatBlur = 12, 32

// maskTools is img, a still of the board's page, with its tools (t) and the shadows they cast in the canvas's ground,
// theme.Surface: the canvas alone.
func maskTools(img image.Image, t toolRects) *image.RGBA {
	b := img.Bounds()
	out := image.NewRGBA(b)
	draw.Draw(out, b, img, b.Min, draw.Src)
	k := float64(b.Dx()) / t.W // pixels a point
	ground := image.NewUniform(color.RGBA{theme.Surface.R, theme.Surface.G, theme.Surface.B, 255})
	reach := float64(floatBlur + 1) // the blur, and the fine edge round it
	for _, r := range t.Tools {
		x0, y0 := (r[0]-reach)*k, (r[1]-reach+floatFall)*k
		x1, y1 := (r[0]+r[2]+reach)*k, (r[1]+r[3]+reach+floatFall)*k
		at := image.Rect(int(math.Floor(x0)), int(math.Floor(y0)), int(math.Ceil(x1)), int(math.Ceil(y1))).Add(b.Min).Intersect(b)
		draw.Draw(out, at, ground, image.Point{}, draw.Src)
	}
	return out
}

// boardMap gives where the board's page lays its map of the canvas, as toolRects of that one: grey on the page
// (boardStyle), through a filter a picture of the page leaves out (boardShot); none for a page without it.
const boardMap = `const m = document.querySelector('[data-minimap]'), r = m && m.getBoundingClientRect(); ` +
	`return JSON.stringify({ w: innerWidth, tools: r && r.width > 0 ? [[r.left, r.top, r.width, r.height]] : [] });`

// heldShot is the board's page in v, at link, as it shows now, to hold the board still by (boardShot): its map of the
// canvas grey, as the page shows it (greyTools).
func heldShot(v *mygo.WebView, link string) (image.Image, error) {
	ctx, cancel := context.WithTimeout(context.Background(), coverMost)
	raw, _ := v.Page().EvalContext(ctx, boardMap)
	cancel()
	img, err := boardShot(v, link)
	if err != nil {
		return nil, err
	}
	var m toolRects
	if js, ok := raw.(string); ok && json.Unmarshal([]byte(js), &m) == nil && m.W > 0 {
		return greyTools(img, m), nil
	}
	return img, nil
}

// greyTools is img, a still of the board's page, grey where t says, as CSS's grayscale(1) makes it: each pixel its
// luminance, by the sRGB weights.
func greyTools(img image.Image, t toolRects) *image.RGBA {
	b := img.Bounds()
	out := image.NewRGBA(b)
	draw.Draw(out, b, img, b.Min, draw.Src)
	k := float64(b.Dx()) / t.W // pixels a point
	for _, r := range t.Tools {
		at := image.Rect(int(math.Floor(r[0]*k)), int(math.Floor(r[1]*k)), int(math.Ceil((r[0]+r[2])*k)),
			int(math.Ceil((r[1]+r[3])*k))).Add(b.Min).Intersect(b)
		for y := at.Min.Y; y < at.Max.Y; y++ {
			for x := at.Min.X; x < at.Max.X; x++ {
				px := out.Pix[out.PixOffset(x, y):]
				l := uint8(0.2126*float64(px[0]) + 0.7152*float64(px[1]) + 0.0722*float64(px[2]) + 0.5)
				px[0], px[1], px[2] = l, l, l
			}
		}
	}
	return out
}

// boardShows tells whether the board's page shows, cut the cut beside the sheet at rest, w the sheet's width as it
// moves there: from when the sheet set off (tellBoard) until it is within half a point of rest and the page has laid out
// at that cut (fitBoard), it does not. Its web view fades out over Freeze.Hide and back over Freeze.Show.
func (a *App) boardShows(c *ui.Context, cut, w, rest float32) bool {
	if a.dirs.hide.IsZero() {
		return true
	}
	laid := a.dirs.cut == cut && a.dirs.heard == a.dirs.told
	if a.dirs.held != nil { // the page shows under its still, which gives way once the sheet and the sidebar rest
		if laid && abs32(w-rest) < 0.5 && !a.side.moving {
			a.dirs.hide, a.dirs.letGo = time.Time{}, c.Now()
		}
		return true
	}
	if laid { // without a still, it shows again as soon as it has laid out
		a.dirs.hide = time.Time{}
	}
	return a.dirs.hide.IsZero()
}

// foldWait is how long the board's page waits at most for its boards to draw again at a cut, before it says it has
// laid out.
const foldWait = 800 * time.Millisecond

// boardFade is how the board's web view goes to show or not (boardShows): out over Freeze.Hide, back over Freeze.Show; at once
// after a key.
func (a *App) boardFade(shows bool) ui.Animation {
	if shows {
		return a.ease(motion.Freeze.Show)
	}
	return a.ease(motion.Freeze.Hide)
}

// tellCut tells the board's page, the n-th time, that cut of it lies past its card's left edge: kept for its next load
// (keepCut), and taken at once; then it waits until the boards that show are drawn again (boardWatch), foldWait at most,
// and two of its frames, in which Artideck lays out at the cut. What it was told later it has taken first is kept.
func tellCut(n uint64, cut float32) string {
	return fmt.Sprintf(`if ((window.trieTold || 0) < %[1]d) { window.trieTold = %[1]d; %[2]s `+
		`document.documentElement.style.setProperty('--trie-cut', '%[3]gpx'); } `+
		`const until = performance.now() + %[4]d; `+
		`while (window.trieDrawn && !window.trieDrawn() && performance.now() < until) await new Promise(r => requestAnimationFrame(r)); `+
		`await new Promise(r => requestAnimationFrame(() => requestAnimationFrame(r)));`, n, keepCut(cut), cut, foldWait.Milliseconds())
}

// keepCut keeps cut, how much of the board's page lies past its card's left edge, for the page's next load to start
// at (boardStyle), on the board's server, which the boards' pages are all on.
func keepCut(cut float32) string {
	return fmt.Sprintf(`try { sessionStorage.setItem('trie-cut', '%g'); } catch (e) {}`, cut)
}

const (
	floatIn = 16 // the board's tools from its card's edges
	topBand = 52 // a direction's top band, over its room (directionBand)

	// Artideck's own: its pills stand 10 in from its page's edges, its 提交 bar 20 over its foot.
	artideckIn, artideckFoot = 10, 20
)

// boardPad is the padding that stands Artideck's tools in at in, around the frame its page fits what is drawn in, and
// past what of the page lies beyond its card's left edge (--trie-cut, boardCut).
func boardPad(in boardInset) string {
	return fmt.Sprintf("%gpx %gpx %gpx calc(var(--trie-cut, 0px) + %gpx)", max(0, in.top-artideckIn), max(0, in.right-artideckIn),
		max(0, in.bottom-artideckFoot), max(0, in.left-artideckIn))
}

// boardStyle is the board's page on Trie's own ground, at the inset in, before its own scripts run: its
// canvas on the surface colour, a step over the window's, without its dot grid, and without the title strip it shows
// when narrow, as the top band names the direction; its frame padded in to the inset past the cut its page was last
// told of (keepCut), else cut, so that its first fit fits the room it has, what is drawn free to pass beyond it; its
// tools on the elevated ground with a floating layer's edge and fall, as Trie's panels, its map of the canvas in grey.
// The frame's left side takes the cut it is told (tellCut), its web view faded meanwhile (boardShows).
func boardStyle(in boardInset, cut float32) string {
	ground, panel := cssColor(theme.Surface), cssColor(theme.Elevated)
	css := `html, body, #root, :has(> [data-canvas-world]), :has(> * > [data-canvas-world]) { background: ` + ground + ` !important; }
:has(> * > [data-canvas-world]) { box-sizing: border-box !important; padding: ` + boardPad(in) + ` !important; }
:has(> [data-canvas-world]), [data-canvas-world] + div { overflow: visible !important; }
:has(> [data-canvas-world]) > div:has(> canvas), header[data-chrome] { display: none !important; }
[data-minimap] { filter: grayscale(1); }
` + boardCursor() + `
:is([data-chrome="true"]:not(:has(> [data-chrome])):not(header), [data-minimap], [data-submit-bar]) {
	background-color: ` + panel + ` !important; border-color: ` + cssRGBA(theme.Line) + ` !important;
	box-shadow: 0 0 0 1px ` + cssRGBA(theme.ShadowEdge) + `, 0 ` + fmt.Sprint(floatFall) + `px ` + fmt.Sprint(floatBlur) + `px ` +
		cssRGBA(theme.ShadowFloat) + ` !important;
}`
	return fmt.Sprintf(`(() => { let cut = %g; try { const kept = parseFloat(sessionStorage.getItem('trie-cut')); `+
		`if (kept >= 0) cut = kept; } catch (e) {} const s = document.createElement('style'); s.id = 'trie-ground'; `+
		`s.textContent = ':root { --trie-cut: ' + cut + 'px; } ' + %q; document.documentElement.append(s); })();`, cut, css)
}

// boardWords has the board's 提交 bar say what Trie does with the choices the reader submits there: where Artideck,
// with no agent listening, asks them to tell the terminal, Trie tells the AI itself (lookAtBoard). The AI it names is
// the direction's, as the page is told (sayOnBoard); Claude Code until it is.
func boardWords() string {
	asks, _ := json.Marshal(append(slices.Clone(tellTerminal), boardTaken(directions.Claude), boardTaken(directions.Codex)))
	return fmt.Sprintf(`(() => { const asks = new Set(%s); const tell = () => { const say = window.trieSay || %q; `+
		`for (const bar of document.querySelectorAll('[data-submit-bar]')) { const w = document.createTreeWalker(bar, NodeFilter.SHOW_TEXT); `+
		`for (let n = w.nextNode(); n; n = w.nextNode()) if (asks.has(n.data.trim()) && n.data !== say) n.data = say; } }; `+
		`window.trieTell = tell; `+
		`new MutationObserver(tell).observe(document.documentElement, { childList: true, subtree: true, characterData: true }); })();`,
		asks, boardTaken(directions.Claude))
}

// boardTaken is what the board's 提交 bar says once the reader submitted there, with ag drawing the direction.
func boardTaken(ag directions.Agent) string { return locales.DirectionBoardTaken(agentName(ag)) }

// sayOnBoard tells the board's page the AI its 提交 bar names (boardWords): the one direction id's next round goes to,
// when that changed since the page last heard.
func (a *App) sayOnBoard(id string) {
	v, say := a.dirs.web, boardTaken(a.agentFor(id))
	if v == nil || v.IsDestroyed() || say == a.dirs.said {
		return
	}
	a.dirs.said = say
	js := fmt.Sprintf(`window.trieSay = %q; if (window.trieTell) window.trieTell();`, say)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), coverMost)
		defer cancel()
		v.Page().EvalContext(ctx, js)
	}()
}

// boardCursor is the AI's cursor on the board in Trie's own look, the agent's mark of 新建方向 (agentMark): Artideck's
// arrow, label and mascot hidden, the prompt's chevron in the icons' grey and after it the cursor, a block of 2 × 4 amber
// dots, breathing (CursorBreath) as the mark does while it waits, its opacity alone, as the page paints too few frames
// for more; still under less motion. Shown only while a round of the direction is drawn (drawingOnBoard).
func boardCursor() string {
	dots := func(ds [][2]float32, c ui.Color) string {
		var b strings.Builder
		for _, d := range ds {
			fmt.Fprintf(&b, "<circle cx='%g' cy='%g' r='1' fill='%s'/>", d[0], d[1], cssColor(c))
		}
		return "url(\"data:image/svg+xml," + url.PathEscape("<svg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 20 20'>"+b.String()+"</svg>") + "\")"
	}
	return fmt.Sprintf(`[data-canvas-world] > [role="status"] > * { display: none !important; }
[data-canvas-world] > [role="status"]::before, [data-canvas-world] > [role="status"]::after { content: ""; position: absolute; left: 2px; top: 2px; width: 20px; height: 20px; background: no-repeat center / 20px 20px; }
[data-canvas-world] > [role="status"]::before { background-image: %s; }
[data-canvas-world] > [role="status"]::after { background-image: %s; animation: trie-breathe %dms ease-in-out infinite; }
:root:not([data-trie-drawing]) [data-canvas-world] > [role="status"] { display: none !important; }
@keyframes trie-breathe { 0%%, 100%% { opacity: 1; } 50%% { opacity: 0.25; } }
@media (prefers-reduced-motion: reduce) { [data-canvas-world] > [role="status"]::after { animation: none; } }`,
		dots(markChevron[:], theme.Icon), dots(markCursor[:], theme.Accent), motion.CursorBreath.Milliseconds())
}

// drawingOnBoard tells the board's page whether a round of direction id is drawn, which shows the AI's cursor there
// (boardCursor), when that changed since it last heard.
func (a *App) drawingOnBoard(id string) {
	v, drawing := a.dirs.web, a.dirs.run != nil && a.dirs.run.job.id == id
	told := int8(0)
	if drawing {
		told = 1
	}
	if v == nil || v.IsDestroyed() || a.dirs.drawTold == told {
		return
	}
	a.dirs.drawTold = told
	js := fmt.Sprintf(`document.documentElement.toggleAttribute('data-trie-drawing', %t);`, drawing)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), coverMost)
		defer cancel()
		v.Page().EvalContext(ctx, js)
	}()
}

// lightBoard has the board's page light board id, the one pointed at in what a round drew, "" for none, when that
// changed since it last heard: a fine edge fades in round it where it shows and out again, drawn over the page rather
// than on the canvas, which Artideck scales; nothing moves, as the page paints too few frames for that.
func (a *App) lightBoard(id string) {
	v := a.dirs.web
	if v == nil || v.IsDestroyed() || id == a.dirs.lit {
		return
	}
	a.dirs.lit = id
	a.dirs.touches++ // its edge shows on the page: a still taken before is not the board as it shows
	// The edge follows its board every frame while it is lit, as the board pans or zooms (goToBoard moves it right after a
	// row is chosen); let go, it fades where it last was.
	js := fmt.Sprintf(`(() => { let lit = document.getElementById('trie-lit'); if (!lit) { lit = document.createElement('div'); `+
		`lit.id = 'trie-lit'; lit.style.cssText = 'position: fixed; pointer-events: none; z-index: 2147483647; border-radius: %dpx; `+
		`box-shadow: 0 0 0 2px %s; opacity: 0; transition: opacity %dms %s'; document.documentElement.append(lit); } `+
		`cancelAnimationFrame(lit.trieFollow); lit.dataset.board = %q; `+
		`const follow = () => { const id = lit.dataset.board, b = id && document.querySelector('[data-board="' + CSS.escape(id) + '"]'); `+
		`if (!b) { lit.style.opacity = '0'; return; } const r = b.getBoundingClientRect(); `+
		`Object.assign(lit.style, { left: r.left - 4 + 'px', top: r.top - 4 + 'px', width: r.width + 8 + 'px', height: r.height + 8 + 'px', opacity: '1' }); `+
		`lit.trieFollow = requestAnimationFrame(follow); }; follow(); })();`,
		motion.GroundRadius-4, cssRGBA(theme.Text.Alpha(0.6)), motion.FadeIn.Milliseconds(), motion.EaseCSS(), id)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), coverMost)
		defer cancel()
		v.Page().EvalContext(ctx, js)
	}()
}

// goToBoard has the board move to board id, as Artideck moves itself when its map is clicked there, at its own pace:
// the map's frame of what shows, and where the board is, say where on the map that is. With the map hidden it stays.
func (a *App) goToBoard(id string) {
	v := a.dirs.web
	if v == nil || v.IsDestroyed() {
		return
	}
	js := fmt.Sprintf(`(() => { const b = document.querySelector('[data-board="' + CSS.escape(%q) + '"]'), `+
		`map = document.querySelector('[data-minimap-surface]'), seen = document.querySelector('[data-minimap-viewport]'), `+
		`world = document.querySelector('[data-canvas-world]'); if (!b || !map || !seen || !world) return; `+
		`const r = b.getBoundingClientRect(), view = world.parentElement.getBoundingClientRect(), s = seen.getBoundingClientRect(); `+
		`if (!view.width) return; const k = s.width / view.width; `+
		`const x = s.left + (r.left + r.width / 2 - view.left) * k, y = s.top + (r.top + r.height / 2 - view.top) * k; `+
		`map.dispatchEvent(new MouseEvent('click', { bubbles: true, cancelable: true, clientX: x, clientY: y, view: window })); })();`, id)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), coverMost)
		defer cancel()
		v.Page().EvalContext(ctx, js)
	}()
}

// tellTerminal is what Artideck's 提交 bar says once choices are submitted and no agent listens, in its languages.
var tellTerminal = []string{"回终端说一声 选好了", "Say done in the terminal"}

// cssRGBA is c, with its alpha, as CSS writes it.
func cssRGBA(c ui.Color) string {
	return fmt.Sprintf("rgba(%d, %d, %d, %.3g)", c.R, c.G, c.B, float32(c.A)/255)
}

// boardMost is how long the stand-in waits at most for what shows of the board to draw, from when the web view first
// shows under it (watchDrawn).
const boardMost = 4 * time.Second

// boardLoaded notes the board's page loaded, its stand-in to give way once what shows of the board has drawn
// (boardStage).
func (a *App) boardLoaded() { a.dirs.loaded = a.dirs.webOf }

// boardGone has a board's page that did not load say so, as the board not opening does: its link is let go, for
// trying again to start the board anew.
func (a *App) boardGone() {
	link := a.dirs.webOf
	a.dirs.webOf, a.dirs.loaded = "", ""
	for id, p := range a.dirs.pages {
		if p.link == link && link != "" {
			p.link = ""
			p.fail = dirFail{title: locales.DirectionBoardFailed(), body: locales.DirectionBoardFailedBody(),
				retry: func() { a.retryDirection(id) }}
		}
	}
}

// giveWay has the board at show, its stand-in fading over it, drawn when ready says so, else as its time ran out. The
// still for folding is taken after the fade, which taking it would hold up (takeStill).
func (a *App) giveWay(at boardShown, ready bool) {
	a.dirs.drawn = at
	a.dirs.quiet = time.Now().Add(motion.Freeze.Clear)
	time.AfterFunc(motion.Freeze.Clear+coverHold, func() { a.post(func() { a.afterDrawn(at, ready) }) })
}

// afterDrawn is what follows once the board at has shown and its stand-in has faded: the board held still over it as
// it loaded again is let go, and, drawn, it is kept as its direction's cover when the cover is older than what it
// should show (coverDue). Held still as another version was put on it, it is let go alone: the cover is the board as
// last drawn, not a version put back.
func (a *App) afterDrawn(at boardShown, ready bool) {
	if a.dirs.drawn != at && a.dirs.webOf == at.link {
		return // its page has loaded again since: what follows that load's drawing is that load's
	}
	if a.dirs.stillOf == at.link && a.dirs.reloaded {
		swapped := a.dirs.swapped
		a.dirs.still, a.dirs.stillOf, a.dirs.reloaded, a.dirs.swapped = nil, "", false, false
		if swapped {
			return
		}
	}
	id := a.page.id
	if d := a.direction(id); ready && a.page.kind == "direction" && d != nil && a.dirPage(id).link == at.link && a.dirs.drawn == at &&
		a.coverDue(d) {
		a.captureCover(id)
	}
}

// boardShown is a board's link as the web view shows it on the page the crossing run came to, in its gen-th load.
type boardShown struct {
	link     string
	run, gen uint64
}

// watchDrawn asks the board's page, in view under the stand-in, until what shows of the board has drawn (boardDrawn,
// which waits in the page a while for it), at most boardMost, then has the stand-in give way at once: a board's frames,
// kept from loading while the view is out of sight, load once it is in view. The page is told first, before it is
// asked (a version put on the board, turnUnder).
func (a *App) watchDrawn(at boardShown, first string) {
	a.dirs.watching = at
	v := a.dirs.web
	go func() {
		if first != "" {
			ctx, cancel := context.WithTimeout(context.Background(), coverMost)
			v.Page().EvalContext(ctx, first)
			cancel()
		}
		ready := false
		for end := time.Now().Add(boardMost); !ready && time.Now().Before(end); {
			ctx, cancel := context.WithTimeout(context.Background(), coverMost)
			done, err := v.Page().EvalContext(ctx, fmt.Sprintf(boardDrawn, min(time.Second, time.Until(end)).Milliseconds()))
			cancel()
			ready, _ = done.(bool)
			ready = ready && err == nil
			if !ready && err != nil {
				time.Sleep(100 * time.Millisecond) // a page not yet there to ask
			}
		}
		a.post(func() {
			if a.dirs.watching == at {
				a.giveWay(at, ready)
			}
		})
	}()
}

// reloadAfterPass has direction id's board's page load again once the round just drawn has shown it was (passedBy): its
// steps folded, its words in focus and the light down the scale passed, the still it is held by taken and the page
// loading again after them, not under them. A round drawing on it by then loads it at its own end.
func (a *App) reloadAfterPass(id string) {
	var try func()
	try = func() {
		if at := passedBy(a.dirPage(id)); time.Now().Before(at) {
			time.AfterFunc(time.Until(at), func() { a.post(try) })
			return
		}
		if !a.running(id) {
			a.reloadBoard(id)
		}
	}
	g := motion.RailLight
	time.AfterFunc(motion.FollowFor+motion.FadeIn+g.Light+g.Wait+g.Travel+g.Melt, func() { a.post(try) })
}

// passedBy is when the light down the scale for the round last drawn on p has passed (rounds): from once its words have
// come into focus, or the conversation has glided to its end, over RailLight; zero for none.
func passedBy(p *dirPage) time.Time {
	if p.done == 0 {
		return time.Time{}
	}
	at := p.doneAt.Add(motion.FollowFor + motion.FadeIn)
	if p.caught.After(at) && p.caught.Sub(p.doneAt) < 2*time.Second {
		at = p.caught
	}
	g := motion.RailLight
	return at.Add(g.Light + g.Wait + g.Travel + g.Melt)
}

// reloadBoard has direction id's board's page load again as a round ends, for the page to show what the round left
// as it first shows it, and the cover to be taken so: shown, the board is held still as it was meanwhile, standing in
// for it until it has drawn again (standIn), the page loading again once the still has come over it whole (layStill);
// one its stand-in still covered, as a first round's ending soon after its canvas came, is not held, the stand-in
// standing on. It stays as it is while the reader writes on it.
func (a *App) reloadBoard(id string) {
	v, link := a.dirs.web, a.dirs.webOf
	p := a.dirPage(id)
	if v == nil || v.IsDestroyed() || link == "" || p.link != link {
		return
	}
	shown := a.page == (page{kind: "direction", id: id}) && a.dirs.drawn == boardShown{link: link, run: p.came, gen: a.dirs.loads}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), coverMost)
		writing, _ := v.Page().EvalContext(ctx, `return !!document.activeElement?.closest('input, textarea, [contenteditable="true"]')`)
		cancel()
		if w, _ := writing.(bool); w {
			return
		}
		var held *ui.Bitmap
		if shown {
			if img, err := heldShot(v, link); err == nil {
				held = ui.NewBitmap(img)
			}
		}
		a.post(func() {
			if a.dirs.webOf != link || a.dirs.still != nil && a.dirs.stillOf == link && !a.dirs.reloaded {
				return // another board now, or its cover being taken: it loads again another time
			}
			in := time.Duration(0)
			if held != nil {
				in = motion.Freeze.Cover
				a.layStill(held, link, true, false, in)
			}
			a.dirs.loaded, a.dirs.watching, a.dirs.drawn, a.dirs.shown = "", boardShown{}, boardShown{}, boardShown{}
			a.dirs.loads++
			gen := a.dirs.loads
			time.AfterFunc(in, func() { // once the still covers the board whole: the page goes blank as it loads
				a.post(func() {
					switch {
					case a.dirs.loads == gen && a.dirs.webOf == link && !v.IsDestroyed():
						v.Page().Reload()
					case held != nil && a.dirs.still == held: // another load took its place
						a.dirs.still, a.dirs.stillOf, a.dirs.reloaded = nil, "", false
					}
				})
			})
		})
	}()
}

// boardWatch, on the board's page from its start, keeps which of its boards' frames have said they are ready for what
// they show, for boardDrawn (trieDrawn): a frame showing another page is not ready until it says so again. Its message
// may come before its frame's load, which therefore does not count; nor does a board show its page while Artideck's
// placeholder shows over it (data-board-state, as 「Opening…」 until its frame's load), unless a frame kept over it
// covers it. What shows is what of the page lies on its card, past the cut (boardCut). Once another version is put on
// the board (trieTurn, turnUnder), a board shows its page only from a page its frame was pointed at since, until every
// board in view does.
//
// While a round draws on it (drawingOnBoard), each board keeps what it shows until its next page has drawn: Artideck
// shows a board's page anew as its file changes, and a frame shows nothing, then a blank page, until its page has drawn.
// A frame Artideck takes away as its file is written, unfinished meanwhile, stays over its board until the frame it
// brings for the board has drawn, then fades away over it. A frame it points at the next page keeps its own until that
// page, loading over it out of sight, has drawn there and faded in; a while later, the page at rest, it goes to the page
// itself beneath, which shows once drawn as the one over it fades away. Any other frame it brings shows once its page
// has drawn, fading in. Each fades over Freeze.Clear; a page that does not say it drew shows boardMost on. A frame kept over
// its board lies over the board's own, its board a layer of its own meanwhile, which keeps it under what lies over the
// board on the canvas. Artideck lays its boards out with React, which takes a frame away and points it elsewhere
// through removeChild and setAttribute: these keep it.
var boardWatch = fmt.Sprintf(`(() => {
const ready = new WeakMap(), next = new WeakMap(), over = new WeakMap(), ours = new WeakSet(), held = new Set(), since = new WeakMap();
const remove = Node.prototype.removeChild, set = Element.prototype.setAttribute, swap = %d, most = %d, ease = '%s';
let turned = 0;
window.trieTurn = at => { turned = at; };
const drawing = () => document.documentElement.hasAttribute('data-trie-drawing');
const point = (f, src) => { since.set(f, Date.now()); set.call(f, 'src', src); };
const slotOf = f => f instanceof HTMLIFrameElement && f.parentElement?.matches('[data-board]') ? f.parentElement : null;
// Out of sight, a frame is clear while its page loads, which the web engine does not paint, then all but clear for two
// frames once it has drawn, which it does (paint): shown, it shows at once, rather than as the engine first paints it.
const off = '0', out = '0.001', drawn = f => f.src !== '' && ready.get(f) === f.src;
const hidden = f => f.style.opacity === off || f.style.opacity === out;
const paint = (es, then) => { if (es.some(e => e.style.opacity === off)) { for (const e of es) e.style.opacity = out; later(then); } else then(); };
const shows = (b, from = 0) => [...b.querySelectorAll('iframe')].some(f => drawn(f) && !hidden(f) && (since.get(f) || 0) >= from) &&
  ([...held].some(h => h.parentElement === b) || !b.querySelector('[data-board-state]'));
const later = fn => requestAnimationFrame(() => requestAnimationFrame(fn));
const gone = f => {
  const s = f.parentElement;
  held.delete(f);
  if (f.parentNode) remove.call(f.parentNode, f);
  if (s && ![...held].some(h => h.parentElement === s)) s.style.isolation = '';
};
const reveal = (f, fades, then) => {
  f.style.opacity = '';
  const a = fades ? f.animate([{ opacity: 0 }, { opacity: 1 }], { duration: swap, easing: ease }) : null;
  if (then) a ? a.finished.then(then, then) : then();
};
const fadeAway = f => {
  held.delete(f);
  f.animate([{ opacity: getComputedStyle(f).opacity }, { opacity: 0 }], { duration: swap, easing: ease, fill: 'forwards' })
    .finished.then(() => gone(f), () => gone(f));
};
const keep = f => {
  held.add(f); f.style.zIndex = '1'; f.style.pointerEvents = 'none'; f.parentElement.style.isolation = 'isolate';
  queueMicrotask(() => { if (!f.isConnected) held.delete(f); else if (f.parentElement.querySelector(':scope > img')) gone(f); });
};
const wait = f => { f.style.opacity = off; setTimeout(() => hidden(f) && !next.has(f) && settle(f, true), most); };
const begin = (m, src) => {
  const b = document.createElement('iframe'), n = { frame: b, src, pointed: false };
  ours.add(b);
  for (const k of ['class', 'sandbox', 'title', 'allow']) if (m.hasAttribute(k)) set.call(b, k, m.getAttribute(k));
  b.style.opacity = off; b.style.pointerEvents = 'none';
  point(b, src);
  next.set(m, n); over.set(b, m);
  m.after(b);
  setTimeout(() => next.get(m) === n && !n.pointed && settle(b, true), most);
};
const settle = (f, forced) => {
  if (!f.isConnected || held.has(f) || !forced && !drawn(f)) return;
  const m = over.get(f);
  if (m) {
    const n = next.get(m);
    if (!n || n.frame !== f || n.pointed) return;
    if (!drawn(f)) { next.delete(m); over.delete(f); gone(f); point(m, n.src); return; }
    if (!hidden(f)) return;
    paint([f], () => next.get(m) === n && !n.pointed && f.isConnected && reveal(f, true, () => setTimeout(() => {
      if (next.get(m) !== n || !m.isConnected) return;
      n.pointed = true; m.style.opacity = off; point(m, n.src);
      setTimeout(() => next.get(m) === n && settle(m, true), most);
    }, most / 8)));
    return;
  }
  const s = slotOf(f), n = next.get(f);
  if (!s || ours.has(f) || n && !n.pointed) return;
  paint(hidden(f) ? [f] : [], () => {
    if (!f.isConnected) return;
    if (hidden(f)) reveal(f, !n && ![...held].some(h => h.parentElement === s));
    if (n && next.get(f) === n) { next.delete(f); over.delete(n.frame); fadeAway(n.frame); }
    for (const h of [...held]) if (!h.isConnected) held.delete(h); else if (h.parentElement === s) fadeAway(h);
  });
};
Node.prototype.removeChild = function (f) {
  if (slotOf(f) === this && !held.has(f) && !ours.has(f)) {
    const n = next.get(f);
    if (n) {
      next.delete(f); over.delete(n.frame);
      if (drawn(n.frame) && !hidden(n.frame)) { keep(n.frame); return remove.call(this, f); }
      gone(n.frame);
    }
    if (drawing() && drawn(f) && !hidden(f)) { keep(f); return f; }
  }
  return remove.call(this, f);
};
Element.prototype.setAttribute = function (k, v) {
  if (k === 'src' && slotOf(this) && !ours.has(this) && !held.has(this)) {
    const n = next.get(this), src = String(v);
    if (n && !n.pointed) { n.src = src; if (hidden(n.frame)) point(n.frame, src); return; }
    if (!n && drawing() && drawn(this) && !hidden(this)) { begin(this, src); return; }
  }
  if (k === 'src' && this instanceof HTMLIFrameElement) since.set(this, Date.now());
  return set.call(this, k, v);
};
new MutationObserver(rs => {
  if (!drawing()) return;
  for (const r of rs) for (const x of r.addedNodes) if (x instanceof Element)
    for (const f of x instanceof HTMLIFrameElement ? [x] : x.querySelectorAll('iframe')) {
      const s = slotOf(f);
      if (s && !ours.has(f) && !held.has(f) && !hidden(f) && !s.querySelector(':scope > img')) wait(f);
    }
}).observe(document, { childList: true, subtree: true });
addEventListener('message', e => {
  if (e.data?.type !== 'ryugi:board:ready') return;
  for (const f of document.querySelectorAll('[data-board] iframe')) if (f.contentWindow === e.source) {
    ready.set(f, f.src);
    later(() => settle(f, false));
  }
});
window.trieDrawn = () => {
  const world = document.querySelector('[data-canvas-world]');
  if (!world) return false;
  const cut = parseFloat(getComputedStyle(document.documentElement).getPropertyValue('--trie-cut')) || 0;
  const boards = [...world.querySelectorAll('[data-board]')];
  const done = boards.length > 0 && boards.every(b => {
    const r = b.getBoundingClientRect();
    return r.right <= cut || r.bottom <= 0 || r.left >= innerWidth || r.top >= innerHeight || shows(b, turned);
  });
  if (done) turned = 0;
  return done;
};
})();`, motion.Freeze.Clear.Milliseconds(), boardMost.Milliseconds(), motion.EaseCSS())

// boardDrawn tells whether what shows of the board has drawn: Artideck's canvas there with its boards come, which it
// lays out after the page has loaded, and each board in view ready (boardWatch), then painted; a page that does not keep
// that, at once. It looks again every frame's time for the milliseconds it is given before it says no, so that the board
// shows as soon as it has drawn. A board with nothing on it yet shows as its time runs out (boardMost).
const boardDrawn = `
if (!window.trieDrawn) return true;
for (const end = Date.now() + %d; !window.trieDrawn(); await new Promise(r => setTimeout(r, 16))) {
  if (Date.now() > end) return false;
}
await new Promise(r => { requestAnimationFrame(() => requestAnimationFrame(r)); setTimeout(r, 200); });
return true;
`

// coverDue tells whether direction d's cover is older than what it shows (PAGES.md 方向页): the board as it was
// finalized, or, in progress, as it last changed.
func (a *App) coverDue(d *directions.Direction) bool {
	if d.Rounds == 0 || d.Shown != d.Rounds {
		return false // nothing drawn, or an earlier version on the board, which the cover is not
	}
	folder := a.dirStore().Folder(d.ID)
	fi, err := os.Stat(filepath.Join(folder, "cover.png"))
	var place *coverPlace
	raw, unplaced := os.ReadFile(filepath.Join(folder, "cover.json"))
	if unplaced == nil && json.Unmarshal(raw, &place) == nil && place != nil && place.Frame[2] > 0 {
		_, unplaced = os.Stat(filepath.Join(folder, "board.png")) // measured, the page whole is kept with it
	}
	// A cover cut while the board stood in another room (beside the floating sheet, on the window's ground) is not the
	// board as it shows now: taken again once.
	moved := place != nil && place.Frame[2] > 0 &&
		place.Inset != [4]float32{boardOwn.left, boardOwn.top, boardOwn.right, boardOwn.bottom}
	_, unpictured := os.Stat(filepath.Join(folder, "thumbs"))
	switch {
	case err != nil || unplaced != nil || moved || unpictured != nil:
		// A cover from before its place, page and boards' pictures were kept, taken again once.
		return true
	case settled(d):
		return fi.ModTime().Before(d.Final)
	}
	return fi.ModTime().Before(d.Updated)
}

// boardOut opens raw in the browser, a web address the reader's own click on a board led to; what a board's scripts
// open of themselves, and any other kind of address, goes nowhere.
func (a *App) boardOut(raw string, user bool) {
	u, err := web.ParseURL(raw, nil)
	if !user || err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Username != "" || u.Password != "" {
		return
	}
	a.post(func() { a.dirs.svc.OpenURL(u.Href()) })
}

// boardEmbed is the page that holds the canvas of the board at link, as the board's own page embeds it under
// Artideck's top bar: on the same server, the artifact's embed with the board's path as at; link itself when it does
// not parse.
func boardEmbed(link string) string {
	u, err := url.Parse(link)
	if err != nil {
		return link
	}
	return (&url.URL{Scheme: u.Scheme, Host: u.Host, Path: "/embed/" + directions.Board,
		RawQuery: url.Values{"at": {u.Path}}.Encode()}).String()
}

// sameOrigin tells whether raw is on the same server as base: its scheme, host and port.
func sameOrigin(raw, base string) bool {
	u, err1 := url.Parse(raw)
	b, err2 := url.Parse(base)
	return err1 == nil && err2 == nil && u.Scheme == b.Scheme && u.Host == b.Host
}

// cssColor is c as CSS writes it, for what the web engine paints.
func cssColor(c ui.Color) string { return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B) }

// dirEvent takes a step of r's round.
func (a *App) dirEvent(r *dirRun, e directions.Event) {
	if a.dirs.run != r {
		return
	}
	a.dirs.touches++ // the round may have drawn on its board
	r.ev = e
	if e.Model != "" && r.job.agent != directions.Codex {
		a.seeModel(e.Model) // the version its alias stands for, which the switch writes
	}
	p := a.dirPage(r.job.id)
	p.quiet = e.Quiet
	rounds := 0
	if d := a.direction(r.job.id); d != nil {
		rounds = d.Rounds
	}
	// The step, with what it acts on as the reader knows it: the reference by its name, the direction by its title on
	// the board.
	switch s := (directions.Step{Do: e.Status}); e.Status {
	case directions.Reading:
		s.What = a.refByKey(r.job.id, e.Target)
		p.doing(s, rounds > 0)
	case directions.Drawing:
		s.What = directions.BoardTitle(a.dirStore().Folder(r.job.id), e.Target)
		p.doing(s, rounds > 0)
	case directions.Writing, directions.Checking:
		p.doing(s, rounds > 0)
	}
	if e.Done {
		a.roundDone(r, e)
	}
}

// roundDone ends r: the direction keeps its session, and the round's version when it went well; what went wrong is
// said; the next round starts.
func (a *App) roundDone(r *dirRun, e directions.Event) {
	a.dirs.run = nil
	id := r.job.id
	p := a.dirPage(id)
	p.quiet = false
	store := a.dirStore()
	var again *dirJob
	if d, err := store.Get(id); err == nil {
		if e.Session != "" {
			d.Session = e.Session
		}
		now := time.Now()
		d.Updated, d.Cut, d.Pending = now, time.Time{}, nil
		if r.job.mark != "" && (e.Err == nil || errors.Is(e.Err, directions.ErrStopped)) {
			d.Told = r.job.mark // the round had the board's comments, or the reader stopped it having them
		}
		switch {
		case errors.Is(e.Err, directions.ErrNoSession):
			// The AI cleared the session: the round again in a new one, which is told what the direction is so far as
			// it starts (startJob).
			d.Session = ""
			again = &r.job
		case e.Err == nil:
			n := d.Rounds + 1
			note := directions.Note{Round: n, Kind: noteKind(r.job), Words: r.job.words, Said: e.Said, Began: r.began, At: now,
				Agent: r.job.agent, Model: cmp.Or(e.Model, r.job.model), Effort: r.job.effort, Steps: slices.Clone(p.steps)}
			p.ended = &note // drawn where it was drawn while its version is kept
			a.keepRound(id, n, note, r.job.kind == finalizeJob)
			p.status = e.Said
			a.reloadAfterPass(id) // the round's board, whatever the page made of it while it was drawn; drawn, it is the cover
		case errors.Is(e.Err, directions.ErrStopped):
			p.status = locales.DirectionStopped()
		default:
			p.status = ""
			j := r.job
			p.fail = a.roundFail(j.agent, e.Err, func() { a.enqueue(j) })
		}
		if err := store.Save(d); err != nil {
			a.fail(err.Error())
		}
		a.ensureBoard(id)
	}
	a.reloadDirs()
	if again != nil {
		a.enqueue(*again)
	}
	a.nextRound()
}

// keepRound keeps direction id's board as its round n, and only then is the round the direction's: noted as note,
// shown, and finalized when final says so. Not kept, it is not the direction's: the board stays as the round left it,
// and trying again keeps it again. The round waiting goes on after it either way.
func (a *App) keepRound(id string, n int, note directions.Note, final bool) {
	folder := a.dirStore().Folder(id)
	a.dirs.keeping = true
	a.dirs.kept.Add(1)
	go func() {
		err := directions.KeepRound(folder, n)
		a.dirs.kept.Done()
		a.post(func() {
			a.dirs.keeping = false
			a.dirPage(id).ended = nil // the direction notes it, or it is not the direction's
			d, gerr := a.dirStore().Get(id)
			switch {
			case err != nil:
				p := a.dirPage(id)
				p.fail = dirFail{title: locales.DirectionKeepFailed(), body: locales.DirectionKeepFailedBody(), retry: func() {
					p.fail = dirFail{}
					if !a.running(id) && !a.dirs.keeping {
						a.keepRound(id, n, note, final)
					}
				}}
			case gerr == nil:
				maps.DeleteFunc(a.dirs.boards, func(k dirRound, _ []directions.Drawn) bool { return k.id == id }) // kept anew
				d.Rounds, d.Shown, d.Notes = n, n, append(d.Notes, note)
				if final {
					d.Final = note.At
					a.notify(locales.DirectionsFinalized(), nil, nil)
				}
				if err := a.dirStore().Save(d); err != nil {
					a.fail(err.Error())
				}
				a.reloadDirs()
			}
			a.nextRound()
		})
	}()
}

// roundFail is what is said of a round ag drew that failed with err; retry sends it again.
func (a *App) roundFail(ag directions.Agent, err error, retry func()) dirFail {
	var limit *directions.LimitError
	name := agentName(ag)
	switch {
	case errors.Is(err, directions.ErrSignedOut):
		a.dirs.checked = false
		return dirFail{title: locales.DirectionSignedOut(name), body: signInBody(ag), retry: retry}
	case errors.As(err, &limit):
		body := locales.DirectionLimitedSoon()
		if !limit.Until.IsZero() {
			body = locales.DirectionLimitedBody(cldr(limit.Until.In(time.Local), "jm"))
		}
		return dirFail{title: locales.DirectionLimited(name), body: body}
	case errors.Is(err, directions.ErrOffline):
		title := locales.DirectionOffline()
		if ag == directions.Codex {
			title = locales.DirectionOfflineCodex()
		}
		return dirFail{title: title, body: locales.DirectionOfflineBody(), retry: retry}
	}
	return dirFail{title: locales.DirectionFailed(), body: locales.DirectionFailedBody(name, err.Error()), retry: retry}
}

// keepWaiting has the reader wait longer for direction id's quiet round.
func (a *App) keepWaiting(id string) {
	if r := a.dirs.run; r != nil && r.job.id == id && r.round != nil {
		r.round.KeepWaiting()
	}
	a.dirPage(id).quiet = false
}

// finalizeDirection names direction id name and has the AI write its description.
func (a *App) finalizeDirection(id, name string) {
	name = strings.Join(strings.Fields(name), " ")
	d, err := a.dirStore().Get(id)
	if err != nil || name == "" {
		return
	}
	d.Name, d.Updated = name, time.Now()
	if err := a.dirStore().Save(d); err != nil {
		a.fail(err.Error())
		return
	}
	a.dirPage(id).final = false
	a.reloadDirs()
	a.enqueue(dirJob{id: id, message: directions.Finalize(name), kind: finalizeJob, words: name})
}

// showRound puts round to of direction id back on the board, its notice naming the version by when it was drawn, or as
// the latest; 撤销 shows the one shown before. The notice and the scale answer at once (putShown).
func (a *App) showRound(id string, to int) {
	d, err := a.dirStore().Get(id)
	if err != nil || to < 1 || to > d.Rounds || to == d.Shown || a.running(id) || a.dirs.keeping {
		return
	}
	from, said := d.Shown, locales.DirectionShowingLatest()
	if i := slices.IndexFunc(d.Notes, func(n directions.Note) bool { return n.Round == to }); to != d.Rounds && i >= 0 {
		said = locales.DirectionShowingVersion(ago(d.Notes[i].At))
	}
	if !a.putShown(id, from, to) {
		return
	}
	a.toast.add(toastItem{text: said, onUndo: func() {
		if d, err := a.dirStore().Get(id); err != nil || d.Shown != to || a.running(id) || a.dirs.keeping {
			return // a round drawing since, or another round shown: the board is not the one this undoes
		}
		a.putShown(id, to, from)
	}})
}

// putShown has direction id show round to instead of from: noted at once, which the scale shows; its board's files
// follow once the board has been taken, held still meanwhile (swapBoard). Should a round have started by then, which
// draws on the board as it is, or the files not change, from is noted again.
func (a *App) putShown(id string, from, to int) bool {
	d, err := a.dirStore().Get(id)
	if err != nil {
		return false
	}
	d.Shown, d.Updated = to, time.Now()
	if err := a.dirStore().Save(d); err != nil {
		a.fail(err.Error())
		return false
	}
	a.reloadDirs()
	folder := a.dirStore().Folder(id)
	a.swapBoard(id, func() bool {
		d, err := a.dirStore().Get(id)
		if err != nil || d.Shown != to {
			return false
		}
		if !a.running(id) && !a.dirs.keeping {
			if err = directions.ShowRound(folder, to); err == nil {
				return true
			}
			a.fail(err.Error())
		}
		d.Shown = from
		a.dirStore().Save(d)
		a.reloadDirs()
		return false
	})
	d, err = a.dirStore().Get(id) // a board not in view changes at once, or not
	return err == nil && d.Shown == to
}

// swapBoard has direction id's board show another version, as change puts it on the board (true once it did). In view,
// the board is held still as the reader sees it, the canvas where they left it: taken now, the change waiting for it,
// as Artideck changes what its page shows of itself, unbidden (a still taken ahead may not be it). The still comes over
// the board (layStill), at once after a key, and the files change once it covers the board whole, however soon Artideck
// takes them up in place; the still gives way as it came (standIn) once every board in view shows its new page
// (turnUnder). Another version put on the board meanwhile goes on under the same still, at once, or, the
// still being taken or its files not changed yet, after the one waiting. A board not in view, not drawn yet, held still
// for its cover or as its page loads again, or not taken, changes at once.
func (a *App) swapBoard(id string, change func() bool) {
	v, link := a.dirs.web, a.dirs.webOf
	p := a.dirPage(id)
	switch {
	case v == nil || v.IsDestroyed() || link == "" || p.link != link || a.page != (page{kind: "direction", id: id}):
		change()
	case a.dirs.swaps != nil:
		a.dirs.swaps = append(a.dirs.swaps, change)
	case a.dirs.still != nil && a.dirs.stillOf == link && a.dirs.swapped:
		a.turnUnder(id, change)
	case a.dirs.still != nil || a.dirs.drawn != (boardShown{link: link, run: p.came, gen: a.dirs.loads}):
		change()
	default:
		a.dirs.swaps = []func() bool{change}
		in := motion.Freeze.Cover
		if a.kbd {
			in = 0
		}
		go func() {
			var held *ui.Bitmap
			if img, err := heldShot(v, link); err == nil {
				held = ui.NewBitmap(img)
			}
			a.post(func() {
				if held == nil || v.IsDestroyed() || a.dirs.webOf != link || a.dirs.still != nil {
					a.swapsNow()
					return
				}
				// The board stands under its still as it comes, nothing watched for it until its files change; a watch of it
				// as it was, still under way, has it give way to no one (loads).
				a.layStill(held, link, true, true, in)
				a.dirs.loads++
				a.dirs.drawn, a.dirs.shown = boardShown{}, boardShown{}
				a.dirs.watching = boardShown{link: link, run: p.came, gen: a.dirs.loads}
				time.AfterFunc(in, func() {
					a.post(func() {
						if a.dirs.still != held || v.IsDestroyed() || a.dirs.webOf != link {
							if a.dirs.still == held {
								a.dirs.still, a.dirs.stillOf, a.dirs.reloaded, a.dirs.swapped = nil, "", false, false
							}
							a.swapsNow()
							return
						}
						changes := a.dirs.swaps
						a.dirs.swaps = nil
						a.turnUnder(id, changes...)
					})
				})
			})
		}()
	}
}

// swapsNow puts on the board at once the versions waiting to be put on it (dirs.swaps), as they do without a still.
func (a *App) swapsNow() {
	changes := a.dirs.swaps
	a.dirs.swaps = nil
	for _, ch := range changes {
		ch()
	}
}

// stillFade is how the still over the board (dirs.still) comes and goes: of the still it is, coming from at over in, at
// once for in 0; going from out over Freeze.Clear, zero while it stays.
type stillFade struct {
	of      *ui.Bitmap
	at, out time.Time
	in      time.Duration
}

// layStill holds the board at link still under held, which comes over it over in (stillShows): a picture the web
// engine draws anew, a few greys crisper than the page as the screen shows it, which would show as the board changing
// were it laid over it at once.
func (a *App) layStill(held *ui.Bitmap, link string, reloaded, swapped bool, in time.Duration) {
	a.dirs.still, a.dirs.stillOf, a.dirs.reloaded, a.dirs.swapped = held, link, reloaded, swapped
	a.dirs.fade = stillFade{of: held, at: time.Now(), in: in}
}

// stillShows is how much of the still over the board shows (dirs.fade): coming evenly (ui.Linear), the way that moves
// least in any one frame, so that no frame shows the board changing by much, the still and the page under it differing
// by a few greys; whole until it goes, the same way over Freeze.Clear.
func (a *App) stillShows(c *ui.Context) float32 {
	f, o := a.dirs.fade, float32(1)
	if f.of == nil || f.of != a.dirs.still {
		return o
	}
	if k := float32(c.Now().Sub(f.at)) / float32(f.in); f.in > 0 && k < 1 { // at once for none
		o = ui.Linear(clamp32(k))
		c.AnimationFrame()
	}
	if !f.out.IsZero() {
		k := clamp32(float32(c.Now().Sub(f.out)) / float32(motion.Freeze.Clear))
		o *= 1 - ui.Linear(k)
		if k < 1 {
			c.AnimationFrame()
		}
	}
	return o
}

// turnUnder puts on direction id's board, held still for it (swapBoard), what changes put, in turn, its page told when
// (trieTurn): the still gives way once every board in view shows a page loaded since, drawn (boardDrawn), watched anew
// from now, or as boardMost runs out (standsIn). With nothing put on it, the still gives way once the board shows as it
// was, or as the turn already under way ends.
func (a *App) turnUnder(id string, changes ...func() bool) {
	at, changed := time.Now(), false // before the files change: what Artideck loads from then on is the new version
	for _, ch := range changes {
		changed = ch() || changed
	}
	a.dirs.touches++ // the board changes: a still taken before is not what it shows
	a.dirs.loads++
	a.dirs.watching, a.dirs.drawn, a.dirs.shown = boardShown{}, boardShown{}, boardShown{}
	turn := ""
	if changed {
		turn = fmt.Sprintf(`window.trieTurn && trieTurn(%d)`, at.UnixMilli())
	}
	a.watchDrawn(boardShown{link: a.dirs.webOf, run: a.dirPage(id).came, gen: a.dirs.loads}, turn)
}

// continueCut goes on with the round Trie quit in the middle of; one the AI never had goes as it was. Either goes as
// any round does: in a new session, it is told what the direction is so far (startJob).
func (a *App) continueCut(id string) {
	var pending *directions.Pending
	if d, err := a.dirStore().Get(id); err == nil {
		pending = d.Pending
		d.Cut, d.Pending = time.Time{}, nil
		a.dirStore().Save(d)
		a.reloadDirs()
	}
	if j := pending; j != nil {
		a.enqueue(dirJob{id: id, message: j.Message, kind: dirJobKind(j.Kind), words: j.Words, mark: j.Mark})
		return
	}
	message := "Trie quit in the middle of the last round. Carry on with it from where it stopped."
	if d := a.direction(id); d != nil && (d.Session == "" || a.agentFor(id) != d.DrawnBy()) && d.Rounds == 0 && d.Asked != "" {
		message = directions.Ask(d.Asked, a.refNotes(d.Refs)) // a new session, nothing drawn: what was asked, again
	}
	a.enqueue(dirJob{id: id, message: message, kind: askJob})
}

// dropCut puts the board back as its last kept round shows it, or, none kept, as it was before its first. The round cut
// short is let go of at once; the board, held still meanwhile, changes once it has been taken (swapBoard), as a version
// shown again does, unless a round has started on it by then. With none kept there is nothing to draw: it empties at
// once.
func (a *App) dropCut(id string) {
	d, err := a.dirStore().Get(id)
	if err != nil || a.dirs.keeping {
		return
	}
	folder, cut, pending := a.dirStore().Folder(id), d.Cut, d.Pending
	if d.Shown == 0 {
		if err := directions.EmptyBoard(folder); err != nil {
			a.fail(err.Error()) // the board as the round left it, still cut short
			return
		}
		a.dirPage(id).written = false
	}
	d.Cut, d.Pending = time.Time{}, nil
	a.dirStore().Save(d)
	a.reloadDirs()
	if d.Shown == 0 {
		return
	}
	shown := d.Shown
	a.swapBoard(id, func() bool {
		if a.running(id) || a.dirs.keeping {
			return false
		}
		err := directions.ShowRound(folder, shown)
		if err == nil {
			return true
		}
		a.fail(err.Error()) // the board as the round left it, still cut short
		if d, e := a.dirStore().Get(id); e == nil && d.Cut.IsZero() {
			d.Cut, d.Pending = cut, pending
			a.dirStore().Save(d)
			a.reloadDirs()
		}
		return false
	})
}

// captureCover keeps the board as it shows now as direction id's cover, when its board is the one in view: its canvas
// without what Artideck lays over it, framed on what is drawn (coverFrame). Artideck's bars, panels, toasts and
// Claude Code's cursor step aside for the picture (coverHide) while the reader sees the board held still as it was, the
// still come over it (layStill) before they do, and going after.
func (a *App) captureCover(id string) {
	v, link := a.dirs.web, a.dirPage(id).link
	if v == nil || v.IsDestroyed() || a.dirs.webOf != link || a.dirs.still != nil {
		return
	}
	path, room := filepath.Join(a.dirStore().Folder(id), "cover.png"), boardOwn
	cut := max(0, a.dirs.cut) // what of the page lies past the card's left edge: its place is kept on the card
	go func() {
		img, err := heldShot(v, link)
		if err != nil {
			return
		}
		still := ui.NewBitmap(img)
		a.post(func() { a.layStill(still, link, false, false, motion.Freeze.Cover) })
		time.Sleep(motion.Freeze.Cover + coverHold) // the still come over the board whole
		ctx, cancel := context.WithTimeout(context.Background(), coverMost)
		laid, herr := v.Page().EvalContext(ctx, coverHide)
		cancel()
		shot, err := captureBy(v, link)
		ctx, cancel = context.WithTimeout(context.Background(), coverMost)
		v.Page().EvalContext(ctx, coverShow)
		cancel()
		time.Sleep(coverHold)
		a.post(func() {
			if a.dirs.still != still {
				return
			}
			a.dirs.fade.out = time.Now() // it goes, then is let go
			time.AfterFunc(motion.Freeze.Clear, func() {
				a.post(func() {
					if a.dirs.still == still {
						a.dirs.still, a.dirs.stillOf = nil, ""
					}
				})
			})
		})
		if err != nil {
			return
		}
		place, whole := coverPlace{}, shot
		var thumbs map[string][]byte
		if herr == nil {
			shot, thumbs = coverCrop(shot, laid), boardThumbs(whole, laid)
			if m, ok := readLaid(laid); ok && m.High > 0 && m.Drawn != nil && m.Page > cut {
				f := m.frame()
				place = coverPlace{Page: [2]float32{m.Page - cut, m.High}, Inset: [4]float32{room.left, room.top, room.right, room.bottom},
					Frame: [4]float32{f.X - cut, f.Y, f.W, f.H}}
			}
		}
		// Kept only while the view still shows this board: another loaded meanwhile is not its picture.
		a.post(func() {
			if a.dirs.webOf != link {
				return
			}
			go func() {
				// The page whole, for its stand-in on a page of its size and room (boardWhole); then the cover's place,
				// read with it once the picture's file changes; one not measured is kept too, so that it is not taken
				// again for its place (coverDue). Each written whole, or not at all.
				if place.Frame[2] > 0 {
					writeWhole(filepath.Join(filepath.Dir(path), "board.png"), whole)
				}
				// The boards' pictures, for what the rounds drew (boardPicture); their folder made with none, so that the
				// cover is not taken again for them (coverDue).
				if dir := filepath.Dir(path); os.MkdirAll(filepath.Join(dir, "thumbs"), 0o755) == nil {
					for board, pic := range thumbs {
						if to := directions.Thumb(dir, board); to != "" {
							writeWhole(to, pic)
						}
					}
				}
				raw, _ := json.Marshal(place)
				writeWhole(strings.TrimSuffix(path, ".png")+".json", raw)
				if writeWhole(path, shot) == nil {
					a.post(func() {}) // read again in the next build, by its file's time (directionCover)
				}
			}()
		})
	}()
}

// writeWhole writes data to path through a file beside it, which takes its place once written: a reader never finds it
// half written.
func writeWhole(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+"-*")
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(f.Name(), path)
	}
	if err != nil {
		os.Remove(f.Name())
	}
	return err
}

// directionCover is direction id's cover, read in the background the first time it is wanted, and again once its file
// changes, the one read before shown meanwhile; nil until the first is read, and for none.
func (a *App) directionCover(c *ui.Context, id string) *ui.Bitmap {
	path := filepath.Join(a.dirStore().Folder(id), "cover.png")
	fi, err := os.Stat(path)
	if err != nil {
		return nil
	}
	cv := a.dirs.covers[id]
	if cv != nil && (cv.reading || cv.at.Equal(fi.ModTime())) {
		return cv.bmp
	}
	was := cv
	cv = &dirCover{reading: true}
	if was != nil {
		cv.bmp, cv.place = was.bmp, was.place
	}
	a.dirs.covers[id] = cv
	at := fi.ModTime()
	go func() {
		data, err := os.ReadFile(path)
		var place *coverPlace
		if raw, err := os.ReadFile(strings.TrimSuffix(path, ".png") + ".json"); err == nil && json.Unmarshal(raw, &place) != nil {
			place = nil
		}
		var bmp *ui.Bitmap
		switch {
		case err != nil:
		case place == nil || place.Inset != [4]float32{boardOwn.left, boardOwn.top, boardOwn.right, boardOwn.bottom}:
			// Cut while the board stood on the window's ground, before it is taken again (coverDue): its ground
			// shows as the card's.
			if img := decodeAny(data); img != nil {
				bmp = ui.NewBitmap(liftGround(img))
			}
		default:
			bmp, _ = ui.DecodeBitmapScaled(data, 800)
		}
		a.post(func() {
			if bmp != nil {
				cv.bmp, cv.place = bmp, place
			}
			cv.reading, cv.at = false, at
		})
	}()
	return nil
}

// liftGround is img with the window's ground, which old covers were cut on, in the card's surface colour, within a
// step of it either way, so that it does not show as a dark patch on the card.
func liftGround(img image.Image) *image.RGBA {
	b := img.Bounds()
	out := image.NewRGBA(b)
	draw.Draw(out, b, img, b.Min, draw.Src)
	near := func(v, to uint8) bool { return v >= to-2 && v <= to+2 }
	g, sf := theme.Window, theme.Surface
	for i := 0; i+3 < len(out.Pix); i += 4 {
		if near(out.Pix[i], g.R) && near(out.Pix[i+1], g.G) && near(out.Pix[i+2], g.B) && out.Pix[i+3] == 255 {
			out.Pix[i], out.Pix[i+1], out.Pix[i+2] = sf.R, sf.G, sf.B
		}
	}
	return out
}

// boardWhole is direction id's board's page as it showed whole, its tools stepped aside, when its cover was cut from
// it (captureCover), at the page's own pixels: read in the background, for one direction at a time, the one read before
// shown meanwhile; nil until read, and for none.
func (a *App) boardWhole(id string) *ui.Bitmap {
	path := filepath.Join(a.dirStore().Folder(id), "board.png")
	fi, err := os.Stat(path)
	if err != nil {
		return nil
	}
	w := &a.dirs.whole
	if w.id == id && (w.reading || w.at.Equal(fi.ModTime())) {
		return w.bmp
	}
	if w.id != id {
		w.bmp = nil
	}
	w.id, w.reading = id, true
	at := fi.ModTime()
	go func() {
		data, err := os.ReadFile(path)
		var bmp *ui.Bitmap
		if err == nil {
			bmp, _ = ui.DecodeBitmap(data)
		}
		a.post(func() {
			if w.id == id {
				w.bmp, w.reading, w.at = cmp.Or(bmp, w.bmp), false, at
			}
		})
	}()
	return w.bmp
}

// coverPlaceOf is where direction id's cover, as read, was cut from its board's page; nil when that is not known.
func (a *App) coverPlaceOf(id string) *coverPlace {
	if cv := a.dirs.covers[id]; cv != nil {
		return cv.place
	}
	return nil
}

// coverMost is the longest a board's page may take over a step of its cover, as one that has left the window would:
// past it the cover is given up and the board shown as it is.
const coverMost = 2 * time.Second

// boardShot is the board's page in v, at link, as it shows now, read off the main thread (explore.SnapshotWebView), so
// that the app's frames do not wait on it; an error past coverMost.
func boardShot(v *mygo.WebView, link string) (image.Image, error) {
	u, err := url.Parse(link)
	if err != nil {
		return nil, err
	}
	return explore.SnapshotWebView(v, u.Scheme+"://"+u.Host+"/", coverMost)
}

// captureBy is v's page at link as PNG, taken and encoded off the main thread (boardShot).
func captureBy(v *mygo.WebView, link string) ([]byte, error) {
	img, err := boardShot(v, link)
	if err != nil {
		return nil, err
	}
	var b bytes.Buffer
	err = png.Encode(&b, img)
	return b.Bytes(), err
}

// coverHold is how long a board is held still before what lies over it steps aside for its cover, and after it is
// back: a frame for the still to show, and one for the page to show it again.
// ponytail: a fixed wait; a signal from the frame that painted the still, if it ever shows late.
const coverHold = 120 * time.Millisecond

// coverHide hides what Artideck lays over a board on the canvas's own page (boardEmbed), the whole of the view: its
// bars, panels, toasts and Claude Code's cursor, all but the names of the boards and of their groups; and the words
// the canvas cuts off at its edge, a note or a name half in view. Once the page shows that, it gives, in the page's
// points, the page's width, the canvas, which is the room the page fits what is drawn in (boardStyle), and what is
// drawn on it: what shows of the boards, and the notes and names whole in view; and where each board on the page is,
// for its picture (boardThumbs). Null for a page not laid out as Artideck's canvas is.
const coverHide = `
const world = document.querySelector('[data-canvas-world]');
const w = innerWidth, h = innerHeight;
const room = world ? world.parentElement.getBoundingClientRect() : {left: 0, top: 0, right: w, bottom: h};
const L = Math.max(room.left, 0), T = Math.max(room.top, 0), R = Math.min(room.right, w), B = Math.min(room.bottom, h);
let x0 = Infinity, y0 = Infinity, x1 = -Infinity, y1 = -Infinity;
for (const e of world ? [...world.children, ...document.querySelectorAll('[data-board-label], [data-group-label]')] : []) {
	const r = e.getBoundingClientRect();
	const l = Math.max(r.left, L), t = Math.max(r.top, T), rt = Math.min(r.right, R), b = Math.min(r.bottom, B);
	if (e.getAttribute('role') === 'status' || rt <= l || b <= t) continue;
	if (!e.hasAttribute('data-board') && (l > r.left || t > r.top || rt < r.right || b < r.bottom)) {
		e.setAttribute('data-trie-cut', '');
		continue;
	}
	x0 = Math.min(x0, l); y0 = Math.min(y0, t); x1 = Math.max(x1, rt); y1 = Math.max(y1, b);
}
const keep = ['board-label', 'group-label'].map(k => ':not([data-chrome="' + k + '"])').join('');
const s = document.createElement('style');
s.id = 'trie-cover';
s.textContent = '[data-chrome]' + keep + ', [data-canvas-world] > [role="status"], [data-trie-cut] { visibility: hidden !important; }';
document.head.append(s);
await new Promise(r => { requestAnimationFrame(() => requestAnimationFrame(r)); setTimeout(r, 200); });
if (!world) return null;
const boards = [...world.querySelectorAll('[data-board]')].map(b => {
	const r = b.getBoundingClientRect();
	return {id: b.getAttribute('data-board'), rect: [r.left, r.top, r.width, r.height]};
});
return {page: w, high: h, canvas: [L, T, R - L, B - T], drawn: x0 < x1 ? [x0, y0, x1 - x0, y1 - y0] : null, boards};
`

// coverShow brings back what coverHide hid, once the page shows it.
const coverShow = `
document.getElementById('trie-cover')?.remove();
for (const e of document.querySelectorAll('[data-trie-cut]')) e.removeAttribute('data-trie-cut');
await new Promise(r => { requestAnimationFrame(() => requestAnimationFrame(r)); setTimeout(r, 200); });
return true;
`

// coverCrop is shot, a capture of a board's page, cut to coverFrame from what coverHide measured in the page; shot as
// it is where that measured nothing.
func coverCrop(shot []byte, laid any) []byte {
	m, ok := readLaid(laid)
	img := decodeAny(shot)
	if !ok || img == nil {
		return shot
	}
	f := m.frame()
	b := img.Bounds()
	k := float32(b.Dx()) / m.Page // the capture's pixels to the page's points
	r := image.Rect(int(f.X*k), int(f.Y*k), int((f.X+f.W)*k), int((f.Y+f.H)*k)).Add(b.Min).Intersect(b)
	sub, ok := img.(interface {
		SubImage(image.Rectangle) image.Image
	})
	var out bytes.Buffer
	if r.Empty() || !ok || png.Encode(&out, sub.SubImage(r)) != nil {
		return shot
	}
	return out.Bytes()
}

// coverLaid is what coverHide measured in a board's page, in its points: its width and height, its canvas and what is
// drawn on it, nil for nothing; and each board, by its id, where it is on the page.
type coverLaid struct {
	Page   float32     `json:"page"`
	High   float32     `json:"high"`
	Canvas [4]float32  `json:"canvas"`
	Drawn  *[4]float32 `json:"drawn"`
	Boards []struct {
		ID   string     `json:"id"`
		Rect [4]float32 `json:"rect"`
	} `json:"boards"`
}

// thumbW and thumbH are a board's picture in what a round drew (boardPicture); it is kept at twice that, for a
// screen of two pixels a point.
const thumbW, thumbH = 48, 64

// boardThumbs are the pictures of the boards on a board's page, shot a capture of it as coverHide measured it (laid),
// by their ids, as PNG: each the top of its board as wide as the board, or as tall where it is wider than thumbW to
// thumbH, about its middle, at twice the picture's size at most. A board whose top does not show whole on the canvas,
// or shows smaller than the picture, has none.
func boardThumbs(shot []byte, laid any) map[string][]byte {
	m, ok := readLaid(laid)
	img := decodeAny(shot)
	if !ok || img == nil {
		return nil
	}
	b := img.Bounds()
	k := float32(b.Dx()) / m.Page // the capture's pixels to the page's points
	cv := m.Canvas
	room := image.Rect(int(cv[0]*k), int(cv[1]*k), int((cv[0]+cv[2])*k), int((cv[1]+cv[3])*k)).Add(b.Min).Intersect(b)
	out := map[string][]byte{}
	for _, bd := range m.Boards {
		x, y, w, h := bd.Rect[0], bd.Rect[1], bd.Rect[2], bd.Rect[3]
		cw := min(w, h*thumbW/thumbH)
		at := image.Rect(int((x+(w-cw)/2)*k), int(y*k), int((x+(w+cw)/2)*k), int((y+cw*thumbH/thumbW)*k)).Add(b.Min)
		if bd.ID == "" || at.Dx() < thumbW || !at.In(room) {
			continue
		}
		pic := image.NewRGBA(image.Rect(0, 0, min(at.Dx(), 2*thumbW), min(at.Dy(), 2*thumbH)))
		xdraw.CatmullRom.Scale(pic, pic.Bounds(), img, at, xdraw.Src, nil)
		var buf bytes.Buffer
		if png.Encode(&buf, pic) == nil {
			out[bd.ID] = buf.Bytes()
		}
	}
	return out
}

// readLaid is what coverHide gave, as it measured a page laid out as Artideck's canvas.
func readLaid(laid any) (m coverLaid, ok bool) {
	raw, _ := json.Marshal(laid)
	err := json.Unmarshal(raw, &m) // before m is returned: Go leaves the order of a return's operands open
	return m, err == nil && m.Page > 0
}

// frame is the part of the page the cover is cut from (coverFrame).
func (m coverLaid) frame() ui.Rect {
	var drawn ui.Rect
	if m.Drawn != nil {
		drawn = ui.Rect{X: m.Drawn[0], Y: m.Drawn[1], W: m.Drawn[2], H: m.Drawn[3]}
	}
	return coverFrame(ui.Rect{X: m.Canvas[0], Y: m.Canvas[1], W: m.Canvas[2], H: m.Canvas[3]}, drawn)
}

// coverMargin is the room a cover leaves around what is drawn on its board.
const coverMargin = 24

// coverFrame is the part of a board's canvas its cover shows, at previewRatio as the 方向 tab shows it: the least
// that holds what is drawn and coverMargin around it, about its middle; where the canvas is too small for that, as
// much as it holds, from the top of what is drawn down. It lies in the canvas, and is the whole canvas when nothing is
// drawn.
func coverFrame(canvas, drawn ui.Rect) ui.Rect {
	if drawn.W <= 0 || drawn.H <= 0 {
		return canvas
	}
	in := ui.Rect{X: drawn.X - coverMargin, Y: drawn.Y - coverMargin, W: drawn.W + 2*coverMargin, H: drawn.H + 2*coverMargin}
	w := min(max(in.W, in.H*previewRatio), canvas.W, canvas.H*previewRatio)
	r := ui.Rect{X: in.X + (in.W-w)/2, Y: in.Y, W: w, H: w / previewRatio}
	if r.H > in.H {
		r.Y -= (r.H - in.H) / 2
	}
	r.X = max(canvas.X, min(r.X, canvas.X+canvas.W-r.W))
	r.Y = max(canvas.Y, min(r.Y, canvas.Y+canvas.H-r.H))
	return r
}

// lookAtBoard asks Artideck, when the board of direction id changed since it last looked, what the reader chose there,
// which the replies show (keepChoices); and whether they left comments or choices for the AI, told in a round when they
// did (heardBoard). It looks at most every second while the page shows; for the AI only while no round of it runs and
// the AI it goes to is ready.
func (a *App) lookAtBoard(c *ui.Context, id string) {
	p := a.dirPage(id)
	now := c.Now()
	c.After(time.Second)
	if p.link == "" || p.looking || now.Before(p.nextLook) || !a.dirs.checked || !boardReady(a.dirs.tools) {
		return
	}
	p.nextLook = now.Add(time.Second)
	folder, tools := a.dirStore().Folder(id), a.dirs.tools
	changed := directions.BoardChanged(folder)
	// Its rounds change with what is drawn, a round drawn under another closing it: looked at once a round of it is not
	// drawing on it, rather than at each of its writes.
	drawn := changed
	if fi, err := os.Stat(filepath.Join(directions.BoardFolder(folder), "canvas.json")); err == nil && fi.ModTime().After(drawn) &&
		!a.running(id) {
		drawn = fi.ModTime()
	}
	tell := changed.After(p.seen) && a.tellsAI(id)
	if !tell && !drawn.After(p.boardSeen) {
		return
	}
	p.looking = true
	go func() {
		ch, asked, cerr := readChoices(tools, folder)
		mark, err := "", error(nil)
		if tell {
			mark, err = directions.Feedback(context.Background(), tools, folder)
		}
		a.post(func() {
			p.looking = false
			if cerr == nil {
				p.boardSeen = drawn
				a.keepChoices(id, ch, asked)
			}
			if tell {
				a.heardBoard(id, changed, mark, err)
			}
		})
	}()
}

// tellsAI tells whether what the reader left on direction id's board may go to the AI now: no round of it runs, and the
// AI it goes to is ready.
func (a *App) tellsAI(id string) bool {
	return !a.running(id) && a.dirs.checked && a.dirs.tools.Problem(a.agentFor(id)) == directions.Ready
}

// heardBoard tells direction id's AI in a round what the reader left for it on the board, as Artideck marked it (mark,
// read as the board changed at changed; err when it could not be read): comments or choices not told before.
func (a *App) heardBoard(id string, changed time.Time, mark string, err error) {
	p := a.dirPage(id)
	d, gerr := a.dirStore().Get(id)
	// Not read, or a round of it began meanwhile, or a note about one stands: the change is looked at again.
	if err != nil || gerr != nil || changed.Before(p.seen) || a.running(id) || p.fail.title != "" || !d.Cut.IsZero() || a.waitingFor(id) {
		return
	}
	p.seen = changed
	if mark == "" || mark == d.Told {
		return
	}
	a.enqueue(dirJob{id: id, message: directions.FeedbackRound(), kind: feedbackJob, mark: mark})
}

// readChoices asks Artideck, off the window's thread, what the reader chose on the board in folder, and gives when it
// asked.
func readChoices(tools directions.Tools, folder string) (directions.Choices, time.Time, error) {
	asked := time.Now()
	ch, err := directions.ReadChoices(context.Background(), tools, folder)
	return ch, asked, err
}

// boardChoices are what the reader chose on direction id's board, as last told: read from its folder the first time
// they are wanted, before Artideck is asked.
func (a *App) boardChoices(id string) directions.Choices {
	p := a.dirPage(id)
	if !p.boardRead {
		p.board, p.boardRead = directions.KeptChoices(a.dirStore().Folder(id)), true
	}
	return p.board
}

// keepChoices has the replies show the choices on direction id's board as Artideck told them (read), asked at asked,
// unless they show what it told since; kept in its folder when that changes what is kept (Merge).
func (a *App) keepChoices(id string, read directions.Choices, asked time.Time) {
	p := a.dirPage(id)
	was := a.boardChoices(id)
	if asked.Before(p.boardAt) {
		return
	}
	p.boardAt = asked
	if p.handing != "" && !p.submitting && !p.handedAt.IsZero() && !asked.Before(p.handedAt) && !read.Rounds[p.handing].Submitted.IsZero() {
		p.handing = "" // submitted: what Artideck tells shows it
	}
	now := was.Merge(read)
	before, _ := json.Marshal(was)
	after, _ := json.Marshal(now)
	if bytes.Equal(before, after) {
		return
	}
	p.board = now
	// Kept one after another, as they were told: an older one never lands over a newer one.
	folder, prev, done := a.dirStore().Folder(id), p.keeping, make(chan struct{})
	p.keeping = done
	go func() {
		defer close(done)
		if prev != nil {
			<-prev
		}
		directions.KeepChoices(folder, now)
	}()
}

// chooseBoard chooses board in choice group group of direction id's board, as the reader does on the board itself:
// shown chosen at once (picking), until Artideck has it. It is the reader's click on the board's own radio for it, in
// the board's page, so that Artideck keeps it as the reader's choice, as it keeps one made there; with the page not
// showing this direction's board, the command line chooses it, which Artideck keeps as the agent's. The choices made
// go to Artideck one after another, in the order they were made, and each counts as made once Artideck tells it as the
// reader's choice, not as the board it recommends. Artideck not taking one, or not telling it, the reply shows the
// choice as it was, the bottom notice says so, and a round to be handed over with it is not.
func (a *App) chooseBoard(id, group, board string) {
	p := a.dirPage(id)
	if p.picking == nil {
		p.picking, p.picks = map[string]string{}, map[string]int{}
	}
	p.picking[group] = board
	p.picks[group]++
	pick := p.picks[group]
	tools, folder := a.dirs.tools, a.dirStore().Folder(id)
	var view *mygo.WebView
	link := p.link
	if v := a.dirs.web; v != nil && !v.IsDestroyed() && link != "" && a.dirs.webOf == link {
		view = v
	}
	prev, done := p.choosing, make(chan struct{})
	p.choosing = done
	go func() {
		defer close(done)
		if prev != nil {
			<-prev // the one made before it, gone to Artideck first
		}
		kept := func(ch directions.Choices) bool { g := ch.Groups[group]; return g.Board == board && !g.Recommended }
		var inPage bool
		var err error
		if view != nil && directions.BoardInChoiceGroup(folder, group, board) {
			inPage, err = chooseInPage(view, boardEmbed(link), board)
		}
		// Fall back only if the page reports that it did not click. If the call failed, the click may have reached it.
		if !inPage && err == nil {
			err = directions.Choose(context.Background(), tools, folder, group, board)
		}
		ch, asked, cerr := readChoices(tools, folder)
		for i := 0; inPage && i < 6 && (cerr != nil || !kept(ch)); i++ {
			time.Sleep(250 * time.Millisecond)
			ch, asked, cerr = readChoices(tools, folder)
		}
		switch {
		case cerr == nil && kept(ch):
			err = nil // The choice was confirmed even if the click's reply did not reach us.
		case err == nil && cerr != nil:
			err = cerr
		case err == nil:
			err = errors.New("the board did not confirm the choice")
		}
		a.post(func() {
			latest := p.picks[group] == pick
			if latest {
				delete(p.picking, group)
			}
			if cerr == nil {
				a.keepChoices(id, ch, asked)
			}
			if err != nil && !latest {
				return // another chosen since: that one says how it went
			}
			if err != nil {
				log.Printf("direction %s: choose %s in %s: %v", id, board, group, err)
				a.notify(locales.DirectionBoardRefused(), nil, nil)
				if !p.submitting {
					p.handing = ""
				}
				return
			}
			a.submitChosen(id)
		})
	}()
}

// chooseInPage clicks the radio in the expected embed. The web view can still be showing the previous direction.
// An Eval error leaves the outcome uncertain, so the caller can confirm it without issuing another write.
func chooseInPage(v *mygo.WebView, embed, board string) (bool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), coverMost)
	defer cancel()
	got, err := v.Page().EvalContext(ctx, chooseRadio(embed, board))
	clicked, _ := got.(bool)
	return clicked || err != nil, err
}

func chooseRadio(embed, board string) string {
	wanted, _ := json.Marshal(embed)
	label, _ := json.Marshal(board)
	return fmt.Sprintf(`(() => {
		const wanted = new URL(%s), current = new URL(location.href), at = wanted.searchParams.get('at');
		// Artideck redirects the named embed to the board's canonical ID.
		if (!at || current.origin !== wanted.origin || current.searchParams.get('at') !== at ||
			(current.pathname !== wanted.pathname && current.pathname !== '/embed' + at)) return false;
		const r = document.querySelector('[data-choice-radio="' + CSS.escape(%s) + '"]');
		if (!r || r.disabled) return false;
		if (r.getAttribute('aria-checked') !== 'true') r.click();
		return true;
	})();`, wanted, label)
}

// handOver submits round of direction id's board, as its 提交 bar does: what the reader chose there goes to the AI, which
// draws the next round, as for a round submitted on the board. The reply shows it handed over at once (handing); it
// goes once the choices made from the replies have (submitChosen).
func (a *App) handOver(id, round string) {
	p := a.dirPage(id)
	if round == "" || p.handing != "" {
		return
	}
	p.handing, p.handedAt = round, time.Time{}
	a.submitChosen(id)
}

// submitChosen submits the round of direction id's board being handed over from its replies (handing), once no choice
// made from them is on its way to Artideck: what goes is what was chosen. Submitted, the AI is told in a round
// (heardBoard); Artideck not taking it, the reply shows the round as it was, and the bottom notice says so.
func (a *App) submitChosen(id string) {
	p := a.dirPage(id)
	if p.handing == "" || p.submitting || len(p.picking) > 0 {
		return
	}
	p.submitting = true
	round, tools, folder := p.handing, a.dirs.tools, a.dirStore().Folder(id)
	go func() {
		err := directions.Submit(context.Background(), tools, folder, round)
		changed := directions.BoardChanged(folder)
		ch, asked, cerr := readChoices(tools, folder)
		a.post(func() {
			p.submitting, p.handedAt = false, asked
			if err != nil {
				log.Printf("direction %s: submit %s: %v", id, round, err)
				p.handing = ""
				a.notify(locales.DirectionBoardRefused(), nil, nil)
				return
			}
			if cerr == nil {
				a.keepChoices(id, ch, asked)
			}
			if !a.tellsAI(id) {
				return
			}
			// The AI is told now, whatever the page does meanwhile: a look at the board begun before it was submitted
			// read it as it was, and the page left looks no more (lookAtBoard). Told twice, it goes once (heardBoard).
			go func() {
				mark, err := directions.Feedback(context.Background(), tools, folder)
				a.post(func() { a.heardBoard(id, changed, mark, err) })
			}()
		})
	}()
}

// noteKind is what asked for j's round, as its note keeps it.
func noteKind(j dirJob) string {
	switch {
	case j.kind == feedbackJob:
		return directions.NoteBoard
	case j.kind == finalizeJob:
		return directions.NoteFinal
	case j.words == "":
		return directions.NoteCarry
	}
	return ""
}

// renameDirection names direction id name, as its top band was changed; Esc in it keeps the old name.
func (a *App) renameDirection(id, name string) {
	a.dirPage(id).renaming = false
	name = strings.Join(strings.Fields(name), " ")
	d, err := a.dirStore().Get(id)
	if err != nil || name == "" || name == d.Name {
		return
	}
	d.Name, d.Updated = name, time.Now()
	if err := a.dirStore().Save(d); err != nil {
		a.fail(err.Error())
		return
	}
	a.reloadDirs()
}

// drawing tells whether direction id is being drawn: its round under way, or the version that round drew being kept
// (keepRound). It cannot be deleted meanwhile (deleteDirection).
func (a *App) drawing(id string) bool {
	if r := a.dirs.run; r != nil && r.job.id == id {
		return true
	}
	p := a.dirs.pages[id]
	return p != nil && p.ended != nil
}

// jobAt is a round waiting, with its place in a snapshot of its line.
type jobAt struct {
	job           dirJob
	before, after []dirJob
}

func takeJobs(q *[]dirJob, id string) (out []jobAt) {
	var order []dirJob
	for i, j := range *q {
		if j.id == id {
			if order == nil {
				order = slices.Clone(*q)
			}
			out = append(out, jobAt{j, order[:i], order[i+1:]})
		}
	}
	*q = slices.DeleteFunc(*q, func(j dirJob) bool { return j.id == id })
	return out
}

// putJobs restores the order relative to jobs still waiting, ahead of jobs added meanwhile.
func putJobs(q *[]dirJob, js []jobAt) {
	for _, j := range js {
		at := 0
		for _, earlier := range j.before {
			at = max(at, slices.Index(*q, earlier)+1)
		}
		for _, next := range j.after {
			if i := slices.Index(*q, next); i >= 0 {
				at = i
				break
			}
		}
		*q = slices.Insert(*q, at, j.job)
	}
}

// deleteDirection deletes direction id at once, unasked (PAGES.md 方向 删除): its folder goes to the bin
// (directions.Store.Delete), its rounds waiting leave their lines, and the index closes up over its row (listMove), the
// row after it, else the one before, shown in its place when it was the one shown. Deleted on its own page, the page
// goes back to the 方向 tab, going as it showed (gone). Its notice offers 撤销, which puts it back where it stood with its
// rounds waiting, shown again when it was, wherever the reader is; once 撤销 is gone, ⌘Z with it, its folder is removed
// for good. Being drawn, it stays (drawing).
func (a *App) deleteDirection(c *ui.Context, id string) {
	d := a.direction(id)
	if d == nil || a.drawing(id) {
		return
	}
	store := a.dirStore()
	if err := store.Delete(id); err != nil {
		a.fail(err.Error())
		return
	}
	going, done := a.dirGroups() // as the index has them, before it changes
	order := slices.Concat(going, done)
	inside := a.page == (page{kind: "direction", id: id})
	shown := inside || a.peekDirection(order) == d
	queued, held := takeJobs(&a.dirs.queue, id), takeJobs(&a.dirs.waiting, id)
	if a.dirs.openFor == id {
		a.dirs.openFor = ""
	}
	a.reloadDirs()
	if shown {
		next := ""
		if at := slices.Index(order, d); at+1 < len(order) {
			next = order[at+1].ID
		} else if at > 0 {
			next = order[at-1].ID
		}
		a.dirs.peek = next
		if a.kbd {
			a.dirs.focus = next
		}
	}
	if inside {
		a.dirs.gone = d
		a.goTo(c, page{kind: "directions"}, motion.Back, nil)
	}
	kept := false // put back, or not to be removed for good
	a.toast.add(toastItem{text: locales.DirectionDeleted(d.Name), onUndo: func() {
		kept = true // one not put back stays in the bin until Trie opens again
		if err := store.Restore(id); err != nil {
			a.fail(err.Error())
			return
		}
		putJobs(&a.dirs.queue, queued)
		putJobs(&a.dirs.waiting, held)
		a.reloadDirs()
		if shown {
			a.dirs.peek = id
			if a.kbd {
				a.dirs.focus = id
			}
		}
		a.nextRound()
	}, onEnd: func() {
		if a.dirs.gone == d {
			a.dirs.gone = nil
		}
		if !kept {
			delete(a.dirs.pages, id)
			delete(a.dirs.covers, id)
			prefix := filepath.Join(store.Folder(id), "thumbs") + string(filepath.Separator)
			maps.DeleteFunc(a.dirs.thumbs, func(path string, _ *dirThumb) bool { return strings.HasPrefix(path, prefix) })
			go store.Purge(id)
		}
	}})
}

// deleteItem is 删除 in a menu of direction id's (DESIGN.md 菜单), in the danger colour as 取消订阅 is: it deletes the
// direction at once (deleteDirection). While it is drawn it cannot, and says why where it is pointed at and read out:
// the tip on what holds it, as MyGo gives a disabled element none.
func (a *App) deleteItem(c *ui.Context, m ui.MenuParts, id string) {
	if !a.drawing(id) {
		if a.menuItem(c, m.Item(), locales.DirectionDelete(), true, "").Clicked() {
			a.deleteDirection(c, id)
		}
		return
	}
	hold := ui.Column(c.Key("delete")).FillWidth()
	hold.Children(func() {
		a.menuItem(c, m.Item(), locales.DirectionDelete(), true, "").Disabled(true).Description(locales.DirectionDeleteDrawing())
	})
	a.tip(c, hold, locales.DirectionDeleteDrawing(), false)
}

// directionKeys: ⌘\ folds or unfolds the sheet; Esc stops the round under way, else leaves.
func (a *App) directionKeys(c *ui.Context, id string) {
	// Held, a key does what it did once: its repeats are taken, to do nothing.
	if c.Shortcut(ui.Cmd, ui.KeyBackslash) {
		if a.noting(id) == "" && !c.ShortcutRepeated() { // a note keeps the sheet open
			a.foldSheet(!a.sheetFolded(id))
		}
		return
	}
	if !c.Shortcut(0, ui.KeyEscape) || c.ShortcutRepeated() {
		return
	}
	if a.running(id) {
		a.stopDirection(id)
		return
	}
	a.back(c)
}
