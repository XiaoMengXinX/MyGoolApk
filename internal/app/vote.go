package app

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo/core"

	"app/internal/backend"
)

func (d *detail) votePage(cx *core.Scope) core.Node {
	a, get := d.a, d.feed.Get
	title := func() string { return get().Vote.Title }
	author := func() backend.Author { return get().Author }
	header := column(core.Style{Padding: core.All(16), Gap: 14}, "bg-background",
		labelFunc(title, textTitle, 600, "text-on-surface"),
		row(core.Style{Gap: 8, AlignItems: core.AlignCenter}, "",
			link("作者主页", func() { a.openUser(author()) }, core.Style{Direction: core.Row, Gap: 8, AlignItems: core.AlignCenter, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0)},
				a.avatar(cx, author, 24), authorName(cx, author, textSecondary)),
			spacer, labelFunc(func() string { return formatTimeNow(get().PublishedAt) }, textCaption, 400, "text-on-surface-variant")),
		core.Show{When: func() bool { f := get(); return f.Content != "" || len(f.Rich) > 0 }, Then: func(cx *core.Scope) core.Node {
			return a.feedRich(cx, get, richOptions{size: textBody, lineHeight: feedLineHeight, class: "text-on-surface", selectable: true})
		}},
		dynamicShape(cx, func() int { return len(get().Images) }, func(cx *core.Scope, n int) core.Node {
			if n == 0 {
				return core.Group{}
			}
			return a.imageSet(cx, func() []backend.Image { return get().Images }, n, true)
		}),
		voteCard(cx, func() *backend.Vote { return get().Vote }, nil, d),
	)
	return dynamicShape(cx, func() bool { return get().Vote.Versus }, func(cx *core.Scope, versus bool) core.Node {
		var headings core.Node
		if versus {
			headings = row(core.Style{Gap: 8, Padding: core.All(12)}, "bg-surface-container-low",
				opinionHeading("正方观点", voteSideColor(get().Vote.Options[0], 0)),
				opinionHeading("反方观点", voteSideColor(get().Vote.Options[1], 1)))
		}
		p := d.replies
		spec := listSpec{pushed: true, empty: "暂无观点", bottom: 16, onRefresh: d.refresh, manualStart: true,
			header: column(core.Style{}, "", header, headings)}
		return pagerRows(cx, p, func(items []backend.Reply) []opinionPair {
			rows := opinionRows(get().Vote, items)
			if versus && len(rows) == 0 && p.loaded.Get() && p.err.Get() == "" {
				return []opinionPair{{}}
			}
			return rows
		}, opinionPair.key, spec, func(cx *core.Scope, pair func() opinionPair, r core.ListRow) core.Node {
			kids := make([]core.Node, 2)
			for side := range kids {
				getOpinion := func() *backend.Feed { return pair()[side] }
				cell := dynamicShape(cx, func() bool { return getOpinion() != nil }, func(cx *core.Scope, present bool) core.Node {
					if present {
						var tint uint32
						if versus {
							tint = voteSideColor(get().Vote.Options[side], side)
						}
						return d.opinionCard(cx, func() backend.Feed { return *getOpinion() }, tint)
					}
					if versus && r.Index() == 0 {
						name := [2]string{"暂无正方观点", "暂无反方观点"}[side]
						return column(core.Style{MinHeight: core.Pt(96), CornerRadius: 12, BorderWidth: 1,
							BorderColor: core.RGBA(voteSideColor(get().Vote.Options[side], side), .3), AlignItems: core.AlignCenter,
							JustifyContent: core.JustifyCenter}, "", label(name, textSecondary, 400, "text-on-surface-variant"))
					}
					return core.Group{}
				})
				kids[side] = column(fill, "", cell)
			}
			return row(core.Style{Padding: core.Edges{Left: 12, Right: 12, Top: 8}, Gap: 8, AlignItems: core.AlignStart},
				"bg-surface-container-low", kids...)
		})
	})
}

type opinionPair [2]*backend.Feed

func (pair opinionPair) key() string {
	var ids [2]string
	for i, opinion := range pair {
		if opinion != nil {
			ids[i] = opinion.ID
		}
	}
	return ids[0] + ":" + ids[1]
}

