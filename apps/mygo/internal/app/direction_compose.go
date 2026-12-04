package app

import (
	"math"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"trie/internal/directions"
	"trie/internal/locales"
	"trie/internal/motion"
	"trie/internal/theme"
)

// 新建方向's card (PAGES.md 方向 新建), as agent tools draw their input boxes: what the reader writes, the references
// under it as attachments, and at its foot the send button; over its top edge the seat of the agent's mark
// (direction_mark.go).

const (
	composeW   = 520 // the card
	composePad = 20  // the card's padding left and right of what it holds
	seatD      = 44  // the round the mark sits in, its middle on the card's top edge
	attachW    = 64  // a reference, as an attachment
	attachH    = 48
)

// seat is the round the agent's mark sits in, its middle on the card's top edge, half over it: elevated as the card is,
// its fine edge taking over from the card's where that passes under it.
func (a *App) seat(c *ui.Context, words string) {
	ui.Box(c.Key("seat")).Absolute().Top(-seatD/2).Left((composeW-seatD)/2).Size(seatD, seatD).Radius(seatD/2).
		Background(theme.Elevated).InsetShadow(0, 0, 0, 1, theme.LineSoft).Center().AccessHidden(true).
		HitTest(func(x, y float32, r ui.Rect) bool { // its round alone: past it, the shade's
			dx, dy := x-(r.X+r.W/2), y-(r.Y+r.H/2)
			return dx*dx+dy*dy <= r.W*r.W/4
		}).Children(func() {
		a.agentMark(c, 24, words)
	})
}

// attachments are the references, 16 under the words: pictures 64 × 48 in a row, 8 apart, wrapping; past the card's
// height they scroll in it, fading at an edge with more past it.
func (a *App) attachments(c *ui.Context, f *dirForm) {
	if len(f.refs) == 0 {
		return
	}
	sc := ui.Scroll(c.Key("refs")).TrackScroll(&f.scroll).Margin(16, 0, 0, 0).Shrink(1).MinHeight(0).FillWidth().Scrollbars(false)
	fadeEdges(sc, f.scroll)
	sc.Children(func() {
		ui.Row(c.Key("list")).FillWidth().Wrap().Gap(8).Role(ui.RoleList).Label(locales.DirectionRefs()).Children(func() {
			for i, r := range f.refs {
				a.attachment(c, r, f.focus == r.ID, func() {
					f.refs = slices.DeleteFunc(slices.Clone(f.refs), func(x directions.Ref) bool { return x.ID == r.ID })
					switch {
					case !a.kbd || len(f.refs) == 0:
						f.focus = "field"
					case i < len(f.refs):
						f.focus = f.refs[i].ID
					default:
						f.focus = f.refs[i-1].ID
					}
				})
			}
		})
	})
}

// attachment is a reference on the card: its picture (a design's own, an article's writer's face), not a button, as
// nothing opens from here; pointed at, its name and where it is from on its tip, and in its corner the way to take it
// out, 16 across, which alone the keys reach, named for what it takes out; focus gives it the focus.
func (a *App) attachment(c *ui.Context, r directions.Ref, focus bool, remove func()) {
	name, tip := a.refName(r.ID), a.refTip(r.ID)
	cell := ui.Box(c.Key("ref:"+r.ID)).Size(attachW, attachH).Shrink(0).Role(ui.RoleListItem).Label(name)
	cell.Children(func() {
		ui.Box(c.Key("picture")).Radius(6).ClipX().ClipY().Children(func() {
			a.refThumb(c, r.ID, attachW, attachH)
			ui.Box(c).Absolute().Fill().Radius(6).IgnoreInput(true).AccessHidden(true).InsetShadow(0, 0, 0, 1, theme.LineSoft)
		})
		rm := ui.ButtonBase(c.Key("remove")).Label(locales.DirectionRemoveRefNamed(tip)).Absolute().Top(4).Right(4).Size(16, 16).
			Radius(8).Background(theme.Shade).Center().FocusRing(false)
		if focus {
			rm.Focus()
			a.dirs.form.focus = ""
		}
		if rm.FocusVisible() {
			rm.FocusRing(true)
		}
		show := float32(0)
		if cell.Hovered() || rm.FocusVisible() {
			show = 1
		}
		rm.Opacity(rm.AnimateTo("show", show, a.ease(motion.FadeIn)))
		if rm.Clicked() {
			remove()
		}
		rm.Children(func() { a.icon(c, "close", 12, false) })
	})
	a.tip(c, cell, tip, false)
}

