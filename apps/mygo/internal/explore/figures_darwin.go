package explore

import (
	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo"
)

// dark draws win in the dark appearance, which its page takes for prefers-color-scheme: dark, as the reader is.
func dark(win *mygo.Window) {
	mygo.RunOnMain(func() {
		w := objc.ID(win.NativeHandle())
		if w == 0 {
			return
		}
		cname := []byte("NSAppearanceNameDarkAqua\x00")
		name := objc.ID(objc.GetClass("NSString")).Send(objc.RegisterName("stringWithUTF8String:"), &cname[0])
		appearance := objc.ID(objc.GetClass("NSAppearance")).Send(objc.RegisterName("appearanceNamed:"), name)
		if appearance != 0 {
			w.Send(objc.RegisterName("setAppearance:"), appearance)
		}
	})
}
