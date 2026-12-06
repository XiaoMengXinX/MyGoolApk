package live

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"app/internal/backend"
	coolapk "github.com/XiaoMengXinX/CoolapkApi-Go"
)

func TestServerPageConfigs(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v6/main/init", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"data":[
			{"entityTemplate":"configCard","subTitle":"tabConfig","url":"#PageManageModel::getPageRows?pageType=9&t=1&title=首页","extraDataArr":{"selectedHomeTab":"HOME_A"},"entities":[
				{"title":"频道乙","page_name":"HOME_B","url":"/page?url=HOME_B","status":"1","order":"3","page_visibility":"0"},
				{"title":"频道甲","page_name":"HOME_A","url":"/page?url=HOME_A","status":1,"order":1,"page_fixed":1},
				{"title":"已停用","page_name":"HOME_C","url":"/page?url=HOME_C","status":0,"order":0}
			]},
			{"entityTemplate":"configCard","subTitle":"tabConfig","url":"#PageManageModel::getPageRows?pageType=10","entities":[
				{"title":"数码库","page_name":"V11_DIGITAL_PRODUCT_LIST","url":"/product/categoryList","status":1}
			]},
			{"entityTemplate":"configCard","subTitle":"tabConfig","url":"#PageManageModel::getPageRows?pageType=13","entities":[
				{"title":"生活","page_name":"V15_ZHUANTI_SHENGHUO","url":"/page?url=V15_ZHUANTI_SHENGHUO","status":1}
			]}
		]}`)
	})
	mux.HandleFunc("GET /v6/account/loadConfig", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("key") != "my_page_card_config" {
			t.Errorf("account config query = %q", r.URL.RawQuery)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		io.WriteString(w, `{"data":[
			{"entityTemplate":"textLinkListCard","entityId":14809,"entities":[{"entityType":"textLink","title":"常见问题","url":"https://m.coolapk.com/mp/do?c=help&m=questionNew"}]},
			{"entityType":"entity_type_user_card_manager","title":"我的卡片","entityFixed":1},
			{"entityTemplate":"iconScrollCard","entityId":1001,"title":"我关注的话题","url":"/topic/myFollowTopicList?title=我关注的话题","entities":[{"entityType":"topic","title":"测试话题"}]},
			{"entityTemplate":"tipsCard","entityId":1005,"title":"我的问答","extraData":"{\"placeHolder\":\"你还没有发布过问答\"}"},
			{"entityTemplate":"iconListCard","entityId":1003,"title":"浏览历史","url":"/member/hitHistoryList?title=浏览历史","entities":[{"entityType":"history","title":"历史条目","description":"<a class=\"feed-link-tag\" href=\"/t/%E9%85%B7%E5%AE%89\">#酷安#</a> 正文内容","url":"/feed/1"}]}
		]}`)
	})
	server := httptest.NewServer(mux)
	defer server.Close()
	client := coolapk.New()
	client.APIEndpoint = server.URL + "/v6"
	b := &coolapkBackend{client: client}

	config, err := b.MainConfig(t.Context())
	if err != nil || config.Home.Default != "HOME_A" || len(config.Home.Tabs) != 2 ||
		config.Home.Tabs[0].Name != "HOME_A" || !config.Home.Tabs[0].Fixed || !config.Home.Tabs[1].Hidden ||
		len(config.Digital.Tabs) != 1 || config.Digital.Tabs[0].URL != backend.ProductCategoriesURL ||
		len(config.Discovery.Tabs) != 1 || config.Discovery.Tabs[0].Title != "生活" {
		t.Fatalf("main config = %+v, %v", config, err)
	}
	cards, err := b.AccountCards(t.Context())
	if err != nil || len(cards) != 4 || !cards[0].Manager ||
		cards[1].ID != "1001" || cards[1].Card.URL != backend.MyTopicsURL ||
		cards[2].ID != "1005" || len(cards[2].Card.Note) != 1 || cards[2].Card.Note[0].Text != "你还没有发布过问答" ||
		cards[3].Card.URL != backend.MyHistoryURL || len(cards[3].Card.Items) != 1 || cards[3].Card.Items[0].URL != "/feed/1" ||
		cards[3].Card.Items[0].Subtitle != "#酷安# 正文内容" {
		t.Fatalf("account cards = %+v, %v", cards, err)
	}
}

func TestCardItemStripsHTMLFromHistoryDescription(t *testing.T) {
	item, ok := cardItem(map[string]any{
		"entityType":  "history",
		"title":       "<b>标题</b>",
		"description": `<a class="feed-link-tag" href="/t/%E6%B5%8B%E8%AF%95">#测试#</a> 摘要`,
		"url":         "/feed/1",
	})
	if !ok || item.Title != "标题" || item.Subtitle != "#测试# 摘要" {
		t.Fatalf("history card item = %+v, ok=%v", item, ok)
	}
}
