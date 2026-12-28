package diaglog

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

// LogsEndpoint is PostHog EU's OTLP/HTTP logs intake.
const LogsEndpoint = "https://eu.i.posthog.com/i/v1/logs"

// UploadLimit bounds the JSON of one upload before gzip, which shrinks
// log text about tenfold.
const UploadLimit = 2 << 20

// MinUploadLimit is as far as a request the intake finds too large is
// halved.
const MinUploadLimit = 256 << 10

// ErrNoToken means the build has no project token to upload with.
var ErrNoToken = errors.New("diaglog: no upload token")

// reportAlphabet leaves out 0, O, 1 and I, which read alike.
const reportAlphabet = "23456789ABCDEFGHJKLMNPQRSTUVWXYZ"

// NewReportID returns a receipt such as MGA-7KQ2XD for the user to quote.
func NewReportID() string {
	b := make([]byte, 6)
	rand.Read(b)
	for i := range b {
		b[i] = reportAlphabet[int(b[i])%len(reportAlphabet)]
	}
	return "MGA-" + string(b)
}

// Resource describes the app that sends a bundle.
type Resource struct {
	Version, Build, Platform, OSVersion string
	DebugEnabled                        bool
	// Automatic marks a crash report the app sent by itself.
	Automatic bool
}

type anyValue struct {
	String *string `json:"stringValue,omitempty"`
	Bool   *bool   `json:"boolValue,omitempty"`
}

type keyValue struct {
	Key   string   `json:"key"`
	Value anyValue `json:"value"`
}

func str(k, v string) keyValue { return keyValue{Key: k, Value: anyValue{String: &v}} }
func boolean(k string, v bool) keyValue {
	return keyValue{Key: k, Value: anyValue{Bool: &v}}
}

type logRecord struct {
	Time           string     `json:"timeUnixNano"`
	ObservedTime   string     `json:"observedTimeUnixNano"`
	SeverityNumber int        `json:"severityNumber"`
	SeverityText   string     `json:"severityText"`
	Body           anyValue   `json:"body"`
	Attributes     []keyValue `json:"attributes"`
}

type scopeLogs struct {
	Scope struct {
		Name string `json:"name"`
	} `json:"scope"`
	LogRecords []logRecord `json:"logRecords"`
}

type resourceLogs struct {
	Resource struct {
		Attributes []keyValue `json:"attributes"`
	} `json:"resource"`
	ScopeLogs []scopeLogs `json:"scopeLogs"`
}

type otlpLogs struct {
	ResourceLogs []resourceLogs `json:"resourceLogs"`
}

// severity maps a level to OpenTelemetry's severity number.
func severity(level string) int {
	switch level {
	case "DEBUG":
		return 5
	case "WARN":
		return 13
	case "ERROR":
		return 17
	case "FATAL":
		return 21
	default:
		return 9
	}
}

func nanos(t time.Time) string { return strconv.FormatInt(t.UnixNano(), 10) }

func (b Bundle) resource(r Resource) []keyValue {
	note := Redact(b.Note)
	resource := []keyValue{
		str("service.name", "mygoolapk"), str("service.version", r.Version),
		str("report_id", b.ReportID), str("app.version", r.Version), str("app.build", r.Build),
		str("app.platform", r.Platform), str("os.version", r.OSVersion),
		boolean("debug_enabled", r.DebugEnabled), boolean("has_crash_report", len(b.Crashes) > 0),
		boolean("auto_report", r.Automatic),
	}
	if note != "" {
		resource = append(resource, str("user_note", note))
	}
	return resource
}

