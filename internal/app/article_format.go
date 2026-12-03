package app

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"strings"

	"github.com/nsgo-dev/nsgo/base/richeditor"
	"github.com/nsgo-dev/nsgo/base/textview"
	"github.com/nsgo-dev/nsgo/base/textview/highlight"
	"github.com/nsgo-dev/nsgo/core"
	cjkfriendly "github.com/tats-u/goldmark-cjk-friendly/v2"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	mdtext "github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
	"golang.org/x/net/html"

	"app/internal/backend"
)

var articleMarkdown = goldmark.New(goldmark.WithExtensions(extension.GFM, cjkfriendly.CJKFriendlyEmphasis))

type articlePart struct {
	text, image, caption string
}

var errArticleTable = errors.New("表格需要一行表头，每个单元格只能有一段文字")

func localArticleImage(src string) string {
	id, ok := strings.CutPrefix(src, articleImagePrefix)
	if !ok {
		return ""
	}
	return id
}

func (a *articleComposer) parts() ([]articlePart, error) {
	var parts []articlePart
	if a.markdown.GetUntracked() || a.modeDoc == a.editor.State().Doc {
		parts = splitArticleMarkdown(a.sourceText())
	} else {
		doc := a.editor.State().Doc
		if !articleTablesFitMarkdown(doc) {
			return nil, errArticleTable
		}
		parts = richArticleParts(doc)
	}
	for _, part := range parts {
		if part.image != "" {
			if _, ok := a.photos[part.image]; !ok {
				return nil, errors.New("正文有图片缺失，请重新选择")
			}
		} else if containsNestedArticleImage(part.text) {
			return nil, errors.New("正文图片需要单独占一段")
		}
	}
	return parts, nil
}

func richArticleParts(doc *richeditor.Node) []articlePart {
	var parts []articlePart
	var blocks []*richeditor.Node
	flush := func() {
		body := strings.Trim(richeditor.WriteMarkdown(doc.Copy(richeditor.FragmentFrom(blocks...))), "\r\n")
		if strings.TrimSpace(body) != "" {
			parts = append(parts, articlePart{text: body})
		}
		blocks = blocks[:0]
	}
	for _, node := range doc.Content.Content {
		if id := localArticleImage(node.AttrStr("src")); node.Type.Name == "image" && id != "" {
			flush()
			parts = append(parts, articlePart{image: id, caption: node.AttrStr("alt")})
			continue
		}
		blocks = append(blocks, node)
	}
	flush()
	return parts
}

func articleImageMarkdown(src, caption string) string {
	var out strings.Builder
	out.WriteString("![")
	for _, r := range caption {
		if r < 128 && util.IsPunct(byte(r)) {
			out.WriteByte('\\')
		}
		out.WriteRune(r)
	}
	out.WriteString("](" + src + ")")
	return out.String()
}

func markdownImageCaption(img *ast.Image, source []byte) string {
	var rendered bytes.Buffer
	_ = articleMarkdown.Renderer().Render(&rendered, source, img)
	tokenizer := html.NewTokenizer(&rendered)
	if tokenizer.Next() == html.StartTagToken {
		for _, attr := range tokenizer.Token().Attr {
			if attr.Key == "alt" {
				return attr.Val
			}
		}
	}
	return ""
}

func restoreArticleCaptions(doc *richeditor.Node, source string) *richeditor.Node {
	parts := splitArticleMarkdown(source)
	nodes := append([]*richeditor.Node(nil), doc.Content.Content...)
	i := 0
	for _, part := range parts {
		if part.image == "" {
			continue
		}
		for i < len(nodes) {
			node := nodes[i]
			i++
			if node.Type.Name == "image" && localArticleImage(node.AttrStr("src")) == part.image {
				attrs := maps.Clone(node.Attrs)
				attrs["alt"] = part.caption
				nodes[i-1] = node.Type.Create(attrs, node.Content, node.Marks)
				break
			}
		}
	}
	return doc.Copy(richeditor.FragmentFrom(nodes...))
}

