// Package diaglog keeps the app's diagnostic log on the device. Lines from
// the standard log package, which NSGo and the app's libraries write to,
// and from the app's own calls go to stderr and to two rotating files in
// the platform's logs directory. Nothing here leaves the device by itself:
// Bundle and Upload build what the user chooses to export or send.
package diaglog

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type Level uint8

const (
	LevelDebug Level = iota
	LevelInfo
	LevelWarn
	LevelError
)

func (l Level) String() string {
	switch l {
	case LevelDebug:
		return "DEBUG"
	case LevelWarn:
		return "WARN"
	case LevelError:
		return "ERROR"
	default:
		return "INFO"
	}
}

const (
	// FileLimit is the size at which the current file becomes the previous
	// one, so the two together stay under twice this.
	FileLimit = 2 << 20
	// DebugWindow is how long the debug level stays on after the user
	// turns it on, so a forgotten switch stops writing at length.
	DebugWindow = 24 * time.Hour

	currentName  = "diagnostic.log"
	previousName = "diagnostic.1.log"
	// earlyLimit bounds the lines kept in memory before the logs directory
	// is known, which is only during the first moments of a launch.
	earlyLimit = 128 << 10
	lineLimit  = 4 << 10
	timeLayout = "2006-01-02 15:04:05.000 -0700"
)

// Logger writes leveled lines. Its zero value is not usable; call New.
type Logger struct {
	mu         sync.Mutex
	readers    sync.WaitGroup
	now        func() time.Time
	stderr     io.Writer
	dir        string
	file       *os.File
	size       int64
	early      []byte
	debugUntil time.Time
}

// New returns a logger that writes to stderr until Attach gives it a
// directory. stderr may be nil.
func New(stderr io.Writer) *Logger {
	return &Logger{now: time.Now, stderr: stderr}
}

var std = New(os.Stderr)

// Default is the logger the package functions and the standard log use.
func Default() *Logger { return std }

// Install sends the standard log package's output through the default
// logger, which stamps each line itself.
func Install() {
	log.SetFlags(0)
	log.SetOutput(std)
}

func Debugf(format string, args ...any) { std.Logf(LevelDebug, format, args...) }
func Infof(format string, args ...any)  { std.Logf(LevelInfo, format, args...) }
func Warnf(format string, args ...any)  { std.Logf(LevelWarn, format, args...) }
func Errorf(format string, args ...any) { std.Logf(LevelError, format, args...) }

