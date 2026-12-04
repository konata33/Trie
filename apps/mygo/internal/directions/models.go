package directions

import (
	"cmp"
	"context"
	"encoding/json"
	"os/exec"
	"slices"
	"strings"
	"time"
)

// Model is a model an AI draws with, as the reader chooses it (PAGES.md 方向 AI 开关).
type Model struct {
	ID      string   `json:"id"`                // what the AI is told (Options.Model): Claude Code's alias, Codex's slug; "" for the AI's own default
	Name    string   `json:"name,omitempty"`    // as the AI names it
	Efforts []string `json:"efforts,omitempty"` // the reasoning efforts it takes, of Efforts, the least first
	// Full is the full name Claude Code's alias stands for as far as Trie knows, until a round of it names its own
	// (Event.Model); "" for Codex's, whose slug is its full name.
	Full string `json:"full,omitempty"`
}

// Efforts are the reasoning efforts a round can draw with, the least first: all Claude Code takes (--effort). Codex's
// ultra is not one: it hands the work to sub-agents, which Trie turns off.
var Efforts = []string{"low", "medium", "high", "xhigh", "max"}

// DefaultEffort is the effort a round draws with until the reader chooses another.
const DefaultEffort = "high"

// ClaudeModels are Claude Code's models: its aliases, each its tier's latest, in the order its help names them.
// ponytail: Full is each tier's latest as this build knows it; a round's own word corrects it once a newer one ships.
var ClaudeModels = []Model{
	{ID: "fable", Name: "Fable", Efforts: Efforts, Full: "claude-fable-5-2"},
	{ID: "opus", Name: "Opus", Efforts: Efforts, Full: "claude-opus-5-5"},
	{ID: "sonnet", Name: "Sonnet", Efforts: Efforts, Full: "claude-sonnet-5-5"},
	{ID: "haiku", Name: "Haiku", Efforts: Efforts, Full: "claude-haiku-5-5"},
}

// DefaultClaude is the model Claude Code draws with until the reader chooses another; Codex's is the first it lists.
const DefaultClaude = "opus"

// codexMost is how many of Codex's models the reader chooses among.
const codexMost = 4

// codexModel is a model as Codex's list of them has it.
type codexModel struct {
	Slug       string          `json:"slug"`
	Name       string          `json:"display_name"`
	Visibility string          `json:"visibility"`
	Priority   int             `json:"priority"`
	Upgrade    json.RawMessage `json:"upgrade"` // the model to move on to; null for none
	Levels     []codexLevel    `json:"supported_reasoning_levels"`
}

// codexLevel is a reasoning effort a model of Codex's list takes.
type codexLevel struct {
	Effort string `json:"effort"`
}

// codexModels are the models the Codex found offers, as the list it was shipped with has them (codex debug models
// --bundled): the reader's own providers, which Trie's rounds leave out with the rest of their settings, are not in it.
// None when Codex cannot say. It runs without the variables that would point Codex at another provider.
func (t Tools) codexModels(ctx context.Context) []Model {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, t.Codex, "debug", "models", "--bundled")
	cmd.Env = slices.DeleteFunc(t.Env(), func(kv string) bool {
		return strings.HasPrefix(kv, "CODEX_API_KEY=") || strings.HasPrefix(kv, "OPENAI_BASE_URL=")
	})
	cmd.WaitDelay = waitDelay
	out, err := cmd.Output()
	if err != nil {
		return nil
	}
	return codexModelList(out)
}

// codexModelList are the models of Codex's list raw to choose among: those it lists, not those it would have the reader
// move on from, by its own order, codexMost at most; each with the efforts of Efforts it takes.
func codexModelList(raw []byte) []Model {
	var list struct {
		Models []codexModel `json:"models"`
	}
	if json.Unmarshal(raw, &list) != nil {
		return nil
	}
	ms := slices.DeleteFunc(list.Models, func(m codexModel) bool {
		up := strings.TrimSpace(string(m.Upgrade))
		return m.Slug == "" || m.Visibility != "list" || up != "" && up != "null" && up != `""`
	})
	slices.SortStableFunc(ms, func(a, b codexModel) int { return cmp.Compare(a.Priority, b.Priority) })
	var models []Model
	for _, m := range ms[:min(len(ms), codexMost)] {
		var efforts []string
		for _, e := range Efforts {
			if slices.ContainsFunc(m.Levels, func(l codexLevel) bool { return l.Effort == e }) {
				efforts = append(efforts, e)
			}
		}
		models = append(models, Model{ID: m.Slug, Name: cmp.Or(m.Name, m.Slug), Efforts: efforts})
	}
	return models
}
