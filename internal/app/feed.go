package app

import (
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo/core"

	"app/internal/backend"
)

// A recycled card keeps its text when only its media layout changes.
type feedShape struct {
	kind        backend.PostKind
	title, text bool
}

func cardShape(f backend.Feed) feedShape {
	return feedShape{kind: f.Kind, title: f.Title != "", text: strings.TrimSpace(f.Content) != "" || len(f.Rich) > 0}
}

type mediaShape struct {
	images                                 int
	cover, video, link, vote, fw, bigCover bool
}

func detailMedia(f backend.Feed) mediaShape {
	s := mediaShape{video: f.Video != nil, link: f.Link != nil, fw: f.Forward != nil, bigCover: f.BigCover}
	if f.Kind != backend.PostArticle {
		s.images = len(f.ImagesOutsideBody())
	}
	return s
}

type feedLayout uint8

const (
	feedPlain feedLayout = iota
	feedDivided
	feedGrid
)

// feedCard is a post in a list: author, text and media, then the topic and
// counts. A divider separates it from the next row when requested.
func (a *App) feedCard(cx *core.Scope, get func() backend.Feed, layout feedLayout, badge core.Node) core.Node {
	open := func() { a.openFeed(get()) }
	var cardStyle core.Style
	contentStyle := core.Style{Padding: core.Edges{Top: 16, Right: 16, Bottom: 8, Left: 16}, Gap: 12}
	if layout == feedGrid {
		cardStyle.FlexGrow, contentStyle.FlexGrow = 1, 1
	}
	card := core.View{Class: "bg-background", Style: cardStyle, Children: []core.Node{
		through(column(contentStyle, "",
			a.feedHeader(cx, get, 40, badge, a.feedCardMenu(get)),
			dynamicShape(cx, func() *backend.PurchasePrice { return get().PurchasePrice }, func(_ *core.Scope, price *backend.PurchasePrice) core.Node {
				if price == nil {
					return core.Group{}
				}
				return purchasePriceLine(price)
			}),
			dynamicShape(cx, func() feedShape { return cardShape(get()) },
				func(cx *core.Scope, s feedShape) core.Node { return a.feedBody(cx, get, s, layout) }),
			a.hotReplyPreview(cx, get),
		)),
		a.feedFooter(cx, get),
	}}
	post := pressFeedCard(cx, card, "查看帖子", open)
	if layout != feedDivided {
		return post
	}
	return column(core.Style{}, "", post,
		core.View{Style: core.Style{Height: core.Pt(8)}, Class: "bg-surface-container-low"})
}

func (a *App) feedEntryCard(cx *core.Scope, get func() backend.PageEntry, layout feedLayout) core.Node {
	post := a.feedCard(cx, func() backend.Feed {
		if f := get().Feed; f != nil {
			return *f
		}
		return backend.Feed{}
	}, layout, core.Show{When: func() bool { return get().Pinned }, Then: func(*core.Scope) core.Node {
		return pill(func() string { return "置顶" }, "bg-primary-container text-on-primary-container")
	}})
	activity := core.Show{
		When: func() bool { return get().LikeActivity != nil },
		Then: func(*core.Scope) core.Node {
			message := func() string { return get().LikeActivity.Message }
			button := tap("", func() { a.openInApp(get().LikeActivity.Target) }, core.Style{
				Direction: core.Row, AlignItems: core.AlignCenter, MinHeight: core.Pt(44),
				Gap: 8, Padding: core.Symmetric(8, 16),
			}, "bg-background",
				icon(&symbols.ThumbUp, 18, "text-on-surface-variant"),
				core.Text{ContentFunc: message, Class: "text-on-surface-variant", Style: textStyle(textSecondary, 400).Merge(core.Style{
					FlexGrow: 1, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0),
				})},
				icon(&symbols.ChevronRight, 16, "text-on-surface-variant"),
			)
			button.LabelFunc = message
			return column(core.Style{}, "", button,
				core.View{Class: "bg-outline-variant", Style: core.Style{Height: core.Pt(0.5), Margin: core.Symmetric(0, 16)}})
		},
	}
	return core.Group{activity, post}
}