// writeRecords emits the summary, crash reports and log entries in order.
// The encoder consumes each record before the next one reuses its fields.
func (b Bundle) writeRecords(ctx context.Context, resource []keyValue, emit func(*logRecord) error) error {
	observed := nanos(b.Created)
	attributes := func(kind string) []keyValue {
		return []keyValue{str("report_id", b.ReportID), str("record.kind", kind)}
	}
	text := Redact(b.header())
	rec := logRecord{
		Time: observed, ObservedTime: observed, SeverityNumber: severity("INFO"), SeverityText: "INFO",
		Body:       anyValue{String: &text},
		Attributes: attributes("summary"),
	}
	// PostHog's log query API shows record attributes but not the
	// resource's, so the summary repeats them.
	rec.Attributes = append(rec.Attributes, resource[2:]...)
	if err := emit(&rec); err != nil {
		return err
	}
	rec.Attributes = attributes("crash")
	for _, c := range b.Crashes {
		if err := ctx.Err(); err != nil {
			return err
		}
		text = c.Text
		if len(text) > CrashUploadLimit {
			text = text[:CrashUploadLimit] + "\n…"
		}
		text = Redact(c.title() + "\n" + text)
		rec.Time, rec.SeverityNumber, rec.SeverityText = nanos(c.Time), severity("FATAL"), "FATAL"
		if err := emit(&rec); err != nil {
			return err
		}
	}

	if err := ctx.Err(); err != nil {
		return err
	}
	rec.Attributes = attributes("log")
	// Redact before splitting entries, since a match may span lines.
	log := Redact(string(b.Log))
	for log != "" {
		if err := ctx.Err(); err != nil {
			return err
		}
		text, log, _ = strings.Cut(log, "\n")
		if text == "" {
			continue
		}
		rec.Time, rec.SeverityText = observed, "INFO"
		if len(text) > len(timeLayout)+7 {
			if t, err := time.Parse(timeLayout, text[:len(timeLayout)]); err == nil {
				rec.Time = nanos(t)
				rec.SeverityText = strings.TrimSpace(text[len(timeLayout)+1 : len(timeLayout)+6])
				text = text[len(timeLayout)+7:]
			}
		}
		rec.SeverityNumber = severity(rec.SeverityText)
		log = strings.TrimLeft(log, "\n")
		if strings.HasPrefix(log, "    ") {
			var msg strings.Builder
			msg.WriteString(text)
			for strings.HasPrefix(log, "    ") {
				var line string
				line, log, _ = strings.Cut(log[4:], "\n")
				msg.WriteByte('\n')
				msg.WriteString(line)
				log = strings.TrimLeft(log, "\n")
			}
			text = msg.String()
		}
		if err := emit(&rec); err != nil {
			return err
		}
	}
	return nil
}

// Send uploads the whole bundle to endpoint in as many requests of at most
// UploadLimit bytes as it takes, all under its report ID. When the intake
// finds a request too large, the rest goes again in requests half the
// size, down to MinUploadLimit, as PostHog's SDKs do. It returns how many
// requests went through.
func (b Bundle) Send(ctx context.Context, client *http.Client, endpoint, token string, r Resource) (int, error) {
	if !CanUpload(token) {
		return 0, ErrNoToken
	}
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	resource := b.resource(r)
	scope := scopeLogs{LogRecords: []logRecord{}}
	scope.Scope.Name = "diaglog"
	doc := otlpLogs{ResourceLogs: []resourceLogs{{ScopeLogs: []scopeLogs{scope}}}}
	doc.ResourceLogs[0].Resource.Attributes = resource
	empty, err := json.Marshal(doc)
	if err != nil {
		return 0, err
	}
	// logRecords is the final array in the OTLP envelope.
	start := bytes.LastIndexByte(empty, '[') + 1
	prefix, suffix := empty[:start], empty[start:]

	// Encoder separates records with newlines. Keep those boundaries until
	// acceptance so a 413 only changes where the next request ends.
	var pending bytes.Buffer
	enc := json.NewEncoder(&pending)
	var payload []byte
	zw := gzip.NewWriter(nil)
	sent, limit := 0, UploadLimit
	flush := func(final bool) error {
		for pending.Len() > 0 {
			if err := ctx.Err(); err != nil {
				return err
			}
			room := limit - len(empty) + 1 // omit the final newline
			if !final && pending.Len() <= room {
				break
			}
			data := pending.Bytes()
			end := bytes.LastIndexByte(data[:max(0, min(len(data), room))], '\n')
			if end < 0 {
				return fmt.Errorf("diaglog: a record of %d bytes exceeds the %d byte limit", bytes.IndexByte(data, '\n'), limit)
			}
			payload = slices.Grow(payload[:0], len(empty)+end)
			payload = append(payload, prefix...)
			for line := range bytes.Lines(data[:end+1]) {
				payload = append(payload, line...)
				payload[len(payload)-1] = ','
			}
			payload = append(payload[:len(payload)-1], suffix...)
			err := uploadGzip(ctx, client, endpoint, token, zw, payload)
			var status *UploadError
			if errors.As(err, &status) && status.TooLarge() {
				// A short final batch can already fit several smaller limits.
				for limit >= len(payload) && limit > MinUploadLimit {
					limit /= 2
				}
				if limit < len(payload) {
					continue
				}
			}
			if err != nil {
				return err
			}
			sent++
			pending.Next(end + 1)
		}
		return nil
	}
	err = b.writeRecords(ctx, resource, func(rec *logRecord) error {
		if err := enc.Encode(rec); err != nil {
			return err
		}
		return flush(false)
	})
	if err == nil {
		err = flush(true)
	}
	return sent, err
}

