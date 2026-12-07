//go:build !darwin

package app

import "github.com/nsgo-dev/nsgo/core"

func newFollowGlass(*core.NativeContext) core.NativeComponent { return nil }
