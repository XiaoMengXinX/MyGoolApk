package app

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func protoBytes(field int, data string) string {
	b := binary.AppendUvarint(nil, uint64(field)<<3|2)
	return string(binary.AppendUvarint(b, uint64(len(data)))) + data
}

func protoNumber(field int, value uint64) string {
	return string(binary.AppendUvarint(binary.AppendUvarint(nil, uint64(field)<<3), value))
}

func TestNativeCrashReportHoldsTheCrashingThread(t *testing.T) {
	frame := protoNumber(1, 0x1f2e) + protoNumber(3, 7) + protoBytes(4, "SkCanvas::draw") + protoNumber(5, 40) + protoBytes(6, "/system/lib64/libhwui.so") + protoBytes(8, "abcd")
	thread := func(id uint64, name string) string {
		return protoBytes(16, protoNumber(1, id)+protoBytes(2, protoNumber(1, id)+protoBytes(2, name)+protoBytes(3, "register")+protoBytes(4, frame)))
	}
	trace := protoNumber(5, 100) + protoNumber(6, 102) + protoBytes(10, protoNumber(1, 11)+protoBytes(2, "SIGSEGV")+protoNumber(3, 1)+protoBytes(4, "SEGV_MAPERR")+protoNumber(9, 0x10)) +
		protoBytes(14, "aborted") + thread(100, "main") + thread(102, "RenderThread") + protoBytes(18, "log buffer")
	logs := t.TempDir()
	file := filepath.Join(logs, "exit.trace")
	if err := os.WriteFile(file, []byte(trace), 0o600); err != nil {
		t.Fatal(err)
	}
	at := time.UnixMilli(1766000000123)
	if err := keepExit(logs, processExit{Time: at.UnixMilli(), Reason: exitNativeCrash, Trace: file}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Errorf("the trace was left behind: %v", err)
	}
	reports, err := filepath.Glob(filepath.Join(logs, "crashes", "report-*.log"))
	if err != nil || len(reports) != 1 {
		t.Fatalf("reports = %v, %v", reports, err)
	}
	text, err := os.ReadFile(reports[0])
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"kind":"native"`, "reason=native-crash", "signal 11 (SIGSEGV), code 1 (SEGV_MAPERR), fault addr 0x10",
		"abort message: aborted", "thread: RenderThread\n  #00 pc 0000000000001f2e  /system/lib64/libhwui.so (SkCanvas::draw+40) (BuildId: abcd)\n"} {
		if !strings.Contains(string(text), want) {
			t.Errorf("the report lacks %q:\n%s", want, text)
		}
	}
	for _, not := range []string{"thread: main", "log buffer"} {
		if strings.Contains(string(text), not) {
			t.Errorf("the report holds %q:\n%s", not, text)
		}
	}
	if s, err := os.Stat(reports[0]); err != nil || !s.ModTime().Equal(at) {
		t.Errorf("the report is dated %v, %v", s.ModTime(), err)
	}
	if got := tombstoneText([]byte(trace[:len(trace)-60])); !strings.Contains(got, "SIGSEGV") {
		t.Errorf("a cut trace reads %q", got)
	}
}

func TestANRReportHoldsTheMainThread(t *testing.T) {
	const trace = "----- pid 1 -----\nDALVIK THREADS (2):\n\"Signal Catcher\" daemon prio=10\n  at a.b\n\n\"main\" prio=5 tid=1 Blocked\n  at c.d\n  at e.f\n\n\"Other\" prio=5\n  at g.h\n"
	if got, want := anrText([]byte(trace)), "\"main\" prio=5 tid=1 Blocked\n  at c.d\n  at e.f\n"; got != want {
		t.Errorf("main thread = %q, want %q", got, want)
	}
}

// A process that stopped responding and was then force stopped keeps the
// ANR's trace; one that was only force stopped has none.
func TestForceStopReportsOnlyAnEarlierANR(t *testing.T) {
	logs := t.TempDir()
	const userRequested = 10
	if err := keepExit(logs, processExit{Time: 1, Reason: userRequested}); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(logs, "exit.trace")
	if err := os.WriteFile(file, []byte("----- pid 1 -----\n\"main\" prio=5 tid=1 Sleeping\n  at a.b\n\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := keepExit(logs, processExit{Time: 2, Reason: userRequested, Trace: file}); err != nil {
		t.Fatal(err)
	}
	reports, _ := filepath.Glob(filepath.Join(logs, "crashes", "report-*.log"))
	if len(reports) != 1 {
		t.Fatalf("reports = %v, want the ANR's", reports)
	}
	if text, _ := os.ReadFile(reports[0]); !strings.Contains(string(text), `"kind":"anr"`) || !strings.Contains(string(text), "at a.b") {
		t.Errorf("report = %s", text)
	}
}
