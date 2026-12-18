package live

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"slices"
	"strconv"
	"strings"

	"app/internal/backend"
	coolapk "github.com/XiaoMengXinX/CoolapkApi-Go"
)

func (b *coolapkBackend) SessionUID() string { return b.client.Session().UID }

func (b *coolapkBackend) SessionCookie() string {
	s := b.client.Session()
	cookie := s.Cookie()
	if cookie != "" && s.CDID != "" {
		// The official clients give their pages the device's DID as well.
		cookie += ";DID=" + s.CDID
	}
	return cookie
}

func (b *coolapkBackend) UserAgent() string { return b.client.Device.UserAgent() }

func (b *coolapkBackend) Device() backend.DeviceInfo {
	d := b.client.DeviceInfo()
	return backend.DeviceInfo{
		ID: d.ID, HasCDID: d.HasCDID, Model: d.Model, HardwareID: d.HardwareID, SalesModel: d.SalesModel,
		SystemVersion: d.SystemVersion, AppDevice: d.AppDevice, AppToken: d.AppToken,
	}
}

func (b *coolapkBackend) SetDeviceProfile(model, hardwareID, salesModel, systemVersion string) error {
	b.client.SetDeviceProfile(model, hardwareID, salesModel, systemVersion)
	return b.saveIdentity()
}

func (b *coolapkBackend) RegenerateDeviceProfile() error {
	b.client.RegenerateDeviceProfile()
	return b.saveIdentity()
}

func (b *coolapkBackend) ResetDeviceID(ctx context.Context) error {
	err := b.client.ResetDeviceID(ctx)
	if saveErr := b.saveIdentity(); err == nil {
		err = saveErr
	}
	return err
}

func (b *coolapkBackend) UnreadCounts(ctx context.Context) (backend.UnreadCounts, error) {
	response, err := b.client.GetUnreadCountWithCtx(ctx)
	if err != nil {
		return backend.UnreadCounts{}, err
	}
	object, err := decodeAPIObject(response.Data)
	if err != nil {
		return backend.UnreadCounts{}, err
	}
	return backend.UnreadCounts{
		Notifications: apiInt(object, "notification_v18"),
		Likes:         apiInt(object, "feedlike"),
		Follows:       apiInt(object, "contacts_follow"),
		Messages:      apiInt(object, "message"),
		Service:       apiInt(object, "notification_v18_service"),
		Badge:         apiInt(object, "badge_v18", "badge"),
	}, nil
}

// noticeLists are the lists of the message center.
var noticeLists = map[backend.NoticeKind]coolapk.NotificationKind{
	backend.NoticesAll:     coolapk.NotificationAll,
	backend.NoticesLikes:   coolapk.NotificationFeedLike,
	backend.NoticesFollows: coolapk.NotificationFollow,
}

// serviceNotice says whether an entry of the main list stands for a sender
// of service notices, whose notices are a list of their own.
func serviceNotice(object map[string]any) bool {
	return apiInt(object, "subitem_notify") != 0
}

func (b *coolapkBackend) Notifications(ctx context.Context, kind backend.NoticeKind, page int, cursor backend.ListCursor) (backend.NotificationPage, error) {
	objects, err := listObjects(b.client.GetNotificationListWithCtx(ctx, noticeLists[kind], coolapk.ListRequest{Page: page, LastItem: cursor.LastItem}))
	if err != nil {
		return backend.NotificationPage{}, err
	}
	items := make([]backend.Notification, 0, len(objects))
	for _, object := range objects {
		if kind == backend.NoticesAll && serviceNotice(object) {
			continue
		}
		items = append(items, noticeFromObject(object, kind))
	}
	return backend.NotificationPage{Items: items, HasMore: len(objects) > 0, Cursor: feedCursor(objects)}, nil
}

func (b *coolapkBackend) MarkNotificationsRead(ctx context.Context) error {
	_, err := b.client.MarkNotificationsReadWithCtx(ctx)
	return err
}

func (b *coolapkBackend) ClearNotifications(ctx context.Context) error {
	_, err := b.client.ClearNotificationsWithCtx(ctx)
	return err
}

func (b *coolapkBackend) NoticeSenders(ctx context.Context) ([]backend.NoticeSender, error) {
	objects, err := listObjects(b.client.GetServiceNotificationGroupsWithCtx(ctx))
	if err != nil {
		return nil, err
	}
	var senders []backend.NoticeSender
	seen := map[string]bool{}
	for _, object := range objects {
		kind := firstAPIString(object, "note_type")
		if kind == "" || seen[kind] {
			continue
		}
		seen[kind] = true
		senders = append(senders, backend.NoticeSender{
			Kind: kind, Name: firstAPIString(object, "from_username", "fromusername"), Unread: apiInt(object, "unread_count"),
		})
	}
	return senders, nil
}

