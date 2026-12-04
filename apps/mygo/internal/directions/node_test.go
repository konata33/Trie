package directions

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"testing"
)

// A release's checksums name the tarball of this Mac's kind; a range answer names the whole size.
func TestNodeRelease(t *testing.T) {
	sums := []byte("aaaa  node-v22.1.0.tar.gz\n" +
		"1111111111111111111111111111111111111111111111111111111111111111  node-v22.12.0-darwin-arm64.tar.gz\n" +
		"2222222222222222222222222222222222222222222222222222222222222222  node-v22.12.0-darwin-x64.tar.gz\n" +
		"3333333333333333333333333333333333333333333333333333333333333333  node-v22.12.0-darwin-arm64.tar.xz\n")
	name, sum, err := nodeRelease(sums, "arm64")
	if err != nil || name != "node-v22.12.0-darwin-arm64.tar.gz" || sum[0] != '1' {
		t.Errorf("arm64: %q %q %v", name, sum, err)
	}
	if name, _, _ := nodeRelease(sums, "x64"); name != "node-v22.12.0-darwin-x64.tar.gz" {
		t.Errorf("x64: %q", name)
	}
	if _, _, err := nodeRelease([]byte("nothing\n"), "arm64"); err == nil {
		t.Error("a release out of nothing")
	}
	if n, ok := rangeTotal("bytes 0-4194303/49283126"); !ok || n != 49283126 {
		t.Errorf("range %d %v", n, ok)
	}
	if _, ok := rangeTotal("bytes 0-10"); ok {
		t.Error("a total out of no total")
	}
}

type entry struct {
	name, link, body string
	dir              bool
}

func tarball(t *testing.T, entries []entry) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, e := range entries {
		h := &tar.Header{Name: e.name, Mode: 0o755}
		switch {
		case e.dir:
			h.Typeflag = tar.TypeDir
		case e.link != "":
			h.Typeflag, h.Linkname = tar.TypeSymlink, e.link
		default:
			h.Typeflag, h.Size = tar.TypeReg, int64(len(e.body))
		}
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if h.Typeflag == tar.TypeReg {
			tw.Write([]byte(e.body))
		}
	}
	tw.Close()
	gz.Close()
	return buf.Bytes()
}

// Node.js's release unpacks without its top folder, its links kept; one reaching out of the folder is refused.
func TestUntar(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "node-v22.12.0")
	good := tarball(t, []entry{
		{name: "node-v22.12.0-darwin-arm64/", dir: true},
		{name: "node-v22.12.0-darwin-arm64/bin/node", body: "#!/bin/sh\necho v22.12.0\n"},
		{name: "node-v22.12.0-darwin-arm64/lib/node_modules/npm/bin/npx-cli.js", body: "x"},
		{name: "node-v22.12.0-darwin-arm64/bin/npx", link: "../lib/node_modules/npm/bin/npx-cli.js"},
	})
	if err := untar(good, dir); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(filepath.Join(dir, "bin", "node")); err != nil || fi.Mode()&0o111 == 0 {
		t.Errorf("node %v %v", fi, err)
	}
	if l, err := os.Readlink(filepath.Join(dir, "bin", "npx")); err != nil || l != "../lib/node_modules/npm/bin/npx-cli.js" {
		t.Errorf("npx link %q %v", l, err)
	}
	if got := OwnNode(filepath.Dir(dir)); got != filepath.Join(dir, "bin", "node") {
		t.Errorf("own node %q", got)
	}
	for _, bad := range [][]entry{
		{{name: "top/../../escape", body: "x"}},
		{{name: "top/bin/evil", link: "../../../etc/passwd"}},
		{{name: "top/bin/abs", link: "/etc/passwd"}},
	} {
		if err := untar(tarball(t, bad), filepath.Join(t.TempDir(), "x")); err == nil {
			t.Errorf("%+v unpacked", bad)
		}
	}
}

// The newest Node.js set up is the one used.
func TestOwnNode(t *testing.T) {
	dir := t.TempDir()
	if OwnNode(dir) != "" {
		t.Error("a node out of nothing")
	}
	for _, v := range []string{"node-v22.9.0", "node-v22.12.0", "node-v22.10.1"} {
		os.MkdirAll(filepath.Join(dir, v, "bin"), 0o755)
		os.WriteFile(filepath.Join(dir, v, "bin", "node"), []byte("x"), 0o755)
	}
	if got := OwnNode(dir); got != filepath.Join(dir, "node-v22.12.0", "bin", "node") {
		t.Errorf("own node %q", got)
	}
}
