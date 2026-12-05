package app

import (
	"math"
	"time"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
)

// option is a choice of a menu or a row of chips, by its value.
type option struct {
	label, value string
}

type menuTrigger struct {
	face        core.View
	systemImage string
}

func actionPopup(placement core.Placement, align core.Align, name string, source menuTrigger, items ...core.Node) core.Node {
	trigger := source.face
	if iosGlassUI {
		var button func() nativeMenuButtonSpec
		if source.systemImage != "" {
			button = func() nativeMenuButtonSpec { return nativeMenuButtonSpec{Style: "glass", Icon: source.systemImage} }
		}
		return nativeMenuTrigger(titled(name), "", core.Style{FlexShrink: core.NoShrink}, trigger, button, func(cx *core.Scope) []nativeMenuAction {
			return collectNativeMenuActions(cx, nil, items...)
		})
	}
	trigger.Style.Overflow = core.Hidden
	style := core.Style{FlexShrink: core.NoShrink}
	if hoverable {
		style.Group, style.Cursor = "menu", core.CursorPointer
	}
	popupClass := "bg-surface-container-high"
	popupStyle := core.Style{CornerRadius: 12, Padding: core.Symmetric(4, 0),
		ShadowRadius: 3, ShadowColor: core.RGBA(0, 0.25)}
	offset := core.Points(4)
	if glassUI {
		popupClass = ""
		offset = 6
		popupStyle = glassRegular(14, false).Merge(core.Style{
			Padding: core.Symmetric(6, 4), Overflow: core.Hidden,
			Shadows: []core.BoxShadow{
				{Offset: core.Point{Y: 6}, Blur: 20, Color: core.RGBA(0, 0.18)},
			},
		})
	}
	return withMenuMotion(base.Menu{
		Placement: placement, Align: align, Offset: offset, Margin: 8, Label: name,
		Style:      style,
		PopupClass: popupClass,
		PopupStyle: popupStyle,
		Trigger:    menuFace(trigger), Children: items,
	})
}

// menuFace lays the state layer over a menu's trigger. The layer follows
// the menu's own button, the group, which takes the pointer.
func menuFace(trigger core.View) core.View {
	face := hoverGroup(trigger, "menu", fillAbs)
	face.Style.Group = ""
	return face
}

// menuIcon is the 48dp round face of an icon that opens a menu, or a 40pt
// circular interactive Liquid Glass button on iOS / macOS.
func menuIcon(glyph *symbol, class string) menuTrigger {
	size, iconSize := core.Points(48), core.Points(24)
	if glassUI {
		size, iconSize = 40, 22
	}
	face := core.View{
		Style: core.Style{Width: core.Pt(size), Height: core.Pt(size), CornerRadius: size / 2,
			AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, Overflow: core.Hidden},
		Children: []core.Node{icon(glyph, iconSize, class)},
	}
	if glassUI && !iosGlassUI {
		face.StyleFunc = func() core.Style { return macGlassButtonStyle(size/2, true) }
	}
	return menuTrigger{face: face, systemImage: menuSymbol(glyph)}
}

func withMenuMotion(menu base.Menu) base.Menu {
	if glassUI {
		// Mounting a Liquid Glass popup at StartingStyle Opacity 0 prevents
		// UIKit/AppKit from compositing the glass backdrop cleanly; animate position only.
		menu.PopupStyle.Transition = core.Transition{Duration: 140 * time.Millisecond,
			Easing: core.Curve{X1: 0, Y1: 0, X2: 0.2, Y2: 1}, Properties: core.TransitionTransform}
		menu.StartingStyle = core.Style{Transform: core.Transform{TranslateY: -6}}
		menu.EndingStyle = menu.StartingStyle
		return menu
	}
	origin := core.ObjectPosition{X: core.PositionStart, Y: core.PositionStart}
	if menu.Align == core.AlignEnd {
		origin.X = core.PositionEnd
	}
	menu.PopupStyle.TransformOrigin = origin
	menu.PopupStyle.Transition = core.Transition{Duration: 120 * time.Millisecond,
		Easing: core.Curve{X1: 0, Y1: 0, X2: 0.2, Y2: 1}, Properties: core.TransitionOpacity | core.TransitionTransform}
	menu.StartingStyle = core.Style{Opacity: core.Alpha(0), Transform: core.Transform{Scale: 0.8}}
	menu.EndingStyle = menu.StartingStyle
	menu.EndingStyle.Transition = core.Transition{Duration: 75 * time.Millisecond,
		Easing: core.Linear, Properties: core.TransitionOpacity | core.TransitionTransform}
	return menu
}