// Attach opens the files in dir and writes the lines kept since launch.
func (l *Logger) Attach(dir string) error {
	if dir == "" {
		return errors.New("diaglog: no logs directory")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.file != nil {
		l.file.Close()
	}
	l.dir = dir
	if err := l.open(); err != nil {
		l.dir = ""
		return err
	}
	early := l.early
	l.early = nil
	l.append(early)
	return nil
}

func (l *Logger) open() error {
	f, err := os.OpenFile(filepath.Join(l.dir, currentName), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	info, err := f.Stat()
	if err != nil {
		f.Close()
		return err
	}
	l.file, l.size = f, info.Size()
	return nil
}

// SetDebugUntil turns the debug level on until t; a zero or past t turns
// it off.
func (l *Logger) SetDebugUntil(t time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.debugUntil = t
}

// DebugUntil is when the debug level turns off, zero when it is off.
func (l *Logger) DebugUntil() time.Time {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.now().Before(l.debugUntil) {
		return time.Time{}
	}
	return l.debugUntil
}

func (l *Logger) DebugEnabled() bool { return !l.DebugUntil().IsZero() }

func (l *Logger) Logf(level Level, format string, args ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if level == LevelDebug && !l.now().Before(l.debugUntil) {
		return
	}
	l.writeLine(level, fmt.Sprintf(format, args...))
}

// Write takes one message of the standard log package.
func (l *Logger) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.writeLine(LevelInfo, string(p))
	return len(p), nil
}

func (l *Logger) writeLine(level Level, msg string) {
	msg = strings.TrimRight(msg, "\n")
	if len(msg) > lineLimit {
		msg = msg[:lineLimit] + "…"
	}
	// Continuation lines are indented, which keeps one entry per
	// unindented line for the reader and for Records.
	msg = strings.ReplaceAll(msg, "\n", "\n    ")
	line := []byte(fmt.Sprintf("%s %-5s %s\n", l.now().Format(timeLayout), level, Redact(msg)))
	if l.stderr != nil {
		l.stderr.Write(line)
	}
	if l.file == nil {
		l.early = trimFront(append(l.early, line...), earlyLimit)
		return
	}
	l.append(line)
}

func (l *Logger) append(b []byte) {
	if len(b) == 0 {
		return
	}
	if l.size > 0 && l.size+int64(len(b)) > FileLimit {
		l.rotate()
	}
	if l.file == nil {
		return
	}
	n, _ := l.file.Write(b)
	l.size += int64(n)
}

// rotate makes the current file the previous one. A failure to open the
// new file leaves only stderr until the next Attach.
func (l *Logger) rotate() {
	l.readers.Wait()
	l.file.Close()
	l.file = nil
	current := filepath.Join(l.dir, currentName)
	if err := os.Rename(current, filepath.Join(l.dir, previousName)); err != nil {
		os.Remove(current)
	}
	l.open()
}

// trimFront drops whole lines from the front of b until it fits limit.
func trimFront(b []byte, limit int) []byte {
	if len(b) <= limit {
		return b
	}
	cut := b[len(b)-limit:]
	if i := bytes.IndexByte(cut, '\n'); i >= 0 {
		cut = cut[i+1:]
	}
	return append([]byte(nil), cut...)
}

// Contents returns the kept lines, oldest first.
func (l *Logger) Contents() ([]byte, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.dir == "" {
		return append([]byte(nil), l.early...), nil
	}
	var out []byte
	for _, name := range []string{previousName, currentName} {
		b, err := os.ReadFile(filepath.Join(l.dir, name))
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
		out = append(out, b...)
	}
	return out, nil
}

// DefaultLevelTail reads the newest whole non-debug entries up to limit bytes.
func (l *Logger) DefaultLevelTail(limit int) ([]byte, error) {
	if limit <= 0 {
		return nil, nil
	}
	l.mu.Lock()
	if l.dir == "" {
		early := l.early
		l.mu.Unlock()
		return DefaultLevelTail(early, limit), nil
	}
	// Appends leave the captured prefix intact. Only rotation and Clear
	// need to wait for the read handles to close.
	dir, size := l.dir, l.size
	l.readers.Add(1)
	l.mu.Unlock()
	defer l.readers.Done()

	t := newDefaultTail(min(limit, 2*FileLimit))
	for _, name := range []string{currentName, previousName} {
		f, err := os.Open(filepath.Join(dir, name))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		defer f.Close()
		if name == previousName {
			info, err := f.Stat()
			if err != nil {
				return nil, err
			}
			size = info.Size()
		}
		done, err := t.readFile(f, size)
		if err != nil {
			return nil, err
		}
		if done {
			break
		}
	}
	return t.data[t.start:], nil
}

func (t *defaultTail) readFile(f *os.File, size int64) (bool, error) {
	buf := make([]byte, 32<<10)
	var partial []byte
	for size > 0 {
		// Carry the split entry at the end so the next read joins it.
		if len(partial) == len(buf) {
			buf = make([]byte, 2*len(buf))
		}
		end := len(buf) - len(partial)
		copy(buf[end:], partial)
		n := int(min(int64(end), size))
		size -= int64(n)
		if _, err := f.ReadAt(buf[end-n:end], size); err != nil {
			return false, err
		}
		var done bool
		partial, done = t.prepend(buf[end-n:], size == 0)
		if done {
			return true, nil
		}
	}
	return false, nil
}

// Size is the bytes the kept lines take.
func (l *Logger) Size() int64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.dir == "" {
		return int64(len(l.early))
	}
	size := l.size
	if info, err := os.Stat(filepath.Join(l.dir, previousName)); err == nil {
		size += info.Size()
	}
	return size
}

// Clear empties both files.
func (l *Logger) Clear() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.early = nil
	if l.dir == "" {
		return nil
	}
	l.readers.Wait()
	err := os.Remove(filepath.Join(l.dir, previousName))
	if errors.Is(err, fs.ErrNotExist) {
		err = nil
	}
	if l.file != nil {
		if truncErr := l.file.Truncate(0); truncErr != nil && err == nil {
			err = truncErr
		}
		l.size = 0
	}
	return err
}
