package app

import (
	"slices"
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo/base/richeditor"
	"github.com/nsgo-dev/nsgo/core"

	"app/internal/backend"
)

const composerPanelDuration = 200 * time.Millisecond

var composerPanelMotion = core.Transition{Duration: composerPanelDuration, Easing: emphasized, Properties: core.TransitionLayout}
var chatPanelMotion = core.Transition{Duration: composerPanelDuration, Easing: emphasized, Properties: core.TransitionTransform}

// Composer panels take the keyboard's place. Keep the field that was active
// across panel switches so closing the tools returns to the same selection.
type composerFocus struct {
	previous *core.Ref
}

func (f *composerFocus) suspend(cx *core.Scope) {
	current := core.FocusedRef(cx)
	if current == nil {
		return
	}
	env := cx.Env()
	if f.previous == nil && (env.KeyboardHeight() > 0 || (env.OS() != core.OSAndroid && env.OS() != core.OSIOS)) {
		f.previous = current
	}
	current.Blur()
}

func (f *composerFocus) restore() {
	if f.previous != nil {
		f.previous.Focus()
		f.previous = nil
	}
}

func (f *composerFocus) discard() { f.previous = nil }

func composerSchema(extra ...richeditor.NodeSpec) *richeditor.Schema {
	nodes := []richeditor.NodeSpec{
		{Name: "doc", Content: "paragraph+"},
		{Name: "paragraph", Content: "inline*"},
		{Name: "text", Group: "inline"},
		{Name: "emoji", Group: "inline", Inline: true, Atom: true,
			Attrs:    []richeditor.AttrSpec{{Name: "name"}, {Name: "token"}},
			LeafText: func(n *richeditor.Node) string { return n.AttrStr("token") }},
	}
	schema, err := richeditor.NewSchema(richeditor.SchemaSpec{Nodes: append(nodes, extra...)})
	if err != nil {
		panic(err)
	}
	return schema
}

var (
	chatEditorSchema = composerSchema()
	postEditorSchema = composerSchema(composerTagSpec)
)

func newChatEditor() *richeditor.Session {
	return newComposerEditor(chatEditorSchema)
}

func newComposerEditor(schema *richeditor.Schema, extra ...*richeditor.Plugin) *richeditor.Session {
	editor, err := richeditor.NewSession(richeditor.SessionConfig{Schema: schema,
		Plugins: append(extra, richeditor.Keymap("chat", richeditor.BaseKeymap()), &richeditor.Plugin{
			Key: "delete-character", HandleKeyDown: deleteChatCharacter,
		})})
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
			Caret: "bg-primary", Selection: "bg-primary-container", SelectionHandle: "bg-primary",
			Marks: map[string]string{composerTag: "text-primary"}},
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

func (a *App) composerEmojiPicker(editor *richeditor.Session) core.Node {
	_, recent := backend.RichTextFromAPI(strings.Join(a.local.RecentComposerEmoji, ""))
	choices := append([]backend.RichSpan(nil), recent...)
	for _, emoji := range backend.EmojiChoices() {
		if !slices.Contains(a.local.RecentComposerEmoji, emoji.Text) {
			choices = append(choices, emoji)
		}
	}
	return emojiGrid(choices, func(emoji backend.RichSpan) { a.insertComposerEmoji(editor, emoji) })
}

func (a *App) insertComposerEmoji(editor *richeditor.Session, emoji backend.RichSpan) {
	insertEditorEmoji(editor, emoji)
	recent := a.local.RecentComposerEmoji
	recent = slices.DeleteFunc(recent, func(token string) bool { return token == emoji.Text })
	recent = slices.Insert(recent, 0, emoji.Text)
	a.local.RecentComposerEmoji = recent[:min(len(recent), 6)]
	a.saveLocalState()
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
