package app

import (
	"context"
	"maps"
	"math"
	"slices"
	"strings"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/base/richeditor"
	"github.com/nsgo-dev/nsgo/core"

	"app/internal/backend"
	"app/internal/diaglog"
)

type replyShape struct {
	images int
}

func replyAuthorBadge(cx *core.Scope) core.Text {
	padding := core.Symmetric(0, 3)
	switch cx.Env().OS() {
	case core.OSIOS, core.OSMacOS:
		// PingFang's glyphs leave more visual weight on the left.
		shift := zoomed(0.5)
		padding.Left += shift
		padding.Right -= shift
	}
	return core.Text{Content: "楼主", Class: "border-primary text-primary", MaxLines: 1, PointerEvents: core.PointerEventsNone,
		Style: core.Style{FontSize: zoomed(10), LineHeight: zoomed(12), FontWeight: 500,
			BorderWidth: 1, CornerRadius: 4, Padding: padding, FlexShrink: core.NoShrink}}
}

type inlineAuthorBadge struct {
	view   core.View
	label  core.Ref
	offset *core.Signal[core.Points]
}

func newInlineAuthorBadge(cx *core.Scope, size core.Points) *inlineAuthorBadge {
	b := &inlineAuthorBadge{offset: core.NewSignal(cx, core.Points(0))}
	label := replyAuthorBadge(cx)
	label.Ref = &b.label
	label.StyleFunc = func() core.Style {
		return core.Style{Transform: core.Transform{TranslateX: b.offset.Get()}}
	}
	// Middle aligns to the font's x-height. Lift the badge to the Chinese text's ink center.
	b.view = core.View{PointerEvents: core.PointerEventsNone,
		Style:    core.Style{Padding: core.Edges{Top: 1, Right: 1, Bottom: 1 + 2*inkShift(cx, size), Left: 1}},
		Children: []core.Node{label},
	}
	return b
}

func (b *inlineAuthorBadge) alignToPixel(ratio float32) {
	if frame, ok := b.label.Bounds(); ok {
		// The text engine places attachments at fractional advances. Align the
		// native border without moving the placeholder or rewrapping the line.
		x := float64(frame.Origin.X) * float64(ratio)
		b.offset.Set(core.Points((math.Round(x) - x) / float64(ratio)))
	}
}

func (d *detail) replyRow(cx *core.Scope, get func() backend.Reply, class string) core.Node {
	a := d.a
	author := func() backend.Author { return get().Author }
	v := row(core.Style{Padding: core.Edges{Top: 12, Right: 16, Bottom: 8, Left: 16}, Gap: 12}, class,
		link("作者主页", func() { a.openUser(author()) }, core.Style{FlexShrink: core.NoShrink, CornerRadius: 18, AlignSelf: core.AlignStart},
			a.avatar(cx, author, 36)),
		column(fill.Merge(core.Style{Gap: 6}), "",
			row(core.Style{Gap: 4, AlignItems: core.AlignCenter}, "",
				// The name opens the author, as the avatar does.
				link("作者主页", func() { a.openUser(author()) }, core.Style{FlexShrink: core.Shrink(1), MinWidth: core.Pt(0)},
					authorName(cx, author, textSecondary)),
				dynamicShape(cx, func() bool { return get().IsAuthor }, func(cx *core.Scope, owner bool) core.Node {
					if !owner {
						return core.Group{}
					}
					return replyAuthorBadge(cx)
				}),
				dynamicShape(cx, func() bool { return get().Pinned }, func(cx *core.Scope, pinned bool) core.Node {
					if !pinned {
						return core.Group{}
					}
					return tonalPill(func() string { return "置顶" })
				}),
			),
			dynamicShape(cx, func() bool { return replyText(get()) != "" }, func(cx *core.Scope, has bool) core.Node {
				if !has {
					return core.Group{} // a comment of pictures alone
				}
				// A long press opens the comment's menu, which copies it.
				return a.richText(cx, func() ([]backend.RichSpan, string) {
					r := get()
					rich, text := r.Rich, r.Content
					if len(r.Images) > 0 {
						rich, text = withoutPicturePlaceholder(r.Rich), replyText(r)
					}
					if len(rich) == 0 && text != "" {
						rich = []backend.RichSpan{{Kind: backend.SpanText, Text: text}}
					}
					return append(replyLead(r), rich...), text
				}, richOptions{size: textSecondary, lineHeight: commentLineHeight, class: "text-on-surface", hold: func() { d.menu.Set(new(get())) }})
			}),
			dynamicShape(cx, func() replyShape {
				r := get()
				return replyShape{images: len(r.Images)}
			},
				func(cx *core.Scope, s replyShape) core.Node {
					var kids []core.Node
					switch {
					case s.images == 1:
						kids = append(kids, a.replyImage(cx, func() backend.Image { return get().Images[0] }, func() { a.openImages(get().Images, 0) }))
					case s.images > 1:
						kids = append(kids, a.imageGrid(cx, func() []backend.Image { return get().Images }, s.images, 3))
					}
					return core.Group(kids)
				}),
			row(core.Style{AlignItems: core.AlignCenter}, "",
				core.Show{When: func() bool {
					return get().AuthorReplied
				}, Then: func(*core.Scope) core.Node {
					return core.View{Style: core.Style{Margin: core.Edges{Right: 6}}, Children: []core.Node{pill(func() string { return "楼主回复了" }, "bg-surface-container text-on-surface-variant")}}
				}},
				core.Text{ContentFunc: func() string { return formatTimeNow(get().CreatedAt) }, Class: "text-on-surface-variant", Style: fill.Merge(textStyle(textCaption, 400))},
				dynamicShape(cx, func() bool { return get().Post }, func(cx *core.Scope, post bool) core.Node {
					if post {
						// An answer is liked and replied to on its own page.
						return compactAction(&symbols.Comment, "text-on-surface-variant", func() string {
							if n := get().ChildrenTotal; n > 0 {
								return formatCount(n)
							}
							return ""
						}, "查看全文", func() { a.push(routeFeed, get().ID) })
					}
					return row(core.Style{AlignItems: core.AlignCenter}, "",
						d.replyLike(cx, get),
						compactAction(&symbols.Comment, "text-on-surface-variant", nil, "回复", func() { d.openComposer(get().ID, displayName(get().Author.Name)) }),
						d.replyMore(cx, get))
				}),
			),
			core.Show{
				When: func() bool { r := get(); return !r.Post && len(r.Children) > 0 },
				Then: func(cx *core.Scope) core.Node { return d.threadBox(cx, get) },
			},
		),
	).(core.View)
	if cx.Env().Desktop() {
		class, style := desktopMenuPanel(cx)
		return base.ContextMenu{Offset: 4, Margin: 8, Trigger: v,
			OnOpenChange: focusPopupOnOpen(cx),
			PopupClass:   class, PopupStyle: style, Children: []core.Node{d.replyMenuItems(get)}}
	}
	v.OnContextMenu = func(core.ContextMenuEvent) { d.menu.Set(new(get())) }
	return v
}

