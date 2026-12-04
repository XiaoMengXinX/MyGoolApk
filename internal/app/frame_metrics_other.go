//go:build !darwin && !ios && !windows

package app

import (
	"time"

	"github.com/nsgo-dev/nsgo/core"
)

func startPlatformFrameMonitor(*core.Scope, time.Duration) (stop func(), sample func()) {
	return nil, nil
}

func updatePlatformFrameBudget(time.Duration) {}
