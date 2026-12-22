package app

import (
	"archive/zip"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo/core"

	"app/internal/backend"
	"app/internal/diaglog"
	"app/internal/netconf"
)

const routeBackup = "backup"

// A backup is a zip: backup.json holds the format, the parts and their data,
// and drafts/ the draft folders, as compose-drafts keeps them.
const (
	backupFormat   = "mygoolapk-backup"
	backupVersion  = 1
	backupManifest = "backup.json"
	backupDrafts   = "drafts/"
	// The manifest holds text; one this large is something else.
	maxManifestSize = 32 << 20
)

type backupPart string

type backupPartInfo struct {
	part          backupPart
	title, detail string
	private       bool
}

const (
	partLocal    backupPart = "local"
	partSettings backupPart = "settings"
	partDrafts   backupPart = "drafts"
	partServices backupPart = "services"
	partAccounts backupPart = "accounts"
	partDevice   backupPart = "device"
)

// backupParts are what a backup can carry, in the order the sheet lists
// them. Private parts let whoever holds the file sign in or use the paid
// services, so an export leaves them out until they are chosen.
var backupParts = []backupPartInfo{
	{partLocal, "本地数据", "本地关注、本地收藏、本地屏蔽规则、浏览历史和搜索记录", false},
	{partSettings, "设置", "外观、图片、隐私、AI总结、首页频道和「我的」页布局", false},
	{partDrafts, "草稿", "各账号的动态、图文和点评草稿及其图片", false},
	{partServices, "网络与AI服务", "代理、DNS，以及自定义AI服务和它的API Key", true},
	{partAccounts, "账号登录信息", "保存的酷安账号，拿到备份文件就能登录", true},
	{partDevice, "设备身份", "设备ID和请求机型", true},
}

func partTitle(p backupPart) string {
	for _, d := range backupParts {
		if d.part == p {
			return d.title
		}
	}
	return string(p)
}

type partSet map[backupPart]bool

func (s partSet) list() []backupPart {
	var parts []backupPart
	for _, d := range backupParts {
		if s[d.part] {
			parts = append(parts, d.part)
		}
	}
	return parts
}

func (s partSet) titles() string {
	var names []string
	for _, p := range s.list() {
		names = append(names, partTitle(p))
	}
	return strings.Join(names, "、")
}

func (s partSet) identity() backend.IdentityParts {
	return backend.IdentityParts{Accounts: s[partAccounts], Device: s[partDevice]}
}

// backupFile is backup.json: the format and version, the parts the backup
// holds and their data.
type backupFile struct {
	Format     string          `json:"format"`
	Version    int             `json:"version"`
	ExportedAt time.Time       `json:"exportedAt"`
	AppVersion string          `json:"appVersion,omitempty"`
	Parts      []backupPart    `json:"parts"`
	Local      *backupLocal    `json:"local,omitempty"`
	Settings   *backupSettings `json:"settings,omitempty"`
	Services   *backupServices `json:"services,omitempty"`
	Device     *backupDevice   `json:"device,omitempty"`
	// Identity is the accounts, the device or both, as the backend exports
	// them.
	Identity json.RawMessage `json:"identity,omitempty"`

	// drafts are the archive's draft files, read with it.
	drafts []*zip.File
}

func (f backupFile) parts() partSet {
	s := partSet{}
	for _, p := range f.Parts {
		s[p] = true
	}
	return s
}

type backupLocal struct {
	BlockRules   []backend.BlockRule `json:"blockRules"`
	LocalFollows []localFollow       `json:"localFollows"`
	LocalFolders []localFolder       `json:"localFolders"`
	History      []historyEntry      `json:"history"`
	Searches     []string            `json:"searches"`
}

