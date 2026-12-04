// Package library is Trie's library database. It opens the SQLite file
// earlier versions wrote, with the same tables, pragmas and checks, and keeps
// every field a row holds when it rewrites the row, including JSON keys it
// does not model.
package library

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"trie/internal/locales"
	"trie/internal/web"

	_ "modernc.org/sqlite" // pure Go; MyGo's plugin has no interactive transactions
)

// Store is an open library. Its methods may be called from any goroutine and
// run one at a time.
type Store struct {
	mu   sync.Mutex
	db   *sql.DB
	conn *sql.Conn // the one connection, so BEGIN and COMMIT reach the same session
	// works is whether each read kept is a gallery's work, as Works told it, until the read changes.
	works map[string]bool
}

var bg = context.Background()

// schema is the tables earlier versions wrote. clips holds the passages they
// kept: the table stays for libraries that already have clips, and nothing
// reads or adds one; a clip only follows its article when the article moves
// (mergeMoved), since it names the article.
const schema = `
        CREATE TABLE IF NOT EXISTS metadata (
          singleton INTEGER PRIMARY KEY CHECK(singleton = 1),
          schemaVersion INTEGER NOT NULL, revision INTEGER NOT NULL, asOf TEXT NOT NULL
        );
        CREATE TABLE IF NOT EXISTS sources (
          id TEXT PRIMARY KEY, data TEXT NOT NULL, displayName TEXT NOT NULL,
          subscribed INTEGER NOT NULL DEFAULT 1 CHECK(subscribed IN (0, 1))
        );
        CREATE TABLE IF NOT EXISTS articles (
          id TEXT PRIMARY KEY, sourceID TEXT NOT NULL REFERENCES sources(id), data TEXT NOT NULL,
          read INTEGER NOT NULL DEFAULT 0 CHECK(read IN (0, 1)),
          favorite INTEGER NOT NULL DEFAULT 0 CHECK(favorite IN (0, 1))
        );
        CREATE TABLE IF NOT EXISTS reviews (
          id TEXT PRIMARY KEY, sourceID TEXT NOT NULL REFERENCES sources(id), data TEXT NOT NULL
        );
        CREATE TABLE IF NOT EXISTS article_content (
          articleID TEXT PRIMARY KEY REFERENCES articles(id), data TEXT NOT NULL
        );
        CREATE TABLE IF NOT EXISTS source_feeds (
          sourceID TEXT PRIMARY KEY REFERENCES sources(id), feedURL TEXT NOT NULL,
          fetchedAt TEXT NOT NULL, error TEXT, entryCount INTEGER NOT NULL
        );
        CREATE TABLE IF NOT EXISTS article_sources (
          articleID TEXT NOT NULL REFERENCES articles(id), sourceID TEXT NOT NULL REFERENCES sources(id),
          PRIMARY KEY(articleID, sourceID)
        );
        CREATE TABLE IF NOT EXISTS article_feed_content (
          articleID TEXT PRIMARY KEY REFERENCES articles(id), data TEXT NOT NULL
        );
        CREATE TABLE IF NOT EXISTS article_reading_positions (
          articleID TEXT PRIMARY KEY REFERENCES articles(id), data TEXT NOT NULL
        );
        CREATE TABLE IF NOT EXISTS clips (
          id TEXT PRIMARY KEY, articleID TEXT NOT NULL REFERENCES articles(id), data TEXT NOT NULL
        );
        CREATE TABLE IF NOT EXISTS article_previews (
          articleID TEXT PRIMARY KEY REFERENCES articles(id), data TEXT NOT NULL
        );
      `