// replyLead names whom a nested reply answers, before its text.
func replyLead(r backend.Reply) []backend.RichSpan {
	if r.ReplyToName == "" {
		return nil
	}
	to := backend.RichSpan{Kind: backend.SpanText, Text: r.ReplyToName}
	if r.ReplyToID != "" {
		to = backend.RichSpan{Kind: backend.SpanUser, Text: r.ReplyToName, URL: "/u/" + r.ReplyToID}
	}
	return []backend.RichSpan{{Kind: backend.SpanText, Text: "回复 "}, to, {Kind: backend.SpanText, Text: "："}}
}

// replyAction is something to do with a comment, from its menu.
type replyAction struct {
	glyph *symbol
	name  string
	run   func(backend.Reply)
}

// replyActions are what else there is to do with comment r: copy its text,
// see the replies under it, delete it when it is the account's, and else
// report it on the site's page.
func (d *detail) replyActions(r backend.Reply) []replyAction {
	a := d.a
	actions := []replyAction{{&symbols.Copy, "复制", func(r backend.Reply) {
		a.cx.SetClipboard(replyText(r))
		a.notice("已复制")
	}}}
	if r.ChildrenTotal > 0 && d.thread.GetUntracked() == nil {
		actions = append(actions, replyAction{&symbols.Comment, "查看回复", d.openThread})
	}
	if r.Author.ID != "" && r.Author.ID == a.backend.SessionUID() {
		actions = append(actions, replyAction{&symbols.Delete, "删除", d.deleteReply})
	} else {
		actions = append(actions, replyAction{&symbols.Flag, "举报", func(r backend.Reply) {
			a.reportPostContent("feed_reply", r.ID)
		}})
	}
	feed := d.feed.GetUntracked()
	if d.loadedDetail.GetUntracked() && feed.Author.ID != "" && feed.Author.ID == a.backend.SessionUID() && !r.Post && r.Opinion == nil {
		if top, ok := d.replies.find(r.ID); ok {
			top.Pinned = slices.ContainsFunc(feed.Pinned, func(p backend.Reply) bool { return p.ID == top.ID })
			title := "置顶评论"
			if top.Pinned {
				title = "取消置顶"
			}
			actions = append(actions, replyAction{&symbols.Star, title, func(backend.Reply) { d.changeReplyPin(top) }})
		}
	}
	return actions
}

func (d *detail) replyMore(cx *core.Scope, get func() backend.Reply) core.Node {
	face := compactAction(&symbols.More, "text-on-surface-variant", nil, "更多", func() { d.menu.Set(new(get())) }).(core.View)
	if !cx.Env().Desktop() {
		return face
	}
	class, style := desktopMenuPanel(cx)
	return withMenuMotion(base.Menu{
		Label: "更多", Placement: core.PlaceBottom, Align: core.AlignEnd, Offset: 4, Margin: 8,
		OnOpenChange: focusPopupOnOpen(cx),
		PopupClass:   class, PopupStyle: style,
		Style:    core.Style{Group: "menu", Cursor: core.CursorPointer},
		Trigger:  menuFace(core.View{Style: face.Style, Children: []core.Node{icon(&symbols.More, 18, "text-on-surface-variant")}}),
		Children: []core.Node{d.replyMenuItems(get)},
	})
}

func (d *detail) replyMenuItems(get func() backend.Reply) core.Node {
	return core.Dynamic(func(*core.Scope) core.Node {
		r := get()
		actions := d.replyActions(r)
		items := make([]core.Node, len(actions))
		for i, action := range actions {
			items[i] = popupAction(action.glyph, action.name, func() { action.run(r) })
		}
		return core.Group(items)
	})
}

