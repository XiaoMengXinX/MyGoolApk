package app

import (
	"context"
	"encoding/json"

	"github.com/nsgo-dev/nsgo"
	"github.com/nsgo-dev/nsgo/core"

	"app/internal/backend"
	"app/internal/diaglog"
)

type videoViewport struct {
	frame *core.Ref
	stop  func()
}

var listVideoViewport = core.NewKey[*videoViewport]("video-viewport", nil)

const splitVideoComponent = "split-video"

type androidVideoComponent string

func (v androidVideoComponent) View() any         { return "com.lemonfish.mygoolapk." + string(v) }
func (androidVideoComponent) SetProp(string, any) {}
func (androidVideoComponent) Command(string, any) {}
func (androidVideoComponent) Close()              {}

func SplitVideoComponent() nsgo.Option {
	return nsgo.Component(splitVideoComponent, func(*core.NativeContext) core.NativeComponent { return androidVideoComponent("SplitVideoView") })
}

const silentVideoComponent = "silent-video"

func SilentVideoComponent() nsgo.Option {
	return nsgo.Component(silentVideoComponent, func(*core.NativeContext) core.NativeComponent { return androidVideoComponent("SilentVideoView") })
}

const browserComponent = "video-browser"

func VideoBrowserComponent() nsgo.Option {
	return nsgo.Component(browserComponent, func(*core.NativeContext) core.NativeComponent { return androidVideoComponent("BrowserView") })
}

func (a *App) videoBrowser() core.Node {
	if a.cx.Env().OS() != core.OSAndroid {
		return nil
	}
	return core.Native{Component: browserComponent, Ref: &a.browser, Style: core.Style{Position: core.Absolute, Width: core.Pt(0), Height: core.Pt(0)}, OnEvent: func(name string, _ any) {
		if name == "onOpenFailed" {
			a.notice("无法打开浏览器")
		}
	}}
}

var postVideoFrame = core.Style{Width: core.Pct(100), AspectRatio: 16.0 / 9, CornerRadius: 12, Overflow: core.Hidden}

func (a *App) videoCardPreview(cx *core.Scope, get func() backend.Feed, openPost func()) core.Node {
	cover := a.videoCover(cx, func() *backend.Video { return get().Video }, "查看视频帖子", openPost)
	menu := core.Dynamic(func(cx *core.Scope) core.Node {
		feed := get()
		if feed.Video == nil {
			return nil
		}
		var button core.View
		if isGlassUI(cx) {
			buttonStyle := core.Style{
				Width: core.Pt(40), Height: core.Pt(40), CornerRadius: 20, BorderCurve: cornerCurve,
				AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, Overflow: core.Hidden,
			}
			button = row(buttonStyle, "", glassTintedFill("", core.RGBA(0, 0.30), 1, 20, true), icon(&symbols.More, 22, "text-white")).(core.View)
		} else {
			button = row(core.Style{Width: core.Pt(40), Height: core.Pt(40), CornerRadius: 20,
				AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter}, "bg-black/60", icon(&symbols.More, 22, "text-white")).(core.View)
		}
		return actionPopup(core.PlaceBottom, core.AlignEnd, "视频操作", menuTrigger{face: button}, a.videoActions(cx, feed.ID, *feed.Video)...)
	})
	return core.View{Style: postVideoFrame, Children: []core.Node{cover,
		core.View{Style: core.Style{Position: core.Absolute, Top: core.Pt(4), Right: core.Pt(4)}, Children: []core.Node{menu}},
	}}
}

func (a *App) inlineVideo(cx *core.Scope, id string, get func() *backend.Video) core.Node {
	var frame core.Ref
	visible := pageVisible.Use(cx)
	playing := core.NewSignal(cx, false)
	viewport := listVideoViewport.Use(cx)
	start := func() {
		playing.Set(true)
		if viewport != nil {
			viewport.frame, viewport.stop = &frame, func() { playing.Set(false) }
		}
	}
	cx.Effect(func() {
		if !visible() || cx.Env().Lifecycle() == core.LifecycleBackground {
			playing.Set(false)
		}
	})
	if viewport != nil {
		cx.Cleanup(func() {
			if viewport.frame == &frame {
				viewport.frame, viewport.stop = nil, nil
			}
		})
	}
	content := core.Show{When: playing.Get, Then: func(cx *core.Scope) core.Node {
		return a.inlinePlayer(cx, id, *get())
	}, Else: func(cx *core.Scope) core.Node { return a.videoCover(cx, get, "播放视频", start) }}
	return core.View{Ref: &frame, Style: postVideoFrame, Children: []core.Node{content}}
}

