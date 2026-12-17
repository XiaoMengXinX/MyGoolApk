package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"golang.org/x/mod/semver"
)

const (
	repository       = "XiaoMengXinX/MyGoolApk-MCP"
	latestReleaseURL = "https://api.github.com/repos/" + repository + "/releases/latest"
	releasePage      = "https://github.com/" + repository + "/releases/tag/"
	checkInterval    = 24 * time.Hour
)

type updateChecker struct {
	current, endpoint, dir string
	pending                atomic.Pointer[string]
}

type release struct {
	Tag   string `json:"tag_name"`
	Notes string `json:"body"`
}

func (u *updateChecker) latest(ctx context.Context) (release, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.endpoint, nil)
	if err != nil {
		return release{}, err
	}
	req.Header.Set("User-Agent", "mygoolapk-mcp/"+u.current)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return release{}, err
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusNotFound:
		return release{}, nil
	case http.StatusOK:
	default:
		return release{}, fmt.Errorf("GitHub 检查更新失败，HTTP %d", res.StatusCode)
	}
	var r release
	if err := json.NewDecoder(res.Body).Decode(&r); err != nil {
		return release{}, err
	}
	if !semver.IsValid(r.Tag) {
		return release{}, fmt.Errorf("GitHub Release 版本号无效：%q", r.Tag)
	}
	return r, nil
}

func (u *updateChecker) check(ctx context.Context) (string, error) {
	r, err := u.latest(ctx)
	if err != nil {
		return "", err
	}
	current := "MyGoolApk-MCP 当前版本 " + u.current
	if r.Tag == "" {
		return current + "，GitHub 上暂无正式版。", nil
	}
	status := "开发构建，无法比较版本。"
	if semver.IsValid(u.current) {
		switch semver.Compare(r.Tag, u.current) {
		case 1:
			if u.dir != "" {
				u.markNotified(r.Tag)
			}
			status = "有新版本可用，请确认后再升级。"
		case 0:
			status = "已是最新版本。"
		case -1:
			status = "当前版本高于最新正式版。"
		}
	}
	return fmt.Sprintf("%s，最新正式版 %s。%s\n下载：%s%s\n\n%s", current, r.Tag, status, releasePage, r.Tag, strings.TrimSpace(r.Notes)), nil
}

func (u *updateChecker) start(ctx context.Context, dir string) {
	if !semver.IsValid(u.current) {
		return
	}
	u.dir = dir
	go u.watch(ctx)
}

func (u *updateChecker) watch(ctx context.Context) {
	for {
		delay := u.refresh(ctx)
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
	}
}

// A short-lived stdio client can exit before the next tool call. Keep the
// result and the time of the attempt across starts, including failed checks.
func (u *updateChecker) refresh(ctx context.Context) time.Duration {
	path := filepath.Join(u.dir, "update-check")
	// Only one process can refresh an expired record. A dated lock also
	// expires if a stdio client kills the process during the GitHub request.
	lock := path + time.Now().UTC().Format(".20060102.lock")
	if err := os.Mkdir(lock, 0700); err != nil {
		return checkInterval
	}
	defer os.Remove(lock)
	if info, err := os.Stat(path); err == nil {
		if remaining := time.Until(info.ModTime().Add(checkInterval)); remaining > 0 {
			data, _ := os.ReadFile(path)
			u.offer(string(data))
			return remaining
		}
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0600)
	if err != nil {
		return checkInterval
	}
	defer f.Close()
	if r, err := u.latest(ctx); err == nil && r.Tag != "" {
		f.WriteString(r.Tag)
		u.offer(r.Tag)
	}
	return checkInterval
}

func (u *updateChecker) offer(tag string) {
	if semver.Compare(tag, u.current) > 0 {
		u.pending.Store(&tag)
	}
}

// Several clients can share a data directory. Only one should show the notice.
func (u *updateChecker) notice() string {
	tag := u.pending.Swap(nil)
	if tag == nil || !u.markNotified(*tag) {
		return ""
	}
	return fmt.Sprintf("MyGoolApk-MCP 有新版本 %s（当前 %s）。用 check_update 查看更新说明和下载地址。", *tag, u.current)
}

func (u *updateChecker) markNotified(tag string) bool {
	f, err := os.OpenFile(filepath.Join(u.dir, "notified-"+tag), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return false
	}
	f.Close()
	return true
}
