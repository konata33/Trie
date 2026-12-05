// Package motion is Trie's motion in one place: every duration and
// curve the app animates with lives here. Nothing else in the app writes a
// duration, an easing or a spring.
//
// The app moves at three speeds (DESIGN.md 速度): Follow, a spring of 0.3 s
// without bounce; Carry, one of 0.5 s; and FadeIn and FadeOut along Ease for
// colours and opacities. What moves otherwise is named below for what it is:
// a drawing's act, a breath, a loading mark, a still held over a board.
package motion

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"trie/internal/theme"
)

// Ease is the one easing: Material 3's standard curve, a smooth
// deceleration.
var Ease = ui.CubicBezier(ease[0], ease[1], ease[2], ease[3])

var ease = [4]float32{0.2, 0, 0, 1}

// EaseCSS is Ease as CSS writes it, for what a web page fades along.
func EaseCSS() string {
	return fmt.Sprintf("cubic-bezier(%g, %g, %g, %g)", ease[0], ease[1], ease[2], ease[3])
}

// Breathe is half a breath of what waits for its content, a placeholder or a dot.
const Breathe = 1400 * time.Millisecond

// How far a press shrinks a picture it presses.
const Pressed = 0.97

// Satellite is the favourite's satellite coming round to the top, 60 ms
// behind the arc's end, without going past it.
var Satellite = ui.Animation{Spring: ui.SpringOptions{Duration: 500 * time.Millisecond}, Delay: 60 * time.Millisecond}

// Carry is the standard speed (DESIGN.md 速度): a spring of 0.5 s without
// bounce, for a layer growing, a page changing, a list making room and what
// travels to a new place. CarryFor is how long it takes.
var Carry = Travel(CarryFor)

const CarryFor = 500 * time.Millisecond

// Scroll is how a page scrolls itself to a place, a heading, a tick of a time rail or a picture picked: Carry, at rest
// within half a pixel of it, so that words drawn on whole pixels do not step a pixel once the page looks still.
var Scroll = func() ui.Animation {
	a := Carry
	a.Spring.Precision = 0.5
	return a
}()

// A colour or an opacity changing, as what comes and goes where it stands:
// in over FadeIn, out over FadeOut, along Ease.
const FadeIn, FadeOut = 150 * time.Millisecond, 100 * time.Millisecond

// A press on an icon button sends a ring of light out from where it went
// down, RingSpeed px a second, gone over Ring (DESIGN.md 按下).
// RingFade is how its light falls off as it goes, e^(−t/RingFade).
const (
	Ring      = 900 * time.Millisecond
	RingFade  = 320 * time.Millisecond
	RingSpeed = 70
)

// Special curves, named so no one writes their own.
var (
	// Flight is a long flight across the window, as an avatar into its
	// new sidebar row: it leaves gently, carries through, long damped tail.
	Flight = ui.CubicBezier(0.45, 0, 0.15, 1)
	// Brake is an exact quadratic ease-out: it starts at the speed
	// something already has and stops at zero, as a spinning icon.
	Brake = ui.CubicBezier(0.333, 0.667, 0.667, 1)
)

// CSS's ease-out and ease-in-out keywords, which the ground lights up and
// melts along.
var (
	cssEaseOut   = ui.CubicBezier(0, 0, 0.58, 1)
	cssEaseInOut = ui.CubicBezier(0.42, 0, 0.58, 1)
)

// FollowEase is Follow from rest as an easing over FollowFor, for what is
// timed along it rather than sprung: a copy leaving, a layer closing.
func FollowEase(t float32) float32 {
	if t >= 1 {
		return 1
	}
	return followAt(max(0, t)) / followAt(1)
}

func followAt(t float32) float32 {
	x := settleRate * float64(t)
	return float32(1 - (1+x)*math.Exp(-x))
}

// travelRate is the travel spring's rate: a critically damped spring,
// 1 − (1 + 7.4t)·e^(−7.4t) over the travel's length, which gives the 25
// travelStops within 5e-5.
const travelRate = 7.4

// travelStops is the travel spring sampled over 24 equal steps, joined by
// straight lines.
var travelStops = [...]float32{0, 0.0388, 0.1274, 0.2367, 0.3494, 0.456, 0.5519, 0.6352, 0.7058, 0.7646, 0.813,
	0.8522, 0.8838, 0.909, 0.9291, 0.9449, 0.9573, 0.967, 0.9745, 0.9804, 0.985, 0.9885, 0.9912, 0.9933, 1}

