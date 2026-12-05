package app

import (
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestBirthdayWheelClampsDaysAndKeepsPrivacy(t *testing.T) {
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		cx.SetTheme(newTheme())
		date := core.NewSignal(cx, time.Date(2024, time.March, 31, 0, 0, 0, 0, time.UTC))
		today := time.Date(2026, time.December, 5, 0, 0, 0, 0, time.UTC)
		return column(fill, "bg-background",
			birthdayPicker(cx, date, today),
			textButton("设为保密", func() { date.Set(time.Time{}) }),
			labelFunc(func() string {
				if result := date.Get(); !result.IsZero() {
					return result.Format(time.DateOnly)
				}
				return "生日保密"
			}, textBody, 400, "text-on-surface"))
	})

	app.Press("role:radio 2月")
	app.Find("text:2024-02-29")
	app.Press("role:radio 2023年")
	app.Find("text:2023-02-28")
	app.Press("role:button 设为保密")
	app.Find("text:生日保密")
	app.Press("role:radio 2023年")
	app.Find("text:2023-02-28")
}
