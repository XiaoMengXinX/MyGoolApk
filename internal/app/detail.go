package app

import (
	"context"
	"errors"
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

	sort            *core.Signal[int] // a backend.ReplySort
	replies         *pager[backend.Reply]
	commentsInset   func() core.Points
	commentsPinned  *core.Signal[bool]
	postY           core.Points
	commentPosition core.ListPosition
	readingComments bool
	jumpToComments  func()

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

	// holdComments keeps a post opened at its comments scrolled to them.
	holdComments *core.Signal[bool]

	likeBusy       bool
	followBusy     bool
	deleting       bool
	managing       bool
	visibilityOpen *core.Signal[bool]
	deleted        *core.Signal[bool]
	voteBusy       *core.Signal[bool]
	replyLikeBusy  map[string]bool
	// menu is the comment whose menu is open.
	menu *core.Signal[*backend.Reply]
	// linkPicker holds the links being chosen from to copy.
	linkPicker *core.Signal[*linkChoice]
	composer   *composer
	share      *shareSheet
	// authorUnder is whether the author over the post's text has scrolled
	// under the top bar, which ends authorEnd points down the list.
	authorUnder *core.Signal[bool]
	scrollY     core.Points // of the list the post is in
	authorEnd   core.Points
	barAnim     *core.AnimatedValue
	followAnim  *core.AnimatedValue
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
		visibilityOpen:   core.NewSignal(cx, false),
		menu:             core.NewSignalFunc[*backend.Reply](cx, nil, nil),
		linkPicker:       core.NewSignal[*linkChoice](cx, nil),
		summary:          core.NewSignal(cx, ""),
		summaryModel:     core.NewSignal(cx, ""),
		summaryError:     core.NewSignal(cx, false),
		summaryErrText:   core.NewSignal(cx, ""),
		summaryAction:    core.NewSignal(cx, summaryNone),
		summarySheetOpen: core.NewSignal(cx, false),
		asked:            core.NewSignal(cx, false),
		documents:        core.NewSignal(cx, new(postDocuments)),
		markdown:         core.NewSignal(cx, true),
		authorUnder:      core.NewSignal(cx, false),
		barAnim:          core.NewAnimatedValue(cx, 0),
		followAnim:       core.NewAnimatedValue(cx, 0),
		holdComments:     core.NewSignal(cx, false),
	}
	barReady := false
	cx.Effect(func() {
		target := 0.0
		if d.authorUnder.Get() {
			target = 1.0
		}
		if !barReady || cx.Env().ReduceMotion() {
			barReady = true
			d.barAnim.Set(target)
			d.followAnim.Set(target)
			return
		}
		// Start each spring on its own run so mid-flight reversals stay
		// independent: text settles without bounce while the button blooms.
		cx.StartAnimation(core.Spring(d.barAnim, target, core.SpringConfig{Stiffness: 380, Damping: 37, Mass: 1}), nil)
		cx.StartAnimation(core.Spring(d.followAnim, target, core.SpringConfig{Stiffness: 400, Damping: 31, Mass: 1}), nil)
	})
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
	a.replyLists = append(a.replyLists, d.replies)
	cx.Cleanup(func() {
		a.replyLists = slices.DeleteFunc(a.replyLists, func(p *pager[backend.Reply]) bool { return p == d.replies })
	})
	d.nested = newQueryPager(cx, func() threadReplyQuery {
		return threadReplyQuery{parent: d.thread.GetUntracked(), targetID: d.threadTarget}
	}, d.fetchNested, keyOfReply)
	d.nested.name = "thread replies"
	filter := func(rows []backend.Reply) []backend.Reply { return filterReplies(rows, a.blockFilter(false)) }
	d.replies.filter, d.nested.filter = filter, filter
	a.watchBlocks(cx, d.replies.refilter)
	a.watchBlocks(cx, d.nested.refilter)
	d.composer = newComposer(a, cx)
	if replyID != "" {
		cx.Effect(d.revealComment)
	}
	cx.Effect(d.revealThreadReply)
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
	// Context reads the running owner's, which a press that rebuilds the
	// summary's block closes.
	var ctx context.Context
	d.cx.Run(func() { ctx = d.cx.Context() })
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

func (d *detail) fetchReplies(ctx context.Context, query detailReplyQuery, page int, cursor backend.ListCursor) (pageBatch[backend.Reply], error) {
	query.Page, query.Cursor = page, cursor
	result, err := d.a.backend.Replies(ctx, query.ReplyQuery)
	if page == 1 && len(query.pinned) > 0 {
		result.Replies = slices.Concat(query.pinned, result.Replies)
	}
	return pageBatch[backend.Reply]{items: result.Replies, hasMore: result.HasMore, cursor: result.Cursor}, err
}

