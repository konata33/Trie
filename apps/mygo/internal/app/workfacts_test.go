package app

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"trie/internal/library"
	"trie/internal/motion"
	"trie/internal/theme"
)

// screenOf is a first screen of bands of colours, each as tall as its share of 100 rows.
func screenOf(bands ...struct {
	c    color.RGBA
	rows int
}) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, 160, 100))
	y := 0
	for _, b := range bands {
		for ; y < 100 && b.rows > 0; y, b.rows = y+1, b.rows-1 {
			for x := 0; x < 160; x++ {
				img.SetRGBA(x, y, b.c)
			}
		}
	}
	return img
}

type stripe = struct {
	c    color.RGBA
	rows int
}

var (
	factInk   = color.RGBA{0x44, 0x13, 0x63, 255}
	factPaper = color.RGBA{0xF4, 0xF4, 0xF2, 255}
	factLime  = color.RGBA{0xC6, 0xED, 0x4D, 255}
)

// The colours a gallery gives keep their values and take the pixels near them; the screen's own colours that cover
// enough of it join them, and then the small ones that stand apart, not the mixes of two at their soft edges; shares
// add up to 1, largest first.
func TestMeasureColours(t *testing.T) {
	mix := color.RGBA{0x9C, 0x84, 0xAA, 255} // halfway from the paper to the ink
	screen := screenOf(stripe{factPaper, 58}, stripe{color.RGBA{0x46, 0x15, 0x60, 255}, 30}, stripe{factLime, 8},
		stripe{color.RGBA{255, 0, 0, 255}, 2}, stripe{mix, 2})
	got := measureColours([]string{"#441363"}, screen)
	want := []struct {
		hex   string
		share float64
	}{{"#F4F4F2", 0.58 / 0.98}, {"#441363", 0.3 / 0.98}, {"#C6ED4D", 0.08 / 0.98}, {"#FF0000", 0.02 / 0.98}}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for i, w := range want {
		if got[i].hex != w.hex || math.Abs(got[i].share-w.share) > 0.01 {
			t.Errorf("colour %d is %s at %.3f, not %s at %.3f", i, got[i].hex, got[i].share, w.hex, w.share)
		}
	}
	// Without a picture, the gallery's colours unmeasured; colour words give none.
	if got := measureColours([]string{"#441363"}, nil); len(got) != 1 || got[0].share != 0 {
		t.Errorf("unmeasured: %v", got)
	}
	if got := measureColours(nil, nil); len(got) != 0 {
		t.Errorf("nothing to measure: %v", got)
	}
	// Six at most.
	var many []stripe
	for i := range 8 {
		many = append(many, stripe{color.RGBA{uint8(i * 36), uint8(255 - i*30), uint8(i * 20), 255}, 12})
	}
	if got := measureColours(nil, screenOf(many...)); len(got) != paletteMost {
		t.Errorf("%d colours", len(got))
	}
}

func TestPercents(t *testing.T) {
	for _, k := range []struct {
		shares []float64
		want   []int
	}{
		{[]float64{1.0 / 3, 1.0 / 3, 1.0 / 3}, []int{34, 33, 33}},
		{[]float64{0.996, 0.004}, []int{100, 0}},
		{[]float64{0.6, 0.3, 0.1}, []int{60, 30, 10}},
		{[]float64{0.504, 0.307, 0.189}, []int{50, 31, 19}},
	} {
		cols := make([]workColour, len(k.shares))
		for i, s := range k.shares {
			cols[i].share = s
		}
		got, sum := percents(cols), 0
		for _, p := range got {
			sum += p
		}
		if !slices.Equal(got, k.want) {
			t.Errorf("%v: %v, not %v", k.shares, got, k.want)
		}
		if sum != 100 {
			t.Errorf("%v add up to %d", got, sum)
		}
	}
	if sharePercent(0) != "<1%" || sharePercent(42) != "42%" {
		t.Error(sharePercent(0), sharePercent(42))
	}
}

// posterOf is img as a work's first screen.
func posterOf(t *testing.T, img image.Image) string {
	t.Helper()
	var b bytes.Buffer
	must(t, png.Encode(&b, img))
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(b.Bytes())
}

