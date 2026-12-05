//go:build !ios

package app

import "github.com/nsgo-dev/nsgo/core"

func newIOSNativeMenu(*core.NativeContext) core.NativeComponent { return nil }
