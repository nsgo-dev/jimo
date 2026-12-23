//go:build !ios

package main

import (
	"github.com/ebitengine/purego/objc"
	"github.com/nsgo-dev/nsgo/apple"
)

// watchActiveWindow reports the NSWindow that becomes the app's main window.
// Sheets and panels take the keyboard without becoming main.
func watchActiveWindow(became func(window uintptr)) (stop func()) {
	sel := objc.RegisterName
	class := func(name string) objc.ID { return objc.ID(objc.GetClass(name)) }
	var token objc.ID
	apple.OnMain(func() {
		center := class("NSNotificationCenter").Send(sel("defaultCenter"))
		name := class("NSString").Send(sel("stringWithUTF8String:"), "NSWindowDidBecomeMainNotification\x00")
		block := apple.NewBlock(func(_ objc.Block, note objc.ID) { became(uintptr(note.Send(sel("object")))) })
		token = center.Send(sel("addObserverForName:object:queue:usingBlock:"), name, objc.ID(0), objc.ID(0), block)
		token.Send(sel("retain"))
		block.Release()
	})
	return func() {
		apple.OnMain(func() {
			if token != 0 {
				class("NSNotificationCenter").Send(sel("defaultCenter")).Send(sel("removeObserver:"), token)
				token.Send(sel("release"))
				token = 0
			}
		})
	}
}
