package app

// The 方向 tab's icon: three boards side by side, the middle one chosen (its accent). The icon studies
// (.context/icon-redo) export every other icon; this one is placed by hand until they draw it.
// ponytail: hand-placed dots, not the studies' sampling; export it from dots2.mjs with the rest once it is drawn there.
func init() {
	board := func(x float32, ys []float32, r float32, acc bool) []dot {
		out := make([]dot, len(ys))
		for i, y := range ys {
			out[i] = dot{x: x, y: y, r: r, a: 1, acc: acc}
		}
		return out
	}
	side16, mid16 := []float32{0.3, 0.4333, 0.5667, 0.7}, []float32{0.1667, 0.3333, 0.5, 0.6667, 0.8333}
	iconDots16["directions"] = append(append(board(0.1417, side16, 0.0625, false), board(0.8583, side16, 0.0625, false)...),
		board(0.5, mid16, 0.0625, true)...)
	side12, mid12 := []float32{0.3, 0.5, 0.7}, []float32{0.2, 0.4, 0.6, 0.8}
	iconDots12["directions"] = append(append(board(0.1667, side12, 0.0833, false), board(0.8333, side12, 0.0833, false)...),
		board(0.5, mid12, 0.0833, true)...)

	// A direction's sheet folding and unfolding: a window wider than it is tall, its frame in dots, a dot at each
	// corner, and a pane down its left, the pane's edge the accent, as a sidebar's button draws it. xs across and ys
	// down, the pane's edge on the second column.
	sidebar := func(xs, ys []float32, r float32) []dot {
		var out []dot
		for _, x := range xs {
			out = append(out, dot{x: x, y: ys[0], r: r, a: 1}, dot{x: x, y: ys[len(ys)-1], r: r, a: 1})
		}
		for _, y := range ys[1 : len(ys)-1] {
			out = append(out, dot{x: xs[0], y: y, r: r, a: 1}, dot{x: xs[len(xs)-1], y: y, r: r, a: 1},
				dot{x: xs[1], y: y, r: r, a: 1, acc: true})
		}
		return out
	}
	// Every dot on a whole pixel at 1x: at 16, 3 apart, five across and four down (2–14 by 3–12); at 12, four across
	// and three down.
	iconDots16["sidebar"] = sidebar([]float32{0.125, 0.3125, 0.5, 0.6875, 0.875}, []float32{0.1875, 0.375, 0.5625, 0.75}, 0.0625)
	iconDots12["sidebar"] = sidebar([]float32{0.125, 0.375, 0.625, 0.875}, []float32{0.25, 0.5, 0.75}, 0.0833)
}
