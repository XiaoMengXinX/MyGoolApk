package app

import (
	"context"
	"testing"
	"time"

	"app/internal/backend"
)

type searchCardsBackend struct{ *fakeBackend }

func (b searchCardsBackend) Search(ctx context.Context, q backend.SearchQuery) (backend.SearchPage, error) {
	if q.Keyword == "" {
		return b.fakeBackend.Search(ctx, q)
	}
	switch q.Kind {
	case backend.SearchAll:
		return backend.SearchPage{Entries: []backend.PageEntry{
			{ID: "banner", Kind: backend.EntryCard, Card: &backend.Card{Kind: backend.CardBanner, Items: []backend.CardItem{
				{Title: "选机中心", URL: "https://m.coolapk.com/mp/productSelector/configSearch?&callFunction=indexSearch"},
			}}},
			{ID: "people", Kind: backend.EntryCard, Card: &backend.Card{Kind: backend.CardAvatars, Title: "用户", URL: "tab://user", Items: []backend.CardItem{
				{Title: "匹配用户", URL: "/u/7"},
			}}},
		}}, nil
	case backend.SearchUsers:
		return backend.SearchPage{Entries: []backend.PageEntry{
			{ID: "user:7", Kind: backend.EntryLink, Title: "用户结果页", URL: "/u/7"},
		}}, nil
	default:
		return backend.SearchPage{}, nil
	}
}

func TestSearchUserGroupOpensUsersTab(t *testing.T) {
	app := start(t, searchCardsBackend{newFakeBackend()})
	app.Press("role:button 搜索")
	app.Type("id:search-field", "选机中心")
	app.Submit("id:search-field")
	app.WaitFor("role:button 选机中心", time.Second)
	app.WaitFor("role:button 匹配用户", time.Second)
	app.Press("role:button 查看更多")
	app.WaitFor("text:用户结果页", time.Second)
}
