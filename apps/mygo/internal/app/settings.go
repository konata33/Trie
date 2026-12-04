package app

import (
	"math"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"

	"trie/internal/locales"
	"trie/internal/motion"
	"trie/internal/theme"
)

// The settings panel (DESIGN.md 设置面板): its three sections listed down a column at
// its left, each its icon and name, and the one chosen on its right, untitled: the
// column says which it is. The panel is as tall as what the section holds, the column
// at least, up to its most, where a longer page scrolls inside it. Changing section,
// the selected ground goes to it, the pages cross where they are, and the panel grows
// or shrinks to the new one below the column, which stands still.

const (
	settingsW, settingsH = 680, 480
	settingsNavW         = 184
	settingsPad          = 32                                       // round a page
	settingsPageW        = settingsW - settingsNavW - 2*settingsPad // what a page lays out in
)

// The settings' sections, in the order the column lists them.
const (
	generalSection = iota
	connectionsSection
	storageSection
)

// settingsSections are the sections down the column, in their order: each its key, its
// icon and its name.
var settingsSections = [...]struct {
	key, icon string
	name      func() string
}{
	generalSection:     {"general", "settings", locales.SettingsGeneral},
	connectionsSection: {"connections", "terminal", locales.SettingsConnections},
	storageSection:     {"storage", "drive", locales.SettingsStorage},
}

// The column's icons beside settings' (DESIGN.md Icons), 16 across, their dots about
// 3px apart and one at every corner: 集成, a prompt's chevron and the cursor after it in
// amber, the coding agents it connects; 存储, a flat drive and its light in amber.
func init() {
	line := func(P [][2]float32, closed, acc bool) []dot {
		if closed {
			P = append(P, P[0])
		}
		var out []dot
		for i := 0; i+1 < len(P); i++ {
			p, q := P[i], P[i+1]
			n := max(1, int(math.Round(math.Hypot(float64(q[0]-p[0]), float64(q[1]-p[1]))/3)))
			for j := range n {
				u := float32(j) / float32(n)
				out = append(out, dot{x: (p[0] + (q[0]-p[0])*u) / 16, y: (p[1] + (q[1]-p[1])*u) / 16, r: 1.0 / 16, a: 1, acc: acc})
			}
		}
		if !closed {
			l := P[len(P)-1]
			out = append(out, dot{x: l[0] / 16, y: l[1] / 16, r: 1.0 / 16, a: 1, acc: acc})
		}
		return out
	}
	iconDots16["terminal"] = append(line([][2]float32{{2.75, 3.75}, {7.25, 8}, {2.75, 12.25}}, false, false),
		line([][2]float32{{9.25, 12.25}, {14, 12.25}}, false, true)...)
	iconDots16["drive"] = append(line([][2]float32{{2, 4.5}, {14, 4.5}, {14, 11.5}, {2, 11.5}}, true, false),
		dot{x: 11.0 / 16, y: 0.5, r: 1.15 / 16, a: 1, acc: true})
}

// settingsHeight is the panel's most height in a window h tall: 480, and 64 clear above and below it.
func settingsHeight(h float32) float32 { return max(320, min(settingsH, h-128)) }

// swapInPlace is how one content gives way to another where it stands:
// the old fading over FadeOut, the new over FadeIn.
func swapInPlace() ui.ElementTransition {
	return ui.ElementTransition{Duration: motion.FadeIn, Ease: motion.Ease, ExitDuration: motion.FadeOut, ExitEase: motion.Ease,
		Enter: &ui.Motion{}, Exit: &ui.Motion{}, Colors: true}
}

func (a *App) settingsView(c *ui.Context) {
	l := &a.layers
	// As tall as the taller of the column and the page, shrinking to the panel's most.
	ui.Row(c.Key("settings")).Width(settingsW).Shrink(1).MinHeight(0).AlignItems(ui.Stretch).Children(func() {
		a.settingsNav(c)
		ui.Scroll(c.Key(l.section)).Grow(1).MinWidth(0).Scrollbars(false).Transition(a.tr(c, swapInPlace())).Children(func() {
			page := ui.Column(c.Key("page")).Padding(24, settingsPad, settingsPad, settingsPad)
			page.Role(ui.RoleTabPanel).Label(settingsSections[l.section].name()).Children(func() {
				switch l.section {
				case generalSection:
					a.generalPage(c)
				case connectionsSection:
					a.connectionsPage(c)
				case storageSection:
					a.storagePage(c)
				}
			})
		})
	})
}

