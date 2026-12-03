package diaglog

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"strings"
	"time"
)

// Field is one line of the environment summary.
type Field struct{ Key, Value string }

// Crash is a crash report an earlier process left.
type Crash struct {
	Time                           time.Time
	Kind, Version, Build, Platform string
	Text                           string
}

// Bundle is what a diagnostic export or upload holds: the environment, the
// user's note, the crash reports and the log lines.
type Bundle struct {
	ReportID    string
	Created     time.Time
	Environment []Field
	Note        string
	Crashes     []Crash
	Log         []byte
}

// crashLimit bounds each crash report in an upload. Go's traces put the
// crashing goroutine first, so the head is kept.
const crashLimit = 64 << 10

func (b Bundle) header() string {
	var s strings.Builder
	s.WriteString("MyGoolApk diagnostic report\n")
	if b.ReportID != "" {
		fmt.Fprintf(&s, "report_id: %s\n", b.ReportID)
	}
	fmt.Fprintf(&s, "created: %s\n", b.Created.Format(timeLayout))
	for _, f := range b.Environment {
		fmt.Fprintf(&s, "%s: %s\n", f.Key, f.Value)
	}
	if b.Note != "" {
		fmt.Fprintf(&s, "note: %s\n", strings.ReplaceAll(b.Note, "\n", " "))
	}
	return s.String()
}

func (c Crash) title() string {
	return fmt.Sprintf("crash %s %s (%s) %s %s", c.Kind, c.Version, c.Build, c.Platform, c.Time.Format(timeLayout))
}

// Text is the bundle as one redacted text file.
func (b Bundle) Text() []byte {
	var out bytes.Buffer
	out.WriteString(b.header())
	for _, c := range b.Crashes {
		fmt.Fprintf(&out, "\n== %s ==\n%s\n", c.title(), strings.TrimRight(c.Text, "\n"))
	}
	out.WriteString("\n== log ==\n")
	out.Write(b.Log)
	return []byte(Redact(out.String()))
}

// WriteZip writes the text as the one file of a zip archive, named name.
func (b Bundle) WriteZip(w io.Writer, name string) error {
	zw := zip.NewWriter(w)
	f, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: b.Created})
	if err != nil {
		return err
	}
	if _, err := f.Write(b.Text()); err != nil {
		return err
	}
	return zw.Close()
}

// DefaultLevelTail is the newest of log, at most limit bytes, without its
// debug entries: what an automatic crash report sends of the log.
func DefaultLevelTail(log []byte, limit int) []byte {
	var kept []byte
	keep := false
	for line := range bytes.Lines(log) {
		if !bytes.HasPrefix(line, []byte("    ")) {
			keep = !(len(line) > len(timeLayout)+6 && string(line[len(timeLayout)+1:len(timeLayout)+6]) == "DEBUG")
		}
		if keep {
			kept = append(kept, line...)
		}
	}
	tail := trimFront(kept, limit)
	// Start at an entry, not at the lines that continue one.
	for bytes.HasPrefix(tail, []byte("    ")) {
		i := bytes.IndexByte(tail, '\n')
		if i < 0 {
			return nil
		}
		tail = tail[i+1:]
	}
	return tail
}
