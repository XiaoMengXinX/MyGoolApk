package app

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"

	"app/internal/backend"
)

// detail is one post page: the post, its comments and its sheets.
type detail struct {
	a              *App
	cx             *core.Scope
	id             string
	fromAPI        string // the seed's list, which the loaded detail would replace with its own
	feed           *core.Signal[backend.Feed]
	has            *core.Signal[bool] // seeded from a card or loaded
	loadedDetail   *core.Signal[bool]
	err            *core.Signal[string]
	loading        *core.Signal[bool]
	refreshReplies bool
	replyTarget    string
	threadTarget   string
	documents      *core.Signal[*postDocuments]
	markdown       *core.Signal[bool]

	sort     *core.Signal[int] // a backend.ReplySort
	replies  *pager[backend.Reply]
	comments core.Ref

	// summary holds the AI summary as far as it has streamed in; summaryError
	// hides the card when an automatic summary is unavailable. summaryAction
	// picks whether the card starts automatically, starts on tap inline, or
	// opens the Markdown sheet for Coolapk's raw first-turn summary.
	summary          *core.Signal[string]
	summaryModel     *core.Signal[string]
	summaryError     *core.Signal[bool]
	summaryErrText   *core.Signal[string]
	summaryAction    *core.Signal[summaryAction]
	summarySheetOpen *core.Signal[bool]
	summaryLoading   bool
	asked            *core.Signal[bool]

	// thread is the comment whose replies the thread sheet lists in nested,
	// and threadY how far that list is scrolled.
	thread  *core.Signal[*backend.Reply]
	nested  *pager[backend.Reply]
	threadY core.Points
	// depth is how many pages the stack holds with this one on top.
	depth int

	likeBusy      bool
	followBusy    bool
	deleting      bool
	managing      bool
	deleted       *core.Signal[bool]
	voteBusy      *core.Signal[bool]
	replyLikeBusy map[string]bool
	// menu is the comment whose menu is open.
	menu      *core.Signal[*backend.Reply]
	composer  *composer
	favorites *favorites
	share     *shareSheet
}

func (a *App) newDetail(cx *core.Scope, id, replyID string, seed backend.Feed) *detail {
	d := &detail{
		a: a, cx: cx, id: id, fromAPI: seed.FromAPI, depth: a.nav.Depth(), replyTarget: replyID,
		feed:             core.NewSignalFunc(cx, seed, nil),
		has:              core.NewSignal(cx, seed.Author.ID != "" && seed.Kind != backend.PostArticle && seed.Vote == nil),
		loadedDetail:     core.NewSignal(cx, false),
		err:              core.NewSignal(cx, ""),
		loading:          core.NewSignal(cx, false),
		sort:             core.NewSignal(cx, 0),
		thread:           core.NewSignalFunc[*backend.Reply](cx, nil, nil),
		replyLikeBusy:    make(map[string]bool),
		voteBusy:         core.NewSignal(cx, false),
		deleted:          core.NewSignal(cx, false),
		menu:             core.NewSignalFunc[*backend.Reply](cx, nil, nil),
		summary:          core.NewSignal(cx, ""),
		summaryModel:     core.NewSignal(cx, ""),
		summaryError:     core.NewSignal(cx, false),
		summaryErrText:   core.NewSignal(cx, ""),
		summaryAction:    core.NewSignal(cx, summaryNone),
		summarySheetOpen: core.NewSignal(cx, false),
		asked:            core.NewSignal(cx, false),
		documents:        core.NewSignal(cx, new(postDocuments)),
		markdown:         core.NewSignal(cx, true),
	}
	d.share = newShareSheet(cx, a, "https://www.coolapk1s.com/feed/"+id, func() backend.MessageDraft {
		feed := sharedFeedFromPost(d.feed.GetUntracked())
		return backend.MessageDraft{SharedFeed: &feed}
	})
	keyOfReply := func(r backend.Reply) string { return r.ID }
	d.replies = newQueryPager(cx, func() detailReplyQuery {
		feed := d.feed.GetUntracked()
		sort := backend.ReplySort(d.sort.GetUntracked())
		query := detailReplyQuery{ReplyQuery: backend.ReplyQuery{FeedID: d.id, Sort: sort, Of: repliesOf(feed)}}
		if sort == backend.RepliesRecent && query.Of != backend.RepliesOfVote {
			query.pinned = feed.Pinned
			if d.replyTarget != "" {
				query.pinned = slices.Concat(feed.TargetReplies, query.pinned)
			}
		}
		return query
	}, d.fetchReplies, keyOfReply)
	d.replies.name = "comments"
	d.nested = newQueryPager(cx, func() backend.Reply {
		if p := d.thread.GetUntracked(); p != nil {
			parent := *p
			if d.threadTarget == "" {
				parent.Children = nil
			}
			return parent
		}
		return backend.Reply{}
	}, d.fetchNested, keyOfReply)
	d.nested.name = "thread replies"
	d.composer = newComposer(a, cx)
	d.favorites = a.newFavorites(cx, d)
	if replyID != "" {
		cx.Effect(d.revealComment)
		cx.Effect(d.revealThreadReply)
	}
	d.load()
	return d
}

// summaryTextLength is the post's visible plain text in UTF-16 units,
// counted as coolapk1s.com does for its summaries (its getSummaryInput):
// an article counts its text blocks, other posts their content, both
// already stripped of markup when the backend parsed them.
func summaryTextLength(f backend.Feed) int {
	n := 0
	if f.Kind == backend.PostArticle && len(f.Blocks) > 0 {
		for _, block := range f.Blocks {
			if block.Kind == backend.BlockText {
				n += len(utf16.Encode([]rune(block.Text)))
			}
		}
		return n
	}
	return len(utf16.Encode([]rune(f.Content)))
}

type summaryAction int

const (
	summaryNone summaryAction = iota
	summaryAutoCoolapk1s
	summaryAutoOfficialConcise
	summaryTapOfficialConcise
	summaryTapOfficialRaw
	summaryAutoCustom
	summaryTapCustom
)

