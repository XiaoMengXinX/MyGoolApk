package app

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/base/richeditor"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestArticleImportsMarkdownAndPreviewsIt(t *testing.T) {
	app, _ := newEditorTestApp(t)
	file := filepath.Join(t.TempDir(), "sample.md")
	if err := os.WriteFile(file, []byte("\uFEFF**111111**\r\n\r\n# aaaaa\r\n\r\n## 文件标题\r\n\r\n### 小节\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	app.PickFiles = func(_ nsgotest.FilePick) []core.File { return []core.File{{Name: "sample.md", Path: file}} }
	app.Press("role:button 发帖")
	app.Press("role:menuitem 写图文")
	app.WaitFor("text:发布图文", time.Second)
	app.Press("role:button 编辑选项")
	app.Press("role:menuitem 导入Markdown文件")
	app.WaitFor("text:## 文件标题", time.Second)
	app.Press("role:button 预览")
	checkTypography := func() {
		t.Helper()
		for _, line := range []struct {
			text         string
			size, height core.Points
		}{{"111111", 16, 27}, {"aaaaa", 28, 36}, {"文件标题", 25, 32}, {"小节", 22, 28}} {
			style := app.SpanStyle("role:dialog >> text:" + line.text)
			if style.Font.Size != line.size || style.LineHeight != line.height {
				t.Errorf("%q rendered at %v/%v, want %v/%v", line.text, style.Font.Size, style.LineHeight, line.size, line.height)
			}
		}
	}
	checkTypography()
	app.Press("role:radio 正文源码")
	app.Find("role:dialog >> text:## 文件标题")
	app.Press("role:radio 正文预览")
	checkTypography()
	app.Press("label:图文预览 >> role:button 返回")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/markdown")
		_, _ = io.WriteString(w, "## 链接标题\n\n链接正文")
	}))
	defer server.Close()
	app.Press("role:button 编辑选项")
	app.Press("role:menuitem 从Markdown链接导入")
	app.Type("role:textbox Markdown文件链接", server.URL)
	app.Press("role:dialog >> role:button 导入")
	app.WaitFor("text:## 链接标题", 3*time.Second)
}

func TestMarkdownLinkImportPreservesParagraphs(t *testing.T) {
	const input = "## Other\n\n\nMore\n\n"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/markdown")
		_, _ = io.WriteString(w, input)
	}))
	defer server.Close()
	got, err := fetchMarkdownImport(t.Context(), server.URL)
	if err != nil || got != input {
		t.Fatalf("download = %q, %v", got, err)
	}
	composer := articleComposer{source: newChatEditor()}
	composer.setSource("现有正文")
	state := composer.source.State()
	tr := state.Tr().SetSelection(richeditor.SelectionAtEnd(state.Doc))
	tr.ReplaceSelection(richeditor.MaxOpen(markdownParagraphs(state.Schema, "\n\n"+got), false))
	composer.source.Dispatch(tr)
	if got := composer.sourceText(); got != "现有正文\n\n"+input {
		t.Fatalf("appended source = %q", got)
	}
}

func TestArticleSourcePasteKeepsMarkdown(t *testing.T) {
	const text = "# 标题\n\n**正文**  \n\n```go\n\tprintln(1)\n```\n\n"
	for _, html := range []string{"", "<h1>标题</h1><p><strong>正文</strong></p>"} {
		composer := articleComposer{source: newArticleSourceEditor()}
		composer.source.Paste(strings.ReplaceAll(text, "\n", "\r\n"), html)
		if got := composer.sourceText(); got != text {
			t.Fatalf("source after paste = %q, want %q", got, text)
		}
		if !composer.source.Run(richeditor.Undo) || composer.sourceText() != "" {
			t.Fatal("undo did not remove the pasted text")
		}
	}
}