// TravelEase is the travel spring as an easing, for what is timed
// along it rather than sprung, as the words' crossfade within their travel.
func TravelEase(t float32) float32 {
	if t <= 0 {
		return 0
	}
	if t >= 1 {
		return 1
	}
	n := float32(len(travelStops) - 1)
	i := int(t * n)
	return travelStops[i] + (travelStops[i+1]-travelStops[i])*(t*n-float32(i))
}

// settleRate is how a spring of a duration without bounce
// settles: within 0.001 of its target at the end, (1 + x)·e^(−x) = 0.001.
const settleRate = 9.2348

// Travel is how something goes a long way over d, a title, a face, a name
// or an article's ground: the travel spring, which does not bounce.
// MyGo's spring Duration is the period of the undamped spring, as
// SwiftUI's, 2π/ω, so the same curve over d is a spring of d·2π/7.4; it
// gets within 0.6% of the way at d and settles after.
func Travel(d time.Duration) ui.Animation {
	return spring(d, travelRate)
}

// Follow is the quick speed (DESIGN.md 速度), how an interruptible move
// goes: a selection sliding between items, a box changing size, a bar
// tucking away, a count rolling, what leaves shrinking where it was. A
// spring of 0.3 s without bounce, which settles in FollowFor.
var Follow = spring(FollowFor, settleRate)

// FollowFor is how long Follow takes to settle.
const FollowFor = 300 * time.Millisecond

// FollowCSS is Follow from rest as a CSS timing function over FollowFor, for what a web page moves along with
// something Follow moves: the spring sampled every FollowFor/followSteps and joined by straight lines, as linear()
// draws them; and a cubic-bezier within 2.5% of it, for a web engine without linear().
func FollowCSS() (linear, bezier string) {
	var b strings.Builder
	b.WriteString("linear(0")
	for i := 1; i < followSteps; i++ {
		fmt.Fprintf(&b, ", %.4f", Follow.Spring.Progress(FollowFor*time.Duration(i)/followSteps))
	}
	b.WriteString(", 1)")
	return b.String(), "cubic-bezier(0.29, 0.48, 0.03, 1)"
}

// followSteps are FollowCSS's steps: 5 ms each, within a pixel of the spring over a move of 300.
const followSteps = 60

func spring(d time.Duration, rate float64) ui.Animation {
	return ui.Animation{Spring: ui.SpringOptions{Duration: time.Duration(float64(d) * 2 * math.Pi / rate)}}
}

// LayDown is a paper lifted over the window laid down where it rests, as a card dropped where it goes settles: from 1,
// lifted, to 0, resting, along Carry. Lifted is how much larger it shows lifted.
var LayDown = []ui.Keyframe{{At: 0, Value: 1}, {At: CarryFor, Value: 0, Ease: TravelEase}}

const Lifted = 1.02

// NonMotion returns a for a value that moves nothing, as a light or a
// crossfade: it keeps its time under less motion.
func NonMotion(a ui.Animation) ui.Animation {
	a.NonMotion = true
	return a
}

// Fade is how a value that moves nothing goes over d, as an opacity or a
// blur the view drives: along Ease, and on time under less motion too.
func Fade(d time.Duration) ui.Animation {
	return ui.Animation{Duration: d, Ease: Ease, NonMotion: true}
}

// Depth is which way the content area changes page.
type Depth uint8

const (
	Side Depth = iota // the sidebar's tabs: only the focus changes
	Deep              // into an article or an author
	Back              // out of one
)

// Defocus is how far a page crossing blurs, at most.
const Defocus = 3

// Recede is how far what is let go of in place backs away as it goes out of focus: a tab's page as another is chosen,
// the first screen's picture under the one picked, a work's page under the next.
const Recede = 0.985

// Crossing is how the content area changes page: the page left lets
// go out of focus over Out, scaling to To; the next comes into focus over
// In, Wait after, from From; what both show travels for Travel. Only the
// content area takes part.
type Crossing struct {
	Out, In, Wait, Travel time.Duration
	To, From              float32
}

