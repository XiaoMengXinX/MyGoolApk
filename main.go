package main

import (
	"net/http"

	"github.com/nsgo-dev/nsgo"
	"github.com/nsgo-dev/nsgo/i18n"
	"github.com/nsgo-dev/nsgo/updater/updatehttp"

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
	// Updates go through the proxy and DNS the user set, as the app's own requests do.
	updatehttp.Use(&http.Client{})
	opts := []nsgo.Option{
		nsgo.WindowSize(1200, 800),
		app.MonetComponent(), app.ExitInfoComponent(), app.FrameMetricsComponent(), app.HDRPhotoComponent(),
		app.SplitVideoComponent(), app.SilentVideoComponent(), app.VideoBrowserComponent(), app.DraftCameraComponent(),
		app.IOSNativeMenuComponent(), app.TintedGlassComponent(), app.TopicSortGlassComponent(), app.IOSPostActionsComponent(), app.FollowGlassComponent(), app.TabLensComponent(), app.WordBreakComponent(),
	}
	if app.PerformanceMonitorEnabled() {
		opts = append(opts, nsgo.PerformanceMonitor())
	}
	nsgo.Run(app.Root(live.New), opts...)
}
