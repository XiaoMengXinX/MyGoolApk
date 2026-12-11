package app

import (
	"context"
	"errors"
	"net/url"
	"os"
	"slices"

	"github.com/nsgo-dev/nsgo/core"

	"app/internal/backend"
	"app/internal/diaglog"
)

var postTopIcon = symbol{path: "M200-760a40 40 0 0 1 0-80h560a40 40 0 0 1 0 80H200Zm240 208L308-420a40 40 0 0 1-56-56l200-200a40 40 0 0 1 56 0l200 200a40 40 0 0 1-56 56L520-552v392a40 40 0 0 1-80 0v-392Z"}

type postEdit struct {
	draft   backend.FeedDraft
	onSaved func()
}

func (a *App) reportPostContent(kind, id string) {
	a.openReport("", url.Values{"c": {"feed"}, "m": {"report"}, "type": {kind}, "id": {id}})
}

// openReport opens Coolapk's report form with the session the app holds,
// including the device's DID cookie, as the official clients give it.
func (a *App) openReport(title string, form url.Values) {
	if a.requireLogin() {
		const host = "m.coolapk.com"
		a.withWebSession(a.cx, host, func() { a.openWebPage(title, "https://"+host+"/mp/do?"+form.Encode()) })
	}
}

func (d *detail) changeReplyPin(reply backend.Reply) {
	if d.managing || d.deleting {
		return
	}
	pin := !reply.Pinned
	d.updatePost("更新评论置顶失败", func(ctx context.Context) error {
		return d.a.backend.SetFeedReplyPinned(ctx, d.id, reply.ID, pin)
	}, func() {
		if !d.cx.Disposed() {
			d.refresh()
		}
		if pin {
			d.a.notice("已置顶评论")
		} else {
			d.a.notice("已取消置顶")
		}
	})
}

func (d *detail) editPost() {
	if d.managing || d.deleting {
		return
	}
	d.managing = true
	visible := pageVisible.Use(d.cx)
	root, pending := d.a.composeDraftDir(), d.a.draftWrite
	backgroundOn(d.cx, func(ctx context.Context) (route, error) {
		draft, err := d.a.backend.FeedEdit(ctx, d.id)
		if err != nil {
			return route{}, err
		}
		if pending != nil {
			select {
			case <-pending:
			case <-ctx.Done():
				return route{}, ctx.Err()
			}
		}
		saved, err := readComposeDraft(root, editDraftID(draft.EditID, draft.EditVersion))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return route{}, err
		}
		kind := routeCompose
		if draft.Article != nil {
			kind = routeComposeArticle
		}
		return route{kind: kind, draft: saved, edit: &postEdit{draft: draft}}, nil
	}, func(r route, err error) {
		d.managing = false
		if d.cx.Disposed() || !visible() {
			return
		}
		if err != nil {
			d.a.notice("打开编辑器失败：" + err.Error())
			return
		}
		data := r.edit.draft
		if d.a.publishingDrafts.GetUntracked()[editDraftID(data.EditID, data.EditVersion)] {
			d.a.notice("正在保存帖子")
			return
		}
		r.edit.onSaved = func() {
			if !d.cx.Disposed() {
				d.load()
			}
		}
		d.a.nav.Push(r)
	})
}

func (d *detail) choosePostPrivacy() {
	if d.managing || d.deleting {
		return
	}
	d.visibilityOpen.Set(true)
	diaglog.Infof("post visibility: opened")
}

func (d *detail) postPrivacySheet() core.Node {
	close := func() {
		d.visibilityOpen.Set(false)
		diaglog.Infof("post visibility: closed")
	}
	return d.a.postVisibilitySheet(d.visibilityOpen.Get, close, func() bool { return d.feed.Get().Private }, func(private bool) {
		close()
		if d.feed.GetUntracked().Private == private {
			return
		}
		d.updatePost("更新可见范围失败", func(ctx context.Context) error {
			return d.a.backend.SetFeedPrivate(ctx, d.id, private)
		}, func() {
			if !d.cx.Disposed() {
				feed := d.feed.GetUntracked()
				feed.Private = private
				d.feed.Set(feed)
			}
			d.a.notice("已更新可见范围")
		})
	})
}

func (a *App) postVisibilitySheet(open func() bool, close func(), private func() bool, apply func(bool)) core.Node {
	choice := func(title string, value bool) core.View {
		selected := func() bool { return private() == value }
		item := tap(title, func() { apply(value) }, core.Style{
			Direction: core.Row, MinHeight: core.Pt(56), Padding: core.Symmetric(0, 16), Gap: 16, AlignItems: core.AlignCenter,
		}, "", core.Text{Content: title, Style: fill.Merge(textStyle(textBody, 400)), ClassFunc: func() string {
			if selected() {
				return "text-primary"
			}
			return "text-on-surface"
		}}, core.Show{When: selected, Then: func(*core.Scope) core.Node { return icon(&symbols.Check, 24, "text-primary") }})
		item.Role, item.Checked = core.RoleRadio, selected
		return item
	}
	return a.bottomSheet(open, close, core.View{
		Class: "bg-surface", Role: core.RoleRadioGroup, Label: "谁可以看",
		Style: core.Style{CornerRadius: 16, BorderCurve: core.BorderCurveContinuous, Overflow: core.Hidden},
		Children: []core.Node{
			choice("公开", false),
			core.View{Class: "bg-outline-variant", Style: core.Style{Height: core.Pt(0.5), Margin: core.Symmetric(0, 16)}},
			choice("仅自己可见", true),
		},
	})
}

func (d *detail) chooseProfilePin() {
	if d.managing || d.deleting {
		return
	}
	d.managing = true
	uid := d.feed.GetUntracked().Author.ID
	visible := pageVisible.Use(d.cx)
	backgroundOn(d.cx, func(ctx context.Context) ([]string, error) {
		return d.a.backend.ProfilePinnedFeeds(ctx, uid)
	}, func(ids []string, err error) {
		d.managing = false
		if d.cx.Disposed() || !visible() {
			return
		}
		if err != nil {
			d.a.notice("读取置顶状态失败：" + err.Error())
			return
		}
		pinned := slices.Contains(ids, d.id)
		title, action, success := "置顶到个人主页？", "置顶", "已置顶到个人主页"
		if pinned {
			title, action, success = "取消置顶？", "取消置顶", "已取消置顶"
		}
		d.cx.ShowAlert(core.AlertConfig{Title: title, Cancelable: true, Actions: []core.AlertAction{
			{Label: "取消", Role: core.AlertCancel}, {Label: action},
		}}, func(choice int) {
			if choice == 1 {
				d.updatePost("更新置顶失败", func(ctx context.Context) error {
					return d.a.backend.SetProfileFeedPinned(ctx, uid, d.id, !pinned)
				}, func() {
					pins := d.a.account.profilePins
					pins.Set(pins.GetUntracked() + 1)
					d.a.notice(success)
				})
			}
		})
	})
}

func (d *detail) updatePost(failure string, work func(context.Context) error, done func()) {
	if d.managing || d.deleting {
		return
	}
	d.managing = true
	backgroundOn(d.a.cx, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, work(ctx)
	}, func(_ struct{}, err error) {
		d.managing = false
		if err != nil {
			d.a.notice(failure + "：" + err.Error())
			return
		}
		done()
	})
}
