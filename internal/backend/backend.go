package backend

import (
	"context"
	"errors"
	"net/url"
)

// Backend is the data source the native UI reads. The Coolapk adapter
// implements it; the UI never performs HTTP requests itself.
//
// Pages are 1-based. Backends must be safe for concurrent calls. Text
// fields (Feed.Content, Reply.Content, Link.Title and so on) are plain
// text: HTML markup is shown literally.
type Backend interface {
	// Feed returns one page of a home, headline or topic list.
	Feed(ctx context.Context, q FeedQuery) (FeedPage, error)
	// Event returns the details and discussion tabs of an activity.
	Event(ctx context.Context, id string) (EventDetail, error)
	// FeedDetail returns one post. fromAPI is the FromAPI of the list entry
	// the post was opened from, empty when it was opened otherwise.
	FeedDetail(ctx context.Context, query FeedDetailQuery) (Feed, error)
	LivePhotoVideoURL(ctx context.Context, cover string) (string, error)
	ResolveFeedVideo(ctx context.Context, video Video) (Video, error)
	// FeedSummary returns an AI summary of a post, passing its pieces to delta
	// as they arrive. ErrNoSummary means the post has none, or the service
	// cannot write one now.
	FeedSummary(ctx context.Context, req SummaryRequest, delta func(string)) (FeedSummary, error)
	SetSummaryCacheEnabled(enabled bool) error
	// Replies returns comments of a post, or of one comment when
	// ReplyQuery.ParentID is set, in the order ReplyQuery.Sort names.
	Replies(ctx context.Context, q ReplyQuery) (ReplyPage, error)
	ReplyDetail(ctx context.Context, id string) (Reply, error)
	// Search returns global feed or user results. An empty keyword loads hot searches.
	Search(ctx context.Context, q SearchQuery) (SearchPage, error)
	SearchComposerTopics(ctx context.Context, keyword string, page int, cursor ListCursor) (SearchPage, error)
	RecentPublishBoards(ctx context.Context, page int) ([]PageEntry, error)
	PublishSections(ctx context.Context, board LinkTarget) ([]PublishSectionOption, error)
	PublishVideoInfo(ctx context.Context, link string) (PublishVideo, error)
	LoadFeedShareURL(ctx context.Context, link string) (Link, error)
	// MainConfig returns the root tabs and recommended search keywords.
	MainConfig(ctx context.Context) (MainConfig, error)
	// AccountCards returns the signed-in account's My page cards.
	AccountCards(ctx context.Context) ([]AccountCard, error)
	// SearchSuggestions returns matching search keywords.
	SearchSuggestions(ctx context.Context, keyword string) ([]string, error)
	// User returns a public user profile.
	User(ctx context.Context, uid string) (UserProfile, error)
	OwnProfileDetails(ctx context.Context) (ProfileDetails, error)
	UpdateProfileDetails(ctx context.Context, field ProfileField, details ProfileDetails) error
	UpdateProfileImage(ctx context.Context, kind ProfileImage, image UploadImage) (string, error)
	AccountPrivacy(ctx context.Context) (AccountPrivacy, error)
	SetAccountPrivacy(ctx context.Context, setting PrivacySetting, value string) error
	// CastVote votes for options of the vote of a post.
	CastVote(ctx context.Context, feedID string, optionIDs []string) error
	// PublishVoteOpinion publishes a post attached to a vote.
	PublishVoteOpinion(ctx context.Context, feedID, message string) error
	// UserEntries returns one tab of a user's profile.
	UserEntries(ctx context.Context, uid string, kind UserFeedKind, q PageQuery) (PageEntriesResult, error)
	UserRatingTabs(ctx context.Context, uid string) ([]TopicTab, error)
	// UserConnections returns followed accounts or followers.
	UserConnections(ctx context.Context, uid string, kind UserConnectionKind, page int, cursor ListCursor) (UserConnectionPage, error)

	// PageEntries returns one page of a server list: the posts, products and
	// product categories in it; cards that are only decoration are left out.
	PageEntries(ctx context.Context, q PageQuery) (PageEntriesResult, error)
	// TopicCategories returns the groups of the topic page.
	TopicCategories(ctx context.Context) ([]TopicCategory, error)
	// TopicList returns one page of a category's topics.
	TopicList(ctx context.Context, category TopicCategory, page int, cursor ListCursor) (TopicPage, error)

	// SessionUID returns the signed-in uid, or "" for a guest. It reads
	// local state only.
	SessionUID() string
	// SessionCookie returns the cookies of the signed-in session for the app's
	// WebView: the login and the device's DID.
	SessionCookie() string
	// BrowseHistory returns one page of the signed-in account's browsing history.
	BrowseHistory(ctx context.Context, page int) (BrowseHistoryPage, error)
	DeleteBrowseHistory(ctx context.Context, id string) error
	SetRecentVisitPinned(ctx context.Context, visit RecentVisit, pinned bool) error
	DeleteRecentVisit(ctx context.Context, id string) error
	ClearRecentVisits(ctx context.Context) error
	// UserAgent is the app identity the web login page sees.
	UserAgent() string
	// SavedAccounts lists local account profiles, including the active account.
	SavedAccounts() []Author
	// ImportSession validates the web credentials and activates the account.
	ImportSession(ctx context.Context, uid, username, token string) (Backend, error)
	// SwitchAccount activates a saved account without changing its
	// credentials; "" signs out to a guest, keeping the account saved.
	SwitchAccount(uid string) (Backend, error)
	// RemoveAccount forgets the credentials. Removing the active account returns
	// a guest backend. Removing another account returns the current backend.
	RemoveAccount(uid string) (Backend, error)
	// Account changes return a new backend when the active account changes.
	// In-flight requests on the previous backend retain their original identity.
	// RefreshSession keeps rotated credentials and returns ErrSignedOut if the
	// server no longer accepts the active account.
	RefreshSession(ctx context.Context, coldBoot bool) error
	// Device returns the identity requests carry now.
	Device() DeviceInfo
	// SetDeviceProfile changes the model fields; a blank one is kept.
	SetDeviceProfile(model, hardwareID, salesModel, systemVersion string) error
	// RegenerateDeviceProfile picks another iPhone model, keeping the ID.
	RegenerateDeviceProfile() error
	// ResetDeviceID makes the installation a new device, and for a signed-in
	// account asks the device service for its CDID.
	ResetDeviceID(ctx context.Context) error
	// ExportIdentity returns the saved accounts with their credentials, the
	// device identity, or both, in a form only RestoreIdentity reads.
	ExportIdentity(parts IdentityParts) ([]byte, error)
	// RestoreIdentity replaces the parts of the identity an export holds and
	// returns the backend that uses them; a rejected export changes nothing.
	RestoreIdentity(data []byte, parts IdentityParts) (Backend, error)
	// UnreadCounts returns message-center badges.
	UnreadCounts(ctx context.Context) (UnreadCounts, error)
	// Notifications returns one page of message-center entries.
	Notifications(ctx context.Context, kind NoticeKind, page int, cursor ListCursor) (NotificationPage, error)
	// MarkNotificationsRead clears the account's unread counts.
	MarkNotificationsRead(ctx context.Context) error
	ReplyNotificationSubscription(ctx context.Context) (bool, error)
	SetReplyNotificationSubscription(ctx context.Context, enabled bool) error
	// ClearNotifications deletes the entries of the main notification list.
	ClearNotifications(ctx context.Context) error
	// NoticeSenders returns the senders of service notices.
	NoticeSenders(ctx context.Context) ([]NoticeSender, error)
	// ServiceNotices returns one page of a sender's notices, by its kind.
	ServiceNotices(ctx context.Context, sender string, page int, cursor ListCursor) (NotificationPage, error)
	// Topic returns the page of a topic by name, or of a product by id.
	Topic(ctx context.Context, name, productID string) (TopicDetail, error)
	TopicRatingTrends(ctx context.Context, scope RatingScope) (RatingTrends, error)
	TopicNodeRatings(ctx context.Context, q NodeRatingQuery) (NodeRatingPage, error)
	// SetTopicFollow follows or leaves the topic, or the product when id is set.
	SetTopicFollow(ctx context.Context, name, productID string, follow bool) error
	// Conversations returns one page of private-message threads.
	Conversations(ctx context.Context, page int, cursor ListCursor) (ConversationPage, error)
	DeleteConversations(ctx context.Context, ukeys []string) ([]string, error)
	// Chat returns one page of the thread ukey names, newest first, and
	// marks the thread read with its first page.
	Chat(ctx context.Context, q ChatQuery) (ChatPage, error)
	// ChatImage returns the picture of message id: the thumbnail a thread
	// shows, or the full picture.
	ChatImage(ctx context.Context, id string, full bool) ([]byte, error)
	// SendMessage sends a private message to the account uid.
	SendMessage(ctx context.Context, uid string, draft MessageDraft) error
	// SetFeedLike likes or unlikes a feed and returns its like count.
	SetFeedLike(ctx context.Context, id string, liked bool) (int, error)
	DeleteFeed(ctx context.Context, id string) error
	FeedEdit(ctx context.Context, id string) (FeedDraft, error)
	FeedChanges(ctx context.Context, id string, page int) ([]FeedChange, error)
	FeedChangeVersion(ctx context.Context, historyID string) (Feed, error)
	SetFeedPrivate(ctx context.Context, id string, private bool) error
	ProfilePinnedFeeds(ctx context.Context, uid string) ([]string, error)
	SetProfileFeedPinned(ctx context.Context, uid, id string, pinned bool) error
	SetFeedReplyPinned(ctx context.Context, feedID, replyID string, pinned bool) error
	// SetReplyLike likes or unlikes a reply and returns its like count.
	SetReplyLike(ctx context.Context, id string, liked bool) (int, error)
	// SetUserFollow follows or unfollows a user.
	SetUserFollow(ctx context.Context, uid string, follow bool) error
	// SetQuestionFollow follows or leaves a question post.
	SetQuestionFollow(ctx context.Context, feedID string, follow bool) error
	SetUserBlocked(ctx context.Context, uid string, blocked bool) error
	// BlockRules reads the signed-in account's block rules: its home feed
	// rules and, as Global user rules, its blacklist.
	BlockRules(ctx context.Context) (BlockConfig, error)
	// SetBlockRule adds or removes one of the account's rules. A Global rule
	// is a user on the blacklist; the others are home feed rules.
	SetBlockRule(ctx context.Context, rule BlockRule, block bool) error
	// Collections lists favorite folders and whether feedID is in each.
	Collections(ctx context.Context, feedID string, page int, cursor ListCursor) (CollectionPage, error)
	// SetCollections updates a feed's folder membership and returns its overall favorite status.
	SetCollections(ctx context.Context, feedID string, addIDs, removeIDs []string) (FavoriteStatus, error)
	CollectionDetail(ctx context.Context, id string) (CollectionDetail, error)
	SetCollectionFollow(ctx context.Context, id string, follow bool) error
	CheckCollectionCount(ctx context.Context) error
	SaveCollection(ctx context.Context, id string, draft CollectionDraft) (CollectionDetail, error)
	// UploadCollectionCover uploads a cover cropped to 20:9 and returns its
	// URL for a draft's CoverURL.
	UploadCollectionCover(ctx context.Context, image UploadImage) (string, error)
	DeleteCollection(ctx context.Context, id string) error
	RemoveUnusableCollectionItems(ctx context.Context, id string) error
	// DeleteReply removes a comment or a nested reply of the account's.
	DeleteReply(ctx context.Context, id string) error
	// CreateReply publishes a comment or a nested reply.
	CreateReply(ctx context.Context, draft ReplyDraft) (Reply, error)
	// CreateFeed publishes a feed and returns the server's published post.
	CreateFeed(ctx context.Context, draft FeedDraft) (Feed, error)
}

