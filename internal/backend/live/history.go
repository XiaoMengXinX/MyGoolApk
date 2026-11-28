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
		subtitle := firstAPIString(object, "typeName")
		title := cleanAPIText(firstAPIString(object, "title"))
		switch target.Kind {
		case backend.LinkFeed:
			if description := cleanAPIText(firstAPIString(object, "description")); description != "" {
				title, subtitle = description, title
			}
		case backend.LinkTopic, backend.LinkProduct, backend.LinkUser:
		default:
			continue
		}
		result.Items = append(result.Items, backend.BrowseHistoryItem{
			Target: target, Title: title, Subtitle: subtitle,
			LogoURL: normalizeCoolapkImage(firstAPIString(object, "logo")), ViewedAt: apiTime(object, "dateline"),
		})
	}
	return result, nil
}
