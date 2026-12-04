package triemcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"trie/internal/packstore"
)

// An English word must start a word wherever it is looked for: in a name, a source and a site's address as in the
// text.
func TestFindWordStartsInEveryField(t *testing.T) {
	lib := &shelf{items: []Item{
		{ID: "name", Favorite: true, Name: "Monolinear"},
		{ID: "source", Favorite: true, Name: "By its source", From: "Monolinear"},
		{ID: "host", Favorite: true, Name: "By its address", Page: "https://monolinear.example/"},
		{ID: "text", Favorite: true, Name: "By its text"},
		{ID: "linear", Favorite: true, Name: "Linear tools"},
	}, texts: map[string]string{"text": "a monolinear face"}}
	r := callTool(t, NewServer(lib), findName, map[string]any{"query": "linear"})
	has(t, r, `1 of the 5 favourites in Trie match "linear"`, key("linear"))
	for _, id := range []string{"name", "source", "host", "text"} {
		if strings.Contains(r.text, key(id)) {
			t.Errorf("linear found in a word it does not start:\n%s", r.text)
		}
	}
	has(t, callTool(t, NewServer(lib), findName, map[string]any{"query": "mono"}), "match \"mono\"", key("name"),
		key("source"), key("host"), key("text"))
}

// A name as written, case and accents and all, is the one written so, before names folded alike.
func TestNamesAsWritten(t *testing.T) {
	items := []Item{{ID: "one", Name: "Agile", Favorite: true}, {ID: "two", Name: "AGILE", Favorite: true}}
	for name, id := range map[string]string{"Agile": "one", "AGILE": "two"} {
		if it, why := resolve(name, items); it.ID != id || why != "" {
			t.Errorf("%s: %q, %s", name, it.ID, why)
		}
	}
	if _, why := resolve("agile", items); !strings.Contains(why, "several match") {
		t.Errorf("agile: %s", why)
	}
	items = []Item{{ID: "one", Name: "Cafe", Favorite: true}, {ID: "two", Name: "Café", Favorite: true}}
	if it, why := resolve("CAFÉ", items); it.ID != "" || !strings.Contains(why, "several match") {
		t.Errorf("CAFÉ: %q, %s", it.ID, why)
	}
}

// Pictures asked for by id from one of several items come with that item's head and the pictures; the other comes with
// its head alone, neither of them with an index or a text.
func TestChosenPicturesOfOne(t *testing.T) {
	s := NewServer(library(t))
	r := readTargets(t, s, map[string]any{"pictures": []string{key("motion") + "/p01"}}, "motion", "zh")
	has(t, r, key("motion")+" · work/motion", "Cloth posters · p01 · 40×30",
		key("zh")+" · article · https://ux.example.cn/mobile. Reference material the reader saved",
		`做好移动端网页适配的 4 个细节: its text (6 characters) comes with targets ["`+key("zh")+`"] and pictures [].`,
		"The text belongs to its makers")
	if len(r.images) != 1 || strings.Contains(r.text, "Text of ") || strings.Contains(r.text, "What follows is") {
		t.Errorf("%d images, or an index or a text with chosen pictures:\n%s", len(r.images), r.text)
	}
	// Asked for with its text, the text comes.
	has(t, readTargets(t, s, map[string]any{"pictures": []string{key("motion") + "/p01"}, "text_from": 0}, "motion", "zh"),
		"Text of 做好移动端网页适配的 4 个细节, characters 0–6 of 6:\n\n移动端正文。")
}

