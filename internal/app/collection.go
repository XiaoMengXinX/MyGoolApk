package app

import (
	"context"
	"strings"

	"github.com/nsgo-dev/nsgo/core"

	"app/internal/backend"
)

func (a *App) collectionsChanged() {
	s := a.account.collections
	s.Set(s.GetUntracked() + 1)
}

func (a *App) collectionsPage(cx *core.Scope, title string, g *tabGroup) core.Node {
	open := core.NewSignal(cx, false)
	checking := false
	revision := a.account.collections.GetUntracked()
	cx.Effect(func() {
		next := a.account.collections.Get()
		if next != revision {
			revision = next
			g.reload(tabPage)
		}
	})
	add := iconAction(&symbols.Add, "新建收藏单", func() {
		if checking || !a.requireLogin() {
			return
		}
		checking = true
		backgroundErr(a, a.backend.CheckCollectionCount, func(err error) {
			checking = false
			if err != nil {
				a.notice(err.Error())
				return
			}
			open.Set(true)
		})
	})
	return a.glassScreen(cx, titled(title),
		core.Show{When: func() bool { return g.selected.Get() == 0 }, Then: func(*core.Scope) core.Node { return add }},
		func(cx *core.Scope) core.Node {
			return core.Group{g.view(cx, nil), core.Show{When: open.Get, Then: func(cx *core.Scope) core.Node {
				return a.collectionEditor(cx, "", backend.CollectionDraft{}, func() { open.Set(false) }, func(backend.CollectionDetail) {
					a.collectionsChanged()
				})
			}}}
		},
	)
}

func (a *App) collectionEditor(cx *core.Scope, id string, draft backend.CollectionDraft, close func(), onSave func(backend.CollectionDetail)) core.Node {
	title := core.NewSignal(cx, draft.Title)
	description := core.NewSignal(cx, draft.Description)
	public := core.NewSignal(cx, draft.Public)
	saving := core.NewSignal(cx, false)
	errText := core.NewSignal(cx, "")
	heading := "新建收藏单"
	if id != "" {
		heading = "编辑收藏单"
	}
	canSave := func() bool { return !saving.Get() && strings.TrimSpace(title.Get()) != "" }
	save := func() {
		saving.Set(true)
		errText.Set("")
		next := backend.CollectionDraft{
			Title: strings.TrimSpace(title.GetUntracked()), Description: strings.TrimSpace(description.GetUntracked()),
			CoverURL: draft.CoverURL, Public: public.GetUntracked(),
		}
		background(a, func(ctx context.Context) (backend.CollectionDetail, error) {
			return a.backend.SaveCollection(ctx, id, next)
		}, func(d backend.CollectionDetail, err error) {
			saving.Set(false)
			if err != nil {
				errText.Set(err.Error())
				return
			}
			close()
			onSave(d)
		})
	}
	dismiss := func() {
		if !saving.GetUntracked() {
			close()
		}
	}
	field := func(name string, value *core.Signal[string], multiline bool, height core.Points) core.Node {
		return core.Input{
			Label: name, Placeholder: name, Value: value.Get, OnChange: value.Set,
			Multiline: multiline, Disabled: saving.Get,
			Class: "bg-surface-container-high text-on-surface",
			Style: textStyle(textBody, 400).Merge(core.Style{
				Height: core.Pt(height), Padding: core.Symmetric(8, 12), CornerRadius: 12,
			}),
		}
	}
	return a.bottomSheet(func() bool { return true }, dismiss,
		label(heading, textTitle, 500, "text-on-surface"),
		field("名称", title, false, 48), field("简介", description, true, 68),
		row(core.Style{AlignItems: core.AlignCenter}, "",
			label("公开收藏单", textBody, 400, "text-on-surface"), spacer,
			appSwitch(public.Get, nil, func(on bool) {
				if !saving.GetUntracked() {
					public.Set(on)
				}
			}, "公开收藏单")),
		core.Show{When: func() bool { return errText.Get() != "" }, Then: func(*core.Scope) core.Node {
			return core.Text{ContentFunc: errText.Get, Style: textStyle(textSecondary, 400), Class: "text-error"}
		}},
		row(core.Style{AlignItems: core.AlignCenter, Gap: 8}, "", spacer,
			textButton("取消", dismiss), filledButton("保存", canSave, save)),
	)
}

