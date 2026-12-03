package live

import "context"

func (b *coolapkBackend) LivePhotoVideoURL(ctx context.Context, cover string) (string, error) {
	return b.client.LivePhotoVideoURL(ctx, cover)
}