func (b *coolapkBackend) ServiceNotices(ctx context.Context, sender string, page int, cursor backend.ListCursor) (backend.NotificationPage, error) {
	objects, err := listObjects(b.client.GetServiceNotificationsWithCtx(ctx, sender, coolapk.ListRequest{
		Page: page, FirstItem: cursor.FirstItem, LastItem: cursor.LastItem,
	}))
	if err != nil {
		return backend.NotificationPage{}, err
	}
	next := feedCursor(objects)
	if page > 1 {
		next.FirstItem = cursor.FirstItem
	}
	items := make([]backend.Notification, 0, len(objects))
	for _, object := range objects {
		n := noticeFromObject(object, backend.NoticesAll)
		n.Action = firstAPIString(object, "url_btn_title")
		items = append(items, n)
	}
	return backend.NotificationPage{Items: items, HasMore: len(objects) > 0, Cursor: next}, nil
}

// noticeFromObject reads a notice: who it is from, what it says after its
// kind, and where it leads. A like says what was liked.
func noticeFromObject(object map[string]any, kind backend.NoticeKind) backend.Notification {
	said := cleanAPIText(firstAPIString(object, "note", "message"))
	if kind == backend.NoticesLikes {
		// What was liked is its text, or for an article its cover's address.
		said = cleanAPIText(firstAPIString(object, "addition_info", "note"))
		if strings.HasPrefix(said, "http") {
			said = ""
		}
	}
	sender := firstAPIString(object, "fromuid", "from_uid")
	switch firstAPIString(object, "note_type", "noteType") {
	case "feedLike":
		sender = firstAPIString(object, "likeUid", "like_uid", "fromuid", "from_uid")
	case "atMe", "atCommentMe":
		sender = firstAPIString(object, "uid", "fromuid", "from_uid")
	}
	if kind == backend.NoticesLikes {
		sender = firstAPIString(object, "likeUid", "like_uid", "fromuid", "from_uid", "uid")
	}
	n := backend.Notification{
		SenderUID: sender,
		ID:        apiID(object),
		Title:     firstAPIString(object, "fromusername", "from_username", "username", "title"),
		Summary:   joinNonEmpty("：", firstAPIString(object, "noteTypeTitle"), said),
		AvatarURL: normalizeCoolapkImage(firstAPIString(object, "fromUserAvatar", "userAvatar")),
		URL:       firstAPIString(object, "url"),
		CreatedAt: apiTime(object, "dateline"),
		Unread:    apiInt(object, "isnew") != 0,
	}
	if n.URL == "" {
		uid := n.SenderUID
		if uid == "" {
			uid = firstAPIString(object, "uid")
		}
		if uid != "" {
			n.URL = "/u/" + uid
		}
	}
	return n
}

func (b *coolapkBackend) Conversations(ctx context.Context, page int, cursor backend.ListCursor) (backend.ConversationPage, error) {
	objects, err := listObjects(b.client.GetMessageListWithCtx(ctx, coolapk.ListRequest{Page: page, FirstItem: cursor.FirstItem, LastItem: cursor.LastItem}))
	if err != nil {
		return backend.ConversationPage{}, err
	}
	// The conversations' cursor is their ukey (entityId), not their id,
	// which names the last message; the first stays the first page's.
	next := cursor
	if len(objects) > 0 {
		next.LastItem = firstAPIString(objects[len(objects)-1], "ukey")
		if page == 1 {
			next.FirstItem = firstAPIString(objects[0], "ukey")
		}
	}
	items := make([]backend.Conversation, 0, len(objects))
	for _, object := range objects {
		last, rich := backend.RichTextFromAPI(firstAPIString(object, "message"))
		if chatSharedFeed(object) != nil {
			last, rich = "[动态]", nil
		} else if last == "" && firstAPIString(object, "message_pic") != "" {
			last = "[图片]"
		}
		items = append(items, backend.Conversation{
			Ukey:        firstAPIString(object, "ukey"),
			UID:         firstAPIString(object, "messageUid"),
			Title:       firstAPIString(object, "messageUsername", "username"),
			AvatarURL:   normalizeCoolapkImage(firstAPIString(object, "messageUserAvatar", "userAvatar")),
			LastMessage: last,
			LastRich:    rich,
			LastTime:    apiTime(object, "dateline"),
			Unread:      apiInt(object, "unreadNum"),
		})
	}
	return backend.ConversationPage{Items: items, HasMore: len(objects) > 0, Cursor: next}, nil
}