// hotReplyPreview shows the comment a list sends with a post under its text,
// led by its likes, and opens the post at that comment.
func (a *App) hotReplyPreview(cx *core.Scope, get func() backend.Feed) core.Node {
	has := func() bool { return get().HotReply != nil }
	return core.Show{When: has, Then: func(cx *core.Scope) core.Node {
		reply := func() backend.Reply {
			if r := get().HotReply; r != nil {
				return *r
			}
			return backend.Reply{}
		}
		spans := func() ([]backend.RichSpan, string) {
			r := reply()
			body := r.Rich
			if len(body) == 0 && r.Content != "" {
				body = []backend.RichSpan{{Kind: backend.SpanText, Text: r.Content}}
			}
			lead := []backend.RichSpan{
				{Kind: backend.SpanUser, Text: displayName(r.Author.Name), URL: "/u/" + r.Author.ID},
				{Kind: backend.SpanText, Text: "："},
			}
			return append(lead, body...), ""
		}
		open := func() { a.openFeedReply(get(), reply().ID) }
		// The likes lead the first line as a tag attached in the text, which
		// wraps under them from the box's edge. Middle aligns the tag's center
		// half the x-height above the baseline; the tag rises from there to the
		// middle of the Chinese text, by inkShift on Apple's systems and
		// emojiLift elsewhere, as measured on an iPhone, a Mac and a Pixel 7 Pro.
		// Its own characters sit in the middle of a line as tall as the font,
		// which centers them in their background on these platforms.
		count := func() string { return formatCount(reply().Likes) + "赞" }
		label := pill(count, "bg-primary-container text-on-primary-container")
		label.Style.LineHeight = zoomed(textCaption)
		label.Style.Padding = core.Symmetric(4, 8)
		rise := emojiLift(textSecondary)
		if os := cx.Env().OS(); os == core.OSIOS || os == core.OSMacOS {
			rise = inkShift(cx, textSecondary)
		}
		tag := &core.View{PointerEvents: core.PointerEventsNone,
			Style:    core.Style{Padding: core.Edges{Right: 6, Bottom: 2 * rise}},
			Children: []core.Node{label},
		}
		likes := func() []core.Span {
			if reply().Likes <= 0 {
				return nil
			}
			return []core.Span{{Content: count() + " ", Attachment: tag, Style: core.Style{VerticalAlign: core.VerticalAlignMiddle}}}
		}
		// The box opens the comments; the name and links in the text open their own pages.
		return core.View{Class: "bg-surface-container", Style: core.Style{CornerRadius: 12, Overflow: core.Hidden}, Children: []core.Node{
			tap("查看热评", open, fillAbs, ""),
			through(column(core.Style{Padding: core.Symmetric(10, 12)}, "",
				a.richText(cx, spans, richOptions{size: textSecondary, lineHeight: threadLineHeight, class: "text-on-surface",
					maxLines: 3, press: open, lead: likes}))),
		}}
	}}
}

func pressFeedCard(cx *core.Scope, card core.View, label string, open func()) core.View {
	press := pointing(core.View{Role: core.RoleButton, Label: label, OnPress: func(core.PressEvent) { open() }})
	if cx.Env().OS() == core.OSMacOS {
		// AppKit walks up from decorative children to the nearest pressable view.
		card.Role, card.Label, card.OnPress, card.Style.Cursor = press.Role, press.Label, press.OnPress, press.Style.Cursor
	} else {
		// On Android a pressable ancestor would take presses from its children.
		press.Style = fillAbs.Merge(core.Style{CornerRadius: card.Style.CornerRadius,
			Overflow: core.Hidden, Cursor: press.Style.Cursor})
		press.Android.Ripple = &core.Ripple{}
		card.Children = append([]core.Node{press}, card.Children...)
	}
	return hoverGroup(card, "card", fillAbs)
}

func (a *App) feedFooter(cx *core.Scope, get func() backend.Feed) core.Node {
	topics := dynamicShape(cx, func() [2]bool {
		f := get()
		return [2]bool{f.Target != nil && f.Rating == nil, f.Relation != nil}
	}, func(cx *core.Scope, has [2]bool) core.Node {
		var chips []core.Node
		if has[0] {
			chips = append(chips, a.targetChip(cx, func() *backend.Target { return get().Target }))
		}
		if has[1] {
			relation := func() backend.CardItem {
				if it := get().Relation; it != nil {
					return *it
				}
				return backend.CardItem{}
			}
			chips = append(chips, a.feedChip(cx, func() string { return relation().Title },
				func() string { return relation().Pic }, func() { a.openCardItem(relation()) },
				"bg-secondary-container", "text-on-secondary-container"))
		}
		if len(chips) == 0 {
			return core.Group{}
		}
		return through(row(core.Style{Gap: 6, MaxWidth: core.Pct(100), MinWidth: core.Pt(0)}, "", chips...))
	})
	stats := dynamicShape(cx, func() bool { return get().Vote == nil }, func(cx *core.Scope, show bool) core.Node {
		if !show {
			return core.Group{}
		}
		return a.feedStats(cx, get)
	})
	return through(row(core.Style{
		Padding: core.Edges{Right: 16, Bottom: 8, Left: 16},
		Wrap:    core.Wrap, RowGap: 4, ColumnGap: 12, AlignItems: core.AlignCenter,
	}, "", topics, stats))
}

// targetChip is an assist chip with the logo of the topic or product a post
// is filed under; it opens the feed of that name.
func (a *App) targetChip(cx *core.Scope, get func() *backend.Target) core.Node {
	title := func() string {
		if t := get(); t != nil {
			return t.Title
		}
		return ""
	}
	return a.feedChip(cx, title, func() string {
		if t := get(); t != nil {
			return t.LogoURL
		}
		return ""
	}, func() {
		if t := get(); t != nil {
			a.openTarget(t)
		}
	}, "bg-surface-container-high", "text-on-surface")
}