func opinionRows(v *backend.Vote, items []backend.Reply) []opinionPair {
	var rows []opinionPair
	if !v.Versus {
		for i, item := range items {
			if i%2 == 0 {
				rows = append(rows, opinionPair{})
			}
			rows[i/2][i%2] = item.Opinion
		}
		return rows
	}
	for side, option := range v.Options {
		i := 0
		for _, item := range items {
			if !slices.Contains(item.Opinion.VoteChoiceIDs, option.ID) {
				continue
			}
			if i == len(rows) {
				rows = append(rows, opinionPair{})
			}
			rows[i][side] = item.Opinion
			i++
		}
	}
	return rows
}

func opinionHeading(text string, tint uint32) core.Node {
	return column(fill.Merge(core.Style{AlignItems: core.AlignCenter, Padding: core.Symmetric(4, 0),
		CornerRadius: 8, Background: core.RGBA(tint, .12)}), "", label(text, textSecondary, 500, "text-on-surface"))
}

func (d *detail) opinionCard(cx *core.Scope, get func() backend.Feed, tint uint32) core.Node {
	a := d.a
	open := func() { a.openFeed(get()) }
	author := func() backend.Author { return get().Author }
	style := core.Style{Padding: core.All(8), Gap: 8, MinHeight: core.Pt(132), CornerRadius: 12, Overflow: core.Hidden}
	if tint != 0 {
		style.Background = core.RGBA(tint, .12)
	}
	children := []core.Node{
		link("作者主页", func() { a.openUser(author()) }, core.Style{Direction: core.Row, Gap: 6, AlignItems: core.AlignCenter, AlignSelf: core.AlignStart},
			a.avatar(cx, author, 20), authorName(cx, author, textCaption)),
		a.feedRich(cx, get, richOptions{size: textSecondary, class: "text-on-surface", maxLines: 4, press: open}),
		core.Show{When: func() bool { return len(get().Images) > 0 }, Then: func(cx *core.Scope) core.Node {
			return a.singleImage(cx, func() backend.Image { return get().Images[0] }, false, func() { a.openImages(get().Images, 0) })
		}},
		core.View{Style: core.Style{FlexGrow: 1}, PointerEvents: core.PointerEventsNone},
		through(row(core.Style{AlignItems: core.AlignCenter, Wrap: core.Wrap}, "",
			dynamicShape(cx, func() bool { return get().Liked }, func(cx *core.Scope, liked bool) core.Node {
				glyph, class, action := &symbols.FavoriteOutline, "text-on-surface-variant", "点赞观点"
				if liked {
					glyph, class, action = &symbols.Favorite, "text-primary", "取消点赞"
				}
				return compactAction(glyph, class, func() string {
					return opinionCount(get().Stats.Likes)
				}, action, func() { d.toggleOpinionLike(get()) })
			}),
			compactAction(&symbols.Comment, "text-on-surface-variant", func() string {
				return opinionCount(get().Stats.Comments)
			}, "查看观点回复", open),
			core.Text{ContentFunc: func() string { return formatTimeNow(get().PublishedAt) }, MaxLines: 1,
				Class: "text-on-surface-variant", Style: textStyle(textCaption, 400).Merge(core.Style{AutoMargin: core.SideLeft}),
				PointerEvents: core.PointerEventsNone})),
	}
	if tint == 0 {
		choices := func() string {
			var names []string
			for _, o := range d.feed.Get().Vote.Options {
				if slices.Contains(get().VoteChoiceIDs, o.ID) {
					names = append(names, o.Text)
				}
			}
			return strings.Join(names, "、")
		}
		var choiceLabel core.Node = core.Show{When: func() bool { return choices() != "" }, Then: func(*core.Scope) core.Node {
			return core.Text{ContentFunc: choices, MaxLines: 2, Class: "text-primary",
				Style: textStyle(textCaption, 500), PointerEvents: core.PointerEventsNone}
		}}
		children = slices.Insert(children, 1, choiceLabel)
	}
	return pressFeedCard(cx, core.View{Style: style, Class: "bg-background", Children: children}, "查看观点", open)
}

