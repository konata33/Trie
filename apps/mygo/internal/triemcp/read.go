package triemcp

import (
	"context"
	"encoding/base64"
	"fmt"
	"io/fs"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"trie/internal/packstore"
)

// The limits of one trie_read call. Codex takes a reply of more than 1 MiB, as JSON with its images in base64, as
// cut-off text without its images: a call's JSON, as wireLen counts it, stays under maxWire, its pictures under
// maxPictures of it, and the text has the room they leave. Claude Code takes a reply of up to 25,000 tokens by default,
// counting each image as 1,600, so a call stays under maxTokens by that count.
const (
	maxTargets  = 4
	maxImages   = 8
	maxWire     = 1000 << 10
	maxPictures = 860 << 10
	maxChars    = 32000
	maxLongEdge = 1568
	maxSVG      = 20 << 10
	maxTokens   = 22000
	imageTokens = 1600
	// maxIndex is the most an item's index takes, as JSON; maxAsked how many pictures a call may ask for; maxListed how
	// many items a name that names several lists: so that what a reply says of them keeps within maxWire too.
	maxIndex  = 24 << 10 // and its share of the words left
	maxAsked  = 64
	maxListed = 20
	// shortText is the characters a text keeps from those before it, so that a short one after a long one comes whole.
	shortText = 200
	// maxName is how much of an item's or a picture's name the lines of a reply quote, maxAddress how much of an item's
	// address; the index gives them whole.
	maxName    = 120
	maxAddress = 500
)

type readIn struct {
	Targets  []string `json:"targets" jsonschema:"1 to 4: \"latest\" (the favourite marked last), \"current\" (the page open in Trie), an id from trie_find (fav-…, page-…, dir-…), or a favourite's or direction's name or part of one"`
	Pictures []string `json:"pictures,omitempty" jsonschema:"leave out for the default (a work's pictures in order, an article's text); [] for the facts and text only; else these pictures, by the ids its reply lists: a picture (\"p03\", its first screen when it is cut into screens), a screen or screens (\"p03:2\", \"p03:2-5\"), a film's sheet of stills (\"f01\") or one still (\"f01:3\"); with several targets, \"<id>/p03\" picks from one"`
	TextFrom *int     `json:"text_from,omitempty" jsonschema:"where to start the text, in characters; the text comes from its start by default and with pictures [], and with chosen pictures only when this is given"`
}

// call is one trie_read call: what it returns and what it has left to send. bytes are its pictures' and wire all of
// its JSON, as wireLen counts them.
type call struct {
	content                            []mcp.Content
	images, bytes, chars, tokens, wire int
	// planned is how many images the call means to send; each takes an even share of the bytes left.
	planned int
	// heldWire and heldToks are the room kept for the lines the call must still say (keep); heldChars the characters
	// kept for the texts still to come (shortText).
	heldWire, heldToks, heldChars int
}

// share is the bytes the next image's file may take: an even share of what the call has left for pictures among the
// images still to come, before base64 makes it a third larger.
func (c *call) share() int { return (maxPictures - c.bytes) / max(1, c.planned-c.images) * 3 / 4 }

// say adds a line of text, cut to the room the call has left for words (left): whatever it says, a reply keeps whole
// within what the agents' clients take.
func (c *call) say(format string, args ...any) {
	wire, toks := c.left()
	t := fit(fmt.Sprintf(format, args...), wire-32, toks)
	if t == "" {
		return
	}
	c.content = append(c.content, &mcp.TextContent{Text: t})
	c.tokens += tokens(t)
	c.wire += wireLen(t) + 32 // and its {"type":"text","text":…}
}

// left is the JSON bytes and the tokens what the call still says may take: what it has left, less the room kept for
// the pictures it means to send and has not yet, and for the lines it must still say.
func (c *call) left() (wire, toks int) {
	wire, toks = maxWire-c.wire-c.heldWire, maxTokens-c.tokens-c.heldToks
	if n := c.planned - c.images; n > 0 {
		wire -= maxPictures - c.bytes + 64*n
		toks -= imageTokens * n
	}
	return wire, toks
}

// keep holds room, wire bytes as JSON and toks tokens, out of what left gives until the func it returns lets it go, as
// the line it is kept for is said: what a reply must say keeps its room from all that is said before it.
func (c *call) keep(wire, toks int) (free func()) {
	c.heldWire, c.heldToks = c.heldWire+wire, c.heldToks+toks
	return func() {
		c.heldWire, c.heldToks = c.heldWire-wire, c.heldToks-toks
		wire, toks = 0, 0 // once
	}
}

// roomOf is the JSON bytes and the tokens say takes for the costliest of lines; nothing for none.
func roomOf(lines ...string) (wire, toks int) {
	for _, l := range lines {
		if l != "" {
			wire, toks = max(wire, wireLen(l)+32), max(toks, tokens(l))
		}
	}
	return wire, toks
}

// roomAll is the JSON bytes and the tokens say takes for all of lines, each said on its own.
func roomAll(lines ...string) (wire, toks int) {
	for _, l := range lines {
		w, k := roomOf(l)
		wire, toks = wire+w, toks+k
	}
	return wire, toks
}

