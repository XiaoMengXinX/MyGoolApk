package main

import (
	"github.com/ebitengine/purego/objc"
	"github.com/nsgo-dev/nsgo/apple"
)

func init() {
	sel := objc.RegisterName
	center := objc.ID(objc.GetClass("NSNotificationCenter")).Send(sel("defaultCenter"))
	name := objc.ID(objc.GetClass("NSString")).Send(sel("stringWithUTF8String:"), "UIWindowDidBecomeVisibleNotification")
	queue := objc.ID(objc.GetClass("NSOperationQueue")).Send(sel("mainQueue"))
	fillWindow := apple.NewBlock(func(_ objc.Block, note objc.ID) {
		window := note.Send(sel("object"))
		controller := window.Send(sel("rootViewController"))
		if !objc.Send[bool](controller, sel("isKindOfClass:"), objc.GetClass("NsgoViewController")) {
			return
		}
		// The scene is visible before Go mounts the first opaque page.
		color := objc.ID(objc.GetClass("UIColor")).Send(sel("systemBackgroundColor"))
		window.Send(sel("setBackgroundColor:"), color)
		controller.Send(sel("view")).Send(sel("setBackgroundColor:"), color)
	})
	center.Send(sel("addObserverForName:object:queue:usingBlock:"), name, objc.ID(0), queue, fillWindow)
	fillWindow.Release()
}