func (d *detail) submitOpinion() {
	c := d.composer
	message := strings.TrimSpace(c.text.GetUntracked())
	c.submitting.Set(true)
	backgroundErr(d.a, func(ctx context.Context) error { return d.a.backend.PublishVoteOpinion(ctx, d.id, message) },
		func(err error) {
			c.submitting.Set(false)
			if err != nil {
				c.err.Set("发表失败：" + err.Error())
				return
			}
			c.isOpen.Set(false)
			c.clear()
			f := d.feed.GetUntracked()
			v := *f.Vote
			v.OpinionPosted = true
			v.Opinions++
			f.Vote = &v
			d.feed.Set(f)
			d.a.feedChanged(f)
			d.refresh()
		})
}

func opinionCount(n int) string {
	if n == 0 {
		return ""
	}
	return formatCount(n)
}

func (d *detail) toggleOpinionLike(f backend.Feed) {
	if d.replyLikeBusy[f.ID] || !d.a.requireLogin() {
		return
	}
	d.replyLikeBusy[f.ID] = true
	liked := !f.Liked
	background(d.a, func(ctx context.Context) (int, error) { return d.a.backend.SetFeedLike(ctx, f.ID, liked) },
		func(likes int, err error) {
			delete(d.replyLikeBusy, f.ID)
			if err != nil {
				d.a.notice("点赞失败：" + err.Error())
				return
			}
			d.replies.update(f.ID, func(r backend.Reply) backend.Reply {
				opinion := *r.Opinion
				opinion.Liked, opinion.Stats.Likes = liked, likes
				r.Opinion = &opinion
				return r
			})
		})
}

func voteSideColor(o backend.VoteOption, side int) uint32 {
	if o.Color != 0 {
		return o.Color
	}
	return [2]uint32{0xD32F2F, 0x1976D2}[side]
}

// voteCard opens the poll from a feed preview and handles selection in detail.
func voteCard(cx *core.Scope, get func() *backend.Vote, card func(), d *detail) core.Node {
	return dynamicShape(cx, get, func(cx *core.Scope, v *backend.Vote) core.Node {
		if v == nil {
			return core.Group{}
		}
		votes := 0
		for _, o := range v.Options {
			votes += o.Votes
		}
		pct := func(o backend.VoteOption) int {
			if votes == 0 {
				return 0
			}
			return (o.Votes*100 + votes/2) / votes
		}
		canVote := d != nil && !v.Voted() && !v.OpinionPosted && !v.Expired
		picked := core.NewSignalFunc(cx, map[string]bool{}, nil)
		pick := func(id string) {
			if card != nil {
				card()
				return
			}
			if !canVote || d.voteBusy.GetUntracked() {
				return
			}
			if v.Versus {
				d.castVote([]string{id})
				return
			}
			if v.MaxSelect == 1 && !picked.GetUntracked()[id] {
				picked.Set(map[string]bool{id: true})
				return
			}
			next := map[string]bool{}
			for k := range picked.GetUntracked() {
				next[k] = true
			}
			if next[id] {
				delete(next, id)
			} else if len(next) < v.MaxSelect {
				next[id] = true
			}
			picked.Set(next)
		}
		var kids []core.Node
		if v.Versus {
			if d != nil && v.Counted {
				kids = append(kids, versusResults(v, pct(v.Options[0]), votes > 0))
			} else {
				kids = append(kids, versusOptions(v, pct, pick))
			}
		} else {
			if d != nil {
				kids = append(kids, row(core.Style{AlignItems: core.AlignCenter}, "",
					label("投票选项", textBody, 600, "text-on-surface"), spacer,
					label(fmt.Sprintf("最多选%d项", v.MaxSelect), textCaption, 400, "text-on-surface-variant")))
			}
			for _, o := range v.Options {
				kids = append(kids, voteOption(o, v.Counted, pct(o), canVote, func() bool { return picked.Get()[o.ID] }, func() { pick(o.ID) }))
			}
		}
		counts := fmt.Sprintf("%d人投票", v.Voters)
		if d == nil {
			counts += fmt.Sprintf("  %d个观点", v.Opinions)
		}
		kids = append(kids, core.Text{Content: joinNonEmpty([]string{counts, voteEnds(v)}, "  "),
			Class: "text-on-surface-variant", Style: textStyle(textCaption, 400), PointerEvents: core.PointerEventsNone})
		if d != nil {
			switch {
			case v.Expired:
				kids = append(kids, label("投票已结束", textSecondary, 500, "text-on-surface-variant"))
			case v.OpinionPosted:
				kids = append(kids, label("感谢您的参与", textSecondary, 500, "text-on-surface-variant"))
			case v.Voted():
				kids = append(kids, filledButton("说说你的观点", func() bool { return !d.loading.Get() }, func() { d.openComposer("", "") }))
			case !v.Versus:
				kids = append(kids, filledButton("投票", func() bool {
					return !d.loading.Get() && !d.voteBusy.Get() && len(picked.Get()) >= v.MinSelect
				}, func() {
					var ids []string
					for _, o := range v.Options {
						if picked.GetUntracked()[o.ID] {
							ids = append(ids, o.ID)
						}
					}
					d.castVote(ids)
				}))
			}
		}
		return through(column(core.Style{Gap: 8}, "", kids...))
	})
}

