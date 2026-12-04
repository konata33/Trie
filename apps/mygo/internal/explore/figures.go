package explore

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/jpeg"
	"log"
	"math"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/egoist/mygo"

	"trie/internal/extract"
	"trie/internal/fetch"
	"trie/internal/reading"
)

// Figures: the pictures of the figures an article's page draws with its own elements (extract.Figure), taken in a
// hidden window as first screens are (window): a session of its own that keeps nothing, an untrusted page, no
// permissions, pop-ups, downloads or sound, no requests to private addresses. The page is laid out figureWidth CSS
// pixels wide, about the reading column with room round it, in the dark appearance the reader shows them on, and taken
// at twice the pixels. A figure taller than the window is taken screen by screen and put together; the page's fixed
// and sticky bars are hidden first, so that none is in a screen.

const (
	figureWidth = 720
	// figureTallest is the tallest figure taken, in CSS pixels: a taller one is not a figure to see at once.
	figureTallest = 4000
	figureQuality = 85
)

// figureTurn lets one page's figures be taken at a time: each takes a window with a page in it.
var figureTurn = make(chan struct{}, 1)

// figureRules keep a figures window from loading pictures and films over the network: a figure's own are fetched for
// it (figureScript's eager), and the page's others would only take the network from the read's own downloads of the
// article's pictures, through a slow proxy enough to leave them unsaved.
var figureRules = sync.OnceValues(func() (*mygo.ContentRules, error) {
	return mygo.CompileContentRules("trie-figures", `[{"trigger":{"url-filter":"^https?://","resource-type":["image","media"]},"action":{"type":"block"}}]`)
})

// Figures takes the pictures of the figures of the page at page (reading.Service.Figures); none without Shots.
func (s *Service) Figures(ctx context.Context, page string, figures []extract.Figure, until time.Time) []reading.Shot {
	if s.o.Shots == nil {
		return make([]reading.Shot, len(figures))
	}
	return s.o.Shots.Figures(ctx, page, figures, until)
}

// Figures takes the pictures of the figures of the page at page by until, one Shot each in order, an empty one for a
// figure not taken: the page could not be loaded, the figure is not on it or is taller than figureTallest, or time ran
// out. Stop gives them up.
func (s *Shots) Figures(ctx context.Context, page string, figures []extract.Figure, until time.Time) (shots []reading.Shot) {
	shots = make([]reading.Shot, len(figures))
	ctx, cancel := context.WithDeadline(ctx, until)
	defer cancel()
	go func() {
		select {
		case <-s.stop:
			cancel()
		case <-ctx.Done():
		}
	}()
	defer func() {
		if err := recover(); err != nil {
			log.Printf("explore: taking the figures of %s: %v", page, err)
		}
	}()
	select {
	case figureTurn <- struct{}{}:
		defer func() { <-figureTurn }()
	case <-ctx.Done():
		return shots
	}
	u, err := fetch.PublicURL(page)
	if err != nil || !resolvesPublic(ctx, u.Hostname()) {
		return shots
	}
	rules, err := privateRules()
	pictures, perr := figureRules()
	if err = cmp.Or(err, perr); err != nil {
		log.Printf("explore: no figures: %v", err)
		return shots
	}
	at, height := figurePlace(mygo.Screen.Displays())
	o := hiddenWindow(rules, at, int(math.Ceil(figureWidth*at.zoom)), height)
	// A page whose script draws a figure loads what it draws with as it likes; the others load no pictures or films of
	// their own (figureRules).
	if !slices.ContainsFunc(figures, func(f extract.Figure) bool { return f.Wait }) {
		o.Page.ContentRules = append(o.Page.ContentRules, pictures)
	}
	win := guarded(mygo.NewWindow(o))
	defer closeShot(win)
	dark(win)
	p := win.Page()
	var mu sync.Mutex
	title := ""
	p.OnPageTitleUpdated(func(e *mygo.TitleEvent) {
		mu.Lock()
		title = e.Title
		mu.Unlock()
	})
	ready, failed := make(chan struct{}, 1), make(chan struct{}, 1)
	p.OnDOMReady(func() {
		select {
		case ready <- struct{}{}:
		default:
		}
	})
	p.OnDidFailLoad(func(*mygo.LoadError) {
		select {
		case failed <- struct{}{}:
		default:
		}
	})
	if p.LoadURL(u.Href()) != nil {
		return shots
	}
	// The figures are taken once the page's document is read and its scripts have run (DOMContentLoaded), which put
	// its figures together again; not once it finishes loading, which its pictures and films may keep it from for long.
	// A page whose scripts are still coming in after twelve seconds is taken as its document shows it.
	select {
	case <-ready:
	case <-failed:
		return shots
	case <-time.After(12 * time.Second):
		ask, done := context.WithTimeout(ctx, 2*time.Second)
		read, _ := evalAs[bool](ask, p, `return /^https?:$/.test(location.protocol) && document.readyState !== 'loading'`)
		done()
		if !read {
			return shots
		}
	case <-ctx.Done():
		return shots
	}
	// The page's script puts its parts together; the figures' pictures start coming in, all of them at once.
	select {
	case <-time.After(800 * time.Millisecond):
	case <-ctx.Done():
		return shots
	}
	if call, err := json.Marshal(figures); err == nil {
		evalAs[bool](ctx, p, figureScript+"warm("+string(call)+"); return true")
	}
	mu.Lock()
	t := title
	mu.Unlock()
	if win.IsDestroyed() || botCheck.MatchString(t) || errorPage.MatchString(t) {
		return shots
	}
	for i, f := range figures {
		if ctx.Err() != nil || win.IsDestroyed() {
			break
		}
		img, w, h, err := takeFigure(ctx, win, f)
		if err != nil {
			log.Printf("explore: taking figure %d of %s: %v", i+1, page, err)
			continue
		}
		var buf bytes.Buffer
		if jpeg.Encode(&buf, img, &jpeg.Options{Quality: figureQuality}) == nil {
			shots[i] = reading.Shot{JPEG: buf.Bytes(), Width: w, Height: h}
		}
	}
	return shots
}