// ErrFeedUnavailable is the server's definitive response for a missing or deleted post.
var ErrFeedUnavailable = errors.New("帖子不存在或已被删除")

// ErrNoSummary is FeedSummary's error when the post has no AI summary:
// it is too short for one, or the service cannot write one now.
var ErrNoSummary = errors.New("backend: no summary for this post")

// IdentityParts picks what of the identity ExportIdentity and
// RestoreIdentity take: the saved accounts, the device, or both.
type IdentityParts struct {
	Accounts, Device bool
}

// ErrSignedOut is RefreshSession's error when the server no longer takes the
// saved session.
var ErrSignedOut = errors.New("backend: the session is no longer valid")

// SummaryMode selects which backend and output format FeedSummary uses.
type SummaryMode int

const (
	// SummaryCoolapk1s asks the coolapk1s.com mirror for a short summary.
	SummaryCoolapk1s SummaryMode = iota
	// SummaryOfficialConcise asks Coolapk's AI assistant for a short plain-text
	// summary using its two-turn prompt flow.
	SummaryOfficialConcise
	// SummaryOfficialRaw asks Coolapk's AI assistant for its first-turn full
	// Markdown summary.
	SummaryOfficialRaw
	// SummaryCustom streams a summary from the configured chat completions endpoint.
	SummaryCustom
)