type popupItem struct {
	base.MenuItem
	glyph *symbol
}

func popupAction(glyph *symbol, name string, action func()) popupItem {
	return popupItem{glyph: glyph, MenuItem: base.MenuItem{
		Label: name, OnSelect: action,
		Style: core.Style{Direction: core.Row, Height: core.Pt(48), MinWidth: core.Pt(144),
			Padding: core.Symmetric(0, 12), Gap: 8, AlignItems: core.AlignCenter},
		Children: []core.Node{icon(glyph, 20, "text-on-surface-variant"), label(name, textSecondary, 500, "text-on-surface")},
	}}
}

func iconActionPopup(name string, face core.Node, items func() []popupItem) core.Node {
	return core.Func(func(cx *core.Scope) core.Node {
		if isIOSGlass(cx) {
			trigger := core.View{
				Style: glassRegular(20, true).Merge(core.Style{
					Width: core.Pt(40), Height: core.Pt(40),
					AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, Overflow: core.Hidden,
				}),
				Children: []core.Node{face},
			}
			return nativeMenuTrigger(titled(name), "", core.Style{FlexShrink: core.NoShrink}, trigger, nil, func(*core.Scope) []nativeMenuAction {
				choices := items()
				out := make([]nativeMenuAction, len(choices))
				for i, item := range choices {
					out[i] = item.nativeAction()
				}
				return out
			})
		}
		open := core.NewSignal(cx, false)
		var anchor, panel core.Ref
		close := func() {
			if panel.HoldsFocus() {
				anchor.Focus()
			}
			open.Set(false)
		}
		var keyboard bool
		button := iconButtonFace(name, func() { open.Set(!open.GetUntracked()) }, face)
		press := button.OnPress
		button.OnPress = func(event core.PressEvent) {
			keyboard = event.Keyboard
			press(event)
		}
		button.Ref, button.Expanded, button.ShowsExpanded = &anchor, open.Get, true
		return core.Group{button, core.Show{When: open.Get, Then: func(cx *core.Scope) core.Node {
			choices := items()
			refs := make([]core.Ref, len(choices))
			moveFocus := func(step int) {
				start := -1
				if step < 0 {
					start = 0
				}
				for i := range refs {
					if refs[i].HoldsFocus() {
						start = i
						break
					}
				}
				for n := range choices {
					i := (start + step*(n+1) + len(choices)) % len(choices)
					item := choices[i]
					if item.Disabled == nil || !item.Disabled() {
						refs[i].Focus()
						return
					}
				}
			}
			if keyboard {
				cx.Post(func() { moveFocus(1) })
			}
			rows := make([]core.Node, 0, len(choices))
			for i, item := range choices {
				role := item.Role
				if role == core.RoleNone {
					role = core.RoleMenuItem
					if item.Checked != nil {
						role = core.RoleMenuItemCheckbox
					}
				}
				rows = append(rows, core.View{
					Ref: &refs[i], Role: role, Label: item.Label, Style: item.Style,
					Disabled: item.Disabled, Checked: item.Checked, Children: item.Children,
					OnPress: func(core.PressEvent) { close(); item.OnSelect() },
					OnKeyDown: func(event core.KeyEvent) bool {
						switch event.Key {
						case "down":
							moveFocus(1)
						case "up":
							moveFocus(-1)
						default:
							return false
						}
						return true
					},
				})
			}
			style := core.Style{CornerRadius: 12, Padding: core.Symmetric(4, 0),
				ShadowRadius: 3, ShadowColor: core.RGBA(0, 0.25),
				TransformOrigin: core.ObjectPosition{X: core.PositionEnd, Y: core.PositionStart}}
			if !cx.Env().ReduceMotion() {
				progress := core.NewAnimatedValue(cx, 0)
				style.Animated = &core.AnimatedStyle{Opacity: progress, Scale: core.Add(core.Constant(0.8), core.Mul(progress, core.Constant(0.2)))}
				cx.StartAnimation(core.Timing(progress, 1, core.TimingConfig{Duration: 120 * time.Millisecond,
					Easing: core.BezierEasing(core.Curve{X2: 0.2, Y2: 1})}), nil)
			}
			overlayClass := "bg-surface-container-high"
			if isGlassUI(cx) {
				overlayClass = ""
				style = glassRegular(14, false).Merge(core.Style{
					Padding: core.Symmetric(6, 4), Overflow: core.Hidden,
					Shadows: []core.BoxShadow{
						{Offset: core.Point{Y: 6}, Blur: 20, Color: core.RGBA(0, 0.18)},
					},
				})
			}
			return core.Overlay{Anchor: &anchor, Ref: &panel, Placement: core.PlaceBottom, Align: core.AlignEnd, Offset: 6, Margin: 8,
				Class: overlayClass, Style: style, Label: name, Role: core.RoleMenu,
				OnCancel: close, OnPressOutside: func(core.Point) { open.Set(false) }, Children: rows}
		}}}
	})
}

