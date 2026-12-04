package app

import (
	"strings"
	"unicode"

	"github.com/nsgo-dev/nsgo/base/richeditor"
)

const composerTag = "composerTag"

var composerTagSpec = richeditor.NodeSpec{
	Name: composerTag, Group: "inline", Inline: true, Atom: true,
	Attrs:    []richeditor.AttrSpec{{Name: "kind"}, {Name: "label"}, {Name: "leadingSpace", HasDefault: true, Default: false}},
	LeafText: func(n *richeditor.Node) string { return n.AttrStr("label") },
}

func insertComposerTags(editor *richeditor.Session, kind string, labels ...string) {
	state := editor.State()
	from, to := state.Selection.FromPos(), state.Selection.ToPos()
	before, after := from.NodeBefore(), to.NodeAfter()
	leading := before != nil && before.IsInline() && before.Type.Name != "hardBreak" &&
		(!before.IsText() || strings.TrimRightFunc(before.Text, unicode.IsSpace) == before.Text)
	if from.Parent().Type.Spec.Code {
		text := strings.Join(labels, " ") + " "
		if leading {
			text = " " + text
		}
		editor.Dispatch(state.Tr().InsertText(text, -1, -1).ScrollIntoView())
		return
	}

	var nodes []*richeditor.Node
	if leading {
		nodes = append(nodes, state.Schema.Text(" "))
	}
	tagType := state.Schema.Nodes[composerTag]
	space := state.Schema.Text(" ")
	for i, label := range labels {
		tag := tagType.Create(richeditor.Attrs{
			"kind": kind, "label": label, "leadingSpace": leading && i == 0,
		}, nil, nil)
		nodes = append(nodes, tag, space)
	}
	tr := state.Tr()
	if startsWithComposerSpace(after) {
		tr.SetSelection(richeditor.TextSelectionAt(tr.Doc, from.Pos, to.Pos+1))
	}
	tr.ReplaceSelection(richeditor.NewSlice(richeditor.FragmentFrom(nodes...), 0, 0))
	editor.Dispatch(tr.ScrollIntoView())
}

func startsWithComposerSpace(node *richeditor.Node) bool {
	return node != nil && node.IsText() && strings.HasPrefix(node.Text, " ")
}

func deleteComposerTag(editor *richeditor.Session, key string) bool {
	state := editor.State()
	if !state.Selection.Empty() {
		return false
	}
	cursor := state.Selection.FromPos()
	var start int
	var tag *richeditor.Node
	switch key {
	case "Backspace", "Shift-Backspace":
		tag = cursor.NodeBefore()
		if tag != nil && tag.IsText() && strings.HasSuffix(tag.Text, " ") {
			cursor = state.Doc.Resolve(cursor.Pos - 1)
			tag = cursor.NodeBefore()
		}
		start = cursor.Pos - 1
	case "Delete":
		tag = cursor.NodeAfter()
		start = cursor.Pos
	default:
		return false
	}
	if tag == nil || tag.Type.Name != composerTag {
		return false
	}
	editor.Dispatch(deleteComposerTagRange(state.Tr(), start, start+tag.NodeSize()).ScrollIntoView())
	return true
}

func deleteComposerTagRange(tr *richeditor.Transaction, from, to int) *richeditor.Transaction {
	if startsWithComposerSpace(tr.Doc.Resolve(to).NodeAfter()) {
		to++
	}
	start := tr.Doc.Resolve(from)
	tag := start.NodeAfter()
	if tag != nil && tag.Type.Name == composerTag && tag.Attrs["leadingSpace"] == true && tr.Doc.Resolve(to).NodeAfter() == nil {
		if before := start.NodeBefore(); before != nil && before.IsText() && strings.HasSuffix(before.Text, " ") {
			from--
		}
	}
	return tr.Delete(from, to)
}
