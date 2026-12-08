package app

import (
	"slices"
	"strconv"
	"strings"

	"github.com/nsgo-dev/nsgo/base/richeditor"
	"github.com/nsgo-dev/nsgo/core"

	"app/internal/backend"
)

const articleImagePrefix = "https://draft-image.invalid/"
const articlePictureLimit = 20

type articleComposer struct {
	app           *App
	cx            *core.Scope
	editor        *richeditor.Session
	source        *richeditor.Session
	markdown      *core.Signal[bool]
	markdownTools *core.Signal[bool]
	fullscreen    *core.Signal[bool]
	revision      *core.Signal[int]
	modeDoc       *richeditor.Node
	modeSource    *richeditor.Node
	title         *core.Signal[string]
	cover         *core.Signal[*backend.UploadImage]
	count         *core.Signal[int]
	editCaption   *core.Signal[*richeditor.NodeProps]
	cropSource    *core.Signal[*backend.UploadImage]
	cropLoading   *core.Signal[bool]
	photos        map[string]backend.UploadImage
	nextID        int
}

func newArticleComposer(app *App, cx *core.Scope) *articleComposer {
	starter := richeditor.StarterKit(richeditor.StarterOptions{NoTypography: true})
	starter = slices.DeleteFunc(starter, func(ext richeditor.Extension) bool {
		switch ext.Name {
		case "underline", "highlight", "subscript", "superscript", "textAlign":
			return true
		}
		return false
	})
	extensions := append(starter,
		richeditor.TableKit(richeditor.TableOptions{}),
		richeditor.Extension{Name: "backspace-after-list", Keys: func(*richeditor.Schema) map[string]richeditor.Command {
			return map[string]richeditor.Command{"Backspace": backspaceAfterArticleList, "Shift-Backspace": backspaceAfterArticleList}
		}},
		richeditor.Extension{Name: "composer-tag", Nodes: []richeditor.NodeSpec{composerTagSpec}, Priority: 1000,
			Plugins: func(*richeditor.Schema) []*richeditor.Plugin {
				return []*richeditor.Plugin{{Key: "composer-tag", HandleKeyDown: deleteComposerTag}}
			}},
		richeditor.Extension{Name: "emoji", Nodes: []richeditor.NodeSpec{chatEditorSchema.Nodes["emoji"].Spec}})
	editor, err := richeditor.NewSession(richeditor.SessionConfig{Extensions: extensions, Plugins: []*richeditor.Plugin{
		composerEmojiPaste,
		{Key: "delete-character", HandleKeyDown: deleteChatCharacter},
	}})
	if err != nil {
		panic(err)
	}
	source := newArticleSourceEditor()
	revision := core.NewSignal(cx, 0)
	changed := func(*richeditor.State, []*richeditor.Transaction) { revision.Update(func(i int) int { return i + 1 }) }
	cx.Cleanup(editor.Subscribe(changed))
	cx.Cleanup(source.Subscribe(changed))
	return &articleComposer{
		app: app, cx: cx, editor: editor, source: source, markdown: core.NewSignal(cx, false),
		markdownTools: core.NewSignal(cx, app.local.ArticleMarkdownTools),
		fullscreen:    core.NewSignal(cx, false), revision: revision,
		title: core.NewSignal(cx, ""), cover: core.NewSignal[*backend.UploadImage](cx, nil),
		count: core.NewSignal(cx, 0), editCaption: core.NewSignal[*richeditor.NodeProps](cx, nil),
		cropSource: core.NewSignal[*backend.UploadImage](cx, nil), cropLoading: core.NewSignal(cx, false),
		photos: make(map[string]backend.UploadImage),
	}
}

