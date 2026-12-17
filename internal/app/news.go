package app

import (
	"fmt"
	"math"

	"github.com/nsgo-dev/nsgo/core"

	"app/internal/backend"
)

// imageGridCard is the day's headlines, each title on its picture.
func (a *App) imageGridCard(cx *core.Scope, c *backend.Card) core.Node {
	cells := make([]core.Node, 0, len(c.Items))
	scrim := fillAbs.Merge(core.Style{JustifyContent: core.JustifyEnd, Padding: core.Edges{Top: 24, Right: 10, Bottom: 8, Left: 10},
		Gradients: []core.Gradient{{Kind: core.GradientLinear, Stops: []core.ColorStop{
			{Color: core.RGBA(0, 0.7), At: core.Pct(0)},
			{Color: core.RGBA(0, 0.45), At: core.Pct(55)},
			{Color: core.RGBA(0, 0), At: core.Pct(100)},
		}}}})
	for _, it := range c.Items {
		cells = append(cells, core.View{
			Style: core.Style{MinWidth: core.Pt(0), Padding: core.All(4)},
			Children: []core.Node{tap(it.Title, func() { a.openCardItem(it) },
				core.Style{CornerRadius: 12, AspectRatio: 4.0 / 3}, "bg-surface-container-high",
				a.picOf(cx, it.Pic, core.Cover, "", fillAbs),
				column(scrim, "", core.Text{Content: it.Title, MaxLines: 2, Class: "text-white",
					Style: textStyle(textSecondary, 600)}))},
		})
	}
	return cardGrid(cx, cells, core.All(4), 2, 180)
}

// Estimate the same three layouts used by newsRow until the virtual
// column measures the headline and thumbnails.
func newsHeight(e *backend.PageEntry, width core.Points) core.Points {
	const padding, gap = 24, 12
	count := newsPictures(len(e.Feed.Images), 3)
	inner := width - padding
	titleWidth := inner
	if count == 1 {
		titleWidth -= 112 + gap
	}
	lines := min(3, max(1, int(math.Ceil(float64(textWidth(e.Title, zoomed(textBody))/titleWidth)))))
	body := core.Points(lines)*zoomed(lineHeight(textBody)) + gap + zoomed(lineHeight(textCaption))
	switch count {
	case 1:
		body = max(body, 84)
	case 3:
		body += gap + (inner/core.Points(count)-4)*3/4
	}
	return padding + body
}

// newsPictures is how many of a post's pictures its row shows: a row of
// three, or one beside the headline, as the official app does.
func newsPictures(n, limit int) int {
	if n >= 3 && limit >= 3 {
		return 3
	}
	return min(n, 1)
}

// newsCard keeps the server's editorial headline separate from the post's body.
func (a *App) newsCard(cx *core.Scope, get func() backend.PageEntry) core.Node {
	return column(core.Style{Padding: core.Edges{Top: 4, Right: 8, Bottom: 4, Left: 8}}, "bg-surface-container-low",
		a.newsRow(cx, get, false))
}

func (a *App) newsRow(cx *core.Scope, get func() backend.PageEntry, compact bool) core.Node {
	feed := func() backend.Feed { return *get().Feed }
	limit := 3
	if compact {
		limit = 1
	}
	return dynamicShape(cx, func() int { return newsPictures(len(feed().Images), limit) }, func(cx *core.Scope, count int) core.Node {
		headline := core.Text{ContentFunc: func() string { return get().Title }, MaxLines: 3, Class: "text-on-surface",
			Style: textStyle(textBody, 400)}
		meta := core.Text{ContentFunc: func() string {
			f := feed()
			return fmt.Sprintf("%s  %s评论  %s", f.Author.Name, formatCount(f.Stats.Comments), formatTimeNow(f.PublishedAt))
		}, MaxLines: 1, Class: "text-on-surface-variant", Style: textStyle(textCaption, 400)}
		words := column(core.Style{Gap: 12}, "", headline, meta)
		var body core.Node = words
		picture := func(i int, style core.Style) core.Node {
			return core.View{Style: style.Merge(core.Style{CornerRadius: 8, Overflow: core.Hidden}), Children: []core.Node{
				a.pic(cx, func() string { return inlineImageURL(feed().Images[i], thumbSmall) }, core.Cover, "bg-surface-container-high", fillAbs)}}
		}
		switch count {
		case 0:
		case 1:
			words = column(fill.Merge(core.Style{Gap: 12, MinWidth: core.Pt(0), JustifyContent: core.JustifySpaceBetween}), "", headline, meta)
			body = row(core.Style{Gap: 12}, "", words, picture(0, core.Style{Width: core.Pt(112), Height: core.Pt(84), FlexShrink: core.NoShrink}))
		default:
			images := make([]core.Node, count)
			for i := range images {
				images[i] = core.View{Style: core.Style{Width: core.Pct(100 / float32(count)), Padding: core.Symmetric(0, 2)},
					Children: []core.Node{picture(i, core.Style{Width: core.Pct(100), AspectRatio: 4.0 / 3})}}
			}
			body = column(core.Style{Gap: 12}, "", headline, row(core.Style{}, "", images...), meta)
		}
		return tap("查看帖子", func() { a.openFeed(feed()) }, core.Style{Padding: core.All(12), CornerRadius: 16}, "bg-background", body)
	})
}
