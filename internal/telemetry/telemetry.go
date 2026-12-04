package telemetry

import (
	"context"
	"errors"
	"log"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"
)

const (
	// An offline route doesn't consume attempts. These bound retries when
	// a route appears available but capture keeps failing.
	maxAttempts = 12
	maxBackoff  = 6 * time.Hour
	ioBackoff   = time.Minute
)

type Client struct {
	path   string
	wake   chan struct{}
	done   chan struct{}
	cancel context.CancelFunc

	mu              sync.Mutex
	state           state
	dirty           bool
	active          bool
	online          bool
	cancelRequest   context.CancelFunc
	experienceEpoch uint64
	operations      []completedOperation
}

type Category uint8

const (
	Installation Category = iota
	Experience
	All
)

// Production permits only the supported, explicitly configured release builds.
func Production(token, appID, platform string, development bool) bool {
	return !development && appID == "com.lemonfish.mycoolapkgo" &&
		(platform == "android" || platform == "ios" || platform == "macos" || platform == "windows") && validProjectToken(token)
}

// Open loads the small local journal. resolveOS, if supplied, runs on the
// worker after the first enabled foreground activation.
func Open(dataDir, token, proxy string, metadata Metadata, resolveOS func() string) (*Client, error) {
	return open(dataDir, newCaptureClient(token, proxy), metadata, resolveOS)
}

func open(dataDir string, transport captureClient, metadata Metadata, resolveOS func() string) (*Client, error) {
	if dataDir == "" {
		return nil, errors.New("missing app data directory")
	}
	dir := filepath.Join(dataDir, "telemetry")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	lock, err := lockState(filepath.Join(dir, "lock"))
	if err != nil {
		return nil, err
	}
	path := filepath.Join(dir, "state.json")
	s, err := load(path)
	if err != nil {
		lock.Close()
		return nil, err
	}
	if s.ExperienceEnabled == nil {
		enabled := !s.Disabled
		s.ExperienceEnabled = &enabled
	}
	ctx, cancel := context.WithCancel(context.Background())
	c := &Client{path: path, wake: make(chan struct{}, 1), done: make(chan struct{}), cancel: cancel, state: s}
	go func() {
		defer close(c.done)
		defer lock.Close()
		defer transport.http.CloseIdleConnections()
		c.run(ctx, transport, metadata, resolveOS)
	}()
	return c, nil
}

func (c *Client) Enabled(category Category) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.state.enabled(category)
}

func (s *state) enabled(category Category) bool {
	return !s.MasterDisabled && s.preference(category)
}

func (s *state) preference(category Category) bool {
	switch category {
	case All:
		return !s.MasterDisabled
	case Experience:
		return *s.ExperienceEnabled
	default:
		return !s.Disabled
	}
}

func (s *state) setEnabled(category Category, enabled bool) {
	switch category {
	case All:
		s.MasterDisabled = !enabled
	case Experience:
		*s.ExperienceEnabled = enabled
	default:
		s.Disabled = !enabled
	}
}

// SetEnabled persists consent and queue deletion together. A failed write
// leaves disabling effective in memory while the worker retries the save.
func (c *Client) SetEnabled(category Category, enabled bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if enabled == c.state.preference(category) {
		return nil
	}
	c.state.setEnabled(category, enabled)
	if !enabled {
		if category != Installation {
			c.experienceEpoch++
			c.operations = nil
		}
		remove := func(item event) bool { return category == All || (item.Name == operation) == (category == Experience) }
		c.state.Pending = slices.DeleteFunc(c.state.Pending, remove)
		b := &c.state.Sending
		if slices.ContainsFunc(b.Events, remove) {
			if c.cancelRequest != nil {
				c.cancelRequest()
			}
			b.Events = slices.DeleteFunc(slices.Clone(b.Events), remove)
			if len(b.Events) == 0 {
				*b = batch{}
			}
		}
	}
	c.dirty = true
	err := c.persist()
	if err != nil && enabled {
		c.state.setEnabled(category, false)
	}
	c.notify()
	return err
}

// Activity is called by the root lifecycle observer, rather than by pages.
func (c *Client) Activity(active, online bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.active != active || c.online != online {
		c.active, c.online = active, online
		c.notify()
	}
}

func (c *Client) Close() { c.cancel() }

func (c *Client) Wait(ctx context.Context) {
	select {
	case <-c.done:
	case <-ctx.Done():
	}
}

