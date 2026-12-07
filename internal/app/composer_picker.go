package app

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/nsgo-dev/nsgo/base/richeditor"
	"github.com/nsgo-dev/nsgo/core"

	"app/internal/backend"
	"app/internal/diaglog"
)

type composerPickerKind uint8

const (
	composerPickerClosed composerPickerKind = iota
	composerPickerUser
	composerPickerTopic
	composerPickerBoard
)

type composerPicker struct {
	cx          *core.Scope
	a           *App
	kind        *core.Signal[composerPickerKind]
	focus       *composerFocus
	editor      func() *richeditor.Session
	selectBoard func(backend.LinkTarget)
	selectTopic func(string) bool
}

func newComposerPicker(cx *core.Scope, a *App, editor func() *richeditor.Session, focus *composerFocus) *composerPicker {
	return &composerPicker{cx: cx, a: a, kind: core.NewSignal(cx, composerPickerClosed), editor: editor, focus: focus}
}

func (p *composerPicker) open(kind composerPickerKind) {
	if p.kind.GetUntracked() == kind {
		p.close()
		return
	}
	p.focus.suspend(p.cx)
	p.kind.Set(kind)
	diaglog.Infof("composer: opened %s picker", kind)
}

func (p *composerPicker) reset() {
	if kind := p.kind.GetUntracked(); kind != composerPickerClosed {
		diaglog.Infof("composer: closed %s picker", kind)
		p.kind.Set(composerPickerClosed)
	}
}

func (p *composerPicker) close() {
	p.reset()
	p.focus.restore()
}

func (k composerPickerKind) String() string {
	switch k {
	case composerPickerUser:
		return "mention"
	case composerPickerTopic:
		return "topic"
	case composerPickerBoard:
		return "board"
	}
	return "closed"
}

func (p *composerPicker) insert(text string) {
	editor := p.editor()
	editor.Dispatch(editor.State().Tr().InsertText(text, -1, -1).ScrollIntoView())
}

func (p *composerPicker) view() core.Node {
	return core.Dynamic(func(cx *core.Scope) core.Node {
		kind := p.kind.Get()
		if kind == composerPickerClosed {
			return nil
		}
		title, searchLabel, searchKind := "选择话题", "搜索话题", backend.SearchTopics
		mention := kind == composerPickerUser
		if mention {
			title, searchLabel, searchKind = "@用户", "搜索用户", backend.SearchUsers
		}
		board := kind == composerPickerBoard
		recentBoards := p.a.local.RecentPostBoards
		if board {
			title, searchLabel = "发布到", "搜索板块"
			if len(recentBoards) != 0 {
				searchKind = backend.SearchAll
			}
		}
		searchType := core.NewSignal(cx, searchKind)
		query := core.NewSignal(cx, "")
		uid := p.a.account.uid.GetUntracked()
		var selected *core.Signal[[]backend.PageEntry]
		var confirm core.Node
		if mention {
			selected = core.NewSignalFunc[[]backend.PageEntry](cx, nil, nil)
			confirm = row(core.Style{AlignItems: core.AlignCenter}, "",
				core.Text{Class: "text-on-surface-variant", Style: textStyle(textSecondary, 400), ContentFunc: func() string {
					return fmt.Sprintf("已选%d人", len(selected.Get()))
				}},
				spacer,
				filledButton("确定", func() bool { return len(selected.Get()) != 0 }, func() {
					picked := selected.GetUntracked()
					labels := make([]string, len(picked))
					for i, user := range picked {
						labels[i] = "@" + user.Title
					}
					p.close()
					insertComposerTags(p.editor(), "mention", labels...)
					diaglog.Infof("composer: inserted %d mentions", len(labels))
				}))
		}
		selectEntry := func(entry backend.PageEntry) {
			if kind == composerPickerTopic && p.selectTopic != nil {
				if p.selectTopic(entry.Title) {
					p.close()
				}
				return
			}
			p.close()
			if board {
				p.a.rememberPostBoard(entry)
				if entry.Kind == backend.EntryProduct {
					p.selectBoard(backend.LinkTarget{Kind: backend.LinkProduct, Param: entry.ID, Title: entry.Title})
				} else {
					p.selectBoard(backend.LinkTarget{Kind: backend.LinkTopic, Param: entry.Title, Title: entry.Title})
				}
				return
			}
			insertComposerTags(p.editor(), "topic", "#"+entry.Title+"#")
		}
		var boardTypes core.Node
		if board {
			choice := func(title string, value backend.SearchKind) core.Node {
				return compactChip(title, func() bool { return searchType.Get() == value }, func() { searchType.Set(value) })
			}
			boardTypes = row(core.Style{Gap: 8, AlignItems: core.AlignCenter}, "",
				choice("最近", backend.SearchAll), choice("话题", backend.SearchTopics), choice("数码", backend.SearchProducts), spacer,
				textButton("清除板块", func() { p.close(); p.selectBoard(backend.LinkTarget{}) }))
		}
		return p.a.bottomSheetWithHeader(func() bool { return p.kind.Get() == kind }, p.close,
			label(title, textBody, 500, "text-on-surface"),
			pickerSearchField(cx, searchLabel, query),
			boardTypes,
			core.View{StyleFunc: func() core.Style {
				env := cx.Env()
				return core.Style{Height: core.Pt(max(96, (env.Window().Height-env.KeyboardHeight())*0.42))}
			}, Children: []core.Node{
				core.Dynamic(func(cx *core.Scope) core.Node {
					keyword := query.Get()
					searchKind := searchType.Get()
					items := newCursorPager(cx, func(ctx context.Context, page int, cursor backend.ListCursor) (pageBatch[backend.PageEntry], error) {
						if kind == composerPickerTopic {
							result, err := p.a.backend.SearchComposerTopics(ctx, keyword, page, cursor)
							return pageBatch[backend.PageEntry]{items: result.Entries, hasMore: result.HasMore, cursor: result.Cursor}, err
						}
						if board && searchKind == backend.SearchAll {
							entries, err := p.a.backend.RecentPublishBoards(ctx, page)
							more := len(entries) > 0
							if page == 1 {
								entries = mergeByID(slices.Clone(recentBoards), entries, publishBoardKey)
								if len(entries) > 0 {
									err = nil
								}
							}
							if keyword != "" {
								entries = slices.DeleteFunc(entries, func(e backend.PageEntry) bool {
									return !strings.Contains(strings.ToLower(e.Title), strings.ToLower(keyword))
								})
							}
							return pageBatch[backend.PageEntry]{items: entries, hasMore: more}, err
						}
						return p.results(ctx, searchKind, uid, keyword, page, cursor)
					}, func(entry backend.PageEntry) string {
						if board {
							return publishBoardKey(entry)
						}
						return entryKey(entry)
					})
					return pagerList(cx, items, listSpec{inSheet: true, empty: "没有匹配结果"}, func(cx *core.Scope, get func() backend.PageEntry, _ core.ListRow) core.Node {
						if kind == composerPickerTopic {
							item := p.a.selectSearchMatch(cx, false, get, func() { selectEntry(get()) })
							if isGlassUI(cx) {
								item.Class = ""
							}
							return item
						}
						if mention {
							return p.a.mentionPickerRow(cx, get, selected)
						}
						return p.a.personOrTopicPickerRow(cx, get, func() { selectEntry(get()) })
					})
				}),
			}},
			confirm,
		)
	})
}