// summaryActionFor decides how a post's AI summary should be presented and
// fetched from the current login state, summary settings, and post metadata.
func (a *App) summaryActionFor(feed backend.Feed) summaryAction {
	if !a.aiSummaryEnabled.GetUntracked() {
		return summaryNone
	}
	length := summaryTextLength(feed)
	if a.local.CustomAIEnabled {
		if a.local.CustomAI.BaseURL != "" && length >= a.local.customAIMinLength() {
			if a.local.CustomAIManual {
				return summaryTapCustom
			}
			return summaryAutoCustom
		}
		return summaryNone
	}
	loggedIn := a.backend.SessionUID() != ""
	useOfficial := loggedIn && a.officialAISummary.GetUntracked()
	hasAssistant := feed.ShowAIAssistant && feed.AIAccessKey != ""
	longEnough := length >= 800

	if !longEnough && !(useOfficial && hasAssistant && a.local.OfficialAIShortPosts) {
		return summaryNone
	}
	if useOfficial && a.officialAIRawMode.GetUntracked() {
		if hasAssistant {
			return summaryTapOfficialRaw
		}
		return summaryNone
	}
	if useOfficial && hasAssistant {
		if longEnough || a.local.OfficialAIShortAuto {
			return summaryAutoOfficialConcise
		}
		return summaryTapOfficialConcise
	}
	return summaryAutoCoolapk1s
}

// askSummary configures the summary card once the post's detail arrives, and
// starts the automatic request when the active mode calls for one.
func (d *detail) askSummary(feed backend.Feed) {
	if d.asked.GetUntracked() || d.summaryAction.GetUntracked() != summaryNone {
		return
	}
	action := d.a.summaryActionFor(feed)
	d.summaryAction.Set(action)
	switch action {
	case summaryAutoCoolapk1s:
		d.startSummary(feed, backend.SummaryCoolapk1s, true)
	case summaryAutoOfficialConcise:
		d.startSummary(feed, backend.SummaryOfficialConcise, true)
	case summaryAutoCustom:
		d.startSummary(feed, backend.SummaryCustom, true)
	}
}

func (d *detail) tapSummaryCard() {
	feed := d.feed.GetUntracked()
	action := d.summaryAction.GetUntracked()
	if !d.asked.GetUntracked() && !d.summaryLoading && d.a.summaryActionFor(feed) != action {
		d.summarySheetOpen.Set(false)
		d.summaryAction.Set(summaryNone)
		d.askSummary(feed)
		return
	}
	switch action {
	case summaryTapCustom, summaryAutoCustom:
		if !d.asked.GetUntracked() && !d.summaryLoading {
			d.startSummary(feed, backend.SummaryCustom, false)
		}
	case summaryTapOfficialConcise:
		if d.asked.GetUntracked() || d.summaryLoading {
			return
		}
		d.startSummary(feed, backend.SummaryOfficialConcise, false)
	case summaryTapOfficialRaw:
		d.summarySheetOpen.Set(true)
		if !d.asked.GetUntracked() && !d.summaryLoading {
			d.startSummary(feed, backend.SummaryOfficialRaw, false)
		}
	}
}

func (d *detail) retryRawSummary() {
	if d.summaryLoading {
		return
	}
	d.summary.Set("")
	d.summaryErrText.Set("")
	d.asked.Set(false)
	d.tapSummaryCard()
}

func (d *detail) startSummary(feed backend.Feed, mode backend.SummaryMode, auto bool) {
	d.asked.Set(true)
	d.summaryLoading = true
	d.summaryError.Set(false)
	d.summaryErrText.Set("")
	req := backend.SummaryRequest{
		FeedID:      d.id,
		Mode:        mode,
		HasTitle:    feed.Title != "",
		AIAccessKey: feed.AIAccessKey,
	}
	if mode == backend.SummaryCustom {
		req.Provider = d.a.local.CustomAI
		req.Content = feed.Content
		if feed.IsArticle || feed.Kind == backend.PostArticle {
			req.Title = feed.Title
			var parts []string
			for _, block := range feed.Blocks {
				if block.Kind == backend.BlockText {
					parts = append(parts, block.Text)
				}
			}
			if len(parts) > 0 {
				req.Content = strings.Join(parts, "\n")
			}
		}
	}
	ctx := d.cx.Context()
	go func() {
		s, err := d.a.backend.FeedSummary(ctx, req, func(piece string) {
			d.cx.Post(func() { d.summary.Set(d.summary.GetUntracked() + piece) })
		})
		d.cx.Post(func() {
			d.summaryLoading = false
			if err == nil {
				d.summary.Set(s.Text)
				d.summaryModel.Set(s.Model)
				d.summaryErrText.Set("")
				d.summaryError.Set(d.summary.GetUntracked() == "")
				return
			}
			if mode == backend.SummaryCustom {
				d.summary.Set("")
				d.asked.Set(false)
				d.summaryErrText.Set(err.Error())
				return
			}
			if d.summary.GetUntracked() != "" {
				return
			}
			if auto {
				d.summaryError.Set(true)
				return
			}
			d.asked.Set(false)
			if mode == backend.SummaryOfficialRaw {
				d.summaryErrText.Set(err.Error())
				return
			}
			d.a.notice("获取 AI 总结失败：" + err.Error())
		})
	}()
}

type detailReplyQuery struct {
	backend.ReplyQuery
	pinned []backend.Reply
}

func (d *detail) fetchReplies(ctx context.Context, query detailReplyQuery, page int) ([]backend.Reply, bool, error) {
	query.Page = page
	result, err := d.a.backend.Replies(ctx, query.ReplyQuery)
	if page == 1 && len(query.pinned) > 0 {
		result.Replies = slices.Concat(query.pinned, result.Replies)
	}
	return result.Replies, result.HasMore, err
}

func (d *detail) revealComment() {
	replies := d.replies.items.Get()
	loaded := d.replies.loaded.Get()
	if !loaded || d.replyTarget == "" {
		return
	}
	for i, reply := range replies {
		nested := slices.ContainsFunc(reply.Children, func(child backend.Reply) bool { return child.ID == d.replyTarget })
		if reply.ID != d.replyTarget && !nested {
			continue
		}
		id := d.replyTarget
		d.replyTarget = ""
		d.replies.list.Measure(func(_, _ core.Bounds, ok bool) {
			if ok {
				d.replies.list.ScrollToIndexAt(i, 0, commentsHeaderHeight, false)
			}
			if nested {
				d.threadTarget = id
				d.openThread(reply)
			}
		})
		return
	}
	d.replyTarget = ""
	d.a.notice("这条评论已删除或无法查看")
}