// Open opens the library at path (":memory:" for a private one), creating
// it if missing, and writes seed's records into it: sources and articles a
// subscription has not taken over, and every review item. The app seeds an
// empty snapshot with today's date.
func Open(path string, seed Snapshot) (*Store, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	conn, err := db.Conn(bg)
	if err != nil {
		db.Close()
		return nil, err
	}
	s := &Store{db: db, conn: conn}
	if err := s.open(path, seed); err != nil {
		s.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) open(path string, seed Snapshot) error {
	if err := s.exec("PRAGMA foreign_keys = ON; PRAGMA busy_timeout = 5000;"); err != nil {
		return err
	}
	if path != ":memory:" {
		if err := s.exec("PRAGMA journal_mode = WAL;"); err != nil {
			return err
		}
	}
	if err := s.exec(schema); err != nil {
		return err
	}
	// When an article was kept, so Favourites lists the latest keeps first; libraries from before it gain the column empty.
	if row, err := s.get("SELECT 1 FROM pragma_table_info('articles') WHERE name = 'favoritedAt'"); err != nil {
		return err
	} else if row == nil {
		if err := s.exec("ALTER TABLE articles ADD COLUMN favoritedAt TEXT"); err != nil {
			return err
		}
	}
	if err := s.tx(func() error { return s.seed(seed) }); err != nil {
		return err
	}
	return s.tx(s.refreshStale)
}

func (s *Store) seed(seed Snapshot) error {
	row, err := s.get("SELECT schemaVersion FROM metadata WHERE singleton = 1")
	if err != nil {
		return err
	}
	if row != nil {
		if v, ok := jsNumberValue(row[0]); !ok || v != 1 {
			return errors.New("Unsupported library schema")
		}
	}
	if err := s.exec(`INSERT INTO metadata VALUES (1, 1, 0, ?)
          ON CONFLICT(singleton) DO UPDATE SET asOf = excluded.asOf`, seed.AsOf); err != nil {
		return err
	}
	for _, item := range seed.Sources {
		data, err := s.rewrite("sources", "id", item.ID, item)
		if err == nil {
			err = s.exec(`INSERT INTO sources (id, data, displayName) VALUES (?, ?, ?)
          ON CONFLICT(id) DO UPDATE SET data = excluded.data
          WHERE NOT EXISTS(SELECT 1 FROM source_feeds WHERE sourceID = sources.id)`, item.ID, data, item.Title)
		}
		if err != nil {
			return err
		}
	}
	for _, item := range seed.Articles {
		data, err := s.rewrite("articles", "id", item.ID, item)
		if err == nil {
			err = s.exec(`INSERT INTO articles (id, sourceID, data) VALUES (?, ?, ?)
          ON CONFLICT(id) DO UPDATE SET sourceID = excluded.sourceID, data = excluded.data
          WHERE NOT EXISTS(SELECT 1 FROM article_sources r JOIN source_feeds f ON f.sourceID = r.sourceID WHERE r.articleID = articles.id)`, item.ID, item.SourceID, data)
		}
		if err != nil {
			return err
		}
	}
	for _, item := range seed.ReviewItems {
		data, err := s.rewrite("reviews", "id", item.ID, item)
		if err == nil {
			err = s.exec(`INSERT INTO reviews (id, sourceID, data) VALUES (?, ?, ?)
          ON CONFLICT(id) DO UPDATE SET sourceID = excluded.sourceID, data = excluded.data`, item.ID, item.SourceID, data)
		}
		if err != nil {
			return err
		}
	}
	return s.exec("INSERT OR IGNORE INTO article_sources(articleID, sourceID) SELECT id, sourceID FROM articles")
}

// refreshStale computes the previews a library lacks, or holds from older rules.
func (s *Store) refreshStale() error {
	rows, err := s.all(`SELECT a.id FROM articles a LEFT JOIN article_previews p ON p.articleID = a.id
          WHERE (p.articleID IS NULL OR json_extract(p.data, '$.version') IS NOT ?)
            AND (EXISTS(SELECT 1 FROM article_feed_content f WHERE f.articleID = a.id)
              OR EXISTS(SELECT 1 FROM article_content c WHERE c.articleID = a.id AND json_extract(c.data, '$.status') = 'ready'))`, previewVersion)
	if err != nil {
		return err
	}
	for _, row := range rows {
		var f fields
		id := f.str(row[0])
		if f.err != nil {
			return f.err
		}
		if err := s.refreshPreview(id); err != nil {
			return err
		}
	}
	return nil
}

// refreshPreview derives an article's preview from its best stored body once,
// so Library never parses article HTML.
func (s *Store) refreshPreview(id string) error {
	row, err := s.get(`SELECT json_extract(a.data, '$.title') AS title, json_extract(a.data, '$.url') AS url,
      CASE WHEN json_extract(c.data, '$.status') = 'ready' THEN json_extract(c.data, '$.html') END AS content,
      CASE WHEN json_extract(c.data, '$.status') = 'ready' THEN json_extract(c.data, '$.work') END AS work,
      json_extract(f.data, '$.html') AS feed, json_extract(f.data, '$.kind') AS kind, json_extract(f.data, '$.baseURL') AS baseURL,
      json_extract(a.data, '$.image') AS image
      FROM articles a LEFT JOIN article_content c ON c.articleID = a.id LEFT JOIN article_feed_content f ON f.articleID = a.id WHERE a.id = ?`, id)
	if err != nil {
		return err
	}
	drop := func() error { return s.exec("DELETE FROM article_previews WHERE articleID = ?", id) }
	if row == nil {
		return drop()
	}
	content, fromContent := row[2].(string)
	html, ok := content, fromContent
	if !ok {
		html, ok = row[4].(string)
	}
	// A picture the feed attaches stands for a post whose body has none, or that has no body.
	attached, _ := row[7].(string)
	if !ok && attached == "" {
		return drop()
	}
	base, ok := row[6].(string)
	if fromContent || !ok {
		var f fields
		if base = f.str(row[1]); f.err != nil {
			return f.err
		}
	}
	title, ok := row[0].(string)
	if !ok {
		return drop() // a list hint must never fail a save
	}
	var work *GalleryWork
	if text, isText := row[3].(string); isText {
		parsed, err := parseJSON(text)
		if err != nil {
			return drop()
		}
		if isGalleryWork(parsed) {
			work = new(GalleryWork)
			if json.Unmarshal([]byte(text), work) != nil {
				return drop()
			}
		}
	}
	p := articlePreview(html, title, base, !fromContent && row[5] == "summary", work)
	if attached != "" && len(p.Sources) == 0 {
		p.Sources, p.HasImage, p.Gallery = []string{attached}, true, 1
	}
	data, err := s.rewrite("article_previews", "articleID", id, struct {
		storedPreview
		Version int `json:"version"`
	}{p, previewVersion})
	if err != nil {
		return err
	}
	return s.exec(`INSERT INTO article_previews(articleID, data) VALUES (?, ?) ON CONFLICT(articleID) DO UPDATE SET data = excluded.data`, id, data)
}

// Picture is the nth picture of an article (index 0 to 3): an http(s)
// address, or the data URL read back from its cached page or work; "" when there is none.
func (s *Store) Picture(id string, index int) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	row, err := s.get("SELECT json_extract(data, '$.sources["+strconv.Itoa(max(0, min(3, index)))+"]') AS src FROM article_previews WHERE articleID = ?", id)
	if err != nil || row == nil {
		return "", err
	}
	src, ok := row[0].(string)
	if !ok {
		return "", nil
	}
	if part, isWork := strings.CutPrefix(src, "work:"); isWork {
		c, err := s.content(id)
		if err != nil {
			return "", err
		}
		var w GalleryWork
		if c != nil && len(c.Work) > 0 {
			if err := json.Unmarshal(c.Work, &w); err != nil {
				return "", err
			}
		}
		var image, source *string
		if part == "poster" {
			image, source = w.Poster, w.PosterSource.Value
		} else if n := web.JSNumber(part); n >= 0 && n == math.Trunc(n) && n < float64(len(w.Sections)) {
			image, source = w.Sections[int(n)].Image, w.Sections[int(n)].Source.Value
		}
		switch {
		case truthy(image):
			return *image, nil
		case truthy(source):
			return *source, nil
		}
		return "", nil
	}
	if strings.HasPrefix(src, "inline:") {
		c, err := s.content(id)
		if err != nil || c == nil {
			return inlinePicture("", src), err
		}
		return inlinePicture(c.HTML, src), nil
	}
	return src, nil
}

// Works tells, of the articles ids the library keeps a read of, whether each was read as a gallery's work: its work
// passes the check Content keeps it by (isGalleryWork). One it keeps no read of is left out. A work's read holds its
// pictures, so what it tells of each is kept until the read changes (SaveContent, mergeMoved).
func (s *Store) Works(ids []string) (map[string]bool, error) {
	out := map[string]bool{}
	s.mu.Lock()
	defer s.mu.Unlock()
	var ask []any
	for _, id := range ids {
		if work, ok := s.works[id]; ok {
			out[id] = work
		} else {
			ask = append(ask, id)
		}
	}
	if len(ask) == 0 {
		return out, nil
	}
	rows, err := s.all("SELECT articleID, CASE WHEN json_type(data, '$.work') = 'object' THEN json_extract(data, '$.work') END "+
		"FROM article_content WHERE articleID IN (?"+strings.Repeat(", ?", len(ask)-1)+")", ask...)
	if err != nil {
		return nil, err
	}
	if s.works == nil {
		s.works = map[string]bool{}
	}
	for _, r := range rows {
		id, ok := r[0].(string)
		if !ok {
			continue
		}
		work := false
		if text, isText := r[1].(string); isText {
			v, err := parseJSON(text)
			work = err == nil && isGalleryWork(v)
		}
		out[id], s.works[id] = work, work
	}
	return out, nil
}

// Library is the whole library.
func (s *Store) Library() (LibraryState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.library()
}

