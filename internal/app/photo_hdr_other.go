//go:build !darwin && !ios

package app

import (
	"runtime"

	"github.com/nsgo-dev/nsgo/core"
)

func supportsNativeHDR() bool { return runtime.GOOS == "android" }

func newHDRPhotoView(*core.NativeContext) core.NativeComponent {
	return androidHDRPhotoView{}
}