// replyMenu is the sheet of the actions of the comment d.menu holds.
func (d *detail) replyMenu() core.Node {
	closeMenu := func() { d.menu.Set(nil) }
	return d.a.sheet(func() bool { return d.menu.Get() != nil }, closeMenu, "bg-surface-container-low", sheetSidePadding, sheetDragSurface, nil,
		core.Dynamic(func(*core.Scope) core.Node {
			// Keep the actions mounted through the sheet's exit motion.
			r := d.menu.GetUntracked()
			if r == nil {
				return core.Group{}
			}
			actions := d.replyActions(*r)
			items := make([]core.Node, len(actions))
			for i, act := range actions {
				button := tap(act.name, func() {
					closeMenu()
					act.run(*r)
				}, core.Style{Direction: core.Row, Height: core.Pt(56), Gap: 16, AlignItems: core.AlignCenter}, "",
					icon(act.glyph, 24, "text-on-surface-variant"), label(act.name, textBody, 400, "text-on-surface"))
				button.Disabled = func() bool { return d.menu.Get() == nil }
				items[i] = button
			}
			return column(core.Style{}, "", items...)
		}))
}

// deleteReply deletes one of the account's comments once the user confirms.
func (d *detail) deleteReply(r backend.Reply) {
	d.cx.ShowAlert(core.AlertConfig{
		Title: "删除这条评论？", Message: "删除后无法恢复。", Cancelable: true,
		Actions: []core.AlertAction{{Label: "取消", Role: core.AlertCancel}, {Label: "删除", Role: core.AlertDestructive}},
	}, func(choice int) {
		if choice == 1 {
			d.removeReply(r)
		}
	})
}

func (d *detail) removeReply(r backend.Reply) {
	backgroundErr(d.a, func(ctx context.Context) error { return d.a.backend.DeleteReply(ctx, r.ID) },
		func(err error) {
			if err != nil {
				d.a.notice("删除失败：" + err.Error())
				return
			}
			gone := func(x backend.Reply) bool { return x.ID == r.ID }
			d.nested.items.Set(slices.DeleteFunc(slices.Clone(d.nested.items.GetUntracked()), gone))
			items := slices.Clone(d.replies.items.GetUntracked())
			if kept := slices.DeleteFunc(items, gone); len(kept) != len(items) {
				d.replies.items.Set(kept)
				f := d.feed.GetUntracked()
				if r.Pinned {
					f.Pinned = slices.DeleteFunc(slices.Clone(f.Pinned), gone)
				}
				f.Stats.Comments--
				d.feed.Set(f)
				return
			}
			for i := range items {
				if kept := slices.DeleteFunc(slices.Clone(items[i].Children), gone); len(kept) != len(items[i].Children) {
					items[i].Children, items[i].ChildrenTotal = kept, items[i].ChildrenTotal-1
					d.replies.items.Set(items)
					return
				}
			}
		})
}

// dynamicShape builds body again when the shape of its item changes.
func dynamicShape[S comparable](cx *core.Scope, shape func() S, body func(cx *core.Scope, s S) core.Node) core.Node {
	m := core.NewMemo(cx, shape)
	return core.Dynamic(func(cx *core.Scope) core.Node { return body(cx, m.Get()) })
}

func (a *App) replyImage(cx *core.Scope, get func() backend.Image, open func()) core.Node {
	return row(core.Style{}, "", thumbnailButton("查看图片", open, core.Style{Width: core.Pct(60), CornerRadius: 8}, "bg-surface-container-highest",
		a.pic(cx, func() string { return inlineImageURL(get(), thumbSmall) }, core.Cover, "", core.Style{Width: core.Pct(100), AspectRatio: 4.0 / 3})))
}

// compactAction is a 32dp icon action with an optional count, for rows
// dense with actions such as comments.
func compactAction(glyph *symbol, class string, count func() string, name string, fn func()) core.Node {
	kids := []core.Node{icon(glyph, 18, class)}
	if count != nil {
		kids = append(kids, core.Text{ContentFunc: count, Style: textStyle(textCaption, 400)})
	}
	return tap(name, fn, core.Style{Direction: core.Row, Height: core.Pt(32), MinWidth: core.Pt(40), Padding: core.Symmetric(0, 10), Gap: 4,
		AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, CornerRadius: 16, Overflow: core.Hidden}, class, kids...)
}

func (d *detail) replyLike(cx *core.Scope, get func() backend.Reply) core.Node {
	liked := core.NewMemo(cx, func() bool { return get().Liked })
	count := func() string {
		if n := get().Likes; n > 0 {
			return formatCount(n)
		}
		return ""
	}
	toggle := func() { d.toggleReplyLike(get().ID, !get().Liked) }
	return core.Dynamic(func(cx *core.Scope) core.Node {
		if liked.Get() {
			return compactAction(&symbols.Favorite, "text-primary", count, "取消赞", toggle)
		}
		return compactAction(&symbols.FavoriteOutline, "text-on-surface-variant", count, "赞", toggle)
	})
}

func (d *detail) toggleReplyLike(id string, liked bool) {
	if d.replyLikeBusy[id] || !d.a.requireLogin() {
		return
	}
	d.replyLikeBusy[id] = true
	background(d.a, func(ctx context.Context) (int, error) { return d.a.backend.SetReplyLike(ctx, id, liked) },
		func(likes int, err error) {
			delete(d.replyLikeBusy, id)
			if err != nil {
				d.a.notice("点赞失败：" + err.Error())
				return
			}
			d.updateReply(id, func(r *backend.Reply) { r.Liked, r.Likes = liked, likes })
		})
}

