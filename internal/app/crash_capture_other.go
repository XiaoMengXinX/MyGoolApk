//go:build !android && !ios

package app

import "github.com/nsgo-dev/nsgo/core"

func startMobileCrashCapture(*core.Scope) {}
