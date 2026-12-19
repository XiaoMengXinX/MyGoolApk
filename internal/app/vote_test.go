package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"app/internal/backend"
)

type votePageBackend struct {
	*fakeBackend
	poll      *backend.Vote
	submitted chan []string
	opinions  []backend.Reply
}

func (b votePageBackend) CastVote(_ context.Context, _ string, ids []string) error {
	b.submitted <- ids
	return nil
}

func (b votePageBackend) FeedDetail(ctx context.Context, query backend.FeedDetailQuery) (backend.Feed, error) {
	for _, opinion := range b.opinions {
		if opinion.ID == query.ID {
			return *opinion.Opinion, nil
		}
	}
	f, err := b.fakeBackend.FeedDetail(ctx, query)
	f.Kind, f.Vote = backend.PostVote, b.poll
	return f, err
}

func (b votePageBackend) Replies(ctx context.Context, q backend.ReplyQuery) (backend.ReplyPage, error) {
	if q.Of == backend.RepliesOfVote {
		return backend.ReplyPage{Replies: b.opinions}, nil
	}
	return b.fakeBackend.Replies(ctx, q)
}

func voteFixture(versus bool, maxSelect int) votePageBackend {
	b := newFakeBackend()
	b.uid = "12"
	poll := &backend.Vote{Title: "测试投票", Versus: versus, MaxSelect: maxSelect, MinSelect: 1,
		Options: []backend.VoteOption{{ID: "41", Text: "选项甲"}, {ID: "42", Text: "选项乙"}}}
	opinion := backend.Feed{ID: "7", Content: "支持这个选项", VoteChoiceIDs: []string{"41"},
		Author: backend.Author{ID: "11", Name: "观点作者"}}
	return votePageBackend{fakeBackend: b, poll: poll, submitted: make(chan []string, 2),
		opinions: []backend.Reply{{ID: opinion.ID, Opinion: &opinion}}}
}

func TestVotePreviewRebindsOptions(t *testing.T) {
	first := &backend.Vote{Options: []backend.VoteOption{{ID: "1", Text: "甲"}, {ID: "2", Text: "乙"}, {ID: "3", Text: "丙"}}}
	var poll *core.Signal[*backend.Vote]
	var opened *backend.Vote
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		cx.SetTheme(newTheme())
		poll = core.NewSignal(cx, first)
		return votePreview(cx, poll.Get, func() { opened = poll.Get() })
	})
	show := func(v *backend.Vote) {
		app.Post(func() { poll.Set(v) })
		app.Settle()
	}
	id := app.Find("role:button 甲").ID
	next := &backend.Vote{Options: []backend.VoteOption{{ID: "4", Text: "丁"}, {ID: "5", Text: "戊"}}, Voters: 8, Opinions: 3}
	show(next)
	if app.Find("role:button 丁").ID != id || shows(app, "role:button 丙") {
		t.Fatal("changing polls replaced a shared option row or left an extra row")
	}
	app.Find("text:丁")
	app.Find("text:8人投票  3个观点")
	app.Press("role:button 丁")
	if opened != next {
		t.Fatal("the preview opened the previous poll")
	}

	results := &backend.Vote{Counted: true, Options: []backend.VoteOption{
		{Text: "己", Votes: 3, Chosen: true}, {Text: "庚", Votes: 1},
	}}
	show(results)
	chosen := app.Find("role:button 己").Style.BorderColor
	app.Find("text:75%")
	show(&backend.Vote{Counted: true, Options: []backend.VoteOption{
		{Text: "辛", Votes: 2}, {Text: "壬", Votes: 8, Chosen: true},
	}})
	app.Find("text:20%")
	app.Find("text:8票")
	if app.Find("role:button 辛").Style.BorderColor == chosen || app.Find("role:button 壬").Style.BorderColor != chosen {
		t.Fatal("selection did not follow the current poll")
	}
	show(&backend.Vote{Versus: true, Options: next.Options})
	app.Find("text:VS")
	show(first)
	app.Find("role:button 丙")
	if shows(app, "text:VS") || shows(app, "text:8票") {
		t.Fatal("a previous poll's results survived the layout change")
	}
}

func TestOrdinaryVoteWaitsForSubmit(t *testing.T) {
	for _, multi := range []bool{false, true} {
		b := voteFixture(false, 1)
		want := []string{"42"}
		if multi {
			b.poll.MaxSelect = 2
			want = []string{"41", "42"}
		}
		app := start(t, b)
		app.OpenLinks("coolmarket://feed/1")
		settle(app)
		app.Press("role:button 选项甲")
		app.Press("role:button 选项乙")
		settle(app)
		select {
		case <-b.submitted:
			t.Fatal("selecting an option submitted the vote")
		default:
		}
		app.Press("role:button 投票")
		settle(app)
		select {
		case got := <-b.submitted:
			if !slices.Equal(got, want) {
				t.Fatalf("submitted %v, want %v", got, want)
			}
		default:
			t.Fatal("pressing 投票 did not submit the selected options")
		}
	}
}