func (a *App) collectionPage(cx *core.Scope, title, id string) core.Node {
	detail := core.NewSignalFunc(cx, backend.CollectionDetail{CollectionDraft: backend.CollectionDraft{Title: title}}, nil)
	busy := core.NewSignal(cx, false)
	editing := core.NewSignal(cx, false)
	detailErr := core.NewSignal(cx, "")
	closed := false
	cx.Cleanup(func() { closed = true })
	owned := func() bool {
		d := detail.Get()
		return d.Author.ID != "" && d.Author.ID == a.account.uid.Get() && !d.Default
	}
	revision := 0
	load := func() {
		revision++
		request := revision
		background(a, func(ctx context.Context) (backend.CollectionDetail, error) {
			return a.backend.CollectionDetail(ctx, id)
		}, func(d backend.CollectionDetail, err error) {
			if request != revision {
				return
			}
			if err != nil {
				detailErr.Set(err.Error())
				return
			}
			detail.Set(d)
			detailErr.Set("")
		})
	}
	load()
	follow := func() {
		if busy.GetUntracked() || !a.requireLogin() {
			return
		}
		next := !detail.GetUntracked().Followed
		busy.Set(true)
		a.changeFollow(next, detail.GetUntracked().Title, func(ctx context.Context) error {
			return a.backend.SetCollectionFollow(ctx, id, next)
		}, func(err error) {
			busy.Set(false)
			if err != nil {
				a.notice("未能更新关注状态：" + err.Error())
				return
			}
			revision++
			d := detail.GetUntracked()
			if d.Followed != next {
				if next {
					d.Followers++
				} else {
					d.Followers = max(0, d.Followers-1)
				}
				d.Followed = next
				detail.Set(d)
			}
			a.collectionsChanged()
		}, func() { busy.Set(false) })
	}
	remove := func() {
		cx.ShowAlert(core.AlertConfig{
			Title: "删除收藏单？", Message: "此操作会删除收藏单及其中的收藏记录。", Cancelable: true,
			Actions: []core.AlertAction{{Label: "取消", Role: core.AlertCancel}, {Label: "删除", Role: core.AlertDestructive}},
		}, func(choice int) {
			if choice != 1 {
				return
			}
			pop := a.nav.popCurrent()
			busy.Set(true)
			backgroundErr(a, func(ctx context.Context) error { return a.backend.DeleteCollection(ctx, id) }, func(err error) {
				busy.Set(false)
				if err != nil {
					a.notice("删除失败：" + err.Error())
					return
				}
				a.collectionsChanged()
				if !closed {
					pop()
				}
			})
		})
	}
	type collectionHeaderShape struct {
		errText     string
		loaded      bool
		canFollow   bool
		coverURL    string
		description string
	}
	header := dynamicShape(cx, func() collectionHeaderShape {
		d := detail.Get()
		return collectionHeaderShape{
			errText:     detailErr.Get(),
			loaded:      d.Author.ID != "",
			canFollow:   d.Public && d.Author.ID != a.account.uid.Get(),
			coverURL:    d.CoverURL,
			description: d.Description,
		}
	}, func(cx *core.Scope, shape collectionHeaderShape) core.Node {
		if shape.errText != "" {
			return errorBanner(shape.errText, load, func() { detailErr.Set("") })
		}
		if !shape.loaded {
			return core.Group{}
		}
		meta := func() string {
			d := detail.Get()
			visibility := "私密"
			if d.Public {
				visibility = "公开"
			}
			return joinNonEmpty([]string{visibility, formatCount(d.Items) + "个内容", formatCount(d.Followers) + "人关注"}, "  ")
		}
		var cover core.Node
		if shape.coverURL != "" {
			cover = a.clippedPic(cx, shape.coverURL, 72, 72, 12)
		}
		var action core.Node
		if shape.canFollow {
			action = followActionButton(cx, followButtonSpec{
				followed:           func() bool { return detail.Get().Followed },
				enabled:            func() bool { return !busy.Get() },
				onPress:            follow,
				height:             36,
				hPad:               18,
				followedText:       "取消关注",
				followedLabel:      "取消关注",
				glassFollowedClass: "text-primary",
			})
		}
		var description core.Node
		if shape.description != "" {
			description = label(shape.description, textBody, 400, "text-on-surface")
		}
		return column(core.Style{Padding: core.All(16), Gap: 12}, "bg-surface-container-low",
			row(core.Style{AlignItems: core.AlignCenter, Gap: 12}, "", cover,
				column(fill.Merge(core.Style{Gap: 4}), "",
					tap("收藏单作者", func() { a.openUser(detail.GetUntracked().Author) }, core.Style{AlignSelf: core.AlignStart},
						"", core.Text{ContentFunc: func() string { return displayName(detail.Get().Author.Name) }, MaxLines: 1, Class: "text-on-surface", Style: textStyle(textBody, 500)}),
					core.Text{ContentFunc: meta, MaxLines: 2, Class: "text-on-surface-variant", Style: textStyle(textSecondary, 400)}), action),
			description)
	})
	l := a.newPageList(cx, backend.CollectionURLPrefix+id, title, nil, 0, "")
	actions := core.Show{When: func() bool { return owned() && !busy.Get() }, Then: func(*core.Scope) core.Node {
		return row(core.Style{AlignItems: core.AlignCenter, Gap: 8}, "",
			textButton("编辑", func() { editing.Set(true) }),
			iconAction(&symbols.Delete, "删除收藏单", remove))
	}}
	editor := core.Show{When: editing.Get, Then: func(cx *core.Scope) core.Node {
		return a.collectionEditor(cx, id, detail.GetUntracked().CollectionDraft, func() { editing.Set(false) }, func(d backend.CollectionDetail) {
			revision++
			current := detail.GetUntracked()
			current.CollectionDraft = d.CollectionDraft
			detail.Set(current)
			a.collectionsChanged()
		})
	}}
	return a.screen(func() string { return detail.Get().Title }, actions,
		a.entryList(cx, l, listSpec{pushed: true, header: header, onRefresh: func() { load(); l.p.reload() }}), editor)
}
