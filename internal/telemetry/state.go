package telemetry

import (
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"time"
)

const (
	firstSeen = "app_first_seen"
	opened    = "app_opened"
	updated   = "app_updated"
	operation = "app_operation_result"

	maxQueued = 64
	batchSize = 16
)

var reportingZone = time.FixedZone("UTC+8", 8*60*60)

func reportingDay(now time.Time) time.Time {
	y, m, d := now.In(reportingZone).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, reportingZone)
}

type Metadata struct {
	Version       string `json:"app_version"`
	Build         string `json:"app_build"`
	Platform      string `json:"platform"`
	SystemVersion string `json:"os_version,omitempty"`
	CPUArch       string `json:"cpu_arch"`
}

type properties struct {
	Metadata
	PreviousVersion string    `json:"previous_app_version,omitempty"`
	NewVersion      string    `json:"new_app_version,omitempty"`
	DisableGeoIP    bool      `json:"$geoip_disable"`
	Operation       Operation `json:"operation,omitempty"`
	Result          Result    `json:"result,omitempty"`
	DurationMS      *int64    `json:"duration_ms,omitempty"`
}

type event struct {
	Name       string     `json:"event"`
	ID         string     `json:"uuid"`
	Timestamp  string     `json:"timestamp"`
	Properties properties `json:"properties"`
}

type batch struct {
	ID      string    `json:"id"`
	Created time.Time `json:"created"`
	Attempt int       `json:"attempt"`
	RetryAt time.Time `json:"retry_at"`
	Events  []event   `json:"events"`
}

type state struct {
	ID                string  `json:"distinct_id"`
	MasterDisabled    bool    `json:"master_disabled,omitempty"`
	Disabled          bool    `json:"disabled,omitempty"`
	ExperienceEnabled *bool   `json:"experience_enabled,omitempty"`
	Seen              bool    `json:"first_seen_recorded,omitempty"`
	Version           string  `json:"last_version,omitempty"`
	Build             string  `json:"last_build,omitempty"`
	OpenDay           string  `json:"last_open_day,omitempty"`
	Pending           []event `json:"pending,omitempty"`
	Sending           batch   `json:"sending"`
}

func (s *state) observe(now time.Time, m Metadata) bool {
	day := reportingDay(now).Format(time.DateOnly)
	changed := s.Version != m.Version || s.Build != m.Build
	if s.Seen && !changed && s.OpenDay == day {
		return false
	}
	add := func(name, previous, current string) {
		s.enqueue(event{
			Name: name, ID: uuid(now), Timestamp: stamp(now),
			Properties: properties{Metadata: m, PreviousVersion: previous, NewVersion: current, DisableGeoIP: true},
		})
	}
	if !s.Seen {
		s.Seen = true
		add(firstSeen, "", "")
	}
	if s.Version != "" && s.Version != m.Version {
		add(updated, s.Version, m.Version)
	}
	add(opened, "", "")
	s.Version, s.Build, s.OpenDay = m.Version, m.Build, day
	return true
}

func (s *state) enqueue(item event) {
	s.Pending = append(s.Pending, item)
	if len(s.Pending)+len(s.Sending.Events) > maxQueued {
		// Outcome events can be more frequent than active days. Evict
		// them first to preserve the installation and activity series.
		i := slices.IndexFunc(s.Pending, func(e event) bool { return e.Name == operation })
		if i < 0 {
			i = 0
			if s.Pending[0].Name == firstSeen {
				i = 1
			}
		}
		s.Pending = slices.Delete(s.Pending, i, i+1)
	}
}

func load(path string) (state, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return state{ID: uuid(time.Time{})}, nil
	}
	if err != nil {
		return state{}, err
	}
	var s state
	if err := json.Unmarshal(data, &s); err != nil {
		return state{}, err
	}
	if s.ID == "" {
		return state{}, errors.New("missing telemetry instance ID")
	}
	return s, nil
}

func save(path string, s state) error {
	temp := path + ".tmp"
	f, err := os.OpenFile(temp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0600)
	if err != nil {
		return err
	}
	defer os.Remove(temp)
	err = json.NewEncoder(f).Encode(s)
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(temp, path)
}

func uuid(at time.Time) string {
	var b [16]byte
	rand.Read(b[:])
	if at.IsZero() {
		b[6] = b[6]&0x0f | 0x40
	} else {
		ms := uint64(at.UnixMilli())
		binary.BigEndian.PutUint64(b[:8], (ms<<16)|uint64(binary.BigEndian.Uint16(b[6:8])))
		b[6] = b[6]&0x0f | 0x70
	}
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}

func stamp(t time.Time) string {
	return t.UTC().Format("2006-01-02T15:04:05.000Z")
}