func (a *App) rememberPostBoard(entry backend.PageEntry) {
	// Only keep the fields the picker needs to show and select the board.
	board := backend.PageEntry{Kind: entry.Kind, ID: entry.ID, Title: entry.Title, LogoURL: entry.LogoURL}
	recent := slices.Clone(a.local.RecentPostBoards)
	key := publishBoardKey(board)
	recent = slices.DeleteFunc(recent, func(e backend.PageEntry) bool { return publishBoardKey(e) == key })
	recent = slices.Insert(recent, 0, board)
	a.local.RecentPostBoards = recent[:min(len(recent), 20)]
	a.saveLocalState()
}

func publishBoardKey(entry backend.PageEntry) string {
	if entry.Kind == backend.EntryProduct {
		return entryKey(entry)
	}
	// A search result can use a numeric ID, but publishing selects topics by name.
	return "topic:" + entry.Title
}

func (p composerPicker) results(ctx context.Context, kind backend.SearchKind, uid, keyword string, page int, cursor backend.ListCursor) (pageBatch[backend.PageEntry], error) {
	if keyword != "" {
		return p.a.searchPickerEntries(ctx, kind, keyword, page, cursor)
	}
	if kind == backend.SearchTopics {
		topics, err := p.a.composerTopics(ctx)
		return pageBatch[backend.PageEntry]{items: topics}, err
	}
	if kind != backend.SearchUsers {
		return pageBatch[backend.PageEntry]{}, nil
	}
	result, err := p.a.backend.UserConnections(ctx, uid, backend.UserFollowing, page, cursor)
	entries := make([]backend.PageEntry, 0, len(result.Users))
	for _, user := range result.Users {
		author := user.Author
		entries = append(entries, backend.PageEntry{Kind: backend.EntryLink, ID: "user:" + author.ID, Title: author.Name, LogoURL: author.AvatarURL})
	}
	return pageBatch[backend.PageEntry]{items: entries, hasMore: result.HasMore, cursor: result.Cursor}, err
}