func (b *coolapkBackend) DeleteConversations(ctx context.Context, ukeys []string) ([]string, error) {
	deleted := make([]string, 0, len(ukeys))
	for _, ukey := range ukeys {
		if _, err := b.client.DeleteChatWithCtx(ctx, ukey); err != nil {
			return deleted, err
		}
		deleted = append(deleted, ukey)
	}
	return deleted, nil
}

func (b *coolapkBackend) ReplyNotificationSubscription(ctx context.Context) (bool, error) {
	cfg, err := b.systemConfig(ctx)
	return apiInt(cfg, "subscribe_reply_notify") == 1, err
}

func (b *coolapkBackend) systemConfig(ctx context.Context) (map[string]any, error) {
	response, err := b.client.GetNotificationSettingsWithCtx(ctx)
	if err != nil {
		return nil, err
	}
	data, err := decodeAPIObject(response.Data)
	if err != nil {
		return nil, err
	}
	raw, ok := data["system_config"].(string)
	if !ok {
		return nil, fmt.Errorf("服务器没有返回账号设置")
	}
	if raw == "" {
		return nil, nil
	}
	return decodeAPIObject([]byte(raw))
}

func (b *coolapkBackend) SetReplyNotificationSubscription(ctx context.Context, enabled bool) error {
	_, err := b.client.SetReplyNotificationSubscriptionWithCtx(ctx, enabled)
	return err
}

func (b *coolapkBackend) Chat(ctx context.Context, q backend.ChatQuery) (backend.ChatPage, error) {
	objects, err := listObjects(b.client.GetChatHistoryWithCtx(ctx, q.Ukey, coolapk.ListRequest{
		Page: q.Page, FirstItem: q.Newest, LastItem: q.Oldest,
	}))
	if err != nil {
		return backend.ChatPage{}, err
	}
	items := chatMessages(objects, b.SessionUID())
	p := backend.ChatPage{Items: items, HasMore: len(items) > 0}
	if q.Page == 1 && len(items) > 0 {
		_, err := b.client.MarkChatReadWithCtx(ctx, q.Ukey)
		p.Read = err == nil
	}
	return p, nil
}

func chatMessages(objects []map[string]any, me string) []backend.ChatMessage {
	items := make([]backend.ChatMessage, 0, len(objects))
	for _, object := range objects {
		id := apiID(object)
		if firstAPIString(object, "entityType") != "message" || id == "" {
			continue // the server's notes between the messages
		}
		from := firstAPIString(object, "fromuid")
		text, rich := backend.RichTextFromAPI(firstAPIString(object, "message"))
		shared := chatSharedFeed(object)
		if shared != nil {
			text, rich = "", nil
		}
		items = append(items, backend.ChatMessage{
			ID: id,
			Author: backend.Author{ID: from, Name: firstAPIString(object, "fromusername"),
				AvatarURL: normalizeCoolapkImage(firstAPIString(object, "fromUserAvatar"))},
			Mine:       from == me,
			Text:       text,
			Rich:       rich,
			Picture:    firstAPIString(object, "message_pic") != "",
			SharedFeed: shared,
			CreatedAt:  apiTime(object, "dateline"),
		})
	}
	slices.SortStableFunc(items, func(a, b backend.ChatMessage) int {
		if order := b.CreatedAt.Compare(a.CreatedAt); order != 0 {
			return order
		}
		// Message IDs are numeric and break ties within the same second.
		if len(a.ID) != len(b.ID) {
			return len(b.ID) - len(a.ID)
		}
		return strings.Compare(b.ID, a.ID)
	})
	return items
}

func chatSharedFeed(object map[string]any) *backend.SharedFeed {
	data := apiObject(object, "messageCard")
	if data == nil {
		data = apiObject(object, "message_card")
	}
	if data == nil {
		if raw := firstAPIString(object, "message_card"); raw != "" {
			_ = json.Unmarshal([]byte(raw), &data)
		}
	}
	if firstAPIString(data, "type") != "feed" {
		return nil
	}
	target := backend.ResolveLink(firstAPIString(data, "url"))
	if target.Kind != backend.LinkFeed {
		return nil
	}
	credit, spans := backend.RichTextFromAPI(firstAPIString(data, "extra_text"))
	author := backend.Author{AvatarURL: normalizeCoolapkImage(firstAPIString(data, "extra_pic"))}
	for _, span := range spans {
		if user := backend.ResolveLink(span.URL); user.Kind == backend.LinkUser {
			author.ID, author.Name = user.Param, span.Text
			break
		}
	}
	title, titleRich := backend.RichTextFromAPI(firstAPIString(data, "title"))
	subtitle, subtitleRich := backend.RichTextFromAPI(firstAPIString(data, "sub_title"))
	label := ""
	if credit == "图文" || strings.HasSuffix(credit, "的图文") {
		label = "图文"
	}
	return &backend.SharedFeed{ID: target.Param, Title: title, Subtitle: subtitle, TitleRich: titleRich, SubtitleRich: subtitleRich,
		Picture: normalizeCoolapkImage(firstAPIString(data, "pic")), Author: author, Credit: credit, TypeLabel: label}
}

