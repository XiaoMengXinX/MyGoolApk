package app

import (
	"math"
	"reflect"
	"slices"
	"time"

	"github.com/nsgo-dev/nsgo/core"

	"app/internal/backend"
)

const routeAccountCards = "account-cards"

type accountCardLayout struct {
	Order  []string `json:"order,omitempty"`
	Hidden []string `json:"hidden,omitempty"`
}

func (a *App) loadAccountCards() {
	s := &a.account
	uid := s.uid.GetUntracked()
	if uid == "" || s.cardsLoading {
		return
	}
	gen := s.cardsGen
	s.cardsLoading = true
	background(a, a.backend.AccountCards, func(cards []backend.AccountCard, err error) {
		if gen != s.cardsGen {
			return
		}
		s.cardsLoading = false
		// Unchanged cards stay as built, their pictures with them.
		if err == nil && !reflect.DeepEqual(cards, s.cards.GetUntracked()) {
			s.cards.Set(cards)
		}
	})
}

func managedCard(card backend.AccountCard) bool {
	return card.ID != "" && !card.Fixed && !card.Manager
}

func (l accountCardLayout) partition(cards []backend.AccountCard) (shown, hidden []backend.AccountCard) {
	for _, card := range cards {
		if !managedCard(card) {
			continue
		}
		if slices.Contains(l.Hidden, card.ID) {
			hidden = append(hidden, card)
		} else {
			shown = append(shown, card)
		}
	}
	order := func(id string) int {
		if i := slices.Index(l.Order, id); i >= 0 {
			return i
		}
		return len(l.Order)
	}
	slices.SortStableFunc(shown, func(a, b backend.AccountCard) int { return order(a.ID) - order(b.ID) })
	return shown, hidden
}

func (a *App) accountCardSection() core.Node {
	// The heading sits midway between the shortcuts and the cards.
	const headingTop, headingGap = 12, 12
	return core.Dynamic(func(cx *core.Scope) core.Node {
		cards := a.account.cards.Get()
		shown, hidden := a.account.cardLayout.Get().partition(cards)
		hasManaged := len(shown)+len(hidden) > 0
		var rows []core.Node
		gap := meCardGap
		for _, entry := range cards {
			if entry.Manager {
				if hasManaged {
					manage := textButton("卡片管理", func() { a.push(routeAccountCards, "") })
					manage.Style.Height = core.Pt(28)
					manage.Style.CornerRadius = 14
					manage.HitSlop = core.Symmetric(headingGap, 0)
					rows = append(rows, row(core.Style{Margin: core.Edges{Top: headingTop},
						Padding: core.Edges{Left: 16, Right: 4}, AlignItems: core.AlignCenter}, "",
						core.Text{Content: entry.Card.Title, Style: fill.Merge(textStyle(textBody, 600)), Class: "text-on-surface"},
						manage))
					gap = headingGap
				}
				continue
			}
			if managedCard(entry) {
				if len(shown) == 0 {
					continue
				}
				entry, shown = shown[0], shown[1:]
			}
			card := entry.Card
			rows = append(rows, column(core.Style{Margin: core.Edges{Top: gap}}, "",
				a.cardViewWithStyle(cx, func() backend.PageEntry { return backend.PageEntry{Card: &card} }, nil, true)))
			gap = meCardGap
		}
		return core.Group(rows)
	})
}

func (a *App) saveAccountCardLayout(layout accountCardLayout) {
	if a.local.AccountCards == nil {
		a.local.AccountCards = make(map[string]accountCardLayout)
	}
	a.local.AccountCards[a.account.uid.GetUntracked()] = layout
	a.account.cardLayout.Set(layout)
	a.saveLocalState()
}

func (a *App) accountCardsPage() core.Node {
	return a.screen(titled("卡片管理"), nil,
		core.Scroll{Style: fill, Children: []core.Node{
			core.Dynamic(func(cx *core.Scope) core.Node {
				layout := a.account.cardLayout.Get()
				shown, hidden := layout.partition(a.account.cards.Get())
				move := func(from, to int) {
					ids := make([]string, len(shown))
					for i, card := range shown {
						ids[i] = card.ID
					}
					id := ids[from]
					layout.Order = slices.Insert(slices.Delete(ids, from, from+1), to, id)
					a.saveAccountCardLayout(layout)
				}
				remove := func(id string) {
					layout.Hidden = append(slices.Clone(layout.Hidden), id)
					a.saveAccountCardLayout(layout)
				}
				add := func(id string) {
					layout.Hidden = slices.DeleteFunc(slices.Clone(layout.Hidden), func(hidden string) bool { return hidden == id })
					a.saveAccountCardLayout(layout)
				}
				items := []core.Node{settingsLabel("已添加")}
				if len(shown) == 0 {
					items = append(items, cardTitle("暂无卡片", core.All(16)))
				} else {
					titles := make([]string, len(shown))
					for i, card := range shown {
						titles[i] = card.Card.Title
					}
					items = append(items, accountItemOrder(cx, titles, move, func(i int) { remove(shown[i].ID) }))
				}
				if len(hidden) > 0 {
					rows := make([]core.Node, 0, len(hidden))
					for _, card := range hidden {
						title := card.Card.Title
						rows = append(rows, accountCardEditRow(title, accountCardToggle(title, false, func() { add(card.ID) })))
					}
					items = append(items, settingsLabel("未添加"), listGroup(rows...))
				}
				return column(core.Style{Padding: core.Symmetric(0, 16), Gap: 8}, "", append(items, bottomSpace(24, true))...)
			}),
		}},
	)
}

