package main

import (
	"github.com/nsgo-dev/nsgo"
	"github.com/nsgo-dev/nsgo/i18n"

	"app/internal/app"
	"app/internal/backend/live"
	"app/internal/diaglog"
	"app/internal/netconf"
)

// The app is written in Simplified Chinese: the framework's own words, as
// its updater's, follow it rather than English.
func init() { i18n.SetApp(i18n.NewCatalog("zh-Hans")) }

// A desktop's window opens wide enough for the pages beside the lists.
func main() {
	diaglog.Install()
	netconf.Install()
	opts := []nsgo.Option{
		nsgo.WindowSize(1200, 800),
		nsgo.UseAuthoredFontSizes(),
		app.MonetComponent(), app.FrameMetricsComponent(), app.HDRPhotoComponent(),
		app.SplitVideoComponent(), app.VideoBrowserComponent(), app.DraftCameraComponent(),
		app.IOSNativeMenuComponent(), app.TintedGlassComponent(), app.TopicSortGlassComponent(), app.IOSPostActionsComponent(), app.FollowGlassComponent(), app.TabLensComponent(), app.WordBreakComponent(),
	}
	if app.PerformanceMonitorEnabled() {
		opts = append(opts, nsgo.PerformanceMonitor())
	}
	nsgo.Run(app.Root(live.New), opts...)
}
