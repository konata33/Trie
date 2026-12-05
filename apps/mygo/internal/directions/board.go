package directions

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// BoardFolder is where Artideck keeps the board of the direction in folder.
func BoardFolder(folder string) string {
	return filepath.Join(folder, ".artideck", "artifacts", "artboard", "direction")
}

// BoardWritten tells whether the board of the direction in folder has its canvas: Claude Code writes it as it draws
// the first round; until then Artideck's page only says the board has none.
func BoardWritten(folder string) bool {
	_, err := os.Stat(filepath.Join(BoardFolder(folder), "canvas.json"))
	return err == nil
}

// StartBoard starts Artideck's server for the direction in folder when it is not running, and gives the board's local
// link. Trie starts it before each round: stopping a round ends what the round started, and the server is everyone's.
func StartBoard(ctx context.Context, t Tools, folder string) (string, error) {
	if err := Mark(folder); err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, t.Artideck, "start", "--background", "--no-open", "--project-dir", folder,
		"--artifact", Board, "--format", "json")
	cmd.Dir = folder
	cmd.Env = t.Env()
	cmd.WaitDelay = waitDelay
	out, err := cmd.Output()
	if link := startLink(out); link != "" {
		return link, nil
	}
	if err != nil {
		return "", fmt.Errorf("artideck start: %w", err)
	}
	return "", errors.New("artideck start gave no link")
}

// startLink is the local link in artideck start's JSON, "" for none: one on this Mac, over http, as the board's web view
// may show nothing else.
func startLink(out []byte) string {
	for _, l := range bytes.Split(out, []byte("\n")) {
		var r struct {
			Data struct {
				URL      string `json:"url"`
				LocalURL string `json:"localUrl"`
			} `json:"data"`
		}
		if json.Unmarshal(bytes.TrimSpace(l), &r) != nil {
			continue
		}
		for _, link := range []string{r.Data.LocalURL, r.Data.URL} {
			if onThisMac(link) {
				return link
			}
		}
	}
	return ""
}

// onThisMac tells whether link is an http address on this Mac: localhost, or a loopback address.
func onThisMac(link string) bool {
	u, err := url.Parse(link)
	if err != nil || u.Scheme != "http" && u.Scheme != "https" {
		return false
	}
	host := u.Hostname()
	ip := net.ParseIP(host)
	return host == "localhost" || ip != nil && ip.IsLoopback()
}

// BoardChanged is when the reader last commented or chose on the board in folder: the server keeps both in files of
// the board's, whose change Trie looks for before asking Artideck what changed.
func BoardChanged(folder string) time.Time {
	var at time.Time
	board := BoardFolder(folder)
	note := func(p string) {
		if fi, err := os.Stat(p); err == nil && fi.ModTime().After(at) {
			at = fi.ModTime()
		}
	}
	note(filepath.Join(board, "comments.json"))
	filepath.WalkDir(filepath.Join(board, ".state"), func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			note(p)
		}
		return nil
	})
	return at
}

// comment runs artideck comment's command args on the board in folder, answering in JSON, and gives what it printed.
func comment(ctx context.Context, t Tools, folder string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	args = append(append([]string{"comment"}, args...), "--artifact", Board, "--format", "json", "--project-dir", folder)
	cmd := exec.CommandContext(ctx, t.Artideck, args...)
	cmd.Dir = folder
	cmd.Env = t.Env()
	cmd.WaitDelay = waitDelay
	return cmd.Output()
}

// Feedback is a mark of what the board in folder holds for Claude Code: the comments waiting on it and the rounds the
// reader submitted. It changes as either does; "" when there is nothing. It reads a preview, which marks nothing read:
// Claude Code reads the comments whole itself, and answers them.
func Feedback(ctx context.Context, t Tools, folder string) (string, error) {
	// A page holds 10 of each by default: a direction past its tenth round would hide the one submitted last.
	out, err := comment(ctx, t, folder, "list", "--sections", "all", "--limit", "100")
	mark, ok := feedbackMark(out)
	switch {
	case !ok && err != nil:
		return "", fmt.Errorf("artideck comment list: %w", err)
	case !ok:
		return "", errors.New("artideck comment list gave no answer")
	}
	return mark, nil
}