func (a *App) feedChip(cx *core.Scope, title, logo func() string, open func(), background, foreground string) core.Node {
	chip := tap("", open, core.Style{Direction: core.Row, Height: core.Pt(zoomed(28)), FlexShrink: core.Shrink(1), MinWidth: core.Pt(0),
		Padding: core.Edges{Left: 6, Right: 8}, Gap: 4, AlignItems: core.AlignCenter, CornerRadius: 6}, background,
		dynamicShape(cx, func() bool { return logo() != "" }, func(cx *core.Scope, has bool) core.Node {
			if has {
				return a.clippedPicFrom(cx, logo, 16, 16, 4)
			}
			return icon(&symbols.Tag, 16, foreground)
		}),
		core.Text{ContentFunc: title, MaxLines: 1, Class: foreground,
			Style: textStyle(textCaption, 500).Merge(core.Style{FlexShrink: core.Shrink(1), MinWidth: core.Pt(0)})})
	chip.LabelFunc = title
	return chip
}

// feedHeader is a post's author row; menu, when set, ends it.
func (a *App) feedHeader(cx *core.Scope, get func() backend.Feed, size core.Points, badge, menu core.Node) core.Node {
	author := func() backend.Author { return get().Author }
	meta := func() string { return feedMeta(get()) }
	return through(row(core.Style{Gap: 12, AlignItems: core.AlignCenter}, "",
		// The avatar and the name open the author as one; the room beside them
		// is the card's.
		link("作者主页", func() { a.openUser(author()) }, core.Style{Direction: core.Row, AutoMargin: core.SideRight, Gap: 12, AlignItems: core.AlignCenter, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0)},
			a.avatar(cx, author, size),
			column(core.Style{Gap: 2, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0)}, "",
				authorName(cx, author, textBody),
				core.Text{ContentFunc: meta, MaxLines: 1, Class: "text-on-surface-variant", Style: textStyle(textCaption, 400)},
			)),
		badge,
		feedBadges(cx, get),
		menu,
	))
}

// feedBadges marks a post private and names its kind, but for plain posts
// and ratings, which head their text with their own tags.
func feedBadges(cx *core.Scope, get func() backend.Feed) core.Node {
	return core.Group{
		core.Show{When: func() bool { return get().Private }, Then: func(*core.Scope) core.Node {
			return pill(func() string { return "私密" }, "bg-surface-container-highest text-on-surface-variant")
		}},
		dynamicShape(cx, func() backend.PostKind { return get().Kind }, func(cx *core.Scope, kind backend.PostKind) core.Node {
			switch kind {
			case backend.PostText, backend.PostRating:
				return core.Group{}
			case backend.PostQuestion:
				return pill(kind.Label, "bg-primary-container text-on-primary-container")
			case backend.PostAnswer:
				return pill(kind.Label, "bg-tertiary-container text-on-tertiary-container")
			default:
				return tonalPill(kind.Label)
			}
		}),
	}
}

// feedMeta is the line under a post's author: when or why it shows, the
// device and place it was posted from, and whether it was edited.
func feedMeta(f backend.Feed) string {
	// A list that says why it shows the post says so in place of the time.
	when := f.Source
	if when == "" {
		when = formatTime(time.Now(), f.PublishedAt)
	}
	edited := ""
	if f.Edited {
		edited = "已编辑"
	}
	return joinNonEmpty([]string{when, f.Device, f.Location, edited}, "  ")
}

// avatar is a user's picture in a circle, or a gray disc without one.
func (a *App) avatar(cx *core.Scope, get func() backend.Author, size core.Points) core.Node {
	return a.pic(cx, func() string { return get().AvatarURL }, core.Cover, "bg-surface-container-highest", core.Style{Width: core.Pt(size), Height: core.Pt(size), CornerRadius: size / 2, Overflow: core.Hidden, FlexShrink: core.NoShrink})
}

func authorName(cx *core.Scope, get func() backend.Author, size core.Points) core.View {
	return core.View{Style: core.Style{Direction: core.Row, Gap: 4, AlignItems: core.AlignCenter}, Children: []core.Node{
		core.Text{ContentFunc: func() string { return displayName(get().Name) }, MaxLines: 1, Class: "text-on-surface",
			Style: func() core.Style { s := textStyle(size, 500); s.FlexShrink = core.Shrink(1); return s }()},
		dynamicShape(cx, func() bool { return get().Verified }, func(cx *core.Scope, verified bool) core.Node {
			if verified {
				return icon(&symbols.Verified, size, "text-primary")
			}
			return core.Group{}
		}),
	}}
}

// tonalPill is a small secondary-container label such as a level badge.
func tonalPill(text func() string) core.Node {
	return pill(text, "bg-secondary-container text-on-secondary-container")
}

// pill is a small label on a container of class's colors, its text centered
// by its line height as on every platform's font.
func pill(text func() string, class string) core.Text {
	return core.Text{ContentFunc: text, MaxLines: 1, Class: class,
		Style: func() core.Style {
			s := textStyle(textCaption, 500)
			s.Padding = core.Symmetric(2, 8)
			s.CornerRadius = 8
			s.FlexShrink = core.NoShrink
			return s
		}(), PointerEvents: core.PointerEventsNone}
}

