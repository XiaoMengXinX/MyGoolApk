//go:build !ios

package app

import "github.com/nsgo-dev/nsgo/core"

func newAppleDraftCamera(*core.NativeContext) core.NativeComponent { return nil }