func (s *Store) library() (LibraryState, error) {
	var f fields
	meta, err := s.get("SELECT revision, asOf FROM metadata WHERE singleton = 1")
	if err != nil {
		return LibraryState{}, err
	}
	if meta == nil {
		return LibraryState{}, errors.New("Missing library metadata")
	}
	state := LibraryState{Version: 1, Sources: []Source{}, Articles: []Article{}, ReviewItems: []ReviewItem{}}
	rows, err := s.all(`SELECT s.data, s.displayName, s.subscribed, f.feedURL, f.fetchedAt, f.error, f.entryCount
      FROM sources s LEFT JOIN source_feeds f ON f.sourceID = s.id ORDER BY s.rowid`)
	if err != nil {
		return LibraryState{}, err
	}
	for _, row := range rows {
		snapshot, err := sourceJSON(row[0])
		if err != nil {
			return LibraryState{}, err
		}
		source := Source{SourceSnapshot: snapshot, DisplayName: f.str(row[1])}
		if f.err != nil {
			return LibraryState{}, f.err
		}
		if source.Subscribed, err = storedBoolean(row[2]); err != nil {
			return LibraryState{}, err
		}
		source.FeedURL, source.LastFetchedAt, source.LastError = f.nstr(row[3]), f.nstr(row[4]), f.nstr(row[5])
		if row[6] != nil {
			n := f.count(row[6])
			source.FeedEntryCount = &n
		}
		if f.err != nil {
			return LibraryState{}, f.err
		}
		state.Sources = append(state.Sources, source)
	}
	memberships := map[string][]string{}
	if rows, err = s.all("SELECT articleID, sourceID FROM article_sources"); err != nil {
		return LibraryState{}, err
	}
	for _, row := range rows {
		id := f.str(row[0])
		memberships[id] = append(memberships[id], f.str(row[1]))
	}
	if f.err != nil {
		return LibraryState{}, f.err
	}
	positions := map[string]*ReadingPosition{}
	if rows, err = s.all("SELECT articleID, data FROM article_reading_positions"); err != nil {
		return LibraryState{}, err
	}
	for _, row := range rows {
		// A damaged position must not prevent the library from loading.
		if p := positionJSON(row[1], row[0]); p != nil {
			positions[p.ArticleID] = p
		}
	}
	rows, err = s.all(`SELECT a.data, a.read, a.favorite, a.favoritedAt, json_extract(c.data, '$.status') AS contentStatus,
      json_extract(f.data, '$.version') AS feedVersion, json_remove(p.data, '$.sources') AS preview FROM articles a
      LEFT JOIN article_content c ON c.articleID = a.id LEFT JOIN article_feed_content f ON f.articleID = a.id
      LEFT JOIN article_previews p ON p.articleID = a.id ORDER BY a.rowid`)
	if err != nil {
		return LibraryState{}, err
	}
	for _, row := range rows {
		snapshot, err := articleJSON(row[0])
		if err != nil {
			return LibraryState{}, err
		}
		status := "not_extracted"
		if jsTruthy(row[4]) {
			if status = f.str(row[4]); f.err != nil {
				return LibraryState{}, f.err
			}
		}
		var preview *ArticlePreview
		if row[6] != nil {
			preview = previewJSON(row[6])
		}
		if !slices.Contains([]string{"ready", "summary", "restricted", "unavailable", "not_extracted"}, status) {
			return LibraryState{}, errors.New("Invalid cached content status")
		}
		a := Article{ArticleSnapshot: snapshot, ReadingPosition: positions[snapshot.ID], Preview: preview}
		a.BodyStatus = status
		if a.Read, err = storedBoolean(row[1]); err == nil {
			a.Favorite, err = storedBoolean(row[2])
		}
		if err != nil {
			return LibraryState{}, err
		}
		a.FavoritedAt, a.FeedVersion = f.nstr(row[3]), f.nstr(row[5])
		if a.SourceIDs = memberships[snapshot.ID]; a.SourceIDs == nil {
			a.SourceIDs = []string{snapshot.SourceID}
		}
		if f.err != nil {
			return LibraryState{}, f.err
		}
		state.Articles = append(state.Articles, a)
	}
	if rows, err = s.all("SELECT data FROM reviews ORDER BY rowid"); err != nil {
		return LibraryState{}, err
	}
	for _, row := range rows {
		review, err := reviewJSON(row[0])
		if err != nil {
			return LibraryState{}, err
		}
		state.ReviewItems = append(state.ReviewItems, review)
	}
	if state.AsOf = f.str(meta[1]); f.err == nil {
		state.Revision = f.count(meta[0])
	}
	if f.err != nil {
		return LibraryState{}, f.err
	}
	for _, source := range state.Sources {
		state.Summary.SampledCount += source.SampledCount
	}
	state.Summary.ArticleCount = len(state.Articles)
	for _, item := range state.ReviewItems {
		switch item.Status {
		case "uncertain", "unprocessed":
			state.Summary.PendingCount++
		case "non_article":
			state.Summary.ExcludedCount++
		case "failed":
			state.Summary.FailedCount++
		}
	}
	return state, nil
}

// Mutate applies an action as one transaction and returns the library after
// it. The action is checked first.
func (s *Store) Mutate(action LibraryAction) (LibraryState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := checkAction(action); err != nil {
		return LibraryState{}, err
	}
	err := s.tx(func() error {
		if err := s.apply(action); err != nil {
			return err
		}
		return s.exec("UPDATE metadata SET revision = revision + 1 WHERE singleton = 1")
	})
	if err != nil {
		return LibraryState{}, err
	}
	return s.library()
}

// checkAction checks a typed action.
func checkAction(action LibraryAction) error {
	id := func(id string) error {
		if id == "" || web.JSLen(id) > 4096 {
			return errors.New(locales.ErrorInvalidItemID())
		}
		return nil
	}
	switch a := action.(type) {
	case nil:
		return errors.New(locales.ErrorInvalidChange())
	case ToggleFavorite:
		return id(a.ID)
	case SetFavorites:
		if len(a.Items) == 0 || len(a.Items) > 5000 {
			return errors.New(locales.ErrorInvalidFavoritesChange())
		}
		for _, item := range a.Items {
			if item.ID == "" || web.JSLen(item.ID) > 4096 || item.FavoritedAt != nil && (web.JSLen(*item.FavoritedAt) > 40 || !dateOK(*item.FavoritedAt)) {
				return errors.New(locales.ErrorInvalidFavoritesChange())
			}
		}
		return nil
	case MarkRead:
		return id(a.ID)
	case SetReadBatch:
		if len(a.IDs) > 5000 || slices.ContainsFunc(a.IDs, func(id string) bool { return id == "" || web.JSLen(id) > 4096 }) {
			return errors.New(locales.ErrorInvalidBatchChange())
		}
		return nil
	case RenameSource:
		if name := web.JSTrim(a.Name); name == "" || web.JSLen(name) > 40 {
			return errors.New(locales.ErrorWriterNameLength())
		}
		return id(a.ID)
	case SetSubscription:
		return id(a.ID)
	case Keep:
		// Both the article's ID and its address are addresses, as a feed's are.
		for _, u := range []string{a.Article.ID, a.Article.URL} {
			if _, err := web.URLKey(u); err != nil || web.JSLen(u) > 4096 {
				return errors.New(locales.ErrorInvalidItemID())
			}
		}
		if name := web.JSTrim(a.Name); name == "" || web.JSLen(name) > 200 || len(a.Article.Kinds) > 8 {
			return errors.New(locales.ErrorInvalidChange())
		}
		return id(a.Source.ID)
	}
	return errors.New(locales.ErrorUnsupportedChange())
}

func unique(ids []string) bool {
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		if seen[id] {
			return false
		}
		seen[id] = true
	}
	return true
}

func (s *Store) apply(action LibraryAction) error {
	switch a := action.(type) {
	case ToggleFavorite:
		id, err := s.current(a.ID)
		if err != nil {
			return err
		}
		// SET reads the old row, so the time is stamped only on the way in and cleared on the way out.
		return s.exec("UPDATE articles SET favorite = 1 - favorite, favoritedAt = CASE favorite WHEN 0 THEN ? ELSE NULL END WHERE id = ?", web.Now(), id)
	case SetFavorites:
		ids := make([]string, len(a.Items))
		for i, item := range a.Items {
			ids[i] = item.ID
		}
		if len(ids) == 0 || len(ids) > 5000 || !unique(ids) {
			return errors.New("Favourites batch requires 1 to 5000 unique article IDs")
		}
		at := make([]string, len(a.Items))
		for i, item := range a.Items {
			id, err := s.current(item.ID)
			if err != nil {
				return err
			}
			at[i] = id
			if item.FavoritedAt != nil && !dateOK(*item.FavoritedAt) {
				return errors.New("Invalid favourite time")
			}
		}
		for i, item := range a.Items {
			favorite, when := 0, (*string)(nil)
			if item.FavoritedAt != nil {
				ms, _ := web.JSDateParse(*item.FavoritedAt)
				favorite, when = 1, ptr(web.ISOTime(ms))
			}
			if err := s.exec("UPDATE articles SET favorite = ?, favoritedAt = ? WHERE id = ?", favorite, when, at[i]); err != nil {
				return err
			}
		}
		return nil
	case MarkRead:
		id, err := s.current(a.ID)
		if err != nil {
			return err
		}
		return s.exec("UPDATE articles SET read = ? WHERE id = ?", a.Read, id)
	case SetReadBatch:
		if len(a.IDs) > 5000 || !unique(a.IDs) {
			return errors.New("Batch requires at most 5000 unique article IDs")
		}
		at := make([]string, len(a.IDs))
		for i, id := range a.IDs {
			cur, err := s.current(id)
			if err != nil {
				return err
			}
			at[i] = cur
		}
		for _, id := range at {
			if err := s.exec("UPDATE articles SET read = ? WHERE id = ?", a.Read, id); err != nil {
				return err
			}
		}
		return nil
	case RenameSource:
		if err := s.sourceExists(a.ID); err != nil {
			return err
		}
		name := web.JSTrim(a.Name)
		if name == "" || web.JSLen(name) > 40 {
			return errors.New("Source name must contain 1 to 40 characters")
		}
		return s.exec("UPDATE sources SET displayName = ? WHERE id = ?", name, a.ID)
	case SetSubscription:
		if err := s.sourceExists(a.ID); err != nil {
			return err
		}
		return s.exec("UPDATE sources SET subscribed = ? WHERE id = ?", a.Subscribed, a.ID)
	case Keep:
		return s.keep(a)
	}
	return errors.New("Unsupported library action")
}