func TestArticleSourceClipboard(t *testing.T) {
	for _, tc := range []struct {
		name, before, selected, after string
		touch                         bool
	}{
		{name: "keyboard/select-all", selected: "# 标题\n正文"},
		{name: "keyboard/partial", before: "前", selected: "🙂文\n**后", after: "文**"},
		{name: "keyboard/only-line-breaks", before: "甲", selected: "\n\n\n", after: "乙"},
		{name: "keyboard/single-line", before: "甲\n", selected: "🙂", after: "乙"},
		{name: "touch/select-all-with-blank-lines", selected: "\nalpha\n\nomega\n", touch: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			text := tc.before + tc.selected + tc.after
			env := core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}
			if tc.touch {
				env = core.Environment{OS: core.OSAndroid, Idiom: core.IdiomPhone}
			}
			var article *articleComposer
			app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
				cx.SetTheme(newTheme())
				article = newArticleComposer(&App{cx: cx}, cx)
				article.setSource(text)
				field := article.field(article.source)
				field.AutoFocus = true
				return field
			}, nsgotest.Environment(env))
			if !tc.touch {
				if tc.before == "" && tc.after == "" {
					app.Key("mod+a")
				} else {
					state := article.source.State()
					from := markdownCursorAt(state.Doc, len(tc.before))
					to := markdownCursorAt(state.Doc, len(tc.before)+len(tc.selected))
					article.source.Dispatch(state.Tr().SetSelection(richeditor.TextSelectionAt(state.Doc, from, to)))
				}
			}
			for _, action := range []core.EditAction{core.EditCopy, core.EditCut} {
				app.Clipboard = "sentinel"
				if tc.touch {
					app.LongPress("text:alpha")
					app.ChooseEditAction(core.EditSelectAll)
					app.ChooseEditAction(action)
				} else if action == core.EditCopy {
					app.Key("mod+c")
				} else {
					app.Key("mod+x")
				}
				if got := app.Clipboard; got != tc.selected {
					t.Errorf("action %v copied %q, want %q", action, got, tc.selected)
				}
				want := text
				if action == core.EditCut {
					want = tc.before + tc.after
				}
				if got := article.sourceText(); got != want {
					t.Fatalf("action %v left %q, want %q", action, got, want)
				}
			}
		})
	}
}

func TestArticlePasteRestoresEmojiAndPreservesCode(t *testing.T) {
	const token = "[qqdoge]"
	nsgotest.Start(t, func(cx *core.Scope) core.Node {
		article := newArticleComposer(&App{cx: cx}, cx)
		// Exercise the clipboard format emitted when copying an emoji from a composer.
		chat := newChatEditor()
		chat.Paste("中文 < "+token+token+" [unknown]", "")
		state := chat.State()
		chat.Dispatch(state.Tr().SetSelection(richeditor.NewAllSelection(state.Doc)))
		plain, html := chat.Copy()
		if plain != "中文 < "+token+token+" [unknown]" {
			t.Fatalf("copied text = %q", plain)
		}
		article.editor.Paste(plain, html)
		doc := article.editor.State().Doc
		if block := doc.FirstChild(); block.ChildCount() != 4 || block.Child(1).Type.Name != "emoji" ||
			block.Child(2).Type.Name != "emoji" || block.LastChild().Text != " [unknown]" {
			t.Fatalf("rich paste did not restore the two emoji: %s", doc)
		}

		source := token + " **" + token + "** `" + token + "`\n\n```text\n" + token + "\n```"
		article.source.Paste(source, "")
		if got := article.sourceText(); got != source {
			t.Fatalf("source paste = %q, want %q", got, source)
		}
		if err := article.changeMode(false); err != nil {
			t.Fatal(err)
		}
		doc = article.editor.State().Doc
		block := doc.FirstChild()
		if block.Child(0).Type.Name != "emoji" || block.Child(2).Type.Name != "emoji" ||
			len(block.Child(2).Marks) != 1 || block.Child(2).Marks[0].Type.Name != "bold" ||
			!block.LastChild().IsText() || block.LastChild().Text != token ||
			doc.Child(1).Type.Name != "codeBlock" || doc.Child(1).TextContent() != token {
			t.Fatalf("visual conversion lost formatting or changed the code: %s", doc)
		}
		state = article.editor.State()
		end := block.NodeSize() + 1 + doc.Child(1).Content.Size
		article.editor.Dispatch(state.Tr().SetSelection(richeditor.TextSelectionAt(doc, end, end)))
		article.editor.Paste(token, "")
		if got := article.editor.State().Doc.Child(1).TextContent(); got != token+token {
			t.Fatalf("code paste = %q", got)
		}
		return core.View{}
	})
}

func TestArticleBackspaceLeavesAnEmptyListItem(t *testing.T) {
	for _, prefix := range []string{"- ", "1. ", "- [x] "} {
		t.Run(prefix, func(t *testing.T) {
			nsgotest.Start(t, func(cx *core.Scope) core.Node {
				editor := newArticleComposer(&App{cx: cx}, cx).editor
				state := editor.State()
				doc, err := richeditor.ParseMarkdown(state.Schema, prefix+"前文")
				if err != nil {
					t.Fatal(err)
				}
				tr := state.Tr().Replace(0, state.Doc.Content.Size, richeditor.NewSlice(doc.Content, 0, 0))
				editor.Dispatch(tr.SetSelection(richeditor.SelectionAtEnd(tr.Doc)))
				editor.HandleKey("Enter")
				editor.HandleKey("Backspace")
				if sel := editor.State().Selection.HeadPos(); sel.Depth != 1 || sel.Parent().Content.Size != 0 {
					t.Fatal("first Backspace did not lift the empty item out of the list")
				}
				editor.HandleKey("Backspace")
				state = editor.State()
				if list := state.Doc.FirstChild(); list.ChildCount() != 1 || state.Selection.HeadPos().Parent().TextContent() != "前文" {
					t.Fatalf("second Backspace did not return to the previous item: %s", state.Doc)
				}
				editor.HandleKey("Backspace")
				if got := editor.State().Doc.FirstChild().TextContent(); got != "前" {
					t.Fatalf("third Backspace left %q", got)
				}
				return core.Group{}
			})
		})
	}
}

