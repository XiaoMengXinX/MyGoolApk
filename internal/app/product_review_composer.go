package app

import (
	"strconv"
	"strings"

	"github.com/nsgo-dev/nsgo/core"

	"app/internal/backend"
)

type productReviewEditor struct {
	names     []string
	scores    []*core.Signal[int]
	good, bad *core.Signal[string]
	owner     *core.Signal[bool]
}

func newProductReviewEditor(cx *core.Scope, items []string) *productReviewEditor {
	names := append([]string{"总体评分"}, items...)
	scores := make([]*core.Signal[int], len(names))
	for i := range scores {
		scores[i] = core.NewSignal(cx, 0)
	}
	return &productReviewEditor{names: names, scores: scores, good: core.NewSignal(cx, ""),
		bad: core.NewSignal(cx, ""), owner: core.NewSignal(cx, false)}
}

func (e *productReviewEditor) complete() bool {
	for _, stars := range e.scores {
		if stars.Get() == 0 {
			return false
		}
	}
	return true
}

func (e *productReviewEditor) observe() {
	for _, stars := range e.scores {
		stars.Get()
	}
	e.owner.Get()
	e.good.Get()
	e.bad.Get()
}

func (e *productReviewEditor) restore(draft backend.ProductReviewDraft) {
	e.scores[0].Set(draft.Stars)
	for i, stars := range draft.Items {
		e.scores[i+1].Set(stars)
	}
	e.good.Set(draft.Good)
	e.bad.Set(draft.Bad)
	e.owner.Set(draft.Owner)
}

func (e *productReviewEditor) draft() *backend.ProductReviewDraft {
	items := make([]int, len(e.scores)-1)
	for i, score := range e.scores[1:] {
		items[i] = score.GetUntracked()
	}
	return &backend.ProductReviewDraft{Stars: e.scores[0].GetUntracked(), Items: items, Owner: e.owner.GetUntracked(),
		Good: strings.TrimSpace(e.good.GetUntracked()), Bad: strings.TrimSpace(e.bad.GetUntracked())}
}

func (e *productReviewEditor) view(product string, disabled func() bool) core.Node {
	fields := []core.Node{label(product, textTitle, 500, "text-on-surface")}
	for i, name := range e.names {
		score := e.scores[i]
		stars := make([]core.Node, 5)
		for j := range stars {
			n := j + 1
			button := tap(name+" "+strconv.Itoa(n)+"星", func() { score.Set(n) },
				core.Style{Width: core.Pt(44), Height: core.Pt(44), AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, CornerRadius: 22}, "",
				core.Dynamic(func(*core.Scope) core.Node {
					if n <= score.Get() {
						return icon(&symbols.Star, 24, "text-primary")
					}
					return icon(&symbols.Star, 24, "text-on-surface-variant")
				}))
			button.Role, button.Checked, button.Disabled = core.RoleRadio, func() bool { return score.Get() == n }, disabled
			stars[j] = button
		}
		fields = append(fields, label(name, textSecondary, 500, "text-on-surface"),
			row(core.Style{AlignItems: core.AlignCenter}, "", stars...))
	}
	field := func(name string, value *core.Signal[string]) core.Node {
		return core.Input{Label: name, Placeholder: name, Value: value.Get, OnChange: value.Set,
			Disabled: disabled, Multiline: true, Class: "bg-surface-container-high text-on-surface",
			Style: textStyle(textBody, 400).Merge(core.Style{Height: core.Pt(72), Padding: core.Symmetric(8, 12), CornerRadius: 12})}
	}
	fields = append(fields, field("优点", e.good), field("缺点", e.bad),
		toggleOptionRow("已购买", "", e.owner.Get, func() bool { return !disabled() }, e.owner.Set))
	return column(core.Style{Padding: core.Edges{Top: 8, Left: 16, Right: 16}, Gap: 6}, "", fields...)
}
