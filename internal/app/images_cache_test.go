package app

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/jpeg"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

type imageTestTransport func(*http.Request) (*http.Response, error)

func (fn imageTestTransport) RoundTrip(r *http.Request) (*http.Response, error) { return fn(r) }

type imageProfileBackend struct {
	*fakeBackend
	agent string
}

func (b *imageProfileBackend) UserAgent() string { return b.agent }
func (b *imageProfileBackend) RegenerateDeviceProfile() error {
	b.agent = "changed"
	return io.ErrShortWrite
}

func TestImageDownloadsUseCurrentProfile(t *testing.T) {
	b := &imageProfileBackend{fakeBackend: newFakeBackend(), agent: "initial"}
	store := newImageStore(t.TempDir(), b.UserAgent())
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		cx.SetTheme(newTheme())
		a := &App{cx: cx, images: store, backend: b, toasts: newNotices(cx), liquidGlass: core.NewSignal(cx, false)}
		return a.devicePage(cx)
	})
	want := "initial"
	store.client.Transport = imageTestTransport(func(req *http.Request) (*http.Response, error) {
		if got := req.UserAgent(); got != want {
			t.Errorf("image User-Agent = %q, want %q", got, want)
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader([]byte("image")))}, nil
	})
	if _, err := store.fetch(t.Context(), "https://example.org/one"); err != nil {
		t.Fatal(err)
	}
	want = "changed"
	app.Press("role:button 重新生成机型")
	if _, err := store.fetch(t.Context(), "https://example.org/two"); err != nil {
		t.Fatal(err)
	}
}

func TestImageDownloadProgressExtendsTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := newImageStore(t.TempDir(), "")
		store.client.Transport = imageTestTransport(func(req *http.Request) (*http.Response, error) {
			r, w := io.Pipe()
			go func() {
				defer w.Close()
				for range 3 {
					select {
					case <-req.Context().Done():
						w.CloseWithError(req.Context().Err())
						return
					case <-time.After(20 * time.Second):
						io.WriteString(w, "abc")
					}
				}
			}()
			return &http.Response{StatusCode: http.StatusOK, Body: r}, nil
		})
		path, err := store.fetch(t.Context(), "https://example.org/original")
		if err != nil {
			t.Fatal(err)
		}
		if b, err := os.ReadFile(path); err != nil || string(b) != "abcabcabc" {
			t.Fatalf("downloaded %q, %v", b, err)
		}
	})
}

func TestImageDownloadStopsOnStall(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := newImageStore(t.TempDir(), "")
		store.client.Transport = imageTestTransport(func(req *http.Request) (*http.Response, error) {
			r, w := io.Pipe()
			go func() {
				io.WriteString(w, "partial")
				<-req.Context().Done()
				w.CloseWithError(req.Context().Err())
			}()
			return &http.Response{StatusCode: http.StatusOK, Body: r}, nil
		})
		start := time.Now()
		_, err := store.fetch(t.Context(), "https://example.org/stalled")
		if !errors.Is(err, context.DeadlineExceeded) || time.Since(start) != 30*time.Second {
			t.Fatalf("stalled request ended after %v with %v", time.Since(start), err)
		}
		if files, err := os.ReadDir(store.dir); err != nil || len(files) != 0 {
			t.Fatalf("partial download left files %v, %v", files, err)
		}
	})
}

func TestImageDownloadBoundsTemporaryFile(t *testing.T) {
	store := newImageStore(t.TempDir(), "")
	store.cacheLimitMB.Store(1)
	source := bytes.NewReader(make([]byte, 2*imageCacheMB))
	store.client.Transport = imageTestTransport(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, ContentLength: -1, Body: io.NopCloser(source)}, nil
	})
	if _, err := store.fetch(t.Context(), "https://example.org/oversized"); err == nil || source.Len() == 0 {
		t.Fatalf("oversized response left %d bytes unread, error %v", source.Len(), err)
	}
	if files, err := os.ReadDir(store.dir); err != nil || len(files) != 0 {
		t.Fatalf("oversized download left files %v, %v", files, err)
	}
}

