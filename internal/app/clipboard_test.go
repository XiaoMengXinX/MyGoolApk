package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"app/internal/backend"
)

func TestForegroundClipboardLink(t *testing.T) {
	const (
		shared        = "看这个 https://coolapk.com.example/feed/456，再看《https://www.coolapk1s.com/feed/123?s=share》。"
		post123       = "https://www.coolapk1s.com/feed/123?s=share"
		post456       = "https://www.coolapk.com/feed/456"
		video         = "https://video-qc.coolapk.com/sample.mp4?t=1&sign=fixture"
		disabledState = `{"openClipboardLink":false}`
	)
	for _, tc := range []struct {
		name, text, systemLink, prompt string
		savedState                     string
	}{
		{name: "explicitly disabled", text: shared, savedState: disabledState},
		{name: "first supported link on a fresh install", text: shared, prompt: post123},
		{name: "old settings without clipboard preference", text: "（" + post123 + "）", prompt: post123, savedState: `{"historyEnabled":true}`},
		{name: "signed media URL", text: video},
		{name: "share text with media first", text: video + " 原帖 " + post123, prompt: post123},
		{name: "other official hosts and app schemes", text: "https://coolapk.com/feed/123 https://m.coolapk.com/feed/123 https://coolapk1s.com/feed/123 coolmarket://feed/123 mygoolapk://www.coolapk.com/feed/123"},
		{name: "unrelated links", text: "custom://feed/123 https://coolapk.com.example/feed/123"},
		{name: "system link takes precedence", text: shared, systemLink: "https://www.coolapk.com/feed/789"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := Root(func(string, string, backend.DeviceProfile) (backend.Backend, error) { return newFakeBackend(), nil })
			env := core.Environment{OS: core.OSAndroid, Idiom: core.IdiomPhone, Lifecycle: core.LifecycleInactive}
			app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
				if tc.savedState != "" {
					if err := os.WriteFile(filepath.Join(cx.DataDir(), "local-state.json"), []byte(tc.savedState), 0o600); err != nil {
						t.Fatal(err)
					}
				}
				cx.SetClipboard(tc.text)
				return root(cx)
			}, nsgotest.Environment(env), nsgotest.PendingAlerts())
			checkPrompt := func(want string) {
				t.Helper()
				alerts := app.Alerts()
				if want == "" {
					if len(alerts) != 0 {
						t.Fatalf("unexpected alert: %v", alerts)
					}
				} else if len(alerts) != 1 || alerts[0].Message != want {
					t.Fatalf("alerts = %v, want one asking to open %q", alerts, want)
				}
			}
			checkPrompt("")
			if tc.systemLink != "" {
				app.OpenLinks(tc.systemLink)
			}
			setLifecycle := func(state core.Lifecycle) {
				env.Lifecycle = state
				app.SetEnvironment(env)
			}
			setLifecycle(core.LifecycleActive)
			checkPrompt(tc.prompt)
			if tc.systemLink != "" {
				app.WaitFor("text:帖子 789", time.Second)
			}
			if tc.prompt != "" {
				app.Answer(0)
				if shows(app, "text:帖子 123") {
					t.Fatal("cancel opened the clipboard link")
				}
				setLifecycle(core.LifecycleBackground)
				app.Clipboard = "https://www.coolapk.com/feed/123"
				setLifecycle(core.LifecycleActive)
				checkPrompt("")
			}
			setLifecycle(core.LifecycleInactive)
			app.Clipboard = post456
			setLifecycle(core.LifecycleActive)
			checkPrompt("")
			setLifecycle(core.LifecycleBackground)
			setLifecycle(core.LifecycleActive)
			if tc.savedState == disabledState {
				checkPrompt("")
				return
			}
			checkPrompt(post456)
			app.Answer(1)
			app.WaitFor("text:帖子 456", time.Second)
			setLifecycle(core.LifecycleBackground)
			setLifecycle(core.LifecycleActive)
			checkPrompt("")
			if tc.prompt != "" {
				setLifecycle(core.LifecycleBackground)
				app.Clipboard = post123
				setLifecycle(core.LifecycleActive)
				checkPrompt(post123)
				app.Answer(0)
			}
		})
	}
}

func TestIOSColdStartSkipsClipboardRead(t *testing.T) {
	const link = "https://www.coolapk.com/feed/123"
	env := core.Environment{OS: core.OSIOS, Idiom: core.IdiomPhone, Lifecycle: core.LifecycleInactive}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		cx.SetClipboard(link)
		return Root(func(string, string, backend.DeviceProfile) (backend.Backend, error) { return newFakeBackend(), nil })(cx)
	}, nsgotest.Environment(env), nsgotest.PendingAlerts())
	setLifecycle := func(state core.Lifecycle) {
		env.Lifecycle = state
		app.SetEnvironment(env)
	}
	setLifecycle(core.LifecycleActive)
	if alerts := app.Alerts(); len(alerts) != 0 {
		t.Fatalf("cold start read the clipboard: %v", alerts)
	}
	setLifecycle(core.LifecycleBackground)
	setLifecycle(core.LifecycleActive)
	if alerts := app.Alerts(); len(alerts) != 1 || alerts[0].Message != link {
		t.Fatalf("foreground alerts = %v, want a prompt to open %q", alerts, link)
	}
}
