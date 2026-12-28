package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	neturl "net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/nsgo-dev/nsgo/core"

	"app/internal/diaglog"
)

const (
	imageCacheMB             = 1 << 20
	defaultImageCacheLimitMB = 500
	maxImageCacheLimitMB     = 1000
	imageIdleTimeout         = 30 * time.Second
)

// imageStore keeps pictures on disk. Coolapk's CDN answers only requests
// that carry the app's user agent, which the system's image loader does not
// send, so the store downloads them and the views show the files.
type imageStore struct {
	dir          string
	userAgent    atomic.Value // string
	client       *http.Client
	slots        chan struct{}
	cacheLimitMB atomic.Int64
	uprightRaw   sync.Map

	mu         sync.Mutex
	inflight   map[string]*download
	cacheBytes int64 // -1 until the existing files have been counted
}

type download struct {
	done            chan struct{}
	err             error
	received, total atomic.Int64
	idle            *time.Timer
	// waiters are the fetches that wait for it; when the last gives up, the
	// download stops and frees its slot for the pictures still on screen.
	waiters int
	cancel  context.CancelFunc
}

func (d *download) Write(p []byte) (int, error) {
	d.idle.Reset(imageIdleTimeout)
	d.received.Add(int64(len(p)))
	return len(p), nil
}

func newImageStore(dir, userAgent string) *imageStore {
	s := &imageStore{
		dir:        dir,
		client:     &http.Client{},
		slots:      make(chan struct{}, 6),
		inflight:   make(map[string]*download),
		cacheBytes: -1,
	}
	s.userAgent.Store(userAgent)
	s.cacheLimitMB.Store(defaultImageCacheLimitMB)
	return s
}

func (s *imageStore) pathOf(url string) string {
	if isHDRPhoto(url) {
		// Earlier versions could cache a JPEG re-encoded without its gain map.
		url = "hdr-original:" + url
	} else if !strings.HasPrefix(url, "live-video:") {
		// Older picture entries may contain a JPEG with its EXIF removed.
		url = "original:" + url
	}
	sum := sha256.Sum256([]byte(url))
	return filepath.Join(s.dir, hex.EncodeToString(sum[:16]))
}

// cached returns the file of url when it was downloaded before.
func (s *imageStore) cached(url string) (string, bool) {
	p := s.pathOf(url)
	if _, err := os.Stat(p); err == nil {
		return p, true
	}
	return "", false
}

// fetch returns the file of url, downloading it unless it is on disk. Calls
// for one url share a download, which stops once every call's ctx is done.
func (s *imageStore) fetch(ctx context.Context, url string) (string, error) {
	return s.fetchMedia(ctx, s.pathOf(url), func(ctx context.Context, path string, d *download) error {
		return s.download(ctx, url, path, "", d)
	})
}

func (s *imageStore) fetchPicture(ctx context.Context, url string) (string, error) {
	if path, ok := s.cachedPictureFile(url); ok {
		return path, nil
	}
	path, err := s.fetch(ctx, url)
	if err != nil {
		return path, err
	}
	source, err := os.Open(path)
	if err != nil {
		return "", err
	}
	orientation := jpegOrientation(source)
	if orientation == 1 {
		original, _ := source.Stat()
		source.Close()
		s.mu.Lock()
		if current, err := os.Stat(path); err == nil && os.SameFile(original, current) {
			s.uprightRaw.Store(path, true)
		}
		s.mu.Unlock()
		return path, nil
	}
	source.Close()
	return s.fetchMedia(ctx, s.pathOf("upright:"+url), func(ctx context.Context, target string, _ *download) error {
		select {
		case s.slots <- struct{}{}:
		case <-ctx.Done():
			return ctx.Err()
		}
		defer func() { <-s.slots }()
		temp, err := uprightJPEG(path, orientation)
		if err != nil {
			diaglog.Warnf("image %s: orientation: %v", diaglog.URL(url), err)
			return err
		}
		defer os.Remove(temp)
		return s.storeDownload(temp, target)
	})
}

func (s *imageStore) cachedPictureFile(url string) (string, bool) {
	if _, ok := s.uprightRaw.Load(s.pathOf(url)); ok {
		return s.cached(url)
	}
	return s.cached("upright:" + url)
}

func (s *imageStore) fetchLivePhoto(ctx context.Context, cover string, resolve func(context.Context, string) (string, error)) (string, error) {
	return s.fetchMedia(ctx, s.pathOf("live-video:"+cover)+".mp4", func(ctx context.Context, path string, d *download) error {
		url, err := resolve(ctx, cover)
		if err != nil {
			return err
		}
		return s.download(ctx, url, path, "video/mp4", d)
	})
}

