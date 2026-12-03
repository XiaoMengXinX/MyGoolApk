package live

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	coolapk "github.com/XiaoMengXinX/CoolapkApi-Go"
)

func TestFeedEditReadsSourceAndRejectsStaleDraft(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/v6/feed/changeDetail" || r.URL.Query().Get("id") != "100" {
			t.Errorf("unexpected write or endpoint: %s %s", r.Method, r.URL)
		}
		_, _ = w.Write([]byte(`{"data":{"id":100,"feedType":"feed","change_count":2,"message":"第一行<br>第二行 <a class=\"feed-link-url\" href=\"https://example.org\">查看链接</a> &amp; 文字"}}`))
	}))
	defer server.Close()
	client := coolapk.New()
	client.APIEndpoint = server.URL + "/v6"
	b := &coolapkBackend{client: client}
	draft, err := b.FeedEdit(t.Context(), "100")
	if err != nil {
		t.Fatal(err)
	}
	if draft.EditVersion != 2 || draft.Message != "第一行\n第二行 https://example.org & 文字" {
		t.Fatalf("unexpected edit draft: %+v", draft)
	}
	draft.EditVersion--
	if _, err := b.CreateFeed(t.Context(), draft); err == nil || !strings.Contains(err.Error(), "已有更新版本") {
		t.Fatalf("saving a stale draft returned %v", err)
	}
}

func TestFeedHistoryUsesTheRevisionID(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v6/feed/changeHistoryList" && r.URL.Query().Get("id") == "100":
			_, _ = w.Write([]byte(`{"data":[{"id":100,"title":"当前正文","isHistory":0},{"id":12,"entityId":"100_12","title":"之前的正文","isHistory":1}]}`))
		case r.URL.Path == "/v6/feed/changeHistoryDetail" && r.URL.Query().Get("id") == "12":
			_, _ = w.Write([]byte(`{"data":{"id":100,"message":"历史**正文**"}}`))
		default:
			t.Errorf("unexpected endpoint: %s", r.URL)
		}
	}))
	defer server.Close()
	client := coolapk.New()
	client.APIEndpoint = server.URL + "/v6"
	b := &coolapkBackend{client: client}
	changes, err := b.FeedChanges(t.Context(), "100", 1)
	if err != nil || len(changes) != 2 || changes[0].History || !changes[1].History {
		t.Fatalf("unexpected history: %+v, %v", changes, err)
	}
	version, err := b.FeedChangeVersion(t.Context(), changes[1].ID)
	if err != nil || version.Markup != "历史**正文**" {
		t.Fatalf("unexpected historical post: %+v, %v", version, err)
	}
}