// Crossing returns the crossing of d: the page left goes on the follow
// spring, the next comes and what both show travels on the standard one.
// Between tabs the old page backs away where it is (Recede) as the next
// comes into focus at its size. Going in, the old page falls back as the
// title and the ground set off, and the new one settles from a little closer
// once the ground is some 60% on its way; going back reverses the depth.
func (d Depth) Crossing() Crossing {
	x := Crossing{Out: FollowFor, In: CarryFor, Travel: CarryFor, To: Recede, From: 1}
	switch d {
	case Deep:
		x.Wait, x.To, x.From = 140*time.Millisecond, 0.985, 1.012
	case Back:
		x.Wait, x.To, x.From = 80*time.Millisecond, 1.012, 0.985
	}
	return x
}

// Shared is the Transition of what both pages show (an article's title, an
// author's face and name), on each of them: on the page coming it travels
// from where the page going showed it, drawn over both. Give text
// ContentTransition{Morph: true} too, so that its characters grow by the
// ratio of the two type sizes rather than stretch.
func (x Crossing) Shared(match any) ui.ElementTransition {
	a := Travel(x.Travel)
	return ui.ElementTransition{Animation: &a, Match: match, Fly: true}
}

// Stage is the picture a work's first screen shows: once another is picked,
// it goes out of focus and back beneath the one coming, as a page left does,
// until it is covered. Its place and size change at
// once: the picture picked grows up out of the strip along TravelEase over
// CarryFor, which the page steps, so that it scrolls with the page.
func Stage() ui.ElementTransition {
	return ui.ElementTransition{Colors: true, ExitDuration: CarryFor, ExitEase: Ease,
		Exit: &ui.Motion{Opacity: 0.5, Blur: Defocus, Scale: Recede}}
}

// StageStill is Stage under less motion: nothing flies or blurs, and the
// picture picked fades in where it shows over the one shown, which fades out
// under it meanwhile.
func StageStill(picked bool) ui.ElementTransition {
	t := ui.ElementTransition{Colors: true, Duration: FadeIn, Ease: Ease, ExitDuration: FadeIn, ExitEase: Ease, Exit: &ui.Motion{}}
	if picked {
		t.Enter = &ui.Motion{}
	}
	return t
}

// opened is a layer coming on the standard spring and closing on the follow spring (DESIGN.md 弹层).
func opened(enter, exit ui.Motion) ui.ElementTransition {
	in := Carry
	return ui.ElementTransition{Animation: &in, ExitDuration: FollowFor, ExitEase: FollowEase, Enter: &enter, Exit: &exit}
}

var (
	// grown: opened from a button, a layer grows out of it, from 0.75 and
	// 3px of blur around the button's centre, and shrinks back into it
	// (put its TransformOrigin on the button, Origin).
	grown = ui.Motion{Blur: 3, Scale: 0.75}
	// away: a layer where it shows comes into focus from 0.97 and 2px.
	away = ui.Motion{Blur: 2, Scale: 0.97}
	// lift: lines of small text, which a blur only smudges, grow from 0.96
	// out of their trigger and leave by fading where they are.
	lift = ui.Motion{Scale: 0.96}
)

// Dialog is a dialog or a panel grown out of the button that opened it: the settings, a direction's finalize panel.
func Dialog() ui.ElementTransition { return opened(grown, grown) }

// Sent is a dialog whose work is sent, as 新建方向's: rather than back into the button, it goes out of focus where it
// is, its words with its paper, as the page behind it does.
func Sent() ui.ElementTransition { return opened(grown, ui.Motion{Blur: Defocus}) }

// Popover is a popover beside its trigger, from AttachedOrigin.
func Popover() ui.ElementTransition { return opened(away, away) }

// Menu is a menu out of its trigger, from AttachedOrigin, on the rung of
// colours: opened tens of times a day, it is there as the pointer is.
func Menu() ui.ElementTransition {
	in := lift
	return ui.ElementTransition{Duration: FadeIn, Ease: Ease, ExitDuration: FadeOut, ExitEase: Ease, Enter: &in, Exit: &ui.Motion{}}
}

// Tip is a tooltip, as a menu.
func Tip() ui.ElementTransition { return Menu() }

// Toast is a notice at the foot of the window: up from 12 below on Carry,
// coming into focus; it leaves 4 down, out of focus, over FadeOut.
func Toast() ui.ElementTransition {
	t := opened(ui.Motion{Blur: 2, Y: 12}, ui.Motion{Blur: 2, Y: 4})
	t.ExitDuration, t.ExitEase = FadeOut, Ease
	return t
}