// filterReplies leaves out the replies, and the replies under them, that
// the rules hide.
func filterReplies(replies []backend.Reply, f *backend.BlockFilter) []backend.Reply {
	if f == nil {
		return replies
	}
	out := slices.DeleteFunc(slices.Clone(replies), f.HidesReply)
	for i := range out {
		out[i].Children = slices.DeleteFunc(slices.Clone(out[i].Children), f.HidesReply)
	}
	return out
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
				d.replies.list.ScrollToIndexAt(i, 0, d.commentsTop(), false)
			}
			if nested {
				d.openThreadAt(reply, id)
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
				if errors.Is(err, backend.ErrFeedUnavailable) {
					d.a.markFavoriteAvailability(map[string]bool{d.id: true})
				}
			} else {
				d.a.markFavoriteAvailability(map[string]bool{d.id: false})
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

func (a *App) detailPage(cx *core.Scope, id, replyID string, comments bool) core.Node {
	d := a.newDetail(cx, id, replyID, a.seeds[id])
	delete(a.seeds, id)
	d.holdComments.Set(comments)
	isVote := core.NewMemo(cx, func() bool { return d.feed.Get().Vote != nil })
	split := core.NewMemo(cx, func() bool {
		return multiColumn.Use(cx)() && detailPageWidth(cx) >= detailSplitWidth
	})
	d.commentsPinned = core.NewSignal(cx, false)
	if cx.Env().OS() == core.OSAndroid {
		visible := pageVisible.Use(cx)
		cx.Effect(func() {
			if !a.diagnostics.perfActive.Get() || !visible() {
				return
			}
			var phase string
			switch {
			case d.deleted.Get() || !d.has.Get():
				phase = routeFeed
			case d.thread.Get() != nil:
				phase = "thread"
			case isVote.Get():
				phase = "vote"
			case split.Get():
				phase = "feed_split"
			case d.commentsPinned.Get():
				phase = "comments"
			default:
				phase = routeFeed
			}
			a.diagnostics.feedPhase.Set(feedFramePhase{id, phase})
		})
	}
	content := func(cx *core.Scope) core.Node {
		d.commentsInset = func() core.Points { return floatingTopInset(cx) }
		return core.Dynamic(func(cx *core.Scope) core.Node {
			switch {
			case d.deleted.Get():
				return pageStatus(cx, "帖子已删除", "", "", nil)
			case !d.has.Get() && d.err.Get() != "":
				return pageStatus(cx, "加载失败", d.err.Get(), "重试", func() { d.err.Set(""); d.load() })
			case !d.has.Get():
				return column(fill.Merge(core.Style{AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter}), "", spinner())
			}
			if isVote.Get() {
				return d.votePage(cx)
			}
			if split.Get() {
				return d.splitView(cx)
			}
			return d.withActionBar(cx, d.commentList(cx))
		})
	}
	banner := core.Show{When: func() bool { return d.has.Get() && !d.deleted.Get() && d.err.Get() != "" }, Then: func(*core.Scope) core.Node {
		return errorBanner(d.err.Get(), func() { d.err.Set(""); d.load() }, func() { d.err.Set("") })
	}}
	// The bar can name the post's author, as the official client does.
	byAuthor := core.NewMemo(cx, func() detailAuthor {
		if isVote.Get() || d.feed.Get().Author.ID == "" {
			return authorOverPost
		}
		return a.detailAuthor.Get()
	})
	hasMarkdown := core.NewMemo(cx, func() bool { return !isVote.Get() && d.documents.Get().hasMarkdown })
	inMenu := func() bool {
		mode := byAuthor.Get()
		return mode == authorInBar || mode == authorScrollsToBar && d.authorUnder.Get()
	}
	more := menuIcon(&symbols.More, "text-on-surface")
	const actionGap = 8
	action := core.Dynamic(func(cx *core.Scope) core.Node {
		if d.deleted.Get() {
			return nil
		}
		if isVote.Get() {
			return iconAction(&symbols.Share, "分享投票", d.share.open)
		}
		mode := byAuthor.Get()
		if mode == authorInBar {
			return d.followAuthorButton(cx)
		}
		if hasMarkdown.Get() {
			button := compactChip("Markdown", d.markdown.Get, d.toggleMarkdown)
			button.Style.CornerRadius = 16
			button.Style.FlexShrink = core.NoShrink
			button.HitSlop = core.Symmetric(8, 0)
			if mode == authorScrollsToBar {
				return d.mergeMarkdown(cx, button, actionGap+more.face.Style.Width.Resolve(0)/2)
			}
			return button
		}
		if mode == authorScrollsToBar {
			return d.followRising(cx)
		}
		return core.Group{}
	})
	trailing := core.Dynamic(func(cx *core.Scope) core.Node {
		if d.deleted.Get() {
			return nil
		}
		var items []core.Node
		if hasMarkdown.Get() {
			items = append(items, core.Dynamic(func(*core.Scope) core.Node {
				if inMenu() {
					return markdownMenuItem("Markdown", d.markdown.Get, d.toggleMarkdown)
				}
				return core.Group{}
			}))
		}
		feed := d.feed.Get()
		if docs := d.documents.Get(); len(docs.links) > 0 {
			items = append(items, popupAction(&symbols.Copy, "复制正文链接", func() {
				a.copyLinks(d.linkPicker, linkChoice{title: "复制正文链接", links: docs.links})
			}))
		}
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
				audience := &symbols.Visibility
				if feed.Private {
					audience = &symbols.VisibilityOff
				}
				items = append(items,
					popupAction(&postTopIcon, "置顶", d.chooseProfilePin),
					popupAction(audience, "谁可以看", d.choosePostPrivacy),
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
		if feed.ID != "" {
			items = append(items, a.postActions(d.feed.GetUntracked, d.openFavorite)...)
		}
		if len(items) == 0 {
			return nil
		}
		return actionPopup(core.PlaceBottom, core.AlignEnd, "帖子操作", more, items...)
	})
	// The bar names the kind of post, as 动态, 图文 or 酷图.
	title := func() string {
		if isVote.Get() {
			return "投票"
		}
		return d.feed.Get().ShareLabel()
	}
	heading := core.Dynamic(func(cx *core.Scope) core.Node {
		switch byAuthor.Get() {
		case authorInBar:
			return d.authorHeading(cx)
		case authorScrollsToBar:
			return d.authorRising(cx, title)
		}
		return a.titleText(title)
	})
	sheets := []core.Node{d.threadSheet(cx), d.summarySheet(cx), d.composer.sheet(d), d.replyMenu(), d.share.view(), d.postPrivacySheet(), a.linkSheet(d.linkPicker)}
	return a.glassScreenHeading(cx, heading, row(core.Style{Gap: actionGap, AlignItems: core.AlignCenter, FlexShrink: core.NoShrink}, "", action, trailing), func(cx *core.Scope) core.Node {
		return core.View{Style: fill, Children: append([]core.Node{content(cx)}, sheets...)}
	}, banner)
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
	answerBar, questionFollow := d.questionLinks(cx, get)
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
		var body core.Node
		if !ts.rating || len(f.Rating.Sections) == 0 {
			switch {
			case ts.blocks > 0:
				body = a.articleBlocks(cx, f, ts.documents.parts, d.markdown.Get)
			case ts.rich > 0 || ts.text:
				body = a.postDocument(cx, ts.documents.body, d.markdown.Get,
					func() ([]backend.RichSpan, string) { f := get(); return f.Rich, f.Content })
			}
		}
		if ts.rating {
			body = d.ratingDetail(cx, f, ts.documents.parts, body)
		}
		if body == nil {
			return core.Group{}
		}
		// iOS highlights a selection in the system blue unless the text names its color.
		return core.View{TestID: "post-body", Selectable: true, Children: []core.Node{body},
			StyleFunc: func() core.Style { return core.Style{SelectionColor: cx.Palette().Accent.Faded(0.24)} }}
	})
	media := dynamicShape(cx, func() mediaShape { return detailMedia(get()) }, func(cx *core.Scope, s mediaShape) core.Node {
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
	author := core.Show{When: func() bool { return a.detailAuthor.Get() != authorInBar }, Then: d.authorHeader}
	return column(core.Style{Padding: core.Edges{Top: 8, Right: 16, Bottom: 20, Left: 16}, Gap: 16}, "bg-background",
		author, cover, title, answerBar,
		dynamicShape(cx, func() bool { return get().BigCover }, func(_ *core.Scope, big bool) core.Node {
			if big {
				return core.Group{media, summary, text}
			}
			return core.Group{summary, text, media}
		}), questionFollow, target)
}

// detailAuthor is where a post's page names its author.
type detailAuthor int

const (
	// authorScrollsToBar, the default, names the author over the text, and
	// in the top bar once that row scrolls under it.
	authorScrollsToBar detailAuthor = iota
	authorOverPost
	authorInBar
)

// barSlot wraps a top-bar layer driven by animated progress: hidden, it takes
// no touches and is hidden from accessibility.
func (d *detail) barSlot(style core.Style, in bool, anim *core.AnimatedStyle, n core.Node) core.Node {
	style.Animated = anim
	return core.View{
		Style: style,
		StyleFunc: func() core.Style {
			if d.authorUnder.Get() != in {
				return core.Style{PointerEvents: core.PointerEventsNone}
			}
			return core.Style{}
		},
		AccessibilityElementsHidden: func() bool { return d.authorUnder.Get() != in },
		Children:                    []core.Node{n},
	}
}

// authorRising is the top bar's title, which gives way to the post's author
// once the author over the text scrolls under the bar.
func (d *detail) authorRising(cx *core.Scope, title func() string) core.Node {
	// Both layers are full-height centered rows so titleText and authorHeading
	// flex horizontally and center vertically just as in pageHeadingBar.
	slot := core.Style{
		Position: core.Absolute, Left: core.Pt(0), Right: core.Pt(0), Top: core.Pt(0), Bottom: core.Pt(0),
		Direction: core.Row, AlignItems: core.AlignCenter,
	}
	titleAnim := &core.AnimatedStyle{
		Opacity:    core.Interpolate(d.barAnim, core.Interpolation{Input: []float64{0, 0.38}, Output: []float64{1, 0}, Extrapolate: core.ExtrapolateClamp}),
		TranslateY: core.Interpolate(d.barAnim, core.Interpolation{Input: []float64{0, 0.58}, Output: []float64{0, -18}, Extrapolate: core.ExtrapolateClamp}),
	}
	authorAnim := &core.AnimatedStyle{
		Opacity:    core.Interpolate(d.barAnim, core.Interpolation{Input: []float64{0.28, 0.82}, Output: []float64{0, 1}, Extrapolate: core.ExtrapolateClamp}),
		TranslateY: core.Interpolate(d.barAnim, core.Interpolation{Input: []float64{0.12, 1}, Output: []float64{18, 0}, Extrapolate: core.ExtrapolateClamp}),
	}
	return core.View{
		PointerEvents: core.PointerEventsBoxNone,
		Style: core.Style{
			FlexGrow: 1, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0),
			AlignSelf: core.AlignStretch, Overflow: core.Hidden,
		},
		Children: []core.Node{
			d.barSlot(slot, false, titleAnim, d.a.titleText(title)),
			d.barSlot(slot, true, authorAnim, d.authorHeading(cx)),
		},
	}
}

func (d *detail) toggleMarkdown() {
	d.markdown.Set(!d.markdown.GetUntracked())
}

// Scale around the chip's trailing edge so it lands at the menu center
// regardless of font size. Both controls share the same space in the bar.
func (d *detail) mergeMarkdown(cx *core.Scope, button core.View, distance core.Points) core.Node {
	progress := core.Interpolate(d.barAnim, core.Interpolation{
		Input: []float64{0, 0.68}, Output: []float64{0, 1}, Extrapolate: core.ExtrapolateClamp,
	})
	anim := &core.AnimatedStyle{
		TranslateX: core.Mul(progress, core.Constant(float64(distance))),
		Scale:      core.Sub(core.Constant(1), core.Mul(progress, core.Constant(0.999))),
	}
	return core.View{Style: core.Style{AlignItems: core.AlignEnd}, Children: []core.Node{
		d.barSlot(core.Style{TransformOrigin: core.ObjectPosition{X: core.PositionEnd}}, false, anim, button),
		core.View{Style: core.Style{Position: core.Absolute, Right: core.Pt(0)}, PointerEvents: core.PointerEventsBoxNone,
			Children: []core.Node{d.followRising(cx)}},
	}}
}

// followRising is the follow button blooming into the top bar with the author.
// On iOS Liquid Glass, the button scales from near-zero at full opacity since
// UIKit needs glass and its ancestors opaque to sample the backdrop.
func (d *detail) followRising(cx *core.Scope) core.Node {
	var anim *core.AnimatedStyle
	if isIOSGlass(cx) {
		anim = &core.AnimatedStyle{
			Scale: core.Interpolate(d.followAnim, core.Interpolation{
				Input: []float64{0.10, 1}, Output: []float64{0.001, 1},
				ExtrapolateLeft: core.ExtrapolateClamp, ExtrapolateRight: core.ExtrapolateExtend,
			}),
		}
	} else {
		anim = &core.AnimatedStyle{
			Opacity: core.Interpolate(d.followAnim, core.Interpolation{
				Input: []float64{0.10, 0.62}, Output: []float64{0, 1},
				Extrapolate: core.ExtrapolateClamp,
			}),
			Scale: core.Interpolate(d.followAnim, core.Interpolation{
				Input: []float64{0.10, 1}, Output: []float64{0.68, 1},
				ExtrapolateLeft: core.ExtrapolateClamp, ExtrapolateRight: core.ExtrapolateExtend,
			}),
		}
	}
	return d.barSlot(core.Style{}, true, anim, d.followAuthorButton(cx))
}

// postMeta is the line under the author on a post's page, which shows when
// it was posted whatever list it was opened from.
func (d *detail) postMeta() string {
	f := d.feed.Get()
	f.Source = ""
	return feedMeta(f)
}

// authorHeader is the post's author over its text: the avatar and name with
// the post's kind beside it, over when and where it was posted, and the
// follow button at the end.
func (d *detail) authorHeader(cx *core.Scope) core.Node {
	a := d.a
	author := func() backend.Author { return d.feed.Get().Author }
	// A long name gives way to the badges beside it.
	name := authorName(cx, author, textBody)
	name.Style.FlexShrink, name.Style.MinWidth = core.Shrink(1), core.Pt(0)
	return core.View{Style: core.Style{Direction: core.Row, Gap: 12, AlignItems: core.AlignCenter}, OnLayout: func(b core.Bounds) {
		d.authorEnd = b.Origin.Y + b.Size.Height
	}, Children: []core.Node{
		link("作者主页", func() { a.openUser(author()) },
			core.Style{Direction: core.Row, Gap: 12, AlignItems: core.AlignCenter, FlexGrow: 1, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0)},
			a.avatar(cx, author, 40),
			column(core.Style{Gap: 2, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0)}, "",
				row(core.Style{Gap: 8, AlignItems: core.AlignCenter}, "",
					name, feedBadges(cx, d.feed.Get)),
				core.Text{ContentFunc: d.postMeta, MaxLines: 1, Class: "text-on-surface-variant", Style: textStyle(textCaption, 400)})),
		d.followAuthorButton(cx),
	}}
}

