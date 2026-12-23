package app

import (
	"errors"
	"time"

	"github.com/nsgo-dev/nsgo/core"

	"app/internal/diaglog"
)

type livePhotoStage uint8

const (
	livePhotoIdle livePhotoStage = iota
	livePhotoLoading
	livePhotoPlaying
	livePhotoFailed
)

func (a *App) viewerLivePhoto(cx *core.Scope, v *viewer, current func() int, zoomed, menuOpen func() bool) (video func(int) core.Node, control func() core.Node) {
	stage := core.NewSignal(cx, livePhotoIdle)
	enabled := core.NewSignal(cx, true)
	start := func() { stage.Set(livePhotoLoading) }
	stop := func() { stage.Set(livePhotoIdle) }
	active := func() bool {
		s := stage.Get()
		return s == livePhotoLoading || s == livePhotoPlaying
	}
	cx.Effect(func() {
		cover := v.images[current()].URL
		if enabled.Get() && isLivePhoto(cover) {
			start()
		} else {
			stop()
		}
	})
	cx.Effect(func() {
		if zoomed() || menuOpen() || cx.Env().Lifecycle() == core.LifecycleBackground {
			stop()
		}
	})
	shown := func() core.Style {
		if stage.Get() == livePhotoPlaying {
			return core.Style{Opacity: core.Alpha(1)}
		}
		return core.Style{Opacity: core.Alpha(0)}
	}
	rendered := func() {
		if stage.GetUntracked() == livePhotoLoading {
			stage.Set(livePhotoPlaying)
		}
	}
	failed := func(err error) {
		diaglog.Warnf("live photo playback: %v", err)
		stage.Set(livePhotoFailed)
	}
	video = func(index int) core.Node {
		cover := v.images[index].URL
		if !isLivePhoto(cover) {
			return core.Group{}
		}
		return core.Show{
			When: func() bool {
				return current() == index && a.viewerShown.Get() && !zoomed() && !menuOpen() &&
					cx.Env().Lifecycle() != core.LifecycleBackground && active()
			},
			Then: func(cx *core.Scope) core.Node {
				file := core.NewSignal(cx, "")
				ctx := cx.Context()
				go func() {
					p, err := a.images.fetchLivePhoto(ctx, cover, a.backend.LivePhotoVideoURL)
					cx.Post(func() {
						if err != nil {
							if ctx.Err() == nil {
								diaglog.Warnf("live photo %s: %v", diaglog.URL(cover), err)
							}
							stage.Set(livePhotoFailed)
						} else {
							file.Set(p)
						}
					})
				}()
				return core.View{PointerEvents: core.PointerEventsNone, Style: fillAbs,
					Children: []core.Node{core.Show{When: func() bool { return file.Get() != "" },
						Then: func(*core.Scope) core.Node {
							muted := !a.local.LivePhotoAudio
							if muted && cx.Env().OS() == core.OSAndroid {
								return core.Native{TestID: "live-photo-video", Component: silentVideoComponent,
									Props: map[string]any{"path": file.Get()}, Style: fillAbs, StyleFunc: shown,
									OnEvent: func(name string, payload any) {
										switch name {
										case "onFirstFrame":
											rendered()
										case "onEnd":
											stop()
										case "onPlaybackError":
											failed(errors.New(payload.([]any)[0].(string)))
										}
									},
									OnError: failed,
								}
							}
							session := core.AudioSessionDefault
							if muted {
								// iOS's default session stops other apps' audio even for a muted video.
								session = core.AudioSessionMixWithOthers
							}
							return core.Video{
								TestID:     "live-photo-video",
								SourceFunc: file.Get, Muted: muted, AudioSession: session, ResizeMode: core.Contain, Style: fillAbs,
								StyleFunc:        shown,
								ProgressInterval: 50 * time.Millisecond,
								OnProgress: func(position, _ time.Duration) {
									if position > 0 {
										rendered()
									}
								},
								OnEnd:   stop,
								OnError: failed,
							}
						},
					}},
				}
			},
		}
	}
	control = func() core.Node {
		return actionPopup(core.PlaceBottom, core.AlignStart, "实况",
			menuTrigger{face: photoBadge("实况", core.Dynamic(func(*core.Scope) core.Node {
				glyph := &symbols.MotionPhotosOff
				if enabled.Get() {
					glyph = &symbols.MotionPhotosOn
				}
				return icon(glyph, 14, "text-white")
			}), core.View{Style: core.Style{Width: core.Pt(14), Height: core.Pt(14),
				Transform: core.Transform{Rotate: 90}}, Children: []core.Node{icon(&symbols.ChevronRight, 14, "text-white")}})},
			core.Dynamic(func(*core.Scope) core.Node {
				if !enabled.Get() {
					return popupAction(&symbols.MotionPhotosOn, "开启实况", func() { enabled.Set(true) })
				}
				return core.Group{
					popupAction(&symbols.MotionPhotosOff, "关闭实况", func() { enabled.Set(false) }),
					core.Dynamic(func(*core.Scope) core.Node {
						if active() {
							return popupAction(&symbols.Close, "取消播放", stop)
						}
						if stage.Get() == livePhotoFailed {
							return popupAction(&symbols.Replay, "重试播放", start)
						}
						return popupAction(&symbols.Replay, "重新播放", start)
					}),
				}
			}),
		)
	}
	return video, control
}
