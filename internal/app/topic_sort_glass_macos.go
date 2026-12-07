//go:build darwin && !ios

package app

import (
	"sync"

	"github.com/ebitengine/purego/objc"
	"github.com/nsgo-dev/nsgo/core"
)

const lensColorClass = "NSColor"

var topicSortGlassNative struct {
	once    sync.Once
	target  objc.Class
	targets map[objc.ID]*topicSortGlass
}

func initTopicSortGlassNative() {
	n := &topicSortGlassNative
	n.targets = make(map[objc.ID]*topicSortGlass)
	cls, err := objc.RegisterClass("MGMacTopicSortTicker", objc.GetClass("NSObject"), nil, nil, []objc.MethodDef{
		{
			Cmd: glassSel("mgSortGlassTick:"),
			Fn: func(self objc.ID, _ objc.SEL, _ objc.ID) {
				if g := n.targets[self]; g != nil {
					g.tick()
				}
			},
		},
	})
	if err != nil {
		panic(err)
	}
	n.target = cls
}

func newTopicSortGlass(cx *core.NativeContext) core.NativeComponent {
	topicSortGlassNative.once.Do(initTopicSortGlassNative)
	view := objc.ID(objc.GetClass("NSGlassEffectContainerView")).Send(glassSel("new"))
	view.Send(glassSel("setSpacing:"), float64(7.5))
	content := objc.ID(objc.GetClass("NSView")).Send(glassSel("new"))
	view.Send(glassSel("setContentView:"), content)
	content.Send(glassSel("release"))
	target := objc.ID(topicSortGlassNative.target).Send(glassSel("new"))
	g := &topicSortGlass{cx: cx, view: view, content: content, tickerTarget: target}
	topicSortGlassNative.targets[target] = g
	return g
}

func (g *topicSortGlass) updateTicker() {
	if g.closed {
		return
	}
	if g.spring.isMoving() {
		if g.ticker == 0 {
			tm := objc.ID(objc.GetClass("NSTimer")).Send(
				glassSel("timerWithTimeInterval:target:selector:userInfo:repeats:"),
				1.0/120.0, g.tickerTarget, glassSel("mgSortGlassTick:"), objc.ID(0), true,
			)
			objc.ID(objc.GetClass("NSRunLoop")).Send(glassSel("mainRunLoop")).Send(glassSel("addTimer:forMode:"), tm, appleCommonModes())
			g.ticker = tm.Send(glassSel("retain"))
		}
	} else if g.ticker != 0 {
		g.ticker.Send(glassSel("invalidate"))
		g.ticker.Send(glassSel("release"))
		g.ticker = 0
	}
}

func (g *topicSortGlass) stopTicker() {
	if g.ticker != 0 {
		g.ticker.Send(glassSel("invalidate"))
		g.ticker.Send(glassSel("release"))
		g.ticker = 0
	}
	if g.tickerTarget != 0 {
		delete(topicSortGlassNative.targets, g.tickerTarget)
		g.tickerTarget.Send(glassSel("release"))
		g.tickerTarget = 0
	}
}

func newTopicSortLens() topicSortLens {
	view := objc.ID(objc.GetClass("NSGlassEffectView")).Send(glassSel("new"))
	view.Send(glassSel("setAutoresizingMask:"), uint(8)) // NSViewMinYMargin keeps the lens attached to the top.
	content := objc.ID(objc.GetClass("NSView")).Send(glassSel("new"))
	selection := objc.ID(objc.GetClass("NSView")).Send(glassSel("new"))
	selection.Send(glassSel("setWantsLayer:"), true)
	content.Send(glassSel("addSubview:"), selection)
	selection.Send(glassSel("release"))
	label := objc.ID(objc.GetClass("NSTextField")).Send(glassSel("labelWithString:"), lensString(""))
	label.Send(glassSel("setAlignment:"), int64(0)) // left within its measured, centered frame
	label.Send(glassSel("setAccessibilityElement:"), false)
	content.Send(glassSel("addSubview:"), label)
	chevron := objc.ID(objc.GetClass("NSImageView")).Send(glassSel("new"))
	chevron.Send(glassSel("setImageScaling:"), int64(2)) // NSImageScaleNone
	content.Send(glassSel("addSubview:"), chevron)
	chevron.Send(glassSel("release"))
	view.Send(glassSel("setContentView:"), content)
	content.Send(glassSel("release"))
	return topicSortLens{view: view, label: label, selection: selection, chevron: chevron}
}

func (l *topicSortLens) configure(title string, size float64, ink, selected core.Color) {
	font := objc.ID(objc.GetClass("NSFont")).Send(glassSel("systemFontOfSize:weight:"), size, float64(0.23))
	l.label.Send(glassSel("setFont:"), font)
	l.label.Send(glassSel("setStringValue:"), lensString(title))
	l.labelWidth = objc.Send[struct{ width, height float64 }](l.label, glassSel("intrinsicContentSize")).width
	config := objc.ID(objc.GetClass("NSImageSymbolConfiguration")).Send(glassSel("configurationWithPointSize:weight:"), float64(12), float64(0.4))
	image := objc.ID(objc.GetClass("NSImage")).Send(glassSel("imageWithSystemSymbolName:accessibilityDescription:"), lensString("chevron.down"), objc.ID(0))
	l.chevronWidth = 18 // Same icon box as the mounted menu.
	l.chevron.Send(glassSel("setImage:"), image.Send(glassSel("imageWithSymbolConfiguration:"), config))
	l.chevron.Send(glassSel("setContentTintColor:"), lensColor(lensColorClass, uint32(ink)))
	color := lensColor(lensColorClass, uint32(selected))
	l.selection.Send(glassSel("layer")).Send(glassSel("setBackgroundColor:"), color.Send(glassSel("CGColor")))
}

func (g *topicSortGlass) placeLens(lens *topicSortLens, f sortLensFrame) {
	bounds := objc.Send[topicSortGlassRect](g.content, glassSel("bounds"))
	frame := f.topicSortGlassRect
	frame.y = bounds.height - frame.y - frame.height
	lens.view.Send(glassSel("setFrame:"), frame)
	lens.view.Send(glassSel("setCornerRadius:"), frame.height/2)
	lens.selection.Send(glassSel("setFrame:"), topicSortGlassRect{width: frame.width, height: frame.height})
	lens.selection.Send(glassSel("layer")).Send(glassSel("setCornerRadius:"), frame.height/2)
	lens.selection.Send(glassSel("setAlphaValue:"), f.selected)
	height := g.layout.fontSize + 6
	titleArea, chevronX := lens.contentWidth(f)
	labelWidth := min(lens.labelWidth, titleArea)
	lens.label.Send(glassSel("setFrame:"), topicSortGlassRect{
		x: (titleArea - labelWidth) / 2, y: (frame.height - height) / 2, width: labelWidth, height: height,
	})
	lens.label.Send(glassSel("setAlphaValue:"), f.text)
	lens.chevron.Send(glassSel("setFrame:"), topicSortGlassRect{x: chevronX, width: lens.chevronWidth, height: frame.height})
	rotation := 0.0
	if g.layout.menuOpen {
		rotation = 180
	}
	lens.chevron.Send(glassSel("setFrameCenterRotation:"), rotation)
	lens.chevron.Send(glassSel("setAlphaValue:"), f.menu)
}
