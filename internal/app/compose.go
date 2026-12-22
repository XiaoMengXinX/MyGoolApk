package app

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo/base/richeditor"
	"github.com/nsgo-dev/nsgo/core"

	"app/internal/backend"
)

const (
	routeCompose           = "compose"
	routeComposeArticle    = "compose-article"
	routeComposeReview     = "compose-review"
	routeComposeAnswer     = "compose-answer"
	routeArticlePreview    = "article-preview"
	routeArticleFullscreen = "article-fullscreen"
)

type articleFullscreen struct {
	render func(*core.Scope) core.Node
}

func (a *App) openCompose() { a.openTopicWriter("") }

// openAnswerWriter writes an answer to question.
func (a *App) openAnswerWriter(question backend.QuestionRef) {
	if a.requireLogin() {
		a.nav.Push(route{kind: routeComposeAnswer, question: &question})
	}
}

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
	question := r.question
	if r.draft != nil && r.draft.Question != nil {
		question = r.draft.Question
	}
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
		editor = newPostTextEditor(composerEmojiPaste)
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
			content := richeditor.SliceFromText(state.Schema, edit.Message, nil)
			editor.Dispatch(state.Tr().ReplaceSelection(richeditor.NewSlice(
				recognizeComposerEmoji(content.Content, state.Schema.Nodes["emoji"]), content.OpenStart, content.OpenEnd)))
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
		saved := composeDraft{EditID: editID, EditVersion: editVersion, Document: editor.JSON(), Question: question, Board: board.GetUntracked(), Section: section.GetUntracked(),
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
	emojiPanel := newComposerEmojiPanel(cx)
	if cx.Env().OS() == core.OSAndroid {
		onBackWhen(cx, func() bool { return emojiPanel.open.Get() || moreOpen.Get() }, func() {
			focus.discard()
			emojiPanel.setOpen(false)
			moreOpen.Set(false)
		})
	}
	closeTools := func() {
		picker.reset()
		emojiPanel.setOpen(false)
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
			Link: shareLink.GetUntracked(), Video: video.GetUntracked(), OriginalType: declaration.GetUntracked(), Answer: question,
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
	os := cx.Env().OS()
	nativeNav := a.nav.native()
	var formScroll, fullscreenScroll core.Ref
	var editorEditMenu *core.Ref
	closeEditorEditMenu := func(core.ScrollEvent) {
		if editorEditMenu != nil {
			editorEditMenu.CloseEditMenu()
		}
	}
	glassTools := isGlassUI(cx)
	floatingFormats := article != nil && glassTools
	formatsVisible := func() bool { return article != nil && !publishing.Get() && article.markdownTools.Get() }
	var formatClearance core.Node
	if floatingFormats {
		formatClearance = core.Show{When: formatsVisible, Then: func(*core.Scope) core.Node {
			return core.View{Style: core.Style{Height: core.Pt(composeChipStripHeight), FlexShrink: core.NoShrink}}
		}}
	}
	bodyFocused := core.NewSignal(cx, false)
	wrapBody := func(cx *core.Scope, body richeditor.View, revealOnMount bool, scroll func() *core.Ref, viewport *core.Signal[core.Points]) core.Node {
		body.OnFocus = func() {
			picker.reset()
			focus.discard()
			emojiPanel.setOpen(false)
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
			viewport.Get()
			// Follow the laid-out caret after wrapping or inserting a new line.
			// The native input can still be at the previous position here.
			selection := body.Editor.State().Selection
			caret := body.Ref.PageBounds(selection.Head())
			if !selection.Empty() && !revealOnMount {
				return
			}
			if bounds, ok := frame.Bounds(); ok && caret.Size.Height > 0 {
				caret.Origin.X -= bounds.Origin.X
				caret.Origin.Y -= bounds.Origin.Y
				margin := core.Symmetric(12, 0)
				if floatingFormats && formatsVisible() {
					margin.Bottom += composeChipStripHeight
				}
				frame.RevealBox(caret, core.RevealOptions{Vertical: core.ScrollAlignNearest, Margin: margin})
				revealOnMount = false
			}
		})
		field := composedEditor(body, bodyFocused.GetUntracked, scroll, &editorEditMenu)
		wrapped := core.View{Ref: frame, Style: core.Style{FlexShrink: core.NoShrink},
			OnLayout: func(core.Bounds) { laidOut.Set(true) }, Children: []core.Node{field}}
		return wrapped
	}
	emoji := composeToolIcon(&symbols.Mood, "表情", func() {
		moreOpen.Set(false)
		picker.reset()
		open := !emojiPanel.open.GetUntracked()
		if open {
			focus.suspend(cx)
		} else {
			focus.restore()
		}
		emojiPanel.setOpen(open)
	})
	emoji.Disabled = publishing.Get
	choose := func(kind composerPickerKind) {
		moreOpen.Set(false)
		emojiPanel.setOpen(false)
		picker.open(kind)
	}
	mention := composeToolIcon(&symbols.Mention, "@用户", func() { choose(composerPickerUser) })
	tags := composeToolIcon(&symbols.Tag, "选择话题", func() { choose(composerPickerTopic) })
	mention.Disabled, tags.Disabled = publishing.Get, publishing.Get
	mode := func(title string, value bool) core.View {
		return radioChip(title, func() bool { return bigCover.Get() == value }, publishing.Get, func() { bigCover.Set(value) })
	}
	var center core.Node = row(core.Style{Gap: 4, AlignItems: core.AlignCenter}, "", mode("大封面", true), mode("九宫格", false))
	var captionSheet, coverCrop, articlePreview, formats, importSheet core.Node
	var articleActions func(fullscreen bool) core.Node
	var articleTitle func() string
	var nativeFullscreen *articleFullscreen
	var moreButton, morePanel, linkRow, linkSheet core.Node
	if r.kind == routeCompose && !editing {
		moreButton = composeToolIcon(&symbols.Add, "更多", func() {
			picker.reset()
			emojiPanel.setOpen(false)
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
	articleLane := core.Style{}
	if article != nil && cx.Env().Desktop() {
		articleLane = core.Style{Width: core.Pct(100), MaxWidth: core.Pt(pageMaxWidth), AlignSelf: core.AlignCenter}
	}
	var toolLane core.Style
	const dockGutter = 12
	if glassTools {
		toolLane = core.Style{Width: core.Pct(100), MaxWidth: core.Pt(560), AlignSelf: core.AlignCenter}
	}
	full := func() bool { return article != nil && article.fullscreen.Get() }
	exitFullscreen := func() {
		preview.Set(false)
		article.fullscreen.Set(false)
	}
	splitPreview := func() bool { return full() && preview.Get() && a.size.Get() == expanded }
	detailWidth := func() core.Points {
		box, _ := a.nav.detailPane.ContentBox()
		return box.Size.Width
	}
	editorWidth := func() core.Points { return cx.Env().Window().Width - detailWidth() }
	if article != nil {
		title := "发布图文"
		if editing {
			title = "编辑图文"
		}
		articleTitle = func() string {
			if full() {
				return "编辑正文"
			}
			return title
		}
		button := composeToolIcon(&symbols.Photo, "插入正文图片", func() { article.pickImages(blur) })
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
			if !formatsVisible() {
				return nil
			}
			article.markdown.Get()
			return column(toolLane, "", article.formatBar(cx, a))
		})
		var editorOptions core.Node
		editorOptions, importSheet = article.editorOptions(cx, publishing.Get, toggleMarkdown, blur, errText.Set)
		var previewButton core.Ref
		showPreview := tap("预览", func() {
			blur()
			if nativeNav || a.size.GetUntracked() == expanded && !full() {
				a.nav.Push(route{kind: routeArticlePreview, article: article})
				return
			}
			if full() && desktopPane.Use(cx) != nil {
				previewButton.Focus()
			}
			preview.Set(true)
		}, core.Style{MinWidth: core.Pt(48), Height: core.Pt(48), Padding: core.Symmetric(0, 8),
			CornerRadius: 24, FlexShrink: core.NoShrink, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter},
			"", label("预览", textSecondary, 500, "text-on-surface-variant"))
		if !nativeNav {
			showPreview.Ref = &previewButton
		}
		articleActions = func(fullscreen bool) core.Node {
			var expand core.Node
			if !fullscreen {
				expand = iconAction(&symbols.Fullscreen, "全屏编辑", func() {
					if nativeNav {
						blur()
						a.nav.Push(route{kind: routeArticleFullscreen, fullEditor: nativeFullscreen})
					} else if desktopPane.Use(cx) != nil {
						// Commit the focus request before presenting the window-wide editor.
						focusPopupPane(cx)
						cx.RequestAnimationFrame(func(time.Time) { article.fullscreen.Set(true) })
					} else {
						article.fullscreen.Set(true)
					}
				})
			}
			var gap core.Points
			if isGlassUI(cx) {
				gap = 8
			}
			return row(core.Style{AlignItems: core.AlignCenter, Gap: gap, FlexShrink: core.NoShrink}, "", showPreview,
				core.Show{When: func() bool { return !publishing.Get() }, Then: func(*core.Scope) core.Node {
					return core.Group{expand, editorOptions}
				}})
		}
		articlePreview = core.Dynamic(func(cx *core.Scope) core.Node {
			if preview.Get() {
				close := func() { preview.Set(false) }
				content := a.screenBack(close, titled("预览"), nil, article.preview(cx))
				if splitPreview() {
					return core.Overlay{Label: "图文预览", Role: core.RoleDialog, OnCancel: close,
						Style: fillAbs.Merge(core.Style{Height: core.Pct(100), Overflow: core.Hidden}),
						StyleFunc: func() core.Style {
							return core.Style{Left: core.Pt(editorWidth()), Width: core.Pt(detailWidth())}
						},
						Children: []core.Node{pageInputSurface(), slidingComposerContent(cx, content)},
					}
				}
				return a.slidingComposerPage(cx, "图文预览", close, content)
			}
			return nil
		})
	} else if review != nil {
		center = label("发表点评", textTitle, 500, "text-on-surface")
	} else if question != nil {
		center = label("写回答", textTitle, 500, "text-on-surface")
	}
	action, busy := "发布", "发布中…"
	if editing {
		action, busy = "保存", "保存中…"
	}
	publishButton := filledButton(action, canPublish, publish)
	publishButton.TestID = "compose-publish"
	closePage := iconAction(&symbols.Close, "关闭", func() { blur(); a.nav.Pop() })
	var top core.Node
	var articleActionGap core.Points
	if isGlassUI(cx) {
		articleActionGap = 8
	}
	if article != nil {
		leading := core.Show{When: full, Then: func(*core.Scope) core.Node {
			return iconAction(&symbols.Back, "退出全屏", exitFullscreen)
		}, Else: func(*core.Scope) core.Node { return closePage }}
		trailing := row(core.Style{AlignItems: core.AlignCenter, Gap: articleActionGap, FlexShrink: core.NoShrink}, "",
			core.Show{When: full, Then: func(*core.Scope) core.Node { return articleActions(true) }},
			article.historyActions(publishing.Get),
			core.Show{When: func() bool { return !full() }, Then: func(*core.Scope) core.Node { return publishButton }})
		top = a.pageTitleBar(leading, articleTitle, trailing)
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
	visibilityRow := listItem(&symbols.Visibility, "谁可以看",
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
	} else if question != nil {
		destination = core.View{Class: "bg-surface-container", Style: core.Style{Padding: core.Symmetric(12, 16), CornerRadius: 12, Margin: core.Symmetric(0, 12)},
			Children: []core.Node{core.Text{Content: question.Title, MaxLines: 2, Class: "text-on-surface-variant", Style: textStyle(textBody, 400)}}}
	} else {
		sectionRow, sheet := a.publishSectionPicker(cx, board.Get, section, publishing.Get, beginPicker, focus.restore)
		boardRow.Style = boardRow.Style.Merge(core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), MinWidth: core.Pt(0)})
		destination = row(core.Style{AlignItems: core.AlignCenter, Padding: core.Edges{Right: 12}}, "", boardRow, sectionRow)
		sectionSheet = sheet
	}
	hideFormIndicator := os == core.OSIOS
	buildEditorBody := func(cx *core.Scope, full func() bool, scroll *core.Ref, viewport *core.Signal[core.Points]) core.Node {
		if article == nil {
			field := emojiEditorView(editor, "正文", "分享新鲜事…", core.Symmetric(8, 16))
			if review != nil {
				field.Placeholder = "补充使用体验…"
			} else if question != nil {
				field.Placeholder = "说说你的回答"
			}
			growPostEditor(cx, &field, 144)
			return wrapBody(cx, field, false, func() *core.Ref { return &formScroll }, viewport)
		}

		var focusNext bool
		modeButton := func(name string, markdown bool) core.View {
			return radioChip(name, func() bool { return article.markdown.Get() == markdown }, publishing.Get, func() {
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
		}
		bodyField := core.NewHolder(cx, func(cx *core.Scope) core.Node {
			previousMode := article.markdown.GetUntracked()
			build := func(cx *core.Scope) core.Node {
				markdown := article.markdown.GetUntracked()
				modeChanged := markdown != previousMode
				previousMode = markdown
				body := article.field(activeEditor())
				body.AutoFocus = focusNext
				focusNext = false
				size := body.StyleFunc
				body.StyleFunc = func() core.Style {
					s := size()
					if full() {
						s.MinHeight = core.Pt(viewport.Get())
					}
					return s
				}
				return wrapBody(cx, body, modeChanged, func() *core.Ref {
					if full() {
						return scroll
					}
					return &formScroll
				}, viewport)
			}
			// Each mode's editor needs an input of its own: one kept from the
			// other mode reports no focus to the new editor.
			return core.Show{When: article.markdown.Get, Then: build, Else: build}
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
				return core.Scroll{Ref: scroll, TestID: "fullscreen-body", Style: fill.Merge(articleLane), HideIndicator: hideFormIndicator, Behavior: core.ScrollBehavior{KeyboardShouldPersistTaps: core.KeyboardTapsAlways},
					OnScrollDragStart: closeEditorEditMenu,
					OnLayout:          func(b core.Bounds) { viewport.Set(b.Size.Height) }, Children: []core.Node{bodyField.Place(), formatClearance}}
			}, Else: func(*core.Scope) core.Node { return bodyField.Place() }},
		}}
	}
	editorBody := core.NewHolder(cx, func(cx *core.Scope) core.Node { return buildEditorBody(cx, full, &fullscreenScroll, viewportHeight) })
	photoBody := core.NewHolder(cx, func(cx *core.Scope) core.Node {
		if article != nil {
			return article.header(blur, publishing.Get, errText.Set)
		}
		return column(core.Style{Padding: core.Symmetric(0, 13), Gap: 4}, "",
			dynamicShape(cx, func() bool { return (r.kind == routeCompose || question != nil) && !bigCover.Get() }, func(_ *core.Scope, grid bool) core.Node {
				return pictures.view(func() { pictures.add(blur) }, grid)
			}),
			core.Show{When: func() bool { return len(pictures.items.Get()) > 1 }, Then: func(*core.Scope) core.Node {
				return label("长按图片拖动排序", textCaption, 400, "text-on-surface-variant")
			}})
	})
	keyboard := composeToolIcon(&symbols.KeyboardHide, "收起键盘", blur)
	toolbar := row(core.Style{Padding: core.Symmetric(0, 4), AlignItems: core.AlignCenter}, "",
		emoji, addImages, mention, tags, moreButton, keyboard)
	topicInset := core.Points(7)
	if glassTools {
		topicInset = 5
	}
	topicStrip := core.Dynamic(func(*core.Scope) core.Node {
		if full() || nativeNav && !visible() {
			return nil
		}
		selectedTopics, suggested := detectedTopics.Get(), recommendations.Get()
		if len(selectedTopics)+len(suggested) == 0 {
			return nil
		}
		chips := make([]core.Node, 0, len(selectedTopics)+len(suggested))
		appendChip := func(title string, selected func() bool) {
			chip := composerTopicChip(cx, "#"+title, selected, func() { picker.selectTopic(title) })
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
		return composeChipStrip(core.Style{Padding: core.Edges{Top: topicInset, Left: 12, Right: 12}, Gap: 8}, chips...)
	})
	var tools core.Node = column(core.Style{}, "", topicStrip, toolbar)
	var toolDivider core.Node = core.View{Class: "bg-surface-container-highest", Style: core.Style{Height: core.Pt(1), FlexShrink: core.NoShrink}}
	if glassTools {
		toolDivider = nil
		dock := core.View{TestID: "compose-tools",
			Style: toolLane.Merge(core.Style{
				FlexShrink: core.NoShrink, CornerRadius: 28, BorderCurve: cornerCurve,
				Overflow: core.Hidden, Padding: core.Symmetric(4, 0)}),
			StyleFunc: func() core.Style { return glassSurfaceStyle(cx, 28, false) },
			Children:  []core.Node{topicStrip, toolbar}}
		tools = column(core.Style{Padding: core.Edges{Top: 4, Right: dockGutter, Bottom: 8, Left: dockGutter}}, "", dock)
	}
	bottomTools := core.Dynamic(func(*core.Scope) core.Node {
		if publishing.Get() {
			return row(core.Style{Height: core.Pt(48), AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, Gap: 8},
				"", spinner(), label(busy, textSecondary, 400, "text-on-surface-variant"))
		}
		return tools
	})
	form := core.Scroll{Ref: &formScroll, TestID: "compose-form", Style: fill, HideIndicator: hideFormIndicator, Behavior: core.ScrollBehavior{KeyboardShouldPersistTaps: core.KeyboardTapsAlways},
		OnScrollDragStart: closeEditorEditMenu,
		OnLayout:          resizeViewport, Children: []core.Node{column(articleLane.Merge(core.Style{Gap: 8}), "",
			destination, access,
			ratingFields,
			core.Dynamic(func(*core.Scope) core.Node {
				if article != nil || bigCover.Get() {
					return core.Group{photoBody.Place(), editorBody.Place()}
				}
				return core.Group{editorBody.Place(), photoBody.Place()}
			}),
			linkRow, formatClearance,
		)}}
	var body core.Node = form
	if article != nil {
		body = core.Show{When: full, Then: func(*core.Scope) core.Node { return editorBody.Place() }, Else: func(*core.Scope) core.Node { return form }}
	}
	withFloatingFormats := func(body, formats core.Node) core.Node {
		return core.View{Style: fill, Children: []core.Node{body,
			core.View{PointerEvents: core.PointerEventsBoxNone,
				Style:    core.Style{Position: core.Absolute, Left: core.Pt(dockGutter), Right: core.Pt(dockGutter), Bottom: core.Pt(0)},
				Children: []core.Node{formats}},
		}}
	}
	editorFormats := formats
	if floatingFormats {
		body = withFloatingFormats(body, formats)
		formats = nil
	}
	errorNotice := core.Dynamic(func(cx *core.Scope) core.Node {
		if errText.Get() == "" {
			return core.Group{}
		}
		return errorBanner(errText.Get(), nil, func() { errText.Set("") })
	})
	chrome := core.Group{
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
				toolDivider,
				formats,
				bottomTools,
				morePanel,
				emojiPanel.view(articleLane, func() core.Points { return 0 }, func() core.Node {
					return a.composerEmojiPicker(func(emoji backend.RichSpan) {
						editor := activeEditor()
						a.insertComposerEmoji(editor, emoji, article != nil && editor == article.source)
					})
				}),
			},
		},
		picker.view(),
		sectionSheet,
		captionSheet,
		coverCrop,
		articlePreview,
		importSheet,
		linkSheet,
		a.postVisibilitySheet(visibility.Get, closeVisibility, private.Get, func(value bool) {
			private.Set(value)
			closeVisibility()
		}),
	}
	if article != nil && nativeNav {
		sharedChrome := core.NewHolder(cx, func(*core.Scope) core.Node { return chrome })
		nativeFullscreen = &articleFullscreen{render: func(cx *core.Scope) core.Node {
			var scroll core.Ref
			viewport := core.NewSignal(cx, core.Points(0))
			edit := buildEditorBody(cx, func() bool { return true }, &scroll, viewport)
			close := a.nav.popCurrent()
			header := a.pageTitleBar(iconAction(&symbols.Back, "退出全屏", close), titled("编辑正文"),
				row(core.Style{AlignItems: core.AlignCenter, Gap: articleActionGap, FlexShrink: core.NoShrink}, "", articleActions(true), article.historyActions(publishing.Get)))
			if floatingFormats {
				edit = withFloatingFormats(edit, editorFormats)
			}
			return column(fill, "bg-background", header, edit, errorNotice, sharedChrome.Place())
		}}
		return column(fill, "bg-background", top, body, errorNotice, sharedChrome.Place())
	}
	page := column(fill, "bg-background", top, body, errorNotice, chrome).(core.View)
	if article == nil {
		return page
	}
	page.StyleFunc = func() core.Style {
		if splitPreview() {
			return core.Style{Width: core.Pt(editorWidth())}
		}
		return core.Style{}
	}
	held := core.NewHolder(cx, func(*core.Scope) core.Node { return page })
	return core.Group{held.Place(), core.Show{When: full, Then: func(cx *core.Scope) core.Node {
		return a.slidingComposerPage(cx, "全屏编辑", exitFullscreen, held.Place())
	}}}
}