// feedbackMark is the mark of artideck comment list's JSON; false when it holds none, or says the listing failed.
func feedbackMark(out []byte) (string, bool) {
	for _, l := range bytes.Split(out, []byte("\n")) {
		var r struct {
			Data struct {
				Sections struct {
					Threads struct {
						Items []struct {
							ID           string `json:"id"`
							WaitingOn    string `json:"waitingOn"`
							MessageCount int    `json:"messageCount"`
						} `json:"items"`
						Summary struct {
							WaitingOnAgent int `json:"waitingOnAgent"`
						} `json:"summary"`
					} `json:"threads"`
					Rounds struct {
						Items []struct {
							ID    string `json:"id"`
							State string `json:"state"`
						} `json:"items"`
					} `json:"rounds"`
				} `json:"sections"`
			} `json:"data"`
			Command string `json:"command"`
			Outcome string `json:"outcome"`
		}
		if json.Unmarshal(bytes.TrimSpace(l), &r) != nil || r.Command != "comment.list" {
			continue
		}
		if r.Outcome != "" && r.Outcome != "success" {
			return "", false
		}
		var parts []string
		th := r.Data.Sections.Threads
		for _, it := range th.Items {
			if it.WaitingOn == "agent" {
				parts = append(parts, it.ID+":"+strconv.Itoa(it.MessageCount))
			}
		}
		if len(parts) == 0 && th.Summary.WaitingOnAgent > 0 {
			parts = append(parts, "threads:"+strconv.Itoa(th.Summary.WaitingOnAgent))
		}
		for _, rd := range r.Data.Sections.Rounds.Items {
			if rd.State == "submitted" {
				parts = append(parts, "round:"+rd.ID)
			}
		}
		slices.Sort(parts)
		return strings.Join(parts, ","), true
	}
	return "", false
}

// Choices are what the reader chose on the board of a direction, as Artideck tells it (ReadChoices): each choice
// group's choice, by the group's id, and each of the board's rounds, by its id.
type Choices struct {
	Groups map[string]Choice     `json:"groups,omitempty"`
	Rounds map[string]BoardRound `json:"rounds,omitempty"`
}

// Choice is a choice group's: the board's round it is in; the board chosen, "" for none; and whether that is the one the
// group recommends, standing in for the reader's choice as they made none.
type Choice struct {
	Round       string `json:"round"`
	Board       string `json:"board,omitempty"`
	Recommended bool   `json:"recommended,omitempty"`
}

// BoardRound is a round of the board's: whether the reader can choose in it and submit it (Artideck's open: the last
// round of its page, not submitted), and when it was submitted, zero while it is not.
type BoardRound struct {
	Open      bool      `json:"open,omitempty"`
	Submitted time.Time `json:"submitted,omitzero"`
}

// ReadChoices asks Artideck what the reader chose on the board in folder: every choice group and round it has.
func ReadChoices(ctx context.Context, t Tools, folder string) (Choices, error) {
	out, err := comment(ctx, t, folder, "list", "--sections", "groups,rounds", "--all", "--limit", "100")
	ch, ok := choicesOf(out)
	switch {
	case !ok && err != nil:
		return Choices{}, fmt.Errorf("artideck comment list: %w", err)
	case !ok:
		return Choices{}, errors.New("artideck comment list gave no answer")
	}
	return ch, nil
}

// choicesOf is the Choices in artideck comment list's JSON of groups and rounds; false when it holds none, or says the
// listing failed.
func choicesOf(out []byte) (Choices, bool) {
	for _, l := range bytes.Split(out, []byte("\n")) {
		var r struct {
			Data struct {
				Sections struct {
					Groups struct {
						Items []struct {
							ID               string `json:"id"`
							Kind             string `json:"kind"`
							Round            string `json:"round"`
							Choice           string `json:"choice"`
							ByRecommendation bool   `json:"byRecommendation"`
						} `json:"items"`
					} `json:"groups"`
					Rounds struct {
						Items []struct {
							ID        string    `json:"id"`
							State     string    `json:"state"`
							Submitted time.Time `json:"submitted"`
						} `json:"items"`
					} `json:"rounds"`
				} `json:"sections"`
			} `json:"data"`
			Command string `json:"command"`
			Outcome string `json:"outcome"`
		}
		if json.Unmarshal(bytes.TrimSpace(l), &r) != nil || r.Command != "comment.list" {
			continue
		}
		if r.Outcome != "" && r.Outcome != "success" {
			return Choices{}, false
		}
		ch := Choices{Groups: map[string]Choice{}, Rounds: map[string]BoardRound{}}
		for _, g := range r.Data.Sections.Groups.Items {
			if g.Kind == "choose" {
				ch.Groups[g.ID] = Choice{Round: g.Round, Board: g.Choice, Recommended: g.ByRecommendation}
			}
		}
		for _, rd := range r.Data.Sections.Rounds.Items {
			ch.Rounds[rd.ID] = BoardRound{Open: rd.State == "open", Submitted: rd.Submitted}
		}
		return ch, true
	}
	return Choices{}, false
}

