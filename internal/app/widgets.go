package app

import (
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"
)

// spinner is an indeterminate progress ring in the primary color.
func spinner() core.Node { return ui.Spinner{Size: 28, LineWidth: 3} }

func topLoading() core.Node {
	return column(core.Style{Padding: core.All(16), AlignItems: core.AlignCenter}, "", spinner())
}

// textButton is a Material 3 text button.
func textButton(text string, fn func()) core.View {
	return textButtonWithDisabled(text, fn, nil)
}

func textButtonFunc(text func() string, fn func()) core.View {
	style := core.Style{Height: core.Pt(40), Padding: core.Symmetric(0, 12), CornerRadius: 20,
		AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter}
	if glassUI {
		style.Height, style.FlexShrink = core.Pt(34), core.NoShrink
		if iosGlassUI {
			return nativeGlassTextFunc(text, "text-primary", style, nil, fn)
		}
		style = style.Merge(glassRegular(17, true)).Merge(core.Style{Overflow: core.Hidden})
	}
	button := tap("", fn, style, "", core.Text{ContentFunc: text, MaxLines: 1, Style: textStyle(textSecondary, 500), Class: "text-primary"})
	button.LabelFunc = text
	return button
}

func textButtonWithDisabled(text string, fn func(), disabled func() bool) core.View {
	style := core.Style{Height: core.Pt(40), Padding: core.Symmetric(0, 12), CornerRadius: 20,
		AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter}
	if glassUI {
		style.Height, style.FlexShrink = core.Pt(34), core.NoShrink
		if iosGlassUI {
			return nativeGlassText(text, text, "text-primary", style, func() bool { return disabled == nil || !disabled() }, fn)
		}
		style = style.Merge(glassRegular(17, true)).Merge(core.Style{Overflow: core.Hidden})
	}
	button := tap(text, fn, style, "", label(text, textSecondary, 500, "text-primary"))
	button.Disabled = disabled
	return button
}

// tonalButton is a Material 3 filled tonal button or a glass capsule on Apple platforms.
func tonalButton(text string, fn func()) core.Node {
	return tonalButtonFunc(func() string { return text }, fn)
}

func tonalButtonFunc(text func() string, fn func()) core.Node {
	if glassUI {
		style := core.Style{Height: core.Pt(36), Padding: core.Symmetric(0, 16),
			AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, FlexShrink: core.NoShrink}
		if iosGlassUI {
			return nativeGlassTextFunc(text, "text-primary", style, nil, fn)
		}
		button := tap("", fn, glassRegular(18, true).Merge(style).Merge(core.Style{Overflow: core.Hidden}), "",
			core.Text{ContentFunc: text, MaxLines: 1, Style: textStyle(textSecondary, 500), Class: "text-primary"})
		button.LabelFunc = text
		return button
	}
	button := tap("", fn, core.Style{Padding: core.Symmetric(10, 24), CornerRadius: 20, BorderCurve: cornerCurve, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter}, "bg-secondary-container",
		core.Text{ContentFunc: text, MaxLines: 1, Style: textStyle(textSecondary, 500), Class: "text-on-secondary-container"})
	button.LabelFunc = text
	return button
}

// statusBlock is the centered title, detail and action of an empty or
// failed list.
func statusBlock(title, detail, action string, fn func()) core.Node {
	kids := []core.Node{core.Text{Content: title, Class: "text-on-surface", Style: func() core.Style {
		s := textStyle(textBody, 500)
		s.TextAlign = core.TextAlignCenter
		return s
	}()}}
	if detail != "" {
		kids = append(kids, core.Text{Content: detail, Class: "text-on-surface-variant", MaxLines: 4, Style: func() core.Style {
			s := textStyle(textSecondary, 400)
			s.TextAlign = core.TextAlignCenter
			return s
		}()})
	}
	if action != "" && fn != nil {
		kids = append(kids, core.View{Style: core.Style{Height: core.Pt(8)}}, tonalButton(action, fn))
	}
	return column(core.Style{Padding: core.Symmetric(24, 32), Gap: 8, AlignItems: core.AlignCenter}, "", kids...)
}