// figurePlace is where a figures window goes and how tall it is, in points: on the display that draws finest, its
// page figureWidth CSS pixels wide at twice the pixels, or as many as fit, and as tall as the display's work area.
func figurePlace(displays []mygo.Display) (place, int) {
	area, scale := finestArea(displays)
	zoom := max(1, 2/scale)
	height := 900 * zoom
	if area.Width > 2 && area.Height > 2 {
		zoom = min(zoom, float64(area.Width-2)/figureWidth)
		height = float64(area.Height - 2)
	}
	return place{area.X + 1, area.Y + 1, zoom}, int(height)
}

// figureBox is where a figure is, in CSS pixels: from the top of the page and the left of the window; and the width of
// the window's page (vw), and the size of what it shows of the page, its scroll bars left out (cw, ch).
type figureBox struct {
	Found bool `json:"found"`
	// Seen is the start of the words of each element the figure is not found among, and Page the page's state, for the
	// log.
	Seen   []string `json:"seen,omitempty"`
	Page   string   `json:"page,omitempty"`
	Top    float64  `json:"top"`
	Left   float64  `json:"left"`
	Width  float64  `json:"width"`
	Height float64  `json:"height"`
	VW     float64  `json:"vw"`
	CW     float64  `json:"cw"`
	CH     float64  `json:"ch"`
}