// composeFoot is the card's foot, 12 under what is over it: the send button on the right, as far from the card's right
// edge as from its foot, under the way to close it; with an AI on this Mac, the switch of what it goes to on the left,
// its mark in line with the words written over it.
func (a *App) composeFoot(c *ui.Context, f *dirForm) {
	ui.Row(c.Key("foot")).AlignSelf(ui.Stretch).Shrink(0).AlignItems(ui.Center).Gap(8).Margin(12, 10-composePad, 0, -switchLead).
		Children(func() {
			if a.anyAgent() {
				a.agentSwitch(c, "new", a.formPick(f), func(pk agentPick) {
					f.agent = pk.agent
					a.choosePick("", pk)
				})
			}
			ui.Box(c).Grow(1)
			if a.sendButton(c, false, blank(f.words)).Clicked() {
				f.enter = true // sent in the next build, as Enter is, the card set to fade where it is (directionLayer)
				c.Invalidate()
			}
		})
}

const (
	switchLead  = 6   // the AI switch's padding left of its mark, as a pill's on the side of an icon before its words
	agentMenuW  = 304 // the AI switch's menu, from its left edge: in a direction's composer, as far in from the right
	agentMarkSz = 16  // an AI's mark, on the switch and in its menu
	modelMost   = 132 // a model's name on the switch at most, cut short past it: the longest switch fits the composer
)

