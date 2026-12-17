package main

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"app/internal/backend"
)

func (t tools) replies(ctx context.Context, q backend.ReplyQuery, cursor, keyword string) (string, error) {
	pos, err := decodeCursor(cursor)
	if err != nil {
		return "", err
	}
	q.Page, q.Cursor = pos.Page, pos.cursor()
	page, err := t.b.Replies(ctx, q)
	if err != nil {
		return "", err
	}
	return withMore(replyResults(page.Replies, keyword), page.HasMore, pos.next(page.Cursor, "")), nil
}

// A dot separates the two base64url cursors. An empty half marks a finished list.
func (t tools) smartReplies(ctx context.Context, q backend.ReplyQuery, cursor, keyword string) (string, error) {
	var cursors [2]string
	if cursor != "" {
		var ok bool
		cursors[0], cursors[1], ok = strings.Cut(cursor, ".")
		if !ok || cursors == [2]string{} {
			return "", errors.New("请使用 sort=smart 返回的 cursor")
		}
	}
	var next [2]string
	var rows []backend.Reply
	seen := make(map[string]int)
	for i, sort := range []backend.ReplySort{backend.RepliesAuthor, backend.RepliesHot} {
		if cursor != "" && cursors[i] == "" {
			continue
		}
		pos, err := decodeCursor(cursors[i])
		if err != nil {
			return "", err
		}
		q.Page, q.Cursor, q.Sort = pos.Page, pos.cursor(), sort
		page, err := t.b.Replies(ctx, q)
		if err != nil {
			return "", err
		}
		if page.HasMore {
			next[i] = encodeCursor(pos.next(page.Cursor, ""))
		}
		for _, r := range page.Replies {
			if j, ok := seen[r.ID]; ok {
				// The two lists can include different previews of the same thread.
				mergeThread(&rows[j], r)
				continue
			}
			seen[r.ID] = len(rows)
			rows = append(rows, r)
		}
	}
	var more string
	if next != [2]string{} {
		more = next[0] + "." + next[1]
	}
	return withCursor(replyResults(rows, keyword), more), nil
}

func mergeThread(dst *backend.Reply, src backend.Reply) {
	seen := make(map[string]bool)
	for _, child := range dst.Children {
		seen[child.ID] = true
	}
	for _, child := range src.Children {
		if !seen[child.ID] {
			dst.Children = append(dst.Children, child)
			seen[child.ID] = true
		}
	}
	dst.IsAuthor = dst.IsAuthor || src.IsAuthor
	dst.ChildrenTotal = max(dst.ChildrenTotal, src.ChildrenTotal)
	dst.ChildrenHasMore = dst.ChildrenTotal > len(dst.Children) ||
		dst.ChildrenTotal == 0 && (dst.ChildrenHasMore || src.ChildrenHasMore)
}

func replyResults(rows []backend.Reply, keyword string) string {
	terms := keywords(keyword)
	if len(terms) == 0 {
		return renderReplies(rows)
	}
	matches := func(r backend.Reply) bool {
		body := normalized(r.Content)
		for _, term := range terms {
			if strings.Contains(body, term) {
				return true
			}
		}
		return false
	}
	var hits []backend.Reply
	var unexpanded []string
	for _, r := range rows {
		if r.ChildrenHasMore || r.ChildrenTotal > len(r.Children) {
			unexpanded = append(unexpanded, r.ID)
		}
		if !matches(r) {
			var children []backend.Reply
			for _, c := range r.Children {
				if matches(c) {
					children = append(children, c)
				}
			}
			if len(children) == 0 {
				continue
			}
			r.Children = children
		}
		hits = append(hits, r)
	}
	text := fmt.Sprintf("本次读取 %d 条，含关键词的评论串 %d 条。", len(rows), len(hits))
	if len(unexpanded) > 0 {
		text += "\n以下评论的楼中楼仅检索了随附内容，可用 get_reply_thread 按 reply_id 继续查找：" + strings.Join(unexpanded, "、")
	}
	return text + "\n\n" + renderReplies(hits)
}
