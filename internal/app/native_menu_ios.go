//go:build ios

package app

import (
	"github.com/ebitengine/purego/objc"
	"github.com/nsgo-dev/nsgo/apple"
	"github.com/nsgo-dev/nsgo/core"
)

type iosNativeMenu struct {
	cx         *core.NativeContext
	button     objc.ID
	revision   uint64
	action     bool
	selected   bool
	hasSpec    bool
	lastSpec   nativeMenuButtonSpec
	avatarPath string
	avatar     objc.ID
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
	btn.Send(menuSel("setClipsToBounds:"), false)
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
	case "enabled":
		m.button.Send(menuSel("setEnabled:"), value.(bool))
	case "action":
		if !m.action {
			m.action = true
			m.onPress(func() {
				if m.cx != nil {
					m.cx.Emit("press", nil)
				}
			})
		}
	case "items":
		m.button.Send(menuSel("setShowsMenuAsPrimaryAction:"), true)
		items := value.(nativeMenuItems)
		m.revision = items.revision
		m.rebuildMenu(items)
	}
}

func (m *iosNativeMenu) onPress(press func()) {
	block := apple.NewBlock(func(_ objc.Block, _ objc.ID) { press() })
	action := objc.ID(objc.GetClass("UIAction")).Send(menuSel("actionWithHandler:"), block)
	block.Release()
	m.button.Send(menuSel("addAction:forControlEvents:"), action, uint64(1<<13)) // PrimaryActionTriggered
}

func (m *iosNativeMenu) applyButtonConfig(spec nativeMenuButtonSpec) {
	if m.hasSpec && m.lastSpec == spec {
		return
	}
	hiddenChanged := (!m.hasSpec && spec.Hidden) || (m.hasSpec && m.lastSpec.Hidden != spec.Hidden)
	if hiddenChanged {
		m.button.Send(menuSel("setHidden:"), spec.Hidden)
	}
	selectionChanged := m.hasSpec && m.lastSpec.Selected != spec.Selected
	var cfg objc.ID
	if m.hasSpec && m.lastSpec.Style == spec.Style && !(hiddenChanged && !spec.Hidden) {
		cfg = m.button.Send(menuSel("configuration"))
	}
	if cfg == 0 {
		cfgClass := objc.ID(objc.GetClass("UIButtonConfiguration"))
		factory := "glassButtonConfiguration"
		switch spec.Style {
		case "clear":
			factory = "clearGlassButtonConfiguration"
		case "plain":
			factory = "plainButtonConfiguration"
		case "gray":
			factory = "grayButtonConfiguration"
		case "prominent":
			factory = "prominentGlassButtonConfiguration"
		}
		cfg = cfgClass.Send(menuSel(factory))
		// UIButtonConfigurationCornerStyleCapsule = 4, UIButtonConfigurationSizeSmall = 1
		cfg.Send(menuSel("setCornerStyle:"), int64(4))
		cfg.Send(menuSel("setButtonSize:"), int64(1))
	}
	m.hasSpec = true
	m.lastSpec = spec
	colors := objc.ID(objc.GetClass("UIColor"))
	ink := colors.Send(menuSel("labelColor"))
	color := func(c core.Color) objc.ID {
		r, g, b, a := c.Components()
		return colors.Send(menuSel("colorWithRed:green:blue:alpha:"), r, g, b, a)
	}
	if spec.Tint != 0 {
		cfg.Send(menuSel("setBaseBackgroundColor:"), color(spec.Tint))
	} else {
		cfg.Send(menuSel("setBaseBackgroundColor:"), objc.ID(0))
	}
	if spec.Ink != 0 {
		ink = color(spec.Ink)
	}
	cfg.Send(menuSel("setBaseForegroundColor:"), ink)
	alignment, weight := int64(0), float64(0.23) // center, semibold
	if spec.Stacked {
		weight = 0
		cfg.Send(menuSel("setContentInsets:"), struct{ top, leading, bottom, trailing float64 }{})
	} else if spec.Leading {
		alignment, weight = 4, 0 // leading, regular
		cfg.Send(menuSel("setContentInsets:"), struct{ top, leading, bottom, trailing float64 }{leading: 14, trailing: 14})
	} else if spec.Compact {
		// The layout sizer supplies the capsule's padding.
		cfg.Send(menuSel("setContentInsets:"), struct{ top, leading, bottom, trailing float64 }{})
	}
	m.button.Send(menuSel("setContentHorizontalAlignment:"), alignment)
	if spec.Title != "" {
		font := objc.ID(objc.GetClass("UIFont")).Send(menuSel("systemFontOfSize:weight:"), spec.FontSize, weight)
		attrs := objc.ID(objc.GetClass("NSDictionary")).Send(menuSel("dictionaryWithObject:forKey:"), font, menuNSString("NSFont"))
		title := objc.ID(objc.GetClass("NSAttributedString")).Send(menuSel("alloc")).Send(menuSel("initWithString:attributes:"), menuNSString(spec.Title), attrs)
		cfg.Send(menuSel("setAttributedTitle:"), title)
		title.Send(menuSel("release"))
		cfg.Send(menuSel("setTitleLineBreakMode:"), int64(4)) // NSLineBreakByTruncatingTail
	} else {
		cfg.Send(menuSel("setAttributedTitle:"), objc.ID(0))
	}
	if spec.Icon != "" {
		size, weight := 17.0, int64(5) // UIImageSymbolWeightMedium
		if spec.Title != "" {
			size, weight = spec.FontSize*0.78, 6 // UIImageSymbolWeightSemibold
			if spec.Stacked {
				size, weight = 13.5, 5
				cfg.Send(menuSel("setImagePlacement:"), uint64(1)) // NSDirectionalRectEdgeTop
			} else if spec.Leading {
				size, weight = 17, 5
			} else if spec.Style != "prominent" || spec.Compact {
				cfg.Send(menuSel("setImagePlacement:"), uint64(8)) // NSDirectionalRectEdgeTrailing
			} else {
				size = spec.FontSize
			}
			gap := 4.0
			if spec.Stacked {
				gap = 2
			} else if spec.Leading {
				gap = 8
			}
			cfg.Send(menuSel("setImagePadding:"), gap)
		}
		var symbol objc.ID
		if spec.Title != "" {
			// Pin UIImageSymbolScaleMedium (2) explicitly so UIButton doesn't
			// promote an unspecified scale to Large (1.26x) on handoff.
			symbol = objc.ID(objc.GetClass("UIImageSymbolConfiguration")).Send(menuSel("configurationWithPointSize:weight:scale:"), size, weight, int64(2))
		} else {
			symbol = objc.ID(objc.GetClass("UIImageSymbolConfiguration")).Send(menuSel("configurationWithPointSize:weight:"), size, weight)
		}
		image := objc.ID(objc.GetClass("UIImage")).Send(menuSel("systemImageNamed:withConfiguration:"), menuNSString(spec.Icon), symbol)
		cfg.Send(menuSel("setImage:"), image)
		if spec.Title != "" {
			cfg.Send(menuSel("setPreferredSymbolConfigurationForImage:"), symbol)
		} else {
			cfg.Send(menuSel("setPreferredSymbolConfigurationForImage:"), objc.ID(0))
		}
	} else if spec.ImagePath == "" {
		cfg.Send(menuSel("setImage:"), objc.ID(0))
		cfg.Send(menuSel("setPreferredSymbolConfigurationForImage:"), objc.ID(0))
	}
	if image := m.avatarImage(spec.ImagePath); image != 0 {
		cfg.Send(menuSel("setContentInsets:"), struct{ top, leading, bottom, trailing float64 }{})
		cfg.Send(menuSel("setImage:"), image)
	}
	if selectionChanged || (hiddenChanged && !spec.Hidden) {
		// UIKit can crossfade the old title snapshot at its pressed position
		// against the new title when changing glass configurations on release,
		// and when revealing a previously hidden docked menu button we want the
		// fresh glass configuration laid out immediately without fade-in lag.
		update := apple.NewBlock(func(objc.Block) {
			m.button.Send(menuSel("setConfiguration:"), cfg)
			m.button.Send(menuSel("layoutIfNeeded"))
		})
		objc.ID(objc.GetClass("UIView")).Send(menuSel("performWithoutAnimation:"), update)
		update.Release()
	} else {
		m.button.Send(menuSel("setConfiguration:"), cfg)
	}
	if spec.Selected != m.selected {
		m.selected = spec.Selected
		const selectedTrait = uint64(1 << 3) // UIAccessibilityTraitSelected
		traits := objc.Send[uint64](m.button, menuSel("accessibilityTraits"))
		if spec.Selected {
			traits |= selectedTrait
		} else {
			traits &^= selectedTrait
		}
		m.button.Send(menuSel("setAccessibilityTraits:"), traits)
	}
}

