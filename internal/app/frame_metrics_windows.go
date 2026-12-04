//go:build windows

package app

import (
	"encoding/binary"
	"math"
	"sync"
	"time"
	"unsafe"

	"github.com/nsgo-dev/nsgo/core"
	"golang.org/x/sys/windows"

	"app/internal/diaglog"
)

var (
	dwmAPI                      = windows.NewLazySystemDLL("dwmapi.dll")
	dwmGetCompositionTimingInfo = dwmAPI.NewProc("DwmGetCompositionTimingInfo")
)

type dwmSnapshot struct {
	refreshHz int
	displayed uint64
	dropped   uint64
	missed    uint64
	late      uint64
}

// readDWMTiming queries Windows DWM desktop composition counters.
// DWM_TIMING_INFO is 1-byte packed (292 bytes total) on both x64 and arm64.
func readDWMTiming() (dwmSnapshot, bool) {
	if err := dwmGetCompositionTimingInfo.Find(); err != nil {
		return dwmSnapshot{}, false
	}
	var info [292]byte
	binary.LittleEndian.PutUint32(info[0:4], uint32(len(info)))
	hr, _, _ := dwmGetCompositionTimingInfo.Call(0, uintptr(unsafe.Pointer(&info[0])))
	if int32(hr) < 0 {
		return dwmSnapshot{}, false
	}
	var hz int
	num := binary.LittleEndian.Uint32(info[4:8])
	den := binary.LittleEndian.Uint32(info[8:12])
	if num > 0 && den > 0 {
		hz = int(math.Round(float64(num) / float64(den)))
	}
	return dwmSnapshot{
		refreshHz: hz,
		late:      binary.LittleEndian.Uint64(info[112:120]),
		displayed: binary.LittleEndian.Uint64(info[180:188]),
		dropped:   binary.LittleEndian.Uint64(info[212:220]),
		missed:    binary.LittleEndian.Uint64(info[220:228]),
	}, true
}

func subCounter(cur, prev uint64) uint64 {
	if cur >= prev {
		return cur - prev
	}
	return 0
}

func startPlatformFrameMonitor(cx *core.Scope, _ time.Duration) (stop func(), sample func()) {
	if cx.Env().OS() != core.OSWindows {
		return nil, nil
	}
	var (
		mu      sync.Mutex
		hasPrev bool
		prev    dwmSnapshot
	)
	if s, ok := readDWMTiming(); ok {
		prev, hasPrev = s, true
	}
	return func() {}, func() {
		cur, ok := readDWMTiming()
		if !ok {
			return
		}
		mu.Lock()
		was := hasPrev
		last := prev
		prev, hasPrev = cur, true
		mu.Unlock()
		if !was {
			return
		}
		diaglog.ObserveDWM(diaglog.DWMDelta{
			RefreshHz: cur.refreshHz,
			Displayed: subCounter(cur.displayed, last.displayed),
			Dropped:   subCounter(cur.dropped, last.dropped),
			Missed:    subCounter(cur.missed, last.missed),
			Late:      subCounter(cur.late, last.late),
		})
	}
}

func updatePlatformFrameBudget(time.Duration) {}
