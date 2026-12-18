package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"app/internal/backend"
	"app/internal/diaglog"
	"app/internal/imageformat"
)

// maxImageBytes is the largest picture the tool returns, the size the Claude
// API takes for one image.
const maxImageBytes = 5 << 20

type imageIn struct {
	URL  string `json:"url" jsonschema:"图片地址，取自其他工具结果中的图片链接"`
	Size string `json:"size,omitempty" jsonschema:"thumb 宽720、medium 宽1080（默认）、original 原图"`
}

// imageVariant is the CDN address of a picture at size. image.coolapk.com
// serves JPEG variants at a suffix: .s.jpg 720 and .m.jpg 1080 pixels wide,
// keeping the ratio. GIFs come back as one frame, and some formats and
// directories have no variants, so those load the original.
func imageVariant(raw, size string) string {
	p, ok := strings.CutPrefix(raw, "https://image.coolapk.com/")
	if size == "original" || !ok || strings.Contains(p, "?") || strings.HasPrefix(p, "goods_cover/") {
		return raw
	}
	for _, suffix := range [...]string{".xs.jpg", ".s.jpg", ".m.jpg", ".s2x.jpg"} {
		if strings.HasSuffix(raw, suffix) {
			return raw
		}
	}
	switch strings.ToLower(path.Ext(p)) {
	case ".gif", ".webp", ".apng", ".avif", ".heic", ".heif":
		return raw
	}
	return raw + map[string]string{"thumb": ".s.jpg", "medium": ".m.jpg"}[size]
}

func (t tools) getImage(ctx context.Context, in imageIn) ([]mcp.Content, error) {
	size, err := choose("size", in.Size, map[string]string{"thumb": "thumb", "medium": "medium", "original": "original"}, "medium")
	if err != nil {
		return nil, err
	}
	raw := strings.TrimSpace(in.URL)
	if strings.HasPrefix(raw, "//") {
		raw = "https:" + raw
	}
	u, err := url.Parse(raw)
	// The request carries the app's identity, so it goes to Coolapk only.
	if err != nil || !imageURLAllowed(u) {
		return nil, errImageURL
	}
	link := imageVariant(raw, size)
	data, mime, err := t.download(ctx, link)
	if err != nil {
		return nil, err
	}
	return []mcp.Content{
		&mcp.ImageContent{Data: data, MIMEType: mime},
		&mcp.TextContent{Text: fmt.Sprintf("%s，%d KB", link, len(data)>>10)},
	}, nil
}

var errImageURL = errors.New("只能读取 coolapk.com 的图片")

func imageURLAllowed(u *url.URL) bool {
	return (u.Scheme == "https" || u.Scheme == "http") && backend.IsCoolapkHost(u.Hostname())
}

var imageClient = &http.Client{
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if !imageURLAllowed(req.URL) {
			return errImageURL
		}
		// A custom policy replaces net/http's default redirect limit.
		if len(via) >= 10 {
			return errors.New("图片重定向次数过多")
		}
		return nil
	},
}

// download reads a picture as the app does: the CDN answers HTTP 567 to
// any other User-Agent.
func (t tools) download(ctx context.Context, link string) ([]byte, string, error) {
	start := time.Now()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("User-Agent", t.b.UserAgent())
	resp, err := imageClient.Do(req)
	if err != nil {
		diaglog.Warnf("image: %s failed: %v", diaglog.URL(link), err)
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		diaglog.Warnf("image: %s HTTP %d", diaglog.URL(link), resp.StatusCode)
		return nil, "", fmt.Errorf("图片请求失败：HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxImageBytes+1))
	if err != nil {
		return nil, "", err
	}
	mime, err := imageType(data, link)
	if err != nil {
		return nil, "", err
	}
	diaglog.Debugf("image: %s %d bytes in %v", diaglog.URL(link), len(data), time.Since(start).Round(time.Millisecond))
	return data, mime, nil
}

func imageType(data []byte, link string) (string, error) {
	hint := ""
	if imageVariant(link, "medium") != link {
		hint = "，可改用 size=medium"
	}
	if len(data) > maxImageBytes {
		return "", fmt.Errorf("图片超过 %d MB%s", maxImageBytes>>20, hint)
	}
	if media, _ := imageformat.ContainerType(data); media != "" {
		return media, nil
	}
	media := http.DetectContentType(data)
	if !strings.HasPrefix(media, "image/") {
		return "", fmt.Errorf("无法识别的图片格式（%s）%s", media, hint)
	}
	return media, nil
}
