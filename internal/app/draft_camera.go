package app

import (
	"runtime"

	"github.com/nsgo-dev/nsgo"
	"github.com/nsgo-dev/nsgo/core"
)

const draftCameraComponent = "draft-camera"

func DraftCameraComponent() nsgo.Option {
	if runtime.GOOS == "android" {
		return nsgo.Component(draftCameraComponent, func(*core.NativeContext) core.NativeComponent {
			return androidVideoComponent("DraftCameraView")
		})
	}
	return nsgo.Component(draftCameraComponent, newAppleDraftCamera)
}