// feedBody arranges the text and media of a card by post kind.
func (a *App) feedBody(cx *core.Scope, get func() backend.Feed, s feedShape, layout feedLayout) core.Node {
	title := func() core.Node {
		if !s.title {
			return core.Group{}
		}
		return core.Text{ContentFunc: func() string { return get().Title }, MaxLines: 2, Class: "text-on-surface",
			Style: textStyle(textBody, 600), PointerEvents: core.PointerEventsNone}
	}
	media := func(allowCover bool) core.Node {
		return dynamicShape(cx, func() mediaShape {
			f := get()
			if allowCover && f.Cover != nil {
				return mediaShape{cover: true}
			}
			if s.kind == backend.PostArticle {
				return mediaShape{images: min(len(f.Images), 1)}
			}
			// Grid slots rebind independently. Only the switch between
			// no image, a single image and a grid changes the layout.
			return mediaShape{images: min(len(f.Images), 2), video: f.Video != nil,
				link: f.Link != nil, vote: f.Vote != nil, fw: f.Forward != nil}
		}, func(cx *core.Scope, m mediaShape) core.Node {
			if m.cover {
				return a.coverImage(cx, get, s.kind)
			}
			if s.kind == backend.PostArticle {
				if m.images == 0 {
					return core.Group{}
				}
				return a.imageGrid(cx, func() []backend.Image { return get().Images }, 3, 3)
			}
			return a.feedMedia(cx, get, m, false)
		})
	}
	switch s.kind {
	case backend.PostArticle:
		return through(column(core.Style{Gap: 12}, "", title(), a.feedContent(cx, get, s, 3), media(true)))
	case backend.PostQuestion:
		return through(column(core.Style{Gap: 12}, "", title(), a.feedContent(cx, get, s, 3), core.Text{
			ContentFunc: func() string {
				f := get()
				return joinNonEmpty([]string{countLabel(f.Answers, "个回答"), countLabel(f.Followers, "人关注")}, "  ")
			},
			Class: "text-on-surface-variant", Style: textStyle(textCaption, 400), PointerEvents: core.PointerEventsNone}))
	case backend.PostAnswer:
		return through(column(core.Style{Gap: 12}, "", core.Dynamic(func(cx *core.Scope) core.Node {
			if !s.title {
				return core.Group{}
			}
			return column(core.Style{Padding: core.Symmetric(10, 12), CornerRadius: 8, PointerEvents: core.PointerEventsNone}, "bg-surface-container-high",
				core.Text{ContentFunc: func() string { return get().Title }, MaxLines: 2, Class: "text-on-surface", Style: textStyle(textSecondary, 600)})
		}), a.feedContent(cx, get, s, 5), media(false)))
	case backend.PostRating:
		target := dynamicShape(cx, func() *backend.Target { return get().Target }, func(cx *core.Scope, t *backend.Target) core.Node {
			if t == nil {
				return core.Group{}
			}
			box := a.ratingTarget(cx, t, false)
			if layout == feedGrid {
				box.Style.AutoMargin = core.SideTop
			}
			return box
		})
		style := core.Style{Gap: 12}
		if layout == feedGrid {
			style.FlexGrow = 1
		}
		return through(column(style, "", a.ratingSummary(cx, get), media(false), target))
	case backend.PostVideo, backend.PostVote:
		return through(column(core.Style{Gap: 12}, "", title(), a.feedContent(cx, get, s, 3), media(false)))
	}
	price := dynamicShape(cx, func() bool { return get().Price != "" }, func(cx *core.Scope, has bool) core.Node {
		if !has {
			return core.Group{}
		}
		return core.Text{ContentFunc: func() string { return get().Price }, Class: "text-error",
			Style: textStyle(textBody, 600), PointerEvents: core.PointerEventsNone}
	})
	return through(column(core.Style{Gap: 12}, "", title(), price, a.feedContent(cx, get, s, 6), media(true)))
}

func countLabel(n int, unit string) string {
	if n <= 0 {
		return ""
	}
	return formatCount(n) + " " + unit
}

// feedContent shows the text of a post, cut to lines, with the link that
// opens the rest.
func (a *App) feedContent(cx *core.Scope, get func() backend.Feed, s feedShape, lines int) core.Node {
	if !s.text {
		return core.Group{}
	}
	text := a.richText(cx, func() ([]backend.RichSpan, string) { return feedPreviewSpans(get()), "" },
		richOptions{size: textBody, lineHeight: feedLineHeight, class: "text-on-surface", maxLines: lines, press: func() { a.openFeed(get()) }})
	more := core.Show{
		When: func() bool { return feedPreviewNeedsMore(get(), lines) },
		Then: func(*core.Scope) core.Node {
			return link("查看更多", func() { a.openFeed(get()) }, core.Style{AlignSelf: core.AlignStart},
				label("查看更多", textSecondary, 500, "text-primary"))
		},
	}
	return through(column(core.Style{Gap: 4}, "", text, more))
}

var feedPreviewURL = regexp.MustCompile(`(?i)https?://` + postWebAddress)

