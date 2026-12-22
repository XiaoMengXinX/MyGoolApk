package app

import (
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"

	"app/internal/diaglog"
)

const builtInHomeChannels = headlineTab + 1

type homeChannelPicker struct {
	a        *App
	folded   core.Points
	open     *core.Signal[bool]
	editing  *core.Signal[bool]
	draft    *core.Signal[[]pageTab]
	gridTabs *core.Signal[[]pageTab]
	config   homeChannelConfig
	pending  *homeChannelConfig
}

func newHomeChannelPicker(cx *core.Scope, a *App) *homeChannelPicker {
	p := &homeChannelPicker{
		a: a, config: defaultHomeChannelConfig(), open: core.NewSignal(cx, false), editing: core.NewSignal(cx, false),
		draft:    core.NewSignalFunc(cx, []pageTab(nil), slices.Equal),
		gridTabs: core.NewSignalFunc(cx, []pageTab(nil), slices.Equal),
	}
	cx.Effect(func() {
		if a.tab.Get() != 0 && p.open.GetUntracked() {
			p.close()
		}
	})
	return p
}

func (p *homeChannelPicker) setDraft(tabs []pageTab) {
	p.draft.Set(tabs)
	p.gridTabs.Set(tabs)
}

func (p *homeChannelPicker) openPicker() {
	p.setDraft(p.a.home.GetUntracked().tabs)
	p.editing.Set(false)
	p.open.Set(true)
}

func (p *homeChannelPicker) configure(config homeChannelConfig) {
	if p.open.GetUntracked() {
		p.pending = &config
		return
	}
	p.config = config
	tabs := config.visible(p.a.local)
	p.a.replaceRootTabs(p.a.home, tabs, homeHeadlineIndex(tabs))
}

func (p *homeChannelPicker) apply() {
	g := p.a.home.GetUntracked()
	p.applySelection(p.draft.GetUntracked(), g.tabs[g.selected.GetUntracked()])
}

func (p *homeChannelPicker) applySelection(tabs []pageTab, selected pageTab) {
	p.gridTabs.Set(tabs)
	a, g := p.a, p.a.home.GetUntracked()
	first := homeHeadlineIndex(tabs)
	index := tabIndex(tabs, selected)
	if index < 0 {
		index = first
	}
	if slices.Equal(g.tabs, tabs) {
		g.selectTab(index)
		return
	}
	var channels []string
	if !slices.Equal(tabs, p.config.defaults) {
		channels = make([]string, 0, len(tabs))
		for _, tab := range tabs {
			channels = append(channels, homeChannelID(tab))
		}
		saved := a.local.HomeChannelOrder
		if saved == nil {
			saved = a.local.HomeChannels
		}
		channels = p.config.keepUnavailable(channels, saved)
	}
	a.local.HomeChannelOrder = channels
	a.local.HomeChannels = nil
	a.local.HomeBuiltInOrder = nil
	a.saveLocalState()
	diaglog.Infof("home channels: saved visible=%d custom_order=%t", len(tabs), channels != nil)
	next := a.newTabGroup(a.cx, tabs, index)
	next.first = first
	a.home.Set(next)
}

func (p *homeChannelPicker) dismiss() {
	p.open.Set(false)
	if config := p.pending; config != nil {
		p.pending = nil
		p.configure(*config)
	}
}

func (p *homeChannelPicker) close() {
	p.apply()
	p.dismiss()
}

