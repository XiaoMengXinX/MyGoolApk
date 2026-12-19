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
	// Give the material to the view that receives the click.
	styleFunc := trigger.StyleFunc
	trigger.StyleFunc = nil
	if hoverable {
		style.Group, style.Cursor = "menu", core.CursorPointer
	}
	popupClass := "bg-surface-container-high"
	popupStyle := core.Style{CornerRadius: 12, Padding: core.Symmetric(4, 0),
		ShadowRadius: 3, ShadowColor: core.RGBA(0, 0.25)}
	offset := core.Points(4)
	if glassUI {
		popupClass = ""
		style.Overflow = core.Visible
		offset = 6
		popupStyle = glassRegular(14, false).Merge(core.Style{
			Padding: core.Symmetric(6, 4), Overflow: core.Hidden,
			Shadows: []core.BoxShadow{
				{Offset: core.Point{Y: 6}, Blur: 20, Color: core.RGBA(0, 0.18)},
			},
		})
	}
	menu := base.Menu{
		Placement: placement, Align: align, Offset: offset, Margin: 8, Label: name,
		Style:      style,
		StyleFunc:  styleFunc,
		PopupClass: popupClass,
		PopupStyle: popupStyle,
		Trigger:    menuFace(trigger), Children: items,
	}
	return core.Func(func(cx *core.Scope) core.Node {
		menu.OnOpenChange = focusPopupOnOpen(cx)
		if cx.Env().Desktop() {
			menu.PopupClass, menu.PopupStyle = desktopMenuPanel(cx)
		} else if frostedUI {
			menu.PopupStyle.ShadowRadius = 0
			menu.PopupClass, menu.PopupStyleFunc = "", frostedPopup(cx, "surface-container-high")
		}
		return withMenuMotion(menu)
	})
}

// menuShadows is MD3's level 2 elevation, drawn as box shadows.
var menuShadows = []core.BoxShadow{
	{Offset: core.Point{Y: 1}, Blur: 2, Color: core.RGBA(0, 0.30)},
	{Offset: core.Point{Y: 2}, Blur: 6, Spread: 2, Color: core.RGBA(0, 0.15)},
}

// frostedPopup gives a menu popup the frosted bars' material, following
// their transparency setting. Android's elevation shadow does not show
// under a translucent blurred popup, so it draws box shadows instead.
func frostedPopup(cx *core.Scope, role string) func() core.Style {
	return func() core.Style {
		st := frostedSurface(cx, role)
		st.Shadows = menuShadows
		return st
	}
}

func focusPopupOnOpen(cx *core.Scope) func(bool, base.Reason) {
	return func(open bool, _ base.Reason) {
		if open {
			focusPopupPane(cx)
		}
	}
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
		face.StyleFunc = func() core.Style { return glassSurfaceStyle(macResizingScope, size/2, true) }
	}
	return menuTrigger{face: face, systemImage: menuSymbol(glyph)}
}

