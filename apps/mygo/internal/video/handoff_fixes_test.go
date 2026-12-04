package video

import (
	"slices"
	"testing"
	"time"
)

// A hard cut to the last frame keeps the frame before it after long motion too, whose share of the stills is past any
// frame's change; a last frame that only moves on keeps no place for the one before it.
func TestLastHardCutAfterLongMotion(t *testing.T) {
	const frames = 1000
	times, change := make([]time.Duration, frames), make([]float64, frames)
	for i := 1; i < frames; i++ {
		times[i] = time.Duration(i) * time.Second / 30
		change[i] = 0.03
	}
	length := times[frames-1] + time.Second/30
	change[frames-1] = 0.94
	if got := pickStills(times, change, length, StillsMost); !slices.Contains(got, frames-2) || got[len(got)-1] != frames-1 || len(got) > StillsMost {
		t.Errorf("a cut of 0.94 after 0.03 a frame keeps %v", got)
	}
	change[frames-1] = 0.03
	if got := pickStills(times, change, length, StillsMost); slices.Contains(got, frames-2) || len(got) != StillsMost {
		t.Errorf("motion to the end keeps %v", got)
	}
}