// Shade is the shade behind a centred layer: a fade on exactly the layer's
// timing both ways, so the two read as one.
func Shade() ui.ElementTransition {
	return ui.ElementTransition{Duration: CarryFor, Ease: TravelEase, ExitDuration: FollowFor, ExitEase: FollowEase,
		Enter: &ui.Motion{}, Exit: &ui.Motion{}}
}

// Behind is how far the page behind a dialog goes out of focus while it
// shows, as a mask.
const Behind = 2

// Grow is how a centred layer opened by the pointer, the subscription
// dialog or the settings, comes out of what opened it and
// goes back into it as one thing, as a container
// transform: its surface, solid almost at once, goes from the opener's box
// to the layer's on the travel spring over In, its
// corners going from 6 to 12, and the layer's words ride on it from the
// start, scaled whole to fit it, never stretched, coming into focus as it
// grows. Going back, surface and words go together over Out (Away).
type Grow struct{ In, Out time.Duration }

// DialogGrow is a dialog's or a panel's: out on the standard spring, and back into its opener along the same, a way
// as long, so that it sets off as gently (DESIGN.md 弹层).
var DialogGrow = Grow{In: CarryFor, Out: CarryFor}

// Surface is how the surface goes out to the layer.
func (g Grow) Surface() ui.Animation { return Travel(g.In) }

// Rise is how the surface goes up or down on its way out, a little ahead
// of how it goes across (Surface), so that its way bends into a shallow
// arc, some 40 off the straight line over 500, as a thing lifted and set
// down rather than slid.
func (g Grow) Rise() ui.Animation { return Travel(g.In * 4 / 5) }

// Landed is how long an opener stays lit once the layer it opened begins
// to go back into it: from halfway through Out, as the layer reaches it,
// until LandHold past Out, then it dims on its usual timing.
func (g Grow) Landed(since time.Duration) bool { return since >= g.Out/2 && since <= g.Out+LandHold }

const LandHold = 150 * time.Millisecond

// WordsIn is the words' opacity as the layer opens, as Keyframes: in from
// 12% of In, once the surface is solid, to 50%, when it is some 90% grown.
func (g Grow) WordsIn() []ui.Keyframe {
	return []ui.Keyframe{{Value: 0}, {At: g.In * 3 / 25, Value: 0}, {At: g.In / 2, Value: 1, Ease: Ease}}
}

// Fit is the scale that sets a box of size w×h whole inside one of fw×fh,
// at most 1.
func Fit(w, h, fw, fh float32) float32 {
	if w <= 0 || h <= 0 {
		return 1
	}
	return min(1, fw/w, fh/h)
}

// Away is the Transition of a layer that grew, give in every frame that
// shows it with its TransformOrigin at its centre: going, it goes back into
// from as one piece, surface and words together, its centre to from's and
// shrinking to fit it, fading as it goes, over Out along TravelEase, faint
// by the time it settles. Of its changes only colours, which it has none of,
// would animate.
func (g Grow) Away(from, layer ui.Rect) ui.ElementTransition {
	m := ui.Motion{X: from.X + from.W/2 - layer.X - layer.W/2, Y: from.Y + from.H/2 - layer.Y - layer.H/2,
		Scale: max(0.01, min(0.9, Fit(layer.W, layer.H, from.W, from.H)))}
	return ui.ElementTransition{Duration: g.Out, Ease: TravelEase, Colors: true, Exit: &m}
}

// Origin returns the TransformOrigin, in fractions of box, at the centre of
// from: a layer grows out of the button that opened it and shrinks back
// into it. It may lie outside the box.
func Origin(box, from ui.Rect) (x, y float32) {
	if box.W <= 0 || box.H <= 0 || from.W <= 0 && from.H <= 0 {
		return 0.5, 0.5
	}
	return (from.X + from.W/2 - box.X) / box.W, (from.Y + from.H/2 - box.Y) / box.H
}

// Instant returns t showing every change at once, coming and going too:
// what the keyboard does is not animated.
func Instant(t ui.ElementTransition) ui.ElementTransition {
	t.Duration, t.ExitDuration, t.Animation = -1, -1, nil
	return t
}