// SummaryRequest configures a FeedSummary call.
type SummaryRequest struct {
	Provider    SummaryProvider
	Title       string
	Content     string
	FeedID      string
	Mode        SummaryMode
	HasTitle    bool
	AIAccessKey string
}

// FeedSummary is the AI summary of a post: its text and the model that wrote it.
type FeedSummary struct {
	Text  string
	Model string
}

// TopicCategory is a group of topics on the topic page: its title and the
// page url its topics are listed under.
type TopicCategory struct {
	Title   string
	URL     string
	Default bool
}

// TopicItem is one topic in a category.
type TopicItem struct {
	ID       string
	Title    string
	LogoURL  string
	Subtitle string // such as "93.9万热度"
}

// TopicPage is one page of a category's topics.
type TopicPage struct {
	Items   []TopicItem
	HasMore bool
	Cursor  ListCursor
}

// ProductCategoriesURL is the PageQuery.URL of the product categories, which
// is no page url but an endpoint of its own.
const ProductCategoriesURL = "/product/categoryList"

const (
	DigitalHomeURL  = "/page?url=V10_DIGITAL_HOME"
	DigitalPhoneURL = "/page?url=V10_CHANNEL_SJB"
	DigitalRankURL  = "/page?url=V10_CHANNEL_SMB_TOP"
)

