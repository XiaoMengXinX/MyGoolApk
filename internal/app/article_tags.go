package app

import (
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/nsgo-dev/nsgo/base/richeditor"
)

type articleTagMarkers struct {
	prefix string
	tags   []*richeditor.Node
}

// Carry picker tags across Markdown conversion without encoding them in the
// source the user edits or submits.
func markArticleTags(doc *richeditor.Node) (*richeditor.Node, articleTagMarkers) {
	markers := articleTagMarkers{prefix: "MYGOOLAPKTAG"}
	for text := doc.TextContent(); strings.Contains(text, markers.prefix); {
		markers.prefix += "X"
	}
	tr := richeditor.NewTransform(doc)
	doc.Descendants(func(node *richeditor.Node, pos int, _ *richeditor.Node, _ int) bool {
		if node.Type.Name != composerTag {
			return true
		}
		token := markers.prefix + strconv.Itoa(len(markers.tags)) + "END"
		markers.tags = append(markers.tags, node)
		at := tr.Mapping.Map(pos, 1)
		tr.ReplaceWith(at, at+node.NodeSize(), doc.Type.Schema.Text(token, node.Marks...))
		return false
	})
	return tr.Doc, markers
}

func (m articleTagMarkers) restore(doc *richeditor.Node) (*richeditor.Node, bool) {
	if len(m.tags) == 0 {
		return doc, true
	}
	pattern := regexp.MustCompile(m.prefix + `[0-9]+END`)
	schema := doc.Type.Schema
	tagType := schema.Nodes[composerTag]
	tr := richeditor.NewTransform(doc)
	restored := 0
	doc.Descendants(func(node *richeditor.Node, pos int, parent *richeditor.Node, index int) bool {
		if !node.IsText() {
			return true
		}
		for _, match := range slices.Backward(pattern.FindAllStringIndex(node.Text, -1)) {
			i, _ := strconv.Atoi(node.Text[match[0]+len(m.prefix) : match[1]-len("END")])
			if i >= len(m.tags) {
				continue
			}
			tag := m.tags[i]
			var replacement *richeditor.Node
			if parent.CanReplaceWith(index, index+1, tagType, node.Marks) {
				replacement = tagType.Create(tag.Attrs, nil, node.Marks)
			} else {
				replacement = schema.Text(tag.AttrStr("label"), node.Marks...)
			}
			from := tr.Mapping.Map(pos+textUnits(node.Text[:match[0]]), 1)
			to := tr.Mapping.Map(pos+textUnits(node.Text[:match[1]]), -1)
			tr.ReplaceWith(from, to, replacement)
			restored++
		}
		return false
	})
	return tr.Doc, restored == len(m.tags)
}