func (d *detail) revealThreadReply() {
	replies := d.nested.items.Get()
	if d.threadTarget == "" {
		return
	}
	index := slices.IndexFunc(replies, func(reply backend.Reply) bool { return reply.ID == d.threadTarget })
	if index < 0 {
		return
	}
	d.threadTarget = ""
	d.nested.list.Measure(func(_, _ core.Bounds, ok bool) {
		if ok {
			d.nested.list.ScrollToIndex(index, false)
		}
	})
}

func (d *detail) setSort(i int) {
	if d.sort.GetUntracked() != i {
		d.sort.Set(i)
		if d.replies.started {
			d.replies.reset()
		}
	}
}

func (d *detail) load() {
	if d.loading.GetUntracked() || d.voteBusy.GetUntracked() {
		return
	}
	d.loading.Set(true)
	var ctx context.Context
	d.cx.Run(func() { ctx = d.cx.Context() })
	query := backend.FeedDetailQuery{ID: d.id, FromAPI: d.fromAPI, ReplyID: d.replyTarget}
	go func() {
		feed, err := d.a.backend.FeedDetail(ctx, query)
		if err != nil && query.ReplyID != "" && ctx.Err() == nil {
			query.ReplyID = ""
			feed, err = d.a.backend.FeedDetail(ctx, query)
		}
		var docs postDocuments
		if err == nil {
			docs = preparePostDocuments(feed)
		}
		d.cx.Post(func() {
			d.loading.Set(false)
			refreshReplies := d.refreshReplies
			d.refreshReplies = false
			of := repliesOf(d.feed.GetUntracked())
			if err != nil {
				d.err.Set(err.Error())
			} else {
				d.feed.Set(feed)
				if feed.Vote != nil {
					d.a.feedChanged(feed)
				}
				d.documents.Set(&docs)
				d.has.Set(true)
				d.loadedDetail.Set(true)
				d.err.Set("")
				d.a.recordHistory(feed)
				d.askSummary(feed)
			}
			switch {
			case !d.has.GetUntracked():
			case !d.replies.started:
				d.replies.ensure()
			case err == nil && of != repliesOf(feed):
				d.replies.reset()
			case refreshReplies:
				d.replies.restart()
			}
		})
	}()
}

// repliesOf is what f lists under it.
func repliesOf(f backend.Feed) backend.ReplyOf {
	switch {
	case f.Vote != nil:
		return backend.RepliesOfVote
	case f.Kind == backend.PostQuestion:
		return backend.RepliesOfQuestion
	}
	return backend.RepliesOfPost
}

func (d *detail) castVote(ids []string) {
	if d.loading.GetUntracked() || d.voteBusy.GetUntracked() || !d.a.requireLogin() {
		return
	}
	d.voteBusy.Set(true)
	backgroundErr(d.a, func(ctx context.Context) error { return d.a.backend.CastVote(ctx, d.id, ids) },
		func(err error) {
			d.voteBusy.Set(false)
			if err != nil {
				d.a.notice("投票失败：" + err.Error())
				if d.refreshReplies {
					d.load()
				}
				return
			}
			// The vote was accepted even if fetching the counts fails.
			f := d.feed.GetUntracked()
			v := *f.Vote
			v.Voters++
			v.Options = slices.Clone(v.Options)
			for i := range v.Options {
				v.Options[i].Chosen = slices.Contains(ids, v.Options[i].ID)
			}
			f.Vote = &v
			d.feed.Set(f)
			d.a.feedChanged(f)
			d.load()
		})
}

func (d *detail) refresh() {
	d.refreshReplies = true
	d.load()
}

func (a *App) detailPage(cx *core.Scope, id, replyID string) core.Node {
	d := a.newDetail(cx, id, replyID, a.seeds[id])
	delete(a.seeds, id)
	isVote := core.NewMemo(cx, func() bool { return d.feed.Get().Vote != nil })
	content := func(cx *core.Scope) core.Node {
		return core.Dynamic(func(cx *core.Scope) core.Node {
			switch {
			case d.deleted.Get():
				return statusBlock("帖子已删除", "", "", nil)
			case !d.has.Get() && d.err.Get() != "":
				return statusBlock("加载失败", d.err.Get(), "重试", func() { d.err.Set(""); d.load() })
			case !d.has.Get():
				return column(fill.Merge(core.Style{AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter}), "", spinner())
			}
			banner := core.Show{When: func() bool { return d.err.Get() != "" }, Then: func(*core.Scope) core.Node {
				return errorBanner(d.err.Get(), func() { d.err.Set(""); d.load() }, func() { d.err.Set("") })
			}}
			if isVote.Get() {
				return column(fill, "", glassTopSpacer(cx), banner, d.votePage(cx))
			}
			if isGlassUI(cx) {
				return core.View{Style: fill, Children: []core.Node{
					column(fill, "", banner, d.commentList(cx)),
					d.actionBar(cx),
				}}
			}
			return column(fill, "", banner, d.commentList(cx), d.actionBar(cx))
		})
	}
	markdown := core.Show{
		When: func() bool { return d.documents.Get().hasMarkdown },
		Then: func(*core.Scope) core.Node {
			button := compactChip("Markdown", d.markdown.Get, func() { d.markdown.Set(!d.markdown.GetUntracked()) })
			button.Style.CornerRadius = 16
			button.Style.FlexShrink = core.NoShrink
			button.HitSlop = core.Symmetric(8, 0)
			return button
		},
	}
	trailing := core.Dynamic(func(cx *core.Scope) core.Node {
		if d.deleted.Get() {
			return nil
		}
		var action core.Node = markdown
		if isVote.Get() {
			action = iconAction(&symbols.Share, "分享投票", d.share.open)
		}
		var items []core.Node
		feed := d.feed.Get()
		if feed.Video != nil {
			items = append(items, a.videoActions(cx, feed.ID, *feed.Video)...)
		}
		uid := a.account.uid.Get()
		own := uid != "" && feed.Author.ID == uid
		if own {
			if feed.Editable {
				items = append(items, popupAction(&symbols.Article, "编辑帖子", d.editPost))
			}
			if feed.Kind == backend.PostText || feed.Kind == backend.PostArticle {
				items = append(items,
					popupAction(&symbols.Visibility, "修改可见范围", d.choosePostPrivacy),
					popupAction(&symbols.Star, "个人主页置顶", d.chooseProfilePin),
				)
			}
		}
		if feed.Edited {
			items = append(items, popupAction(&symbols.History, "编辑历史", d.openPostHistory))
		}
		if own {
			items = append(items, popupAction(&symbols.Delete, "删除帖子", d.deletePost))
		} else if feed.ID != "" {
			items = append(items, popupAction(&symbols.Flag, "举报帖子", func() { a.reportPostContent("feed", d.id) }))
		}
		if len(items) != 0 {
			more := actionPopup(core.PlaceBottom, core.AlignEnd, "帖子操作", menuIcon(&symbols.More, "text-on-surface"), items...)
			return row(core.Style{Gap: 8, AlignItems: core.AlignCenter}, "", action, more)
		}
		return action
	})
	title := func() string {
		if isVote.Get() {
			return "投票"
		}
		return "帖子"
	}
	sheets := []core.Node{d.threadSheet(cx), d.summarySheet(cx), d.composer.sheet(d), d.favorites.sheet(), d.replyMenu(), d.share.view()}
	return a.glassScreen(cx, title, trailing, func(cx *core.Scope) core.Node {
		return core.View{Style: fill, Children: append([]core.Node{content(cx)}, sheets...)}
	})
}

