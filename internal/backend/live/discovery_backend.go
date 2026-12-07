package live

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"app/internal/backend"
	coolapk "github.com/XiaoMengXinX/CoolapkApi-Go"
)

func (b *coolapkBackend) Search(ctx context.Context, q backend.SearchQuery) (backend.SearchPage, error) {
	q.Keyword = strings.TrimSpace(q.Keyword)
	if q.Keyword == "" {
		objects, err := listObjects(b.client.GetHotSearchWithCtx(ctx))
		if err != nil {
			return backend.SearchPage{}, err
		}
		return searchDiscovery(objects), nil
	}
	searchType := searchTypes[q.Kind]
	sort := q.Sort
	negotiable := q.Kind == backend.SearchTrades && sort == backend.SearchTradeNegotiable
	if negotiable {
		sort = "default"
	}
	request := coolapk.SearchRequest{
		Type: searchType, FeedType: q.FeedType, Sort: sort, SearchValue: q.Keyword,
		Page: q.Page, CityCode: q.City, Strict: sort == "none",
	}
	switch {
	case q.UserID != "":
		request.PageType, request.PageParam = "user", q.UserID
	case q.ProductID != "":
		request.PageType, request.PageParam = "product_phone", q.ProductID
	case q.Topic != "":
		request.PageType, request.PageParam = "tag", q.Topic
	}
	key := "search:" + searchType + ":" + q.FeedType + ":" + q.Sort + ":" + q.City + ":" + request.PageType + ":" + strconv.Quote(request.PageParam) + ":" + q.Keyword
	cursor := b.cursor(key, q.Page)
	request.FirstItem, request.LastItem = cursor.first, cursor.last
	objects, err := listObjects(b.client.SearchWithCtx(ctx, request))
	if err != nil {
		return backend.SearchPage{}, err
	}
	objects = searchObjects(objects)
	cursor = feedCursor(objects)
	if q.Kind == backend.SearchAll {
		cursor = feedEntityCursor(objects)
	}
	b.storeCursor(key, q.Page, cursor)
	more := len(objects) > 0
	if negotiable {
		// Imported listings can say 价格面议 even when the server's price filter omits them.
		objects = slices.DeleteFunc(objects, func(object map[string]any) bool {
			return firstAPIString(apiObject(object, "ershou_info"), "product_price") != "价格面议"
		})
	}
	entries := entriesFromObjects(objects)
	return backend.SearchPage{Entries: entries, HasMore: len(entries) > 0 || negotiable && more}, nil
}

func (b *coolapkBackend) SearchComposerTopics(ctx context.Context, keyword string, page int) (backend.SearchPage, error) {
	key := "composer-topics:" + keyword
	cursor := b.cursor(key, page)
	objects, err := listObjects(b.client.SearchFeedTagsWithCtx(ctx, keyword, page, cursor.first, cursor.last))
	if err != nil {
		return backend.SearchPage{}, err
	}
	b.storeCursor(key, page, feedCursor(objects))
	entries := entriesFromObjects(objects)
	entries = slices.DeleteFunc(entries, func(e backend.PageEntry) bool { return !strings.HasPrefix(e.ID, "topic:") })
	return backend.SearchPage{Entries: entries, HasMore: len(entries) > 0}, nil
}

func searchDiscovery(objects []map[string]any) backend.SearchPage {
	var page backend.SearchPage
	for _, card := range objects {
		switch firstAPIString(card, "entityTemplate") {
		case "hotSearch":
			seen := make(map[string]bool)
			for _, item := range apiObjects(card, "entities") {
				title := strings.TrimSpace(firstAPIString(item, "title"))
				if title == "" || seen[title] {
					continue
				}
				seen[title] = true
				page.HotSearches = append(page.HotSearches, backend.CardItem{
					Title: title, URL: firstAPIString(item, "url"), Pic: firstAPIString(item, "logo"),
				})
			}
		case "searchHotListCard":
			for _, group := range apiObjects(card, "entities") {
				rank := backend.SearchRank{Title: firstAPIString(group, "title")}
				for _, item := range apiObjects(group, "entities") {
					hot := firstAPIString(item, "hot_num_txt")
					if hot == "" {
						n := apiInt(item, "hot_num")
						if n >= 10000 {
							hot = fmt.Sprintf("%.1f万", float64(n)/10000)
						} else if n > 0 {
							hot = strconv.Itoa(n)
						}
					}
					if title := firstAPIString(item, "title"); title != "" {
						rank.Items = append(rank.Items, backend.CardItem{Title: title, Hot: hot, URL: firstAPIString(item, "url", "brand_rank_url")})
					}
				}
				if rank.Title != "" && len(rank.Items) > 0 {
					page.HotRanks = append(page.HotRanks, rank)
				}
			}
		}
	}
	return page
}

var searchTypes = [...]string{
	backend.SearchAll:       "all",
	backend.SearchProducts:  "product",
	backend.SearchFeeds:     "feed",
	backend.SearchTopics:    "feedTopic",
	backend.SearchUsers:     "user",
	backend.SearchTrades:    "ershou",
	backend.SearchQuestions: "ask",
	backend.SearchChannels:  "dyh",
}

