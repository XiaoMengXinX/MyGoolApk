//go:build darwin || ios

package app

import (
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

var uikitHDRDecoder = sync.OnceValue(func() func(objc.ID) objc.ID {
	io, err := purego.Dlopen("/System/Library/Frameworks/ImageIO.framework/ImageIO", purego.RTLD_LAZY|purego.RTLD_LOCAL)
	if err != nil {
		panic(err)
	}
	cf, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_LAZY|purego.RTLD_LOCAL)
	if err != nil {
		panic(err)
	}
	var createSource func(objc.ID, objc.ID) objc.ID
	var createImage func(objc.ID, uintptr, objc.ID) objc.ID
	var copyProperties func(objc.ID, uintptr, objc.ID) objc.ID
	var release func(objc.ID)
	purego.RegisterLibFunc(&createSource, io, "CGImageSourceCreateWithURL")
	purego.RegisterLibFunc(&createImage, io, "CGImageSourceCreateImageAtIndex")
	purego.RegisterLibFunc(&copyProperties, io, "CGImageSourceCopyPropertiesAtIndex")
	purego.RegisterLibFunc(&release, cf, "CFRelease")

	constant := func(name string) objc.ID {
		addr, err := purego.Dlsym(io, name)
		if err != nil {
			panic(err)
		}
		return **(**objc.ID)(unsafe.Pointer(&addr))
	}
	options := objc.ID(objc.GetClass("NSDictionary")).Send(objc.RegisterName("dictionaryWithObject:forKey:"),
		constant("kCGImageSourceDecodeToHDR"), constant("kCGImageSourceDecodeRequest"))
	options.Send(objc.RegisterName("retain"))
	orientationKey := constant("kCGImagePropertyOrientation")
	return func(url objc.ID) objc.ID {
		source := createSource(url, 0)
		if source == 0 {
			return 0
		}
		defer release(source)

		image := createImage(source, 0, options)
		if image == 0 {
			return 0
		}
		defer release(image)
		properties := copyProperties(source, 0, 0)
		value := properties.Send(objc.RegisterName("objectForKey:"), orientationKey)
		orientation := objc.Send[int](value, objc.RegisterName("integerValue"))
		properties.Send(objc.RegisterName("release"))
		// EXIF orientation to UIImageOrientation.
		orientations := [...]int{0, 0, 4, 1, 5, 6, 3, 7, 2}
		upright := 0
		if orientation > 0 && orientation < len(orientations) {
			upright = orientations[orientation]
		}
		return objc.ID(objc.GetClass("UIImage")).Send(objc.RegisterName("imageWithCGImage:scale:orientation:"), image, float64(1), upright)
	}
})
