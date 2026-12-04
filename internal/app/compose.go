package app

import (
	"context"
	"path/filepath"
	"slices"
	"strings"

	"github.com/nsgo-dev/nsgo/base/richeditor"
	"github.com/nsgo-dev/nsgo/core"

	"app/internal/backend"
)

const (
	routeCompose        = "compose"
	routeComposeArticle = "compose-article"
	routeComposeReview  = "compose-review"
)

func (a *App) openCompose() { a.openTopicWriter("") }

func (a *App) openTopicWriter(topic string) {
	if a.requireLogin() {
		a.push(routeCompose, topic)
	}
}

// composePage writes a post.
func (a *App) composePage(cx *core.Scope, r route) core.Node {
	editID := ""
	editVersion := 0
	if r.edit != nil {
		editID = r.edit.draft.EditID
		editVersion = r.edit.draft.EditVersion
	} else if r.draft != nil {
		editID = r.draft.EditID
		editVersion = r.draft.EditVersion
	}
	editing := editID != ""
	initial := ""
	if r.id != "" {
		initial = "#" + r.id + "# "
	}
	text := core.NewSignal(cx, initial)
	private := core.NewSignal(cx, false)
	bigCover := core.NewSignal(cx, r.kind == routeCompose)
	board := core.NewSignal(cx, r.board)
	section := core.NewSignal(cx, backend.PublishSection{})
	shareLink := core.NewSignal(cx, backend.Link{})
	video := core.NewSignal(cx, backend.PublishVideo{})
	declaration := core.NewSignal(cx, 0)
	moreOpen := core.NewSignal(cx, false)
	publishing := core.NewSignal(cx, false)
	errText := core.NewSignal(cx, "")
	editRevision := core.NewSignal(cx, 0)
	var editor *richeditor.Session
	var article *articleComposer
	var review *productReviewEditor
	if r.kind == routeComposeArticle {
		article = newArticleComposer(a, cx)
		editor = article.editor
	} else {
		editor = newPostTextEditor()
	}
	if r.kind == routeComposeReview {
		if r.draft != nil {
			review = newProductReviewEditor(cx, r.draft.Review.Items)
			review.restore(r.draft.Review.Draft)
		} else {
			review = newProductReviewEditor(cx, r.topic.RatingItems)
		}
	}
	if initial != "" {
		editor.Dispatch(editor.State().Tr().InsertText(initial, -1, -1))
	}
	pictures := newComposerPictures(a, cx, func() bool { return publishing.Get() || video.Get().URL != "" })
	if r.edit != nil && r.draft == nil {
		edit := r.edit.draft
		bigCover.Set(edit.BigCover)
		pictures.items.Set(edit.Images)
		if article != nil {
			article.loadArticle(edit.Article)
		} else {
			state := editor.State()
			editor.Dispatch(state.Tr().ReplaceSelection(richeditor.SliceFromText(state.Schema, edit.Message, nil)))
		}
	}
	if saved := r.draft; saved != nil {
		dir := filepath.Join(a.composeDraftDir(), saved.ID)
		doc, err := richeditor.DocFromJSONString(editor.State().Schema, saved.Document)
		if err == nil {
			editor.SetContent(doc)
			err = restoreComposeMedia(dir, saved, pictures, article)
		}
		if err != nil {
			return a.screen(titled("草稿"), nil, statusBlock("无法打开草稿", err.Error(), "", nil))
		}
		private.Set(saved.Private)
		section.Set(saved.Section)
		shareLink.Set(saved.Link)
		video.Set(saved.Video)
		declaration.Set(saved.OriginalType)
		bigCover.Set(saved.BigCover)
		if article != nil {
			article.trackImages()
		}
	}
	activeEditor := func() *richeditor.Session { return editor }
	if article != nil {
		if !article.markdownTools.GetUntracked() && article.markdown.GetUntracked() {
			if err := article.changeMode(false); err != nil {
				article.markdownTools.Set(true)
				errText.Set(err.Error())
			}
		}
		activeEditor = article.activeEditor
	}
	updateText := func() {
		doc := activeEditor().State().Doc
		text.Set(doc.TextBetween(0, doc.Content.Size, "\n", ""))
	}
	updateText()
	editChanged := func(string) {
		updateText()
		editRevision.Set(editRevision.GetUntracked() + 1)
		errText.Set("")
		if article != nil {
			article.trackImages()
		}
	}
	cx.Cleanup(onEditorText(editor, editChanged))
	cx.Effect(func() { editor.SetEditable(!publishing.Get()) })
	if article != nil {
		cx.Cleanup(onEditorText(article.source, editChanged))
		cx.Effect(func() { article.source.SetEditable(!publishing.Get()) })
	}
	draftID, removeDraft := a.watchComposeDraft(cx, r, func() {
		editRevision.Get()
		pictures.items.Get()
		board.Get()
		section.Get()
		shareLink.Get()
		video.Get()
		declaration.Get()
		private.Get()
		bigCover.Get()
		if article != nil {
			article.title.Get()
			article.cover.Get()
			article.markdown.Get()
		} else if review != nil {
			review.observe()
		}
	}, func() (composeDraft, bool) {
		body := strings.TrimSpace(text.GetUntracked())
		saved := composeDraft{EditID: editID, EditVersion: editVersion, Document: editor.JSON(), Board: board.GetUntracked(), Section: section.GetUntracked(),
			Private: private.GetUntracked(), BigCover: bigCover.GetUntracked(), Summary: draftSummary("", body), Link: shareLink.GetUntracked(), Video: video.GetUntracked(), OriginalType: declaration.GetUntracked()}
		for _, file := range pictures.items.GetUntracked() {
			saved.Pictures = append(saved.Pictures, captureDraftFile(file))
		}
		hasContent := body != "" && body != strings.TrimSpace(initial) || len(saved.Pictures) > 0 || saved.Link.URL != "" || saved.Video.URL != "" || saved.OriginalType != 0
		if article != nil {
			saved.Article = article.saveState()
			saved.Summary = draftSummary(saved.Article.Title, body)
			hasContent = hasContent || strings.TrimSpace(saved.Article.Title) != "" || saved.Article.Cover != nil || len(saved.Article.Images) != 0
		} else if review != nil {
			rating := review.draft()
			saved.Review = &productReviewDraftState{Items: review.names[1:], Draft: *rating}
			saved.Summary = draftSummary(r.board.Title, rating.Good)
			hasContent = hasContent || rating.Good != "" || rating.Bad != "" || rating.Stars != 0 || rating.Owner ||
				slices.ContainsFunc(rating.Items, func(stars int) bool { return stars != 0 })
		}
		return saved, hasContent
	})
	var focus composerFocus
	visibility := core.NewSignal(cx, false)
	picker := newComposerPicker(cx, a, activeEditor, &focus)
	detectedTopics := core.NewMemoFunc(cx, func() []string {
		if article == nil {
			return nil
		}
		article.markdown.Get()
		editRevision.Get()
		var names []string
		seen := make(map[string]bool)
		for _, topic := range article.trailingTopics() {
			name := topic.tag[1 : len(topic.tag)-1]
			if !seen[name] {
				names = append(names, name)
				seen[name] = true
			}
		}
		return names
	}, slices.Equal[[]string])
	picker.selectTopic = func(title string) bool {
		editor := activeEditor()
		if article != nil && removeTrailingArticleTopic(editor, article.trailingTopics(), "#"+title+"#") ||
			toggleComposeTopic(editor, title) {
			errText.Set("")
			return true
		}
		errText.Set("最多添加3个话题")
		return false
	}
	picker.selectBoard = func(target backend.LinkTarget) {
		if board.GetUntracked() != target {
			section.Set(backend.PublishSection{})
			board.Set(target)
		}
	}
	emojiOpen := core.NewSignal(cx, false)
	closeTools := func() {
		picker.reset()
		emojiOpen.Set(false)
		moreOpen.Set(false)
	}
	beginPicker := func() {
		closeTools()
		focus.suspend(cx)
	}
	blur := func() {
		focus.discard()
		closeTools()
		activeEditor().Blur()
		cx.DismissKeyboard()
	}
	ctx := cx.Context()
	var publishCtx context.Context
	a.cx.Run(func() { publishCtx = a.cx.Context() })
	visible := pageVisible.Use(cx)
	cx.Effect(func() {
		if !visible() {
			blur()
		}
	})
	recommendations := core.NewSignalFunc[[]backend.PageEntry](cx, nil, nil)
	go func() {
		topics, err := a.composerTopics(ctx)
		if err == nil {
			cx.Post(func() { recommendations.Set(topics) })
		}
	}()
	publish := func() {
		errText.Set("")
		if article == nil && len(composeTopicRanges(editor.State().Doc)) > composeTopicLimit {
			errText.Set("最多添加3个话题")
			return
		}
		draft := backend.FeedDraft{
			EditID: editID, EditVersion: editVersion, Message: strings.TrimSpace(text.GetUntracked()), Private: private.GetUntracked(),
			BigCover: bigCover.GetUntracked(), Board: board.GetUntracked(), Section: section.GetUntracked(), Images: pictures.draft(),
			Link: shareLink.GetUntracked(), Video: video.GetUntracked(), OriginalType: declaration.GetUntracked(),
		}
		if article != nil {
			var err error
			draft.Article, err = article.draft()
			if err != nil {
				errText.Set(err.Error())
				return
			}
		}
		if review != nil {
			draft.Review = review.draft()
		}
		a.setDraftPublishing(draftID, true)
		publishing.Set(true)
		blur()
		go func() {
			feed, err := a.backend.CreateFeed(publishCtx, draft)
			a.cx.Post(func() {
				a.setDraftPublishing(draftID, false)
				onEditor := !cx.Disposed() && visible()
				if !cx.Disposed() {
					publishing.Set(false)
				}
				if err != nil {
					message := "发布失败：" + err.Error()
					if editing {
						message = "保存失败：" + err.Error()
					}
					if onEditor {
						errText.Set(message)
					} else {
						a.notice(message)
					}
					return
				}
				downgraded := draft.Article != nil && !feed.IsArticle
				if downgraded {
					a.notice("酷安将图文发布为了普通动态，草稿已保留")
				} else {
					removeDraft()
				}
				if r.edit != nil {
					r.edit.onSaved()
				}
				if onEditor {
					a.nav.Pop()
					if r.edit == nil {
						a.openFeed(feed)
					}
				} else if !downgraded {
					if editing {
						a.notice("已保存修改")
					} else {
						a.notice("已发布")
					}
				}
			})
		}()
	}
	canPublish := func() bool {
		if publishing.Get() {
			return false
		}
		if article != nil {
			return strings.TrimSpace(article.title.Get()) != "" &&
				(strings.TrimSpace(text.Get()) != "" || article.count.Get() > 0)
		}
		if review != nil {
			return review.complete()
		}
		hasPictures := len(pictures.items.Get()) > 0
		return hasPictures || video.Get().URL != "" || strings.TrimSpace(text.Get()) != ""
	}
	viewportHeight := core.NewSignal(cx, core.Points(0))
	resizeViewport := func(b core.Bounds) { viewportHeight.Set(b.Size.Height) }
	bodyFocused := core.NewSignal(cx, false)
	wrapBody := func(cx *core.Scope, body richeditor.View, revealOnMount bool) core.Node {
		body.OnFocus = func() {
			picker.reset()
			focus.discard()
			emojiOpen.Set(false)
			moreOpen.Set(false)
			bodyFocused.Set(true)
		}
		body.OnBlur = func() { bodyFocused.Set(false) }
		frame := new(core.Ref)
		laidOut := core.NewSignal(cx, false)
		cx.Effect(func() {
			focused := bodyFocused.Get()
			if !laidOut.Get() || (!focused && !revealOnMount) {
				return
			}
			viewportHeight.Get()
			// Follow the laid-out caret after wrapping or inserting a new line.
			// The native input can still be at the previous position here.
			caret := body.Ref.PageBounds(body.Editor.State().Selection.Head())
			if bounds, ok := frame.Bounds(); ok && caret.Size.Height > 0 {
				caret.Origin.X -= bounds.Origin.X
				caret.Origin.Y -= bounds.Origin.Y
				frame.RevealBox(caret, core.RevealOptions{Vertical: core.ScrollAlignNearest, Margin: core.Symmetric(12, 0)})
				revealOnMount = false
			}
		})
		return core.View{Ref: frame, Style: core.Style{FlexShrink: core.NoShrink},
			OnLayout: func(core.Bounds) { laidOut.Set(true) }, Children: []core.Node{body}}
	}
	emoji := iconAction(&symbols.Mood, "表情", func() {
		moreOpen.Set(false)
		picker.reset()
		open := !emojiOpen.GetUntracked()
		emojiOpen.Set(open)
		if open {
			focus.suspend(cx)
		} else {
			focus.restore()
		}
	})
	emoji.Disabled = publishing.Get
	choose := func(kind composerPickerKind) {
		moreOpen.Set(false)
		emojiOpen.Set(false)
		picker.open(kind)
	}
	mention, tags := composerPickerActions(choose, publishing.Get)
	mode := func(title string, value bool) core.View {
		chip := compactChip(title, func() bool { return bigCover.Get() == value }, func() { bigCover.Set(value) })
		chip.Role, chip.Checked, chip.Disabled = core.RoleRadio, chip.Selected, publishing.Get
		return chip
	}
	var center core.Node = row(core.Style{Gap: 4, AlignItems: core.AlignCenter}, "", mode("大封面", true), mode("九宫格", false))
	var captionSheet, coverCrop, articlePreview, formats, importSheet core.Node
	var articleActions func(fullscreen bool) core.Node
	var moreButton, morePanel, linkRow, linkSheet core.Node
	if r.kind == routeCompose && !editing {
		moreButton = iconAction(&symbols.Add, "更多", func() {
			picker.reset()
			emojiOpen.Set(false)
			open := !moreOpen.GetUntracked()
			moreOpen.Set(open)
			if open {
				focus.suspend(cx)
			} else {
				focus.restore()
			}
		})
		morePanel, linkRow, linkSheet = a.composeAttachments(cx, moreOpen, shareLink, video, declaration, picker.insert, func() bool { return len(pictures.items.Get()) > 0 }, publishing.Get, focus.restore)
	}
	preview := core.NewSignal(cx, false)
	var addImages core.Node = pictures.button(blur)
	full := func() bool { return article != nil && article.fullscreen.Get() }
	if article != nil {
		title := "发布图文"
		if editing {
			title = "编辑图文"
		}
		center = core.Text{ContentFunc: func() string {
			if full() {
				return "编辑正文"
			}
			return title
		}, MaxLines: 1, Class: "text-on-surface", Style: fill.Merge(textStyle(textTitle, 500))}
		button := iconAction(&symbols.Photo, "插入正文图片", func() { article.pickImages(blur) })
		button.Disabled = func() bool { return publishing.Get() || article.count.Get() >= articlePictureLimit }
		addImages = button
		toggleMarkdown := func() {
			on := !article.markdownTools.GetUntracked()
			if !on && article.markdown.GetUntracked() {
				if err := article.changeMode(false); err != nil {
					errText.Set(err.Error())
					return
				}
				updateText()
			}
			article.markdownTools.Set(on)
			a.local.ArticleMarkdownTools = on
			a.saveLocalState()
		}
		captionSheet = article.captionSheet(a)
		coverCrop = article.cropView(errText.Set)
		formats = core.Dynamic(func(cx *core.Scope) core.Node {
			if publishing.Get() || !article.markdownTools.Get() {
				return nil
			}
			article.markdown.Get()
			return article.formatBar(cx, a)
		})
		var editorOptions core.Node
		editorOptions, importSheet = article.editorOptions(cx, publishing.Get, toggleMarkdown, blur, errText.Set)
		showPreview := tap("预览", func() {
			blur()
			preview.Set(true)
		}, core.Style{MinWidth: core.Pt(48), Height: core.Pt(48), Padding: core.Symmetric(0, 8),
			CornerRadius: 24, FlexShrink: core.NoShrink, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter},
			"", label("预览", textSecondary, 500, "text-on-surface-variant"))
		articleActions = func(fullscreen bool) core.Node {
			var expand core.Node
			if !fullscreen {
				expand = iconAction(&symbols.Fullscreen, "全屏编辑", func() { article.fullscreen.Set(true) })
			}
			return row(core.Style{AlignItems: core.AlignCenter, FlexShrink: core.NoShrink}, "", showPreview,
				core.Show{When: func() bool { return !publishing.Get() }, Then: func(*core.Scope) core.Node {
					return core.Group{expand, editorOptions}
				}})
		}
		articlePreview = core.Dynamic(func(cx *core.Scope) core.Node {
			if preview.Get() {
				close := func() { preview.Set(false) }
				return core.Modal{Android: core.AndroidModalProps{StatusBarTranslucent: true},
					OnRequestClose: func(string) { close() }, Children: []core.Node{column(fill, "bg-background",
						a.underStatusBar(row(core.Style{Height: core.Pt(topBarHeight), AlignItems: core.AlignCenter}, "",
							iconAction(&symbols.Back, "关闭预览", close), label("预览", textTitle, 500, "text-on-surface"))),
						article.preview(cx)), a.shownModalToasts()}}
			}
			return nil
		})
	} else if review != nil {
		center = label("发表点评", textTitle, 500, "text-on-surface")

	}
	action, busy := "发布", "发布中…"
	if editing {
		action, busy = "保存", "保存中…"
	}
	publishButton := filledButton(action, canPublish, publish).(core.View)
	publishButton.TestID = "compose-publish"
	publishButton.Disabled = func() bool { return !canPublish() }
	closePage := iconAction(&symbols.Close, "关闭", func() { blur(); a.nav.Pop() })
	var top core.Node
	if article != nil {
		top = a.underStatusBar(row(core.Style{Height: core.Pt(topBarHeight), Padding: core.Symmetric(0, 8), AlignItems: core.AlignCenter}, "",
			core.Show{When: full, Then: func(*core.Scope) core.Node {
				return iconAction(&symbols.Back, "退出全屏", func() { article.fullscreen.Set(false) })
			}, Else: func(*core.Scope) core.Node { return closePage }}, center,
			core.Show{When: full, Then: func(*core.Scope) core.Node { return articleActions(true) }},
			article.historyActions(publishing.Get),
			core.Show{When: func() bool { return !full() }, Then: func(*core.Scope) core.Node { return publishButton }}))
	} else {
		top = a.underStatusBar(row(core.Style{Height: core.Pt(topBarHeight), Padding: core.Symmetric(0, 12),
			AlignItems: core.AlignCenter, JustifyContent: core.JustifySpaceBetween}, "",
			core.View{Style: core.Style{Width: core.Pt(80)}, Children: []core.Node{closePage}}, center,
			core.View{Style: core.Style{Width: core.Pt(80), AlignItems: core.AlignEnd}, Children: []core.Node{publishButton}}))
	}
	boardRow := listItem(&symbols.Add, "发布到",
		row(core.Style{Gap: 4, AlignItems: core.AlignCenter, MaxWidth: core.Pct(60)}, "",
			core.Text{ContentFunc: func() string {
				if target := board.Get(); target.Title != "" {
					return target.Title
				}
				return "选择板块"
			}, Class: "text-on-surface-variant", MaxLines: 1, Style: textStyle(textSecondary, 400)},
			icon(&symbols.ChevronRight, 24, "text-on-surface-variant")),
		func() { choose(composerPickerBoard) }).(core.View)
	boardRow.Disabled = publishing.Get
	visibleLabel := func() string {
		if private.Get() {
			return "仅自己可见"
		}
		return "公开"
	}
	closeVisibility := func() {
		visibility.Set(false)
		focus.restore()
	}
	visibilityRow := listItem(&symbols.Visibility, "权限设置",
		row(core.Style{Gap: 4, AlignItems: core.AlignCenter}, "",
			labelFunc(visibleLabel, textSecondary, 400, "text-on-surface-variant"),
			icon(&symbols.ChevronRight, 24, "text-on-surface-variant")),
		func() { beginPicker(); visibility.Set(true) }).(core.View)
	visibilityRow.Disabled = publishing.Get
	var destination, access, ratingFields, sectionSheet core.Node = boardRow, visibilityRow, nil, nil
	if review != nil {
		destination = nil
		access = nil
		ratingFields = review.view(r.board.Title, publishing.Get)
	} else if editing {
		destination = nil
		access = nil
	} else {
		sectionRow, sheet := a.publishSectionPicker(cx, board.Get, section, publishing.Get, beginPicker, focus.restore)
		boardRow.Style = boardRow.Style.Merge(core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), MinWidth: core.Pt(0)})
		destination = row(core.Style{AlignItems: core.AlignCenter, Padding: core.Edges{Right: 12}}, "", boardRow, sectionRow)
		sectionSheet = sheet
	}
	// UIKit also shows the rich editor's own scroll indicator while it reflows.
	hideFormIndicator := a.cx.Env().OS() == core.OSIOS
	editorBody := core.NewHolder(cx, func(cx *core.Scope) core.Node {
		if article == nil {
			field := emojiEditorView(editor, "正文", "分享新鲜事…", core.Symmetric(8, 16))
			if review != nil {
				field.Placeholder = "补充使用体验…"
			}
			growPostEditor(cx, &field, 144)
			return wrapBody(cx, field, false)
		}

		var focusNext bool
		modeButton := func(name string, markdown bool) core.View {
			chip := compactChip(name, func() bool { return article.markdown.Get() == markdown }, func() {
				if article.markdown.GetUntracked() == markdown {
					return
				}
				focusNext = bodyFocused.GetUntracked() && (cx.Env().KeyboardHeight() > 0 || cx.Env().Desktop())
				if err := article.changeMode(markdown); err != nil {
					focusNext = false
					errText.Set(err.Error())
					return
				}
				updateText()
			})
			chip.Role, chip.Checked, chip.Disabled = core.RoleRadio, chip.Selected, publishing.Get
			return chip
		}
		bodyField := core.NewHolder(cx, func(cx *core.Scope) core.Node {
			previousMode := article.markdown.GetUntracked()
			return core.Dynamic(func(cx *core.Scope) core.Node {
				markdown := article.markdown.Get()
				modeChanged := markdown != previousMode
				previousMode = markdown
				body := article.field(activeEditor())
				body.AutoFocus = focusNext
				focusNext = false
				size := body.StyleFunc
				body.StyleFunc = func() core.Style {
					s := size()
					if full() {
						s.MinHeight = core.Pt(viewportHeight.Get())
					}
					return s
				}
				return wrapBody(cx, body, modeChanged)
			})
		})
		return core.View{StyleFunc: func() core.Style {
			if full() {
				return fill
			}
			return core.Style{}
		}, Children: []core.Node{
			core.Show{When: func() bool { return !full() || article.markdownTools.Get() }, Then: func(*core.Scope) core.Node {
				return row(core.Style{Padding: core.Symmetric(0, 12), Gap: 4, AlignItems: core.AlignCenter, FlexShrink: core.NoShrink}, "",
					core.Show{When: article.markdownTools.Get, Then: func(*core.Scope) core.Node {
						return core.Group{modeButton("可视编辑", false), modeButton("Markdown", true)}
					}}, core.View{Style: fill},
					core.Show{When: func() bool { return !full() }, Then: func(*core.Scope) core.Node { return articleActions(false) }})
			}},
			core.Show{When: full, Then: func(*core.Scope) core.Node {
				return core.Scroll{TestID: "fullscreen-body", Style: fill, HideIndicator: hideFormIndicator, Behavior: core.ScrollBehavior{KeyboardShouldPersistTaps: core.KeyboardTapsAlways},
					OnLayout: resizeViewport, Children: []core.Node{bodyField.Place()}}
			}, Else: func(*core.Scope) core.Node { return bodyField.Place() }},
		}}
	})
	photoBody := core.NewHolder(cx, func(cx *core.Scope) core.Node {
		if article != nil {
			return article.header(blur, publishing.Get, errText.Set)
		}
		return column(core.Style{Padding: core.Symmetric(0, 13), Gap: 4}, "",
			dynamicShape(cx, func() bool { return r.kind == routeCompose && !bigCover.Get() }, func(_ *core.Scope, grid bool) core.Node {
				return pictures.view(func() { pictures.add(blur) }, grid)
			}),
			core.Show{When: func() bool { return len(pictures.items.Get()) > 1 }, Then: func(*core.Scope) core.Node {
				return label("长按图片拖动排序", textCaption, 400, "text-on-surface-variant")
			}})
	})
	keyboard := iconAction(&symbols.KeyboardHide, "收起键盘", blur)
	actions := []core.Node{emoji, addImages, mention, tags, moreButton, keyboard}
	toolbar := row(core.Style{Height: core.Pt(48), Padding: core.Symmetric(0, 8), AlignItems: core.AlignCenter,
		JustifyContent: core.JustifySpaceAround, FlexShrink: core.NoShrink}, "", actions...)
	form := core.Scroll{TestID: "compose-form", Style: fill, HideIndicator: hideFormIndicator, Behavior: core.ScrollBehavior{KeyboardShouldPersistTaps: core.KeyboardTapsAlways},
		OnLayout: resizeViewport, Children: []core.Node{column(core.Style{Gap: 8}, "",
			destination, access,
			ratingFields,
			core.Dynamic(func(*core.Scope) core.Node {
				if article != nil || bigCover.Get() {
					return core.Group{photoBody.Place(), editorBody.Place()}
				}
				return core.Group{editorBody.Place(), photoBody.Place()}
			}),
			linkRow,
		)}}
	var body core.Node = form
	if article != nil {
		body = core.Show{When: full, Then: func(*core.Scope) core.Node { return editorBody.Place() }, Else: func(*core.Scope) core.Node { return form }}
	}
	page := column(fill, "bg-background", top, body,
		core.Dynamic(func(cx *core.Scope) core.Node {
			if errText.Get() == "" {
				return core.Group{}
			}
			return errorBanner(errText.Get(), nil, func() { errText.Set("") })
		}),
		core.View{Class: "bg-background",
			Style: core.Style{FlexShrink: core.NoShrink, PaddingEnv: core.EnvEdges{Bottom: core.EnvKeyboard}},
			StyleFunc: func() core.Style {
				env := a.cx.Env()
				if env.KeyboardHeight() == 0 {
					return core.Style{Padding: core.Edges{Bottom: env.SafeArea().Bottom}}
				}
				return core.Style{}
			},
			Children: []core.Node{
				core.View{Class: "bg-surface-container-highest", Style: core.Style{Height: core.Pt(1), FlexShrink: core.NoShrink}},
				formats,
				core.Dynamic(func(*core.Scope) core.Node {
					if full() {
						return nil
					}
					selectedTopics, suggested := detectedTopics.Get(), recommendations.Get()
					if len(selectedTopics)+len(suggested) == 0 {
						return nil
					}
					chips := make([]core.Node, 0, len(selectedTopics)+len(suggested))
					appendChip := func(title string, selected func() bool) {
						chip := composerTopicChip("#"+title, selected, func() { picker.selectTopic(title) })
						chip.Disabled = publishing.Get
						chips = append(chips, chip)
					}
					for _, title := range selectedTopics {
						appendChip(title, func() bool { return true })
					}
					for _, topic := range suggested {
						if !slices.Contains(selectedTopics, topic.Title) {
							tag := "#" + topic.Title + "#"
							appendChip(topic.Title, func() bool { return strings.Contains(text.Get(), tag) })
						}
					}
					return sideScroll{KeepKeyboard: true, Style: core.Style{Height: core.Pt(44), FlexShrink: core.NoShrink},
						Children: []core.Node{row(core.Style{Padding: core.Edges{Top: 7, Left: 12, Right: 12}, Gap: 8}, "", chips...)}}
				}),
				core.Dynamic(func(*core.Scope) core.Node {
					if publishing.Get() {
						return row(core.Style{Height: core.Pt(48), AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, Gap: 8},
							"", spinner(), label(busy, textSecondary, 400, "text-on-surface-variant"))
					}
					return toolbar
				}),
				morePanel,
				core.Show{When: emojiOpen.Get, Then: func(*core.Scope) core.Node {
					return core.View{Style: core.Style{FlexShrink: core.NoShrink},
						StyleFunc: func() core.Style {
							env := cx.Env()
							return core.Style{Height: core.Pt(min(192, (env.Window().Height-env.KeyboardHeight())/3))}
						},
						Children: []core.Node{a.composerEmojiPicker(activeEditor())}}
				}},
			},
		},
		picker.view(),
		sectionSheet,
		captionSheet,
		coverCrop,
		articlePreview,
		importSheet,
		linkSheet,
		a.bottomSheet(visibility.Get, closeVisibility,
			listGroup(radioSetting("公开", func() bool { return !private.Get() }, func() { private.Set(false); closeVisibility() }),
				radioSetting("仅自己可见", private.Get, func() { private.Set(true); closeVisibility() }))),
	)
	if article == nil {
		return page
	}
	held := core.NewHolder(cx, func(*core.Scope) core.Node { return page })
	return core.Group{held.Place(), core.Show{When: full, Then: func(*core.Scope) core.Node {
		return core.Modal{Label: "全屏编辑", Presentation: core.ModalFullScreen, Android: core.AndroidModalProps{StatusBarTranslucent: true},
			OnRequestClose: func(string) { article.fullscreen.Set(false) }, Children: []core.Node{held.Place(), a.shownModalToasts()}}
	}}}
}

func composerTopicChip(name string, selected func() bool, insert func()) core.View {
	chip := tap(name, insert, core.Style{Height: core.Pt(30), Padding: core.Symmetric(0, 12), CornerRadius: 15,
		AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, FlexShrink: core.NoShrink}, "",
		core.Text{Content: name, MaxLines: 1, Style: textStyle(textSecondary, 400), ClassFunc: func() string {
			if selected() {
				return "text-on-secondary-container"
			}
			return "text-on-surface-variant"
		}})
	chip.Selected = selected
	chip.ClassFunc = func() string {
		if selected() {
			return "bg-secondary-container"
		}
		return "bg-surface-container"
	}
	chip.HitSlop = core.Edges{Top: 4, Bottom: 4}
	return chip
}
