package main

import (
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"app/internal/backend"
)

// The tools answer in Markdown. Every post, user and topic carries the ID
// or name the other tools take, so a client can follow it.

type doc struct{ strings.Builder }

func (d *doc) line(format string, args ...any) {
	fmt.Fprintf(d, format, args...)
	d.WriteByte('\n')
}

func (d *doc) blank() { d.WriteByte('\n') }

func formatTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Local().Format("2006-01-02 15:04")
}

func joinParts(parts ...string) string {
	var kept []string
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			kept = append(kept, p)
		}
	}
	return strings.Join(kept, " | ")
}

func authorLabel(a backend.Author) string {
	if a.ID == "" {
		return a.Name
	}
	return fmt.Sprintf("%s (UID %s)", a.Name, a.ID)
}

const shareSite = "https://www.coolapk1s.com"

func webURL(raw string) string {
	t := backend.ResolveLink(raw)
	switch t.Kind {
	case backend.LinkFeed:
		return feedURL(t.Param, t.ReplyID)
	case backend.LinkUser:
		return shareSite + "/u/" + url.PathEscape(t.Param)
	case backend.LinkTopic:
		return shareSite + "/t/" + url.PathEscape(t.Param)
	case backend.LinkProduct:
		return shareSite + "/product/" + t.Param
	}
	if t.URL != "" {
		return t.URL
	}
	return raw
}

// markupMarkdown converts a detail's message to text, paragraph by
// paragraph: RichTextFromAPI flattens the blank lines between them, as a
// card shows the text.
func markupMarkdown(markup, plain string, spans []backend.RichSpan) string {
	if strings.TrimSpace(markup) == "" {
		return richMarkdown(spans, plain)
	}
	var paragraphs []string
	for _, p := range strings.Split(markup, "\n\n") {
		text, rich := backend.RichTextFromAPI(p)
		if md := richMarkdown(rich, text); md != "" {
			paragraphs = append(paragraphs, md)
		}
	}
	return strings.Join(paragraphs, "\n\n")
}

// Restrict bare links to prose boundaries so a URL in another site's query stays intact.
var bareShareLink = regexp.MustCompile(`(?i)(^|[[:space:]：（(【<，。])https?://(?:(?:www|m)\.)?coolapk\.com/(feed|picture|t|u|product)/`)

func shareText(text string) string {
	return bareShareLink.ReplaceAllString(text, "${1}"+shareSite+"/${2}/")
}

func markdownLink(label, raw string) string {
	link := webURL(raw)
	if label == raw || label == "" {
		return link
	}
	return fmt.Sprintf("[%s](%s)", shareText(label), link)
}

func richMarkdown(spans []backend.RichSpan, plain string) string {
	if len(spans) == 0 {
		return shareText(strings.TrimSpace(plain))
	}
	var b strings.Builder
	for _, s := range spans {
		if s.Kind == backend.SpanLink && s.URL != "" {
			b.WriteString(markdownLink(s.Text, s.URL))
		} else {
			b.WriteString(shareText(s.Text))
		}
	}
	return strings.TrimSpace(b.String())
}

func statsLine(s backend.Stats) string {
	return fmt.Sprintf("赞 %d | 评论 %d | 转发 %d | 收藏 %d", s.Likes, s.Comments, s.Forwards, s.Favorites)
}

func writeImages(d *doc, images []backend.Image) {
	for _, img := range images {
		d.line("![](%s)", img.URL)
	}
}

func feedURL(id, replyID string) string {
	link := shareSite + "/feed/" + id
	if replyID != "" {
		link += "?rid=" + replyID
	}
	return link
}

func feedPrice(f *backend.Feed) string {
	var purchase string
	if p := f.PurchasePrice; p != nil {
		purchase = joinParts("到手价 "+p.Amount, p.Configuration)
	}
	return joinParts(purchase, labeled("二手标价 ", f.Price), f.TradeSource, f.TradePlace)
}