// A picture that cannot be read leaves its place to the next of its item's, each item keeping its turns.
func TestUnreadPictureLeavesItsPlace(t *testing.T) {
	lib := &shelf{t: t, root: t.TempDir()}
	for _, id := range []string{"first", "second"} {
		var files [][]string
		imgs := map[string]image.Image{}
		for i := range 9 {
			f := fmt.Sprintf("pictures/%02d.png", i+1)
			files, imgs[f] = append(files, []string{f}), paint(40, 30, "#123456")
		}
		addPainted(t, lib, id, "website", packstore.Manifest{Shape: packstore.ShapeWork, Category: "website", Name: id,
			Pictures: pics(files...)}, imgs)
	}
	writeIn(t, lib, "first", "pictures/01.png", []byte("not a picture"))
	r := readTargets(t, NewServer(lib), nil, key("first"))
	has(t, r, "first · p01: pictures/01.png cannot be read", "first · p09 · 40×30")
	if len(r.images) != maxImages || strings.Contains(r.text, "not sent") {
		t.Errorf("%d images:\n%s", len(r.images), r.text)
	}
	r = readTargets(t, NewServer(lib), nil, key("first"), key("second"))
	has(t, r, "first · p05 · 40×30", "first: not sent, as one reply holds no more: p06, p07, p08, p09.",
		"second · p04 · 40×30", "second: not sent, as one reply holds no more: p05, p06, p07, p08, p09.")
	if len(r.images) != maxImages || strings.Contains(r.text, "first · p06 ·") || strings.Contains(r.text, "second · p05 ·") {
		t.Errorf("%d images, the turns not kept:\n%s", len(r.images), r.text)
	}
}

// What must be said comes whole, fewer pictures going in its place: why each picture asked for cannot be sent, the
// item's head and its last lines.
func TestMustSayFirst(t *testing.T) {
	lib := &shelf{t: t, root: t.TempDir()}
	m := packstore.Manifest{Name: strings.Repeat("字", 120), Shape: packstore.ShapeWork}
	var asked []string
	for i := 1; i <= maxImages; i++ {
		id := fmt.Sprintf("p%02d", i)
		m.Pictures, asked = append(m.Pictures, packstore.Picture{ID: id, Files: []string{"08.jpg"}}), append(asked, id)
	}
	for i := range 56 {
		asked = append(asked, fmt.Sprintf("%02d%s", i, strings.Repeat("错", 62)))
	}
	dir := lib.add("gallery", "", "", time.Time{}, m)
	writePicture(t, filepath.Join(dir, "08.jpg"), 80, 40, false)
	data, _ := json.Marshal(map[string]any{"targets": []string{"gallery"}, "pictures": asked})
	res := NewServer(lib).Answer(context.Background(), readName, data)
	out, _ := json.Marshal(res)
	r := resultOf(res)
	n := tokens(r.text) + imageTokens*len(r.images)
	if got := strings.Count(r.text, "no such picture in it"); got != 56 || len(r.images) == 0 || len(r.images) == maxImages ||
		n > maxTokens || len(out) > maxWire {
		t.Errorf("%d of 56 reasons, %d images, %d tokens, %d bytes", got, len(r.images), n, len(out))
	}
	has(t, r, key("gallery")+" · work. Reference material the reader saved", "p01 · 80×40", "not sent, as one reply holds no "+
		"more: ", "The pictures belong to their makers")
}

// An index's heading counts in its item's room: a name too long for it is cut short before the address it is from.
func TestLongHeading(t *testing.T) {
	lib := &shelf{t: t, root: t.TempDir()}
	lib.add("long", "", "", time.Time{}, packstore.Manifest{Name: strings.Repeat("字", 7000), Shape: packstore.ShapeArticle,
		Source: "https://example.test/long"})
	data, _ := json.Marshal(map[string]any{"targets": []string{"long"}})
	res := NewServer(lib).Answer(context.Background(), readName, data)
	out, _ := json.Marshal(res)
	r := resultOf(res)
	if n := tokens(r.text); n > maxIndex/4 || len(out) > maxIndex+512 {
		t.Errorf("an index of %d tokens, %d bytes", n, len(out))
	}
	has(t, r, "# 字字字", "characters more did not fit in this reply", key("long")+" · article. What follows",
		"Source: https://example.test/long\n")
}

// What a reply quotes of a value it cannot take is its first characters.
func TestBadValuesQuotedShort(t *testing.T) {
	args, _ := json.Marshal(map[string]any{"kind": strings.Repeat("\u200b", 160000)})
	data, _ := json.Marshal(NewServer(&shelf{}).Answer(context.Background(), findName, args))
	if r := resultOf(NewServer(&shelf{}).Answer(context.Background(), findName, args)); len(data) > 4<<10 || !r.err ||
		!strings.Contains(r.text, "is not a kind") {
		t.Errorf("a long kind answered in %d bytes:\n%.300s", len(data), r.text)
	}
}

