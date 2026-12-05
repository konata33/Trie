// Package directions keeps the reader's directions (PAGES.md 方向): a folder each in the library, the Artideck board
// they are drawn on, and the reader's own Claude Code or Codex drawing them (HANDOFF.md 在 Trie 里新建方向). Trie runs
// no AI service of its own: a round is the reader's Claude Code or Codex, signed in as they signed it in, working in
// the folder.
package directions

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Board is the artifact a direction is drawn on, in its own folder.
const Board = "artboard/direction"

// Description is the file finalizing a direction leaves in its folder: its colours, type, spacing, shapes, motion and
// what not to do.
const Description = "DESIGN.md"

// Agent is an AI that draws directions: the reader's own, on this Mac. "" is Claude Code, as is any other value.
type Agent string

const (
	Claude Agent = "claude"
	Codex  Agent = "codex"
)

// Name is the agent's product name.
func (a Agent) Name() string {
	if a == Codex {
		return "Codex"
	}
	return "Claude Code"
}

// Ref is one of a direction's references: an article or work of the library. What the direction takes of it is the
// reader's words' to say (System).
type Ref struct {
	ID    string    `json:"id"` // the library's article id
	Added time.Time `json:"added"`
}

// Direction is one of the reader's directions, as its folder keeps it.
type Direction struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Asked is what the reader first asked for, the words that made it.
	Asked   string    `json:"asked,omitempty"`
	Created time.Time `json:"created"`
	Updated time.Time `json:"updated"`
	// Final is when it was last finalized; zero while it is in progress.
	Final time.Time `json:"final,omitzero"`
	Refs  []Ref     `json:"refs,omitempty"`
	// Session is the session drawing it, "" before its first round; Agent is the AI it is a session of, "" for Claude
	// Code (DrawnBy).
	Session string `json:"session,omitempty"`
	Agent   Agent  `json:"agent,omitempty"`
	// Model and Effort are what its next round draws with, Agent drawing it (Options); "" for the reader's last choice
	// for that AI.
	Model  string `json:"model,omitempty"`
	Effort string `json:"effort,omitempty"`
	// Rounds are the rounds drawn; Shown is the one the board shows, which going back a round lowers.
	Rounds int `json:"rounds"`
	Shown  int `json:"shown"`
	// Cut is when the round Trie quit in the middle of began; zero when none was cut short.
	Cut time.Time `json:"cut,omitzero"`
	// Pending is that round's message when Trie quit before the AI had it, to send as it was on going on; nil for none.
	Pending *Pending `json:"pending,omitempty"`
	// Told is the board's feedback (Feedback's mark) last told to the AI, so that the same comments and choices are
	// told once, Trie reopened or not.
	Told string `json:"told,omitempty"`
	// Notes are the rounds drawn, the first first: what each was asked and what the AI said of it.
	Notes []Note `json:"notes,omitempty"`
}

// DrawnBy is the AI whose session Session is: Claude Code for the directions drawn before there was a choice.
func (d *Direction) DrawnBy() Agent {
	if d.Agent == Codex {
		return Codex
	}
	return Claude
}

// Pending is a round's message the AI never had: what it says, the reader's words that asked for it, what kind of
// round it is, as the app counts them, and the board's comments it tells.
type Pending struct {
	Message string `json:"message"`
	Words   string `json:"words,omitempty"`
	Kind    int    `json:"kind,omitempty"`
	Mark    string `json:"mark,omitempty"`
}

// Note is a round as the direction keeps it: what asked for it, and the AI's words to the reader once it was drawn.
type Note struct {
	Round int `json:"round"`
	// Kind is what asked for it: "" the reader's Words, NoteBoard the board's comments and choices, NoteFinal
	// finalizing, NoteCarry going on with a round Trie quit in the middle of.
	Kind  string `json:"kind,omitempty"`
	Words string `json:"words,omitempty"`
	Said  string `json:"said,omitempty"`
	// Began is when the round began, zero for a round noted without it; At is when it was drawn.
	Began time.Time `json:"began,omitzero"`
	At    time.Time `json:"at"`
	// Agent is the AI that drew it, Model the model it drew with as the AI named it (Event.Model), and Effort the
	// reasoning effort it was asked for; "" for a round noted without them.
	Agent  Agent  `json:"agent,omitempty"`
	Model  string `json:"model,omitempty"`
	Effort string `json:"effort,omitempty"`
	// Steps are the steps it took, in order; none for a round noted without them.
	Steps []Step `json:"steps,omitempty"`
}

// Step is a step a round took, as the reader is told it: what it did, and what it did it to, a reference's name or a
// board's title, "" when that is not known.
type Step struct {
	Do   Status `json:"do"`
	What string `json:"what,omitempty"`
}

// What a round can be asked by, besides the reader's words (Note.Kind).
const (
	NoteBoard = "board"
	NoteFinal = "final"
	NoteCarry = "carry"
)

// Key is the id the reader's agents know the direction by (HANDOFF.md 方向).
func (d *Direction) Key() string { return "dir-" + d.ID }

