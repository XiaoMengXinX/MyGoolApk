package app

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"app/internal/backend"
)

func TestSplitVideoRelayPreservesByteRanges(t *testing.T) {
	const referer = "https://www.bilibili.com/"
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Referer") != referer {
			t.Error("CDN request is missing its referer")
		}
		http.ServeContent(w, r, "track.m4s", time.Time{}, strings.NewReader(r.URL.Path))
	}))
	defer source.Close()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	video, err := relaySplitVideo(ctx, backend.Video{
		StreamURL: source.URL + "/video", AudioURL: source.URL + "/audio",
		Headers: map[string]string{"Referer": referer},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, track := range []struct{ url, mime, data string }{
		{video.StreamURL, "video/mp4", "vid"},
		{video.AudioURL, "audio/mp4", "aud"},
	} {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, track.url, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Range", "bytes=1-3")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != http.StatusPartialContent || resp.Header.Get("Content-Range") != "bytes 1-3/6" ||
			resp.Header.Get("Content-Type") != track.mime || string(body) != track.data {
			t.Fatalf("relay response: status=%d range=%q type=%q body=%q", resp.StatusCode,
				resp.Header.Get("Content-Range"), resp.Header.Get("Content-Type"), body)
		}
	}
}
