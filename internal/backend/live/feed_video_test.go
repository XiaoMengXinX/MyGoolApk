package live

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"app/internal/backend"
	coolapk "github.com/XiaoMengXinX/CoolapkApi-Go"
)

func TestVideoResolvesQualityFromJSONString(t *testing.T) {
	info, err := json.Marshal(map[string]any{
		"requestParams": `{"32":{"fromType":"biliBiliNormal20230704","2":32},"16":{"fromType":"biliBiliNormal20230704","2":16}}`,
		"playHeaders":   `{"Referer":"https://www.bilibili.com/video/BV123"}`,
	})
	if err != nil {
		t.Fatal(err)
	}
	video := videoFromObject(map[string]any{"media_info": string(info)})
	if !strings.Contains(video.StreamParams, `"2":16`) || !strings.Contains(video.AVCStreamParams, `"2":32`) || video.Headers["Referer"] == "" {
		t.Fatalf("parsed video = %+v", video)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/v6/player/getUrl" || r.FormValue("params") != video.StreamParams {
			t.Errorf("unexpected resolver request %s %s", r.Method, r.URL)
		}
		_, _ = w.Write([]byte(`{"data":{"urlList":["//cdn.example/video.m4s"],"audioList":["https://cdn.example/audio.m4s"]}}`))
	}))
	defer server.Close()
	client := coolapk.New()
	client.APIEndpoint = server.URL + "/v6"
	b := &coolapkBackend{client: client}
	ready, err := b.ResolveFeedVideo(t.Context(), *video)
	if err != nil || ready.StreamURL != "https://cdn.example/video.m4s" || ready.AudioURL != "https://cdn.example/audio.m4s" {
		t.Fatalf("resolved video = %+v, %v", ready, err)
	}
	var direct backend.Video
	readVideoStreams(&direct, json.RawMessage(`{"normal":{"fromType":"localVideo","0":"https://cdn.example/video.mp4"}}`), nil)
	if direct.StreamURL == "" {
		t.Fatal("direct local video was not recognized")
	}
}

func TestHostedVideoRequestsFreshPlaybackURL(t *testing.T) {
	const unsigned = "https://video-qc.coolapk.com/sample.mp4"
	const params = `{"fromType":"coolapkVideo","0":"https://video-qc.coolapk.com/sample.mp4?feedId=42"}`
	v := videoFromObject(map[string]any{"media_url": unsigned, "video_url": unsigned, "media_info": map[string]any{"requestParams": map[string]json.RawMessage{"普通": json.RawMessage(params)}}})
	if v.URL != "" || v.StreamURL != "" || v.StreamParams != params {
		t.Fatalf("unsigned asset taken as playable: %+v", v)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.FormValue("params") != params {
			t.Errorf("unexpected quality params: %q", r.FormValue("params"))
		}
		_, _ = w.Write([]byte(`{"data":{"urlList":["https://video-qc.coolapk.com/sample.mp4?sign=fixture"]}}`))
	}))
	defer server.Close()
	client := coolapk.New()
	client.APIEndpoint = server.URL + "/v6"
	ready, err := (&coolapkBackend{client: client}).ResolveFeedVideo(t.Context(), *v)
	if err != nil || ready.StreamURL != unsigned+"?sign=fixture" {
		t.Fatalf("video=%+v err=%v", ready, err)
	}
}
