package live

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"app/internal/backend"

	coolapk "github.com/XiaoMengXinX/CoolapkApi-Go"
)

func feedSupportsEditing(object map[string]any) bool {
	kind := firstAPIString(object, "feedType")
	return (kind == "feed" || kind == "feedArticle") && apiInt(object, "media_type") == 0 &&
		apiInt(object, "forwardid") == 0
}

func (b *coolapkBackend) FeedEdit(ctx context.Context, id string) (backend.FeedDraft, error) {
	object, err := b.feedEditObject(ctx, id)
	if err != nil {
		return backend.FeedDraft{}, err
	}
	post := feedFromObject(object)
	if post.ID != id || !post.Editable {
		return backend.FeedDraft{}, errors.New("这篇帖子无法编辑")
	}
	draft := backend.FeedDraft{
		EditID: id, EditVersion: apiInt(object, "change_count"),
		Message: backend.PostEditorSource(firstAPIString(object, "message")), BigCover: post.BigCover,
	}
	if post.IsArticle {
		article := &backend.ArticleDraft{Title: post.Title}
		if post.Cover != nil {
			article.Cover = existingFeedImage(*post.Cover)
		}
		var blocks []coolapk.FeedArticleBlock
		if json.Unmarshal([]byte(firstAPIString(object, "message_raw_output")), &blocks) != nil || len(blocks) == 0 {
			return backend.FeedDraft{}, errors.New("无法读取图文正文")
		}
		for _, block := range blocks {
			switch block.Type {
			case "text":
				source := backend.PostEditorSource(strings.ReplaceAll(block.Message, "<!--break-->", ""))
				article.Body = append(article.Body, backend.ArticleDraftBlock{Text: source})
			case "image":
				photo := backend.UploadImage{URL: normalizeCoolapkImage(block.URL)}
				if photo.URL == "" {
					return backend.FeedDraft{}, errors.New("无法读取图文图片")
				}
				article.Body = append(article.Body, backend.ArticleDraftBlock{Image: &photo, Caption: block.Description})
			default:
				return backend.FeedDraft{}, errors.New("这篇图文包含编辑器无法保留的内容")
			}
		}
		draft.Article = article
	} else {
		for _, image := range post.Images {
			draft.Images = append(draft.Images, existingFeedImage(image))
		}
	}
	return draft, nil
}

func (b *coolapkBackend) feedEditObject(ctx context.Context, id string) (map[string]any, error) {
	response, err := b.client.GetFeedEditWithCtx(ctx, id)
	if err != nil {
		return nil, err
	}
	return decodeAPIObject(response.Data)
}

func existingFeedImage(image backend.Image) backend.UploadImage {
	return backend.UploadImage{URL: image.URL, Width: image.Width, Height: image.Height}
}

func (b *coolapkBackend) FeedChanges(ctx context.Context, id string, page int) ([]backend.FeedChange, error) {
	response, err := b.client.GetFeedChangeHistoryWithCtx(ctx, id, page)
	objects, err := listObjects(response, err)
	if err != nil {
		return nil, err
	}
	changes := make([]backend.FeedChange, 0, len(objects))
	for _, object := range objects {
		if id := apiID(object); id != "" {
			title := firstAPIString(object, "title", "message_title")
			if title == "" {
				title = cleanAPIText(firstAPIString(object, "message"))
			}
			changes = append(changes, backend.FeedChange{
				ID: id, Title: title, Time: apiTime(object, "dateline"),
				History: apiInt(object, "isHistory") == 1, Private: apiInt(object, "publish_status") == 1,
			})
		}
	}
	return changes, nil
}

func (b *coolapkBackend) FeedChangeVersion(ctx context.Context, historyID string) (backend.Feed, error) {
	response, err := b.client.GetFeedChangeVersionWithCtx(ctx, historyID)
	if err != nil {
		return backend.Feed{}, err
	}
	object, err := decodeAPIObject(response.Data)
	if err != nil {
		return backend.Feed{}, err
	}
	feed := feedFromObject(object)
	feed.Markup = firstAPIString(object, "message")
	return feed, nil
}

func (b *coolapkBackend) SetFeedPrivate(ctx context.Context, id string, private bool) error {
	_, err := b.client.SetFeedPrivateWithCtx(ctx, id, private)
	return err
}

func (b *coolapkBackend) ProfilePinnedFeeds(ctx context.Context, uid string) ([]string, error) {
	response, err := b.client.GetUserFeedWithCtx(ctx, uid, coolapk.ListRequest{Page: 1})
	objects, err := listObjects(response, err)
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, object := range objects {
		if apiInt(object, "isStickTop") == 1 {
			ids = append(ids, apiID(object))
		}
	}
	return ids, nil
}

func (b *coolapkBackend) SetProfileFeedPinned(ctx context.Context, uid, id string, pinned bool) error {
	_, err := b.client.SetProfileFeedPinnedWithCtx(ctx, uid, id, pinned)
	return err
}

func (b *coolapkBackend) SetFeedReplyPinned(ctx context.Context, feedID, replyID string, pinned bool) error {
	_, err := b.client.SetFeedReplyPinnedWithCtx(ctx, feedID, replyID, pinned)
	return err
}