func (a *App) slidingComposerPage(cx *core.Scope, title string, close func(), content core.Node) core.Node {
	return core.Modal{Label: title, Presentation: core.ModalFullScreen, Animation: core.ModalNone,
		Android: core.AndroidModalProps{StatusBarTranslucent: true}, OnRequestClose: func(string) { close() },
		Children: []core.Node{slidingComposerContent(cx, content), a.shownModalToasts()}}
}

func slidingComposerContent(cx *core.Scope, content core.Node) core.View {
	entered := core.NewSignal(cx, cx.Env().ReduceMotion())
	if !entered.GetUntracked() {
		cx.RequestAnimationFrame(func(time.Time) { entered.Set(true) })
	}
	return core.View{Style: fill, Class: "bg-background", StyleFunc: func() core.Style {
		style := core.Style{Transition: pageTransition}
		if !entered.Get() {
			style.Transform.TranslateXPercent = 100
		}
		return style
	}, Children: []core.Node{content}}
}

func composeTool(name string, action func(), face core.Node) core.View {
	return tap(name, action, core.Style{Height: core.Pt(48), FlexBasis: core.Pt(0), FlexGrow: 1, CornerRadius: 24,
		AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter}, "", face)
}

func composeToolIcon(glyph *symbol, name string, action func()) core.View {
	return composeTool(name, action, icon(glyph, 24, "text-on-surface-variant"))
}