// optionMenu is a Material 3 menu of options behind an outlined button that
// shows the selected one: a 32dp button in a 48dp press area. The menu opens
// against the button, as Material 3's dropdown menus do: a 4dp-round
// surface-container panel at level 2, 48dp items with a 24dp leading check.
// It scales up from the button's corner as it fades in, and fades out
// faster, with Compose Material 3's timings.
type optionMenuNode struct {
	TestID string
	menu   base.Menu
	ios    func(testID string) core.Node
}

func (n optionMenuNode) Render(cx *core.Scope) core.Node {
	if n.ios != nil {
		return n.ios(n.TestID)
	}
	m := n.menu
	m.TestID = n.TestID
	return m
}

type optionMenuVariant uint8

const (
	optionMenuDefault optionMenuVariant = iota
	optionMenuInBar
	optionMenuCompactPill
)

func optionMenu(cx *core.Scope, name string, align core.Align, options []option, selected func() string, apply func(string)) optionMenuNode {
	return optionMenuStyled(cx, name, align, options, selected, apply, optionMenuDefault)
}

// optionMenuEmbedded renders optionMenu inside an existing Liquid Glass bar
// without nesting a second glass surface inside the bar.
func optionMenuEmbedded(cx *core.Scope, name string, align core.Align, options []option, selected func() string, apply func(string)) optionMenuNode {
	return optionMenuStyled(cx, name, align, options, selected, apply, optionMenuInBar)
}

// optionMenuCompact renders optionMenu at the compact 13pt glass pill scale
// used alongside searchFilterChips. Non-glass platforms keep the standard M3 pill.
func optionMenuCompact(cx *core.Scope, name string, align core.Align, options []option, selected func() string, apply func(string)) optionMenuNode {
	return optionMenuStyled(cx, name, align, options, selected, apply, optionMenuCompactPill)
}