func (d *detail) deletePost() {
	if d.deleting || d.managing {
		return
	}
	close := d.a.nav.popCurrent()
	d.cx.ShowAlert(core.AlertConfig{
		Title: "删除这篇帖子？", Message: "删除后无法恢复。", Cancelable: true,
		Actions: []core.AlertAction{{Label: "取消", Role: core.AlertCancel}, {Label: "删除", Role: core.AlertDestructive}},
	}, func(choice int) {
		if choice != 1 {
			return
		}
		d.deleting = true
		backgroundErr(d.a, func(ctx context.Context) error { return d.a.backend.DeleteFeed(ctx, d.id) }, func(err error) {
			d.deleting = false
			if err != nil {
				d.a.notice("删除失败：" + err.Error())
				return
			}
			d.a.notice("已删除帖子")
			if !d.cx.Disposed() {
				d.deleted.Set(true)
			}
			close()
		})
	})
}

func (d *detail) postBody(cx *core.Scope) core.Node {
	a := d.a
	get := func() backend.Feed { return d.feed.Get() }
	// Each part is built again only as its own shape changes: the full post
	// that replaces the list's copy rebuilds what it changes, and pictures
	// built again show their placeholder for a frame.
	type coverShape struct {
		url   string
		ratio float32
	}
	cover := dynamicShape(cx, func() coverShape {
		f := get()
		c := f.Cover
		if c == nil {
			return coverShape{}
		}
		if f.Kind == backend.PostArticle {
			return coverShape{c.URL, articleCoverRatio}
		}
		if slices.ContainsFunc(f.Blocks, func(b backend.Block) bool { return b.Kind == backend.BlockImage && b.Image.URL == c.URL }) {
			return coverShape{}
		}
		return coverShape{c.URL, mediaRatio(*c, 16.0/9, 1, 3)}
	}, func(cx *core.Scope, cs coverShape) core.Node {
		if cs.url == "" {
			return core.Group{}
		}
		cover := *core.Untracked(cx, get).Cover
		return tap("查看封面", func() { a.openImages([]backend.Image{cover}, 0) },
			core.Style{Margin: core.Symmetric(0, -16), AspectRatio: cs.ratio}, "bg-surface-container-highest",
			a.picOf(cx, inlineImageURL(cover, thumbMedium), core.Cover, "", fillAbs))
	})
	title := core.Show{
		When: func() bool { return get().Title != "" },
		Then: func(*core.Scope) core.Node {
			st := textStyle(textTitle, 500)
			st.LineHeight = zoomed(31)
			return core.Text{ContentFunc: func() string { return get().Title }, Class: "text-on-surface", Style: st}
		},
	}
	question := core.Show{
		When: func() bool { f := get(); return f.Kind == backend.PostQuestion && (f.Answers > 0 || f.Followers > 0) },
		Then: func(*core.Scope) core.Node {
			return core.Text{ContentFunc: func() string {
				f := get()
				return joinNonEmpty([]string{countLabel(f.Answers, "个回答"), countLabel(f.Followers, "人关注")}, "  ")
			}, Class: "text-on-surface-variant", Style: textStyle(textCaption, 400)}
		},
	}
	type textShape struct {
		rating       bool
		blocks, rich int
		text         bool
		documents    *postDocuments
	}
	text := dynamicShape(cx, func() textShape {
		f := get()
		return textShape{f.Rating != nil, len(f.Blocks), len(f.Rich), f.Content != "" || f.Markup != "", d.documents.Get()}
	}, func(cx *core.Scope, ts textShape) core.Node {
		f := core.Untracked(cx, get)
		switch {
		case ts.rating:
			return d.ratingDetail(cx, f, ts.documents.parts)
		case ts.blocks > 0:
			return a.articleBlocks(cx, f, ts.documents.parts, d.markdown.Get)
		case ts.rich > 0 || ts.text:
			return a.postDocument(cx, ts.documents.body, d.markdown.Get,
				func() ([]backend.RichSpan, string) { f := get(); return f.Rich, f.Content })
		}
		return core.Group{}
	})
	media := dynamicShape(cx, func() feedShape {
		f := get()
		s := shapeOfFeed(f, 0)
		if s.kind == backend.PostArticle {
			s.images = 0 // Article body images are rendered by articleBlocks.
		}
		return feedShape{kind: s.kind, images: s.images, video: s.video, link: s.link, fw: s.fw, bigCover: s.bigCover}
	}, func(cx *core.Scope, s feedShape) core.Node {
		if !s.video && s.images == 0 && !s.link && !s.fw {
			return core.Group{}
		}
		return a.feedMedia(cx, get, s, true)
	})
	target := core.Show{
		When: func() bool { f := get(); return f.Target != nil && f.Rating == nil },
		Then: func(cx *core.Scope) core.Node {
			return row(core.Style{}, "", a.targetChip(cx, func() *backend.Target { return get().Target }))
		},
	}
	summary := core.Show{When: func() bool { return d.summaryAction.Get() != summaryNone && !d.summaryError.Get() }, Then: d.summaryCard}
	return column(core.Style{Padding: core.Edges{Top: 8, Right: 16, Bottom: 20, Left: 16}, Gap: 16}, "bg-background",
		d.authorHeader(cx), cover, title, question,
		dynamicShape(cx, func() bool { return get().BigCover }, func(_ *core.Scope, big bool) core.Node {
			if big {
				return core.Group{media, summary, text}
			}
			return core.Group{summary, text, media}
		}), target)
}

