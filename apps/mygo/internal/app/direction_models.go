package app

import (
	"cmp"
	"maps"
	"regexp"
	"slices"
	"strings"

	"trie/internal/directions"
	"trie/internal/locales"
)

// What a direction's round goes to and draws with (PAGES.md 方向 AI 开关): the AI, its model and its reasoning effort,
// chosen on a switch, kept as the reader's last choice for each AI and as the direction's own.

// agentPick is what a round goes to: the AI, the model it draws with and its reasoning effort (directions.Options).
type agentPick struct {
	agent         directions.Agent
	model, effort string
}

// modelsOf are the models AI ag offers to choose among: Claude Code's aliases; Codex's as the Codex found lists them,
// else one, its own default, which no model is asked for.
func (a *App) modelsOf(ag directions.Agent) []directions.Model {
	if ag != directions.Codex {
		return directions.ClaudeModels
	}
	if ms := a.dirs.tools.CodexModels; len(ms) > 0 {
		return ms
	}
	return []directions.Model{{Efforts: directions.Efforts}}
}

// fit is pk as its AI takes it: its model one the AI offers, else the AI's default (Opus, Codex's first); its effort one
// that model takes, else high, else the most it takes.
func (a *App) fit(pk agentPick) agentPick {
	models := a.modelsOf(pk.agent)
	i := slices.IndexFunc(models, func(m directions.Model) bool { return m.ID == pk.model })
	if i < 0 {
		i = max(0, slices.IndexFunc(models, func(m directions.Model) bool { return m.ID == directions.DefaultClaude }))
	}
	m := models[i]
	pk.model = m.ID
	switch {
	case slices.Contains(m.Efforts, pk.effort):
	case slices.Contains(m.Efforts, directions.DefaultEffort):
		pk.effort = directions.DefaultEffort
	case len(m.Efforts) > 0:
		pk.effort = m.Efforts[len(m.Efforts)-1]
	default:
		pk.effort = ""
	}
	return pk
}

// lastPick is what AI ag draws with until chosen otherwise: the reader's last choice for it, as it takes it.
func (a *App) lastPick(ag directions.Agent) agentPick {
	c := a.prefs.Picks[ag]
	return a.fit(agentPick{agent: ag, model: c.Model, effort: c.Effort})
}

// pickOf is what direction id's round with AI ag draws with: what was chosen for the direction, ag drawing it, else the
// reader's last choice for ag.
func (a *App) pickOf(id string, ag directions.Agent) agentPick {
	pk := a.lastPick(ag)
	if d := a.direction(id); d != nil && d.DrawnBy() == ag {
		pk = a.fit(agentPick{agent: ag, model: cmp.Or(d.Model, pk.model), effort: cmp.Or(d.Effort, pk.effort)})
	}
	return pk
}

// pickFor is what direction id's next round goes to (agentFor) and draws with.
func (a *App) pickFor(id string) agentPick { return a.pickOf(id, a.agentFor(id)) }

// formPick is what 新建方向 sends to (formAgent) and draws with.
func (a *App) formPick(f *dirForm) agentPick { return a.lastPick(a.formAgent(f)) }

// choosePick keeps pk as chosen on a switch: the reader's last choice for its AI, and the AI 新建方向 starts with; on
// direction id's ("" for 新建方向's), what its next round goes to, the AI taking it over as it is sent (adopt). Not
// kept, it holds while the window is open.
func (a *App) choosePick(id string, pk agentPick) {
	p := a.prefs
	p.Agent = pk.agent
	p.Picks = maps.Clone(p.Picks)
	if p.Picks == nil {
		p.Picks = map[directions.Agent]modelPick{}
	}
	p.Picks[pk.agent] = modelPick{Model: pk.model, Effort: pk.effort}
	a.keepPrefs(p)
	if id == "" {
		return
	}
	a.dirPage(id).agent = pk.agent
	d, err := a.dirStore().Get(id)
	if err != nil || d.DrawnBy() != pk.agent || d.Model == pk.model && d.Effort == pk.effort {
		return
	}
	d.Model, d.Effort = pk.model, pk.effort
	if err := a.dirStore().Save(d); err != nil {
		a.fail(err.Error())
		return
	}
	a.reloadDirs()
}

// keepPrefs keeps p as the reader's prefs, in the library's folder when there is one.
func (a *App) keepPrefs(p prefs) {
	if dir := a.opt.DataDir; dir != "" {
		writePrefs(dir, p)
	}
	a.prefs = p
}

