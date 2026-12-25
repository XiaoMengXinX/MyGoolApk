package app

import (
	"context"

	"app/internal/backend"
	"app/internal/diaglog"
)

// toggleCardLike likes a post from its card, or takes the like back, and
// updates every list that shows it.
func (a *App) toggleCardLike(f backend.Feed) {
	id := f.EntryID()
	if a.cardLiking[id] || !a.requireLogin() {
		return
	}
	a.cardLiking[id] = true
	liked := !f.Liked
	diaglog.Infof("feed card: like=%t", liked)
	backgroundOn(a.cx, func(ctx context.Context) (int, error) {
		if f.ReplyID != "" {
			return a.backend.SetReplyLike(ctx, f.ReplyID, liked)
		}
		return a.backend.SetFeedLike(ctx, f.ID, liked)
	},
		func(likes int, err error) {
			delete(a.cardLiking, id)
			if err != nil {
				a.notice("点赞失败：" + err.Error())
				return
			}
			if f.ReplyID != "" {
				a.commentLiked(f.ReplyID, liked, likes)
				return
			}
			f.Liked, f.Stats.Likes = liked, likes
			a.feedChanged(f)
		})
}

// shareFeed opens the share sheet for a post from its card.
func (a *App) shareFeed(f backend.Feed) {
	a.cardShare.openFor("https://www.coolapk1s.com/feed/"+f.ID, func() backend.MessageDraft {
		shared := sharedFeedFromPost(f)
		return backend.MessageDraft{SharedFeed: &shared}
	})
}
