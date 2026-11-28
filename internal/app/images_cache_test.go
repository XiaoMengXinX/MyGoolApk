package app

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestImageCacheSizeAndClear(t *testing.T) {
	s := newImageStore(filepath.Join(t.TempDir(), "img"), "")
	if size, err := s.cacheSize(); size != 0 || err != nil {
		t.Fatalf("new cache size = %d, %v", size, err)
	}
	if err := os.Mkdir(s.dir, 0700); err != nil {
		t.Fatal(err)
	}
	s.inflight["example"] = &download{}
	for name, contents := range map[string]string{"completed": "1234567", "dl-active": "123"} {
		if err := os.WriteFile(filepath.Join(s.dir, name), []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if size, err := s.cacheSize(); size != 7 || err != nil {
		t.Fatalf("cache size = %d, %v", size, err)
	}
	if err := s.clearCache(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(s.dir, "completed")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("completed image survived clearing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(s.dir, "dl-active")); err != nil {
		t.Fatalf("active download was removed: %v", err)
	}
	if size, err := s.cacheSize(); size != 0 || err != nil {
		t.Fatalf("cleared cache size = %d, %v", size, err)
	}
}

func TestImageCacheLimitEvictsOldestFiles(t *testing.T) {
	s := newImageStore(t.TempDir(), "")
	if s.cacheLimitMB.Load() != 500 {
		t.Fatal("default cache limit should be 500 MB")
	}
	for i, name := range []string{"old", "middle", "new"} {
		path := filepath.Join(s.dir, name)
		f, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		err = f.Truncate(200 * imageCacheMB)
		if closeErr := f.Close(); err != nil || closeErr != nil {
			t.Fatal(err, closeErr)
		}
		date := time.Unix(int64(i+1), 0)
		if err := os.Chtimes(path, date, date); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.trimCache(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(s.dir, "old")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the oldest file should be evicted: %v", err)
	}
	s.cacheLimitMB.Store(250)
	if err := s.trimCache(); err != nil {
		t.Fatal(err)
	}
	if size, err := s.cacheSize(); err != nil || size != 200*imageCacheMB {
		t.Fatalf("cache size after lowering the limit = %d, %v", size, err)
	}
	if _, err := os.Stat(filepath.Join(s.dir, "new")); err != nil {
		t.Fatal("the newest file should remain:", err)
	}
	staged := filepath.Join(s.dir, "dl-fixture")
	if err := os.WriteFile(staged, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(staged, 100*imageCacheMB); err != nil {
		t.Fatal(err)
	}
	if err := s.storeDownload(staged, filepath.Join(s.dir, "downloaded")); err != nil {
		t.Fatal(err)
	}
	if size, err := s.cacheSize(); err != nil || size != 100*imageCacheMB {
		t.Fatalf("cache size after a new download = %d, %v", size, err)
	}
}
