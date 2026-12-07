package app

import (
	"encoding/json"
	"io"
	"strconv"
	"strings"
	"time"

	"app/internal/backend"
)

// c001apkBackup is the part of c001apk's backup (its BackupHelper) that
// MyGoolApk takes: what the device follows, saves and blacklists, and the
// browsing history. Its preferences are its own app's.
type c001apkBackup struct {
	App        string `json:"app"`
	Version    int    `json:"version"`
	ExportedAt int64  `json:"exportedAt"`
	Follow     []struct {
		UID      string `json:"uid"`
		Username string `json:"username"`
		Avatar   string `json:"avatar"`
		Dateline int64  `json:"dateline"`
	} `json:"follow"`
	Collection []struct {
		TargetID string `json:"targetId"`
		FolderID string `json:"folderId"`
		Dateline int64  `json:"dateline"`
	} `json:"collection"`
	CollectionFolders []struct {
		ID       string `json:"id"`
		Title    string `json:"title"`
		Dateline int64  `json:"dateline"`
	} `json:"collectionFolders"`
	UserBlackList []struct {
		Data string `json:"data"`
	} `json:"userBlackList"`
	BrowseHistory []struct {
		FID     string `json:"fid"`
		Uname   string `json:"uname"`
		Avatar  string `json:"avatar"`
		Message string `json:"message"`
	} `json:"browseHistory"`
}

// c001apk's default folder, which holds what was saved before any folder.
const c001apkDefaultFolder = "local_default"

// readC001apkBackup reads c001apk's backup as a backup of local data, its
// folders with a prefix on their IDs so they stand beside the device's.
func readC001apkBackup(r io.Reader) (backupFile, error) {
	var c c001apkBackup
	data, err := io.ReadAll(io.LimitReader(r, maxManifestSize+1))
	if err != nil || len(data) > maxManifestSize || json.Unmarshal(data, &c) != nil || c.App != "c001apk_next" {
		return backupFile{}, errNotBackup
	}
	at := func(ms int64) time.Time {
		if ms <= 0 {
			return time.Time{}
		}
		return time.UnixMilli(ms)
	}
	var local backupLocal
	for _, f := range c.Follow {
		if f.UID != "" {
			local.LocalFollows = append(local.LocalFollows, localFollow{Kind: followUser, ID: f.UID, Title: f.Username, LogoURL: f.Avatar, At: at(f.Dateline)})
		}
	}
	folderID := func(id string) string { return "c001apk-" + id }
	index := map[string]int{}
	addFolder := func(id, name string, created time.Time) {
		index[id] = len(local.LocalFolders)
		local.LocalFolders = append(local.LocalFolders, localFolder{ID: folderID(id), Name: name, Created: created})
	}
	for _, f := range c.CollectionFolders {
		if f.ID != "" && strings.TrimSpace(f.Title) != "" {
			if _, dup := index[f.ID]; !dup {
				addFolder(f.ID, f.Title, at(f.Dateline))
			}
		}
	}
	for _, it := range c.Collection {
		// Only posts open in MyGoolApk, by their numeric IDs.
		if _, err := strconv.ParseUint(it.TargetID, 10, 64); err != nil {
			continue
		}
		folder := it.FolderID
		if _, ok := index[folder]; !ok {
			folder = c001apkDefaultFolder
			if _, ok := index[folder]; !ok {
				addFolder(folder, defaultFolderName, time.Now())
			}
		}
		f := &local.LocalFolders[index[folder]]
		f.Items = append(f.Items, localFavorite{FeedID: it.TargetID, SavedAt: at(it.Dateline)})
	}
	for _, u := range c.UserBlackList {
		if u.Data != "" {
			local.BlockRules = append(local.BlockRules, backend.BlockRule{Kind: backend.RuleUser, ID: u.Data, Global: true})
		}
	}
	// The history keeps its order and has no time of viewing.
	for _, h := range c.BrowseHistory {
		if h.FID != "" {
			local.History = append(local.History, historyEntry{FeedID: h.FID, Title: truncateRunes(h.Message, 80), Author: h.Uname,
				AvatarURL: h.Avatar})
		}
	}
	f := backupFile{Format: backupFormat, Version: backupVersion, ExportedAt: at(c.ExportedAt), AppVersion: "c001apk",
		Parts: []backupPart{partLocal}, Local: &local}
	return f, f.check()
}