// updateReply changes the reply with id where it shows: among the comments,
// among the replies a comment came with, and in the thread sheet.
func (d *detail) updateReply(id string, fn func(*backend.Reply)) {
	change := func(r backend.Reply) backend.Reply {
		fn(&r)
		return r
	}
	d.nested.update(id, change)
	items := slices.Clone(d.replies.items.GetUntracked())
	for i := range items {
		if items[i].ID == id {
			items[i] = change(items[i])
			d.replies.items.Set(items)
			return
		}
		if j := slices.IndexFunc(items[i].Children, func(c backend.Reply) bool { return c.ID == id }); j >= 0 {
			items[i].Children = slices.Clone(items[i].Children)
			items[i].Children[j] = change(items[i].Children[j])
			d.replies.items.Set(items)
			return
		}
	}
}

func threadReplyLead(rootID, postAuthorID string, reply backend.Reply) []backend.RichSpan {
	spans := []backend.RichSpan{mentionSpan(reply.Author)}
	badge := backend.RichSpan{Kind: backend.SpanAuthor, Text: "楼主"}
	if reply.IsAuthor {
		spans = append(spans, badge)
	}
	if reply.ParentReplyID != rootID && reply.ReplyToName != "" {
		spans = append(spans, backend.RichSpan{Kind: backend.SpanText, Text: " 回复 "})
		to := backend.RichSpan{Kind: backend.SpanText, Text: reply.ReplyToName}
		if reply.ReplyToID != "" {
			to.Kind, to.URL = backend.SpanUser, "/u/"+reply.ReplyToID
		}
		spans = append(spans, to)
		if postAuthorID != "" && reply.ReplyToID == postAuthorID {
			spans = append(spans, badge)
		}
	}
	return append(spans, backend.RichSpan{Kind: backend.SpanText, Text: "："})
}

// threadBox shows the nested replies a comment came with, and opens the
// sheet of all of them.
func (d *detail) threadBox(cx *core.Scope, get func() backend.Reply) core.Node {
	a := d.a
	return core.Dynamic(func(cx *core.Scope) core.Node {
		r := get()
		var kids []core.Node
		for _, child := range r.Children {
			child := child
			spans := threadReplyLead(r.ID, d.feed.Get().Author.ID, child)
			hasAuthorBadge := slices.ContainsFunc(spans, func(s backend.RichSpan) bool { return s.Kind == backend.SpanAuthor })
			body := child.Rich
			if len(body) == 0 && child.Content != "" {
				body = []backend.RichSpan{{Kind: backend.SpanText, Text: child.Content}}
			}
			if len(child.Images) > 0 {
				// The server writes "[图片]" where the pictures go; they show
				// under the text.
				body = withoutPicturePlaceholder(body)
			}
			spans = append(spans, body...)
			// A press on a reply answers it, and a long one opens its menu.
			kids = append(kids, a.richText(cx, func() ([]backend.RichSpan, string) { return spans, "" },
				richOptions{size: textSecondary, lineHeight: threadLineHeight, class: "text-on-surface", alignAuthorBadges: hasAuthorBadge,
					press: func() { d.openComposer(child.ID, displayName(child.Author.Name)) },
					hold:  func() { d.menu.Set(&child) }}))
			if len(child.Images) > 0 {
				kids = append(kids, a.threadPictures(cx, child.Images))
			}
		}
		if r.ChildrenHasMore {
			text := "查看更多回复"
			if r.ChildrenTotal > len(r.Children) {
				text = "查看全部 " + formatCount(r.ChildrenTotal) + " 条回复"
			}
			kids = append(kids, tap(text, func() { d.openThread(r) }, core.Style{}, "", label(text, textSecondary, 500, "text-primary")))
		}
		return column(core.Style{Padding: core.All(12), Gap: 7, CornerRadius: 8}, "bg-surface-container-low", kids...)
	})
}

// openThread lists all the replies under comment r in the thread sheet.
func (d *detail) openThread(r backend.Reply) {
	diaglog.Infof("nav: open replies sheet")
	d.threadY = 0
	d.thread.Set(&r)
	d.nested.reset()
}

// fetchNested lists the replies under the comment parent names, none without one.
func (d *detail) fetchNested(ctx context.Context, parent backend.Reply, page int) ([]backend.Reply, bool, error) {
	if parent.ID == "" {
		return nil, false, nil
	}
	r, err := d.a.backend.Replies(ctx, backend.ReplyQuery{FeedID: d.id, ParentID: parent.ID, Page: page})
	if page == 1 && len(parent.Children) > 0 {
		r.Replies = slices.Concat(parent.Children, r.Replies)
	}
	return r.Replies, r.HasMore, err
}