// Joining an empty paragraph into a list recreates the item Backspace just lifted.
func backspaceAfterArticleList(state *richeditor.State, dispatch func(*richeditor.Transaction)) bool {
	selection, ok := state.Selection.(*richeditor.TextSelection)
	if !ok || selection.Cursor() == nil {
		return false
	}
	cursor := selection.Cursor()
	if cursor.Parent().Type != state.Schema.Nodes["paragraph"] || cursor.Parent().Content.Size != 0 {
		return false
	}
	before := state.Doc.Resolve(cursor.Before(cursor.Depth))
	previous := before.NodeBefore()
	if previous == nil || !slices.Contains(previous.Type.Groups, "list") {
		return false
	}
	target := richeditor.SelectionFindFrom(before, -1, true)
	if target == nil || target.Head() <= before.Pos-previous.NodeSize() {
		return false
	}
	if dispatch != nil {
		tr := state.Tr()
		tr.Delete(before.Pos, cursor.After(cursor.Depth))
		dispatch(tr.SetSelection(target.Map(tr.Doc, tr.Mapping)).ScrollIntoView())
	}
	return true
}

func newArticleSourceEditor() *richeditor.Session {
	var plain string
	return newPostTextEditor(&richeditor.Plugin{
		Key: "article-source-clipboard",
		ClipboardTextSerializer: func(slice *richeditor.Slice) string {
			return markdownSourceText(slice.Content)
		},
		// Replace the parsed slice with the original clipboard text in source mode.
		TransformPastedText: func(_ *richeditor.Session, text string) string {
			plain = text
			return ""
		},
		TransformPasted: func(editor *richeditor.Session, parsed *richeditor.Slice) *richeditor.Slice {
			if plain == "" {
				return parsed
			}
			text := strings.ReplaceAll(plain, "\r\n", "\n")
			plain = ""
			text = strings.ReplaceAll(text, "\r", "\n")
			return richeditor.MaxOpen(markdownParagraphs(editor.State().Schema, text), false)
		},
	})
}

func (a *articleComposer) loadArticle(draft *backend.ArticleDraft) {
	a.title.Set(draft.Title)
	if draft.Cover.URL != "" {
		a.cover.Set(&draft.Cover)
	}
	var blocks []string
	for _, part := range draft.Body {
		if part.Image != nil {
			blocks = append(blocks, articleImageMarkdown(a.addPhoto(*part.Image), part.Caption))
		} else {
			blocks = append(blocks, part.Text)
		}
	}
	a.setSource(strings.Join(blocks, "\n\n"))
	a.markdown.Set(true)
	a.trackImages()
}

func (a *articleComposer) activeEditor() *richeditor.Session {
	if a.markdown.GetUntracked() {
		return a.source
	}
	return a.editor
}

func (a *articleComposer) sourceText() string {
	return markdownSourceText(a.source.State().Doc.Content)
}

func markdownSourceText(content *richeditor.Fragment) string {
	return content.TextBetween(0, content.Size, "\n", "")
}

func markdownSourceDocument(doc *richeditor.Node) *richeditor.Node {
	paragraphs := make([]*richeditor.Node, 0, doc.ChildCount())
	for _, paragraph := range doc.Content.Content {
		inline := slices.Clone(paragraph.Content.Content)
		for i, node := range inline {
			if node.Type.Name == "emoji" {
				inline[i] = doc.Type.Schema.Text(node.AttrStr("token"), node.Marks...)
			}
		}
		paragraphs = append(paragraphs, paragraph.Copy(richeditor.FragmentFrom(inline...)))
	}
	return doc.Copy(richeditor.FragmentFrom(paragraphs...))
}

func (a *articleComposer) setSource(text string) {
	schema := a.source.State().Schema
	a.source.SetContent(schema.TopNode.Create(nil, markdownParagraphs(schema, text), nil))
}

func markdownParagraphs(schema *richeditor.Schema, text string) *richeditor.Fragment {
	lines := strings.Split(text, "\n")
	nodes := make([]*richeditor.Node, len(lines))
	for i, line := range lines {
		var content *richeditor.Fragment
		if line != "" {
			content = richeditor.FragmentFrom(schema.Text(line))
		}
		nodes[i] = schema.Nodes["paragraph"].Create(nil, content, nil)
	}
	return richeditor.FragmentFrom(nodes...)
}

