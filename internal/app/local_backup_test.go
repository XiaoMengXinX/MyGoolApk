package app

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"app/internal/backend"
)

func backupSample() localState {
	s := loadLocalState(os.TempDir() + "/no-such-dir")
	s.BlockRules = []backend.BlockRule{{Kind: backend.RuleKeyword, ID: "手机"}, {Kind: backend.RuleUser, ID: "7", Global: true}}
	s.LocalFollows = []localFollow{{Kind: followTopic, ID: "鸿蒙7", Title: "鸿蒙7"}}
	s.LocalFolders = []localFolder{{ID: "a", Name: "默认收藏夹", Items: []localFavorite{{FeedID: "75452181", Excerpt: "聊天背景"}}}}
	s.History = []historyEntry{{FeedID: "1", Title: "看过"}}
	s.ViewerMode = viewerStandard
	s.ThemeMode, s.TextScale = 2, 1.1
	s.AutoHideNavBar = true
	s.DesktopListWidth, s.PostWidth = 420, 680
	s.CustomAI = backend.SummaryProvider{APIKey: "sk-secret"}
	s.Proxy, s.RandomDeviceModel = "user:pass@proxy:8080", true
	return s
}

func allParts() partSet {
	s := partSet{}
	for _, d := range backupParts {
		s[d.part] = true
	}
	return s
}

func zipBackup(t *testing.T, f backupFile, draftRoot string) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := writeBackup(&buf, f, draftRoot); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func readZip(data []byte) (backupFile, error) {
	return readBackup(bytes.NewReader(data), int64(len(data)))
}

// sampleDraft writes a draft folder as compose-drafts keeps it.
func sampleDraft(t *testing.T, root, id, text string) string {
	t.Helper()
	dir := filepath.Join(root, strings.Repeat("ab", 32), id)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string]string{"draft.json": `{"text":"` + text + `"}`, "photo.jpg": "jpeg"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestBackupCarriesOnlyTheChosenParts(t *testing.T) {
	parts := partSet{partLocal: true, partSettings: true}
	data := zipBackup(t, backupOf(backupSample(), parts, []byte(`{"secret":1}`), "0.2.1", time.Now()), t.TempDir())
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := archive.Open(backupManifest)
	if err != nil {
		t.Fatal(err)
	}
	defer manifest.Close()
	payload, err := io.ReadAll(manifest)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"sk-secret", "user:pass", "randomDeviceModel", `"identity"`} {
		if bytes.Contains(payload, []byte(secret)) {
			t.Errorf("the backup holds %q", secret)
		}
	}
	f, err := readZip(data)
	if err != nil {
		t.Fatal(err)
	}
	current := loadLocalState(t.TempDir())
	current.Proxy = "kept:1"
	got := f.restoreInto(current, f.parts())
	if len(got.BlockRules) != 2 || len(got.LocalFollows) != 1 || len(got.LocalFolders) != 1 ||
		len(got.LocalFolders[0].Items) != 1 || len(got.History) != 1 || got.ViewerMode != viewerStandard || got.ThemeMode != 2 || got.TextScale != 1.1 || !got.AutoHideNavBar {
		t.Errorf("restored state = %+v", got)
	}
	if got.DesktopListWidth != 420 || got.PostWidth != 680 {
		t.Errorf("restored widths = %g, %g", got.DesktopListWidth, got.PostWidth)
	}
	if got.Proxy != "kept:1" || got.CustomAI.APIKey != "" || got.RandomDeviceModel {
		t.Errorf("a restore changed what the backup does not hold: %+v", got)
	}
}

