package reader

import (
	"github.com/egoist/mygo/ui"

	"trie/internal/theme"
)

// Films: a picture of the body that is a film (an img with data-reader-film) shows its poster, or with none its place
// waiting, until the app has its player (Reader.Film); the player plays muted and looping while the film shows, unless
// the desktop asks for less motion.

// A film with neither a size in the article nor a poster takes 16:9 until its first frame tells its own.
const filmW, filmH = 1280, 720

// filmPlayer is the player of b's film to show, asked of the app with whether the film is to play: it shows in the
// reader, as the frame before laid it out, and motion is not reduced. Nil while it is on its way or does not play, and
// for a picture that is not a film.
func (r *Reader) filmPlayer(c *ui.Context, b *block) *ui.VideoPlayer {
	p := b.pic
	if p.film == "" || r.Film == nil {
		return nil
	}
	box := r.filmBox[b]
	if box.H <= 0 {
		c.AnimationFrame() // whether it shows is known once it is laid out
	}
	on := box.H > 0 && box.Y < r.view.Y+r.view.H && box.Y+box.H > r.view.Y
	w, _ := r.fit(p)
	player := r.Film(p.film, w, w*p.h/p.w, on && !c.Preferences().ReduceMotion)
	if player != nil && p.guessed {
		if fw, fh := player.Size(); fw > 0 && fh > 0 {
			p.h = p.w * float32(fh) / float32(fw)
		}
	}
	return player
}

// filmWaiting is the place of a film without a poster until its first frame shows: the app's waiting ground, or the
// surface.
func (r *Reader) filmWaiting(c *ui.Context) ui.Element {
	e := ui.Box(c)
	if r.Waiting != nil {
		r.Waiting(c, e)
	} else {
		e.Background(theme.Surface)
	}
	return e
}
