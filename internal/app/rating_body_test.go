package app

import (
	"fmt"
	"testing"
	"time"

	"app/internal/backend"
)

func TestRatingBodyWithPlainMessage(t *testing.T) {
	b := newFakeBackend()
	b.feed.Kind, b.feed.Rating = backend.PostRating, &backend.FeedRating{Stars: 4}
	b.feed.Markup = "<b>点评正文</b>"
	b.feed.Images = []backend.Image{{Width: 1200, Height: 800}}
	app := start(t, b)
	if !shows(app, "text:第一条") {
		t.Fatal("missing rating preview")
	}
	openCard(app)
	app.WaitFor("id:post-body >> text:点评正文", time.Second)
	app.Find("id:post-body >> text:评分")
	list := detailList(t, app.Find("id:post-body"))
	app.FindMounted(fmt.Sprintf("view:%d >> role:button 查看图片", list.ID))
}

func TestRatingBodyPrefersSectionsAndArticleToSummary(t *testing.T) {
	for _, tc := range []struct {
		name     string
		sections []backend.RatingSection
		blocks   []backend.Block
	}{
		{"sections", []backend.RatingSection{{Title: "体验", Text: "点评正文", Markup: "<b>点评正文</b>"}}, nil},
		{"article", nil, []backend.Block{{Kind: backend.BlockText, Text: "点评正文", Markup: "<b>点评正文</b>"}, {Kind: backend.BlockImage, Image: backend.Image{Width: 1200, Height: 800}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := newFakeBackend()
			b.feed.Kind, b.feed.Rating = backend.PostRating, &backend.FeedRating{Stars: 4, Sections: tc.sections}
			b.feed.Markup, b.feed.Blocks = "重复摘要", tc.blocks
			app := start(t, b)
			openCard(app)
			app.WaitFor("id:post-body >> text:点评正文", time.Second)
			app.Find("id:post-body >> text:评分")
			if shows(app, "id:post-body >> text:重复摘要") {
				t.Fatal("rating repeated its summary")
			}
			if len(tc.blocks) > 0 {
				app.FindMounted("id:post-body >> role:button 查看图片")
			}
		})
	}
}

func TestRatingCardKeepsInlinePicturesWhenOpeningDetail(t *testing.T) {
	b := newFakeBackend()
	f := &b.feed
	f.Kind, f.Rating = backend.PostRating, &backend.FeedRating{Stars: 5}
	f.Images = []backend.Image{{Width: 800, Height: 600}}
	f.Blocks = []backend.Block{{Kind: backend.BlockText, Text: f.Content}, {Kind: backend.BlockImage, Image: f.Images[0], Caption: "样张"}}
	app := start(t, b)
	if !shows(app, "role:button 查看图片") || !shows(app, "text:第一条") {
		t.Fatal("missing card preview")
	}
	openCard(app)
	app.WaitFor("id:post-body >> text:样张", time.Second)
	list := detailList(t, app.Find("id:post-body"))
	if got := len(app.QueryMounted(fmt.Sprintf("view:%d >> role:button 查看图片", list.ID))); got != 1 {
		t.Fatalf("detail shows %d pictures, want 1", got)
	}
}

func TestRatingBodyOpensFullGallery(t *testing.T) {
	for _, inline := range []int{0, 1} {
		t.Run(fmt.Sprintf("inline-%d", inline), func(t *testing.T) {
			b := newFakeBackend()
			f := &b.feed
			f.Kind, f.Rating = backend.PostRating, &backend.FeedRating{Stars: 5}
			f.Images = []backend.Image{{URL: "a.jpg", Width: 800, Height: 200}, {URL: "b.jpg", Width: 800, Height: 200}}
			f.Blocks = []backend.Block{{Kind: backend.BlockImage, Image: f.Images[inline], Caption: "样张"}}
			app := start(t, b)
			openCard(app)
			app.WaitFor("id:post-body >> text:样张", time.Second)
			list := detailList(t, app.Find("id:post-body"))
			pictures := app.QueryMounted(fmt.Sprintf("view:%d >> role:button 查看图片", list.ID))
			if len(pictures) != 2 {
				t.Fatalf("detail shows %d pictures, want 2", len(pictures))
			}
			for i, index := range []int{inline, 1 - inline} {
				app.Press(fmt.Sprintf("view:%d", pictures[i].ID))
				app.WaitFor(fmt.Sprintf("text:%d / 2", index+1), time.Second)
				app.Back()
				app.FastForward(time.Second)
			}
		})
	}
}
