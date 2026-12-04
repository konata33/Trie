package linkicons

import (
	"bytes"
	"cmp"
	"context"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"trie/internal/fetch"
)

// fakeWeb answers requests from a table, 404 for an address not in it, and counts the requests sent.
type fakeWeb struct {
	mu      sync.Mutex
	answers map[string]answer
	asked   map[string]int
	hold    chan struct{} // when set, requests wait for it to close, or for their ctx to end
}

// answer is a response, 200 unless status says otherwise, ending at at after redirects; or err.
type answer struct {
	status int
	kind   string
	body   []byte
	at     string
	err    error
}

func newWeb(answers map[string]answer) *fakeWeb {
	return &fakeWeb{answers: answers, asked: map[string]int{}}
}

func (w *fakeWeb) fetch(ctx context.Context, url string, _ func(string) bool, maxBytes int) (*fetch.Response, error) {
	if err := ctx.Err(); err != nil {
		return nil, err // never sent
	}
	w.mu.Lock()
	w.asked[url]++
	a, ok := w.answers[url]
	hold := w.hold
	w.mu.Unlock()
	if hold != nil {
		select {
		case <-hold:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	switch {
	case !ok:
		return &fetch.Response{URL: url, Status: 404, Type: "text/html", Body: []byte("not found")}, nil
	case a.err != nil:
		return nil, a.err
	case len(a.body) > maxBytes:
		return nil, errors.New("too large")
	}
	return &fetch.Response{URL: cmp.Or(a.at, url), Status: cmp.Or(a.status, 200), Type: a.kind, Body: a.body}, nil
}

func (w *fakeWeb) count(url string) int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.asked[url]
}

func (w *fakeWeb) total() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	n := 0
	for _, c := range w.asked {
		n += c
	}
	return n
}

func service(t *testing.T, w *fakeWeb, changed func()) (*Service, string) {
	dir := filepath.Join(t.TempDir(), "icons")
	s := New(dir, func() fetch.Fetch { return w.fetch }, changed)
	t.Cleanup(s.Stop)
	return s, dir
}

func running(s *Service, host string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.running[host]
	return ok
}

func wait(t *testing.T, c <-chan struct{}) {
	t.Helper()
	select {
	case <-c:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out")
	}
}

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); !ok(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("timed out")
		}
	}
}

var (
	red   = color.NRGBA{255, 0, 0, 255}
	green = color.NRGBA{0, 255, 0, 255}
	blue  = color.NRGBA{0, 0, 255, 255}
)

const redSVG = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16"><rect width="16" height="16" fill="#ff0000"/></svg>`

func near(a, b color.NRGBA) bool {
	d := func(x, y uint8) bool { return max(x, y)-min(x, y) <= 2 }
	return d(a.R, b.R) && d(a.G, b.G) && d(a.B, b.B) && d(a.A, b.A)
}