// Merge is c, the choices as kept, brought up to date with read, as Artideck tells them now. A group whose round was
// submitted keeps the choice it was submitted with while that submission stands: what was handed to the AI. Groups and
// rounds gone from the board stay as they were, closed.
func (c Choices) Merge(read Choices) Choices {
	out := Choices{Groups: maps.Clone(c.Groups), Rounds: map[string]BoardRound{}}
	if out.Groups == nil {
		out.Groups = map[string]Choice{}
	}
	for id, r := range c.Rounds {
		r.Open = false
		out.Rounds[id] = r
	}
	maps.Copy(out.Rounds, read.Rounds)
	for id, g := range read.Groups {
		was, kept := c.Groups[id]
		if then := c.Rounds[g.Round].Submitted; kept && was.Round == g.Round && !then.IsZero() && then.Equal(read.Rounds[g.Round].Submitted) {
			continue
		}
		out.Groups[id] = g
	}
	return out
}

// choicesFile is where a direction's folder keeps the reader's choices on its board as last told (KeepChoices).
const choicesFile = "choices.json"

// KeptChoices are the choices kept in the direction's folder (KeepChoices); none when there are none.
func KeptChoices(folder string) Choices {
	var c Choices
	data, err := os.ReadFile(filepath.Join(folder, choicesFile))
	if err != nil || json.Unmarshal(data, &c) != nil {
		return Choices{}
	}
	return c
}

// KeepChoices keeps c in the direction's folder, for when Artideck cannot be asked: written whole, or not at all.
func KeepChoices(folder string, c Choices) error {
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(folder, choicesFile+".*")
	if err != nil {
		return err
	}
	_, err = tmp.Write(append(data, '\n'))
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), filepath.Join(folder, choicesFile))
	}
	if err != nil {
		os.Remove(tmp.Name())
	}
	return err
}

// Choose chooses board in choice group group on the board in folder, as the reader does on it.
func Choose(ctx context.Context, t Tools, folder, group, board string) error {
	return commentDone(comment(ctx, t, folder, "choose", "--group", group, "--board", board))
}

// Submit submits round of the board in folder, its choices and comments for the AI, as the reader does on its 提交 bar.
func Submit(ctx context.Context, t Tools, folder, round string) error {
	return commentDone(comment(ctx, t, folder, "submit", "--round", round))
}

