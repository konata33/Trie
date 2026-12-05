//go:build darwin

package main

import "github.com/ebitengine/purego/objc"

// menuKeyEvent reads the event that invoked the menu item. AppKit consumes
// the accelerator before the window gets a key-down event.
func menuKeyEvent() (byKey, repeated bool) {
	app := objc.ID(objc.GetClass("NSApplication")).Send(objc.RegisterName("sharedApplication"))
	event := app.Send(objc.RegisterName("currentEvent"))
	if event == 0 || event.Send(objc.RegisterName("type")) != 10 { // NSEventTypeKeyDown
		return false, false
	}
	return true, objc.Send[bool](event, objc.RegisterName("isARepeat"))
}