func feedPreviewSpans(f backend.Feed) []backend.RichSpan {
	spans := f.Rich
	if len(spans) == 0 {
		spans = []backend.RichSpan{{Text: f.Content}}
	}
	// Most posts have already been split into spans by the backend.
	if !slices.ContainsFunc(spans, func(sp backend.RichSpan) bool {
		return sp.Kind == backend.SpanLink || sp.Kind == backend.SpanText && strings.Contains(sp.Text, "://")
	}) {
		return spans
	}
	var preview []backend.RichSpan
	for _, sp := range spans {
		switch sp.Kind {
		case backend.SpanLink:
			if u, err := url.Parse(sp.Text); err == nil && u.Host != "" && !backend.IsCoolapkHost(u.Hostname()) {
				sp.Text = "查看链接"
			}
		case backend.SpanText:
			start := 0
			for _, m := range feedPreviewURL.FindAllStringIndex(sp.Text, -1) {
				raw := strings.TrimRight(sp.Text[m[0]:m[1]], ".,;!?)")
				if u, err := url.Parse(raw); err == nil && !backend.IsCoolapkHost(u.Hostname()) {
					preview = append(preview, backend.RichSpan{Text: sp.Text[start:m[0]]}, backend.RichSpan{Kind: backend.SpanLink, Text: "查看链接", URL: raw})
					start = m[0] + len(raw)
				}
			}
			sp.Text = sp.Text[start:]
		}
		preview = append(preview, sp)
	}
	return preview
}

func feedPreviewNeedsMore(f backend.Feed, lines int) bool {
	s := f.Content
	if len(f.Rich) != 0 || strings.Contains(s, "://") {
		var text strings.Builder
		for _, sp := range feedPreviewSpans(f) {
			text.WriteString(sp.Text)
		}
		s = text.String()
	}
	s = strings.TrimSpace(s)
	return feedTextNeedsMore(s, lines) || strings.Count(s, "\n") >= lines
}

const articleCoverRatio = 20.0 / 9

func (a *App) coverImage(cx *core.Scope, get func() backend.Feed, kind backend.PostKind) core.Node {
	ratio, fit := float32(16.0/9), core.Cover
	if kind == backend.PostArticle {
		ratio, fit = articleCoverRatio, core.Contain
	}
	image := a.pic(cx, func() string {
		if c := get().Cover; c != nil {
			return inlineImageURL(*c, thumbSmall)
		}
		return ""
	}, fit, "", fillAbs)
	return core.View{
		Class: "bg-surface-container-highest", PointerEvents: core.PointerEventsNone,
		Style:    core.Style{Width: core.Pct(100), AspectRatio: ratio, CornerRadius: 12, Overflow: core.Hidden},
		Children: []core.Node{image},
	}
}

// feedMedia shows a post's video, images, link, vote preview and repost.
func (a *App) feedMedia(cx *core.Scope, get func() backend.Feed, s mediaShape, detail bool) core.Node {
	var kids []core.Node
	// A card opens its post from the media that has no page of its own.
	var open func()
	if !detail {
		open = func() { a.openFeed(get()) }
	}
	switch {
	case s.video && !detail:
		kids = append(kids, a.videoCardPreview(cx, get, open))
	case s.video:
		kids = append(kids, dynamicShape(cx, func() string { return get().ID }, func(cx *core.Scope, id string) core.Node {
			return a.inlineVideo(cx, id, func() *backend.Video { return get().Video })
		}))
	case s.images > 0:
		pictures := a.pictures(func() []backend.Image { return get().Images })
		if detail {
			pictures = a.detailPictures(cx, get)
		}
		if detail && s.bigCover {
			kids = append(kids, dynamicShape(cx, func() string { return get().ID }, func(cx *core.Scope, _ string) core.Node {
				// Detail text is inset 16dp; picture pages reach the pane edges.
				return core.View{Style: core.Style{Margin: core.Edges{Left: -16, Right: -16}}, Children: []core.Node{
					a.bigCoverImages(cx, pictures, s.images)}}
			}))
		} else {
			kids = append(kids, a.imageSet(cx, pictures, s.images, detail))
		}
	}
	if s.link {
		kids = append(kids, a.linkCard(cx, func() *backend.Link { return get().Link }, detail, open))
	}
	if s.vote {
		kids = append(kids, votePreview(cx, func() *backend.Vote { return get().Vote }, open))
	}
	if s.fw {
		card := a.forwardCard
		if core.Untracked(cx, get).Kind == backend.PostComment {
			card = a.quotedPost
		}
		kids = append(kids, card(cx, func() *backend.Forward { return get().Forward }))
	}
	if len(kids) == 1 {
		return kids[0]
	}
	return through(column(core.Style{Gap: 12}, "", kids...))
}

type pictureList struct {
	get  func() []backend.Image
	open func(int)
}

func (a *App) pictures(get func() []backend.Image) pictureList {
	return pictureList{get, func(i int) { a.openImages(get(), i) }}
}

