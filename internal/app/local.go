package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"github.com/nsgo-dev/nsgo/core"

	"app/internal/backend"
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
	RecentComposerEmoji  []string                     `json:"recentComposerEmoji,omitempty"`
	ArticleMarkdownTools bool                         `json:"articleMarkdownTools"`
	RecentPostBoards     []backend.PageEntry          `json:"recentPostBoards,omitempty"`
	History              []historyEntry               `json:"history,omitempty"`
	HistoryEnabled       bool                         `json:"historyEnabled"`
	OpenClipboardLink    bool                         `json:"openClipboardLink"`
	Monet                bool                         `json:"monet"`
	MonetPalette         string                       `json:"monetPalette,omitempty"` // Android's system palette, as MonetView reports it
	ThemeColor           core.Color                   `json:"themeColor,omitempty"`
	CustomThemeColor     core.Color                   `json:"customThemeColor,omitempty"`
	BackgroundMode       backgroundMode               `json:"backgroundMode,omitempty"`
	BackgroundColor      core.Color                   `json:"backgroundColor,omitempty"`
	DisableLiquidGlass   bool                         `json:"disableLiquidGlass,omitempty"`
	PredictiveBack       bool                         `json:"predictiveBack"`
	ThemeMode            int                          `json:"themeMode"`           // 0 follows the system, 1 light, 2 dark
	TextScale            float32                      `json:"textScale,omitempty"` // 0 follows the system
	FollowGroup          int                          `json:"followGroup,omitempty"`
	HomeChannelOrder     []string                     `json:"homeChannelOrder,omitempty"`
	HomeChannels         []string                     `json:"homeChannels"`               // legacy list of optional channels; an empty list hid all optional channels
	HomeBuiltInOrder     []tabKind                    `json:"homeBuiltInOrder,omitempty"` // legacy order within the first three slots
	AccountCards         map[string]accountCardLayout `json:"accountCards,omitempty"`
	AccountShortcuts     map[string][]string          `json:"accountShortcuts,omitempty"`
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
	HDRDisplay           bool                         `json:"hdrDisplay"`
	LivePhotoAudio       bool                         `json:"livePhotoAudio,omitempty"`
	ImageCacheLimitMB    int64                        `json:"imageCacheLimitMB,omitempty"`
	Searches             []string                     `json:"searches,omitempty"`
	TradeCity            string                       `json:"tradeCity,omitempty"` // the city of the second-hand posts nearby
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
	data, err := os.ReadFile(filepath.Join(dir, "local-state.json"))
	if err != nil {
		return state
	}
	if err := json.Unmarshal(data, &state); err != nil {
		return defaults
	}
	if state.ImageCacheLimitMB <= 0 || state.ImageCacheLimitMB > maxImageCacheLimitMB {
		state.ImageCacheLimitMB = defaultImageCacheLimitMB
	}
	return state
}

func (a *App) saveLocalState() {
	if os.MkdirAll(a.dir, 0o700) != nil {
		return
	}
	data, err := json.Marshal(a.local)
	if err != nil {
		return
	}
	tmp, err := os.CreateTemp(a.dir, "local-state-*.tmp")
	if err != nil {
		return
	}
	name := tmp.Name()
	defer os.Remove(name)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return
	}
	if tmp.Chmod(0o600) != nil || tmp.Close() != nil {
		return
	}
	_ = os.Rename(name, filepath.Join(a.dir, "local-state.json"))
}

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
		if len(history) == 100 {
			break
		}
	}
	a.local.History = history
	a.history.Set(history)
	a.saveLocalState()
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
