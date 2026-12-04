package triemcp

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"trie/internal/packstore"
)

// kinds are what a find may keep to: a door's category, or a shape.
var kinds = []string{"website", "brand", "motion", "type-in-use", packstore.ShapeWork, packstore.ShapeArticle, packstore.ShapeDirection}

type findIn struct {
	Query  string `json:"query,omitempty" jsonschema:"words to look for; each must appear in a favourite's name, source, site address or the text Trie keeps of it (a gallery's description, an article's text), as written there (mostly in English; accents need not be typed); leave out to list the newest"`
	Kind   string `json:"kind,omitempty" jsonschema:"keep to one kind: website, brand, motion or type-in-use (by the Explore door a favourite is in: gallery items, and articles about them), work (any gallery item), article (any article, a door's too) or direction (a direction the reader finalized in Trie)"`
	Limit  int    `json:"limit,omitempty" jsonschema:"how many to list, 10 by default, at most 50"`
	Offset int    `json:"offset,omitempty" jsonschema:"how many of the matches to skip, to list the next ones"`
}

// field is one of an item's texts a find looks for words in: its name, and its folded text.
type field struct {
	name, text string
}

// candidate is a favourite as a find weighs it: the item, its name, source and address, and the text Trie keeps of it,
// read the first time a word is looked for that those three lack.
type candidate struct {
	it     Item
	fields []field
	text   *field
	read   func() string
}

func (s *Server) weigh(it Item) *candidate {
	return &candidate{it: it, fields: []field{{"name", fold(it.Name)}, {"source", fold(it.From)},
		{"site address", fold(host(it.Page))}}, read: func() string { return s.lib.Text(it.ID) }}
}

// of tells whether the item is of kind k ("" for any): a shape (work, article), else its door's category.
func (it Item) of(k string) bool {
	switch k {
	case "":
		return true
	case packstore.ShapeWork, packstore.ShapeArticle, packstore.ShapeDirection:
		return it.Shape == k
	}
	return it.Category == k
}

// holds tells whether every word is in the favourite.
func (c *candidate) holds(words []string) bool {
	for _, w := range words {
		if _, ok := c.where(w); !ok {
			return false
		}
	}
	return true
}

// where is where word w stands in the favourite: "" in its name, source or address; else in its text, that text's name
// and the words around it. In each, a word made of letters must start a word ("linear" is not in "monolinear").
func (c *candidate) where(w string) (string, bool) {
	for _, f := range c.fields {
		if wordAt(f.text, w) >= 0 {
			return "", true
		}
	}
	if c.text == nil {
		c.text = &field{"its text", fold(c.read())}
	}
	if at := wordAt(c.text.text, w); at >= 0 {
		return c.text.name + ": " + snippet(c.text.text, at, len(w)), true
	}
	return "", false
}

