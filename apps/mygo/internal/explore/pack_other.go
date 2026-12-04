//go:build !darwin

package explore

import (
	"bytes"
	"image"
	"image/png"
	"time"

	"github.com/egoist/mygo"
)

// snapshot is pack_darwin.go's: elsewhere the page is captured as PNG and decoded.
func snapshot(win *mygo.Window) (image.Image, error) { return capturePNG(win) }

// SnapshotWebView is pack_darwin.go's: elsewhere the page is captured as PNG and decoded.
func SnapshotWebView(v *mygo.WebView, at string, most time.Duration) (image.Image, error) {
	data, err := v.CapturePage()
	if err != nil {
		return nil, err
	}
	return png.Decode(bytes.NewReader(data))
}
