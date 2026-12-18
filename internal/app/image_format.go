package app

import (
	"io"
	"mime"
	"net/http"
	"os"
	"path"
	"strings"

	"app/internal/imageformat"
)

func imageURLPath(url string) string {
	if end := strings.IndexAny(url, "?#"); end >= 0 {
		return url[:end]
	}
	return url
}

func imageURLExt(url string) string {
	return strings.ToLower(path.Ext(imageURLPath(url)))
}

func viewerUsesOriginal(url string) bool {
	if isHDRPhoto(url) {
		return true
	}
	switch imageURLExt(url) {
	case ".gif", ".webp", ".png", ".apng", ".avif", ".heic", ".heif":
		return true
	}
	return false
}

func coolapkPhotoName(url string) string {
	scheme, hostPath, _ := strings.Cut(url, "://")
	if scheme != "http" && scheme != "https" {
		return ""
	}
	file, ok := strings.CutPrefix(hostPath, "image.coolapk.com/")
	if !ok {
		return ""
	}
	return strings.ToLower(path.Base(imageURLPath(file)))
}

func isHDRPhoto(url string) bool {
	return strings.Contains(coolapkPhotoName(url), "-uhdr")
}

func isLivePhoto(url string) bool {
	return strings.Contains(coolapkPhotoName(url), "livepic")
}

func imageFileSaveInfo(file, name string) (string, string, error) {
	f, err := os.Open(file)
	if err != nil {
		return "", "", err
	}
	defer f.Close()
	var header [512]byte
	n, err := io.ReadFull(f, header[:])
	if err != nil && err != io.ErrUnexpectedEOF {
		return "", "", err
	}
	name, media := imageSaveInfo(name, header[:n])
	return name, media, nil
}

// Keep the filename and MIME consistent with the bytes sent to the photo library.
func imageSaveInfo(name string, header []byte) (string, string) {
	oldExt := path.Ext(name)
	ext := strings.ToLower(oldExt)
	media := http.DetectContentType(header)
	switch media {
	case "image/jpeg":
		if ext != ".jpeg" {
			ext = ".jpg"
		}
	case "image/png":
		if ext != ".apng" {
			ext = ".png"
		}
	case "image/gif":
		ext = ".gif"
	case "image/webp":
		ext = ".webp"
	default:
		if kind, suffix := imageformat.ContainerType(header); kind != "" {
			media, ext = kind, suffix
		} else if media == "application/octet-stream" {
			if declared := mime.TypeByExtension(ext); strings.HasPrefix(declared, "image/") {
				media = declared
			}
		}
	}
	if !strings.EqualFold(ext, oldExt) {
		name = strings.TrimSuffix(name, oldExt) + ext
	}
	return name, media
}