// writeFeedSummary writes a post as a list shows it.
func writeFeedSummary(d *doc, f *backend.Feed) {
	d.line("### [%s %s](%s)", f.ShareLabel(), f.ID, feedURL(f.ID, f.ReplyID))
	d.line("%s", joinParts(authorLabel(f.Author), formatTime(f.PublishedAt), f.Source, targetLabel(f.Target)))
	if f.Title != "" {
		d.line("**%s**", f.Title)
	}
	if price := feedPrice(f); price != "" {
		d.line("%s", price)
	}
	if f.Kind == backend.PostComment {
		d.line("（评论）")
	}
	if text := richMarkdown(f.Rich, f.Content); text != "" {
		d.line("%s", text)
	}
	if f.Rating != nil {
		d.line("评分 %d/5 %s", f.Rating.Stars, f.Rating.Word)
	}
	if n := len(f.Images); n > 0 {
		d.line("图片 %d 张", n)
	}
	if f.Video != nil {
		d.line("视频：%s", f.Video.Title)
	}
	if f.Link != nil {
		d.line("链接：%s", markdownLink(f.Link.Title, f.Link.URL))
	}
	if f.Vote != nil {
		d.line("投票：%s", f.Vote.Title)
	}
	if f.Question != nil {
		d.line("回答的问题：%s（ID %s）", f.Question.Title, f.Question.ID)
	}
	if f.Forward != nil {
		label := "转发"
		if f.Kind == backend.PostComment {
			label = "原帖"
		}
		d.line("> %s %s：%s", label, authorLabel(f.Forward.Author), oneLine(richMarkdown(f.Forward.Rich, f.Forward.Content)))
	}
	d.line("%s", statsLine(f.Stats))
	if r := f.HotReply; r != nil {
		d.line("> 热评 %s（%d赞）：%s", authorLabel(r.Author), r.Likes, oneLine(richMarkdown(r.Rich, r.Content)))
	}
}

func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func targetLabel(t *backend.Target) string {
	if t == nil || t.Title == "" {
		return ""
	}
	if t.Product {
		return fmt.Sprintf("数码 %s（product_id %s）", t.Title, t.ID)
	}
	return "话题 " + t.Title
}

// renderFeed writes a post's detail.
func renderFeed(f backend.Feed, replyID string) string {
	var d doc
	title := f.Title
	if title == "" {
		title = f.ShareLabel() + " " + f.ID
	}
	d.line("# %s", title)
	d.blank()
	d.line("- ID：%s", f.ID)
	d.line("- 类型：%s", f.ShareLabel())
	d.line("- 作者：%s", authorLabel(f.Author))
	d.line("- 发布：%s", joinParts(formatTime(f.PublishedAt), f.Device, f.Location))
	if f.Edited {
		d.line("- 已编辑")
	}
	if t := targetLabel(f.Target); t != "" {
		d.line("- 所属：%s", t)
	}
	if len(f.Tags) > 0 {
		d.line("- 话题标签：%s", strings.Join(f.Tags, "、"))
	}
	if price := feedPrice(&f); price != "" {
		d.line("- %s", price)
	}
	if f.Question != nil {
		d.line("- 回答的问题：%s（ID %s，%d 个回答）", f.Question.Title, f.Question.ID, f.Question.Answers)
	}
	if f.Kind == backend.PostQuestion {
		d.line("- 回答 %d | 关注 %d（用 get_replies of=answers 读取回答）", f.Answers, f.Followers)
	}
	d.line("- 互动：%s", statsLine(f.Stats))
	d.line("- 网址：%s", feedURL(f.ID, replyID))
	d.blank()

	if f.Cover != nil {
		d.line("![封面](%s)", f.Cover.URL)
		d.blank()
	}
	if len(f.Blocks) > 0 {
		for _, b := range f.Blocks {
			switch b.Kind {
			case backend.BlockText:
				d.line("%s", markupMarkdown(b.Markup, b.Text, b.Rich))
			case backend.BlockImage:
				d.line("![%s](%s)", b.Caption, b.Image.URL)
			case backend.BlockLink:
				if b.Link != nil {
					d.line("%s", markdownLink(b.Link.Title, b.Link.URL))
				}
			}
			d.blank()
		}
	} else if f.Rating != nil && len(f.Rating.Sections) > 0 {
		// A rating's sections below are its text.
	} else if text := markupMarkdown(f.Markup, f.Content, f.Rich); text != "" {
		d.line("%s", text)
		d.blank()
	}
	if r := f.Rating; r != nil {
		d.line("## 点评")
		owner := ""
		if r.Owner {
			owner = "（机主）"
		}
		d.line("总评 %d/5 %s%s", r.Stars, r.Word, owner)
		for _, s := range r.Sides {
			d.line("- %s %d/5 %s", s.Name, s.Stars, s.Word)
		}
		for _, s := range r.Sections {
			d.line("### %s", s.Title)
			d.line("%s", markupMarkdown(s.Markup, s.Text, s.Rich))
		}
		d.blank()
	}
	if images := f.ImagesOutsideBody(); len(images) > 0 && (len(f.Blocks) == 0 || f.Kind == backend.PostRating) {
		writeImages(&d, images)
		d.blank()
	}
	if v := f.Video; v != nil {
		// Titles of videos from other sites keep their line breaks escaped.
		d.line("视频：%s %s", oneLine(strings.ReplaceAll(v.Title, `\n`, " ")), v.URL)
		d.blank()
	}
	if l := f.Link; l != nil && (f.Video == nil || l.URL != f.Video.URL) {
		d.line("外链：%s %s", markdownLink(l.Title, l.URL), l.Subtitle)
		d.blank()
	}
	if v := f.Vote; v != nil {
		writeVote(&d, v)
	}
	if fw := f.Forward; fw != nil {
		d.line("## 转发原文")
		if fw.ID != "" {
			d.line("动态 %s", fw.ID)
		}
		d.line("%s：%s", authorLabel(fw.Author), richMarkdown(fw.Rich, fw.Content))
		writeImages(&d, fw.Images)
		d.blank()
	}
	if len(f.Pinned) > 0 {
		d.line("## 置顶评论")
		for _, r := range f.Pinned {
			writeReply(&d, r)
		}
	}
	return d.String()
}

