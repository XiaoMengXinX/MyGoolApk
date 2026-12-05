//go:build !darwin

package app

import "github.com/nsgo-dev/nsgo/core"

func newTintedGlass(*core.NativeContext) core.NativeComponent { return nil }
