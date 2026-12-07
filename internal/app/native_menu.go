package app

import (
	"runtime"
	"slices"
	"strings"

	"github.com/nsgo-dev/nsgo"
	"github.com/nsgo-dev/nsgo/core"
)

const iosNativeMenuComponent = "ios-native-menu"

// IOSNativeMenuComponent registers the native iOS UIButton + UIMenu bridge used
// by popup menus and option pickers under Liquid Glass.
func IOSNativeMenuComponent() nsgo.Option {
	return nsgo.Component(iosNativeMenuComponent, newIOSNativeMenu)
}

type nativeMenuItemSpec struct {
	Title       string
	Icon        string
	Checked     bool
	Disabled    bool
	Destructive bool
}

type nativeMenuAction struct {
	spec     nativeMenuItemSpec
	onSelect func()
}

func menuSymbol(glyph *symbol) string {
	switch glyph {
	case &symbols.Add:
		return "plus"
	case &symbols.More:
		return "ellipsis"
	case &symbols.Comment:
		return "square.and.pencil"
	case &symbols.Article:
		return "doc.richtext"
	case &symbols.Folder:
		return "folder"
	case &symbols.Star:
		return "star"
	case &symbols.Bookmark, &symbols.BookmarkOutline:
		return "bookmark"
	case &symbols.Favorite, &symbols.FavoriteOutline:
		return "heart"
	case &symbols.History:
		return "clock.arrow.circlepath"
	case &symbols.Refresh:
		return "arrow.clockwise"
	case &symbols.DoneAll:
		return "checkmark.circle"
	case &postTopIcon:
		return "arrow.up.to.line"
	case &symbols.Visibility:
		return "eye"
	case &symbols.VisibilityOff:
		return "eye.slash"
	case &symbols.Delete:
		return "trash"
	case &symbols.Flag:
		return "exclamationmark.bubble"
	case &symbols.Block:
		return "hand.raised"
	case &symbols.Forward:
		return "arrow.2.squarepath"
	case &symbols.MotionPhotosOff, &symbols.MotionPhotosOn:
		return "livephoto"
	case &symbols.Replay:
		return "arrow.clockwise"
	case &symbols.Close:
		return "xmark.circle"
	case &symbols.Link, &symbols.Copy:
		return "link"
	case &symbols.OpenInNew:
		return "safari"
	case &symbols.Share:
		return "square.and.arrow.up"
	case &symbols.Person:
		return "person.text.rectangle"
	case &symbols.PersonAdd:
		return "person.badge.plus"
	case &symbols.PersonRemove:
		return "person.badge.minus"
	case &symbols.BookmarkAdd:
		return "plus.circle"
	case &symbols.BookmarkRemove:
		return "minus.circle"
	}
	return ""
}

func (item popupItem) nativeAction() nativeMenuAction {
	return nativeMenuAction{
		spec: nativeMenuItemSpec{
			Title:       item.Label,
			Icon:        menuSymbol(item.glyph),
			Checked:     item.Checked != nil && item.Checked(),
			Disabled:    item.Disabled != nil && item.Disabled(),
			Destructive: item.glyph == &symbols.Delete || item.glyph == &symbols.Flag,
		},
		onSelect: item.OnSelect,
	}
}

func collectNativeMenuActions(cx *core.Scope, out []nativeMenuAction, nodes ...core.Node) []nativeMenuAction {
	for _, n := range nodes {
		switch x := n.(type) {
		case popupItem:
			out = append(out, x.nativeAction())
		case core.Group:
			out = collectNativeMenuActions(cx, out, x...)
		case core.Dynamic:
			out = collectNativeMenuActions(cx, out, x(cx))
		}
	}
	return out
}

type nativeMenuItems struct {
	revision uint64
	specs    []nativeMenuItemSpec
}

type nativeMenuSelection struct {
	revision uint64
	index    int
}

type nativeMenuButtonSpec struct {
	ImagePath string
	// Checked leads the title with a checkmark, as a chosen option.
	Checked  bool
	Leading  bool
	Stacked  bool
	Compact  bool
	Selected bool
	Disabled bool
	Hidden   bool
	Style    string
	Title    string
	Icon     string
	FontSize float64
	Tint     core.Color
	Ink      core.Color
}

