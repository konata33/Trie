package app

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"trie/internal/library"
	"trie/internal/locales"
	"trie/internal/motion"
	"trie/internal/subscription"
	"trie/internal/theme"
)

// subscribeForm is 订阅一个博客: an address, read
// (识别) into a preview, then saved (确认订阅).
type subscribeForm struct {
	url     string
	preview *subscription.Preview
	working string // "preview" or "save"
	err     string
	gen     int
}

// blocking reports a form that is saving: Esc and the shade wait.
func (f *subscribeForm) blocking() bool { return f.working == "save" }

func (a *App) subscribeView(c *ui.Context, f *subscribeForm) {
	svc := a.opt.Subscriptions
	var existing *library.Source
	if f.preview != nil && f.preview.ExistingSourceID != nil {
		existing = a.source(*f.preview.ExistingSourceID)
	}
	discover := func() {
		if f.working != "" || strings.TrimSpace(f.url) == "" || svc == nil {
			return
		}
		f.gen++
		gen, url := f.gen, f.url
		f.working, f.preview, f.err = "preview", nil, ""
		a.said = append(a.said, locales.SubscribeReading())
		a.do(func() func() {
			p, err := svc.Preview(bg, url)
			return func() {
				if gen != f.gen {
					return
				}
				f.working = ""
				if err != nil {
					f.err = said(err, locales.SubscribeCantRead())
					return
				}
				f.preview = &p
			}
		})
	}
	confirm := func() {
		if f.preview == nil || f.working != "" || svc == nil {
			return
		}
		f.working, f.err = "save", ""
		token := f.preview.Token
		a.do(func() func() {
			res, err := svc.Add(token, true)
			return func() {
				if err != nil {
					f.working, f.err = "", said(err, locales.SubscribeNotSaved())
					return
				}
				a.subscriptionAdded(c, res)
			}
		})
	}
	ui.Column(c.Key("form")).Margin(16, 0, 0, 0).Children(func() {
		ui.Text(c, locales.SubscribeAddress()).FontSize(theme.Label).LineHeight(16.0/12).TextColor(theme.Text2).Margin(0, 0, 8, 0)
		ui.Row(c).AlignItems(ui.Center).Children(func() {
			before := f.url
			// The hint says it is an example, in the muted grey of hints, so the field never looks filled in.
			in := ui.TextInputBase(c.Key("url"), &f.url).Label(locales.SubscribeAddress()).Placeholder(locales.SubscribePlaceholder()).Grow(1).Height(32).Padding(0, 12).
				Radius(6).Background(theme.Field).FontSize(theme.Body).TextColor(theme.Text).PlaceholderColor(theme.Muted).CaretColor(theme.Accent).
				AutoFocus().Disabled(f.working == "save")
			// An error turns the edge danger over FadeIn, as its line opens; cleared, it goes back over FadeOut.
			edge, fade := theme.Line, motion.FadeOut
			if f.err != "" {
				edge, fade = theme.Danger, motion.FadeIn
			}
			in.InsetShadow(0, 0, 0, 1, in.AnimateColor("edge", edge, a.ease(fade)))
			if in.Focused() {
				in.FocusRing(true).FocusRingOffset(-2)
			}
			if f.url != before {
				f.gen++
				f.preview, f.err, f.working = nil, "", ""
			}
			if in.Submitted() {
				discover()
			}
		})
		// The error line opens its own height on the follow spring, as a box grows taller, so the buttons move; its words
		// fade in where they stand as it opens, and out as it closes, as words give way to others (swapWords).
		k := float32(0)
		if f.err != "" {
			k = 1
		}
		slot := ui.Column(c.Key("error")).ClipY()
		var open float32
		if a.kbd || a.still(c) {
			open = slot.Jump("open", k)
		} else {
			open = slot.AnimateTo("open", k, motion.Follow)
		}
		slot.Height(24 * open).Children(func() {
			if f.err != "" {
				ui.Text(c.Key(f.err), f.err).Margin(8, 0, 0, 0).FontSize(theme.Label).LineHeight(16.0 / 12).TextColor(theme.Danger).
					Role(ui.RoleAlert).Transition(a.swapWords(c))
			}
		})
		if p := f.preview; p != nil {
			ui.Scroll(c.Key("preview")).Margin(16, 0, 0, 0).MaxHeight(280).Radius(10).Background(theme.Surface).Scrollbars(false).
				InsetShadow(0, 0, 0, 1, theme.LineSoft).Children(func() {
				ui.Column(c).Padding(16).Children(func() {
					ui.Text(c, p.Title).FontSize(theme.Item).FontWeight(600)
					ui.Column(c).Margin(12, 0, 0, 0).FontSize(theme.Label).LineHeight(1.8).TextColor(theme.Text2).Children(func() {
						ui.Text(c, p.HomeURL)
						ui.Text(c, p.FeedURL).Margin(4, 0, 10, 0)
						count := locales.SubscribeNoArticles()
						if p.ArticleCount > 0 {
							count = locales.SubscribeArticleCount(p.ArticleCount)
						}
						ui.Text(c, count).FontWeight(600)
						if existing != nil {
							ui.Text(c, map[bool]string{true: locales.SubscribeAlreadyFollowing(), false: locales.SubscribeSavedBefore()}[existing.Subscribed])
						}
					})
					for _, t := range p.SampleTitles {
						ui.Row(c.Key(t)).Padding(0, 0, 0, 18).FontSize(theme.Label).LineHeight(1.8).TextColor(theme.Text2).Children(func() {
							ui.Text(c, "•").Absolute().Left(4)
							ui.Text(c, t)
						})
					}
					for _, w := range p.Warnings {
						ui.Text(c.Key(w), w).Margin(0, 0, 16, 0).FontSize(theme.Label).LineHeight(1.75).TextColor(theme.Text2)
					}
				})
			})
		}
		ui.Row(c).Justify(ui.End).Gap(8).Margin(24, 0, 0, 0).Children(func() {
			if a.button(c, locales.CommonCancel(), btnOpt{kind: ghost, disabled: f.working == "save"}).Clicked() {
				a.layers.dialog = nil
			}
			// One main action, at the end: finding the feed, then following it.
			if f.preview == nil {
				if a.button(c, locales.SubscribeFind(), btnOpt{kind: primary, loading: f.working == "preview", disabled: strings.TrimSpace(f.url) == ""}).Clicked() {
					discover()
				}
				return
			}
			label := locales.SubscribeFollow()
			if existing != nil && existing.Subscribed {
				label = locales.SubscribeUpdate()
			}
			if a.button(c, label, btnOpt{kind: primary, loading: f.working == "save"}).Clicked() {
				confirm()
			}
		})
	})
}

// said is the service's own sentence, or the fallback for a bare runtime
// error.
func said(err error, fallback string) string {
	text := err.Error()
	if strings.Contains(text, "Invalid URL") {
		return locales.SubscribeInvalidAddress()
	}
	if text == "" {
		return fallback
	}
	return text
}

// subscriptionAdded takes the new library and goes to the author's page,
// with a notice carrying their face.
func (a *App) subscriptionAdded(c *ui.Context, res library.SubscriptionResult) {
	a.accept(res.Library)
	a.layers.dialog = nil
	a.said = append(a.said, locales.SubscribeSaved(res.ImportedCount, res.UpdatedCount))
	src := a.source(res.SourceID)
	text := locales.NoticeFollowingThisBlog()
	if src != nil {
		text = locales.NoticeFollowing(src.DisplayName)
	}
	a.notify(text, a.iconOf(src), nil)
	if a.writer(res.SourceID) != nil {
		to := page{"author", res.SourceID}
		a.leaveReader(a.page, to) // an article open keeps its place
		a.page, a.from, a.came, a.left = to, []page{{kind: "home"}}, nil, nil
	}
}