// threadSheet is the sheet of a comment and all the replies under it.
func (d *detail) threadSheet(cx *core.Scope) core.Node {
	a := d.a
	rowClass, dividerClass := "bg-background", "bg-surface-container-low"
	dividerHeight := core.Points(8)
	if isGlassUI(cx) {
		rowClass, dividerClass, dividerHeight = "", "bg-on-surface/10", 1
	}
	// The comment leads the list without the replies it came with, which the
	// list shows.
	parent := func() backend.Reply {
		p := d.thread.Get()
		if p == nil {
			return backend.Reply{}
		}
		r, _ := d.replies.find(p.ID)
		if r.ID == "" {
			r = *p
		}
		r.Children, r.ChildrenTotal = nil, 0
		return r
	}
	title := func() string {
		if p := d.thread.Get(); p != nil && p.ChildrenTotal > 0 {
			return formatCount(p.ChildrenTotal) + " 条回复"
		}
		return "回复"
	}
	// The sheet hides while a page it opened covers the post, and comes back
	// as it was, scrolled where it was.
	return a.sheet(func() bool { return d.thread.Get() != nil && !d.covered() }, func() {
		if !d.covered() {
			diaglog.Infof("nav: close replies sheet")
			d.thread.Set(nil)
			d.threadY = 0
		}
	}, "bg-background", 0, sheetDragHandle,
		core.Text{ContentFunc: title, MaxLines: 1, Class: "text-on-surface", Style: textStyle(textBody, 500).Merge(core.Style{Padding: core.Symmetric(0, 16)})},
		core.View{
			// The sheet is as wide as what it holds, which a list is not: it
			// gets the window's width, or the dialog's in a wide window, and its
			// rows wrap in it.
			StyleFunc: func() core.Style {
				w := a.cx.Env().Window()
				width := w.Width
				if a.wide() {
					width = min(dialogWidth, w.Width*0.9)
				}
				return core.Style{Width: core.Pt(width), Height: core.Pt(w.Height * 0.7)}
			},
			// Shown again, the list goes back to where it was.
			OnLayout: func(core.Bounds) {
				if y := d.threadY; y > 0 {
					d.nested.list.ScrollTo(core.Point{Y: y}, false)
				}
			},
			Children: []core.Node{pagerList(cx, d.nested, listSpec{empty: "暂无回复", bottom: 8, inSheet: true,
				onScroll: func(e core.ScrollEvent) {
					if !e.Stale {
						d.threadY = e.Offset.Y
					}
				},
				header: column(core.Style{}, "", d.replyRow(cx, parent, rowClass), core.View{Class: dividerClass, Style: core.Style{Height: core.Pt(dividerHeight)}}),
			}, func(cx *core.Scope, get func() backend.Reply, _ core.ListRow) core.Node {
				return d.replyRow(cx, get, rowClass)
			})},
		})
}

// composer is the bottom sheet that writes a comment or a reply.
type composer struct {
	isOpen     *core.Signal[bool]
	editorArea core.Ref
	editor     *richeditor.Session
	text       *core.Signal[string]
	parentID   string
	replyTo    *core.Signal[string]
	submitting *core.Signal[bool]
	forward    *core.Signal[bool]
	err        *core.Signal[string]
	pictures   composerPictures
}

func newComposer(a *App, cx *core.Scope) *composer {
	c := &composer{
		isOpen: core.NewSignal(cx, false),
		text:   core.NewSignal(cx, ""), replyTo: core.NewSignal(cx, ""),
		submitting: core.NewSignal(cx, false), err: core.NewSignal(cx, ""),
		forward: core.NewSignal(cx, false),
	}
	c.editor = newComposerEditor(postEditorSchema, composerEmojiPaste,
		&richeditor.Plugin{Key: "composer-tag", HandleKeyDown: deleteComposerTag},
		&richeditor.Plugin{Key: "comment-break", HandleKeyDown: c.insertLineBreak})
	c.pictures = newComposerPictures(a, cx, c.submitting.Get)
	cx.Cleanup(onEditorText(c.editor, func(text string) {
		if text != c.text.GetUntracked() {
			c.text.Set(text)
			c.err.Set("")
		}
	}))
	cx.Effect(func() { c.editor.SetEditable(!c.submitting.Get()) })
	return c
}
func (c *composer) insertLineBreak(editor *richeditor.Session, key string) bool {
	if key != "Enter" {
		return false
	}
	state := editor.State()
	return richeditor.SplitBlock(state, func(split *richeditor.Transaction) {
		// A new paragraph has no laid-out caret yet. Reveal it after the
		// commit so the editor scrolls to the new line's measured position.
		tr := state.Tr()
		tr.Transform = split.Transform
		editor.Dispatch(tr)
		c.editorArea.Measure(func(_, _ core.Bounds, _ bool) {
			editor.Dispatch(editor.State().Tr().ScrollIntoView())
		})
	})
}

func (c *composer) clear() {
	c.editor.SetContent(chatEditorSchema.TopNode.CreateAndFill(nil, nil, nil))
	c.pictures.items.Set(nil)
	c.forward.Set(false)
}

func (d *detail) openComposer(parentID, replyTo string) {
	if !d.a.requireLogin() {
		return
	}
	c := d.composer
	if c.parentID != parentID {
		c.clear()
	}
	c.parentID = parentID
	c.replyTo.Set(replyTo)
	c.err.Set("")
	c.isOpen.Set(true)
}

