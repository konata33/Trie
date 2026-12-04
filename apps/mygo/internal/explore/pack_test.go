package explore

import (
	"image"
	"testing"
)

// Progress never goes back; a first screen is passed on even below what was heard.
func TestPackTeller(t *testing.T) {
	var heard []float64
	tell := &packTeller{fn: func(done float64, _ image.Image) { heard = append(heard, done) }}
	tell.at(0.5, nil)
	tell.at(0.3, nil) // a later guess of more to do: it waits rather than goes back
	tell.at(0.3, image.NewRGBA(image.Rect(0, 0, 1, 1)))
	tell.at(1, nil)
	if len(heard) != 3 || heard[0] != 0.5 || heard[1] != 0.5 || heard[2] != 1 {
		t.Errorf("heard %v", heard)
	}
	(&packTeller{}).at(1, nil) // nil hears nothing
}