func writeVote(d *doc, v *backend.Vote) {
	d.line("## 投票：%s", v.Title)
	state := "进行中"
	if v.Expired {
		state = "已结束"
	}
	d.line("%s", joinParts(state, fmt.Sprintf("%d 人参与", v.Voters), fmt.Sprintf("%d 条观点", v.Opinions),
		fmt.Sprintf("最多选 %d 项", v.MaxSelect), labeled("截止 ", formatTime(v.EndsAt))))
	for _, o := range v.Options {
		if v.Counted {
			d.line("- %s：%d 票", o.Text, o.Votes)
		} else {
			d.line("- %s", o.Text)
		}
	}
	if !v.Counted {
		d.line("（票数仅对已投票的账号公开）")
	}
	d.line("（用 get_replies of=opinions 读取观点）")
	d.blank()
}

func writeReply(d *doc, r backend.Reply) {
	flags := ""
	if r.IsAuthor {
		flags += " [楼主]"
	}
	if r.Pinned {
		flags += " [置顶]"
	}
	d.line("### 评论 %s%s", r.ID, flags)
	d.line("%s", joinParts(authorLabel(r.Author), formatTime(r.CreatedAt), fmt.Sprintf("%d赞", r.Likes)))
	text := richMarkdown(r.Rich, r.Content)
	if r.ReplyToName != "" && r.ParentReplyID != "" {
		text = "回复 " + r.ReplyToName + "：" + text
	}
	d.line("%s", text)
	writeImages(d, r.Images)
	for _, c := range r.Children {
		line := richMarkdown(c.Rich, c.Content)
		if c.ReplyToName != "" {
			line = "回复 " + c.ReplyToName + "：" + line
		}
		author := authorLabel(c.Author)
		if c.IsAuthor {
			author += " [楼主]"
		}
		d.line("> 楼中楼 %s %s：%s", c.ID, author, oneLine(line))
		writeImages(d, c.Images)
	}
	if r.ChildrenHasMore && r.ChildrenTotal <= len(r.Children) {
		d.line("（用 get_reply_thread reply_id=%s 继续读取楼中楼）", r.ID)
	} else if r.ChildrenTotal > len(r.Children) {
		d.line("（共 %d 条回复，用 get_reply_thread reply_id=%s 读取全部）", r.ChildrenTotal, r.ID)
	}
	d.blank()
}