// TradeBrandsURL is the PageQuery.URL of the kinds of second-hand goods, an
// endpoint of its own as the product categories are.
const TradeBrandsURL = "/ershou/ershouProductBrandList"

// TradeCityURL is the route of the second-hand posts of one city.
const TradeCityURL = "/ershou/location"

// TradeListURL is the page url of the second-hand posts of a product, a city
// or both, each "" for any.
func TradeListURL(product, city string) string {
	return "#/feed/ershouList?brand=&productId=" + url.QueryEscape(product) + "&cityId=" + url.QueryEscape(city) + "&ershouType=&dataListType=staggered"
}

// HeadlineURL and FollowURL are the PageQuery.URL of the home's headline and
// follow tabs, which are no page urls: the headline has an endpoint of its
// own, and the follow tab's url depends on the account.
const (
	HeadlineURL = "headline"
	FollowURL   = "/page?url=V15_HOME_TAB_FOLLOW"
)

// Account lists. The my: routes use dedicated endpoints.
const (
	MyLikesURL        = "my:likes"
	MyRepliesURL      = "my:replies"
	RepliesToMeURL    = "my:replies-to-me"
	MyBlocksURL       = "my:blocks"
	MyCollectionsURL  = "my:collections"
	MyRecentVisitsURL = "my:recent-visits"
	MyHistoryURL      = "my:history"
	// MyTopicsURL and MyProductsURL are server lists of what the account follows.
	MyTopicsURL            = "#/topic/userFollowTagList"
	MyProductsURL          = "#/product/followProductList"
	FollowedCollectionsURL = "#/collection/followList"
	// CollectionURLPrefix leads the url of what a collection holds, before its id.
	CollectionURLPrefix = "collection:"
	ChannelURLPrefix    = "channel:"
)

// PageQuery names a page of a server list: the url the clients ask
// /v6/page/dataList for, or ProductCategoriesURL.
type PageQuery struct {
	URL    string
	Title  string
	Page   int
	Cursor ListCursor
	// ContentURL is the separate list named by a page's configCard.
	ContentURL string
}

// ListCursor identifies the first and last scrollable entities already loaded.
type ListCursor struct {
	FirstItem string
	LastItem  string
}

// PageEntriesResult is one page of a server list.
type PageEntriesResult struct {
	Entries    []PageEntry
	HasMore    bool
	Cursor     ListCursor
	ContentURL string
	// Title is the server page's configured title, when provided.
	Title string
}

// FeedQuery names a feed page.
type FeedQuery struct {
	Cursor ListCursor
	Kind   FeedKind
	Topic  string // required when Kind is FeedTopic
	// ProductID is set when Topic names a product: its feed is listed under
	// the product's alias, not its title.
	ProductID string
	Page      int
}

// FeedPage is one page of Feed cards.
type FeedPage struct {
	Cursor  ListCursor
	Feeds   []Feed
	HasMore bool
}

// ReplySort is the order of a comment page.
type ReplySort int

const (
	// RepliesRecent is the default: the comments answered last first.
	RepliesRecent ReplySort = iota
	RepliesLatest
	RepliesHot
	// RepliesAuthor lists only the comments of the post's author.
	RepliesAuthor
)

// ReplyOf is what a post lists under it.
type ReplyOf int

const (
	// RepliesOfPost are comments.
	RepliesOfPost ReplyOf = iota
	// RepliesOfVote are the opinions of a vote, each a post of its own that
	// stands for an option.
	RepliesOfVote
	// RepliesOfQuestion are the answers to a question, each a post of its own.
	RepliesOfQuestion
)

// ReplyQuery names a comment page. ParentID is empty for top-level
// comments, and names a comment whose nested replies are wanted otherwise.
// Of says what the post keeps as its comments.
type ReplyQuery struct {
	Cursor   ListCursor
	FeedID   string
	ParentID string
	Of       ReplyOf
	Sort     ReplySort
	Page     int
}

// ReplyPage is one page of comments.
type ReplyPage struct {
	Cursor  ListCursor
	Replies []Reply
	HasMore bool
}
