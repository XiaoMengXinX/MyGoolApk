package app

import (
	"context"

	"github.com/nsgo-dev/nsgo/core"

	"app/internal/backend"
)

const routePostHistory = "post-history"
const routePostVersion = "post-version"

func (d *detail) openPostHistory() { d.a.push(routePostHistory, d.id) }

func (a *App) postHistoryPage(cx *core.Scope, id string) core.Node {
	p := newPager(cx, func(ctx context.Context, page int) ([]backend.FeedChange, bool, error) {
		changes, err := a.backend.FeedChanges(ctx, id, page)
		return changes, len(changes) > 0, err
	}, func(change backend.FeedChange) string { return change.ID })
	return a.glassScreen(cx, titled("编辑历史"), nil, func(cx *core.Scope) core.Node {
		return pagerList(cx, p, listSpec{pushed: true, empty: "暂无编辑记录"}, func(_ *core.Scope, get func() backend.FeedChange, _ core.ListRow) core.Node {
			row := tap("查看历史版本", func() {
				if change := get(); change.History {
					a.push(routePostVersion, change.ID)
				} else {
					a.nav.Pop()
				}
			}, core.Style{Padding: core.Symmetric(12, 16), Gap: 4}, "",
				labelFunc(func() string {
					if title := draftSummary("", get().Title); title != "" {
						return title
					}
					return "历史版本"
				}, textBody, 500, "text-on-surface"),
				labelFunc(func() string {
					change := get()
					var detail string
					if !change.History {
						detail = "当前版本  "
					}
					if change.Private {
						detail += "仅自己可见  "
					}
					if !change.Time.IsZero() {
						detail += change.Time.Local().Format("2006-01-02 15:04")
					}
					return detail
				}, textCaption, 400, "text-on-surface-variant"))
			return row
		})
	})
}

func (a *App) postVersionPage(cx *core.Scope, historyID string) core.Node {
	version := core.NewSignal[*backend.Feed](cx, nil)
	failure := core.NewSignal(cx, "")
	load := func() {
		failure.Set("")
		ctx := cx.Context()
		go func() {
			feed, err := a.backend.FeedChangeVersion(ctx, historyID)
			cx.Post(func() {
				if err != nil {
					failure.Set(err.Error())
				} else {
					version.Set(&feed)
				}
			})
		}()
	}
	load()
	return a.glassScreen(cx, titled("历史版本"), nil, func(*core.Scope) core.Node {
		return core.Dynamic(func(cx *core.Scope) core.Node {
			if err := failure.Get(); err != "" {
				return pageStatus(cx, "加载失败", err, "重试", load)
			}
			feed := version.Get()
			if feed == nil {
				return column(fill.Merge(core.Style{AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter}), "", spinner())
			}
			documents := preparePostDocuments(*feed)
			markdown := func() bool { return true }
			nodes := make([]core.Node, 0, 3)
			if cover := feed.Cover; cover != nil {
				nodes = append(nodes, a.picOf(cx, thumbURL(*cover, thumbMedium), core.Cover, "",
					core.Style{Width: core.Pct(100), AspectRatio: articleCoverRatio, CornerRadius: 12}))
			}
			if feed.Title != "" {
				nodes = append(nodes, label(feed.Title, textTitle, 600, "text-on-surface"))
			}
			if len(feed.Blocks) != 0 {
				nodes = append(nodes, a.articleBlocks(cx, *feed, documents.parts, markdown))
			} else {
				nodes = append(nodes, a.postDocument(cx, documents.body, markdown,
					func() ([]backend.RichSpan, string) { return feed.Rich, feed.Content }))
			}
			pictures := a.detailPictures(cx, func() backend.Feed { return *feed })
			if len(pictures.get()) != 0 {
				nodes = append(nodes, a.pictureGrid(cx, pictures, 0, postGridColumns))
			}
			return core.Scroll{Style: fill, Children: []core.Node{glassTopSpacer(cx), column(core.Style{Padding: core.All(16), Gap: 12}, "", nodes...)}}
		})
	})
}
