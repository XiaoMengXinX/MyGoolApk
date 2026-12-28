package diaglog

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const tailStamp = "2026-12-04 09:00:00.000 +0000 "

func tailLogger(t testing.TB, previous, current []byte) *Logger {
	t.Helper()
	dir := t.TempDir()
	if previous != nil {
		if err := os.WriteFile(filepath.Join(dir, previousName), previous, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, currentName), current, 0o600); err != nil {
		t.Fatal(err)
	}
	l := New(nil)
	if err := l.Attach(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.file.Close() })
	return l
}

func TestDefaultLevelTail(t *testing.T) {
	const older = tailStamp + "INFO  older\n"
	const first = tailStamp + "WARN  first\n    first detail\n"
	const last = tailStamp + "ERROR last\n    last detail\n"
	const debug = tailStamp + "DEBUG private\n    private detail\n"
	previous := older + first + debug
	current := strings.Repeat(debug, 1200) + last + debug
	l := tailLogger(t, []byte(previous), []byte(current))
	for _, tc := range []struct {
		limit int
		want  string
	}{
		{0, ""},
		{len(last) - 1, ""},
		{len(last), last},
		{len(first+last) - 1, last},
		{len(first + last), first + last},
		{64 << 10, older + first + last},
	} {
		got, err := l.DefaultLevelTail(tc.limit)
		if err != nil || string(got) != tc.want {
			t.Fatalf("file tail(%d) = %q, %v, want %q", tc.limit, got, err, tc.want)
		}
		if got := DefaultLevelTail([]byte(previous+current), tc.limit); string(got) != tc.want {
			t.Fatalf("byte tail(%d) = %q, want %q", tc.limit, got, tc.want)
		}
	}
}

func TestDefaultLevelTailEarly(t *testing.T) {
	now := time.Date(2026, 12, 4, 9, 0, 0, 0, time.UTC)
	l := testLogger(t, &now)
	l.SetDebugUntil(now.Add(DebugWindow))
	l.Logf(LevelInfo, "early\ncontinued")
	l.Logf(LevelDebug, "private\ndetail")
	got, err := l.DefaultLevelTail(1024)
	if err != nil || string(got) != tailStamp+"INFO  early\n    continued\n" {
		t.Fatalf("early tail = %q, %v", got, err)
	}
}

func fullTailLog() (file, entry []byte) {
	const prefix = tailStamp + "INFO  "
	entry = []byte(prefix + strings.Repeat("x", 256-len(prefix)-1) + "\n")
	file = bytes.Repeat(entry, FileLimit/len(entry))
	return file, entry
}

func TestDefaultLevelTailDuringRotation(t *testing.T) {
	file, entry := fullTailLog()
	l := tailLogger(t, nil, file)
	now := time.Date(2026, 12, 4, 9, 0, 0, 0, time.UTC)
	l.now = func() time.Time { return now }
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		l.Logf(LevelInfo, "next")
	}()
	got, err := l.DefaultLevelTail(2 * len(entry))
	<-finished
	before := file[:2*len(entry)]
	after := append(bytes.Clone(entry), tailStamp+"INFO  next\n"...)
	if err != nil || (!bytes.Equal(got, before) && !bytes.Equal(got, after)) {
		t.Fatalf("tail during rotation = %q, %v", got, err)
	}
}

func TestDefaultLevelTailReadError(t *testing.T) {
	l := tailLogger(t, nil, []byte(tailStamp+"INFO  record\n"))
	if err := l.file.Truncate(0); err != nil {
		t.Fatal(err)
	}
	if _, err := l.DefaultLevelTail(1024); err == nil {
		t.Fatal("short read succeeded")
	}
}

func BenchmarkDefaultLevelTail(b *testing.B) {
	file, _ := fullTailLog()
	l := tailLogger(b, file, file)
	const limit = 64 << 10
	b.Run("Contents", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			log, err := l.Contents()
			if err != nil {
				b.Fatal(err)
			}
			if len(DefaultLevelTail(log, limit)) != limit {
				b.Fatal("unexpected tail length")
			}
		}
	})
	b.Run("Tail", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			got, err := l.DefaultLevelTail(limit)
			if err != nil || len(got) != limit {
				b.Fatalf("tail length = %d, err = %v", len(got), err)
			}
		}
	})
}

func TestDefaultLevelTailMissingCurrent(t *testing.T) {
	entry := tailStamp + "WARN  original\n    " + strings.Repeat("x", 40<<10) + "\n"
	l := tailLogger(t, []byte(entry), nil)
	if err := l.file.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(l.dir, currentName)); err != nil {
		t.Fatal(err)
	}
	got, err := l.DefaultLevelTail(len(entry))
	if err != nil || string(got) != entry {
		t.Fatalf("previous tail: %d bytes, %v", len(got), err)
	}
	if err := os.Remove(filepath.Join(l.dir, previousName)); err != nil {
		t.Fatal(err)
	}
	got, err = l.DefaultLevelTail(len(entry))
	if err != nil || len(got) != 0 {
		t.Fatalf("empty tail: %d bytes, %v", len(got), err)
	}
}
