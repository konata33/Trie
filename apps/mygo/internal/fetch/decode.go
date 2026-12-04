package fetch

import (
	"bytes"
	"regexp"
	"strings"
	"unicode/utf8"

	"trie/internal/web"

	"golang.org/x/net/html"
	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/htmlindex"
	"golang.org/x/text/encoding/unicode"
)

var (
	// A Content-Type names its charset in its charset parameter; a <meta>'s content anywhere in it, as a browser's
	// prescan reads it.
	parameter = regexp.MustCompile(`;[` + web.Space + `]*charset[` + web.Space + `]*=[` + web.Space + `]*["']?([\w-]+)`)
	charset   = regexp.MustCompile(`charset[` + web.Space + `]*=[` + web.Space + `]*["']?([\w-]+)`)
	// An XML declaration names its document's encoding, white space allowed around its equals sign.
	xmlEncoding = regexp.MustCompile(`<\?xml[^>]*encoding[` + web.Space + `]*=[` + web.Space + `]*["']([\w-]+)`)
)

// FeedCharset is the charset a feed is read in: the known one its Content-Type names (Charset); else the encoding
// its XML declaration names within its first 200 bytes; "" for neither, UTF-8.
func FeedCharset(contentType string, body []byte) string {
	if label := Charset(contentType); label != "" {
		return label
	}
	// The cut at 200 bytes may split a character, which the pattern never needs.
	return named(xmlEncoding, string(body[:min(len(body), 200)]))
}

// Charset is the charset a Content-Type's charset parameter names, read with
// /;\s*charset\s*=\s*["']?([\w-]+)/i; "" when it names none, or a label the
// WHATWG Encoding Standard does not know, so that the body's byte order mark
// or its own declaration decides. Labels are case-insensitive, so the lowered
// spelling is returned.
func Charset(contentType string) string {
	label := named(parameter, contentType)
	if _, err := htmlindex.Get(label); err != nil {
		return ""
	}
	return label
}

// named is the label re finds in s, lowered; "" for none.
func named(re *regexp.Regexp, s string) string {
	if m := re.FindStringSubmatch(strings.Map(web.LowerASCII, s)); m != nil {
		return m[1]
	}
	return ""
}

// PageCharset is the charset an HTML page is read in: the known one its
// Content-Type names (Charset); else the one its byte order mark gives; else, as a
// browser's prescan finds it, the first known one a <meta charset>, or a
// <meta http-equiv="Content-Type"> by its content, names within the page's
// first 1,024 bytes (UTF-16 there reads as UTF-8, the markup having read as
// ASCII, and x-user-defined as windows-1252); "" for none.
func PageCharset(contentType string, body []byte) string {
	if label := Charset(contentType); label != "" {
		return label
	}
	switch {
	case bytes.HasPrefix(body, []byte("\xef\xbb\xbf")):
		return "utf-8"
	case bytes.HasPrefix(body, []byte("\xfe\xff")):
		return "utf-16be"
	case bytes.HasPrefix(body, []byte("\xff\xfe")):
		return "utf-16le"
	}
	z := html.NewTokenizer(bytes.NewReader(body[:min(len(body), 1024)]))
	for {
		switch z.Next() {
		case html.ErrorToken:
			return ""
		case html.StartTagToken, html.SelfClosingTagToken:
			name, more := z.TagName()
			if string(name) != "meta" {
				continue
			}
			var label, content string
			pragma := false
			for more {
				var k, v []byte
				k, v, more = z.TagAttr()
				switch string(k) {
				case "charset":
					label = string(v)
				case "content":
					content = named(charset, string(v))
				case "http-equiv":
					pragma = strings.EqualFold(string(v), "content-type")
				}
			}
			if label == "" && pragma {
				label = content
			}
			e, err := htmlindex.Get(label)
			if err != nil {
				continue
			}
			switch name, _ := htmlindex.Name(e); {
			case strings.HasPrefix(name, "utf-16"):
				return "utf-8"
			case name == "x-user-defined":
				return "windows-1252"
			default:
				return name
			}
		}
	}
}

// Decode is new TextDecoder(label).decode(body), the WHATWG Encoding
// Standard's decoder with replacement characters; "" is UTF-8. A label
// TextDecoder refuses (unknown, or one of the "replacement" labels) reads as
// body.toString('utf8'), which keeps a byte order mark.
func Decode(body []byte, label string) string {
	if label == "" {
		label = "utf-8"
	}
	e, err := htmlindex.Get(label)
	if err != nil || e == encoding.Replacement {
		return utf8String(body)
	}
	// TextDecoder drops a byte order mark of its own encoding, and only that.
	name, _ := htmlindex.Name(e)
	switch name {
	case "utf-8":
		return utf8String(bytes.TrimPrefix(body, []byte("\xef\xbb\xbf")))
	case "utf-16le":
		body = bytes.TrimPrefix(body, []byte("\xff\xfe"))
	case "utf-16be":
		body = bytes.TrimPrefix(body, []byte("\xfe\xff"))
	}
	if name == "iso-8859-8-i" { // the same table, a logical-order label
		e = charmap.ISO8859_8
	}
	if c, ok := e.(*charmap.Charmap); ok {
		// The WHATWG indexes give C1 bytes no table entry of their own: they read as U+0080 to U+009F,
		// which x/text leaves out of some tables (windows-1252 0x81, iso-8859-2 0x96).
		out := make([]rune, len(body))
		for i, b := range body {
			if out[i] = c.DecodeByte(b); out[i] == utf8.RuneError && b >= 0x80 && b <= 0x9f {
				out[i] = rune(b)
			}
		}
		return string(out)
	}
	// ponytail: x/text's WHATWG decoders read some invalid or user-defined multi-byte sequences differently
	// from ICU's (PUA, C1 controls, U+FFFD); real text reads the same.
	out, err := e.NewDecoder().Bytes(body)
	if err != nil {
		return utf8String(body)
	}
	return string(out)
}

// utf8String replaces each maximal ill-formed subsequence with U+FFFD, as V8
// and TextDecoder do (Go's own conversion replaces byte by byte).
func utf8String(b []byte) string {
	if utf8.Valid(b) {
		return string(b)
	}
	out, _ := unicode.UTF8.NewDecoder().Bytes(b)
	return string(out)
}
