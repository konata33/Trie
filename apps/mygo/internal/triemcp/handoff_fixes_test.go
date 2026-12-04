package triemcp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/image/bmp"

	"trie/internal/packstore"
)

// Every item keeps its head and its last lines whatever the pictures asked for: four items, each asked for 64 pictures
// it cannot send with long names, say why one by one in an even share of what is left, and say the rest in one line
// each, with how many and how to ask for them; the reply stays within what the agents' clients take.
func TestEveryItemsHeadKeptPastItsReasons(t *testing.T) {
	lib := &shelf{t: t, root: t.TempDir()}
	var asked, targets, names []string
	for i := 1; i <= maxAsked; i++ {
		asked = append(asked, fmt.Sprintf("p%02d", i))
	}
	for i := range 4 {
		id := fmt.Sprintf("gallery-%d", i)
		name := strings.Repeat("設", 119) + strconv.Itoa(i)
		m := packstore.Manifest{Name: name, Shape: packstore.ShapeWork}
		for _, pic := range asked {
			m.Pictures = append(m.Pictures, packstore.Picture{ID: pic, Name: strings.Repeat("画", 120), Files: []string{pic + ".avif"}})
		}
		lib.add(id, "", "", time.Time{}, m)
		targets, names = append(targets, key(id)), append(names, name)
	}
	data, _ := json.Marshal(map[string]any{"targets": targets, "pictures": asked})
	res := NewServer(lib).Answer(context.Background(), readName, data)
	out, _ := json.Marshal(res)
	r := resultOf(res)
	if n := tokens(r.text); n > maxTokens || len(out) > maxWire {
		t.Errorf("a reply of %d tokens, %d bytes", n, len(out))
	}
	if got := strings.Count(r.text, "The pictures belong to their makers"); got != 4 {
		t.Errorf("%d of 4 items end with whose their pictures are", got)
	}
	for i, name := range names {
		if !strings.Contains(r.text, "# "+name+"\n\n"+targets[i]+" · work.") {
			t.Errorf("no head for %s", targets[i])
		}
		one := strings.Count(r.text, name+" · p")
		merged := regexp.MustCompile(regexp.QuoteMeta(name) + `: (\d+) more of the pictures asked for cannot be sent; ` +
			`this reply has no room to say why for each\. Ask for them with targets \["` + targets[i] + `"\] and pictures \[`).
			FindStringSubmatch(r.text)
		if merged == nil || one == 0 {
			t.Errorf("%s: %d reasons one by one, the rest in %q", targets[i], one, merged)
			continue
		}
		if rest, _ := strconv.Atoi(merged[1]); one+rest != maxAsked {
			t.Errorf("%s: %d reasons one by one and %d in one line, of %d", targets[i], one, rest, maxAsked)
		}
	}
}

// An item's long address is quoted short in the head of chosen pictures: both items keep their heads and their
// pictures.
func TestLongAddressLeavesOthersTheirPictures(t *testing.T) {
	lib := &shelf{t: t, root: t.TempDir()}
	long := "https://gallery.example/" + strings.Repeat("設", maxTokens+300)
	for _, id := range []string{"long-url", "short-url"} {
		source := "https://gallery.example/short"
		if id == "long-url" {
			source = long
		}
		dir := lib.add(id, "", "", time.Time{}, packstore.Manifest{Name: id, Source: source, Shape: packstore.ShapeWork,
			Pictures: []packstore.Picture{{ID: "p01", Files: []string{"pictures/01.png"}}}})
		writePicture(t, dir+"/pictures/01.png", 80, 40, false)
	}
	r := readTargets(t, NewServer(lib), map[string]any{"pictures": []string{"p01"}}, key("long-url"), key("short-url"))
	has(t, r, "# long-url\n", "# short-url\n", short(long, maxAddress)+". Reference material", "https://gallery.example/short. Reference")
	if len(r.images) != 2 {
		t.Errorf("%d of 2 pictures", len(r.images))
	}
}

// A picture the pack keeps as the kind it decodes as is sent, a BMP too.
func TestBMPSent(t *testing.T) {
	lib := &shelf{t: t, root: t.TempDir()}
	lib.add("bitmap", "brand", "", time.Time{}, packstore.Manifest{Shape: packstore.ShapeWork, Category: "brand", Name: "Bitmap",
		Pictures: pics([]string{"pictures/01.bmp"})})
	var b bytes.Buffer
	if err := bmp.Encode(&b, paint(40, 30, "#123456")); err != nil {
		t.Fatal(err)
	}
	writeIn(t, lib, "bitmap", "pictures/01.bmp", b.Bytes())
	r := readTargets(t, NewServer(lib), nil, key("bitmap"))
	has(t, r, "Bitmap · p01 · 40×30")
	if len(r.images) != 1 {
		t.Errorf("%d images:\n%s", len(r.images), r.text)
	}
}

// A page of one screen, its foot joined on, is listed as tall as it is: neither scaled down nor cut, as the pack's
// writer now gives it, and as one given with the screen's height and the page's.
func TestOneScreenPageListedAtItsHeight(t *testing.T) {
	lib := &shelf{t: t, root: t.TempDir()}
	for id, pic := range map[string]packstore.Picture{
		"merged":  {ID: "p01", W: 390, H: 844, OW: 390, OH: 980, LastH: 980, Files: []string{"pictures/01.jpg"}},
		"written": {ID: "p01", W: 390, H: 980, Files: []string{"pictures/01.jpg"}},
	} {
		addPainted(t, lib, id, "website", packstore.Manifest{Name: id, Shape: packstore.ShapeWork, Pictures: []packstore.Picture{pic}},
			map[string]image.Image{"pictures/01.jpg": paint(390, 980, "#123456")})
		index := readTargets(t, NewServer(lib), map[string]any{"pictures": []string{}}, key(id)).text
		if !strings.Contains(index, "- p01 · 390×980\n") || strings.Contains(index, "scaled down") {
			t.Errorf("%s: a page of one screen of 390×980 is listed:\n%s", id, index)
		}
	}
}