func (p *homeChannelPicker) view() core.Node {
	env := p.a.cx.Env()
	glass := p.a.glass()
	top := func() core.Points {
		h := topBarHeight
		if glass {
			h = glassChannelBarHeight(p.a.cx) + glassChannelGap(p.a.cx)
		} else if env.Idiom() == core.IdiomPhone {
			h = phoneRootBarHeight - p.folded
		}
		return max(env.SafeArea().Top, 8) + h
	}
	panelMotion := core.Transition{Duration: 230 * time.Millisecond, Easing: emphasized, Properties: core.TransitionLayout}
	collapsed := core.Style{MaxHeight: core.Pt(0)}
	headerPad := core.Edges{Left: 16, Right: 4}
	headerGap, headerTop := core.Points(0), core.Points(4)
	if glass {
		headerPad = core.Edges{Left: 16, Right: 16, Top: 4, Bottom: 8}
		headerGap, headerTop = 8, 8
	}
	// Keep the spacing on the children so the panel can collapse to zero.
	header := row(core.Style{AlignItems: core.AlignCenter, FlexShrink: core.NoShrink,
		Padding: headerPad, Margin: core.Edges{Top: headerTop}, Gap: headerGap}, "",
		core.Text{Content: "我的频道", Style: fill.Merge(textStyle(textTitle, 500)), Class: "text-on-surface"},
		textButtonFunc(func() string {
			if p.editing.Get() {
				return "完成"
			}
			return "编辑"
		}, func() {
			if p.editing.GetUntracked() {
				p.apply()
				p.editing.Set(false)
				return
			}
			p.editing.Set(true)
		}),
		iconAction(&symbols.Close, "关闭全部频道", p.close))
	panelClass := "bg-surface-container-low"
	panelStyle := core.Style{FlexShrink: core.NoShrink, Overflow: core.Hidden, CornerRadii: core.Corners{BottomLeft: 24, BottomRight: 24}}
	backdrop := core.RGBA(0, 0.32)
	if glass {
		panelClass = ""
		panelStyle = glassRegular(28, false).Merge(core.Style{
			FlexShrink: core.NoShrink, Overflow: core.Hidden,
		})
		backdrop = core.RGBA(0, 0.22)
	}
	if frostedUI {
		panelClass = ""
	}
	// place, when set, adds where the panel lies and how far it has opened.
	panel := func(place func() core.Style) core.Node {
		return core.View{
			Class: panelClass,
			Style: panelStyle,
			StyleFunc: func() core.Style {
				st := core.Style{MaxHeight: core.Pt(max(0, env.Window().Height-top()-env.SafeArea().Bottom-12))}
				if frostedUI {
					// The same material as the bar the panel hangs from.
					st = st.Merge(frostedSurface(p.a.cx, "surface-container"))
				}
				if place != nil {
					st = st.Merge(place())
				}
				return st
			},
			Children: []core.Node{header, core.Scroll{Style: core.Style{FlexShrink: core.Shrink(1), Margin: core.Edges{Bottom: 16}}, Children: []core.Node{
				column(core.Style{Padding: core.Edges{Left: 16, Right: 16}, Gap: 8}, "",
					core.Dynamic(func(cx *core.Scope) core.Node {
						tabs, editing := p.gridTabs.Get(), p.editing.Get()
						grid := p.visibleGrid(cx, tabs, editing)
						if editing {
							return column(core.Style{Gap: 8}, "", label("拖动调整顺序", textCaption, 400, "text-on-surface-variant"), grid)
						}
						return grid
					}),
					core.Dynamic(p.channelOptions),
				),
			}}},
		}
	}
	return core.Dynamic(func(cx *core.Scope) core.Node {
		split := p.a.size.Get() == expanded
		inPane := (split && env.Desktop()) || (glass && p.a.wide())
		frosted := !inPane && frostedUI
		if inPane || frosted {
			// In a pane, the picker and its backdrop stay inside Home's.
			gutter := core.Points(0)
			if glass {
				gutter = glassBarGutter
			}
			return core.Presence{When: p.open.Get, Wait: true, Then: func(cx *core.Scope) core.Node {
				reduced := core.Untracked(cx, cx.Env().ReduceMotion)
				entered := core.NewSignal(cx, reduced)
				if !reduced {
					cx.RequestAnimationFrame(func(time.Time) { entered.Set(true) })
					cx.OnExit(func(done func()) { cx.AfterFunc(panelMotion.Duration, done) })
				}
				visible := func() bool { return entered.Get() && cx.Present() }
				scrim := core.View{
					TestID: "home-channels-backdrop",
					Style: fillAbs.Merge(core.Style{Background: backdrop, Transition: core.Transition{
						Duration: panelMotion.Duration, Easing: emphasized, Properties: core.TransitionOpacity,
					}}),
					StyleFunc: func() core.Style {
						style := core.Style{Opacity: core.Alpha(shown(visible()))}
						if !glass {
							style.Top = core.Pt(top())
						}
						return style
					},
					OnPress: func(core.PressEvent) { p.close() },
				}
				if frosted {
					// The input surface opts into touches even under PointerEventsNone.
					shield := core.Show{When: cx.Present, Then: func(*core.Scope) core.Node { return pageInputSurface() }}
					// The blur sees the page only from a panel straight in
					// the overlay, so the panel opens by its own height.
					return core.Overlay{Label: "全部频道", Role: core.RoleDialog, OnCancel: p.close,
						StyleFunc: func() core.Style {
							var left core.Points
							if p.a.wide() {
								left = railSpace(cx)
							}
							width := env.Window().Width - left - env.SafeArea().Right
							if split {
								width = listPaneWidth(contentRoom(cx))
							}
							st := core.Style{Position: core.Absolute, Top: core.Pt(0), Left: core.Pt(left), Width: core.Pt(width), Height: core.Pct(100)}
							if !cx.Present() {
								st.PointerEvents = core.PointerEventsNone
							}
							return st
						},
						Children: []core.Node{shield, scrim, panel(func() core.Style {
							st := core.Style{Position: core.Absolute, Top: core.Pt(top()), Left: core.Pt(0), Right: core.Pt(0), Transition: panelMotion}
							if !visible() {
								st.MaxHeight = core.Pt(0)
							}
							return st
						})}}
				}
				return core.View{
					Label: "全部频道", PointerEvents: core.PointerEventsBoxNone,
					Style: fillAbs.Merge(core.Style{Overflow: core.Hidden}),
					StyleFunc: func() core.Style {
						if !cx.Present() {
							return core.Style{PointerEvents: core.PointerEventsNone}
						}
						return core.Style{}
					},
					Children: []core.Node{
						scrim,
						core.View{
							PointerEvents: core.PointerEventsBoxNone,
							Style:         core.Style{Position: core.Absolute, Top: core.Pt(0), Left: core.Pt(0), Right: core.Pt(0)},
							StyleFunc: func() core.Style {
								return core.Style{Padding: core.Edges{Top: top(), Left: gutter, Right: gutter}}
							},
							Children: []core.Node{core.View{
								Style: core.Style{FlexShrink: core.NoShrink, Overflow: core.Hidden, Transition: panelMotion,
									CornerRadius: panelStyle.CornerRadius, CornerRadii: panelStyle.CornerRadii, BorderCurve: panelStyle.BorderCurve},
								StyleFunc: func() core.Style {
									if visible() {
										return core.Style{}
									}
									return collapsed
								},
								Children: []core.Node{panel(nil)},
							}},
						},
					},
				}
			}}
		}
		return base.Dialog{
			Open: p.open.Get, OnOpenChange: func(open bool, _ base.Reason) {
				if !open {
					p.close()
				}
			},
			Label: "全部频道", Animation: core.ModalNone, After: []core.Node{p.a.modalToasts(p.open.Get)},
			StartingStyle: collapsed, EndingStyle: collapsed,
			Android:       core.AndroidModalProps{StatusBarTranslucent: true},
			LayerStyle:    core.Style{JustifyContent: core.JustifyStart},
			BackdropStyle: core.Style{Background: backdrop},
			BackdropStyleFunc: func() core.Style {
				if glass {
					return core.Style{Top: core.Pt(0)}
				}
				return core.Style{Top: core.Pt(top())}
			},
			PopupStyle: core.Style{Width: core.Pct(100), MaxWidth: core.Pt(640), FlexShrink: core.NoShrink, Overflow: core.Hidden, Transition: panelMotion},
			PopupStyleFunc: func() core.Style {
				style := core.Style{Margin: core.Edges{Top: top()}}
				if glass {
					style.Width = core.Pt(min(640, env.Window().Width-2*glassBarGutter))
				}
				return style
			},
			Children: []core.Node{panel(nil)},
		}
	})
}