// settingsNav is the column of sections, a step darker than the page: each its icon and
// name on a row, the one showing in text on the selected ground, its icon's accent
// amber; the others text-2, the pointer's ground gliding between them. Choosing
// another, the ground and the two names' brightness go to it on one value, on the follow spring, and the
// icons' accents light and dim where they are.
func (a *App) settingsNav(c *ui.Context) {
	l := &a.layers
	col := ui.Column(c.Key("nav")).Width(settingsNavW).Shrink(0).Padding(24, 12).Gap(2).Background(theme.SettingsNav).
		Role(ui.RoleTabList).Label(locales.SettingsSections())
	col.Children(func() {
		cr := a.carry(c, col, settingsSections[l.section].key, true, motion.Follow)
		rows := map[string]ui.Rect{}
		var over ui.Rect
		for i, s := range settingsSections {
			on := i == l.section
			b := ui.ButtonBase(c.Key(s.key)).Role(ui.RoleTab).Label(s.name()).AccessSelected(on).Height(32).Padding(0, 10).Gap(10).
				Radius(6).AlignItems(ui.Center).Justify(ui.Start).FocusRing(false)
			if b.Clicked() {
				l.section = i
			}
			hover := b.Hovered() && !on
			if hover {
				over = b.LayoutBounds()
			}
			if b.FocusVisible() {
				b.FocusRing(true)
			}
			// How far it is the one showing, on the light's value.
			k := float32(0)
			switch {
			case cr.from != "" && s.key == cr.to:
				k = cr.p
			case cr.from != "" && s.key == cr.from:
				k = 1 - cr.p
			case on:
				k = 1
			}
			words := b.AnimateColor("fg", map[bool]ui.Color{true: theme.Text, false: theme.Text2}[hover], a.ease(motion.FadeIn)).Mix(theme.Text, k)
			ink := b.AnimateColor("ink", map[bool]ui.Color{true: theme.Text, false: theme.Icon}[hover], a.ease(motion.FadeIn)).Mix(theme.Text, k)
			b.Children(func() {
				a.dotIcon(c, b, s.icon, 16, iconLook{lit: on, ink: ink}).TextColor(ink)
				ui.Text(c, s.name()).TextColor(words).NoWrap()
			})
			rows[s.key] = b.LayoutBounds()
		}
		a.pointerGround(c, col, over, &l.nav)
		box, to := col.LayoutBounds(), rows[cr.to]
		if to.W <= 0 || box.W <= 0 {
			return // not laid out yet
		}
		r := to
		if from, ok := rows[cr.from]; ok {
			r.Y = from.Y + (to.Y-from.Y)*cr.p
		}
		ui.Box(c.Key("ground")).Absolute().ZIndex(-1).Radius(6).Background(theme.Selected).IgnoreInput(true).
			Left(r.X-box.X).Top(r.Y-box.Y).Size(r.W, r.H)
	})
}

// settingRow is a setting: its name at the left, its control at the right, between
// two rules.
func settingRow(c *ui.Context, key, name string, control func()) {
	ui.Column(c.Key(key)).Children(func() {
		rule(c)
		ui.Row(c.Key("row")).Height(56).AlignItems(ui.Center).Gap(12).Children(func() {
			ui.Text(c, name).FontWeight(500).Grow(1).MinWidth(0).NoWrap()
			control()
		})
		rule(c)
	})
}

// rule is a 1px line across what holds it.
func rule(c *ui.Context) ui.Element { return ui.Box(c).Height(1).Background(theme.Line).Shrink(0) }

// generalPage is 通用: the interface's language.
func (a *App) generalPage(c *ui.Context) {
	ui.Column(c.Key("rows")).Children(func() {
		settingRow(c, "language", locales.SettingsLanguage(), func() { a.languageChoice(c) })
	})
}

// connectionsPage is 集成: the agents, and under them, at the right, the one button
// that connects all those that can be, while there are any.
func (a *App) connectionsPage(c *ui.Context) {
	a.agentRows(c)
	if a.opt.DataDir == "" {
		return
	}
	offer, busy := a.linkOffer()
	look := map[bool]string{true: "offer"}[offer || busy]
	ui.Row(c.Key(look)).Justify(ui.End).Margin(16, 0, 0, 0).Transition(a.tr(c, swapInPlace())).Children(func() {
		l := &a.capture.links
		switch {
		case look == "" && l.refocus == "connecting":
			l.refocus = "menu" // 连接 has gone with all connected: the keys go on to the first one's ···
		case look != "" && !busy && l.refocus == "connecting":
			l.refocus = "" // some failed: the keys stay on 连接, to try again
		}
		if look == "" {
			return
		}
		b := a.button(c, locales.ConnectButton(), btnOpt{kind: primary, key: "connect", loading: busy}).Bind(&l.connect)
		if l.refocus == "connect" {
			l.refocus = ""
			l.connect.Focus(c)
		}
		if b.Clicked() && !busy {
			l.refocus = map[bool]string{true: "connecting"}[a.kbd]
			a.connectAll(ourRegistration(a.opt.DataDir, mygo.IsDev()))
		}
	})
}

// languageRow is 界面语言 and its two choices, as the first-run panel shows it.
func (a *App) languageRow(c *ui.Context) {
	ui.Row(c.Key("language")).AlignItems(ui.Center).Gap(12).Children(func() {
		ui.Text(c, locales.SettingsLanguage()).FontSize(theme.Item).FontWeight(600).LineHeight(1.45).Grow(1)
		a.languageChoice(c)
	})
}

// languageChoice is the interface's two languages, each in its own words.
// ponytail: no way back to 跟随系统 here once one is chosen (System Settings'
// language of the app has it); add a third choice if readers miss it.
func (a *App) languageChoice(c *ui.Context) {
	lang := map[bool]int{true: 0, false: 1}[strings.HasPrefix(i18n.Locale(), "zh")]
	was := lang
	a.segmented(c, "language", locales.SettingsLanguage(), []string{"中文", "English"}, &lang)
	if lang != was && a.opt.SetLocale != nil {
		a.opt.SetLocale([]string{"zh-Hans", "en"}[lang])
	}
}
