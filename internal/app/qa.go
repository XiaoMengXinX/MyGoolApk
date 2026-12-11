package app

import (
	"context"

	"github.com/nsgo-dev/nsgo/core"

	"app/internal/backend"
	"app/internal/diaglog"
)

// questionLinks are the parts of a question or an answer page about its
// question: under an answer's title, the way to the question's other answers
// and to writing one; under a question's text, its followers and follow button.
func (d *detail) questionLinks(cx *core.Scope, get func() backend.Feed) (answerBar, follow core.Node) {
	answerBar = core.Show{When: func() bool { f := get(); return f.Kind == backend.PostAnswer && f.Question != nil },
		Then: func(*core.Scope) core.Node {
			return d.answerBar(func() backend.QuestionRef {
				if q := get().Question; q != nil {
					return *q
				}
				return backend.QuestionRef{}
			})
		}}
	follow = core.Show{When: func() bool { return get().Kind == backend.PostQuestion },
		Then: func(cx *core.Scope) core.Node { return d.questionFollowRow(cx, get) }}
	return answerBar, follow
}

func (d *detail) questionFollowRow(cx *core.Scope, get func() backend.Feed) core.Node {
	counts := func() string {
		f := get()
		return formatCount(f.Followers) + "人关注  " + formatCount(f.Answers) + "个回答"
	}
	return row(core.Style{AlignItems: core.AlignCenter, Gap: 12}, "",
		core.Text{ContentFunc: counts, MaxLines: 1, Class: "text-on-surface-variant", Style: fill.Merge(textStyle(textSecondary, 400))},
		followActionButton(cx, followButtonSpec{
			followed:           func() bool { return get().FollowingQuestion },
			onPress:            d.toggleQuestionFollow,
			followText:         "关注问题",
			height:             36,
			hPad:               18,
			glassFollowedClass: "text-primary",
		}))
}

func (d *detail) toggleQuestionFollow() {
	if d.followBusy || !d.a.requireLogin() {
		return
	}
	f := d.feed.GetUntracked()
	follow := !f.FollowingQuestion
	d.followBusy = true
	backgroundErr(d.a, func(ctx context.Context) error { return d.a.backend.SetQuestionFollow(ctx, f.ID, follow) },
		func(err error) {
			d.followBusy = false
			if err != nil {
				diaglog.Warnf("question %s: follow=%v failed: %v", f.ID, follow, err)
				d.a.notice("操作失败：" + err.Error())
				return
			}
			g := d.feed.GetUntracked()
			if g.FollowingQuestion != follow {
				g.FollowingQuestion = follow
				if follow {
					g.Followers++
				} else {
					g.Followers = max(0, g.Followers-1)
				}
				d.feed.Set(g)
			}
		})
}

// answerBar leads from an answer to all the answers of its question and to
// writing another, as the official client's bar under the title does.
func (d *detail) answerBar(question func() backend.QuestionRef) core.Node {
	all := func() string {
		if n := question().Answers; n > 0 {
			return "查看全部" + formatCount(n) + "个回答"
		}
		return "查看问题"
	}
	half := core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), Height: core.Pt(44), Direction: core.Row, Gap: 6,
		AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, CornerRadius: 12, Overflow: core.Hidden}
	open := tap("", func() { d.a.push(routeFeed, question().ID) }, half, "",
		core.Text{ContentFunc: all, MaxLines: 1, Class: "text-on-surface-variant", Style: textStyle(textSecondary, 500)})
	open.LabelFunc = all
	write := tap("添加回答", func() { d.a.openAnswerWriter(question()) }, half, "",
		icon(&symbols.BorderColor, 18, "text-primary"), label("添加回答", textSecondary, 500, "text-primary"))
	return row(core.Style{AlignItems: core.AlignCenter, Gap: 4, Padding: core.All(4), CornerRadius: 16}, "bg-surface-container-low",
		open, core.View{Class: "bg-outline-variant", Style: core.Style{Width: core.Pt(0.5), Height: core.Pt(20)}}, write)
}