func (s *Server) find(ctx context.Context, in findIn) *mcp.CallToolResult {
	k := strings.ToLower(strings.TrimSpace(in.Kind))
	if k != "" && !slices.Contains(kinds, k) {
		return failure("%q is not a kind; give one of %s, or none.", short(in.Kind, maxName), strings.Join(kinds, ", "))
	}
	limit := in.Limit
	if limit <= 0 {
		limit = 10
	}
	limit = min(limit, 50)
	offset := max(0, in.Offset)
	items, err := s.lib.Items(ctx)
	if err != nil {
		return failure("%v", err)
	}
	var favs []Item
	var open *Item
	for i, it := range items {
		if it.Favorite || it.Shape == packstore.ShapeDirection { // the favourites, and the directions finalized
			favs = append(favs, it)
		}
		if it.Open && open == nil {
			open = &items[i]
		}
	}
	words := strings.Fields(fold(in.Query)) // each word anywhere: "raw user data" finds "Raw User Data", "AI raw data" too
	var shown []*candidate
	matched := 0
	// ponytail: a favourite's text is read on each find for a word its name, source and address lack; keep an index
	// when libraries grow to thousands of favourites.
	for _, it := range favs {
		if !it.of(k) {
			continue
		}
		if ctx.Err() != nil {
			return failure("The find was given up.") // its agent stopped waiting
		}
		c := s.weigh(it)
		if !c.holds(words) {
			continue
		}
		if matched++; matched <= offset || len(shown) == limit {
			continue
		}
		shown = append(shown, c)
	}
	if ctx.Err() != nil {
		return failure("The find was given up.") // its agent stopped waiting while a text was read
	}
	var b strings.Builder
	var parts []string
	if q := strings.TrimSpace(in.Query); q != "" {
		parts = append(parts, strconv.Quote(short(q, 200)))
	}
	if k != "" {
		parts = append(parts, "kind "+k)
	}
	asked := strings.Join(parts, ", ")
	switch {
	case len(favs) == 0:
		b.WriteString("There are no favourites in Trie yet.\n")
	case matched == 0:
		fmt.Fprintf(&b, "No favourite in Trie matches %s. Words are looked for in their names, sources, site addresses "+
			"and the text Trie keeps of them (a gallery's description, an article's text), as written there; list them "+
			"without a query, or by kind, and choose.\n", asked)
	default:
		held := plural(len(favs), "favourite")
		if asked == "" {
			fmt.Fprintf(&b, "%s in Trie, newest first", held)
		} else {
			fmt.Fprintf(&b, "%d of the %s in Trie match %s, newest first", matched, held, asked)
		}
		if len(shown) == 0 {
			fmt.Fprintf(&b, "; none after the first %d", offset)
		} else {
			fmt.Fprintf(&b, "; these are %d–%d", offset+1, offset+len(shown))
		}
		if offset+len(shown) < matched {
			fmt.Fprintf(&b, "; list the next with offset %d", offset+len(shown))
		}
		b.WriteString(".\n\n")
	}
	for _, c := range shown {
		s.line(&b, c, words)
	}
	if open != nil {
		fmt.Fprintf(&b, "\nOpen in Trie now: %s (%s); read it with targets [\"current\"].\n", open.Name, open.Key())
	}
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: b.String()}}}
}

// line writes the favourite's line in a find's answer: what it is, the colours of its first picture, and where the
// first word found in its text stands.
func (s *Server) line(b *strings.Builder, c *candidate, words []string) {
	it := c.it
	fmt.Fprintf(b, "- %s · %s · %s", it.Key(), it.Name, kind(it.Shape, it.Category))
	if it.From != "" {
		fmt.Fprintf(b, " · from %s", it.From)
	}
	if !it.Favorited.IsZero() {
		fmt.Fprintf(b, " · marked %s", it.Favorited.Local().Format(time.DateOnly))
	}
	b.WriteString("\n")
	if cs := s.cover(it.ID); len(cs) > 0 {
		fmt.Fprintf(b, "  Colours Trie measured in its first picture: %s\n", shades(cs[:min(5, len(cs))]))
	}
	for _, w := range words {
		if snip, _ := c.where(w); snip != "" {
			fmt.Fprintf(b, "  Found in %s\n", snip)
			break
		}
	}
}

// wordAt is where w first stands in text as a word or the start of one ("workspace" in "workspaces", not "linear" in
// "monolinear"), for words of letters and digits; anywhere for others, such as Chinese; -1 when it does not.
func wordAt(text, w string) int {
	plain := !strings.ContainsFunc(w, func(r rune) bool { return r >= utf8.RuneSelf || !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	for from := 0; ; {
		i := strings.Index(text[from:], w)
		if i < 0 {
			return -1
		}
		i += from
		r, _ := utf8.DecodeLastRuneInString(text[:i])
		if !plain || i == 0 || !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			return i
		}
		from = i + len(w)
	}
}

// snippet is the text around a match, on one line: "…structure teams in linear…".
func snippet(text string, at, n int) string {
	r := []rune(text)
	start := len([]rune(text[:at]))
	end := start + len([]rune(text[at:at+n]))
	lo, hi := max(0, start-30), min(len(r), end+30)
	s := strings.Join(strings.Fields(string(r[lo:hi])), " ")
	if lo > 0 {
		s = "…" + s
	}
	if hi < len(r) {
		s += "…"
	}
	return s
}