// downloadPercent returns -1 while there is no known byte total or the
// download has handed the remaining work to the file writer or decoder.
func (s *imageStore) downloadPercent(url string) (int, bool) {
	key := s.pathOf(url)
	if !s.mu.TryLock() {
		return 0, false // a cache trim may be in progress
	}
	d := s.inflight[key]
	s.mu.Unlock()
	if d != nil {
		total, received := d.total.Load(), d.received.Load()
		if total > 0 && received < total {
			return int(100 * float64(received) / float64(total)), true
		}
	}
	return -1, true
}

func (s *imageStore) fetchMedia(ctx context.Context, path string, downloadFile func(context.Context, string, *download) error) (string, error) {
	s.mu.Lock()
	if _, err := os.Stat(path); err == nil {
		s.mu.Unlock()
		return path, nil
	}
	d := s.inflight[path]
	if d == nil {
		downloadCtx, cancel := context.WithCancel(context.Background())
		d = &download{done: make(chan struct{}), cancel: cancel}
		s.inflight[path] = d
		go func() {
			d.err = downloadFile(downloadCtx, path, d)
			cancel()
			s.mu.Lock()
			if s.inflight[path] == d {
				delete(s.inflight, path)
			}
			s.mu.Unlock()
			close(d.done)
		}()
	}
	d.waiters++
	s.mu.Unlock()
	select {
	case <-d.done:
		if d.err != nil {
			return "", d.err
		}
		return path, nil
	case <-ctx.Done():
		s.mu.Lock()
		if d.waiters--; d.waiters == 0 {
			d.cancel()
			if s.inflight[path] == d {
				delete(s.inflight, path)
			}
		}
		s.mu.Unlock()
		return "", ctx.Err()
	}
}

func (s *imageStore) download(ctx context.Context, url, path, media string, d *download) (err error) {
	select {
	case s.slots <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-s.slots }()
	started := time.Now()
	var size int64
	defer func() {
		if ctx.Err() != nil {
			return
		}
		elapsed := time.Since(started)
		label := imageLabel(url)
		diaglog.ObserveNamed("image", label, elapsed, err == nil)
		if err != nil {
			diaglog.Warnf("image %s failed after %dms: %v", label, elapsed.Milliseconds(), err)
			return
		}
		diaglog.Count("image_bytes", size)
		diaglog.Debugf("image %s %dKB in %dms", label, size>>10, elapsed.Milliseconds())
	}()
	requestCtx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	req, err := http.NewRequestWithContext(requestCtx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", s.userAgent.Load().(string))
	// Weibo's image CDN validates the source site of the preview request.
	if strings.HasSuffix(req.URL.Hostname(), ".sinaimg.cn") {
		req.Header.Set("Referer", "https://weibo.com/")
	}
	d.idle = time.AfterFunc(imageIdleTimeout, func() { cancel(context.DeadlineExceeded) })
	defer func() {
		d.idle.Stop()
		if context.Cause(requestCtx) == context.DeadlineExceeded && errors.Is(err, context.Canceled) {
			err = context.DeadlineExceeded
		}
	}()
	resp, err := s.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	d.idle.Reset(imageIdleTimeout)
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("CDN: %s", resp.Status)
	}
	limitMB := s.cacheLimitMB.Load()
	if resp.ContentLength > limitMB*imageCacheMB {
		return fmt.Errorf("image exceeds the %d MB cache limit", limitMB)
	}
	if media != "" {
		kind, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
		if kind != media {
			return fmt.Errorf("CDN: expected %s, got %q", media, kind)
		}
	}
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(s.dir, "dl-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	d.total.Store(resp.ContentLength)
	body := io.LimitReader(resp.Body, limitMB*imageCacheMB+1)
	if size, err = io.Copy(tmp, io.TeeReader(body, d)); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if size > limitMB*imageCacheMB {
		return fmt.Errorf("image exceeds the %d MB cache limit", limitMB)
	}
	return s.storeDownload(tmp.Name(), path)
}

// imageLabel names an image in the log by its host and path, or by its
// host alone for a private message's picture.
func imageLabel(raw string) string {
	u, err := neturl.Parse(raw)
	if err != nil {
		return "invalid URL"
	}
	if strings.HasPrefix(u.Host, "message-pic") {
		return u.Host
	}
	return diaglog.URLOf(u)
}

func (s *imageStore) storeDownload(temp, path string) error {
	info, err := os.Stat(temp)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	limitMB := s.cacheLimitMB.Load()
	if info.Size() > limitMB*imageCacheMB {
		return fmt.Errorf("image exceeds the %d MB cache limit", limitMB)
	}
	if err := os.Rename(temp, path); err != nil {
		return err
	}
	if s.cacheBytes >= 0 {
		s.cacheBytes += info.Size()
	}
	if err := s.trimCacheLocked(limitMB*imageCacheMB, path); err != nil {
		diaglog.Warnf("image cache: %v", err)
	}
	return nil
}

func (s *imageStore) trimCache() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.trimCacheLocked(s.cacheLimitMB.Load()*imageCacheMB, "")
}

