package app

import (
	"math"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"trie/internal/locales"
	"trie/internal/theme"
)

// 设置 › 存储: what the library takes, as a proof sets its inks side by side, one for each
// kind in its hue (DESIGN.md 数据的颜色).

// storageView is the section's state: the last good reading (shown at once as the section
// opens again, then read again), whether there has been one, whether the last could not
// be had, whether this opening has asked for its own (fresh: buildLayers clears it while
// the section does not show, forgetSettingsReadings as the window closes), and the
// openings counted, so that a reading asked for in an earlier one is dropped.
type storageView struct {
	use    storageUse
	read   bool
	failed bool
	fresh  bool
	gen    int
}

// storageKind is one of the kinds the page shares out: its name, its bytes, its hue.
type storageKind struct {
	name  string
	bytes int64
	color ui.Color
}

func (a *App) storagePage(c *ui.Context) {
	s := &a.layers.store
	if !s.fresh {
		s.fresh = true
		s.gen++
		gen := s.gen
		a.readStorage(func(u storageUse) {
			switch {
			case gen != s.gen: // closed and opened again meanwhile: that opening's own is on its way
			case u.Err != nil:
				s.failed = true // the last good reading stays
			default:
				s.use, s.read, s.failed = u, true, false
			}
		})
	}
	u := s.use
	storageSpecimens(c, []storageKind{
		{locales.StorageLibrary(), u.Library, theme.DataLibrary},
		{locales.StoragePictures(), u.Pictures, theme.DataPictures},
	}, u.Library+u.Pictures, s.read, s.failed)
}

// forgetSettingsReadings has 集成 and 存储 read again as either next shows, for the window
// that closes with the app kept in the Dock: no frame of it resets them as it goes, and the
// panel may show again as it was. A reading on its way is dropped; the last good ones show
// until the new come.
func (a *App) forgetSettingsReadings() {
	l := &a.capture.links
	*l = agentLinks{gen: l.gen + 1, state: l.state}
	s := &a.layers.store
	s.fresh = false
	s.gen++
}

// storageReadout is the total as an instrument reads it: the figure large, in even
// figures, its unit beside it on one baseline; room kept for it until the first reading,
// where one that could not be had says so.
func storageReadout(c *ui.Context, total int64, read, failed bool, size float32) {
	num, unit, _ := strings.Cut(sizeText(total), " ")
	ui.Row(c.Key("readout")).MinHeight(size).AlignItems(ui.Baseline).Gap(6).Children(func() {
		switch {
		case read:
			ui.Text(c, num).FontSize(size).FontWeight(500).LineHeight(1).FontFeatures(theme.Numbers).NoWrap().
				Label(locales.StorageUse(sizeText(total)))
			ui.Text(c, unit).FontSize(theme.Item).TextColor(theme.Text2).NoWrap().AccessHidden(true)
		case failed:
			ui.Text(c, locales.StorageUnread()).FontSize(theme.Item).TextColor(theme.Danger).NoWrap().Role(ui.RoleAlert)
		}
	})
}