// searchObjects keeps community results, including the previews in 综合.
func searchObjects(objects []map[string]any) []map[string]any {
	var results []map[string]any
	for _, object := range objects {
		switch firstAPIString(object, "entityType") {
		case "feed", "feed_reply", "product", "topic", "user", "contacts", "dyh":
			results = append(results, object)
		case "card":
			var items []any
			switch template := firstAPIString(object, "entityTemplate"); template {
			case "imageScaleCard":
				for _, item := range apiObjects(object, "entities") {
					href := firstAPIString(item, "url")
					link, err := url.Parse(href)
					// Search also returns ad click redirects as imageScaleCard items.
					if href != "" && err == nil && !strings.HasPrefix(link.Path, "/clickUrl/") &&
						firstAPIString(item, "pic", "logo") != "" {
						items = append(items, item)
					}
				}
			case "listCard", "iconScrollCard", "titleCard":
				switch firstAPIString(object, "url") {
				case "tab://product", "tab://feedTopic", "tab://user", "tab://feed", "tab://ershou", "tab://dyh":
					if template == "titleCard" {
						results = append(results, object)
						continue
					}
					for _, child := range searchObjects(apiObjects(object, "entities")) {
						items = append(items, child)
					}
				}
			case "feedListCard":
				results = append(results, searchObjects(apiObjects(object, "entities"))...)
			}
			if len(items) > 0 {
				object["entities"] = items
				results = append(results, object)
			}
		}
	}
	return results
}

func (b *coolapkBackend) SearchSuggestions(ctx context.Context, keyword string) ([]string, error) {
	objects, err := listObjects(b.client.GetSearchSuggestionsWithCtx(ctx, strings.TrimSpace(keyword)))
	if err != nil {
		return nil, err
	}
	seen := make(map[string]bool)
	result := make([]string, 0, len(objects))
	for _, object := range objects {
		value := strings.TrimSpace(firstAPIString(object, "title"))
		if value != "" && !seen[value] {
			seen[value] = true
			result = append(result, value)
		}
	}
	return result, nil
}

func (b *coolapkBackend) User(ctx context.Context, uid string) (backend.UserProfile, error) {
	response, err := b.client.GetUserSpaceWithCtx(ctx, uid)
	if err != nil {
		return backend.UserProfile{}, err
	}
	object, err := decodeAPIObject(response.Data)
	if err != nil {
		return backend.UserProfile{}, err
	}
	gender := -1
	if firstAPIString(object, "gender") != "" {
		gender = apiInt(object, "gender")
	}
	home := entriesFromObjects(apiObjects(object, "homeTabCardRows"))
	for _, entry := range home {
		if c := entry.Card; c != nil && (c.Kind == backend.CardAvatars || c.Kind == backend.CardTopicStrip) {
			c.Inset = true
		}
	}
	return backend.UserProfile{
		Author:       authorFromObject(object),
		Bio:          firstAPIString(object, "bio"),
		CoverURL:     normalizeCoolapkImage(firstAPIString(object, "cover")),
		Level:        apiInt(object, "level"),
		FeedCount:    apiInt(object, "feed"),
		FollowCount:  apiInt(object, "follow"),
		FansCount:    apiInt(object, "fans"),
		IsFollowed:   apiInt(object, "isFollow") != 0,
		IsBlocked:    apiInt(object, "isBlackList") != 0,
		RegisteredAt: apiTime(object, "regdate"),
		VerifyTitle:  firstAPIString(object, "verify_title"),
		LikeCount:    apiInt(object, "be_like_num"),
		Gender:       gender,
		BirthYear:    apiInt(object, "birthyear"),
		Astro:        firstAPIString(object, "astro"),
		Region:       joinNonEmpty(" ", firstAPIString(object, "province"), firstAPIString(object, "city")),
		LastActive:   apiTime(object, "logintime"),
		Home:         home,
		HomeFirst:    firstAPIString(object, "selectedTab") == "home",
	}, nil
}