// voteEnds says how long a vote still runs.
func voteEnds(v *backend.Vote) string {
	switch left := time.Until(v.EndsAt); {
	case v.Expired:
		return v.EndsAt.Local().Format("2006-01-02") + "已截止"
	case v.EndsAt.IsZero():
		return ""
	case left >= 24*time.Hour:
		return fmt.Sprintf("剩余 %d 天", int(left/(24*time.Hour)))
	case left >= time.Hour:
		return fmt.Sprintf("剩余 %d 小时", int(left/time.Hour))
	default:
		return "即将结束"
	}
}

// versusOptions are the two sides of a vote in their colors, and their shares
// once known.
func versusOptions(v *backend.Vote, pct func(backend.VoteOption) int, pick func(id string)) core.Node {
	side := func(i int) core.Node {
		o := v.Options[i]
		text := o.Text
		if v.Counted {
			text = fmt.Sprintf("%d%% %s", pct(o), o.Text)
		}
		if o.Chosen {
			text = "✓ " + text
		}
		radii := core.Corners{TopLeft: 24, BottomLeft: 24, TopRight: 4, BottomRight: 4}
		if i == 1 {
			radii = core.Corners{TopLeft: 4, BottomLeft: 4, TopRight: 24, BottomRight: 24}
		}
		s := fill.Merge(core.Style{Height: core.Pt(48), Padding: core.Symmetric(0, 16), CornerRadii: radii,
			AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, Background: core.RGB(voteSideColor(o, i))})
		// The sides share the row by their votes, each keeping room for its name.
		if v.Counted {
			s.FlexGrow = float32(max(pct(o), 25))
		}
		return tap(o.Text, func() { pick(o.ID) }, s, "",
			core.Text{Content: text, MaxLines: 1, Style: textStyle(textSecondary, 500).Merge(core.Style{Color: core.RGB(0xFFFFFF)})})
	}
	return row(core.Style{Gap: 4, AlignItems: core.AlignCenter}, "",
		side(0),
		label("VS", textSecondary, 600, "text-on-surface-variant"),
		side(1))
}

