package app

import (
	"math"
	"slices"
	"time"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
)

const fixedHomeChannels = headlineTab + 1

type homeChannelPicker struct {
	a        *App
	open     *core.Signal[bool]
	editing  *core.Signal[bool]
	draft    *core.Signal[[]pageTab]
	gridTabs *core.Signal[[]pageTab]
	config   homeChannelConfig
	pending  *homeChannelConfig
}

func newHomeChannelPicker(cx *core.Scope, a *App) *homeChannelPicker {
	return &homeChannelPicker{
		a: a, config: defaultHomeChannelConfig(), open: core.NewSignal(cx, false), editing: core.NewSignal(cx, false),
		draft:    core.NewSignalFunc(cx, []pageTab(nil), slices.Equal),
		gridTabs: core.NewSignalFunc(cx, []pageTab(nil), slices.Equal),
	}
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
	tabs := config.visible(p.a.local.HomeChannels)
	p.a.replaceRootTabs(p.a.home, tabs, config.defaultIndex(tabs))
}

func (p *homeChannelPicker) apply() {
	g := p.a.home.GetUntracked()
	p.applySelection(p.draft.GetUntracked(), g.tabs[g.selected.GetUntracked()])
}

func (p *homeChannelPicker) applySelection(tabs []pageTab, selected pageTab) {
	p.gridTabs.Set(tabs)
	a, g := p.a, p.a.home.GetUntracked()
	first := p.config.defaultIndex(tabs)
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
		channels = make([]string, 0, len(tabs)-len(p.config.fixed))
		for _, tab := range tabs[len(p.config.fixed):] {
			channels = append(channels, tab.URL)
		}
	}
	a.local.HomeChannels = channels
	a.saveLocalState()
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
	top := func() core.Points { return max(env.SafeArea().Top, 8) + topBarHeight }
	panelMotion := core.Transition{Duration: 230 * time.Millisecond, Easing: emphasized, Properties: core.TransitionLayout}
	collapsed := core.Style{MaxHeight: core.Pt(0)}
	header := row(core.Style{AlignItems: core.AlignCenter, FlexShrink: core.NoShrink, Padding: core.Edges{Left: 16, Right: 4}}, "",
		core.Text{Content: "我的频道", Style: fill.Merge(textStyle(textTitle, 500)), Class: "text-on-surface"},
		core.Dynamic(func(*core.Scope) core.Node {
			if p.editing.Get() {
				return textButton("完成", func() { p.apply(); p.editing.Set(false) })
			}
			return textButton("编辑", func() { p.editing.Set(true) })
		}),
		iconAction(&symbols.Close, "关闭全部频道", p.close))
	return base.Dialog{
		Open: p.open.Get, OnOpenChange: func(open bool, _ base.Reason) {
			if !open {
				p.close()
			}
		},
		Label: "全部频道", Animation: core.ModalNone, After: []core.Node{p.a.modalToasts(p.open.Get)},
		StartingStyle: collapsed, EndingStyle: collapsed,
		Android:           core.AndroidModalProps{StatusBarTranslucent: true},
		LayerStyle:        core.Style{JustifyContent: core.JustifyStart},
		BackdropStyle:     core.Style{Background: core.RGBA(0x000000, 0.32)},
		BackdropStyleFunc: func() core.Style { return core.Style{Top: core.Pt(top())} },
		PopupStyle:        core.Style{Width: core.Pct(100), MaxWidth: core.Pt(640), FlexShrink: core.NoShrink, Overflow: core.Hidden, Transition: panelMotion},
		PopupStyleFunc:    func() core.Style { return core.Style{Margin: core.Edges{Top: top()}} },
		Children: []core.Node{core.View{
			Class: "bg-surface-container-low",
			Style: core.Style{FlexShrink: core.NoShrink, Overflow: core.Hidden, CornerRadii: core.Corners{BottomLeft: 24, BottomRight: 24},
				Padding: core.Edges{Top: 4, Bottom: 16}},
			StyleFunc: func() core.Style {
				return core.Style{MaxHeight: core.Pt(max(0, env.Window().Height-top()-env.SafeArea().Bottom-12))}
			},
			Children: []core.Node{header, core.Scroll{Style: core.Style{FlexShrink: core.Shrink(1)}, Children: []core.Node{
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
		}},
	}
}

const (
	channelColumns    = 4
	channelTileHeight = 48
	channelGap        = 8
	channelRowStep    = channelTileHeight + channelGap
)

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
	step := func(w core.Points) core.Points { return (w + channelGap) / channelColumns }
	origin := func(i int) core.Point {
		return core.Point{X: core.Points(i%channelColumns) * step(width.Get()), Y: core.Points(i / channelColumns * channelRowStep)}
	}
	position := func(i int) core.Style {
		at := origin(i)
		return core.Style{Left: core.Pt(at.X), Top: core.Pt(at.Y), Width: core.Pt(max(0, step(width.Get())-channelGap))}
	}
	tileStyle := core.Style{Position: core.Absolute, Height: core.Pt(channelTileHeight), CornerRadius: 12, Overflow: core.Hidden,
		JustifyContent: core.JustifyCenter, AlignItems: core.AlignCenter}
	removeStyle := core.Style{Position: core.Absolute, Top: core.Pt(0), Right: core.Pt(0), Width: core.Pt(32), Height: core.Pt(24),
		JustifyContent: core.JustifyCenter, AlignItems: core.AlignCenter, CornerRadius: 12, Overflow: core.Hidden}
	revealOrder := func() {
		drag.Set(idle)
		p.gridTabs.Set(p.draft.GetUntracked())
	}
	nodes := make([]core.Node, 0, len(tabs)+1)
	for i, tab := range tabs {
		v := core.View{
			Role: core.RoleButton, Label: tab.Title, Style: tileStyle,
			StyleFunc: func() core.Style { return position(i) },
			ClassFunc: func() string {
				if !editing {
					g := p.a.home.Get()
					if g.tabs[g.selected.Get()] == tab {
						return "bg-secondary-container"
					}
				}
				return "bg-surface-container-high"
			},
		}
		ink := "text-on-surface"
		if editing && i < len(p.config.fixed) {
			ink = "text-on-surface-variant/60"
			v.Role = core.RoleNone
		}
		v.Children = []core.Node{core.Text{Content: tab.Title, MaxLines: 1, Class: ink, Style: textStyle(textSecondary, 500)}}
		if !editing {
			v.OnPress = func(core.PressEvent) {
				p.applySelection(tabs, tab)
				p.dismiss()
			}
			v = pressable(v)
		} else if i >= len(p.config.fixed) {
			v.Label = "调整" + tab.Title
			v.Style.Transition = motion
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
					y := i/channelColumns + int(math.Round(float64(e.Translation.Y/channelRowStep)))
					x = min(max(x, 0), channelColumns-1)
					y = min(max(y, 0), (len(tabs)-1)/channelColumns)
					d.to = min(max(y*channelColumns+x, len(p.config.fixed)), len(tabs)-1)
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
			remove := tap("隐藏"+tab.Title, func() {
				current := p.draft.GetUntracked()
				at := slices.Index(current, tab)
				p.setDraft(slices.Delete(slices.Clone(current), at, at+1))
			}, removeStyle, "",
				icon(&symbols.Close, 16, "text-on-surface-variant"))
			v.Children = append(v.Children, remove)
		}
		nodes = append(nodes, v)
	}
	if editing {
		// The preview stays above the channels without reparenting the touch target.
		nodes = append(nodes, core.View{Class: "bg-surface-container-highest", PointerEvents: core.PointerEventsNone,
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
				labelFunc(func() string {
					if i := drag.Get().from; i >= 0 {
						return tabs[i].Title
					}
					return ""
				}, textSecondary, 500, "text-on-surface"),
				core.View{Style: removeStyle, Children: []core.Node{icon(&symbols.Close, 16, "text-on-surface-variant")}},
			},
		})
	}
	rows := (len(tabs) + channelColumns - 1) / channelColumns
	return core.View{Style: core.Style{Height: core.Pt(core.Points(rows*channelRowStep - channelGap)), FlexShrink: core.NoShrink},
		OnLayout: func(b core.Bounds) { width.Set(b.Size.Width) }, Children: nodes}
}

func (p *homeChannelPicker) channelOptions(*core.Scope) core.Node {
	tabs := p.draft.Get()
	if slices.Equal(tabs, p.config.defaults) && len(p.config.available)+len(p.config.fixed) == len(tabs) {
		return core.Group{}
	}
	var children []core.Node
	for _, tab := range p.config.available {
		if slices.Contains(tabs, tab) {
			continue
		}
		children = append(children, tap("添加"+tab.Title, func() { p.setDraft(append(slices.Clone(tabs), tab)) },
			core.Style{Direction: core.Row, Height: core.Pt(channelTileHeight), Padding: core.Symmetric(0, 10), Gap: 4, AlignItems: core.AlignCenter,
				CornerRadius: 12, Overflow: core.Hidden}, "bg-surface-container-high",
			icon(&symbols.Add, 18, "text-on-surface-variant"), label(tab.Title, textSecondary, 500, "text-on-surface")))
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
		row(core.Style{Wrap: core.Wrap, Gap: channelGap}, "", children...))
}