func renderReplies(rows []backend.Reply) string {
	var d doc
	for _, r := range rows {
		switch {
		case r.Answer != nil:
			writeFeedSummary(&d, r.Answer)
			d.blank()
		case r.Opinion != nil:
			writeFeedSummary(&d, r.Opinion)
			d.blank()
		default:
			writeReply(&d, r)
		}
	}
	return d.String()
}

// writeEntry writes one row of a server list.
func writeEntry(d *doc, e backend.PageEntry, search *searchFilter) {
	switch e.Kind {
	case backend.EntryFeed, backend.EntryNews:
		if e.Feed == nil {
			return
		}
		if search != nil {
			if !search.keep(e) {
				return
			}
			if suspectedAd(e.Feed) {
				d.line("[疑似广告]")
			}
			if search.compact {
				writeCompactFeed(d, e.Feed)
				return
			}
		}
		if e.Kind == backend.EntryNews && e.Title != "" {
			d.line("**%s**", e.Title)
		}
		if e.Pinned {
			d.line("[置顶]")
		}
		writeFeedSummary(d, e.Feed)
	case backend.EntryProduct:
		// The subtitle repeats the all-user score beside Score, which the
		// official client leaves out of a product row.
		d.line("### 数码 %s（product_id %s）", e.Title, e.ID)
		d.line("%s", joinParts(labeled("评分 ", e.Score), labeled("热度 ", e.Hot), labeled("讨论 ", e.Discussions)))
	case backend.EntryCategory, backend.EntryLink, backend.EntryOfflineEvent:
		writeLinkEntry(d, e)
	case backend.EntryCard:
		if e.Card != nil {
			writeCard(d, e.Card, search)
		}
	default:
		return
	}
	d.blank()
}

func labeled(label, value string) string {
	if value == "" {
		return ""
	}
	return label + value
}

func writeLinkEntry(d *doc, e backend.PageEntry) {
	t := backend.ResolveLink(e.URL)
	switch {
	case strings.HasPrefix(e.ID, "user:"):
		d.line("### 用户 %s (UID %s)", e.Title, strings.TrimPrefix(e.ID, "user:"))
	case t.Kind == backend.LinkTopic:
		d.line("### 话题 %s", t.Param)
	case t.Kind == backend.LinkPage || strings.HasPrefix(e.URL, "#/") || strings.HasPrefix(e.URL, "/page"):
		d.line("### %s（get_page url=%s）", e.Title, pageParam(e.URL, t))
	default:
		d.line("### %s %s", e.Title, webURL(e.URL))
	}
	if line := joinParts(e.Subtitle, labeled("评分 ", e.Score)); line != "" {
		d.line("%s", line)
	}
}

// pageParam is the url get_page takes for a link to a server list.
func pageParam(raw string, t backend.LinkTarget) string {
	if t.Kind == backend.LinkPage {
		return t.Param
	}
	return raw
}

func writeCard(d *doc, c *backend.Card, search *searchFilter) {
	if c.Kind == backend.CardFab {
		return
	}
	if c.Title != "" {
		d.line("### %s", c.Title)
	}
	if c.Kind == backend.CardLowestPrice {
		d.line("当前最低价 %s", c.Price)
	}
	if c.Subtitle != "" {
		d.line("%s", c.Subtitle)
	}
	if len(c.Note) > 0 {
		d.line("%s", richMarkdown(c.Note, ""))
	}
	if c.URL != "" {
		d.line("更多：%s", itemTarget(c.URL))
	}
	for i, item := range c.Items {
		hot := item.Hot
		if strings.Contains(item.Subtitle, hot) {
			hot = ""
		}
		name := joinParts(item.Title, item.Subtitle, labeled("评分 ", item.Rating.Score), hot)
		if c.Ranked {
			name = strconv.Itoa(i+1) + ". " + name
		}
		if item.URL != "" {
			d.line("- %s → %s", name, itemTarget(item.URL))
		} else {
			d.line("- %s", name)
		}
	}
	for _, e := range c.Results {
		writeEntry(d, e, search)
	}
}

