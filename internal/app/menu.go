package app

import (
	"time"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
)

// option is a choice of a menu or a row of chips, by its value.
type option struct {
	label, value string
}

// actionPopup is a menu opened by trigger. The menu takes the press; the
// trigger shows a button's state layer and pointing hand.
func actionPopup(placement core.Placement, align core.Align, name string, trigger core.View, items ...core.Node) base.Menu {
	trigger.Style.Overflow = core.Hidden
	style := core.Style{FlexShrink: core.NoShrink}
	if hoverable {
		style.Group, style.Cursor = "menu", core.CursorPointer
	}
	return withMenuMotion(base.Menu{
		Placement: placement, Align: align, Offset: 4, Margin: 8, Label: name,
		Style:      style,
		PopupClass: "bg-surface-container-high",
		PopupStyle: core.Style{CornerRadius: 12, Padding: core.Symmetric(4, 0),
			ShadowRadius: 3, ShadowColor: core.RGBA(0, 0.25)},
		Trigger: menuFace(trigger), Children: items,
	})
}

// menuFace lays the state layer over a menu's trigger. The layer follows
// the menu's own button, the group, which takes the pointer.
func menuFace(trigger core.View) core.View {
	face := hoverGroup(trigger, "menu", fillAbs)
	face.Style.Group = ""
	return face
}

// menuIcon is the 48dp round face of an icon that opens a menu.
func menuIcon(glyph *symbol, class string) core.View {
	return core.View{Style: core.Style{Width: core.Pt(48), Height: core.Pt(48), CornerRadius: 24,
		AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter}, Children: []core.Node{icon(glyph, 24, class)}}
}

func withMenuMotion(menu base.Menu) base.Menu {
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

func popupAction(glyph *symbol, name string, action func()) base.MenuItem {
	return base.MenuItem{
		Label: name, OnSelect: action,
		Style: core.Style{Direction: core.Row, Height: core.Pt(48), MinWidth: core.Pt(144),
			Padding: core.Symmetric(0, 12), Gap: 8, AlignItems: core.AlignCenter},
		Children: []core.Node{icon(glyph, 20, "text-on-surface-variant"), label(name, textSecondary, 500, "text-on-surface")},
	}
}

func iconActionPopup(name string, face core.Node, items func() []base.MenuItem) core.Node {
	return core.Func(func(cx *core.Scope) core.Node {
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
			return core.Overlay{Anchor: &anchor, Ref: &panel, Placement: core.PlaceBottom, Align: core.AlignEnd, Offset: 4, Margin: 8,
				Class: "bg-surface-container-high", Style: style, Label: name, Role: core.RoleMenu,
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
func optionMenu(cx *core.Scope, name string, align core.Align, options []option, selected func() string, apply func(string)) base.Menu {
	const press, button = 48, 32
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
	value := func() string { return optionLabel(options, selected()) }
	open := core.NewSignal(cx, false)
	popup := core.Style{CornerRadius: 4, Padding: core.Symmetric(8, 0)}
	if cx.Env().OS() == core.OSAndroid {
		// Android maps ShadowRadius to native elevation and composites it with the popup.
		popup.ShadowRadius, popup.ShadowColor = 3, core.RGB(0)
	} else {
		popup.Shadows = []core.BoxShadow{
			{Offset: core.Point{Y: 1}, Blur: 2, Color: core.RGBA(0, 0.30)},
			{Offset: core.Point{Y: 2}, Blur: 6, Spread: 2, Color: core.RGBA(0, 0.15)},
		}
	}
	return withMenuMotion(base.Menu{Placement: core.PlaceBottom, Align: align, Margin: 8,
		// The anchor is the press area; the panel meets the button's bottom.
		Offset:       -(press - button) / 2,
		Open:         open.Get,
		OnOpenChange: func(v bool, _ base.Reason) { open.Set(v) },
		LabelFunc:    func() string { return name + "，" + value() },
		Style:        core.Style{FlexShrink: core.NoShrink, Height: core.Pt(press)},
		PopupClass:   "bg-surface-container",
		PopupStyle:   popup,
		// Menu uses the bounds of its trigger content. Give the content the full touch height.
		Trigger: core.View{Style: core.Style{Height: core.Pt(press), JustifyContent: core.JustifyCenter},
			Children: []core.Node{row(core.Style{Height: core.Pt(button), Padding: core.Symmetric(0, 8), Gap: 4, AlignItems: core.AlignCenter, BorderWidth: 1, CornerRadius: 8}, "border-outline-variant",
				core.Text{ContentFunc: value, MaxLines: 1, Class: "text-on-surface-variant", Style: textStyle(textSecondary, 500)},
				core.View{Style: core.Style{Width: core.Pt(18), Height: core.Pt(18),
					Transition: core.Transition{Duration: 120 * time.Millisecond, Easing: emphasized, Properties: core.TransitionTransform}},
					StyleFunc: func() core.Style {
						if open.Get() {
							return core.Style{Transform: core.Transform{Rotate: 270}}
						}
						return core.Style{Transform: core.Transform{Rotate: 90}}
					},
					Children: []core.Node{icon(&symbols.ChevronRight, 18, "text-on-surface-variant")}})}},
		Children: items})
}

func optionLabel(options []option, value string) string {
	for _, opt := range options {
		if opt.value == value {
			return opt.label
		}
	}
	return options[0].label
}
