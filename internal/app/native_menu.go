package app

import (
	"slices"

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
	case &symbols.History:
		return "clock.arrow.circlepath"
	case &symbols.Visibility:
		return "eye"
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
	Style    string // "", "glass", "gray"
	Title    string
	Icon     string  // SF Symbol name, e.g. "chevron.down", "plus", "ellipsis"
	FontSize float64 // rendered UIFont point size (0 = UIKit default)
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
					props["button"] = btnSpec()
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