func (b *coolapkBackend) ChatImage(ctx context.Context, id string, full bool) ([]byte, error) {
	size := "s"
	if full {
		size = "n"
	}
	response, err := b.client.ShowMessageImageWithCtx(ctx, id, size)
	if err != nil {
		return nil, err
	}
	contentType := response.Header.Get("Content-Type")
	if !strings.HasPrefix(contentType, "image/") && contentType != "application/octet-stream" {
		return nil, fmt.Errorf("服务器没有返回私信图片")
	}
	return response.Body, nil
}

func (b *coolapkBackend) SendMessage(ctx context.Context, uid string, draft backend.MessageDraft) error {
	request := coolapk.MessageRequest{UID: uid, Message: draft.Text}
	if feed := draft.SharedFeed; feed != nil {
		path := "/feed/" + feed.ID
		request.Message = "https://www.coolapk.com" + path
		request.FeedCard = &coolapk.MessageFeedCard{URL: path, Title: feed.Title, Subtitle: feed.Subtitle,
			Picture: feed.Picture, ExtraPic: feed.Author.AvatarURL, ExtraText: html.EscapeString(feed.DisplayCredit())}
		if feed.Author.ID != "" && feed.Author.Name != "" {
			credit := strings.TrimPrefix(feed.DisplayCredit(), feed.Author.Name)
			request.FeedCard.ExtraText = fmt.Sprintf("<a href='/u/%s'>%s</a>%s", html.EscapeString(feed.Author.ID), html.EscapeString(feed.Author.Name), html.EscapeString(credit))
		}
	}
	if photo := draft.Image; photo != nil {
		upload, _, err := b.uploadImages(ctx, coolapk.UploadPrepareRequest{
			Bucket: "message", Dir: "message", ToUID: uid,
		}, []backend.UploadImage{*photo})
		if err != nil {
			return err
		}
		request.ImageObject = upload.Files[0].UploadFileName
	}
	_, err := b.client.SendMessageWithCtx(ctx, request)
	return err
}

func (b *coolapkBackend) SetFeedLike(ctx context.Context, id string, liked bool) (int, error) {
	feedID, err := strconv.Atoi(id)
	if err != nil {
		return 0, fmt.Errorf("无效的帖子编号")
	}
	var response *coolapk.RawResponse
	if liked {
		response, err = b.client.LikeFeedWithCtx(ctx, feedID)
	} else {
		response, err = b.client.UnlikeFeedWithCtx(ctx, feedID)
	}
	if err != nil {
		return 0, err
	}
	return decodeLikeCount(response)
}

func (b *coolapkBackend) DeleteReply(ctx context.Context, id string) error {
	_, err := b.client.DeleteReplyWithCtx(ctx, id)
	return err
}

func (b *coolapkBackend) DeleteFeed(ctx context.Context, id string) error {
	_, err := b.client.DeleteFeedWithCtx(ctx, id)
	return err
}

func (b *coolapkBackend) SetReplyLike(ctx context.Context, id string, liked bool) (int, error) {
	replyID, err := strconv.Atoi(id)
	if err != nil {
		return 0, fmt.Errorf("无效的评论编号")
	}
	var response *coolapk.RawResponse
	if liked {
		response, err = b.client.LikeReplyWithCtx(ctx, replyID)
	} else {
		response, err = b.client.UnlikeReplyWithCtx(ctx, replyID)
	}
	if err != nil {
		return 0, err
	}
	return decodeLikeCount(response)
}

// decodeLikeCount reads the count a like or unlike returns: an object
// with "count", or the bare number.
func decodeLikeCount(response *coolapk.RawResponse) (int, error) {
	if object, err := decodeAPIObject(response.Data); err == nil {
		if value := firstAPIString(object, "count", "likenum"); value != "" {
			return apiInt(object, "count", "likenum"), nil
		}
	}
	raw := strings.Trim(strings.TrimSpace(string(response.Data)), `"`)
	count, err := strconv.Atoi(raw)
	if err != nil {
		return 0, fmt.Errorf("点赞响应缺少数量")
	}
	return count, nil
}