func (a *articleComposer) changeMode(markdown bool) error {
	if markdown {
		if doc := a.editor.State().Doc; a.modeDoc != doc {
			parts, err := a.parts()
			if err != nil {
				return err
			}
			sourceText := joinArticleParts(parts)
			marked, markers := markArticleTags(doc)
			if len(markers.tags) == 0 {
				a.setSource(sourceText)
			} else {
				schema := a.source.State().Schema
				source := schema.TopNode.Create(nil, markdownParagraphs(schema, joinArticleParts(richArticleParts(marked))), nil)
				if source, ok := markers.restore(source); ok {
					a.source.SetContent(source)
				} else {
					a.setSource(sourceText)
				}
			}
		}
	} else if source := a.source.State().Doc; a.modeSource == nil || !source.Eq(a.modeSource) {
		marked, markers := markArticleTags(source)
		doc, err := richeditor.ParseMarkdown(a.editor.State().Schema, markdownSourceText(marked.Content))
		if err != nil {
			return err
		}
		if restored, ok := markers.restore(doc); ok {
			doc = restored
		} else {
			doc, err = richeditor.ParseMarkdown(a.editor.State().Schema, a.sourceText())
			if err != nil {
				return err
			}
		}
		doc = restoreArticleCaptions(doc, a.sourceText())
		a.editor.SetContent(doc.Copy(recognizeComposerEmoji(doc.Content, doc.Type.Schema.Nodes["emoji"])))
	}
	a.modeDoc, a.modeSource = a.editor.State().Doc, a.source.State().Doc
	moveArticleCursor(a.source, a.editor, markdown)
	a.markdown.Set(markdown)
	a.trackImages()
	return nil
}

func (a *articleComposer) saveState() *articleDraftState {
	state := &articleDraftState{Title: a.title.GetUntracked(), Images: make(map[string]draftFile)}
	if cover := a.cover.GetUntracked(); cover != nil {
		file := captureDraftFile(*cover)
		state.Cover = &file
	}
	if a.markdown.GetUntracked() || a.modeDoc == a.editor.State().Doc {
		source := a.sourceText()
		state.Markdown = &source
		state.MarkdownActive = a.markdown.GetUntracked()
		sourceDoc := a.source.State().Doc
		state.MarkdownNeedsConversion = state.MarkdownActive && (a.modeSource == nil || !sourceDoc.Eq(a.modeSource))
		sourceDoc.Descendants(func(node *richeditor.Node, _ int, _ *richeditor.Node, _ int) bool {
			if node.Type.Name == composerTag && state.MarkdownDocument == "" {
				state.MarkdownDocument = a.source.JSON()
			}
			return state.MarkdownDocument == ""
		})
	}
	a.editor.State().Doc.Descendants(func(n *richeditor.Node, _ int, _ *richeditor.Node, _ int) bool {
		if n.Type.Name == "image" {
			id := strings.TrimPrefix(n.AttrStr("src"), articleImagePrefix)
			if file, ok := a.photos[id]; ok {
				state.Images[id] = captureDraftFile(file)
			}
		}
		return true
	})
	if state.Markdown != nil {
		for id, file := range a.photos {
			if _, saved := state.Images[id]; !saved && articleSourceHasImage(*state.Markdown, id) {
				state.Images[id] = captureDraftFile(file)
			}
		}
	}
	return state
}