func TestImageDownloadRejectsOversizedContentLength(t *testing.T) {
	store := newImageStore(t.TempDir(), "")
	store.cacheLimitMB.Store(1)
	source := bytes.NewReader(make([]byte, imageCacheMB+1))
	store.client.Transport = imageTestTransport(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, ContentLength: source.Size(), Body: io.NopCloser(source)}, nil
	})
	if _, err := store.fetch(t.Context(), "https://example.org/oversized"); err == nil {
		t.Fatal("accepted an oversized response")
	}
	if read := source.Size() - int64(source.Len()); read != 0 {
		t.Fatalf("read %d bytes despite oversized Content-Length", read)
	}
}

func TestHDRDownloadPreservesOriginalBytes(t *testing.T) {
	// An EXIF orientation of 6 would trigger JPEG re-encoding in the SDR path.
	var pic bytes.Buffer
	if err := jpeg.Encode(&pic, image.NewRGBA(image.Rect(0, 0, 3, 4)), nil); err != nil {
		t.Fatal(err)
	}
	exif := []byte("Exif\x00\x00II\x2a\x00\x08\x00\x00\x00\x01\x00\x12\x01\x03\x00\x01\x00\x00\x00\x06\x00\x00\x00\x00\x00\x00\x00")
	source := append([]byte{0xff, 0xd8, 0xff, 0xe1, 0, byte(len(exif) + 2)}, exif...)
	source = append(source, pic.Bytes()[2:]...)
	source = append(source, []byte("gain map payload")...)
	if jpegOrientation(bytes.NewReader(source)) != 6 {
		t.Fatal("fixture must carry a non-default orientation")
	}

	store := newImageStore(t.TempDir(), "")
	store.client.Transport = imageTestTransport(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(source))}, nil
	})
	const url = "https://image.coolapk.com/feed/a-uhdr@4x3.jpg"
	path, err := store.fetch(t.Context(), url)
	if err != nil {
		t.Fatal(err)
	}
	preview, err := store.fetchPicture(t.Context(), url)
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(preview)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := jpeg.DecodeConfig(f)
	f.Close()
	if err != nil || cfg.Width != 4 || cfg.Height != 3 {
		t.Fatalf("SDR preview must be upright: %+v, %v", cfg, err)
	}
	got, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(got, source) {
		t.Fatalf("stored original differs from the response: %v", err)
	}
}

func TestLivePhotoVideoIsCachedByCover(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.UserAgent() != "Coolapk test" {
			t.Errorf("missing CDN User-Agent, got %q", r.UserAgent())
		}
		w.Header().Set("Content-Type", "video/mp4")
		io.WriteString(w, "test video")
	}))
	defer server.Close()
	store := newImageStore(t.TempDir(), "Coolapk test")
	const cover = "https://image.coolapk.com/feed/a-livepic@600x800.jpg"
	resolve := func(_ context.Context, url string) (string, error) {
		if url != cover {
			t.Errorf("resolved cover %q", url)
		}
		return server.URL + "/signed.mp4?t=1", nil
	}
	file, err := store.fetchLivePhoto(t.Context(), cover, resolve)
	if err != nil {
		t.Fatal(err)
	}
	got, err := store.fetchLivePhoto(t.Context(), cover, func(context.Context, string) (string, error) {
		return "", errors.New("an already cached video was resolved again")
	})
	if got != file || err != nil || filepath.Ext(got) != ".mp4" {
		t.Fatalf("cached video = %q, %v, want %q", got, err, file)
	}
}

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

func TestPictureKeepsItsFileWhileItsAddressStays(t *testing.T) {
	store := newImageStore(t.TempDir(), "")
	url := "https://image.coolapk.com/feed/photo-uhdr@900x600.jpg.m.jpg"
	want := store.pathOf(url)
	var picture bytes.Buffer
	if err := jpeg.Encode(&picture, image.NewGray(image.Rect(0, 0, 2, 2)), nil); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(want, picture.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	var page *core.Signal[int]
	var seen []string
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		a := &App{cx: cx, images: store}
		page = core.NewSignal(cx, 0)
		file := a.imageFile(cx, func() string { page.Get(); return url })
		cx.Effect(func() { seen = append(seen, file()) })
		return core.View{}
	})
	app.WaitUntil(time.Second, func() bool { return len(seen) > 0 && seen[len(seen)-1] == want })
	seen = nil
	for next := 1; next <= 3; next++ {
		app.Post(func() { page.Set(next) })
	}
	app.Settle()
	for _, file := range seen {
		if file != want {
			t.Fatalf("turning pages showed the picture as %q, want %q throughout", seen, want)
		}
	}
}