func (b *coolapkBackend) UserEntries(ctx context.Context, uid string, kind backend.UserFeedKind, q backend.PageQuery) (backend.PageEntriesResult, error) {
	request := coolapk.ListRequest{Page: q.Page, FirstItem: q.Cursor.FirstItem, LastItem: q.Cursor.LastItem}
	var response *coolapk.RawResponse
	var err error
	switch kind {
	case backend.UserFeedAll:
		response, err = b.client.GetUserFeedWithCtx(ctx, uid, request)
	case backend.UserFeedArticles:
		response, err = b.client.GetUserArticleFeedWithCtx(ctx, uid, request)
	case backend.UserFeedQA:
		response, err = b.client.GetUserQuestionFeedWithCtx(ctx, uid, request)
	case backend.UserFeedReplies:
		response, err = b.client.GetUserReplyListWithCtx(ctx, uid, request)
	case backend.UserFeedCollections:
		response, err = b.client.GetCollectionsWithCtx(ctx, coolapk.CollectionListRequest{
			UID: uid, Page: request.Page, FirstItem: request.FirstItem, LastItem: request.LastItem,
		})
	case backend.UserFeedPictures:
		q.URL = coolapk.UserPicturesPageURL(uid)
		return b.PageEntries(ctx, q)
	case backend.UserFeedRatings:
		q.URL = coolapk.UserReviewsPageURL(uid)
		return b.PageEntries(ctx, q)
	case backend.UserFeedTrades:
		q.URL = coolapk.UserSecondhandPageURL(uid)
		return b.PageEntries(ctx, q)
	default:
		return backend.PageEntriesResult{}, fmt.Errorf("未知的用户列表：%d", kind)
	}
	objects, err := listObjects(response, err)
	if err != nil {
		return backend.PageEntriesResult{}, err
	}
	return backend.PageEntriesResult{
		Entries: entriesFromObjects(objects), HasMore: len(objects) > 0, Cursor: pageCursor(objects, q.Cursor, q.Page),
	}, nil
}

func (b *coolapkBackend) UserRatingTabs(ctx context.Context, uid string) ([]backend.TopicTab, error) {
	r, err := b.client.GetUserRatingDataWithCtx(ctx, uid)
	if err != nil {
		return nil, err
	}
	var data struct {
		TabList []backend.TopicTab `json:"tabList"`
	}
	if err := r.Decode(&data); err != nil {
		return nil, err
	}
	var tabs []backend.TopicTab
	for _, tab := range data.TabList {
		u, err := url.Parse(tab.URL)
		if err != nil {
			continue
		}
		switch u.Query().Get("targetType") {
		case "3", "7":
			tabs = append(tabs, tab)
		}
	}
	return tabs, nil
}

func (b *coolapkBackend) UserConnections(ctx context.Context, uid string, kind backend.UserConnectionKind, page int) (backend.UserConnectionPage, error) {
	key := fmt.Sprintf("user-connections:%s:%d", uid, kind)
	cursor := b.cursor(key, page)
	request := coolapk.ListRequest{Page: page, LastItem: cursor.last}
	var response *coolapk.RawResponse
	var err error
	if kind == backend.UserFans {
		response, err = b.client.GetFansListWithCtx(ctx, uid, request)
	} else {
		response, err = b.client.GetFollowListWithCtx(ctx, uid, request)
	}
	objects, err := listObjects(response, err)
	if err != nil {
		return backend.UserConnectionPage{}, err
	}
	users := make([]backend.UserConnection, 0, len(objects))
	for _, object := range objects {
		user := object
		if firstAPIString(object, "entityType") == "contacts" {
			// uid is the follower, fuid is the followed account.
			field := "fUserInfo"
			if kind == backend.UserFans {
				field = "userInfo"
			}
			user = apiObject(object, field)
		} else if info := apiObject(object, "userInfo"); info != nil {
			user = info
		}
		author := authorFromObject(user)
		if author.ID != "" {
			users = append(users, backend.UserConnection{
				Author: author, Bio: firstAPIString(user, "bio"), FollowCount: connectionCount(user, "follow"),
				FansCount: connectionCount(user, "fans"), LastActive: apiTime(user, "logintime"),
			})
		}
	}
	// A contacts row's entityId is the follower's UID, not a pagination cursor.
	var next apiCursor
	if len(objects) > 0 {
		next.last = firstAPIString(objects[len(objects)-1], "id")
	}
	b.storeCursor(key, page, next)
	return backend.UserConnectionPage{Users: users, HasMore: len(objects) > 0}, nil
}

func connectionCount(user map[string]any, field string) *int {
	count, err := strconv.Atoi(firstAPIString(user, field))
	if err != nil {
		return nil
	}
	return &count
}

// topicHomeURL is the page of the topic tab: its card lists the categories.
const topicHomeURL = "V11_VERTICAL_TOPIC"