func TestIPhoneComposerDragsTheCaretAcrossWords(t *testing.T) {
	var editor *richeditor.Session
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		cx.SetTheme(newTheme())
		editor = newPostTextEditor()
		editor.TypeText("alpha beta gamma", nil)
		editor.MoveChar(-1, false)
		field := emojiEditorView(editor, "正文", "", core.All(16))
		field.Ref, field.AutoFocus = new(richeditor.Ref), true
		field.Style = core.Style{Height: core.Pt(120)}
		var viewport core.Ref
		var menu *core.Ref
		return core.Scroll{Ref: &viewport, Style: fill, Children: []core.Node{composedEditor(field, func() bool { return true }, func() *core.Ref { return &viewport }, &menu)}}
	}, nsgotest.Size(390, 680), nsgotest.Environment(core.Environment{OS: core.OSIOS, Idiom: core.IdiomPhone}))
	point := func(pos int) core.Point {
		r, ok := editor.CoordsAtPos(pos, 1)
		if !ok {
			t.Fatalf("no caret geometry at %d", pos)
		}
		return core.Point{X: core.Points(r.X), Y: core.Points(r.Y + r.Height/2)}
	}
	for i, target := range []int{8, 3} {
		finger := app.Touch("id:rich-editor-content", point(editor.State().Selection.Head()))
		finger.Hold(650 * time.Millisecond)
		at := point(target)
		finger.Move(at)
		if loupe := app.TextLoupe; loupe == nil || loupe.Point != at || loupe.Caret.Origin.X != at.X {
			t.Errorf("loupe = %+v, want it to follow the caret at %v", loupe, at)
		}
		if selection := editor.State().Selection; !selection.Empty() || selection.Head() != target {
			t.Fatalf("drag left selection %d–%d, want caret at %d", selection.From(), selection.To(), target)
		}
		if i == 0 {
			finger.Lift()
		} else {
			finger.Cancel()
		}
		if app.TextLoupe != nil {
			t.Error("loupe remained after the drag ended")
		}
	}
}