func withMenuMotion(menu base.Menu) base.Menu {
	origin := core.ObjectPosition{X: core.PositionStart, Y: core.PositionStart}
	if menu.Align == core.AlignEnd {
		origin.X = core.PositionEnd
	}
	if menu.Placement == core.PlaceTop {
		origin.Y = core.PositionEnd
	}
	menu.PopupStyle.TransformOrigin = origin
	if glassUI {
		shift := core.Points(-3)
		if menu.Placement == core.PlaceTop {
			shift = -shift
		}
		const properties = core.TransitionOpacity | core.TransitionTransform
		menu.PopupStyle.Transition = core.Transition{Duration: 180 * time.Millisecond,
			Easing: core.EaseOut, Properties: properties}
		// A nonzero starting opacity lets AppKit composite the glass backdrop on its first frame.
		menu.StartingStyle = core.Style{Opacity: core.Alpha(0.08), Transform: core.Transform{Scale: 0.94, TranslateY: shift}}
		menu.EndingStyle = core.Style{Opacity: core.Alpha(0.08), Transform: core.Transform{Scale: 0.97, TranslateY: shift},
			Transition: core.Transition{Duration: 120 * time.Millisecond, Easing: core.EaseIn, Properties: properties}}
		return menu
	}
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

func (item popupItem) Render(cx *core.Scope) core.Node {
	if cx.Env().Desktop() {
		item.Style = desktopMenuRow(cx, item.Style)
	}
	return item.MenuItem
}

func popupAction(glyph *symbol, name string, action func()) popupItem {
	return popupItem{glyph: glyph, MenuItem: base.MenuItem{
		Label: name, OnSelect: action,
		Style: core.Style{Direction: core.Row, Height: core.Pt(48), MinWidth: core.Pt(144),
			Padding: core.Symmetric(0, 12), Gap: 8, AlignItems: core.AlignCenter},
		Children: []core.Node{icon(glyph, 20, "text-on-surface-variant"), label(name, textSecondary, 500, "text-on-surface")},
	}}
}

func markdownMenuItem(name string, checked func() bool, action func()) popupItem {
	return popupItem{glyph: &symbols.Article, MenuItem: base.MenuItem{
		Label: name, Checked: checked, OnSelect: action,
		Style: core.Style{Direction: core.Row, Height: core.Pt(48), Padding: core.Symmetric(0, 12), Gap: 8, AlignItems: core.AlignCenter},
		Children: []core.Node{
			row(core.Style{Width: core.Pt(20), Height: core.Pt(20), AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter}, "",
				core.View{
					Style: core.Style{Width: core.Pt(17), Height: core.Pt(17), CornerRadius: 3, BorderWidth: 2,
						AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter},
					ClassFunc: func() string {
						if checked() {
							return "bg-primary border-primary"
						}
						return "border-outline"
					},
					Children: []core.Node{core.Show{When: checked, Then: func(*core.Scope) core.Node {
						return icon(&symbols.Check, 13, "text-on-primary")
					}}},
				}),
			label(name, textSecondary, 500, "text-on-surface"),
		},
	}}
}

func desktopMenuRow(cx *core.Scope, style core.Style) core.Style {
	palette := cx.Palette()
	foreground, _ := palette.Color("on-surface")
	return style.Merge(core.Style{Height: core.Pt(36), CornerRadius: 8, Cursor: core.CursorPointer,
		Hover: &core.Style{Background: foreground.Faded(0.08)}})
}

func desktopMenuPanel(cx *core.Scope) (string, core.Style) {
	if isMacGlass(cx) {
		return "", glassRegular(14, false).Merge(core.Style{
			Padding: core.Symmetric(6, 4), Overflow: core.Hidden,
			Shadows: []core.BoxShadow{{Offset: core.Point{Y: 6}, Blur: 20, Color: core.RGBA(0, 0.18)}},
		})
	}
	return "bg-surface-container", core.Style{CornerRadius: 12, Padding: core.All(4), Overflow: core.Hidden,
		Shadows: []core.BoxShadow{{Offset: core.Point{Y: 2}, Blur: 8, Color: core.RGBA(0, 0.2)}},
	}
}

func iconActionPopup(name string, glyph *symbol, busy func() bool, items func() []popupItem) core.Node {
	return core.Func(func(cx *core.Scope) core.Node {
		face := core.Show{When: busy, Then: func(*core.Scope) core.Node { return spinner() },
			Else: func(*core.Scope) core.Node { return icon(glyph, 24, "text-on-surface-variant") }}
		if isIOSGlass(cx) {
			trigger := core.View{Style: glassCircleStyle}
			spec := func() nativeMenuButtonSpec {
				icon := menuSymbol(glyph)
				if busy() {
					icon = "hourglass"
				}
				return nativeMenuButtonSpec{Icon: icon}
			}
			return nativeMenuTrigger(titled(name), "", core.Style{FlexShrink: core.NoShrink}, trigger, spec, func(*core.Scope) []nativeMenuAction {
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
		button := iconButtonFace(name, func() {
			if !open.GetUntracked() {
				focusPopupPane(cx)
			}
			open.Set(!open.GetUntracked())
		}, face)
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
				style := item.Style
				if cx.Env().Desktop() {
					style = desktopMenuRow(cx, style)
				}
				role := item.Role
				if role == core.RoleNone {
					role = core.RoleMenuItem
					if item.Checked != nil {
						role = core.RoleMenuItemCheckbox
					}
				}
				rows = append(rows, core.View{
					Ref: &refs[i], Role: role, Label: item.Label, Style: style,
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
			if cx.Env().Desktop() {
				panelClass, panelStyle := desktopMenuPanel(cx)
				overlayClass, style = panelClass, style.Merge(panelStyle)
			} else if isGlassUI(cx) {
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
	Hidden func() bool
	menu   base.Menu
	ios    func(testID string, hidden func() bool) core.Node
}

func (n optionMenuNode) Render(cx *core.Scope) core.Node {
	if n.ios != nil {
		return n.ios(n.TestID, n.Hidden)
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
	optionMenuTabStrip
	optionMenuAbove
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

const optionMenuTouchHeight = 48

func optionMenuStyled(cx *core.Scope, name string, align core.Align, options []option, selected func() string, apply func(string), variant optionMenuVariant) optionMenuNode {
	const press, button = optionMenuTouchHeight, 32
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
		if variant == optionMenuTabStrip {
			sizerHeight = glassTabCapsuleHeight(cx)
		}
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
			ios: func(testID string, hidden func() bool) core.Node {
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
							Hidden:   hidden != nil && hidden(),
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
	macGlass := isMacGlass(cx)
	desktop := cx.Env().Desktop()
	itemStyle := core.Style{Height: core.Pt(48), Padding: core.Symmetric(0, 12), Direction: core.Row, Gap: 12, AlignItems: core.AlignCenter,
		MinWidth: core.Pt(168), MaxWidth: core.Pt(280)}
	if desktop {
		itemStyle = desktopMenuRow(cx, itemStyle)
	}
	items := make([]core.Node, len(options))
	for i, opt := range options {
		active := func() bool { return selected() == opt.value }
		items[i] = base.MenuItem{Label: opt.label, Role: core.RoleMenuItemRadio, Checked: active,
			OnSelect: func() { apply(opt.value) },
			Style:    itemStyle,
			Children: []core.Node{
				core.View{Style: core.Style{Width: core.Pt(24), Height: core.Pt(24)}, Children: []core.Node{
					core.Show{When: active, Then: func(*core.Scope) core.Node { return icon(&symbols.Check, 24, "text-on-surface-variant") }},
				}},
				label(opt.label, textBody, 400, "text-on-surface"),
			}}
	}
	open := core.NewSignal(cx, false)
	visible := pageVisible.Use(cx)
	cx.Effect(func() {
		if open.Get() && !visible() {
			open.Set(false)
		}
	})
	popupClass := "bg-surface-container"
	popup := core.Style{CornerRadius: 12, Padding: core.Symmetric(8, 0)}
	var popupStyleFunc func() core.Style
	if desktop {
		popupClass, popup = desktopMenuPanel(cx)
	} else if cx.Env().OS() == core.OSAndroid {
		if frostedUI {
			popupClass, popupStyleFunc = "", frostedPopup(cx, "surface-container")
		} else {
			popup.ShadowRadius, popup.ShadowColor = 3, core.RGB(0)
		}
	} else {
		popup.Shadows = menuShadows
	}
	pillStyle := core.Style{Height: core.Pt(button), Padding: core.Symmetric(0, 8), Gap: 4, AlignItems: core.AlignCenter, BorderWidth: 1, CornerRadius: 8}
	pillClass := "border-outline-variant"
	textClass := "text-on-surface-variant"
	macPillH := core.Points(34)
	if macGlass {
		textClass = "text-on-surface"
		switch variant {
		case optionMenuInBar:
			macPillH = scaledPillHeight(cx, lineH, 30, 10)
			pillClass = "bg-on-surface/8"
			pillStyle = core.Style{
				Height: core.Pt(macPillH), Padding: core.Symmetric(0, 10), Gap: 4,
				CornerRadius: macPillH / 2, BorderCurve: cornerCurve,
				AlignItems: core.AlignCenter, Overflow: core.Hidden,
			}
		case optionMenuCompactPill:
			macPillH = scaledPillHeight(cx, lineH, 32, 12)
			pillClass = ""
			pillStyle = core.Style{
				Height: core.Pt(macPillH), Padding: core.Symmetric(0, 10), Gap: 4,
				AlignItems: core.AlignCenter, Overflow: core.Hidden,
			}
		default:
			macPillH = scaledPillHeight(cx, lineH, 34, 12)
			if variant == optionMenuTabStrip {
				macPillH = glassTabCapsuleHeight(cx)
			}
			pillClass = ""
			pillStyle = core.Style{
				Height: core.Pt(macPillH), Padding: core.Symmetric(0, 12), Gap: 4,
				AlignItems: core.AlignCenter, Overflow: core.Hidden,
			}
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
	if macGlass {
		triggerH = macPillH
		menuOffset = 8
	}
	triggerStyle := core.Style{FlexShrink: core.NoShrink, Height: core.Pt(triggerH)}
	if macGlass && variant != optionMenuInBar {
		triggerStyle = triggerStyle.Merge(glassRegular(macPillH/2, true))
	}
	placement := core.PlaceBottom
	if variant == optionMenuAbove {
		placement = core.PlaceTop
	}
	return optionMenuNode{menu: withMenuMotion(base.Menu{Placement: placement, Align: align, Margin: 8,
		// The offset puts the popup at the visible button's edge inside the press area.
		Offset: menuOffset,
		Open:   open.Get,
		OnOpenChange: func(v bool, _ base.Reason) {
			if v {
				focusPopupPane(cx)
			}
			open.Set(v)
		},
		LabelFunc:      func() string { return name + "，" + value() },
		Style:          triggerStyle,
		PopupClass:     popupClass,
		PopupStyle:     popup,
		PopupStyleFunc: popupStyleFunc,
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