func (a *App) composerTopics(ctx context.Context) ([]backend.PageEntry, error) {
	result, err := a.backend.TopicList(ctx, backend.TopicCategory{
		Title: "推荐", URL: "#/topic/hotTagList?hotType=total&recommend=1",
	}, 1, backend.ListCursor{})
	entries := make([]backend.PageEntry, 0, len(result.Items))
	for _, topic := range result.Items {
		entries = append(entries, backend.PageEntry{Kind: backend.EntryLink, ID: "topic:" + topic.Title,
			Title: topic.Title, LogoURL: topic.LogoURL, Subtitle: topic.Subtitle, URL: "/t/" + topic.Title})
	}
	return entries, err
}

func pickerSearchField(cx *core.Scope, name string, query *core.Signal[string]) core.Node {
	input := core.NewSignal(cx, "")
	var field core.Ref
	search := func(s string) {
		query.Set(strings.TrimSpace(s))
		field.Blur()
	}
	return row(core.Style{Gap: 4, AlignItems: core.AlignCenter}, "",
		sheetTextField(cx, core.Input{Ref: &field, Label: name, Placeholder: name,
			Value: input.Get, OnChange: func(s string) {
				input.Set(s)
				if strings.TrimSpace(s) == "" {
					query.Set("")
				}
			},
			ReturnKeyType: core.ReturnKeySearch, OnSubmit: search,
			Class: "bg-surface-container-high text-on-surface",
			Style: fill.Merge(textStyle(textBody, 400)).Merge(core.Style{
				Height: core.Pt(48), Padding: core.Symmetric(0, 16), CornerRadius: 24,
			})}),
		iconAction(&symbols.Search, name, func() { search(input.GetUntracked()) }))
}

func (a *App) searchPickerEntries(ctx context.Context, kind backend.SearchKind, keyword string, page int, cursor backend.ListCursor) (pageBatch[backend.PageEntry], error) {
	result, err := a.backend.Search(ctx, backend.SearchQuery{Kind: kind, Keyword: keyword, Page: page, Cursor: cursor})
	if kind == backend.SearchProducts {
		entries := slices.DeleteFunc(result.Entries, func(e backend.PageEntry) bool {
			return e.Kind != backend.EntryProduct
		})
		return pageBatch[backend.PageEntry]{items: entries, hasMore: result.HasMore, cursor: result.Cursor}, err
	}
	prefix := "topic:"
	if kind == backend.SearchUsers {
		prefix = "user:"
	}
	entries := slices.DeleteFunc(result.Entries, func(e backend.PageEntry) bool { return !strings.HasPrefix(e.ID, prefix) })
	return pageBatch[backend.PageEntry]{items: entries, hasMore: result.HasMore, cursor: result.Cursor}, err
}

func (a *App) personOrTopicPickerRow(cx *core.Scope, get func() backend.PageEntry, choose func(), trailing ...core.Node) core.View {
	children := []core.Node{
		a.pic(cx, func() string { return get().LogoURL }, core.Cover, "bg-surface-container-highest",
			core.Style{Width: core.Pt(40), Height: core.Pt(40), CornerRadius: 20, Overflow: core.Hidden}),
		core.Text{ContentFunc: func() string { return get().Title }, MaxLines: 1, Class: "text-on-surface", Style: fill.Merge(textStyle(textBody, 400))},
	}
	item := tap("", choose, core.Style{Direction: core.Row, Padding: core.Symmetric(8, 4), Gap: 12, AlignItems: core.AlignCenter}, "", append(children, trailing...)...)
	item.LabelFunc = func() string { return get().Title }
	return item
}

func (a *App) mentionPickerRow(cx *core.Scope, get func() backend.PageEntry, selected *core.Signal[[]backend.PageEntry]) core.View {
	index := func(users []backend.PageEntry) int {
		id := get().ID
		return slices.IndexFunc(users, func(user backend.PageEntry) bool { return user.ID == id })
	}
	checked := func() bool { return index(selected.Get()) >= 0 }
	choice := core.View{
		Style: core.Style{Width: core.Pt(18), Height: core.Pt(18), BorderWidth: 2, CornerRadius: 3,
			FlexShrink: core.NoShrink, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter},
		ClassFunc: func() string {
			if checked() {
				return "bg-primary border-primary"
			}
			return "border-outline"
		},
		Children: []core.Node{core.Show{When: checked, Then: func(*core.Scope) core.Node {
			return icon(&symbols.Check, 14, "text-on-primary")
		}}},
	}
	item := a.personOrTopicPickerRow(cx, get, func() {
		users := slices.Clone(selected.GetUntracked())
		if at := index(users); at >= 0 {
			users = slices.Delete(users, at, at+1)
		} else {
			users = append(users, get())
		}
		selected.Set(users)
	}, choice)
	item.Role, item.Checked = core.RoleCheckbox, checked
	return item
}