// UploadError is a response other than success from the intake.
type UploadError struct{ StatusCode int }

// TooLarge reports whether the intake refused the request for its size,
// which PostHog's SDKs answer by sending half as much.
func (e *UploadError) TooLarge() bool { return e.StatusCode == http.StatusRequestEntityTooLarge }

func (e *UploadError) Error() string {
	return fmt.Sprintf("diaglog: upload returned HTTP %d", e.StatusCode)
}

// CanUpload reports whether token is a PostHog project token, which only
// the tagged release workflow builds in.
func CanUpload(token string) bool {
	return strings.HasPrefix(token, "phc_") && len(token) > len("phc_")
}

// upload sends an OTLP payload to endpoint with the project token,
// gzipped as OTLP/HTTP allows and PostHog's own SDKs send logs.
func upload(ctx context.Context, client *http.Client, endpoint, token string, payload []byte) error {
	if !CanUpload(token) {
		return ErrNoToken
	}
	return uploadGzip(ctx, client, endpoint, token, gzip.NewWriter(nil), payload)
}

func uploadGzip(ctx context.Context, client *http.Client, endpoint, token string, zw *gzip.Writer, payload []byte) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	var body bytes.Buffer
	zw.Reset(&body)
	if _, err := zw.Write(payload); err != nil {
		return err
	}
	if err := zw.Close(); err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, &body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Content-Encoding", "gzip")
	req.Header.Set("User-Agent", "MyGoolApk")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return &UploadError{StatusCode: resp.StatusCode}
	}
	if err != nil {
		return err
	}
	return checkUploadResponse(data)
}

func checkUploadResponse(data []byte) error {
	// A proxy can serve an HTML error page with HTTP 200.
	data = bytes.TrimSpace(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf")))
	if len(data) == 0 || bytes.EqualFold(data, []byte("OK")) {
		return nil
	}
	if data[0] != '{' {
		return errors.New("diaglog: invalid upload response")
	}
	var result struct {
		Status         string `json:"status"`
		PartialSuccess struct {
			Rejected json.Number `json:"rejectedLogRecords"`
		} `json:"partialSuccess"`
	}
	if err := json.Unmarshal(data, &result); err != nil {
		return errors.New("diaglog: invalid upload response")
	}
	if strings.EqualFold(result.Status, "error") {
		return errors.New("diaglog: intake reported an error")
	}
	if n := result.PartialSuccess.Rejected; n != "" {
		count, err := n.Int64()
		if err != nil || count < 0 {
			return errors.New("diaglog: invalid rejected log count")
		}
		if count > 0 {
			return fmt.Errorf("diaglog: intake rejected %d log records", count)
		}
	}
	return nil
}
