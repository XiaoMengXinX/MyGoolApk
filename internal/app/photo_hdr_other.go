//go:build !darwin && !ios

package app

import (
	"runtime"

	"github.com/nsgo-dev/nsgo/core"
)

func supportsNativeHDR(cx *core.Scope) bool {
	return runtime.GOOS == "android" && cx.Env().OSVersion().Major >= 34
}

func newHDRPhotoView(*core.NativeContext) core.NativeComponent {
	return androidHDRPhotoView{}
}
