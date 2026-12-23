package app

import "github.com/nsgo-dev/nsgo/core"

// detailColumnWidth is the narrowest column of a post's split page.
const detailColumnWidth core.Points = 360

// detailSplitWidth is the narrowest page the wide layout splits into the
// post and its comments side by side, as an unfolded foldable's is.
const detailSplitWidth = 2*detailColumnWidth + detailDivider

const detailDivider core.Points = 0.5

func detailPageWidth(cx *core.Scope) core.Points {
	return min(contentRoom(cx), wideDetailMaxWidth)
}

// The combined list has the whole post above its first comment. Anchor
// to a reply so the post's reflow does not shift the conversation.
func (d *detail) rememberComments() {
	if pos, ok := d.replies.list.ListPosition(); ok {
		d.commentPosition = pos
		d.readingComments = true
	}
}

func (d *detail) restoreComments(cx *core.Scope) {
	pos := d.commentPosition
	cx.Post(func() {
		d.replies.list.ScrollToIndexAt(pos.Index, 0, -pos.Offset, false)
	})
}

// splitView is the post's page in two columns: the post scrolls on the left,
// its comments or answers on the right, each on its own.
func (d *detail) splitView(cx *core.Scope) core.Node {
	d.jumpToComments = func() { d.replies.list.ScrollTo(core.Point{}, true) }
	// Either pane can scroll under the shared title bar.
	postUnder := core.NewSignal(cx, d.postY > 0)
	d.scrollY = d.postY
	d.authorUnder.Set(d.authorEnd > 0 && d.scrollY >= d.authorEnd)
	if under := scrolledUnder.Use(cx); under != nil {
		commentsUnder := core.NewSignal(cx, false)
		scrolledUnder.Provide(cx, commentsUnder)
		cx.Effect(func() { under.Set(postUnder.Get() || commentsUnder.Get()) })
	}
	var video videoViewport
	var postScroll core.Ref
	post := core.Func(func(cx *core.Scope) core.Node {
		listVideoViewport.Provide(cx, &video)
		return core.Scroll{Ref: &postScroll, TestID: "post-column", Style: fill, ContentOffset: core.Point{Y: d.postY},
			OnScroll: func(e core.ScrollEvent) {
				if !e.Stale {
					postUnder.Set(e.Offset.Y > 0)
					// Restoring ContentOffset also reports the saved position.
					if y := max(0, e.Offset.Y); y != d.postY {
						d.postY = y
						d.readingComments = false
					}
				}
				d.postScrolled(e)
			},
			OnScrollEnd: func(e core.ScrollEvent) { video.scrolled(&postScroll, e) },
			Children: []core.Node{column(core.Style{}, "",
				glassTopSpacer(cx),
				d.postBody(cx),
				bottomSpace(24, true),
			)}}
	})
	spec := d.commentsSpec(cx)
	spec.refreshTop = d.commentsTop
	spec.onScroll = func(e core.ScrollEvent) {
		if !e.Stale {
			d.rememberComments()
		}
	}
	comments := pagerList(cx, d.replies, spec, d.replyItem)
	if d.readingComments {
		d.restoreComments(cx)
	}
	comments.list.OnScrollDragStart = func(core.ScrollEvent) { d.holdComments.Set(false) }
	comments.list.Header = column(core.Style{}, "",
		core.View{StyleFunc: func() core.Style { return core.Style{Height: core.Pt(d.commentsTop())} }},
		comments.list.Header)
	header := core.View{
		Style: core.Style{Position: core.Absolute, Left: core.Pt(0), Right: core.Pt(0)},
		StyleFunc: func() core.Style {
			var st core.Style
			if frostedUI {
				st = frostedSurface(cx, "background")
			}
			st.Top = core.Pt(d.commentsInset())
			return st
		},
		ScrollTarget: func() *core.Ref { return &d.replies.list },
		Children:     []core.Node{d.commentsHeader(cx)},
	}
	discussion := core.View{Style: fill, Children: []core.Node{comments, header}}
	available := func() core.Points { return detailPageWidth(cx) - detailDivider }
	clamp := func(w core.Points) core.Points {
		return min(max(w, detailColumnWidth), available()-detailColumnWidth)
	}
	width := core.NewMemo(cx, func() core.Points {
		if w := d.a.postWidth.Get(); w > 0 {
			return clamp(w)
		}
		return clamp(available() * 6 / 11)
	})
	split := paneSplit{width: width, preferred: d.a.postWidth, clamp: clamp, save: func(w core.Points) {
		d.a.local.PostWidth = w
		d.a.saveLocalState()
	}}
	return row(fill, "",
		core.View{StyleFunc: func() core.Style { return core.Style{Width: core.Pt(width.Get()), FlexShrink: core.NoShrink} },
			Children: []core.Node{post}},
		core.View{Class: "bg-outline-variant", Style: core.Style{Width: core.Pt(detailDivider)}},
		core.View{Style: fill, Children: []core.Node{d.withActionBar(cx, discussion)}},
		split.handle(cx, "post-splitter", "调整正文栏宽度"),
	)
}