// keep is Keep: the article, unless the library has its address already,
// under its source, added unsubscribed when the library has none.
func (s *Store) keep(a Keep) error {
	key, err := web.URLKey(a.Article.URL)
	if err != nil {
		return err
	}
	rows, err := s.all("SELECT id, json_extract(data, '$.url'), json_extract(data, '$.aliases') FROM articles")
	if err != nil {
		return err
	}
	for _, row := range rows {
		id, _ := row[0].(string)
		url, _ := row[1].(string)
		var aliases []string
		if raw, ok := row[2].(string); ok {
			json.Unmarshal([]byte(raw), &aliases)
		}
		for _, u := range append([]string{id, url}, aliases...) {
			if k, err := web.URLKey(u); err == nil && k == key {
				return nil
			}
		}
	}
	src := a.Source
	if row, err := s.get("SELECT 1 FROM sources WHERE id = ?", src.ID); err != nil {
		return err
	} else if row == nil {
		data, err := s.rewrite("sources", "id", src.ID, src)
		if err == nil {
			err = s.exec("INSERT INTO sources(id,data,displayName,subscribed) VALUES(?,?,?,0)", src.ID, data, web.JSTrim(a.Name))
		}
		if err == nil && a.FeedURL != "" {
			err = s.exec("INSERT INTO source_feeds VALUES(?,?,?,NULL,0) ON CONFLICT(sourceID) DO NOTHING", src.ID, a.FeedURL, web.Now())
		}
		if err != nil {
			return err
		}
	}
	art := a.Article
	art.SourceID = src.ID
	data, err := s.rewrite("articles", "id", art.ID, art)
	if err == nil {
		err = s.exec("INSERT INTO articles(id,sourceID,data,read) VALUES(?,?,?,0) ON CONFLICT(id) DO NOTHING", art.ID, src.ID, data)
	}
	if err == nil {
		err = s.exec("INSERT OR IGNORE INTO article_sources VALUES(?,?)", art.ID, src.ID)
	}
	return err
}

func (s *Store) articleExists(id string) error {
	row, err := s.get("SELECT 1 FROM articles WHERE id = ?", id)
	if err == nil && row == nil {
		err = errors.New("Unknown article ID")
	}
	return err
}

// current is the article that stands for id now: id itself, the one a post moved to, which keeps id as an alias
// (mergeMoved), or the one kept by another spelling of id's address (with or without www., a slash: web.URLKey), as a
// post opened from Explore may be; so a page still open on it goes on keeping, reading and placing it. An unknown id
// is an error.
func (s *Store) current(id string) (string, error) {
	row, err := s.get("SELECT 1 FROM articles WHERE id = ?", id)
	if err != nil || row != nil {
		return id, err
	}
	row, err = s.get("SELECT a.id FROM articles a, json_each(a.data, '$.aliases') e WHERE e.value = ? ORDER BY a.id LIMIT 1", id)
	if err != nil {
		return "", err
	}
	var f fields
	if row != nil {
		moved := f.str(row[0])
		return moved, f.err
	}
	// ponytail: a scan of every article, only for an id the library does not hold as written.
	if key, err := web.URLKey(id); err == nil {
		rows, err := s.all("SELECT id, json_extract(data, '$.url'), json_extract(data, '$.aliases') FROM articles ORDER BY id")
		if err != nil {
			return "", err
		}
		for _, r := range rows {
			at, _ := r[0].(string)
			url, _ := r[1].(string)
			var aliases []string
			if text, ok := r[2].(string); ok {
				_ = json.Unmarshal([]byte(text), &aliases)
			}
			for _, u := range append([]string{at, url}, aliases...) {
				if k, err := web.URLKey(u); err == nil && k == key && at != "" {
					return at, nil
				}
			}
		}
	}
	return "", errors.New("Unknown article ID")
}

// Current is the ID the library keeps article id by now (current): id, the article a post moved into, or the one of
// another spelling of its address.
func (s *Store) Current(id string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.current(id)
}

func (s *Store) sourceExists(id string) error {
	row, err := s.get("SELECT 1 FROM sources WHERE id = ?", id)
	if err == nil && row == nil {
		err = errors.New("Unknown source ID")
	}
	return err
}

// SaveReadingPosition keeps where the reader is in an article. It does not
// change the library's revision.
func (s *Store) SaveReadingPosition(p ReadingPositionInput) error {
	return s.SaveReadingPositionAt(p, web.Now())
}

// SaveReadingPositionAt is SaveReadingPosition dated at, the time the reader asked for it: saves queued one after
// another carry the order they were asked in, whenever each is written.
func (s *Store) SaveReadingPositionAt(p ReadingPositionInput, at string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := checkPosition(p); err != nil {
		return err
	}
	id, err := s.current(p.ArticleID)
	if err != nil {
		return err
	}
	p.ArticleID = id
	// One asked for before the place kept is older news, written late (a queue cut short by quitting): it stays out.
	// A damaged row has no time, and is written over.
	row, err := s.get("SELECT CASE WHEN json_valid(data) THEN json_extract(data, '$.updatedAt') END FROM article_reading_positions WHERE articleID = ?", id)
	if err != nil {
		return err
	}
	if row != nil {
		if kept, _ := row[0].(string); kept > at {
			return nil
		}
	}
	data, err := s.rewrite("article_reading_positions", "articleID", p.ArticleID, ReadingPosition{p, at})
	if err != nil {
		return err
	}
	return s.exec(`INSERT INTO article_reading_positions(articleID, data) VALUES (?, ?)
      ON CONFLICT(articleID) DO UPDATE SET data = excluded.data`, p.ArticleID, data)
}

// Site is where a source lives, or nil when the source is unknown.
func (s *Store) Site(id string) (*Site, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	row, err := s.get("SELECT json_extract(data, '$.host') AS host, json_extract(data, '$.homeURL') AS homeURL FROM sources WHERE id = ?", id)
	if err != nil || row == nil {
		return nil, err
	}
	host, okHost := row[0].(string)
	home, okHome := row[1].(string)
	if !okHost || !okHome || host == "" || home == "" {
		return nil, nil
	}
	return &Site{Host: host, HomeURL: home}, nil
}

// Close closes the library.
func (s *Store) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return errors.Join(s.conn.Close(), s.db.Close())
}

// Content is an article's cached body, or nil when none is cached.
func (s *Store) Content(id string) (*ArticleContent, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.content(id)
}

