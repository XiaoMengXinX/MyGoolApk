package app

import (
	"context"

	"app/internal/backend"
	"app/internal/diaglog"
)

// toggleCardLike likes a post from its card, or takes the like back, and
// updates every list that shows it.
func (a *App) toggleCardLike(f backend.Feed) {
	if a.cardLiking[f.ID] || !a.requireLogin() {
		return
	}
	a.cardLiking[f.ID] = true
	liked := !f.Liked
	diaglog.Infof("feed card: like=%t", liked)
	backgroundOn(a.cx, func(ctx context.Context) (int, error) { return a.backend.SetFeedLike(ctx, f.ID, liked) },
		func(likes int, err error) {
			delete(a.cardLiking, f.ID)
			if err != nil {
				a.notice("点赞失败：" + err.Error())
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
