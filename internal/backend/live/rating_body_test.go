package live

import (
	"slices"
	"testing"

	"app/internal/backend"
)

func TestRatingBodySectionOrder(t *testing.T) {
	for _, tc := range []struct {
		name  string
		order any
		want  []string
	}{
		{"missing", nil, []string{"续航", "亮点", "体验"}},
		{"explicit", `["体验","续航","亮点"]`, []string{"体验", "续航", "亮点"}},
		{"partial", `["亮点","亮点","空段","未知"]`, []string{"亮点", "续航", "体验"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := feedFromObject(map[string]any{
				"feedType": "rating", "star": "4", "message": "摘要",
				"v4_rating_message":     `{"续航":"一天","空段":"  ","亮点":"<b>屏幕</b>","体验":"顺畅"}`,
				"v4_rating_message_key": tc.order,
				"picArr":                []any{"https://image.coolapk.com/a.jpg"},
			})
			var titles []string
			for _, section := range f.Rating.Sections {
				titles = append(titles, section.Title)
				if section.Title == "亮点" && (section.Text != "屏幕" || section.Markup != "<b>屏幕</b>") {
					t.Errorf("section = %+v", section)
				}
			}
			if !slices.Equal(titles, tc.want) || len(f.Images) != 1 || f.Rating.Stars != 4 {
				t.Fatalf("titles = %v, pictures = %d, stars = %d", titles, len(f.Images), f.Rating.Stars)
			}
		})
	}
}

func TestRatingBodyArticlePictures(t *testing.T) {
	f := feedFromObject(map[string]any{
		"feedType": "rating", "star": "5",
		"message_raw_output": `[{"type":"text","message":"<b>图文正文</b>"},{"type":"image","url":"https://image.coolapk.com/a.jpg","description":"图注"}]`,
		"picArr":             []any{"https://image.coolapk.com/a.jpg", "https://image.coolapk.com/b.jpg"},
	})
	if f.Content != "图文正文" || len(f.Blocks) != 2 || f.Blocks[0].Text != "图文正文" || f.Blocks[1].Kind != backend.BlockImage || f.Blocks[1].Caption != "图注" {
		t.Fatalf("blocks = %+v", f.Blocks)
	}
	if len(f.Images) != 2 || f.Images[0].URL != "https://image.coolapk.com/a.jpg" || f.Images[1].URL != "https://image.coolapk.com/b.jpg" {
		t.Fatalf("preview pictures = %+v", f.Images)
	}
}

func TestRatingBodyPicturesAlongsideMessage(t *testing.T) {
	f := feedFromObject(map[string]any{
		"feedType": "rating", "star": "5", "message": "文字点评",
		"comment_general_pic": "http://image.coolapk.com/a.jpg,https://image.coolapk.com/b.jpg",
		"message_raw_output":  `[{"type":"image","url":"https://image.coolapk.com/a.jpg"}]`,
	})
	if len(f.Blocks) != 2 || f.Blocks[0].Text != "文字点评" || len(f.Images) != 2 || f.Images[0].URL != "https://image.coolapk.com/a.jpg" || f.Images[1].URL != "https://image.coolapk.com/b.jpg" {
		t.Fatalf("blocks = %+v, pictures = %+v, text = %q", f.Blocks, f.Images, f.Content)
	}
}

func TestRatingBodyStructuredFields(t *testing.T) {
	f := feedFromObject(map[string]any{
		"feedType": "rating", "star": "4",
		"v4_rating_message":     map[string]any{"亮点": "屏幕", "续航": "一天"},
		"v4_rating_message_key": []any{"续航", "亮点"},
		"message_raw_output":    `[{"type":"text","message":"摘要"},{"type":"image","url":"https://image.coolapk.com/a.jpg"}]`,
	})
	if len(f.Rating.Sections) != 2 || f.Rating.Sections[0].Title != "续航" || len(f.Blocks) != 0 || len(f.Images) != 1 {
		t.Fatalf("sections = %+v, blocks = %+v, images = %+v", f.Rating.Sections, f.Blocks, f.Images)
	}
}
