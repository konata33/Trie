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

// Feedback is a mark of what the board in folder holds for Claude Code: the comments waiting on it and the rounds the
// reader submitted. It changes as either does; "" when there is nothing. It reads a preview, which marks nothing read:
// Claude Code reads the comments whole itself, and answers them.
func Feedback(ctx context.Context, t Tools, folder string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, t.Artideck, "comment", "list", "--artifact", Board, "--sections", "all",
		"--format", "json", "--project-dir", folder)
	cmd.Dir = folder
	cmd.Env = t.Env()
	cmd.WaitDelay = waitDelay
	out, err := cmd.Output()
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
// for boards in none, and the boards in the order the group lists them.
type Drawn struct {
	Question string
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
	} `json:"groups"`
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
	add := func(question, recommend string, ids []string) {
		d := asked{Drawn: Drawn{Question: question}}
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
		add(now.Groups[g].Title, now.Groups[g].Recommend, now.Groups[g].Boards)
	}
	rest := slices.SortedFunc(maps.Keys(now.Boards), func(i, j string) int {
		bi, bj := now.Boards[i], now.Boards[j]
		return cmp.Or(cmp.Compare(bi.Y, bj.Y), cmp.Compare(bi.X, bj.X), strings.Compare(i, j))
	})
	add("", "", rest)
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