func TestVoteOpinionsFillShorterColumn(t *testing.T) {
	b := voteFixture(false, 1)
	b.opinions[0].Opinion.Images = []backend.Image{{URL: "https://example.com/photo.jpg", Width: 720, Height: 720}}
	for i, name := range []string{"右上作者", "右下作者", "左下作者"} {
		f := backend.Feed{ID: fmt.Sprint(i + 8), Author: backend.Author{Name: name}, Content: "短观点", VoteChoiceIDs: []string{"42"}}
		b.opinions = append(b.opinions, backend.Reply{ID: f.ID, Opinion: &f})
	}
	app := start(t, b)
	app.OpenLinks("coolmarket://feed/1")
	settle(app)
	left := app.FindMounted("text:观点作者").WindowFrame().Origin
	right := app.FindMounted("text:右上作者").WindowFrame().Origin
	next := app.FindMounted("text:右下作者").WindowFrame().Origin
	last := app.FindMounted("text:左下作者").WindowFrame().Origin
	if left.X >= right.X || next.X != right.X || last.X != left.X || next.Y <= right.Y || next.Y >= last.Y {
		t.Fatalf("expected the next opinion below the short card: %v %v %v %v", left, right, next, last)
	}
}

type pagedOpinions struct {
	votePageBackend
	pages         atomic.Int32
	shortSidePage bool
}

func (b *pagedOpinions) Replies(ctx context.Context, q backend.ReplyQuery) (backend.ReplyPage, error) {
	if q.Of != backend.RepliesOfVote {
		return b.votePageBackend.Replies(ctx, q)
	}
	b.pages.Add(1)
	page := backend.ReplyPage{HasMore: q.Page == 1}
	size, choice := 40, "41"
	if b.shortSidePage && q.Page == 2 {
		size, choice, page.HasMore = 10, "42", true
	}
	for i := range size {
		id := fmt.Sprint(q.Page*100 + i)
		f := backend.Feed{ID: id, Content: "观点" + id, VoteChoiceIDs: []string{choice}}
		page.Replies = append(page.Replies, backend.Reply{ID: id, Opinion: &f})
	}
	return page, nil
}

func TestVoteWindowResize(t *testing.T) {
	b := &pagedOpinions{votePageBackend: voteFixture(false, 1)}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		if err := writeLocalState(cx.DataDir(), localState{WideLayout: true}); err != nil {
			t.Fatal(err)
		}
		return Root(func(string, string, backend.DeviceProfile) (backend.Backend, error) { return b, nil })(cx)
	}, nsgotest.Size(1423, 760), nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop, ReduceMotion: true}))
	settle(app)
	app.OpenLinks("coolmarket://feed/1")
	settle(app)
	title := app.Find("text:测试投票").WindowFrame()
	list := detailList(t, app.Find("text:观点100"))
	frame := list.WindowFrame()
	left := title.Origin.X - frame.Origin.X
	right := frame.Size.Width - left - title.Size.Width
	if title.Size.Width > desktopPageMaxWidth || absPoints(left-right) > 1 {
		t.Errorf("vote title %v should be centered within the reading width of %v", title, frame)
	}
	if app.Find("text:观点100").WindowFrame().Origin.X >= title.Origin.X {
		t.Error("opinions should use the space outside the vote header")
	}
	app.Scroll(fmt.Sprintf("view:%d", list.ID), 700)
	settle(app)
	for _, width := range []core.Points{720, 543, 360, 1423} {
		app.Resize(width, 760)
		settle(app)
		if offset := app.Find("id:list").Offset.Y; offset != 700 {
			t.Fatalf("resizing to %v moved the vote list to %v, want 700", width, offset)
		}
	}
}

func TestVoteOpinionsPageWithTheList(t *testing.T) {
	for _, versus := range []bool{false, true} {
		b := &pagedOpinions{votePageBackend: voteFixture(versus, 1)}
		app := start(t, b)
		app.OpenLinks("coolmarket://feed/1")
		settle(app)
		list := detailList(t, app.Find("text:观点100"))
		if b.pages.Load() != 1 || len(app.QueryMounted("text:观点139")) > 0 {
			t.Fatalf("loaded beyond the first screen of opinions, versus=%t", versus)
		}
		selector := fmt.Sprintf("view:%d", list.ID)
		app.Scroll(selector, list.Content.Height)
		settle(app)
		if b.pages.Load() != 2 {
			t.Fatalf("reached the end with %d page requests, versus=%t", b.pages.Load(), versus)
		}
		app.Scroll(selector, app.Find(selector).Content.Height)
		settle(app)
		app.Find("text:观点239")
	}
}