const (
	channelColumns    = 4
	channelTileHeight = 48
	channelGap        = 8
)

// channelTile is the look of a channel tile, shown or hidden: its height,
// corner, color, title and the mark in its corner.
type channelTile struct {
	height, radius core.Points
	class          string
	title, mark    core.Style
}

func newChannelTile(cx *core.Scope) channelTile {
	t := channelTile{
		height: scaledPillHeight(cx, lineHeight(textSecondary), channelTileHeight, 28),
		radius: 12, class: "bg-surface-container-high",
		title: textStyle(textSecondary, 500).Merge(core.Style{Padding: core.Edges{Left: 4, Right: 4}}),
		mark: core.Style{Position: core.Absolute, Top: core.Pt(0), Right: core.Pt(0), Width: core.Pt(32), Height: core.Pt(24),
			JustifyContent: core.JustifyCenter, AlignItems: core.AlignCenter, CornerRadius: 12, Overflow: core.Hidden},
	}
	if isGlassUI(cx) {
		t.radius, t.class = 16, "bg-on-surface/8"
	}
	return t
}

type reorderDrag struct {
	from, to int
	settling bool
}

// slot is where an item beside the dragged one makes room for it.
func (d reorderDrag) slot(i int) int {
	switch {
	case d.from < 0:
		return i
	case i == d.from:
		return d.to
	case i > d.from && i <= d.to:
		return i - 1
	case i >= d.to && i < d.from:
		return i + 1
	default:
		return i
	}
}

