package directions

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"trie/internal/fetch"
)

// nodeDist is where Node.js's own releases of the line Trie sets up are, with their checksums.
const nodeDist = "https://nodejs.org/dist/latest-v22.x/"

// chunk is how much of Node.js one request brings, so that its coming can be told in percent.
const chunk = 4 << 20

// OwnNode is the node of the newest Node.js Trie set up in dir, "" for none.
func OwnNode(dir string) string {
	found, _ := filepath.Glob(filepath.Join(dir, "node-v*", "bin", "node"))
	slices.SortFunc(found, func(a, b string) int {
		va, vb := filepath.Base(filepath.Dir(filepath.Dir(a))), filepath.Base(filepath.Dir(filepath.Dir(b)))
		if older(va, vb) {
			return 1
		}
		if older(vb, va) {
			return -1
		}
		return 0
	})
	if len(found) == 0 {
		return ""
	}
	return found[0]
}

// GetNode sets up Node.js in dir for Artideck to run on, for a reader who has none: the release of nodeDist for this
// Mac, its checksum checked, read in chunks whose coming progress tells in percent. It gives its node.
func GetNode(ctx context.Context, dir string, progress func(percent int)) (string, error) {
	arch := map[string]string{"arm64": "arm64", "amd64": "x64"}[runtime.GOARCH]
	if arch == "" {
		return "", fmt.Errorf("no Node.js for %s", runtime.GOARCH)
	}
	client := fetch.New(64)
	scope := func(href string) bool { return strings.HasPrefix(href, "https://nodejs.org/") }
	sums, err := client.Fetch(ctx, nodeDist+"SHASUMS256.txt", scope, 64<<10)
	if err != nil {
		return "", err
	}
	name, sum, err := nodeRelease(sums.Body, arch)
	if err != nil {
		return "", err
	}
	var body []byte
	total := -1
	for total < 0 || len(body) < total {
		from := len(body)
		resp, err := client.Fetch(fetch.WithRange(ctx, int64(from), int64(from+chunk-1)), nodeDist+name, scope, chunk+1<<10)
		if err != nil {
			return "", err
		}
		if resp.Status == 200 { // the whole of it, the server keeping no ranges
			body, total = resp.Body, len(resp.Body)
			break
		}
		if resp.Status != 206 {
			return "", fmt.Errorf("Node.js answered %d", resp.Status)
		}
		n, ok := rangeTotal(resp.Range)
		if !ok || len(resp.Body) == 0 {
			return "", errors.New("Node.js sent no part of its release")
		}
		body, total = append(body, resp.Body...), n
		progress(min(99, len(body)*100/total))
	}
	got := sha256.Sum256(body)
	if hex.EncodeToString(got[:]) != sum {
		return "", errors.New("Node.js's release did not match its checksum")
	}
	version := strings.TrimSuffix(strings.TrimPrefix(name, "node-"), "-darwin-"+arch+".tar.gz")
	to := filepath.Join(dir, "node-"+version)
	tmp := to + ".partial"
	os.RemoveAll(tmp)
	if err := untar(body, tmp); err != nil {
		os.RemoveAll(tmp)
		return "", err
	}
	os.RemoveAll(to)
	if err := os.Rename(tmp, to); err != nil {
		return "", err
	}
	progress(100)
	return filepath.Join(to, "bin", "node"), nil
}

var nodeTarball = regexp.MustCompile(`^([0-9a-f]{64})\s+(node-v\d+\.\d+\.\d+-darwin-(arm64|x64)\.tar\.gz)$`)

// nodeRelease is the tarball of arch in a release's SHASUMS256.txt, and its checksum.
func nodeRelease(sums []byte, arch string) (name, sum string, err error) {
	for _, l := range strings.Split(string(sums), "\n") {
		if m := nodeTarball.FindStringSubmatch(strings.TrimSpace(l)); m != nil && m[3] == arch {
			return m[2], m[1], nil
		}
	}
	return "", "", errors.New("Node.js lists no release for this Mac")
}

// rangeTotal is the whole size a Content-Range names: "bytes 0-4194303/49283126".
func rangeTotal(cr string) (int, bool) {
	_, total, ok := strings.Cut(cr, "/")
	if !ok {
		return 0, false
	}
	n, err := strconv.Atoi(strings.TrimSpace(total))
	return n, err == nil && n > 0
}

// untar writes the gzipped tarball in data into dir, its top folder taken off; its links stay links.
func untar(data []byte, dir string) error {
	gz, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return err
	}
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		_, rel, ok := strings.Cut(h.Name, "/")
		if !ok || rel == "" {
			continue
		}
		dst := filepath.Join(dir, rel)
		if !strings.HasPrefix(dst, filepath.Clean(dir)+string(os.PathSeparator)) {
			return fmt.Errorf("Node.js's release holds %q", h.Name)
		}
		switch h.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(dst, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
				return err
			}
			f, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, os.FileMode(h.Mode)&0o755|0o644)
			if err != nil {
				return err
			}
			_, err = io.Copy(f, tr)
			if cerr := f.Close(); err == nil {
				err = cerr
			}
			if err != nil {
				return err
			}
		case tar.TypeSymlink:
			target := filepath.Join(filepath.Dir(dst), h.Linkname)
			if filepath.IsAbs(h.Linkname) || !strings.HasPrefix(target, filepath.Clean(dir)+string(os.PathSeparator)) {
				return fmt.Errorf("Node.js's release links %q out of it", h.Name)
			}
			if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
				return err
			}
			os.Remove(dst)
			if err := os.Symlink(h.Linkname, dst); err != nil {
				return err
			}
		}
	}
}

// InstallArtideck installs Artideck's command alone, as its own installer does, with the node t runs: no plugin goes
// into the reader's Claude Code or Codex.
func InstallArtideck(ctx context.Context, t Tools) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	npx := filepath.Join(filepath.Dir(t.Node), "npx")
	cmd := exec.CommandContext(ctx, npx, "--yes", "artideck@latest", "install", "--mode", "artifacts", "--harness", "none", "--yes")
	cmd.Env = t.Env()
	if home, err := os.UserHomeDir(); err == nil {
		cmd.Dir = home
	}
	cmd.WaitDelay = waitDelay
	out, err := cmd.CombinedOutput()
	if err != nil {
		if len(out) > 400 {
			out = out[len(out)-400:]
		}
		return fmt.Errorf("installing Artideck: %v: %s", err, bytes.TrimSpace(out))
	}
	return nil
}