type backupSettings struct {
	ThemeMode           int            `json:"themeMode"`
	TextScale           float32        `json:"textScale"`
	Monet               bool           `json:"monet"`
	ThemeColor          core.Color     `json:"themeColor"`
	CustomThemeColor    core.Color     `json:"customThemeColor"`
	BackgroundMode      backgroundMode `json:"backgroundMode"`
	BackgroundColor     core.Color     `json:"backgroundColor"`
	DisableLiquidGlass  bool           `json:"disableLiquidGlass"`
	FloatingNavBar      bool           `json:"floatingNavBar,omitempty"`
	AutoHideNavBar      bool           `json:"autoHideNavBar,omitempty"`
	DisableFrostedGlass bool           `json:"disableFrostedGlass"`
	FrostTransparency   float32        `json:"frostTransparency,omitempty"`
	HideHotSearches     bool           `json:"hideHotSearches,omitempty"`
	HideNews            bool           `json:"hideNews,omitempty"`
	HideRecentVisits    bool           `json:"hideRecentVisits,omitempty"`
	DetailAuthor        detailAuthor   `json:"detailAuthor,omitempty"`
	WideLayout          bool           `json:"wideLayout,omitempty"`
	HideTrending        bool           `json:"hideTrending,omitempty"` // legacy combined setting
	PredictiveBack      bool           `json:"predictiveBack"`
	DesktopListWidth    core.Points    `json:"desktopListWidth"`
	PostWidth           core.Points    `json:"postWidth,omitempty"`

	ViewerMode        viewerMode `json:"viewerMode,omitempty"`
	HDRDisplay        bool       `json:"hdrDisplay"`
	LivePhotoAudio    bool       `json:"livePhotoAudio"`
	ImageCacheLimitMB int64      `json:"imageCacheLimitMB"`

	LocalOff          []localFeature `json:"localOff"`
	FollowOnDevice    *bool          `json:"followOnDevice,omitempty"`
	HistoryEnabled    bool           `json:"historyEnabled"`
	OpenClipboardLink bool           `json:"openClipboardLink"`
	AutoCrashReports  bool           `json:"autoCrashReports"`

	AISummaryEnabled     bool `json:"aiSummaryEnabled"`
	OfficialAISummary    bool `json:"officialAISummary"`
	OfficialAIRawMode    bool `json:"officialAIRawMode"`
	OfficialAIShortPosts bool `json:"officialAIShortPosts"`
	OfficialAIShortAuto  bool `json:"officialAIShortAuto"`

	HomeChannelOrder     []string                     `json:"homeChannelOrder"`
	HomeChannels         []string                     `json:"homeChannels"`
	HomeBuiltInOrder     []tabKind                    `json:"homeBuiltInOrder"`
	FollowGroup          int                          `json:"followGroup"`
	AccountCards         map[string]accountCardLayout `json:"accountCards"`
	AccountShortcuts     map[string][]string          `json:"accountShortcuts"`
	HiddenServiceNotices map[string][]string          `json:"hiddenServiceNotices"`

	ArticleMarkdownTools bool                `json:"articleMarkdownTools"`
	RecentComposerEmoji  []string            `json:"recentComposerEmoji"`
	RecentPostBoards     []backend.PageEntry `json:"recentPostBoards"`
	TradeCity            string              `json:"tradeCity"`
}

type backupServices struct {
	Proxy             string                  `json:"proxy"`
	DNS               string                  `json:"dns"`
	CustomAIEnabled   bool                    `json:"customAIEnabled"`
	CustomAIManual    bool                    `json:"customAIManual"`
	CustomAICache     bool                    `json:"customAICache"`
	CustomAIMinLength int                     `json:"customAIMinLength"`
	CustomAI          backend.SummaryProvider `json:"customAI"`
}

// backupDevice is the app's side of the device identity; the backend's is
// in Identity.
type backupDevice struct {
	RandomDeviceModel bool `json:"randomDeviceModel"`
}

// backupOf takes the chosen parts of the local state; identity is the
// backend's export of the accounts and the device.
func backupOf(s localState, parts partSet, identity []byte, version string, now time.Time) backupFile {
	f := backupFile{Format: backupFormat, Version: backupVersion, ExportedAt: now, AppVersion: version, Parts: parts.list()}
	if parts[partLocal] {
		f.Local = &backupLocal{BlockRules: s.BlockRules, LocalFollows: s.LocalFollows, LocalFolders: s.LocalFolders,
			History: s.History, Searches: s.Searches}
	}
	if parts[partSettings] {
		f.Settings = &backupSettings{
			ThemeMode: s.ThemeMode, TextScale: s.TextScale, Monet: s.Monet, ThemeColor: s.ThemeColor,
			CustomThemeColor: s.CustomThemeColor, BackgroundMode: s.BackgroundMode, BackgroundColor: s.BackgroundColor,
			HideHotSearches: s.HideHotSearches, HideNews: s.HideNews, HideRecentVisits: s.HideRecentVisits, DetailAuthor: s.DetailAuthor, WideLayout: s.WideLayout, DisableLiquidGlass: s.DisableLiquidGlass,
			FloatingNavBar: s.FloatingNavBar, AutoHideNavBar: s.AutoHideNavBar,
			DisableFrostedGlass: s.DisableFrostedGlass, FrostTransparency: s.FrostTransparency,
			PredictiveBack: s.PredictiveBack, DesktopListWidth: s.DesktopListWidth, PostWidth: s.PostWidth,
			ViewerMode: s.ViewerMode, HDRDisplay: s.HDRDisplay, LivePhotoAudio: s.LivePhotoAudio, ImageCacheLimitMB: s.ImageCacheLimitMB,
			LocalOff:       append([]localFeature{}, s.LocalOff...),
			FollowOnDevice: &s.FollowOnDevice, HistoryEnabled: s.HistoryEnabled, OpenClipboardLink: s.OpenClipboardLink, AutoCrashReports: s.AutoCrashReports,
			AISummaryEnabled: s.AISummaryEnabled, OfficialAISummary: s.OfficialAISummary, OfficialAIRawMode: s.OfficialAIRawMode,
			OfficialAIShortPosts: s.OfficialAIShortPosts, OfficialAIShortAuto: s.OfficialAIShortAuto,
			HomeChannelOrder: s.HomeChannelOrder, HomeChannels: s.HomeChannels, HomeBuiltInOrder: s.HomeBuiltInOrder,
			FollowGroup: s.FollowGroup, AccountCards: s.AccountCards, AccountShortcuts: s.AccountShortcuts,
			HiddenServiceNotices: make(map[string][]string, len(s.HiddenServiceNotices)),
			ArticleMarkdownTools: s.ArticleMarkdownTools, RecentComposerEmoji: s.RecentComposerEmoji,
			RecentPostBoards: s.RecentPostBoards, TradeCity: s.TradeCity,
		}
		maps.Copy(f.Settings.HiddenServiceNotices, s.HiddenServiceNotices)
	}
	if parts[partServices] {
		f.Services = &backupServices{Proxy: s.Proxy, DNS: s.DNS, CustomAIEnabled: s.CustomAIEnabled,
			CustomAIManual: s.CustomAIManual, CustomAICache: s.CustomAICache, CustomAIMinLength: s.CustomAIMinLength,
			CustomAI: s.CustomAI}
	}
	if parts[partDevice] {
		f.Device = &backupDevice{RandomDeviceModel: s.RandomDeviceModel}
	}
	if parts[partAccounts] || parts[partDevice] {
		f.Identity = identity
	}
	return f
}

