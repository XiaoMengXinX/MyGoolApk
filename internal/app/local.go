package app

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/nsgo-dev/nsgo/core"

	"app/internal/backend"
	"app/internal/diaglog"
	"app/internal/statefile"
)

type historyEntry struct {
	FeedID    string    `json:"feedID"`
	Title     string    `json:"title"`
	Author    string    `json:"author"`
	AvatarURL string    `json:"avatarURL,omitempty"`
	PostType  string    `json:"postType,omitempty"`
	ViewedAt  time.Time `json:"viewedAt"`
}

func (e historyEntry) postTitle() string {
	kind := e.PostType
	if kind == "" {
		kind = "动态"
	}
	return displayName(e.Author) + "的" + kind
}

const defaultCustomAIMinLength = 800

// localState is what the app keeps on the device.
type localState struct {
	RecentComposerEmoji  []string            `json:"recentComposerEmoji,omitempty"`
	ArticleMarkdownTools bool                `json:"articleMarkdownTools"`
	RecentPostBoards     []backend.PageEntry `json:"recentPostBoards,omitempty"`
	History              []historyEntry      `json:"history,omitempty"`
	HideHotSearches      bool                `json:"hideHotSearches,omitempty"`
	HideNews             bool                `json:"hideNews,omitempty"`
	HideRecentVisits     bool                `json:"hideRecentVisits,omitempty"`
	DetailAuthor         detailAuthor        `json:"detailAuthor,omitempty"`
	// WideLayout lays a wide window out as content rather than as a list
	// beside a page: the home lists in columns, a post's text beside its
	// comments, pages over the destinations.
	WideLayout           bool                         `json:"wideLayout,omitempty"`
	HistoryEnabled       bool                         `json:"historyEnabled"`
	OpenClipboardLink    bool                         `json:"openClipboardLink"`
	Monet                bool                         `json:"monet"`
	MonetPalette         string                       `json:"monetPalette,omitempty"`    // Android's system palette, as MonetView reports it
	LastProcessExit      int64                        `json:"lastProcessExit,omitempty"` // Unix milliseconds of the last exit ExitInfoView reported
	ThemeColor           core.Color                   `json:"themeColor,omitempty"`
	CustomThemeColor     core.Color                   `json:"customThemeColor,omitempty"`
	BackgroundMode       backgroundMode               `json:"backgroundMode,omitempty"`
	BackgroundColor      core.Color                   `json:"backgroundColor,omitempty"`
	DisableLiquidGlass   bool                         `json:"disableLiquidGlass,omitempty"`
	FloatingNavBar       bool                         `json:"floatingNavBar,omitempty"` // Android's bar floats over the destinations
	AutoHideNavBar       bool                         `json:"autoHideNavBar,omitempty"`
	DisableFrostedGlass  bool                         `json:"disableFrostedGlass,omitempty"` // the bars stay solid instead of blurring what scrolls behind them
	FrostTransparency    float32                      `json:"frostTransparency,omitempty"`   // how much of the blur shows through the frosted bars' tint; 0 for frostDefaultTransparency
	PredictiveBack       bool                         `json:"predictiveBack"`
	ThemeMode            int                          `json:"themeMode"`           // 0 follows the system, 1 light, 2 dark
	TextScale            float32                      `json:"textScale,omitempty"` // 0 follows the system
	FollowGroup          int                          `json:"followGroup,omitempty"`
	HomeChannelOrder     []string                     `json:"homeChannelOrder,omitempty"`
	HomeChannels         []string                     `json:"homeChannels"`               // legacy list of optional channels; an empty list hid all optional channels
	HomeBuiltInOrder     []tabKind                    `json:"homeBuiltInOrder,omitempty"` // legacy order within the first three slots
	AccountCards         map[string]accountCardLayout `json:"accountCards,omitempty"`
	AccountShortcuts     map[string][]string          `json:"accountShortcuts,omitempty"`
	HiddenServiceNotices map[string][]string          `json:"hiddenServiceNotices,omitempty"`
	RandomDeviceModel    bool                         `json:"randomDeviceModel,omitempty"`
	CustomAIEnabled      bool                         `json:"customAIEnabled,omitempty"`
	CustomAIManual       bool                         `json:"customAIManual,omitempty"`
	CustomAICache        bool                         `json:"customAICache"`
	CustomAIMinLength    int                          `json:"customAIMinLength,omitempty"`
	CustomAI             backend.SummaryProvider      `json:"customAI,omitzero"`
	AISummaryEnabled     bool                         `json:"aiSummaryEnabled"`
	OfficialAISummary    bool                         `json:"officialAISummary"`
	OfficialAIRawMode    bool                         `json:"officialAIRawMode,omitempty"`
	OfficialAIShortPosts bool                         `json:"officialAIShortPosts,omitempty"`
	OfficialAIShortAuto  bool                         `json:"officialAIShortAuto,omitempty"`
	ViewerMode           viewerMode                   `json:"viewerMode,omitempty"`
	HDRDisplay           bool                         `json:"hdrDisplay"`
	LivePhotoAudio       bool                         `json:"livePhotoAudio,omitempty"`
	ImageCacheLimitMB    int64                        `json:"imageCacheLimitMB,omitempty"`
	Searches             []string                     `json:"searches,omitempty"`
	// BlockRules are the device's own block rules, apart from any account's.
	BlockRules []backend.BlockRule `json:"blockRules,omitempty"`
	// LocalFollows and LocalFolders are what the device follows and saves,
	// apart from any account.
	LocalFollows []localFollow `json:"localFollows,omitempty"`
	LocalFolders []localFolder `json:"localFolders,omitempty"`
	// LocalOff lists the device's features switched off; their data stays.
	LocalOff       []localFeature `json:"localOff,omitempty"`
	FollowOnDevice bool           `json:"followOnDevice,omitempty"`
	TradeCity      string         `json:"tradeCity,omitempty"` // the city of the second-hand posts nearby
	// Proxy and DNS are the advanced network settings as typed
	// (netconf.ParseProxy, netconf.ParseDNS).
	Proxy string `json:"proxy,omitempty"`
	DNS   string `json:"dns,omitempty"`
	// DebugLogUntil is when the debug log level turns itself off.
	DebugLogUntil time.Time `json:"debugLogUntil,omitzero"`
	// AutoCrashReports sends crash reports by themselves while telemetry is on.
	AutoCrashReports bool `json:"autoCrashReports"`
	// PerfLogUntil is when the performance log turns itself off.
	PerfLogUntil time.Time `json:"perfLogUntil,omitzero"`
	// Window is where a desktop's window was, to open there again.
	Window           core.WindowFrame `json:"window,omitzero"`
	DesktopListWidth core.Points      `json:"desktopListWidth,omitempty"`
	PostWidth        core.Points      `json:"postWidth,omitempty"`

	readErr error
}

