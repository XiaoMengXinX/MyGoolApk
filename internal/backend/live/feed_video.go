package live

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strings"

	"app/internal/backend"
)

func videoStreamURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if strings.HasPrefix(raw, "//") {
		raw = "https:" + raw
	}
	u, err := url.Parse(raw)
	if err == nil && u.Host != "" && (u.Scheme == "https" || u.Scheme == "http") {
		return raw
	}
	return ""
}

func embeddedJSON(data json.RawMessage) json.RawMessage {
	data = bytes.TrimSpace(data)
	if len(data) > 0 && data[0] == '"' {
		var raw string
		if json.Unmarshal(data, &raw) == nil {
			return json.RawMessage(raw)
		}
	}
	return data
}

func readVideoStreams(video *backend.Video, requests, playHeaders json.RawMessage) {
	decoder := json.NewDecoder(bytes.NewReader(embeddedJSON(requests)))
	if token, err := decoder.Token(); err == nil && token == json.Delim('{') {
		for decoder.More() {
			if _, err := decoder.Token(); err != nil {
				break
			}
			var item json.RawMessage
			if err := decoder.Decode(&item); err != nil {
				break
			}
			item = embeddedJSON(item)
			record, err := decodeAPIObject(item)
			if err != nil {
				continue
			}
			fromType := strings.ToLower(firstAPIString(record, "fromType", "from_type"))
			switch fromType {
			case "localvideo":
				if stream := videoStreamURL(firstAPIString(record, "0", "url", "url0")); stream != "" {
					video.StreamURL = stream
				}
			case "":
			default:
				video.StreamParams = string(item)
				// The 480p Bilibili variant is AVC. The 360p variant used by
				// default can carry HEVC tagged hev1, which AVFoundation won't display.
				if fromType == "bilibilinormal20230704" && apiInt(record, "2") == 32 {
					video.AVCStreamParams = video.StreamParams
				}
			}
		}
	}
	headers, _ := decodeAPIObject(embeddedJSON(playHeaders))
	for name, raw := range headers {
		value, _ := raw.(string)
		switch {
		case strings.EqualFold(name, "referer") && videoStreamURL(value) != "":
			name = "Referer"
		case strings.EqualFold(name, "user-agent") && value != "" && !strings.ContainsAny(value, "\r\n"):
			name = "User-Agent"
		default:
			continue
		}
		if video.Headers == nil {
			video.Headers = make(map[string]string)
		}
		video.Headers[name] = value
	}
}

func (b *coolapkBackend) ResolveFeedVideo(ctx context.Context, video backend.Video) (backend.Video, error) {
	if video.StreamURL != "" {
		return video, nil
	}
	if video.StreamParams == "" {
		return backend.Video{}, errors.New("没有可用的站内播放地址")
	}
	response, err := b.client.ResolveFeedVideoWithCtx(ctx, video.StreamParams)
	if err != nil {
		return backend.Video{}, err
	}
	obj, err := decodeAPIObject(response.Data)
	if err == nil {
		video.StreamURL = firstVideoStream(obj, "urlList", "url_list")
		video.AudioURL = firstVideoStream(obj, "audioList", "audio_list")
	}
	if video.StreamURL == "" {
		return backend.Video{}, errors.New("酷安未返回可用的播放地址")
	}
	return video, nil
}

func firstVideoStream(obj map[string]any, keys ...string) string {
	for _, key := range keys {
		for _, value := range apiStrings(obj, key) {
			if stream := videoStreamURL(value); stream != "" {
				return stream
			}
		}
	}
	return ""
}