func TestMobileComposerSelectionExtendsAcrossCodeAndScrolls(t *testing.T) {
	for _, os := range []core.OS{core.OSIOS, core.OSAndroid} {
		t.Run(string(os), func(t *testing.T) {
			var editor *richeditor.Session
			var scroll core.Ref
			var offset core.Points
			var body richeditor.View
			app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
				cx.SetTheme(newTheme())
				article := newArticleComposer(&App{cx: cx}, cx)
				editor = article.editor
				doc, err := richeditor.ParseMarkdown(editor.State().Schema, "alpha bravo\n\n```go\nfirst code\nsecond code\n```\n\ncharlie delta\n\n"+strings.Repeat("later paragraph\n\n", 10))
				if err != nil {
					t.Fatal(err)
				}
				editor.SetContent(doc)
				body = article.field(editor)
				var editMenu *core.Ref
				field := composedEditor(body, func() bool { return true }, func() *core.Ref { return &scroll }, &editMenu)
				return core.Scroll{Ref: &scroll, TestID: "editor-viewport", Style: fill, OnScroll: func(e core.ScrollEvent) { offset = e.Offset.Y }, Children: []core.Node{field}}
			}, nsgotest.Size(390, 250), nsgotest.Environment(core.Environment{OS: os, Idiom: core.IdiomPhone}))
			app.Settle()
			point := func(pos int) core.Point {
				caret := body.Ref.PageBounds(pos)
				frame := app.Find("id:rich-editor-content").Bounds()
				return core.Point{X: caret.Origin.X - frame.Origin.X, Y: caret.Origin.Y - frame.Origin.Y + caret.Size.Height/2}
			}
			doc := editor.State().Doc
			codeStart := doc.Child(0).NodeSize() + 1
			paraStart := codeStart + doc.Child(1).NodeSize()
			start := point(codeStart + 2)
			finger := app.Touch("id:rich-editor-content", start)
			finger.Hold(650 * time.Millisecond)
			finger.Lift()
			s := editor.State().Selection
			if got := doc.TextBetween(s.From(), s.To(), "\n", ""); got != "first" {
				t.Fatalf("long press selected %q, want first", got)
			}
			end, target := point(s.To()), point(paraStart+6)
			app.Drag("id:rich-editor-selection-handle-end", core.Point{X: target.X - end.X, Y: target.Y - end.Y})
			s = editor.State().Selection
			if s.To() < paraStart+5 {
				t.Errorf("drag to paragraph selected %d–%d (%q), need %d", s.From(), s.To(), doc.TextBetween(s.From(), s.To(), "\n", ""), paraStart+5)
			}
			handle := app.Find("id:rich-editor-selection-handle-end").Bounds()
			grab := core.Point{X: handle.Size.Width / 2, Y: handle.Size.Height / 2}
			edge := app.Touch("id:rich-editor-selection-handle-end", grab)
			edge.Move(core.Point{X: grab.X, Y: 245 - handle.Origin.Y})
			edge.Hold(280 * time.Millisecond)
			if loupe := app.TextLoupe; loupe == nil || loupe.Point.Y != 245 {
				t.Errorf("loupe = %+v after scrolling %g, want finger at y=245", loupe, offset)
			}
			if caret := body.Ref.PageBounds(editor.State().Selection.To()); caret.Origin.Y >= 250 {
				t.Errorf("selection end at %v below the viewport after scrolling %g", caret, offset)
			}
			edge.Lift()
			if offset <= 0 || editor.State().Selection.To() <= s.To() {
				t.Fatal("holding the handle at the bottom did not scroll and extend the selection")
			}
			before := offset
			selected := editor.State().Selection
			frame := app.Find("id:rich-editor-content").Bounds()
			app.DragAt("id:rich-editor-content", core.Point{X: 340, Y: 210 - frame.Origin.Y}, core.Point{Y: -120})
			if !editor.State().Selection.Eq(selected) {
				t.Error("scrolling outside the handles changed the selection")
			}
			if offset <= before {
				t.Error("outer editor did not scroll after selection")
			}
		})
	}
}

func TestArticleCursorMatchesTextAcrossModes(t *testing.T) {
	const source = "# 标题\n\n重复段落\n\n- **重复段落** [链接](https://example.com)\n  - 后续🙂项目\n\n```go\nx := 1\nprintln(x)\n```\n"
	visual, err := richeditor.NewSession(richeditor.SessionConfig{Extensions: richeditor.StarterKit(richeditor.StarterOptions{})})
	if err != nil {
		t.Fatal(err)
	}
	doc, err := richeditor.ParseMarkdown(visual.State().Schema, source)
	if err != nil {
		t.Fatal(err)
	}
	visual.SetContent(doc)
	composer := articleComposer{source: newArticleSourceEditor()}
	composer.setSource(source)
	for _, part := range []struct{ before, after string }{
		{"# 标", "题"},
		{"- **重", "复段落"},
		{"后续🙂", "项目"},
		{"println(", "x)"},
	} {
		offset := strings.Index(source, part.before) + len(part.before)
		state := composer.source.State()
		pos := markdownCursorAt(state.Doc, offset)
		composer.source.Dispatch(state.Tr().SetSelection(richeditor.TextSelectionAt(state.Doc, pos, pos)))
		moveArticleCursor(composer.source, visual, false)
		cursor := visual.State().Doc.Resolve(visual.State().Selection.Head())
		if tail := cursor.Parent().TextBetween(cursor.ParentOffset, cursor.Parent().Content.Size, "", ""); !strings.HasPrefix(tail, part.after) {
			t.Errorf("after switching from %q, caret is before %q, want %q", part.before, tail, part.after)
		}
		if part.before == "- **重" && cursor.Node(1).Type.Name != "bulletList" {
			t.Fatal("caret skipped back to the first occurrence of the repeated paragraph")
		}
		moveArticleCursor(composer.source, visual, true)
		if got := composer.source.State().Selection.Head(); got != pos {
			t.Errorf("after switching back from %q, source position %d, want %d", part.before, got, pos)
		}
	}
}