// Still returns t moving nothing: places, sizes and scales change at once,
// nothing flies and nothing blurs, while fades and colours keep their time
// (DESIGN.md 减弱动态效果). MyGo holds places and sizes itself while the
// desktop asks for less motion, but keeps blurs; Still is for that and for
// the app's own switch.
func Still(t ui.ElementTransition) ui.ElementTransition {
	t.Match, t.Fly = nil, false
	t.Enter, t.Exit = still(t.Enter), still(t.Exit)
	// None chosen animates all; with neither colours nor shadows chosen, shadows stand in for nothing.
	// ponytail: such an element's shadow, if it changes, keeps its time too; a stand-in MyGo lacks would end that.
	all := !t.Position && !t.Size && !t.Width && !t.Height && !t.Colors && !t.Shadows
	t.Position, t.Size, t.Width, t.Height = false, false, false, false
	t.Colors, t.Shadows = t.Colors || all, t.Shadows || all || !t.Colors
	return t
}

func still(m *ui.Motion) *ui.Motion {
	if m == nil {
		return nil
	}
	return &ui.Motion{Opacity: m.Opacity}
}

// Ground is the timing of an opening whose ground moves first: the ground lights up
// over Light where it starts, travels over Travel, Wait after, and melts
// into the window over Melt, from meltEarly before it arrives.
type Ground struct{ Light, Wait, Travel, Melt time.Duration }

var (
	// Spread: the clicked row's ground lights up on the click and spreads
	// into the article's page.
	Spread = Ground{Light: 80 * time.Millisecond, Travel: CarryFor, Melt: 280 * time.Millisecond}
	// Gather: going back, the page rises under the article as it starts to
	// let go and shrinks into the row once the article has begun to go.
	Gather = Ground{Light: 140 * time.Millisecond, Wait: 60 * time.Millisecond, Travel: CarryFor, Melt: 220 * time.Millisecond}
)

// RailLight is the light down a direction's scale, from what asked to the
// reply drawn (PAGES.md 方向 刻度): a ground's timing, lit over 80 ms,
// travelling over 560 and melting over 280.
var RailLight = Ground{Light: 80 * time.Millisecond, Travel: 560 * time.Millisecond, Melt: 280 * time.Millisecond}

const meltEarly = 40 * time.Millisecond

// Ground's look: the selected tint with 10px corners, and the page it
// spreads into, PaperMargin wider than the reading column on each side.
const (
	GroundRadius = 10
	PaperMargin  = 24
)

// Opacity is the ground's opacity from the click on, as Keyframes.
func (g Ground) Opacity() []ui.Keyframe {
	melt := g.Wait + g.Travel - meltEarly
	return []ui.Keyframe{{Value: 0}, {At: g.Light, Value: 1, Ease: cssEaseOut}, {At: melt, Value: 1}, {At: melt + g.Melt, Value: 0, Ease: cssEaseInOut}}
}

// Move is how the ground's box travels: the travel spring, Wait after the
// click.
func (g Ground) Move() ui.Animation {
	a := Travel(g.Travel)
	a.Delay = g.Wait
	return a
}

// Paper returns the page the ground spreads into around the reading column
// col, from under the reader's toolbar to the foot of the content area:
// col's top and height.
func Paper(col ui.Rect) ui.Rect {
	return ui.Rect{X: col.X - PaperMargin, Y: col.Y, W: col.W + 2*PaperMargin, H: col.H}
}

// Lay is a ground on its way: it lights up at
// From, travels to To and melts. Leave To zero until it is known, as the
// row that a page going back returns to, which shows a frame later; with
// To still zero when it should travel, it stays where it lit up. Window
// DIPs, as LayoutBounds gives them.
type Lay struct {
	Ground
	From, To ui.Rect
	// Run tells this ground from the one before; Still puts it at To at
	// once, under less motion, while its light and melt keep their time.
	Run   uint64
	Still bool
	start time.Time
}

// View builds the ground, absolute in its parent, whose top-left corner is
// at origin in the window, and reports whether it still shows.
func (l *Lay) View(c *ui.Context, origin ui.Point) bool {
	now := c.Now()
	if l.start.IsZero() {
		l.start = now
	}
	t := now.Sub(l.start)
	if t > l.Wait+l.Travel-meltEarly+l.Melt {
		return false
	}
	to := l.To
	if to.W <= 0 {
		to = l.From
	}
	e := ui.Box(c.Key(l.Run)).Absolute().Radius(GroundRadius).Background(theme.Selected).IgnoreInput(true)
	a := l.Move()
	a.Delay = max(0, l.Wait-t)
	v := func(key string, from, to float32) float32 {
		if l.Still {
			return e.Jump(key, to)
		}
		if t == 0 {
			return e.Jump(key, from)
		}
		return e.AnimateTo(key, to, a)
	}
	x, y := v("x", l.From.X, to.X)-origin.X, v("y", l.From.Y, to.Y)-origin.Y
	e.Left(x).Top(y).Width(v("w", l.From.W, to.W)).Height(v("h", l.From.H, to.H))
	e.Opacity(e.Keyframes("o", l.Opacity(), ui.KeyframeOptions{Run: l.Run, NonMotion: true}))
	return true
}

