package telemetry

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

const endpoint = "https://eu.i.posthog.com/i/v1/analytics/events"

type captureClient struct {
	token, endpoint string
	http            *http.Client
}

func newCaptureClient(token string) captureClient {
	return captureClient{token: token, endpoint: endpoint, http: &http.Client{
		Transport:     http.DefaultTransport.(*http.Transport).Clone(),
		Timeout:       10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

func validProjectToken(token string) bool {
	value, ok := strings.CutPrefix(token, "phc_")
	if !ok || value == "" {
		return false
	}
	for _, c := range value {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-') {
			return false
		}
	}
	return true
}

type options struct {
	ProcessPersonProfile  bool `json:"process_person_profile"`
	DisableSkewCorrection bool `json:"disable_skew_correction"`
}

type wireEvent struct {
	event
	DistinctID string  `json:"distinct_id"`
	Options    options `json:"options"`
}

type captureBatch struct {
	Created string      `json:"created_at"`
	Events  []wireEvent `json:"batch"`
}

// send returns only events eligible for retry. A terminal result retires
// the local item. Downstream visibility is checked in PostHog itself.
func (c captureClient) send(ctx context.Context, distinctID string, b batch, now time.Time) ([]event, time.Time) {
	body := captureBatch{Created: stamp(b.Created), Events: make([]wireEvent, 0, len(b.Events))}
	for _, item := range b.Events {
		body.Events = append(body.Events, wireEvent{event: item, DistinctID: distinctID, Options: options{DisableSkewCorrection: true}})
	}
	var data bytes.Buffer
	if err := json.NewEncoder(&data).Encode(body); err != nil {
		panic(err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, &data)
	if err != nil {
		panic(err)
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "MyGoolApk")
	req.Header.Set("PostHog-Sdk-Info", "mygoolapk/1")
	req.Header.Set("PostHog-Request-Id", b.ID)
	req.Header.Set("PostHog-Attempt", strconv.Itoa(b.Attempt))
	req.Header.Set("PostHog-Request-Timestamp", stamp(now))

	resp, err := c.http.Do(req)
	if err != nil {
		return b.Events, time.Time{}
	}
	defer resp.Body.Close()
	after := retryAfter(resp.Header.Get("Retry-After"), time.Now())
	switch resp.StatusCode {
	case http.StatusOK:
		var result struct {
			Results map[string]struct {
				Result string `json:"result"`
			} `json:"results"`
		}
		// The client sends at most 16 small events. Bound how much a bad
		// proxy or a malformed response can make it read.
		if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&result); err != nil || result.Results == nil {
			log.Print("telemetry: capture response did not contain event results")
			return nil, time.Time{}
		}
		return slices.DeleteFunc(slices.Clone(b.Events), func(item event) bool {
			switch result.Results[item.ID].Result {
			case "retry":
				return false
			case "ok", "warning":
			case "drop":
				log.Printf("telemetry: capture dropped %s", item.Name)
			default:
				log.Printf("telemetry: capture returned no recognized result for %s", item.Name)
			}
			return true
		}), after
	case 404, 408, 429, 500, 502, 503, 504:
		return b.Events, after
	default:
		log.Printf("telemetry: capture rejected the request (HTTP %d)", resp.StatusCode)
		return nil, time.Time{}
	}
}

func retryAfter(value string, now time.Time) time.Time {
	if seconds, err := strconv.ParseUint(value, 10, 32); err == nil {
		return now.Add(time.Duration(seconds) * time.Second)
	}
	t, _ := http.ParseTime(value)
	return t
}
