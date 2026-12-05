package app

import (
	"slices"
	"time"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
)

const (
	sheetSidePadding   = 24
	sheetBottomPadding = 16
	sheetTopPadding    = 12
	sheetGap           = 12
	sheetGripHeight    = 4
	dialogPadding      = 24
)

// sheetRows offsets the rows' 16dp padding to align their content with the header.
func sheetRows(rows ...core.Node) core.Node {
	return column(core.Style{Margin: core.Symmetric(0, -16)}, "", rows...)
}

type sheetDragArea uint8

const (
	sheetDragHandle sheetDragArea = iota
	sheetDragSurface
)

// bottomSheet is a Material 3 modal bottom sheet: a 28dp rounded surface with
// a drag handle over a scrim. It rises above the software keyboard and the
// system's bottom bar, so a field in it stays in sight.
func (a *App) bottomSheet(open func() bool, onClose func(), children ...core.Node) core.Node {
	return a.bottomSheetWithHeader(open, onClose, nil, children...)
}

func (a *App) bottomSheetWithHeader(open func() bool, onClose func(), header core.Node, children ...core.Node) core.Node {
	return a.sheet(open, onClose, "bg-surface-container-low", sheetSidePadding, sheetDragHandle, header, children...)
}

// sheet is a bottom sheet of class whose content keeps side from its edges.
// A header is part of the drag area above the body.
// A window wider than a phone's shows it as a dialog in its middle, as
// Material 3 does on larger screens.
func (a *App) sheet(open func() bool, onClose func(), class string, side core.Points, dragArea sheetDragArea, header core.Node, children ...core.Node) core.Node {
	return core.Dynamic(func(cx *core.Scope) core.Node {
		if a.wide() {
			content := children
			if header != nil {
				content = append([]core.Node{header}, children...)
			}
			return a.sheetDialog(open, onClose, class, side, content...)
		}
		requestClose := func() {
			cx.DismissKeyboard()
			onClose()
		}
		return bottomSheetOf(cx, open, requestClose, class, side, dragArea, header, append(slices.Clone(children), a.modalToasts(open)))
	})
}

func (a *App) sheetDialog(open func() bool, onClose func(), class string, side core.Points, children ...core.Node) core.Node {
	glass := a.glass()
	useGlassSurface := glass && !(side == 0 && class == "bg-background")
	popupClass := class
	popupStyle := core.Style{Width: core.Pt(dialogWidth), MaxWidth: core.Pct(90), MaxHeight: core.Pct(85), CornerRadius: 28, Overflow: core.Hidden,
		Padding: core.Edges{Top: dialogPadding, Right: side, Bottom: dialogPadding, Left: side}, Gap: 12}
	if glass {
		popupStyle.CornerRadius = 24
		popupStyle.BorderCurve = core.BorderCurveContinuous
		popupStyle.Shadows = []core.BoxShadow{
			{Offset: core.Point{Y: 10}, Blur: 32, Color: core.RGBA(0, 0.22)},
		}
	}
	if useGlassSurface {
		popupClass = ""
		popupStyle.GlassEffect = core.GlassRegular
		popupStyle.BackdropFilters = []core.Filter{core.Blur(24)}
	}
	return base.Dialog{
		Open: open,
		OnOpenChange: func(isOpen bool, _ base.Reason) {
			if !isOpen {
				if !a.cx.Env().Desktop() {
					a.cx.DismissKeyboard()
				}
				onClose()
			}
		},
		// A dialog fades in where it is, scrim and all, as Material 3's do.
		Animation:     core.ModalFade,
		BackdropStyle: core.Style{Background: core.RGBA(0x000000, 0.32)},
		PopupClass:    popupClass,
		PopupStyle:    popupStyle,
		Children:      children,
		After:         []core.Node{a.modalToasts(open)},
	}
}