// The timings of particular controls and states.
const (
	TipWait = 550 * time.Millisecond // the first tooltip waits

	// The sidebar folded away: the pointer resting on the window's left edge slides it out; gone right of it, it slides
	// back.
	SideRest, SideLeave = 150 * time.Millisecond, 300 * time.Millisecond

	Turn           = 900 * time.Millisecond                         // a turn of the refresh icon
	Flare          = 480 * time.Millisecond                         // a refreshed author's face flaring
	Orbit          = 460 * time.Millisecond                         // the favourite's arc closing, its satellite coming round
	Flow, FlowBack = 750 * time.Millisecond, 380 * time.Millisecond // copy's dots flowing into a check, and back

	FeedbackFor  = 3 * time.Second        // the reader's status line
	PositionSave = 500 * time.Millisecond // a reading position saved after it stops

	NoticeFor, UndoFor = 4 * time.Second, 8 * time.Second // a notice, and one offering 撤销

	// 收藏.
	PictureIn = 300 * time.Millisecond // a picture coming in once read, over the one before or late; a recording over its first screen
	Copied    = 2 * time.Second        // 已复制 holding before a copy button reads as it did

	RulerNap, RulerOut, RulerSpread = 900 * time.Millisecond, 400 * time.Millisecond, 140 * time.Millisecond // the scrollbar: asleep after, going, its light spreading

	Pictogram                  = time.Second / 30                                                       // a moving pictogram's frame, 30 fps
	LoadingTurn, LoadingBreath = 1100 * time.Millisecond, 1600 * time.Millisecond                       // the loading mark's turn; its breath under less motion
	LightPass                  = 1800 * time.Millisecond                                                // a light passing through the words of a run under way, character by character
	PenDot, PenRest, PenFade   = 120 * time.Millisecond, 400 * time.Millisecond, 320 * time.Millisecond // a run under way's pen: a dot laid; the stroke drawn, resting; fading

	// The agent's mark in 新建方向: its cursor's breath while it waits; how long it listens after the words last
	// changed; its prompt brightening at a change, fading.
	CursorBreath, Listening, Heard = 1200 * time.Millisecond, 800 * time.Millisecond, 240 * time.Millisecond
)

// Measure is how long the reader's text takes to flow into a new measure,
// each line along the travel spring (PAGES.md 阅读器 改栏宽).
const Measure = 450 * time.Millisecond

// Freeze times the still that holds a direction's board while it changes
// under it (PAGES.md 方向 画板): the still comes over the board at an even
// pace over Cover and goes over Clear, as the stand-in and a board's new
// drawing go; folding the conversation, the board's page fades out over Hide
// where no still holds it, and the still or the page comes back over Show.
var Freeze = struct{ Cover, Clear, Hide, Show time.Duration }{Cover: 150 * time.Millisecond, Clear: 250 * time.Millisecond,
	Hide: 100 * time.Millisecond, Show: 180 * time.Millisecond}

// Reflow is the reader's text going over to a new type size or measure:
// a copy of the old text lets go over FadeOut
// while the new comes in over FadeIn, in place, along the one curve; a
// fade, so less motion keeps it. instant shows the change in the next
// frame, as the keyboard has it. The element's moves and resizes are not
// animated.
func Reflow(instant bool) ui.ElementTransition {
	in, out := FadeIn, FadeOut
	if instant {
		in, out = time.Millisecond, time.Millisecond
	}
	return ui.ElementTransition{Duration: in, Ease: Ease, ExitDuration: out, Colors: true, Enter: &ui.Motion{}, Exit: &ui.Motion{}}
}

// Dissolve times a row that turns into dots reeled into its face, as a
// writer's sidebar row let go from its menu (DESIGN.md 取消订阅): the face
// draws into its point over Face; from the face's side the name turns into
// dots a strip at a time, each Stagger after the one before, drawing in
// over Grow as its dot grows; Grow after that, the dot is reeled into the
// point over Reel. Once the last dot is in, the point goes out over Out,
// and Wait later the rows below close up on Close, a spring without bounce
// (Closed). Under less motion the row fades over Fade instead and the rows
// close up at once.
type Dissolve struct{ Face, Stagger, Grow, Reel, Out, Wait, Fade, Close time.Duration }