func (a *App) detailPictures(cx *core.Scope, get func() backend.Feed) pictureList {
	images := core.NewMemoFunc(cx, func() []backend.Image { return get().ImagesOutsideBody() }, nil)
	return pictureList{images.Get, func(i int) {
		f := get()
		if f.Kind == backend.PostRating {
			a.openGalleryImage(f.Images, images.Get()[i].URL)
		} else {
			a.openImages(f.Images, i)
		}
	}}
}

func (a *App) openGalleryImage(gallery []backend.Image, url string) {
	index := slices.IndexFunc(gallery, func(im backend.Image) bool { return im.URL == url })
	a.openImages(gallery, index)
}

// imageSet lays out one image at its ratio, and several as squares three to
// a row.
func (a *App) imageSet(cx *core.Scope, pictures pictureList, n int, detail bool) core.Node {
	if n == 1 {
		return a.singleImage(cx, func() backend.Image { return pictures.get()[0] }, detail, func() { pictures.open(0) })
	}
	grid := a.pictureGrid(cx, pictures, 0, postGridColumns)
	if !detail {
		return grid
	}
	// In a wide pane a post's grid stops growing past phone-sized squares,
	// centered as a single picture is.
	return core.View{PointerEvents: core.PointerEventsBoxNone,
		Style: core.Style{Width: core.Pct(100), MaxWidth: core.Pt(postPicturesWidth), AlignSelf: core.AlignCenter}, Children: []core.Node{grid}}
}

const postGridColumns = 3

// postPicturesWidth is the widest a post's grid of pictures grows.
const postPicturesWidth core.Points = 540

// imageGrid shows square crops, which Coolapk serves at 480px.
func (a *App) imageGrid(cx *core.Scope, get func() []backend.Image, limit, cols int) core.Node {
	return a.pictureGrid(cx, a.pictures(get), limit, cols)
}

func (a *App) pictureGrid(cx *core.Scope, pictures pictureList, limit, cols int) core.Node {
	type slot struct {
		index int
		image backend.Image
	}
	cells := core.Each(func() []slot {
		images := pictures.get()
		if limit > 0 && len(images) > limit {
			images = images[:limit]
		}
		slots := make([]slot, len(images))
		for i, im := range images {
			slots[i] = slot{i, im}
		}
		return slots
	}, func(s slot) int { return s.index }, func(cx *core.Scope, current func() slot, _ func() int) core.Node {
		i := current().index
		image := func() backend.Image { return current().image }
		return thumbnailButton(fmt.Sprintf("查看第 %d 张图片", i+1), func() { pictures.open(i) },
			core.Style{AspectRatio: 1, CornerRadius: 8}, "",
			a.pic(cx, func() string { return inlineImageURL(image(), thumbSquare) }, core.Cover, "bg-surface-container-highest", fillAbs),
			a.thumbnailBadges(image))
	})
	return core.View{PointerEvents: core.PointerEventsBoxNone, Children: []core.Node{cells}, Style: core.Style{
		Display: core.DisplayGrid, GridTemplateColumns: core.GridTracks(fmt.Sprintf("repeat(%d, 1fr)", cols)), Gap: 4}}
}

func thumbnailButton(label string, open func(), style core.Style, class string, children ...core.Node) core.View {
	button := tap(label, open, style, class, children...)
	button.Android.Ripple.Foreground = true
	return button
}

// longImageRatio is the narrowest a single picture's frame goes: 9:22, as
// the official clients cap it. A taller picture fills a frame of that ratio
// from its top and is marked 长图.
const longImageRatio = 9.0 / 22

// singleImage shows the one picture of a post in the middle of the card, at
// the sizes of the official clients: a wide one 2/3 of the width tall (and no
// wider than the card), a square or a portrait up to 3:2 two thirds wide, and
// a taller portrait one third wide, up to 22:9 tall.
func (a *App) singleImage(cx *core.Scope, get func() backend.Image, detail bool, open func()) core.Node {
	return core.View{Style: core.Style{AlignSelf: core.AlignCenter}, PointerEvents: core.PointerEventsBoxNone,
		StyleFunc: func() core.Style { return singleImageFrame(get()) },
		Children:  []core.Node{a.pictureButton(cx, get, pictureSize(detail), open)},
	}
}

func singleImageFrame(im backend.Image) core.Style {
	ratio := max(mediaRatio(im, 4.0/3, 0, 1e6), longImageRatio)
	var width float32
	switch {
	case ratio > 1:
		width = min(100, 200*ratio/3)
	case ratio > 2.0/3:
		width = 200.0 / 3
	default:
		width = 100.0 / 3
	}
	return core.Style{Width: core.Pct(width), AspectRatio: ratio}
}

// pictureButton fills its frame with a picture in a rounded button. A
// picture taller than longImageRatio shows its top, as the small variant
// the server cuts at that ratio, and is marked 长图.
func (a *App) pictureButton(cx *core.Scope, get func() backend.Image, size string, open func()) core.Node {
	return thumbnailButton("查看图片", open, fillAbs.Merge(core.Style{CornerRadius: 12}), "bg-surface-container-highest",
		a.pic(cx, func() string {
			if isLongPhoto(get()) {
				return inlineImageURL(get(), thumbSmall)
			}
			return inlineImageURL(get(), size)
		}, core.Cover, "", fillAbs),
		a.thumbnailBadges(get),
	)
}

