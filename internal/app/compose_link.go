package app

import (
	"cmp"
	"context"
	"strings"

	"github.com/nsgo-dev/nsgo/core"

	"app/internal/backend"
)

func (a *App) composeAttachments(cx *core.Scope, expanded *core.Signal[bool], link *core.Signal[backend.Link], video *core.Signal[backend.PublishVideo], declaration *core.Signal[int], insert func(string), hasPhotos, disabled func() bool, finish func()) (core.Node, core.Node, core.Node) {
	sheet := core.NewSignal(cx, "")
	open := func(name string) func() { return func() { expanded.Set(false); sheet.Set(name) } }
	panel := core.Show{When: expanded.Get, Then: func(*core.Scope) core.Node {
		return row(core.Style{Padding: core.Symmetric(8, 4), JustifyContent: core.JustifySpaceAround}, "bg-surface-container",
			chatAttachmentAction(&symbols.Link, "链接", "添加链接", open("链接")),
			chatAttachmentAction(&symbols.PlayArrow, "视频", "添加视频", open("视频")),
			chatAttachmentAction(&symbols.Article, "动态", "添加动态", open("动态")),
			chatAttachmentAction(&symbols.Verified, "内容声明", "内容声明", open("内容声明")))
	}}
	const original = 1
	const protected = 2
	const repost = 3
	declarationName := func(id int) string {
		switch id {
		case original:
			return "内容原创"
		case protected:
			return "未经允许，禁止转载"
		case repost:
			return "内容转载"
		}
		return "无需声明"
	}
	attachment := func(glyph *symbol, title, name string, remove func()) core.Node {
		button := iconActionWithDisabled(&symbols.Close, "移除"+name, remove, disabled)
		return row(core.Style{Padding: core.Symmetric(0, 16), Gap: 8, AlignItems: core.AlignCenter}, "",
			icon(glyph, 24, "text-on-surface-variant"), core.Text{Content: title, MaxLines: 1, Style: fill.Merge(textStyle(textBody, 400)), Class: "text-on-surface"}, button)
	}
	cards := core.Dynamic(func(*core.Scope) core.Node {
		var rows []core.Node
		if item := link.Get(); item.URL != "" {
			rows = append(rows, attachment(&symbols.Link, cmp.Or(item.Title, item.URL), "链接", func() { link.Set(backend.Link{}) }))
		}
		if item := video.Get(); item.URL != "" {
			rows = append(rows, attachment(&symbols.PlayArrow, cmp.Or(item.Title, item.URL), "视频", func() { video.Set(backend.PublishVideo{}) }))
		}
		if d := declaration.Get(); d != 0 {
			rows = append(rows, listItem(&symbols.Verified, "内容声明", label(declarationName(d), textSecondary, 400, "text-on-surface-variant"), open("内容声明")))
		}
		return core.Group(rows)
	})
	dialogs := sheetFor(sheet.Get, "", func(cx *core.Scope, kind string, shown func() bool) core.Node {
		// The sheet outlives its closing to animate out; what it was
		// fetching stops when it closes.
		ctx, cancel := context.WithCancel(cx.Context())
		close := func() {
			cancel()
			cx.DismissKeyboard()
			sheet.Set("")
			finish()
		}
		title := label(kind, textTitle, 500, "text-on-surface")
		switch kind {
		case "动态":
			return a.chatFeedPicker(cx, shown, close, func(post backend.SharedFeed) {
				insert(" https://www.coolapk.com/feed/" + post.ID + " ")
				close()
			})
		case "内容声明":
			pick := func(d int) func() { return func() { declaration.Set(d) } }
			isOriginal := func() bool { return declaration.Get() == original || declaration.Get() == protected }
			return a.bottomSheetWithHeader(shown, close, title, listGroup(
				radioSetting("无需声明", func() bool { return declaration.Get() == 0 }, pick(0)),
				radioSetting("内容原创", isOriginal, pick(original)),
				core.Show{When: isOriginal, Then: func(*core.Scope) core.Node {
					return toggleRow(nil, "未经允许，禁止转载", func() bool { return declaration.Get() == protected }, func(on bool) {
						if on {
							declaration.Set(protected)
						} else {
							declaration.Set(original)
						}
					})
				}},
				radioSetting("内容转载", func() bool { return declaration.Get() == repost }, pick(repost))),
				filledButton("完成", func() bool { return true }, close))
		}
		isVideo := kind == "视频"
		dialogTitle := "添加网页链接"
		initial := link.GetUntracked().URL
		if isVideo {
			dialogTitle = "添加视频链接"
			initial = video.GetUntracked().URL
		}
		address := core.NewSignal(cx, initial)
		busy := core.NewSignal(cx, false)
		failure := core.NewSignal(cx, "")
		field := core.Input{Label: "链接地址", Placeholder: "https://", Value: address.Get, Disabled: busy.Get, OnChange: func(value string) {
			address.Set(value)
			failure.Set("")
		}, Class: "bg-surface-container-high text-on-surface", Style: textStyle(textBody, 400).Merge(core.Style{Height: core.Pt(48), Padding: core.Symmetric(0, 12), CornerRadius: 12})}
		urlValue := func() string { return postImageURL(strings.TrimSpace(address.Get())) }
		valid := func() bool { return !busy.Get() && urlValue() != "" }
		add := filledButton("添加", valid, func() {
			href := urlValue()
			if isVideo && hasPhotos() {
				failure.Set("请先移除已选图片")
				return
			}
			busy.Set(true)
			failure.Set("")
			cx.DismissKeyboard()
			go func() {
				var page backend.Link
				var media backend.PublishVideo
				var err error
				if isVideo {
					media, err = a.backend.PublishVideoInfo(ctx, href)
				} else {
					page, err = a.backend.LoadFeedShareURL(ctx, href)
				}
				cx.Post(func() {
					if ctx.Err() != nil {
						return // the sheet closed
					}
					busy.Set(false)
					if err != nil {
						if !isVideo {
							insert(" " + href + " ")
							close()
							a.notice("链接预览不可用，已将网址插入正文")
							return
						}
						failure.Set(err.Error())
						return
					}
					if isVideo {
						video.Set(media)
					} else {
						link.Set(page)
					}
					close()
				})
			}()
		})
		return a.bottomSheetWithHeader(shown, close, label(dialogTitle, textTitle, 500, "text-on-surface"), sheetTextField(cx, field),
			core.Show{When: func() bool { return failure.Get() != "" }, Then: func(*core.Scope) core.Node {
				return labelFunc(failure.Get, textCaption, 400, "text-error")
			}}, add)
	})
	return panel, cards, dialogs
}
