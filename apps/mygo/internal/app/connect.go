package app

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"math"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"trie/internal/locales"
	"trie/internal/motion"
	"trie/internal/packstore"
	"trie/internal/theme"
)

// Connecting the reader's agents (HANDOFF.md 交给 AI 连接): Claude Code and
// Codex each register Trie's agent interface (Trie mcp) for the user, through their
// own mcp commands, as a launcher in the library's folder that the app points at
// itself each time it opens.

// launcherName is the launcher's name in the library's integration folder.
const launcherName = "trie-mcp"

// launcher is the launcher's path for the library in dataDir.
func launcher(dataDir string) string {
	return filepath.Join(packstore.IntegrationDir(dataDir), launcherName)
}

// keepLauncher points the launcher at path at the app's own program, unless it
// already does: an app moved since is found again once it is opened. One the
// system runs from a translocated copy (an app opened where it was downloaded)
// leaves it be: that copy goes when the app quits. It tells why the launcher
// cannot start a program when it cannot (runs).
func keepLauncher(path string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		exe = real
	}
	if !translocated(exe) {
		if err := pointLauncher(path, exe); err != nil {
			return err
		}
	}
	return runs(path)
}

// runs tells why the launcher at path cannot start a program, nil when it can:
// it leads to a file that can be run.
func runs(path string) error {
	fi, err := os.Stat(path)
	switch {
	case err != nil:
		return err
	case !fi.Mode().IsRegular() || fi.Mode()&0o111 == 0:
		return fmt.Errorf("%s does not lead to a program", path)
	}
	return nil
}

// translocated tells whether exe is under App Translocation's read-only copy.
func translocated(exe string) bool { return strings.Contains(exe, "/AppTranslocation/") }

