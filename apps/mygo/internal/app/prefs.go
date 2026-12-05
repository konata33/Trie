package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"

	"trie/internal/directions"
	"trie/internal/locales"
	"trie/internal/packstore"
)

// The reader's choices kept with the library, in its folder's prefs.json: whether the
// first-run panel was seen, and the AI they last chose to draw directions with; and what
// their AIs were last found to be. The interface's language is kept by the app's own
// setting (mygo.App.SetLocale), not here.
type prefs struct {
	// Welcomed: the first-run panel was finished or skipped.
	Welcomed bool `json:"welcomed"`
	// Agent: the AI the reader last chose on a direction's switch (agentSwitch), "" before
	// they chose one.
	Agent directions.Agent `json:"agent,omitempty"`
	// Picks: the model and reasoning effort the reader last chose for each AI on a switch,
	// by AI (choosePick).
	Picks map[directions.Agent]modelPick `json:"picks,omitempty"`
	// Seen: the full name of the model each of Claude Code's aliases last stood for, as a
	// round's first line named it, by alias ("opus": "claude-opus-5-5"; seeModel).
	Seen map[string]string `json:"seen,omitempty"`
	// Tools: the reader's AIs as last found (rememberTools); nil before they ever were.
	Tools *toolsSeen `json:"tools,omitempty"`
	// SideHidden: the sidebar is folded away, as the reader last left it (foldSide).
	SideHidden bool `json:"sideHidden,omitempty"`
}

// toolsSeen is what a look for the reader's tools found of their AIs: where each is on this Mac, "" for not there;
// whether each lacked nothing of its own to draw with (signed in, new enough); the models Codex listed. As a window
// opens, the AI switch shows by it until the tools are looked for again (lookForTools).
type toolsSeen struct {
	Claude      string             `json:"claude,omitempty"`
	Codex       string             `json:"codex,omitempty"`
	ClaudeReady bool               `json:"claudeReady,omitempty"`
	CodexReady  bool               `json:"codexReady,omitempty"`
	CodexModels []directions.Model `json:"codexModels,omitempty"`
}

// seenOf is what t found of the reader's AIs.
func seenOf(t directions.Tools) toolsSeen {
	ready := func(ag directions.Agent) bool { // its own lack comes first, Artideck's after it (LacksFor)
		lacks := t.LacksFor(ag)
		return t.Has(ag) && (len(lacks) == 0 || artideckLack(lacks[0]))
	}
	return toolsSeen{Claude: t.Claude, Codex: t.Codex, ClaudeReady: ready(directions.Claude), CodexReady: ready(directions.Codex),
		CodexModels: t.CodexModels}
}

// tools are the tools s found, as far as the AI switch shows them: the AIs on this Mac and Codex's models. What they
// lack is not said: a round looks for them anew before it starts (startJob).
func (s toolsSeen) tools() directions.Tools {
	return directions.Tools{Claude: s.Claude, Codex: s.Codex, CodexModels: s.CodexModels}
}

// rememberTools keeps what t found of the reader's AIs with the prefs, when it is not what they hold.
func (a *App) rememberTools(t directions.Tools) {
	s := seenOf(t)
	if a.prefs.Tools != nil && reflect.DeepEqual(*a.prefs.Tools, s) {
		return
	}
	p := a.prefs
	p.Tools = &s
	a.keepPrefs(p)
}

// modelPick is a model and a reasoning effort chosen for an AI (prefs.Picks).
type modelPick struct {
	Model  string `json:"model,omitempty"`
	Effort string `json:"effort,omitempty"`
}

const prefsFile = "prefs.json"

// readPrefs are the prefs kept in dataDir; the defaults when there are none, or no
// library folder, or a prefs.json that does not read.
func readPrefs(dataDir string) prefs {
	var p prefs
	if dataDir == "" {
		return p
	}
	if data, err := readPrefsFile(filepath.Join(dataDir, prefsFile)); err == nil {
		_ = json.Unmarshal(data, &p)
	}
	return p
}

// readPrefsFile is what the prefs.json at path holds. One that is not a plain file, as a
// FIFO, is refused unopened: reading it could wait for ever.
func readPrefsFile(path string) ([]byte, error) {
	fi, err := os.Stat(path)
	if err == nil && !fi.Mode().IsRegular() {
		err = fmt.Errorf("%s is not a plain file", path)
	}
	if err != nil {
		return nil, err
	}
	return os.ReadFile(path)
}

// writePrefs keeps p in dataDir's prefs.json, whole or not at all; the keys this version
// does not know, a later one's, stay as they are. A prefs.json that is there but cannot be
// read, or does not read as an object, is left as it is, and nothing is kept: what it holds
// would be lost. A few bytes, written at once.
func writePrefs(dataDir string, p prefs) error {
	path := filepath.Join(dataDir, prefsFile)
	var kept map[string]json.RawMessage
	switch data, err := readPrefsFile(path); {
	case errors.Is(err, fs.ErrNotExist): // none yet
	case err != nil:
		return err
	default:
		if err := json.Unmarshal(data, &kept); err != nil {
			return err
		}
	}
	if kept == nil {
		kept = map[string]json.RawMessage{}
	}
	ours, err := json.Marshal(p)
	if err != nil {
		return err
	}
	var known map[string]json.RawMessage
	if err := json.Unmarshal(ours, &known); err != nil {
		return err
	}
	// The keys of the fields this version knows go, in any case, as encoding/json reads a key in any case as the field
	// of its name; then what p holds goes in. A field p holds empty, and leaves out, is no longer kept as it was.
	t := reflect.TypeFor[prefs]()
	for i := range t.NumField() {
		name, _, _ := strings.Cut(t.Field(i).Tag.Get("json"), ",")
		for k := range kept {
			if strings.EqualFold(k, name) {
				delete(kept, k)
			}
		}
	}
	for name, v := range known {
		kept[name] = v
	}
	data, err := json.MarshalIndent(kept, "", "  ")
	if err != nil {
		return err
	}
	return packstore.WriteFile(path, append(data, '\n'))
}

// setWelcomed keeps that the first-run panel was finished or skipped, before it counts
// as seen; one that cannot be kept says so, and the panel shows again as the library
// next opens. Nothing is written without a library folder.
func (a *App) setWelcomed() {
	p := a.prefs
	p.Welcomed = true
	if dir := a.opt.DataDir; dir != "" {
		if err := writePrefs(dir, p); err != nil {
			a.fail(locales.WelcomeNotSaved())
			return
		}
	}
	a.prefs = p
}
