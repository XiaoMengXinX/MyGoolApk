package live

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"app/internal/backend"
)

const summaryCacheLimit = 2000

type summaryCache struct {
	dir        string
	mu         sync.Mutex
	disabled   bool
	generation uint64
	files      map[string]time.Time
}

func (b *coolapkBackend) SetSummaryCacheEnabled(enabled bool) error {
	cache := &b.summaryCache
	cache.mu.Lock()
	defer cache.mu.Unlock()
	cache.disabled = !enabled
	if enabled {
		return nil
	}
	cache.generation++
	cache.files = nil
	return os.RemoveAll(cache.dir)
}

func (c *summaryCache) lookup(feedID, key string) (backend.FeedSummary, func(backend.FeedSummary)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.disabled {
		return backend.FeedSummary{}, nil
	}
	if c.files == nil {
		c.loadFiles()
		c.trim()
	}
	path := filepath.Join(c.dir, summaryDigest([]byte(feedID))+".json")
	if cached, ok := readSummaryCache(path, key); ok {
		return cached, nil
	}
	generation := c.generation
	return backend.FeedSummary{}, func(summary backend.FeedSummary) {
		c.mu.Lock()
		defer c.mu.Unlock()
		if generation == c.generation && writeSummaryCache(path, key, summary) {
			c.files[path] = time.Now()
			c.trim()
		}
	}
}

func (c *summaryCache) loadFiles() {
	c.files = make(map[string]time.Time)
	entries, _ := os.ReadDir(c.dir)
	for _, entry := range entries {
		if !entry.Type().IsRegular() {
			continue
		}
		path := filepath.Join(c.dir, entry.Name())
		switch {
		case strings.HasSuffix(entry.Name(), ".json"):
			if info, err := entry.Info(); err == nil {
				c.files[path] = info.ModTime()
			}
		case strings.HasPrefix(entry.Name(), "summary-") && strings.HasSuffix(entry.Name(), ".tmp"):
			_ = os.Remove(path)
		}
	}
}

func (c *summaryCache) trim() {
	for len(c.files) > summaryCacheLimit {
		var oldest string
		var generated time.Time
		for path, timestamp := range c.files {
			if oldest == "" || timestamp.Before(generated) || timestamp.Equal(generated) && path < oldest {
				oldest, generated = path, timestamp
			}
		}
		if err := os.Remove(oldest); err != nil && !os.IsNotExist(err) {
			return
		}
		delete(c.files, oldest)
	}
}

type summaryCacheEntry struct {
	Key     string              `json:"key"`
	Summary backend.FeedSummary `json:"summary"`
}

func summaryDigest(value []byte) string {
	sum := sha256.Sum256(value)
	return hex.EncodeToString(sum[:])
}

func readSummaryCache(path, key string) (backend.FeedSummary, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return backend.FeedSummary{}, false
	}
	var entry summaryCacheEntry
	if json.Unmarshal(data, &entry) != nil || entry.Key != key || entry.Summary.Text == "" {
		return backend.FeedSummary{}, false
	}
	return entry.Summary, true
}

func writeSummaryCache(path, key string, summary backend.FeedSummary) bool {
	dir := filepath.Dir(path)
	if os.MkdirAll(dir, 0o700) != nil {
		return false
	}
	tmp, err := os.CreateTemp(dir, "summary-*.tmp")
	if err != nil {
		return false
	}
	defer os.Remove(tmp.Name())
	writeErr := json.NewEncoder(tmp).Encode(summaryCacheEntry{Key: key, Summary: summary})
	closeErr := tmp.Close()
	return writeErr == nil && closeErr == nil && os.Rename(tmp.Name(), path) == nil
}