func TestFullBackupRestoresServicesIdentityAndDrafts(t *testing.T) {
	from := t.TempDir()
	sampleDraft(t, from, "draft-1", "备份里的")
	identity := []byte(`{"accounts":true}`)
	f, err := readZip(zipBackup(t, backupOf(backupSample(), allParts(), identity, "", time.Now()), from))
	if err != nil {
		t.Fatal(err)
	}
	got := f.restoreInto(loadLocalState(t.TempDir()), f.parts())
	if got.Proxy != "user:pass@proxy:8080" || got.CustomAI.APIKey != "sk-secret" || !got.RandomDeviceModel {
		t.Errorf("services and device settings = %+v", got)
	}
	var compact bytes.Buffer
	if json.Compact(&compact, f.Identity); compact.String() != string(identity) {
		t.Errorf("identity = %s", f.Identity)
	}
	dir := t.TempDir()
	to := filepath.Join(dir, "compose-drafts")
	stale := sampleDraft(t, to, "draft-1", "本机的")
	other := sampleDraft(t, to, "draft-2", "另一份")
	staged, err := stageBackup(dir, f, f.parts())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := staged.apply(t.Context(), newFakeBackend(), got, f, f.parts()); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(filepath.Join(stale, "draft.json")); !strings.Contains(string(data), "备份里的") {
		t.Errorf("the same draft after a restore = %s", data)
	}
	if _, err := os.Stat(filepath.Join(other, "draft.json")); err != nil {
		t.Errorf("another draft is gone: %v", err)
	}
}

type rejectingBackupBackend struct{ *fakeBackend }

func (b rejectingBackupBackend) RestoreIdentity([]byte, backend.IdentityParts) (backend.Backend, error) {
	return nil, errors.New("invalid identity")
}

func TestRejectedBackupRestoresOriginalFiles(t *testing.T) {
	source := t.TempDir()
	sampleDraft(t, source, "draft-1", "备份里的")
	parts := partSet{partSettings: true, partDrafts: true, partAccounts: true}
	f, err := readZip(zipBackup(t, backupOf(backupSample(), parts, []byte(`{"accounts":true}`), "", time.Now()), source))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	before := loadLocalState(dir)
	if err := writeLocalState(dir, before); err != nil {
		t.Fatal(err)
	}
	stale := sampleDraft(t, filepath.Join(dir, "compose-drafts"), "draft-1", "本机的")
	staged, err := stageBackup(dir, f, parts)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := staged.apply(t.Context(), rejectingBackupBackend{newFakeBackend()}, f.restoreInto(before, parts), f, parts); err == nil {
		t.Fatal("invalid identity was accepted")
	}
	if got := loadLocalState(dir); got.ThemeMode != before.ThemeMode {
		t.Fatalf("theme after failed restore = %d, want %d", got.ThemeMode, before.ThemeMode)
	}
	if data, _ := os.ReadFile(filepath.Join(stale, "draft.json")); !strings.Contains(string(data), "本机的") {
		t.Errorf("existing draft lost on rejected restore: %s", data)
	}
}