// agentSwitch is what a round goes to, at the foot of a direction's composer and of 新建方向 (PAGES.md 方向 AI 开关): a
// small secondary pill, as 定稿… is, so that it reads as a control at rest: the AI's mark in its maker's colour, the
// model, the effort after a dot in text-2, a step under the model and clear of the contrast floor on the pill's ground,
// where muted is not, and a mark that it opens, muted. Pointed at or open it lights as the pills do; not
// amber, which is the reader's. A model's name longer than modelMost is cut short. Its menu opens over it (agentMenu):
// Enter, Space or ↓ open it, Esc closes it back to the switch. choose hears what is chosen in it.
//
// What it shows changes in place, as the notice's words do: the pill's width moves over SwapIn, its mark at its right
// edge; the words' letters go where they stand in the new words (Morph), uncovered or covered by the edge as it moves;
// the AI's mark gives way to the other's. An effort taken away, as by a model that takes none, fades out where it
// stood as the pill closes over it. Under less motion the words fade where they are and the width changes at once,
// once a going effort has faded; after a key, all of it does.
func (a *App) agentSwitch(c *ui.Context, key string, cur agentPick, choose func(agentPick)) ui.Element {
	slot := "agent:" + key
	open := a.layers.menu == slot
	m := ui.MenuBase(c.Key(slot), &open)
	t := m.Trigger.Label(a.switchLabel(cur)).Height(24).Padding(0, 8, 0, switchLead).Radius(12).AlignItems(ui.Center).
		Shrink(1).MinWidth(0).ClipX().FontSize(theme.Label).LineHeight(16.0 / theme.Label).FocusRing(false)
	swap := motion.Follow
	t.Transition(a.tr(c, ui.ElementTransition{Animation: &swap, Width: true}))
	words := ui.ContentTransition{Morph: !a.still(c), Animation: &swap}
	ground := theme.Selected
	switch {
	case a.pressing(t):
		ground = theme.Pressed
	case t.Hovered() || open:
		ground = theme.FollowHover
	}
	t.Background(t.AnimateColor("bg", ground, a.ease(motion.FadeIn)))
	if t.FocusVisible() {
		t.FocusRing(true)
	}
	t.Children(func() {
		// Each AI's mark its own: another AI's fades in where it stands as the one before fades away in its own colour.
		ui.Icon(c.Key("mark:"+string(cur.agent)), agentMarkOf(cur.agent)).Size(agentMarkSz, agentMarkSz).Shrink(0).
			TextColor(agentInk(cur.agent)).Transition(a.tr(c, ui.ElementTransition{Animation: &swap, Position: true,
			Enter: &ui.Motion{}, Exit: &ui.Motion{}}))
		// The words, which take the room the pill has as its width moves, covered past it.
		box := ui.Box(c.Key("words")).Grow(1).Shrink(1).MinWidth(0).ClipX().Margin(0, 0, 0, 6)
		box.Children(func() {
			model := a.modelName(cur.agent, cur.model)
			nameW := min(wholeWidth(model), modelMost)
			// The effort shown, and where it stood in the line: kept as it goes.
			was := ui.Local(t, "effort", func() effortShown { return effortShown{} })
			e := effortName(cur.effort)
			switch {
			case e != "":
				*was = effortShown{"· " + e, nameW + 4}
			case a.kbd:
				*was = effortShown{}
			}
			going := e == "" && was.words != ""
			line := ui.Row(c.Key("line")).Shrink(0).AlignItems(ui.Center)
			if going && a.still(c) {
				line.MinWidth(was.at + wholeWidth(was.words)) // the pill keeps its room until it has faded
			}
			line.Children(func() {
				name := ui.Text(c, model).Width(nameW).FontSize(theme.Label).LineHeight(16.0 / theme.Label).
					TextColor(theme.Text).SingleLine().Ellipsis("…").Shrink(0)
				if !a.kbd {
					name.ContentTransition(words)
				}
				if was.words == "" {
					return
				}
				effort := ui.Text(c.Key("effort"), was.words).Width(wholeWidth(was.words)).FontSize(theme.Label).
					LineHeight(16.0/theme.Label).TextColor(theme.Text2).NoWrap().Shrink(0).Margin(0, 0, 0, 4)
				if !going {
					effort.Opacity(effort.AnimateTo("shown", 1, a.ease(motion.FadeIn)))
					if !a.kbd {
						effort.ContentTransition(words)
					}
					return
				}
				effort.Absolute().Left(was.at).Top(0).Margin(0).Opacity(effort.AnimateTo("shown", 0, a.ease(motion.FadeOut)))
				if effort.Settled("shown") {
					*was = effortShown{}
				}
			})
		})
		a.dotIcon(c, t, "forward", 12, iconLook{turn: 90, ink: theme.Muted}).TextColor(theme.Muted).Shrink(0).Margin(0, 0, 0, 4)
	})
	m.Popup(func(panel ui.Element) { a.agentMenu(c, m, panel, cur, choose) })
	a.layers.menu = keepOpen(a.layers.menu, slot, open)
	return t
}

// effortShown is the effort the AI switch shows, its words, and where they stand in its line, at.
type effortShown struct {
	words string
	at    float32
}

// wholeWidth is how wide words are on the switch, 12px, with a point to spare as the notice's words have, rounded up
// to a whole point: what comes after them, and the switch's edge, stand on whole pixels at 1× and 2×.
func wholeWidth(words string) float32 {
	return float32(math.Ceil(float64(textWidth(words, theme.Label) + 1)))
}

