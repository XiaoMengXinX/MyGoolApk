package app

import (
	"context"
	"slices"
	"strings"

	"github.com/nsgo-dev/nsgo/core"

	"app/internal/backend"
	"app/internal/diaglog"
)

type shareStage uint8

const (
	shareClosed shareStage = iota
	shareActions
	shareRecipients
)

type shareSheet struct {
	a     *App
	stage *core.Signal[shareStage]
	link  string
	draft func() backend.MessageDraft
}

func newShareSheet(cx *core.Scope, a *App, link string, draft func() backend.MessageDraft) *shareSheet {
	return &shareSheet{a: a, stage: core.NewSignal(cx, shareClosed), link: link, draft: draft}
}

func (s *shareSheet) open() {
	diaglog.Infof("share: opened actions")
	s.stage.Set(shareActions)
}

// openFor shares another page, for a sheet shared by the cards that open it.
func (s *shareSheet) openFor(link string, draft func() backend.MessageDraft) {
	s.link, s.draft = link, draft
	s.open()
}

func (s *shareSheet) close() {
	diaglog.Infof("share: closed sheet")
	s.stage.Set(shareClosed)
}

func (s *shareSheet) view() core.Node {
	return core.Group{s.actions(), s.recipients()}
}

func (s *shareSheet) actions() core.Node {
	return s.a.bottomSheetWithHeader(func() bool { return s.stage.Get() == shareActions }, s.close,
		label("分享", textBody, 500, "text-on-surface"),
		sheetRows(
			listItem(&symbols.Link, "复制链接", nil, func() {
				s.close()
				s.a.cx.SetClipboard(s.link)
				s.a.notice("链接已复制")
			}),
			listItem(&symbols.Mail, "私信分享", nil, func() {
				s.close()
				if s.a.requireLogin() {
					s.stage.Set(shareRecipients)
					diaglog.Infof("share: opened recipient picker")
				}
			}),
			listItem(&symbols.More, "更多", nil, func() {
				s.close()
				s.a.cx.Share(core.ShareOptions{Text: s.link}, nil)
			}),
		),
	)
}

func (s *shareSheet) recipients() core.Node {
	return sheetFor(func() bool { return s.stage.Get() == shareRecipients }, false, func(cx *core.Scope, _ bool, open func() bool) core.Node {
		query := core.NewSignal(cx, "")
		conversations := s.a.newConversationPager(cx)
		self := "user:" + s.a.backend.SessionUID()
		choose := func(r route) {
			draft := s.draft()
			r.share = &draft
			cx.DismissKeyboard()
			s.close()
			s.a.nav.Push(r)
		}
		recent := pagerList(cx, conversations, listSpec{inSheet: true, bleed: sheetSidePadding, empty: "暂无私信会话"},
			func(cx *core.Scope, get func() backend.Conversation, _ core.ListRow) core.Node {
				entry := func() backend.PageEntry {
					c := get()
					return backend.PageEntry{Title: c.Title, LogoURL: c.AvatarURL}
				}
				return s.a.personOrTopicPickerRow(cx, entry, func() {
					c := get()
					choose(chatRoute(c.Ukey, c.UID, c.Title))
				})
			})
		return s.a.bottomSheetWithHeader(open, s.close,
			label("私信分享", textBody, 500, "text-on-surface"),
			pickerSearchField(cx, "搜索用户", query),
			core.View{StyleFunc: func() core.Style {
				env := cx.Env()
				return core.Style{Height: core.Pt(max(96, (env.Window().Height-env.KeyboardHeight())*0.42))}
			}, Children: []core.Node{
				core.Dynamic(func(cx *core.Scope) core.Node {
					keyword := query.Get()
					if keyword == "" {
						return recent
					}
					results := newCursorPager(cx, func(ctx context.Context, page int, cursor backend.ListCursor) (pageBatch[backend.PageEntry], error) {
						batch, err := s.a.searchPickerEntries(ctx, backend.SearchUsers, keyword, page, cursor)
						batch.items = slices.DeleteFunc(batch.items, func(e backend.PageEntry) bool { return e.ID == self })
						return batch, err
					}, entryKey)
					return pagerList(cx, results, listSpec{inSheet: true, bleed: sheetSidePadding, empty: "没有匹配用户"},
						func(cx *core.Scope, get func() backend.PageEntry, _ core.ListRow) core.Node {
							return s.a.personOrTopicPickerRow(cx, get, func() {
								entry := get()
								if r, ok := s.a.profileChatRoute(strings.TrimPrefix(entry.ID, "user:"), entry.Title); ok {
									choose(r)
								}
							})
						})
				}),
			}},
		)
	})
}
