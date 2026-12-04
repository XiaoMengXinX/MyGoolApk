package app

import (
	"time"

	"github.com/nsgo-dev/nsgo/core"

	"app/internal/diaglog"
)

func (a *App) crashReportTitle() core.Text {
	title := core.Text{Content: "自动上传崩溃日志", Class: "text-on-surface", Style: textStyle(textBody, 400)}
	var lastPress time.Time
	presses := 0
	title.SpansFunc = func() []core.Span {
		if !time.Now().Before(a.diagnostics.debugUntil.Get()) {
			return []core.Span{{Content: title.Content}}
		}
		return []core.Span{
			{Content: "自动上传"},
			{Content: "崩溃", Class: title.Class, OnPress: func(core.PressEvent) {
				now := time.Now()
				if !diaglog.Default().DebugEnabled() {
					return
				}
				if now.Sub(lastPress) > 2*time.Second {
					presses = 0
				}
				lastPress = now
				presses++
				if presses == 10 {
					diaglog.Warnf("diaglog: deliberate crash test")
					go func() { panic("MyGoolApk deliberate crash test") }()
				}
			}},
			{Content: "日志"},
		}
	}
	return title
}