func versusResults(v *backend.Vote, leftPercent int, hasVotes bool) core.Node {
	percents := [2]int{leftPercent, 0}
	if hasVotes {
		percents[1] = 100 - leftPercent
	}
	names, counts := make([]core.Node, 2), make([]core.Node, 2)
	countClass := "text-on-surface"
	if hasVotes {
		countClass = "text-white"
	}
	for i, o := range v.Options {
		align := core.JustifyStart
		if i == 1 {
			align = core.JustifyEnd
		}
		names[i] = row(fill.Merge(core.Style{Gap: 6, AlignItems: core.AlignBaseline, JustifyContent: align}), "",
			core.Text{Content: fmt.Sprintf("%d%%", percents[i]), MaxLines: 1,
				Style: textStyle(textTitle, 700).Merge(core.Style{Color: core.RGB(voteSideColor(o, i)), FlexShrink: core.NoShrink})},
			core.Text{Content: o.Text, MaxLines: 2, Class: "text-on-surface",
				Style: textStyle(textSecondary, 500).Merge(core.Style{FlexShrink: core.Shrink(1), MinWidth: core.Pt(0)})})
		count := []core.Node{label(fmt.Sprintf("%d票", o.Votes), textSecondary, 600, countClass)}
		if o.Chosen {
			count = append(count, icon(&symbols.Check, 16, countClass))
		}
		counts[i] = row(core.Style{Gap: 4, AlignItems: core.AlignCenter}, "", count...)
	}
	var colorBar core.Node
	if hasVotes {
		// Keep the split proportional even when one side has too few votes to fit a label.
		colorBar = core.Group{
			core.View{Style: fillAbs.Merge(core.Style{Background: core.RGB(voteSideColor(v.Options[1], 1))})},
			core.View{Style: core.Style{Position: core.Absolute, Left: core.Pt(0), Top: core.Pt(0), Bottom: core.Pt(0),
				Width: core.Pct(float32(leftPercent)), Background: core.RGB(voteSideColor(v.Options[0], 0))}},
			core.View{Style: fillAbs.Merge(core.Style{Background: core.RGBA(0x000000, .2)})},
		}
	}
	return column(core.Style{Gap: 6}, "", row(core.Style{Gap: 12, AlignItems: core.AlignStart}, "", names...),
		row(core.Style{Height: core.Pt(28), Padding: core.Symmetric(0, 12), AlignItems: core.AlignCenter,
			JustifyContent: core.JustifySpaceBetween, CornerRadius: 14, Overflow: core.Hidden},
			"bg-surface-container-high", colorBar, counts[0], counts[1]))
}

// voteOption is one option of a vote: an outlined row, filled to its share
// once the counts are known, and marked when chosen.
func voteOption(o backend.VoteOption, counted bool, pct int, choosing bool, picked func() bool, pick func()) core.Node {
	kids := []core.Node{}
	if counted {
		kids = append(kids, core.View{Class: "bg-secondary-container",
			Style: core.Style{Position: core.Absolute, Top: core.Pt(0), Bottom: core.Pt(0), Left: core.Pt(0), Width: core.Pct(float32(pct))}})
	}
	var line []core.Node
	if counted {
		line = append(line, label(fmt.Sprintf("%d%%", pct), textSecondary, 600, "text-primary"))
	}
	line = append(line, core.Text{Content: o.Text, MaxLines: 2, Class: "text-on-surface", Style: fill.Merge(textStyle(textSecondary, 400))})
	if o.Chosen {
		line = append(line, icon(&symbols.Check, 18, "text-primary"))
	}
	if counted {
		line = append(line, label(fmt.Sprintf("%d票", o.Votes), textSecondary, 500, "text-on-surface-variant"))
	} else if choosing {
		line = append(line, core.View{Style: core.Style{Width: core.Pt(18), Height: core.Pt(18), CornerRadius: 9, BorderWidth: 1},
			ClassFunc: func() string {
				if picked() {
					return "bg-primary border-primary"
				}
				return "border-outline-variant"
			},
			Children: []core.Node{core.Show{When: picked, Then: func(*core.Scope) core.Node { return icon(&symbols.Check, 16, "text-on-primary") }}}})
	}
	kids = append(kids, row(core.Style{Gap: 8, AlignItems: core.AlignCenter, MinHeight: core.Pt(44), Padding: core.Symmetric(8, 16)}, "", line...))
	return pressable(core.View{
		Role: core.RoleButton, Label: o.Text, OnPress: func(core.PressEvent) { pick() },
		Style: core.Style{CornerRadius: 12, Overflow: core.Hidden, BorderWidth: 1},
		ClassFunc: func() string {
			if picked() || o.Chosen {
				return "border-primary"
			}
			return "border-outline-variant"
		},
		Children: kids,
	})
}
