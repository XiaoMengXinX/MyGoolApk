package app

import (
	"context"
	"crypto/rand"
	"io"
	"net"
	"net/http"
	"time"

	"app/internal/backend"
	"app/internal/diaglog"
)

// AVFoundation can load Coolapk's separate MP4 tracks using its standard
// HTTP loader. The relay supplies the CDN headers and media types it needs.
func relaySplitVideo(ctx context.Context, video backend.Video) (backend.Video, error) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return backend.Video{}, err
	}
	prefix := "/" + rand.Text()
	mux := http.NewServeMux()
	for _, track := range []struct{ path, source, contentType string }{
		{prefix + "/video.mp4", video.StreamURL, "video/mp4"},
		{prefix + "/audio.m4a", video.AudioURL, "audio/mp4"},
	} {
		mux.HandleFunc("GET "+track.path, func(w http.ResponseWriter, r *http.Request) {
			req, err := http.NewRequestWithContext(r.Context(), r.Method, track.source, nil)
			if err != nil {
				http.Error(w, "Invalid media URL", http.StatusBadGateway)
				return
			}
			for name, value := range video.Headers {
				req.Header.Set(name, value)
			}
			if span := r.Header.Get("Range"); span != "" {
				req.Header.Set("Range", span)
			}
			req.Header.Set("Accept-Encoding", "identity")
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				if r.Context().Err() == nil {
					diaglog.Warnf("video relay %s: %v", diaglog.URL(track.source), err)
				}
				http.Error(w, "Media request failed", http.StatusBadGateway)
				return
			}
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent && resp.StatusCode != http.StatusRequestedRangeNotSatisfiable {
				diaglog.Warnf("video relay %s: HTTP %d", diaglog.URL(track.source), resp.StatusCode)
				http.Error(w, "Media source unavailable", http.StatusBadGateway)
				return
			}
			for _, name := range []string{"Content-Length", "Accept-Ranges", "Content-Range"} {
				if value := resp.Header.Get(name); value != "" {
					w.Header().Set(name, value)
				}
			}
			w.Header().Set("Content-Type", track.contentType)
			w.WriteHeader(resp.StatusCode)
			_, _ = io.Copy(w, resp.Body)
		})
	}
	server := &http.Server{
		Handler: mux, ReadHeaderTimeout: 5 * time.Second,
		BaseContext: func(net.Listener) context.Context { return ctx },
	}
	context.AfterFunc(ctx, func() { _ = server.Close() })
	go func() { _ = server.Serve(listener) }()
	base := "http://" + listener.Addr().String() + prefix
	relayed := video
	relayed.StreamURL = base + "/video.mp4"
	relayed.AudioURL = base + "/audio.m4a"
	relayed.Headers = nil
	return relayed, nil
}
