//go:build !darwin

package app

import "github.com/nsgo-dev/nsgo/core"

func newTopicSortGlass(*core.NativeContext) core.NativeComponent { return nil }