func (s *Store) content(id string) (*ArticleContent, error) {
	if err := s.articleExists(id); err != nil {
		return nil, err
	}
	row, err := s.get("SELECT data FROM article_content WHERE articleID = ?", id)
	if err != nil || row == nil {
		return nil, err
	}
	raw, err := rawObject(row[0])
	if err != nil {
		return nil, err
	}
	value := func(key string) any {
		if raw[key] == nil {
			return nil
		}
		v, _ := parseJSON(string(raw[key]))
		return v
	}
	var f fields
	status := f.str(value("status"))
	if f.err != nil {
		return nil, f.err
	}
	if !slices.Contains([]string{"ready", "summary", "restricted", "unavailable"}, status) {
		return nil, errors.New("Invalid cached content status")
	}
	c := &ArticleContent{ArticleID: id, Status: status, HTML: f.str(value("html")), TextLength: f.count(value("textLength")),
		Links: f.strs(value("links")), FetchedAt: f.str(value("fetchedAt")), SourceURL: f.str(value("sourceURL")),
		SourceKind: "page", Message: f.nstr(value("message")), FromCache: true}
	if value("sourceKind") == "feed" {
		c.SourceKind = "feed"
	}
	if f.err != nil {
		return nil, f.err
	}
	format := map[string]any{}
	for _, key := range []string{"formatVersion", "headings", "codeBlocks", "highlightStyles"} {
		format[key] = value(key)
	}
	if version, headings, blocks, styles, ok := formattedJSON(format); ok {
		c.FormatVersion, c.Headings, c.CodeBlocks, c.HighlightStyles = version, headings, blocks, styles
	}
	if raw["document"] != nil && IsReaderDocument(raw["document"]) {
		c.Document = raw["document"]
	}
	if raw["work"] != nil && isGalleryWork(value("work")) {
		c.Work = raw["work"]
	}
	c.SourceSnapshot = sourceSnapshotJSON(value("sourceSnapshot"))
	for key, to := range map[string]**int{"imageCacheVersion": &c.ImageCacheVersion, "missingImageCount": &c.MissingImageCount} {
		if v := value(key); v != nil {
			if _, isNumber := v.(json.Number); isNumber {
				n := f.count(v)
				*to = &n
			}
		}
	}
	if v, ok := value("feedVersion").(string); ok {
		c.FeedVersion = &v
	}
	if v, ok := value("triedFeedVersion").(string); ok {
		c.TriedFeedVersion = &v
	}
	if v, ok := value("byline").(string); ok {
		c.Byline = v
	}
	return c, f.err
}

// rawObject is objectJSON with each value left as JSON text.
func rawObject(value any) (map[string]json.RawMessage, error) {
	text, ok := value.(string)
	if !ok {
		return nil, errors.New("Invalid stored JSON")
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal([]byte(text), &raw); err != nil {
		var typeError *json.UnmarshalTypeError
		if errors.As(err, &typeError) {
			return nil, errors.New("Invalid stored object")
		}
		return nil, err
	}
	if raw == nil {
		return nil, errors.New("Invalid stored object")
	}
	return raw, nil
}

// SaveContent caches an article's body and refreshes its preview.
func (s *Store) SaveContent(content ArticleContent) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saveContent(content)
}

// SaveFirstContent saves content as its article's read only while the library keeps none, looked at and written in
// one step, and tells whether it did: a body brought in as a post is first kept does not replace one read meanwhile.
func (s *Store) SaveFirstContent(content ArticleContent) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if now, err := s.content(content.ArticleID); err != nil || now != nil {
		return false, err
	}
	return true, s.saveContent(content)
}

// SaveContentOver is SaveContent for a read made to replace kept, the body cached when it began: it saves content only
// while kept is still the cached read (fetched at the same time, from the same kind of source, its work's pictures as
// they were: none fetched late meanwhile), looked at and written in one step, and tells whether it did.
func (s *Store) SaveContentOver(content, kept ArticleContent) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if now, err := s.keptStill(kept); now == nil || !bytes.Equal(now.Work, kept.Work) {
		return false, err
	}
	return true, s.saveContent(content)
}

// TriedFeed notes on kept, while it is still the cached read and version is still the body the article's feed
// carries, the version of the feed's body a read tried and did not keep (ArticleContent.TriedFeedVersion); a read of
// an older version that ends later leaves the note of a newer one. Only the note is written.
func (s *Store) TriedFeed(kept ArticleContent, version string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if now, err := s.keptStill(kept); now == nil {
		return err
	}
	if feed, err := s.feedContent(kept.ArticleID); feed == nil || feed.Version != version {
		return err
	}
	return s.exec("UPDATE article_content SET data = json_set(data, '$.triedFeedVersion', ?) WHERE articleID = ?", version, kept.ArticleID)
}

// keptStill is the read cached for kept's article while it is kept's read (fetched at the same time, from the same kind
// of source); nil when another read replaced it.
func (s *Store) keptStill(kept ArticleContent) (*ArticleContent, error) {
	now, err := s.content(kept.ArticleID)
	if err != nil || now == nil || now.FetchedAt != kept.FetchedAt || now.SourceKind != kept.SourceKind {
		return nil, err
	}
	return now, nil
}

func (s *Store) saveContent(content ArticleContent) error {
	if err := s.articleExists(content.ArticleID); err != nil {
		return err
	}
	if longer(content.HTML, 24*1024*1024) {
		return errors.New("Article cache size limit exceeded")
	}
	if len(content.Document) > 0 && string(content.Document) != "null" && !IsReaderDocument(content.Document) {
		return errors.New("Invalid structured article")
	}
	data, err := s.rewrite("article_content", "articleID", content.ArticleID, content)
	if err != nil {
		return err
	}
	if len(data) > 64*1024*1024 {
		return errors.New("Article cache size limit exceeded")
	}
	delete(s.works, content.ArticleID)
	if err := s.exec(`INSERT INTO article_content(articleID, data) VALUES (?, ?)
      ON CONFLICT(articleID) DO UPDATE SET data = excluded.data`, content.ArticleID, data); err != nil {
		return err
	}
	return s.refreshPreview(content.ArticleID)
}

// ContentLinks are the links of every cached body.
func (s *Store) ContentLinks() ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rows, err := s.all("SELECT data FROM article_content")
	if err != nil {
		return nil, err
	}
	links := []string{}
	for _, row := range rows {
		raw, err := rawObject(row[0])
		if err != nil {
			return nil, err
		}
		var v any
		if raw["links"] != nil {
			v, _ = parseJSON(string(raw["links"]))
		}
		var f fields
		if list := f.strs(v); f.err == nil {
			links = append(links, list...)
		} else {
			return nil, f.err
		}
	}
	return links, nil
}

// FeedContent is the body an article's feed carries, or nil.
func (s *Store) FeedContent(id string) (*FeedBody, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.feedContent(id)
}

func (s *Store) feedContent(id string) (*FeedBody, error) {
	row, err := s.get("SELECT data FROM article_feed_content WHERE articleID = ?", id)
	if err != nil || row == nil {
		return nil, err
	}
	v, err := objectJSON(row[0])
	if err != nil {
		return nil, err
	}
	kind, _ := v["kind"].(string)
	if kind != "body" && kind != "summary" {
		return nil, errors.New("Invalid feed content type")
	}
	var f fields
	body := &FeedBody{HTML: f.str(v["html"]), Kind: kind, Version: f.str(v["version"]), FeedURL: f.str(v["feedURL"])}
	if base, ok := v["baseURL"].(string); ok {
		body.BaseURL = &base
	}
	if f.err != nil {
		return nil, f.err
	}
	return body, nil
}