func (b *coolapkBackend) TopicCategories(ctx context.Context) ([]backend.TopicCategory, error) {
	objects, err := listObjects(b.client.GetPageDataListWithCtx(ctx, coolapk.PageDataListRequest{URL: topicHomeURL, Title: "话题", Page: 1}))
	if err != nil {
		return nil, err
	}
	var out []backend.TopicCategory
	for _, card := range objects {
		selected := firstAPIString(cardExtra(card), "selectedTab")
		for _, e := range apiObjects(card, "entities") {
			title, url := firstAPIString(e, "title"), firstAPIString(e, "url")
			if title != "" && url != "" {
				out = append(out, backend.TopicCategory{Title: title, URL: url, Default: title == selected})
			}
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("没有话题分类")
	}
	return out, nil
}

func (b *coolapkBackend) TopicList(ctx context.Context, category backend.TopicCategory, page int, cursor backend.ListCursor) (backend.TopicPage, error) {
	objects, err := listObjects(b.client.GetPageDataListWithCtx(ctx, coolapk.PageDataListRequest{
		URL: category.URL, Title: category.Title, Page: page, FirstItem: cursor.FirstItem, LastItem: cursor.LastItem,
	}))
	if err != nil {
		return backend.TopicPage{}, err
	}
	var items []backend.TopicItem
	for _, o := range objects {
		// The first entry is a configuration card, not a topic.
		if firstAPIString(o, "entityType") != "topic" {
			continue
		}
		items = append(items, backend.TopicItem{
			ID:       apiID(o),
			Title:    firstAPIString(o, "title"),
			LogoURL:  normalizeCoolapkImage(firstAPIString(o, "logo")),
			Subtitle: firstAPIString(o, "subTitle"),
		})
	}
	return backend.TopicPage{Items: items, HasMore: len(items) > 0, Cursor: pageCursor(objects, cursor, page)}, nil
}

func (b *coolapkBackend) PageEntries(ctx context.Context, q backend.PageQuery) (backend.PageEntriesResult, error) {
	switch q.URL {
	case backend.HeadlineURL:
		objects, err := listObjects(b.client.GetHomeFeedWithCtx(ctx, coolapk.HomeFeedRequest{
			Page: q.Page, FirstItem: q.Cursor.FirstItem, LastItem: q.Cursor.LastItem,
		}))
		if err != nil {
			return backend.PageEntriesResult{}, err
		}
		return backend.PageEntriesResult{
			Entries: entriesFromObjects(objects), HasMore: len(objects) > 0, Cursor: pageCursor(objects, q.Cursor, q.Page),
		}, nil
	case backend.MyLikesURL, backend.MyRepliesURL, backend.RepliesToMeURL, backend.MyBlocksURL, backend.MyCollectionsURL, backend.MyRecentVisitsURL:
		return b.myList(ctx, q)
	case backend.FollowedCollectionsURL:
		q.Title = "我关注的收藏单"
	}
	if strings.HasPrefix(q.URL, backend.CollectionURLPrefix) {
		id := strings.TrimPrefix(q.URL, backend.CollectionURLPrefix)
		objects, err := listObjects(b.client.GetCollectionItemListWithCtx(ctx, id, coolapk.ListRequest{
			Page: q.Page, FirstItem: q.Cursor.FirstItem, LastItem: q.Cursor.LastItem,
		}))
		if err != nil {
			return backend.PageEntriesResult{}, err
		}
		return backend.PageEntriesResult{
			Entries: entriesFromObjects(objects), HasMore: len(objects) > 0, Cursor: pageCursor(objects, q.Cursor, q.Page),
		}, nil
	}
	if id, ok := strings.CutPrefix(q.URL, backend.ChannelURLPrefix); ok {
		key := "channel:" + id
		cursor := b.cursor(key, q.Page)
		objects, err := listObjects(b.client.GetChannelArticlesWithCtx(ctx, id, coolapk.ListRequest{
			Page: q.Page, LastItem: cursor.last,
		}))
		if err != nil {
			return backend.PageEntriesResult{}, err
		}
		b.storeCursor(key, q.Page, feedCursor(objects))
		return backend.PageEntriesResult{Entries: entriesFromObjects(objects), HasMore: len(objects) > 0}, nil
	}
	if q.URL == backend.TradeBrandsURL {
		return b.tradeBrands(ctx, q.Page)
	}
	listURL := q.URL
	if q.Page > 1 && q.ContentURL != "" {
		listURL = q.ContentURL
	}
	fetch := func(url string, cursor backend.ListCursor) ([]map[string]any, error) {
		return listObjects(b.client.GetPageDataListWithCtx(ctx, coolapk.PageDataListRequest{
			URL: url, Title: q.Title, Page: q.Page, FirstItem: cursor.FirstItem, LastItem: cursor.LastItem,
		}))
	}
	var objects []map[string]any
	var err error
	cursor := q.Cursor
	if q.URL == backend.ProductCategoriesURL {
		objects, err = listObjects(b.client.GetProductCategoriesWithCtx(ctx))
	} else {
		if listURL != q.ContentURL && q.ContentURL != "" {
			cursor = backend.ListCursor{}
		}
		objects, err = fetch(listURL, cursor)
	}
	if err != nil {
		return backend.PageEntriesResult{}, err
	}
	contentURL := q.ContentURL
	title := pageTitle(objects)
	var head []backend.PageEntry
	if q.Page == 1 {
		contentURL = flexListURL(objects)
		if contentURL != "" && !slices.ContainsFunc(objects, func(o map[string]any) bool {
			return firstAPIString(o, "entityType") == "feed"
		}) {
			head = entriesFromObjects(objects)
			cursor = backend.ListCursor{}
			if contentURL == q.ContentURL {
				cursor = q.Cursor
			}
			objects, err = fetch(contentURL, cursor)
			if err != nil {
				return backend.PageEntriesResult{Title: title}, err
			}
			if len(objects) == 0 && cursor.FirstItem != "" {
				return backend.PageEntriesResult{}, nil
			}
		} else {
			contentURL = ""
		}
	}
	// The card of a product's versions comes empty: the product's page told them.
	for _, o := range objects {
		if firstAPIString(o, "entityTemplate") == "productConfigList" && len(apiObjects(o, "entities")) == 0 {
			if u, err := url.Parse(firstAPIString(o, "url")); err == nil {
				b.mu.Lock()
				rows := b.configs[u.Query().Get("productId")]
				b.mu.Unlock()
				entities := make([]any, len(rows))
				for i, r := range rows {
					entities[i] = r
				}
				o["entities"] = entities
			}
		}
	}
	entries := entriesFromObjects(objects)
	if q.URL == backend.DigitalHomeURL && q.Page == 1 {
		entries = b.digitalFollowedProducts(ctx, entries)
	}
	ranked := q.URL == backend.DigitalRankURL
	for _, o := range objects {
		if firstAPIString(o, "entityTemplate") == "configCard" {
			ranked = apiInt(cardExtra(o), "withRanking") == 1
			break
		}
	}
	// The request keeps the rank style even when a later page has no config card.
	if link, err := url.Parse(strings.TrimPrefix(q.URL, "#")); err == nil {
		query := link.Query()
		extra, _ := decodeAPIObject([]byte(query.Get("configCardExtraData")))
		ranked = ranked || apiInt(extra, "withRanking") == 1
		for i := range entries {
			e := &entries[i]
			if e.Kind == backend.EntryProduct || (query.Get("ratingUI") == "1" && strings.HasPrefix(e.ID, "topic:")) {
				e.RatingRow, e.Ranked = true, ranked
			}
		}
	}
	return backend.PageEntriesResult{
		Entries: append(head, entries...), HasMore: len(objects) > 0 && q.URL != backend.ProductCategoriesURL,
		Title: title, ContentURL: contentURL, Cursor: pageCursor(objects, cursor, q.Page),
	}, nil
}

// Pinned cards and client instructions are outside the scrollable list.
func pageCursor(objects []map[string]any, previous backend.ListCursor, page int) backend.ListCursor {
	var cursor backend.ListCursor
	for _, o := range objects {
		switch firstAPIString(o, "entityTemplate") {
		case "configCard", "refreshCard":
			continue
		}
		if apiInt(o, "entityFixed") == 1 {
			continue
		}
		if id := apiID(o); id != "" {
			if cursor.FirstItem == "" {
				cursor.FirstItem = id
			}
			cursor.LastItem = id
		}
	}
	if cursor.FirstItem == "" {
		return previous
	}
	if page > 1 && previous.FirstItem != "" {
		cursor.FirstItem = previous.FirstItem
	}
	return cursor
}

func isDeviceEnvironmentCard(e backend.PageEntry) bool {
	return e.Card != nil && e.Card.Kind == backend.CardDeviceEnvironment
}

// digitalFollowedProducts replaces the environment recommendations with the signed-in account's products.
func (b *coolapkBackend) digitalFollowedProducts(ctx context.Context, entries []backend.PageEntry) []backend.PageEntry {
	i := slices.IndexFunc(entries, isDeviceEnvironmentCard)
	if i < 0 {
		return entries
	}
	if b.SessionUID() != "" {
		objects, err := listObjects(b.client.GetPageDataListWithCtx(ctx, coolapk.PageDataListRequest{
			URL: backend.MyProductsURL, Title: "关注的数码", Page: 1,
		}))
		if err == nil {
			c := &backend.Card{Kind: backend.CardFollowedProducts, Title: "我的关注", URL: backend.MyProductsURL, More: "更多"}
			for _, o := range objects {
				if firstAPIString(o, "entityType") == "product" {
					if item, ok := cardItem(o); ok {
						c.Items = append(c.Items, item)
					}
				}
				if len(c.Items) == 4 {
					break
				}
			}
			if len(c.Items) > 0 {
				entries[i].Card = c
				return entries
			}
		}
	}
	return slices.Delete(entries, i, i+1)
}

func pageTitle(objects []map[string]any) string {
	for _, o := range objects {
		if firstAPIString(o, "entityTemplate") == "configCard" {
			return firstAPIString(cardExtra(o), "pageTitle")
		}
	}
	return ""
}

func feedLikeActivity(info map[string]any) *backend.FeedLikeActivity {
	message := cleanAPIText(firstAPIString(info, "message"))
	if message == "" {
		return nil
	}
	target := backend.ResolveLink(firstAPIString(info, "url"))
	if target.Kind != backend.LinkPage {
		return nil
	}
	page, err := url.Parse(strings.TrimPrefix(target.Param, "#"))
	if err != nil || page.Path != "/memberDoingRecent/memberDoingFeedList" || page.Query().Get("type") != "recent_like_feed_list" {
		return nil
	}
	return &backend.FeedLikeActivity{Message: message, Target: target}
}

// entriesFromObjects reads the rows of a server page: posts, products,
// categories, and the cards the app shows; the rows other cards hold show as
// rows of their own.
func entriesFromObjects(objects []map[string]any) []backend.PageEntry {
	var entries []backend.PageEntry
	seen := map[string]bool{}
	var visit func(map[string]any)
	visit = func(o map[string]any) {
		switch firstAPIString(o, "entityType") {
		case "feed":
			if f := feedFromObject(o); f.ID != "" && !seen["feed:"+f.ID] {
				seen["feed:"+f.ID] = true
				e := backend.PageEntry{Kind: backend.EntryFeed, ID: f.ID, Feed: &f,
					Pinned: apiInt(o, "isStickTop") == 1, LikeActivity: feedLikeActivity(apiObject(o, "topInfo"))}
				if firstAPIString(o, "entityTemplate") == "articleNews" {
					e.Kind, e.Title = backend.EntryNews, firstAPIString(o, "editor_title", "message_title")
					if e.Title == "" {
						e.Title, _, _ = strings.Cut(f.Content, "\n")
					}
				}
				entries = append(entries, e)
			}
			return
		case "product":
			if id := apiID(o); id != "" && !seen["product:"+id] {
				seen["product:"+id] = true
				entries = append(entries, backend.PageEntry{
					Kind: backend.EntryProduct, ID: id, Title: firstAPIString(o, "title"),
					LogoURL:  normalizeCoolapkImage(firstAPIString(o, "logo")),
					Subtitle: productSubtitle(o), Hot: firstAPIString(o, "hot_num_txt"),
					Discussions: firstAPIString(o, "feed_comment_num_txt", "feed_comment_num"), Score: searchScore(o, "owner_star_average_score", "star_average_score"),
					Rating:   productRating(o),
					Followed: apiInt(apiObject(o, "userAction"), "follow") == 1,
					Timeline: strings.HasPrefix(firstAPIString(o, "entityTemplate"), "productTimeline"),
				})
			}
			return
		case "productBrand":
			if url := firstAPIString(o, "url"); url != "" {
				entries = append(entries, backend.PageEntry{
					Kind: backend.EntryCategory, ID: "category:" + apiID(o), Title: firstAPIString(o, "title"),
					LogoURL:  normalizeCoolapkImage(firstAPIString(o, "logo")),
					Subtitle: productCount(apiInt(o, "product_num")), URL: url,
				})
			}
			return
		case "user", "contacts":
			// A person of a ranking (#/member/rankList, #/user/statList).
			if u := authorFromObject(o); u.ID != "" && !seen["user:"+u.ID] {
				seen["user:"+u.ID] = true
				entries = append(entries, backend.PageEntry{
					Kind: backend.EntryLink, ID: "user:" + u.ID, Title: u.Name, LogoURL: u.AvatarURL, Round: true,
					Subtitle: userSubtitle(o), URL: "/u/" + u.ID,
				})
			}
			return
		case "dyh":
			if id := apiID(o); id != "" && !seen["dyh:"+id] {
				seen["dyh:"+id] = true
				entries = append(entries, backend.PageEntry{
					Kind: backend.EntryCategory, ID: "dyh:" + id, Title: firstAPIString(o, "title"),
					LogoURL: normalizeCoolapkImage(firstAPIString(o, "logo")), Subtitle: firstAPIString(o, "description"),
					URL: backend.ChannelURLPrefix + id,
				})
			}
			return
		case "topic":
			if title := firstAPIString(o, "title"); title != "" && !seen["topic:"+title] {
				seen["topic:"+title] = true
				hot := firstAPIString(o, "hot_num_txt")
				discussions := firstAPIString(o, "commentnum_txt", "commentnum")
				subtitle := ""
				if hot != "" {
					subtitle = hot + "热度"
				}
				if discussions != "" {
					subtitle = joinNonEmpty("  ", subtitle, discussions+"讨论")
				}
				entries = append(entries, backend.PageEntry{
					Kind: backend.EntryLink, ID: "topic:" + title, Title: title, LogoURL: normalizeCoolapkImage(firstAPIString(o, "logo")),
					Subtitle: subtitle,
					Hot:      hot, Discussions: discussions, Score: searchScore(o, "star_average_score"),
					Rating: itemRating(o, "star_average_score", "rating_average_score"),
					URL:    "/t/" + title,
				})
			}
			return
		case "itemPlaceHolder":
			if title := cleanAPIText(firstAPIString(o, "title")); title != "" {
				id := apiID(o)
				key := "collection-placeholder:" + id
				if id == "" || !seen[key] {
					seen[key] = true
					if id == "" {
						key = ""
					}
					note := &backend.Card{Kind: backend.CardNote, Note: []backend.RichSpan{{Text: title}}}
					entries = append(entries, backend.PageEntry{Kind: backend.EntryCard, ID: key, Card: note})
				}
			}
			return
		case "collection":
			if id := apiID(o); id != "" && !seen["collection:"+id] {
				seen["collection:"+id] = true
				entries = append(entries, backend.PageEntry{
					Kind: backend.EntryCategory, ID: "collection:" + id, Title: firstAPIString(o, "title"),
					LogoURL:  normalizeCoolapkImage(firstAPIString(o, "cover_pic", "logo")),
					Subtitle: joinNonEmpty("  ", countText(firstAPIString(o, "item_num"), "个内容"), firstAPIString(o, "description")),
					URL:      backend.CollectionURLPrefix + id,
				})
			}
			return
		case "recentHistory":
			if link := firstAPIString(o, "url"); link != "" {
				visit := &backend.RecentVisit{
					ID: apiID(o), TargetType: firstAPIString(o, "target_type"),
					TargetID: firstAPIString(o, "target_id"), Pinned: apiInt(o, "is_top") == 1,
					KindLabel: firstAPIString(o, "target_type_title"),
				}
				var counts []string
				if follows := firstAPIString(o, "follow_num"); follows != "" {
					counts = append(counts, follows+"关注")
				}
				if visit.TargetType == "user" {
					if fans := firstAPIString(o, "fans_num"); fans != "" {
						counts = append(counts, fans+"粉丝")
					}
				} else if discussions := firstAPIString(o, "comment_num"); discussions != "" {
					counts = append(counts, discussions+"讨论")
				}
				entries = append(entries, backend.PageEntry{
					Kind: backend.EntryLink, ID: visit.ID, Title: firstAPIString(o, "title"), URL: link,
					Subtitle: strings.Join(counts, " "), LogoURL: normalizeCoolapkImage(firstAPIString(o, "logo")),
					Round: visit.TargetType == "user", RecentVisit: visit,
				})
			}
			return
		case "pear_goods":
			if link := firstAPIString(o, "goods_url", "goods_buy_url"); link != "" {
				event := &backend.OfflineEvent{Date: firstAPIString(o, "goods_promo_title")}
				for tag := range strings.SplitSeq(firstAPIString(o, "goods_tags"), ",") {
					if tag = strings.TrimSpace(tag); tag != "" {
						event.Tags = append(event.Tags, tag)
					}
				}
				entries = append(entries, backend.PageEntry{
					Kind: backend.EntryOfflineEvent, ID: "goods:" + apiID(o), Title: firstAPIString(o, "goods_title", "title"),
					LogoURL: normalizeCoolapkImage(firstAPIString(o, "goods_pic")), URL: link, Event: event,
				})
			}
			return
		case "feed_reply":
			// A comment of the account's own lists shows as the post it is on,
			// which it opens.
			if f := replyAsFeed(o); f.ID != "" && !seen["reply:"+apiID(o)] {
				seen["reply:"+apiID(o)] = true
				entries = append(entries, backend.PageEntry{Kind: backend.EntryFeed, ID: "reply:" + apiID(o), Feed: &f})
			}
			return
		case "card":
			if c := cardFromObject(o); c != nil {
				id := "card:" + firstAPIString(o, "entityTemplate") + ":" + c.Title + ":" + apiID(o)
				if !seen[id] {
					seen[id] = true
					entries = append(entries, backend.PageEntry{Kind: backend.EntryCard, ID: id, Card: c})
				}
				return
			}
		}
		for _, child := range apiObjects(o, "entities") {
			visit(child)
		}
	}
	for _, o := range objects {
		visit(o)
	}
	return entries
}

// userSubtitle is the followers of a person's row, and their bio.
func userSubtitle(o map[string]any) string {
	fans := ""
	if n := apiInt(o, "fans"); n > 0 {
		fans = strconv.Itoa(n) + "粉丝"
	}
	return joinNonEmpty("  ", fans, strings.TrimSpace(firstAPIString(o, "bio")))
}

func joinNonEmpty(sep string, parts ...string) string {
	var kept []string
	for _, p := range parts {
		if p != "" {
			kept = append(kept, p)
		}
	}
	return strings.Join(kept, sep)
}

// productSubtitle is the score and the followers of a product row.
func productSubtitle(o map[string]any) string {
	var parts []string
	if score := firstAPIString(o, "star_average_score"); score != "" && score != "0" && score != "0.0" {
		parts = append(parts, score+"分")
	}
	if follows := firstAPIString(o, "follow_num_txt"); follows != "" && follows != "0" {
		parts = append(parts, follows+"人关注")
	}
	return strings.Join(parts, "  ")
}

func searchScore(o map[string]any, keys ...string) string {
	for _, key := range keys {
		value := firstAPIString(o, key)
		if score, err := strconv.ParseFloat(value, 64); err == nil && score > 0 {
			if score == 10 {
				return "10"
			}
			return value
		}
	}
	return ""
}

// productCount is the size of a product category, "" when it is not known.
func productCount(n int) string {
	if n <= 0 {
		return ""
	}
	return strconv.Itoa(n) + " 款"
}

// myList lists one of the signed-in account's own lists.
func (b *coolapkBackend) myList(ctx context.Context, q backend.PageQuery) (backend.PageEntriesResult, error) {
	uid := b.SessionUID()
	if uid == "" {
		return backend.PageEntriesResult{}, fmt.Errorf("请先登录")
	}
	r := coolapk.ListRequest{Page: q.Page, FirstItem: q.Cursor.FirstItem, LastItem: q.Cursor.LastItem}
	var response *coolapk.RawResponse
	var err error
	switch q.URL {
	case backend.MyCollectionsURL:
		// Resolve the owner from the session so the list includes private collections.
		response, err = b.client.GetCollectionsWithCtx(ctx, coolapk.CollectionListRequest{Page: r.Page, FirstItem: r.FirstItem, LastItem: r.LastItem})
	case backend.MyBlocksURL:
		response, err = b.client.GetBlackListWithCtx(ctx, r)
	case backend.MyLikesURL:
		response, err = b.client.GetUserLikeListWithCtx(ctx, uid, r)
	case backend.MyRepliesURL:
		response, err = b.client.GetUserReplyListWithCtx(ctx, uid, r)
	case backend.RepliesToMeURL:
		response, err = b.client.GetUserReplyToMeListWithCtx(ctx, uid, r)
	case backend.MyRecentVisitsURL:
		response, err = b.client.GetRecentHistoryWithCtx(ctx, r)
	}
	objects, err := listObjects(response, err)
	if err != nil {
		return backend.PageEntriesResult{}, err
	}
	return backend.PageEntriesResult{
		Entries: entriesFromObjects(objects), HasMore: len(objects) > 0, Cursor: pageCursor(objects, q.Cursor, q.Page),
	}, nil
}

// replyAsFeed reads a comment as a card of the post it is on: its author,
// time and text, and the post's id.
func replyAsFeed(o map[string]any) backend.Feed {
	f := backend.Feed{ID: firstAPIString(o, "fid", "feedid"), Kind: backend.PostComment}
	f.Author = backend.Author{
		ID:        firstAPIString(o, "uid"),
		Name:      firstAPIString(o, "username"),
		AvatarURL: normalizeCoolapkImage(firstAPIString(o, "userAvatar")),
	}
	f.PublishedAt = apiTime(o, "dateline")
	f.Content, f.Rich = backend.RichTextFromAPI(firstAPIString(o, "message"))
	return f
}

// countText is a count the server gives, with its unit, or nothing for none.
func countText(n, unit string) string {
	if n == "" || n == "0" {
		return ""
	}
	return n + unit
}

// tradeBrands lists the kinds of second-hand goods, each leading to its
// posts, in the order the server sends them.
func (b *coolapkBackend) tradeBrands(ctx context.Context, page int) (backend.PageEntriesResult, error) {
	if page > 1 {
		return backend.PageEntriesResult{}, nil
	}
	response, err := b.client.GetErshouBrandsWithCtx(ctx)
	if err != nil {
		return backend.PageEntriesResult{}, err
	}
	// The kinds are an object keyed by their ids, whose order is the
	// server's: it is read from the JSON, as a map would lose it.
	var groups []struct {
		Type     string          `json:"type"`
		Entities json.RawMessage `json:"entities"`
	}
	if err := json.Unmarshal(response.Data, &groups); err != nil {
		return backend.PageEntriesResult{}, fmt.Errorf("解析二手分类: %w", err)
	}
	kinds := &backend.Card{Kind: backend.CardIcons}
	for _, g := range groups {
		if g.Type != "ershouType" {
			continue
		}
		decoder := json.NewDecoder(bytes.NewReader(g.Entities))
		if _, err := decoder.Token(); err != nil {
			return backend.PageEntriesResult{}, fmt.Errorf("解析二手分类: %w", err)
		}
		for decoder.More() {
			key, err := decoder.Token()
			if err != nil {
				return backend.PageEntriesResult{}, fmt.Errorf("解析二手分类: %w", err)
			}
			var kind struct{ Title, Logo string }
			if err := decoder.Decode(&kind); err != nil {
				return backend.PageEntriesResult{}, fmt.Errorf("解析二手分类: %w", err)
			}
			kinds.Items = append(kinds.Items, backend.CardItem{Title: kind.Title, Pic: normalizeCoolapkImage(kind.Logo),
				URL: "#/feed/ershouList?ershouType=" + fmt.Sprint(key) + "&dataListType=staggered"})
		}
	}
	if len(kinds.Items) == 0 {
		return backend.PageEntriesResult{}, nil
	}
	return backend.PageEntriesResult{Entries: []backend.PageEntry{{Kind: backend.EntryCard, ID: "card:trade-kinds", Card: kinds}}}, nil
}

// flexListURL reads the url a page's configCard names for its content list,
// which the clients fetch apart from the page's own cards.
func flexListURL(objects []map[string]any) string {
	for _, o := range objects {
		if firstAPIString(o, "entityTemplate") != "configCard" {
			continue
		}
		extra := apiObject(o, "extraDataArr")
		if extra == nil {
			var parsed map[string]any
			if err := json.Unmarshal([]byte(firstAPIString(o, "extraData")), &parsed); err == nil {
				extra = parsed
			}
		}
		if extra == nil {
			continue
		}
		if firstAPIString(extra, "flexList") != "" {
			if u := firstAPIString(extra, "url"); u != "" {
				return u
			}
		}
	}
	return ""
}
