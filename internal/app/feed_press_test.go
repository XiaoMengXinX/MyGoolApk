package app

import (
	"strconv"
	"testing"

	"github.com/nsgo-dev/nsgo/core"

	"app/internal/backend"
)

func TestFeedDecorationsOpenPost(t *testing.T) {
	for _, tc := range []struct {
		kind backend.PostKind
		hit  string
	}{
		{backend.PostTrade, "¥6300"},
		{backend.PostTrade, "二手"},
		{backend.PostArticle, "图文标题"},
		{backend.PostQuestion, "3 个回答"},
		{backend.PostAnswer, "图文标题"},
	} {
		t.Run(tc.kind.Label()+"/"+tc.hit, func(t *testing.T) {
			b := newFakeBackend()
			b.feed.Kind, b.feed.Title, b.feed.Price, b.feed.Answers = tc.kind, "图文标题", "¥6300", 3
			app := start(t, b)
			// The neighbouring tabs show the post too, out of sight.
			sel := "text:" + tc.hit
			for i, v := range app.Query(sel) {
				if x := v.WindowFrame().Origin.X; x >= 0 && x < 360 {
					sel += " >> nth=" + strconv.Itoa(i)
					break
				}
			}
			size := app.Find(sel).Bounds().Size
			app.PressAt(sel, core.Point{X: size.Width / 2, Y: size.Height / 2})
			settle(app)
			if !shows(app, "text:帖子 1") {
				t.Fatalf("pressing %q did not open the post", tc.hit)
			}
		})
	}
}

func TestQuotedPostDecorationsOpenSource(t *testing.T) {
	for _, hit := range []struct {
		name, selector string
		at             core.Point
	}{
		{"author", "text:@原作者", core.Point{X: 8, Y: 8}},
		{"thumbnail", "role:button 查看原帖", core.Point{X: 32, Y: 32}},
	} {
		t.Run(hit.name, func(t *testing.T) {
			b := newFakeBackend()
			b.feed.Kind = backend.PostComment
			b.feed.Forward = &backend.Forward{ID: "42", Author: backend.Author{Name: "原作者"},
				Content: "原帖内容", Images: []backend.Image{{}}}
			app := start(t, b)
			app.PressAt(hit.selector+" >> nth=0", hit.at)
			settle(app)
			app.Find("text:帖子 42")
		})
	}
}
