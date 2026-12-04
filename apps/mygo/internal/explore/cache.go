package explore

import (
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// What Explore downloads is not the reader's library: it is kept apart, in the system's caches folder, which backups
// leave out, and trimmed as the app opens, the least recently shown first, as NetNewsWire keeps the pictures it
// downloads (PAGES.md 探索).

// CacheLimit is the most Explore's pictures and first screens take once trimmed (Service.Trim): more than a whole
// Explore takes, so that those it shows stay and those it no longer shows go first.
const CacheLimit = 150 << 20

// Cached are what Explore keeps for a library, by their names in its folder: its feeds' stats, the icons it found, the
// pictures it downloaded and the first screens it took. None of it is the library's.
var Cached = []string{"explore-cache.json", "explore-icons.json", "explore-works", "explore-shots"}

// libraryFile, in a cache folder, names the library the folder is for (forget).
const libraryFile = "library"

// CacheDir is the folder that keeps what Explore downloads for the library lib: in the system's caches folder, apart
// from the library, ~/Library/Caches/Trie/<the library's hash>. It is made; what earlier versions kept in the library's
// folder moves into it; the folders of libraries no longer found go.
func CacheDir(lib string) (string, error) {
	lib, err := filepath.Abs(lib)
	if err != nil {
		return "", err
	}
	base, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	root := filepath.Join(base, "Trie")
	sum := sha1.Sum([]byte(lib))
	dir := filepath.Join(root, hex.EncodeToString(sum[:8]))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	if err := writeFile(filepath.Join(dir, libraryFile), []byte(lib)); err != nil {
		return "", err
	}
	// ponytail: drop the move after a release or two, once no library holds them.
	for _, name := range Cached {
		from, to := filepath.Join(lib, name), filepath.Join(dir, name)
		info, err := os.Lstat(from)
		switch {
		case err != nil:
		case info.Mode()&fs.ModeSymlink != 0:
			os.Remove(from) // the link, not what it leads to, which is not moved into the cache
		default:
			if _, err := os.Lstat(to); err == nil || os.Rename(from, to) != nil {
				os.RemoveAll(from) // kept here already, or on another disk: downloaded again when shown
			}
		}
	}
	forget(root, dir)
	return dir, nil
}

// forget removes the folders in root, keep aside, of the libraries no longer found, by the library each names. A
// folder that names none is not one of these, and stays.
func forget(root, keep string) {
	entries, _ := os.ReadDir(root)
	for _, e := range entries {
		dir := filepath.Join(root, e.Name())
		if !e.IsDir() || dir == keep {
			continue
		}
		lib, err := os.ReadFile(filepath.Join(dir, libraryFile))
		if err != nil || !filepath.IsAbs(string(lib)) {
			continue
		}
		if _, err := os.Stat(string(lib)); errors.Is(err, fs.ErrNotExist) {
			os.RemoveAll(dir)
		}
	}
}

// Trim trims what Explore keeps to limit bytes (trim), but the first screens of the design room's sites, which Start
// takes again when they are missing. The app calls it as it opens, before Explore reads or writes a picture; it reads
// none either.
func (s *Service) Trim(limit int64) {
	keep := map[string]bool{}
	for _, site := range s.designHosts() {
		for _, width := range []int{400, 1280} {
			keep[ShotFile(s.shotsDir, site, width)] = true
		}
	}
	trim(filepath.Dir(s.o.Cache), limit, keep)
}

// trim removes the pictures and first screens Explore downloaded into dir and showed least recently, a site's first
// screens at both widths together, until those left take at most limit bytes; those in keep stay. One removed is
// downloaded again when it is shown, from the snapshot when it holds it.
func trim(dir string, limit int64, keep map[string]bool) {
	type file struct {
		path string
		size int64
	}
	type kept struct {
		files []file
		shown time.Time
		stays bool
	}
	all := map[string]*kept{}
	var total int64
	for _, sub := range []string{"explore-works", "explore-shots"} {
		// A folder of its own only: never one a link leads to.
		if info, err := os.Lstat(filepath.Join(dir, sub)); err != nil || !info.IsDir() {
			continue
		}
		entries, _ := os.ReadDir(filepath.Join(dir, sub))
		for _, e := range entries {
			name := e.Name()
			// Neither one being written (.name.*) nor a site's mark of a capture that failed.
			if !e.Type().IsRegular() || strings.HasPrefix(name, ".") || strings.HasSuffix(name, ".failed") {
				continue
			}
			info, err := e.Info()
			if err != nil {
				continue
			}
			key := sub + "/" + name
			if sub == "explore-shots" {
				key = sub + "/" + siteOf(name)
			}
			k := all[key]
			if k == nil {
				k = &kept{}
				all[key] = k
			}
			path := filepath.Join(dir, sub, name)
			k.files = append(k.files, file{path, info.Size()})
			k.stays = k.stays || keep[path]
			if t := lastShown(info); t.After(k.shown) {
				k.shown = t
			}
			total += info.Size()
		}
	}
	for _, k := range slices.SortedFunc(maps.Values(all), func(a, b *kept) int { return a.shown.Compare(b.shown) }) {
		if total <= limit {
			return
		}
		if k.stays {
			continue
		}
		for _, f := range k.files {
			// One that could not be removed still takes its room.
			if err := os.Remove(f.path); err == nil || errors.Is(err, fs.ErrNotExist) {
				total -= f.size
			}
		}
	}
}

// siteOf is the site a first screen's file is of, its width cut off (ShotFile).
func siteOf(name string) string {
	if i := strings.LastIndexByte(name, '-'); i > 0 {
		return name[:i]
	}
	return name
}

// shown marks a kept picture or first screen as shown now, for trim: its access time. Its modification time stays,
// which tells when a first screen was taken (Shots.Stale).
func shown(file string) { os.Chtimes(file, now(), time.Time{}) }
