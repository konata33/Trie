package fetch

import (
	"strings"
	"testing"
)

// PageCharset is the Content-Type's charset; else the byte order mark's; else the first known one a <meta> names in
// the page's first 1,024 bytes, as a browser's prescan finds it; else none
func TestPageCharset(t *testing.T) {
	for _, c := range []struct{ typ, page, want string }{
		{"text/html; charset=utf-8", `<meta charset="windows-1252">`, "utf-8"},
		{"text/html", "\xef\xbb\xbf<meta charset=windows-1252>", "utf-8"},
		{"text/html", "\xff\xfe<\x00p\x00>\x00", "utf-16le"},
		{"text/html", "\xfe\xff\x00<\x00p\x00>", "utf-16be"},
		{"text/html", `<!doctype html><html><head><title>Café</title><meta charset=windows-1252>`, "windows-1252"},
		{"text/html", `<META CHARSET=" Shift_JIS ">`, "shift_jis"},
		{"text/html", `<meta http-equiv="Content-Type" content="text/html; charset='gbk'">`, "gbk"},
		{"text/html", `<meta content="text/html; charset=gbk">`, ""},
		{"text/html", `<!-- <meta charset=windows-1252> --><p>Plain</p>`, ""},
		{"text/html", `<meta charset=nonsense><meta charset=big5>`, "big5"},
		{"text/html", `<meta charset=utf-16>`, "utf-8"},
		{"text/html", `<meta charset=x-user-defined>`, "windows-1252"},
		{"text/html", "<p>" + strings.Repeat(" ", 1024) + `<meta charset=windows-1252>`, ""},
		{"text/html", `<p>Plain</p>`, ""},
	} {
		if got := PageCharset(c.typ, []byte(c.page)); got != c.want {
			t.Errorf("%q, %q: %q, want %q", c.typ, c.page, got, c.want)
		}
	}
}

// A Content-Type's charset counts only as its own charset parameter, and only a label the Encoding Standard knows:
// else the page's own declaration decides, as for a feed its XML declaration.
func TestHeaderCharsetNotOneLeavesThePage(t *testing.T) {
	for _, typ := range []string{"text/html; charset=bogus", "text/html; x-charset=utf-8", "text/html; foo=charset=utf-8"} {
		if got := Charset(typ); got != "" {
			t.Errorf("Charset(%q) = %q, want none", typ, got)
		}
		page := []byte("<meta charset=windows-1252><p>caf\xe9</p>")
		if got := Decode(page, PageCharset(typ, page)); got != "<meta charset=windows-1252><p>café</p>" {
			t.Errorf("%q: %q", typ, got)
		}
	}
	for typ, want := range map[string]string{"text/html; x-charset=gbk; charset=big5": "big5", "text/html;charset=latin1": "latin1",
		"text/html ; Charset=UTF8": "utf8"} {
		if got := Charset(typ); got != want {
			t.Errorf("Charset(%q) = %q, want %q", typ, got, want)
		}
	}
	// A <meta>'s content still names its charset anywhere in it, as a browser's prescan reads it.
	if got := PageCharset("text/html", []byte(`<meta http-equiv="Content-Type" content="charset=gbk">`)); got != "gbk" {
		t.Errorf("meta content: %q", got)
	}
}

// A feed is read in the known charset its Content-Type names, else the encoding its XML declaration names
func TestFeedCharset(t *testing.T) {
	gbk := []byte("<?xml version=\"1.0\" encoding=\"GBK\"?><rss><channel><title>\xd6\xd0\xce\xc4</title></channel></rss>")
	for _, c := range []struct{ typ, want string }{
		{"application/rss+xml; charset=big5", "big5"},
		{"application/rss+xml; charset=bogus", "gbk"},
		{"application/rss+xml", "gbk"},
	} {
		if got := FeedCharset(c.typ, gbk); got != c.want {
			t.Errorf("%q: %q, want %q", c.typ, got, c.want)
		}
	}
	if got := Decode(gbk, FeedCharset("text/xml", gbk)); !strings.Contains(got, "<title>中文</title>") {
		t.Errorf("read as %q", got)
	}
	if got := FeedCharset("application/xml", []byte("<rss/>")); got != "" {
		t.Errorf("no declaration: %q", got)
	}
	if got := FeedCharset("application/xml", []byte("<?xml version = '1.0' encoding = 'windows-1252' ?><rss/>")); got != "windows-1252" {
		t.Errorf("spaced declaration: %q", got)
	}
}