func (b *coolapkBackend) SetUserFollow(ctx context.Context, uid string, follow bool) error {
	var err error
	if follow {
		_, err = b.client.FollowUserWithCtx(ctx, uid)
	} else {
		_, err = b.client.UnfollowUserWithCtx(ctx, uid)
	}
	return err
}

func (b *coolapkBackend) SetQuestionFollow(ctx context.Context, feedID string, follow bool) error {
	var err error
	if follow {
		_, err = b.client.FollowQuestionWithCtx(ctx, feedID)
	} else {
		_, err = b.client.UnfollowQuestionWithCtx(ctx, feedID)
	}
	return err
}

func (b *coolapkBackend) SetUserBlocked(ctx context.Context, uid string, blocked bool) error {
	if blocked {
		_, err := b.client.AddToBlackListWithCtx(ctx, uid)
		return err
	}
	_, err := b.client.RemoveFromBlackListWithCtx(ctx, uid)
	return err
}

func (b *coolapkBackend) Collections(ctx context.Context, feedID string, page int, cursor backend.ListCursor) (backend.CollectionPage, error) {
	objects, err := listObjects(b.client.GetCollectionsWithCtx(ctx, coolapk.CollectionListRequest{
		FeedID: feedID, Type: "feed", ShowDefault: 1, Page: page,
		FirstItem: cursor.FirstItem, LastItem: cursor.LastItem,
	}))
	if err != nil {
		return backend.CollectionPage{}, err
	}
	items := make([]backend.Collection, 0, len(objects))
	for _, object := range objects {
		id := apiID(object)
		if id == "" || firstAPIString(object, "entityType") != "collection" {
			continue
		}
		// -99 is the default folder before its first use and is not a cursor.
		if id != "-99" {
			if cursor.FirstItem == "" {
				cursor.FirstItem = id
			}
			cursor.LastItem = id
		}
		items = append(items, backend.Collection{
			ID:       id,
			Name:     firstAPIString(object, "title"),
			Count:    apiInt(object, "item_num"),
			Contains: apiInt(object, "isBeCollected") == 1,
		})
	}
	return backend.CollectionPage{Items: items, HasMore: len(items) > 0, Cursor: cursor}, nil
}

func (b *coolapkBackend) SetCollections(ctx context.Context, feedID string, addIDs, removeIDs []string) (backend.FavoriteStatus, error) {
	response, err := b.client.UpdateCollectionItemsWithCtx(ctx, feedID, "feed", addIDs, removeIDs)
	if err != nil {
		return backend.FavoriteStatus{}, err
	}
	object, err := decodeAPIObject(response.Data)
	if err != nil {
		return backend.FavoriteStatus{}, err
	}
	count, countErr := strconv.Atoi(firstAPIString(object, "favnum"))
	collected, collectErr := strconv.Atoi(firstAPIString(object, "collect"))
	if countErr != nil || collectErr != nil {
		return backend.FavoriteStatus{}, fmt.Errorf("收藏响应缺少状态或数量")
	}
	return backend.FavoriteStatus{Favorited: collected == 1, Count: count}, nil
}

func (b *coolapkBackend) CollectionDetail(ctx context.Context, id string) (backend.CollectionDetail, error) {
	return collectionDetail(b.client.GetCollectionDetailWithCtx(ctx, id))
}

func collectionDetail(response *coolapk.RawResponse, err error) (backend.CollectionDetail, error) {
	if err != nil {
		return backend.CollectionDetail{}, err
	}
	o, err := decodeAPIObject(response.Data)
	if err != nil {
		return backend.CollectionDetail{}, err
	}
	return backend.CollectionDetail{
		CollectionDraft: backend.CollectionDraft{
			Title: firstAPIString(o, "title"), Description: firstAPIString(o, "description"),
			CoverURL: normalizeCoolapkImage(firstAPIString(o, "cover_pic")), Public: apiInt(o, "is_open") == 1,
		},
		Author: authorFromObject(o),
		Items:  apiInt(o, "item_num"), Followers: apiInt(o, "follow_num"),
		Default: apiInt(o, "type") == 1, Followed: apiInt(apiObject(o, "userAction"), "follow") == 1,
	}, nil
}

func (b *coolapkBackend) CheckCollectionCount(ctx context.Context) error {
	_, err := b.client.CheckCollectionCountWithCtx(ctx)
	return err
}