const accountCardRowHeight = 56

func accountCardEditRow(title string, toggle core.Node, trailing ...core.Node) core.View {
	return core.View{
		Style: core.Style{Direction: core.Row, Height: core.Pt(accountCardRowHeight), Padding: core.Edges{Left: 4, Right: 4}, Gap: 4, AlignItems: core.AlignCenter},
		Children: append([]core.Node{toggle, core.Text{Content: title, MaxLines: 1, Class: "text-on-surface",
			Style: fill.Merge(textStyle(textBody, 400))}}, trailing...),
	}
}

func accountCardBar(width core.Points, class string) core.Node {
	return core.View{Class: class, Style: core.Style{Width: core.Pt(width), Height: core.Pt(2), CornerRadius: 1}}
}

func accountCardToggle(title string, added bool, toggle func()) core.Node {
	action, background := "添加", "bg-secondary-container"
	var glyph core.Node = icon(&symbols.Add, 18, "text-on-secondary-container")
	if added {
		action, background = "移除", "bg-error-container"
		glyph = accountCardBar(12, "bg-on-error-container")
	}
	button := column(core.Style{Width: core.Pt(28), Height: core.Pt(28), CornerRadius: 14,
		AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter}, background, glyph)
	target := core.Style{Width: core.Pt(48), Height: core.Pt(48), CornerRadius: 24,
		AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, FlexShrink: core.NoShrink}
	if toggle == nil {
		return column(target, "", button)
	}
	return tap(action+title, toggle, target, "", button)
}

func accountItemOrder(cx *core.Scope, titles []string, move func(int, int), remove func(int)) core.Node {
	idle := reorderDrag{from: -1, to: -1}
	drag := core.NewSignal(cx, idle)
	offset := core.NewSignal(cx, core.Points(0))
	motion := core.Transition{Duration: 180 * time.Millisecond, Easing: core.EaseOut, Properties: core.TransitionTransform}
	handle := func() core.View {
		return core.View{
			Style: core.Style{Width: core.Pt(48), Height: core.Pt(48), Overflow: core.Hidden,
				Gap: 4, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, FlexShrink: core.NoShrink},
			Children: []core.Node{accountCardBar(16, "bg-on-surface-variant"), accountCardBar(16, "bg-on-surface-variant")},
		}
	}
	rows := make([]core.Node, 0, len(titles)+1)
	for i, title := range titles {
		grip := handle()
		if len(titles) > 1 {
			grip.Label = "拖动调整" + title
			grip.Accessible = true
			if i > 0 {
				grip.AccessibilityActions = append(grip.AccessibilityActions, core.AccessibilityAction{Name: "up", Label: "上移"})
			}
			if i+1 < len(titles) {
				grip.AccessibilityActions = append(grip.AccessibilityActions, core.AccessibilityAction{Name: "down", Label: "下移"})
			}
			grip.OnAccessibilityAction = func(name string) {
				switch name {
				case "up":
					move(i, i-1)
				case "down":
					move(i, i+1)
				}
			}
			grip.PanActivation = core.PanActivation{ActiveOffsetY: 4}
			grip.OnPan = func(event core.PanEvent) {
				y := min(max(event.Translation.Y, core.Points(-i*accountCardRowHeight)), core.Points((len(titles)-1-i)*accountCardRowHeight))
				to := i + int(math.Round(float64(y/accountCardRowHeight)))
				switch event.Phase {
				case core.GestureBegan, core.GestureChanged:
					offset.Set(y)
					drag.Set(reorderDrag{from: i, to: to})
				case core.GestureEnded:
					if i != to {
						move(i, to)
					}
					drag.Set(idle)
				case core.GestureCancelled:
					drag.Set(idle)
				}
			}
		}
		entry := accountCardEditRow(title, accountCardToggle(title, true, func() { remove(i) }), grip)
		entry.Style.Transition = motion
		entry.StyleFunc = func() core.Style {
			d := drag.Get()
			if d.from == i {
				return core.Style{Opacity: core.Alpha(0)}
			}
			return core.Style{Transform: core.Transform{TranslateY: core.Points((d.slot(i) - i) * accountCardRowHeight)}}
		}
		rows = append(rows, entry)
	}
	// Keep the handle under the original touch and draw the lifted row above its neighbors.
	rows = append(rows, core.Show{When: func() bool { return drag.Get().from >= 0 }, Then: func(*core.Scope) core.Node {
		title := titles[drag.GetUntracked().from]
		preview := accountCardEditRow(title, accountCardToggle(title, true, nil), handle())
		preview.Class = "bg-surface-container-high"
		preview.Style = preview.Style.Merge(core.Style{Position: core.Absolute, Left: core.Pt(0), Right: core.Pt(0), Top: core.Pt(0), CornerRadius: 16})
		preview.StyleFunc = func() core.Style {
			y := core.Points(drag.Get().from*accountCardRowHeight) + offset.Get()
			return core.Style{Transform: core.Transform{TranslateY: y}}
		}
		preview.PointerEvents = core.PointerEventsNone
		preview.AccessibilityElementsHidden = func() bool { return true }
		return preview
	}})
	return listGroup(rows...)
}