// ImportFeed saves a fetched feed as source sourceID, merging its entries
// with the articles already kept under any of their addresses. name is shown
// instead of the feed's title when the source is new ("" for the title); an
// existing source keeps its name. resubscribe subscribes the source again;
// icon is used when the source has none.
func (s *Store) ImportFeed(sourceID string, feed ParsedFeed, resubscribe bool, icon *string, name string) (SubscriptionResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	imported, updated := map[string]bool{}, map[string]bool{}
	err := s.tx(func() error {
		before, err := s.library()
		if err != nil {
			return err
		}
		known := map[string]ArticleSnapshot{}
		remember := func(a ArticleSnapshot, urls ...string) error {
			for _, url := range urls {
				key, err := web.URLKey(url)
				if err != nil {
					return err
				}
				known[key] = a
			}
			return nil
		}
		for _, a := range before.Articles {
			if err := remember(a.ArticleSnapshot, append([]string{a.ID, a.URL}, a.Aliases...)...); err != nil {
				return err
			}
		}
		var previous *Source
		if i := slices.IndexFunc(before.Sources, func(s Source) bool { return s.ID == sourceID }); i >= 0 {
			previous = &before.Sources[i]
		}
		home, err := web.ParseURL(feed.HomeURL, nil)
		if err != nil {
			return err
		}
		source := SourceSnapshot{ID: sourceID, Title: feed.Title, Host: strings.TrimPrefix(home.Hostname(), "www."), HomeURL: feed.HomeURL,
			Icon: icon, CheckedAt: feed.FetchedAt, CatalogCandidateCount: len(feed.Articles),
			ScopeLabel: fmt.Sprintf("订阅源本次提供 %d 篇，已保存的旧文章会保留", len(feed.Articles))}
		if previous != nil && truthy(previous.Icon) {
			source.Icon = previous.Icon
		}
		if feed.Description.Set {
			source.Description = feed.Description
		} else if previous != nil && truthy(previous.Description.Value) {
			source.Description = previous.Description
		}
		data, err := s.rewrite("sources", "id", sourceID, source)
		if err != nil {
			return err
		}
		display := name
		if display == "" {
			display = feed.Title
		}
		if err := s.exec(`INSERT INTO sources(id,data,displayName,subscribed) VALUES(?,?,?,1)
        ON CONFLICT(id) DO UPDATE SET data=excluded.data`, sourceID, data, display); err != nil {
			return err
		}
		if resubscribe {
			if err := s.exec("UPDATE sources SET subscribed=1 WHERE id=?", sourceID); err != nil {
				return err
			}
		}
		if err := s.exec(`INSERT INTO source_feeds VALUES(?,?,?,NULL,?) ON CONFLICT(sourceID)
        DO UPDATE SET feedURL=excluded.feedURL,fetchedAt=excluded.fetchedAt,error=NULL,entryCount=excluded.entryCount`,
			sourceID, feed.FeedURL, feed.FetchedAt, len(feed.Articles)); err != nil {
			return err
		}
		fetched, fetchedOK := web.JSDateParse(feed.FetchedAt)
		moves, reused, err := movesIn(before, sourceID, feed.Articles, known)
		if err != nil {
			return err
		}
		given := map[string]ArticleSnapshot{} // the articles the feed gives now, by id
		ids := make([]string, len(feed.Articles))
		wrote := map[string]bool{} // the articles this read wrote the feed's body of
		for i, entry := range feed.Articles {
			entryKey, err := web.URLKey(entry.URL)
			if err != nil {
				return err
			}
			old, isOld := known[entryKey]
			if reused[entryKey] {
				old, isOld = ArticleSnapshot{}, false // an address a moved post left, another post's now
			}
			id := entry.ID
			if isOld && old.ID != "" {
				id = old.ID
			}
			idKey, err := web.URLKey(id)
			if err != nil {
				return err
			}
			// An address another post took (reused) is no longer this one's.
			aliases := slices.DeleteFunc(append(slices.Clone(old.Aliases), entry.Aliases...), func(u string) bool {
				k, err := web.URLKey(u)
				return err == nil && reused[k]
			})
			if entryKey != idKey {
				aliases = append(aliases, entry.URL)
			}
			owns := !isOld || old.SourceID == sourceID
			// What the entry leaves out stays as it was (base): for one of this feed's own posts moved here, as the post
			// was, whatever feed brought the address in first; the entry is the post's own.
			base, src := old, or(old.SourceID, sourceID)
			m, moved := moves[i]
			ownMove := moved && m.SourceID == sourceID
			if ownMove {
				base, src, owns = m.ArticleSnapshot, sourceID, true
			}
			// The post's own feed gives its address as the site writes it now (with or without www., a slash); the
			// address kept before stays known as an alias. An entry known by an address the post moved from, a feed
			// slow to follow, leaves it where it is now.
			url := or(old.URL, entry.URL)
			if owns && entry.URL != "" && unanchored(entry.URL) != unanchored(url) {
				if key, err := web.URLKey(url); err == nil && key == entryKey {
					url, aliases = entry.URL, append(aliases, url)
				}
			}
			aliases = dedupe(aliases)
			article := ArticleSnapshot{ID: id, URL: url, SourceID: src, Title: entry.Title,
				Authors: entry.Authors, PublishedAt: orPtr(entry.PublishedAt, base.PublishedAt), ModifiedAt: orPtr(entry.ModifiedAt, base.ModifiedAt),
				Aliases: aliases, BodyStatus: "not_extracted", VerificationLabel: "来自 RSS/Atom 订阅", Kinds: base.Kinds, Image: base.Image}
			if owns && entry.Image.Set {
				article.Image = entry.Image.Value
			}
			if len(entry.Authors) == 0 {
				article.Authors = base.Authors
				if article.Authors == nil {
					article.Authors = []string{}
				}
			}
			if !owns {
				article.Title, article.Authors, article.PublishedAt, article.ModifiedAt, article.VerificationLabel = old.Title, old.Authors, old.PublishedAt, old.ModifiedAt, old.VerificationLabel
			}
			linked, err := s.get("SELECT 1 FROM article_sources WHERE articleID=? AND sourceID=?", id, sourceID)
			if err != nil {
				return err
			}
			if linked == nil {
				imported[id] = true
			} else if isOld && (old.Title != article.Title || !samePtr(old.ModifiedAt, article.ModifiedAt) || !samePtr(old.PublishedAt, article.PublishedAt) || !slices.Equal(old.Authors, article.Authors)) {
				updated[id] = true
			}
			// Only the last 30 days of a feed count as unread; older posts arrive already read.
			dated := orPtr(article.PublishedAt, article.ModifiedAt)
			stale := false
			if !isOld && dated != nil && fetchedOK {
				at, ok := web.JSDateParse(*dated)
				stale = ok && at < fetched-30*86_400_000
			}
			data, err := s.rewrite("articles", "id", id, article)
			if err == nil {
				err = s.exec("INSERT INTO articles(id,sourceID,data,read) VALUES(?,?,?,?) ON CONFLICT(id) DO UPDATE SET data=excluded.data", id, article.SourceID, data, stale)
			}
			if err == nil {
				err = s.exec("INSERT OR IGNORE INTO article_sources VALUES(?,?)", id, sourceID)
			}
			if err != nil {
				return err
			}
			// The body the entry's is weighed against: the post's own as its feed gave it, for one moved here.
			bodyOf := id
			if ownMove {
				bodyOf = m.ID
			}
			oldBody, err := s.feedContent(bodyOf)
			if err != nil {
				return err
			}
			// A new attached picture shows in the lists at once (refreshPreview), as a new body does.
			pictured := !samePtr(old.Image, article.Image)
			if body := entry.FeedBody; owns && body != nil && !(oldBody != nil && oldBody.Kind == "body" && body.Kind == "summary") {
				changed := oldBody == nil || oldBody.Version != body.Version
				if linked != nil && changed {
					updated[id] = true
				}
				data, err := s.rewrite("article_feed_content", "articleID", id, body)
				if err == nil {
					err = s.exec("INSERT INTO article_feed_content VALUES(?,?) ON CONFLICT(articleID) DO UPDATE SET data=excluded.data", id, data)
				}
				if err == nil && changed {
					err, pictured = s.refreshPreview(id), false
				}
				if err != nil {
					return err
				}
				wrote[id] = true
			}
			if pictured {
				if err := s.refreshPreview(id); err != nil {
					return err
				}
			}
			if err := remember(article, append([]string{id, article.URL}, aliases...)...); err != nil {
				return err
			}
			given[id], ids[i] = article, id
		}
		moved, err := s.mergeMoved(before, sourceID, moves, ids, given, wrote)
		if err != nil {
			return err
		}
		for _, id := range moved {
			delete(imported, id) // not new: the same post at its new address
		}
		for id := range imported {
			delete(updated, id)
		}
		day := web.Units(feed.FetchedAt)
		return s.exec("UPDATE metadata SET revision=revision+1, asOf=MAX(asOf,?) WHERE singleton=1", web.FromUnits(day[:min(10, len(day))]))
	})
	if err != nil {
		return SubscriptionResult{}, err
	}
	state, err := s.library()
	return SubscriptionResult{Library: state, SourceID: sourceID, ImportedCount: len(imported), UpdatedCount: len(updated)}, err
}