// seeModel keeps full, the model a round of Claude Code's named (directions.Event), as what its tier's alias stands for
// now: the switch writes the alias with its version (modelName).
func (a *App) seeModel(full string) {
	tier, _ := claudeVersion(full)
	if tier == "" || a.prefs.Seen[tier] == full {
		return
	}
	p := a.prefs
	p.Seen = maps.Clone(p.Seen)
	if p.Seen == nil {
		p.Seen = map[string]string{}
	}
	p.Seen[tier] = full
	a.keepPrefs(p)
}

// modelName is how the interface writes model id of AI ag: Claude Code's alias as its tier, with the version a round
// last named it by, else the one Trie knows (Opus 5.5), and a full name of Claude's so too; Codex's as its list names
// it, a space after the version as other agent products write them (GPT-6.2 Sol), its own default as such; any other as
// it is.
func (a *App) modelName(ag directions.Agent, id string) string {
	if ag == directions.Codex {
		if i := slices.IndexFunc(a.dirs.tools.CodexModels, func(m directions.Model) bool { return m.ID == id }); i >= 0 {
			return versionWord.ReplaceAllString(a.dirs.tools.CodexModels[i].Name, "$1 $2")
		}
		if id == "" {
			return locales.DirectionDefaultModel()
		}
		return id
	}
	known := ""
	if i := slices.IndexFunc(directions.ClaudeModels, func(m directions.Model) bool { return m.ID == id }); i >= 0 {
		known = directions.ClaudeModels[i].Full
	}
	tier, v := claudeVersion(cmp.Or(a.prefs.Seen[id], known, id))
	if tier == "" {
		if i := slices.IndexFunc(directions.ClaudeModels, func(m directions.Model) bool { return m.ID == id }); i >= 0 {
			return directions.ClaudeModels[i].Name
		}
		return id
	}
	return strings.TrimSpace(strings.ToUpper(tier[:1]) + tier[1:] + " " + v)
}

// versionWord is a hyphen between a model's version and the word after it, as Codex's list writes GPT-6.2-Sol.
var versionWord = regexp.MustCompile(`(\d)-(\p{L})`)

// claudeVersion is the tier and version of a full name of Claude's, its date and context left out: claude-opus-5-5 is
// opus 5.5, claude-haiku-4-5-20251001 haiku 4.5, claude-3-5-sonnet-20241022 sonnet 3.5. A name not Claude's has none.
func claudeVersion(full string) (tier, version string) {
	full, _, _ = strings.Cut(full, "[")
	rest, ok := strings.CutPrefix(full, "claude-")
	if !ok {
		return "", ""
	}
	var nums []string
	for _, part := range strings.Split(rest, "-") {
		digits := part != "" && strings.Trim(part, "0123456789") == ""
		switch {
		case digits && len(part) <= 2:
			nums = append(nums, part)
		case digits: // its date
		case tier == "" && part != "":
			tier = part
		}
	}
	return tier, strings.Join(nums, ".")
}

// effortName is reasoning effort e as the interface writes it: 低, 中, 高, 超高, 最高; "" for none.
func effortName(e string) string {
	switch e {
	case "low":
		return locales.DirectionEffortLow()
	case "medium":
		return locales.DirectionEffortMedium()
	case "high":
		return locales.DirectionEffortHigh()
	case "xhigh":
		return locales.DirectionEffortXHigh()
	case "max":
		return locales.DirectionEffortMax()
	}
	return ""
}

// switchLabel is what screen readers call the switch showing pk, all it shows: 画这一轮：Claude Code，Opus 5.5，思考强度高.
func (a *App) switchLabel(pk agentPick) string {
	return locales.DirectionAgentSwitch(agentName(pk.agent), a.modelName(pk.agent, pk.model), effortName(pk.effort))
}

// drawnWith is the model each of d's rounds was drawn with, by round, as its reply's foot names it: none while the
// rounds were drawn with one model, and none for a round noted without its model.
func (a *App) drawnWith(d *directions.Direction) map[int]string {
	if d == nil {
		return nil
	}
	names, models := map[int]string{}, map[string]bool{}
	for _, n := range d.Notes {
		if n.Model != "" {
			names[n.Round] = a.modelName(n.Agent, n.Model)
			models[names[n.Round]] = true
		}
	}
	if len(models) < 2 {
		return nil
	}
	return names
}