func (d *detail) authorHeader(cx *core.Scope) core.Node {
	type followState struct{ visible, followed bool }
	return row(core.Style{Gap: 12, AlignItems: core.AlignCenter}, "",
		core.View{Style: fill, Children: []core.Node{d.a.feedHeader(cx, d.feed.Get, 40, nil)}},
		dynamicShape(cx, func() followState {
			f := d.feed.Get()
			uid := d.a.account.uid.Get()
			return followState{f.Author.ID != "" && f.Author.ID != uid, f.AuthorFollowed}
		}, func(_ *core.Scope, state followState) core.Node {
			if !state.visible {
				return core.Group{}
			}
			if isGlassUI(cx) {
				if state.followed {
					button := tap("取消关注", d.toggleAuthorFollow, glassRegular(16, true).Merge(core.Style{
						Height: core.Pt(32), Padding: core.Symmetric(0, 14),
						FlexShrink: core.NoShrink, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, Overflow: core.Hidden,
					}), "", label("已关注", textSecondary, 500, "text-on-surface-variant"))
					button.HitSlop = core.Symmetric(8, 0)
					return button
				}
				button := tap("关注", d.toggleAuthorFollow, core.Style{
					Height: core.Pt(32), Padding: core.Symmetric(0, 14),
					CornerRadius: 16, BorderCurve: core.BorderCurveContinuous,
					FlexShrink: core.NoShrink, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, Overflow: core.Hidden,
				}, "", glassProminentBackdrop(16), label("关注", textSecondary, 600, "text-on-primary"))
				button.HitSlop = core.Symmetric(8, 0)
				return button
			}
			action, text, border, foreground := "关注", "关注", "border-primary", "text-primary"
			if state.followed {
				action, text, border, foreground = "取消关注", "已关注", "border-outline-variant", "text-on-surface-variant"
			}
			button := tap(action, d.toggleAuthorFollow, core.Style{Height: core.Pt(32), Padding: core.Symmetric(0, 16),
				CornerRadius: 16, BorderWidth: 1, FlexShrink: core.NoShrink, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter},
				border, label(text, textSecondary, 500, foreground))
			button.HitSlop = core.Symmetric(8, 0)
			return button
		}))
}

func (d *detail) toggleAuthorFollow() {
	if d.followBusy || !d.a.requireLogin() {
		return
	}
	f := d.feed.GetUntracked()
	follow := !f.AuthorFollowed
	d.followBusy = true
	d.a.changeFollow(follow, f.Author.Name, func(ctx context.Context) error { return d.a.backend.SetUserFollow(ctx, f.Author.ID, follow) }, func(err error) {
		d.followBusy = false
		if err != nil {
			d.a.notice("关注失败：" + err.Error())
			return
		}
		f := d.feed.GetUntracked()
		f.AuthorFollowed = follow
		d.feed.Set(f)
		d.a.feedChanged(f)
	}, func() { d.followBusy = false })
}

func (d *detail) summaryCard(cx *core.Scope) core.Node {
	bodyStyle := textStyle(textSecondary, 400)
	bodyStyle.LineHeight = zoomed(22)
	action := d.summaryAction.GetUntracked()
	isCustom := action == summaryTapCustom || action == summaryAutoCustom
	failed := func() bool { return isCustom && d.summaryErrText.Get() != "" }
	bodyText := func() string {
		if failed() {
			return "总结失败：" + d.summaryErrText.Get() + "\n点击重试"
		}
		switch d.summaryAction.Get() {
		case summaryTapOfficialRaw:
			if d.summary.Get() != "" {
				return "点击查看AI总结"
			}
			return "点击获取AI总结"
		case summaryTapOfficialConcise, summaryTapCustom:
			if !d.asked.Get() {
				return "点击获取AI总结"
			}
		}
		if text := d.summary.Get(); text != "" {
			return text
		}
		return "生成中…"
	}
	bodyClass := func() string {
		if failed() {
			return "text-error"
		}
		switch d.summaryAction.Get() {
		case summaryTapOfficialRaw:
			return "text-primary"
		case summaryTapOfficialConcise, summaryTapCustom:
			if !d.asked.Get() {
				return "text-primary"
			}
		}
		if d.summary.Get() == "" {
			return "text-on-surface-variant"
		}
		return "text-on-surface"
	}
	content := []core.Node{
		row(core.Style{Gap: 6, AlignItems: core.AlignCenter}, "",
			icon(&symbols.AutoAwesome, 16, "text-primary"),
			label("AI 总结", textSecondary, 500, "text-primary"),
			spacer,
			core.Text{ContentFunc: d.summaryModel.Get, Class: "text-on-surface-variant", Style: textStyle(textCaption, 400)},
		),
		core.Text{
			ContentFunc: bodyText,
			ClassFunc:   bodyClass,
			Style:       bodyStyle,
		},
		label("摘要由 AI 生成，仅供参考", textCaption, 400, "text-on-surface-variant"),
	}
	style := core.Style{Padding: core.Symmetric(12, 16), Gap: 6, CornerRadius: 16, Overflow: core.Hidden}
	cardClass := "bg-surface-container-high"
	if isGlassUI(cx) {
		style = core.Style{Padding: core.Symmetric(14, 16), Gap: 6, CornerRadius: 22, BorderCurve: core.BorderCurveContinuous, BorderWidth: 1, Overflow: core.Hidden}
		cardClass = "bg-primary/8 border-primary/20"
	}
	card := func(clickable bool) core.Node {
		if clickable {
			v := tap("", d.tapSummaryCard, style, cardClass, content...)
			v.LabelFunc = func() string {
				if failed() {
					return "重试 AI 总结"
				}
				return "获取 AI 总结"
			}
			return v
		}
		return column(style, cardClass, content...)
	}
	if action == summaryAutoCustom {
		return dynamicShape(cx, failed, func(_ *core.Scope, retry bool) core.Node { return card(retry) })
	}
	return card(action == summaryTapOfficialConcise || action == summaryTapOfficialRaw || action == summaryTapCustom)
}