// signOf is how a moved post is known again: its title and the second it was published, whatever fraction a feed
// writes; "" for one without either.
func signOf(title string, published *string) string {
	if title == "" || published == nil || *published == "" {
		return ""
	}
	if at, ok := web.JSDateParse(*published); ok {
		return title + "\x00" + strconv.FormatInt(at-((at%1000)+1000)%1000, 10)
	}
	return title + "\x00" + *published
}

// movesIn finds, on the library as it was before a read of sourceID's feed (before, known by address), the posts it
// lists that moved to another address in entries: the article kept at the old address, which the feed listed and no
// longer gives, and an entry with the same title and second of publishing as the feed gives them now, at an address
// neither this feed nor the post's own feed listed before (new, or brought in first by another feed), each the only
// one of its side so. A post given again under another title, two talks of one name, an entry a feed listed already
// (another post, however like the one gone) stay apart. moves is by entry index.
//
// It finds too the addresses a moved post left that another post took (reused, by address key): an entry known only
// by an old address of an article whose own address the feed gives too, under another title or second.
func movesIn(before LibraryState, sourceID string, entries []FeedEntry, known map[string]ArticleSnapshot) (moves map[int]Article, reused map[string]bool, err error) {
	keys := make([]string, len(entries))
	at := map[string]int{} // the first entry at an address, by its key
	for i, e := range entries {
		if keys[i], err = web.URLKey(e.URL); err != nil {
			return nil, nil, err
		}
		if _, ok := at[keys[i]]; !ok {
			at[keys[i]] = i
		}
	}
	reused = map[string]bool{}
	for i, e := range entries {
		old, ok := known[keys[i]]
		if !ok || old.ID == "" {
			continue
		}
		own := false
		for _, u := range []string{old.ID, old.URL} {
			if k, err := web.URLKey(u); err == nil && k == keys[i] {
				own = true
			}
		}
		for _, u := range []string{old.ID, old.URL} {
			k, err := web.URLKey(u)
			if j, given := at[k]; !own && err == nil && given && j != i &&
				signOf(e.Title, e.PublishedAt) != signOf(entries[j].Title, entries[j].PublishedAt) {
				reused[keys[i]] = true
			}
		}
	}
	ids := make([]string, len(entries)) // each entry's article, as the read will take it
	given := map[string]bool{}
	for i, e := range entries {
		ids[i] = e.ID
		if old, ok := known[keys[i]]; ok && old.ID != "" && !reused[keys[i]] {
			ids[i] = old.ID
		}
		given[ids[i]] = true
	}
	lists := func(a Article, source string) bool {
		return a.SourceID == source || slices.Contains(a.SourceIDs, source)
	}
	kept := map[string]Article{}
	gone := map[string][]Article{} // the articles the feed listed and no longer gives, by signature
	for _, a := range before.Articles {
		kept[a.ID] = a
		if k := signOf(a.Title, a.PublishedAt); k != "" && !given[a.ID] && lists(a, sourceID) {
			gone[k] = append(gone[k], a)
		}
	}
	now := map[string][]int{} // the entries a gone post can have moved to, by signature
	for i, e := range entries {
		k := signOf(e.Title, e.PublishedAt)
		if prev, had := kept[ids[i]]; k == "" || had && lists(prev, sourceID) ||
			slices.ContainsFunc(now[k], func(j int) bool { return ids[j] == ids[i] }) {
			continue
		}
		now[k] = append(now[k], i)
	}
	moves = map[int]Article{}
	for k, olds := range gone {
		is := now[k]
		if len(olds) != 1 || len(is) != 1 {
			continue
		}
		// An address the post's own feed lists already is another post of that feed's.
		if dest, had := kept[ids[is[0]]]; had && lists(dest, olds[0].SourceID) {
			continue
		}
		moves[is[0]] = olds[0]
	}
	return moves, reused, nil
}

// mergeMoved makes one article of each post that moved to another address (moves, by the index of the entry it moved
// to; ids, each entry's article; movesIn). The one at the new address stays, its owner's: the feed the old one's was,
// as that feed gives it, its body and attached picture too (this read's own when its feed is the one read, else as it
// gave them last, or none). It takes the old one's favourite, its place unless its own is newer, its clips, its read
// unless it has one of its own, its read mark (whole for an address new to the library, one marked unread staying so),
// and the other feeds that list it, and keeps the old address as an alias; the old one goes. wrote is the articles
// this read wrote the feed's body of. It returns the ids that took one in.
func (s *Store) mergeMoved(before LibraryState, sourceID string, moves map[int]Article, ids []string, given map[string]ArticleSnapshot, wrote map[string]bool) ([]string, error) {
	kept := map[string]Article{}
	for _, a := range before.Articles {
		kept[a.ID] = a
	}
	var merged []string
	for i := range ids {
		old, ok := moves[i]
		id := ids[i]
		if !ok || id == old.ID {
			continue
		}
		to := given[id]
		// Another feed read reports the owner's post moved: it stays as its owner's feed gave it.
		cross := old.SourceID != to.SourceID
		if cross {
			to.SourceID, to.Title, to.Authors, to.PublishedAt, to.ModifiedAt, to.VerificationLabel =
				old.SourceID, old.Title, old.Authors, old.PublishedAt, old.ModifiedAt, old.VerificationLabel
			to.Image = old.Image
		}
		cur, had := kept[id]
		if old.Favorite && !(had && cur.Favorite) {
			if err := s.exec("UPDATE articles SET favorite=1, favoritedAt=? WHERE id=?", old.FavoritedAt, id); err != nil {
				return nil, err
			}
		}
		if !had || old.Read {
			if err := s.exec("UPDATE articles SET read=? WHERE id=?", old.Read, id); err != nil {
				return nil, err
			}
		}
		if p := old.ReadingPosition; p != nil && (!had || cur.ReadingPosition == nil || p.UpdatedAt > cur.ReadingPosition.UpdatedAt) {
			moved := *p
			moved.ArticleID = id
			data, err := stringify(moved)
			if err == nil {
				err = s.exec(`INSERT INTO article_reading_positions(articleID, data) VALUES (?, ?)
          ON CONFLICT(articleID) DO UPDATE SET data = excluded.data`, id, data)
			}
			if err != nil {
				return nil, err
			}
		}
		// The clips table stays for libraries that already have clips. A clip names its article, and the old one
		// cannot go while one does: its clips go to the one that stays, citing its address.
		err := s.exec("UPDATE clips SET data=json_set(data, '$.citation.url', ?) WHERE articleID=? AND json_type(data, '$.citation') = 'object'", to.URL, old.ID)
		if err == nil {
			err = s.exec("UPDATE clips SET articleID=?, data=json_set(data, '$.articleID', ?) WHERE articleID=?", id, id, old.ID)
		}
		if err != nil {
			return nil, err
		}
		to.Aliases = dedupe(append(append(to.Aliases, old.ID, old.URL), old.Aliases...))
		data, err := s.rewrite("articles", "id", id, to)
		if err == nil {
			err = s.exec("UPDATE articles SET sourceID=?, data=? WHERE id=?", to.SourceID, data, id)
		}
		delete(s.works, old.ID)
		delete(s.works, id)
		// The old one's read, which its place belongs to, goes to the one that stays when that one has none of its own.
		if err == nil {
			err = s.exec(`UPDATE article_content SET articleID=?, data=json_set(data, '$.articleID', ?)
          WHERE articleID=? AND NOT EXISTS(SELECT 1 FROM article_content WHERE articleID=?)`, id, id, old.ID, id)
		}
		// The other feeds that list the old one list the one that stays.
		if err == nil {
			err = s.exec("INSERT OR IGNORE INTO article_sources(articleID, sourceID) SELECT ?, sourceID FROM article_sources WHERE articleID=?", id, old.ID)
		}
		// Its body is the one its own feed gave this read, else the one it gave last, or none.
		if err == nil && !(old.SourceID == sourceID && wrote[id]) {
			err = s.exec("DELETE FROM article_feed_content WHERE articleID=?", id)
			if err == nil {
				err = s.exec("UPDATE article_feed_content SET articleID=? WHERE articleID=?", id, old.ID)
			}
		}
		for _, table := range []string{"article_content", "article_feed_content", "article_previews", "article_reading_positions", "article_sources"} {
			if err == nil {
				err = s.exec("DELETE FROM "+table+" WHERE articleID=?", old.ID)
			}
		}
		if err == nil {
			err = s.exec("DELETE FROM articles WHERE id=?", old.ID)
		}
		if err == nil {
			err = s.refreshPreview(id)
		}
		if err != nil {
			return nil, err
		}
		given[id] = to
		merged = append(merged, id)
	}
	return merged, nil
}

