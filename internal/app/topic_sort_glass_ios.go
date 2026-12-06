//go:build ios

package app

import (
	"github.com/ebitengine/purego/objc"
	"github.com/nsgo-dev/nsgo/core"
)

const lensColorClass = "UIColor"

func newTopicSortGlass(*core.NativeContext) core.NativeComponent {
	effect := objc.ID(objc.GetClass("UIGlassContainerEffect")).Send(glassSel("new"))
	// The chips are 8pt apart at rest and share a contour as that gap closes.
	effect.Send(glassSel("setSpacing:"), float64(6))
	view := objc.ID(objc.GetClass("UIVisualEffectView")).Send(glassSel("alloc")).Send(glassSel("initWithEffect:"), effect)
	effect.Send(glassSel("release"))
	view.Send(glassSel("setUserInteractionEnabled:"), false)
	view.Send(glassSel("setAccessibilityElementsHidden:"), true)
	return &topicSortGlass{view: view, content: view.Send(glassSel("contentView"))}
}

func newTopicSortLens() topicSortLens {
	effect := objc.ID(objc.GetClass("UIGlassEffect")).Send(glassSel("effectWithStyle:"), glassVariant(false))
	view := objc.ID(objc.GetClass("UIVisualEffectView")).Send(glassSel("alloc")).Send(glassSel("initWithEffect:"), effect)
	view.Send(glassSel("layer")).Send(glassSel("setCornerCurve:"), lensString("continuous"))
	content := view.Send(glassSel("contentView"))
	selection := objc.ID(objc.GetClass("UIView")).Send(glassSel("new"))
	label := objc.ID(objc.GetClass("UILabel")).Send(glassSel("new"))
	label.Send(glassSel("setTextAlignment:"), int64(1)) // center
	label.Send(glassSel("setIsAccessibilityElement:"), false)
	chevron := objc.ID(objc.GetClass("UIImageView")).Send(glassSel("new"))
	chevron.Send(glassSel("setContentMode:"), int64(4)) // center
	for _, child := range []objc.ID{selection, label, chevron} {
		content.Send(glassSel("addSubview:"), child)
		child.Send(glassSel("release"))
	}
	return topicSortLens{view: view, label: label, selection: selection, chevron: chevron}
}

func (l *topicSortLens) configure(title string, size float64, ink, selected core.Color) {
	font := objc.ID(objc.GetClass("UIFont")).Send(glassSel("systemFontOfSize:weight:"), size, float64(0.23))
	l.label.Send(glassSel("setFont:"), font)
	l.label.Send(glassSel("setText:"), lensString(title))
	l.labelWidth = objc.Send[struct{ width, height float64 }](l.label, glassSel("intrinsicContentSize")).width
	config := objc.ID(objc.GetClass("UIImageSymbolConfiguration")).Send(glassSel("configurationWithPointSize:weight:"), size*0.78, int64(6))
	image := objc.ID(objc.GetClass("UIImage")).Send(glassSel("systemImageNamed:withConfiguration:"), lensString("chevron.down"), config)
	l.chevronWidth = objc.Send[struct{ width, height float64 }](image, glassSel("size")).width
	l.chevron.Send(glassSel("setImage:"), image)
	l.chevron.Send(glassSel("setTintColor:"), lensColor(lensColorClass, uint32(ink)))
	l.selection.Send(glassSel("setBackgroundColor:"), lensColor(lensColorClass, uint32(selected)))
}

func (g *topicSortGlass) placeLens(lens *topicSortLens, f sortLensFrame) {
	lens.view.Send(glassSel("setFrame:"), f.topicSortGlassRect)
	lens.view.Send(glassSel("layer")).Send(glassSel("setCornerRadius:"), f.height/2)
	lens.selection.Send(glassSel("setFrame:"), topicSortGlassRect{width: f.width, height: f.height})
	lens.selection.Send(glassSel("layer")).Send(glassSel("setCornerRadius:"), f.height/2)
	lens.selection.Send(glassSel("setAlpha:"), f.selected)
	labelWidth, chevronX := lens.contentWidth(f)
	lens.label.Send(glassSel("setFrame:"), topicSortGlassRect{width: labelWidth, height: f.height})
	lens.label.Send(glassSel("setAlpha:"), f.text)
	lens.chevron.Send(glassSel("setFrame:"), topicSortGlassRect{x: chevronX, width: lens.chevronWidth, height: f.height})
	lens.chevron.Send(glassSel("setAlpha:"), f.menu)
}