func TestVotePagesWhenOnlyTheShortColumnGrows(t *testing.T) {
	b := &pagedOpinions{votePageBackend: voteFixture(true, 1), shortSidePage: true}
	app := start(t, b)
	app.OpenLinks("coolmarket://feed/1")
	settle(app)
	list := detailList(t, app.Find("text:观点100"))
	selector := fmt.Sprintf("view:%d", list.ID)
	app.Scroll(selector, list.Content.Height)
	settle(app)
	if got := b.pages.Load(); got != 3 {
		t.Fatalf("after a page of only opposing opinions, requested %d pages, want 3", got)
	}
}

func TestVersusOpinionHasItsOwnPost(t *testing.T) {
	app := start(t, voteFixture(true, 1))
	app.OpenLinks("coolmarket://feed/1")
	settle(app)
	if !shows(app, "text:正方观点") || !shows(app, "text:暂无反方观点") {
		t.Fatal("the vote did not distinguish a populated side from an empty side")
	}
	card := app.Find("role:button 查看观点").WindowFrame()
	empty := app.Find("text:暂无反方观点").Parent.WindowFrame()
	if card.Origin.Y != empty.Origin.Y || card.Size != empty.Size {
		t.Fatalf("opinion and empty state do not align: %v %v", card, empty)
	}
	app.Press("role:button 查看观点回复")
	settle(app)
	if !shows(app, "text:热评内容") {
		t.Fatal("the opinion card did not open its own post")
	}
	for _, action := range []string{"写评论", "点赞", "跳到评论区", "收藏", "转发"} {
		app.Find("id:post-bar >> role:button /^" + action + "$/")
	}
}

func TestPollShowsVotesAndOpinionsWithDeadline(t *testing.T) {
	b := voteFixture(true, 1)
	b.poll.Voters, b.poll.Opinions = 176, 2
	b.poll.Expired, b.poll.EndsAt = true, time.Now().Add(-time.Hour)
	b.poll.Counted = true
	b.poll.Options[0].Votes, b.poll.Options[1].Votes = 58, 118
	b.feed.Kind, b.feed.Vote = backend.PostVote, b.poll
	b.feed.Stats = backend.Stats{Likes: 81, Comments: 82, Favorites: 83, Forwards: 84}
	app := start(t, b)
	if !shows(app, "text:/176人投票  2个观点.*已截止/") {
		t.Fatal("the poll card did not show its counts and deadline")
	}
	for _, count := range []string{"81", "82", "83", "84"} {
		if shows(app, "text:/^"+count+"$/") {
			t.Errorf("the poll card showed a generic post count: %s", count)
		}
	}
	app.OpenLinks("coolmarket://feed/1")
	settle(app)
	list := detailList(t, app.Find("text:投票已结束"))
	scope := fmt.Sprintf("view:%d >> ", list.ID)
	app.Find(scope + "text:/176人投票.*已截止/")
	if shows(app, scope+"text:2个观点") {
		t.Fatal("the poll detail showed the opinion count")
	}
	for _, side := range [][3]string{{"33%", "选项甲", "58票"}, {"67%", "选项乙", "118票"}} {
		percent := app.Find(scope + "text:/^" + side[0] + "$/").Bounds()
		name := app.Find(scope + "text:/^" + side[1] + "$/").Bounds()
		count := app.Find(scope + "text:/^" + side[2] + "$/").Bounds()
		if percent.Origin.X >= name.Origin.X || count.Origin.Y <= name.Origin.Y {
			t.Errorf("expected percentage before %q and count below it", side[1])
		}
	}
	app.Find("role:button 分享投票")
}

type failingVoteBackend struct {
	votePageBackend
	result chan error
	loads  atomic.Int32
}

