package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"app/internal/backend"
)

func TestCheckUpdate(t *testing.T) {
	for _, tc := range []struct {
		current, latest, want string
	}{
		{"v0.9.0", "v0.10.0", "有新版本"},
		{"v0.1.0-dev", "v0.1.0", "有新版本"},
		{"v0.1.0", "v0.1.0", "已是最新"},
		{"v0.2.0", "v0.1.0", "高于最新"},
		{"dev", "v0.1.0", "无法比较"},
		{"v0.1.0-dev", "", "暂无正式版"},
	} {
		t.Run(tc.current+"-"+tc.latest, func(t *testing.T) {
			api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if tc.latest == "" {
					http.NotFound(w, r)
					return
				}
				fmt.Fprintf(w, `{"tag_name":%q,"body":"支持评分趋势"}`, tc.latest)
			}))
			defer api.Close()
			u := updateChecker{current: tc.current, endpoint: api.URL}
			got, err := u.check(t.Context())
			if err != nil || !strings.Contains(got, tc.current) || !strings.Contains(got, tc.want) {
				t.Fatalf("check = %q, %v", got, err)
			}
			if tc.latest != "" && (!strings.Contains(got, releasePage+tc.latest) || !strings.Contains(got, "支持评分趋势")) {
				t.Fatalf("missing release details: %s", got)
			}
		})
	}
}

type channelBackend struct{ backend.Backend }

func (channelBackend) MainConfig(context.Context) (backend.MainConfig, error) {
	return backend.MainConfig{}, nil
}

func TestUpdateNotice(t *testing.T) {
	var requests atomic.Int32
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		fmt.Fprint(w, `{"tag_name":"v0.2.0","body":"新增工具"}`)
	}))
	defer api.Close()
	dir := t.TempDir()
	ctx := t.Context()
	start := func() *updateChecker {
		u := &updateChecker{current: "v0.1.0", endpoint: api.URL, dir: dir}
		u.refresh(ctx)
		return u
	}
	start() // A client that only lists tools leaves the notice for the next one.
	u := start()
	if requests.Load() != 1 {
		t.Fatal("restart repeated the automatic check")
	}
	st, ct := mcp.NewInMemoryTransports()
	ss, err := newServer(channelBackend{}, u).Connect(ctx, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ss.Close()
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	cs, err := client.Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	call := func(name string) []mcp.Content {
		t.Helper()
		r, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: name})
		if err != nil || r.IsError {
			t.Fatalf("%s: %v, %v", name, r, err)
		}
		return r.Content
	}
	first, second := call("list_channels"), call("list_channels")
	if len(first) != 2 || len(second) != 1 || first[0].(*mcp.TextContent).Text != second[0].(*mcp.TextContent).Text ||
		!strings.Contains(first[1].(*mcp.TextContent).Text, "v0.2.0") {
		t.Fatalf("unexpected tool results: %v, %v", first, second)
	}
	if start().notice() != "" {
		t.Fatal("restart repeated the same notice")
	}
	got := call("check_update")
	if len(got) != 1 || !strings.Contains(got[0].(*mcp.TextContent).Text, "新增工具") || requests.Load() != 2 {
		t.Fatal("explicit check did not fetch the release notes")
	}
}

func TestAutomaticCheckAfterFailure(t *testing.T) {
	var requests atomic.Int32
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if requests.Add(1) == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		fmt.Fprint(w, `{"tag_name":"v0.3.0"}`)
	}))
	defer api.Close()
	u := updateChecker{current: "v0.2.0", endpoint: api.URL, dir: t.TempDir()}
	u.refresh(t.Context())
	u.refresh(t.Context())
	if u.notice() != "" || requests.Load() != 1 {
		t.Fatal("automatic check should stay silent and wait after a failure")
	}
	old := time.Now().Add(-24 * time.Hour)
	if err := os.Chtimes(filepath.Join(u.dir, "update-check"), old, old); err != nil {
		t.Fatal(err)
	}
	u.refresh(t.Context())
	if !strings.Contains(u.notice(), "v0.3.0") {
		t.Fatal("missing notice after the next daily check")
	}
}