func (a *App) videoCover(cx *core.Scope, get func() *backend.Video, action string, onPress func()) core.Node {
	cover := func() string {
		if v := get(); v != nil && v.CoverURL != "" {
			return thumbURL(backend.Image{URL: v.CoverURL}, thumbSmall)
		}
		return ""
	}
	return tap(action, onPress, fillAbs, "bg-surface-container-highest",
		a.pic(cx, cover, core.Cover, "", fillAbs),
		core.View{Class: "bg-black/50", Style: core.Style{Position: core.Absolute, Width: core.Pt(56), Height: core.Pt(56), CornerRadius: 28,
			Top: core.Pct(50), Left: core.Pct(50), Margin: core.Edges{Top: -28, Left: -28}, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter},
			Children: []core.Node{icon(&symbols.PlayArrow, 32, "text-white")}},
		dynamicShape(cx, func() bool { v := get(); return v != nil && v.Duration > 0 }, func(cx *core.Scope, timed bool) core.Node {
			if !timed {
				return core.Group{}
			}
			return core.Text{ContentFunc: func() string {
				if v := get(); v != nil {
					return formatDuration(v.Duration)
				}
				return ""
			}, Class: "bg-black/60 text-white", Style: func() core.Style {
				s := textStyle(textCaption, 400)
				s.Position, s.Right, s.Bottom = core.Absolute, core.Pt(8), core.Pt(8)
				s.Padding, s.CornerRadius = core.Symmetric(2, 8), 8
				return s
			}()}
		}),
	)
}

// formatDuration is a length as 3:05 or 1:02:03.
func formatDuration(d time.Duration) string {
	s := int(d.Round(time.Second) / time.Second)
	if s >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", s/3600, s/60%60, s%60)
	}
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

func (a *App) linkCard(cx *core.Scope, get func() *backend.Link, detail bool, card func()) core.Node {
	link := func() backend.Link {
		if l := get(); l != nil {
			return *l
		}
		return backend.Link{}
	}
	lead := dynamicShape(cx, func() bool { return link().CoverURL != "" }, func(cx *core.Scope, cover bool) core.Node {
		if !cover {
			return core.View{Class: "bg-primary-container", Style: core.Style{Width: core.Pt(32), Height: core.Pt(32), CornerRadius: 16, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, FlexShrink: core.NoShrink},
				Children: []core.Node{icon(&symbols.Link, 18, "text-on-primary-container")}}
		}
		return a.clippedPicFrom(cx, func() string {
			return thumbURL(backend.Image{URL: link().CoverURL}, thumbSquare)
		}, 40, 40, 8)
	})
	lines := 1
	if detail {
		lines = 2
	}
	subtitle := core.NewMemo(cx, func() string {
		l := link()
		if l.Subtitle != "" || !detail {
			return l.Subtitle
		}
		u, err := url.Parse(l.URL)
		if err != nil {
			return ""
		}
		return strings.TrimPrefix(u.Hostname(), "www.")
	})
	words := column(fill.Merge(core.Style{Gap: 2, MinWidth: core.Pt(0)}), "",
		core.Text{ContentFunc: func() string { return link().Title }, MaxLines: lines, Class: "text-on-surface", Style: textStyle(textSecondary, 500)},
		dynamicShape(cx, func() bool { return subtitle.Get() != "" }, func(cx *core.Scope, has bool) core.Node {
			if !has {
				return core.Group{}
			}
			return core.Text{ContentFunc: subtitle.Get, MaxLines: 1, Class: "text-on-surface-variant", Style: textStyle(textCaption, 400)}
		}))
	style := core.Style{Direction: core.Row, Padding: core.Edges{Top: 8, Right: 12, Bottom: 8, Left: 8}, Gap: 10, AlignItems: core.AlignCenter, CornerRadius: 24, Overflow: core.Hidden}
	onPress := func() {
		if !detail {
			if card != nil {
				card()
			}
			return
		}
		a.openURL(link().URL)
	}
	return tap("链接", onPress, style, "bg-surface-container-high", lead, words, icon(&symbols.ChevronRight, 20, "text-on-surface-variant"))
}

// quotedPost is the post a comment is on, a line or two under the comment.
func (a *App) quotedPost(cx *core.Scope, get func() *backend.Forward) core.Node {
	type shape struct{ picture, text bool }
	fw := func() backend.Forward {
		if f := get(); f != nil {
			return *f
		}
		return backend.Forward{}
	}
	return dynamicShape(cx, func() shape {
		f := fw()
		return shape{len(f.Images) > 0, f.Content != "" || len(f.Rich) > 0}
	}, func(cx *core.Scope, s shape) core.Node {
		open := func() { a.push(routeFeed, fw().ID) }
		words := []core.Node{core.Text{ContentFunc: func() string { return "@" + displayName(fw().Author.Name) }, MaxLines: 1,
			Class: "text-on-surface", Style: textStyle(textSecondary, 500), PointerEvents: core.PointerEventsNone}}
		if s.text {
			words = append(words, a.richText(cx, func() ([]backend.RichSpan, string) { f := fw(); return f.Rich, f.Content },
				richOptions{size: textSecondary, class: "text-on-surface-variant", maxLines: 2, press: open}))
		}
		var kids []core.Node
		if s.picture {
			pic := a.clippedPicFrom(cx, func() string {
				if f := fw(); len(f.Images) > 0 {
					return thumbURL(f.Images[0], thumbSquare)
				}
				return ""
			}, 48, 48, 8)
			pic.PointerEvents = core.PointerEventsNone
			kids = append(kids, pic)
		}
		kids = append(kids, through(column(fill.Merge(core.Style{Gap: 2, MinWidth: core.Pt(0)}), "", words...)))
		return pressFeedCard(cx, core.View{Class: "bg-surface-container-high",
			Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Padding: core.Symmetric(8, 12), Gap: 10, CornerRadius: 12}, Children: kids}, "查看原帖", open)
	})
}