// agentMenu is the switch's menu, over it (DESIGN.md 弹出面板), as T3 Code's picker has the AI, the model and the effort
// in one layer: with both AIs on this Mac, a row of the two, which changes the AI, with what was last chosen for it, the
// menu staying; the AI's models, a row each, the one chosen on the selected ground and checked, which chooses it and
// closes the menu; under a line, 思考强度 over a row of the efforts the model takes, which changes it, the menu staying.
// The keys go down the rows, and along a row with ← and →.
func (a *App) agentMenu(c *ui.Context, m ui.MenuParts, panel ui.Element, cur agentPick, choose func(agentPick)) {
	// The app's menu, with a faint light along its top edge inside it, as the composer has; grown out of the switch from
	// 0.96 as menus are, and shrinking back into it as it fades. As tall as what it holds as that moves, the models' list
	// on the follow spring, rather than going there on a curve of its own behind it and scrolling what it does not hold.
	a.menuPanel(c, panel).Width(agentMenuW).Label(locales.DirectionAgentMenu()).InsetShadow(0, 1, 0, 0, theme.Hover)
	grow := motion.Menu()
	grow.Exit, grow.Colors = grow.Enter, true
	panel.Transition(a.tr(c, grow)).AttachTo(m.Trigger, ui.AnchorTopLeft, ui.AnchorBottomLeft).Margin(0, 0, 8, 0)
	if a.bothAgents() {
		agents := []directions.Agent{directions.Claude, directions.Codex}
		a.menuSegments(c, m, "agents", locales.DirectionAgentGroup(), len(agents), slices.Index(agents, cur.agent),
			func(i int) string { return agentName(agents[i]) },
			func(i int, lit bool, ink ui.Color) {
				mark := theme.Icon
				if lit {
					mark = agentInk(agents[i])
				}
				ui.Icon(c, agentMarkOf(agents[i])).Size(agentMarkSz, agentMarkSz).Shrink(0).TextColor(mark)
				ui.Text(c, agentName(agents[i])).TextColor(ink).NoWrap()
			},
			func(i int) { choose(a.lastPick(agents[i])) })
		ui.Box(c.Key("gap")).Height(4).AccessHidden(true)
	}
	// The AI's models, a row each: another AI's fade in where its own fade out (DESIGN.md 原地换内容), the list's height
	// moving to theirs on the follow spring, what of either it does not hold cut off at its foot.
	models := a.modelsOf(cur.agent)
	list := ui.Column(c.Key("models")).FillWidth().ClipY()
	if h := float32(32 * len(models)); a.kbd || a.still(c) {
		list.Height(list.Jump("h", h))
	} else {
		list.Height(list.AnimateTo("h", h, motion.Follow))
	}
	list.Children(func() {
		ui.Column(c.Key(cur.agent)).FillWidth().Transition(a.fades(c)).Children(func() {
			for _, md := range models {
				if a.modelItem(c, m.RadioItem(md.ID == cur.model), a.modelName(cur.agent, md.ID), md.ID == cur.model).Clicked() {
					choose(a.fit(agentPick{agent: cur.agent, model: md.ID, effort: cur.effort}))
				}
			}
		})
	})
	var efforts []string
	if i := slices.IndexFunc(models, func(md directions.Model) bool { return md.ID == cur.model }); i >= 0 {
		efforts = models[i].Efforts
	}
	// 思考强度 under its line, while the model takes efforts: another model taking none, it fades out where it is as the
	// menu closes up over it on the follow spring, and back, it fades in as the menu opens for it (DESIGN.md 原地换内容).
	h := float32(0)
	if len(efforts) > 0 {
		h = effortsH
	}
	room := ui.Column(c.Key("effort")).FillWidth().ClipY()
	if a.kbd || a.still(c) {
		room.Height(room.Jump("h", h))
	} else {
		room.Height(room.AnimateTo("h", h, motion.Follow))
	}
	room.Children(func() {
		if len(efforts) == 0 {
			return
		}
		ui.Column(c.Key("in")).FillWidth().Shrink(0).Transition(a.fades(c)).Children(func() {
			ui.Box(c.Key("rule")).FillWidth().Height(1).Margin(4, 0, 0, 0).Background(theme.Line).AccessHidden(true)
			ui.Text(c, locales.DirectionEffort()).FontSize(theme.Label).LineHeight(16.0/theme.Label).TextColor(theme.Muted).
				Padding(8, 8, 6, 8).NoWrap().AccessHidden(true)
			// Another model taking other efforts, the row fades over to theirs where it is.
			ui.Column(c.Key("efforts:" + strings.Join(efforts, " "))).FillWidth().Transition(a.fades(c)).Children(func() {
				a.menuSegments(c, m, "efforts", locales.DirectionEffort(), len(efforts), slices.Index(efforts, cur.effort),
					func(i int) string { return effortName(efforts[i]) },
					func(i int, _ bool, ink ui.Color) { ui.Text(c, effortName(efforts[i])).TextColor(ink).NoWrap() },
					func(i int) { choose(agentPick{agent: cur.agent, model: cur.model, effort: efforts[i]}) })
			})
		})
	})
}

