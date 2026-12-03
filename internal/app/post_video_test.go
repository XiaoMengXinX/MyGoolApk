package app

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"app/internal/backend"
)

type hostedVideoBackend struct {
	*fakeBackend
	resolves atomic.Int32
}

func (b *hostedVideoBackend) ResolveFeedVideo(_ context.Context, v backend.Video) (backend.Video, error) {
	b.resolves.Add(1)
	v.StreamURL = "https://media.example/current.mp4?sign=fixture"
	return v, nil
}

func TestInlineVideoAndHostedVideoActions(t *testing.T) {
	b := &hostedVideoBackend{fakeBackend: newFakeBackend()}
	b.feed.Video = &backend.Video{StreamParams: `{"fromType":"coolapkVideo"}`}
	app := start(t, b)
	app.Press("label:视频操作 >> nth=1")
	app.Find("role:menuitem 复制视频链接")
	app.Back()
	app.FastForward(time.Second)
	if shows(app, "id:comments-start") {
		t.Fatal("the video menu opened the post")
	}
	app.Press("role:button 查看视频帖子 >> nth=1")
	app.WaitFor("text:帖子 1", time.Second)
	app.FastForward(time.Second)
	app.Find("role:button 播放视频")
	if b.resolves.Load() != 0 || len(app.QueryMounted("id:inline-video")) != 0 {
		t.Fatal("opening the post started video playback")
	}
	app.Press("role:button 播放视频")
	app.WaitFor("id:inline-video", time.Second)
	app.Press("label:帖子操作")
	app.Press("role:menuitem 复制视频链接")
	settle(app)
	if app.Clipboard != "https://media.example/current.mp4?sign=fixture" {
		t.Errorf("clipboard %q", app.Clipboard)
	}
	app.FastForward(time.Second)
	app.Press("label:帖子操作")
	app.Press("role:menuitem 在浏览器打开")
	settle(app)
	if len(app.OpenedURLs) != 1 || app.OpenedURLs[0] != app.Clipboard {
		t.Errorf("external URLs %v", app.OpenedURLs)
	}
	app.FastForward(time.Second)
	app.Press("role:button 返回")
	app.FastForward(time.Second)
	if len(app.QueryMounted("id:inline-video")) != 0 {
		t.Fatal("leaving the post kept its player mounted")
	}
}