func (s *imageStore) trimCacheLocked(limit int64, keep string) error {
	if s.cacheBytes >= 0 && s.cacheBytes <= limit {
		return nil
	}
	var files []os.FileInfo
	var bytes int64
	if err := s.visitCache(func(entry os.DirEntry) error {
		info, err := entry.Info()
		if err == nil {
			files = append(files, info)
			bytes += info.Size()
		}
		return err
	}); err != nil {
		s.cacheBytes = -1
		return err
	}
	var result error
	if bytes > limit {
		slices.SortFunc(files, func(a, b os.FileInfo) int { return a.ModTime().Compare(b.ModTime()) })
		// Leave room for a batch of downloads. A full cache would otherwise
		// rescan and sort the entire directory for each new thumbnail.
		target := limit - limit/10
		for _, info := range files {
			if bytes <= target {
				break
			}
			path := filepath.Join(s.dir, info.Name())
			// The newly downloaded file must still be readable by its caller.
			if path == keep {
				continue
			}
			if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
				result = errors.Join(result, err)
				continue
			}
			s.uprightRaw.Delete(path)
			bytes -= info.Size()
		}
	}
	s.cacheBytes = bytes
	return result
}

// cacheSize and clearCache work on completed image files. In-flight
// downloads keep their temporary files and may refill the cache.
func (s *imageStore) cacheSize() (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var size int64
	err := s.visitCache(func(entry os.DirEntry) error {
		info, err := entry.Info()
		if err == nil {
			size += info.Size()
		}
		return err
	})
	return size, err
}

func (s *imageStore) clearCache() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cacheBytes = -1
	s.uprightRaw.Clear()
	return s.visitCache(func(entry os.DirEntry) error {
		return os.Remove(filepath.Join(s.dir, entry.Name()))
	})
}

func (s *imageStore) visitCache(visit func(os.DirEntry) error) error {
	entries, err := os.ReadDir(s.dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var result error
	for _, entry := range entries {
		if entry.Type().IsRegular() && (!strings.HasPrefix(entry.Name(), "dl-") || len(s.inflight) == 0) {
			result = errors.Join(result, visit(entry))
		}
	}
	return result
}

// pic shows the picture at url, which may change as a list row moves to
// another item. Until it is on disk the view shows the placeholder color
// its class names.
func (a *App) pic(cx *core.Scope, url func() string, fit core.ResizeMode, class string, style core.Style) core.Node {
	return cachedPicture(a.imageFile(cx, url), fit, class, style)
}

func (a *App) imageFile(cx *core.Scope, url func() string) func() string {
	file := a.loadImageFile(cx, url, nil)
	return func() string { return file().path }
}

type imageFileResult struct {
	path            string
	loading, failed bool
}

func (a *App) loadImageFile(cx *core.Scope, url func() string, raw func() bool) func() imageFileResult {
	type source struct {
		url string
		raw bool
	}
	platform := cx.Env().OS()
	// ImageIO applies EXIF itself. The other native decoders display stored pixels.
	needsUpright := platform == core.OSAndroid || platform == core.OSWindows || platform == core.OSLinux
	src := core.NewSignal(cx, imageFileResult{})
	// Callers' url funcs may read signals that leave the address unchanged,
	// as a pager reads its page; loading again would blank an HDR photo.
	key := core.NewMemo(cx, func() source { return source{url(), raw != nil && raw()} })
	cx.Effect(func() {
		k := key.Get()
		if k.url == "" {
			src.Set(imageFileResult{})
			return
		}
		load, cached := a.images.fetch, a.images.cached
		if !k.raw && needsUpright {
			load, cached = a.images.fetchPicture, a.images.cachedPictureFile
		}
		if p, ok := cached(k.url); ok {
			src.Set(imageFileResult{path: p})
			return
		}
		src.Set(imageFileResult{loading: true})
		// A row the list rebinds, or a page that closes, stops waiting.
		ctx, cancel := context.WithCancel(context.Background())
		cx.Cleanup(cancel)
		go func() {
			p, err := load(ctx, k.url)
			if ctx.Err() != nil {
				return
			}
			cx.Post(func() {
				if ctx.Err() == nil && key.GetUntracked() == k {
					src.Set(imageFileResult{path: p, failed: err != nil})
				}
			})
		}()
	})
	return src.Get
}

func cachedPicture(path func() string, fit core.ResizeMode, class string, style core.Style) core.Image {
	return core.Image{
		Class:      class,
		Style:      style,
		ResizeMode: fit,
		// A picture that is already on disk should not fade in: Android fades over 300 ms
		// by default, and a view that is rebound mid-fade can be left transparent.
		FadeDuration: time.Millisecond,
		SourceFunc:   func() core.ImageSource { return core.Src(path()) },
	}
}

// picOf is pic for a url that never changes.
func (a *App) picOf(cx *core.Scope, url string, fit core.ResizeMode, class string, style core.Style) core.Node {
	return a.pic(cx, func() string { return url }, fit, class, style)
}
