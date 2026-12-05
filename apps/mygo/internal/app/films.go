package app

import (
	"log"
	"os"
	"time"

	"github.com/egoist/mygo/ui"
	sysvideo "github.com/egoist/mygo/ui/video"

	"trie/internal/fetch"
	"trie/internal/motion"
	"trie/internal/reader"
	"trie/internal/theme"
)

// The films of articles' bodies (reader.Reader.Film) play as a browser plays a page's videos: the system's player
// streams each while it shows, keeping nothing on disk; offline a film stays on its poster. The player reads through a
// relay on the loopback address that fetches the film range by range (fetch.Relay), so the app reaches the network
// through internal/fetch alone. A film plays muted and looping while it shows and holds where it was otherwise. At
// most openFilms are open at once, the one the viewer shows among them: a film asked to play keeps its place while it
// is asked, others wait on their posters for a place, and the one wanted longest ago of those no longer asked to play
// lets go as another opens, to start again from its start when it is wanted next. One that does not play stays on its
// poster, and nothing is said. Opened large, a film plays with its sound, also under less motion: it was asked for; it
// takes the place of a body's if it must.

const openFilms = 3

// film is a film of a body as the app plays it.
type film struct {
	player *ui.VideoPlayer
	failed bool
	wanted uint64 // when it was last asked for, in askings
	chosen uint64 // the frame it was last asked to play in (filmShelf.frame)
}

// close lets the player go.
func (f *film) close() {
	if f.player != nil {
		f.player.Close()
	}
	f.player = nil
}

// filmShelf is the films the reader has asked for in this session, by address.
type filmShelf struct {
	films map[string]*film
	asked uint64
	// frame counts the frames films were asked for in, the one of the frame time at.
	frame uint64
	at    time.Time
	// again says a film was refused a place in this frame only because a film playing in the frame before had not been
	// asked yet, as the page builds its films in order: the next frame, which the viewer asks for, settles it.
	again bool
	large largeFilm // the one the viewer shows
	relay *fetch.Relay
	// open opens a player of a film's relayed address: the system's (sysvideo.OpenURL), another in tests.
	open func(url string) (*ui.VideoPlayer, error)
}

// openURL is a player of the film at src, read through the relay; nil and the reason when it cannot open.
func (a *App) openURL(src string) (*ui.VideoPlayer, error) {
	s := &a.films
	if s.relay == nil {
		r, err := fetch.NewRelay(func() fetch.Fetch { return fetch.New(8).Fetch })
		if err != nil {
			return nil, err
		}
		s.relay = r
	}
	url, err := s.relay.URL(src)
	if err != nil {
		return nil, err
	}
	if s.open != nil {
		return s.open(url)
	}
	return sysvideo.OpenURL(url)
}

// film is the player of the film at src, playing while play says; nil until it has its first picture, and for one that
// does not play. Asked to play, one not open opens where there is room for it (room).
func (a *App) film(src string, _, _ float32, play bool) *ui.VideoPlayer {
	s := &a.films
	if s.frame == 0 || !a.frameAt.Equal(s.at) {
		s.frame, s.at = s.frame+1, a.frameAt
	}
	f := s.films[src]
	if f == nil {
		if !play {
			return nil
		}
		if s.films == nil {
			s.films = map[string]*film{}
		}
		f = &film{}
		s.films[src] = f
	}
	s.asked++
	f.wanted = s.asked
	if play {
		f.chosen = s.frame
	}
	if f.player == nil && play && !f.failed && !a.warming && s.room(false) {
		p, err := a.openURL(src)
		if err != nil {
			log.Printf("trie: the film %s does not play: %v", src, err)
			f.failed = true
			return nil
		}
		f.player = p.SetLoop(true).SetMuted(true)
	}
	p := f.player
	if p == nil {
		return nil
	}
	if err := p.Err(); err != nil {
		log.Printf("trie: the film %s does not play: %v", src, err)
		f.close()
		f.failed = true
		return nil
	}
	switch {
	case play && !p.Playing():
		p.Play()
	case !play && p.Playing():
		p.Pause()
	}
	return p
}