// merged puts the backup's records ahead of the device's and leaves out
// the device's that a backup record stands for.
func merged[T any](backup, device []T, key func(T) string) []T {
	out := slices.Clone(backup)
	seen := map[string]bool{}
	for _, r := range backup {
		seen[key(r)] = true
	}
	for _, r := range device {
		if !seen[key(r)] {
			out = append(out, r)
		}
	}
	return out
}

// restoreInto merges into s the chosen parts of the backup. A record the
// backup and the device share, by its ID, takes the backup's; the device's
// other records stay. Settings, which hold one value each, take the
// backup's.
func (f backupFile) restoreInto(s localState, parts partSet) localState {
	if d := f.Local; parts[partLocal] {
		ruleKey := func(r backend.BlockRule) string { return string(r.Kind) + ":" + strings.ToLower(r.ID) }
		s.BlockRules = merged(d.BlockRules, s.BlockRules, ruleKey)
		s.LocalFollows = merged(d.LocalFollows, s.LocalFollows, localFollow.key)
		folders := merged(d.LocalFolders, s.LocalFolders, func(f localFolder) string { return f.ID })
		for i, folder := range folders[:len(d.LocalFolders)] {
			if j := slices.IndexFunc(s.LocalFolders, func(f localFolder) bool { return f.ID == folder.ID }); j >= 0 {
				folders[i].Items = merged(folder.Items, s.LocalFolders[j].Items, func(it localFavorite) string { return it.FeedID })
			}
		}
		s.LocalFolders = folders
		// Keep existing records when the combined history exceeds the local limit.
		history := slices.Clone(s.History)
		for _, entry := range d.History {
			if i := slices.IndexFunc(history, func(h historyEntry) bool { return h.FeedID == entry.FeedID }); i >= 0 {
				if entry.ViewedAt.IsZero() {
					entry.ViewedAt = history[i].ViewedAt
				}
				history[i] = entry
			} else if len(history) < localHistoryLimit {
				history = append(history, entry)
			}
		}
		slices.SortStableFunc(history, func(x, y historyEntry) int { return y.ViewedAt.Compare(x.ViewedAt) })
		s.History = history
		searches := merged(s.Searches, d.Searches, func(q string) string { return q })
		s.Searches = searches[:min(len(searches), recentSearchLimit)]
	}
	if d := f.Settings; parts[partSettings] {
		s.ThemeMode, s.TextScale, s.Monet, s.ThemeColor = d.ThemeMode, d.TextScale, d.Monet, d.ThemeColor
		s.CustomThemeColor, s.BackgroundMode, s.BackgroundColor = d.CustomThemeColor, d.BackgroundMode, d.BackgroundColor
		s.HideHotSearches = d.HideHotSearches || d.HideTrending
		s.HideNews = d.HideNews || d.HideTrending
		s.HideRecentVisits, s.DetailAuthor, s.WideLayout = d.HideRecentVisits, d.DetailAuthor, d.WideLayout
		s.DisableLiquidGlass, s.PredictiveBack = d.DisableLiquidGlass, d.PredictiveBack
		s.FloatingNavBar, s.AutoHideNavBar = d.FloatingNavBar, d.AutoHideNavBar
		s.DisableFrostedGlass, s.FrostTransparency = d.DisableFrostedGlass, d.FrostTransparency
		s.DesktopListWidth, s.PostWidth = d.DesktopListWidth, d.PostWidth
		s.ViewerMode = d.ViewerMode
		s.HDRDisplay, s.LivePhotoAudio, s.ImageCacheLimitMB = d.HDRDisplay, d.LivePhotoAudio, d.ImageCacheLimitMB
		if d.LocalOff != nil {
			s.LocalOff = d.LocalOff
		}
		if d.FollowOnDevice != nil {
			s.FollowOnDevice = *d.FollowOnDevice
		}
		s.HistoryEnabled, s.OpenClipboardLink, s.AutoCrashReports = d.HistoryEnabled, d.OpenClipboardLink, d.AutoCrashReports
		s.AISummaryEnabled, s.OfficialAISummary, s.OfficialAIRawMode = d.AISummaryEnabled, d.OfficialAISummary, d.OfficialAIRawMode
		s.OfficialAIShortPosts, s.OfficialAIShortAuto = d.OfficialAIShortPosts, d.OfficialAIShortAuto
		s.HomeChannelOrder, s.HomeChannels, s.HomeBuiltInOrder = d.HomeChannelOrder, d.HomeChannels, d.HomeBuiltInOrder
		s.FollowGroup, s.AccountCards, s.AccountShortcuts = d.FollowGroup, d.AccountCards, d.AccountShortcuts
		if d.HiddenServiceNotices != nil {
			s.HiddenServiceNotices = d.HiddenServiceNotices
		}
		s.ArticleMarkdownTools, s.RecentComposerEmoji = d.ArticleMarkdownTools, d.RecentComposerEmoji
		s.RecentPostBoards, s.TradeCity = d.RecentPostBoards, d.TradeCity
	}
	if d := f.Services; parts[partServices] {
		s.Proxy, s.DNS = d.Proxy, d.DNS
		s.CustomAIEnabled, s.CustomAIManual, s.CustomAICache = d.CustomAIEnabled, d.CustomAIManual, d.CustomAICache
		s.CustomAIMinLength, s.CustomAI = d.CustomAIMinLength, d.CustomAI
	}
	if d := f.Device; parts[partDevice] {
		s.RandomDeviceModel = d.RandomDeviceModel
	}
	return s
}