// A favourite's colours are those of its first picture once the library holds it: one looked for before it came is
// looked at again.
func TestFindColoursOnceThere(t *testing.T) {
	lib := &shelf{items: []Item{{ID: "fav", Favorite: true, Name: "Gallery work"}}, covers: map[string]image.Image{}}
	s := NewServer(lib)
	if r := callTool(t, s, findName, nil); strings.Contains(r.text, "Colours") {
		t.Fatalf("colours of no picture:\n%s", r.text)
	}
	lib.covers["fav"] = paint(24, 24, "#FFFFFF", image.Rect(0, 0, 24, 12), "#12303A")
	has(t, callTool(t, s, findName, nil), "Colours Trie measured in its first picture: #", "#FFFFFF 50 %", "#12303A 50 %")
}

// A read none of whose items could be read, one at least for good, failed; one partly read, or still being prepared,
// did not.
func TestReadFailedForGood(t *testing.T) {
	lib := library(t)
	lib.slow["motion"] = true
	s := NewServer(lib)
	for _, c := range []struct {
		targets []string
		err     bool
	}{{[]string{"broken"}, true}, {[]string{"broken", "nowhere"}, true}, {[]string{"broken", "zh"}, false},
		{[]string{"broken", "Cloth posters"}, false}, {[]string{"nowhere"}, false}} {
		if r := readTargets(t, s, nil, c.targets...); r.err != c.err {
			t.Errorf("%v: isError %v:\n%s", c.targets, r.err, r.text)
		}
	}
}

// A call larger than the app takes is refused by the relay as such, the app still answering the next.
func TestRelayRefusesLarge(t *testing.T) {
	dir := shortDir(t)
	l, err := Listen(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go Serve(l, NewServer(library(t)))
	cs := relay(t, SocketPath(dir))
	r := callRelay(t, cs, findName, map[string]any{"query": strings.Repeat("q", maxCall)})
	if !r.err || !strings.Contains(r.text, "This call is too large for Trie") {
		t.Errorf("a large call:\n%.300s", r.text)
	}
	has(t, callRelay(t, cs, findName, map[string]any{"query": "linear"}), `2 of the 7 favourites in Trie match "linear"`)
}

// The app's socket takes over only a socket a run before left: a file of another kind at its path stays, and so does
// what a folder of the library linked elsewhere holds.
func TestListenLeavesOthers(t *testing.T) {
	dir := shortDir(t)
	path := SocketPath(dir)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("reader data"), 0o600); err != nil {
		t.Fatal(err)
	}
	if l, err := Listen(dir); err == nil {
		l.Close()
		t.Error("listened over a file")
	}
	if data, _ := os.ReadFile(path); string(data) != "reader data" {
		t.Errorf("the file became %q", data)
	}
	// An integration folder that links elsewhere.
	other, elsewhere := shortDir(t), shortDir(t)
	if err := os.Symlink(elsewhere, packstore.IntegrationDir(other)); err != nil {
		t.Fatal(err)
	}
	left, err := net.Listen("unix", filepath.Join(elsewhere, socketName))
	if err != nil {
		t.Fatal(err)
	}
	left.(*net.UnixListener).SetUnlinkOnClose(false)
	left.Close()
	if l, err := Listen(other); err == nil {
		l.Close()
		t.Error("listened in a folder linked elsewhere")
	}
	if fi, err := os.Lstat(filepath.Join(elsewhere, socketName)); err != nil || fi.Mode().Type() != fs.ModeSocket {
		t.Errorf("what the linked folder held: %v, %v", fi, err)
	}
	// A socket a run before left is taken over.
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	left, err = net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	left.(*net.UnixListener).SetUnlinkOnClose(false)
	left.Close()
	l, err := Listen(dir)
	if err != nil {
		t.Fatal(err)
	}
	l.Close()
}
