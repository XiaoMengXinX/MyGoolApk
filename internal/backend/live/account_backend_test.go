package live

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"app/internal/backend"
	coolapk "github.com/XiaoMengXinX/CoolapkApi-Go"
)

func TestFavoritePickerUsesSessionFoldersAndCollectionCursors(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v6/collection/list", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		want := url.Values{"uid": {""}, "id": {"26"}, "type": {"feed"}, "showDefault": {"1"}, "page": {q.Get("page")}}
		if q.Get("page") == "2" {
			want.Set("firstItem", "101")
			want.Set("lastItem", "102")
		}
		if q.Encode() != want.Encode() {
			t.Errorf("unexpected folder query: %s", q.Encode())
		}
		if q.Get("page") == "1" {
			fmt.Fprint(w, `{"data":[{"entityType":"collection","id":-99,"defaultCollected":1},
				{"entityType":"collection","id":101,"isBeCollected":1,"item_num":3},
				{"entityType":"collection","id":102}]}`)
		} else {
			fmt.Fprint(w, `{"data":[]}`)
		}
	})
	mux.HandleFunc("POST /v6/collection/addItem", func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Error(err)
		}
		want := url.Values{"id": {"-99,102"}, "cancelId": {"101"}, "targetId": {"26"}, "type": {"feed"}}
		if r.PostForm.Encode() != want.Encode() || r.URL.RawQuery != "" {
			t.Errorf("unexpected collection form: %s", r.PostForm.Encode())
		}
		fmt.Fprint(w, `{"data":{"favnum":5,"collect":1}}`)
	})
	server := httptest.NewServer(mux)
	defer server.Close()
	c := coolapk.New()
	c.APIEndpoint = server.URL + "/v6"
	c.SetSession(coolapk.Session{UID: "10"})
	b := &coolapkBackend{client: c}
	first, err := b.Collections(t.Context(), "26", 1, backend.ListCursor{})
	if err != nil || !first.HasMore || len(first.Items) != 3 || first.Items[0].ID != "-99" || first.Items[0].Contains ||
		!first.Items[1].Contains || first.Items[1].Count != 3 {
		t.Fatalf("first page = %+v, %v", first, err)
	}
	last, err := b.Collections(t.Context(), "26", 2, first.Cursor)
	if err != nil || last.HasMore {
		t.Fatalf("last page = %+v, %v", last, err)
	}
	status, err := b.SetCollections(t.Context(), "26", []string{"-99", "102"}, []string{"101"})
	if err != nil || !status.Favorited || status.Count != 5 {
		t.Fatalf("favorite status = %+v, %v", status, err)
	}
}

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
	chat, err := b.Chat(t.Context(), backend.ChatQuery{Ukey: "10_12", Page: 2})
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
	b := &coolapkBackend{client: c}
	follows, err := b.UserConnections(t.Context(), "10", backend.UserFollowing, 1, backend.ListCursor{})
	if err != nil || len(follows.Users) != 2 || follows.Users[1].Author.ID != "13" {
		t.Fatalf("following page: %+v, %v", follows, err)
	}
	if first := follows.Users[0]; first.Author.ID != "12" || first.FollowCount == nil || *first.FollowCount != 18 || first.FansCount == nil || *first.FansCount != 4 || first.Bio != "摄影" || first.LastActive.Unix() != 1750000000 {
		t.Fatalf("followed account: %+v", first)
	}
	end, err := b.UserConnections(t.Context(), "10", backend.UserFollowing, 2, follows.Cursor)
	if err != nil || end.HasMore {
		t.Fatalf("end of list: %+v, %v", end, err)
	}
	fans, err := b.UserConnections(t.Context(), "10", backend.UserFans, 1, backend.ListCursor{})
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
		fmt.Fprint(w, `{"data":[{"note_type":"notify_xms_v18","from_username":"酷安小秘书","subitem_notify":1,"unread_count":"3"}]}`)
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
	b := &coolapkBackend{client: c}
	if main, err := b.Notifications(t.Context(), backend.NoticesAll, 1, backend.ListCursor{}); err != nil || len(main.Items) != 0 {
		t.Fatalf("main notifications = %+v, %v", main, err)
	}
	groups, err := b.NoticeSenders(t.Context())
	if err != nil || len(groups) != 1 || groups[0] != (backend.NoticeSender{Kind: "notify_xms_v18", Name: "酷安小秘书", Unread: 3}) {
		t.Fatalf("groups = %+v, %v", groups, err)
	}
	first, err := b.ServiceNotices(t.Context(), groups[0].Kind, 1, backend.ListCursor{})
	if err != nil || len(first.Items) != 2 || first.Items[0].Summary != "服务通知" || first.Items[0].Action != "立即查看" {
		t.Fatalf("first page = %+v, %v", first, err)
	}
	second, err := b.ServiceNotices(t.Context(), groups[0].Kind, 2, first.Cursor)
	if err != nil {
		t.Fatal(err)
	}
	if last, err := b.ServiceNotices(t.Context(), groups[0].Kind, 3, second.Cursor); err != nil || last.HasMore {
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

func TestUnreadCountsUsesServerBadge(t *testing.T) {
	for _, test := range []struct {
		name string
		data string
		want int
	}{
		{"service included in notifications", `{"notification_v18":1,"notification_v18_service":1,"badge_v18":1}`, 1},
		{"follow included in notifications", `{"notification_v18":1,"contacts_follow":1,"message":3,"badge_v18":4}`, 4},
		{"explicit zero", `{"notification_v18":1,"badge_v18":0,"badge":1}`, 0},
		{"legacy badge", `{"notification":2,"badge":"2"}`, 2},
	} {
		t.Run(test.name, func(t *testing.T) {
			mux := http.NewServeMux()
			mux.HandleFunc("GET /v6/notification/checkCount", func(w http.ResponseWriter, r *http.Request) {
				fmt.Fprintf(w, `{"data":%s}`, test.data)
			})
			server := httptest.NewServer(mux)
			t.Cleanup(server.Close)
			c := coolapk.New()
			c.APIEndpoint = server.URL + "/v6"
			b := &coolapkBackend{client: c}
			counts, err := b.UnreadCounts(t.Context())
			if err != nil || counts.Total() != test.want {
				t.Fatalf("unread counts = %+v, %v; want total %d", counts, err, test.want)
			}
		})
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
	chat, err := b.Chat(t.Context(), backend.ChatQuery{Ukey: "test-thread", Page: 1})
	if err != nil || chat.Read || len(chat.Items) != 1 {
		t.Fatalf("chat = %+v, %v", chat, err)
	}
	msg := chat.Items[0]
	if msg.ID != "8" || len(msg.Rich) != 2 || msg.Rich[1].Kind != backend.SpanEmoji {
		t.Fatalf("chat message lost its ID or emoji: %+v", msg)
	}
}

func TestChatAsksForNewMessagesAfterTheShownOnes(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v6/message/chat", func(w http.ResponseWriter, r *http.Request) {
		if q := r.URL.Query(); q.Get("ukey") != "thread" || q.Get("page") != "1" || q.Get("firstItem") != "10" || q.Get("lastItem") != "3" {
			t.Errorf("unexpected chat request: %s", r.URL)
		}
		fmt.Fprint(w, `{"data":[{"entityType":"messageExtra"},{"entityType":"message","id":"11","fromuid":"12"},{"entityType":"message","id":"12","fromuid":"12"}]}`)
	})
	mux.HandleFunc("GET /v6/message/read", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"data":{}}`)
	})
	server := httptest.NewServer(mux)
	defer server.Close()
	c := coolapk.New()
	c.APIEndpoint = server.URL + "/v6"
	b := &coolapkBackend{client: c}
	p, err := b.Chat(t.Context(), backend.ChatQuery{Ukey: "thread", Page: 1, Newest: "10", Oldest: "3"})
	if err != nil || !p.Read || len(p.Items) != 2 || p.Items[0].ID != "12" || p.Items[1].ID != "11" {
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

func TestRefreshSessionTakesTheRotatedToken(t *testing.T) {
	var cookies []string
	answers := []string{
		`{"data":{"uid":"10","username":"酷友","token":"old","refreshToken":"new"}}`,
		`{"data":{"uid":"10","username":"酷友","token":"new"}}`,
		`{"status":-1,"message":"登录信息有误"}`,
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		want := "checkInit=0"
		if len(cookies) == 0 {
			want = "checkInit=1"
		}
		if r.Method != http.MethodGet || r.URL.Path != "/v6/account/checkLoginInfo" || r.URL.RawQuery != want {
			t.Errorf("unexpected request: %s", r.URL)
		}
		cookies = append(cookies, r.Header.Get("Cookie"))
		fmt.Fprint(w, answers[len(cookies)-1])
	}))
	defer server.Close()
	opened, err := New(t.TempDir(), t.TempDir(), backend.DeviceProfile{})
	if err != nil {
		t.Fatal(err)
	}
	b := opened.(*coolapkBackend)
	b.client.APIEndpoint = server.URL + "/v6"
	b.client.SetSession(coolapk.Session{UID: "10", Username: "酷友", Token: "old"})
	for _, coldBoot := range []bool{true, false} {
		if err := b.RefreshSession(t.Context(), coldBoot); err != nil {
			t.Fatal(err)
		}
	}
	if err := b.RefreshSession(t.Context(), false); err != backend.ErrSignedOut {
		t.Fatalf("a refused session returned %v", err)
	}
	guest, err := b.RemoveAccount(b.SessionUID())
	if err != nil || guest.SessionUID() != "" {
		t.Fatalf("remove refused session: %v", err)
	}
	tokens := []string{"token=old", "token=new", "token=new"}
	for i, want := range tokens {
		if !strings.HasSuffix(cookies[i], want) {
			t.Errorf("launch %d sent %q, want %s", i+1, cookies[i], want)
		}
	}
	if saved, err := loadCoolapkIdentity(b.dir, backend.DeviceProfile{}); err != nil || saved.Session.UID != "" || saved.Device.ID != b.Device().ID {
		t.Fatalf("saved session = %+v, %v", saved.Session, err)
	}
}

func TestFeedDetailNamesItsListAndLaterCommentPagesItsType(t *testing.T) {
	var requests []string
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v6/feed/detail", func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, "detail fromApi="+r.URL.Query().Get("fromApi"))
		fmt.Fprint(w, `{"data":{"id":7,"feedType":"feedArticle","extra_fromApi":"/v6/feed/detail?id=7"}}`)
	})
	mux.HandleFunc("GET /v6/feed/replyList", func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, "replies page="+r.URL.Query().Get("page")+" feedType="+r.URL.Query().Get("feedType"))
		fmt.Fprint(w, `{"data":[{"entityType":"feed_reply","id":1}]}`)
	})
	server := httptest.NewServer(mux)
	defer server.Close()
	c := coolapk.New()
	c.APIEndpoint = server.URL + "/v6"
	b := &coolapkBackend{client: c, feedTypes: make(map[string]string)}
	feed := feedFromObject(map[string]any{"id": "7", "extra_fromApi": "/v6/main/indexV8?page=1"})
	for page := 1; page <= 2; page++ {
		if page == 2 {
			if _, err := b.FeedDetail(t.Context(), backend.FeedDetailQuery{ID: "7", FromAPI: feed.FromAPI}); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := b.Replies(t.Context(), backend.ReplyQuery{FeedID: "7", Page: page}); err != nil {
			t.Fatal(err)
		}
	}
	resumed := &coolapkBackend{client: c, feedTypes: make(map[string]string)}
	if _, err := resumed.Replies(t.Context(), backend.ReplyQuery{FeedID: "7", Page: 3}); err != nil {
		t.Fatal(err)
	}
	want := []string{"replies page=1 feedType=", "detail fromApi=/v6/main/indexV8?page=1", "replies page=2 feedType=feedArticle",
		"detail fromApi=", "replies page=3 feedType=feedArticle"}
	if strings.Join(requests, "\n") != strings.Join(want, "\n") {
		t.Fatalf("requests:\n%s", strings.Join(requests, "\n"))
	}
}

func TestFeedDetailReturnsTheAddressedReplyThread(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v6/feed/detail" || r.URL.Query().Get("rid") != "42" {
			t.Errorf("unexpected detail request: %s", r.URL)
		}
		fmt.Fprint(w, `{"data":{"id":7,"replyMeRows":[{"entityType":"feed_reply","id":40,"replyRows":[{"entityType":"feed_reply","id":42}]}]}}`)
	}))
	defer server.Close()
	c := coolapk.New()
	c.APIEndpoint = server.URL + "/v6"
	b := &coolapkBackend{client: c, feedTypes: make(map[string]string)}
	feed, err := b.FeedDetail(t.Context(), backend.FeedDetailQuery{ID: "7", ReplyID: "42"})
	if err != nil || len(feed.TargetReplies) != 1 || feed.TargetReplies[0].ID != "40" ||
		len(feed.TargetReplies[0].Children) != 1 || feed.TargetReplies[0].Children[0].ID != "42" {
		t.Fatalf("target replies = %+v, %v", feed.TargetReplies, err)
	}
}

func TestCollectionKeepsDeletedPostPlaceholder(t *testing.T) {
	entries := entriesFromObjects([]map[string]any{
		{"entityType": "itemPlaceHolder", "entityId": "31", "title": "抱歉，此动态已被删除"},
		{"entityType": "itemPlaceHolder", "entityId": "32", "title": "抱歉，此动态已被删除"},
	})
	if len(entries) != 2 {
		t.Fatalf("deleted rows = %v", entries)
	}
	for _, entry := range entries {
		if entry.Card == nil || entry.Card.Kind != backend.CardNote || len(entry.Card.Note) != 1 ||
			entry.Card.Note[0].Text != "抱歉，此动态已被删除" {
			t.Errorf("deleted row = %+v", entry)
		}
	}
}
