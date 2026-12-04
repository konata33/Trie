package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"trie/internal/motion"
)

// A gallery's card turned to another work while pointed at shows that work as Explore is left (DESIGN.md The
// Leaving Page Rule), the pointer gone with the page; on the page itself, the pointer leaving turns it back to the
// first.
func TestExploreCardLeftKeepsItsWork(t *testing.T) {
	for _, leaving := range []bool{true, false} {
		a, _, _ := fixApp(t, fixGallery(2), page{kind: "explore"})
		for _, w := range a.ex.works {
			a.ex.pics[workKey(w)] = fixPicture()
		}
		tt := ui.NewTester(func(c *ui.Context) { a.siteCard(c, &a.ex.entries[0], 400, 250, false) }, 600, 400)
		tt.SetScale(.25)
		tt.Frame()
		tt.Move(160, 155)
		tt.Advance(pickTurn + motion.PictureIn + motion.FadeOut)
		if _, ok := tt.AccessByRole(ui.RoleButton, "Work2"); !ok {
			t.Fatal("pointed at, the card did not turn")
		}
		a.ex.leaving = leaving
		tt.Move(590, 390)
		tt.Advance(motion.PictureIn + motion.FadeOut + motion.FadeIn + 50*time.Millisecond)
		_, two := tt.AccessByRole(ui.RoleButton, "Work2")
		_, one := tt.AccessByRole(ui.RoleButton, "Work1")
		switch {
		case leaving && (!two || one):
			t.Error("the page left turned the card back to its first work")
		case !leaving && (two || !one):
			t.Error("the pointer gone, the card did not turn back to its first work")
		}
	}
}
