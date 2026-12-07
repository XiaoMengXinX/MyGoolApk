package app

import (
	"cmp"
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

type topicMatch struct {
	tag        string
	start, end int
}

// Indexed text keeps each inline leaf at its document width. Its label is
// tracked separately so a mention's contents cannot be mistaken for a topic.
func paragraphTopics(block *richeditor.Node, excludeCode bool) (string, []topicMatch) {
	var text strings.Builder
	var matches []topicMatch
	for _, node := range block.Content.Content {
		switch {
		case node.Type.Name == composerTag && node.AttrStr("kind") == "topic":
			matches = append(matches, topicMatch{node.AttrStr("label"), text.Len(), text.Len() + len("\ufffc")})
			text.WriteString("\ufffc")
		case node.Type.Name == "hardBreak":
			text.WriteByte('\n')
		case node.IsText() && (!excludeCode || !slices.ContainsFunc(node.Marks, func(m *richeditor.Mark) bool { return m.Type.Name == "code" })):
			text.WriteString(node.Text)
		default:
			text.WriteString(strings.Repeat("\ufffc", node.NodeSize()))
		}
	}
	line := text.String()
	for _, m := range composeTopicMatches(line) {
		matches = append(matches, topicMatch{line[m[0]:m[1]], m[0], m[1]})
	}
	slices.SortFunc(matches, func(a, b topicMatch) int { return cmp.Compare(a.start, b.start) })
	return line, matches
}

func (m topicMatch) documentRange(line string, start int) composeTopicRange {
	from := start + textUnits(line[:m.start])
	return composeTopicRange{m.tag, from, from + textUnits(line[m.start:m.end])}
}

func composeTopicRanges(doc *richeditor.Node) []composeTopicRange {
	var topics []composeTopicRange
	doc.Descendants(func(n *richeditor.Node, pos int, _ *richeditor.Node, _ int) bool {
		if !n.IsTextblock() || n.Type.Name == "codeBlock" {
			return true
		}
		line, matches := paragraphTopics(n, false)
		for _, match := range matches {
			topics = append(topics, match.documentRange(line, pos+1))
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
		line, matches := paragraphTopics(block, true)
		end := len(line)
		for _, match := range slices.Backward(matches) {
			if strings.TrimSpace(line[match.end:end]) != "" {
				break
			}
			topics = append(topics, match.documentRange(line, pos+1))
			end = match.start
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
			deleteComposerTagRange(tr, topic.from, topic.to)
		}
	}
	if !tr.DocChanged() {
		return false
	}
	editor.Dispatch(tr.ScrollIntoView())
	return true
}

func toggleComposeTopic(editor *richeditor.Session, name string) bool {
	tag := "#" + name + "#"
	state := editor.State()
	topics := composeTopicRanges(state.Doc)
	for _, t := range topics {
		if t.tag == tag {
			editor.Dispatch(deleteComposerTagRange(state.Tr(), t.from, t.to).ScrollIntoView())
			return true
		}
	}
	if len(topics) >= composeTopicLimit {
		return false
	}
	insertComposerTags(editor, "topic", tag)
	return true
}

func newPostTextEditor(plugins ...*richeditor.Plugin) *richeditor.Session {
	return newComposerEditor(postEditorSchema, append(plugins, &richeditor.Plugin{Key: "composer-tag", HandleKeyDown: deleteComposerTag},
		richeditor.History(richeditor.HistoryOptions{}), richeditor.Keymap("post-history", map[string]richeditor.Command{
			"Mod-z": richeditor.Undo, "Shift-Mod-z": richeditor.Redo, "Mod-y": richeditor.Redo,
		}))...)
}

// The rich editor lays out its scroll view absolutely. Size its viewport from
// the last laid-out block so the surrounding composer scrolls as one document.
func growPostEditor(cx *core.Scope, field *richeditor.View, minimum core.Points) {
	height := editorContentHeight(cx, field, minimum)
	field.Style = core.Style{FlexShrink: core.NoShrink}
	field.StyleFunc = func() core.Style { return core.Style{Height: core.Pt(height())} }
}

func editorContentHeight(cx *core.Scope, field *richeditor.View, minimum core.Points) func() core.Points {
	bottom := field.Styles.Content.Padding.Bottom
	mounted := core.NewSignal(cx, false)
	field.OnLayout = func(core.Bounds) { mounted.Set(true) }
	ref := new(richeditor.Ref)
	field.Ref = ref
	return func() core.Points {
		if !mounted.Get() {
			return minimum
		}
		doc := field.Editor.State().Doc
		pos := richeditor.SelectionAtEnd(doc).To()
		ref.PageBounds(pos)
		rect, ok := field.Editor.CoordsAtPos(pos)
		h := minimum
		if ok {
			h = max(h, core.Points(rect.Y+rect.Height)+bottom)
		}
		return h
	}
}
