// Package packstore is what the pack writer and the agent interface (Trie mcp) share about the material Trie prepares
// for an agent (HANDOFF.md): its manifest, which names its files, and writing files whole, into a file beside them and
// renamed over them, so that a reader never sees half of one.
package packstore

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"math/rand/v2"
	"os"
	"path/filepath"
)

// ManifestVersion is the manifest's format.
const ManifestVersion = 1

// The two shapes a pack has.
const (
	ShapeWork    = "work"
	ShapeArticle = "article"
	// ShapeDirection is a direction the reader finalized in Trie: its description and the board chosen.
	ShapeDirection = "direction"
)

// Manifest is a pack's manifest.json: what it holds, for the agent interface to hand out.
type Manifest struct {
	Version int `json:"version"`
	// Shape is ShapeWork or ShapeArticle; Category what it is about (website, brand, motion, type-in-use): a work's, or an
	// article's in one of Explore's doors; "" for any other article.
	Shape    string `json:"shape"`
	Category string `json:"category,omitempty"`
	Name     string `json:"name"`
	// Source is the page the reader had open; From the gallery's or publication's name; Site a work's own site.
	Source    string   `json:"source"`
	From      string   `json:"from,omitempty"`
	Site      string   `json:"site,omitempty"`
	Authors   []string `json:"authors,omitempty"`
	Designer  string   `json:"designer,omitempty"`
	Published string   `json:"published,omitempty"`
	Captured  string   `json:"captured"`
	Facts     []Fact   `json:"facts,omitempty"`
	// Words are a work's gallery's words when short; longer ones are in Text.
	Words       string    `json:"words,omitempty"`
	Text        *Text     `json:"text,omitempty"`
	Pictures    []Picture `json:"pictures,omitempty"`
	Films       []Film    `json:"films,omitempty"`
	Embeds      []Link    `json:"embeds,omitempty"`
	Interactive []Link    `json:"interactive,omitempty"`
	Missing     []Missing `json:"missing,omitempty"`
}

// Fact is one of a work's facts, labelled in English (Palette, Typefaces…).
type Fact struct {
	Label  string   `json:"label"`
	Values []string `json:"values"`
}

// Text is the pack's text.md and how long it is, in characters.
type Text struct {
	File  string `json:"file"`
	Chars int    `json:"chars"`
}

// Picture is a picture of the pack: one file, or a whole page cut into screens from the top.
type Picture struct {
	ID    string   `json:"id"` // p01, p02…
	Files []string `json:"files"`
	// W and H are a file's size (a screen's, for a cut page); OW and OH the picture's own when it was scaled down or cut.
	W  int `json:"w,omitempty"`
	H  int `json:"h,omitempty"`
	OW int `json:"ow,omitempty"`
	OH int `json:"oh,omitempty"`
	// LastH is a cut page's last screen's height when it is not H: the foot of the page, shorter, or with a sliver
	// under it joined on, taller.
	LastH int `json:"lastH,omitempty"`
	// Name is what the gallery calls it or the words the page gives it; NameFrom says which: "gallery", "caption",
	// "alt", or "" for none.
	Name     string `json:"name,omitempty"`
	NameFrom string `json:"nameFrom,omitempty"`
	Src      string `json:"src,omitempty"` // its address, "" for one the page held
	// Key is SourceKey of where it was read from, its address or the data the page held: how the app tells which of an
	// item's pictures the reader looks at.
	Key string `json:"key,omitempty"`
}

// SourceKey is a picture's fingerprint by where it is read from, its address or the data a page holds, as the pack's
// writer and the app's viewer both have it.
func SourceKey(src string) string {
	sum := sha1.Sum([]byte(src))
	return hex.EncodeToString(sum[:8])
}

// Film is a recording: its address, and the stills the app took of it when it held it.
type Film struct {
	ID   string `json:"id"` // f01, f02…
	Name string `json:"name,omitempty"`
	// Link is its own address; the page it plays on, the manifest's Source, when that is not known.
	Link   string  `json:"link,omitempty"`
	Length float64 `json:"length,omitempty"` // seconds
	W      int     `json:"w,omitempty"`
	H      int     `json:"h,omitempty"`
	Stills []Still `json:"stills,omitempty"`
	Sheet  string  `json:"sheet,omitempty"`  // all its stills at a glance
	Poster string  `json:"poster,omitempty"` // the picture's ID that is its poster frame
	// Note says why it has no stills, when it has none.
	Note string `json:"note,omitempty"`
}

// Still is a film's still and its time in the film, in seconds.
type Still struct {
	File string  `json:"file"`
	Time float64 `json:"time"`
}

// Link is an article's embed or interactive figure: its number in text.md, its words and where it goes.
type Link struct {
	N    int    `json:"n"`
	Text string `json:"text,omitempty"`
	Href string `json:"href"`
}

// Missing is what the pack names but does not hold: its address and why.
type Missing struct {
	What    string `json:"what"` // "picture", "film", "interactive figure"…
	Address string `json:"address,omitempty"`
	Why     string `json:"why"`
}

// Files are the pack's files the manifest names, slash-separated: what an agent may read.
func (m Manifest) Files() []string {
	var out []string
	if m.Text != nil {
		out = append(out, m.Text.File)
	}
	for _, p := range m.Pictures {
		out = append(out, p.Files...)
	}
	for _, f := range m.Films {
		for _, s := range f.Stills {
			out = append(out, s.File)
		}
		if f.Sheet != "" {
			out = append(out, f.Sheet)
		}
	}
	return out
}

const (
	// ManifestFile is the manifest's name in a pack.
	ManifestFile = "manifest.json"
	// integration is the folder in the library's folder for what the app keeps for its reader's agents.
	integration = "integration"
)

// IntegrationDir is the folder in the library dataDir for what the app keeps for its reader's agents.
func IntegrationDir(dataDir string) string { return filepath.Join(dataDir, integration) }

// WriteFile writes data to path whole: into a file beside it, then renamed over it.
func WriteFile(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return writeIn(filepath.Dir(path), filepath.Base(path), data)
}

// writeIn writes data whole to name inside the folder dir, never through a link out of it: into a new file of a name
// no other writer uses, then renamed over name. Two writers of one name leave one's file whole.
func writeIn(dir, name string, data []byte) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	if err := root.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		return err
	}
	tmp := filepath.Join(filepath.Dir(name), fmt.Sprintf(".%s.%d-%d.tmp", filepath.Base(name), os.Getpid(), rand.Uint64()))
	f, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = root.Rename(tmp, name)
	}
	if err != nil {
		root.Remove(tmp)
	}
	return err
}

// ReadManifest is the manifest of the pack in fsys.
func ReadManifest(fsys fs.FS) (Manifest, error) {
	var m Manifest
	data, err := fs.ReadFile(fsys, ManifestFile)
	if err != nil {
		return m, err
	}
	if err := json.Unmarshal(data, &m); err != nil {
		return m, fmt.Errorf("packstore: %s: %w", ManifestFile, err)
	}
	return m, nil
}

// WriteManifest writes m into the pack folder dir.
func WriteManifest(dir string, m Manifest) error {
	m.Version = ManifestVersion
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return writeIn(dir, ManifestFile, append(data, '\n'))
}
