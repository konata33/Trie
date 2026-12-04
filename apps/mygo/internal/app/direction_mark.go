package app

import (
	"math"
	"time"

	"github.com/egoist/mygo/ui"

	"trie/internal/motion"
	"trie/internal/theme"
)

// The agent's mark (新建方向): a terminal's prompt in ink dots, as the agents scene draws it — the chevron in the
// icons' grey, and after it the cursor, a block of 2 × 4 dots in amber — with a mood the reader's words give it.
// Waiting (nothing written, or the words unchanged for Listening) the cursor breathes, CursorBreath a breath, from lit;
// listening (the words changing) it holds lit, as a terminal's cursor does under the keys, and the chevron brightens a
// little at each change, fading over Heard. Under less motion it rests lit and nothing moves.

// markChevron and markCursor are the mark's dots in its 20-px drawing: their centres, each of radius 1.
var (
	markChevron = [...][2]float32{{2, 4}, {4, 6}, {6, 8}, {8, 10}, {6, 12}, {4, 14}, {2, 16}}
	markCursor  = [...][2]float32{{14, 6}, {17, 6}, {14, 9}, {17, 9}, {14, 12}, {17, 12}, {14, 15}, {17, 15}}
)

// markUnit is a dot of radius 1 at the origin, scaled and moved to its place, so that it keeps its size and place
// between pixels.
var markUnit = ui.Rect{X: -1, Y: -1, W: 2, H: 2}

// heardWords are the words the mark last saw, and when they changed; shown, it has heard them a while.
type heardWords struct {
	words string
	at    time.Time
}

// agentMark builds the agent's mark, size across, listening to words.
func (a *App) agentMark(c *ui.Context, size float32, words string) ui.Element {
	box := ui.Box(c.Key("mark")).Size(size, size).Shrink(0).AccessHidden(true)
	heard := ui.Local(box, "heard", func() heardWords { return heardWords{words: words, at: c.Now().Add(-motion.Heard)} })
	if heard.words != words {
		heard.words, heard.at = words, c.Now()
	}
	at, still := heard.at, a.still(c)
	waits := at // from when the cursor breathes
	if !blank(words) {
		waits = at.Add(motion.Listening)
	}
	return box.Draw(func(p *ui.Painter, r ui.Rect) {
		now := p.Now()
		on, glint := float32(1), float32(0)
		if !still {
			if since := now.Sub(at); since < motion.Heard {
				glint = 1 - motion.Ease(float32(since)/float32(motion.Heard))
				p.AnimationFrame()
			}
			if t := now.Sub(waits); t >= 0 {
				on = 0.25 + 0.75*float32(picStep(0.5+0.8*math.Cos(2*math.Pi*t.Seconds()/motion.CursorBreath.Seconds())))
				p.AnimationFrameRate(pictogramFPS)
			} else {
				p.After(-t) // it waits again then
			}
		}
		// From a whole pixel, as the seat round it is laid out.
		s, k := p.Scale(), r.W/20
		x0, y0 := float32(math.Round(float64(r.X*s)))/s, float32(math.Round(float64(r.Y*s)))/s
		dot := func(d [2]float32, col ui.Color) {
			at := ui.Scaling(k, k).Then(ui.Translation(x0+d[0]*k, y0+d[1]*k))
			p.Transform(at, 0, 0, func() { p.Fill(markUnit, col, 1) })
		}
		prompt := theme.Icon.Mix(theme.Text, glint)
		for _, d := range markChevron {
			dot(d, prompt)
		}
		for _, d := range markCursor {
			dot(d, theme.Accent.Alpha(on))
		}
	})
}
