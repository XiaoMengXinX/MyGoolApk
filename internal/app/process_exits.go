package app

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/nsgo-dev/nsgo"
	"github.com/nsgo-dev/nsgo/core"

	"app/internal/diaglog"
)

// NSGo reports Java and Go crashes. Android itself records how a process
// ended, which tells of native crashes and ANRs too; ExitInfoView reads it.
const exitInfoComponent = "exit-info"

func ExitInfoComponent() nsgo.Option {
	return nsgo.Component(exitInfoComponent, func(*core.NativeContext) core.NativeComponent { return exitInfoView{} })
}

type exitInfoView struct{}

func (exitInfoView) View() any           { return "com.lemonfish.mygoolapk.ExitInfoView" }
func (exitInfoView) SetProp(string, any) {}
func (exitInfoView) Command(string, any) {}
func (exitInfoView) Close()              {}

// The reasons of android.app.ApplicationExitInfo.
const (
	exitNativeCrash = 5
	exitANR         = 6
)

var exitReasons = []string{"unknown", "exit-self", "signaled", "low-memory", "java-crash", "native-crash", "anr", "initialization-failure",
	"permission-change", "excessive-resource-usage", "user-requested", "user-stopped", "dependency-died", "other", "freezer",
	"package-state-change", "package-updated"}

type processExit struct {
	Time        int64  `json:"time"`
	Reason      int    `json:"reason"`
	Status      int    `json:"status"`
	Importance  int    `json:"importance"`
	PSS         int64  `json:"pss"`
	RSS         int64  `json:"rss"`
	Older       bool   `json:"older"` // before the installed version
	Description string `json:"description"`
	Trace       string `json:"trace"`
}

func (e processExit) String() string {
	reason := strconv.Itoa(e.Reason)
	if e.Reason >= 0 && e.Reason < len(exitReasons) {
		reason = exitReasons[e.Reason]
	}
	return fmt.Sprintf("reason=%s status=%d importance=%d pss=%dMB rss=%dMB at=%s description=%q", reason, e.Status, e.Importance,
		e.PSS>>10, e.RSS>>10, time.UnixMilli(e.Time).Format("2006-01-02T15:04:05"), e.Description)
}

func (a *App) exitReader() core.Node {
	if a.cx.Env().OS() != core.OSAndroid {
		return core.Group{}
	}
	if a.local.LastProcessExit == 0 {
		// What ended before the app first looked is not this version's.
		a.local.LastProcessExit = time.Now().UnixMilli()
		a.saveLocalState()
	}
	return core.Native{
		Component: exitInfoComponent, Style: core.Style{Position: core.Absolute, Width: core.Pt(0), Height: core.Pt(0)},
		Props: map[string]any{"request": strconv.FormatInt(a.local.LastProcessExit, 10) + "\n" + a.cx.CacheDir()},
		OnEvent: func(name string, payload any) {
			args, ok := payload.([]any)
			if name != "onExits" || !ok || len(args) != 1 {
				return
			}
			raw, _ := args[0].(string)
			var exits []processExit
			if err := json.Unmarshal([]byte(raw), &exits); err != nil {
				diaglog.Warnf("process exits: %v", err)
				return
			}
			if len(exits) == 0 {
				return
			}
			logs := a.cx.LogsDir()
			go func() {
				last := int64(0)
				for _, e := range exits {
					last = max(last, e.Time)
					diaglog.Infof("process exit: %s", e)
					if err := keepExit(logs, e); err != nil {
						diaglog.Warnf("process exits: %v", err)
					}
				}
				a.cx.Post(func() {
					a.local.LastProcessExit = last
					a.saveLocalState()
				})
			}()
		},
	}
}

// keepExit files a native crash or an ANR as a crash report, beside NSGo's
// own. Any other exit that has a trace followed an ANR.
func keepExit(logs string, e processExit) error {
	if e.Reason != exitNativeCrash && e.Reason != exitANR && e.Trace == "" {
		return nil
	}
	var trace []byte
	if e.Trace != "" {
		var err error
		if trace, err = os.ReadFile(e.Trace); err != nil {
			return err
		}
		if err := os.Remove(e.Trace); err != nil {
			return err
		}
	}
	kind, text := "anr", anrText(trace)
	if e.Reason == exitNativeCrash {
		kind, text = "native", tombstoneText(trace)
	}
	app := core.App()
	header := map[string]string{"platform": "android", "kind": kind, "version": app.Version, "build": app.Build}
	if e.Older {
		header["version"], header["build"] = "before "+app.Version, ""
	}
	return writeCrashReport(logs, header, time.UnixMilli(e.Time), e.String()+"\n"+text)
}

// writeCrashReport adds a report in NSGo's format. It appears whole, as
// CrashReports may be reading the directory.
func writeCrashReport(logs string, header map[string]string, at time.Time, text string) error {
	dir := filepath.Join(logs, "crashes")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	first, err := json.Marshal(header)
	if err != nil {
		return err
	}
	name := filepath.Join(dir, fmt.Sprintf("report-exit-%d.log", at.UnixMilli()))
	temp := name + ".tmp"
	if err := os.WriteFile(temp, append(append(first, '\n'), text...), 0o600); err != nil {
		return err
	}
	if err := os.Chtimes(temp, at, at); err != nil {
		return err
	}
	return os.Rename(temp, name)
}