func (p *homeChannelPicker) visibleGrid(cx *core.Scope, tabs []pageTab, editing bool) core.Node {
	width := core.NewSignal(cx, core.Points(0))
	idle := reorderDrag{from: -1, to: -1}
	drag := core.NewSignal(cx, idle)
	offset := core.NewSignal(cx, core.Point{})
	motion := core.Transition{Duration: 180 * time.Millisecond, Easing: core.EaseOut, Properties: core.TransitionTransform}
	tile := newChannelTile(cx)
	tileHeight := tile.height
	rowStep := tileHeight + channelGap
	step := func(w core.Points) core.Points { return (w + channelGap) / channelColumns }
	origin := func(i int) core.Point {
		return core.Point{X: core.Points(i%channelColumns) * step(width.Get()), Y: core.Points(i/channelColumns) * rowStep}
	}
	position := func(i int) core.Style {
		at := origin(i)
		return core.Style{Left: core.Pt(at.X), Top: core.Pt(at.Y), Width: core.Pt(max(0, step(width.Get())-channelGap))}
	}
	tileClass, previewClass, selectedClass := tile.class, "bg-surface-container-highest", "bg-primary-container"
	if isGlassUI(cx) {
		previewClass, selectedClass = "bg-on-surface/16", "bg-primary/20"
	}
	tileStyle := core.Style{Position: core.Absolute, Height: core.Pt(tileHeight), CornerRadius: tile.radius, BorderCurve: cornerCurve, Overflow: core.Hidden,
		JustifyContent: core.JustifyCenter, AlignItems: core.AlignCenter}
	removeStyle, titleStyle := tile.mark, tile.title
	revealOrder := func() {
		drag.Set(idle)
		p.gridTabs.Set(p.draft.GetUntracked())
	}
	nodes := make([]core.Node, 0, len(tabs)+1)
	for i, tab := range tabs {
		v := core.View{
			Role: core.RoleButton, Label: tab.Title, Style: tileStyle,
			StyleFunc: func() core.Style { return position(i) },
			Children:  []core.Node{core.Text{Content: tab.Title, MaxLines: 1, Class: "text-on-surface", Style: titleStyle}},
		}
		if !editing {
			v.ClassFunc = func() string {
				g := p.a.home.Get()
				if g.tabs[g.selected.Get()] != tab {
					return tileClass
				}
				return selectedClass
			}
			v.OnPress = func(core.PressEvent) {
				p.applySelection(tabs, tab)
				p.dismiss()
			}
			v = pressable(v)
		} else {
			v.Class = tileClass
			v.Style.Transition = motion
			v.Label = "调整" + tab.Title
			v.StyleFunc = func() core.Style {
				d := drag.Get()
				s := position(i)
				if d.from == i {
					s.Opacity = core.Alpha(0)
				} else {
					from, to := origin(i), origin(d.slot(i))
					s.Transform = core.Transform{TranslateX: to.X - from.X, TranslateY: to.Y - from.Y}
				}
				return s
			}
			v.PanActivation = core.PanActivation{ActiveOffsetX: 4, ActiveOffsetY: 4}
			v.OnPan = func(e core.PanEvent) {
				d := drag.GetUntracked()
				if d.settling {
					return
				}
				if e.Phase == core.GestureBegan && d.from < 0 {
					d = reorderDrag{from: i, to: i}
				}
				if d.from != i {
					return
				}
				switch e.Phase {
				case core.GestureBegan, core.GestureChanged, core.GestureEnded:
					x := i%channelColumns + int(math.Round(float64(e.Translation.X/step(width.GetUntracked()))))
					y := i/channelColumns + int(math.Round(float64(e.Translation.Y/rowStep)))
					x = min(max(x, 0), channelColumns-1)
					y = min(max(y, 0), (len(tabs)-1)/channelColumns)
					d.to = min(y*channelColumns+x, len(tabs)-1)
					if e.Phase == core.GestureEnded {
						d.settling = true
						if i != d.to {
							next := slices.Delete(slices.Clone(tabs), i, i+1)
							// Apply the order even if Done closes the grid before the preview settles.
							p.draft.Set(slices.Insert(next, d.to, tab))
						}
					}
					offset.Set(e.Translation)
				case core.GestureCancelled:
					d.to, d.settling = i, true
				}
				drag.Set(d)
			}
			if tab.Kind != tabHeadline {
				remove := tap("隐藏"+tab.Title, func() {
					current := p.draft.GetUntracked()
					p.setDraft(slices.DeleteFunc(slices.Clone(current), func(t pageTab) bool { return t == tab }))
				}, removeStyle, "", icon(&symbols.Close, 16, "text-on-surface-variant"))
				v.Children = append(v.Children, remove)
			}
		}
		nodes = append(nodes, v)
	}
	if editing {
		// The preview stays above the channels without reparenting the touch target.
		nodes = append(nodes, core.View{Class: previewClass, PointerEvents: core.PointerEventsNone,
			Style:                       tileStyle.Merge(core.Style{ShadowColor: core.RGBA(0x000000, 0.28), ShadowRadius: 5, ShadowOffset: core.Point{Y: 2}}),
			AccessibilityElementsHidden: func() bool { return true },
			StyleFunc: func() core.Style {
				d := drag.Get()
				if d.from < 0 {
					return core.Style{Opacity: core.Alpha(0)}
				}
				s := position(d.from)
				if d.settling {
					from, to := origin(d.from), origin(d.to)
					s.Transform = core.Transform{TranslateX: to.X - from.X, TranslateY: to.Y - from.Y, Scale: 1}
					s.Transition = motion
				} else {
					at := offset.Get()
					s.Transform = core.Transform{TranslateX: at.X, TranslateY: at.Y, Scale: 1.04}
				}
				return s
			},
			OnTransitionEnd: func() {
				if drag.GetUntracked().settling {
					revealOrder()
				}
			},
			Children: []core.Node{
				core.Text{ContentFunc: func() string {
					if i := drag.Get().from; i >= 0 {
						return tabs[i].Title
					}
					return ""
				}, Class: "text-on-surface", MaxLines: 1, Style: titleStyle},
				core.Show{When: func() bool {
					i := drag.Get().from
					return i >= 0 && tabs[i].Kind != tabHeadline
				}, Then: func(*core.Scope) core.Node {
					return core.View{Style: removeStyle, Children: []core.Node{icon(&symbols.Close, 16, "text-on-surface-variant")}}
				}},
			},
		})
	}
	rows := (len(tabs) + channelColumns - 1) / channelColumns
	return core.View{Style: core.Style{Height: core.Pt(core.Points(rows)*rowStep - channelGap), FlexShrink: core.NoShrink},
		OnLayout: func(b core.Bounds) { width.Set(b.Size.Width) }, Children: nodes}
}