// LetGo is a writer's row let go.
var LetGo = Dissolve{Face: 300 * time.Millisecond, Stagger: 12 * time.Millisecond, Grow: 180 * time.Millisecond,
	Reel: 320 * time.Millisecond, Out: 250 * time.Millisecond, Wait: 100 * time.Millisecond, Fade: 150 * time.Millisecond,
	Close: 500 * time.Millisecond}

// Closed returns how far the rows below have closed up, t after they set
// off: MyGo's spring of Duration Close without bounce, from rest,
// 1 − (1 + ωt)·e^(−ωt) with ω = 2π/Close.
func (d Dissolve) Closed(t time.Duration) float32 {
	if t <= 0 {
		return 0
	}
	x := 2 * math.Pi * t.Seconds() / d.Close.Seconds()
	if x >= settleRate {
		return 1
	}
	return float32(1 - (1+x)*math.Exp(-x))
}

// Closing is how long the rows below take to close up, settled within
// 0.001 of the way.
func (d Dissolve) Closing() time.Duration {
	return time.Duration(settleRate / (2 * math.Pi) * float64(d.Close))
}

// Unfold is a kind's wall coming in under the band as its door opens into
// it (PAGES.md 类别页): its works come into focus from Rise below along
// Carry, the first After the crossing starts, each a Row later for each row
// further down and half a Row for each column further from the door.
var Unfold = struct {
	After, Row time.Duration
	Rise       float32
}{After: 80 * time.Millisecond, Row: 60 * time.Millisecond, Rise: 16}

// DoorDim is how the door's picture goes into the ground it spreads into
// (PAGES.md 类别页): opening, dark Dim in; closing back, the ground held
// whole Hold while the page goes, then showing the picture again from Show
// to Shown, as it nears the door. The shade behind the name goes over Shade
// as the name leaves the door, and comes back over the last Shade of the
// way as it lands.
var DoorDim = struct{ Dim, Hold, Show, Shown, Shade time.Duration }{Dim: 150 * time.Millisecond, Hold: 100 * time.Millisecond,
	Show: 150 * time.Millisecond, Shown: 350 * time.Millisecond, Shade: 150 * time.Millisecond}

// A door's drawing acting under the pointer (PAGES.md 探索, 门), the way
// things with weight move: from rest, settling without going past. An act
// that is a state (a page closing up, a bowl filling, a fan opening) goes in
// on the travel spring over DoorAct and back over DoorActBack, turning from
// where it is at the speed it has. An act that is a pass (works lifting in
// turn, a light running through the frames) runs once over DoorPass at an
// even pace; left, what it moves settles where it is over DoorSettle.
var (
	DoorAct, DoorActBack = Travel(1100 * time.Millisecond), Travel(650 * time.Millisecond)
	DoorSettle           = Travel(450 * time.Millisecond)
)

// DoorPass is how long a door's pass runs.
const DoorPass = 1200 * time.Millisecond

// Even is an even pace: the clock of a pass, along which each of its parts
// goes in its own way (DESIGN.md 匀速).
func Even(t float32) float32 { return t }

// Plotter is how the plotter on the empty 方向 page moves, a machine with
// weight (DESIGN.md Illustration). Its pen draws at an even pace, across its
// sheet in Across; each stroke sets off and comes to rest over Ramp; the pen
// lifts and comes down over Lift; a move with the pen up takes Hop at the
// least and Cross for the sheet's width, the carriage setting off Lag after
// the gantry; fresh ink glows over Glow. The page drawn, it goes home on the
// travel spring over Home, shows the page for Show and pales it back over
// Pale.
var Plotter = struct{ Across, Ramp, Lift, Hop, Cross, Lag, Glow, Home, Show, Pale time.Duration }{
	Across: 1300 * time.Millisecond, Ramp: 250 * time.Millisecond, Lift: 150 * time.Millisecond,
	Hop: 400 * time.Millisecond, Cross: 1800 * time.Millisecond, Lag: 150 * time.Millisecond,
	Glow: 500 * time.Millisecond, Home: 1400 * time.Millisecond, Show: 3 * time.Second, Pale: 2600 * time.Millisecond}
