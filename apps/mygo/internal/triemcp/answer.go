package triemcp

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"image"
	"io/fs"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"trie/internal/packstore"
)

// Item is one thing an agent may read in Trie: one of the reader's favourites, the page open in Trie, or one read
// earlier while Trie has been running.
type Item struct {
	ID   string // the library's article id
	Name string // its title, or its work's name
	// Shape is packstore.ShapeWork or ShapeArticle: as its page reads, or before it is read, a gallery's entry a work.
	Shape     string
	Category  string    // website, brand, motion or type-in-use, by its Explore door; "" for an article of none
	From      string    // its gallery or publication
	Page      string    // its page's address
	Favorited time.Time // when it was marked; zero when the library did not record it
	Favorite  bool
	Open      bool // it is the page open in Trie
	// Shown is, for the page open, the packstore.SourceKey of the picture shown large or on its work's stage; "" for
	// none. At is the share of that picture's height the window has in its middle, for a whole page that scrolls.
	Shown string
	At    float64
}

// Key is the id an agent knows the item by: fav-… for a favourite, page-… for another, both of one hash, so that an id
// an agent was given reads the item whichever it is now; dir-… for a direction.
func (it Item) Key() string {
	if it.Shape == packstore.ShapeDirection {
		return "dir-" + hash(it.ID)
	}
	if it.Favorite {
		return "fav-" + hash(it.ID)
	}
	return "page-" + hash(it.ID)
}

func hash(id string) string {
	sum := sha1.Sum([]byte(id))
	return hex.EncodeToString(sum[:4])
}

// keyHash is the hash an id an agent gives (fav-1a2b3c4d, page-1a2b3c4d) stands for; false for anything else.
func keyHash(t string) (string, bool) {
	t = strings.ToLower(strings.TrimSpace(t))
	for _, prefix := range []string{"fav-", "page-", "dir-"} {
		if h, ok := strings.CutPrefix(t, prefix); ok && len(h) == 8 && strings.Trim(h, "0123456789abcdef") == "" {
			return h, true
		}
	}
	return "", false
}

// Prepared is an item made ready to read: its files, those its manifest names, and the manifest.
type Prepared struct {
	Files    fs.FS
	Manifest packstore.Manifest
	once     sync.Once
	colours  []shade // its palette, measured the first time it is read
}

// Files are an item's files held in memory, by their slash-separated names: an fs.FS of files alone.
type Files map[string][]byte

func (f Files) Open(name string) (fs.File, error) {
	data, ok := f[name]
	if !ok || !fs.ValidPath(name) {
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
	}
	return &heldFile{Reader: bytes.NewReader(data), name: path.Base(name)}, nil
}

// heldFile is one of Files open: read from memory, its own fs.FileInfo.
type heldFile struct {
	*bytes.Reader
	name string
}

func (f *heldFile) Stat() (fs.FileInfo, error) { return f, nil }
func (f *heldFile) Close() error               { return nil }
func (f *heldFile) Name() string               { return f.name }
func (f *heldFile) Mode() fs.FileMode          { return 0o444 }
func (f *heldFile) ModTime() time.Time         { return time.Time{} }
func (f *heldFile) IsDir() bool                { return false }
func (f *heldFile) Sys() any                   { return nil }

// Outcome is how preparing one item stands: Ready, failed with Err (why, as an agent is told), or neither while Trie is
// still at it.
type Outcome struct {
	Ready *Prepared
	Err   error
}

// Library is what the app gives its reader's agents. Each method may be called off the window's thread.
type Library interface {
	// Items are the reader's favourites, newest first by when they were marked, those of no recorded date last; then
	// the page open in Trie and the items read this session, when they are not favourites. An error says why there
	// are none to give, as an agent is told.
	Items(ctx context.Context) ([]Item, error)
	// Text is the text Trie keeps of item id, its code too, as plain text; "" for none. A find reads it only for a word
	// an item's name, source and address lack.
	Text(id string) string
	// Cover is the first picture the library holds of item id, whole; nil for none.
	Cover(id string) image.Image
	// Prepare makes items ready to read, waiting at most until ctx ends, and gives how each stands, in their order.
	Prepare(ctx context.Context, ids []string) []Outcome
}

// Server answers agents' calls in the app, from its Library.
type Server struct {
	lib    Library
	mu     sync.Mutex
	covers map[string][]shade // the palettes of items' first pictures, by item
}

// NewServer answers from lib.
func NewServer(lib Library) *Server { return &Server{lib: lib, covers: map[string][]shade{}} }

// Answer is the reply to one call of tool, its arguments as the agent gave them.
func (s *Server) Answer(ctx context.Context, tool string, args json.RawMessage) *mcp.CallToolResult {
	if len(args) == 0 || string(args) == "null" {
		args = json.RawMessage("{}")
	}
	switch tool {
	case findName:
		var in findIn
		if err := json.Unmarshal(args, &in); err != nil {
			return failure("The arguments of %s cannot be read: %v", tool, err)
		}
		return s.find(ctx, in)
	case readName:
		var in readIn
		if err := json.Unmarshal(args, &in); err != nil {
			return failure("The arguments of %s cannot be read: %v", tool, err)
		}
		return s.read(ctx, in)
	}
	return failure("Trie has no tool %q.", tool)
}

// cover is the palette of item id's first picture, measured once a session; an item of no picture yet is looked at
// again the next time, so that its picture is measured once the library holds it.
// ponytail: kept for every item a find lists, a few colours each; forget them if libraries grow to thousands.
func (s *Server) cover(id string) []shade {
	s.mu.Lock()
	cs, ok := s.covers[id]
	s.mu.Unlock()
	if ok {
		return cs
	}
	if img := s.lib.Cover(id); img != nil && !img.Bounds().Empty() {
		cs = byArea(sample(img, sampleEdge, 1, nil))
	}
	if len(cs) > 0 {
		s.mu.Lock()
		s.covers[id] = cs
		s.mu.Unlock()
	}
	return cs
}
