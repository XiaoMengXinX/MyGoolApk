package app

import (
	"time"

	"github.com/nsgo-dev/nsgo"
	"github.com/nsgo-dev/nsgo/core"

	"app/internal/diaglog"
)

const hdrPhotoComponent = "hdr-photo"

func HDRPhotoComponent() nsgo.Option {
	return nsgo.Component(hdrPhotoComponent, newHDRPhotoView)
}

type androidHDRPhotoView struct{}

func (androidHDRPhotoView) View() any           { return "com.lemonfish.mygoolapk.HDRPhotoView" }
func (androidHDRPhotoView) SetProp(string, any) {}
func (androidHDRPhotoView) Command(string, any) {}
func (androidHDRPhotoView) Close()              {}

func nativeHDRPhoto(file func() string, zoomed func() bool, done func(bool)) core.Node {
	return core.Native{
		Component: hdrPhotoComponent, Style: fillAbs,
		PropsFunc: func() map[string]any { return map[string]any{"path": file(), "fullResolution": zoomed()} },
		OnEvent: func(name string, payload any) {
			if name == "decoded" {
				done(payload.(bool))
			}
			if name == "onDecoded" {
				values := payload.([]any)
				ok := values[0].(bool)
				elapsed := time.Duration(values[4].(float64) * float64(time.Millisecond))
				diaglog.Observe("hdr decode", elapsed, ok)
				if ok {
					diaglog.Debugf("hdr photo: decoded %.0fx%.0f gain_map=%t in %s", values[2], values[3], values[1], elapsed)
				} else {
					diaglog.Warnf("hdr photo: decode failed after %s", elapsed)
				}
				done(ok)
			}
		},
		OnError: func(err error) {
			diaglog.Warnf("hdr photo: %v", err)
			done(false)
		},
	}
}

// nativeHDRSupport is supportsNativeHDR, which tests replace to see the
// settings and badges of a platform that shows HDR photos.
var nativeHDRSupport = supportsNativeHDR