func (c *composer) sheet(d *detail) core.Node {
	var focus composerFocus
	picker := newComposerPicker(d.cx, d.a, func() *richeditor.Session { return c.editor }, &focus)
	emojiPanel := newComposerEmojiPanel(d.cx)
	// The keyboard goes with the sheet, however it closes: a press on the
	// backdrop leaves the field focused otherwise.
	d.cx.Effect(func() {
		if !c.isOpen.Get() {
			c.editor.Blur()
			focus.discard()
			picker.reset()
			emojiPanel.open.Set(false)
			emojiPanel.mounted.Set(false)
		}
	})
	hint := core.NewMemo(d.cx, func() string {
		feed := d.feed.Get()
		to := c.replyTo.Get()
		if to == "" {
			to = feed.Author.Name
		}
		if to != "" && feed.Vote == nil {
			return "回复 @" + to
		}
		return "说点什么…"
	})
	field := core.Dynamic(func(cx *core.Scope) core.Node {
		view := emojiEditorView(c.editor, "内容", hint.Get(), core.Symmetric(8, 4))
		view.AutoFocus = true
		view.Style = core.Style{FlexShrink: core.NoShrink}
		const minimum, maximum core.Points = 82, 168
		contentHeight := editorContentHeight(cx, &view, minimum)
		env := cx.Env()
		limit := core.NewMemo(cx, func() core.Points {
			available := env.Window().Height - max(env.KeyboardHeight(), env.SafeArea().Bottom)
			return max(minimum, min(maximum, available/3))
		})
		height := core.NewMemo(cx, func() core.Points { return min(contentHeight(), limit.Get()) })
		// Keep the scroll viewport at the height the editor can grow to, so
		// revealing the caret doesn't scroll content that will fit as it expands.
		view.StyleFunc = func() core.Style { return core.Style{Height: core.Pt(limit.Get())} }
		previous := minimum
		cx.Effect(func() {
			next := height.Get()
			if next != previous && !env.ReduceMotion() {
				cx.AnimateLayout(core.LayoutAnimation{Update: composerPanelMotion.Layout()})
			}
			previous = next
		})
		view.OnFocus = func() {
			picker.reset()
			focus.discard()
			emojiPanel.setOpen(false)
		}
		return core.View{
			Ref:       &c.editorArea,
			TestID:    "comment-editor",
			Style:     core.Style{FlexShrink: core.NoShrink, Overflow: core.Hidden},
			StyleFunc: func() core.Style { return core.Style{Height: core.Pt(height.Get())} },
			Children:  []core.Node{view},
		}
	})
	toolStyle := core.Style{Width: core.Pt(40), Height: core.Pt(44), CornerRadius: 20, FlexShrink: core.NoShrink,
		AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, Overflow: core.Hidden}
	toolIcon := func(glyph *symbol, name string, action func()) core.View {
		v := tap(name, action, toolStyle, "", icon(glyph, 24, "text-on-surface-variant"))
		v.Disabled = c.submitting.Get
		return v
	}
	emoji := toolIcon(&symbols.Mood, "表情", func() {
		if emojiPanel.open.GetUntracked() {
			emojiPanel.setOpen(false)
			focus.restore()
			return
		}
		picker.reset()
		focus.suspend(d.cx)
		emojiPanel.setOpen(true)
	})
	blur := func() {
		focus.discard()
		picker.reset()
		c.editor.Blur()
		emojiPanel.setOpen(false)
	}
	choose := func(kind composerPickerKind) {
		emojiPanel.setOpen(false)
		emojiPanel.mounted.Set(false)
		picker.open(kind)
	}
	photo := toolIcon(&symbols.Photo, "添加图片", func() { c.pictures.add(blur) })
	photo.Disabled = c.pictures.addDisabled
	mention := toolIcon(&symbols.Mention, "@用户", func() { choose(composerPickerUser) })
	tags := toolIcon(&symbols.Tag, "选择话题", func() { choose(composerPickerTopic) })
	acceptsPictures := func() bool { return d.feed.Get().Vote == nil }
	commentOptions := actionPopup(core.PlaceTop, core.AlignStart, "评论选项",
		menuTrigger{face: core.View{Style: toolStyle, Children: []core.Node{icon(&symbols.Add, 24, "text-on-surface-variant")}}},
		core.Dynamic(func(*core.Scope) core.Node {
			on := c.forward.Get()
			name := "同时转发"
			if on {
				name = "取消同时转发"
			}
			return popupAction(&symbols.Forward, name, func() { c.forward.Set(!on) })
		}))
	panelGap := func() core.Points {
		if d.a.wide() {
			return dialogPadding
		}
		return sheetBottomPadding
	}
	panel := emojiPanel.view(core.Style{Margin: core.Edges{Left: -sheetSidePadding, Right: -sheetSidePadding}},
		panelGap, func() core.Node {
			return d.a.composerEmojiPicker(func(emoji backend.RichSpan) { d.a.insertComposerEmoji(c.editor, emoji, false) })
		})
	closeSheet := func() {
		if !c.submitting.GetUntracked() {
			c.isOpen.Set(false)
		}
	}
	var onBack func() bool
	if d.cx.Env().OS() == core.OSAndroid {
		onBack = func() bool {
			if !emojiPanel.open.GetUntracked() {
				return false
			}
			focus.discard()
			emojiPanel.setOpen(false)
			return true
		}
	}
	sheet := d.a.sheetWithBack(c.isOpen.Get, closeSheet, onBack, "bg-surface-container-low", sheetSidePadding, sheetDragHandle,
		core.Show{When: func() bool { return !acceptsPictures() }, Then: func(*core.Scope) core.Node {
			return label("发表观点", textBody, 500, "text-on-surface")
		}},
		field,
		core.Show{When: acceptsPictures, Then: func(*core.Scope) core.Node { return c.pictures.view(nil, false) }},
		column(core.Style{}, "",
			core.Show{When: func() bool { return c.err.Get() != "" }, Then: func(*core.Scope) core.Node {
				return core.Text{ContentFunc: c.err.Get, MaxLines: 2, Class: "text-error", Style: textStyle(textCaption, 400)}
			}},
			row(core.Style{AlignItems: core.AlignCenter}, "",
				emoji,
				core.Show{When: acceptsPictures, Then: func(*core.Scope) core.Node { return photo }},
				mention, tags,
				core.Show{When: func() bool { return acceptsPictures() && !c.submitting.Get() }, Then: func(*core.Scope) core.Node {
					return commentOptions
				}},
				spacer,
				solidButton("发送", 16, func() bool {
					return !c.submitting.Get() && (strings.TrimSpace(c.text.Get()) != "" ||
						(acceptsPictures() && len(c.pictures.items.Get()) > 0))
				}, d.submitComment)),
			core.Show{When: func() bool { return acceptsPictures() && !emojiPanel.open.Get() }, Then: func(*core.Scope) core.Node {
				return c.quickEmojis(d.a)
			}},
			panel),
	)
	return core.Group{sheet, picker.view()}
}