func (b *coolapkBackend) SaveCollection(ctx context.Context, id string, draft backend.CollectionDraft) (backend.CollectionDetail, error) {
	request := coolapk.CollectionDraft{
		Title: draft.Title, Description: draft.Description, Pic: draft.CoverURL, Public: draft.Public,
	}
	if id == "" {
		return collectionDetail(b.client.CreateCollectionWithCtx(ctx, request))
	}
	return collectionDetail(b.client.UpdateCollectionWithCtx(ctx, id, request))
}

func (b *coolapkBackend) DeleteCollection(ctx context.Context, id string) error {
	_, err := b.client.DeleteCollectionWithCtx(ctx, id)
	return err
}

func (b *coolapkBackend) RemoveUnusableCollectionItems(ctx context.Context, id string) error {
	_, err := b.client.RemoveUnusableCollectionItemsWithCtx(ctx, id)
	return err
}

func (b *coolapkBackend) SetCollectionFollow(ctx context.Context, id string, follow bool) error {
	if follow {
		_, err := b.client.FollowCollectionWithCtx(ctx, id)
		return err
	}
	_, err := b.client.UnfollowCollectionWithCtx(ctx, id)
	return err
}

func (b *coolapkBackend) CreateReply(ctx context.Context, draft backend.ReplyDraft) (backend.Reply, error) {
	target := draft.FeedID
	if draft.ParentID != "" {
		target = draft.ParentID
	}
	id, err := strconv.Atoi(target)
	if err != nil {
		if draft.ParentID != "" {
			return backend.Reply{}, fmt.Errorf("无效的评论编号")
		}
		return backend.Reply{}, fmt.Errorf("无效的帖子编号")
	}
	pics, err := b.uploadFeedImages(ctx, draft.Images)
	if err != nil {
		return backend.Reply{}, err
	}
	request := coolapk.ReplyRequest{Message: draft.Message, Pic: pics, ReplyAndForward: draft.Forward}
	var response *coolapk.RawResponse
	if draft.ParentID != "" {
		response, err = b.client.ReplyReplyWithCtx(ctx, id, request)
	} else {
		response, err = b.client.ReplyFeedWithCtx(ctx, id, request)
	}
	if err != nil {
		return backend.Reply{}, err
	}
	object, err := decodeAPIObject(response.Data)
	if err != nil {
		return backend.Reply{}, err
	}
	return replyFromObject(object), nil
}