func (c *Client) notify() {
	select {
	case c.wake <- struct{}{}:
	default:
	}
}

func (c *Client) persist() error {
	if !c.dirty {
		return nil
	}
	if err := save(c.path, c.state); err != nil {
		return err
	}
	c.dirty = false
	return nil
}

func (c *Client) run(ctx context.Context, transport captureClient, metadata Metadata, resolveOS func() string) {
	for ctx.Err() == nil {
		if resolveOS != nil && c.activeAndEnabled() {
			metadata.SystemVersion = resolveOS()
			resolveOS = nil
		}
		now := time.Now()
		id, b, deadline, err := c.plan(now, metadata, resolveOS == nil)
		if err != nil {
			log.Print("telemetry: could not save local state")
		}
		if b.ID == "" {
			c.waitUntil(ctx, deadline)
			continue
		}

		request, cancel := context.WithCancel(ctx)
		c.mu.Lock()
		// A settings change may have removed this batch since planning.
		if !c.isCurrentBatch(b) || !c.active || !c.online {
			cancel()
			c.mu.Unlock()
			continue
		}
		c.cancelRequest = cancel
		c.mu.Unlock()

		retry, after := transport.send(request, id, b, time.Now())
		cancel()
		c.mu.Lock()
		c.cancelRequest = nil
		if c.isCurrentBatch(b) && ctx.Err() == nil {
			c.state.Sending = batch{}
			if len(retry) != 0 && b.Attempt < maxAttempts {
				b.Events = retry
				b.RetryAt = maxTime(b.RetryAt, after)
				c.state.Sending = b
			}
			c.dirty = true
		}
		c.mu.Unlock()
	}
}

// An opt-out can shorten a retry batch without changing its request UUID.
func (c *Client) isCurrentBatch(b batch) bool {
	return c.state.Sending.ID == b.ID && len(c.state.Sending.Events) == len(b.Events)
}

func (c *Client) activeAndEnabled() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.active && (c.state.enabled(Installation) || c.state.enabled(Experience))
}

func (c *Client) plan(now time.Time, metadata Metadata, resolved bool) (string, batch, time.Time, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	s := &c.state
	var next time.Time
	var send batch
	if resolved {
		if c.active && s.enabled(Installation) {
			c.dirty = s.observe(now, metadata) || c.dirty
			next = reportingDay(now).AddDate(0, 0, 1)
		}
		for _, result := range c.operations {
			s.enqueue(result.event(metadata))
			c.dirty = true
		}
		c.operations = c.operations[:0]
	}
	if c.active && resolved {
		if c.online {
			if s.Sending.ID != "" && !now.Before(s.Sending.RetryAt) && s.Sending.Attempt == maxAttempts {
				s.Sending = batch{}
				c.dirty = true
			}
			if s.Sending.ID == "" && len(s.Pending) != 0 {
				n := min(batchSize, len(s.Pending))
				s.Sending = batch{ID: uuid(now), Created: now, Events: s.Pending[:n:n]}
				s.Pending = s.Pending[n:]
				c.dirty = true
			}
			if s.Sending.ID != "" {
				if now.Before(s.Sending.RetryAt) {
					next = earlier(next, s.Sending.RetryAt)
				} else {
					s.Sending.Attempt++
					s.Sending.RetryAt = now.Add(backoff(s.Sending.Attempt))
					c.dirty = true
					send = s.Sending
				}
			}
		}
	}
	if err := c.persist(); err != nil {
		if c.active {
			next = earlier(next, now.Add(ioBackoff))
		}
		return "", batch{}, next, err
	}
	return s.ID, send, next, nil
}

func backoff(attempt int) time.Duration {
	delay := min(maxBackoff, time.Minute<<uint(attempt-1))
	return delay/2 + rand.N(delay/2)
}

func earlier(a, b time.Time) time.Time {
	if a.IsZero() || b.Before(a) {
		return b
	}
	return a
}

func maxTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return b
	}
	return a
}

func (c *Client) waitUntil(ctx context.Context, deadline time.Time) {
	var ready <-chan time.Time
	if !deadline.IsZero() {
		timer := time.NewTimer(time.Until(deadline))
		defer timer.Stop()
		ready = timer.C
	}
	select {
	case <-ctx.Done():
	case <-c.wake:
	case <-ready:
	}
}