func (c *composer) quickEmojis(a *App) core.Node {
	_, choices := backend.RichTextFromAPI("[微笑][可爱][流泪][呲牙][惊讶][哈哈哈][受虐滑稽][酷币]")
	buttons := make([]core.Node, 0, len(choices))
	for _, emoji := range choices {
		button := tap(emoji.Text, func() { a.insertComposerEmoji(c.editor, emoji, false) },
			core.Style{Width: core.Pt(40), Height: core.Pt(40), AlignItems: core.AlignCenter,
				JustifyContent: core.JustifyCenter, CornerRadius: 12, FlexShrink: core.NoShrink}, "",
			core.Image{Source: core.Src("asset:emoji/" + emoji.Name + ".png"),
				Style: core.Style{Width: core.Pt(26), Height: core.Pt(26)}})
		button.Disabled = c.submitting.Get
		buttons = append(buttons, button)
	}
	return sideScroll{KeepKeyboard: true, Style: core.Style{Height: core.Pt(40), FlexShrink: core.NoShrink},
		Children: []core.Node{row(core.Style{Gap: 4}, "", buttons...)}}
}

func (d *detail) submitComment() {
	d.composer.editor.Blur()
	if d.feed.GetUntracked().Vote != nil {
		d.submitOpinion()
		return
	}
	d.submitReply()
}

func (d *detail) submitReply() {
	c := d.composer
	c.submitting.Set(true)
	draft := backend.ReplyDraft{FeedID: d.id, ParentID: c.parentID, Message: strings.TrimSpace(c.text.GetUntracked()),
		Images: c.pictures.draft(), Forward: c.forward.GetUntracked()}
	var ctx context.Context
	d.a.cx.Run(func() { ctx = d.a.cx.Context() })
	go func() {
		reply, err := d.a.backend.CreateReply(ctx, draft)
		d.a.cx.Post(func() {
			if d.cx.Disposed() {
				if err != nil {
					d.a.notice("发送失败：" + err.Error())
				} else {
					d.a.notice("回复已发送")
				}
				return
			}
			c.submitting.Set(false)
			if err != nil {
				c.err.Set("发送失败：" + err.Error())
				return
			}
			c.isOpen.Set(false)
			c.clear()
			switch {
			case draft.ParentID == "":
				items := slices.Clone(d.replies.items.GetUntracked())
				index := 0
				for index < len(items) && items[index].Pinned {
					index++
				}
				d.replies.items.Set(slices.Insert(items, index, reply))
				f := d.feed.GetUntracked()
				f.Stats.Comments++
				d.feed.Set(f)
			default:
				if _, ok := d.replies.find(draft.ParentID); ok {
					d.updateReply(draft.ParentID, func(p *backend.Reply) {
						p.Children, p.ChildrenTotal = append(slices.Clone(p.Children), reply), p.ChildrenTotal+1
					})
				}
				if d.thread.GetUntracked() != nil {
					d.nested.reload()
				} else {
					d.a.notice("回复已发送")
				}
			}
		})
	}()
}

// favorites lists the account's folders and whether the post is in each.
type favorites struct {
	d       *detail
	isOpen  *core.Signal[bool]
	folders *pager[backend.Collection]
	changes *core.Signal[map[string]bool]
	saving  *core.Signal[bool]
}

const favoriteFolderHeight core.Points = 64

func (a *App) newFavorites(cx *core.Scope, d *detail) *favorites {
	f := &favorites{
		d: d, isOpen: core.NewSignal(cx, false), saving: core.NewSignal(cx, false),
		changes: core.NewSignalFunc[map[string]bool](cx, nil, nil),
	}
	var cursor backend.ListCursor
	f.folders = newBatchPager(cx, func(page int) func(context.Context) (pageBatch[backend.Collection], error) {
		from := cursor
		if page == 1 {
			from = backend.ListCursor{}
		}
		return func(ctx context.Context) (pageBatch[backend.Collection], error) {
			r, err := a.backend.Collections(ctx, d.id, page, from)
			return pageBatch[backend.Collection]{items: r.Items, hasMore: r.HasMore, apply: func() {
				cursor = r.Cursor
				if len(r.Items) != 0 && f.isOpen.GetUntracked() && !cx.Env().ReduceMotion() {
					cx.AnimateLayout(core.LayoutAnimation{Update: &core.LayoutTransition{
						Curve: core.LayoutEaseOut, Duration: sheetExitDuration,
					}})
				}
			}}, err
		}
	}, func(col backend.Collection) string { return col.ID })
	return f
}

func (f *favorites) open() {
	if !f.d.a.requireLogin() {
		return
	}
	f.changes.Set(make(map[string]bool))
	f.isOpen.Set(true)
	if f.folders.started {
		f.folders.reset()
	}
}

