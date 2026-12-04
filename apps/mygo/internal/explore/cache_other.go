//go:build !darwin

package explore

import (
	"io/fs"
	"time"
)

// lastShown is cache_darwin.go's: elsewhere, when the kept file was written.
func lastShown(info fs.FileInfo) time.Time { return info.ModTime() }
