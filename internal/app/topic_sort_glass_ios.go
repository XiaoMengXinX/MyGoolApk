//go:build ios

package app

import (
	"sync"

	"github.com/ebitengine/purego/objc"
	"github.com/nsgo-dev/nsgo/core"
)

const lensColorClass = "UIColor"

var topicSortGlassNative struct {
	once    sync.Once
	target  objc.Class
	targets map[objc.ID]*topicSortGlass
}

func initTopicSortGlassNative() {
	n := &topicSortGlassNative
	n.targets = make(map[objc.ID]*topicSortGlass)
	cls, err := objc.RegisterClass("MGTopicSortTicker", objc.GetClass("NSObject"), nil, nil, []objc.MethodDef{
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
	effect := objc.ID(objc.GetClass("UIGlassContainerEffect")).Send(glassSel("new"))
	// Chips sit 8pt apart at rest; 7.5pt keeps them cleanly separate inline and
	// forms a rich liquid bridge as soon as they begin converging.
	effect.Send(glassSel("setSpacing:"), float64(7.5))
	view := objc.ID(objc.GetClass("UIVisualEffectView")).Send(glassSel("alloc")).Send(glassSel("initWithEffect:"), effect)
	effect.Send(glassSel("release"))
	view.Send(glassSel("setUserInteractionEnabled:"), false)
	view.Send(glassSel("setAccessibilityElementsHidden:"), true)
	target := objc.ID(topicSortGlassNative.target).Send(glassSel("new"))
	g := &topicSortGlass{cx: cx, view: view, content: view.Send(glassSel("contentView")), tickerTarget: target}
	topicSortGlassNative.targets[target] = g
	return g
}

func (g *topicSortGlass) updateTicker() {
	if g.closed {
		return
	}
	if g.spring.isMoving() {
		if g.ticker == 0 {
			link := objc.ID(objc.GetClass("CADisplayLink")).Send(glassSel("displayLinkWithTarget:selector:"), g.tickerTarget, glassSel("mgSortGlassTick:"))
			if link != 0 {
				rate := float32(60)
				if screen := objc.ID(objc.GetClass("UIScreen")).Send(glassSel("mainScreen")); screen != 0 {
					if fps := objc.Send[int](screen, glassSel("maximumFramesPerSecond")); fps > 60 {
						rate = float32(fps)
					}
				}
				link.Send(glassSel("setPreferredFrameRateRange:"), appleFrameRateRange{minimum: 30, maximum: rate, preferred: rate})
				link.Send(glassSel("addToRunLoop:forMode:"), objc.ID(objc.GetClass("NSRunLoop")).Send(glassSel("mainRunLoop")), appleCommonModes())
				g.ticker = link.Send(glassSel("retain"))
			}
		}
		if g.ticker != 0 {
			g.ticker.Send(glassSel("setPaused:"), false)
		}
	} else if g.ticker != 0 {
		g.ticker.Send(glassSel("setPaused:"), true)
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
	config := objc.ID(objc.GetClass("UIImageSymbolConfiguration")).Send(glassSel("configurationWithPointSize:weight:scale:"), size*0.78, int64(6), int64(2))
	image := objc.ID(objc.GetClass("UIImage")).Send(glassSel("systemImageNamed:withConfiguration:"), lensString("chevron.down"), config)
	l.chevronWidth = objc.Send[struct{ width, height float64 }](image, glassSel("size")).width
	l.chevron.Send(glassSel("setImage:"), image)
	l.chevron.Send(glassSel("setPreferredSymbolConfiguration:"), config)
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
