package main

import (
	"errors"
	"net/http"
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
