package app

import (
	"errors"
	"net"
	"os"
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo/core"

	"app/internal/diaglog"
)

func (a *App) draftExportDialog(cx *core.Scope, root, id string, closeDialog func()) core.Node {
	code := core.NewSignalFunc[[]byte](cx, nil, nil)
	status := core.NewSignal(cx, "")
	receipt := core.NewSignal(cx, draftTransferReceipt{})
	ctx := cx.Context()
	diaglog.Infof("nav: open draft export")
	cx.Cleanup(func() { diaglog.Infof("nav: close draft export") })
	go func() {
		pair, err := serveDraftTransfer(ctx, root, id, func(sent draftTransferReceipt) {
			cx.Post(func() { receipt.Set(sent) })
		})
		if err != nil {
			diaglog.Warnf("draft transfer: cannot serve: %T", err)
			cx.Post(func() { status.Set("无法开始传输：" + err.Error()) })
			return
		}
		png, err := qrCodePNG(pair)
		if err != nil {
			diaglog.Warnf("draft transfer: pairing code image: %v", err)
			cx.Post(func() { status.Set("无法生成二维码") })
			return
		}
		cx.Post(func() { code.Set(png) })
	}()
	cx.AfterFunc(draftPairLifetime, func() {
		if status.GetUntracked() == "" {
			status.Set("二维码已过期，请重新导出")
		}
	})
	return a.sheetDialog(cx, func() bool { return true }, closeDialog, nil, "bg-surface-container-low", dialogPadding,
		label("导出草稿到手机", textTitle, 500, "text-on-surface"),
		core.Dynamic(func(*core.Scope) core.Node {
			if sent := receipt.Get(); sent.Receiver.IsValid() {
				device := sent.Device
				if device == "" {
					device = "手机"
				}
				return column(core.Style{Gap: 8}, "",
					label("草稿已发送到 "+device, textBody, 600, "text-on-surface"),
					label("手机内网地址  "+sent.Receiver.String(), textSecondary, 400, "text-on-surface-variant"),
					label("桌面端内网地址  "+sent.Sender.String(), textSecondary, 400, "text-on-surface-variant"))
			}
			if message := status.Get(); message != "" {
				return statusBlock(message, "", "", nil)
			}
			png := code.Get()
			if png == nil {
				return column(core.Style{AlignItems: core.AlignCenter, Padding: core.All(24)}, "", spinner())
			}
			return column(core.Style{AlignItems: core.AlignCenter, Gap: 12}, "",
				core.Image{Source: core.ImageSource{Data: png}, ResizeMode: core.Contain,
					Style: core.Style{Width: core.Pt(248), Height: core.Pt(248), MaxWidth: core.Pct(100)}},
				label("在同一内网的手机上打开草稿箱，点「从桌面端导入」扫码。", textSecondary, 400, "text-on-surface-variant"))
		}),
		row(core.Style{JustifyContent: core.JustifyEnd}, "", textButton("关闭", closeDialog)))
}

func (a *App) importPairedDraft(cx *core.Scope, root string, pair draftPair, importing *core.Signal[bool]) {
	importing.Set(true)
	device := strings.TrimSpace(cx.Env().DeviceName())
	if device == "" {
		device = physicalDevice(cx.Env()).Model
	}
	ctx := cx.Context()
	start := func() {
		go func() {
			started := time.Now()
			err := fetchDraftTransfer(ctx, pair, root, device)
			if err != nil {
				diaglog.Warnf("draft transfer: import failed after %dms: %T", time.Since(started).Milliseconds(), err)
			} else {
				diaglog.Infof("draft transfer: imported in %dms", time.Since(started).Milliseconds())
			}
			cx.Post(func() {
				importing.Set(false)
				if err != nil {
					var pathErr *os.PathError
					var networkErr net.Error
					switch {
					case errors.As(err, &pathErr):
						a.notice("无法保存草稿，请检查存储空间和权限")
					case errors.As(err, &networkErr):
						a.notice("草稿传输中断，请检查网络后重试")
					default:
						a.notice("导入失败：" + err.Error())
					}
					return
				}
				a.draftsChanged.Set(a.draftsChanged.GetUntracked() + 1)
				a.notice("草稿已导入")
			})
		}()
	}
	if cx.Env().OS() == core.OSIOS {
		cx.RequestPermission(core.PermissionLocalNetwork, func(status core.PermissionStatus) {
			diaglog.Infof("draft transfer: local network permission %v", status)
			if status == core.PermissionDenied {
				importing.Set(false)
				a.notice("请在系统设置中允许MyGoolApk访问本地网络")
				return
			}
			start()
		})
		return
	}
	start()
}
