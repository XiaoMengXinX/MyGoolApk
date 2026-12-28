package app

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"math"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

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

func (a *articleComposer) trailingTopics() []composeTopicRange {
	topics := trailingArticleTopics(a.activeEditor().State().Doc)
	if len(topics) > 0 && a.markdown.GetUntracked() {
		source := a.sourceText()
		root := articleMarkdown.Parser().Parse(mdtext.NewReader([]byte(source)))
		switch root.LastChild().(type) {
		case *ast.FencedCodeBlock, *ast.CodeBlock:
			return nil
		}
	}
	return topics
}

type articlePart struct {
	text, image, caption string
}

func joinArticleParts(parts []articlePart) string {
	blocks := make([]string, len(parts))
	for i, part := range parts {
		blocks[i] = part.text
		if part.image != "" {
			blocks[i] = articleImageMarkdown(articleImagePrefix+part.image, part.caption)
		}
	}
	return strings.Join(blocks, "\n\n")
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
		parts = richArticleParts(articleExportDoc(doc))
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

// Trim plain text at paragraph edges before the writer turns spaces into
// character references. Code and interior spacing keep their original text.
func articleExportDoc(doc *richeditor.Node) *richeditor.Node {
	tr := richeditor.NewTransform(doc)
	plain := func(n *richeditor.Node) bool {
		return n.IsText() && !slices.ContainsFunc(n.Marks, func(m *richeditor.Mark) bool { return m.Type.Name == "code" })
	}
	doc.Descendants(func(n *richeditor.Node, pos int, _ *richeditor.Node, _ int) bool {
		if !n.IsTextblock() {
			return true
		}
		if n.Type.Spec.Code {
			return false
		}
		from, to := 0, n.Content.Size
		for _, child := range n.Content.Content {
			if !plain(child) {
				break
			}
			rest := strings.TrimLeft(child.Text, " \t")
			from += len(child.Text) - len(rest)
			if rest != "" {
				break
			}
		}
		for _, child := range slices.Backward(n.Content.Content) {
			if to <= from || !plain(child) {
				break
			}
			rest := strings.TrimRight(child.Text, " \t")
			to -= len(child.Text) - len(rest)
			if rest != "" {
				break
			}
		}
		if trimmed := n.Cut(from, to); trimmed != n {
			at := tr.Mapping.Map(pos, 1)
			tr.ReplaceWith(at, at+n.NodeSize(), trimmed)
		}
		return false
	})
	return tr.Doc
}

var (
	articleHanEdge    = regexp.MustCompile(`^\p{Han}|\p{Han}$`)
	articleEntityEdge = regexp.MustCompile(`^&#[0-9]+;|&#[0-9]+;$`)
)

// RichEditor uses CommonMark, which needs an entity between Han text and
// emphasis starting or ending with punctuation. Our reader accepts the Han
// character itself. Convert only text next to emphasis, leaving code intact.
func articleEmphasis(source string, toEditor bool) string {
	edge := articleEntityEdge
	if toEditor {
		edge = articleHanEdge
	} else if !strings.Contains(source, "&#") {
		return source
	}
	if !strings.ContainsAny(source, "*_") {
		return source
	}
	src := []byte(source)
	root := articleMarkdown.Parser().Parse(mdtext.NewReader(src))
	var out strings.Builder
	last := 0
	_ = ast.Walk(root, func(node ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			if toEditor && last != 0 {
				last = keepArticleReference(&out, src, last, node)
			}
			return ast.WalkContinue, nil
		}
		n, ok := node.(*ast.Text)
		if !ok {
			return ast.WalkContinue, nil
		}
		_, after := n.PreviousSibling().(*ast.Emphasis)
		_, before := n.NextSibling().(*ast.Emphasis)
		if !after && !before {
			return ast.WalkContinue, nil
		}
		text := source[n.Segment.Start:n.Segment.Stop]
		for _, span := range edge.FindAllStringIndex(text, -1) {
			if !(after && span[0] == 0 || before && span[1] == len(text)) {
				continue
			}
			start, end := n.Segment.Start+span[0], n.Segment.Start+span[1]
			slashes := start - len(strings.TrimRight(source[:start], `\`))
			if !toEditor && slashes%2 != 0 {
				continue
			}
			r, _ := utf8.DecodeRuneInString(html.UnescapeString(source[start:end]))
			if !unicode.Is(unicode.Han, r) {
				continue
			}
			out.WriteString(source[last:start])
			if toEditor {
				// A backslash before a Han character is literal, but would escape '&'.
				if slashes%2 != 0 {
					out.WriteByte('\\')
				}
				fmt.Fprintf(&out, "&#%d;", r)
			} else {
				out.WriteRune(r)
			}
			last = end
		}
		return ast.WalkContinue, nil
	})
	if last == 0 {
		return source
	}
	out.WriteString(source[last:])
	return out.String()
}

// A shortcut or collapsed reference uses its visible text as the key.
// After rewriting that text, give the editor the original key explicitly.
func keepArticleReference(out *strings.Builder, src []byte, last int, node ast.Node) int {
	var ref *ast.ReferenceLink
	switch n := node.(type) {
	case *ast.Link:
		ref = n.Reference
	case *ast.Image:
		ref = n.Reference
	}
	if ref == nil || ref.Type == ast.ReferenceLinkFull || last <= node.Pos() {
		return last
	}
	r := mdtext.NewReader(src[last:])
	if _, ok := r.FindClosure('[', ']', mdtext.FindClosureOptions{Newline: true, Advance: true}); !ok {
		return last
	}
	_, pos := r.Position()
	end := last + pos.Start
	out.Write(src[last:end])
	fmt.Fprintf(out, "[%s]", ref.Value)
	if ref.Type == ast.ReferenceLinkCollapsed {
		end += bytes.IndexByte(src[end:], ']') + 1
	}
	return end
}

func parseArticleMarkdown(schema *richeditor.Schema, source string) (*richeditor.Node, error) {
	return richeditor.ParseMarkdown(schema, articleEmphasis(source, true))
}

func writeArticleMarkdown(doc *richeditor.Node) string {
	return articleEmphasis(richeditor.WriteMarkdown(doc), false)
}

func richArticleParts(doc *richeditor.Node) []articlePart {
	var parts []articlePart
	var blocks []*richeditor.Node
	flush := func() {
		body := strings.Trim(writeArticleMarkdown(doc.Copy(richeditor.FragmentFrom(blocks...))), "\r\n")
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

func (a *articleComposer) field(editor *richeditor.Session) richeditor.View {
	name, placeholder := "图文正文", "输入图文正文…"
	if editor == a.source {
		name, placeholder = "Markdown正文", "输入 Markdown…"
	}
	field := postEditorView(editor, name, placeholder, core.All(16))
	if editor == a.source {
		field.Styles.Nodes = map[string]core.Style{"paragraph": {FontFamily: core.FontMonospace}}
		return field
	}
	field.NodeViews["image"] = a.nodeView
	field.Classes.Selection = ""
	baseStyles := field.Styles
	field.Styles = richeditor.Styles{}
	looks := core.NewMemoFunc(a.cx, func() richeditor.Styles {
		post := postDocumentStyles(a.cx)
		styles := baseStyles
		// Draw the selection above code and table fills while keeping text readable.
		styles.Selection = core.Style{ZIndex: 1, Background: a.cx.Palette().Accent.Faded(0.24)}
		// Keep the editor's content box open for selection handles.
		body := post[textview.PartRoot]
		styles.Content = styles.Content.Merge(core.Style{Gap: body.Gap, LineHeight: body.LineHeight})
		list := post[textview.PartList]
		listGap := post[textview.PartListItem].Gap
		task := post[textview.PartTaskMarker]
		task.Margin = core.Edges{}
		taskWidth, _ := task.Width.Points()
		taskChecked := post[textview.PartTaskMarkerChecked]
		taskChecked.Background = taskChecked.BorderColor
		markerWidth := zoomed(40)
		styles.Nodes = map[string]core.Style{
			"heading[level=1]": post[textview.PartHeading1],
			"heading[level=2]": post[textview.PartHeading2],
			"heading[level=3]": post[textview.PartHeading3],
			"heading":          post[textview.PartHeading],
			"blockquote":       post[textview.PartBlockquote],
			"horizontalRule":   post[textview.PartRule],
			"codeBlock": post[textview.PartCodeBlock].Merge(post[textview.PartCodeBlockCode]).
				Merge(post[textview.PartCodeBlockScroll]),
			"bulletList":  list.Merge(core.Style{Padding: core.Edges{Left: zoomed(7) + listGap}}),
			"orderedList": list.Merge(core.Style{Padding: core.Edges{Left: zoomed(16) + listGap}}),
			"taskList":    list.Merge(core.Style{Padding: core.Edges{Left: taskWidth + listGap}}),
			"listItem":    {Gap: post[textview.PartListItemContent].Gap},
			"taskItem":    {Gap: post[textview.PartListItemContent].Gap},
			"table":       post[textview.PartTable],
			"tableCell":   post[textview.PartTableRow].Merge(post[textview.PartTableCell]),
			"tableHeader": post[textview.PartTableRow].Merge(post[textview.PartTableCell]).Merge(post[textview.PartTableHeaderCell]),
		}
		styles.Marks = map[string]core.Style{
			"emoji":  baseStyles.Marks["emoji"],
			"bold":   post[textview.PartStrong],
			"italic": post[textview.PartEmphasis],
			"strike": post[textview.PartStrikethrough],
			"code":   post[textview.PartCode],
		}
		styles.ListMarker = core.Style{Width: core.Pt(markerWidth), Left: core.Pt(-markerWidth - listGap)}
		styles.TaskCheckbox = task.Merge(core.Style{Left: core.Pt(-taskWidth - listGap),
			Selected: &taskChecked})
		return styles
	}, nil)
	field.StylesFunc = looks.Get
	field.TaskCheckbox = func(_ *core.Scope, checked func() bool) core.Node {
		if !checked() {
			return core.Group{}
		}
		return core.View{TestID: "article-task-check", PointerEvents: core.PointerEventsNone,
			Style:    fillAbs.Merge(core.Style{AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter}),
			Children: []core.Node{icon(&symbols.Check, 14, "text-on-primary")}}
	}
	field.Classes.ListMarker = postDocumentClasses[textview.PartListMarker]
	field.Classes.TaskCheckbox = postDocumentClasses[textview.PartTaskMarker]
	field.Classes.Nodes = map[string]string{
		"blockquote":     postDocumentClasses[textview.PartBlockquote],
		"codeBlock":      postDocumentClasses[textview.PartCodeBlock],
		"horizontalRule": postDocumentClasses[textview.PartRule],
		"tableHeader":    postDocumentClasses[textview.PartTableHead],
	}
	field.Classes.Marks["link"] = postDocumentClasses[textview.PartLink]
	field.Classes.Marks["code"] = postDocumentClasses[textview.PartCode]
	return field
}

func (a *articleComposer) historyActions(publishing func() bool) core.Node {
	action := func(glyph *symbol, name string, command richeditor.Command) core.Node {
		button := iconActionWithDisabled(glyph, name, func() { a.activeEditor().Run(command) }, func() bool {
			a.markdown.Get()
			a.revision.Get()
			return publishing() || !a.activeEditor().Can(command)
		})
		button.Style.Disabled = &core.Style{Opacity: core.Alpha(0.38)}
		return button
	}
	var gap core.Points
	if isGlassUI(a.cx) {
		gap = 8
	}
	return row(core.Style{Gap: gap, AlignItems: core.AlignCenter, FlexShrink: core.NoShrink}, "",
		action(&symbols.Undo, "撤销", richeditor.Undo), action(&symbols.Redo, "重做", richeditor.Redo))
}

func (a *articleComposer) formatBar(cx *core.Scope, app *App) core.Node {
	editor := a.activeEditor()
	source := editor == a.source
	apple := cx.Env().OS() == core.OSIOS || cx.Env().OS() == core.OSMacOS
	glass := isGlassUI(cx)
	formatChip := func(name string, on, disabled func() bool, press func()) core.View {
		button := compactChipWithDisabled(name, on, disabled, press)
		button.HitSlop = core.Edges{}
		if apple && !glass {
			button.Class = "bg-surface-container-low"
		}
		return button
	}
	type format struct {
		name, command, active string
		attrs                 richeditor.Attrs
	}
	openGroup := core.NewSignal(cx, "")
	control := func(f format) core.View {
		run := editor.Command(f.command, f.attrs)
		if !source && f.command == "setHorizontalRule" {
			run = insertArticleRule
		}
		active := func() bool {
			a.revision.Get()
			return !source && f.active != "" && editor.IsActive(f.active, f.attrs)
		}
		apply := func() {
			if source {
				applyMarkdownFormat(editor, f.command, f.attrs)
			} else {
				editor.Run(run)
			}
			openGroup.Set("")
		}
		disabled := func() bool {
			a.revision.Get()
			return !source && !editor.Can(run)
		}
		return formatChip(f.name, active, disabled, apply)
	}
	group := func(title string, choices ...format) core.Node {
		open := func() bool { return openGroup.Get() == title }
		setOpen := func(on bool) {
			if on {
				openGroup.Set(title)
			} else if open() {
				openGroup.Set("")
			}
		}
		items := make([]core.Node, 0, len(choices))
		for _, choice := range choices {
			button := control(choice)
			if !apple && !glass {
				button.Class = "bg-background"
			}
			items = append(items, button)
		}
		toggle := func() { setOpen(!open()) }
		var trigger core.View
		if isIOSGlass(cx) {
			trigger = nativeCompactChip(title, open, nil, true, toggle)
		} else {
			trigger = formatChip(title, open, nil, toggle)
			trigger.Children = append(trigger.Children, core.View{StyleFunc: func() core.Style {
				angle := float32(-90)
				if open() {
					angle = 90
				}
				return core.Style{
					Transform:  core.Transform{Rotate: angle},
					Transition: core.Transition{Duration: 220 * time.Millisecond, Easing: core.EaseOut, Properties: core.TransitionTransform},
				}
			}, Children: []core.Node{icon(&symbols.ChevronRight, 16, "text-on-surface-variant")}})
		}
		trigger.OnPress, trigger.Role, trigger.Label = nil, core.RoleNone, ""
		return formatGroupPopover(cx, title, trigger, open, setOpen, items)
	}
	linkOpen := core.NewSignal(cx, false)
	link := formatChip("链接", func() bool {
		a.revision.Get()
		return !source && editor.IsActive("link", nil)
	}, nil, func() {
		openGroup.Set("")
		linkOpen.Set(true)
	})
	toolbar := composeChipStrip(core.Style{Padding: core.Symmetric(6, 12), Gap: 4, AlignItems: core.AlignCenter},
		group("标题", format{"一级标题", "toggleHeading", "heading", richeditor.Attrs{"level": 1}},
			format{"二级标题", "toggleHeading", "heading", richeditor.Attrs{"level": 2}},
			format{"三级标题", "toggleHeading", "heading", richeditor.Attrs{"level": 3}}),
		control(format{"粗体", "toggleBold", "bold", nil}), control(format{"斜体", "toggleItalic", "italic", nil}),
		control(format{"删除线", "toggleStrike", "strike", nil}), link,
		group("列表", format{"项目列表", "toggleBulletList", "bulletList", nil}, format{"编号列表", "toggleOrderedList", "orderedList", nil}, format{"任务列表", "toggleTaskList", "taskList", nil}),
		control(format{"引用", "toggleBlockquote", "blockquote", nil}),
		control(format{"行内代码", "toggleCode", "code", nil}), control(format{"代码块", "toggleCodeBlock", "codeBlock", nil}),
		control(format{"分隔线", "setHorizontalRule", "", nil}), control(format{"表格", "insertTable", "", richeditor.Attrs{"rows": 2, "cols": 2, "withHeaderRow": true}}))
	return core.Group{toolbar, sheetFor(linkOpen.Get, false, func(cx *core.Scope, _ bool, open func() bool) core.Node {
		state := editor.State()
		var currentURL string
		from, to := state.Selection.From(), state.Selection.To()
		if !source {
			t := state.Schema.Marks["link"]
			if left, right, found := richeditor.MarkRange(state.Selection.FromPos(), t); found && (state.Selection.Empty() || to <= right) {
				if mark := t.IsInSet(state.Doc.Resolve(left).NodeAfter().Marks); mark != nil {
					currentURL, _ = mark.Attrs["href"].(string)
				}
				if state.Selection.Empty() {
					from, to = left, right
				}
			}
		}
		address := core.NewSignal(cx, currentURL)
		close := func() { linkOpen.Set(false) }
		href := func() string { return strings.TrimSpace(address.Get()) }
		valid := func() bool {
			u, err := url.Parse(href())
			return err == nil && u.Host != "" && (u.Scheme == "http" || u.Scheme == "https")
		}
		return app.bottomSheet(open, close,
			sheetTextField(cx, core.Input{Label: "链接地址", Placeholder: "https://", Value: address.Get, OnChange: address.Set,
				Class: "bg-surface-container-high text-on-surface",
				Style: textStyle(textBody, 400).Merge(core.Style{Height: core.Pt(48), Padding: core.Symmetric(0, 12), CornerRadius: 12})}),
			filledButton("应用链接", valid, func() {
				state := editor.State()
				if source {
					text := state.Doc.TextBetween(state.Selection.From(), state.Selection.To(), "\n", "")
					if text == "" {
						text = href()
					}
					text = strings.NewReplacer("\\", "\\\\", "[", "\\[", "]", "\\]", "\n", " ").Replace(text)
					replaceMarkdownSelection(editor, "["+text+"](<"+strings.ReplaceAll(href(), ">", "%3E")+">)")
				} else if from == to {
					mark := state.Schema.Marks["link"].Create(richeditor.Attrs{"href": href()})
					editor.Dispatch(state.Tr().ReplaceSelectionWith(state.Schema.Text(href(), mark), false))
				} else {
					editor.Dispatch(state.Tr().AddMark(from, to, state.Schema.Marks["link"].Create(richeditor.Attrs{"href": href()})))
				}
				cx.DismissKeyboard()
				close()
			}),
			core.Show{When: func() bool { return currentURL != "" }, Then: func(*core.Scope) core.Node {
				return listItem(&symbols.Link, "移除链接", nil, func() {
					editor.Dispatch(editor.State().Tr().RemoveMark(from, to, nil, editor.State().Schema.Marks["link"]))
					close()
				})
			}})
	})}
}

var (
	// Telegram-style Liquid Glass popover springs: gentle ~2.9% elastic settle on
	// open (response ~0.34s, ζ ≈ 0.75) and crisp critically-damped retract on close.
	formatPopoverOpenSpring  = core.SpringConfig{Stiffness: 350, Damping: 28, Mass: 1}
	formatPopoverCloseSpring = core.SpringConfig{Stiffness: 560, Damping: 44, Mass: 1}
)

// formatPopoverChipMotion computes each chip's outward fan-out offset and stagger
// delay relative to the trigger center so options blossom smoothly from the button.
func formatPopoverChipMotion(index, count int, pivotX, popupWidth float64) (tuckX, liftY, delay float64) {
	if count <= 0 || popupWidth <= 0 {
		return 0, 0, 0
	}
	chipX := (float64(index) + 0.5) / float64(count) * popupWidth
	delta := pivotX - chipX
	tuckX = min(28, max(-28, delta*0.24))
	dist := min(1, math.Abs(delta)/popupWidth)
	liftY = dist * 6
	delay = dist * 0.16
	return tuckX, liftY, delay
}

func formatGroupPopover(cx *core.Scope, title string, trigger core.View, open func() bool, setOpen func(bool), items []core.Node) core.Node {
	anchor, panel := new(core.Ref), new(core.Ref)
	shown := core.NewSignal(cx, false)
	position := core.NewSignal(cx, core.OverlayPosition{})
	progress := core.NewAnimatedValue(cx, 0)
	iosGlass := isIOSGlass(cx)
	minAlpha := 0.0
	if iosGlass {
		// UIKit needs positive opacity when mounting a glass button.
		minAlpha = 0.08
	}

	var run *core.AnimationRun
	stopRun := func() {
		if run != nil {
			run.Stop()
			run = nil
		}
	}
	cx.Cleanup(stopRun)

	startOpen := func() {
		stopRun()
		if core.Untracked(cx, cx.Env().ReduceMotion) {
			progress.Set(1)
			return
		}
		noteFrameActivity()
		run = cx.StartAnimation(core.Spring(progress, 1, formatPopoverOpenSpring), nil)
	}
	startClose := func() {
		stopRun()
		if core.Untracked(cx, cx.Env().ReduceMotion) || position.GetUntracked().Bounds.Size.Width == 0 {
			progress.Set(0)
			shown.Set(false)
			position.Set(core.OverlayPosition{})
			return
		}
		noteFrameActivity()
		run = cx.StartAnimation(core.Spring(progress, 0, formatPopoverCloseSpring), func(finished bool) {
			if finished && !core.Untracked(cx, open) {
				shown.Set(false)
				position.Set(core.OverlayPosition{})
			}
		})
	}

	var wasOpen bool
	cx.Effect(func() {
		is := open()
		if is == wasOpen {
			return
		}
		wasOpen = is
		cx.Untrack(func() {
			if is {
				if shown.GetUntracked() {
					// Re-opened mid-close: reverse smoothly from current spring pose.
					startOpen()
					return
				}
				progress.Set(0)
				position.Set(core.OverlayPosition{})
				shown.Set(true)
				return
			}
			if panel.HoldsFocus() {
				anchor.Focus()
			}
			if shown.GetUntracked() {
				startClose()
			}
		})
	})

	outerScale := core.Interpolate(progress, core.Interpolation{
		Input: []float64{0, 1}, Output: []float64{0.34, 1}, Extrapolate: core.ExtrapolateExtend,
	})
	outerLift := core.Interpolate(progress, core.Interpolation{
		Input: []float64{0, 1}, Output: []float64{10, 0}, Extrapolate: core.ExtrapolateExtend,
	})
	outerOpacity := core.Interpolate(progress, core.Interpolation{
		Input: []float64{0, 0.35, 1}, Output: []float64{minAlpha, 1, 1}, Extrapolate: core.ExtrapolateClamp,
	})

	close := func() { setOpen(false) }
	triggerWrap := core.View{
		Ref: anchor, Role: core.RoleButton, Label: title,
		Expanded: open, ShowsExpanded: true,
		OnPress:  func(core.PressEvent) { setOpen(!core.Untracked(cx, open)) },
		Children: []core.Node{trigger},
	}

	return core.Group{
		triggerWrap,
		core.Show{When: shown.Get, Then: func(cx *core.Scope) core.Node {
			type popoverPivot struct{ pivotX, width int }
			pivot := core.NewMemo(cx, func() popoverPivot {
				p := position.Get()
				if p.Bounds.Size.Width <= 0 || cx.Env().ReduceMotion() {
					return popoverPivot{}
				}
				px := float64(p.Anchor.Origin.X + p.Anchor.Size.Width/2 - p.Bounds.Origin.X)
				return popoverPivot{pivotX: int(math.Round(px)), width: int(math.Round(float64(p.Bounds.Size.Width)))}
			})
			animatedItems := make([]core.Node, len(items))
			for i, item := range items {
				i := i
				chipMotion := core.NewMemoFunc(cx, func() *core.AnimatedStyle {
					pv := pivot.Get()
					if pv.width <= 0 {
						return nil
					}
					tuckX, liftY, delay := formatPopoverChipMotion(i, len(items), float64(pv.pivotX), float64(pv.width))
					tx := core.Interpolate(progress, core.Interpolation{
						Input: []float64{0, 1}, Output: []float64{tuckX, 0}, Extrapolate: core.ExtrapolateExtend,
					})
					ty := core.Interpolate(progress, core.Interpolation{
						Input: []float64{0, 1}, Output: []float64{liftY, 0}, Extrapolate: core.ExtrapolateExtend,
					})
					var scale core.AnimatedNode
					if delay < 0.01 {
						scale = core.Interpolate(progress, core.Interpolation{
							Input: []float64{0, 0.84, 1}, Output: []float64{0.92, 1, 1},
							ExtrapolateLeft: core.ExtrapolateClamp, ExtrapolateRight: core.ExtrapolateExtend,
						})
					} else {
						scale = core.Interpolate(progress, core.Interpolation{
							Input: []float64{0, delay, 1}, Output: []float64{0.84, 0.84, 1},
							ExtrapolateLeft: core.ExtrapolateClamp, ExtrapolateRight: core.ExtrapolateExtend,
						})
					}
					return &core.AnimatedStyle{TranslateX: tx, TranslateY: ty, Scale: scale}
				}, func(a, b *core.AnimatedStyle) bool { return false })
				animatedItems[i] = core.View{
					StyleFunc: func() core.Style {
						if m := chipMotion.Get(); m != nil {
							return core.Style{Animated: m}
						}
						return core.Style{}
					},
					Children: []core.Node{item},
				}
			}

			popup := core.Overlay{
				Anchor: anchor, AnchorContent: true, Placement: core.PlaceTop, Align: core.AlignStart,
				Offset: 8, Margin: 8, Role: core.RoleDialog, Ref: panel,
				OnCancel: close,
				OnPosition: func(p core.OverlayPosition) {
					first := position.GetUntracked().Bounds.Size.Width == 0
					position.Set(p)
					if first && core.Untracked(cx, open) {
						startOpen()
					}
				},
				Style: core.Style{Direction: core.Row, Wrap: core.Wrap, Gap: 4},
				StyleFunc: func() core.Style {
					p := position.Get()
					if p.Bounds.Size.Width == 0 {
						return core.Style{
							Opacity:       core.Alpha(float32(minAlpha)),
							Transform:     core.Transform{Scale: 0.001},
							PointerEvents: core.PointerEventsNone,
						}
					}
					s := core.Style{TransformOrigin: core.ObjectPosition{
						X: core.PositionAxis{Offset: core.Pt(p.Anchor.Origin.X + p.Anchor.Size.Width/2 - p.Bounds.Origin.X)},
						Y: core.PositionAxis{Offset: core.Pt(p.Anchor.Origin.Y + p.Anchor.Size.Height/2 - p.Bounds.Origin.Y)},
					}}
					if !open() {
						s.PointerEvents = core.PointerEventsNone
					}
					if !cx.Env().ReduceMotion() {
						s.Animated = &core.AnimatedStyle{
							Scale:      outerScale,
							TranslateY: outerLift,
							Opacity:    outerOpacity,
						}
					}
					return s
				},
				Children: animatedItems,
			}
			if core.Untracked(cx, cx.Env().Desktop) {
				popup.OnPressOutside = func(core.Point) { close() }
				return popup
			}
			// Transparent backdrop takes outside taps on touch screens; removed as
			// soon as closing starts so taps pass through immediately.
			return core.Group{
				core.Show{When: open, Then: func(*core.Scope) core.Node {
					return core.Overlay{
						Style:    fillAbs,
						Children: []core.Node{core.View{Style: fill, NoFocus: true, OnPress: func(core.PressEvent) { close() }}},
					}
				}},
				popup,
			}
		}},
	}
}

// Leave a writable paragraph after the rule, joining the rest of the
// current paragraph to it when the insertion splits a line.
func insertArticleRule(state *richeditor.State, dispatch func(*richeditor.Transaction)) bool {
	rule := state.Schema.Nodes["horizontalRule"].Create(nil, nil, nil)
	para := state.Schema.Nodes["paragraph"].Create(nil, nil, nil)
	tr := state.Tr().ReplaceSelection(richeditor.NewSlice(richeditor.FragmentFrom(rule, para), 0, 1))
	if tr.Err != nil || !tr.DocChanged() {
		return false
	}
	if dispatch != nil {
		dispatch(tr.ScrollIntoView())
	}
	return true
}

func replaceMarkdownSelection(editor *richeditor.Session, text string) {
	state := editor.State()
	editor.Dispatch(state.Tr().ReplaceSelection(richeditor.MaxOpen(markdownParagraphs(state.Schema, text), false)).ScrollIntoView())
}

func applyMarkdownFormat(editor *richeditor.Session, command string, attrs richeditor.Attrs) {
	state := editor.State()
	selection := state.Selection
	if _, all := selection.(*richeditor.AllSelection); all {
		selection = richeditor.TextSelectionAt(state.Doc, 1, state.Doc.Content.Size-1)
	}
	selected := state.Doc.TextBetween(selection.From(), selection.To(), "\n", "")
	inline := map[string]string{"toggleBold": "**", "toggleItalic": "*", "toggleStrike": "~~", "toggleCode": "`"}
	if marker := inline[command]; marker != "" {
		if selection.Empty() {
			before, after := selection.FromPos().NodeBefore(), selection.FromPos().NodeAfter()
			if before != nil && after != nil && strings.HasSuffix(before.Text, marker) && strings.HasPrefix(after.Text, marker) &&
				!strings.HasSuffix(before.Text, marker+marker[:1]) && !strings.HasPrefix(after.Text, marker+marker[:1]) {
				tr := state.Tr()
				tr.Delete(selection.From()-len(marker), selection.To()+len(marker))
				editor.Dispatch(tr.ScrollIntoView())
				return
			}
			tr := state.Tr().InsertText(marker+marker, selection.From(), selection.To())
			at := selection.From() + len(marker)
			tr.SetSelection(richeditor.TextSelectionAt(tr.Doc, at, at))
			editor.Dispatch(tr.ScrollIntoView())
			return
		}
		lines := strings.Split(selected, "\n")
		unwrap := true
		for _, line := range lines {
			v := strings.TrimSpace(line)
			if _, wrapped := unwrapMarkdownInline(v, marker); v != "" && !wrapped {
				unwrap = false
				break
			}
		}
		for i, line := range lines {
			content := strings.TrimSpace(line)
			if content == "" {
				continue
			}
			wrapped := marker + content + marker
			if command == "toggleCode" && strings.Contains(content, "`") {
				fence := markdownFence(content, '`', 1)
				wrapped = fence + " " + content + " " + fence
			}
			if unwrap {
				wrapped, _ = unwrapMarkdownInline(content, marker)
			}
			lines[i] = strings.Replace(line, content, wrapped, 1)
		}
		tr := state.Tr().SetSelection(selection).ReplaceSelection(richeditor.MaxOpen(markdownParagraphs(state.Schema, strings.Join(lines, "\n")), false))
		tr.SetSelection(richeditor.TextSelectionAt(tr.Doc, selection.From(), tr.Selection().To()))
		editor.Dispatch(tr.ScrollIntoView())
		return
	}
	switch command {
	case "setHorizontalRule":
		replaceMarkdownSelection(editor, "\n\n---\n\n")
	case "toggleCodeBlock":
		fence := markdownFence(selected, '`', 3)
		tr := state.Tr().SetSelection(selection)
		tr.ReplaceSelection(richeditor.MaxOpen(markdownParagraphs(state.Schema, "\n\n"+fence+"\n"+selected+"\n"+fence+"\n\n"), false))
		at := selection.From() + 6 + len(fence)
		tr.SetSelection(richeditor.TextSelectionAt(tr.Doc, at, at))
		editor.Dispatch(tr.ScrollIntoView())
	case "insertTable":
		replaceMarkdownSelection(editor, "\n\n| 表头 | 表头 |\n| --- | --- |\n|  |  |\n\n")
	default:
		start, end := selection.FromPos(), selection.ToPos()
		from, to := start.Start(start.Depth), end.End(end.Depth)
		if end.Pos == end.Start(end.Depth) && end.Pos > start.Pos {
			to = end.Before(end.Depth) - 1
		}
		lines := strings.Split(state.Doc.TextBetween(from, to, "\n", ""), "\n")
		prefixes := make([]string, len(lines))
		remove := true
		for i, line := range lines {
			switch command {
			case "toggleHeading":
				prefixes[i] = strings.Repeat("#", attrs["level"].(int)) + " "
			case "toggleBlockquote":
				prefixes[i] = "> "
			case "toggleBulletList":
				prefixes[i] = "- "
			case "toggleTaskList":
				prefixes[i] = "- [ ] "
			case "toggleOrderedList":
				prefixes[i] = strconv.Itoa(i+1) + ". "
			default:
				return
			}
			remove = remove && strings.HasPrefix(line, prefixes[i])
		}
		// Change the prefixes in place so positions inside the selected lines,
		// including inline attachments, map through the transaction.
		tr := state.Tr()
		pos := from
		for i, line := range lines {
			prefix, old := prefixes[i], ""
			if remove {
				prefix, old = "", prefix
			} else if command == "toggleHeading" {
				trimmed := strings.TrimLeft(line, "#")
				if n := len(line) - len(trimmed); n > 0 && n <= 6 && strings.HasPrefix(trimmed, " ") {
					old = line[:n+1]
				}
			}
			at := tr.Mapping.Map(pos, 1)
			tr.InsertText(prefix, at, at+len(old))
			if i+1 < len(lines) {
				pos = state.Doc.Resolve(pos).After(1) + 1
			}
		}
		tr.SetSelection(selection.Map(tr.Doc, tr.Mapping))
		editor.Dispatch(tr.ScrollIntoView())
	}
}

func unwrapMarkdownInline(s, marker string) (string, bool) {
	ch := marker[:1]
	left := len(s) - len(strings.TrimLeft(s, ch))
	right := len(s) - len(strings.TrimRight(s, ch))
	n := min(left, right)
	width := len(marker)
	switch marker {
	case "`":
		if n == 0 || left != right {
			return "", false
		}
		width = n
	case "*", "**":
		if n != width && n != 3 {
			return "", false
		}
	}
	if n < width || len(s) <= 2*width {
		return "", false
	}
	inner := s[width : len(s)-width]
	if marker == "`" {
		if strings.Contains(inner, strings.Repeat("`", width)) {
			return "", false
		}
		if strings.HasPrefix(inner, " ") && strings.HasSuffix(inner, " ") && strings.Trim(inner, " ") != "" {
			inner = inner[1 : len(inner)-1]
		}
	}
	return inner, true
}

func markdownFence(text string, marker byte, minimum int) string {
	length, run := minimum, 0
	for i := range len(text) {
		if text[i] == marker {
			run++
			length = max(length, run+1)
		} else {
			run = 0
		}
	}
	return strings.Repeat(string(marker), length)
}

func (a *articleComposer) preview(cx *core.Scope) core.Node {
	const published, bodyOnly, markdown = "发布预览", "正文预览", "正文源码"
	mode := core.NewSignal(cx, published)
	parts, err := a.parts()
	source := a.sourceText()
	var richHTML string
	if !a.markdown.GetUntracked() && a.modeDoc != a.editor.State().Doc {
		doc := a.editor.State().Doc
		source = writeArticleMarkdown(articleExportDoc(doc))
		if err != nil {
			richHTML = richeditor.WriteHTML(doc)
		}
	}
	tab := func(name string) core.View {
		return radioChip(name, func() bool { return mode.Get() == name }, nil, func() { mode.Set(name) })
	}
	// The preview lays the article out as wide as a post's page shows it.
	lane := core.Style{Width: core.Pct(100), MaxWidth: core.Pt(readingWidth(cx)), AlignSelf: core.AlignCenter}
	return column(fill, "",
		core.Show{When: a.markdownTools.Get, Then: func(*core.Scope) core.Node {
			return row(lane.Merge(core.Style{Padding: core.Symmetric(4, 16), Gap: 4}), "", tab(published), tab(bodyOnly), tab(markdown))
		}},
		core.Dynamic(func(cx *core.Scope) core.Node {
			var body core.Node
			selected := mode.Get()
			switch selected {
			case markdown:
				body = core.Text{Content: source, Selectable: core.SelectableOn, Class: "text-on-surface",
					Style: textStyle(textSecondary, 400).Merge(core.Style{FontFamily: core.FontMonospace})}
			case published, bodyOnly:
				if err == nil {
					body = a.previewBody(cx, parts, selected == published)
				} else if selected == published {
					body = statusBlock("发布预览不可用", err.Error(), "", nil)
				} else {
					body = a.renderedPreview(cx, source, richHTML)
				}
			}
			return core.Scroll{Style: fill, Children: []core.Node{column(lane.Merge(core.Style{Padding: core.All(16)}), "", body)}}
		}))
}

func (a *articleComposer) previewBody(cx *core.Scope, parts []articlePart, withHeader bool) core.Node {
	app := a.app
	var nodes []core.Node
	if withHeader {
		if cover := a.cover.GetUntracked(); cover != nil {
			nodes = append(nodes, core.View{Role: core.RoleImage, Label: "图文封面",
				Style:    core.Style{Margin: core.Symmetric(0, -16), AspectRatio: articleCoverRatio, Overflow: core.Hidden},
				Children: []core.Node{app.composerPicture(cx, *cover, core.Cover, fillAbs)}})
		}
		if title := a.title.GetUntracked(); title != "" {
			st := textStyle(textTitle, 500)
			st.LineHeight = zoomed(31)
			nodes = append(nodes, core.Text{Content: title, Style: st, Class: "text-on-surface"})
		}
	}
	var feed backend.Feed
	var images []viewerImage
	for _, part := range parts {
		if part.image == "" {
			feed.Blocks = append(feed.Blocks, backend.Block{Kind: backend.BlockText, Text: part.text, Markup: html.EscapeString(part.text)})
			continue
		}
		item := draftPicture(a.photos[part.image])
		images = append(images, item)
		feed.Blocks = append(feed.Blocks, backend.Block{Kind: backend.BlockImage, Image: item.Image, Caption: part.caption})
	}
	nodes = append(nodes, app.renderArticleBlocks(cx, feed.Blocks, preparePostDocuments(feed).parts, func() bool { return true }, images, func(i int) { app.openViewer(images, i) }))
	return column(core.Style{Gap: 16}, "", nodes...)
}

func (a *articleComposer) renderedPreview(cx *core.Scope, source, markup string) core.Node {
	if markup == "" {
		var rendered bytes.Buffer
		_ = articleMarkdown.Convert([]byte(source), &rendered)
		markup = rendered.String()
	}
	styles := core.NewMemoFunc(cx, func() textview.Styles { return postDocumentStyles(cx) }, nil)
	return textview.TextView{
		Document: textview.ParseHTML(markup, postEmoji), Highlighter: highlight.New(cx), Selectable: true,
		Classes: postDocumentClasses, StyleOf: func(part textview.Part) core.Style { return styles.Get()[part] },
		CustomSpan: postEmojiSpan,
		RenderImage: func(cx *core.Scope, image textview.Image) core.Node {
			frame := core.Style{Width: core.Pct(100), Height: core.Pt(180)}
			if id := localArticleImage(image.Src); id != "" {
				return a.app.composerPicture(cx, a.photos[id], core.Contain, frame)
			}
			if src := postImageURL(image.Src); src != "" {
				return a.app.picOf(cx, src, core.Contain, "", frame)
			}
			return label(image.Alt, textCaption, 400, "text-on-surface-variant")
		},
	}
}
