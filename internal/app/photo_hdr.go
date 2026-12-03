package app

import (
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

func nativeHDRPhoto(file func() string, done func(bool)) core.Node {
	return core.Native{
		Component: hdrPhotoComponent, Style: fillAbs,
		PropsFunc: func() map[string]any { return map[string]any{"path": file()} },
		OnEvent: func(name string, payload any) {
			if name == "decoded" {
				done(payload.(bool))
			}
			if name == "onDecoded" {
				done(payload.([]any)[0].(bool))
			}
		},
		OnError: func(err error) {
			diaglog.Warnf("hdr photo: %v", err)
			done(false)
		},
	}
}
