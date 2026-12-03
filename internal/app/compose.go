package app

import (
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
	visibility := core.NewSignal(cx, false)
	publishing := core.NewSignal(cx, false)
	errText := core.NewSignal(cx, "")
	editRevision := core.NewSignal(cx, 0)
	editor := newChatEditor()
	var article *articleComposer
	var review *productReviewEditor
	switch r.kind {
	case routeComposeArticle:
		article = newArticleComposer(a, cx)
		editor = article.editor
	case routeComposeReview:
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
	pictures := newComposerPictures(a, cx, publishing.Get)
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
		bigCover.Set(saved.BigCover)
		if article != nil {
			article.trackImages()
		}
	}
	activeEditor := func() *richeditor.Session { return editor }
	if article != nil {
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
		saved := composeDraft{EditID: editID, EditVersion: editVersion, Document: editor.JSON(), Board: board.GetUntracked(),
			Private: private.GetUntracked(), BigCover: bigCover.GetUntracked(), Summary: draftSummary("", body)}
		for _, file := range pictures.items.GetUntracked() {
			saved.Pictures = append(saved.Pictures, captureDraftFile(file))
		}
		hasContent := body != "" && body != strings.TrimSpace(initial) || len(saved.Pictures) > 0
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
	picker := newComposerPicker(cx, a, activeEditor)
	picker.selectBoard = func(target backend.LinkTarget) { board.Set(target) }
	emojiOpen := core.NewSignal(cx, false)
	blur := func() {
		emojiOpen.Set(false)
		activeEditor().Blur()
	}
	ctx := cx.Context()
	publishCtx := a.cx.Context()
	visible := pageVisible.Use(cx)
	recommendations := core.NewSignalFunc[[]backend.PageEntry](cx, nil, nil)
	go func() {
		topics, err := a.composerTopics(ctx)
		if err == nil {
			cx.Post(func() { recommendations.Set(topics) })
		}
	}()
	publish := func() {
		errText.Set("")
		draft := backend.FeedDraft{
			EditID: editID, EditVersion: editVersion, Message: strings.TrimSpace(text.GetUntracked()), Private: private.GetUntracked(),
			BigCover: bigCover.GetUntracked(), Board: board.GetUntracked(), Images: pictures.draft(),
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
			return strings.TrimSpace(article.title.Get()) != "" && (article.cover.Get() != nil || editing) &&
				(strings.TrimSpace(text.Get()) != "" || article.count.Get() > 0)
		}
		if review != nil {
			return review.complete()
		}
		hasPictures := len(pictures.items.Get()) > 0
		return hasPictures || (!bigCover.Get() && strings.TrimSpace(text.Get()) != "")
	}
	field := emojiEditorView(editor, "正文", "分享新鲜事…", core.Symmetric(8, 16))
	field.Style = core.Style{Height: core.Pt(144), FlexShrink: core.NoShrink}
	field.OnFocus = func() { emojiOpen.Set(false) }
	emoji := iconAction(&symbols.Mood, "表情", func() {
		activeEditor().Blur()
		emojiOpen.Set(!emojiOpen.GetUntracked())
	})
	emoji.Disabled = publishing.Get
	choose := func(kind composerPickerKind) {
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
	var more, captionSheet, articlePreview, formats core.Node
	preview := core.NewSignal[*[]articlePart](cx, nil)
	var addImages core.Node = pictures.button(blur)
	if article != nil {
		title := "发布图文"
		if editing {
			title = "编辑图文"
		}
		center = label(title, textTitle, 500, "text-on-surface")
		button := iconAction(&symbols.Photo, "插入正文图片", func() { article.pickImages(blur) })
		button.Disabled = func() bool { return publishing.Get() || article.count.Get() >= composerPictureLimit }
		addImages = button
		captionSheet = article.captionSheet(a)
		formats = core.Show{When: func() bool { return !article.markdown.Get() && !publishing.Get() }, Then: func(cx *core.Scope) core.Node {
			return article.formatBar(cx, a)
		}}
		articlePreview = core.Dynamic(func(cx *core.Scope) core.Node {
			if parts := preview.Get(); parts != nil {
				close := func() { preview.Set(nil) }
				return core.Modal{Android: core.AndroidModalProps{StatusBarTranslucent: true},
					OnRequestClose: func(string) { close() }, Children: []core.Node{column(fill, "bg-background",
						a.underStatusBar(row(core.Style{Height: core.Pt(topBarHeight), AlignItems: core.AlignCenter}, "",
							iconAction(&symbols.Back, "关闭预览", close), label("预览", textTitle, 500, "text-on-surface"))),
						article.preview(a, cx, *parts))}}
			}
			return nil
		})
	} else if review != nil {
		center = label("发表点评", textTitle, 500, "text-on-surface")
		field.Placeholder = "补充使用体验…"
	} else if !editing {
		button := iconAction(&symbols.Article, "写图文", func() {
			blur()
			a.nav.Push(route{kind: routeComposeArticle, id: r.id, board: board.GetUntracked()})
		})
		button.Disabled = publishing.Get
		more = button
	}
	action, busy := "发布", "发布中…"
	if editing {
		action, busy = "保存", "保存中…"
	}
	publishButton := filledButton(action, canPublish, publish).(core.View)
	publishButton.TestID = "compose-publish"
	publishButton.Disabled = func() bool { return !canPublish() }
	top := a.underStatusBar(row(core.Style{Height: core.Pt(topBarHeight), Padding: core.Symmetric(0, 12),
		AlignItems: core.AlignCenter, JustifyContent: core.JustifySpaceBetween}, "",
		core.View{Style: core.Style{Width: core.Pt(80)}, Children: []core.Node{
			iconAction(&symbols.Close, "关闭", func() { a.nav.Pop() }),
		}},
		center,
		core.View{Style: core.Style{Width: core.Pt(80), AlignItems: core.AlignEnd}, Children: []core.Node{
			publishButton,
		}}))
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
	visibilityRow := listItem(&symbols.Visibility, "谁可以看",
		row(core.Style{Gap: 4, AlignItems: core.AlignCenter}, "",
			labelFunc(visibleLabel, textSecondary, 400, "text-on-surface-variant"),
			icon(&symbols.ChevronRight, 24, "text-on-surface-variant")),
		func() { blur(); visibility.Set(true) }).(core.View)
	visibilityRow.Disabled = publishing.Get
	var destination, access, ratingFields core.Node = boardRow, visibilityRow, nil
	if review != nil {
		destination = nil
		access = nil
		ratingFields = review.view(r.board.Title, publishing.Get)
	} else if editing {
		destination = nil
		access = nil
	}
	chooseVisibility := func(on bool) func() {
		return func() { private.Set(on); visibility.Set(false) }
	}
	editorBody := core.NewHolder(cx, func(*core.Scope) core.Node {
		if article == nil {
			return field
		}

		modeButton := func(name string, markdown bool) core.View {
			chip := compactChip(name, func() bool { return article.markdown.Get() == markdown }, func() {
				if article.markdown.GetUntracked() == markdown {
					return
				}
				blur()
				if err := article.changeMode(markdown); err != nil {
					errText.Set(err.Error())
					return
				}
				updateText()
			})
			chip.Role, chip.Checked, chip.Disabled = core.RoleRadio, chip.Selected, publishing.Get
			return chip
		}
		showPreview := compactChip("预览", func() bool { return false }, func() {
			blur()
			parts, err := article.parts()
			if err != nil {
				errText.Set(err.Error())
				return
			}
			preview.Set(&parts)
		})
		return column(core.Style{}, "",
			row(core.Style{Padding: core.Symmetric(0, 16), Gap: 4, AlignItems: core.AlignCenter}, "",
				modeButton("富文本", false), modeButton("Markdown", true), core.View{Style: fill}, showPreview),
			core.Dynamic(func(*core.Scope) core.Node {
				article.markdown.Get()
				return article.field(activeEditor(), field.OnFocus)
			}))
	})
	photoBody := core.NewHolder(cx, func(cx *core.Scope) core.Node {
		if article != nil {
			return article.header(blur, publishing.Get)
		}
		return column(core.Style{Padding: core.Symmetric(0, 13), Gap: 4}, "",
			dynamicShape(cx, func() bool { return r.kind == routeCompose && !bigCover.Get() }, func(_ *core.Scope, grid bool) core.Node {
				return pictures.view(func() { pictures.add(blur) }, grid)
			}),
			core.Show{When: func() bool { return len(pictures.items.Get()) > 1 }, Then: func(*core.Scope) core.Node {
				return label("长按图片拖动排序", textCaption, 400, "text-on-surface-variant")
			}})
	})
	actions := []core.Node{emoji, addImages, mention, tags}
	if more != nil {
		actions = append(actions, more)
	}
	toolbar := row(core.Style{Height: core.Pt(48), Padding: core.Symmetric(0, 8), AlignItems: core.AlignCenter,
		JustifyContent: core.JustifySpaceAround, FlexShrink: core.NoShrink}, "", actions...)
	return column(fill, "bg-background", top,
		core.Scroll{Style: fill, Children: []core.Node{column(core.Style{Gap: 8}, "",
			destination,
			ratingFields,
			core.Dynamic(func(*core.Scope) core.Node {
				if article != nil || bigCover.Get() {
					return core.Group{photoBody.Place(), editorBody.Place()}
				}
				return core.Group{editorBody.Place(), photoBody.Place()}
			}),
			access,
		)}},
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
				core.Dynamic(func(*core.Scope) core.Node {
					topics := recommendations.Get()
					if len(topics) == 0 {
						return nil
					}
					chips := make([]core.Node, 0, len(topics))
					for _, topic := range topics {
						tag := "#" + topic.Title + "#"
						selected := func() bool { return strings.Contains(text.Get(), tag) }
						chip := composerTopicChip("#"+topic.Title, selected, func() { picker.insert(tag + " ") })
						chip.Disabled = func() bool { return publishing.Get() || selected() }
						chips = append(chips, chip)
					}
					return sideScroll{Style: core.Style{FlexShrink: core.NoShrink},
						Children: []core.Node{row(core.Style{Padding: core.Edges{Top: 8, Left: 12, Right: 12}, Gap: 8}, "", chips...)}}
				}),
				formats,
				core.Dynamic(func(*core.Scope) core.Node {
					if publishing.Get() {
						return row(core.Style{Height: core.Pt(48), AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, Gap: 8},
							"", spinner(), label(busy, textSecondary, 400, "text-on-surface-variant"))
					}
					return toolbar
				}),
				core.Show{When: emojiOpen.Get, Then: func(*core.Scope) core.Node {
					return core.View{Style: core.Style{Height: core.Pt(192), FlexShrink: core.NoShrink},
						Children: []core.Node{a.composerEmojiPicker(activeEditor())}}
				}},
			},
		},
		picker.view(),
		captionSheet,
		articlePreview,
		a.bottomSheet(visibility.Get, func() { visibility.Set(false) },
			listGroup(radioSetting("公开", func() bool { return !private.Get() }, chooseVisibility(false)),
				radioSetting("仅自己可见", private.Get, chooseVisibility(true)))),
	)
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