func articleTablesFitMarkdown(doc *richeditor.Node) bool {
	valid := true
	doc.Descendants(func(node *richeditor.Node, _ int, _ *richeditor.Node, _ int) bool {
		if !valid {
			return false
		}
		if node.Type.Name != "table" {
			return true
		}
		for i, row := range node.Content.Content {
			for _, cell := range row.Content.Content {
				header := cell.Type.Name == "tableHeader"
				if header != (i == 0) || cell.AttrNum("colspan") > 1 || cell.AttrNum("rowspan") > 1 ||
					cell.ChildCount() != 1 || cell.FirstChild().Type.Name != "paragraph" {
					valid = false
					return false
				}
				for _, inline := range cell.FirstChild().Content.Content {
					if inline.Type.Name == "hardBreak" || strings.Contains(inline.Text, "\n") {
						valid = false
						return false
					}
				}
			}
		}
		return false
	})
	return valid
}

func splitArticleMarkdown(text string) []articlePart {
	source := []byte(text)
	ctx := parser.NewContext()
	root := articleMarkdown.Parser().Parse(mdtext.NewReader(source), parser.WithContext(ctx))
	var parts []articlePart
	start := 0
	flush := func(end int) {
		body := strings.Trim(text[start:end], "\r\n")
		if strings.TrimSpace(body) != "" {
			parts = append(parts, articlePart{text: body})
		}
	}
	for node := root.FirstChild(); node != nil; node = node.NextSibling() {
		paragraph, ok := node.(*ast.Paragraph)
		if !ok || paragraph.ChildCount() != 1 {
			continue
		}
		img, ok := paragraph.FirstChild().(*ast.Image)
		if !ok {
			continue
		}
		id := localArticleImage(string(img.Destination))
		if id == "" {
			continue
		}
		lines := paragraph.Lines()
		flush(lines.At(0).Start)
		parts = append(parts, articlePart{image: id, caption: markdownImageCaption(img, source)})
		start = lines.At(lines.Len() - 1).Stop
	}
	flush(len(text))
	if start != 0 {
		// References belong to the whole source, while the server renders
		// each text block independently.
		var refs strings.Builder
		for _, ref := range ctx.References() {
			fmt.Fprintf(&refs, "\n[%s]: <%s>", ref.Label(), strings.ReplaceAll(string(ref.Destination()), ">", "%3E"))
			if title := ref.Title(); len(title) != 0 {
				fmt.Fprintf(&refs, " %q", title)
			}
		}
		if refs.Len() != 0 {
			for i := range parts {
				if parts[i].image == "" {
					parts[i].text += "\n" + refs.String()
				}
			}
		}
	}
	return parts
}

func containsNestedArticleImage(text string) bool {
	if !strings.Contains(text, articleImagePrefix) {
		return false
	}
	root := articleMarkdown.Parser().Parse(mdtext.NewReader([]byte(text)))
	found := false
	_ = ast.Walk(root, func(node ast.Node, entering bool) (ast.WalkStatus, error) {
		if img, ok := node.(*ast.Image); entering && ok && localArticleImage(string(img.Destination)) != "" {
			found = true
			return ast.WalkStop, nil
		}
		return ast.WalkContinue, nil
	})
	return found
}

func (a *articleComposer) draft() (*backend.ArticleDraft, error) {
	parts, err := a.parts()
	if err != nil {
		return nil, err
	}
	if len(parts) == 0 {
		return nil, errors.New("请输入正文")
	}
	draft := &backend.ArticleDraft{Title: strings.TrimSpace(a.title.GetUntracked())}
	if cover := a.cover.GetUntracked(); cover != nil {
		draft.Cover = *cover
	}
	for _, part := range parts {
		if part.image == "" {
			draft.Body = append(draft.Body, backend.ArticleDraftBlock{Text: part.text})
		} else {
			file := a.photos[part.image]
			draft.Body = append(draft.Body, backend.ArticleDraftBlock{Image: &file, Caption: part.caption})
		}
	}
	return draft, nil
}

