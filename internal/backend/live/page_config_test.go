package live

import (
	"fmt"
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
}