// pointLauncher has the link at path point at exe, replacing whatever was there in one rename. Each call makes its link
// beside it under a name of its own, so that agents connected at once each leave the link whole.
func pointLauncher(path, exe string) error {
	if got, err := os.Readlink(path); err == nil && got == exe {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := filepath.Join(filepath.Dir(path), fmt.Sprintf(".%s.%d-%d.tmp", filepath.Base(path), os.Getpid(), rand.Uint64()))
	if err := os.Symlink(exe, tmp); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

// agentKind is an agent the settings connect: its row's name and its command.
type agentKind struct{ name, tool string }

var (
	claudeAgent = agentKind{"Claude Code", "claude"}
	codexAgent  = agentKind{"Codex", "codex"}
	agentKinds  = []agentKind{claudeAgent, codexAgent}
)

// How an agent stands with Trie.
type linkState uint8

const (
	linkMissing linkState = iota // its command is not on this Mac
	linkOff                      // nothing of the name is registered, or Trie's registration cannot start Trie (turned off, its launcher gone)
	linkOn                       // Trie's registration is there for the user, as Trie would write it, turned on, its launcher a program
	linkTaken                    // something else is registered under the name
	linkUnread                   // its settings did not read plainly (a timeout, a login, a broken config)
)

// registration is what Trie registers: the server's name and its command.
type registration struct {
	name string
	args []string // the launcher, then its arguments
}

// ourRegistration is Trie's for the library in dataDir, the one the app has open:
// a release build's "trie", a development build's "trie-dev".
func ourRegistration(dataDir string, dev bool) registration {
	name := "trie"
	if dev {
		name = "trie-dev"
	}
	return registration{name, []string{launcher(dataDir), "mcp", "--data-dir", dataDir}}
}

// cliDirs are where the commands are looked for past the login shell's PATH, "~" the home folder.
var cliDirs = []string{"~/.local/bin", "/opt/homebrew/bin", "/usr/local/bin"}

// shellPath is the PATH of the user's login shell: an app opened from the Finder has a minimal one. Tests stand in their own.
// A shell that does not answer within 5 s, or whose output a job its profile left running holds open a second after it
// ends, leaves the app's own.
var shellPath = sync.OnceValue(func() string {
	ctx, cancel := context.WithTimeout(bg, 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/bin/zsh", "-lc", "print -r -- $PATH")
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	if err != nil {
		return os.Getenv("PATH")
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	return lines[len(lines)-1] // the last line: what a profile prints before it is not the PATH
})

// searchPath is the login shell's PATH, then cliDirs.
func searchPath() []string {
	home, _ := os.UserHomeDir()
	dirs := filepath.SplitList(shellPath())
	for _, d := range cliDirs {
		if rest, ok := strings.CutPrefix(d, "~/"); ok {
			d = filepath.Join(home, rest)
		}
		dirs = append(dirs, d)
	}
	return dirs
}

// findCLI is the path of tool, as the login shell would find it, else in cliDirs; "" for none.
func findCLI(tool string) string {
	for _, d := range searchPath() {
		p := filepath.Join(d, tool)
		if st, err := os.Stat(p); err == nil && !st.IsDir() && st.Mode()&0o111 != 0 {
			return p
		}
	}
	return ""
}

// runCLI runs bin with args and gives what it wrote to stdout and to stderr. It
// runs in the temporary folder, so a project's registrations do not count, with
// the search path as its PATH (a node script finds node); in a process group of
// its own, killed whole after 30 s, so a child that holds its output cannot keep
// it running.
func runCLI(bin string, args ...string) (stdout, stderr string, err error) {
	ctx, cancel := context.WithTimeout(bg, 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = os.TempDir()
	cmd.Env = append(os.Environ(), "PATH="+strings.Join(searchPath(), string(os.PathListSeparator)))
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 2 * time.Second
	var out, errs bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errs
	err = cmd.Run()
	return out.String(), errs.String(), err
}

// absent tells whether a get that failed said plainly that nothing has the name.
func absent(stdout, stderr string, err error) bool {
	var exit *exec.ExitError
	return errors.As(err, &exit) && strings.Contains(stdout+stderr, "No MCP server named")
}

// agentLink is how kind stands with r, as its settings for the user read just now:
// connected when they hold r's name as Trie writes it, the command and each of its
// arguments, turned on, and its launcher leads to a program.
func agentLink(kind agentKind, r registration) linkState {
	bin := findCLI(kind.tool)
	if bin == "" {
		return linkMissing
	}
	var e *mcpEntry
	var err error
	switch kind {
	case claudeAgent:
		e, err = claudeEntry(r.name)
	case codexAgent:
		e, err = codexEntry(bin, r.name)
	}
	switch {
	case err != nil:
		return linkUnread
	case e == nil:
		return linkOff
	case e.transport != "stdio" || e.command != r.args[0] || !slices.Equal(e.args, r.args[1:]):
		return linkTaken
	case !e.on || runs(r.args[0]) != nil:
		return linkOff // Trie's, but it cannot start Trie: connecting turns it on, or makes its launcher again
	}
	return linkOn
}

// mcpEntry is a server an agent's settings register under a name: how it is reached
// ("stdio" for a command), the command and its arguments, and whether it is turned on.
type mcpEntry struct {
	transport, command string
	args               []string
	on                 bool
}

// claudeSettings is the file Claude Code keeps its settings for the user in, the MCP
// servers of its user scope among them: .claude.json in CLAUDE_CONFIG_DIR, as Claude
// Code reads it, else in the home folder.
func claudeSettings() (string, error) {
	if dir := os.Getenv("CLAUDE_CONFIG_DIR"); dir != "" {
		return filepath.Join(dir, ".claude.json"), nil
	}
	home, err := os.UserHomeDir()
	return filepath.Join(home, ".claude.json"), err
}

// claudeEntry is the server Claude Code registers under name for the user, in all
// their projects (its user scope, the settings' own mcpServers); nil for none. A
// project's servers, and those of the user's in one project only, do not count.
func claudeEntry(name string) (*mcpEntry, error) {
	path, err := claudeSettings()
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, nil // never run: nothing registered
	case err != nil:
		return nil, err
	}
	var v struct {
		Servers map[string]json.RawMessage `json:"mcpServers"`
	}
	if err := json.Unmarshal(data, &v); err != nil {
		return nil, err
	}
	raw, ok := v.Servers[name]
	if !ok {
		return nil, nil
	}
	var s struct {
		Type    string   `json:"type"`
		Command string   `json:"command"`
		Args    []string `json:"args"`
	}
	if json.Unmarshal(raw, &s) != nil {
		return &mcpEntry{}, nil // something else's, of another shape
	}
	return &mcpEntry{transport: cmp.Or(s.Type, "stdio"), command: s.Command, args: s.Args, on: true}, nil
}

// codexEntry is the server Codex registers under name, as `codex mcp get --json`
// gives it on stdout; nil for none.
func codexEntry(bin, name string) (*mcpEntry, error) {
	out, errs, err := runCLI(bin, "mcp", "get", "--json", name)
	switch {
	case absent(out, errs, err):
		return nil, nil
	case err != nil:
		return nil, err
	}
	var v struct {
		Enabled   *bool `json:"enabled"`
		Transport struct {
			Type    string   `json:"type"`
			Command string   `json:"command"`
			Args    []string `json:"args"`
		} `json:"transport"`
	}
	if err := json.Unmarshal([]byte(out), &v); err != nil {
		return nil, err
	}
	return &mcpEntry{transport: cmp.Or(v.Transport.Type, "stdio"), command: v.Transport.Command, args: v.Transport.Args,
		on: v.Enabled == nil || *v.Enabled}, nil
}

// connectAgent registers r with kind for the user, only when it has nothing of the
// name as read just now, or Trie's own that cannot start Trie, and says how it
// stands then. Its launcher is made first: without it, no registration starts
// Trie, and none is made.
func connectAgent(kind agentKind, r registration) (linkState, error) {
	if st := agentLink(kind, r); st != linkOff {
		return st, nil
	}
	if err := keepLauncher(r.args[0]); err != nil {
		return linkOff, fmt.Errorf("Trie's launcher cannot be made: %w", err)
	}
	if st := agentLink(kind, r); st != linkOff {
		return st, nil // its launcher was all it lacked
	}
	bin := findCLI(kind.tool)
	var err error
	switch kind {
	case claudeAgent:
		_, _, err = runCLI(bin, append([]string{"mcp", "add", "--transport", "stdio", "--scope", "user", r.name, "--"}, r.args...)...)
	case codexAgent:
		// Written anew, Trie's own turned off is turned on.
		_, _, err = runCLI(bin, append([]string{"mcp", "add", r.name, "--"}, r.args...)...)
	}
	if err != nil {
		return linkOff, err
	}
	if st := agentLink(kind, r); st != linkOn {
		return st, fmt.Errorf("%s did not keep Trie's registration as it was written", kind.name)
	}
	return linkOn, nil
}

// disconnectAgent removes r from kind, only when it is Trie's own as read just now, and says how it stands then.
func disconnectAgent(kind agentKind, r registration) (linkState, error) {
	if st := agentLink(kind, r); st != linkOn {
		return st, nil
	}
	bin := findCLI(kind.tool)
	var err error
	switch kind {
	case claudeAgent:
		_, _, err = runCLI(bin, "mcp", "remove", "--scope", "user", r.name)
	case codexAgent:
		_, _, err = runCLI(bin, "mcp", "remove", r.name)
	}
	if err != nil {
		return linkOn, err
	}
	return agentLink(kind, r), nil
}

// agentLinks are the rows of agents in the settings and the first-run panel: how
// each stands as last read (by its command; kept from one opening to the next and
// in the library's folder, so that the rows show it at once; absent until first
// read), and, while a panel shows them, those just connected (and since when their
// tick showed: zero until it does). gen counts the openings: a reading of an
// earlier one is dropped. The changes under way and how they came out are the
// app's, not the panel's (linkChanges).
type agentLinks struct {
	gen    int
	asked  bool
	state  map[string]linkState
	joined map[string]time.Time
	menu   string // the agent whose ··· menu is open
	// refocus is where the keyboard's focus goes once what it was on leaves: "connecting",
	// 连接 pressed from the keys, waiting; "menu", the first connected ··· once 连接 has
	// gone; "connect", the 连接 button, back after a disconnection. A press of the
	// pointer, or a new opening, forgets it. menus and connect are their handles.
	refocus string
	menus   map[string]*ui.Handle
	reasons map[string]string // the failure each agent last gave in this opening, kept for its word to fade
	connect ui.Handle
}

// linkChanges are the changes to the agents' registrations, by command: those under
// way and, of them, those connecting; those that could not be made, until the next
// is tried or a reading finds the agent otherwise; and how many were started, so
// that a reading made before one does not land after it. They go on, and what they
// come to is kept, whether or not a panel shows them.
type linkChanges struct {
	busy, joining, failed map[string]bool
	started               map[string]int
}

// agentRows are the agents on this Mac in one group (DESIGN.md 设置面板 › 集成), as
// macOS's settings list apps: a row each, its maker's mark on its tile, its name, how
// it stands at its end; one not installed, or not read yet, is not listed. The rows keep
// their order; one that cannot be connected (a name someone else has, settings that do
// not read, a change that failed) is quieter, with why at its end. With none, the empty
// terminal and one line say so: none found, or, while one is still being read, that
// they are being looked for. Shown as last read, and read again quietly as the rows
// first show in an opening. Nothing without a library folder.
func (a *App) agentRows(c *ui.Context) { a.agentRowsOf(c, nil) }

// agentList is what the rows list: the agents, in their order, and what they say with none.
type agentList struct {
	kinds []agentKind
	none  string
}

// agentRowsOf is agentRows listing held, when given, in place of the agents as read, and
// gives what it listed: the first-run panel keeps what it showed while a press on its foot
// lasts (footHold).
func (a *App) agentRowsOf(c *ui.Context, held *agentList) agentList {
	if a.opt.DataDir == "" {
		return agentList{}
	}
	l := &a.capture.links
	r := ourRegistration(a.opt.DataDir, mygo.IsDev())
	if !l.asked {
		a.openLinks(r)
	}
	list := agentList{none: locales.ConnectNone()}
	for _, k := range agentKinds {
		switch st, known := l.state[k.tool]; {
		case known && st != linkMissing || a.capture.changes.busy[k.tool]:
			list.kinds = append(list.kinds, k)
		case !known:
			list.none = locales.ConnectReading()
		}
	}
	if held != nil {
		list = *held
	}
	if len(list.kinds) == 0 {
		ui.Column(c.Key("none")).AlignItems(ui.Center).Margin(32, 0, 0, 0).Children(func() {
			a.pictogram(c, "agents").Margin(0, 0, 12, 0)
			ui.Text(c, list.none).FontSize(theme.Item).LineHeight(22.0 / 15).FontWeight(600).TextAlign(ui.Center)
		})
		return list
	}
	ui.Column(c.Key("agents")).Role(ui.RoleGroup).Label(locales.SettingsAgents()).Children(func() {
		rule(c)
		for _, k := range list.kinds {
			a.agentRow(c, k, r)
			rule(c)
		}
	})
	return list
}

const (
	agentRowH = 56 // a setting row's
	agentIcon = 32 // the mark's tile
	agentEnd  = 28 // the ··· at a connected row's end
)

// agentRow is an agent's row between the page's rules, as a pack's row in 存储 is: the
// mark on its tile, the name, and at the end its light (linkLight) and how it stands.
// Connected, its ··· (linkMenu) opens room for itself at the end under the pointer or
// the keys, the state moving aside. Rows leaving close up on the travel spring.
func (a *App) agentRow(c *ui.Context, k agentKind, r registration) {
	l := &a.capture.links
	st, known := l.state[k.tool]
	apart := a.linkApart(k)
	on := known && st == linkOn && !a.capture.changes.busy[k.tool]
	row := ui.Row(c.Key(k.tool)).Height(agentRowH).AlignItems(ui.Center).Gap(12).
		Transition(a.tr(c, ui.ElementTransition{Animation: &motion.Carry, Position: true, ExitDuration: motion.FollowFor, ExitEase: motion.FollowEase,
			Enter: &ui.Motion{}, Exit: &ui.Motion{}}))
	shown := row.Hovered() && !a.kbd || row.FocusWithin() || l.menu == k.tool
	row.Children(func() {
		a.agentTile(c, k, on, apart)
		name := map[bool]ui.Color{true: theme.Text2, false: theme.Text}[apart]
		ui.Text(c, k.name).FontWeight(500).Grow(1).MinWidth(0).NoWrap().TextColor(row.AnimateColor("name", name, a.ease(motion.FadeIn)))
		a.linkState(c, k, st, known, apart, r)
		// Closed, the end takes no room, the gap before it too, and the state sits on the
		// row's right edge; open, the ··· stands there, its own edge on it.
		// It clips what it hides, the ··· out of reach of the pointer while it is closed, with
		// 4px of room either side for the ···'s focus ring.
		end := ui.Row(c.Key("end")).Height(agentEnd+8).Shrink(0).ClipX().ClipY().Padding(0, 4).AlignItems(ui.Center).Justify(ui.End)
		w := map[bool]float32{true: agentEnd}[known && st == linkOn && shown]
		if a.kbd || a.still(c) {
			w = end.Jump("w", w)
		} else {
			w = end.AnimateTo("w", w, motion.Follow)
		}
		end.Width(w+8).Margin(0, -4, 0, 12*w/agentEnd-16).Children(func() {
			if known && st == linkOn { // kept while it is being disconnected, so the keys stay on it till 连接 is back
				a.linkMenu(c, k, r, shown)
			}
		})
	})
}

// agentTile is k's tile, as a pack's cover in 存储 is: the surface, a soft edge, the
// 6px corner. The mark is icon grey, and takes its maker's colour once the agent is
// connected (Claude's terracotta, OpenAI's white): colour comes to what is yours. Faint
// for one that cannot be connected.
func (a *App) agentTile(c *ui.Context, k agentKind, on, apart bool) {
	ink := theme.Icon
	switch {
	case apart:
		ink = theme.Faint
	case on && k == claudeAgent:
		ink = theme.BrandClaude
	case on:
		ink = theme.Text
	}
	tile := ui.Box(c.Key("tile")).Size(agentIcon, agentIcon).Shrink(0).Radius(6).Background(theme.Surface).
		InsetShadow(0, 0, 0, 1, theme.LineSoft).Center().AccessHidden(true)
	tile.Children(func() {
		ui.Icon(c, agentMarks[k.tool]).Size(18, 18).TextColor(tile.AnimateColor("ink", ink, a.ease(motion.FadeIn)))
	})
}

// linkState is how k stands at its row's end: its light (linkLight), then the word;
// one that cannot be connected says why, with no light. The words cross where they
// stand.
func (a *App) linkState(c *ui.Context, k agentKind, st linkState, known bool, apart bool, r registration) {
	l, w := &a.capture.links, &a.capture.changes
	on := known && st == linkOn && !w.busy[k.tool]
	state := ui.Row(c.Key("state")).AlignItems(ui.Center).Gap(8).Shrink(1).MinWidth(0)
	ink := theme.Muted
	switch {
	case on:
		ink = theme.Text
	case !apart:
		ink = theme.Text2
	}
	ink = state.AnimateColor("ink", ink, a.ease(motion.FadeIn))
	state.Children(func() {
		// Every word the state can say shares one cell, as wide as the longest, set to its
		// right, against the light: the light at the row's end stands still as
		// they cross, the lights of all rows in one column, the words on one right edge. A
		// failure's reason, longer, widens the cell leftwards, and is kept in it, fading, as
		// the state moves on.
		said := linkSaid(w, k, st, known, r)
		words := []string{locales.ConnectOff(), locales.ConnectReading(), locales.ConnectJoining(), locales.ConnectLeaving(), locales.ConnectOn()}
		if !slices.Contains(words, said) {
			if l.reasons == nil {
				l.reasons = map[string]string{}
			}
			l.reasons[k.tool] = said
		}
		if why := l.reasons[k.tool]; why != "" && !slices.Contains(words, why) {
			words = append(words, why)
		}
		ui.Grid(c.Key("words")).Shrink(1).MinWidth(0).Children(func() {
			for _, word := range words {
				now := word == said
				cell := ui.Row(c.Key(word)).RowStart(1).ColumnStart(1).MinWidth(0).Justify(ui.End).AccessHidden(!now)
				ease := a.ease(map[bool]time.Duration{true: motion.FadeIn, false: motion.FadeOut}[now])
				cell.Opacity(cell.AnimateTo("o", map[bool]float32{true: 1}[now], ease)).Children(func() {
					ui.Text(c, word).FontSize(theme.Label).LineHeight(16.0 / 12).SingleLine().Ellipsis("…").TextColor(ink)
				})
			}
		})
		if apart { // failed: red, as everywhere a thing has stopped working (DESIGN.md 状态色)
			// Set to the right, its edge where a connected light's ring ends.
			ui.Row(c.Key("fault")).Size(16, 16).Shrink(0).AlignItems(ui.Center).Justify(ui.End).Padding(0, 1.6, 0, 0).AccessHidden(true).Children(func() {
				ui.Box(c).Size(5, 5).Radius(2.5).Background(theme.Danger)
			})
		} else {
			a.linkLight(c, k, on, w.busy[k.tool] || !known)
		}
	})
}

// linkLight is an agent's light, in ink dots (DESIGN.md 点会走，光会传), in the
// status colours (DESIGN.md 状态色). Found, one yellow dot: not done yet. Read or
// being changed, eight faint yellow dots stand round it in a ring and a light runs
// round them. Connected, the dot is green and the ring round it soft green. As it
// connects in this opening, from the frame that first shows it, a green light passes
// round the ring dot by dot (those not out yet walking out of the core as it reaches
// them) and the core turns green as it closes; let go, they go back into it. Nothing
// moves after a key or under less motion; the colours still change.
func (a *App) linkLight(c *ui.Context, k agentKind, on, busy bool) {
	l := &a.capture.links
	still := a.kbd || a.still(c)
	join := float32(1)
	if at, ok := l.joined[k.tool]; ok && on {
		if at.IsZero() {
			at = c.Now()
			l.joined[k.tool] = at
		}
		if since := c.Now().Sub(at); !still && since < motion.Flow {
			join = float32(since) / float32(motion.Flow)
			c.AnimationFrame()
		}
	}
	box := ui.Box(c.Key("light")).Size(16, 16).Shrink(0).AccessHidden(true)
	lit := box.AnimateTo("on", map[bool]float32{true: 1}[on], a.ease(motion.FadeIn))
	ring := map[bool]float32{true: 1}[on || busy]
	if still {
		ring = box.Jump("ring", ring)
	} else {
		ring = box.AnimateTo("ring", ring, a.ease(motion.FadeIn))
	}
	box.Draw(func(p *ui.Painter, b ui.Rect) {
		const n, ringR, dotR = 8, 5.5, 0.9
		cx, cy := b.X+b.W/2, b.Y+b.H/2
		run := float32(-1)
		if busy && !still {
			run = float32(p.Now().UnixNano()%int64(motion.LoadingTurn)) / float32(motion.LoadingTurn) * n
			p.AnimationFrame()
		}
		for i := range n {
			out, col, r := ring, theme.AttentionSoft.Mix(theme.SuccessSoft, lit), float32(dotR)
			if join < 1 { // out of the dot in turn, lit as it leaves
				q := join*(n+3)/2 - float32(i)/2
				out = max(ring, motion.Ease(min(1, max(0, q)))) // a ring already out stays, the light passing round it
				g := float32(math.Exp(-float64((q - 0.5) * (q - 0.5) * 6)))
				col, r = col.Mix(theme.Success, g), r*(1+0.6*g)
			}
			if out <= 0.01 {
				continue
			}
			if run >= 0 { // the light running round, its tail behind it
				d := float32(math.Mod(float64(run-float32(i)+n), n))
				g := float32(math.Exp(-float64(d * d / 2)))
				col, r = col.Mix(theme.Attention, g), r*(1+0.5*g)
			}
			s, co := math.Sincos(2*math.Pi*float64(i)/n - math.Pi/2)
			x, y := cx+out*ringR*float32(co), cy+out*ringR*float32(s)
			p.Fill(ui.Rect{X: x - r, Y: y - r, W: 2 * r, H: 2 * r}, col.Alpha(out), r)
		}
		green := lit * motion.Ease(min(1, max(0, (join-0.6)/0.4)))
		p.Fill(ui.Rect{X: cx - 2.5, Y: cy - 2.5, W: 5, H: 5}, theme.Attention.Mix(theme.Success, green), 2.5)
	})
}

// linkSaid is how an agent stands, in words.
func linkSaid(w *linkChanges, k agentKind, st linkState, known bool, r registration) string {
	switch {
	case w.failed[k.tool]:
		return locales.ConnectFailed(k.name)
	case w.busy[k.tool] && w.joining[k.tool]:
		return locales.ConnectJoining()
	case w.busy[k.tool] && known:
		return locales.ConnectLeaving()
	case !known:
		return locales.ConnectReading()
	case st == linkOff:
		return locales.ConnectOff()
	case st == linkTaken:
		return locales.ConnectTaken(r.name)
	case st == linkUnread:
		return locales.ConnectUnread(k.name)
	}
	return locales.ConnectOn()
}

// linkMenu is a connected agent's ··· and its menu, which holds 断开: it shows while
// shown (the row under the pointer or the keys) or while its menu is open, its middle
// dot amber while open.
func (a *App) linkMenu(c *ui.Context, k agentKind, r registration, shown bool) {
	l := &a.capture.links
	open := l.menu == k.tool
	m := ui.MenuBase(c.Key("menu"), &open)
	if l.menus == nil {
		l.menus = map[string]*ui.Handle{}
	}
	h := l.menus[k.tool]
	if h == nil {
		h = &ui.Handle{}
		l.menus[k.tool] = h
	}
	t := m.Trigger.Bind(h).Label(locales.ConnectMore(k.name)).Size(agentEnd, agentEnd).Radius(6).Center().FocusRing(false)
	if l.refocus == "menu" {
		l.refocus, l.reasons = "", nil
		h.Focus(c)
	}
	if t.FocusVisible() {
		t.FocusRing(true)
	}
	ink, ground := theme.Icon, ui.Transparent
	if t.Hovered() || open {
		ink, ground = theme.Text, theme.Hover
	}
	t.Background(t.AnimateColor("bg", ground, a.ease(motion.FadeIn)))
	visible := shown || open || t.FocusVisible()
	t.Opacity(t.AnimateTo("o", map[bool]float32{true: 1}[visible], a.ease(motion.FadeIn)))
	fg := t.AnimateColor("fg", ink, a.ease(motion.FadeIn))
	t.Children(func() { a.dotIcon(c, t, "more", 16, iconLook{lit: open, ink: fg}) })
	m.Popup(func(panel ui.Element) {
		a.menuPanel(c, panel)
		panel.AttachTo(m.Trigger, ui.AnchorBottomRight, ui.AnchorTopRight).Margin(4, 0, 0, 0)
		if a.menuItem(c, m.Item(), locales.DisconnectButton(), false, "").Label(locales.DisconnectAgent(k.name)).Clicked() && !a.capture.changes.busy[k.tool] {
			delete(a.capture.changes.failed, k.tool)
			a.changeLink(k, false, func() (linkState, error) { return disconnectAgent(k, r) })
		}
	})
	l.menu = keepOpen(l.menu, k.tool, open)
}

// connectAll connects together each agent that can be (canConnect): each reads afresh
// and registers only when nothing of the name is there (connectAgent).
func (a *App) connectAll(r registration) {
	if !a.capture.links.asked {
		a.openLinks(r)
	}
	for _, k := range agentKinds {
		if a.canConnect(k) {
			delete(a.capture.changes.failed, k.tool)
			a.changeLink(k, true, func() (linkState, error) { return connectAgent(k, r) })
		}
	}
}

// canConnect tells whether connectAll would connect k: one found not connected, as read or
// as a change left it (a connecting that failed is tried again), with nothing under way.
// One not read yet waits for its reading: it may not be on this Mac; one whose
// disconnecting failed is still connected.
func (a *App) canConnect(k agentKind) bool {
	st, known := a.capture.links.state[k.tool]
	return !a.capture.changes.busy[k.tool] && known && st == linkOff
}

// linkApart tells whether k is listed apart, as one that cannot be connected.
func (a *App) linkApart(k agentKind) bool {
	w := &a.capture.changes
	if w.busy[k.tool] {
		return false
	}
	st, known := a.capture.links.state[k.tool]
	return w.failed[k.tool] || known && (st == linkMissing || st == linkTaken || st == linkUnread)
}

// linkOffer is what the rows' one button does: offer, connect those that can be;
// busy, wait for those being connected; neither while there is nothing to connect.
func (a *App) linkOffer() (offer, busy bool) {
	w := &a.capture.changes
	if a.opt.DataDir == "" {
		return false, false
	}
	for _, k := range agentKinds {
		busy = busy || w.busy[k.tool] && w.joining[k.tool]
		offer = offer || a.canConnect(k)
	}
	return offer && !busy, busy
}

// openLinks starts an opening of the panel: the rows show the agents as last read,
// those being changed as such, and each is read again quietly (recheckLink).
func (a *App) openLinks(r registration) {
	l := &a.capture.links
	l.gen++
	l.asked = true
	l.joined = map[string]time.Time{}
	l.refocus = ""
	if l.state == nil {
		l.state = map[string]linkState{}
	}
	for _, k := range agentKinds {
		a.recheckLink(k, r)
	}
}

// recheckLink reads again, off the window's thread, how k stands: the row shows what
// was known meanwhile, with no busy mark, and changes only when the reading does. A
// reading that does not answer plainly leaves a state known before as it was: most such
// are passing (an agent slow to start, a login), and an agent's broken settings show in
// the agent itself. One not on this Mac before is now: its command was found, and it is
// listed with why it could not be read. One that finds k otherwise than a change that
// failed left it ends that failure.
func (a *App) recheckLink(k agentKind, r registration) {
	l, w := &a.capture.links, &a.capture.changes
	gen, started := l.gen, w.started[k.tool]
	a.do(func() func() {
		st := agentLink(k, r)
		return func() {
			if l.gen != gen || w.busy[k.tool] || w.started[k.tool] != started {
				return // opened again meanwhile, or being changed or changed since it was read: that change's result stands
			}
			was, known := l.state[k.tool]
			if known && was != linkMissing && st == linkUnread {
				return
			}
			if !known || was != st {
				delete(w.failed, k.tool)
			}
			a.keepLink(k, st)
		}
	})
}

// keepLink has k stand at st, and keeps it in the library's folder when it changed.
// ponytail: two writes may land out of order, leaving one agent's older state on
// disk; the panel's next opening reads them all again.
func (a *App) keepLink(k agentKind, st linkState) {
	l := &a.capture.links
	if was, ok := l.state[k.tool]; ok && was == st {
		return
	}
	if l.state == nil {
		l.state = map[string]linkState{}
	}
	l.state[k.tool] = st
	if dir := a.opt.DataDir; dir != "" {
		kept := maps.Clone(l.state)
		a.do(func() func() { writeLinks(dir, kept); return nil })
	}
}

// linksFile keeps, in the library's integration folder, how each agent stood when
// last read; linkNames are the states it keeps, by name.
const linksFile = "links.json"

var linkNames = map[linkState]string{linkMissing: "missing", linkOff: "off", linkOn: "on", linkTaken: "taken"}

// loadLinks reads, off the window's thread, how the agents stood when last read, for
// the panel to show them at once.
func (a *App) loadLinks() {
	dir := a.opt.DataDir
	a.do(func() func() {
		known := readLinks(dir)
		return func() {
			if l := &a.capture.links; l.state == nil {
				l.state = known
			}
		}
	})
}

// readLinks are the states kept in dataDir; none when there are none to read.
func readLinks(dataDir string) map[string]linkState {
	out := map[string]linkState{}
	data, err := os.ReadFile(filepath.Join(packstore.IntegrationDir(dataDir), linksFile))
	var kept map[string]string
	if err != nil || json.Unmarshal(data, &kept) != nil {
		return out
	}
	for tool, name := range kept {
		for st, n := range linkNames {
			if n == name {
				out[tool] = st
			}
		}
	}
	return out
}

// writeLinks keeps state in dataDir, those it has a name for.
func writeLinks(dataDir string, state map[string]linkState) {
	kept := map[string]string{}
	for tool, st := range state {
		if n, ok := linkNames[st]; ok {
			kept[tool] = n
		}
	}
	if data, err := json.Marshal(kept); err == nil {
		_ = packstore.WriteFile(filepath.Join(packstore.IntegrationDir(dataDir), linksFile), data)
	}
}

// changeLink runs change, which talks to k's command, off the window's thread, and
// keeps how k stands after it, whether or not a panel shows k meanwhile, closed or
// opened again; joining, it connects k, which once connected says so and, in a panel
// that shows it, gathers its tick. Disconnected from the keys, in the opening that
// showed it, the keys go on to 连接 as it comes back; until then they stay on the ···.
func (a *App) changeLink(k agentKind, joining bool, change func() (linkState, error)) {
	l, w := &a.capture.links, &a.capture.changes
	if w.busy == nil {
		w.busy, w.joining, w.failed, w.started = map[string]bool{}, map[string]bool{}, map[string]bool{}, map[string]int{}
	}
	w.busy[k.tool], w.joining[k.tool] = true, joining
	w.started[k.tool]++
	was, known := l.state[k.tool]
	gen, keys := l.gen, a.kbd
	a.do(func() func() {
		st, err := change()
		return func() {
			delete(w.busy, k.tool)
			delete(w.joining, k.tool)
			a.keepLink(k, st)
			switch {
			case err != nil:
				w.failed[k.tool] = true
			case l.joined == nil: // no panel shows it: nothing to gather
			case joining && st == linkOn && !(known && was == linkOn):
				l.joined[k.tool] = time.Time{}
			case st != linkOn:
				delete(l.joined, k.tool)
				if !joining && keys && st == linkOff && l.gen == gen {
					l.refocus = "connect"
				}
			}
		}
	})
}
