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

func (b *coolapkBackend) AccountCards(ctx context.Context) ([]backend.AccountCard, error) {
	objects, err := listObjects(b.client.LoadAccountConfigKeyWithCtx(ctx, "my_page_card_config"))
	if err != nil {
		return nil, err
	}
	var cards []backend.AccountCard
	for _, object := range objects {
		title := firstAPIString(object, "title")
		if firstAPIString(object, "entityType") == "entity_type_user_card_manager" {
			cards = append(cards, backend.AccountCard{Manager: true, Card: backend.Card{Title: title}})
			continue
		}

		var card *backend.Card
		switch firstAPIString(object, "entityTemplate") {
		case "tipsCard":
			if note := firstAPIString(cardExtra(object), "placeHolder"); note != "" {
				card = &backend.Card{Kind: backend.CardNote, Title: title, Note: []backend.RichSpan{{Text: note}}}
			}
		case "textLinkListCard":
			card = &backend.Card{Kind: backend.CardList, Title: title}
			for _, object := range apiObjects(object, "entities") {
				if item, ok := cardItem(object); ok && item.URL != "" {
					u, err := url.Parse(item.URL)
					if err == nil && backend.IsCoolapkHost(u.Hostname()) &&
						u.Path == "/mp/do" && u.Query().Get("c") == "help" && u.Query().Get("m") == "questionNew" {
						continue
					}
					card.Items = append(card.Items, item)
				}
			}
		case "iconScrollCard", "iconListCard":
			card = cardFromObject(object)
		}
		if card == nil || (len(card.Items) == 0 && len(card.Note) == 0) {
			continue
		}
		if card.Kind == backend.CardAvatars {
			card.Inset = true
		}
		switch path, _, _ := strings.Cut(card.URL, "?"); path {
		case "/topic/myFollowTopicList":
			card.URL = backend.MyTopicsURL
		case "/member/recentHistoryList":
			card.URL = backend.MyRecentVisitsURL
		case "/member/hitHistoryList":
			card.URL = backend.MyHistoryURL
		case "/collection/myCollectionList":
			card.URL = backend.MyCollectionsURL
		}
		id := apiID(object)
		cards = append(cards, backend.AccountCard{ID: id, Fixed: title == "" || apiInt(object, "entityFixed") == 1, Card: *card})
	}
	return cards, nil
}