func (a *articleComposer) field(editor *richeditor.Session, onFocus func()) richeditor.View {
	name, placeholder := "图文正文", "输入图文正文…"
	if editor == a.source {
		name, placeholder = "Markdown正文", "输入 Markdown…"
	}
	field := emojiEditorView(editor, name, placeholder, core.Symmetric(8, 16))
	field.Style = core.Style{Height: core.Pt(248), FlexShrink: core.NoShrink}
	field.OnFocus = onFocus
	field.NodeViews["image"] = a.nodeView
	field.Styles.Nodes = map[string]core.Style{
		"heading[level=1]": textStyle(textTitle+6, 600),
		"heading[level=2]": textStyle(textTitle+3, 600),
		"heading":          textStyle(textTitle, 600),
		"blockquote":       {Padding: core.Edges{Left: 12}},
		"codeBlock":        {FontFamily: core.FontMonospace, Padding: core.All(8), CornerRadius: 8},
	}
	field.Classes.Nodes = map[string]string{"codeBlock": "bg-surface-container", "blockquote": "text-on-surface-variant"}
	field.Styles.Marks["bold"] = core.Style{FontWeight: 700}
	field.Styles.Marks["italic"] = core.Style{FontStyle: core.FontStyleItalic}
	field.Styles.Marks["strike"] = core.Style{TextDecoration: core.TextDecorationLineThrough}
	field.Styles.Marks["code"] = core.Style{FontFamily: core.FontMonospace}
	field.Classes.Marks = map[string]string{"link": "text-primary"}
	return field
}

func (a *articleComposer) formatBar(cx *core.Scope, app *App) core.Node {
	revision := core.NewSignal(cx, 0)
	cx.Cleanup(a.editor.Subscribe(func(*richeditor.State, []*richeditor.Transaction) {
		revision.Set(revision.GetUntracked() + 1)
	}))
	button := func(title, name, command, active string, attrs richeditor.Attrs) core.Node {
		button := compactChip(title, func() bool {
			revision.Get()
			return active != "" && a.editor.IsActive(active, attrs)
		}, func() {
			a.editor.RunNamed(command, attrs)
			a.editor.Focus()
		})
		button.Label = name
		button.Disabled = func() bool {
			revision.Get()
			return !a.editor.CanNamed(command, attrs)
		}
		return button
	}
	linkOpen := core.NewSignal(cx, false)
	link := compactChip("链接", func() bool {
		revision.Get()
		return a.editor.IsActive("link", nil)
	}, func() {
		a.editor.Blur()
		linkOpen.Set(true)
	})
	toolbar := sideScroll{Style: core.Style{FlexShrink: core.NoShrink}, Children: []core.Node{
		row(core.Style{Padding: core.Edges{Left: 12, Right: 12, Bottom: 4}, Gap: 4, AlignItems: core.AlignCenter}, "",
			button("粗体", "粗体", "toggleBold", "bold", nil),
			button("斜体", "斜体", "toggleItalic", "italic", nil),
			button("删除线", "删除线", "toggleStrike", "strike", nil),
			link,
			button("H1", "一级标题", "toggleHeading", "heading", richeditor.Attrs{"level": 1}),
			button("H2", "二级标题", "toggleHeading", "heading", richeditor.Attrs{"level": 2}),
			button("H3", "三级标题", "toggleHeading", "heading", richeditor.Attrs{"level": 3}),
			button("引用", "引用", "toggleBlockquote", "blockquote", nil),
			button("项目列表", "项目列表", "toggleBulletList", "bulletList", nil),
			button("编号列表", "编号列表", "toggleOrderedList", "orderedList", nil),
			button("任务列表", "任务列表", "toggleTaskList", "taskList", nil),
			button("行内代码", "行内代码", "toggleCode", "code", nil),
			button("代码块", "代码块", "toggleCodeBlock", "codeBlock", nil),
			button("分隔线", "分隔线", "setHorizontalRule", "", nil),
			button("表格", "插入表格", "insertTable", "", richeditor.Attrs{"rows": 2, "cols": 2, "withHeaderRow": true}),
			button("撤销", "撤销", "undo", "", nil),
			button("重做", "重做", "redo", "", nil)),
	}}
	return core.Group{toolbar, core.Dynamic(func(cx *core.Scope) core.Node {
		if !linkOpen.Get() {
			return nil
		}
		address := core.NewSignal(cx, "")
		close := func() { linkOpen.Set(false) }
		href := func() string { return strings.TrimSpace(address.Get()) }
		valid := func() bool {
			u, err := url.Parse(href())
			return err == nil && u.Host != "" && (u.Scheme == "http" || u.Scheme == "https")
		}
		return app.bottomSheet(linkOpen.Get, close,
			core.Input{Label: "链接地址", Placeholder: "https://", Value: address.Get, OnChange: address.Set,
				Class: "bg-surface-container-high text-on-surface",
				Style: textStyle(textBody, 400).Merge(core.Style{Height: core.Pt(48), Padding: core.Symmetric(0, 12), CornerRadius: 12})},
			filledButton("应用链接", valid, func() {
				state := a.editor.State()
				if state.Selection.Empty() {
					a.editor.Dispatch(state.Tr().InsertText(href(), -1, -1))
				} else {
					a.editor.RunNamed("setLink", richeditor.Attrs{"href": href()})
				}
				cx.DismissKeyboard()
				close()
			}),
			core.Show{When: func() bool { return a.editor.IsActive("link", nil) }, Then: func(*core.Scope) core.Node {
				return listItem(&symbols.Link, "移除链接", nil, func() {
					a.editor.RunNamed("unsetLink", nil)
					close()
				})
			}})
	})}
}