func (b *coolapkBackend) CreateFeed(ctx context.Context, draft backend.FeedDraft) (backend.Feed, error) {
	request := coolapk.CreateFeedRequest{
		OriginalType: draft.OriginalType, VideoURL: draft.Video.URL, VideoInfo: draft.Video.Info, ExtraPic: draft.Link.CoverURL, ExtraInfo: draft.Link.Subtitle,
		Message: draft.Message, BigCover: draft.BigCover, ExtraTitle: draft.Link.Title, ExtraURL: draft.Link.URL,
	}
	if draft.Private {
		request.PublishStatus = 1
	}
	switch draft.Board.Kind {
	case backend.LinkTopic:
		topic, err := b.Topic(ctx, draft.Board.Param, "")
		if err != nil {
			return backend.Feed{}, err
		}
		if topic.ID == "" {
			return backend.Feed{}, fmt.Errorf("发帖板块缺少编号")
		}
		request.TargetType, request.TargetID = "tag", topic.ID
	case backend.LinkProduct:
		request.TargetType, request.TargetID = "product_phone", draft.Board.Param
	}
	if draft.EditID == "" && draft.Review == nil && request.TargetID != "" {
		kind := request.TargetType
		if kind == "tag" {
			if err := publishPermission(b.client.CheckTopicPublishLimitWithCtx(ctx, draft.Board.Param)); err != nil {
				return backend.Feed{}, err
			}
			kind = "feed_tag"
		}
		if section := draft.Section; section.ID != "" {
			if err := publishPermission(b.client.CheckSubTabPublishLimitWithCtx(ctx, kind, request.TargetID, section.ID, section.Title)); err != nil {
				return backend.Feed{}, err
			}
			request.SubTabID, request.SubTabData, request.SubCategory = section.ID, section.Data, section.Category
		}
	}
	if review := draft.Review; review != nil {
		request.Review = &coolapk.ProductReview{
			Stars: review.Stars, Items: review.Items, Good: review.Good, Bad: review.Bad, Owner: review.Owner,
		}
	}
	if question := draft.Answer; question != nil {
		// An answer is an article titled with its question, its text first.
		var body []backend.ArticleDraftBlock
		if draft.Message != "" {
			body = append(body, backend.ArticleDraftBlock{Text: draft.Message})
		}
		for _, image := range draft.Images {
			body = append(body, backend.ArticleDraftBlock{Image: &image})
		}
		article, err := b.uploadArticle(ctx, &backend.ArticleDraft{Title: question.Title, Body: body})
		if err != nil {
			return backend.Feed{}, err
		}
		request.Article, request.Type, request.QuestionID = article, "answer", question.ID
	} else if draft.Article != nil {
		article, err := b.uploadArticle(ctx, draft.Article)
		if err != nil {
			return backend.Feed{}, err
		}
		request.Article = article
	} else {
		pics, err := b.uploadFeedImages(ctx, draft.Images)
		if err != nil {
			return backend.Feed{}, err
		}
		request.Pic = pics
	}
	var response *coolapk.RawResponse
	var err error
	if draft.EditID != "" {
		current, readErr := b.feedEditObject(ctx, draft.EditID)
		if readErr != nil {
			return backend.Feed{}, readErr
		}
		if !feedSupportsEditing(current) || apiID(current) != draft.EditID {
			return backend.Feed{}, fmt.Errorf("这篇帖子无法编辑")
		}
		if apiInt(current, "change_count") != draft.EditVersion {
			return backend.Feed{}, fmt.Errorf("帖子已有更新版本，当前草稿已保留")
		}
		request.PublishStatus = apiInt(current, "publish_status")
		request.TargetType = firstAPIString(current, "targetType", "target_type")
		request.TargetID = firstAPIString(current, "targetId", "target_id")
		request.ExtraTitle = firstAPIString(current, "extra_title")
		request.ExtraURL = firstAPIString(current, "extra_url")
		request.OriginalType = apiInt(current, "original_type")
		request.ExtraPic = firstAPIString(current, "extra_pic")
		request.ExtraInfo = firstAPIString(current, "extra_info")
		request.SubTabID = firstAPIString(current, "tsubid")
		if request.SubTabID == "0" {
			request.SubTabID = ""
		}
		request.SubTabData = firstAPIString(current, "tsubdata")
		if data := apiObject(current, "tsubdata"); data != nil {
			encoded, _ := json.Marshal(data)
			request.SubTabData = string(encoded)
		}
		if request.SubTabID == "5" {
			data, _ := decodeAPIObject([]byte(request.SubTabData))
			request.SubTabData = firstAPIString(data, "value")
			request.SubCategory = firstAPIString(data, "category")
		}
		response, err = b.client.EditFeedWithCtx(ctx, draft.EditID, request)
	} else {
		response, err = b.client.CreateFeedWithCtx(ctx, request)
	}
	if err != nil {
		return backend.Feed{}, err
	}
	object, err := decodeAPIObject(response.Data)
	if err != nil {
		return backend.Feed{}, err
	}
	feed := feedFromObject(object)
	if feed.ID == "" {
		return backend.Feed{}, fmt.Errorf("发帖响应缺少编号")
	}
	return feed, nil
}

func (b *coolapkBackend) CastVote(ctx context.Context, feedID string, optionIDs []string) error {
	_, err := b.client.VoteWithCtx(ctx, feedID, optionIDs)
	return err
}

func (b *coolapkBackend) PublishVoteOpinion(ctx context.Context, feedID, message string) error {
	_, err := b.client.CreateVoteOpinionWithCtx(ctx, feedID, message)
	return err
}

func (b *coolapkBackend) Topic(ctx context.Context, name, productID string) (backend.TopicDetail, error) {
	var response *coolapk.RawResponse
	var err error
	if productID != "" {
		response, err = b.client.GetProductDetailWithCtx(ctx, productID)
	} else {
		response, err = b.client.GetTopicDetailWithCtx(ctx, name)
	}
	if err != nil {
		return backend.TopicDetail{}, err
	}
	object, err := decodeAPIObject(response.Data)
	if err != nil {
		return backend.TopicDetail{}, err
	}
	d := backend.TopicDetail{
		ID:        apiID(object),
		Title:     firstAPIString(object, "title"),
		LogoURL:   normalizeCoolapkImage(firstAPIString(object, "logo")),
		Intro:     strings.TrimSpace(firstAPIString(object, "intro", "description")),
		Hot:       firstAPIString(object, "hot_num_txt"),
		Comments:  apiInt(object, "commentnum", "feed_comment_num"),
		Followers: apiInt(object, "follownum", "follow_num"),
		Followed:  apiInt(apiObject(object, "userAction"), "follow") != 0,
	}
	if firstAPIString(object, "relation_addition_title") == "抽奖" {
		d.LottoLogo = normalizeCoolapkImage(firstAPIString(object, "relation_addition_logo"))
	}
	if productID != "" {
		for _, item := range apiObjects(object, "rating_item_info") {
			d.RatingItems = append(d.RatingItems, firstAPIString(item, "name"))
		}
		if release := firstAPIString(object, "release_time"); release != "" {
			d.Tags = append(d.Tags, release+"上市")
		}
		d.Tags = append(d.Tags, apiStrings(object, "tagArr")...)
		b.mu.Lock()
		b.configs[productID] = apiObjects(object, "configRows")
		b.mu.Unlock()
	}
	d.Product = productID != ""
	d.Rating = aggregateRating(object, d.Product)
	d.Tabs, d.Selected = topicTabsFromObject(object)
	return d, nil
}

