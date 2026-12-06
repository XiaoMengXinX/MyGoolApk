package app

import (
	"bytes"
	"math"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/nsgo-dev/nsgo/base/richeditor"
	"github.com/yuin/goldmark/ast"
	mdtext "github.com/yuin/goldmark/text"
)

func moveArticleCursor(source, visual *richeditor.Session, toSource bool) {
	markdown, rich := source.State(), visual.State()
	text := markdown.Doc.TextBetween(0, markdown.Doc.Content.Size, "\n", "")
	target := visual
	from := len(markdown.Doc.TextBetween(0, markdown.Selection.Head(), "\n", ""))
	if toSource {
		target = source
		from = rich.Selection.Head()
	}
	pos := correspondingArticleCursor(text, rich.Doc, from, toSource)
	if toSource {
		pos = markdownCursorAt(markdown.Doc, pos)
	}
	state := target.State()
	selection := richeditor.SelectionNear(state.Doc.Resolve(pos), 1)
	target.Dispatch(state.Tr().SetSelection(selection).ScrollIntoView())
}

// Match text in document order. Markdown markers and link destinations don't
// take up space in the visual editor, and wrapping can change between modes.
func correspondingArticleCursor(source string, doc *richeditor.Node, from int, toSource bool) int {
	data := []byte(source)
	root := articleMarkdown.Parser().Parse(mdtext.NewReader(data))
	var body strings.Builder
	offsets := make([]int, 0, len(data))
	scanned := 0
	appendRange := func(start, stop int) {
		for i, r := range source[start:stop] {
			if articleCursorRune(r) {
				body.WriteRune(r)
				offsets = append(offsets, start+i)
			}
		}
		scanned = max(scanned, stop)
	}
	_ = ast.Walk(root, func(node ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch n := node.(type) {
		case *ast.Text:
			appendRange(n.Segment.Start, n.Segment.Stop)
		case *ast.CodeBlock, *ast.FencedCodeBlock:
			for i := 0; i < n.Lines().Len(); i++ {
				line := n.Lines().At(i)
				appendRange(line.Start, line.Stop)
			}
		case *ast.AutoLink:
			label := n.Label(data)
			if i := bytes.Index(data[scanned:], label); i >= 0 {
				appendRange(scanned+i, scanned+i+len(label))
			}
		case *ast.Image:
			return ast.WalkSkipChildren, nil
		}
		return ast.WalkContinue, nil
	})
	visible := body.String()
	best, distance := 0, math.MaxInt
	consider := func(sourcePos, richPos int) {
		at, to := sourcePos, richPos
		if toSource {
			at, to = richPos, sourcePos
		}
		d := max(at-from, from-at)
		if d < distance {
			best, distance = to, d
		}
	}
	var consumedBytes, consumedRunes int
	doc.Descendants(func(node *richeditor.Node, pos int, _ *richeditor.Node, _ int) bool {
		if distance == 0 {
			return false
		}
		label := node.Text
		switch node.Type.Name {
		case composerTag:
			label = node.AttrStr("label")
		case "emoji":
			label = node.AttrStr("token")
		default:
			if !node.IsText() {
				return true
			}
		}
		text := strings.Map(func(r rune) rune {
			if articleCursorRune(r) {
				return r
			}
			return -1
		}, label)
		match := strings.Index(visible[consumedBytes:], text)
		if text == "" || match < 0 {
			return false
		}
		index := consumedRunes + utf8.RuneCountInString(visible[consumedBytes:consumedBytes+match])
		if !node.IsText() {
			at := offsets[index]
			index += utf8.RuneCountInString(text)
			end := offsets[index-1]
			_, width := utf8.DecodeRuneInString(source[end:])
			consider(at, pos)
			consider(end+width, pos+node.NodeSize())
		} else {
			for _, r := range label {
				width := utf16.RuneLen(r)
				if articleCursorRune(r) {
					at := offsets[index]
					consider(at, pos)
					consider(at+utf8.RuneLen(r), pos+width)
					index++
				}
				pos += width
			}
		}
		consumedBytes += match + len(text)
		consumedRunes = index
		return false
	})
	return best
}

func articleCursorRune(r rune) bool {
	return !unicode.IsSpace(r) && r != '\\'
}

func markdownCursorAt(doc *richeditor.Node, byteOffset int) int {
	pos := 0
	for _, line := range doc.Content.Content {
		for _, node := range line.Content.Content {
			text := node.Text
			if node.Type.Spec.LeafText != nil {
				text = node.Type.Spec.LeafText(node)
			}
			if byteOffset < len(text) {
				if node.IsText() {
					return pos + 1 + textUnits(text[:byteOffset])
				}
				return pos + 1
			}
			byteOffset -= len(text)
			pos += node.NodeSize()
		}
		if byteOffset == 0 {
			return pos + 1
		}
		byteOffset--
		pos += 2
	}
	return doc.Content.Size
}
