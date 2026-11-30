package live

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"app/internal/backend"
	coolapk "github.com/XiaoMengXinX/CoolapkApi-Go"
)

func TestChatSendsAndReadsFeedCards(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v6/message/send", func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Error(err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		var card coolapk.MessageFeedCard
		if err := json.Unmarshal([]byte(r.FormValue("message_card")), &card); err != nil {
			t.Error(err)
		}
		if r.URL.Query().Get("uid") != "12" || r.FormValue("message") != "https://www.coolapk.com/feed/26" ||
			card.URL != "/feed/26" || card.Type != "feed" || card.Subtitle != "正文[滑稽]" || card.Title != "摄影图文" ||
			card.ExtraPic != "https://example.org/avatar.jpg" || card.ExtraText != "<a href='/u/12'>摄影者</a>的图文" {
			t.Errorf("unexpected feed card: %+v", card)
		}
		fmt.Fprint(w, `{"data":true}`)
	})
	mux.HandleFunc("GET /v6/message/chat", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"data":[{"entityType":"message","id":"7","dateline":100,"message":"旧消息"},
			{"entityType":"message","id":"8","dateline":101,"message":"https://www.coolapk.com/feed/26",
			"message_card":"{\"type\":\"feed\",\"url\":\"/feed/26\",\"title\":\"摄影图文\",\"sub_title\":\"正文[滑稽]\",\"extra_pic\":\"https://example.org/avatar.jpg\",\"extra_text\":\"<a href='/u/12'>摄影者的图文</a>\"}"}]}`)
	})
	server := httptest.NewServer(mux)
	defer server.Close()
	c := coolapk.New()
	c.APIEndpoint = server.URL + "/v6"
	b := &coolapkBackend{client: c}
	if err := b.SendMessage(t.Context(), "12", backend.MessageDraft{SharedFeed: &backend.SharedFeed{ID: "26", Title: "摄影图文", Subtitle: "正文[滑稽]", TypeLabel: "图文",
		Author: backend.Author{ID: "12", Name: "摄影者", AvatarURL: "https://example.org/avatar.jpg"}}}); err != nil {
		t.Fatal(err)
	}
	chat, err := b.Chat(t.Context(), "10_12", 2)
	if err != nil || len(chat.Items) != 2 || chat.Items[0].ID != "8" || chat.Items[1].ID != "7" {
		t.Fatalf("chat = %+v, %v", chat, err)
	}
	if card := chat.Items[0].SharedFeed; card == nil || card.ID != "26" || card.Title != "摄影图文" || chat.Items[0].Text != "" ||
		card.TypeLabel != "图文" || len(card.SubtitleRich) != 2 || card.SubtitleRich[1].Kind != backend.SpanEmoji ||
		card.DisplayCredit() != "摄影者的图文" || card.Author.ID != "12" || card.Author.AvatarURL != "https://example.org/avatar.jpg" {
		t.Fatalf("unexpected received feed card: %+v", chat.Items[0])
	}
}

func TestUserConnectionsUseTheOtherAccountInEachContact(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v6/user/followList", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("uid") != "10" || q.Has("lastItem") {
			t.Errorf("unexpected follow query: %s", q.Encode())
		}
		if q.Get("page") == "2" {
			fmt.Fprint(w, `{"data":[]}`)
			return
		}
		fmt.Fprint(w, `{"data":[
			{"entityType":"contacts","entityId":10,"uid":10,"fuid":12,"fUserInfo":{"uid":12,"username":"摄影者","follow":18,"fans":4,"bio":"摄影","logintime":1750000000}},
			{"entityType":"contacts","entityId":10,"uid":10,"fuid":13,"fUserInfo":{"uid":13,"username":"旅行者"}}
		]}`)
	})
	mux.HandleFunc("GET /v6/user/fansList", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"data":[{"entityType":"contacts","uid":14,"fuid":10,"userInfo":{"uid":14,"username":"读者"},"fUserInfo":{"uid":10}}]}`)
	})
	server := httptest.NewServer(mux)
	defer server.Close()
	c := coolapk.New()
	c.APIEndpoint = server.URL + "/v6"
	b := &coolapkBackend{client: c, cursors: make(map[string]apiCursor)}
	follows, err := b.UserConnections(t.Context(), "10", backend.UserFollowing, 1)
	if err != nil || len(follows.Users) != 2 || follows.Users[1].Author.ID != "13" {
		t.Fatalf("following page: %+v, %v", follows, err)
	}
	if first := follows.Users[0]; first.Author.ID != "12" || first.FollowCount == nil || *first.FollowCount != 18 || first.FansCount == nil || *first.FansCount != 4 || first.Bio != "摄影" || first.LastActive.Unix() != 1750000000 {
		t.Fatalf("followed account: %+v", first)
	}
	end, err := b.UserConnections(t.Context(), "10", backend.UserFollowing, 2)
	if err != nil || end.HasMore {
		t.Fatalf("end of list: %+v, %v", end, err)
	}
	fans, err := b.UserConnections(t.Context(), "10", backend.UserFans, 1)
	if err != nil || len(fans.Users) != 1 || fans.Users[0].Author.ID != "14" {
		t.Fatalf("followers page: %+v, %v", fans, err)
	}
}