// authorHeading is the post's author in the top bar: the avatar and name,
// over when and where it was posted.
func (d *detail) authorHeading(cx *core.Scope) core.Node {
	a := d.a
	author := func() backend.Author { return d.feed.Get().Author }
	return link("作者主页", func() { a.openUser(author()) },
		core.Style{Direction: core.Row, Gap: 10, AlignItems: core.AlignCenter, FlexGrow: 1, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0)},
		a.avatar(cx, author, 36),
		column(core.Style{FlexShrink: core.Shrink(1), MinWidth: core.Pt(0)}, "",
			authorName(cx, author, textBody),
			core.Text{ContentFunc: d.postMeta, MaxLines: 1, Class: "text-on-surface-variant", Style: textStyle(textCaption, 400)}))
}

// followAuthorButton follows the post's author, who is not the account.
func (d *detail) followAuthorButton(cx *core.Scope) core.Node {
	followed := func() bool {
		f := d.feed.Get()
		if d.a.usesLocalFollows() {
			return d.a.localFollowed(followUser, f.Author.ID)
		}
		return f.AuthorFollowed
	}
	return dynamicShape(cx, func() bool {
		f := d.feed.Get()
		uid := d.a.account.uid.Get()
		return f.Author.ID != "" && f.Author.ID != uid
	}, func(cx *core.Scope, visible bool) core.Node {
		if !visible {
			return core.Group{}
		}
		return followActionButton(cx, followButtonSpec{
			followed:           followed,
			onPress:            d.toggleAuthorFollow,
			height:             32,
			hPad:               14,
			glassFollowedClass: "text-on-surface-variant",
			nonGlassOutlined:   true,
		})
	})
}