// writeBackup writes the backup f as a zip, with the draft folders under
// draftRoot when f holds drafts.
func writeBackup(w io.Writer, f backupFile, draftRoot string) error {
	z := zip.NewWriter(w)
	manifest, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	m, err := z.Create(backupManifest)
	if err != nil {
		return err
	}
	if _, err := m.Write(manifest); err != nil {
		return err
	}
	if f.parts()[partDrafts] {
		if err := addDrafts(z, draftRoot); err != nil {
			return err
		}
	}
	return z.Close()
}

// addDrafts stores the files of every draft folder, <account>/<draft>/<file>,
// as they are: the pictures are compressed already.
func addDrafts(z *zip.Writer, root string) error {
	return filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		// There is no folder before the first draft, and a draft published or
		// deleted meanwhile leaves the others to store.
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, p)
		if err != nil || !d.Type().IsRegular() || !validDraftPath(filepath.ToSlash(rel)) {
			return err
		}
		in, err := os.Open(p)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		defer in.Close()
		w, err := z.CreateHeader(&zip.FileHeader{Name: backupDrafts + filepath.ToSlash(rel), Method: zip.Store})
		if err != nil {
			return err
		}
		_, err = io.Copy(w, in)
		return err
	})
}

// validDraftPath reports whether p names a file in a draft folder: an
// account's hash, a draft ID and a file name, none leaving the folder.
func validDraftPath(p string) bool {
	parts := strings.Split(p, "/")
	if len(parts) != 3 || !filepath.IsLocal(filepath.FromSlash(p)) || path.Clean(p) != p {
		return false
	}
	if _, err := hex.DecodeString(parts[0]); err != nil || len(parts[0]) != 64 {
		return false
	}
	for _, part := range parts[1:] {
		if part == "" || strings.HasPrefix(part, ".") || strings.ContainsAny(part, `\:`) {
			return false
		}
	}
	return true
}

var errNotBackup = errors.New("这个文件不是MyGoolApk备份，或已经损坏")

