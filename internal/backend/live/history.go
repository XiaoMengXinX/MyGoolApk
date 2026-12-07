package live

import (
	"context"

	"app/internal/backend"
	coolapk "github.com/XiaoMengXinX/CoolapkApi-Go"
)

func (b *coolapkBackend) BrowseHistory(ctx context.Context, page int) (backend.BrowseHistoryPage, error) {
	response, err := b.client.GetHitHistoryWithCtx(ctx, coolapk.ListRequest{Page: page})
	if err != nil {
		return backend.BrowseHistoryPage{}, err
	}
	objects, err := decodeAPIObjects(response.Data)
	if err != nil {
		return backend.BrowseHistoryPage{}, err
	}
	result := backend.BrowseHistoryPage{HasMore: len(objects) > 0}
	for _, object := range objects {
		target := backend.ResolveLink(firstAPIString(object, "url"))
		var kind string
		switch target.Kind {
		case backend.LinkFeed:
		case backend.LinkTopic, backend.LinkProduct, backend.LinkUser:
			kind = firstAPIString(object, "typeName")
		default:
			continue
		}
		result.Items = append(result.Items, backend.BrowseHistoryItem{
			CloudID:   apiID(object),
			Target:    target,
			Title:     cleanAPIText(firstAPIString(object, "title")),
			Subtitle:  cleanAPIText(firstAPIString(object, "description")),
			KindLabel: kind,
			LogoURL:   normalizeCoolapkImage(firstAPIString(object, "logo")),
			ViewedAt:  apiTime(object, "dateline"),
		})
	}
	return result, nil
}

func (b *coolapkBackend) DeleteBrowseHistory(ctx context.Context, id string) error {
	_, err := b.client.DeleteViewHistoryWithCtx(ctx, id)
	return err
}

func (b *coolapkBackend) SetRecentVisitPinned(ctx context.Context, visit backend.RecentVisit, pinned bool) error {
	if pinned {
		_, err := b.client.PinRecentVisitWithCtx(ctx, visit.TargetType, visit.TargetID)
		return err
	}
	_, err := b.client.UnpinRecentVisitWithCtx(ctx, visit.ID)
	return err
}

func (b *coolapkBackend) DeleteRecentVisit(ctx context.Context, id string) error {
	_, err := b.client.DeleteRecentVisitWithCtx(ctx, id)
	return err
}

func (b *coolapkBackend) ClearRecentVisits(ctx context.Context) error {
	_, err := b.client.ClearRecentVisitsWithCtx(ctx)
	return err
}