func (a *articleComposer) restoreState(dir string, state *articleDraftState) error {
	a.title.Set(state.Title)
	if state.Markdown != nil {
		if state.MarkdownDocument != "" {
			doc, err := richeditor.DocFromJSONString(a.source.State().Schema, state.MarkdownDocument)
			if err != nil {
				return err
			}
			a.source.SetContent(markdownSourceDocument(doc))
		} else {
			a.setSource(*state.Markdown)
		}
		if !state.MarkdownNeedsConversion {
			a.modeDoc, a.modeSource = a.editor.State().Doc, a.source.State().Doc
		}
		a.markdown.Set(state.MarkdownActive)
	}
	if state.Cover != nil {
		cover, err := state.Cover.load(dir)
		if err != nil {
			return err
		}
		a.cover.Set(&cover)
	}
	for id, ref := range state.Images {
		file, err := ref.load(dir)
		if err != nil {
			return err
		}
		a.photos[id] = file
		n, _ := strconv.Atoi(id)
		a.nextID = max(a.nextID, n)
	}
	return nil
}

func (a *articleComposer) trackImages() {
	count := 0
	if a.markdown.GetUntracked() {
		for id := range a.photos {
			if articleSourceHasImage(a.sourceText(), id) {
				count++
			}
		}
	} else {
		a.editor.State().Doc.Descendants(func(n *richeditor.Node, _ int, _ *richeditor.Node, _ int) bool {
			if n.Type.Name == "image" && strings.HasPrefix(n.AttrStr("src"), articleImagePrefix) {
				count++
			}
			return true
		})
	}
	a.count.Set(count)
}

func articleSourceHasImage(source, id string) bool {
	marker := articleImagePrefix + id
	for at := strings.Index(source, marker); at >= 0; at = strings.Index(source, marker) {
		source = source[at+len(marker):]
		if source == "" || source[0] < '0' || source[0] > '9' {
			return true
		}
	}
	return false
}

func (a *articleComposer) pickImages(blur func()) {
	blur()
	remaining := articlePictureLimit - a.count.GetUntracked()
	a.cx.PickImages(core.PickOptions{Limit: remaining, Multiple: remaining > 1}, func(files []core.PickedFile) {
		editor := a.activeEditor()
		if a.markdown.GetUntracked() {
			var links strings.Builder
			for _, file := range files {
				links.WriteString("\n\n![](" + a.addPhoto(uploadImage(file)) + ")")
			}
			if links.Len() != 0 {
				state := editor.State()
				slice := richeditor.SliceFromText(state.Schema, links.String()+"\n\n ", nil)
				editor.Dispatch(state.Tr().ReplaceSelection(slice).ScrollIntoView())
			}
			return
		}
		for _, file := range files {
			editor.RunNamed("setImage", richeditor.Attrs{"src": a.addPhoto(uploadImage(file))})
		}
	})
}

func (a *articleComposer) addPhoto(file backend.UploadImage) string {
	a.nextID++
	id := strconv.Itoa(a.nextID)
	a.photos[id] = file
	return articleImagePrefix + id
}

func draftPicture(file backend.UploadImage) viewerImage {
	return viewerImage{Image: backend.Image{URL: file.URL, Width: file.Width, Height: file.Height}, data: file.Data, name: file.Name}
}