// room makes a place for a film to open, of the openFilms the bodies' films and the viewer's share, and says whether
// there is one: a free place, or that of the body's film wanted longest ago of those not asked to play in this frame and
// either paused or not asked in the one before either, which lets go; for the viewer's film (large), that of the body's
// film wanted longest ago. A film playing in the frame before and not asked yet in this one may yet be, as the page
// builds its films in order: refused for it, the film asks again in the next frame (again).
func (s *filmShelf) room(large bool) bool {
	for {
		open, waits := 0, false
		if s.large.player != nil {
			open++
		}
		var oldest *film
		for _, o := range s.films {
			if o.player == nil {
				continue
			}
			open++
			free := large || o.chosen+1 < s.frame || o.chosen < s.frame && !o.player.Playing()
			if free && (oldest == nil || o.wanted < oldest.wanted) {
				oldest = o
			}
			waits = waits || o.chosen < s.frame
		}
		if open < openFilms {
			return true
		}
		if oldest == nil {
			s.again = s.again || waits
			return false
		}
		oldest.close()
	}
}

// WindowClosed lets go of what plays as the window closes, the app staying in the Dock: the film shown large, the films
// of bodies, the recordings of works, one on its way to opening dropped as it comes, and the relay the films stream
// through. Shown again, each opens again from its start.
func (a *App) WindowClosed() {
	a.keepPlaces()     // no frame comes to save them on time
	a.toast.undo = nil // the notice that offered it went with the window
	a.toast.ended()
	a.forgetSettingsReadings()
	s := &a.films
	s.large.close()
	for _, f := range s.films {
		f.close()
	}
	for _, rp := range a.readers {
		rp.rec.close()
	}
	if s.relay != nil {
		s.relay.Close()
		s.relay = nil
	}
}

// keepFile writes body to path in dir whole or not at all.
func keepFile(dir, path string, body []byte) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "*.part")
	if err != nil {
		return err
	}
	_, err = tmp.Write(body)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		os.Remove(tmp.Name())
	}
	return err
}

// filmLarge is the film of p as the viewer shows it: a player of its own, with its sound, which plays also under less
// motion; its poster until the film has its first picture, and for one that does not play. One that stops playing lets
// its player and its place go; its source and run stay, so that it opens again only as the viewer opens anew.
func (a *App) filmLarge(c *ui.Context, key any, p reader.Pic, _ ui.Rect) ui.Element {
	l := &a.films.large
	if l.src != p.Film || l.run != a.viewer.run {
		l.close()
		l.src, l.run = p.Film, a.viewer.run
		if a.films.room(true) {
			if player, err := a.openURL(p.Film); err == nil {
				l.player = player.SetLoop(true).SetMuted(false)
			}
		}
	}
	if l.player != nil && l.player.Err() != nil {
		log.Printf("trie: the film %s does not play: %v", p.Film, l.player.Err())
		l.player.Close()
		l.player = nil
	}
	if l.player == nil {
		return p.View(c.Key(key))
	}
	// The player takes its first picture only while its Video shows, and draws nothing before it: the poster stays
	// under it. Until the film plays, and while it waits for more of itself, the loading mark in its round mark says a
	// film is coming.
	box := ui.Box(c.Key(key)).ClipX().ClipY()
	waiting := box.AnimateTo("waiting", map[bool]float32{true: 1, false: 0}[!l.player.Ready() || l.player.Buffering()], a.ease(motion.FadeIn))
	return box.Children(func() {
		p.View(c).Absolute().Fill()
		ui.Video(c, l.player).Absolute().Fill()
		if waiting > 0.001 {
			ui.Box(c).Absolute().Fill().Center().IgnoreInput(true).Children(func() {
				filmMark(c).Opacity(waiting).Children(func() { a.loading(c, 20) })
			})
		}
	})
}

// filmMark is the round mark over a film's picture: its play mark on a work page, the loading mark while a film waits.
func filmMark(c *ui.Context) ui.Element {
	return ui.Box(c).Size(48, 48).Radius(24).Center().TextColor(theme.Text).Background(theme.Scrim).InsetShadow(0, 0, 0, 1, theme.Line).
		Shadow(0, 0, 0, 1, theme.ShadowEdge).Shadow(0, 12, 32, 0, theme.ShadowFloat)
}

// largeFilm is the film the viewer plays, for the viewer's opening run.
type largeFilm struct {
	src    string
	run    int
	player *ui.VideoPlayer
}

// close lets the film go.
func (l *largeFilm) close() {
	if l.player != nil {
		l.player.Close()
	}
	l.player, l.src = nil, ""
}