// searchTabs are the result tabs a combined search links its groups to.
var searchTabs = map[string]string{
	"tab://feed": "feed", "tab://feedTopic": "topic", "tab://product": "product",
	"tab://user": "user", "tab://ershou": "trade", "tab://ask": "question",
}

// itemTarget names where a card's link leads in the terms of the tools.
func itemTarget(raw string) string {
	if kind, ok := searchTabs[raw]; ok {
		return "同一搜索词的 search type=" + kind
	}
	t := backend.ResolveLink(raw)
	switch t.Kind {
	case backend.LinkFeed:
		return "动态 " + t.Param
	case backend.LinkUser:
		return "用户 " + t.Param
	case backend.LinkTopic:
		return "话题 " + t.Param
	case backend.LinkProduct:
		return "product_id " + t.Param
	case backend.LinkSearch:
		return "搜索 " + t.Param
	case backend.LinkPage:
		return "get_page url=" + t.Param
	}
	return webURL(raw)
}

func renderEntries(entries []backend.PageEntry) string {
	var d doc
	for _, e := range entries {
		writeEntry(&d, e, nil)
	}
	return d.String()
}

func renderUser(u backend.UserProfile) string {
	var d doc
	d.line("# %s", u.Author.Name)
	d.blank()
	d.line("- UID：%s", u.Author.ID)
	d.line("- 等级：Lv%d", u.Level)
	if u.VerifyTitle != "" {
		d.line("- 认证：%s", u.VerifyTitle)
	}
	if u.Bio != "" {
		d.line("- 简介：%s", u.Bio)
	}
	d.line("- 动态 %d | 关注 %d | 粉丝 %d | 获赞 %d", u.FeedCount, u.FollowCount, u.FansCount, u.LikeCount)
	gender := map[int]string{0: "女", 1: "男"}[u.Gender]
	d.line("- 资料：%s", joinParts(gender, u.Astro, u.Region))
	d.line("- 注册：%s | 最近活跃：%s", formatTime(u.RegisteredAt), formatTime(u.LastActive))
	d.line("- 主页：%s/u/%s", shareSite, u.Author.ID)
	if len(u.Home) > 0 {
		d.blank()
		d.line("## 主页卡片")
		d.blank()
		d.WriteString(renderEntries(u.Home))
	}
	return d.String()
}

func renderTopic(t backend.TopicDetail, productID string) string {
	var d doc
	d.line("# %s", t.Title)
	d.blank()
	if productID != "" {
		d.line("- product_id：%s", productID)
	} else {
		d.line("- 话题 ID：%s", t.ID)
	}
	if t.Intro != "" {
		d.line("- 简介：%s", t.Intro)
	}
	d.line("- %s", joinParts(labeled("热度 ", t.Hot), fmt.Sprintf("讨论 %d", t.Comments), fmt.Sprintf("关注 %d", t.Followers)))
	if r := t.Rating; r != nil {
		d.line("- %s", ratingText(r))
		if r.Everyone != nil {
			d.line("- %s", ratingText(r.Everyone))
		}
	}
	if len(t.Tags) > 0 {
		d.line("- 标签：%s", strings.Join(t.Tags, "、"))
	}
	if len(t.Tabs) > 0 {
		d.blank()
		d.line("## 列表（用 get_page 读取）")
		for i, tab := range t.Tabs {
			mark := ""
			if i == t.Selected {
				mark = "（默认）"
			}
			d.line("- %s%s：url=%s", tab.Title, mark, tab.URL)
		}
	}
	return d.String()
}

func ratingText(r *backend.Rating) string {
	var sides []string
	for _, s := range r.Sides {
		sides = append(sides, fmt.Sprintf("%s %.1f", s.Name, s.Score))
	}
	kind := "全部用户评分 "
	if r.Owner {
		kind = "机主评分 "
	}
	return joinParts(kind+r.Score+"/10", labeled("机主 ", countOf(r.Owners)), labeled("用户 ", countOf(r.Users)), strings.Join(sides, "、"))
}

func countOf(n int) string {
	if n == 0 {
		return ""
	}
	return strconv.Itoa(n) + " 人"
}

