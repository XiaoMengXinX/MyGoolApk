package app

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/nsgo-dev/nsgo/core"

	"app/internal/backend"
	"app/internal/diaglog"
)

// markFavoriteAvailability applies verified results to every copy of a saved post.
func (a *App) markFavoriteAvailability(results map[string]bool) {
	current := a.saves.folders.GetUntracked()
	var next []localFolder
	changed := 0
	for i, f := range current {
		var items []localFavorite
		for j, it := range f.Items {
			unavailable, known := results[it.FeedID]
			if !known || unavailable == it.Unavailable {
				continue
			}
			if items == nil {
				items = slices.Clone(f.Items)
			}
			items[j].Unavailable = unavailable
			changed++
		}
		if items != nil {
			if next == nil {
				next = slices.Clone(current)
			}
			next[i].Items = items
		}
	}
	if changed > 0 {
		a.setLocalFolders(next)
		diaglog.Infof("local folders: updated availability of %d saved entries", changed)
	}
}

func (a *App) checkLocalFavorites(cx *core.Scope, folder localFolder, busy *core.Signal[bool]) {
	type result struct {
		availability map[string]bool
		failed       int
		missing      int
	}
	busy.Set(true)
	diaglog.Infof("local folders: started checking %d saved posts", len(folder.Items))
	backgroundOn(cx, func(ctx context.Context) (result, error) {
		r := result{availability: make(map[string]bool, len(folder.Items))}
		for _, it := range folder.Items {
			if ctx.Err() != nil {
				return r, ctx.Err()
			}
			_, err := a.backend.FeedDetail(ctx, backend.FeedDetailQuery{ID: it.FeedID})
			switch {
			case errors.Is(err, backend.ErrFeedUnavailable):
				r.availability[it.FeedID] = true
				r.missing++
			case err == nil:
				r.availability[it.FeedID] = false
			default:
				r.failed++
			}
		}
		return r, nil
	}, func(r result, err error) {
		busy.Set(false)
		a.markFavoriteAvailability(r.availability)
		if err != nil {
			diaglog.Warnf("local folders: availability check interrupted: %v", err)
			return
		}
		status := fmt.Sprintf("发现%d条失效内容", r.missing)
		if r.failed > 0 {
			diaglog.Warnf("local folders: could not check %d saved posts", r.failed)
			status += fmt.Sprintf("，%d条暂时无法确认", r.failed)
		}
		a.notice(status)
	})
}

func (a *App) confirmLocalFavoriteCleanup(cx *core.Scope, folder localFolder, busy *core.Signal[bool]) {
	cx.ShowAlert(core.AlertConfig{
		Title: "清除失效内容？", Message: "从这个收藏夹移除已标记失效的帖子。", Cancelable: true,
		Actions: []core.AlertAction{{Label: "取消", Role: core.AlertCancel}, {Label: "清除", Role: core.AlertDestructive}},
	}, func(choice int) {
		if choice != 1 || busy.GetUntracked() {
			return
		}
		folders := slices.Clone(a.saves.folders.GetUntracked())
		for i, f := range folders {
			if f.ID == folder.ID {
				folders[i].Items = slices.DeleteFunc(slices.Clone(f.Items), func(it localFavorite) bool { return it.Unavailable })
				removed := len(f.Items) - len(folders[i].Items)
				a.setLocalFolders(folders)
				diaglog.Infof("local folders: cleaned up %d saved posts", removed)
				a.notice(fmt.Sprintf("已清除%d条失效内容", removed))
				break
			}
		}
	})
}
