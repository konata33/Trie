//go:build !darwin

package explore

import "github.com/egoist/mygo"

// dark is figures_darwin.go's: elsewhere a figure's page is drawn in the system's appearance.
func dark(*mygo.Window) {}