// The colours nest, the one covering most of the first screen outside; the key beside them writes each value and
// share; a click copies the value and says 已复制 in its place, and Tab and Enter reach and copy a colour too. A
// gallery's colour words give way to the screen's own colours.
func TestWorkPalette(t *testing.T) {
	poster := posterOf(t, screenOf(stripe{factInk, 75}, stripe{factPaper, 25}))
	a, tt, _ := workWith(t, "<p>Words.</p>", map[string]any{"poster": poster, "facts": []any{
		map[string]any{"label": "配色", "values": []any{"#f4f4f2", "#441363"}}}})
	find(t, tt, "75%")
	find(t, tt, "25%")
	row, ok := tt.AccessByRole(ui.RoleGroup, "配色")
	if !ok {
		t.Fatalf("no 配色 in %q", tt.Texts())
	}
	// The ink outside, near the squares' corner; the paper inside, at their middle.
	img := tt.Image()
	x0, y0 := row.Bounds.X+factsLabel, row.Bounds.Y
	near := func(p color.RGBA, c color.RGBA) bool {
		d := func(x, y uint8) int { return max(int(x)-int(y), int(y)-int(x)) }
		return d(p.R, c.R) < 12 && d(p.G, c.G) < 12 && d(p.B, c.B) < 12
	}
	if p := img.RGBAAt(int(x0+8), int(y0+8)); !near(p, factInk) {
		t.Errorf("outside is %v, not the ink", p)
	}
	if p := img.RGBAAt(int(x0+paletteSquare/2), int(y0+paletteSquare*0.7)); !near(p, factPaper) {
		t.Errorf("inside is %v, not the paper", p)
	}
	if facts, _ := tt.AccessByRole(ui.RoleGroup, "资料"); math.Abs(float64(facts.Bounds.W-a.column())) > 0.5 {
		t.Errorf("the facts are not the column's width: %v", facts.Bounds)
	}
	must(t, tt.Click("复制色值 #441363，占首屏 75%"))
	tt.Frame()
	if got := tt.Clipboard(); got != "#441363" {
		t.Errorf("copied %q", got)
	}
	find(t, tt, "已复制")
	tt.Advance(motion.Copied + time.Second)
	settle(tt)
	find(t, tt, "#441363")
	for range 60 {
		if tt.Focused("复制色值 #F4F4F2，占首屏 25%") {
			break
		}
		tt.Key(0, ui.KeyTab)
		tt.Frame()
	}
	if !tt.Focused("复制色值 #F4F4F2，占首屏 25%") {
		t.Fatal("Tab does not reach the second colour")
	}
	tt.Key(0, ui.KeyEnter)
	tt.Advance(16 * time.Millisecond)
	if got := tt.Clipboard(); got != "#F4F4F2" {
		t.Errorf("Enter copied %q", got)
	}

	// Colour words: the first screen's own colours.
	_, tt, _ = workWith(t, "<p>Words.</p>", map[string]any{"poster": poster, "facts": []any{
		map[string]any{"label": "配色", "values": []any{"Colorful"}}}})
	find(t, tt, "#441363")
	if _, ok := tt.Find("Colorful"); ok {
		t.Error("the colour word shows")
	}
}

