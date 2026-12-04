//go:build darwin || ios

package app

import (
	"runtime"

	"github.com/ebitengine/purego/objc"
	"github.com/nsgo-dev/nsgo/core"
)

func hdrViewClass() objc.ID {
	if runtime.GOOS == "ios" {
		return objc.ID(objc.GetClass("UIImageView"))
	}
	return objc.ID(objc.GetClass("NSImageView"))
}

func supportsNativeHDR(*core.Scope) bool {
	return objc.Send[bool](hdrViewClass(), objc.RegisterName("instancesRespondToSelector:"),
		objc.RegisterName("setPreferredImageDynamicRange:"))
}

type appleHDRPhotoView struct {
	cx   *core.NativeContext
	view objc.ID
}

func newHDRPhotoView(cx *core.NativeContext) core.NativeComponent {
	view := hdrViewClass().Send(objc.RegisterName("alloc")).Send(objc.RegisterName("init"))
	if runtime.GOOS == "ios" {
		view.Send(objc.RegisterName("setContentMode:"), 1) // UIViewContentModeScaleAspectFit
	} else {
		view.Send(objc.RegisterName("setImageScaling:"), 3) // NSImageScaleProportionallyUpOrDown
	}
	view.Send(objc.RegisterName("setPreferredImageDynamicRange:"), 2) // High
	return &appleHDRPhotoView{cx: cx, view: view}
}

func (v *appleHDRPhotoView) View() any           { return uintptr(v.view) }
func (v *appleHDRPhotoView) Command(string, any) {}
func (v *appleHDRPhotoView) Close()              { v.view.Send(objc.RegisterName("release")) }

func (v *appleHDRPhotoView) SetProp(name string, value any) {
	if name != "path" {
		return
	}
	path, _ := value.(string)
	if path == "" {
		v.view.Send(objc.RegisterName("setImage:"), objc.ID(0))
		return
	}
	file := objc.ID(objc.GetClass("NSString")).Send(objc.RegisterName("stringWithUTF8String:"), path)
	var image objc.ID
	if runtime.GOOS == "ios" {
		url := objc.ID(objc.GetClass("NSURL")).Send(objc.RegisterName("fileURLWithPath:"), file)
		image = uikitHDRDecoder()(url)
		v.view.Send(objc.RegisterName("setImage:"), image)
	} else {
		image = objc.ID(objc.GetClass("NSImage")).Send(objc.RegisterName("alloc")).
			Send(objc.RegisterName("initByReferencingFile:"), file)
		if !objc.Send[bool](image, objc.RegisterName("isValid")) {
			image.Send(objc.RegisterName("release"))
			image = 0
		}
		v.view.Send(objc.RegisterName("setImage:"), image)
		image.Send(objc.RegisterName("release"))
	}
	v.cx.Emit("decoded", image != 0)
}
