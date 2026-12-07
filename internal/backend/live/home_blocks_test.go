package live

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"app/internal/backend"
)

func TestBlacklistReadsUsersAcrossPages(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		config := `{"entityType":"configCard","entityId":"1","extraData":"{\"total\":300,\"current\":2}"}`
		switch r.URL.Query().Get("page") {
		case "1":
			fmt.Fprintf(w, `{"data":[{"entityType":"user","uid":"66","username":"刷屏的人","userAvatar":"http://avatar.coolapk.com/a.jpg"},%s]}`, config)
		case "2":
			fmt.Fprintf(w, `{"data":[{"entityType":"user","uid":"77","username":"另一个"},%s]}`, config)
		default:
			fmt.Fprintf(w, `{"data":[%s]}`, config)
		}
	}))
	defer server.Close()
	opened, err := New(t.TempDir(), t.TempDir(), backend.DeviceProfile{})
	if err != nil {
		t.Fatal(err)
	}
	b := opened.(*coolapkBackend)
	b.client.MinRequestInterval = 0
	b.client.APIEndpoint = server.URL
	rules, err := b.blacklist(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	want := []backend.BlockRule{
		{Kind: backend.RuleUser, ID: "66", Title: "刷屏的人", LogoURL: "https://avatar.coolapk.com/a.jpg", Global: true},
		{Kind: backend.RuleUser, ID: "77", Title: "另一个", Global: true},
	}
	if fmt.Sprint(rules) != fmt.Sprint(want) {
		t.Errorf("rules = %+v", rules)
	}
}
