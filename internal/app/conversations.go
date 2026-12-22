package app

import (
	"context"
	"fmt"
	"slices"

	"github.com/nsgo-dev/nsgo/core"

	"app/internal/backend"
)

func (a *App) conversationsPage(cx *core.Scope) core.Node {
	p := a.messages.conversations
	editing, deleting := core.NewSignal(cx, false), core.NewSignal(cx, false)
	selected := core.NewSignalFunc[[]string](cx, nil, nil)
	gen := a.account.gen
	cancel := func() {
		selected.Set(nil)
		editing.Set(false)
	}
	remove := func() {
		keys := selected.GetUntracked()
		cx.ShowAlert(core.AlertConfig{
			Title: fmt.Sprintf("删除%d个会话？", len(keys)), Cancelable: true,
			Actions: []core.AlertAction{{Label: "取消", Role: core.AlertCancel}, {Label: "删除", Role: core.AlertDestructive}},
		}, func(choice int) {
			if choice != 1 || a.account.gen != gen {
				return
			}
			deleting.Set(true)
			// The rest is deleted even if the reader leaves the page.
			background(a, func(ctx context.Context) ([]string, error) { return a.backend.DeleteConversations(ctx, keys) }, func(deleted []string, err error) {
				if len(deleted) > 0 {
					p.setItems(slices.DeleteFunc(slices.Clone(p.sourceItems()), func(c backend.Conversation) bool {
						return slices.Contains(deleted, c.Ukey)
					}))
					p.restart()
					a.refreshUnread()
				}
				if err != nil {
					a.notice("删除会话失败：" + err.Error())
				}
				if cx.Disposed() {
					return
				}
				deleting.Set(false)
				selected.Set(slices.DeleteFunc(slices.Clone(selected.GetUntracked()), func(key string) bool {
					return slices.Contains(deleted, key)
				}))
				if err == nil {
					cancel()
				}
			})
		})
	}

	actions := core.Dynamic(func(*core.Scope) core.Node {
		if editing.Get() {
			return row(core.Style{AlignItems: core.AlignCenter}, "",
				core.Show{When: func() bool { return !deleting.Get() }, Then: func(*core.Scope) core.Node {
					return textButton("取消", cancel)
				}},
				filledButton("删除", func() bool { return !deleting.Get() && len(selected.Get()) > 0 }, remove))
		}
		if len(p.items.Get()) == 0 {
			return nil
		}
		return textButton("批量删除", func() { editing.Set(true) })
	})
	title := func() string {
		if editing.Get() {
			return fmt.Sprintf("已选%d个会话", len(selected.Get()))
		}
		return "私信"
	}
	return a.glassScreen(cx, title, actions, func(cx *core.Scope) core.Node {
		return pagerList(cx, p, listSpec{pushed: true, empty: "暂无私信"},
			func(cx *core.Scope, get func() backend.Conversation, _ core.ListRow) core.Node {
				summary := a.richTextNode(cx, func() ([]backend.RichSpan, string) {
					c := get()
					return c.LastRich, c.LastMessage
				}, richOptions{size: textSecondary, class: "text-on-surface-variant", maxLines: 2, preview: true}, textStyle(textSecondary, 400))
				body := a.messageRow(cx,
					func() backend.Author { c := get(); return backend.Author{Name: c.Title, AvatarURL: c.AvatarURL} },
					func() string { return get().Title }, core.View{PointerEvents: core.PointerEventsNone, Children: []core.Node{summary}},
					func() string { return formatTimeNow(get().LastTime) }, func() bool { return get().Unread > 0 }, nil)
				chosen := func() bool { return slices.Contains(selected.Get(), get().Ukey) }
				choice := core.View{
					Style: core.Style{Width: core.Pt(22), Height: core.Pt(22), BorderWidth: 2, CornerRadius: 4, FlexShrink: core.NoShrink,
						AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, Margin: core.Edges{Right: 16}},
					ClassFunc: func() string {
						if chosen() {
							return "bg-primary border-primary"
						}
						return "border-outline"
					},
					Children: []core.Node{core.Show{When: chosen, Then: func(*core.Scope) core.Node {
						return icon(&symbols.Check, 16, "text-on-primary")
					}}},
				}
				open := func() {
					c := get()
					a.openChat(c.Ukey, c.UID, c.Title)
				}
				return core.Dynamic(func(*core.Scope) core.Node {
					if !editing.Get() {
						return tap("消息", open, core.Style{}, "", body)
					}
					return core.View{
						Role: core.RoleCheckbox, LabelFunc: func() string { return get().Title },
						Checked: chosen, Disabled: deleting.Get,
						Style:   core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Overflow: core.Hidden},
						Android: core.AndroidViewProps{Ripple: &core.Ripple{}},
						OnPress: func(core.PressEvent) {
							key := get().Ukey
							values := slices.Clone(selected.GetUntracked())
							if at := slices.Index(values, key); at >= 0 {
								values = slices.Delete(values, at, at+1)
							} else {
								values = append(values, key)
							}
							selected.Set(values)
						},
						Children: []core.Node{core.View{Style: fill, Children: []core.Node{body}}, choice},
					}
				})
			})
	})
}
