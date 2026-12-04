//go:build android || ios

package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"syscall"

	"github.com/nsgo-dev/nsgo/core"

	"app/internal/diaglog"
)

func startMobileCrashCapture(cx *core.Scope) {
	if cx.LogsDir() == "" {
		return
	}
	stop, err := captureMobileGoCrashes(cx.LogsDir(), core.App())
	if err != nil {
		diaglog.Warnf("diaglog: set up Go crash capture: %v", err)
		return
	}
	cx.Cleanup(stop)
}

// NSGo's desktop host captures fatal Go output. The mobile host is embedded,
// so register the same report format here. CrashReports skips locked files.
func captureMobileGoCrashes(logs string, app core.AppInfo) (stop func(), err error) {
	dir := filepath.Join(logs, "crashes")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	f, err := os.CreateTemp(dir, "report-*.log")
	if err != nil {
		return nil, err
	}
	discard := func() {
		os.Remove(f.Name())
		f.Close()
	}
	defer func() {
		if err != nil {
			discard()
		}
	}()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return nil, err
	}
	header := map[string]string{"platform": runtime.GOOS, "kind": "go", "version": app.Version, "build": app.Build}
	if err := json.NewEncoder(f).Encode(header); err != nil {
		return nil, err
	}
	if err := debug.SetCrashOutput(f, debug.CrashOptions{}); err != nil {
		return nil, err
	}
	return func() {
		debug.SetCrashOutput(nil, debug.CrashOptions{})
		discard()
	}, nil
}
