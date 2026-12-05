package app

import (
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"

	"trie/internal/explore"
)

// 设置 › 存储 (PAGES.md 设置): what the library takes on disk, by kind.

// storageUse is a reading of what the library takes on disk, in bytes, by kind; Err says
// why it could not be read whole, the figures then none.
type storageUse struct {
	Library  int64 // the library's database and the app's own files
	Pictures int64 // pictures and recordings kept for its pages
	Err      error
}

// pictureDirs are the library folder's folders of pictures and recordings kept for its
// pages. What Explore downloads is not the library's, and is kept apart (explore.CacheDir).
var pictureDirs = []string{"thumbs", "recordings", "faces"}

// readStorage measures, off the window's thread, what the library takes on disk, and
// hands it to done on the window's thread.
func (a *App) readStorage(done func(storageUse)) {
	data := a.opt.DataDir
	if data == "" {
		done(storageUse{})
		return
	}
	a.do(func() func() {
		u := libraryUse(data)
		return func() { done(u) }
	})
}

// libraryUse is what the library in dir takes on disk, by kind: the files of the picture
// folders and the directions' covers are its pictures, the rest its data; what Explore
// downloaded, and what the app's writers are putting together (staging), are left out.
func libraryUse(dir string) storageUse {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return storageUse{Err: err}
	}
	var u storageUse
	for _, e := range entries {
		// By name in any case, as the Mac's disks tell names apart: Thumbs is thumbs.
		top := strings.ToLower(e.Name())
		if explored(top) {
			continue
		}
		err := walkDisk(filepath.Join(dir, e.Name()), func(rel string, n int64) {
			switch {
			case staging.MatchString(path.Join(top, rel)):
			case pictured(top, rel):
				u.Pictures += n
			default:
				u.Library += n
			}
		})
		if err != nil {
			return storageUse{Err: err}
		}
	}
	return u
}

// pictured tells whether a file, at rel under the library folder's entry top (both in
// lower case), is a picture or a recording kept for the pages: one in a picture folder,
// or a direction's cover, the board it was taken from (captureCover) and the pictures of
// its boards cut from it (boardThumbs).
func pictured(top, rel string) bool {
	if slices.Contains(pictureDirs, top) {
		return true
	}
	_, file, _ := strings.Cut(rel, "/") // directions/<id>/<file>
	return top == "directions" && (file == "cover.png" || file == "board.png" ||
		strings.HasPrefix(file, "thumbs/") && strings.HasSuffix(file, ".png"))
}

// explored tells a name in the library's folder, in lower case, of what Explore downloaded (explore.Cached), or of one
// of its files being written, as kept there when the caches folder cannot be had: none of it is the library's.
func explored(name string) bool {
	for _, c := range explore.Cached {
		if name == c || strings.HasPrefix(name, "."+c+".") {
			return true
		}
	}
	return false
}

// staging tells, by its path in the library folder in lower case, a file or folder one of
// the app's writers is putting together beside where it goes, to take its place once whole,
// and what is in it: what it holds counts once it is there. Only the writers' own names in
// their own folders: a picture on a direction's board may be called show.part.
//   - keepFile's <n>.part, in recordings and faces, folders only the app writes in;
//   - packstore.WriteFile's .<name>.<n>-<n>.tmp, beside prefs.json and integration/links.json;
//   - in a direction's folder, its record's direction.json.<n> (directions.Store.Save), writeWhole's
//     .cover.png-<n>, .cover.json-<n> and .board.png-<n>, and the copies of its board: .empty-<n> there
//     (directions.EmptyBoard), .keep-<n> and .show-<n> in its rounds (directions.KeepRound, ShowRound).
//
// os.CreateTemp and os.MkdirTemp end the names in digits.
var staging = regexp.MustCompile(`^(?:` +
	`(?:recordings|faces)/(?:[^/]+/)*\d+\.part` +
	`|\.prefs\.json\.\d+-\d+\.tmp|integration/\.links\.json\.\d+-\d+\.tmp` +
	`|directions/[^/]+/(?:direction\.json\.\d+|\.(?:cover\.png|cover\.json|board\.png)-\d+|\.empty-\d+|rounds/\.(?:keep|show)-\d+)` +
	`)(?:/|$)`)

// walkDisk calls add with what each regular file at or under path takes on disk
// (diskBytes), by its path from path in lower case with slashes, links not followed. It
// stops at what cannot be read: a reading without it would be short. What goes as it is
// read takes nothing.
func walkDisk(path string, add func(rel string, n int64)) error {
	return filepath.WalkDir(path, func(p string, d fs.DirEntry, err error) error {
		var info fs.FileInfo
		if err == nil && d.Type().IsRegular() {
			info, err = d.Info()
		}
		switch {
		case errors.Is(err, fs.ErrNotExist):
		case err != nil:
			return err
		case info != nil:
			rel, _ := filepath.Rel(path, p)
			add(strings.ToLower(filepath.ToSlash(rel)), diskBytes(info))
		}
		return nil
	})
}

// diskBytes is what the file of info takes on disk: the blocks the disk gave it, so that
// a sparse file's holes take nothing, but no more than its length, the rest of its last
// block not counted; its length where the system does not say.
func diskBytes(info fs.FileInfo) int64 {
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		return min(info.Size(), st.Blocks*512)
	}
	return info.Size()
}