// summarySheet streams Coolapk's first-turn AI assistant summary as Markdown
// in a modal sheet sized like the nested-replies sheet.
func (d *detail) summarySheet(cx *core.Scope) core.Node {
	a := d.a
	type summarySheetShape struct {
		hasText bool
		errText string
	}
	return a.sheet(func() bool { return d.summarySheetOpen.Get() && !d.covered() }, func() {
		if !d.covered() {
			d.summarySheetOpen.Set(false)
		}
	}, "bg-background", 0, sheetDragHandle,
		row(core.Style{Padding: core.Symmetric(0, 16), Gap: 6, AlignItems: core.AlignCenter}, "",
			icon(&symbols.AutoAwesome, 18, "text-primary"),
			label("AI 总结", textBody, 500, "text-on-surface"),
			spacer,
			core.Text{ContentFunc: d.summaryModel.Get, Class: "text-on-surface-variant", Style: textStyle(textCaption, 400)},
		),
		core.View{
			StyleFunc: func() core.Style {
				w := a.cx.Env().Window()
				width := w.Width
				if a.wide() {
					width = min(dialogWidth, w.Width*0.9)
				}
				return core.Style{Width: core.Pt(width), Height: core.Pt(w.Height * 0.7)}
			},
			Children: []core.Node{
				dynamicShape(cx, func() summarySheetShape {
					return summarySheetShape{hasText: d.summary.Get() != "", errText: d.summaryErrText.Get()}
				}, func(cx *core.Scope, s summarySheetShape) core.Node {
					if !s.hasText {
						if s.errText != "" {
							return column(fill.Merge(core.Style{AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter}), "",
								statusBlock("获取失败", s.errText, "重试", d.retryRawSummary))
						}
						return column(fill.Merge(core.Style{Gap: 12, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter}), "",
							spinner(), label("生成中…", textSecondary, 400, "text-on-surface-variant"))
					}
					return core.Scroll{Style: fill, Children: []core.Node{
						column(core.Style{Padding: core.Edges{Top: 4, Right: 16, Bottom: 20, Left: 16}, Gap: 12}, "",
							a.markdownView(cx, d.summary.Get),
							label("摘要由 AI 生成，仅供参考", textCaption, 400, "text-on-surface-variant"),
						),
					}}
				}),
			},
		})
}

// articleBlocks shows an article's body in order: paragraphs, pictures with
// their captions, link cards. A tap on a picture opens the viewer over all of
// the article's pictures.
func (a *App) articleBlocks(cx *core.Scope, f backend.Feed, docs map[int]postDocument, markdown func() bool) core.Node {
	var images []viewerImage
	for _, b := range f.Blocks {
		if b.Kind == backend.BlockImage {
			images = append(images, viewerImage{Image: b.Image})
		}
	}
	return a.renderArticleBlocks(cx, f.Blocks, docs, markdown, images)
}

func (a *App) renderArticleBlocks(cx *core.Scope, blocks []backend.Block, docs map[int]postDocument, markdown func() bool, images []viewerImage) core.Node {
	shown := 0
	var kids []core.Node
	for i, b := range blocks {
		switch b.Kind {
		case backend.BlockText:
			kids = append(kids, a.postDocument(cx, docs[i], markdown,
				func() ([]backend.RichSpan, string) { return b.Rich, b.Text }))
		case backend.BlockImage:
			index := shown
			shown++
			part := []core.Node{a.articleImage(cx, images[index], func() { a.openViewer(images, index) })}
			if b.Caption != "" {
				part = append(part, core.Text{Content: b.Caption, Class: "text-on-surface-variant", Style: func() core.Style {
					s := textStyle(textCaption, 400)
					s.TextAlign = core.TextAlignCenter
					return s
				}()})
			}
			kids = append(kids, column(core.Style{Gap: 6}, "", part...))
		case backend.BlockLink:
			link := b.Link
			kids = append(kids, a.linkCard(cx, func() *backend.Link { return link }, true, nil))
		}
	}
	return column(core.Style{Gap: 16}, "", kids...)
}

func (a *App) articleImage(cx *core.Scope, item viewerImage, open func()) core.Node {
	frame := core.Style{Width: core.Pct(100), AspectRatio: mediaRatio(item.Image, 4.0/3, 0, 1e6)}
	if isLongPhoto(item.Image) {
		frame = singleImageFrame(item.Image)
	}
	button := thumbnailButton("查看图片", open, frame.Merge(core.Style{CornerRadius: 12}), "bg-surface-container-highest",
		a.articleThumbnail(cx, item, core.Cover), a.inlinePhotoBadges(func() backend.Image { return item.Image }))
	return row(core.Style{JustifyContent: core.JustifyCenter}, "", button)
}

func (a *App) articleThumbnail(cx *core.Scope, item viewerImage, fit core.ResizeMode) core.Image {
	style, size := fillAbs, thumbMedium
	if isLongPhoto(item.Image) {
		style.ObjectPosition.Y = core.PositionStart
		size = thumbSmall
	}
	if item.data != nil {
		return core.Image{Source: core.ImageSource{Data: item.data}, ResizeMode: fit, Style: style}
	}
	url := inlineImageURL(item.Image, size)
	return cachedPicture(a.imageFile(cx, func() string { return url }), fit, "", style)
}

const commentsHeaderHeight = 56

