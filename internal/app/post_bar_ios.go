//go:build ios

package app

import (
	"github.com/ebitengine/purego/objc"
	"github.com/nsgo-dev/nsgo/core"
)

type iosPostActions struct {
	view    objc.ID
	buttons [4]*iosNativeMenu
}

func newIOSPostActions(cx *core.NativeContext) core.NativeComponent {
	effect := objc.ID(objc.GetClass("UIGlassEffect")).Send(glassSel("effectWithStyle:"), glassVariant(false))
	effect.Send(glassSel("setInteractive:"), true)
	view := objc.ID(objc.GetClass("UIVisualEffectView")).Send(glassSel("alloc")).Send(glassSel("initWithEffect:"), effect)
	layer := view.Send(glassSel("layer"))
	layer.Send(glassSel("setCornerCurve:"), menuNSString("continuous"))
	layer.Send(glassSel("setCornerRadius:"), float64(glassActionBarHeight/2))

	content := view.Send(glassSel("contentView"))
	stack := objc.ID(objc.GetClass("UIStackView")).Send(glassSel("new"))
	stack.Send(glassSel("setTranslatesAutoresizingMaskIntoConstraints:"), false)
	stack.Send(glassSel("setDistribution:"), int64(1)) // fill equally
	stack.Send(glassSel("setSpacing:"), float64(2))
	content.Send(glassSel("addSubview:"), stack)
	stack.Send(glassSel("release"))
	pin := func(anchor string, inset float64) {
		from := stack.Send(glassSel(anchor))
		to := content.Send(glassSel(anchor))
		from.Send(glassSel("constraintEqualToAnchor:constant:"), to, inset).Send(glassSel("setActive:"), true)
	}
	pin("leadingAnchor", 8)
	pin("trailingAnchor", -8)
	pin("topAnchor", 1)
	pin("bottomAnchor", -1)

	g := &iosPostActions{view: view}
	for i := range g.buttons {
		button := newIOSNativeMenu(cx).(*iosNativeMenu)
		button.onPress(func() {
			if button.cx != nil {
				button.cx.Emit("press", i)
			}
		})
		stack.Send(glassSel("addArrangedSubview:"), button.button)
		g.buttons[i] = button
	}
	return g
}

func (g *iosPostActions) View() any           { return uintptr(g.view) }
func (g *iosPostActions) Command(string, any) {}

func (g *iosPostActions) SetProp(name string, value any) {
	if name == "actions" {
		for i, spec := range value.([4]iosPostActionSpec) {
			b := g.buttons[i]
			b.SetProp("label", spec.label)
			b.applyButtonConfig(spec.button)
			title := b.button.Send(glassSel("titleLabel"))
			title.Send(glassSel("setAdjustsFontSizeToFitWidth:"), true)
			title.Send(glassSel("setMinimumScaleFactor:"), float64(0.7))
			b.button.Send(glassSel("setAccessibilityValue:"), menuNSString(spec.button.Title))
		}
	}
}

func (g *iosPostActions) Close() {
	for _, button := range g.buttons {
		button.Close()
	}
	g.view.Send(glassSel("release"))
}