// takeFigure is the picture of f as win's page shows it, and its size in CSS pixels; taken screen by screen when it is
// taller than the window. What of it is past the window's sides is left out.
func takeFigure(ctx context.Context, win *mygo.Window, f extract.Figure) (image.Image, int, int, error) {
	p := win.Page()
	call, err := json.Marshal(f)
	if err != nil {
		return nil, 0, 0, err
	}
	b, err := evalAs[figureBox](ctx, p, figureScript+"return await prepare("+string(call)+")")
	if err == nil && !b.Found && b.Page == "" {
		// No answer, as from a page whose script put it together again meanwhile: asked once more.
		b, err = evalAs[figureBox](ctx, p, figureScript+"return await prepare("+string(call)+")")
	}
	switch {
	case err != nil:
		return nil, 0, 0, err
	case !b.Found:
		return nil, 0, 0, fmt.Errorf("%q is not on the page (%s), among %q", f.Text, b.Page, b.Seen)
	case b.Height > figureTallest:
		return nil, 0, 0, errors.New("taller than " + strconv.Itoa(figureTallest))
	}
	left := max(0, b.Left)
	width := min(b.Left+b.Width, b.CW) - left
	if width < 1 || b.Height < 1 || b.CH < 1 || b.VW < 1 {
		return nil, 0, 0, errors.New("no room")
	}
	var out *image.RGBA
	k := 0.0 // pixels a CSS pixel
	px := func(v float64) int { return int(math.Round(v * k)) }
	for y := b.Top; y < b.Top+b.Height; {
		at, err := evalAs[float64](ctx, p, figureScript+"return await scrollTo("+strconv.FormatFloat(y, 'f', 1, 64)+")")
		if err != nil {
			return nil, 0, 0, err
		}
		img, err := snapshot(win)
		if err != nil {
			return nil, 0, 0, err
		}
		if out == nil {
			k = float64(img.Bounds().Dx()) / b.VW
			out = image.NewRGBA(image.Rect(0, 0, px(width), px(b.Height)))
		}
		// The part of the figure the window shows, from where it shows it to where it goes in the picture.
		from, to := max(y, at), min(b.Top+b.Height, at+b.CH)
		if to <= from {
			break
		}
		src := image.Rect(px(left), px(from-at), px(left+width), px(to-at)).Add(img.Bounds().Min).Intersect(img.Bounds())
		dst := image.Pt(0, px(from-b.Top))
		draw.Draw(out, image.Rectangle{Min: dst, Max: dst.Add(src.Size())}, img, src.Min, draw.Src)
		y = to
	}
	if out == nil {
		return nil, 0, 0, errors.New("not taken")
	}
	return out, int(math.Round(width)), int(math.Round(b.Height)), nil
}

// evalAs is the page's answer to code as T, matched by the names its json tags give, given up when ctx ends.
func evalAs[T any](ctx context.Context, p *mygo.Page, code string) (T, error) {
	var v T
	raw, err := p.EvalContext(ctx, code)
	if err != nil {
		return v, err
	}
	data, err := json.Marshal(raw)
	if err != nil {
		return v, err
	}
	err = json.Unmarshal(data, &v)
	return v, err
}