func nativeMenuTrigger(label func() string, testID string, style core.Style, trigger core.View, btnSpec func() nativeMenuButtonSpec, build func(cx *core.Scope) []nativeMenuAction) core.Node {
	if btnSpec != nil {
		// The native UIButton draws the glass button itself so UIKit morphs the
		// actual button cleanly into UIMenu and back without a duplicate glass
		// layer underneath. Keep trigger only as an invisible layout sizer.
		trigger.Style.GlassEffect = core.GlassNone
		trigger.Style.BackdropFilters = nil
		trigger.Style.Opacity = core.Alpha(0)
		trigger.PointerEvents = core.PointerEventsNone
		trigger.AccessibilityElementsHidden = func() bool { return true }
	}
	return core.Func(func(cx *core.Scope) core.Node {
		var callbacks []func()
		var items nativeMenuItems
		overlay := core.Native{
			Component: iosNativeMenuComponent,
			TestID:    testID,
			Style:     fillAbs,
			PropsFunc: func() map[string]any {
				actions := build(cx)
				specs := make([]nativeMenuItemSpec, len(actions))
				cbs := make([]func(), len(actions))
				for i, act := range actions {
					specs[i] = act.spec
					cbs[i] = act.onSelect
				}
				callbacks = cbs
				if !slices.Equal(items.specs, specs) {
					items = nativeMenuItems{revision: items.revision + 1, specs: specs}
				}
				props := map[string]any{"items": items}
				if label != nil {
					props["label"] = label()
				}
				if btnSpec != nil {
					button := btnSpec()
					props["button"] = button
					props["enabled"] = !button.Disabled
				}
				return props
			},
			OnEvent: func(name string, data any) {
				if name != "select" {
					return
				}
				selection := data.(nativeMenuSelection)
				if selection.revision == items.revision {
					callbacks[selection.index]()
				}
			},
		}
		return core.View{
			Style:    style,
			Children: []core.Node{trigger, overlay},
		}
	})
}

func nativeGlassControl(name string, style core.Style, spec func(*core.Scope) nativeMenuButtonSpec, enabled func() bool, action func()) core.View {
	return nativeGlassControlFunc(func() string { return name }, style, spec, enabled, action)
}

func nativeGlassControlFunc(name func() string, style core.Style, spec func(*core.Scope) nativeMenuButtonSpec, enabled func() bool, action func()) core.View {
	available := func() bool { return enabled == nil || enabled() }
	press := func() {
		if available() {
			action()
		}
	}
	v := core.View{Style: style, Children: []core.Node{core.Func(func(cx *core.Scope) core.Node {
		return core.Native{
			Component: iosNativeMenuComponent, Style: fillAbs,
			PropsFunc: func() map[string]any {
				return map[string]any{"button": spec(cx), "label": name(), "enabled": available(), "action": true}
			},
			OnEvent: func(name string, _ any) {
				if name == "press" {
					press()
				}
			},
		}
	})}}
	// Headless tests can model iOS without a UIKit button to receive presses.
	if runtime.GOOS != "ios" {
		v.Role, v.LabelFunc = core.RoleButton, name
		v.OnPress = func(core.PressEvent) { press() }
		v.Disabled = func() bool { return !available() }
	}
	return v
}

func nativeGlassInk(cx *core.Scope, class string) core.Color {
	role := strings.TrimPrefix(class, "text-")
	if role == "white" {
		return core.RGB(0xffffff)
	}
	palette := cx.Palette()
	c, _ := palette.Color(role)
	return c
}

func nativeGlassSizedControl(name string, style core.Style, spec func(*core.Scope) nativeMenuButtonSpec, enabled func() bool, action func(), face ...core.Node) core.View {
	return nativeGlassSizedControlFunc(func() string { return name }, style, spec, enabled, action, face...)
}

func nativeGlassSizedControlFunc(name func() string, style core.Style, spec func(*core.Scope) nativeMenuButtonSpec, enabled func() bool, action func(), face ...core.Node) core.View {
	style.Disabled = nil // UIKit draws the disabled state.
	sizer := core.View{Style: core.Style{
		Direction: style.Direction, Gap: style.Gap, Opacity: core.Alpha(0),
	}, PointerEvents: core.PointerEventsNone, AccessibilityElementsHidden: func() bool { return true }, Children: face}
	v := nativeGlassControlFunc(name, style, spec, enabled, action)
	v.Children = append([]core.Node{sizer}, v.Children...)
	return v
}