func renderSearchDiscovery(page backend.SearchPage) string {
	var d doc
	if len(page.HotSearches) > 0 {
		d.line("## 热门搜索")
		for _, item := range page.HotSearches {
			d.line("- %s", item.Title)
		}
		d.blank()
	}
	for _, rank := range page.HotRanks {
		d.line("## %s", rank.Title)
		for i, item := range rank.Items {
			line := fmt.Sprintf("%d. %s", i+1, joinParts(item.Title, item.Hot))
			if item.URL != "" {
				line += " → " + itemTarget(item.URL)
			}
			d.line("%s", line)
		}
		d.blank()
	}
	return d.String()
}

func renderMainConfig(c backend.MainConfig) string {
	var d doc
	for _, g := range []struct {
		name string
		tabs backend.TabConfig
	}{{"首页", c.Home}, {"数码", c.Digital}, {"发现", c.Discovery}} {
		d.line("## %s", g.name)
		for _, tab := range g.tabs.Tabs {
			link := tab.URL
			switch {
			case tab.Name == "V9_HOME_TAB_HEADLINE":
				link = backend.HeadlineURL
			case tab.Hidden, tab.URL == backend.FollowURL:
				// The follow tab lists what an account follows; the server
				// sends a guest nothing there.
				continue
			}
			d.line("- %s：url=%s", tab.Title, link)
		}
		d.blank()
	}
	return d.String()
}

func writeRatingSummary(d *doc, title string, r *backend.Rating, trend backend.RatingTrend, period string) {
	stats := r.Stats
	d.line("# %s %s", title, map[bool]string{true: "机主评分", false: "全部用户评分"}[r.Owner])
	d.blank()
	d.line("- 总评：%s", ratingText(r))
	total := 0
	for _, n := range stats.Stars {
		total += n
	}
	for star := 5; star >= 1; star-- {
		n := stats.Stars[star-1]
		share := 0.0
		if total > 0 {
			share = float64(n) * 100 / float64(total)
		}
		d.line("- %d星：%d（%.1f%%）", star, n, share)
	}
	if stats.RecentScore != "" {
		positive := ""
		if stats.RecentPositive != "" {
			positive = "，好评率 " + stats.RecentPositive + "%"
		}
		d.line("- 最近30天：%s 分，%d 人打分%s", stats.RecentScore, stats.RecentCount, positive)
	}
	if len(trend.Periods) > 0 {
		d.blank()
		d.line("## 评分趋势（%s）", map[string]string{"day": "按日", "week": "按周", "month": "按月"}[period])
		d.line("| 日期 | 评分 | 打分人数 |")
		d.line("| --- | --- | --- |")
		for _, p := range trend.Periods {
			d.line("| %s | %.1f | %d |", p.Date, p.Score, p.Count)
		}
	}
	d.blank()
	d.line("## 打分记录")
	d.blank()
}

func writeNodeRatings(d *doc, rows []backend.NodeRating) {
	for _, r := range rows {
		line := fmt.Sprintf("- %s：%d星", authorLabel(r.Author), r.Stars)
		if r.Owner {
			line += "，机主"
		}
		if r.Detailed {
			line += "，含分项评分"
		}
		if r.FeedID != "" {
			line += fmt.Sprintf("，[点评动态 %s](%s)", r.FeedID, feedURL(r.FeedID, ""))
		}
		d.line("%s", line)
	}
}

func renderConnections(users []backend.UserConnection) string {
	var d doc
	for _, u := range users {
		var counts []string
		if u.FollowCount != nil {
			counts = append(counts, fmt.Sprintf("关注 %d", *u.FollowCount))
		}
		if u.FansCount != nil {
			counts = append(counts, fmt.Sprintf("粉丝 %d", *u.FansCount))
		}
		d.line("### 用户 %s", authorLabel(u.Author))
		d.line("%s", joinParts(strings.Join(counts, " | "), labeled("最近活跃 ", formatTime(u.LastActive))))
		if u.Bio != "" {
			d.line("%s", oneLine(u.Bio))
		}
		d.blank()
	}
	return d.String()
}