// pageStatus is a statusBlock in place of a page's content, below a bar
// floating over the page.
func pageStatus(cx *core.Scope, title, detail, action string, fn func()) core.Node {
	return column(fill, "", glassTopSpacer(cx), statusBlock(title, detail, action, fn))
}

// errorBanner is a dismissible error-container strip above loaded content.
func errorBanner(text string, retry, dismiss func()) core.Node {
	kids := []core.Node{core.Text{Content: text, Class: "text-on-error-container", MaxLines: 2, Style: func() core.Style {
		s := textStyle(textSecondary, 400)
		s.FlexGrow, s.FlexBasis = 1, core.Pt(0)
		return s
	}()}}
	if retry != nil {
		kids = append(kids, textButtonOn("重试", retry, "text-on-error-container"))
	}
	if dismiss != nil {
		kids = append(kids, textButtonOn("关闭", dismiss, "text-on-error-container"))
	}
	return row(core.Style{Padding: core.Edges{Top: 4, Right: 8, Bottom: 4, Left: 16}, Gap: 4, AlignItems: core.AlignCenter}, "bg-error-container", kids...)
}

func textButtonOn(text string, fn func(), class string) core.Node {
	return tap(text, fn, core.Style{Height: core.Pt(40), Padding: core.Symmetric(0, 12), CornerRadius: 20, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter}, "",
		label(text, textSecondary, 500, class))
}

// listItem is a Material 3 one-line list item: a leading icon, a title and
// a trailing node.
func listItem(glyph *symbol, title string, trailing core.Node, fn func()) core.Node {
	var kids []core.Node
	if glyph != nil {
		kids = append(kids, icon(glyph, 24, "text-on-surface-variant"))
	}
	kids = append(kids, core.Text{Content: title, MaxLines: 1, Class: "text-on-surface", Style: fill.Merge(textStyle(textBody, 400))})
	if trailing != nil {
		kids = append(kids, trailing)
	}
	return tap(title, fn, core.Style{Direction: core.Row, Height: core.Pt(56), Padding: core.Symmetric(0, 16), Gap: 16, AlignItems: core.AlignCenter}, "", kids...)
}

// badge is a small count in the error color.
func badge(n func() int) core.Node {
	return core.Dynamic(func(cx *core.Scope) core.Node {
		if n() <= 0 {
			return core.Group{}
		}
		return core.Text{ContentFunc: func() string { return formatCount(n()) }, MaxLines: 1, Class: "bg-error text-on-error", Style: func() core.Style {
			s := textStyle(textCaption, 500)
			s.Padding, s.CornerRadius, s.MinWidth = core.Symmetric(0, 6), 8, core.Pt(16)
			s.TextAlign = core.TextAlignCenter
			return s
		}()}
	})
}

// toggleRow is a row with a switch (native iOS UISwitch under Liquid Glass) and
// an optional leading icon.
func toggleRow(glyph *symbol, title string, on func() bool, set func(bool)) core.Node {
	var children []core.Node
	if glyph != nil {
		children = append(children, icon(glyph, 24, "text-on-surface-variant"))
	}
	children = append(children,
		core.Text{Content: title, Class: "text-on-surface", Style: fill.Merge(textStyle(textBody, 400))},
		appSwitch(on, nil, set, title),
	)
	return row(core.Style{Height: core.Pt(56), Padding: core.Symmetric(0, 16), Gap: 16, AlignItems: core.AlignCenter}, "", children...)
}

// toggleOptionRow is a switch row with supporting text and an optional enabled
// predicate that dims the row and disables the switch when false.
func toggleOptionRow(title, subtitle string, on, enabled func() bool, set func(bool)) core.Node {
	return toggleOptionRowWithTitle(core.Text{Content: title, Class: "text-on-surface", Style: textStyle(textBody, 400)},
		subtitle, on, enabled, set)
}