func (s localState) customAIMinLength() int {
	if s.CustomAIMinLength > 0 {
		return s.CustomAIMinLength
	}
	return defaultCustomAIMinLength
}

func loadLocalState(dir string) localState {
	defaults := localState{
		HistoryEnabled: true, OpenClipboardLink: true, Monet: true, PredictiveBack: true,
		AISummaryEnabled: true, OfficialAISummary: true, ImageCacheLimitMB: defaultImageCacheLimitMB,
		HDRDisplay: true, CustomAICache: true, ArticleMarkdownTools: true, AutoCrashReports: true,
	}
	state := defaults
	path := filepath.Join(dir, "local-state.json")
	data, err := os.ReadFile(path)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			state.AutoCrashReports = false
			state.readErr = err
			diaglog.Warnf("local state: read failed: %v", err)
		}
		return state
	}
	stored := &struct {
		*localState
		HideTrending bool `json:"hideTrending"`
	}{localState: &state}
	err = json.Unmarshal(data, &stored)
	if err == nil && stored == nil {
		err = errors.New("expected a settings object")
	}
	if err != nil {
		diaglog.Warnf("local state: invalid file: %v", err)
		defaults.AutoCrashReports = false
		// Leave the original in place until the safe defaults replace it atomically.
		defaults.readErr = os.WriteFile(statefile.RecoveryPath(path), data, 0o600)
		if defaults.readErr != nil {
			diaglog.Warnf("local state: preserve failed: %v", defaults.readErr)
		} else if err := writeLocalState(dir, defaults); err != nil {
			defaults.readErr = err
			diaglog.Warnf("local state: save recovered settings failed: %T", err)
		}
		return defaults
	}
	if stored.HideTrending {
		state.HideHotSearches, state.HideNews = true, true
	}
	if state.ImageCacheLimitMB <= 0 || state.ImageCacheLimitMB > maxImageCacheLimitMB {
		state.ImageCacheLimitMB = defaultImageCacheLimitMB
	}
	return state
}

func (a *App) saveLocalState() error {
	if a.local.readErr != nil {
		return a.local.readErr
	}
	err := writeLocalState(a.dir, a.local)
	if err != nil {
		diaglog.Warnf("local state: save failed: %v", err)
	}
	return err
}

// writeLocalState replaces the state file whole, so a failed write leaves
// the one before.
func writeLocalState(dir string, state localState) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	data, err := json.Marshal(state)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "local-state-*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(name, filepath.Join(dir, "local-state.json"))
}

const localHistoryLimit = 100

func (a *App) recordHistory(feed backend.Feed) {
	if !a.local.HistoryEnabled || feed.ID == "" {
		return
	}
	entry := historyEntry{FeedID: feed.ID, Title: feed.Title, Author: feed.Author.Name,
		AvatarURL: feed.Author.AvatarURL, PostType: feed.ShareLabel(), ViewedAt: time.Now()}
	if entry.Title == "" || entry.Title == entry.postTitle() {
		entry.Title = truncateRunes(feed.Content, 80)
	}
	history := make([]historyEntry, 0, len(a.local.History)+1)
	history = append(history, entry)
	for _, item := range a.local.History {
		if item.FeedID != feed.ID {
			history = append(history, item)
		}
		if len(history) == localHistoryLimit {
			break
		}
	}
	a.local.History = history
	a.history.Set(history)
	a.saveLocalState()
}

func (a *App) removeLocalHistory(id string) {
	index := slices.IndexFunc(a.local.History, func(item historyEntry) bool { return item.FeedID == id })
	if index < 0 {
		return
	}
	a.local.History = slices.Delete(slices.Clone(a.local.History), index, index+1)
	a.history.Set(a.local.History)
	a.saveLocalState()
	diaglog.Infof("browse history: deleted local record")
}

func (a *App) clearLocalHistory() {
	a.local.History = nil
	a.history.Set(nil)
	a.saveLocalState()
}

// keepSearches shows and stores h as the recent searches.
func (a *App) keepSearches(h []string) {
	a.searchHistory.Set(h)
	a.local.Searches = h
	a.saveLocalState()
}