func (d *detail) toggleAuthorFollow() {
	if d.a.usesLocalFollows() {
		f := d.feed.GetUntracked().Author
		d.a.toggleLocalFollow(localFollow{Kind: followUser, ID: f.ID, Title: f.Name, LogoURL: f.AvatarURL})
		return
	}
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
		style = core.Style{Padding: core.Symmetric(14, 16), Gap: 6, CornerRadius: 22, BorderCurve: cornerCurve, BorderWidth: 1, Overflow: core.Hidden}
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
	open := func(i int) { a.openViewer(images, i) }
	if f.Kind == backend.PostRating {
		open = func(i int) { a.openGalleryImage(f.Images, images[i].URL) }
	}
	return a.renderArticleBlocks(cx, f.Blocks, docs, markdown, images, open)
}

func (a *App) renderArticleBlocks(cx *core.Scope, blocks []backend.Block, docs map[int]postDocument, markdown func() bool, images []viewerImage, open func(int)) core.Node {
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
			part := []core.Node{a.articleImage(cx, images[index], func() { open(index) })}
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

// articleCropRatio is the frame a long picture in an article fills from its
// top, about where the official client cuts it; the viewer shows the rest.
const articleCropRatio = 9.0 / 16

// articleImageHeight is the tallest a picture in an article shows, so that
// in a wide window a picture still fits the screen; on a phone the width
// limits it first.
func articleImageHeight(cx *core.Scope) core.Points {
	return cx.Env().Window().Height * 0.8
}

func (a *App) articleImage(cx *core.Scope, item viewerImage, open func()) core.Node {
	if isLongPhoto(item.Image) {
		return a.longArticleImage(cx, item, open)
	}
	ratio := mediaRatio(item.Image, 4.0/3, 0, 1e6)
	background := "bg-surface-container-highest"
	if imageURLExt(item.Image.URL) == ".png" {
		background = ""
	}
	button := thumbnailButton("查看图片", open, core.Style{Width: core.Pct(100), AspectRatio: ratio, CornerRadius: 12}, background,
		a.articleThumbnail(cx, item, core.Cover), a.inlinePhotoBadges(func() backend.Image { return item.Image }))
	// A picture too tall for the screen narrows, keeping its shape.
	button.StyleFunc = func() core.Style { return core.Style{MaxWidth: core.Pt(articleImageHeight(cx) * core.Points(ratio))} }
	return row(core.Style{JustifyContent: core.JustifyCenter}, "", button)
}

// longArticleImage shows the top of a long picture across the article,
// fading into the page over a prompt to see all of it.
func (a *App) longArticleImage(cx *core.Scope, item viewerImage, open func()) core.Node {
	fade := core.View{PointerEvents: core.PointerEventsNone,
		Style: core.Style{Position: core.Absolute, Left: core.Pt(0), Right: core.Pt(0), Bottom: core.Pt(0), Height: core.Pt(96),
			JustifyContent: core.JustifyEnd, AlignItems: core.AlignCenter, Padding: core.Edges{Bottom: 12}},
		StyleFunc: func() core.Style {
			palette := cx.Palette()
			background, _ := palette.Color("background")
			return core.Style{Gradients: []core.Gradient{{Kind: core.GradientLinear, Angle: 0, Stops: []core.ColorStop{
				{Color: background, At: core.Pct(0)},
				{Color: background.Faded(0), At: core.Pct(100)},
			}}}}
		},
		Children: []core.Node{label("点击查看长图", textSecondary, 500, "text-primary")},
	}
	button := thumbnailButton("查看图片", open, core.Style{Width: core.Pct(100), AspectRatio: articleCropRatio, CornerRadius: 12},
		"bg-surface-container-highest",
		a.articleThumbnail(cx, item, core.Cover), badgeRow(a.liveAndHDRBadges(func() backend.Image { return item.Image })), fade)
	// In a wide window the frame narrows to fit the screen, keeping its shape.
	button.StyleFunc = func() core.Style { return core.Style{MaxWidth: core.Pt(articleImageHeight(cx) * articleCropRatio)} }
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
	url := item.Image.URL
	// Coolapk's JPEG variants flatten transparent PNGs onto an opaque background.
	if imageURLExt(url) != ".png" {
		url = inlineImageURL(item.Image, size)
	}
	return cachedPicture(a.imageFile(cx, func() string { return url }), fit, "", style)
}

const (
	commentsHeaderHeight core.Points = 56
	glassActionBarHeight core.Points = 46
)

// replyItem is a row of the post's comments: a comment, or an answer of a
// question as its card.
func (d *detail) replyItem(cx *core.Scope, get func() backend.Reply, _ core.ListRow) core.Node {
	return dynamicShape(cx, func() bool { return get().Answer != nil }, func(cx *core.Scope, answer bool) core.Node {
		if answer {
			return d.a.feedCard(cx, func() backend.Feed {
				if f := get().Answer; f != nil {
					return *f
				}
				return backend.Feed{}
			}, feedDivided, nil)
		}
		return d.replyRow(cx, get, "bg-background")
	})
}

// replyRowType sorts comment rows by the views they build: an answer's
// card, the comment's picture layout and the nested preview's media.
func replyRowType(item any) any {
	r := item.(backend.Reply)
	threadPictures := slices.ContainsFunc(r.Children, func(c backend.Reply) bool { return len(c.Images) > 0 })
	return struct {
		answer, thread, threadPictures bool
		pictures                       int
	}{r.Answer != nil, len(r.Children) > 0, threadPictures, min(len(r.Images), 2)}
}

// repliesEmpty names an empty list of the post's comments or answers.
func (d *detail) repliesEmpty() (string, string) {
	if repliesOf(d.feed.GetUntracked()) == backend.RepliesOfQuestion {
		return "暂无回答", ""
	}
	return "暂无评论", "来说点什么吧。"
}

// scrolledTo is how far down a list is after e, from y before it. A stale
// report still tells how far the list scrolls at most. It can be the last one,
// when comments that load shorten the list and the scroll to them then moves
// nothing.
func scrolledTo(e core.ScrollEvent, y core.Points) core.Points {
	if !e.Stale {
		y = e.Offset.Y
	}
	return min(y, max(0, e.ContentSize.Height-e.Size.Height))
}

func (d *detail) postScrolled(e core.ScrollEvent) {
	d.scrollY = scrolledTo(e, d.scrollY)
	if d.authorEnd > 0 {
		d.authorUnder.Set(d.scrollY >= d.authorEnd)
	}
}

func (d *detail) commentsTop() core.Points {
	return d.commentsInset() + commentsHeaderHeight
}

func (d *detail) commentsSpec(cx *core.Scope) listSpec {
	bottom := core.Points(24)
	switch {
	case isGlassUI(cx):
		bottom = 82
	case floatingUI:
		bottom += d.a.bottomBarHeight() + floatingBarMargin
	case frostedUI:
		// The post's bar lies over the end of the list.
		bottom += d.a.bottomBarHeight()
	}
	return listSpec{pushed: true, emptyFor: d.repliesEmpty, bottom: bottom, skeleton: skeletonCard,
		onRefresh: d.refresh, manualStart: true, rowType: replyRowType}
}

func (d *detail) commentList(cx *core.Scope) core.Node {
	var video videoViewport
	listVideoViewport.Provide(cx, &video)
	spec := d.commentsSpec(cx)
	spec.header = d.postBody(cx)
	// A post opened at its comments has room to scroll to them before they load.
	spec.footer = core.View{StyleFunc: func() core.Style {
		if d.holdComments.Get() && !d.replies.loaded.Get() {
			return core.Style{Height: core.Pt(cx.Env().Window().Height)}
		}
		return core.Style{}
	}}
	view := pagerList(cx, d.replies, spec, d.replyItem)
	list := &view.list
	list.HideIndicator = true
	list.RetainNearbyRows = cx.Env().OS() == core.OSAndroid
	if d.readingComments {
		d.restoreComments(cx)
	} else {
		list.ContentOffset.Y = d.postY
	}
	list.OnScrollEnd = func(e core.ScrollEvent) { video.scrolled(&d.replies.list, e) }

	headerOffset := core.NewSignal(cx, core.Points(0))
	d.jumpToComments = func() {
		d.replies.list.ScrollTo(core.Point{Y: max(0, headerOffset.GetUntracked()-d.commentsInset())}, true)
	}
	// A post opened at its comments stays at them while the post above
	// grows, until the reader drags the list.
	list.OnScrollDragStart = func(core.ScrollEvent) { d.holdComments.Set(false) }
	cx.Effect(func() {
		h := headerOffset.Get()
		d.replies.loaded.Get()
		if !d.holdComments.Get() || h <= 0 {
			return
		}
		d.replies.list.Measure(func(_, _ core.Bounds, ok bool) {
			if ok && d.holdComments.GetUntracked() {
				d.replies.list.ScrollTo(core.Point{Y: max(0, h-d.commentsInset())}, false)
			}
		})
	})
	var inline core.Node
	var position func() core.AnimatedNode
	if cx.Env().OS() == core.OSIOS {
		y := core.NewAnimatedValue(cx, 0)
		list.OffsetValues = core.AnimatedXY{Y: y}
		offset := core.NewMemoFunc(cx, func() core.AnimatedNode {
			h := float64(headerOffset.Get())
			if h <= 0 {
				return nil
			}
			stop := float64(d.commentsInset())
			if stop >= h {
				return core.Constant(h)
			}
			return core.Interpolate(y, core.Interpolation{Input: []float64{0, h - stop}, Output: []float64{h, stop},
				ExtrapolateLeft: core.ExtrapolateExtend, ExtrapolateRight: core.ExtrapolateClamp})
		}, nil)
		position = offset.Get
	} else {
		// The native scroller can stretch its content beyond the offset it
		// reports. Only the inline bar should participate in that stretch.
		// The scroll offset lives outside the graph: a scroll sets pinned
		// only when it crosses the header, not at every point it moves.
		var scrollY core.Points
		pinned := d.commentsPinned
		pin := func(h core.Points) { pinned.Set(h > 0 && scrollY >= h-d.commentsInset()) }
		cx.Effect(func() { pin(headerOffset.Get()) })
		onScroll := list.OnScroll
		list.OnScroll = func(e core.ScrollEvent) {
			scrollY = scrolledTo(e, scrollY)
			pin(headerOffset.GetUntracked())
			if onScroll != nil {
				onScroll(e)
			}
		}
		inline = core.Show{When: func() bool { return !pinned.Get() }, Then: d.commentsHeader}
		offset := core.NewMemoFunc(cx, func() core.AnimatedNode {
			if pinned.Get() {
				return core.Constant(float64(d.commentsInset()))
			}
			return nil
		}, nil)
		position = offset.Get
	}
	report := list.OnScroll
	list.OnScroll = func(e core.ScrollEvent) {
		d.postScrolled(e)
		if !e.Stale && d.a.wideLayout.GetUntracked() {
			if h := headerOffset.GetUntracked(); h > 0 && e.Offset.Y >= h-d.commentsInset() {
				d.rememberComments()
			} else {
				d.postY = max(0, e.Offset.Y)
				d.readingComments = false
			}
		}
		if report != nil {
			report(e)
		}
	}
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
		core.View{TestID: "comments-start", Style: core.Style{Height: core.Pt(commentsHeaderHeight)}, Children: []core.Node{inline}},
	)
	var scrollbar core.Node
	if !isGlassUI(cx) {
		scrollbar = ui.Scrollbar{Scroll: func() *core.Ref { return &d.replies.list }}
	}
	// The overlay stays at the pin position and gives the sort popup a stable anchor.
	return core.View{Style: fill.Merge(core.Style{Overflow: core.Hidden}), Children: []core.Node{
		view,
		core.Show{When: func() bool { return position() != nil }, Then: func(cx *core.Scope) core.Node {
			pinnedHeader := core.View{
				PointerEvents: core.PointerEventsBoxNone,
				Style:         core.Style{Position: core.Absolute, Top: core.Pt(0), Left: core.Pt(0), Right: core.Pt(0)},
				StyleFunc: func() core.Style {
					p := position()
					// A constant is no animated node, so an animated style
					// would not move the header: it takes its place by layout.
					if c, ok := p.(core.Constant); ok {
						return core.Style{Top: core.Pt(core.Points(c))}
					}
					return core.Style{Animated: &core.AnimatedStyle{TranslateY: p}}
				},
				ScrollTarget: func() *core.Ref { return &d.replies.list },
				Children:     []core.Node{d.commentsHeader(cx)},
			}
			if hosted := navBackdropHostedKey.Use(cx); frostedUI && hosted != nil {
				// The pinned header and the bar share one frost, as a
				// topic's tabs do.
				hosted.Set(true)
				cx.Cleanup(func() { hosted.Set(false) })
				pinnedHeader.Children = append([]core.Node{glassBackdropThroughTitle(cx)}, pinnedHeader.Children...)
			}
			return pinnedHeader
		}},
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
	count := core.Text{ContentFunc: func() string {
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
	sortPicker := func(embedded bool) core.Node {
		return dynamicShape(cx, func() backend.ReplyOf { return repliesOf(d.feed.Get()) }, func(cx *core.Scope, of backend.ReplyOf) core.Node {
			// The values are backend.ReplySort's; only a post's replies can be its author's.
			sorts := []option{{"默认", "0"}, {"最新", "1"}, {"热门", "2"}}
			if of == backend.RepliesOfQuestion {
				sorts = []option{{"热度排序", "0"}, {"点赞排序", "2"}, {"时间排序", "1"}}
			}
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
				CornerRadius: 22, BorderCurve: cornerCurve, AlignItems: core.AlignCenter, Overflow: core.Hidden,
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
	return row(core.Style{Height: core.Pt(commentsHeaderHeight), Padding: core.Symmetric(0, 16), Gap: 8, AlignItems: core.AlignCenter}, barClass(),
		title, count, spacer, sortPicker(false),
	)
}

func (d *detail) withActionBar(cx *core.Scope, list core.Node) core.Node {
	if isGlassUI(cx) || frostedUI || floatingUI {
		return core.View{Style: fill, Children: []core.Node{list, d.actionBar(cx)}}
	}
	return column(fill, "", list, d.actionBar(cx))
}

// actionBar is the bottom bar of a post: a comment field that opens the
// composer beside the like, comment, favorite and share actions.
func (d *detail) actionBar(cx *core.Scope) core.Node {
	actions := d.postBarActions(cx)
	actionNodes := func(normalInk string) []core.Node {
		nodes := make([]core.Node, len(actions))
		for i, act := range actions {
			nodes[i] = core.Dynamic(func(*core.Scope) core.Node {
				glyph, name, ink := act.appearance(normalInk)
				return barAction(glyph, ink, act.count, name, act.press)
			})
		}
		return nodes
	}
	// A question is answered on a page of its own, not commented on.
	writeTitle := func() string {
		if d.feed.Get().Kind == backend.PostQuestion {
			return "添加回答"
		}
		return "写评论"
	}
	writeComment := func() {
		if f := d.feed.GetUntracked(); f.Kind == backend.PostQuestion {
			d.a.openAnswerWriter(backend.QuestionRef{ID: f.ID, Title: f.Title, Answers: f.Answers})
			return
		}
		d.openComposer("", "")
	}
	if isGlassUI(cx) {
		radius := glassActionBarHeight / 2
		inputStyle := fill.Merge(core.Style{
			Direction: core.Row, Height: core.Pt(glassActionBarHeight), CornerRadius: radius, BorderCurve: cornerCurve,
			Padding: core.Symmetric(0, 14), Gap: 8, AlignItems: core.AlignCenter, Overflow: core.Hidden,
		})
		actionsStyle := core.Style{
			Direction: core.Row, Height: core.Pt(glassActionBarHeight),
			CornerRadius: radius, BorderCurve: cornerCurve,
			Padding: core.Symmetric(0, 8), Gap: 2,
			AlignItems: core.AlignCenter, FlexShrink: core.NoShrink, Overflow: core.Hidden,
		}
		var reply, actionGroup core.Node
		if isIOSGlass(cx) {
			reply = nativeGlassControlFunc(writeTitle, inputStyle.Merge(core.Style{Overflow: core.Visible}), func(cx *core.Scope) nativeMenuButtonSpec {
				return nativeMenuButtonSpec{Title: writeTitle(), Icon: "pencil.line", Leading: true,
					FontSize: float64(textSecondary * effectiveTextScale(cx)), Ink: nativeGlassInk(cx, "text-on-surface-variant")}
			}, nil, writeComment)
			actionGroup = nativePostActions(cx, actionsStyle.Merge(core.Style{Overflow: core.Visible}), actions)
		} else {
			button := tap("", writeComment, inputStyle, "",
				icon(&symbols.BorderColor, 18, "text-on-surface-variant"),
				labelFunc(writeTitle, textSecondary, 400, "text-on-surface-variant"))
			button.LabelFunc = writeTitle
			button.StyleFunc = func() core.Style { return glassSurfaceStyle(cx, radius, true) }
			reply = button
			actionGroup = core.View{
				Style: actionsStyle, StyleFunc: func() core.Style { return glassSurfaceStyle(cx, radius, false) },
				Children: actionNodes("text-on-surface"),
			}
		}
		return core.View{
			TestID:        "post-bar",
			PointerEvents: core.PointerEventsBoxNone,
			Style: core.Style{
				Position: core.Absolute, Left: core.Pt(0), Right: core.Pt(0), Bottom: core.Pt(0),
				Padding:    core.Edges{Top: 12, Left: 12, Right: 12, Bottom: 8},
				PaddingEnv: core.EnvEdges{Bottom: core.EnvSafeArea},
			},
			StyleFunc: func() core.Style { return glassBottomScrim(cx) },
			Children: []core.Node{
				through(row(core.Style{Gap: 10, AlignItems: core.AlignCenter}, "", reply, actionGroup)),
			},
		}
	}
	replyStyle := fill.Merge(core.Style{Direction: core.Row, Height: core.Pt(48), CornerRadius: 24,
		Padding: core.Symmetric(0, 16), Gap: 8, AlignItems: core.AlignCenter, Overflow: core.Hidden})
	replyContent := []core.Node{
		icon(&symbols.BorderColor, 18, "text-on-surface-variant"),
		labelFunc(writeTitle, textSecondary, 400, "text-on-surface-variant"),
	}
	if floatingUI {
		// A capsule like the floating navigation bar, kept clear of the
		// window's edges and its gesture area. The write field lies on it as
		// the bar's items do, with no fill, ripple or hover of its own.
		height := d.a.bottomBarHeight()
		replyStyle.Margin.Left = (height - 48) / 2
		reply := pointing(core.View{Style: replyStyle, Role: core.RoleButton, LabelFunc: writeTitle,
			OnPress: func(core.PressEvent) { writeComment() }, Children: replyContent})
		return core.View{TestID: "post-bar", PointerEvents: core.PointerEventsBoxNone,
			Style: core.Style{Position: core.Absolute, Left: core.Pt(floatingBarMargin), Right: core.Pt(floatingBarMargin), Bottom: core.Pt(0),
				Padding: core.Edges{Bottom: floatingBarMargin}, PaddingEnv: core.EnvEdges{Bottom: core.EnvSafeArea}},
			Children: []core.Node{core.View{
				Style: core.Style{Direction: core.Row, Height: core.Pt(height), CornerRadius: height / 2, Padding: core.Edges{Right: 8},
					Gap: 2, AlignItems: core.AlignCenter},
				StyleFunc: func() core.Style { return floatingSurface(cx) },
				Children:  append([]core.Node{reply}, actionNodes("text-on-surface-variant")...),
			}}}
	}
	reply := tap("", writeComment, replyStyle, "", replyContent...)
	reply.LabelFunc = writeTitle
	reply = fieldFill(cx, reply, "surface-container-highest", frostedUI)
	bar := core.View{TestID: "post-bar", Class: "bg-surface-container",
		Style: core.Style{FlexShrink: core.NoShrink, PaddingEnv: core.EnvEdges{Bottom: core.EnvSafeArea}},
		Children: []core.Node{core.View{
			Style:     core.Style{Direction: core.Row, Padding: core.Edges{Right: 4, Left: 16}, Gap: 4, AlignItems: core.AlignCenter},
			StyleFunc: d.a.bottomBarStyle,
			Children:  append([]core.Node{reply}, actionNodes("text-on-surface-variant")...),
		}}}
	if frostedUI {
		bar.Class = ""
		bar.Style.Position, bar.Style.Left, bar.Style.Right, bar.Style.Bottom = core.Absolute, core.Pt(0), core.Pt(0), core.Pt(0)
		bar.StyleFunc = func() core.Style { return frostedSurface(cx, "surface-container") }
	}
	return bar
}

func barAction(glyph *symbol, class string, count func() int, name string, fn func()) core.Node {
	minW, height, glyphSize, gap := core.Points(44), core.Points(52), core.Points(22), core.Points(2)
	if glassUI {
		minW, height, glyphSize, gap = 40, glassActionBarHeight-2, 16, 1
	}
	return tap(name, fn, core.Style{Height: core.Pt(height), MinWidth: core.Pt(minW), Padding: core.Symmetric(0, 4), Gap: gap,
		AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, CornerRadius: 12, FlexShrink: core.NoShrink}, class,
		icon(glyph, glyphSize, class), labelFunc(func() string { return formatCount(count()) }, textCaption, 400, class))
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