func TestArticleVisualEditorMatchesPreviewTypography(t *testing.T) {
	app, _ := newEditorTestApp(t)
	app.Press("role:button 发帖")
	app.Press("role:menuitem 写图文")
	app.Press("role:radio Markdown")
	app.Type("label:Markdown正文", "# 标题对照\n\n第一段正文\n\n**第二段正文**\n\n- 第一项列表\n- 第二项列表\n\n> 引用正文")
	app.Press("role:radio 可视编辑")

	type line struct {
		frame        core.Bounds
		size, height core.Points
		weight       core.FontWeight
	}
	measure := func(scope string) []line {
		var out []line
		for _, text := range []string{"标题对照", "第一段正文", "第二段正文", "第一项列表", "第二项列表", "引用正文"} {
			match := scope + " >> text:" + text
			style := app.SpanStyle(match)
			out = append(out, line{app.FindMounted(match).Bounds(), style.Font.Size, style.LineHeight, style.Font.Weight})
		}
		return out
	}
	editor := measure("id:rich-editor-content")
	app.Press("role:button 预览")
	preview := measure("role:dialog")
	for i, got := range editor {
		want := preview[i]
		if got.size != want.size || got.height != want.height || got.weight != want.weight {
			t.Errorf("line %d editor type %v/%v/%v, preview %v/%v/%v", i, got.size, got.height, got.weight, want.size, want.height, want.weight)
		}
		if got.frame.Origin.Y-editor[0].frame.Origin.Y != want.frame.Origin.Y-preview[0].frame.Origin.Y {
			t.Errorf("line %d editor y=%v, preview y=%v (relative to heading)", i,
				got.frame.Origin.Y-editor[0].frame.Origin.Y, want.frame.Origin.Y-preview[0].frame.Origin.Y)
		}
	}
	if editor[3].frame.Origin.X <= editor[1].frame.Origin.X {
		t.Fatal("list body is missing its indent in visual editing")
	}
}

func TestArticleVisualEditorShowsTaskCheck(t *testing.T) {
	app, _ := newEditorTestApp(t)
	app.Press("role:button 发帖")
	app.Press("role:menuitem 写图文")
	app.Press("role:radio Markdown")
	app.Type("label:Markdown正文", "- [x] 已完成任务\n- [ ] 待完成任务")
	app.Press("role:radio 可视编辑")

	check := "id:article-task-check"
	first := "role:checkbox >> nth=0"
	second := "role:checkbox >> nth=1"
	if checks := app.QueryMounted(check); len(checks) != 1 {
		t.Fatalf("found %d checkmarks for one completed task", len(checks))
	}
	assertCheck := func(selector string) {
		t.Helper()
		box := app.FindMounted(selector).WindowFrame()
		mark := app.FindMounted(check).WindowFrame()
		if mark.Size != (core.Size{Width: 14, Height: 14}) || mark.Origin.X*2+mark.Size.Width != box.Origin.X*2+box.Size.Width ||
			mark.Origin.Y*2+mark.Size.Height != box.Origin.Y*2+box.Size.Height {
			t.Fatalf("checkmark at %+v, checkbox at %+v", mark, box)
		}
	}
	assertCheck(first)
	app.Press(first)
	if len(app.QueryMounted(check)) != 0 {
		t.Fatal("the checkmark remained after unchecking the task")
	}
	app.Press(second)
	assertCheck(second)
	app.Press("role:radio Markdown")
	app.FindMounted("text:- [ ] 已完成任务")
	app.FindMounted("text:- [x] 待完成任务")
}

func TestMarkdownFormatWrapsSelectedLines(t *testing.T) {
	composer := articleComposer{source: newChatEditor()}
	composer.setSource("第一行\n\n第二行")
	state := composer.source.State()
	composer.source.Dispatch(state.Tr().SetSelection(richeditor.NewAllSelection(state.Doc)))
	applyMarkdownFormat(composer.source, "toggleBold", nil)
	if got := composer.sourceText(); got != "**第一行**\n\n**第二行**" {
		t.Fatalf("formatted source = %q", got)
	}
	applyMarkdownFormat(composer.source, "toggleBold", nil)
	if got := composer.sourceText(); got != "第一行\n\n第二行" {
		t.Fatalf("toggle off = %q", got)
	}
	state = composer.source.State()
	composer.source.Dispatch(state.Tr().SetSelection(richeditor.SelectionAtEnd(state.Doc)))
	applyMarkdownFormat(composer.source, "toggleCodeBlock", nil)
	if !strings.Contains(composer.sourceText(), "\n\n```\n\n```\n\n") {
		t.Fatalf("source after code shortcut = %q", composer.sourceText())
	}
}