// figureScript is what a figure is taken with in its page. prepare finds a figure (extract.Figure: a figure the page's
// script fills is waited for), hides the page's fixed and sticky bars, brings it to the top of the window with its
// pictures and the page's fonts in and what animates in as it comes into view finished, and tells where it is
// (figureBox). scrollTo scrolls the page to y, finishes what that brings in, and tells where it scrolled to.
const figureScript = `
const sleep = ms => new Promise(r => setTimeout(r, ms))
const finish = () => {
  for (const a of document.getAnimations()) {
    try { if (a.effect && a.effect.getComputedTiming().endTime !== Infinity) a.finish() } catch (e) {}
  }
}
const words = el => (el.textContent || '').replace(/\s+/g, '')
// The figure whose words start as f's, else, its words changed as the page's script put it together again, the one
// whose words start as its first twenty do.
const find = f => {
  const all = [...document.querySelectorAll(f.css)]
  if (!f.text) return all[f.nth || 0] || null
  for (const start of [f.text, Array.from(f.text).slice(0, 20).join('')]) {
    const el = all.filter(el => words(el).startsWith(start))[f.nth || 0]
    if (el) return el
  }
  return null
}
const hide = target => {
  for (const el of document.querySelectorAll('[data-trie-hidden]'))
    if (el.contains(target) || target.contains(el)) {
      el.style.setProperty('visibility', el.dataset.trieHidden)
      delete el.dataset.trieHidden
    }
  for (const el of document.body.querySelectorAll('*')) {
    if (el.contains(target) || target.contains(el) || 'trieHidden' in el.dataset) continue
    const at = getComputedStyle(el).position
    if (at === 'fixed' || at === 'sticky') {
      el.dataset.trieHidden = el.style.visibility
      el.style.setProperty('visibility', 'hidden', 'important')
    }
  }
}
// A figure's pictures, which the window does not load (figureRules) or loads after the page's scripts, styles and
// fonts, a few at a time, are fetched as a script's requests are, once each, and shown from what they bring.
const blobOf = src => {
  const got = window.__trieFigurePictures || (window.__trieFigurePictures = new Map())
  if (!got.has(src)) got.set(src, fetch(src).then(r => r.ok ? r.blob() : null).then(b => b && URL.createObjectURL(b)).catch(() => null))
  return got.get(src)
}
const shows = url => new Promise(done => {
  const img = new Image()
  img.onload = () => done(true)
  img.onerror = () => done(false)
  img.src = url
})
// eager brings in el's pictures: its img elements', and those its styles paint with (backgrounds, masks).
const eager = el => {
  const work = []
  for (const img of el.querySelectorAll('img')) {
    img.loading = 'eager'
    const src = img.currentSrc || img.src
    if (img.complete && img.naturalWidth || !/^https?:/.test(src)) continue
    work.push(blobOf(src).then(async url => {
      if (!url || !(await shows(url)) || img.complete && img.naturalWidth) return
      if (img.parentElement && img.parentElement.tagName === 'PICTURE')
        for (const source of img.parentElement.querySelectorAll('source')) source.remove()
      img.removeAttribute('srcset')
      img.src = url
      await img.decode().catch(() => {})
    }))
  }
  for (const e of [el, ...el.querySelectorAll('*')]) {
    const style = getComputedStyle(e)
    for (const prop of ['background-image', 'mask-image', '-webkit-mask-image']) {
      const value = style.getPropertyValue(prop)
      const urls = [...value.matchAll(/url\("?(https?:[^")]+)"?\)/g)].map(m => m[1])
      if (!urls.length) continue
      work.push(Promise.all(urls.map(blobOf)).then(blobs => {
        let next = value
        urls.forEach((u, i) => { if (blobs[i]) next = next.split(u).join(blobs[i]) })
        if (next !== value) e.style.setProperty(prop, next, 'important')
      }))
    }
  }
  return Promise.allSettled(work)
}
const warm = figures => {
  for (const f of figures) {
    const el = find(f)
    if (el) eager(el)
  }
}
const prepare = async f => {
  // A page's script may put a figure together again as it starts, or late, its own script still coming in.
  let el = find(f)
  for (let i = 0; i < 80; i++) {
    const r = el && el.getBoundingClientRect()
    if (r && r.height > 24 && (!f.wait || (el.innerText || '').trim() || el.querySelector('canvas, svg, img, video'))) break
    await sleep(100)
    el = find(f)
  }
  if (!el) return { found: false, seen: [...document.querySelectorAll(f.css)].map(el => Array.from(words(el)).slice(0, 20).join('')),
    page: [document.readyState, location.href, window.__trieFigurePictures ? 'warmed' : 'not warmed'].join(' ') }
  hide(el)
  el.scrollIntoView({ block: 'start', inline: 'nearest', behavior: 'instant' })
  await Promise.race([eager(el), sleep(8000)])
  for (let i = 0; i < 60; i++) {
    await sleep(100)
    finish()
    if (i >= 2 && document.fonts.status === 'loaded' && [...el.querySelectorAll('img')].every(img => img.complete) &&
      [...document.querySelectorAll('link[rel="stylesheet"]')].every(link => link.sheet)) break
  }
  const r = el.getBoundingClientRect(), root = document.documentElement
  return { found: r.width > 0 && r.height > 0, top: r.top + scrollY, left: r.left, width: r.width, height: r.height,
    vw: innerWidth, cw: root.clientWidth, ch: root.clientHeight }
}
const scrollTo = async y => {
  window.scrollTo({ top: y, left: 0, behavior: 'instant' })
  for (let i = 0; i < 3; i++) {
    await sleep(60)
    finish()
  }
  return scrollY
}
`