func (b *failingVoteBackend) CastVote(ctx context.Context, _ string, _ []string) error {
	select {
	case err := <-b.result:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (b *failingVoteBackend) FeedDetail(ctx context.Context, query backend.FeedDetailQuery) (backend.Feed, error) {
	f, err := b.votePageBackend.FeedDetail(ctx, query)
	if b.loads.Add(1) > 1 {
		f.Content, f.Rich = "投票已刷新", nil
	}
	return f, err
}

func TestFailedVoteResumesPendingRefresh(t *testing.T) {
	b := &failingVoteBackend{votePageBackend: voteFixture(false, 1), result: make(chan error, 1)}
	app := start(t, b)
	app.OpenLinks("coolmarket://feed/1")
	settle(app)
	app.Press("role:button 选项甲")
	app.Press("role:button 投票")
	list := detailList(t, app.Find("text:测试投票"))
	app.PullToRefresh(fmt.Sprintf("view:%d", list.ID))
	b.result <- errors.New("投票暂不可用")
	app.WaitFor("text:投票已刷新", time.Second)
}

type voteOpinionBackend struct {
	votePageBackend
	voted, published atomic.Bool
	sent             chan [2]string
}

func (b *voteOpinionBackend) CastVote(ctx context.Context, id string, ids []string) error {
	b.voted.Store(true)
	return b.votePageBackend.CastVote(ctx, id, ids)
}

func (b *voteOpinionBackend) FeedDetail(ctx context.Context, query backend.FeedDetailQuery) (backend.Feed, error) {
	f, err := b.votePageBackend.FeedDetail(ctx, query)
	if f.Vote != nil && b.voted.Load() {
		vote := *f.Vote
		vote.Options = slices.Clone(vote.Options)
		vote.Options[0].Chosen, vote.Options[0].Votes = true, 1
		vote.Counted, vote.Voters = true, 1
		vote.OpinionPosted = b.published.Load()
		if vote.OpinionPosted {
			vote.Opinions++
		}
		f.Vote = &vote
	}
	return f, err
}

func (b *voteOpinionBackend) PublishVoteOpinion(_ context.Context, id, message string) error {
	b.published.Store(true)
	b.sent <- [2]string{id, message}
	return nil
}

func (b *voteOpinionBackend) Replies(ctx context.Context, q backend.ReplyQuery) (backend.ReplyPage, error) {
	if q.Of == backend.RepliesOfVote && b.published.Load() {
		opinion := backend.Feed{ID: "8", Content: "这是我的观点", VoteChoiceIDs: []string{"41"},
			Author: backend.Author{ID: "12", Name: "我"}}
		return backend.ReplyPage{Replies: []backend.Reply{{ID: opinion.ID, Opinion: &opinion}}}, nil
	}
	return b.votePageBackend.Replies(ctx, q)
}

func TestVoterCanPublishAnOpinion(t *testing.T) {
	b := &voteOpinionBackend{votePageBackend: voteFixture(false, 1), sent: make(chan [2]string, 1)}
	b.feed.Kind, b.feed.Vote = backend.PostVote, b.poll
	app := start(t, b)
	app.OpenLinks("coolmarket://feed/1")
	settle(app)
	if shows(app, "role:button 说说你的观点") {
		t.Fatal("an unvoted poll offered the opinion composer")
	}
	list := detailList(t, app.Find("text:投票选项"))
	scope := fmt.Sprintf("view:%d >> ", list.ID)
	app.Press(scope + "role:button 选项甲")
	app.Press(scope + "role:button 投票")
	settle(app)
	app.Find("text:1票")
	app.Press("role:button 说说你的观点")
	settle(app)
	app.Find("text:发表观点")
	app.Type("label:内容", "这是我的观点")
	app.Press("role:button 发送")
	settle(app)
	select {
	case got := <-b.sent:
		if want := [2]string{"1", "这是我的观点"}; got != want {
			t.Fatalf("published %v, want %v", got, want)
		}
	default:
		t.Fatal("the composer did not publish an opinion")
	}
	app.Find("text:感谢您的参与")
	app.Find("text:这是我的观点")
	app.Press("role:button 返回")
	app.FastForward(time.Second)
	settle(app)
	if !shows(app, "text:/^1人投票  1个观点$/") {
		t.Fatal("the feed card did not show the updated vote and opinion counts")
	}
}

// Under Liquid Glass the opinion list makes room for the floating bar once;
// the vote's title then sits right under the bar, not a second bar lower.
func TestGlassVotePageStartsUnderTheBar(t *testing.T) {
	for _, tc := range []struct {
		name string
		env  core.Environment
		w, h core.Points
	}{
		{"ios26", core.Environment{OS: core.OSIOS, Idiom: core.IdiomPhone, OSVersion: core.OSVersion{Major: 26}}, 390, 844},
		{"macos26", core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop, OSVersion: core.OSVersion{Major: 26}}, 960, 760},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := voteFixture(false, 1)
			app := nsgotest.Start(t, Root(func(string, string, backend.DeviceProfile) (backend.Backend, error) {
				return b, nil
			}), nsgotest.Environment(tc.env), nsgotest.Size(tc.w, tc.h))
			settle(app)
			app.OpenLinks("coolmarket://feed/1")
			settle(app)
			back := app.Find("role:button 返回").WindowFrame()
			title := app.Find("text:测试投票").WindowFrame()
			if gap := title.Origin.Y - (back.Origin.Y + back.Size.Height); gap > 64 {
				t.Fatalf("the vote's title starts %v below the bar:\n%s", gap, app.Dump())
			}
		})
	}
}