// effortsH is how tall 思考强度 is in the switch's menu, as agentMenu lays it out: its line and the 4 over it, its title,
// a 16 line with 8 over and 6 under, and the efforts' row (menuSegments).
const effortsH = 4 + 1 + 8 + 16 + 6 + 32

// menuSegments is a row of n choices in a menu, as a segmented control has them (segmented): 32 tall within a fine
// edge, the one chosen, at, on the selected ground, which slides to the one chosen; the words of the others text-2, text
// as the pointer or the keys come to them, the keys' ringed (keyFocus). Chosen, one keeps the menu open. name is what
// screen readers call choice i;
// draw draws it, lit while chosen or come to, its words in ink; picked hears the one chosen.
func (a *App) menuSegments(c *ui.Context, m ui.MenuParts, key, label string, n, at int, name func(int) string,
	draw func(i int, lit bool, ink ui.Color), picked func(int)) {
	m.Group(func(row ui.Element) {
		row.Label(label).FillWidth().Height(32).Padding(2).Radius(6).InsetShadow(0, 0, 0, 1, theme.Line).Shrink(0)
		var ground ui.Rect
		for i := range n {
			it := m.RadioItem(i == at).KeepOpen().Label(name(i)).Height(28).Padding(0, 8).Radius(6).Grow(1).
				AlignItems(ui.Center).Justify(ui.Center).Gap(6)
			if it.Clicked() && i != at {
				picked(i)
			}
			if i == at {
				ground = it.LayoutBounds()
			}
			keys := it.Highlighted() && a.kbd
			if keys {
				it.InsetShadow(0, 0, 0, 2, theme.Focus) // keyFocus
			}
			lit := i == at || keys || it.Hovered()
			ink := theme.Text2
			if lit {
				ink = theme.Text
			}
			fg := it.AnimateColor("fg", ink, a.ease(motion.FadeIn))
			it.Children(func() { draw(i, lit, fg) })
		}
		a.slideGround(c, row, segmentMatch{key}, ground, false)
	})
}

// keyFocus: the item the keys are on in the switch's menu has the focus's own look drawn inside it, 2 wide in amber, as
// the selected ground marks the one chosen there; MyGo rings only the element with the focus, which is the menu.

// modelItem is a model's row in the switch's menu, 32 tall, its name in text: the one chosen on the selected ground,
// checked at its end, as Cursor and T3 Code mark it; the pointer's ground gliding to the row under it (menuGround); the
// keys' ringed (keyFocus).
func (a *App) modelItem(c *ui.Context, it ui.Element, name string, chosen bool) ui.Element {
	it.Label(name).Height(32).Padding(0, 8).Radius(6).AlignItems(ui.Center).Gap(8)
	keys := it.Highlighted() && a.kbd
	if chosen {
		it.Background(theme.Selected)
	}
	switch {
	case keys:
		it.InsetShadow(0, 0, 0, 2, theme.Focus) // keyFocus
	case it.Hovered() && !a.kbd:
		h := &a.layers.hover
		h.next = it.LayoutBounds()
		if h.next != h.at {
			c.Invalidate() // the pointer's ground goes there in the next build (menuGround)
		}
	}
	return it.Children(func() {
		ui.Text(c, name).TextColor(theme.Text).SingleLine().Ellipsis("…").Shrink(1).MinWidth(0)
		ui.Box(c).Grow(1)
		if chosen {
			a.icon(c, "check", 14, false).TextColor(theme.Text).Shrink(0)
		}
	})
}

// agentMarkOf is AI ag's mark (agentMarks), in the colour of the words around it.
func agentMarkOf(ag directions.Agent) *ui.SVG {
	if ag == directions.Codex {
		return agentMarks["codex"]
	}
	return agentMarks["claude"]
}

// agentInk is AI ag's mark in its maker's colour, as a connected agent's tile shows it (agentTile): Claude's
// terracotta, OpenAI's white.
func agentInk(ag directions.Agent) ui.Color {
	if ag == directions.Codex {
		return theme.Text
	}
	return theme.BrandClaude
}

// refTip is reference id as its tip names it: its name, and where it is from.
func (a *App) refTip(id string) string {
	if from := a.refFrom(id); from != "" {
		return a.refName(id) + " · " + from
	}
	return a.refName(id)
}