func TestServiceNotificationsUseTheirOwnGroupsAndCursor(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v6/notificationV18/list", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"data":[]}`)
	})
	mux.HandleFunc("GET /v6/notificationV18/subGroupList", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"data":[{"note_type":"notify_xms_v18","from_username":"酷安小秘书","subitem_notify":1}]}`)
	})
	mux.HandleFunc("GET /v6/notificationV18/subList", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("noteType") != "notify_xms_v18" {
			t.Errorf("wrong service group: %q", q.Get("noteType"))
		}
		switch q.Get("page") {
		case "1":
			fmt.Fprint(w, `{"data":[{"entityId":"41","note":"服务通知","url_btn_title":"立即查看"},{"entityId":"39"}]}`)
		case "2":
			if q.Get("firstItem") != "41" || q.Get("lastItem") != "39" {
				t.Errorf("wrong page 2 cursor: %s", q.Encode())
			}
			fmt.Fprint(w, `{"data":[{"entityId":"38"}]}`)
		case "3":
			if q.Get("firstItem") != "41" || q.Get("lastItem") != "38" {
				t.Errorf("wrong page 3 cursor: %s", q.Encode())
			}
			fmt.Fprint(w, `{"data":[]}`)
		default:
			t.Errorf("unexpected page: %s", q.Encode())
		}
	})
	server := httptest.NewServer(mux)
	defer server.Close()
	c := coolapk.New()
	c.APIEndpoint = server.URL + "/v6"
	b := &coolapkBackend{client: c, cursors: make(map[string]apiCursor)}
	if main, err := b.Notifications(t.Context(), backend.NoticesAll, 1); err != nil || len(main.Items) != 0 {
		t.Fatalf("main notifications = %+v, %v", main, err)
	}
	groups, err := b.NoticeSenders(t.Context())
	if err != nil || len(groups) != 1 || groups[0] != (backend.NoticeSender{Kind: "notify_xms_v18", Name: "酷安小秘书"}) {
		t.Fatalf("groups = %+v, %v", groups, err)
	}
	first, err := b.ServiceNotices(t.Context(), groups[0].Kind, 1)
	if err != nil || len(first.Items) != 2 || first.Items[0].Summary != "服务通知" || first.Items[0].Action != "立即查看" {
		t.Fatalf("first page = %+v, %v", first, err)
	}
	if _, err := b.ServiceNotices(t.Context(), groups[0].Kind, 2); err != nil {
		t.Fatal(err)
	}
	if last, err := b.ServiceNotices(t.Context(), groups[0].Kind, 3); err != nil || last.HasMore {
		t.Fatalf("last page = %+v, %v", last, err)
	}
}

func TestBulkNotificationRequests(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v6/notification/clearCount", func(w http.ResponseWriter, r *http.Request) {
		if q := r.URL.Query(); q.Get("type") != "all" {
			t.Errorf("wrong clearCount query: %s", q.Encode())
		}
		fmt.Fprint(w, `{"data":"清除成功"}`)
	})
	mux.HandleFunc("POST /v6/notificationV18/deleteAll", func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil || r.PostForm.Get("type") != "notification" || r.URL.RawQuery != "" {
			t.Errorf("wrong deleteAll form: %v, %v", r.PostForm, err)
		}
		fmt.Fprint(w, `{"data":"删除成功"}`)
	})
	server := httptest.NewServer(mux)
	defer server.Close()
	c := coolapk.New()
	c.APIEndpoint = server.URL + "/v6"
	b := &coolapkBackend{client: c}
	if err := b.MarkNotificationsRead(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := b.ClearNotifications(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func TestChatKeepsMessagesWhenMarkReadFails(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v6/message/chat", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"data":[{"entityType":"message","id":"8","fromuid":"12","message":"你好[滑稽]"}]}`)
	})
	mux.HandleFunc("GET /v6/message/read", func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "read failed", http.StatusBadGateway)
	})
	server := httptest.NewServer(mux)
	defer server.Close()
	c := coolapk.New()
	c.APIEndpoint = server.URL + "/v6"
	b := &coolapkBackend{client: c}
	chat, err := b.Chat(t.Context(), "test-thread", 1)
	if err != nil || chat.Read || len(chat.Items) != 1 {
		t.Fatalf("chat = %+v, %v", chat, err)
	}
	msg := chat.Items[0]
	if msg.ID != "8" || len(msg.Rich) != 2 || msg.Rich[1].Kind != backend.SpanEmoji {
		t.Fatalf("chat message lost its ID or emoji: %+v", msg)
	}
}

