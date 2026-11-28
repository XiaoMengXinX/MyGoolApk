//go:build android

package app

import (
	"context"
	"os/exec"
	"strings"
	"sync"
	"time"
)

var systemVersion = sync.OnceValue(func() string {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	release, err := exec.CommandContext(ctx, "/system/bin/getprop", "ro.build.version.release").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(release))
})