func toggleOptionRowWithTitle(title core.Text, subtitle string, on, enabled func() bool, set func(bool)) core.Node {
	var disabled func() bool
	if enabled != nil {
		disabled = func() bool { return !enabled() }
	}
	sw := appSwitch(on, disabled, set, title.Content)
	style := core.Style{MinHeight: core.Pt(56), Padding: core.Symmetric(10, 16), Gap: 16, AlignItems: core.AlignCenter}
	var text core.Node
	if subtitle != "" {
		style.MinHeight = core.Pt(64)
		text = column(fill.Merge(core.Style{Gap: 2}), "",
			title,
			core.Text{Content: subtitle, Class: "text-on-surface-variant", MaxLines: 3, Style: textStyle(textSecondary, 400)})
	} else {
		title.Style = fill.Merge(title.Style)
		text = title
	}
	view := row(style, "", text, sw).(core.View)
	if enabled != nil {
		view.StyleFunc = func() core.Style {
			if enabled() {
				return core.Style{}
			}
			return core.Style{Opacity: core.Alpha(0.38)}
		}
	}
	return view
}

// appSwitch renders native Liquid Glass UISwitch/NSSwitch on iOS/macOS and
// m3Switch elsewhere (and in headless tests without a native switch backend).
func appSwitch(on, disabled func() bool, set func(bool), name string) core.Node {
	if nativeSwitchUI {
		return core.SystemSwitch{Checked: on, Disabled: disabled, OnChange: set, Label: name}
	}
	sw := m3Switch(on, set, name)
	sw.Disabled = disabled
	return sw
}

// simpleTabs shares the available width when the tabs fit and scrolls on
// narrow screens. The indicator follows the page slide on the main thread.
func simpleTabs(cx *core.Scope, selected *core.Signal[int], slide *pageSlide, titles ...string) core.Node {
	if isGlassUI(cx) {
		refs := make([]*core.Ref, len(titles))
		for i := range refs {
			refs[i] = new(core.Ref)
		}
		cx.Effect(func() {
			if idx := selected.Get(); idx >= 0 && idx < len(refs) {
				refs[idx].Reveal(core.RevealOptions{})
			}
		})
		strip := row(core.Style{AlignItems: core.AlignCenter}, "", glassTabLensCapsule(cx, glassTabLensOpts{
			titles:    titles,
			selected:  selected.Get,
			pageWidth: slide.width.Get,
			offset:    slide.offset,
			tabRefs:   refs,
			capsuleH:  glassTabCapsuleHeight(cx),
			onSelect:  selected.Set,
		}))
		children := []core.Node{strip}
		if floatingTopInsetKey.Use(cx) == nil {
			children = append([]core.Node{glassTopBackdrop(cx)}, children...)
		}
		return column(core.Style{
			FlexShrink: core.NoShrink, Padding: core.Edges{Left: glassBarGutter, Right: glassBarGutter, Top: glassTabTop, Bottom: 8},
		}, "", children...)
	}
	tabs := make([]core.Node, len(titles))
	refs := make([]core.Ref, len(titles))
	for i, title := range titles {
		i := i
		tabStyle := fill.Merge(core.Style{Height: core.Pct(100), JustifyContent: core.JustifyCenter, AlignItems: core.AlignCenter, Overflow: core.Hidden})
		tabs[i] = pressable(core.View{
			Ref: &refs[i], Role: core.RoleTab, Label: title,
			Style:   tabStyle,
			OnPress: func(core.PressEvent) { selected.Set(i) },
			Children: []core.Node{core.Text{Content: title, Style: textStyle(textSecondary, 500), Class: "text-on-surface-variant", ClassFunc: func() string {
				if selected.Get() == i {
					return "text-primary"
				}
				return "text-on-surface-variant"
			}}},
		})
	}
	cx.Effect(func() { refs[selected.Get()].Reveal(core.RevealOptions{}) })
	n := len(titles)
	stripWidth := func() core.Points { return max(slide.width.Get()-16, core.Points(56*n)) }
	move := core.NewMemoFunc(cx, func() core.AnimatedNode {
		w, tab := float64(slide.width.Get()), float64(stripWidth())/float64(n)
		if n < 2 || w <= 0 || tab <= 0 {
			return nil
		}
		return core.Interpolate(slide.offset, core.Interpolation{Input: []float64{0, float64(n-1) * w},
			Output: []float64{0, float64(n-1) * tab}, Extrapolate: core.ExtrapolateClamp})
	}, func(a, b core.AnimatedNode) bool { return false })
	indicator := core.View{
		PointerEvents: core.PointerEventsNone,
		Style:         core.Style{Position: core.Absolute, Bottom: core.Pt(0), Left: core.Pt(0), Width: core.Pct(100 / float32(n)), AlignItems: core.AlignCenter},
		StyleFunc: func() core.Style {
			if m := move.Get(); m != nil {
				return core.Style{Animated: &core.AnimatedStyle{TranslateX: m}}
			}
			return core.Style{}
		},
		Children: []core.Node{core.View{Class: "bg-primary",
			Style: core.Style{Width: core.Pt(32), Height: core.Pt(3), CornerRadii: core.Corners{TopLeft: 3, TopRight: 3}}}},
	}
	return column(core.Style{FlexShrink: core.NoShrink}, "bg-background",
		sideScroll{Style: core.Style{Height: core.Pt(48)}, Children: []core.Node{
			row(core.Style{Height: core.Pct(100), Padding: core.Symmetric(0, 8)}, "",
				core.View{Style: core.Style{Height: core.Pct(100), Direction: core.Row, FlexShrink: core.NoShrink},
					StyleFunc: func() core.Style { return core.Style{Width: core.Pt(stripWidth())} },
					Children:  append(tabs, indicator)})}},
		core.View{Style: core.Style{Height: core.Pt(1)}, Class: "bg-outline-variant"})
}

