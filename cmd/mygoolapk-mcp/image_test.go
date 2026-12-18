package main

import (
	"errors"
	"net/http"
	"strings"
	"testing"
)

type redirectTransport struct{ calls int }

func (tr *redirectTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	tr.calls++
	location := "https://image.coolapk.com/photo.jpg"
	if tr.calls > 1 {
		location = "https://outside.example/photo.jpg"
	}
	return &http.Response{
		StatusCode: http.StatusFound,
		Header:     http.Header{"Location": {location}},
		Body:       http.NoBody,
		Request:    req,
	}, nil
}

func TestImageRedirectStaysOnCoolapk(t *testing.T) {
	tr := &redirectTransport{}
	client := *imageClient
	client.Transport = tr
	_, err := client.Get("http://image.coolapk.com/photo.jpg")
	if !errors.Is(err, errImageURL) || tr.calls != 2 {
		t.Fatalf("got %d requests and error %v, want only the two Coolapk requests", tr.calls, err)
	}
}

func TestImageContainerTypes(t *testing.T) {
	for _, ext := range []string{"avif", "heic", "heif"} {
		link := "https://image.coolapk.com/pic." + ext
		brand := ext
		if ext == "heif" {
			brand = "mif1"
		}
		got, err := imageType([]byte("\x00\x00\x00\x14ftypmif1\x00\x00\x00\x00"+brand), link)
		if err != nil || got != "image/"+ext {
			t.Errorf("%s: got %q, %v", ext, got, err)
		}
		if _, err := imageType(nil, link); err == nil || strings.Contains(err.Error(), "medium") {
			t.Errorf("%s: invalid size hint: %v", ext, err)
		}
	}
}
