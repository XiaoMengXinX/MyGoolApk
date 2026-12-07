//go:build darwin

package app

import (
	"math"
	"sync"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

type applePoint struct{ x, y float64 }
type appleSize struct{ width, height float64 }
type appleRect struct{ x, y, width, height float64 }
type appleAffineTransform struct{ a, b, c, d, tx, ty float64 }
type appleTransform3D struct {
	m11, m12, m13, m14 float64
	m21, m22, m23, m24 float64
	m31, m32, m33, m34 float64
	m41, m42, m43, m44 float64
}
type appleFrameRateRange struct {
	minimum, maximum, preferred float32
}

var appleMotionEpoch = time.Now()

func appleNow() float64 {
	return time.Since(appleMotionEpoch).Seconds()
}

var (
	appleCommonModesOnce sync.Once
	appleCommonModesID   objc.ID
)

func appleCommonModes() objc.ID {
	appleCommonModesOnce.Do(func() {
		lib, err := purego.Dlopen("/System/Library/Frameworks/Foundation.framework/Foundation", purego.RTLD_LAZY)
		if err == nil {
			if sym, err := purego.Dlsym(lib, "NSRunLoopCommonModes"); err == nil && sym != 0 {
				appleCommonModesID = **(**objc.ID)(unsafe.Pointer(&sym))
			}
		}
		if appleCommonModesID == 0 {
			appleCommonModesID = lensString("kCFRunLoopCommonModes")
		}
	})
	return appleCommonModesID
}

func appleTransform3DIdentity() appleTransform3D {
	return appleTransform3D{m11: 1, m22: 1, m33: 1, m44: 1}
}

func appleTransform3DRotateZ(rad float64) appleTransform3D {
	c, s := math.Cos(rad), math.Sin(rad)
	t := appleTransform3DIdentity()
	t.m11, t.m12 = c, s
	t.m21, t.m22 = -s, c
	return t
}

func appleTransform3DScaleTranslate(sx, sy, dx, dy float64) appleTransform3D {
	t := appleTransform3DIdentity()
	t.m11 = sx
	t.m22 = sy
	t.m41 = dx * sx
	t.m42 = dy * sy
	return t
}

func appleNSNumber(v float64) objc.ID {
	return objc.ID(objc.GetClass("NSNumber")).Send(glassSel("numberWithDouble:"), v)
}

func appleNSArray(items ...objc.ID) objc.ID {
	arr := objc.ID(objc.GetClass("NSMutableArray")).Send(glassSel("arrayWithCapacity:"), uint64(len(items)))
	for _, it := range items {
		if it != 0 {
			arr.Send(glassSel("addObject:"), it)
		}
	}
	return arr
}

func appleSetLayerBlur(layer objc.ID, radius float64) {
	if radius < 0.05 {
		layer.Send(glassSel("setFilters:"), objc.ID(0))
		return
	}
	cls := objc.GetClass("CAFilter")
	if cls == 0 {
		return
	}
	filter := objc.ID(cls).Send(glassSel("filterWithType:"), lensString("gaussianBlur"))
	if filter == 0 {
		return
	}
	filter.Send(glassSel("setValue:forKey:"), appleNSNumber(radius), lensString("inputRadius"))
	layer.Send(glassSel("setFilters:"), appleNSArray(filter))
}

func appleCATransactionBegin() {
	tx := objc.ID(objc.GetClass("CATransaction"))
	tx.Send(glassSel("begin"))
	tx.Send(glassSel("setDisableActions:"), true)
}

func appleCATransactionBeginAnimated() {
	tx := objc.ID(objc.GetClass("CATransaction"))
	tx.Send(glassSel("begin"))
	tx.Send(glassSel("setDisableActions:"), false)
}

func appleCATransactionCommit() {
	objc.ID(objc.GetClass("CATransaction")).Send(glassSel("commit"))
}