// readBackup reads and checks a backup's manifest and draft names, so a
// restore writes only data the app can use.
func readBackup(r io.ReaderAt, size int64) (backupFile, error) {
	z, err := zip.NewReader(r, size)
	if err != nil {
		return backupFile{}, errNotBackup
	}
	var manifest *zip.File
	var drafts []*zip.File
	draftRoom := uint64(draftArchiveLimit)
	for _, e := range z.File {
		switch {
		case e.Name == backupManifest:
			manifest = e
		case strings.HasPrefix(e.Name, backupDrafts) && !e.FileInfo().IsDir():
			if !validDraftPath(strings.TrimPrefix(e.Name, backupDrafts)) {
				return backupFile{}, errors.New("备份内容有误：草稿文件的位置无效")
			}
			if e.UncompressedSize64 > draftRoom {
				return backupFile{}, errors.New("备份中的草稿超过1GB")
			}
			draftRoom -= e.UncompressedSize64
			drafts = append(drafts, e)
		}
	}
	if manifest == nil || manifest.UncompressedSize64 > maxManifestSize {
		return backupFile{}, errNotBackup
	}
	m, err := manifest.Open()
	if err != nil {
		return backupFile{}, errNotBackup
	}
	defer m.Close()
	data, err := io.ReadAll(io.LimitReader(m, maxManifestSize))
	var f backupFile
	if err != nil || json.Unmarshal(data, &f) != nil || f.Format != backupFormat {
		return backupFile{}, errNotBackup
	}
	if f.Version < 1 || f.Version > backupVersion {
		return backupFile{}, fmt.Errorf("备份来自更新的版本（格式%d），请先更新MyGoolApk", f.Version)
	}
	if err := f.check(); err != nil {
		return backupFile{}, fmt.Errorf("备份内容有误：%w", err)
	}
	if f.parts()[partDrafts] {
		f.drafts = drafts
	}
	return f, nil
}

func (f backupFile) check() error {
	parts := f.parts()
	for p := range parts {
		if !slices.ContainsFunc(backupParts, func(d backupPartInfo) bool { return d.part == p }) {
			return errors.New("未知的备份内容")
		}
	}
	missing := parts[partLocal] && f.Local == nil || parts[partSettings] && f.Settings == nil ||
		parts[partServices] && f.Services == nil || parts[partDevice] && f.Device == nil ||
		(parts[partAccounts] || parts[partDevice]) && len(f.Identity) == 0
	if missing {
		return errors.New("缺少列出的数据")
	}
	if f.Local != nil {
		if err := f.Local.check(); err != nil {
			return err
		}
	}
	if f.Settings != nil {
		if err := f.Settings.check(); err != nil {
			return err
		}
	}
	if s := f.Services; s != nil {
		if _, err := netconf.ParseProxy(s.Proxy); err != nil {
			return errors.New("代理设置无效")
		}
		if _, err := netconf.ParseDNS(s.DNS); err != nil {
			return errors.New("DNS设置无效")
		}
	}
	return nil
}

func (d *backupLocal) check() error {
	for _, r := range d.BlockRules {
		if !r.Valid() {
			return errors.New("屏蔽规则无效")
		}
	}
	for _, f := range d.LocalFollows {
		if f.ID == "" || (f.Kind != followUser && f.Kind != followTopic && f.Kind != followProduct) {
			return errors.New("本地关注的对象无效")
		}
	}
	folders := map[string]bool{}
	for _, f := range d.LocalFolders {
		if f.ID == "" || strings.TrimSpace(f.Name) == "" || folders[f.ID] {
			return errors.New("收藏夹无效或重复")
		}
		folders[f.ID] = true
		for _, it := range f.Items {
			if it.FeedID == "" {
				return errors.New("本地收藏缺少帖子")
			}
		}
	}
	for _, h := range d.History {
		if h.FeedID == "" {
			return errors.New("浏览历史缺少帖子")
		}
	}
	return nil
}

func (d *backupSettings) check() error {
	switch {
	case d.ThemeMode < 0 || d.ThemeMode > 2:
		return errors.New("深色模式设置无效")
	case d.TextScale != 0 && (d.TextScale < textScaleMin || d.TextScale > textScaleMax):
		return errors.New("字体大小设置无效")
	case d.ImageCacheLimitMB <= 0 || d.ImageCacheLimitMB > maxImageCacheLimitMB:
		return errors.New("图片缓存上限无效")
	case d.FrostTransparency != 0 && (d.FrostTransparency < frostMinTransparency || d.FrostTransparency > frostMaxTransparency):
		return errors.New("毛玻璃透明度设置无效")
	}
	return nil
}