// The parts a restore leaves out keep their current values.
func TestRestoreTakesOnlyTheChosenParts(t *testing.T) {
	f, err := readZip(zipBackup(t, backupOf(backupSample(), allParts(), []byte(`{}`), "", time.Now()), t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	current := loadLocalState(t.TempDir())
	current.Searches = []string{"本机的"}
	got := f.restoreInto(current, partSet{partServices: true})
	if len(got.Searches) != 1 || got.Searches[0] != "本机的" || got.Proxy != "user:pass@proxy:8080" {
		t.Errorf("restored state = %+v", got)
	}
}

func TestRestorePreservesUnreadableLocalState(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "local-state.json")
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	const original = "recoverable data"
	if err := os.WriteFile(filepath.Join(path, "data"), []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	current := loadLocalState(dir)
	if current.readErr == nil {
		t.Fatal("loading a directory as local state did not fail")
	}
	parts := partSet{partSettings: true}
	sample := backupSample()
	f := backupOf(sample, parts, nil, "", time.Now())
	staged, err := stageBackup(dir, f, parts)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := staged.apply(t.Context(), newFakeBackend(), f.restoreInto(current, parts), f, parts); err != nil {
		t.Fatal(err)
	}
	if got := loadLocalState(dir); got.readErr != nil || got.ThemeMode != sample.ThemeMode {
		t.Fatalf("restored theme = %v, read error = %v", got.ThemeMode, got.readErr)
	}
	saved, err := filepath.Glob(path + ".corrupt-*/data")
	if err != nil || len(saved) != 1 {
		t.Fatalf("preserved data paths = %v, %v", saved, err)
	}
	if data, err := os.ReadFile(saved[0]); err != nil || string(data) != original {
		t.Fatalf("preserved data = %q, %v", data, err)
	}
}

func TestBackupRejectsWhatItCannotUse(t *testing.T) {
	good := zipBackup(t, backupOf(backupSample(), partSet{partLocal: true, partSettings: true}, nil, "", time.Now()), t.TempDir())
	manifest := func(edit func(string) string) []byte {
		f, err := readZip(good)
		if err != nil {
			t.Fatal(err)
		}
		data, _ := json.MarshalIndent(f, "", "  ")
		var buf bytes.Buffer
		z := zip.NewWriter(&buf)
		w, _ := z.Create(backupManifest)
		w.Write([]byte(edit(string(data))))
		z.Close()
		return buf.Bytes()
	}
	badDraft := func() []byte {
		var buf bytes.Buffer
		z := zip.NewWriter(&buf)
		w, _ := z.Create(backupManifest)
		f, _ := readZip(good)
		data, _ := json.Marshal(f)
		w.Write(data)
		z.Create(backupDrafts + "../../local-state.json")
		z.Close()
		return buf.Bytes()
	}
	for name, file := range map[string][]byte{
		"not a zip":      []byte(`{"format":"mygoolapk-backup"}`),
		"cut short":      good[:len(good)/2],
		"another format": manifest(func(s string) string { return strings.Replace(s, backupFormat, "other", 1) }),
		"newer version":  manifest(func(s string) string { return strings.Replace(s, `"version": 1`, `"version": 2`, 1) }),
		"unknown part":   manifest(func(s string) string { return strings.Replace(s, `"local",`, `"local", "everything",`, 1) }),
		"missing part":   manifest(func(s string) string { return strings.Replace(s, `"local",`, `"local", "services",`, 1) }),
		"bad keyword":    manifest(func(s string) string { return strings.Replace(s, `"id": "手机"`, `"id": "机"`, 1) }),
		"bad rule":       manifest(func(s string) string { return strings.Replace(s, `"kind": "user"`, `"kind": "everything"`, 1) }),
		"empty folder":   manifest(func(s string) string { return strings.Replace(s, `"name": "默认收藏夹"`, `"name": " "`, 1) }),
		"draft outside":  badDraft(),
	} {
		if _, err := readZip(file); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// A restore that fails to write leaves the state file as it was.
func TestFailedStateWriteKeepsTheFile(t *testing.T) {
	dir := t.TempDir()
	before := loadLocalState(dir)
	before.Searches = []string{"原来的"}
	if err := writeLocalState(dir, before); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(dir, 0o700)
	next := before
	next.Searches = []string{"恢复的"}
	if err := writeLocalState(dir, next); err == nil {
		t.Skip("the directory accepts writes")
	}
	if got := loadLocalState(dir).Searches; len(got) != 1 || got[0] != "原来的" {
		t.Errorf("searches after a failed write = %v", got)
	}
}

// A state file written before local data existed loads as it did.
func TestOldLocalStateLoads(t *testing.T) {
	dir := t.TempDir()
	old := `{"historyEnabled":true,"monet":false,"predictiveBack":true,"themeMode":1,"searches":["一加"],"homeChannels":["/page?url=V11_HOME_CAR"],"imageCacheLimitMB":512}`
	if err := os.WriteFile(filepath.Join(dir, "local-state.json"), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	s := loadLocalState(dir)
	if s.ThemeMode != 1 || s.Monet || len(s.Searches) != 1 || len(s.HomeChannels) != 1 {
		t.Errorf("old settings = %+v", s)
	}
	if s.BlockRules != nil || s.LocalFollows != nil || s.LocalFolders != nil {
		t.Errorf("old state has local data: %+v", s)
	}
}

func TestCorruptLocalStateSurvivesTheNextSave(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "local-state.json")
	const original = `{"localFollows":[`
	if err := os.WriteFile(path, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	state := loadLocalState(dir)
	state.Searches = []string{"恢复后的设置"}
	if err := writeLocalState(dir, state); err != nil {
		t.Fatal(err)
	}
	if got := loadLocalState(dir).Searches; !slices.Equal(got, state.Searches) {
		t.Fatalf("replacement data = %v", got)
	}
	files, err := filepath.Glob(path + ".corrupt-*")
	if err != nil || len(files) != 1 {
		t.Fatalf("preserved files = %v, err=%v", files, err)
	}
	if saved, err := os.ReadFile(files[0]); err != nil || string(saved) != original {
		t.Fatalf("original contents changed: %q, %v", saved, err)
	}
}

// A restore merges: what the backup and the device share takes the
// backup's, and the device's other records stay.
func TestRestoreMergesLocalData(t *testing.T) {
	f, err := readZip(zipBackup(t, backupOf(backupSample(), partSet{partLocal: true}, nil, "", time.Now()), t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	current := loadLocalState(t.TempDir())
	current.BlockRules = []backend.BlockRule{{Kind: backend.RuleKeyword, ID: "手机", Global: true}, {Kind: backend.RuleKeyword, ID: "广告"}}
	current.LocalFolders = []localFolder{{ID: "a", Name: "本地的名字", Items: []localFavorite{{FeedID: "1"}}}, {ID: "b", Name: "另一个"}}
	current.Searches = []string{"本地的"}
	got := f.restoreInto(current, partSet{partLocal: true})
	if len(got.BlockRules) != 3 || got.BlockRules[0].Global {
		t.Errorf("rules = %+v", got.BlockRules)
	}
	if len(got.LocalFolders) != 2 || got.LocalFolders[0].Name != "默认收藏夹" || len(got.LocalFolders[0].Items) != 2 {
		t.Errorf("folders = %+v", got.LocalFolders)
	}
	if len(got.Searches) != 1 || got.Searches[0] != "本地的" {
		t.Errorf("searches = %v", got.Searches)
	}
}

func TestRestorePreservesExistingHistoryAtTheLimit(t *testing.T) {
	var local localState
	for i := range localHistoryLimit {
		local.History = append(local.History, historyEntry{FeedID: strconv.Itoa(i + 1), ViewedAt: time.Unix(int64(200-i), 0)})
	}
	for i := range recentSearchLimit {
		local.Searches = append(local.Searches, strconv.Itoa(i))
	}
	f := backupFile{Local: &backupLocal{
		History:  []historyEntry{{FeedID: "101", ViewedAt: time.Unix(300, 0)}},
		Searches: []string{"备份里的搜索"},
	}}
	got := f.restoreInto(local, partSet{partLocal: true})
	if !slices.Equal(got.History, local.History) || !slices.Equal(got.Searches, local.Searches) {
		t.Fatal("restoring a backup displaced existing history")
	}
}

func TestC001apkBackupBringsItsLocalData(t *testing.T) {
	file := `{"app":"c001apk_next","version":1,"exportedAt":1767225600000,
		"prefs":{"token":{"t":"str","v":"secret"}},
		"follow":[{"uid":"10","username":"酷友","avatar":"","dateline":1}],
		"collectionFolders":[{"id":"f1","title":"数码","dateline":1}],
		"collection":[{"targetId":"75452181","folderId":"f1"},{"targetId":"123","folderId":"local_default"},{"targetId":"apk.x","folderId":"f1"}],
		"userBlackList":[{"data":"66","id":1}],
		"browseHistory":[{"fid":"9","uid":"1","uname":"作者","avatar":"","device":"","message":"看过的","pubDate":""}]}`
	f, err := readC001apkBackup(strings.NewReader(file))
	if err != nil {
		t.Fatal(err)
	}
	got := f.restoreInto(loadLocalState(t.TempDir()), f.parts())
	if len(got.LocalFollows) != 1 || got.LocalFollows[0].Kind != followUser || got.LocalFollows[0].ID != "10" {
		t.Errorf("follows = %+v", got.LocalFollows)
	}
	if len(got.LocalFolders) != 2 || len(got.LocalFolders[0].Items) != 1 || got.LocalFolders[1].Name != defaultFolderName {
		t.Errorf("folders = %+v", got.LocalFolders)
	}
	if len(got.BlockRules) != 1 || !got.BlockRules[0].Global || len(got.History) != 1 {
		t.Errorf("rules = %+v, history = %+v", got.BlockRules, got.History)
	}
	if _, err := readC001apkBackup(strings.NewReader(`{"app":"other"}`)); err == nil {
		t.Error("another app's file was read")
	}
}

func TestFollowOnDevicePreferenceSurvivesBackup(t *testing.T) {
	before := backupSample()
	before.FollowOnDevice = true
	parts := partSet{partSettings: true}
	f, err := readZip(zipBackup(t, backupOf(before, parts, nil, "", time.Now()), t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	if !f.restoreInto(localState{}, parts).FollowOnDevice {
		t.Fatal("local follow preference was lost")
	}
	f.Settings.FollowOnDevice = nil
	if !f.restoreInto(before, parts).FollowOnDevice {
		t.Fatal("older backup erased the local follow preference")
	}
}

func TestLocalFeatureSwitchesInSettingsBackup(t *testing.T) {
	parts := partSet{partSettings: true}
	current := localState{LocalOff: []localFeature{localFollows}}
	for _, disabled := range [][]localFeature{nil, {localFavorites, localBlocks}} {
		source := backupSample()
		source.LocalOff = disabled
		f, err := readZip(zipBackup(t, backupOf(source, parts, nil, "", time.Now()), t.TempDir()))
		if err != nil {
			t.Fatal(err)
		}
		if got := f.restoreInto(current, parts).LocalOff; !slices.Equal(got, disabled) {
			t.Errorf("disabled features = %v, want %v", got, disabled)
		}
	}
	legacy := backupFile{Settings: &backupSettings{}}
	if got := legacy.restoreInto(current, parts).LocalOff; !slices.Equal(got, current.LocalOff) {
		t.Errorf("older backup changed disabled features to %v", got)
	}
}

func TestServiceNoticeSettingsBackup(t *testing.T) {
	parts := partSet{partSettings: true}
	current := localState{HiddenServiceNotices: map[string][]string{"10": {"notify_system"}}}
	for _, hidden := range [][]string{nil, {"notify_xms_v18", "notify_activity"}} {
		source := backupSample()
		if hidden != nil {
			source.HiddenServiceNotices = map[string][]string{"10": hidden}
		}
		f, err := readZip(zipBackup(t, backupOf(source, parts, nil, "", time.Now()), t.TempDir()))
		if err != nil {
			t.Fatal(err)
		}
		if got := f.restoreInto(current, parts).HiddenServiceNotices["10"]; !slices.Equal(got, hidden) {
			t.Errorf("hidden categories = %v, want %v", got, hidden)
		}
	}
	legacy := backupFile{Settings: &backupSettings{}}
	if got := legacy.restoreInto(current, parts).HiddenServiceNotices["10"]; !slices.Equal(got, current.HiddenServiceNotices["10"]) {
		t.Errorf("older backup changed hidden categories to %v", got)
	}
}

func TestHiddenDiscoveryPreferencesMigrateAndRestore(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "local-state.json"), []byte(`{"hideTrending":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	local := loadLocalState(dir)
	if !local.HideHotSearches || !local.HideNews {
		t.Fatal("the combined setting should hide hot searches and news on upgrade")
	}
	parts := partSet{partSettings: true}
	legacy := backupFile{Settings: &backupSettings{HideTrending: true}}
	if restored := legacy.restoreInto(localState{}, parts); !restored.HideHotSearches || !restored.HideNews {
		t.Fatal("the combined setting should hide hot searches and news on restore")
	}
	local.HideNews = false
	if err := writeLocalState(dir, local); err != nil {
		t.Fatal(err)
	}
	local = loadLocalState(dir)
	if !local.HideHotSearches || local.HideNews {
		t.Fatal("the updated choices should survive reloading local state")
	}
	f, err := readZip(zipBackup(t, backupOf(local, parts, nil, "", time.Now()), t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	if restored := f.restoreInto(localState{HideNews: true}, parts); !restored.HideHotSearches || restored.HideNews {
		t.Fatal("the updated choices should survive restoring a backup")
	}
}

// deletingWriter deletes a draft once the export has begun to store another.
type deletingWriter struct {
	bytes.Buffer
	dir string
}

func (w *deletingWriter) Write(p []byte) (int, error) {
	if w.dir != "" && bytes.Contains(p, []byte("draft-a")) {
		os.RemoveAll(w.dir)
		w.dir = ""
	}
	return w.Buffer.Write(p)
}

func TestBackupKeepsDraftsAfterOneIsDeleted(t *testing.T) {
	root := t.TempDir()
	// A picture past the archive's buffer reaches the writer before draft-b.
	if err := os.WriteFile(filepath.Join(sampleDraft(t, root, "draft-a", "甲"), "photo.jpg"), make([]byte, 1<<16), 0o600); err != nil {
		t.Fatal(err)
	}
	gone := sampleDraft(t, root, "draft-b", "乙")
	sampleDraft(t, root, "draft-c", "丙")
	w := &deletingWriter{dir: gone}
	z := zip.NewWriter(w)
	if err := addDrafts(z, root); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	archive, err := zip.NewReader(bytes.NewReader(w.Bytes()), int64(w.Len()))
	if err != nil {
		t.Fatal(err)
	}
	stored := map[string]int{}
	for _, f := range archive.File {
		stored[filepath.Base(filepath.Dir(f.Name))]++
	}
	if stored["draft-a"] != 2 || stored["draft-c"] != 2 {
		t.Errorf("stored files = %v, want both of drafts a and c", stored)
	}
}

func TestBackupRejectsDraftsThatUnpackPastTheLimit(t *testing.T) {
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for _, name := range []string{"a.jpg", "b.jpg"} {
		if _, err := z.CreateRaw(&zip.FileHeader{Name: backupDrafts + strings.Repeat("ab", 32) + "/draft/" + name,
			Method: zip.Deflate, UncompressedSize64: draftArchiveLimit/2 + 1}); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := readZip(buf.Bytes()); err == nil || !strings.Contains(err.Error(), "1GB") {
		t.Errorf("err = %v, want the size limit", err)
	}
}

func TestCrashUploadConsentOnSettingsRecovery(t *testing.T) {
	dir := t.TempDir()
	if !loadLocalState(dir).AutoCrashReports {
		t.Fatal("first install lost its default")
	}
	path := filepath.Join(dir, "local-state.json")
	if err := os.WriteFile(path, []byte(`{"autoCrashReports":false,"textScale":"invalid"}`), 0600); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if loadLocalState(dir).AutoCrashReports {
			t.Fatal("corrupt settings enabled crash uploads")
		}
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	if loadLocalState(dir).AutoCrashReports {
		t.Fatal("unreadable settings enabled crash uploads")
	}
}
