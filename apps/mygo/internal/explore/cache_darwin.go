package explore

import (
	"io/fs"
	"syscall"
	"time"
)

// lastShown is when a kept file was last shown (shown): its access time.
func lastShown(info fs.FileInfo) time.Time {
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		return time.Unix(st.Atimespec.Unix())
	}
	return info.ModTime()
}