// filterChip is a Material 3 filter chip. Its border stays, transparent
// while selected, so selecting it moves nothing but the check it leads with.
func filterChip(name string, on func() bool, fn func()) core.View { return chip(name, on, fn, true) }

// compactChip is a filter chip without the check, for a row of choices whose
// places must not move as one is chosen, such as a search's sort.
func compactChip(name string, on func() bool, fn func()) core.View {
	return compactChipWithDisabled(name, on, nil, fn)
}

func compactChipWithDisabled(name string, on, disabled func() bool, fn func()) core.View {
	if iosGlassUI {
		return nativeCompactChip(name, on, disabled, false, fn)
	}
	button := chip(name, on, fn, false)
	button.Disabled = disabled
	return button
}

func radioChip(name string, on, disabled func() bool, fn func()) core.View {
	button := compactChipWithDisabled(name, on, disabled, fn)
	if button.Role != core.RoleNone {
		button.Role, button.Checked = core.RoleRadio, on
	}
	return button
}

func chip(name string, on func() bool, fn func(), check bool) core.View {
	leads := func() bool { return check && on() }
	if glassUI {
		return pressable(core.View{
			Role: core.RoleButton, Label: name, Selected: on, OnPress: func(core.PressEvent) { fn() },
			StyleFunc: func() core.Style {
				if leads() {
					return core.Style{Padding: core.Edges{Left: 8, Right: 12}}
				}
				return core.Style{}
			},
			Style: glassRegular(16, true).Merge(core.Style{
				Direction: core.Row, Height: core.Pt(32), Padding: core.Symmetric(0, 12), Gap: 6,
				AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, Overflow: core.Visible,
			}),
			HitSlop: core.Edges{Top: 8, Bottom: 8},
			Children: []core.Node{
				core.Show{When: on, Then: func(*core.Scope) core.Node {
					return core.View{
						PointerEvents: core.PointerEventsNone,
						Class:         "bg-primary/14",
						Style:         fillAbs.Merge(core.Style{CornerRadius: 16, BorderCurve: cornerCurve}),
					}
				}},
				core.Show{When: leads, Then: func(*core.Scope) core.Node { return icon(&symbols.Check, 16, "text-primary") }},
				core.Text{Content: name, Style: textStyle(textSecondary, 500), ClassFunc: func() string {
					if on() {
						return "text-primary"
					}
					return "text-on-surface"
				}}},
		})
	}
	return pressable(core.View{
		Role: core.RoleButton, Label: name, Selected: on, OnPress: func(core.PressEvent) { fn() },
		ClassFunc: func() string {
			if on() {
				return "bg-primary-container border-transparent"
			}
			return "border-outline-variant"
		},
		// Selected, the chip leads with a check and keeps 8dp before it.
		StyleFunc: func() core.Style {
			if leads() {
				return core.Style{Padding: core.Edges{Left: 8, Right: 12}}
			}
			return core.Style{}
		},
		Style: core.Style{Direction: core.Row, Height: core.Pt(32), Padding: core.Symmetric(0, 12), Gap: 8, BorderWidth: 1, CornerRadius: 8, BorderCurve: cornerCurve, AlignItems: core.AlignCenter,
			JustifyContent: core.JustifyCenter, Overflow: core.Hidden},
		// The chip takes presses over 48dp, as Material 3 asks of a target.
		HitSlop: core.Edges{Top: 8, Bottom: 8},
		Children: []core.Node{
			core.Show{When: leads, Then: func(*core.Scope) core.Node { return icon(&symbols.Check, 18, "text-on-primary-container") }},
			core.Text{Content: name, Style: textStyle(textSecondary, 500), ClassFunc: func() string {
				if on() {
					return "text-on-primary-container"
				}
				return "text-on-surface-variant"
			}}},
	})
}

