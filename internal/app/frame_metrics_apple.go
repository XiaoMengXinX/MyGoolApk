//go:build darwin || ios

package app

import (
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/nsgo-dev/nsgo/core"

	"app/internal/diaglog"
)

const (
	cfRunLoopBeforeTimers  uintptr = 1 << 1
	cfRunLoopBeforeSources uintptr = 1 << 2
	cfRunLoopBeforeWaiting uintptr = 1 << 5
	cfRunLoopAfterWaiting  uintptr = 1 << 6
	cfRunLoopExit          uintptr = 1 << 7

	cfRunLoopObserved = cfRunLoopBeforeTimers | cfRunLoopBeforeSources |
		cfRunLoopBeforeWaiting | cfRunLoopAfterWaiting | cfRunLoopExit
)

// runLoopTracker measures the active work duration of each main-thread
// CFRunLoop turn without scheduling any timers or display links.
type runLoopTracker struct {
	busy  bool
	start time.Duration
}

func (t *runLoopTracker) onActivity(activity uintptr, now time.Duration) (time.Duration, bool) {
	switch activity {
	case cfRunLoopAfterWaiting, cfRunLoopBeforeTimers, cfRunLoopBeforeSources:
		if !t.busy {
			t.busy = true
			t.start = now
		}
	case cfRunLoopBeforeWaiting, cfRunLoopExit:
		if t.busy {
			t.busy = false
			if now >= t.start {
				return now - t.start, true
			}
		}
	}
	return 0, false
}

var appleRunLoop struct {
	once sync.Once
	ok   bool

	mainQueue   uintptr
	commonModes uintptr

	cfRunLoopGetMain            func() uintptr
	cfRunLoopObserverCreate     func(allocator, activities uintptr, repeats uint8, order int64, callout, ctx uintptr) uintptr
	cfRunLoopAddObserver        func(rl, observer, mode uintptr)
	cfRunLoopRemoveObserver     func(rl, observer, mode uintptr)
	cfRunLoopObserverInvalidate func(observer uintptr)
	cfRelease                   func(ref uintptr)
	dispatchAsyncF              func(queue, ctx, work uintptr)

	cbObserver  uintptr
	cbInstall   uintptr
	cbUninstall uintptr

	epoch    time.Time
	active   atomic.Bool
	budgetNs atomic.Int64

	// Touched only on the OS main thread via dispatch_async_f and callbacks.
	observer uintptr
	tracker  runLoopTracker
}

func initAppleRunLoop() bool {
	a := &appleRunLoop
	a.once.Do(func() {
		a.epoch = time.Now()
		libSys, err := purego.Dlopen("/usr/lib/libSystem.B.dylib", purego.RTLD_LAZY|purego.RTLD_LOCAL)
		if err != nil {
			return
		}
		mainQ, err := purego.Dlsym(libSys, "_dispatch_main_q")
		if err != nil {
			return
		}
		cf, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_LAZY|purego.RTLD_LOCAL)
		if err != nil {
			return
		}
		modesSym, err := purego.Dlsym(cf, "kCFRunLoopCommonModes")
		if err != nil {
			return
		}
		// kCFRunLoopCommonModes is an exported CFStringRef global variable.
		a.commonModes = **(**uintptr)(unsafe.Pointer(&modesSym))
		if a.commonModes == 0 {
			return
		}
		a.mainQueue = mainQ
		purego.RegisterLibFunc(&a.dispatchAsyncF, libSys, "dispatch_async_f")
		purego.RegisterLibFunc(&a.cfRunLoopGetMain, cf, "CFRunLoopGetMain")
		purego.RegisterLibFunc(&a.cfRunLoopObserverCreate, cf, "CFRunLoopObserverCreate")
		purego.RegisterLibFunc(&a.cfRunLoopAddObserver, cf, "CFRunLoopAddObserver")
		purego.RegisterLibFunc(&a.cfRunLoopRemoveObserver, cf, "CFRunLoopRemoveObserver")
		purego.RegisterLibFunc(&a.cfRunLoopObserverInvalidate, cf, "CFRunLoopObserverInvalidate")
		purego.RegisterLibFunc(&a.cfRelease, cf, "CFRelease")

		a.cbObserver = purego.NewCallback(func(_, activity, _ uintptr) {
			if !a.active.Load() {
				a.tracker.busy = false
				return
			}
			if work, ok := a.tracker.onActivity(activity, time.Since(a.epoch)); ok {
				diaglog.ObserveMainLoop(work, time.Duration(a.budgetNs.Load()))
			}
		})
		a.cbInstall = purego.NewCallback(func(uintptr) {
			if !a.active.Load() || a.observer != 0 {
				return
			}
			obs := a.cfRunLoopObserverCreate(0, cfRunLoopObserved, 1, 0, a.cbObserver, 0)
			if obs == 0 {
				return
			}
			a.tracker.busy = false
			a.cfRunLoopAddObserver(a.cfRunLoopGetMain(), obs, a.commonModes)
			a.observer = obs
		})
		a.cbUninstall = purego.NewCallback(func(uintptr) {
			if a.active.Load() || a.observer == 0 {
				return
			}
			obs := a.observer
			a.observer = 0
			a.tracker.busy = false
			a.cfRunLoopRemoveObserver(a.cfRunLoopGetMain(), obs, a.commonModes)
			a.cfRunLoopObserverInvalidate(obs)
			a.cfRelease(obs)
		})
		a.ok = true
	})
	return a.ok
}

func startPlatformFrameMonitor(cx *core.Scope, budget time.Duration) (stop func(), sample func()) {
	if os := cx.Env().OS(); os != core.OSIOS && os != core.OSMacOS {
		return nil, nil
	}
	if !initAppleRunLoop() {
		return nil, nil
	}
	a := &appleRunLoop
	a.budgetNs.Store(int64(budget))
	a.active.Store(true)
	a.dispatchAsyncF(a.mainQueue, 0, a.cbInstall)
	return func() {
		a.active.Store(false)
		a.dispatchAsyncF(a.mainQueue, 0, a.cbUninstall)
	}, nil
}

func updatePlatformFrameBudget(budget time.Duration) {
	appleRunLoop.budgetNs.Store(int64(budget))
}