func (a *articleComposer) preview(app *App, cx *core.Scope, parts []articlePart) core.Node {
	nodes := []core.Node{label(a.title.GetUntracked(), textTitle, 600, "text-on-surface")}
	if cover := a.cover.GetUntracked(); cover != nil {
		nodes = append(nodes, core.View{Style: core.Style{AspectRatio: articleCoverRatio, CornerRadius: 12, Overflow: core.Hidden},
			Children: []core.Node{app.composerPicture(cx, *cover, core.Cover, fillAbs)}})
	}
	styles := core.NewMemoFunc(cx, func() textview.Styles { return postDocumentStyles(cx) }, nil)
	highlighter := highlight.New(cx)
	for _, part := range parts {
		if part.image != "" {
			nodes = append(nodes, app.composerPicture(cx, a.photos[part.image], core.Contain,
				core.Style{Width: core.Pct(100), Height: core.Pt(200)}))
			if part.caption != "" {
				nodes = append(nodes, label(part.caption, textCaption, 400, "text-on-surface-variant"))
			}
			continue
		}
		var markup bytes.Buffer
		_ = articleMarkdown.Convert([]byte(part.text), &markup)
		nodes = append(nodes, textview.TextView{
			Document: textview.ParseHTML(markup.String(), postEmoji), Highlighter: highlighter,
			Classes: postDocumentClasses, StyleOf: func(part textview.Part) core.Style { return styles.Get()[part] },
			CustomSpan: postEmojiSpan,
			RenderImage: func(cx *core.Scope, image textview.Image) core.Node {
				if src := postImageURL(image.Src); src != "" {
					return app.picOf(cx, src, core.Contain, "", core.Style{Width: core.Pct(100), Height: core.Pt(180)})
				}
				return label(image.Alt, textCaption, 400, "text-on-surface-variant")
			},
		})
	}
	return core.Scroll{Style: fill, Children: []core.Node{column(core.Style{Padding: core.All(16), Gap: 8}, "", nodes...)}}
}