// segmentedControl renders a single-select segmented button: an iOS 26/27
// Liquid Glass capsule with a spring-animated concentric pill on iOS, and a
// Material Design 3 connected outlined segmented button elsewhere.
func segmentedControl(cx *core.Scope, role core.Role, labels []string, selected func() int, onSelect func(int)) core.Node {
	if isGlassUI(cx) {
		return glassSegmentedControl(cx, role, labels, selected, onSelect)
	}
	children := make([]core.Node, 0, len(labels)*2)
	for i, text := range labels {
		i, text := i, text
		if i > 0 {
			children = append(children, core.View{
				PointerEvents: core.PointerEventsNone,
				Class:         "bg-outline",
				Style:         core.Style{Width: core.Pt(1), Height: core.Pct(100), FlexShrink: core.NoShrink},
			})
		}
		isSelected := func() bool { return selected() == i }
		v := core.View{
			Role: role, Label: text, Selected: isSelected,
			OnPress: func(core.PressEvent) { onSelect(i) },
			ClassFunc: func() string {
				if isSelected() {
					return "bg-primary-container"
				}
				return ""
			},
			Style: core.Style{
				Direction: core.Row, Height: core.Pct(100), MinWidth: core.Pt(48),
				Padding: core.Symmetric(0, 10), Gap: 4,
				AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter,
				FlexShrink: core.NoShrink, Overflow: core.Hidden,
			},
			Children: []core.Node{
				core.Show{When: isSelected, Then: func(*core.Scope) core.Node {
					return icon(&symbols.Check, 16, "text-on-primary-container")
				}},
				core.Text{Content: text, MaxLines: 1, Style: textStyle(textSecondary, 500), ClassFunc: func() string {
					if isSelected() {
						return "text-on-primary-container"
					}
					return "text-on-surface"
				}},
			},
		}
		if role == core.RoleRadio {
			v.Checked = isSelected
		}
		children = append(children, pressable(v))
	}
	return core.View{
		Class: "border-outline",
		Style: core.Style{
			Direction: core.Row, Height: core.Pt(40), CornerRadius: 20, BorderWidth: 1,
			AlignItems: core.AlignCenter, FlexShrink: core.NoShrink, Overflow: core.Hidden,
		},
		Children: children,
	}
}

// filledButton is a Material 3 filled button, or a compact interactive prominent
// capsule on iOS Liquid Glass, dimmed while enabled says no.
func filledButton(text string, enabled func() bool, fn func()) core.View {
	return filledButtonFunc(func() string { return text }, enabled, fn)
}