func (a *articleComposer) nodeView(cx *core.Scope, props richeditor.NodeProps) core.Node {
	return core.Dynamic(func(cx *core.Scope) core.Node {
		src := props.Node().AttrStr("src")
		item := viewerImage{Image: backend.Image{URL: postImageURL(src)}}
		if id := localArticleImage(src); id != "" {
			item = draftPicture(a.photos[id])
		}
		fit := core.Contain
		if isLongPhoto(item.Image) {
			fit = core.Cover
		}
		frame := core.Style{Width: core.Pct(100), AspectRatio: mediaRatio(item.Image, 4.0/3, 4.0/3, 1e6), CornerRadius: 8, Overflow: core.Hidden}
		photo := thumbnailButton("编辑图片说明", func() { a.editor.Blur(); a.editCaption.Set(&props) },
			fillAbs.Merge(core.Style{CornerRadius: 8}), "bg-surface-container-low", a.app.articleThumbnail(cx, item, fit),
			a.app.inlinePhotoBadges(func() backend.Image { return item.Image }))
		remove := removeBadge("移除正文图片", 44, 24, 10, func() {
			pos := props.Pos()
			tr := richeditor.CloseHistory(a.editor.State().Tr())
			a.editor.Dispatch(tr.DeleteRange(pos, pos+props.Node().NodeSize()))
		})
		photo.Disabled = func() bool { a.revision.Get(); return !a.editor.Editable() }
		remove.Disabled = photo.Disabled
		return column(core.Style{Gap: 2}, "", core.View{Style: frame, Children: []core.Node{photo, remove}},
			core.Show{When: func() bool { return props.Node().AttrStr("alt") != "" }, Then: func(*core.Scope) core.Node {
				st := textStyle(textCaption, 400)
				st.TextAlign = core.TextAlignCenter
				return core.Text{ContentFunc: func() string { return props.Node().AttrStr("alt") }, Style: st, Class: "text-on-surface-variant"}
			}})
	})
}

func (a *articleComposer) captionSheet(app *App) core.Node {
	return core.Dynamic(func(cx *core.Scope) core.Node {
		props := a.editCaption.Get()
		if props == nil {
			return nil
		}
		caption := core.NewSignal(cx, props.Node().AttrStr("alt"))
		close := func() { a.editCaption.Set(nil) }
		return app.bottomSheet(func() bool { return a.editCaption.Get() == props }, close,
			sheetTextField(cx, core.Input{Label: "图片说明", Placeholder: "图片说明", Value: caption.Get, OnChange: caption.Set,
				Class: "bg-surface-container-high text-on-surface",
				Style: textStyle(textBody, 400).Merge(core.Style{Height: core.Pt(48), Padding: core.Symmetric(0, 12), CornerRadius: 12})}),
			filledButton("保存", func() bool { return true }, func() {
				props.SetAttrs(richeditor.Attrs{"alt": strings.TrimSpace(caption.GetUntracked())})
				cx.DismissKeyboard()
				close()
			}))
	})
}

func (a *articleComposer) header(blur func(), disabled func() bool, showError func(string)) core.Node {
	cover := tap("选择封面", func() {
		blur()
		a.cx.PickImages(core.PickOptions{Limit: 1}, func(files []core.PickedFile) {
			if len(files) != 0 {
				cover := uploadImage(files[0])
				a.cover.Set(&cover)
			}
		})
	}, core.Style{Height: core.Pt(120), AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter,
		CornerRadius: 12, Overflow: core.Hidden}, "bg-surface-container-high",
		core.Dynamic(func(cx *core.Scope) core.Node {
			if file := a.cover.Get(); file != nil {
				return a.app.composerPicture(cx, *file, core.Cover, fillAbs)
			}
			return label("选择封面", textBody, 500, "text-on-surface-variant")
		}))
	cover.Disabled = func() bool { return disabled() || a.cropLoading.Get() }
	return column(core.Style{Padding: core.Symmetric(0, 16), Gap: 8}, "", cover,
		core.Show{When: func() bool { return a.cover.Get() != nil }, Then: func(*core.Scope) core.Node {
			crop := compactChipWithDisabled("裁剪封面", func() bool { return false }, cover.Disabled, func() {
				blur()
				focusPopupPane(a.cx)
				a.prepareCrop(showError)
			})
			remove := compactChipWithDisabled("移除封面", func() bool { return false }, cover.Disabled, func() { a.cover.Set(nil) })
			return row(core.Style{Gap: 8}, "", crop, remove)
		}},
		core.Input{Label: "标题", Placeholder: "图文标题", Value: a.title.Get, OnChange: a.title.Set,
			Disabled: disabled, Style: textStyle(textTitle, 500).Merge(core.Style{Height: core.Pt(48)})})
}