func pngOf(t *testing.T, w, h int, c color.NRGBA) []byte {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for i := 0; i < len(img.Pix); i += 4 {
		copy(img.Pix[i:], []byte{c.R, c.G, c.B, c.A})
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func page(links string) answer {
	return answer{kind: "text/html; charset=utf-8", body: []byte("<!doctype html><html><head>" + links + "</head><body></body></html>")}
}

type icoEntry struct {
	side, bits int
	data       []byte
}

func icoOf(entries ...icoEntry) []byte {
	b := []byte{0, 0, 1, 0, byte(len(entries)), 0}
	offset := 6 + 16*len(entries)
	for _, e := range entries {
		b = append(b, byte(e.side), byte(e.side), 0, 0, 1, 0, byte(e.bits), 0) // 256 is written as 0
		b = binary.LittleEndian.AppendUint32(b, uint32(len(e.data)))
		b = binary.LittleEndian.AppendUint32(b, uint32(offset))
		offset += len(e.data)
	}
	for _, e := range entries {
		b = append(b, e.data...)
	}
	return b
}

// dib is a square bitmap as an ICO keeps it: a BITMAPINFOHEADER with the height doubled, then rest (palette, rows
// from the bottom up, AND mask).
func dib(side, bits int, rest []byte) []byte {
	b := binary.LittleEndian.AppendUint32(nil, 40)
	b = binary.LittleEndian.AppendUint32(b, uint32(side))
	b = binary.LittleEndian.AppendUint32(b, uint32(2*side))
	b = binary.LittleEndian.AppendUint16(b, 1)
	b = binary.LittleEndian.AppendUint16(b, uint16(bits))
	b = append(b, make([]byte, 24)...) // uncompressed; sizes, resolutions and colour counts left 0
	return append(b, rest...)
}

// halfRed is a 16 by 16 32-bit bitmap's rows and AND mask: red on the left half and see-through on the right, by
// alpha when withAlpha, else by the mask with every alpha 0.
func halfRed(withAlpha bool) []byte {
	var b []byte
	for range 16 {
		for x := range 16 {
			switch {
			case x >= 8:
				b = append(b, 255, 0, 0, 0)
			case withAlpha:
				b = append(b, 0, 0, 255, 255)
			default:
				b = append(b, 0, 0, 255, 0)
			}
		}
	}
	for range 16 {
		b = append(b, 0x00, 0xff, 0, 0) // rows of 32 bits; set bits are see-through
	}
	return b
}

func TestCandidates(t *testing.T) {
	for _, c := range []struct {
		name, page, at string
		want           []string
	}{
		{"kinds in order", `
			<link rel="apple-touch-icon" href="/touch.png">
			<link rel="apple-touch-icon-precomposed" sizes="152x152" href="/touch-152.png">
			<link rel="icon" type="image/png" sizes="16x16" href="/16.png">
			<link rel="icon" type="image/png" sizes="192x192" href="/192.png">
			<link rel="mask-icon" href="/mask.svg" color="#000">
			<link rel="manifest" href="/site.webmanifest">
			<link rel="Shortcut Icon" href="/logo.svg">`, "https://example.com/",
			[]string{"https://example.com/logo.svg", "https://example.com/192.png", "https://example.com/touch.png",
				"https://example.com/touch-152.png", "https://example.com/16.png", "https://example.com/favicon.ico"}},
		{"sizes", `
			<link rel="icon" sizes="32x32" href="/32.png">
			<link rel="icon" sizes="16x16" href="/16.png">
			<link rel="icon" href="/favicon.ico">
			<link rel="icon" sizes="16x16 48x48" href="/multi.ico">
			<link rel="icon" sizes="any" href="/any.png">`, "https://example.com/",
			[]string{"https://example.com/any.png", "https://example.com/multi.ico", "https://example.com/32.png",
				"https://example.com/favicon.ico", "https://example.com/16.png"}},
		{"resolved against the final address, five named and /favicon.ico", `
			<link rel="icon" type="image/svg+xml" href="icon">
			<link rel="icon" sizes="64x64" href="//cdn.example.net/64.png">
			<link rel="icon" sizes="48x48" href="48.png">
			<link rel="icon" sizes="40x40" href="40.png">
			<link rel="icon" sizes="36x36" href="36.png">
			<link rel="icon" sizes="33x33" href="33.png">
			<link rel="icon" sizes="32x32" href="32.png">`, "https://www.example.com/blog/",
			[]string{"https://www.example.com/blog/icon", "https://cdn.example.net/64.png", "https://www.example.com/blog/48.png",
				"https://www.example.com/blog/40.png", "https://www.example.com/blog/36.png", "https://www.example.com/favicon.ico"}},
		{"against the page's base, not in a template, an address's fragment no other address", `
			<template><link rel="icon" href="/example.svg"></template>
			<base href="/assets/"><base href="/other/">
			<link rel="icon" sizes="48x48" href="icon.png#a"><link rel="icon" sizes="48x48" href="icon.png#b">
			<link rel="stylesheet" href="/style.css">`, "https://example.com/",
			[]string{"https://example.com/assets/icon.png", "https://example.com/favicon.ico"}},
		{"past 512 open elements; not in comments or scripts", strings.Repeat("<div>", 600) +
			`<!-- <link rel="icon" href="/old.png"> --><script>document.write('<link rel="icon" href="/js.png">')</script>
			<link rel="icon" sizes="32x32" href="/deep.png">`, "https://example.com/",
			[]string{"https://example.com/deep.png", "https://example.com/favicon.ico"}},
		{"no page", "", "https://www.example.com/blog/", []string{"https://www.example.com/favicon.ico"}},
	} {
		if got := candidates([]byte(c.page), c.at); !slices.Equal(got, c.want) {
			t.Errorf("%s: candidates = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestFetchKeepsTheBestIcon(t *testing.T) {
	links := `<link rel="apple-touch-icon" href="/touch.png"><link rel="icon" sizes="192x192" href="/big.png"><link rel="icon" href="/logo.svg">`
	w := newWeb(map[string]answer{
		"https://example.com/":          page(links),
		"https://example.com/touch.png": {body: pngOf(t, 180, 180, green)},
		"https://example.com/big.png":   {body: pngOf(t, 192, 192, blue)},
		"https://example.com/logo.svg":  {kind: "image/svg+xml", body: []byte(redSVG)},
		// An SVG that is no SVG gives way to the next icon.
		"https://example.org/":         page(links),
		"https://example.org/logo.svg": {kind: "text/html", body: []byte("<!doctype html><title>Moved</title>")},
		"https://example.org/big.png":  {body: pngOf(t, 192, 192, blue)},
	})
	s, dir := service(t, w, nil)
	s.fetchAll(context.Background(), []string{"example.com", "example.org"})
	for host, want := range map[string]color.NRGBA{"example.com": red, "example.org": blue} {
		img, ok := s.Icon(host)
		if !ok {
			t.Fatalf("%s: no icon", host)
		}
		icon, ok := img.(*image.NRGBA)
		if !ok || icon.Rect != image.Rect(0, 0, 64, 64) {
			t.Fatalf("%s: icon is %T of %v, want a 64x64 *image.NRGBA", host, img, img.Bounds())
		}
		if c := icon.NRGBAAt(32, 32); !near(c, want) {
			t.Errorf("%s: icon is %v, want %v", host, c, want)
		}
		data, err := os.ReadFile(filepath.Join(dir, host+".png"))
		if err != nil {
			t.Fatal(err)
		}
		if c, err := png.DecodeConfig(bytes.NewReader(data)); err != nil || c.Width != 64 || c.Height != 64 {
			t.Errorf("%s: kept file is %dx%d (%v), want 64x64", host, c.Width, c.Height, err)
		}
	}
	if n := w.count("https://example.com/big.png") + w.count("https://example.com/touch.png"); n != 0 {
		t.Errorf("asked for %d more icons after the SVG decoded", n)
	}
	if n := w.count("https://example.org/touch.png"); n != 0 {
		t.Errorf("asked for the touch icon %d times after the large icon decoded", n)
	}
}

func TestFaviconWhenThePageNamesNone(t *testing.T) {
	w := newWeb(map[string]answer{
		"https://plain.example/":            page(`<link rel="stylesheet" href="/site.css">`),
		"https://plain.example/favicon.ico": {body: pngOf(t, 32, 32, red)},
		// Not HTML, after a redirect: /favicon.ico at the final origin.
		"https://json.example/":                {kind: "application/json", body: []byte(`{}`), at: "https://www.json.example/"},
		"https://www.json.example/favicon.ico": {body: pngOf(t, 32, 32, green)},
		// Not 200: what the page names is not read.
		"https://gone.example/":            {status: 404, kind: "text/html", body: []byte(`<link rel="icon" href="/named.png">`)},
		"https://gone.example/favicon.ico": {body: pngOf(t, 32, 32, blue)},
	})
	s, _ := service(t, w, nil)
	s.fetchAll(context.Background(), []string{"plain.example", "json.example", "gone.example"})
	for host, want := range map[string]color.NRGBA{"plain.example": red, "json.example": green, "gone.example": blue} {
		img, ok := s.Icon(host)
		if !ok {
			t.Errorf("%s: no icon", host)
		} else if c := img.(*image.NRGBA).NRGBAAt(32, 32); !near(c, want) {
			t.Errorf("%s: icon is %v, want %v", host, c, want)
		}
	}
	if n := w.count("https://gone.example/named.png"); n != 0 {
		t.Errorf("asked for an icon named by a 404 page %d times", n)
	}
}

func TestDecodesICO(t *testing.T) {
	ctx := context.Background()
	icon := decode(ctx, icoOf(icoEntry{16, 32, dib(16, 32, halfRed(true))}, icoEntry{48, 32, pngOf(t, 48, 48, green)}))
	if icon == nil || !near(icon.NRGBAAt(32, 32), green) {
		t.Fatalf("ICO's largest picture, a PNG, decoded as %v", icon)
	}
	for _, withAlpha := range []bool{true, false} {
		icon := decode(ctx, icoOf(icoEntry{16, 32, dib(16, 32, halfRed(withAlpha))}))
		if icon == nil {
			t.Fatalf("32-bit bitmap (alpha %v) did not decode", withAlpha)
		}
		if c := icon.NRGBAAt(8, 32); !near(c, red) {
			t.Errorf("32-bit bitmap (alpha %v): left half is %v, want red", withAlpha, c)
		}
		if c := icon.NRGBAAt(56, 32); c.A != 0 {
			t.Errorf("32-bit bitmap (alpha %v): right half is %v, want see-through", withAlpha, c)
		}
	}
}

func TestDecodesPaletteICOWithSips(t *testing.T) {
	if _, err := exec.LookPath("sips"); err != nil {
		t.Skip("sips is macOS's")
	}
	palette := make([]byte, 256*4)
	copy(palette[4:], []byte{0, 255, 0, 0}) // index 1, BGRA: green
	rest := append(append(palette, bytes.Repeat([]byte{1}, 16*16)...), make([]byte, 16*4)...)
	ico := icoOf(icoEntry{16, 8, dib(16, 8, rest)}, icoEntry{8, 32, dib(8, 32, make([]byte, 8*8*4+8*4))})
	if icon := decode(context.Background(), ico); icon == nil || !near(icon.NRGBAAt(32, 32), green) {
		t.Fatalf("8-bit ICO decoded as %v, want green", icon)
	}
}

func TestDecodesLossyWebPInBrowserColours(t *testing.T) {
	if _, err := exec.LookPath("sips"); err != nil {
		t.Skip("sips is macOS's")
	}
	white, _ := hex.DecodeString("52494646240000005745425056503820180000003001009d012a1000100001402625a400037000fefcf40000")
	icon := decode(context.Background(), white)
	if icon == nil {
		t.Fatal("lossy WebP did not decode")
	}
	if c := icon.NRGBAAt(32, 32); c.R < 250 || c.G < 250 || c.B < 250 {
		t.Errorf("white reads as %v", c)
	}
}

func TestDecodesSVG(t *testing.T) {
	ctx := context.Background()
	if icon := decode(ctx, []byte(redSVG)); icon == nil || !near(icon.NRGBAAt(32, 32), red) {
		t.Fatalf("SVG drew %v", icon)
	}
	refused := `<!DOCTYPE svg [<!ENTITY x "y">]><svg xmlns="http://www.w3.org/2000/svg"><rect width="16" height="16"/></svg>`
	if decode(ctx, []byte(refused)) != nil {
		t.Error("an SVG SanitizeSVG refuses decoded")
	}
	empty := `<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16"><image href="data:image/png;base64,AAAA" width="16" height="16"/></svg>`
	if decode(ctx, []byte(empty)) != nil {
		t.Error("an SVG with nothing to see decoded")
	}
	if decode(ctx, pngOf(t, 8, 8, red)) != nil {
		t.Error("an 8 by 8 picture decoded")
	}
	// A wordmark or a bar, far wider than high, is no icon; a little wider than high is.
	if decode(ctx, pngOf(t, 120, 30, red)) != nil {
		t.Error("a bar four times wider than high decoded")
	}
	if decode(ctx, pngOf(t, 64, 40, red)) == nil {
		t.Error("an icon a little wider than high did not decode")
	}
}

func TestNoneMarker(t *testing.T) {
	w := newWeb(map[string]answer{"https://bare.example/": page("")})
	s, dir := service(t, w, nil)
	ctx := context.Background()
	s.fetchAll(ctx, []string{"bare.example"})
	marker := filepath.Join(dir, "bare.example.none")
	if _, err := os.Stat(marker); err != nil {
		t.Fatal("no marker for a host with no icon:", err)
	}
	s.fetchAll(ctx, []string{"bare.example"})
	if n := w.count("https://bare.example/"); n != 1 {
		t.Fatalf("home page asked for %d times within a week of the marker, want 1", n)
	}
	old := time.Now().Add(-8 * 24 * time.Hour)
	if err := os.Chtimes(marker, old, old); err != nil {
		t.Fatal(err)
	}
	s.fetchAll(ctx, []string{"bare.example"})
	if n := w.count("https://bare.example/"); n != 2 {
		t.Fatalf("home page asked for %d times after the marker aged a week, want 2", n)
	}
	if info, err := os.Stat(marker); err != nil || time.Since(info.ModTime()) > time.Hour {
		t.Errorf("marker not renewed: %v", err)
	}
	if _, ok := s.Icon("bare.example"); ok {
		t.Error("an icon for a host with none")
	}
}

func TestUnansweredIsNotMarked(t *testing.T) {
	refused := &fetch.NetError{Err: errors.New("connection refused")}
	w := newWeb(map[string]answer{"https://down.example/": {err: refused}, "https://www.down.example/": {err: refused},
		"https://down.example/favicon.ico": {err: refused}})
	s, dir := service(t, w, nil)
	s.fetchAll(context.Background(), []string{"down.example"})
	s.fetchAll(context.Background(), []string{"down.example"})
	if n := w.count("https://down.example/"); n != 1 {
		t.Errorf("an unanswered host asked for %d times in one run, want 1", n)
	}
	if files, _ := os.ReadDir(dir); len(files) != 0 {
		t.Errorf("files kept for an unanswered host: %v", files)
	}
}

func TestOneFetchPerHost(t *testing.T) {
	w := newWeb(map[string]answer{"https://example.com/": page(""), "https://example.com/favicon.ico": {body: pngOf(t, 32, 32, red)}})
	w.hold = make(chan struct{})
	changed := make(chan struct{}, 8)
	s, _ := service(t, w, func() { changed <- struct{}{} })
	ctx := context.Background()
	first := s.enqueue([]string{"example.com"}, true)
	if again := s.enqueue([]string{"example.com", "example.com"}, false); len(first) != 1 || len(again) != 1 || again[0] != first[0] {
		t.Fatal("a second request for a host being fetched did not join the first")
	}
	fetched := make(chan struct{})
	go func() {
		s.fetchAll(ctx, []string{"example.com", "example.com"})
		close(fetched)
	}()
	s.Want([]string{"example.com"})
	s.WantLater([]string{"example.com"})
	close(w.hold)
	wait(t, fetched)
	wait(t, first[0])
	if n := w.count("https://example.com/"); n != 1 {
		t.Errorf("home page asked for %d times, want 1", n)
	}
	if n := len(changed); n != 1 {
		t.Errorf("changed called %d times, want 1", n)
	}
}

func TestWantCallsChanged(t *testing.T) {
	w := newWeb(map[string]answer{"https://example.com/": page(`<link rel="icon" href="/icon.png">`), "https://example.com/icon.png": {body: pngOf(t, 32, 32, red)}})
	changed := make(chan struct{}, 1)
	s, _ := service(t, w, func() { changed <- struct{}{} })
	if _, ok := s.Icon("example.com"); ok {
		t.Fatal("an icon before any fetch")
	}
	s.Want([]string{"example.com"})
	wait(t, changed)
	// Icon remembered the host had no file; the save made it forget.
	if img, ok := s.Icon("example.com"); !ok || !near(img.(*image.NRGBA).NRGBAAt(32, 32), red) {
		t.Errorf("icon after changed is %v, %v", img, ok)
	}
}

// A wait given up ends the wait, not the fetch.
func TestFetchReturnsWhenCtxEnds(t *testing.T) {
	w := newWeb(map[string]answer{"https://example.com/": page(""), "https://example.com/favicon.ico": {body: pngOf(t, 32, 32, red)}})
	w.hold = make(chan struct{})
	s, dir := service(t, w, nil)
	ctx, cancel := context.WithCancel(context.Background())
	returned := make(chan struct{})
	go func() {
		s.fetchAll(ctx, []string{"example.com"})
		close(returned)
	}()
	waitFor(t, func() bool { return w.count("https://example.com/") == 1 })
	cancel()
	wait(t, returned)
	// The fetch goes on, and keeps what it learns.
	close(w.hold)
	waitFor(t, func() bool { return !running(s, "example.com") })
	if _, ok := s.Icon("example.com"); !ok || w.count("https://example.com/") != 1 {
		t.Errorf("after the wait was given up: icon %v, home page asked for %d times", ok, w.count("https://example.com/"))
	}
	if files, _ := os.ReadDir(dir); len(files) != 1 {
		t.Errorf("files kept: %v", files)
	}
}

func TestStop(t *testing.T) {
	w := newWeb(map[string]answer{"https://example.com/": page(""), "https://example.com/favicon.ico": {body: pngOf(t, 32, 32, red)}})
	w.hold = make(chan struct{})
	defer close(w.hold)
	s, dir := service(t, w, nil)
	s.Want([]string{"example.com"})
	waitFor(t, func() bool { return w.count("https://example.com/") == 1 })
	s.Stop()
	waitFor(t, func() bool { return !running(s, "example.com") })
	s.fetchAll(context.Background(), []string{"example.com", "other.example"})
	s.Want([]string{"third.example"})
	time.Sleep(20 * time.Millisecond)
	if n := w.total(); n != 1 {
		t.Errorf("%d requests after Stop", n-1)
	}
	if files, _ := os.ReadDir(dir); len(files) != 0 {
		t.Errorf("files kept for a fetch Stop gave up: %v", files)
	}
}

func TestIgnoresHostsThatAreNoFileNames(t *testing.T) {
	w := newWeb(nil)
	s, _ := service(t, w, nil)
	s.fetchAll(context.Background(), []string{"", "../example.com", ".example.com", "Example.com", "example.com/x"})
	if n := w.total(); n != 0 {
		t.Errorf("%d requests for hosts that are no file names", n)
	}
	if _, ok := s.Icon("../example.com"); ok {
		t.Error("an icon for ../example.com")
	}
}

// A site whose links name it with "www.", its name without known to no one, has its icon fetched there.
func TestSiteOnlyAtWWW(t *testing.T) {
	notFound := &fetch.NetError{Err: &net.DNSError{Name: "example.test", IsNotFound: true}}
	w := newWeb(map[string]answer{
		"https://www.example.test/":         page(`<link rel="icon" href="/icon.png">`),
		"https://www.example.test/icon.png": {body: pngOf(t, 32, 32, red)},
		"https://example.test/":             {err: notFound},
	})
	s, _ := service(t, w, nil)
	s.fetchAll(context.Background(), []string{"example.test"})
	if _, ok := s.Icon("example.test"); !ok {
		t.Errorf("no icon; asked %v", w.asked)
	}
}

// At most four sites are fetched at once, from one queue, the sites of the article being read first; the others wait
// with no goroutine of their own.
func TestQueue(t *testing.T) {
	w := newWeb(nil)
	w.hold = make(chan struct{})
	s, _ := service(t, w, nil)
	var later []string
	for i := range 250 {
		later = append(later, fmt.Sprintf("site-%d.example", i))
	}
	s.WantLater(later)
	waitFor(t, func() bool { return w.total() == 4 })
	s.Want([]string{"read.example", "site-200.example"})
	s.mu.Lock()
	busy, next := s.busy, slices.Clone(s.queue[:2])
	s.mu.Unlock()
	if busy != workers || !slices.Equal(next, []string{"read.example", "site-200.example"}) {
		t.Errorf("%d workers, the queue starts %q", busy, next)
	}
	close(w.hold)
	waitFor(t, func() bool { return !running(s, "site-249.example") })
	if n := w.count("https://site-200.example/"); n != 1 {
		t.Errorf("a site asked for twice was read %d times", n)
	}
}

// A fetch that ends as the app quits keeps nothing and redraws nothing, though its last answer came.
func TestStopWhileAnIconComes(t *testing.T) {
	body := pngOf(t, 32, 32, red)
	entered := make(chan struct{})
	changed := make(chan struct{}, 1)
	s := New(t.TempDir(), func() fetch.Fetch {
		return func(ctx context.Context, url string, _ func(string) bool, _ int) (*fetch.Response, error) {
			if strings.HasSuffix(url, ".ico") {
				close(entered)
				<-ctx.Done()
				return &fetch.Response{Status: 200, Body: body}, nil
			}
			return &fetch.Response{Status: 200, URL: url, Type: "text/html"}, nil
		}
	}, func() { changed <- struct{}{} })
	done := s.enqueue([]string{"example.test"}, true)
	wait(t, entered)
	s.Stop()
	wait(t, done[0])
	if _, ok := s.Icon("example.test"); ok || len(changed) != 0 {
		t.Errorf("an icon kept after Stop: %v, redrawn %d times", ok, len(changed))
	}
}

// A kept icon that does not read is fetched again.
func TestBrokenIconFetchedAgain(t *testing.T) {
	w := newWeb(map[string]answer{"https://example.test/favicon.ico": {body: pngOf(t, 32, 32, red)}})
	s, dir := service(t, w, nil)
	must := func(err error) {
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.MkdirAll(dir, 0o755))
	must(os.WriteFile(filepath.Join(dir, "example.test.png"), []byte("incomplete"), 0o600))
	if _, ok := s.Icon("example.test"); ok {
		t.Fatal("a broken file reads")
	}
	s.fetchAll(context.Background(), []string{"example.test"})
	if _, ok := s.Icon("example.test"); !ok {
		t.Errorf("a broken file stays; asked %d times", w.total())
	}
}

// A host too long to name a file keeps its icon under its hash.
func TestLongHost(t *testing.T) {
	host := strings.Join([]string{strings.Repeat("a", 63), strings.Repeat("b", 63), strings.Repeat("c", 63), strings.Repeat("d", 59)}, ".")
	w := newWeb(map[string]answer{"https://" + host + "/favicon.ico": {body: pngOf(t, 32, 32, red)}})
	s, _ := service(t, w, nil)
	s.fetchAll(context.Background(), []string{host})
	if _, ok := s.Icon(host); !ok {
		t.Errorf("a %d-byte host keeps no icon", len(host))
	}
}

// A long address in a page that names no icon is not read, nor kept in memory.
func TestLongAddressNotRead(t *testing.T) {
	markup := []byte(`<link rel="stylesheet" href="/style.css#` + strings.Repeat("a", 8192) + `"><link rel="icon" href="/` + strings.Repeat("b", 4096) + `.png">`)
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	got := candidates(markup, "https://example.test/")
	runtime.ReadMemStats(&after)
	if !slices.Equal(got, []string{"https://example.test/favicon.ico"}) {
		t.Fatalf("candidates %q", got)
	}
	if n := after.TotalAlloc - before.TotalAlloc; n > 1<<20 {
		t.Errorf("%d bytes taken reading them", n)
	}
}

// An ICO whose largest picture shows nothing gives the next that does.
func TestICOTriesTheNextPicture(t *testing.T) {
	ico := icoOf(icoEntry{32, 32, pngOf(t, 32, 32, green)}, icoEntry{48, 32, pngOf(t, 48, 48, color.NRGBA{})})
	if img := decode(context.Background(), ico); img == nil || !near(img.NRGBAAt(32, 32), green) {
		t.Errorf("decoded %v, want the green 32 by 32 picture", img)
	}
}

// Two slow connections, through a proxy that takes seconds to open each, still bring the icon.
func TestSlowSiteWithinBudget(t *testing.T) {
	dir := t.TempDir()
	body := pngOf(t, 32, 32, red)
	synctest.Test(t, func(t *testing.T) {
		s := New(dir, func() fetch.Fetch {
			return func(ctx context.Context, url string, _ func(string) bool, _ int) (*fetch.Response, error) {
				select {
				case <-time.After(11 * time.Second):
				case <-ctx.Done():
					return nil, ctx.Err()
				}
				if strings.HasSuffix(url, ".png") {
					return &fetch.Response{Status: 200, Body: body}, nil
				}
				return &fetch.Response{Status: 200, URL: url, Type: "text/html", Body: []byte(`<link rel="icon" href="https://cdn.example/icon.png">`)}, nil
			}
		}, nil)
		defer s.Stop()
		s.fetchAll(context.Background(), []string{"example.test"})
		if _, ok := s.Icon("example.test"); !ok {
			t.Error("no icon from a site 11 seconds a connection away")
		}
	})
}

// An ICO's bitmap that says it is larger than an ICO's pictures are is not handed to sips.
func TestBitmapFits(t *testing.T) {
	huge := dib(16, 8, nil)
	binary.LittleEndian.PutUint32(huge[4:], 50_000)
	if !bitmapFits(dib(16, 8, nil)) || bitmapFits(huge) || bitmapFits([]byte{1, 2, 3}) {
		t.Error("a bitmap's size misread")
	}
}
