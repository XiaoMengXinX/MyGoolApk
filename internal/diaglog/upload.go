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

// logLines splits redacted log text into its entries: an entry is a
// stamped line and the indented lines that continue it.
func logLines(text []byte, fallback time.Time) []logRecord {
	var records []logRecord
	for _, line := range strings.Split(strings.TrimRight(string(text), "\n"), "\n") {
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "    ") && len(records) > 0 {
			last := &records[len(records)-1]
			*last.Body.String += "\n" + line[4:]
			continue
		}
		at, level, msg := fallback, "INFO", line
		if len(line) > len(timeLayout)+7 {
			if t, err := time.Parse(timeLayout, line[:len(timeLayout)]); err == nil {
				at = t
				level = strings.TrimSpace(line[len(timeLayout)+1 : len(timeLayout)+6])
				msg = line[len(timeLayout)+7:]
			}
		}
		records = append(records, logRecord{Time: nanos(at), SeverityNumber: severity(level), SeverityText: level,
			Body: anyValue{String: &msg}})
	}
	return records
}

// records lists what an upload of the bundle holds, oldest log entries
// last but one: the summary, the crash reports, cut to crashLimit each,
// then every log entry. Each carries the report ID.
func (b Bundle) records(r Resource) (resource []keyValue, records []logRecord) {
	note := Redact(b.Note)
	resource = []keyValue{
		str("service.name", "mygoolapk"), str("service.version", r.Version),
		str("report_id", b.ReportID), str("app.version", r.Version), str("app.build", r.Build),
		str("app.platform", r.Platform), str("os.version", r.OSVersion),
		boolean("debug_enabled", r.DebugEnabled), boolean("has_crash_report", len(b.Crashes) > 0),
		boolean("auto_report", r.Automatic),
	}
	if note != "" {
		resource = append(resource, str("user_note", note))
	}
	observed := nanos(b.Created)
	tag := func(rec logRecord, kind string) logRecord {
		rec.ObservedTime = observed
		rec.Attributes = []keyValue{str("report_id", b.ReportID), str("record.kind", kind)}
		return rec
	}
	summary := Redact(b.header())
	head := tag(logRecord{Time: observed, SeverityNumber: severity("INFO"), SeverityText: "INFO",
		Body: anyValue{String: &summary}}, "summary")
	// PostHog's log query API shows record attributes but not the
	// resource's, so the summary repeats them.
	head.Attributes = append(head.Attributes, resource[2:]...)
	records = append(records, head)
	for _, c := range b.Crashes {
		text := c.Text
		if len(text) > crashLimit {
			text = text[:crashLimit] + "\n…"
		}
		text = Redact(c.title() + "\n" + text)
		records = append(records, tag(logRecord{Time: nanos(c.Time), SeverityNumber: severity("FATAL"), SeverityText: "FATAL",
			Body: anyValue{String: &text}}, "crash"))
	}
	for _, rec := range logLines([]byte(Redact(string(b.Log))), b.Created) {
		records = append(records, tag(rec, "log"))
	}
	return resource, records
}

// part is one request of an upload and how many records it holds.
type part struct {
	body    []byte
	records int
}

// pack encodes records, in order, as OTLP/HTTP JSON requests of at most
// limit bytes each.
func pack(resource []keyValue, records []logRecord, limit int) ([]part, error) {
	doc := otlpLogs{ResourceLogs: []resourceLogs{{ScopeLogs: make([]scopeLogs, 1)}}}
	doc.ResourceLogs[0].Resource.Attributes = resource
	scope := &doc.ResourceLogs[0].ScopeLogs[0]
	scope.Scope.Name = "diaglog"
	empty, err := json.Marshal(doc)
	if err != nil {
		return nil, err
	}
	var parts []part
	var batch []logRecord
	size := len(empty)
	flush := func() error {
		scope.LogRecords = batch
		body, err := json.Marshal(doc)
		parts = append(parts, part{body, len(batch)})
		batch, size = nil, len(empty)
		return err
	}
	for _, rec := range records {
		encoded, err := json.Marshal(rec)
		if err != nil {
			return nil, err
		}
		if len(empty)+len(encoded) > limit {
			return nil, fmt.Errorf("diaglog: a record of %d bytes exceeds the %d byte limit", len(encoded), limit)
		}
		if len(batch) > 0 && size+len(encoded)+1 > limit {
			if err := flush(); err != nil {
				return nil, err
			}
		}
		batch = append(batch, rec)
		size += len(encoded) + 1
	}
	if len(batch) > 0 {
		if err := flush(); err != nil {
			return nil, err
		}
	}
	return parts, nil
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
	resource, records := b.records(r)
	sent, limit := 0, UploadLimit
	for len(records) > 0 {
		parts, err := pack(resource, records, limit)
		if err != nil {
			return sent, err
		}
		for _, p := range parts {
			err := upload(ctx, client, endpoint, token, p.body)
			var status *UploadError
			if errors.As(err, &status) && status.TooLarge() && limit/2 >= MinUploadLimit {
				limit /= 2
				break
			}
			if err != nil {
				return sent, err
			}
			sent++
			records = records[p.records:]
		}
	}
	return sent, nil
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
	var body bytes.Buffer
	zw := gzip.NewWriter(&body)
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
	io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return &UploadError{StatusCode: resp.StatusCode}
	}
	return nil
}