func (p *homeChannelPicker) channelOptions(cx *core.Scope) core.Node {
	tabs := p.draft.Get()
	if slices.Equal(tabs, p.config.defaults) && len(p.config.available) == len(tabs) {
		return core.Group{}
	}
	// Hidden channels are tiles like the shown ones, with an add mark where
	// those have their remove mark.
	tile := newChannelTile(cx)
	var children []core.Node
	for _, tab := range p.config.available {
		if slices.Contains(tabs, tab) {
			continue
		}
		children = append(children, tap("添加"+tab.Title, func() { p.setDraft(append(slices.Clone(tabs), tab)) },
			core.Style{Height: core.Pt(tile.height), CornerRadius: tile.radius, BorderCurve: cornerCurve, Overflow: core.Hidden,
				JustifyContent: core.JustifyCenter, AlignItems: core.AlignCenter}, tile.class,
			core.Text{Content: tab.Title, MaxLines: 1, Class: "text-on-surface", Style: tile.title},
			core.View{Style: tile.mark, Children: []core.Node{icon(&symbols.Add, 16, "text-on-surface-variant")}}))
	}
	reset := textButton("恢复默认", func() { p.setDraft(p.config.defaults) })
	header := core.Style{AlignItems: core.AlignCenter, Margin: core.Edges{Top: 12}}
	if len(children) == 0 {
		return row(header.Merge(core.Style{JustifyContent: core.JustifyEnd}), "", reset)
	}
	return column(core.Style{Gap: 8}, "",
		row(header, "",
			core.Text{Content: "已隐藏频道", Style: fill.Merge(textStyle(textBody, 500)), Class: "text-on-surface"},
			reset),
		core.View{Style: core.Style{Display: core.DisplayGrid, GridTemplateColumns: core.GridTracks(fmt.Sprintf("repeat(%d, 1fr)", channelColumns)), Gap: channelGap},
			Children: children})
}