func (d *detail) commentList(cx *core.Scope) core.Node {
	y := core.NewAnimatedValue(cx, 0)
	headerOffset := core.NewSignal(cx, core.Points(0))
	var video videoViewport
	listVideoViewport.Provide(cx, &video)
	bottomPad := core.Points(24)
	if isGlassUI(cx) {
		bottomPad = 92
	}
	view := pagerList(cx, d.replies, listSpec{pushed: true,
		empty: "暂无评论", emptyHint: "来说点什么吧。", bottom: bottomPad, skeleton: skeletonCard,
		header: d.postBody(cx), onRefresh: d.refresh, manualStart: true, offset: core.AnimatedXY{Y: y},
	}, func(cx *core.Scope, get func() backend.Reply, _ core.ListRow) core.Node { return d.replyRow(cx, get) })
	list := &view.list
	list.HideIndicator = true
	list.OnScrollEnd = func(e core.ScrollEvent) { video.scrolled(&d.replies.list, e) }
	list.Header = column(core.Style{}, "",
		core.View{
			OnLayout: func(b core.Bounds) {
				if absPoints(b.Size.Height-headerOffset.GetUntracked()) >= 0.5 {
					headerOffset.Set(b.Size.Height)
				}
			},
			Children: []core.Node{
				list.Header,
				core.View{Class: "bg-surface-container-low", Style: core.Style{Height: core.Pt(8)}},
			},
		},
		core.View{Ref: &d.comments, TestID: "comments-start", Style: core.Style{Height: core.Pt(commentsHeaderHeight)}},
	)
	// Keep the bar outside the scroller so the menu can anchor to its visible position.
	position := core.NewMemoFunc(cx, func() core.AnimatedNode {
		h := float64(headerOffset.Get())
		if h <= 0 {
			return nil
		}
		stop := float64(floatingTopInset(cx))
		if stop >= h {
			return core.Constant(h)
		}
		return core.Interpolate(y, core.Interpolation{Input: []float64{0, h - stop}, Output: []float64{h, stop},
			ExtrapolateLeft: core.ExtrapolateExtend, ExtrapolateRight: core.ExtrapolateClamp})
	}, nil)
	var scrollbar core.Node = core.Group{}
	if !isGlassUI(cx) {
		scrollbar = ui.Scrollbar{Scroll: func() *core.Ref { return &d.replies.list }}
	}
	return core.View{Style: fill.Merge(core.Style{Overflow: core.Hidden}), Children: []core.Node{
		view,
		core.View{
			PointerEvents: core.PointerEventsBoxNone,
			Style:         core.Style{Position: core.Absolute, Top: core.Pt(0), Left: core.Pt(0), Right: core.Pt(0)},
			StyleFunc: func() core.Style {
				if p := position.Get(); p != nil {
					return core.Style{Animated: &core.AnimatedStyle{TranslateY: p}}
				}
				return core.Style{Display: core.DisplayNone}
			},
			ScrollTarget: func() *core.Ref { return &d.replies.list },
			Children:     []core.Node{d.commentsHeader(cx)},
		},
		scrollbar,
	}}
}

func (d *detail) commentsHeader(cx *core.Scope) core.Node {
	title := core.Text{ContentFunc: func() string {
		switch repliesOf(d.feed.Get()) {
		case backend.RepliesOfQuestion:
			return "回答"
		}
		return "评论"
	}, Class: "text-on-surface", Style: textStyle(textBody, 600)}
	count := core.Dynamic(func(cx *core.Scope) core.Node {
		return core.Text{ContentFunc: func() string {
			f := d.feed.Get()
			n := f.Stats.Comments
			if f.Kind == backend.PostQuestion {
				n = f.Answers
			}
			if n > 0 {
				return formatCount(n)
			}
			return ""
		}, Class: "text-on-surface-variant", Style: textStyle(textSecondary, 400)}
	})
	sortPicker := func(embedded bool) core.Node {
		return dynamicShape(d.cx, func() backend.ReplyOf { return repliesOf(d.feed.Get()) }, func(cx *core.Scope, of backend.ReplyOf) core.Node {
			// The values are backend.ReplySort's; only a post's replies can be its author's.
			sorts := []option{{"默认", "0"}, {"最新", "1"}, {"热门", "2"}}
			if of == backend.RepliesOfPost {
				sorts = append(sorts, option{"楼主", "3"})
			}
			if embedded {
				return optionMenuEmbedded(cx, "评论排序", core.AlignEnd, sorts, func() string { return strconv.Itoa(d.sort.Get()) }, func(v string) {
					i, _ := strconv.Atoi(v)
					d.setSort(i)
				})
			}
			return optionMenu(cx, "评论排序", core.AlignEnd, sorts, func() string { return strconv.Itoa(d.sort.Get()) }, func(v string) {
				i, _ := strconv.Atoi(v)
				d.setSort(i)
			})
		})
	}
	if isGlassUI(cx) {
		bar := core.View{
			Style: core.Style{
				Direction: core.Row, Height: core.Pt(44), Padding: core.Edges{Left: 16, Right: 8}, Gap: 8,
				CornerRadius: 22, BorderCurve: core.BorderCurveContinuous, AlignItems: core.AlignCenter, Overflow: core.Hidden,
			},
			StyleFunc: func() core.Style { return glassSurfaceStyle(cx, 22, false) },
			Children:  []core.Node{title, count, spacer, sortPicker(true)},
		}
		return core.View{
			PointerEvents: core.PointerEventsBoxNone,
			Style:         core.Style{Height: core.Pt(commentsHeaderHeight), Padding: core.Edges{Left: 12, Right: 12, Top: 4, Bottom: 8}, JustifyContent: core.JustifyCenter},
			Children:      []core.Node{bar},
		}
	}
	title.Style = textStyle(textBody, 500)
	return row(core.Style{Height: core.Pt(commentsHeaderHeight), Padding: core.Symmetric(0, 16), Gap: 8, AlignItems: core.AlignCenter}, "bg-background",
		title, count, spacer, sortPicker(false),
	)
}