func TestMarkdownFormatToggleAndHistory(t *testing.T) {
	for _, tc := range []struct{ text, command, formatted string }{
		{"a`b", "toggleCode", "`` a`b ``"},
		{"**加粗**", "toggleItalic", "***加粗***"},
		{"第一行🙂\n第二行", "toggleOrderedList", "1. 第一行🙂\n2. 第二行"},
	} {
		t.Run(tc.command, func(t *testing.T) {
			a := articleComposer{source: newPostTextEditor()}
			a.setSource(tc.text)
			e := a.source
			state := e.State()
			e.Dispatch(state.Tr().SetSelection(richeditor.NewAllSelection(state.Doc)))
			applyMarkdownFormat(e, tc.command, nil)
			if got := a.sourceText(); got != tc.formatted {
				t.Fatalf("first click: %q", got)
			}
			if !e.Run(richeditor.Undo) || a.sourceText() != tc.text {
				t.Fatalf("undo: %q", a.sourceText())
			}
			if !e.Run(richeditor.Redo) || a.sourceText() != tc.formatted {
				t.Fatalf("redo: %q", a.sourceText())
			}
			applyMarkdownFormat(e, tc.command, nil)
			if got := a.sourceText(); got != tc.text {
				t.Fatalf("second click: %q", got)
			}
		})
	}
}

func TestArticleHeadingOptionsFloatWithoutMovingTheToolbar(t *testing.T) {
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		cx.SetTheme(newTheme())
		a := newArticleComposer(&App{cx: cx}, cx)
		return column(fill, "", core.View{Style: fill}, a.formatBar(cx, a.app))
	}, nsgotest.Environment(core.Environment{OS: core.OSAndroid, Idiom: core.IdiomPhone}), nsgotest.Size(360, 760))
	const heading = "role:button /^标题$/"
	before := app.Find(heading).WindowFrame()
	app.Press(heading)
	options := app.Find("role:button 二级标题").WindowFrame()
	if options.Origin.Y+options.Size.Height > before.Origin.Y || app.Find(heading).WindowFrame() != before {
		t.Fatalf("heading options should float above the toolbar: options %+v, toolbar %+v", options, before)
	}
	app.Press("role:button 二级标题")
	app.FastForward(time.Second)
	if app.Exists("role:button 二级标题") {
		t.Fatal("submenu remained visible after selecting a heading")
	}
}

func TestArticleListOptionsAlignWithTheirTrigger(t *testing.T) {
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		cx.SetTheme(newTheme())
		a := newArticleComposer(&App{cx: cx}, cx)
		return column(fill, "", core.View{Style: fill}, a.formatBar(cx, a.app))
	}, nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}), nsgotest.Size(760, 760))
	const list = "role:button /^列表$/"
	before := app.Find(list).WindowFrame()
	app.Press(list)
	trigger := app.Find(list).WindowFrame()
	first := app.Find("role:button 项目列表").WindowFrame()
	if first.Origin.X != trigger.Origin.X || first.Origin.Y >= trigger.Origin.Y {
		t.Errorf("list options frame %+v should start above the list trigger %+v", first, trigger)
	}
	if trigger != before {
		t.Errorf("opening list options moved the toolbar from %+v to %+v", before, trigger)
	}
}

func TestArticleFormatPopoverChipMotionFansOutFromTrigger(t *testing.T) {
	// Left-anchored trigger (e.g. 标题): nearest chip stays near trigger, outer chips tuck left and stagger slightly.
	tuck0, lift0, delay0 := formatPopoverChipMotion(0, 3, 28, 240)
	tuck1, lift1, delay1 := formatPopoverChipMotion(1, 3, 28, 240)
	tuck2, lift2, delay2 := formatPopoverChipMotion(2, 3, 28, 240)
	if !(tuck2 < tuck1 && tuck1 < tuck0) {
		t.Fatalf("expected outer chips to tuck progressively toward left trigger, got tuck=%.2f, %.2f, %.2f", tuck0, tuck1, tuck2)
	}
	if !(delay0 < delay1 && delay1 < delay2) || !(lift0 < lift1 && lift1 < lift2) {
		t.Fatalf("expected progressive stagger from left trigger, got delay=(%.3f,%.3f,%.3f) lift=(%.2f,%.2f,%.2f)",
			delay0, delay1, delay2, lift0, lift1, lift2)
	}

	// Right-shifted popover (trigger near right end): chips on the left tuck right (+), right chip stays near trigger.
	rtuck0, _, _ := formatPopoverChipMotion(0, 3, 210, 240)
	rtuck2, _, _ := formatPopoverChipMotion(2, 3, 210, 240)
	if rtuck0 <= 0 || rtuck0 <= rtuck2 {
		t.Fatalf("expected left chip to fan out from right-aligned trigger, got rtuck0=%.2f rtuck2=%.2f", rtuck0, rtuck2)
	}
}