func (a *App) forwardCard(cx *core.Scope, get func() *backend.Forward) core.Node {
	type shape struct {
		images int
		linked bool
	}
	fw := func() backend.Forward {
		if f := get(); f != nil {
			return *f
		}
		return backend.Forward{}
	}
	return dynamicShape(cx, func() shape {
		f := fw()
		return shape{len(f.Images), f.ID != ""}
	}, func(cx *core.Scope, s shape) core.Node {
		var open func()
		if s.linked {
			open = func() { a.push(routeFeed, fw().ID) }
		}
		kids := []core.Node{
			link("作者主页", func() { a.openUser(fw().Author) }, core.Style{AlignSelf: core.AlignStart},
				core.Text{ContentFunc: func() string { return "@" + displayName(fw().Author.Name) }, MaxLines: 1, Class: "text-primary", Style: textStyle(textSecondary, 500)}),
			a.richText(cx, func() ([]backend.RichSpan, string) { f := fw(); return f.Rich, f.Content }, richOptions{size: textSecondary, class: "text-on-surface", maxLines: 4, press: open}),
		}
		if s.images > 0 {
			kids = append(kids, a.imageGrid(cx, func() []backend.Image { return fw().Images }, s.images, 3))
		}
		card := core.View{Class: "bg-surface-container-high", Style: core.Style{Padding: core.All(12), Gap: 8, CornerRadius: 12}, Children: kids}
		if open == nil {
			return through(card)
		}
		return pressFeedCard(cx, card, "查看原帖", open)
	})
}

// feedStats shows a card's counts as its like, comment and share buttons.
func (a *App) feedStats(cx *core.Scope, get func() backend.Feed) core.Node {
	style := core.Style{MinHeight: core.Pt(40), Margin: core.Symmetric(-4, 0), Padding: core.Symmetric(0, 8), CornerRadius: 20,
		Direction: core.Row, Gap: 6, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, FlexShrink: core.NoShrink}
	if hoverable {
		style.Hover = &core.Style{}
	}
	button := func(glyph *symbol, class, name string, n func() int, press func()) core.Node {
		v := tap(name, press, style, class,
			icon(glyph, 20, class),
			core.Text{ContentFunc: func() string { return formatCount(n()) }, Style: textStyle(textSecondary, 400)})
		if hoverable {
			// Read here, a theme change restyles the button under the pointer
			// instead of rebuilding it, which would drop its hover.
			v.StyleFunc = func() core.Style {
				palette := cx.Palette()
				ink, _ := palette.Color("on-surface")
				return core.Style{Hover: &core.Style{Background: ink.Faded(hoverOpacity())}}
			}
		}
		return v
	}
	like := dynamicShape(cx, func() bool { return get().Liked }, func(_ *core.Scope, liked bool) core.Node {
		glyph, class, name := &symbols.FavoriteOutline, "text-on-surface-variant", "点赞"
		if liked {
			glyph, class, name = &symbols.Favorite, "text-primary", "取消点赞"
		}
		return button(glyph, class, name, func() int { return get().Stats.Likes }, func() { a.toggleCardLike(get()) })
	})
	return core.View{TestID: "feed-counts",
		Style: core.Style{Direction: core.Row, AutoMargin: core.SideLeft, Margin: core.Edges{Right: -8},
			MaxWidth: core.Pct(100), Wrap: core.Wrap, JustifyContent: core.JustifyEnd, RowGap: 8, AlignItems: core.AlignCenter, FlexShrink: core.NoShrink},
		Children: []core.Node{
			like,
			button(&symbols.Comment, "text-on-surface-variant", "查看评论", func() int { return get().Stats.Comments }, func() { a.openFeedComments(get()) }),
			// A comment has no page of its own to share.
			core.Show{When: func() bool { return get().ReplyID == "" }, Then: func(*core.Scope) core.Node {
				return button(&symbols.Share, "text-on-surface-variant", "分享帖子", func() int { return get().Stats.Forwards }, func() { a.shareFeed(get()) })
			}},
		}}
}

// pictureSize is the variant of a picture shown in a list or on a post page.
func pictureSize(detail bool) string {
	if detail {
		return thumbMedium
	}
	return thumbSmall
}
