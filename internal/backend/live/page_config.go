package live

import (
	"cmp"
	"context"
	"net/url"
	"slices"
	"strings"

	"app/internal/backend"
)

func (b *coolapkBackend) MainConfig(ctx context.Context) (backend.MainConfig, error) {
	objects, err := listObjects(b.client.GetMainInitWithCtx(ctx))
	if err != nil {
		return backend.MainConfig{}, err
	}
	var config backend.MainConfig
	for _, object := range objects {
		switch firstAPIString(object, "entityTemplate") {
		case "textCard":
			if firstAPIString(object, "title") != "热门搜索/社区版" {
				continue
			}
			for _, item := range apiObjects(object, "entities") {
				if title := strings.TrimSpace(firstAPIString(item, "title")); title != "" {
					config.SearchKeywords = append(config.SearchKeywords, title)
				}
			}
		case "configCard":
			if firstAPIString(object, "subTitle") != "tabConfig" {
				continue
			}
			_, query, _ := strings.Cut(firstAPIString(object, "url"), "?")
			params, _ := url.ParseQuery(query)
			switch params.Get("pageType") {
			case "9":
				config.Home = tabConfig(object)
			case "10":
				config.Digital = tabConfig(object)
			case "13":
				config.Discovery = tabConfig(object)
			}
		}
	}
	return config, nil
}

func tabConfig(object map[string]any) backend.TabConfig {
	config := backend.TabConfig{Default: firstAPIString(cardExtra(object), "selectedHomeTab")}
	items := apiObjects(object, "entities")
	slices.SortStableFunc(items, func(a, b map[string]any) int {
		return cmp.Compare(apiInt(a, "order"), apiInt(b, "order"))
	})
	for _, item := range items {
		name, title, route := firstAPIString(item, "page_name"), strings.TrimSpace(firstAPIString(item, "title")), firstAPIString(item, "url")
		if name == "" || title == "" || route == "" || apiInt(item, "status") != 1 {
			continue
		}
		visibility := firstAPIString(item, "page_visibility")
		config.Tabs = append(config.Tabs, backend.ConfiguredTab{
			Name: name, Title: title, URL: route, Fixed: apiInt(item, "page_fixed") == 1,
			Hidden: visibility == "0",
		})
	}
	return config
}