const composeChipStripHeight core.Points = 44

func composeChipStrip(style core.Style, chips ...core.Node) core.Node {
	return sideScroll{KeepKeyboard: true, Style: core.Style{
		Height: core.Pt(composeChipStripHeight), FlexShrink: core.NoShrink, JustifyContent: core.JustifySpaceAround,
	}, Children: []core.Node{row(style, "", chips...)}}
}

func composerTopicChip(cx *core.Scope, name string, selected func() bool, insert func()) core.View {
	glass := isGlassUI(cx)
	height, background := core.Points(30), "bg-surface-container"
	if glass {
		height, background = 34, "bg-surface"
	}
	chip := tap(name, insert, core.Style{Height: core.Pt(height), Padding: core.Symmetric(0, 12), CornerRadius: height / 2,
		AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, FlexShrink: core.NoShrink}, "",
		core.Text{Content: name, MaxLines: 1, Style: textStyle(textSecondary, 400), ClassFunc: func() string {
			if selected() {
				return "text-on-primary-container"
			}
			return "text-on-surface-variant"
		}})
	chip.Selected = selected
	chip.ClassFunc = func() string {
		if selected() {
			return "bg-primary-container"
		}
		return background
	}
	if glass {
		chip.StyleFunc = func() core.Style {
			palette := cx.Palette()
			outline, _ := palette.Color("outline")
			return core.Style{BorderWidth: 0.5, BorderColor: outline.Faded(0.45)}
		}
	}
	chip.HitSlop = core.Edges{Top: 4, Bottom: 4}
	return chip
}