func TestArticleToolbarExportsRichFormatting(t *testing.T) {
	app, _ := newEditorTestApp(t)
	app.Press("role:button 发帖")
	app.Press("role:menuitem 写图文")
	app.Press("role:button 标题")
	app.Press("role:button 一级标题")
	app.Press("role:button 粗体")
	app.Type("label:图文正文", "中文标题 ")
	app.Press("role:radio Markdown")
	app.FindMounted("text:# **中文标题**")
	app.Press("role:radio 可视编辑")
	app.Press("role:button 标题")
	app.Press("role:button 二级标题")
	app.Press("role:button 撤销")
	app.Press("role:button 重做")
	app.Press("role:radio Markdown")
	app.FindMounted("text:## **中文标题**")
}

func TestArticleFormatButtonsChangePublishedMarkup(t *testing.T) {
	for _, tc := range []struct{ button, fragment string }{
		{"斜体", "*正文*"}, {"删除线", "~~正文~~"}, {"引用", "> 正文"},
		{"项目列表", "- 正文"}, {"编号列表", "1. 正文"}, {"任务列表", "- [ ] 正文"},
		{"行内代码", "`正文`"}, {"代码块", "```\n正文\n```"},
		{"分隔线", "---"}, {"表格", "| --- | --- |"},
	} {
		t.Run(tc.button, func(t *testing.T) {
			app, _ := newEditorTestApp(t)
			app.Press("role:button 发帖")
			app.Press("role:menuitem 写图文")
			if strings.HasSuffix(tc.button, "列表") {
				app.Press("role:button 列表")
				app.Press("role:button " + tc.button)
			} else {
				app.Press("role:button " + tc.button)
			}
			app.Type("label:图文正文", "正文")
			app.Press("role:button 预览")
			app.Press("role:radio 正文源码")
			app.FindMounted("role:dialog >> text:" + tc.fragment)
		})
	}
}

func TestArticleToolbarUpdatesLinkAtCaret(t *testing.T) {
	app, _ := newEditorTestApp(t)
	app.Press("role:button 发帖")
	app.Press("role:menuitem 写图文")
	app.Press("role:button 链接")
	app.Type("role:textbox 链接地址", "https://example.org/first")
	app.Press("role:button 应用链接")
	app.Press("role:button 链接")
	app.Find("role:button 移除链接")
	app.Clear("role:textbox 链接地址")
	app.Type("role:textbox 链接地址", "https://example.org/second")
	app.Press("role:button 应用链接")
	app.Press("role:radio Markdown")
	app.FindMounted("text:[https://example.org/first](https://example.org/second)")
}

func TestArticleTitlesAlignWithTheDraftPage(t *testing.T) {
	app, _ := newEditorTestApp(t, nsgotest.Environment(core.Environment{
		OS: core.OSMacOS, Idiom: core.IdiomDesktop, OSVersion: core.OSVersion{Major: 27},
	}), nsgotest.Size(360, 760))
	gap := func(title, button string) core.Points {
		heading := app.Find("text:" + title).WindowFrame()
		leading := app.Find("role:button " + button).WindowFrame()
		return heading.Origin.X - leading.Origin.X - leading.Size.Width
	}
	app.Press("role:button 发帖")
	app.Press("role:menuitem 草稿箱")
	wantGap := gap("我的草稿箱", "返回")
	app.Back()
	app.FastForward(time.Second)
	app.Press("role:button 发帖")
	app.Press("role:menuitem 写图文")
	if got := gap("发布图文", "关闭"); got != wantGap {
		t.Errorf("article title gap = %v, draft page gap = %v", got, wantGap)
	}
	app.Press("role:button 全屏编辑")
	app.FastForward(time.Second)
	if got := gap("编辑正文", "退出全屏"); got != wantGap {
		t.Errorf("fullscreen title gap = %v, draft page gap = %v", got, wantGap)
	}
}