// IDOf is the direction an agent's id (dir-…) stands for; false for anything else.
func IDOf(key string) (string, bool) {
	id, ok := strings.CutPrefix(strings.ToLower(strings.TrimSpace(key)), "dir-")
	return id, ok && validID(id)
}

// validID tells an id New could have made: 8 hex digits, which no path can be made of.
func validID(id string) bool {
	return len(id) == 8 && strings.Trim(id, "0123456789abcdef") == ""
}

// Store keeps a library's directions, a folder each in its directions folder.
type Store struct{ dir string }

// Open is the store of the library in libDir. Nothing is made until a direction is.
func Open(libDir string) *Store { return &Store{dir: filepath.Join(libDir, "directions")} }

// Folder is direction id's folder.
func (s *Store) Folder(id string) string { return filepath.Join(s.dir, id) }

const record = "direction.json"

// ErrNoDirection is what reading a direction no folder holds gives.
var ErrNoDirection = errors.New("no such direction")

// New makes a direction named name of refs, at now: its folder and its record.
func (s *Store) New(name string, refs []Ref, now time.Time) (*Direction, error) {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		return nil, err
	}
	d := &Direction{ID: hex.EncodeToString(b[:]), Name: name, Created: now, Updated: now, Refs: refs}
	if err := Mark(s.Folder(d.ID)); err != nil {
		return nil, err
	}
	return d, s.Save(d)
}

// Mark makes folder a project of its own for Artideck, which takes a folder's project to be the nearest folder above
// it that holds .git: a library kept inside a repository (a copy under a project's folder) would otherwise give the
// direction's board to the repository, and every direction's board would be the same one. An empty .git is enough;
// it is no repository, and needs no git.
func Mark(folder string) error {
	return os.MkdirAll(filepath.Join(folder, ".git"), 0o755)
}

// Save writes d's record whole, or leaves the one before.
func (s *Store) Save(d *Direction) error {
	if !validID(d.ID) {
		return fmt.Errorf("directions: bad id %q", d.ID)
	}
	data, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return err
	}
	dir := s.Folder(d.ID)
	tmp, err := os.CreateTemp(dir, record+".*")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(append(data, '\n')); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return os.Rename(tmp.Name(), filepath.Join(dir, record))
}

// Get reads direction id.
func (s *Store) Get(id string) (*Direction, error) {
	if !validID(id) {
		return nil, ErrNoDirection
	}
	data, err := os.ReadFile(filepath.Join(s.Folder(id), record))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNoDirection
	}
	if err != nil {
		return nil, err
	}
	var d Direction
	if err := json.Unmarshal(data, &d); err != nil {
		return nil, err
	}
	d.ID = id // the folder's, whatever the record says
	return &d, nil
}

// List is every direction, the last changed first. A folder without a record it can read is passed over, as is the bin
// the deleted wait in.
func (s *Store) List() ([]*Direction, error) {
	ents, err := os.ReadDir(s.dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []*Direction
	for _, e := range ents {
		if !e.IsDir() || !validID(e.Name()) {
			continue
		}
		if d, err := s.Get(e.Name()); err == nil {
			out = append(out, d)
		}
	}
	slices.SortStableFunc(out, func(x, y *Direction) int { return y.Updated.Compare(x.Updated) })
	return out, nil
}

// bin is the folder among the directions' that a deleted direction waits in, whole, until it is put back (Restore) or
// removed for good (Purge): named as no direction can be, so that List and Get pass it over.
const bin = ".deleted"

// Delete puts direction id's folder in the bin.
func (s *Store) Delete(id string) error {
	if !validID(id) {
		return ErrNoDirection
	}
	if err := os.MkdirAll(filepath.Join(s.dir, bin), 0o755); err != nil {
		return err
	}
	return os.Rename(s.Folder(id), filepath.Join(s.dir, bin, id))
}

// Restore puts direction id back from the bin, as it was deleted. A folder made at its place since, without its
// record, as Artideck starting for it as it was deleted makes one (Mark), is no direction: it gives way.
func (s *Store) Restore(id string) error {
	if !validID(id) {
		return ErrNoDirection
	}
	if _, err := s.Get(id); errors.Is(err, ErrNoDirection) {
		os.RemoveAll(s.Folder(id))
	}
	return os.Rename(filepath.Join(s.dir, bin, id), s.Folder(id))
}

// Purge removes direction id from the bin for good, and any folder made at its place since without its record.
func (s *Store) Purge(id string) error {
	if !validID(id) {
		return ErrNoDirection
	}
	if _, err := s.Get(id); errors.Is(err, ErrNoDirection) {
		os.RemoveAll(s.Folder(id))
	}
	return os.RemoveAll(filepath.Join(s.dir, bin, id))
}

// PurgeAll empties the bin: what is left in it was deleted as Trie last ran, never put back.
func (s *Store) PurgeAll() error { return os.RemoveAll(filepath.Join(s.dir, bin)) }
