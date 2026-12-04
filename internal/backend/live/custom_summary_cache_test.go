package live

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"app/internal/backend"
)

func TestCustomSummaryCacheEvictsOldestAndClearsWhenDisabled(t *testing.T) {
	dir := t.TempDir()
	b := &coolapkBackend{summaryCache: &summaryCache{dir: dir}}
	for i := range summaryCacheLimit {
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("%04d.json", i)), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	oldest := filepath.Join(dir, "0000.json")
	past := time.Unix(1700000000, 0)
	if err := os.Chtimes(oldest, past, past); err != nil {
		t.Fatal(err)
	}
	want := backend.FeedSummary{Text: "完成", Model: "test"}
	_, store := b.summaryCache.lookup("new", "key")
	store(want)
	if files, err := os.ReadDir(dir); err != nil || len(files) != summaryCacheLimit {
		t.Fatalf("cache has %d files, want %d (error %v)", len(files), summaryCacheLimit, err)
	}
	if _, err := os.Stat(oldest); !os.IsNotExist(err) {
		t.Fatalf("oldest item is still cached (error %v)", err)
	}
	if got, _ := b.summaryCache.lookup("new", "key"); got != want {
		t.Fatalf("newest summary = %+v", got)
	}

	_, pending := b.summaryCache.lookup("pending", "key")
	if err := b.SetSummaryCacheEnabled(false); err != nil {
		t.Fatal(err)
	}
	if got, store := b.summaryCache.lookup("new", "key"); got.Text != "" || store != nil {
		t.Fatal("disabled cache should skip both reads and writes")
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("cache directory remains after disabling (error %v)", err)
	}
	if err := b.SetSummaryCacheEnabled(true); err != nil {
		t.Fatal(err)
	}
	pending(want)
	if got, _ := b.summaryCache.lookup("pending", "key"); got.Text != "" {
		t.Fatal("a request started before clearing refilled the cache")
	}
}
