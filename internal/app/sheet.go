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
	dialogGap          = 12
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

var desktopPane = core.NewKey[*core.Ref]("desktop-pane", nil)

func paneContent(content func(*core.Scope) core.Node) core.Node {
	return core.Func(func(cx *core.Scope) core.Node {
		if cx.Env().Desktop() {
			cx.Confine()
			ref := new(core.Ref)
			desktopPane.Provide(cx, ref)
			return core.View{Ref: ref, Style: fillAbs, PointerEvents: core.PointerEventsBoxNone,
				Focusable: func() bool { return true }, Children: []core.Node{content(cx)}}
		}
		return content(cx)
	})
}

// A mouse click on a desktop button does not move keyboard focus. Give the
// pane focus when showing a popup so Escape and the menu keys go to that pane.
func focusPopupPane(cx *core.Scope) {
	if pane := desktopPane.Use(cx); pane != nil && !pane.HoldsFocus() {
		pane.Focus()
	}
}

// bottomSheet is a Material 3 modal bottom sheet: a 28dp rounded surface with
// a drag handle over a scrim. It rises above the software keyboard and the
// system's bottom bar, so a field in it stays in sight.
func (a *App) bottomSheet(open func() bool, onClose func(), children ...core.Node) core.Node {
	return a.bottomSheetWithHeader(open, onClose, nil, children...)
}

func (a *App) bottomSheetWithHeader(open func() bool, onClose func(), header core.Node, children ...core.Node) core.Node {
	return a.sheet(open, onClose, "bg-surface-container-low", sheetSidePadding, sheetDragHandle, header, children...)
}

func sheetTextField(cx *core.Scope, field core.Input) core.Node {
	if !isGlassUI(cx) {
		return field
	}
	radius := core.Points(24)
	if field.Multiline {
		radius = 16
	}
	field.Class = "text-on-surface"
	field.Style.Padding.Left = max(field.Style.Padding.Left, 16)
	field.Style.Padding.Right = max(field.Style.Padding.Right, 16)
	// A native text view must stay above the glass throughout editor layout and focus changes.
	style := field.Style
	return core.View{Style: core.Style{Height: style.Height, Width: style.Width, MinWidth: style.MinWidth,
		FlexGrow: style.FlexGrow, FlexShrink: style.FlexShrink, FlexBasis: style.FlexBasis},
		StyleFunc: func() core.Style { return glassSurfaceStyle(cx, radius, false) }, Children: []core.Node{field}}
}

// sheet is a bottom sheet of class whose content keeps side from its edges.
// A header is part of the drag area above the body.
// A window wider than a phone's shows it as a dialog in its middle, as
// Material 3 does on larger screens.
func (a *App) sheet(open func() bool, onClose func(), class string, side core.Points, dragArea sheetDragArea, header core.Node, children ...core.Node) core.Node {
	return a.sheetWithBack(open, onClose, nil, class, side, dragArea, header, children...)
}

func (a *App) sheetWithBack(open func() bool, onClose func(), onBack func() bool, class string, side core.Points, dragArea sheetDragArea, header core.Node, children ...core.Node) core.Node {
	return core.Dynamic(func(cx *core.Scope) core.Node {
		if desktopPane.Use(cx) != nil || a.wide() {
			content := children
			if header != nil {
				content = append([]core.Node{header}, children...)
			}
			return a.sheetDialog(cx, open, onClose, onBack, class, side, content...)
		}
		requestClose := func() {
			if cx.Env().OS() != core.OSIOS || cx.Env().KeyboardHeight() > 0 {
				cx.DismissKeyboard()
			}
			onClose()
		}
		return bottomSheetOf(cx, open, requestClose, onBack, class, side, dragArea, header, append(slices.Clone(children), a.modalToasts(open)))
	})
}

func (a *App) sheetDialog(cx *core.Scope, open func() bool, onClose func(), onBack func() bool, class string, side core.Points, children ...core.Node) core.Node {
	glass := a.glass()
	popupClass := class
	popupStyle := core.Style{Width: core.Pt(dialogWidth), MaxWidth: core.Pct(90), MaxHeight: core.Pct(85), CornerRadius: 28, Overflow: core.Hidden,
		Padding: core.Edges{Top: dialogPadding, Right: side, Bottom: dialogPadding, Left: side}, Gap: dialogGap}
	if glass {
		popupStyle.CornerRadius = 24
		popupStyle.BorderCurve = cornerCurve
		popupStyle.Shadows = []core.BoxShadow{
			{Offset: core.Point{Y: 10}, Blur: 32, Color: core.RGBA(0, 0.22)},
		}
		popupClass = ""
		popupStyle.GlassEffect = core.GlassRegular
		popupStyle.BackdropFilters = []core.Filter{core.Blur(24)}
	}
	backdrop := core.Style{Background: core.RGBA(0x000000, 0.32)}
	if desktopPane.Use(cx) != nil {
		return paneDialog(open, onClose, backdrop, popupClass, popupStyle, append(slices.Clone(children), a.modalToasts(open)))
	}
	return base.Dialog{
		Open: open,
		OnOpenChange: func(isOpen bool, reason base.Reason) {
			if !isOpen {
				if reason == base.ReasonCancel && onBack != nil && onBack() {
					return
				}
				if !a.cx.Env().Desktop() {
					a.cx.DismissKeyboard()
				}
				onClose()
			}
		},
		// A dialog fades in where it is, scrim and all, as Material 3's do.
		Animation:     core.ModalFade,
		BackdropStyle: backdrop,
		// The popup keeps to the room over the keyboard, which a phone on its
		// side has little of.
		LayerStyle: core.Style{PaddingEnv: core.EnvEdges{Bottom: core.EnvKeyboard}},
		PopupClass: popupClass,
		PopupStyle: popupStyle,
		PopupStyleFunc: func() core.Style {
			if !shortOverKeyboard(cx) {
				return core.Style{}
			}
			return core.Style{MaxHeight: core.Pt(cx.Env().Window().Height - cx.Env().KeyboardHeight() - 2*shortDialogPadding),
				Padding: core.Edges{Top: shortDialogPadding, Right: side, Bottom: shortDialogPadding, Left: side}}
		},
		Children: children,
		After:    []core.Node{a.modalToasts(open)},
	}
}

