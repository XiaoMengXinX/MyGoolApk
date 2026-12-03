package app

import (
	"context"
	"errors"
	"net/url"
	"os"
	"slices"

	"github.com/nsgo-dev/nsgo/core"

	"app/internal/backend"
)

type postEdit struct {
	draft   backend.FeedDraft
	onSaved func()
}

func (a *App) reportPostContent(kind, id string) {
	if a.requireLogin() {
		form := url.Values{"c": {"feed"}, "m": {"report"}, "type": {kind}, "id": {id}}
		a.openWeb("https://m.coolapk.com/mp/do?" + form.Encode())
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
	background(d.a, func(ctx context.Context) (route, error) {
		draft, err := d.a.backend.FeedEdit(ctx, d.id)
		if err != nil {
			return route{}, err
		}
		if pending != nil {
			<-pending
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
	private := d.feed.GetUntracked().Private
	current := "当前公开"
	if private {
		current = "当前仅自己可见"
	}
	d.cx.ShowAlert(core.AlertConfig{Title: "谁可以看", Message: current, Cancelable: true, Actions: []core.AlertAction{
		{Label: "公开"}, {Label: "仅自己可见"}, {Label: "取消", Role: core.AlertCancel},
	}}, func(choice int) {
		if choice < 0 || choice > 1 || private == (choice == 1) {
			return
		}
		private := choice == 1
		d.updatePost("修改可见范围失败", func(ctx context.Context) error {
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

func (d *detail) chooseProfilePin() {
	if d.managing || d.deleting {
		return
	}
	d.managing = true
	uid := d.feed.GetUntracked().Author.ID
	visible := pageVisible.Use(d.cx)
	background(d.a, func(ctx context.Context) ([]string, error) {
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
		title, success := "置顶到个人主页", "已置顶到个人主页"
		if pinned {
			title, success = "取消置顶", "已取消置顶"
		}
		d.cx.ShowAlert(core.AlertConfig{Title: title + "？", Cancelable: true, Actions: []core.AlertAction{
			{Label: "取消", Role: core.AlertCancel}, {Label: title},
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
	d.managing = true
	backgroundErr(d.a, work, func(err error) {
		d.managing = false
		if err != nil {
			d.a.notice(failure + "：" + err.Error())
			return
		}
		done()
	})
}