func optionMenuStyled(cx *core.Scope, name string, align core.Align, options []option, selected func() string, apply func(string), variant optionMenuVariant) optionMenuNode {
	const press, button = 48, 32
	value := func() string { return optionLabel(options, selected()) }
	fontSize := textSecondary
	lineH := lineHeight(textSecondary)
	if variant == optionMenuCompactPill && isGlassUI(cx) {
		fontSize = searchFilterChipFont
		lineH = searchFilterChipLine
	}
	labelStyle := core.Style{FontSize: zoomed(fontSize), LineHeight: zoomed(lineH), FontWeight: 500}
	if isIOSGlass(cx) {
		btnStyleName := "glass"
		sizerPadX := core.Points(16)
		minH, padY := core.Points(34), core.Points(12)
		pressHeight := core.Points(press)
		switch variant {
		case optionMenuInBar:
			btnStyleName = "gray"
			sizerPadX = 12
			minH, padY = 32, 10
			pressHeight = 40
		case optionMenuCompactPill:
			minH, padY = 32, 12
		}
		sizerHeight := scaledPillHeight(cx, lineH, minH, padY)
		iconBox := max(core.Points(12), core.Points(math.Ceil(float64(fontSize*effectiveTextScale(cx))*0.85)))
		// Sizer matches the native UIButton capsule width so neighboring flex
		// layouts reserve exact room; UIButtonConfiguration draws the glass pill.
		pill := core.View{
			Style: core.Style{
				Direction: core.Row, Height: core.Pt(sizerHeight), Padding: core.Symmetric(0, sizerPadX), Gap: 6,
				CornerRadius: sizerHeight / 2, AlignItems: core.AlignCenter, Overflow: core.Hidden,
			},
			Children: []core.Node{
				core.Text{ContentFunc: value, MaxLines: 1, Class: "text-on-surface", Style: labelStyle},
				core.View{Style: core.Style{Width: core.Pt(iconBox), Height: core.Pt(iconBox)}},
			},
		}
		return optionMenuNode{
			ios: func(testID string) core.Node {
				btn := nativeMenuTrigger(
					func() string { return name + "，" + value() },
					testID,
					core.Style{FlexShrink: core.NoShrink},
					pill,
					func() nativeMenuButtonSpec {
						return nativeMenuButtonSpec{
							Style:    btnStyleName,
							Title:    value(),
							Icon:     "chevron.down",
							FontSize: float64(fontSize * effectiveTextScale(cx)),
						}
					},
					func(*core.Scope) []nativeMenuAction {
						cur := selected()
						out := make([]nativeMenuAction, len(options))
						for i, opt := range options {
							v := opt.value
							out[i] = nativeMenuAction{
								spec: nativeMenuItemSpec{
									Title:   opt.label,
									Checked: cur == v,
								},
								onSelect: func() { apply(v) },
							}
						}
						return out
					},
				)
				return core.View{
					Style:    core.Style{FlexShrink: core.NoShrink, Height: core.Pt(max(pressHeight, sizerHeight)), JustifyContent: core.JustifyCenter},
					Children: []core.Node{btn},
				}
			},
		}
	}
	items := make([]core.Node, len(options))
	for i, opt := range options {
		active := func() bool { return selected() == opt.value }
		items[i] = base.MenuItem{Label: opt.label, Role: core.RoleMenuItemRadio, Checked: active,
			OnSelect: func() { apply(opt.value) },
			Style: core.Style{Height: core.Pt(48), Padding: core.Symmetric(0, 12), Direction: core.Row, Gap: 12, AlignItems: core.AlignCenter,
				MinWidth: core.Pt(168), MaxWidth: core.Pt(280)},
			Children: []core.Node{
				core.View{Style: core.Style{Width: core.Pt(24), Height: core.Pt(24)}, Children: []core.Node{
					core.Show{When: active, Then: func(*core.Scope) core.Node { return icon(&symbols.Check, 24, "text-on-surface-variant") }},
				}},
				label(opt.label, textBody, 400, "text-on-surface"),
			}}
	}
	open := core.NewSignal(cx, false)
	popupClass := "bg-surface-container"
	popup := core.Style{CornerRadius: 4, Padding: core.Symmetric(8, 0)}
	if isMacGlass(cx) {
		popupClass = ""
		popup = glassRegular(14, false).Merge(core.Style{
			Padding: core.Symmetric(6, 4), Overflow: core.Hidden,
			Shadows: []core.BoxShadow{
				{Offset: core.Point{Y: 6}, Blur: 20, Color: core.RGBA(0, 0.18)},
			},
		})
	} else if cx.Env().OS() == core.OSAndroid {
		// Android maps ShadowRadius to native elevation and composites it with the popup.
		popup.ShadowRadius, popup.ShadowColor = 3, core.RGB(0)
	} else {
		popup.Shadows = []core.BoxShadow{
			{Offset: core.Point{Y: 1}, Blur: 2, Color: core.RGBA(0, 0.30)},
			{Offset: core.Point{Y: 2}, Blur: 6, Spread: 2, Color: core.RGBA(0, 0.15)},
		}
	}
	pillStyle := core.Style{Height: core.Pt(button), Padding: core.Symmetric(0, 8), Gap: 4, AlignItems: core.AlignCenter, BorderWidth: 1, CornerRadius: 8}
	pillClass := "border-outline-variant"
	textClass := "text-on-surface-variant"
	macPillH := core.Points(34)
	if isMacGlass(cx) {
		textClass = "text-on-surface"
		switch variant {
		case optionMenuInBar:
			macPillH = scaledPillHeight(cx, lineH, 30, 10)
			pillClass = "bg-on-surface/8"
			pillStyle = core.Style{
				Height: core.Pt(macPillH), Padding: core.Symmetric(0, 10), Gap: 4,
				CornerRadius: macPillH / 2, BorderCurve: core.BorderCurveContinuous,
				AlignItems: core.AlignCenter, Overflow: core.Hidden,
			}
		case optionMenuCompactPill:
			macPillH = scaledPillHeight(cx, lineH, 32, 12)
			pillClass = ""
			pillStyle = glassRegular(macPillH/2, true).Merge(core.Style{
				Height: core.Pt(macPillH), Padding: core.Symmetric(0, 10), Gap: 4,
				AlignItems: core.AlignCenter, Overflow: core.Hidden,
			})
		default:
			macPillH = scaledPillHeight(cx, lineH, 34, 12)
			pillClass = ""
			pillStyle = glassRegular(macPillH/2, true).Merge(core.Style{
				Height: core.Pt(macPillH), Padding: core.Symmetric(0, 12), Gap: 4,
				AlignItems: core.AlignCenter, Overflow: core.Hidden,
			})
		}
	}
	trailingIcon := core.View{Style: core.Style{Width: core.Pt(18), Height: core.Pt(18),
		Transition: core.Transition{Duration: 120 * time.Millisecond, Easing: emphasized, Properties: core.TransitionTransform}},
		StyleFunc: func() core.Style {
			if open.Get() {
				return core.Style{Transform: core.Transform{Rotate: 270}}
			}
			return core.Style{Transform: core.Transform{Rotate: 90}}
		},
		Children: []core.Node{icon(&symbols.ChevronRight, 18, "text-on-surface-variant")}}
	menuOffset := core.Points(-(press - button) / 2)
	triggerH := core.Points(press)
	if isMacGlass(cx) {
		triggerH = macPillH
		menuOffset = 8
	}
	return optionMenuNode{menu: withMenuMotion(base.Menu{Placement: core.PlaceBottom, Align: align, Margin: 8,
		// The anchor is the press area; the panel meets the button's bottom.
		Offset:       menuOffset,
		Open:         open.Get,
		OnOpenChange: func(v bool, _ base.Reason) { open.Set(v) },
		LabelFunc:    func() string { return name + "，" + value() },
		Style:        core.Style{FlexShrink: core.NoShrink, Height: core.Pt(triggerH)},
		PopupClass:   popupClass,
		PopupStyle:   popup,
		// Menu uses the bounds of its trigger content. Give the content the full touch height.
		Trigger: core.View{Style: core.Style{Height: core.Pt(triggerH), JustifyContent: core.JustifyCenter},
			Children: []core.Node{row(pillStyle, pillClass,
				core.Text{ContentFunc: value, MaxLines: 1, Class: textClass, Style: labelStyle},
				trailingIcon)}},
		Children: items})}
}

func optionLabel(options []option, value string) string {
	for _, opt := range options {
		if opt.value == value {
			return opt.label
		}
	}
	return options[0].label
}