// actionBar is the bottom bar of a post: a comment field that opens the
// composer beside the like, comment, favorite and share actions.
func (d *detail) actionBar(cx *core.Scope) core.Node {
	feed := func() backend.Feed { return d.feed.Get() }
	likes := core.NewMemo(cx, func() bool { return feed().Liked })
	marked := core.NewMemo(cx, func() bool { return feed().Favorited })
	if isGlassUI(cx) {
		inputStyle := fill.Merge(core.Style{
			Direction: core.Row, Height: core.Pt(54), CornerRadius: 27, BorderCurve: core.BorderCurveContinuous,
			Padding: core.Symmetric(0, 18), AlignItems: core.AlignCenter, Overflow: core.Hidden,
		})
		replyBtn := tap("写评论", func() { d.openComposer("", "") }, inputStyle, "",
			label("写评论", textSecondary, 400, "text-on-surface-variant"))
		replyBtn.StyleFunc = func() core.Style { return glassSurfaceStyle(cx, 27, true) }
		actionsStyle := core.Style{
			Direction: core.Row, Height: core.Pt(54),
			CornerRadius: 27, BorderCurve: core.BorderCurveContinuous,
			Padding: core.Symmetric(0, 8), Gap: 2,
			AlignItems: core.AlignCenter, FlexShrink: core.NoShrink, Overflow: core.Hidden,
		}
		return core.View{
			PointerEvents: core.PointerEventsBoxNone,
			Style: core.Style{
				Position: core.Absolute, Left: core.Pt(0), Right: core.Pt(0), Bottom: core.Pt(0),
				Padding:    core.Edges{Top: 12, Left: 12, Right: 12, Bottom: 8},
				PaddingEnv: core.EnvEdges{Bottom: core.EnvSafeArea},
			},
			StyleFunc: func() core.Style { return glassBottomScrim(cx) },
			Children: []core.Node{
				through(row(core.Style{Gap: 10, AlignItems: core.AlignCenter}, "",
					replyBtn,
					core.View{
						Style:     actionsStyle,
						StyleFunc: func() core.Style { return glassSurfaceStyle(cx, 27, false) },
						Children: []core.Node{
							core.Dynamic(func(cx *core.Scope) core.Node {
								if likes.Get() {
									return barAction(&symbols.Favorite, "text-primary", func() int { return feed().Stats.Likes }, "取消点赞", d.toggleLike)
								}
								return barAction(&symbols.FavoriteOutline, "text-on-surface", func() int { return feed().Stats.Likes }, "点赞", d.toggleLike)
							}),
							barAction(&symbols.Comment, "text-on-surface", func() int {
								f := feed()
								if f.Kind == backend.PostQuestion {
									return f.Answers
								}
								return f.Stats.Comments
							}, "跳到评论区", func() { d.comments.Reveal(core.RevealOptions{Animated: true}) }),
							core.Dynamic(func(cx *core.Scope) core.Node {
								if marked.Get() {
									return barAction(&symbols.Bookmark, "text-primary", func() int { return feed().Stats.Favorites }, "收藏", d.favorites.open)
								}
								return barAction(&symbols.BookmarkOutline, "text-on-surface", func() int { return feed().Stats.Favorites }, "收藏", d.favorites.open)
							}),
							barAction(&symbols.Share, "text-on-surface", func() int { return feed().Stats.Forwards }, "转发", d.share.open),
						}},
				)),
			},
		}
	}
	// The bar's 64dp stand above the system's bar, whose room is the padding
	// of the view around it.
	return column(core.Style{FlexShrink: core.NoShrink, PaddingEnv: core.EnvEdges{Bottom: core.EnvSafeArea}}, "bg-surface-container", row(
		core.Style{Height: core.Pt(64), Padding: core.Edges{Right: 4, Left: 16}, Gap: 4, AlignItems: core.AlignCenter}, "",
		tap("写评论", func() { d.openComposer("", "") }, fill.Merge(core.Style{Direction: core.Row, Height: core.Pt(48), CornerRadius: 24,
			Padding: core.Symmetric(0, 16), AlignItems: core.AlignCenter, Overflow: core.Hidden}), "bg-surface-container-highest",
			label("写评论", textSecondary, 400, "text-on-surface-variant")),
		core.Dynamic(func(cx *core.Scope) core.Node {
			if likes.Get() {
				return barAction(&symbols.Favorite, "text-primary", func() int { return feed().Stats.Likes }, "取消点赞", d.toggleLike)
			}
			return barAction(&symbols.FavoriteOutline, "text-on-surface-variant", func() int { return feed().Stats.Likes }, "点赞", d.toggleLike)
		}),
		barAction(&symbols.Comment, "text-on-surface-variant", func() int {
			f := feed()
			if f.Kind == backend.PostQuestion {
				return f.Answers
			}
			return f.Stats.Comments
		}, "跳到评论区", func() { d.comments.Reveal(core.RevealOptions{Animated: true}) }),
		core.Dynamic(func(cx *core.Scope) core.Node {
			if marked.Get() {
				return barAction(&symbols.Bookmark, "text-primary", func() int { return feed().Stats.Favorites }, "收藏", d.favorites.open)
			}
			return barAction(&symbols.BookmarkOutline, "text-on-surface-variant", func() int { return feed().Stats.Favorites }, "收藏", d.favorites.open)
		}),
		barAction(&symbols.Share, "text-on-surface-variant", func() int { return feed().Stats.Forwards }, "转发", d.share.open),
	))
}

func barAction(glyph *symbol, class string, count func() int, name string, fn func()) core.Node {
	minW := core.Points(44)
	if glassUI {
		minW = 40
	}
	return tap(name, fn, core.Style{Height: core.Pt(52), MinWidth: core.Pt(minW), Padding: core.Symmetric(0, 4), Gap: 2,
		AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, CornerRadius: 12, FlexShrink: core.NoShrink}, class,
		icon(glyph, 22, class), labelFunc(func() string { return formatCount(count()) }, textCaption, 400, class))
}

func (d *detail) toggleLike() {
	if d.likeBusy || !d.a.requireLogin() {
		return
	}
	d.likeBusy = true
	liked := !d.feed.GetUntracked().Liked
	background(d.a, func(ctx context.Context) (int, error) { return d.a.backend.SetFeedLike(ctx, d.id, liked) },
		func(likes int, err error) {
			d.likeBusy = false
			if err != nil {
				d.a.notice("点赞失败：" + err.Error())
				return
			}
			f := d.feed.GetUntracked()
			f.Liked, f.Stats.Likes = liked, likes
			d.feed.Set(f)
			d.a.feedChanged(f)
		})
}

// covered reports whether another page is over the post's page. The sheets
// are over the whole app, so they hide meanwhile.
func (d *detail) covered() bool { return d.a.nav.Depth() > d.depth }