func bottomSheetOf(cx *core.Scope, open func() bool, onClose func(), class string, side core.Points, dragArea sheetDragArea, header core.Node, children []core.Node) core.Node {
	env := cx.Env()
	glass := isGlassUI(cx)
	// Tall full-bleed scrollable sheets (such as comment thread sheets) pass
	// side==0 with class=="bg-background" and host opaque list rows; per iOS
	// 26/27 HIG, large content sheets keep one uniform opaque surface from
	// grabber to bottom edge instead of sandwiching rows between glass bands.
	useGlassSurface := glass && !(side == 0 && class == "bg-background")
	popupClass := class
	if useGlassSurface {
		popupClass = ""
	}
	bottomInset := core.NewMemo(cx, func() core.Points {
		return max(env.SafeArea().Bottom, env.KeyboardHeight())
	})
	style := func() core.Style {
		bottom := bottomInset.Get()
		st := core.Style{Padding: core.Edges{Top: sheetTopPadding, Right: side, Bottom: bottom + sheetBottomPadding, Left: side}, Gap: sheetGap,
			CornerRadii: core.Corners{TopLeft: 28, TopRight: 28}}
		if glass {
			st.CornerRadii = core.Corners{TopLeft: 34, TopRight: 34}
			st.BorderCurve = core.BorderCurveContinuous
			st.Overflow = core.Hidden
		}
		if useGlassSurface {
			st.GlassEffect = core.GlassRegular
			st.BackdropFilters = []core.Filter{core.Blur(24)}
		}
		return st
	}
	handle := core.View{Class: "bg-on-surface-variant/40", PointerEvents: core.PointerEventsNone,
		Style: core.Style{Width: core.Pt(36), Height: core.Pt(sheetGripHeight), CornerRadius: 2, AlignSelf: core.AlignCenter, FlexShrink: core.NoShrink}}
	top := []core.Node{handle}
	if header != nil {
		top = append(top, header)
	}
	if env.OS() == core.OSIOS {
		return iosSheet(open, onClose, popupClass, style, append(top, children...))
	}
	sheet := base.Sheet{
		Open: open,
		OnOpenChange: func(isOpen bool, _ base.Reason) {
			if !isOpen {
				onClose()
			}
		},
		CloseOnSwipe:   true,
		BackdropStyle:  core.Style{Background: core.RGBA(0x000000, 0.32)},
		PopupClass:     popupClass,
		PopupStyleFunc: style,
		Children:       append(top, children...),
	}
	if env.OS() == core.OSAndroid && dragArea == sheetDragHandle {
		// Android does not hand off a sheet's pan from nested scroll views.
		sheet.CloseOnSwipe, sheet.PopupClass, sheet.PopupStyleFunc = false, "", nil
		sheet.Children = []core.Node{core.Dynamic(func(cx *core.Scope) core.Node {
			return draggableSheetSurface(cx, open, onClose, class, side, style, top, children)
		})}
	}
	return sheet
}

func draggableSheetSurface(cx *core.Scope, open func() bool, onClose func(), class string, side core.Points, style func() core.Style, top, children []core.Node) core.Node {
	drag := core.NewAnimatedValue(cx, 0)
	down := core.Interpolate(drag, core.Interpolation{Input: []float64{0, 1}, Output: []float64{0, 1}, ExtrapolateRight: core.ExtrapolateExtend})
	var height core.Points
	header := core.View{
		TestID: "sheet-grip",
		Style: core.Style{FlexShrink: core.NoShrink, Gap: sheetGap,
			Margin:  core.Edges{Top: -sheetTopPadding, Right: -side, Bottom: -sheetGap, Left: -side},
			Padding: core.Edges{Top: sheetTopPadding, Right: side, Bottom: sheetGap, Left: side}},
		Children:      top,
		PanActivation: core.PanActivation{ActiveOffsetY: 8, FailOffsetX: 12},
		PanValues:     core.AnimatedXY{Y: drag},
		OnPan: func(e core.PanEvent) {
			if e.Phase != core.GestureEnded && e.Phase != core.GestureCancelled {
				return
			}
			// Match the release distance and velocity of base.Sheet.
			if e.Phase == core.GestureEnded && e.Values.Y > 0 && (e.Values.Y >= 0.3*height || e.Velocity.Y >= 800) {
				onClose()
			}
			if core.Untracked(cx, open) {
				if core.Untracked(cx, cx.Env().ReduceMotion) {
					drag.Set(0)
				} else {
					cx.StartAnimation(core.Timing(drag, 0, core.TimingConfig{Duration: 200 * time.Millisecond, Easing: core.BezierEasing(core.EaseOut)}), nil)
				}
			}
		},
	}
	return core.View{
		Class: class, Style: core.Style{Animated: &core.AnimatedStyle{TranslateY: down}}, StyleFunc: style,
		OnLayout: func(b core.Bounds) { height = b.Size.Height },
		Children: append([]core.Node{header}, children...),
	}
}
