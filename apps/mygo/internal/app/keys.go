package app

import "github.com/egoist/mygo/ui"

// shortcuts are the window's keys: what
// the keyboard does shows at once.
func (a *App) shortcuts(c *ui.Context) {
	// ⌘Z presses the notice's 撤销 (outside text fields, which keep their own undo).
	if a.toast.undo != nil && c.Shortcut(ui.Cmd, ui.KeyZ) {
		a.toast.undo()
	}
	if c.Shortcut(ui.Cmd, ui.KeyF) {
		a.layers.sheet = false
		switch cur := a.current(); cur.kind {
		case "author", "favorites", "home":
			if a.page.kind == "reader" {
				a.back(c)
			}
			switch cur.kind {
			case "author":
				a.list(cur.id).search = true
			case "favorites":
				a.favs().search = true
			default:
				a.homeSt().search = true
			}
		case "explore":
			// Explore has no search of its own: ⌘F goes to 首页's.
			a.tab(c, "home")
			a.homeSt().search = true
		}
	}
	if a.layers.dialog != nil || a.layers.menu != "" {
		return
	}
	if c.Shortcut(ui.Cmd, ui.KeyComma) {
		a.toggleSheet(ui.Rect{})
		return
	}
	// ⌃⌘S folds the sidebar away or brings it back, as Mac apps' Hide Sidebar; held, once.
	if c.Shortcut(ui.Ctrl|ui.Cmd, ui.KeyS) {
		if !c.ShortcutRepeated() {
			a.foldSide()
		}
		return
	}
	for i, t := range tabs { // ⌘1 to ⌘4, in the sidebar's order
		if c.Shortcut(ui.Cmd, []ui.Key{ui.Key1, ui.Key2, ui.Key3, ui.Key4}[i]) {
			a.tab(c, t.kind)
		}
	}
	switch a.page.kind {
	case "reader":
		art := a.article(a.page.id)
		switch {
		case c.Shortcut(0, ui.KeyEscape):
			if rp := a.readers[a.page.id]; rp != nil && (rp.aa || rp.more) {
				rp.aa = false // the options fold back into Aa
				return
			}
			a.back(c)
		case art == nil:
		case c.Shortcut(0, ui.KeyS) && a.libArticle(art.ID) != nil:
			a.toggleFav(art)
		case c.Shortcut(0, ui.KeyO):
			a.openExternal(c, art.URL)
		case c.Shortcut(ui.Cmd|ui.Shift, ui.KeyC):
			if rp := a.readers[a.page.id]; rp != nil {
				a.copyLink(c, rp, art)
			}
		}
	case "author":
		a.listKeys(c, a.page.id)
	case "kind":
		// Esc shows all the galleries again before it leaves.
		if c.Shortcut(0, ui.KeyEscape) {
			if kw := a.wall(a.page.id); kw.only != "" {
				a.pickGallery(c, kw, "")
			} else {
				a.back(c)
			}
		}
	case "favorites":
		a.favKeys(c)
	case "home":
		a.homeKeys(c)
	case "directions":
		a.directionsKeys(c)
	case "direction":
		a.directionKeys(c, a.page.id)
	}
}

// listKeys moves the list cursor (J, K and the arrows), opens its article
// (Enter on it, through its button), keeps the entry whose favourite shows
// (S), and leaves (Esc).
func (a *App) listKeys(c *ui.Context, id string) {
	au := a.writer(id)
	if au == nil {
		return
	}
	l := a.list(id)
	items := a.shown(au, l.query)
	if c.Shortcut(0, ui.KeyEscape) {
		switch {
		case l.query != "":
			l.query = ""
		default:
			a.back(c)
		}
		return
	}
	if len(items) == 0 {
		return
	}
	at := 0
	for i, art := range items {
		if art.ID == l.cursor {
			at = i
		}
	}
	step := 0
	switch {
	case c.Shortcut(0, ui.KeyJ), c.Shortcut(0, ui.KeyDown):
		step = 1
	case c.Shortcut(0, ui.KeyK), c.Shortcut(0, ui.KeyUp):
		step = -1
	case c.Shortcut(0, ui.KeyS):
		// The favourite the entry shows (entry): the one the pointer came onto, else the one the keyboard is on;
		// with neither, or one the library does not keep yet, there is none.
		on := l.pointed
		if !containsArticle(items, on) {
			on = l.focused
		}
		for _, art := range items {
			if art.ID == on && a.libArticle(on) != nil {
				a.toggleFav(art)
			}
		}
		return
	case c.Shortcut(0, ui.KeyEnter):
		l.cursor, l.pointed = items[at].ID, "" // the cursor's article, or the first shown when none or one the search leaves out
		a.open(c, l.cursor, l.rows[l.cursor])
		return
	default:
		return
	}
	l.pointed = "" // the keys moved on from where the pointer is
	if l.cursor != "" {
		at = max(0, min(len(items)-1, at+step))
	}
	l.cursor = items[at].ID
	l.focus = l.cursor
}
