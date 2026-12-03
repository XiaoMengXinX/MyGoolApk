package live

import (
	"context"
	"crypto/md5"
	"fmt"
	"strings"

	"app/internal/backend"

	coolapk "github.com/XiaoMengXinX/CoolapkApi-Go"
)

func (b *coolapkBackend) uploadImages(ctx context.Context, request coolapk.UploadPrepareRequest, photos []backend.UploadImage) (*coolapk.UploadPrepare, []string, error) {
	request.Files = make([]coolapk.UploadFile, len(photos))
	files := make([]coolapk.OSSFile, len(photos))
	for i, photo := range photos {
		request.Files[i] = coolapk.UploadFile{
			Name: photo.Name, Resolution: fmt.Sprintf("%dx%d", photo.Width, photo.Height),
			MD5: fmt.Sprintf("%x", md5.Sum(photo.Data)),
		}
		files[i] = coolapk.OSSFile{Data: photo.Data, ContentType: photo.MIME}
	}
	prepare, err := b.client.PrepareUploadWithCtx(ctx, request)
	if err != nil {
		return nil, nil, err
	}
	urls, err := coolapk.UploadToOSSWithCtx(ctx, prepare, files)
	return prepare, urls, err
}

func (b *coolapkBackend) uploadFeedImages(ctx context.Context, photos []backend.UploadImage) (string, error) {
	urls, err := b.feedImageURLs(ctx, photos)
	if err != nil {
		return "", fmt.Errorf("图片上传失败：%w", err)
	}
	return strings.Join(urls, ","), nil
}

func (b *coolapkBackend) feedImageURLs(ctx context.Context, photos []backend.UploadImage) ([]string, error) {
	urls := make([]string, len(photos))
	var local []backend.UploadImage
	var slots []int
	for i, photo := range photos {
		if photo.URL != "" {
			urls[i] = photo.URL
		} else {
			local = append(local, photo)
			slots = append(slots, i)
		}
	}
	if len(local) != 0 {
		_, uploaded, err := b.uploadImages(ctx, coolapk.UploadPrepareRequest{Bucket: "image", Dir: "feed", FeedType: "feed"}, local)
		if err != nil {
			return nil, err
		}
		for i, slot := range slots {
			urls[slot] = uploaded[i]
		}
	}
	return urls, nil
}

func (b *coolapkBackend) uploadArticle(ctx context.Context, draft *backend.ArticleDraft) (*coolapk.FeedArticle, error) {
	var files []backend.UploadImage
	cover := draft.Cover.URL != "" || len(draft.Cover.Data) != 0
	if cover {
		files = append(files, draft.Cover)
	}
	for _, block := range draft.Body {
		if block.Image != nil {
			files = append(files, *block.Image)
		}
	}
	urls, err := b.feedImageURLs(ctx, files)
	if err != nil {
		return nil, fmt.Errorf("图文图片上传失败：%w", err)
	}
	article := &coolapk.FeedArticle{Title: draft.Title}
	i := 0
	if cover {
		article.Cover = urls[0]
		i++
	}
	for _, block := range draft.Body {
		if block.Image == nil {
			article.Blocks = append(article.Blocks, coolapk.FeedArticleBlock{Type: "text", Message: block.Text})
		} else {
			article.Blocks = append(article.Blocks, coolapk.FeedArticleBlock{Type: "image", URL: urls[i], Description: block.Caption})
			i++
		}
	}
	return article, nil
}