// The post body stays mounted as its comments scroll past the video.
func (v *videoViewport) scrolled(list *core.Ref, event core.ScrollEvent) {
	if v.frame == nil || event.Stale {
		return
	}
	box, mounted := v.frame.Bounds()
	viewport, ok := list.Bounds()
	if mounted && ok && (box.Origin.Y+box.Size.Height <= viewport.Origin.Y || box.Origin.Y >= viewport.Origin.Y+viewport.Size.Height) {
		v.stop()
		v.frame, v.stop = nil, nil
	}
}

func (a *App) videoActions(cx *core.Scope, id string, v backend.Video) []core.Node {
	// The menu items unmount as soon as one is selected. Tie link resolution to the card or page.
	ctx := cx.Context()
	return []core.Node{
		popupAction(&symbols.Copy, "复制视频链接", func() { a.useVideoLink(cx, ctx, id, v, true) }),
		popupAction(&symbols.OpenInNew, "在浏览器打开", func() { a.useVideoLink(cx, ctx, id, v, false) }),
	}
}

func (a *App) openVideoURL(address string) {
	if a.cx.Env().OS() == core.OSAndroid {
		a.browser.Command("openURL", address)
		return
	}
	a.cx.OpenURL(address, func(opened bool) {
		if !opened {
			a.notice("无法打开浏览器")
		}
	})
}

func (a *App) useVideoLink(cx *core.Scope, ctx context.Context, id string, v backend.Video, copyLink bool) {
	use := func(link string) {
		if copyLink {
			cx.SetClipboard(link)
			a.notice("视频链接已复制")
		} else {
			a.openVideoURL(link)
		}
	}
	if v.URL != "" {
		use(v.URL)
		return
	}
	if v.StreamURL != "" {
		use(v.StreamURL)
		return
	}
	// Hosted videos have no provider page. Ask for a current media URL on each action.
	go func() {
		resolved, err := a.backend.ResolveFeedVideo(ctx, v)
		cx.Post(func() {
			if err != nil {
				if copyLink {
					a.notice("获取视频链接失败：" + err.Error())
				} else {
					a.openVideoURL("https://www.coolapk1s.com/feed/" + id)
				}
				return
			}
			use(resolved.StreamURL)
		})
	}()
}

func (a *App) inlinePlayer(cx *core.Scope, id string, original backend.Video) core.Node {
	video := core.NewSignal[*backend.Video](cx, nil)
	failure := core.NewSignal(cx, "")
	platform := cx.Env().OS()
	if platform == core.OSMacOS && original.AVCStreamParams != "" {
		original.StreamParams = original.AVCStreamParams
	}
	ctx := cx.Context()
	go func() {
		v, err := a.backend.ResolveFeedVideo(ctx, original)
		if err == nil && v.AudioURL != "" && platform == core.OSMacOS {
			v, err = relaySplitVideo(ctx, v)
		}
		cx.Post(func() {
			switch {
			case err != nil:
				diaglog.Warnf("video %s: resolve: %v", id, err)
				failure.Set(err.Error())
			case v.AudioURL != "" && platform != core.OSAndroid && platform != core.OSIOS && platform != core.OSMacOS:
				failure.Set("此视频的音频和画面分开提供")
			default:
				video.Set(&v)
			}
		})
	}()
	return core.Dynamic(func(*core.Scope) core.Node {
		if err := failure.Get(); err != "" {
			return statusBlock("无法在站内播放", err, "打开原网页", func() {
				address := original.URL
				if address == "" {
					address = "https://www.coolapk1s.com/feed/" + id
				}
				a.openVideoURL(address)
			})
		}
		if v := video.Get(); v != nil {
			if v.AudioURL != "" && platform == core.OSAndroid {
				source, _ := json.Marshal(struct {
					Video   string            `json:"video"`
					Audio   string            `json:"audio"`
					Headers map[string]string `json:"headers"`
				}{v.StreamURL, v.AudioURL, v.Headers})
				return core.Native{Component: splitVideoComponent, Style: fillAbs,
					Props: map[string]any{"source": string(source)},
					OnEvent: func(name string, payload any) {
						if name == "onPlaybackError" {
							diaglog.Warnf("video %s: split playback: %s", id, payload.([]any)[0])
							failure.Set(payload.([]any)[0].(string))
						}
					},
					OnError: func(err error) {
						diaglog.Warnf("video %s: split player: %v", id, err)
						failure.Set(err.Error())
					}}
			}
			return core.Video{TestID: "inline-video", Source: v.StreamURL, AudioSource: v.AudioURL, Headers: v.Headers,
				Style: fillAbs, Controls: true, ResizeMode: core.Contain,
				OnError: func(err error) {
					diaglog.Warnf("video %s: playback: %v", id, err)
					failure.Set(err.Error())
				}}
		}
		return column(fillAbs.Merge(core.Style{AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter}), "", spinner())
	})
}