// storageSpecimens is the page's head as a proof sets its inks side by side: the readout,
// then a square for each kind, its area its share of the whole (12 at least for a kind
// above nothing), in a halftone of its hue whose dots grow from small at its top to full
// at its foot. The squares stand on one hairline, each kind's name, size and share under
// it; a kind of nothing is a faint outline.
func storageSpecimens(c *ui.Context, kinds []storageKind, total int64, read, failed bool) {
	const most, least, gap, colW = 132, 12, 24, 104
	sides := make([]float32, len(kinds))
	tallest := float32(least)
	for i, k := range kinds {
		sides[i] = least
		if total > 0 && k.bytes > 0 {
			sides[i] = max(least, float32(math.Sqrt(float64(k.bytes)/float64(total)))*most)
		}
		tallest = max(tallest, sides[i])
	}
	storageReadout(c, total, read, failed, theme.Headline)
	ui.Column(c.Key("proof")).Margin(24, 0, 0, 0).Children(func() {
		ui.Row(c.Key("inks")).Gap(gap).Height(tallest).AlignItems(ui.End).AccessHidden(true).Children(func() {
			for i, k := range kinds {
				ink := total > 0 && k.bytes > 0
				ui.Box(c.Key(i)).Width(max(sides[i], colW)).Shrink(0).Children(func() {
					ui.Box(c.Key("ink")).Size(sides[i], sides[i]).Draw(func(p *ui.Painter, b ui.Rect) { paintHalftone(p, b, k.color, ink) })
				})
			}
		})
		rule(c)
		ui.Row(c.Key("names")).Gap(gap).Margin(10, 0, 0, 0).Children(func() {
			for i, k := range kinds {
				ui.Column(c.Key(i)).Width(max(sides[i], colW)).Shrink(0).Children(func() {
					ui.Text(c, k.name).FontSize(theme.Label).LineHeight(16.0 / 12).TextColor(theme.Text2).NoWrap()
					if read {
						ui.Text(c, sizeText(k.bytes)).FontFeatures(theme.Numbers).Margin(2, 0, 0, 0).NoWrap()
						ui.Text(c, shareText(k.bytes, total)).FontSize(theme.Label).LineHeight(16.0 / 12).TextColor(theme.Muted).
							FontFeatures(theme.Numbers).NoWrap()
					}
				})
			}
		})
	})
}

// paintHalftone fills r with a halftone of col: dots on an even grid, about six across
// at least, growing from small and faint at the top to full at the foot; without ink, the
// square's outline in faint dots.
func paintHalftone(p *ui.Painter, r ui.Rect, col ui.Color, ink bool) {
	dot := func(x, y, rad float32, c ui.Color) {
		p.Fill(ui.Rect{X: x - rad, Y: y - rad, W: 2 * rad, H: 2 * rad}, c, rad)
	}
	if !ink {
		dottedEdge(p, r, 1.5, 3, 0.7, theme.Faint)
		return
	}
	pitch := max(2.6, min(4.4, r.W/5))
	cols, rows := max(1, int(r.W/pitch+0.5)), max(1, int(r.H/pitch+0.5))
	sx, sy := r.W/float32(cols), r.H/float32(rows)
	for y := range rows {
		k := (float32(y) + 0.5) / float32(rows)
		rad := min(sx, sy) * 0.5 * (0.32 + 0.62*k)
		for x := range cols {
			dot(r.X+(float32(x)+0.5)*sx, r.Y+(float32(y)+0.5)*sy, rad, col.Alpha(0.5+0.5*k))
		}
	}
}

// dottedEdge draws r's outline, its corners round by radius, in dots of rad pitch apart.
func dottedEdge(p *ui.Painter, r ui.Rect, radius, pitch float64, rad float32, ink ui.Color) {
	for _, q := range picEven(picRoundRect(0.8, 0.8, float64(r.W)-0.8, float64(r.H)-0.8, radius), pitch, true) {
		x, y := r.X+float32(q[0]), r.Y+float32(q[1])
		p.Fill(ui.Rect{X: x - rad, Y: y - rad, W: 2 * rad, H: 2 * rad}, ink, rad)
	}
}

// shareText is v's share of total in whole hundredths: 51%; <1% and >99% for those
// a hundredth from the ends.
func shareText(v, total int64) string {
	if v <= 0 || total <= 0 {
		return "0%"
	}
	p := float64(v) * 100 / float64(total)
	switch {
	case p < 1:
		return "<1%"
	case p > 99 && v < total:
		return ">99%"
	}
	return strconv.Itoa(int(math.Round(p))) + "%"
}

// sizeText writes bytes as Finder does, in thousands: 820 KB, 12.4 MB, 1.2 GB.
func sizeText(n int64) string {
	switch {
	case n <= 0:
		return "0 KB"
	case n < 1e6:
		return strconv.FormatInt(max(1, (n+500)/1e3), 10) + " KB"
	case n < 1e9:
		return strconv.FormatFloat(float64(n)/1e6, 'f', 1, 64) + " MB"
	}
	return strconv.FormatFloat(float64(n)/1e9, 'f', 1, 64) + " GB"
}