func extractDraft(dir string, files []*zip.File) error {
	for _, f := range files {
		in, err := f.Open()
		if err != nil {
			return err
		}
		out, err := os.OpenFile(filepath.Join(dir, path.Base(f.Name)), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			in.Close()
			return err
		}
		// zip checks each file's size and checksum as it is read.
		_, err = io.Copy(out, in)
		in.Close()
		if closeErr := out.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (f backupFile) summary(parts partSet) string {
	var names []string
	for _, p := range parts.list() {
		name := partTitle(p)
		switch p {
		case partLocal:
			n := 0
			for _, folder := range f.Local.LocalFolders {
				n += len(folder.Items)
			}
			name += "（" + strconv.Itoa(len(f.Local.BlockRules)) + "条屏蔽规则、" + strconv.Itoa(len(f.Local.LocalFollows)) + "个本地关注、" +
				strconv.Itoa(n) + "条本地收藏、" + strconv.Itoa(len(f.Local.History)) + "条浏览历史）"
		case partDrafts:
			drafts := map[string]bool{}
			for _, file := range f.drafts {
				drafts[path.Dir(file.Name)] = true
			}
			name += "（" + strconv.Itoa(len(drafts)) + "份）"
		}
		names = append(names, name)
	}
	return strings.Join(names, "、")
}

// backupFlow is the sheet's state: the parts to export, or a read backup
// and the parts to restore from it.
type backupFlow struct {
	restore   *backupFile
	available partSet
	defaults  partSet
	// source is the archive a restore reads its drafts from, closed when
	// the flow ends.
	source io.Closer
	tmp    string
}

func (f *backupFlow) close() {
	if f.source != nil {
		f.source.Close()
	}
	if f.tmp != "" {
		os.Remove(f.tmp)
	}
}

func (a *App) endBackupFlow() {
	if f := a.backupFlow.GetUntracked(); f != nil {
		diaglog.Infof("backup: closed sheet")
		a.backupFlow.Set(nil)
		f.close()
	}
}

func (a *App) openExportBackup() {
	available := partSet{}
	chosen := partSet{}
	for _, d := range backupParts {
		available[d.part] = true
		chosen[d.part] = !d.private
	}
	if len(a.backend.SavedAccounts()) == 0 {
		delete(available, partAccounts)
	}
	diaglog.Infof("backup: opened export sheet")
	a.backupFlow.Set(&backupFlow{available: available, defaults: chosen})
}

// exportBackup writes the chosen parts to a file in the cache, then has the
// system save it where the user picks.
func (a *App) exportBackup(cx *core.Scope, parts partSet) {
	f := backupOf(a.local, parts, nil, core.App().Version, time.Now())
	pending, root, cache := a.draftWrite, filepath.Join(a.dir, "compose-drafts"), cx.CacheDir()
	identity := a.backend
	backgroundOn(cx, func(ctx context.Context) (string, error) {
		if parts[partAccounts] || parts[partDevice] {
			data, err := identity.ExportIdentity(parts.identity())
			if err != nil {
				return "", err
			}
			f.Identity = data
		}
		if pending != nil && parts[partDrafts] {
			select {
			case <-pending:
			case <-ctx.Done():
				return "", ctx.Err()
			}
		}
		out, err := os.CreateTemp(cache, "backup-*.zip")
		if err != nil {
			return "", err
		}
		err = writeBackup(out, f, root)
		if closeErr := out.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			os.Remove(out.Name())
			return "", err
		}
		return out.Name(), nil
	}, func(tmp string, err error) {
		if err != nil {
			diaglog.Warnf("backup: export failed: %v", err)
			a.notice("导出失败：" + err.Error())
			return
		}
		name := "MyGoolApk备份-" + time.Now().Format("20060102-1504") + ".zip"
		diaglog.Infof("backup: export of %s", parts.titles())
		cx.SaveFile(core.SaveOptions{Name: name, MIME: "application/zip", Path: tmp}, func(saved bool, _ string, err error) {
			os.Remove(tmp)
			switch {
			case err != nil:
				diaglog.Warnf("backup: export failed: %v", err)
				a.notice("导出失败：" + err.Error())
			case saved:
				diaglog.Infof("backup: exported")
				a.notice("备份已导出")
			default:
				diaglog.Infof("backup: export cancelled")
			}
		})
	})
}

// importBackup reads a picked backup and, when it can be used, offers the
// parts it holds.
func (a *App) importBackup(cx *core.Scope) {
	cache := cx.CacheDir()
	cx.PickFiles(core.PickFilesOptions{Title: "选择MyGoolApk备份"}, func(files []core.File, err error) {
		if err != nil {
			diaglog.Warnf("backup: pick failed: %v", err)
			a.notice("无法打开文件：" + err.Error())
			return
		}
		if len(files) == 0 {
			return
		}
		file := files[0]
		background(a, func(context.Context) (*backupFlow, error) {
			if file.Temporary {
				defer os.Remove(file.Path)
			}
			flow, err := openBackup(file, cache)
			if err != nil {
				return nil, err
			}
			return flow, nil
		}, func(flow *backupFlow, err error) {
			if cx.Disposed() {
				if flow != nil {
					flow.close()
				}
				return
			}
			if err != nil {
				diaglog.Warnf("backup: rejected a file: %v", err)
				cx.ShowAlert(core.AlertConfig{Title: "无法恢复备份", Message: err.Error() + "。本地数据没有变化。",
					Actions: []core.AlertAction{{Label: "好", Role: core.AlertCancel}}}, func(int) {})
				return
			}
			diaglog.Infof("backup: read %s from %s", flow.available.titles(), flow.restore.ExportedAt.Format(time.DateOnly))
			a.backupFlow.Set(flow)
		})
	})
}

// removeBackupTemps deletes the archives a process killed during an export or
// a restore left in the cache: they can hold account tokens.
func removeBackupTemps(cache string) {
	for _, pattern := range []string{"backup-*.zip", "restore-*.zip"} {
		files, _ := filepath.Glob(filepath.Join(cache, pattern))
		for _, file := range files {
			if err := os.Remove(file); err != nil {
				diaglog.Warnf("backup: leftover archive: %v", err)
			}
		}
	}
}

// openBackup copies the picked file into the cache, where the drafts can
// be read from it later, and reads it.
func openBackup(file core.File, cache string) (*backupFlow, error) {
	in, err := file.Open()
	if err != nil {
		return nil, err
	}
	defer in.Close()
	tmp, err := os.CreateTemp(cache, "restore-*.zip")
	if err != nil {
		return nil, err
	}
	flow := &backupFlow{source: tmp, tmp: tmp.Name()}
	size, err := io.Copy(tmp, io.LimitReader(in, draftArchiveLimit+1))
	if err == nil && size > draftArchiveLimit {
		err = errNotBackup
	}
	var f backupFile
	if err == nil {
		f, err = readBackup(tmp, size)
		if errors.Is(err, errNotBackup) {
			// c001apk's backups are JSON; their local data comes over.
			if c, cerr := readC001apkBackup(io.NewSectionReader(tmp, 0, size)); cerr == nil {
				f, err = c, nil
			}
		}
	}
	if err != nil {
		flow.close()
		return nil, err
	}
	flow.restore, flow.available = &f, f.parts()
	flow.defaults = flow.available
	return flow, nil
}

func (a *App) confirmRestore(cx *core.Scope, flow *backupFlow, parts partSet) {
	f := *flow.restore
	message := "备份导出于" + f.ExportedAt.Local().Format("2006-01-02 15:04") + "，将恢复" + f.summary(parts) +
		"。同一条记录以备份为准，本地的其他记录保留"
	if parts[partSettings] || parts[partServices] || parts[partDevice] {
		message += "，设置项改为备份中的值"
	}
	if parts[partAccounts] {
		message += "。备份中的账号会加入账号列表，已登录时当前账号不变"
	}
	cx.ShowAlert(core.AlertConfig{
		Title:      "恢复备份？",
		Message:    message + "。",
		Cancelable: true,
		Actions:    []core.AlertAction{{Label: "取消", Role: core.AlertCancel}, {Label: "恢复"}},
	}, func(choice int) {
		if choice != 1 {
			diaglog.Infof("backup: restore cancelled")
			return
		}
		a.restoreBackup(flow, parts)
	})
}

func (a *App) restoreBackup(flow *backupFlow, parts partSet) {
	if a.sessionBusy.GetUntracked() {
		return
	}
	a.sessionBusy.Set(true)
	f := *flow.restore
	pending, dir := a.draftWrite, a.dir
	type preparedRestore struct {
		restore *stagedBackup
		stop    func() bool
	}
	backgroundOn(a.cx, func(ctx context.Context) (preparedRestore, error) {
		if pending != nil && parts[partDrafts] {
			select {
			case <-pending:
			case <-ctx.Done():
				return preparedRestore{}, ctx.Err()
			}
		}
		staged, err := stageBackup(dir, f, parts)
		if err != nil {
			return preparedRestore{}, err
		}
		stop := context.AfterFunc(ctx, func() { os.RemoveAll(staged.stage) })
		return preparedRestore{restore: staged, stop: stop}, nil
	}, func(prepared preparedRestore, err error) {
		a.sessionBusy.Set(false)
		var b backend.Backend
		if err == nil {
			prepared.stop()
			// Merge on the graph after staging, alongside ordinary local-state writes.
			b, err = prepared.restore.apply(a.cx.Context(), a.backend, f.restoreInto(a.local, parts), f, parts)
		}
		a.endBackupFlow()
		if err != nil {
			diaglog.Warnf("backup: restore failed: %v", err)
			a.notice("恢复失败：" + err.Error())
			return
		}
		diaglog.Infof("backup: restored %s", parts.titles())
		a.applyRestored(b, parts, "已恢复备份")
	})
}

// applyRestored puts into effect what a restore changed outside the state
// file, then builds the app again on the restored state, as a change of
// account builds it.
func (a *App) applyRestored(b backend.Backend, parts partSet, notice string) {
	s := loadLocalState(a.dir)
	if parts[partServices] {
		applyNetwork(s, a.insecureTLS.GetUntracked())
		if err := b.SetSummaryCacheEnabled(s.CustomAICache); err != nil {
			diaglog.Warnf("summary cache: %v", err)
		}
	}
	if parts[partSettings] {
		a.images.cacheLimitMB.Store(s.ImageCacheLimitMB)
	}
	a.setSession(appSession{backend: b, tab: a.tab.GetUntracked(), notice: notice, checkSession: parts[partAccounts]})
}

// backupSheet picks the parts to export, or to restore from a read backup.
func (a *App) backupSheet() core.Node {
	return core.Func(func(cx *core.Scope) core.Node {
		open := func() bool { return a.backupFlow.Get() != nil }
		// The closing sheet keeps the last flow until its exit finishes.
		var last *backupFlow
		shown := core.NewMemo(cx, func() *backupFlow {
			if f := a.backupFlow.Get(); f != nil {
				last = f
			}
			return last
		})
		rows := core.Dynamic(func(cx *core.Scope) core.Node {
			flow := shown.Get()
			if flow == nil {
				return nil
			}
			if a.sessionBusy.Get() {
				return row(core.Style{Gap: 12, AlignItems: core.AlignCenter}, "", spinner(),
					label("正在恢复备份…", textBody, 400, "text-on-surface"))
			}
			chosen := core.NewSignalFunc(cx, flow.defaults, nil)
			var items []core.Node
			for _, d := range backupParts {
				if !flow.available[d.part] {
					continue
				}
				p := d.part
				on := func() bool { return chosen.Get()[p] }
				item := tap(d.title, func() {
					next := maps.Clone(chosen.GetUntracked())
					next[p] = !next[p]
					chosen.Set(next)
				}, core.Style{Direction: core.Row, MinHeight: core.Pt(64), Padding: core.Symmetric(8, 4), Gap: 16, AlignItems: core.AlignCenter}, "",
					column(fill.Merge(core.Style{Gap: 2}), "",
						label(d.title, textBody, 400, "text-on-surface"),
						label(d.detail, textSecondary, 400, "text-on-surface-variant")),
					core.Show{When: on, Then: func(*core.Scope) core.Node { return icon(&symbols.Check, 24, "text-primary") }})
				item.Role, item.Checked = core.RoleCheckbox, on
				items = append(items, item)
			}
			title, action := "导出备份", "导出"
			note := "包含账号登录信息或API Key的备份请妥善保管。诊断日志和缓存不会导出。"
			if flow.restore != nil {
				title, action = "恢复备份", "恢复"
				note = "备份导出于" + flow.restore.ExportedAt.Local().Format("2006-01-02 15:04") + "。只恢复选中的内容，其余保持不变。"
			}
			run := func() {
				parts := chosen.GetUntracked()
				if flow.restore != nil {
					a.confirmRestore(a.cx, flow, parts)
					return
				}
				a.endBackupFlow()
				a.exportBackup(a.cx, parts)
			}
			return column(core.Style{Gap: 8}, "",
				column(core.Style{Gap: 4}, "",
					label(title, textTitle, 500, "text-on-surface"),
					label(note, textSecondary, 400, "text-on-surface-variant")),
				column(core.Style{}, "", items...),
				row(core.Style{AlignItems: core.AlignCenter, Gap: 8}, "", spacer,
					textButton("取消", a.endBackupFlow),
					filledButton(action, func() bool { return len(chosen.Get().list()) > 0 }, run)))
		})
		return a.bottomSheet(open, func() {
			if !a.sessionBusy.GetUntracked() {
				a.endBackupFlow()
			}
		}, sheetScroll(core.Scroll{Style: core.Style{MaxHeight: core.Pt(560)}, Children: []core.Node{rows}}))
	})
}

// backupPage exports and restores backups, MyGoolApk's or c001apk's.
func (a *App) backupPage(cx *core.Scope) core.Node {
	return a.screen(titled("备份与恢复"), nil,
		core.Scroll{Style: fill, Children: []core.Node{column(core.Style{Padding: core.Edges{Top: 8, Right: 16, Left: 16}, Gap: 8}, "",
			listGroup(
				listItem(&symbols.Upload, "导出备份", nil, a.openExportBackup),
				listItem(&symbols.Download, "恢复备份", nil, func() { a.importBackup(cx) }),
			),
			settingsNote("导出时可以选择本地数据、设置、草稿、网络与AI服务、账号登录信息和设备身份，诊断日志和缓存不会导出。恢复时与本地数据合并，也可以导入c001apk的备份。"),
			bottomSpace(24, true),
		)}})
}
