//go:build ios

package app

import (
	"github.com/ebitengine/purego/objc"
	"github.com/nsgo-dev/nsgo/apple"
	"github.com/nsgo-dev/nsgo/core"
)

type iosNativeMenu struct {
	cx       *core.NativeContext
	button   objc.ID
	revision uint64
}

func menuSel(name string) objc.SEL { return objc.RegisterName(name) }

func menuNSString(s string) objc.ID {
	return objc.ID(objc.GetClass("NSString")).Send(menuSel("stringWithUTF8String:"), s)
}

func newIOSNativeMenu(cx *core.NativeContext) core.NativeComponent {
	// UIButtonTypeCustom = 0
	btn := objc.ID(objc.GetClass("UIButton")).Send(menuSel("buttonWithType:"), int64(0))
	btn.Send(menuSel("retain"))
	clear := objc.ID(objc.GetClass("UIColor")).Send(menuSel("clearColor"))
	btn.Send(menuSel("setBackgroundColor:"), clear)
	btn.Send(menuSel("setShowsMenuAsPrimaryAction:"), true)
	return &iosNativeMenu{cx: cx, button: btn}
}

func (m *iosNativeMenu) View() any           { return uintptr(m.button) }
func (m *iosNativeMenu) Command(string, any) {}

func (m *iosNativeMenu) SetProp(name string, value any) {
	switch name {
	case "label":
		m.button.Send(menuSel("setAccessibilityLabel:"), menuNSString(value.(string)))
	case "button":
		m.applyButtonConfig(value.(nativeMenuButtonSpec))
	case "items":
		items := value.(nativeMenuItems)
		m.revision = items.revision
		m.rebuildMenu(items)
	}
}

func (m *iosNativeMenu) applyButtonConfig(spec nativeMenuButtonSpec) {
	cfgClass := objc.ID(objc.GetClass("UIButtonConfiguration"))
	factory := "glassButtonConfiguration"
	if spec.Style == "gray" {
		factory = "grayButtonConfiguration"
	}
	cfg := cfgClass.Send(menuSel(factory))
	// UIButtonConfigurationCornerStyleCapsule = 4, UIButtonConfigurationSizeSmall = 1
	cfg.Send(menuSel("setCornerStyle:"), int64(4))
	cfg.Send(menuSel("setButtonSize:"), int64(1))
	cfg.Send(menuSel("setBaseForegroundColor:"), objc.ID(objc.GetClass("UIColor")).Send(menuSel("labelColor")))
	if spec.Title != "" {
		font := objc.ID(objc.GetClass("UIFont")).Send(menuSel("systemFontOfSize:weight:"), spec.FontSize, float64(0.23))
		attrs := objc.ID(objc.GetClass("NSDictionary")).Send(menuSel("dictionaryWithObject:forKey:"), font, menuNSString("NSFont"))
		title := objc.ID(objc.GetClass("NSAttributedString")).Send(menuSel("alloc")).Send(menuSel("initWithString:attributes:"), menuNSString(spec.Title), attrs)
		cfg.Send(menuSel("setAttributedTitle:"), title)
		title.Send(menuSel("release"))
		cfg.Send(menuSel("setTitleLineBreakMode:"), int64(4)) // NSLineBreakByTruncatingTail
	}
	if spec.Icon != "" {
		size, weight := 17.0, int64(5) // UIImageSymbolWeightMedium
		if spec.Title != "" {
			size, weight = spec.FontSize*0.78, 6               // UIImageSymbolWeightSemibold
			cfg.Send(menuSel("setImagePlacement:"), uint64(8)) // NSDirectionalRectEdgeTrailing
			cfg.Send(menuSel("setImagePadding:"), float64(4))
		}
		symbol := objc.ID(objc.GetClass("UIImageSymbolConfiguration")).Send(menuSel("configurationWithPointSize:weight:"), size, weight)
		image := objc.ID(objc.GetClass("UIImage")).Send(menuSel("systemImageNamed:withConfiguration:"), menuNSString(spec.Icon), symbol)
		cfg.Send(menuSel("setImage:"), image)
	}
	m.button.Send(menuSel("setConfiguration:"), cfg)
}

func (m *iosNativeMenu) rebuildMenu(items nativeMenuItems) {
	uiActionClass := objc.ID(objc.GetClass("UIAction"))
	uiMenuClass := objc.ID(objc.GetClass("UIMenu"))
	uiImageClass := objc.ID(objc.GetClass("UIImage"))
	array := objc.ID(objc.GetClass("NSMutableArray")).Send(menuSel("new"))
	defer array.Send(menuSel("release"))
	for i, spec := range items.specs {
		selection := nativeMenuSelection{revision: items.revision, index: i}
		var img objc.ID
		if spec.Icon != "" {
			img = uiImageClass.Send(menuSel("systemImageNamed:"), menuNSString(spec.Icon))
		}
		block := apple.NewBlock(func(_ objc.Block, _ objc.ID) {
			if m.cx != nil && m.revision == selection.revision {
				m.cx.Emit("select", selection)
			}
		})
		action := uiActionClass.Send(
			menuSel("actionWithTitle:image:identifier:handler:"),
			menuNSString(spec.Title),
			img,
			objc.ID(0),
			block,
		)
		block.Release()
		if action == 0 {
			continue
		}
		if spec.Checked {
			// UIMenuElementStateOn = 1
			action.Send(menuSel("setState:"), int64(1))
		}
		var attrs uint64
		if spec.Disabled {
			attrs |= 1 << 0 // UIMenuElementAttributesDisabled
		}
		if spec.Destructive {
			attrs |= 1 << 1 // UIMenuElementAttributesDestructive
		}
		if attrs != 0 {
			action.Send(menuSel("setAttributes:"), attrs)
		}
		array.Send(menuSel("addObject:"), action)
	}
	menu := uiMenuClass.Send(menuSel("menuWithTitle:children:"), menuNSString(""), array)
	m.button.Send(menuSel("setMenu:"), menu)
}

func (m *iosNativeMenu) Close() {
	m.cx = nil
	if m.button != 0 {
		m.button.Send(menuSel("setMenu:"), objc.ID(0))
		m.button.Send(menuSel("release"))
		m.button = 0
	}
}