func TestChatReceiveDropsTheCursorAndSystemRows(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v6/message/receive", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("id") != "8" {
			t.Errorf("wrong message cursor: %s", r.URL)
		}
		fmt.Fprint(w, `{"data":[{"entityType":"message","id":"8"},{"entityType":"messageExt","id":"9"},{"entityType":"message","id":"9","fromuid":"12"},{"entityType":"message","id":"10","fromuid":"12"}]}`)
	})
	mux.HandleFunc("GET /v6/message/read", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("ukey") != "thread" {
			t.Errorf("wrong read conversation: %s", r.URL)
		}
		fmt.Fprint(w, `{"data":true}`)
	})
	server := httptest.NewServer(mux)
	defer server.Close()
	c := coolapk.New()
	c.APIEndpoint = server.URL + "/v6"
	b := &coolapkBackend{client: c}
	p, err := b.ReceiveChatMessages(t.Context(), "thread", "8")
	if err != nil || !p.Read || len(p.Items) != 2 || p.Items[0].ID != "10" || p.Items[1].ID != "9" {
		t.Fatalf("new messages = %+v, %v", p, err)
	}
}

func TestReplySubscriptionReadsTheAccountSetting(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/v6/account/loadConfig" || r.URL.Query().Get("key") != "system_config" {
			t.Errorf("unexpected config request: %s %s", r.Method, r.URL)
		}
		fmt.Fprint(w, `{"data":{"system_config":"{\"subscribe_reply_notify\":\"1\"}"}}`)
	}))
	defer server.Close()
	c := coolapk.New()
	c.APIEndpoint = server.URL + "/v6"
	b := &coolapkBackend{client: c}
	if on, err := b.ReplyNotificationSubscription(t.Context()); err != nil || !on {
		t.Fatalf("reply subscription = %t, %v", on, err)
	}
}