func TestArticlePreviewStaysInTheDetailPane(t *testing.T) {
	app, _ := newEditorTestApp(t, nsgotest.Environment(core.Environment{
		OS: core.OSMacOS, Idiom: core.IdiomDesktop, OSVersion: core.OSVersion{Major: 27},
	}), nsgotest.Size(1200, 760))
	app.Press("role:button 发帖")
	app.Press("role:menuitem 写图文")
	start := app.Find("role:button 关闭").WindowFrame().Origin.X
	app.Press("role:button 预览")
	app.FastForward(time.Second)
	if got := app.Find("role:button 返回").WindowFrame().Origin.X; got != start {
		t.Errorf("preview back button starts at %g, editor close button starts at %g", got, start)
	}
	app.Find("role:button 搜索")
	app.Back()
	app.FastForward(time.Second)
	app.Press("role:button 全屏编辑")
	app.FastForward(time.Second)
	app.Press("role:button 预览")
	app.FastForward(time.Second)
	got := app.Find("label:图文预览").WindowFrame()
	if got.Origin.X != start-glassBarGutter || got.Origin.X+got.Size.Width != 1200 {
		t.Errorf("fullscreen editor preview frame = %+v, want right pane from x=%g to x=1200", got, start-glassBarGutter)
	}
	if editor := app.Find("id:fullscreen-body").WindowFrame(); editor.Origin.X+editor.Size.Width > got.Origin.X {
		t.Errorf("fullscreen editor frame %+v overlaps preview %+v", editor, got)
	}
	app.Back()
	app.Find("text:编辑正文")
	app.Press("role:button 预览")
	app.Press("role:button 退出全屏")
	app.Find("text:发布图文")
	if shows(app, "label:图文预览") {
		t.Fatal("preview stayed open after leaving the fullscreen editor")
	}
}

func TestArticleEditorUsesNativeBackStack(t *testing.T) {
	app, _ := newEditorTestApp(t, nsgotest.Environment(core.Environment{OS: core.OSIOS, Idiom: core.IdiomPhone}))
	app.Press("role:button 发帖")
	app.Press("role:menuitem 写图文")
	app.FastForward(nativePageMotion)
	app.Type("role:textbox 图文正文", "正文内容")
	app.Press("role:button 全屏编辑")
	app.FastForward(nativePageMotion)
	app.Find("id:fullscreen-body >> text:正文内容")
	app.Type("role:textbox 图文正文", "继续编辑")
	app.Press("role:button 预览")
	app.FastForward(nativePageMotion)
	app.Press("role:button 返回")
	app.FastForward(nativePageMotion)
	app.Find("id:fullscreen-body >> text:正文内容继续编辑")
	app.Press("role:button 退出全屏")
	app.FastForward(nativePageMotion)
	app.Find("id:compose-form >> text:正文内容继续编辑")
}

func TestArticleFullscreenKeepsEditorAndHistory(t *testing.T) {
	app, _ := newEditorTestApp(t, nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}), nsgotest.Size(390, 844))
	app.Press("role:button 发帖")
	app.Press("role:menuitem 写图文")
	app.FastForward(pageEntryDelay + pageMotion)
	const menu = "role:button 编辑选项"
	if app.Find(menu).Props.Ripple == nil {
		t.Fatal("editor options have no Android ripple")
	}
	app.Hover(menu)
	app.Settle()
	layers := app.Find(menu).Children
	if layers[len(layers)-1].Style.Opacity == 0 {
		t.Fatal("editor options have no hover feedback")
	}
	app.Focus(menu)
	app.Key("enter")
	if !app.Find("role:menuitemcheckbox Markdown编辑工具").Focused {
		t.Fatal("keyboard opening did not focus the first menu item")
	}
	app.Key("down")
	if !app.Find("role:menuitem 导入Markdown文件").Focused {
		t.Fatal("Down did not focus the next menu item")
	}
	app.Key("escape")
	if !app.Find(menu).Focused || app.Exists("role:menuitem 导入Markdown文件") {
		t.Fatal("Escape did not dismiss the menu and restore focus")
	}
	app.Type("label:图文正文", "编辑记录")
	app.Press("role:button 全屏编辑")
	app.FastForward(time.Second)
	app.Find("role:button 退出全屏")
	if app.Exists("role:button 选择封面") {
		t.Fatal("cover still present in fullscreen")
	}
	app.Press("role:button 撤销")
	app.Find("text:输入图文正文…")
	app.Press("role:button 重做")
	app.Find("id:rich-editor-content >> text:编辑记录")
	app.Press("role:radio Markdown")
	app.Press("role:button 预览")
	app.Find("label:图文预览 >> role:button 返回")
	app.Back()
	app.Find("role:button 退出全屏")
	if app.Find(menu).Bounds().Origin.Y != app.Find("role:button 撤销").Bounds().Origin.Y {
		t.Fatal("editor options are not in the fullscreen top bar")
	}
	before := app.Find("id:fullscreen-body").Bounds()
	app.Press(menu)
	app.Press("role:menuitemcheckbox Markdown编辑工具")
	after := app.Find("id:fullscreen-body").Bounds()
	if app.Exists("role:radio Markdown") || after.Origin.Y >= before.Origin.Y {
		t.Fatal("fullscreen mode row still takes space with Markdown tools off")
	}
	app.Back()
	app.Find("role:button 全屏编辑")
	app.Find("role:button 选择封面")
	app.Find("id:rich-editor-content >> text:编辑记录")
}