// The score: a line each for the overall score, first, and every mark, its name, ten dots and its value in two
// decimals, read out as one; awards, categories and tags do not show. A face the app has shows its sample, one it has
// not its name alone; technologies show by name.
func TestWorkCredits(t *testing.T) {
	_, tt, _ := workWith(t, "<p>Words.</p>", map[string]any{"facts": []any{
		map[string]any{"label": "荣誉", "values": []any{"Site of the Day · 2026-11-11"}},
		map[string]any{"label": "评分", "values": []any{"设计 7.6", "可用性 7.26", "总分 7.52", "创意 7.78", "内容 7.44"}},
		map[string]any{"label": "技术", "values": []any{"WebGL", "Unheard Of"}},
		map[string]any{"label": "字体", "values": []any{"San Francisco", "Some Face Nobody Has"}}}})
	for _, s := range []string{"WebGL", "Unheard Of", "San Francisco", faceSample, "Some Face Nobody Has"} {
		find(t, tt, s)
	}
	var tops []float32
	for _, s := range []string{"总分 7.52", "设计 7.60", "可用性 7.26", "创意 7.78", "内容 7.44"} {
		line, ok := tt.Access(s)
		if !ok {
			t.Fatalf("no line %q in %q", s, tt.Texts())
		}
		tops = append(tops, line.Bounds.Y)
	}
	if !slices.IsSorted(tops) {
		t.Errorf("the overall score is not first, then the marks in their order: %v", tops)
	}
	// 设计 7.60: seven segments full, the eighth filled from the left six tenths of the way, the last two empty.
	line, _ := tt.Access("设计 7.60")
	for i := 0; i < 20 && line.Bounds.Y+line.Bounds.H > 800; i++ { // scrolled into the window
		tt.Scroll(700, 400, 0, 200)
		settle(tt)
		line, _ = tt.Access("设计 7.60")
	}
	img, y := tt.Image(), int(line.Bounds.Y+line.Bounds.H/2)
	seg := (line.Bounds.W - scoreName - scoreValue - scoreGap*(scoreSegments-1)) / scoreSegments
	px := func(k int, f float32) color.RGBA {
		return img.RGBAAt(int(line.Bounds.X+scoreName+float32(k)*(seg+scoreGap)+seg*f), y)
	}
	// Scored, amber: red well over blue; not scored, the empty grey, as much of each.
	for k, f := range map[int]float32{0: 0.5, 6: 0.5, 7: 0.3} {
		if c := px(k, f); int(c.R)-int(c.B) < 10 {
			t.Errorf("segment %d at %v is not amber: %v", k, f, c)
		}
	}
	for k, f := range map[int]float32{7: 0.9, 8: 0.5, 9: 0.5} {
		if c := px(k, f); abs32(float32(c.R)-float32(c.B)) > 4 || c.R < 30 {
			t.Errorf("segment %d at %v is not empty: %v", k, f, c)
		}
	}
	// Brighter towards the score.
	if first, last := px(0, 0.5), px(6, 0.5); first.R >= last.R {
		t.Errorf("the segments do not brighten towards the score: %v, %v", first, last)
	}
	for _, s := range []string{"荣誉", "Site of the Day"} {
		if _, ok := tt.Find(s); ok {
			t.Errorf("%q shows", s)
		}
	}
	// The rows in their order: colours, typefaces, technology, score.
	var at []float32
	for _, label := range []string{"配色", "字体", "技术", "评分"} {
		g, ok := tt.AccessByRole(ui.RoleGroup, label)
		if !ok {
			t.Fatalf("no %s", label)
		}
		at = append(at, g.Bounds.Y)
	}
	for i := 1; i < len(at); i++ {
		if at[i] <= at[i-1] {
			t.Errorf("the rows are out of order: %v", at)
		}
	}
}

// The system's face is the app's own; a face nobody has is set in the app's.
func TestFaceOf(t *testing.T) {
	a, _ := newTestApp(t)
	if f := a.faceOf("San Francisco"); f.family != theme.Sans {
		t.Errorf("San Francisco is %q", f.family)
	}
	if f := a.faceOf("Some Face Nobody Has"); f.family != "" {
		t.Errorf("a face nobody has is %q", f.family)
	}
}

// keepNewest keeps the files modified last and removes the rest.
func TestKeepNewest(t *testing.T) {
	dir := t.TempDir()
	base := time.Now()
	for i := range 5 {
		f := filepath.Join(dir, strconv.Itoa(i)+".ttf")
		must(t, os.WriteFile(f, nil, 0o644))
		at := base.Add(time.Duration(i) * time.Minute)
		must(t, os.Chtimes(f, at, at))
	}
	keepNewest(dir, "*.ttf", 3)
	left, _ := filepath.Glob(filepath.Join(dir, "*.ttf"))
	slices.Sort(left)
	want := []string{filepath.Join(dir, "2.ttf"), filepath.Join(dir, "3.ttf"), filepath.Join(dir, "4.ttf")}
	if !slices.Equal(left, want) {
		t.Errorf("left %v", left)
	}
}

// The work page takes the leading six of the colours a gallery gives as values, a colour's name after its value or
// not; colour words are left.
func TestGivenColours(t *testing.T) {
	w := &library.GalleryWork{}
	w.Facts = append(w.Facts, struct {
		Label  string   `json:"label"`
		Values []string `json:"values"`
	}{"配色", []string{"#7da4df (Chetwode Blue)", "#1A1A1A", "White", "#abc", "#111111", "#222222", "#333333", "#444444"}})
	got := givenColours(w)
	if want := []string{"#7DA4DF", "#1A1A1A", "#AABBCC", "#111111", "#222222", "#333333"}; !slices.Equal(got, want) {
		t.Errorf("given colours %v, want %v", got, want)
	}
}