// aggregateRating reads the rating of a topic, or of a product: its owners'
// with everyone's beside it. The product detail names the owners' fields
// with an owner prefix or infix.
func aggregateRating(o map[string]any, product bool) *backend.Rating {
	everyone := audienceRating(o, false)
	if !product {
		return everyone
	}
	owners := audienceRating(o, true)
	if owners == nil {
		return everyone
	}
	owners.Everyone = everyone
	return owners
}

func audienceRating(o map[string]any, owners bool) *backend.Rating {
	var r backend.Rating
	var sideField string
	if owners {
		r = backend.Rating{
			Score: searchScore(o, "owner_star_average_score"), Owners: apiInt(o, "owner_star_total_count"),
			Detailed: apiInt(o, "v4_rating_owner_total_count"), Owner: true,
		}
		sideField = "owner_average_score"
	} else {
		r = backend.Rating{
			Score: searchScore(o, "star_average_score", "rating_average_score"), Users: apiInt(o, "star_total_count"),
			Detailed: apiInt(o, "v4_rating_total_count"),
		}
		sideField = "average_score"
	}
	if r.Score == "" {
		return nil
	}
	r.Stats = ratingStats(o, owners)
	for _, item := range apiObjects(o, "rating_item_info") {
		name := firstAPIString(item, "name")
		score, _ := strconv.ParseFloat(firstAPIString(item, sideField), 32)
		if name != "" && score > 0 && score <= 10 {
			r.Sides = append(r.Sides, backend.RatingSide{Name: name, Score: float32(score)})
		}
	}
	return &r
}

func ratingStats(o map[string]any, owners bool) *backend.TopicRatingStats {
	star, recent := "star_", "recent_30_days_"
	if owners {
		star, recent = "owner_star_", "recent_30_days_owner_"
	}
	// Star counts are the data of the rating breakdown screen.
	if firstAPIString(o, star+"5_count") == "" {
		return nil
	}
	stats := &backend.TopicRatingStats{
		RecentScore:    searchScore(o, recent+"star_average_score"),
		RecentCount:    apiInt(o, recent+"star_total_count"),
		RecentPositive: firstAPIString(o, recent+"goods_percent"),
	}
	for i := range stats.Stars {
		stats.Stars[i] = apiInt(o, star+strconv.Itoa(i+1)+"_count")
	}
	stats.Weekly = ratingTrend(apiObject(o, ratingChartKey(owners)))
	return stats
}

func topicTabsFromObject(object map[string]any) (tabs []backend.TopicTab, at int) {
	selected := firstAPIString(object, "selectedTab")
	for _, tab := range apiObjects(object, "tabList") {
		if link := firstAPIString(tab, "url"); link != "" {
			if firstAPIString(tab, "page_name") == selected {
				at = len(tabs)
			}
			tabs = append(tabs, backend.TopicTab{Title: firstAPIString(tab, "title"), URL: link})
		}
	}
	return tabs, at
}

func (b *coolapkBackend) SetTopicFollow(ctx context.Context, name, productID string, follow bool) error {
	var err error
	switch {
	case productID != "":
		_, err = b.client.ChangeProductFollowWithCtx(ctx, productID, follow)
	case follow:
		_, err = b.client.FollowTopicWithCtx(ctx, name)
	default:
		_, err = b.client.UnfollowTopicWithCtx(ctx, name)
	}
	return err
}

func (b *coolapkBackend) UploadCollectionCover(ctx context.Context, image backend.UploadImage) (string, error) {
	link, err := b.client.UploadCollectionCoverWithCtx(ctx, image.Data)
	return normalizeCoolapkImage(link), err
}