func filledButtonFunc(text func() string, enabled func() bool, fn func()) core.View {
	if !glassUI {
		v := tap("", fn, core.Style{Padding: core.Symmetric(10, 24), CornerRadius: 20, BorderCurve: cornerCurve,
			Overflow: core.Hidden, FlexShrink: core.NoShrink, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter,
			Disabled: &core.Style{Opacity: core.Alpha(0.4)}}, "bg-primary",
			core.Text{ContentFunc: text, MaxLines: 1, Style: textStyle(textSecondary, 500), Class: "text-on-primary"})
		v.LabelFunc = text
		v.Disabled = func() bool { return !enabled() }
		return v
	}
	style := core.Style{Height: core.Pt(36), Padding: core.Symmetric(0, 18), CornerRadius: 20,
		BorderCurve: cornerCurve, Overflow: core.Visible, FlexShrink: core.NoShrink,
		AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, Disabled: &core.Style{Opacity: core.Alpha(0.4)}}
	if iosGlassUI {
		return nativeSizedGlassActionFunc(text, "", style, enabled, fn,
			core.Text{ContentFunc: text, MaxLines: 1, Style: textStyle(textSecondary, 600)})
	}
	v := tap("", fn, style.Merge(glassClear(18, true)), "bg-primary",
		core.Text{ContentFunc: text, MaxLines: 1, Style: textStyle(textSecondary, 600), Class: "text-on-primary"})
	v.LabelFunc = text
	v.Disabled = func() bool { return !enabled() }
	return v
}

func solidButton(text string, horizontalPadding core.Points, enabled func() bool, fn func()) core.View {
	v := tap(text, fn, core.Style{Padding: core.Symmetric(10, horizontalPadding), CornerRadius: 20, BorderCurve: cornerCurve,
		Overflow: core.Hidden, FlexShrink: core.NoShrink, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter,
		Disabled: &core.Style{Opacity: core.Alpha(0.4)}}, "bg-primary", label(text, textSecondary, 500, "text-on-primary"))
	v.Disabled = func() bool { return !enabled() }
	return v
}

// m3Switch is a Material 3 switch: a 52x32 track whose thumb grows from 16 to
// 24dp and slides across as it turns on, the track filling with the primary
// color; off, it is outlined.
func m3Switch(on func() bool, set func(bool), name string) core.View {
	move := core.Transition{Duration: 200 * time.Millisecond, Easing: emphasized,
		Properties: core.TransitionTransform | core.TransitionBackground | core.TransitionOpacity}
	track := core.View{
		Role: core.RoleSwitch, Label: name, Checked: on,
		OnPress: func(core.PressEvent) { set(!on()) },
		ClassFunc: func() string {
			if on() {
				return "bg-primary"
			}
			return "bg-outline"
		},
		Style: core.Style{Width: core.Pt(52), Height: core.Pt(32), CornerRadius: 16, FlexShrink: core.NoShrink, Overflow: core.Hidden,
			Transition: move},
		HitSlop: core.Edges{Top: 8, Bottom: 8},
		Children: []core.Node{
			core.View{Class: "bg-surface-container-highest", Style: insetAbs(2).Merge(core.Style{CornerRadius: 14, Transition: move}),
				StyleFunc: func() core.Style {
					if on() {
						return core.Style{Opacity: core.Alpha(0)}
					}
					return core.Style{Opacity: core.Alpha(1)}
				}},
			core.View{
				ClassFunc: func() string {
					if on() {
						return "bg-on-primary"
					}
					return "bg-outline"
				},
				Style: core.Style{Position: core.Absolute, Top: core.Pt(4), Left: core.Pt(4), Width: core.Pt(24), Height: core.Pt(24), CornerRadius: 12, Transition: move},
				StyleFunc: func() core.Style {
					if on() {
						return core.Style{Transform: core.Transform{TranslateX: 20, Scale: 1}}
					}
					return core.Style{Transform: core.Transform{TranslateX: 0, Scale: 16.0 / 24}}
				}},
		},
	}
	return track
}