func nativeGlassText(name, text, ink string, style core.Style, enabled func() bool, action func()) core.View {
	return nativeGlassSizedControl(name, style, func(cx *core.Scope) nativeMenuButtonSpec {
		return nativeMenuButtonSpec{Title: text, FontSize: float64(textSecondary * effectiveTextScale(cx)), Ink: nativeGlassInk(cx, ink)}
	}, enabled, action, core.Text{Content: text, MaxLines: 1, Style: textStyle(textSecondary, 500)})
}

func nativeGlassTextFunc(text func() string, ink string, style core.Style, enabled func() bool, action func()) core.View {
	return nativeGlassSizedControlFunc(text, style, func(cx *core.Scope) nativeMenuButtonSpec {
		return nativeMenuButtonSpec{Title: text(), FontSize: float64(textSecondary * effectiveTextScale(cx)), Ink: nativeGlassInk(cx, ink)}
	}, enabled, action, core.Text{ContentFunc: text, MaxLines: 1, Style: textStyle(textSecondary, 500)})
}

func nativeGlassChoice(cx *core.Scope, title string, fontSize core.Points, selected bool) nativeMenuButtonSpec {
	spec := nativeMenuButtonSpec{Title: title, FontSize: float64(fontSize * effectiveTextScale(cx)),
		Ink: nativeGlassInk(cx, "text-on-surface"), Selected: selected}
	if selected {
		spec.Style = "prominent"
		spec.Ink = nativeGlassInk(cx, "text-on-primary-container")
		spec.Tint = nativeGlassInk(cx, "text-primary-container")
	}
	return spec
}

func nativeCompactChip(name string, on, disabled func() bool, disclosure bool, action func()) core.View {
	style := core.Style{Direction: core.Row, Height: core.Pt(32), Padding: core.Symmetric(0, 12),
		Gap: 6, CornerRadius: 16, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter,
		FlexShrink: core.NoShrink, Overflow: core.Visible}
	face := []core.Node{core.Text{Content: name, MaxLines: 1, Style: textStyle(textSecondary, 500)}}
	if disclosure {
		face = append(face, core.View{Style: core.Style{Width: core.Pt(16)}})
	}
	button := nativeGlassSizedControl(name, style, func(cx *core.Scope) nativeMenuButtonSpec {
		spec := nativeGlassChoice(cx, name, textSecondary, on())
		spec.Compact = true
		if disclosure {
			spec.Icon = "chevron.up"
			if spec.Selected {
				spec.Icon = "chevron.down"
			}
		}
		return spec
	}, func() bool { return disabled == nil || !disabled() }, action, face...)
	button.Selected = on
	return button
}

func nativeSizedGlassAction(name, icon string, style core.Style, enabled func() bool, action func(), face ...core.Node) core.View {
	return nativeSizedGlassActionFunc(func() string { return name }, icon, style, enabled, action, face...)
}

func nativeSizedGlassActionFunc(name func() string, icon string, style core.Style, enabled func() bool, action func(), face ...core.Node) core.View {
	return nativeGlassSizedControlFunc(name, style, func(cx *core.Scope) nativeMenuButtonSpec {
		palette := cx.Palette()
		tint, _ := palette.Color("primary")
		ink, _ := palette.Color("on-primary")
		return nativeMenuButtonSpec{Style: "prominent", Title: name(), Icon: icon,
			FontSize: float64(textSecondary * effectiveTextScale(cx)), Tint: tint, Ink: ink}
	}, enabled, action, face...)
}

func glassActionSymbol(glyph *symbol) string {
	switch glyph {
	case &symbols.Back:
		return "arrow.left"
	case &symbols.Search:
		return "magnifyingglass"
	case &symbols.Tune:
		return "slider.horizontal.3"
	case &symbols.Settings:
		return "gearshape"
	case &symbols.Mail:
		return "envelope"
	case &symbols.Person:
		return "person"
	case &symbols.QrCode:
		return "qrcode"
	case &symbols.QrCodeScanner:
		return "qrcode.viewfinder"
	case &symbols.Close:
		return "xmark"
	case &symbols.Copy:
		return "document.on.document"
	case &symbols.Check:
		return "checkmark"
	case &symbols.Refresh:
		return "arrow.clockwise"
	case &symbols.DoneAll:
		return "checkmark.circle"
	case &symbols.Undo:
		return "arrow.uturn.backward"
	case &symbols.Redo:
		return "arrow.uturn.forward"
	case &symbols.Fullscreen:
		return "arrow.up.left.and.arrow.down.right"
	default:
		return menuSymbol(glyph)
	}
}
