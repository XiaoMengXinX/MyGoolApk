package main

import (
	"context"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestHTTPTokenConcurrentFirstStart(t *testing.T) {
	t.Setenv("MYGOOLAPK_MCP_TOKEN", "")
	dir := t.TempDir()
	var tokens [8]string
	var wg sync.WaitGroup
	for i := range tokens {
		wg.Go(func() {
			token, err := httpToken(dir)
			if err != nil {
				t.Error(err)
			}
			tokens[i] = token
		})
	}
	wg.Wait()
	data, err := os.ReadFile(filepath.Join(dir, "http-token"))
	if err != nil {
		t.Fatal(err)
	}
	for _, token := range tokens {
		if token == "" || token != strings.TrimSpace(string(data)) {
			t.Fatal("a server started with a different key")
		}
	}
}

func TestHTTPShutdownDrainsActiveRequest(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	closing := make(chan struct{})
	done := make(chan error, 1)
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		stop()
		<-closing
		select {
		case err := <-done:
			t.Errorf("server returned during active request: %v", err)
			done <- err
		default:
		}
		io.WriteString(w, "finished")
	})}
	srv.RegisterOnShutdown(func() { close(closing) })
	go func() { done <- runHTTP(ctx, srv, listener) }()
	resp, err := http.Get("http://" + listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil || string(body) != "finished" {
		t.Fatalf("incomplete response: %q, %v", body, err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