// commentDone is what an artideck comment command that changes the board ended with, out what it printed and err how it
// exited: nil once it says it succeeded, else what it says went wrong.
func commentDone(out []byte, err error) error {
	for _, l := range bytes.Split(out, []byte("\n")) {
		var r struct {
			Outcome string `json:"outcome"`
			Error   struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(bytes.TrimSpace(l), &r) != nil || r.Outcome == "" {
			continue
		}
		if r.Outcome == "success" {
			return nil
		}
		return fmt.Errorf("artideck comment: %s", cmp.Or(r.Error.Message, r.Outcome))
	}
	if err != nil {
		return fmt.Errorf("artideck comment: %w", err)
	}
	return errors.New("artideck comment gave no answer")
}

// Thumb is where the direction in folder keeps the picture of board, its top as the board last showed it (the app
// takes it with the cover); "" for a board whose id names no file.
func Thumb(folder, board string) string {
	if board == "" || board[0] == '.' || strings.ContainsAny(board, `/\`) {
		return ""
	}
	return filepath.Join(folder, "thumbs", board+".png")
}

// The files of a board a round's version keeps: the board's own, not the server's comments and state.
var versioned = []string{"canvas.json", "pages", "assets"}

// KeepRound keeps the board in folder as round n shows it: copied whole beside the rounds kept, then put in its place.
func KeepRound(folder string, n int) error {
	rounds := filepath.Dir(roundFolder(folder, n))
	if err := os.MkdirAll(rounds, 0o755); err != nil {
		return err
	}
	staged, err := os.MkdirTemp(rounds, ".keep-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(staged)
	if err := copyBoard(BoardFolder(folder), staged); err != nil {
		return err
	}
	to := roundFolder(folder, n)
	if err := os.RemoveAll(to); err != nil {
		return err
	}
	return os.Rename(staged, to)
}

// ShowRound puts round n's board back on the board in folder; the rounds after it stay kept. The round is copied whole
// beside the rounds first and only then takes the board's place: a copy that fails leaves the board as it was.
func ShowRound(folder string, n int) error {
	from := roundFolder(folder, n)
	if _, err := os.Stat(from); err != nil {
		return err
	}
	staged, err := os.MkdirTemp(filepath.Dir(from), ".show-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(staged)
	if err := copyBoard(from, staged); err != nil {
		return err
	}
	return putBoard(BoardFolder(folder), staged)
}

// EmptyBoard takes the board in folder back to nothing drawn, as before its first round.
func EmptyBoard(folder string) error {
	staged, err := os.MkdirTemp(folder, ".empty-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(staged)
	return putBoard(BoardFolder(folder), staged)
}

// putBoard has the versioned files in staged take the place of board's, on the same disk: board's own are moved
// aside first, and put back should one not move.
func putBoard(board, staged string) error {
	if err := os.MkdirAll(board, 0o755); err != nil {
		return err
	}
	aside, err := os.MkdirTemp(staged, ".was-")
	if err != nil {
		return err
	}
	var moved []string
	back := func() {
		for _, name := range moved {
			os.RemoveAll(filepath.Join(board, name))
			os.Rename(filepath.Join(aside, name), filepath.Join(board, name))
		}
	}
	for _, name := range versioned {
		if _, err := os.Lstat(filepath.Join(board, name)); err != nil {
			continue
		}
		if err := os.Rename(filepath.Join(board, name), filepath.Join(aside, name)); err != nil {
			back()
			return err
		}
		moved = append(moved, name)
	}
	for _, name := range versioned {
		if _, err := os.Lstat(filepath.Join(staged, name)); err != nil {
			continue
		}
		if err := os.Rename(filepath.Join(staged, name), filepath.Join(board, name)); err != nil {
			back()
			return err
		}
	}
	return nil
}

func roundFolder(folder string, n int) string {
	return filepath.Join(folder, "rounds", fmt.Sprintf("%03d", n))
}

// Drawn is a question a round asked on its board, with the boards it drew anew for it: the title of their group, ""
// for boards in none; the group's id on the canvas, and whether the reader chooses one of its boards there (Choose); and
// the boards in the order the group lists them.
type Drawn struct {
	Question string
	Group    string
	Choose   bool
	Boards   []DrawnBoard
}

// DrawnBoard is a board a round drew anew: its id on the canvas, its title, and whether its group recommends it.
type DrawnBoard struct {
	ID, Title   string
	Recommended bool
}

// keptCanvas is the boards and groups of round n's kept board in folder, as its canvas has them.
type keptCanvas struct {
	Boards map[string]struct {
		Title string  `json:"title"`
		File  string  `json:"file"`
		X     float64 `json:"x"`
		Y     float64 `json:"y"`
	} `json:"boards"`
	Groups map[string]struct {
		Title     string   `json:"title"`
		Boards    []string `json:"boards"`
		Recommend string   `json:"recommend"`
		Choose    bool     `json:"choose"`
	} `json:"groups"`
}

// BoardInChoiceGroup checks that the canvas assigns the radio for board unambiguously to group. The embed's radio IDs
// name boards alone, so shared boards must be chosen through the group-addressed command instead.
func BoardInChoiceGroup(folder, group, board string) bool {
	data, err := os.ReadFile(filepath.Join(BoardFolder(folder), "canvas.json"))
	var cv keptCanvas
	if err != nil || json.Unmarshal(data, &cv) != nil {
		return false
	}
	wanted := cv.Groups[group]
	if _, exists := cv.Boards[board]; !exists || !wanted.Choose || !slices.Contains(wanted.Boards, board) {
		return false
	}
	for id, g := range cv.Groups {
		if id != group && g.Choose && slices.Contains(g.Boards, board) {
			return false
		}
	}
	return true
}

// BoardTitle is the title of the board whose page is file on the board of the direction in folder, as its canvas has
// it now; file is as a round names it, from the folder or the root. "" for a file that is no board's yet, as a page
// written before the canvas lists it.
func BoardTitle(folder, file string) string {
	var cv keptCanvas
	data, err := os.ReadFile(filepath.Join(BoardFolder(folder), "canvas.json"))
	if err != nil || json.Unmarshal(data, &cv) != nil {
		return ""
	}
	if filepath.IsAbs(file) {
		file, _ = filepath.Rel(BoardFolder(folder), file)
	} else if _, rest, ok := strings.Cut(filepath.ToSlash(file), "artboard/direction/"); ok {
		file = rest
	}
	for _, b := range cv.Boards {
		if b.File == filepath.ToSlash(file) {
			return b.Title
		}
	}
	return ""
}

func readKept(folder string, n int) (keptCanvas, error) {
	var cv keptCanvas
	data, err := os.ReadFile(filepath.Join(roundFolder(folder, n), "canvas.json"))
	if err == nil {
		err = json.Unmarshal(data, &cv)
	}
	return cv, err
}

// RoundBoards is what round n of the direction in folder drew anew, as its kept board has it beside round n-1's: the
// boards that one did not have, by the questions their groups ask, the question whose first board stands highest
// first, then the leftmost. Nil when the round drew none, or when a kept board cannot be read.
func RoundBoards(folder string, n int) []Drawn {
	now, err := readKept(folder, n)
	if err != nil {
		return nil
	}
	var before keptCanvas
	if n > 1 {
		if before, err = readKept(folder, n-1); err != nil {
			return nil
		}
	}
	type asked struct {
		Drawn
		x, y float64
	}
	var out []asked
	taken := map[string]bool{}
	add := func(group, question, recommend string, choose bool, ids []string) {
		d := asked{Drawn: Drawn{Question: question, Group: group, Choose: choose}}
		for _, id := range ids {
			b, has := now.Boards[id]
			if _, had := before.Boards[id]; !has || had || taken[id] {
				continue
			}
			if len(d.Boards) == 0 {
				d.x, d.y = b.X, b.Y
			}
			taken[id] = true
			d.Boards = append(d.Boards, DrawnBoard{ID: id, Title: cmp.Or(b.Title, id), Recommended: id == recommend})
		}
		if len(d.Boards) > 0 {
			out = append(out, d)
		}
	}
	for _, g := range slices.Sorted(maps.Keys(now.Groups)) {
		add(g, now.Groups[g].Title, now.Groups[g].Recommend, now.Groups[g].Choose, now.Groups[g].Boards)
	}
	rest := slices.SortedFunc(maps.Keys(now.Boards), func(i, j string) int {
		bi, bj := now.Boards[i], now.Boards[j]
		return cmp.Or(cmp.Compare(bi.Y, bj.Y), cmp.Compare(bi.X, bj.X), strings.Compare(i, j))
	})
	add("", "", "", false, rest)
	slices.SortStableFunc(out, func(p, q asked) int { return cmp.Or(cmp.Compare(p.y, q.y), cmp.Compare(p.x, q.x)) })
	var drawn []Drawn
	for _, d := range out {
		drawn = append(drawn, d.Drawn)
	}
	return drawn
}

// copyBoard copies the versioned files of the board in from to to.
func copyBoard(from, to string) error {
	for _, name := range versioned {
		src := filepath.Join(from, name)
		if _, err := os.Stat(src); errors.Is(err, fs.ErrNotExist) {
			continue
		}
		err := filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			rel, _ := filepath.Rel(from, p)
			dst := filepath.Join(to, rel)
			if d.IsDir() {
				return os.MkdirAll(dst, 0o755)
			}
			data, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
				return err
			}
			return os.WriteFile(dst, data, 0o644)
		})
		if err != nil {
			return err
		}
	}
	return nil
}