func (f *favorites) sheet() core.Node {
	return f.d.a.bottomSheetWithHeader(f.isOpen.Get, func() {
		if !f.saving.GetUntracked() {
			f.isOpen.Set(false)
		}
	}, label("收藏到", textBody, 500, "text-on-surface"),
		core.Dynamic(func(cx *core.Scope) core.Node {
			folders := pagerList(cx, f.folders, listSpec{
				inSheet: true, noRefresh: true, quietPaging: true, estimatedSize: favoriteFolderHeight,
				empty: "暂无收藏单", emptyHint: "在酷安中创建收藏单后可在这里选择。",
			}, func(cx *core.Scope, get func() backend.Collection, _ core.ListRow) core.Node { return f.folderRow(get) }).list
			folders.Viewport = core.ListViewportParent
			folders.Style = core.Style{}
			folders.Footer = nil
			return column(core.Style{Gap: 8}, "",
				core.Scroll{TestID: "favorite-folders", StyleFunc: func() core.Style {
					return core.Style{MaxHeight: core.Pt(min(4.5*favoriteFolderHeight, cx.Env().Window().Height*0.42))}
				}, Children: []core.Node{folders}},
				row(core.Style{JustifyContent: core.JustifyEnd}, "",
					filledButton("保存", func() bool { return f.isOpen.Get() && len(f.changes.Get()) > 0 && !f.saving.Get() }, f.save)))
		}))
}

func (f *favorites) folderRow(get func() backend.Collection) core.Node {
	checked := func() bool {
		folder := get()
		if next, changed := f.changes.Get()[folder.ID]; changed {
			return next
		}
		return folder.Contains
	}
	button := tap("", func() {
		folder := get()
		changes := maps.Clone(f.changes.GetUntracked())
		if _, changed := changes[folder.ID]; changed {
			delete(changes, folder.ID)
		} else {
			changes[folder.ID] = !folder.Contains
		}
		f.changes.Set(changes)
	}, core.Style{Direction: core.Row, MinHeight: core.Pt(favoriteFolderHeight), Padding: core.Symmetric(8, 8), Gap: 16, AlignItems: core.AlignCenter}, "",
		icon(&symbols.Folder, 24, "text-on-surface-variant"),
		column(fill.Merge(core.Style{Gap: 2}), "",
			core.Text{ContentFunc: func() string { return get().Name }, MaxLines: 1, Class: "text-on-surface", Style: textStyle(textBody, 400)},
			core.Text{ContentFunc: func() string { return formatCount(get().Count) + " 个内容" }, Class: "text-on-surface-variant", Style: textStyle(textCaption, 400)}),
		core.Show{When: checked, Then: func(*core.Scope) core.Node {
			return icon(&symbols.Check, 24, "text-primary")
		}},
	)
	button.Role, button.Checked = core.RoleCheckbox, checked
	button.Disabled = func() bool { return !f.isOpen.Get() || f.saving.Get() }
	button.LabelFunc = func() string { return get().Name }
	return button
}

func (f *favorites) save() {
	var addIDs, removeIDs []string
	changes := f.changes.GetUntracked()
	for _, folder := range f.folders.items.GetUntracked() {
		if selected, changed := changes[folder.ID]; changed {
			if selected {
				addIDs = append(addIDs, folder.ID)
			} else {
				removeIDs = append(removeIDs, folder.ID)
			}
		}
	}
	f.saving.Set(true)
	d := f.d
	background(d.a, func(ctx context.Context) (backend.FavoriteStatus, error) {
		return d.a.backend.SetCollections(ctx, d.id, addIDs, removeIDs)
	}, func(status backend.FavoriteStatus, err error) {
		f.saving.Set(false)
		if err != nil {
			d.a.notice("收藏失败：" + err.Error())
			return
		}
		feed := d.feed.GetUntracked()
		feed.Favorited, feed.Stats.Favorites = status.Favorited, status.Count
		d.feed.Set(feed)
		f.isOpen.Set(false)
	})
}

// withoutPicturePlaceholder drops the "[图片]" a nested reply's text holds
// for its pictures.
func withoutPicturePlaceholder(spans []backend.RichSpan) []backend.RichSpan {
	out := make([]backend.RichSpan, 0, len(spans))
	for _, sp := range spans {
		if sp.Kind == backend.SpanText {
			sp.Text = strings.ReplaceAll(sp.Text, "[图片]", "")
			if sp.Text == "" {
				continue
			}
		}
		out = append(out, sp)
	}
	return out
}

// threadPictures are a nested reply's pictures, small, each opening the
// viewer over all of them.
func (a *App) threadPictures(cx *core.Scope, images []backend.Image) core.Node {
	cells := make([]core.Node, 0, len(images))
	for i, im := range images {
		cells = append(cells, thumbnailButton("查看图片", func() { a.openImages(images, i) },
			core.Style{Width: core.Pt(72), Height: core.Pt(72), CornerRadius: 8}, "bg-surface-container-highest",
			a.picOf(cx, inlineImageURL(im, thumbSmall), core.Cover, "", fillAbs)))
	}
	return row(core.Style{Gap: 6, Wrap: core.Wrap}, "", cells...)
}

// replyText is a comment's text, without the "[图片]" the server writes for
// the pictures it shows.
func replyText(r backend.Reply) string {
	if len(r.Images) == 0 {
		return r.Content
	}
	return strings.TrimSpace(strings.ReplaceAll(r.Content, "[图片]", ""))
}
