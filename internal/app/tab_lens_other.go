//go:build !darwin

package app

import "github.com/nsgo-dev/nsgo/core"

func newTabLens(*core.NativeContext) core.NativeComponent { return nil }