// Use a 32pt original-rendering image inside the same button as its glass.
func (m *iosNativeMenu) avatarImage(path string) objc.ID {
	if m.avatarPath == path {
		return m.avatar
	}
	m.avatarPath = path
	if m.avatar != 0 {
		m.avatar.Send(menuSel("release"))
		m.avatar = 0
	}
	if path == "" {
		return 0
	}
	image := objc.ID(objc.GetClass("UIImage")).Send(menuSel("imageWithContentsOfFile:"), menuNSString(path))
	if image == 0 {
		return 0
	}
	type imageSize struct{ width, height float64 }
	type imageRect struct{ x, y, width, height float64 }
	size := objc.Send[imageSize](image, menuSel("size"))
	const side = 32.0
	scale := side / min(size.width, size.height)
	w, h := size.width*scale, size.height*scale
	bounds := imageRect{width: side, height: side}
	renderer := objc.ID(objc.GetClass("UIGraphicsImageRenderer")).Send(menuSel("alloc")).Send(menuSel("initWithSize:"), imageSize{side, side})
	draw := apple.NewBlock(func(_ objc.Block, _ objc.ID) {
		circle := objc.ID(objc.GetClass("UIBezierPath")).Send(menuSel("bezierPathWithOvalInRect:"), bounds)
		circle.Send(menuSel("addClip"))
		image.Send(menuSel("drawInRect:"), imageRect{(side - w) / 2, (side - h) / 2, w, h})
	})
	picture := renderer.Send(menuSel("imageWithActions:"), draw)
	draw.Release()
	renderer.Send(menuSel("release"))
	m.avatar = picture.Send(menuSel("imageWithRenderingMode:"), int64(1)).Send(menuSel("retain")) // always original
	return m.avatar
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
	m.avatarImage("")
	if m.button != 0 {
		m.button.Send(menuSel("setMenu:"), objc.ID(0))
		m.button.Send(menuSel("release"))
		m.button = 0
	}
}
