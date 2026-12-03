package app

import (
	"regexp"
	"slices"
	"strings"
	"unicode/utf16"

	"github.com/nsgo-dev/nsgo/base/richeditor"
	"github.com/nsgo-dev/nsgo/core"
)

var composeTopicPattern = regexp.MustCompile(`#[^#\s\x{fffc}]+(?: [^#\s\x{fffc}]+)*#`)

const composeTopicLimit = 3

type composeTopicRange struct {
	tag      string
	from, to int
}

func textUnits(s string) int {
	n := 0
	for _, r := range s {
		n += utf16.RuneLen(r)
	}
	return n
}

func composeTopicMatches(line string) [][]int {
	matches := composeTopicPattern.FindAllStringIndex(line, -1)
	var topics [][]int
	for first := 0; first < len(matches); {
		last := first
		for last+1 < len(matches) && matches[last][1] == matches[last+1][0] {
			last++
		}
		start, end := matches[first][0], matches[last][1]
		if (start == 0 || line[start-1] != '#' && line[start-1] != '\\') && (end == len(line) || line[end] != '#') {
			topics = append(topics, matches[first:last+1]...)
		}
		first = last + 1
	}
	return topics
}

// Editor positions count UTF-16 units. Inline attachments occupy one position.
func composeTopicRanges(doc *richeditor.Node) []composeTopicRange {
	var topics []composeTopicRange
	doc.Descendants(func(n *richeditor.Node, pos int, _ *richeditor.Node, _ int) bool {
		if !n.IsTextblock() || n.Type.Name == "codeBlock" {
			return true
		}
		line := n.TextBetween(0, n.Content.Size, "", "\ufffc")
		start := 0
		cursor := pos + 1
		for _, m := range composeTopicMatches(line) {
			tag := line[m[0]:m[1]]
			cursor += textUnits(line[start:m[0]])
			end := cursor + textUnits(tag)
			topics = append(topics, composeTopicRange{tag, cursor, end})
			cursor = end
			start = m[1]
		}
		return false
	})
	return topics
}

func trailingArticleTopics(doc *richeditor.Node) []composeTopicRange {
	var topics []composeTopicRange
	pos := doc.Content.Size
	for _, block := range slices.Backward(doc.Content.Content) {
		pos -= block.NodeSize()
		if block.Type.Name != "paragraph" {
			break
		}
		// Preserve offsets while keeping inline code and attachments out of topic names.
		var paragraph strings.Builder
		for _, node := range block.Content.Content {
			switch {
			case node.Type.Name == "hardBreak":
				paragraph.WriteByte('\n')
			case node.IsText() && !slices.ContainsFunc(node.Marks, func(m *richeditor.Mark) bool { return m.Type.Name == "code" }):
				paragraph.WriteString(node.Text)
			default:
				paragraph.WriteString(strings.Repeat("\ufffc", node.NodeSize()))
			}
		}
		line := paragraph.String()
		end := len(line)
		for _, m := range slices.Backward(composeTopicMatches(line)) {
			if strings.TrimSpace(line[m[1]:end]) != "" {
				break
			}
			tag := line[m[0]:m[1]]
			from := pos + 1 + textUnits(line[:m[0]])
			topics = append(topics, composeTopicRange{tag, from, from + textUnits(tag)})
			end = m[0]
		}
		if strings.TrimSpace(line[:end]) != "" {
			break
		}
	}
	slices.Reverse(topics)
	return topics
}

func removeTrailingArticleTopic(editor *richeditor.Session, topics []composeTopicRange, tag string) bool {
	tr := editor.State().Tr()
	for _, topic := range slices.Backward(topics) {
		if topic.tag == tag {
			end := topic.to
			if end < tr.Doc.Content.Size && tr.Doc.TextBetween(end, end+1, "\n", "") == " " {
				end++
			}
			tr.Delete(topic.from, end)
		}
	}
	if !tr.DocChanged() {
		return false
	}
	editor.Dispatch(tr.ScrollIntoView())
	return true
}

func deleteComposeTopic(editor *richeditor.Session, key string) bool {
	state := editor.State()
	if key != "Backspace" || !state.Selection.Empty() {
		return false
	}
	at := state.Selection.From()
	for _, topic := range composeTopicRanges(state.Doc) {
		if at == topic.to || (at == topic.to+1 && state.Doc.TextBetween(topic.to, at, "\n", "") == " ") {
			tr := state.Tr()
			tr.Delete(topic.from, at)
			editor.Dispatch(tr.ScrollIntoView())
			return true
		}
	}
	return false
}

func toggleComposeTopic(editor *richeditor.Session, name string) bool {
	tag := "#" + name + "#"
	state := editor.State()
	topics := composeTopicRanges(state.Doc)
	for _, t := range topics {
		if t.tag == tag {
			end := t.to
			if end < state.Doc.Content.Size && state.Doc.TextBetween(end, end+1, "\n", "") == " " {
				end++
			}
			tr := state.Tr()
			tr.Delete(t.from, end)
			editor.Dispatch(tr.ScrollIntoView())
			return true
		}
	}
	if len(topics) >= composeTopicLimit {
		return false
	}
	editor.Dispatch(state.Tr().InsertText(tag+" ", -1, -1).ScrollIntoView())
	return true
}

func newPostTextEditor(plugins ...*richeditor.Plugin) *richeditor.Session {
	return newComposerEditor(chatEditorSchema, append(plugins, &richeditor.Plugin{Key: "post-topic", HandleKeyDown: deleteComposeTopic},
		richeditor.History(richeditor.HistoryOptions{}), richeditor.Keymap("post-history", map[string]richeditor.Command{
			"Mod-z": richeditor.Undo, "Shift-Mod-z": richeditor.Redo, "Mod-y": richeditor.Redo,
		}))...)
}

// The rich editor lays out its scroll view absolutely. Size its viewport from
// the last laid-out block so the surrounding composer scrolls as one document.
func growPostEditor(cx *core.Scope, field *richeditor.View, minimum core.Points) {
	bottom := field.Styles.Content.Padding.Bottom
	mounted := core.NewSignal(cx, false)
	field.OnLayout = func(core.Bounds) { mounted.Set(true) }
	ref := new(richeditor.Ref)
	field.Ref = ref
	field.Style = core.Style{FlexShrink: core.NoShrink}
	field.StyleFunc = func() core.Style {
		if !mounted.Get() {
			return core.Style{Height: core.Pt(minimum)}
		}
		doc := field.Editor.State().Doc
		pos := richeditor.SelectionAtEnd(doc).To()
		ref.PageBounds(pos)
		rect, ok := field.Editor.CoordsAtPos(pos)
		h := minimum
		if ok {
			h = max(h, core.Points(rect.Y+rect.Height)+bottom)
		}
		return core.Style{Height: core.Pt(h)}
	}
}
