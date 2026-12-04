//go:build darwin || ios

package app

import (
	"testing"
	"time"
)

func TestAppleRunLoopTrackerAndSymbols(t *testing.T) {
	var tr runLoopTracker
	if _, ok := tr.onActivity(cfRunLoopBeforeWaiting, 5*time.Millisecond); ok {
		t.Fatal("before-waiting without wake should not emit work")
	}
	if _, ok := tr.onActivity(cfRunLoopAfterWaiting, 10*time.Millisecond); ok {
		t.Fatal("wake should not emit work")
	}
	if _, ok := tr.onActivity(cfRunLoopBeforeSources, 12*time.Millisecond); ok {
		t.Fatal("intermediate source should not reset start")
	}
	work, ok := tr.onActivity(cfRunLoopBeforeWaiting, 24*time.Millisecond)
	if !ok || work != 14*time.Millisecond {
		t.Fatalf("work = (%v, %v), want (14ms, true)", work, ok)
	}
	if _, ok := tr.onActivity(cfRunLoopExit, 30*time.Millisecond); ok {
		t.Fatal("exit while idle should not emit work")
	}

	// Verify CoreFoundation symbols and kCFRunLoopCommonModes resolve on Darwin.
	if !initAppleRunLoop() {
		t.Fatal("initAppleRunLoop() failed on Darwin")
	}
	if appleRunLoop.commonModes == 0 || appleRunLoop.mainQueue == 0 {
		t.Fatalf("unresolved symbols: commonModes=%#x mainQueue=%#x", appleRunLoop.commonModes, appleRunLoop.mainQueue)
	}
}
