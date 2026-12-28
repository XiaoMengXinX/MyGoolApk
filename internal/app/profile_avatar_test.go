package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"app/internal/backend"
)

type avatarBackend struct {
	*fakeBackend
	url string
}

func (b avatarBackend) User(ctx context.Context, uid string) (backend.UserProfile, error) {
	p, err := b.fakeBackend.User(ctx, uid)
	p.Author.AvatarURL = b.url
	return p, err
}

func TestProfileAvatarOpensViewer(t *testing.T) {
	s := httptest.NewServer(http.NotFoundHandler())
	defer s.Close()
	app := start(t, avatarBackend{newFakeBackend(), s.URL + "/avatar.png"})
	app.OpenLinks("coolmarket://u/23")
	app.WaitFor("role:button 查看头像", time.Second)
	app.FastForward(time.Second)
	app.Press("role:button 查看头像")
	app.WaitFor("id:image-pager", time.Second)
}
