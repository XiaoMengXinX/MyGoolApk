package app

import (
	"time"

	"github.com/nsgo-dev/nsgo/base/richeditor"
	"github.com/nsgo-dev/nsgo/core"

	"app/internal/backend"
)

const composerPanelDuration = 200 * time.Millisecond

var composerPanelMotion = core.Transition{Duration: composerPanelDuration, Easing: emphasized, Properties: core.TransitionLayout}
var chatPanelMotion = core.Transition{Duration: composerPanelDuration, Easing: emphasized, Properties: core.TransitionTransform}

var chatEditorSchema = func() *richeditor.Schema {
	schema, err := richeditor.NewSchema(richeditor.SchemaSpec{Nodes: []richeditor.NodeSpec{
		{Name: "doc", Content: "paragraph+"},
		{Name: "paragraph", Content: "inline*"},
		{Name: "text", Group: "inline"},
		{Name: "emoji", Group: "inline", Inline: true, Atom: true,
			Attrs:    []richeditor.AttrSpec{{Name: "name"}, {Name: "token"}},
			LeafText: func(n *richeditor.Node) string { return n.AttrStr("token") }},
	}})
	if err != nil {
		panic(err)
	}
	return schema
}()

func newChatEditor() *richeditor.Session {
	editor, err := richeditor.NewSession(richeditor.SessionConfig{Schema: chatEditorSchema,
		Plugins: []*richeditor.Plugin{richeditor.Keymap("chat", richeditor.BaseKeymap()), {
			Key: "delete-character", HandleKeyDown: deleteChatCharacter,
		}}})
	if err != nil {
		panic(err)
	}
	return editor
}

func onEditorText(editor *richeditor.Session, change func(string)) func() {
	doc := editor.State().Doc
	return editor.Subscribe(func(state *richeditor.State, _ []*richeditor.Transaction) {
		if doc != state.Doc {
			doc = state.Doc
			change(doc.TextBetween(0, doc.Content.Size, "\n", ""))
		}
	})
}

func deleteChatCharacter(editor *richeditor.Session, key string) bool {
	var direction int
	switch key {
	case "Backspace", "Shift-Backspace":
		direction = -1
	case "Delete":
		direction = 1
	default:
		return false
	}
	if editor.State().Selection.Empty() {
		editor.MoveChar(direction, true)
	}
	return editor.Run(richeditor.DeleteSelection)
}

func emojiEditorView(editor *richeditor.Session, name, placeholder string, padding core.Edges) richeditor.View {
	return richeditor.View{
		Editor: editor, Label: name, Placeholder: placeholder,
		Classes: richeditor.Classes{Content: "text-on-surface", Placeholder: "text-on-surface-variant",
			Caret: "bg-primary", Selection: "bg-primary-container"},
		Styles: richeditor.Styles{
			Content: textStyle(textBody, 400).Merge(core.Style{Padding: padding}),
			Marks:   map[string]core.Style{"emoji": {VerticalAlign: core.VerticalAlignMiddle}},
		},
		NodeViews: map[string]richeditor.NodeView{"emoji": func(_ *core.Scope, props richeditor.NodeProps) core.Node {
			return core.Image{SourceFunc: func() core.ImageSource {
				return core.Src("asset:emoji/" + props.Node().AttrStr("name") + ".png")
			}, Style: core.Style{Width: core.Pt(22), Height: core.Pt(22)}}
		}},
	}
}

func insertEditorEmoji(editor *richeditor.Session, emoji backend.RichSpan) {
	state := editor.State()
	node := state.Schema.Nodes["emoji"].Create(richeditor.Attrs{"name": emoji.Name, "token": emoji.Text}, nil, nil)
	editor.Dispatch(state.Tr().ReplaceSelectionWith(node, false).ScrollIntoView())
}

func chatAttachmentAction(glyph *symbol, title, name string, open func()) core.View {
	return tap(name, open, core.Style{Width: core.Pt(72), Height: core.Pt(76), AlignItems: core.AlignCenter,
		JustifyContent: core.JustifyCenter, Gap: 4, CornerRadius: 16}, "",
		column(core.Style{Width: core.Pt(48), Height: core.Pt(48), CornerRadius: 16,
			AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter}, "bg-secondary-container",
			icon(glyph, 24, "text-on-secondary-container")),
		label(title, textCaption, 500, "text-on-surface"))
}

func clippedChatThumbnail(image core.Node) core.Node {
	return core.View{Style: core.Style{Width: core.Pt(48), Height: core.Pt(48), FlexShrink: core.NoShrink,
		CornerRadius: 8, Overflow: core.Hidden}, Children: []core.Node{image}}
}
