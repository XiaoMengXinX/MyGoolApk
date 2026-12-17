package main

import (
	"fmt"
	"strings"
	"unicode"

	"app/internal/backend"
)

// Keep punctuation significant for model and software names such as C++.
func normalized(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		if r >= '！' && r <= '～' {
			r -= '！' - '!'
		}
		return unicode.ToLower(r)
	}, s)
}

func keywords(query string) []string {
	terms := strings.Fields(query)
	for i, term := range terms {
		terms[i] = normalized(term)
	}
	return terms
}

type postKey struct {
	author, title, body, price string
	kind                       backend.PostKind
}

type searchFilter struct {
	terms                []string
	compact              bool
	ids                  map[string]bool
	posts                map[postKey]bool
	duplicates, filtered int
}

func (s *searchFilter) keep(e backend.PageEntry) bool {
	f := e.Feed
	title, body := normalized(f.Title), normalized(f.Content)
	if len(s.terms) > 0 {
		fields := strings.Join([]string{title, body, normalized(f.Author.Name)}, "\n")
		for _, term := range s.terms {
			if !strings.Contains(fields, term) {
				s.filtered++
				return false
			}
		}
	}
	// Comments on the same post share a feed ID but have distinct entry IDs.
	id := f.ID
	if f.Kind == backend.PostComment {
		id = e.ID
	}
	key := postKey{f.Author.ID, title, body, feedPrice(f), f.Kind}
	// Identical captions can belong to different photos or shared posts.
	plain := f.Author.ID != "" && body != "" && f.Kind != backend.PostComment &&
		len(f.Images) == 0 && f.Cover == nil && f.Video == nil && f.Link == nil && f.Forward == nil && f.Vote == nil
	if id != "" && s.ids[id] || plain && s.posts[key] {
		s.duplicates++
		return false
	}
	s.ids[id] = true
	if plain {
		s.posts[key] = true
	}
	return true
}

func suspectedAd(f *backend.Feed) bool {
	text := normalized(f.Title + " " + f.Content)
	for _, phrase := range []string{"付费推广", "广告合作", "有偿刷机", "有偿解锁", "远程刷机接单", "接单代刷", "加微咨询", "私聊报价"} {
		if strings.Contains(text, phrase) {
			return true
		}
	}
	return false
}

func writeCompactFeed(d *doc, f *backend.Feed) {
	text := strings.TrimSpace(f.Title)
	if text == "" {
		text = strings.TrimSpace(f.Content)
		for i, r := range text {
			if strings.ContainsRune("。！？!?\n", r) {
				end := i + len(string(r))
				if end < len(text) {
					text = text[:end] + "…"
				}
				break
			}
		}
	}
	d.line("- [%s %s](%s) %s", f.ShareLabel(), f.ID, feedURL(f.ID, ""),
		joinParts(shareText(oneLine(text)), f.Author.Name, formatTime(f.PublishedAt),
			fmt.Sprintf("赞 %d 评论 %d", f.Stats.Likes, f.Stats.Comments), feedPrice(f)))
}

func renderSearch(entries []backend.PageEntry, in searchIn) string {
	filter := searchFilter{compact: in.Compact, ids: make(map[string]bool), posts: make(map[postKey]bool)}
	if in.Strict {
		filter.terms = keywords(in.Query)
	}
	var d doc
	for _, e := range entries {
		writeEntry(&d, e, &filter)
	}
	if filter.filtered > 0 || filter.duplicates > 0 {
		if d.Len() == 0 {
			d.line("本页筛选后没有帖子，可关闭 strict 或继续翻页。")
		}
		d.line("本页过滤未匹配帖子 %d 条，合并重复结果 %d 条。", filter.filtered, filter.duplicates)
	}
	return d.String()
}
