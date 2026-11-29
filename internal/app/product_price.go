package app

import (
	"github.com/nsgo-dev/nsgo/core"

	"app/internal/backend"
)

func lowestPriceCard(c *backend.Card) core.Node {
	var published core.Node
	if c.Subtitle != "" {
		published = label("发布时间："+c.Subtitle, textCaption, 400, "text-on-surface-variant")
	}
	return column(core.Style{Margin: core.Edges{Top: 8, Left: 16, Right: 16},
		Padding: core.All(12), Gap: 12, CornerRadius: 12}, "bg-surface-container-low",
		row(core.Style{Gap: 8, Wrap: core.Wrap, AlignItems: core.AlignCenter, JustifyContent: core.JustifySpaceBetween}, "",
			label(c.Title, textSecondary, 600, "text-on-surface"), published),
		row(core.Style{Gap: 8, AlignItems: core.AlignBaseline}, "",
			label("当前最低价", textSecondary, 400, "text-on-surface-variant"),
			label(c.Price, textTitle, 700, "text-primary")))
}

func purchasePriceLine(price *backend.PurchasePrice) core.Node {
	kids := []core.Node{
		pill(titled("到手价"), "bg-primary-container text-on-primary-container"),
		label(price.Amount, textBody, 600, "text-primary"),
	}
	if price.Configuration != "" {
		kids = append(kids, pill(titled(price.Configuration), "bg-surface-container-high text-on-surface-variant"))
	}
	return row(core.Style{Gap: 8, Wrap: core.Wrap, AlignItems: core.AlignCenter, PointerEvents: core.PointerEventsNone}, "", kids...)
}
