package live

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"app/internal/backend"
	coolapk "github.com/XiaoMengXinX/CoolapkApi-Go"
)

func TestBrowseHistoryReadsAccountPages(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v6/user/hitHistoryList", func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.RawQuery {
		case "page=1":
			fmt.Fprint(w, `{"data":[
				{"url":"/feed/1","historyType":"feed","title":"某人的动态","description":"测试内容","dateline":1795889391},
				{"url":"/t/测试话题","historyType":"topic","title":"测试话题","typeName":"话题"},
				{"url":"/product/1","historyType":"product","title":"测试手机","typeName":"数码"},
				{"url":"/u/1","historyType":"user","title":"测试用户","typeName":"用户"}
			]}`)
		case "page=2":
			fmt.Fprint(w, `{"data":[]}`)
		default:
			t.Errorf("unexpected history query %q", r.URL.RawQuery)
			w.WriteHeader(http.StatusBadRequest)
		}
	})
	server := httptest.NewServer(mux)
	defer server.Close()
	client := coolapk.New()
	client.APIEndpoint = server.URL + "/v6"
	b := &coolapkBackend{client: client}

	page, err := b.BrowseHistory(t.Context(), 1)
	if err != nil || !page.HasMore || len(page.Items) != 4 {
		t.Fatalf("first page = %+v, %v", page, err)
	}
	for i, kind := range []backend.LinkKind{backend.LinkFeed, backend.LinkTopic, backend.LinkProduct, backend.LinkUser} {
		if page.Items[i].Target.Kind != kind {
			t.Fatalf("item %d target = %+v, want kind %v", i, page.Items[i].Target, kind)
		}
	}
	if feed := page.Items[0]; feed.Title != "测试内容" || feed.ViewedAt.Unix() != 1795889391 {
		t.Fatalf("post history = %+v", feed)
	}
	if end, err := b.BrowseHistory(t.Context(), 2); err != nil || end.HasMore || len(end.Items) != 0 {
		t.Fatalf("last page = %+v, %v", end, err)
	}
}