func or(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func orPtr(a, b *string) *string {
	if truthy(a) {
		return a
	}
	if truthy(b) {
		return b
	}
	return nil
}

func samePtr(a, b *string) bool { return a == nil && b == nil || a != nil && b != nil && *a == *b }

// unanchored is an address without its fragment: a feed's #more is no new spelling of a post.
func unanchored(url string) string { u, _, _ := strings.Cut(url, "#"); return u }

func dedupe(list []string) []string {
	out := []string{}
	for _, s := range list {
		if !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}

// AdoptNames gives sources the reader never renamed the name nameFor finds
// for them ("" for none), for libraries subscribed before subscriptions took
// the catalog's name. A source still named by its feed's title was never
// renamed; once renamed here it no longer is, so running it again changes
// nothing. nameFor runs inside the store and must not call it.
func (s *Store) AdoptNames(nameFor func(feedURL *string, homeURL string) string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.tx(func() error {
		rows, err := s.all(`SELECT s.id, s.displayName, json_extract(s.data, '$.homeURL') AS homeURL, f.feedURL FROM sources s
        LEFT JOIN source_feeds f ON f.sourceID = s.id WHERE s.displayName = json_extract(s.data, '$.title')`)
		if err != nil {
			return err
		}
		renamed := false
		for _, row := range rows {
			var f fields
			feedURL, home := f.nstr(row[3]), f.str(row[2])
			if f.err != nil {
				return f.err
			}
			if name := nameFor(feedURL, home); name != "" && name != row[1] {
				id := f.str(row[0])
				if f.err != nil {
					return f.err
				}
				if err := s.exec("UPDATE sources SET displayName=? WHERE id=?", name, id); err != nil {
					return err
				}
				renamed = true
			}
		}
		if renamed {
			return s.exec("UPDATE metadata SET revision=revision+1 WHERE singleton=1")
		}
		return nil
	})
}

// RecordFeedError notes why a source's feed could not be read.
func (s *Store) RecordFeedError(sourceID, message string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	u := web.Units(message)
	return s.tx(func() error {
		if err := s.exec("UPDATE source_feeds SET error=? WHERE sourceID=?", web.FromUnits(u[:min(1000, len(u))]), sourceID); err != nil {
			return err
		}
		return s.exec("UPDATE metadata SET revision=revision+1 WHERE singleton=1")
	})
}

// tx runs work under BEGIN IMMEDIATE, rolling back when it fails.
func (s *Store) tx(work func() error) (err error) {
	if err := s.exec("BEGIN IMMEDIATE"); err != nil {
		return err
	}
	defer func() {
		if p := recover(); p != nil {
			s.exec("ROLLBACK")
			panic(p)
		}
		if err != nil {
			s.exec("ROLLBACK")
		}
	}()
	if err = work(); err != nil {
		return err
	}
	return s.exec("COMMIT")
}

func (s *Store) exec(query string, args ...any) error {
	_, err := s.conn.ExecContext(bg, query, args...)
	return err
}

// all reads every row before the next statement runs, as node:sqlite's all() does.
func (s *Store) all(query string, args ...any) ([][]any, error) {
	rows, err := s.conn.QueryContext(bg, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	columns, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	var out [][]any
	for rows.Next() {
		values, targets := make([]any, len(columns)), make([]any, len(columns))
		for i := range values {
			targets[i] = &values[i]
		}
		if err := rows.Scan(targets...); err != nil {
			return nil, err
		}
		out = append(out, values)
	}
	return out, rows.Err()
}

// get is the first row, or nil.
func (s *Store) get(query string, args ...any) ([]any, error) {
	rows, err := s.all(query, args...)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	return rows[0], nil
}

// stringify is JSON.stringify: no HTML escaping.
func stringify(v any) (string, error) {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	if err := e.Encode(v); err != nil {
		return "", err
	}
	return strings.TrimSuffix(b.String(), "\n"), nil
}

// rewrite is v as the data of the row whose column is key, with every key of
// the stored row v's type does not have kept, so rewriting a row never drops
// what a newer version of either app stored in it.
func (s *Store) rewrite(table, column string, key any, v any) (string, error) {
	data, err := stringify(v)
	if err != nil {
		return "", err
	}
	row, err := s.get("SELECT CASE WHEN json_valid(data) AND json_type(data) = 'object' THEN json_remove(data, "+knownPaths(reflect.TypeOf(v))+") END FROM "+table+" WHERE "+column+" = ?", key)
	if err != nil || row == nil {
		return data, err
	}
	rest, _ := row[0].(string)
	if rest == "" || rest == "{}" {
		return data, nil
	}
	if data == "{}" {
		return rest, nil
	}
	return data[:len(data)-1] + "," + rest[1:], nil
}

var pathCache sync.Map

// knownPaths is the JSON paths of every field of a struct type, for json_remove.
func knownPaths(t reflect.Type) string {
	if paths, ok := pathCache.Load(t); ok {
		return paths.(string)
	}
	var names []string
	var walk func(reflect.Type)
	walk = func(t reflect.Type) {
		if t.Kind() == reflect.Pointer {
			t = t.Elem()
		}
		for i := range t.NumField() {
			field := t.Field(i)
			name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
			if field.Anonymous && name == "" {
				walk(field.Type)
			} else if name != "" && name != "-" {
				names = append(names, "'$."+name+"'")
			}
		}
	}
	walk(t)
	paths := strings.Join(names, ", ")
	pathCache.Store(t, paths)
	return paths
}