// fit is s when it takes at most wire bytes as JSON and toks tokens; else as much of it as does, to the end of a line
// within them where one is, and a line saying how much more there was; "" when not even that fits.
func fit(s string, wire, toks int) string {
	if wireLen(s) <= wire && tokens(s) <= toks {
		return s
	}
	wire, quarter := wire-160, (toks-60)*4 // the line saying so
	n, q, line, end := 0, 0, 0, 0
	for i, r := range s {
		if n, q = n+runeWire(r), q+quarters(r); n > wire || q > quarter {
			break
		}
		if end = i + utf8.RuneLen(r); r == '\n' {
			line = end
		}
	}
	if line > 0 {
		end = line
	}
	if end == 0 {
		return ""
	}
	return s[:end] + fmt.Sprintf("\n…%d characters more did not fit in this reply.", utf8.RuneCountInString(s[end:]))
}

// short is s, given by an agent, as a reply quotes it: its first n characters.
func short(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

func (c *call) image(s sent) {
	c.content = append(c.content, &mcp.ImageContent{Data: s.data, MIMEType: s.mime})
	n := base64.StdEncoding.EncodedLen(len(s.data))
	c.images++
	c.bytes += n
	c.wire += n + 64 // and its {"type":"image",…}
	c.tokens += imageTokens
}

// wireLen is about as many bytes as s takes as a JSON string, or a few more.
func wireLen(s string) int {
	n := 0
	for _, r := range s {
		n += runeWire(r)
	}
	return n
}

// runeWire is how many bytes r takes in a JSON string at most: 6 for one written as a six-character escape (<, >, &
// and controls, as an encoder that escapes HTML writes them), 2 for \n, \" and the like, else its UTF-8.
func runeWire(r rune) int {
	switch {
	case r == '\n' || r == '\r' || r == '\t' || r == '"' || r == '\\':
		return 2
	case r < 0x20 || r == '<' || r == '>' || r == '&' || r == 0x2028 || r == 0x2029 || r == utf8.RuneError:
		return 6
	}
	return utf8.RuneLen(r)
}

// tokens is about as many tokens as a client counts for s, or a few more: four ASCII characters to one, any other
// character one.
func tokens(s string) int { return (quartersOf(s) + 3) / 4 }

// quartersOf is s in quarters of a token (quarters).
func quartersOf(s string) int {
	n := 0
	for _, r := range s {
		n += quarters(r)
	}
	return n
}

func quarters(r rune) int {
	if r < utf8.RuneSelf {
		return 1
	}
	return 4
}

// target is one of a call's targets: the item it names and how, the picture open in Trie, what is said of it when it
// comes to no pack, its pack once ready, what it asks for (nil for its default, [] for no pictures), the pictures that
// come to, which of them the call has room for and the room kept for each one's label; and the lines it must say,
// their room kept: what is said of it when it comes to no pack, the line saying what it resolved to and the head of
// chosen pictures, why it cannot send what it cannot, and the lines it ends with at the least: the pictures it has not
// sent (or, of the page open, where the rest is), where its text is, and whose its text and pictures are.
type target struct {
	item                            *Item
	p                               *pack
	open, mode                      string
	notes                           []string
	asked                           []string
	wants                           []want
	room                            []bool
	labels                          []func()
	next                            int
	cannot                          []string // what it says of each want it cannot send at all (pack.cannot), "" for the others
	tell                            int      // the wants before which it says that one by one; of the rest, in one line (others)
	said, header                    string   // the line on what it resolved to ("" for an id or a name), and chosen pictures' head
	where, licence, rest            string
	freeWhere, freeLicence, freeEnd func()
	freeCannot, freeNotes, freeHead func()
	short                           int // the characters kept for its text
}

// slot is a picture a call means to send: the want i of target t.
type slot struct {
	t *target
	i int
}

func (s *Server) read(ctx context.Context, in readIn) *mcp.CallToolResult {
	if len(in.Targets) == 0 || len(in.Targets) > maxTargets {
		return failure("Give 1 to %d targets.", maxTargets)
	}
	if in.TextFrom != nil && *in.TextFrom < 0 {
		return failure("text_from must not be negative.")
	}
	items, err := s.lib.Items(ctx)
	if err != nil {
		return failure("%v", err)
	}
	// Nothing is said until the room of the lines that must be said is kept, and of the pictures in the room they leave:
	// what the call and its targets come to waits till then. Targets and selectors are matched as given, and quoted
	// short.
	var lead []string
	if len(in.Pictures) > maxAsked {
		lead = append(lead, fmt.Sprintf("Only the first %d of the %d pictures asked for are looked at; ask for the rest "+
			"in another call.", maxAsked, len(in.Pictures)))
		in.Pictures = in.Pictures[:maxAsked]
	}
	// Pictures asked for by their ids come with each item's one-line head instead of its index, and without its text
	// unless text_from asks for it; an item none of them names comes with that head alone.
	byID := len(in.Pictures) > 0
	ts := make([]*target, len(in.Targets))
	var ids []string
	for i, name := range in.Targets {
		name = strings.TrimSpace(name)
		t := &target{mode: strings.ToLower(name)}
		ts[i] = t
		it, why := resolve(name, items)
		if why != "" {
			t.notes = append(t.notes, why)
			continue
		}
		t.item = &it
		if !slices.Contains(ids, it.ID) {
			ids = append(ids, it.ID)
		}
	}
	// Every item is prepared at once, those already ready kept; the call waits for them within its time.
	var outcomes []Outcome
	if len(ids) > 0 {
		outcomes = s.lib.Prepare(ctx, ids)
	}
	var packs []*pack
	failed, preparing := 0, 0
	for _, t := range ts {
		if t.item == nil {
			continue
		}
		var o Outcome
		if i := slices.Index(ids, t.item.ID); i < len(outcomes) {
			o = outcomes[i]
		}
		name := short(t.item.Name, maxName)
		switch {
		case o.Ready != nil:
			t.p = newPack(*t.item, o.Ready)
			if t.mode == "current" {
				t.open = t.p.screenAt(t.p.shown(t.item.Shown), t.item.At)
			}
			packs = append(packs, t.p)
		case o.Err != nil:
			failed++
			t.notes = append(t.notes, fmt.Sprintf("%s (%s): %v. Nothing is read in its place.", name, t.item.Key(), o.Err))
		default:
			preparing++
			t.notes = append(t.notes, fmt.Sprintf("%s (%s): Trie is still preparing it. Ask for it again in a moment; "+
				"Trie keeps it once it is ready.", name, t.item.Key()))
		}
	}
	c := &call{}
	first := true
	for _, t := range ts {
		if t.p == nil {
			continue
		}
		t.asked = selectors(in.Pictures, t.p, packs, first)
		first = false
		if in.Pictures != nil && t.asked == nil {
			t.asked = []string{}
		}
		names := t.asked
		if names == nil {
			names = t.p.defaults(t.open)
		}
		t.wants = t.p.pictures(names)
		t.room, t.labels = make([]bool, len(t.wants)), make([]func(), len(t.wants))
	}
	// What each target must say keeps its room from the start, whatever its pictures, so that nothing said before it, of
	// this item or another, takes it: what is said of it when it comes to no pack, the line on what it resolved to and
	// the head of chosen pictures, the line on the pictures it has not sent (at its longest, none sent yet), where its
	// text is, should the reply hold none of it, or a short text whole, and whose its text and pictures are.
	freeLead := c.keep(roomAll(lead...))
	for _, t := range ts {
		t.freeNotes = c.keep(roomAll(t.notes...))
		p := t.p
		if p == nil {
			continue
		}
		t.said = t.resolved()
		if byID {
			t.header = p.header()
		}
		t.freeHead = c.keep(roomAll(t.said, t.header))
		if t.mode == "current" && t.open != "" {
			t.rest = fmt.Sprintf("The rest of %s comes with targets [%q], in order.", p.name, p.key)
		}
		t.cannot = make([]string, len(t.wants))
		for i, w := range t.wants {
			t.cannot[i] = p.cannot(w)
		}
		c.keepEnd(t)
		var w, k int
		switch m := p.m; {
		case m.Text == nil:
		case in.TextFrom != nil || !byID:
			from := 0
			if in.TextFrom != nil {
				from = *in.TextFrom
			}
			t.where = p.unsent(m.Text.Chars, from)
			// Or a short text: its head at its longest, and shortText characters at their widest.
			hw, hk := roomOf(p.textHead(from, m.Text.Chars-1, m.Text.Chars))
			w, k = roomOf(t.where)
			w, k, t.short = max(w, hw+6*shortText), max(k, hk+shortText), shortText
			c.heldChars += t.short
		default:
			// Chosen pictures come without the text, which an earlier read gave: a long article is not sent again each
			// time.
			t.where = fmt.Sprintf("%s: its text (%d characters) comes with targets [%q] and pictures [].", p.name,
				m.Text.Chars, p.key)
			w, k = roomOf(t.where)
		}
		t.licence = owned(p.m)
		t.freeWhere, t.freeLicence = c.keep(w, k), c.keep(roomOf(t.licence))
	}
	// Then why each cannot send pictures it asked for, before any picture (tell).
	c.tell(ts)
	// The call's images go to its targets in turn, one picture each, in the order each wants them, each keeping the room
	// of its label at its longest; the line on those not sent keeps the room of those left.
	var plan []slot
	for c.planned < maxImages {
		gave := false
		for _, t := range ts {
			for t.next < len(t.wants) && (t.wants[t.next].err != "" || viewable(t.wants[t.next].file) != "raster") {
				t.next++
			}
			if t.next < len(t.wants) && c.planned < maxImages {
				t.room[t.next] = true
				t.labels[t.next] = c.keep(t.p.labelRoom(t.wants[t.next]))
				plan = append(plan, slot{t, t.next})
				t.next++
				c.planned++
				gave = true
			}
		}
		if !gave {
			break
		}
	}
	for _, t := range ts {
		if t.p != nil {
			c.keepEnd(t)
		}
	}
	// What must be said comes first: while it and the pictures planned overrun the reply, the picture planned last gives
	// way, the items' turns kept, and is named among those not sent.
	for len(plan) > 0 {
		if wire, toks := c.left(); wire >= 0 && toks >= 0 {
			break
		}
		last := plan[len(plan)-1]
		plan = plan[:len(plan)-1]
		last.t.room[last.i] = false
		last.t.labels[last.i]()
		c.planned--
		c.keepEnd(last.t)
	}
	parts := make([][]mcp.Content, len(ts)+1)
	freeLead()
	for _, l := range lead {
		c.say("%s", l)
	}
	parts[0] = c.content
	// What is said of the targets that came to no pack; then the items, each after them.
	for i, t := range ts {
		c.content = nil
		t.freeNotes()
		for _, n := range t.notes {
			c.say("%s", n)
		}
		parts[i+1] = c.content
	}
	// The items' heads and indexes, each index in an even share of the words left among the items still to come; then
	// their pictures, so that no item's pictures take the room of the next item's index.
	togo := len(packs)
	for i, t := range ts {
		if t.p != nil {
			c.content = parts[i+1]
			c.head(t, togo)
			togo--
			parts[i+1] = c.content
		}
	}
	for i, t := range ts {
		if t.p != nil {
			c.content = parts[i+1]
			c.give(t)
			parts[i+1] = c.content
		}
	}
	// The texts come in the room the rest leaves, each after its item's pictures.
	for i, t := range ts {
		if t.p == nil {
			continue
		}
		c.content = parts[i+1]
		t.freeWhere()
		c.heldChars -= t.short
		switch {
		case in.TextFrom != nil:
			c.text(t.p, *in.TextFrom)
		case !byID:
			c.text(t.p, 0)
		default:
			c.say("%s", t.where)
		}
		t.freeLicence()
		c.say("%s", t.licence)
		parts[i+1] = c.content
	}
	// A call none of whose items could be read, one at least for good and none still being prepared, failed.
	return &mcp.CallToolResult{Content: slices.Concat(parts...), IsError: len(packs) == 0 && preparing == 0 && failed > 0}
}

// tell keeps the room of the lines saying why the targets cannot send pictures they asked for, after what they must say
// and before any picture: each target's in an even share of the room left among those still to come, so that one
// target's many reasons take no other's. A target's reasons past its share are said in one line (others).
func (c *call) tell(ts []*target) {
	var told []*target
	for _, t := range ts {
		if t.p != nil {
			t.tell, t.freeCannot = len(t.cannot), func() {}
			if slices.ContainsFunc(t.cannot, func(why string) bool { return why != "" }) {
				told = append(told, t)
			}
		}
	}
	for i, t := range told {
		wire, toks := c.left()
		wire, toks = wire/(len(told)-i), toks/(len(told)-i)
		w, k := roomAll(t.cannot...)
		if w > wire || k > toks {
			// As many as fit, in order, beside the line on the others at its longest, all of them in it.
			w, k = roomOf(t.p.others(t.unsendable(0)))
			for t.tell = 0; t.tell < len(t.cannot); t.tell++ {
				lw, lk := roomOf(t.cannot[t.tell])
				if w+lw > wire || k+lk > toks {
					break
				}
				w, k = w+lw, k+lk
			}
		}
		t.freeCannot = c.keep(w, k)
	}
}

// unsendable are the selectors of the target's wants from i on that it cannot send at all.
func (t *target) unsendable(i int) []string {
	var out []string
	for j := i; j < len(t.wants); j++ {
		if t.cannot[j] != "" {
			out = append(out, t.wants[j].ask)
		}
	}
	return out
}

// keepEnd keeps, anew, the room of the line t's pictures end with at its longest: every picture that may not come
// named, none joined in a run (notSent); or, should none come, all of them (unseen); or, of the page open, where the
// rest is.
func (c *call) keepEnd(t *target) {
	if t.freeEnd != nil {
		t.freeEnd()
	}
	var unsure []string
	for i, w := range t.wants {
		if v := viewable(w.file); t.cannot[i] == "" && (v == "svg" || v == "raster" && !t.room[i]) {
			unsure = append(unsure, w.ask)
		}
	}
	t.freeEnd = c.keep(roomOf(t.p.notSent(unsure), t.p.unseen(), t.rest))
}

// resolved is the line on what the target resolved to, for "latest" and "current": the favourite marked last and when,
// or the page open and the picture the reader looks at; "" for an id or a name.
func (t *target) resolved() string {
	p := t.p
	switch t.mode {
	case "latest":
		head := fmt.Sprintf("The favourite marked last in Trie: %s (%s)", p.name, p.key)
		if at := p.item.Favorited; !at.IsZero() {
			head += ", marked " + at.Local().Format("2006-01-02 15:04")
		}
		return head + "."
	case "current":
		head := fmt.Sprintf("Open in Trie now: %s (%s)", p.name, p.key)
		if ws := p.pictures([]string{t.open}); t.open != "" && len(ws) > 0 && ws[0].err == "" {
			head += ", picture " + ws[0].ask
			if ws[0].name != "" {
				head += fmt.Sprintf(" %q", short(ws[0].name, maxName))
			}
			if ws[0].screens > 1 {
				head += fmt.Sprintf(" (screen %d of %d)", ws[0].screen, ws[0].screens)
			}
		}
		return head + "."
	}
	return ""
}

// selectors are the asked pictures that are the pack's in a call of packs: a selector qualified with another item's id
// is not, nor one the pack lacks that another has; one no item has is the first pack's, to be reported once.
func selectors(asked []string, p *pack, packs []*pack, first bool) []string {
	var out []string
	for _, a := range asked {
		a = strings.TrimSpace(a)
		if id, sel, ok := strings.Cut(a, "/"); ok {
			switch {
			case p.is(id):
				out = append(out, sel)
			case first && !slices.ContainsFunc(packs, func(q *pack) bool { return q.is(id) }):
				out = append(out, a)
			}
			continue
		}
		mine := p.has(a)
		if mine || first && !slices.ContainsFunc(packs, func(q *pack) bool { return q.has(a) }) {
			out = append(out, a)
		}
	}
	if len(asked) > 0 && out == nil {
		return []string{}
	}
	return out
}

// has tells whether the pack has what selector a names.
func (p *pack) has(a string) bool {
	ws := p.pictures([]string{a})
	return len(ws) > 0 && ws[0].err == ""
}

// shown is the id of the picture whose source has key: the one the reader looks at, when the pack holds it; "" for
// none, and then the item comes as it does by default.
func (p *pack) shown(key string) string {
	if key == "" {
		return ""
	}
	for _, pic := range p.m.Pictures {
		if pic.Key == key {
			return pic.ID
		}
	}
	return ""
}

// screenAt is the selector of the screen of picture open that stands at share at of its height, for a picture cut into
// screens (p02:3); open itself for any other. The screens are cut from the page's top, each as many of its rows as the
// pack's writer stepped (explore pageScreens), the last taking what is left over.
func (p *pack) screenAt(open string, at float64) string {
	i := slices.IndexFunc(p.m.Pictures, func(pic packstore.Picture) bool { return pic.ID == open })
	if i < 0 || len(p.m.Pictures[i].Files) < 2 {
		return open
	}
	pic, at := p.m.Pictures[i], min(1, max(0, at))
	n := len(pic.Files)
	k := int(at*float64(n)) + 1 // without the page's size, by even shares
	if pic.W > 0 && pic.H > 0 && pic.OW > 0 && pic.OH > 0 {
		step := int(float64(pic.H) / (float64(pic.W) / float64(pic.OW))) // a screen's rows on the page, as written
		k = int(at*float64(pic.OH))/max(1, step) + 1
	}
	return fmt.Sprintf("%s:%d", open, min(n, k))
}

// resolve is the item target t names, or why there is none, to be said. Only the items the app gives can be named: the
// reader's favourites, the page open in Trie and those read this session.
func resolve(t string, items []Item) (Item, string) {
	quote := short(t, 200) // a name is a few words: a long one is quoted short
	var favs []Item
	for _, it := range items {
		if it.Favorite {
			favs = append(favs, it)
		}
	}
	switch strings.ToLower(t) {
	case "latest":
		if len(favs) == 0 {
			return Item{}, "latest: there are no favourites in Trie yet."
		}
		return favs[0], ""
	case "current":
		for _, it := range items {
			if it.Open {
				return it, ""
			}
		}
		return Item{}, "current: nothing is open in Trie."
	}
	// An id a reply gave, which reads its item whether or not it is a favourite now; the library's own id or the page's
	// address; else an exact name, else a part of one; when names name several, the reader picks.
	if h, ok := keyHash(t); ok {
		for _, it := range items {
			if hash(it.ID) == h {
				return it, ""
			}
		}
		return Item{}, fmt.Sprintf("%s: no favourite, nor the page open in Trie, has that id. Only the reader's favourites "+
			"and the page open in Trie can be read; trie_find lists them.", quote)
	}
	for _, it := range items {
		if t == it.ID || t == it.Page {
			return it, ""
		}
	}
	// The name as written, letter for letter (same); else as fold has it, case and Latin accents aside; else a part of
	// one.
	q := fold(t)
	var exact, folded, like []Item
	for _, it := range items {
		switch n := fold(it.Name); {
		case same(it.Name, t):
			exact = append(exact, it)
		case n == q:
			folded = append(folded, it)
		case q != "" && strings.Contains(n, q):
			like = append(like, it)
		}
	}
	switch {
	case len(exact) > 0:
		like = exact
	case len(folded) > 0:
		like = folded
	}
	switch {
	case len(like) == 1:
		return like[0], ""
	case len(like) == 0:
		return Item{}, fmt.Sprintf("%q: no favourite has that name.%s", quote, list(" The newest:", favs[:min(5, len(favs))]))
	}
	more := ""
	if len(like) > maxListed {
		more = fmt.Sprintf("\n…and %d more; give more of the name, or an id from trie_find.", len(like)-maxListed)
	}
	return Item{}, fmt.Sprintf("%q: several match; pick one by its id.%s%s", quote, list("", like[:min(len(like), maxListed)]),
		more)
}

// list is the items a reply names for the reader to pick from, after title, their names quoted short.
func list(title string, its []Item) string {
	var b strings.Builder
	if title != "" && len(its) > 0 {
		b.WriteString(title)
	}
	for _, it := range its {
		fmt.Fprintf(&b, "\n- %s · %s", it.Key(), short(it.Name, maxName))
		if !it.Favorited.IsZero() {
			fmt.Fprintf(&b, " · marked %s", it.Favorited.Local().Format("2006-01-02"))
		}
	}
	return b.String()
}

// head adds what the target resolved to, then the pack's index, or the head of chosen pictures, in the room kept for
// them: the index in an even share of the words left among the togo items still to come, at most maxIndex as JSON and
// a quarter of that in tokens, its heading counted in.
func (c *call) head(t *target, togo int) {
	t.freeHead()
	c.say("%s", t.said)
	if t.header != "" {
		c.say("%s", t.header)
		return
	}
	wire, toks := c.left()
	c.say("%s", t.p.index(min(maxIndex, wire/togo)-32, min(maxIndex/4, toks/togo)))
}

// give adds the pictures of the target the call has room for, then names those it wanted and had no room for, with how
// to ask for them, in the room kept for that line from the start. A picture that cannot be read leaves its place to the
// item's next picture.
func (c *call) give(t *target) {
	p := t.p
	// What it cannot send at all it says first, in the room kept for it: one by one as far as tell made room, the rest in
	// one line.
	t.freeCannot()
	for _, why := range t.cannot[:t.tell] {
		if why != "" {
			c.say("%s", why)
		}
	}
	if rest := t.unsendable(t.tell); len(rest) > 0 {
		c.say("%s", p.others(rest))
	}
	var sent, later []string
	spare := 0 // the places of pictures that could not be read, for the next of the item's that the call had no room for
	for i, w := range t.wants {
		switch {
		case t.cannot[i] != "":
		case viewable(w.file) == "svg":
			// Whole or not at all: its source out of the pictures' room, as far as they leave it.
			data, _ := fs.ReadFile(p.fsys, w.file) // read, and within maxSVG (cannot)
			src := fmt.Sprintf("%s · SVG, as its source (%s):\n\n```svg\n%s\n```", p.label(w), w.file,
				strings.TrimSpace(string(data)))
			c.bytes += wireLen(string(data))
			if wire, toks := c.left(); c.bytes > maxPictures || wireLen(src) > wire-32 || tokens(src) > toks {
				c.bytes -= wireLen(string(data))
				later = append(later, w.ask)
				continue
			}
			c.say("%s", src)
			sent = append(sent, w.ask)
		case !t.room[i] && (spare == 0 || !c.fits(p.labelRoom(w))):
			later = append(later, w.ask)
		default:
			if t.room[i] {
				t.labels[i]() // its label's room, for it or for why it cannot be read
			} else {
				spare-- // a place one before it left, its label in the room the call has left
			}
			img, err := p.picture(w.file, c.share())
			if err != nil {
				c.say("%s", p.unread(w, short(err.Error(), 80)))
				spare++
				continue
			}
			c.say("%s%s", p.label(w), sizes(w, img))
			c.image(img)
			sent = append(sent, w.ask)
		}
	}
	c.planned -= spare // places no picture of the item took
	t.freeEnd()
	switch {
	case len(later) > 0:
		c.say("%s", p.notSent(runs(later)))
	case len(sent) == 0:
		c.say("%s", p.unseen())
	default:
		c.say("%s", t.rest)
	}
}

// fits tells whether wire bytes as JSON and toks tokens fit in what the call has left.
func (c *call) fits(wire, toks int) bool {
	w, k := c.left()
	return w >= wire && k >= toks
}

// labelRoom is the room the label of picture w of the pack takes at its longest, or the line saying it cannot be read:
// what a call keeps for each picture it means to send.
func (p *pack) labelRoom(w want) (wire, toks int) {
	return roomOf(p.label(w)+sizes(w, sent{w: 999999, h: 999999, sw: 9999, sh: 9999, squeezed: true}),
		p.unread(w, strings.Repeat("…", 81)))
}

// cannot is what a reply says of want w of the pack when it cannot send it at all: a selector it has nothing for, an
// SVG it cannot read or too large to send as its source, a kind of picture that cannot be viewed here; "" for one it
// can send.
func (p *pack) cannot(w want) string {
	if w.err != "" {
		return fmt.Sprintf("%s · %s: %s", p.name, short(w.ask, 64), w.err)
	}
	switch viewable(w.file) {
	case "raster":
		return ""
	case "svg":
		data, err := []byte(nil), errNotNamed
		if p.files[w.file] {
			data, err = fs.ReadFile(p.fsys, w.file)
		}
		switch {
		case err != nil:
			return p.unread(w, err.Error())
		case len(data) > maxSVG:
			return fmt.Sprintf("%s: %s is an SVG of %d KB, too large to send as its source (at most %d KB).", p.label(w),
				w.file, len(data)>>10, maxSVG>>10)
		}
		return ""
	}
	return fmt.Sprintf("%s: %s is a kind of picture that cannot be viewed here.", p.label(w), w.file)
}

// others is the line saying that the pictures of the pack asked for by asks cannot be sent either, though this reply has
// no room to say why for each, and how to ask for them to hear it.
func (p *pack) others(asks []string) string {
	q := make([]string, len(asks))
	for i, a := range asks {
		q[i] = short(a, 64)
	}
	return fmt.Sprintf("%s: %d more of the pictures asked for cannot be sent; this reply has no room to say why for each. "+
		"Ask for them with targets [%q] and pictures %s, a few at a time, to hear why.", p.name, len(asks), p.key, quoted(q))
}

// unread is the line saying picture w of the pack cannot be read, and why.
func (p *pack) unread(w want, why string) string {
	return fmt.Sprintf("%s: %s cannot be read: %s", p.label(w), w.file, why)
}

// label is how a reply names picture w of the pack: its item, its selector and its name, the names quoted short.
func (p *pack) label(w want) string {
	l := p.name + " · " + w.ask
	if w.name != "" {
		l += " · " + short(w.name, maxName)
	}
	return l
}

// sizes is what a picture's label says of the file w was sent from, as img: its size, the size it was sent at, and
// which screen it is.
func sizes(w want, img sent) string {
	s := fmt.Sprintf(" · %d×%d", img.w, img.h)
	if img.sw != img.w {
		s += fmt.Sprintf(", sent at %d×%d", img.sw, img.sh)
	}
	if img.squeezed {
		s += " to fit the reply"
	}
	if w.screens > 1 {
		s += fmt.Sprintf(" (screen %d of %d)", w.screen, w.screens)
	}
	return s
}

// notSent is the line naming the pictures of the pack this reply has no room for, by the selectors later, and how to
// ask for them; "" for none.
func (p *pack) notSent(later []string) string {
	if len(later) == 0 {
		return ""
	}
	return fmt.Sprintf("%s: not sent, as one reply holds no more: %s. Ask for them with targets [%q] and pictures %s.",
		p.name, strings.Join(later, ", "), p.key, quoted(later))
}

// unseen is the line naming the pack's pictures when the reply holds none of them, so that nothing is taken for seen;
// "" for a pack of none.
func (p *pack) unseen() string {
	all := p.all()
	if len(all) == 0 {
		return ""
	}
	return fmt.Sprintf("No pictures of it in this reply: %s. Nothing in this reply shows what is in them beyond their "+
		"names; ask with targets [%q] and pictures %s to see them.", strings.Join(runs(all), ", "), p.key, quoted(runs(all)))
}

// unsent is the line saying the pack's text, n characters long, is not in this reply, and how to ask for it from
// character from.
func (p *pack) unsent(n, from int) string {
	return fmt.Sprintf("%s: its text (%d characters) is not sent, as this reply has no room left for it. Ask for it with "+
		"targets [%q] and text_from %d.", p.name, n, p.key, from)
}

// textHead is the head of the pack's text from character from to character to, of n: which characters these are, and
// where the rest is.
func (p *pack) textHead(from, to, n int) string {
	h := fmt.Sprintf("Text of %s, characters %d–%d of %d", p.name, from, to, n)
	if to < n {
		h += fmt.Sprintf("; continue with targets [%q] and text_from %d", p.key, to)
	}
	return h + ":\n\n"
}

// runs are selectors with the screens of one picture that follow each other joined: p02:1, p02:2, p02:3 → p02:1-3.
func runs(sels []string) []string {
	var out []string
	for i := 0; i < len(sels); {
		id, n, ok := screenOf(sels[i])
		j := i
		for ok && j+1 < len(sels) {
			id2, n2, ok2 := screenOf(sels[j+1])
			if !ok2 || id2 != id || n2 != n+j+1-i {
				break
			}
			j++
		}
		if j > i {
			out = append(out, fmt.Sprintf("%s:%d-%d", id, n, n+j-i))
		} else {
			out = append(out, sels[i])
		}
		i = j + 1
	}
	return out
}

// screenOf is the picture and screen a selector such as "p02:3" names; false for others.
func screenOf(sel string) (string, int, bool) {
	id, sfx, ok := strings.Cut(sel, ":")
	if !ok || !strings.HasPrefix(id, "p") {
		return "", 0, false
	}
	n, err := strconv.Atoi(sfx)
	return id, n, err == nil
}

// text adds the pack's text from character from, as much as the call has room for, with the longest head it may have:
// what the reply says it holds, it holds. When it has room for none, it says where the text is (unsent).
func (c *call) text(p *pack, from int) {
	if p.m.Text == nil || !p.files[p.m.Text.File] {
		return
	}
	data, err := fs.ReadFile(p.fsys, p.m.Text.File)
	if err != nil {
		c.say("%s: its text cannot be read: %v", p.name, err)
		return
	}
	text := []rune(string(data))
	n := len(text)
	if from >= n {
		c.say("%s: its text is %d characters long; nothing from character %d.", p.name, n, from)
		return
	}
	longest := p.textHead(from, n-1, n)
	wire, toks := c.left()
	room, budget, wire := maxChars-c.chars-c.heldChars, toks*4-quartersOf(longest), wire-32-wireLen(longest)
	to := from
	for to < n && to-from < room && budget >= quarters(text[to]) && wire >= runeWire(text[to]) {
		budget -= quarters(text[to])
		wire -= runeWire(text[to])
		to++
	}
	if to == from {
		c.say("%s", p.unsent(n, from))
		return
	}
	c.chars += to - from
	c.say("%s%s", p.textHead(from, to, n), string(text[from:to]))
}

func quoted(ss []string) string {
	q := make([]string, len(ss))
	for i, s := range ss {
		q[i] = strconv.Quote(s)
	}
	return "[" + strings.Join(q, ", ") + "]"
}

// want is a file to send, or why it cannot be: ask is its selector, one file's (p02:3, p03, f01, f01:2); pic the picture
// it is a screen of.
type want struct {
	ask, pic, name, file string
	screen, screens      int
	err                  string
}

// defaults are the pictures an item comes with when none are asked for: the one open in Trie; else a work's pictures
// in order, every screen of each, with a motion piece's films first and other works' films after; none for an article
// with text, whose text comes instead.
func (p *pack) defaults(open string) []string {
	if open != "" {
		return []string{open}
	}
	if p.m.Shape == packstore.ShapeArticle && p.m.Text != nil {
		return []string{}
	}
	var pics, films []string
	for _, pic := range p.m.Pictures {
		if len(pic.Files) < 2 {
			pics = append(pics, pic.ID)
			continue
		}
		for k := range pic.Files {
			pics = append(pics, fmt.Sprintf("%s:%d", pic.ID, k+1))
		}
	}
	for _, f := range p.m.Films {
		if f.Sheet != "" {
			films = append(films, f.ID)
		}
	}
	if p.m.Category == "motion" {
		return append(films, pics...)
	}
	return append(pics, films...)
}

// all are the selectors of every picture file of the pack that can be viewed, and of its films' sheets.
func (p *pack) all() []string {
	var out []string
	for _, pic := range p.m.Pictures {
		for k, f := range pic.Files {
			if viewable(f) == "" {
				continue
			}
			if len(pic.Files) < 2 {
				out = append(out, pic.ID)
			} else {
				out = append(out, fmt.Sprintf("%s:%d", pic.ID, k+1))
			}
		}
	}
	for _, f := range p.m.Films {
		if f.Sheet != "" {
			out = append(out, f.ID)
		}
	}
	return out
}

// pictures are the files the selectors name, as the index lists them.
func (p *pack) pictures(asked []string) []want {
	var out []want
	for _, a := range asked {
		a = strings.TrimSpace(a)
		if a == "" {
			continue
		}
		id, sfx, _ := strings.Cut(a, ":")
		if i := slices.IndexFunc(p.m.Pictures, func(pic packstore.Picture) bool { return strings.EqualFold(pic.ID, id) }); i >= 0 {
			out = append(out, p.screens(p.m.Pictures[i], a, sfx)...)
			continue
		}
		if i := slices.IndexFunc(p.m.Films, func(f packstore.Film) bool { return strings.EqualFold(f.ID, id) }); i >= 0 {
			out = append(out, film(p.m.Films[i], sfx))
			continue
		}
		out = append(out, want{ask: a, err: "no such picture in it"})
	}
	return out
}

// screens are a picture's screens a selector's suffix names: none (the first), n, or a run n-m.
func (p *pack) screens(pic packstore.Picture, ask, sfx string) []want {
	n := len(pic.Files)
	if sfx == "" {
		return []want{screen(pic, 1)}
	}
	bad := []want{{ask: ask, err: fmt.Sprintf("%s is one file: ask for it as %s", pic.ID, pic.ID)}}
	if n > 1 {
		bad[0].err = fmt.Sprintf("%s has %d screens: ask for them as %s:1 to %s:%d, or a run as %s:2-5", pic.ID, n,
			pic.ID, pic.ID, n, pic.ID)
	}
	lo, hi, run := strings.Cut(strings.ReplaceAll(sfx, "–", "-"), "-")
	a, err1 := strconv.Atoi(lo)
	b, err2 := a, error(nil)
	if run {
		b, err2 = strconv.Atoi(hi)
	}
	if err1 != nil || err2 != nil || a < 1 || b < a || b > n {
		return bad
	}
	var out []want
	for s := a; s <= b; s++ {
		out = append(out, screen(pic, s))
	}
	return out
}

// screen is screen n of a picture, its selector one file's: p03 for a picture of one file, p02:3 for a screen.
func screen(pic packstore.Picture, n int) want {
	if len(pic.Files) == 0 {
		return want{ask: pic.ID, err: "it has no file"}
	}
	ask := pic.ID
	if len(pic.Files) > 1 {
		ask = fmt.Sprintf("%s:%d", pic.ID, n)
	}
	return want{ask: ask, pic: pic.ID, name: pic.Name, file: pic.Files[n-1], screen: n, screens: len(pic.Files)}
}

// film is the file of a film a selector's suffix names: none (its sheet of stills) or n (a still).
func film(f packstore.Film, sfx string) want {
	name := f.Name
	if name == "" {
		name = "film"
	}
	valid := fmt.Sprintf("%s takes %s (its sheet of stills)", f.ID, f.ID)
	if len(f.Stills) > 0 {
		valid += fmt.Sprintf(" or %s:1 to %s:%d (a still)", f.ID, f.ID, len(f.Stills))
	}
	switch n, err := strconv.Atoi(sfx); {
	case sfx == "" && f.Sheet != "":
		return want{ask: f.ID, name: name + ", sheet of stills", file: f.Sheet}
	case sfx == "" && f.Note != "":
		return want{ask: f.ID, err: "this film has no stills: " + f.Note}
	case err == nil && n >= 1 && n <= len(f.Stills):
		s := f.Stills[n-1]
		return want{ask: fmt.Sprintf("%s:%d", f.ID, n), name: fmt.Sprintf("%s, still %d of %d at %.2f s", name, n,
			len(f.Stills), s.Time), file: s.File}
	}
	ask := f.ID
	if sfx != "" {
		ask += ":" + sfx
	}
	return want{ask: ask, err: valid}
}