// shortDialogPadding is a dialog's padding, and its distance from the
// window's top and the keyboard, where shortOverKeyboard.
const shortDialogPadding core.Points = 8

// shortOverKeyboard reports whether the keyboard leaves less room than a
// dialog needs for a field with its tools, as on a phone on its side.
func shortOverKeyboard(cx *core.Scope) bool {
	kb := cx.Env().KeyboardHeight()
	return kb > 0 && cx.Env().Window().Height-kb < 280
}

func paneDialog(open func() bool, close func(), backdrop core.Style, class string, style core.Style, children []core.Node) core.Node {
	return core.Presence{When: open, Wait: true, Then: func(cx *core.Scope) core.Node {
		focusPopupPane(cx)
		reduced := cx.Env().ReduceMotion()
		visible := core.NewSignal(cx, reduced)
		layer := core.Style{Top: core.Pt(0), Left: core.Pt(0), Width: core.Pct(100), Height: core.Pct(100),
			JustifyContent: core.JustifyCenter, AlignItems: core.AlignCenter}
		if !reduced {
			const duration = 150 * time.Millisecond
			layer.Transition = core.Transition{Properties: core.TransitionOpacity, Duration: duration, Easing: core.EaseOut}
			cx.RequestAnimationFrame(func(time.Time) { visible.Set(true) })
			cx.OnExit(func(done func()) { cx.AfterFunc(duration, done) })
		}
		return core.Overlay{
			Style: layer, Role: core.RoleDialog, OnCancel: close,
			StyleFunc: func() core.Style {
				style := core.Style{Opacity: core.Alpha(shown(visible.Get() && cx.Present()))}
				if !cx.Present() {
					style.PointerEvents = core.PointerEventsNone
				}
				return style
			},
			Children: []core.Node{
				core.View{Style: fillAbs.Merge(backdrop), NoFocus: true, OnPress: func(core.PressEvent) { close() }},
				core.View{Class: class, Style: style, NoFocus: true, OnPress: func(core.PressEvent) {}, Children: children},
			},
		}
	}}
}

func bottomSheetOf(cx *core.Scope, open func() bool, onClose func(), onBack func() bool, class string, side core.Points, dragArea sheetDragArea, header core.Node, children []core.Node) core.Node {
	env := cx.Env()
	glass := isGlassUI(cx)
	popupClass := class
	if glass {
		popupClass = ""
	}
	// base.Sheet lifts its panel above the keyboard itself, which covers
	// the bottom safe area; iosSheet leaves the keyboard to the sheet.
	lifted := env.OS() != core.OSIOS
	bottomInset := core.NewMemo(cx, func() core.Points {
		if kb := env.KeyboardHeight(); kb > 0 {
			if lifted {
				return 0
			}
			return max(env.SafeArea().Bottom, kb)
		}
		return env.SafeArea().Bottom
	})
	style := func() core.Style {
		bottom := bottomInset.Get()
		st := core.Style{Padding: core.Edges{Top: sheetTopPadding, Right: side, Bottom: bottom + sheetBottomPadding, Left: side}, Gap: sheetGap,
			CornerRadii: core.Corners{TopLeft: 28, TopRight: 28}}
		if glass {
			st.CornerRadii = core.Corners{TopLeft: 34, TopRight: 34}
			st.BorderCurve = cornerCurve
			st.Overflow = core.Hidden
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
		OnOpenChange: func(isOpen bool, reason base.Reason) {
			if !isOpen && (reason != base.ReasonCancel || onBack == nil || !onBack()) {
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

// sheetFor builds the sheet for the value key holds, as a core.Dynamic that
// shows nothing at closed would, but keeps the last sheet mounted after key
// closes so the sheet can animate out. Its scope outlives the closing, so
// work it starts stops on close rather than on the scope's end. open says
// whether key still holds v; each opening builds the sheet anew.
func sheetFor[T comparable](key func() T, closed T, build func(cx *core.Scope, v T, open func() bool) core.Node) core.Node {
	type opening struct {
		v T
		n int
	}
	return core.Func(func(cx *core.Scope) core.Node {
		last, live := opening{v: closed}, closed
		shown := core.NewMemo(cx, func() opening {
			v := key()
			if v != closed && v != live {
				last = opening{v, last.n + 1}
			}
			live = v
			return last
		})
		return core.Dynamic(func(cx *core.Scope) core.Node {
			s := shown.Get()
			if s.v == closed {
				return nil
			}
			return build(cx, s.v, func() bool { return key() == s.v })
		})
	})
}

// sheetScroll is s in a sheet padded sheetSidePadding at its sides: it
// reaches across the padding, so its scroll indicator runs along the
// sheet's edge rather than over the controls at the ends of its rows.
func sheetScroll(s core.Scroll) core.Scroll {
	s.Style.Margin.Left, s.Style.Margin.Right = -sheetSidePadding, -sheetSidePadding
	s.Children = []core.Node{core.View{Style: core.Style{Padding: core.Edges{Left: sheetSidePadding, Right: sheetSidePadding}}, Children: s.Children}}
	return s
}
