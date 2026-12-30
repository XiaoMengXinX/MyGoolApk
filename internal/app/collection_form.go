package app

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo/core"

	"app/internal/backend"
	"app/internal/diaglog"
)

// The collection form makes or edits a collection on the account, with a
// cover and a private switch as the official page has them, or a local
// folder, which has neither.
const (
	routeCollectionNew  = "collection-new"  // "cloud" or "local"
	routeCollectionEdit = "collection-edit" // "cloud:<id>" or "local:<id>"
)

// collectionCoverRatio is the official client's crop for covers.
const collectionCoverRatio = 20.0 / 9

func (a *App) collectionFormPage(cx *core.Scope, r route) core.Node {
	store, id := r.id, ""
	if r.kind == routeCollectionEdit {
		store, id, _ = strings.Cut(r.id, ":")
	}
	cloud := store == "cloud"
	title := core.NewSignal(cx, "")
	description := core.NewSignal(cx, "")
	private := core.NewSignal(cx, false)
	coverURL := core.NewSignal(cx, "")
	cover := core.NewSignalFunc[*backend.UploadImage](cx, nil, nil)
	cropping := core.NewSignalFunc[*backend.UploadImage](cx, nil, nil)
	loading := core.NewSignal(cx, cloud && id != "")
	saving := core.NewSignal(cx, false)
	errText := core.NewSignal(cx, "")
	switch {
	case cloud && id != "":
		background(a, func(ctx context.Context) (backend.CollectionDetail, error) {
			return a.backend.CollectionDetail(ctx, id)
		}, func(d backend.CollectionDetail, err error) {
			loading.Set(false)
			if err != nil {
				errText.Set(err.Error())
				return
			}
			title.Set(d.Title)
			description.Set(d.Description)
			private.Set(!d.Public)
			coverURL.Set(d.CoverURL)
		})
	case id != "":
		if i := slices.IndexFunc(a.saves.folders.GetUntracked(), func(f localFolder) bool { return f.ID == id }); i >= 0 {
			f := a.saves.folders.GetUntracked()[i]
			title.Set(f.Name)
			description.Set(f.Description)
		}
	}
	pop := a.nav.popCurrent()
	busy := func() bool { return saving.Get() || loading.Get() }
	canSave := func() bool { return !busy() && strings.TrimSpace(title.Get()) != "" }
	save := func() {
		name, about := strings.TrimSpace(title.GetUntracked()), strings.TrimSpace(description.GetUntracked())
		if !cloud {
			if id == "" {
				a.createLocalFolder(name, about)
			} else {
				a.editLocalFolder(id, name, about)
			}
			pop()
			return
		}
		saving.Set(true)
		errText.Set("")
		image, link, public := cover.GetUntracked(), coverURL.GetUntracked(), !private.GetUntracked()
		backgroundOn(a.cx, func(ctx context.Context) (backend.CollectionDetail, error) {
			if image != nil {
				start := time.Now()
				uploaded, err := a.backend.UploadCollectionCover(ctx, *image)
				diaglog.Observe("collection-cover-upload", time.Since(start), err == nil)
				if err != nil {
					return backend.CollectionDetail{}, err
				}
				link = uploaded
			}
			return a.backend.SaveCollection(ctx, id, backend.CollectionDraft{Title: name, Description: about, CoverURL: link, Public: public})
		}, func(_ backend.CollectionDetail, err error) {
			saving.Set(false)
			if err != nil {
				diaglog.Warnf("collections: save failed: %v", err)
				errText.Set(err.Error())
				return
			}
			diaglog.Infof("collections: saved one (new=%t, cover=%t)", id == "", link != "")
			a.collectionsChanged()
			pop()
		})
	}
	pick := func() {
		if busy() {
			return
		}
		cx.PickImages(core.PickOptions{Limit: 1, MaxDimension: 2160}, func(files []core.PickedFile) {
			if cx.Disposed() || len(files) == 0 {
				return
			}
			backgroundOn(cx, func(ctx context.Context) (backend.UploadImage, error) {
				return prepareCropImage(ctx, uploadImage(files[0]))
			}, func(file backend.UploadImage, err error) {
				if err != nil {
					diaglog.Warnf("collections: prepare cover: %v", err)
					a.notice("无法读取图片")
					return
				}
				cropping.Set(&file)
			})
		})
	}
	field := func(name string, value *core.Signal[string], multiline bool, height core.Points) core.Node {
		return core.Input{
			Label: name, Placeholder: name, Value: value.Get, OnChange: value.Set, Multiline: multiline, Disabled: busy,
			Class: "text-on-surface",
			Style: textStyle(textBody, 400).Merge(core.Style{Height: core.Pt(height), Padding: core.Symmetric(12, 16)}),
		}
	}
	divider := core.View{Class: "bg-outline-variant", Style: core.Style{Height: core.Pt(0.5), Margin: core.Symmetric(0, 16)}}
	coverRow := core.Dynamic(func(cx *core.Scope) core.Node {
		var preview core.Node
		switch {
		case cover.Get() != nil:
			preview = a.composerPicture(cx, *cover.Get(), core.Cover, fillAbs)
		case coverURL.Get() != "":
			preview = a.pic(cx, coverURL.Get, core.Cover, "", fillAbs)
		default:
			return listGroup(listItem(&symbols.Photo, "添加封面", icon(&symbols.ChevronRight, 24, "text-on-surface-variant"), pick))
		}
		return column(core.Style{Gap: 8}, "",
			core.View{Class: "bg-surface-container-highest", Style: core.Style{AspectRatio: collectionCoverRatio, CornerRadius: 16, Overflow: core.Hidden},
				Children: []core.Node{preview}},
			row(core.Style{Gap: 8, JustifyContent: core.JustifyEnd}, "",
				textButtonWithDisabled("更换封面", pick, busy),
				textButtonWithDisabled("移除封面", func() { cover.Set(nil); coverURL.Set("") }, busy)))
	})
	heading, action := "创建收藏单", "完成创建"
	if id != "" {
		heading, action = "编辑收藏单", "保存"
	}
	if !cloud {
		heading = map[bool]string{true: "编辑本地收藏夹", false: "创建本地收藏夹"}[id != ""]
	}
	var cloudFields []core.Node
	if cloud {
		cloudFields = []core.Node{coverRow,
			listGroup(toggleOptionRow("设置为私密收藏单", "私密收藏单的内容更新时，不会给关注者发送通知", private.Get,
				func() bool { return !busy() }, private.Set))}
	}
	body := column(core.Style{Padding: core.Edges{Top: 8, Right: 16, Left: 16}, Gap: 12}, "",
		append([]core.Node{
			listGroup(field("标题", title, false, 52), divider, field("简介", description, true, 112)),
		}, append(cloudFields,
			core.Show{When: func() bool { return errText.Get() != "" }, Then: func(*core.Scope) core.Node {
				return core.Text{ContentFunc: errText.Get, Class: "text-error",
					Style: textStyle(textSecondary, 400).Merge(core.Style{Padding: core.Symmetric(0, 16)})}
			}},
			core.Show{When: loading.Get, Then: func(*core.Scope) core.Node { return spinner() }},
		)...)...)
	crop := core.Dynamic(func(cx *core.Scope) core.Node {
		source := cropping.Get()
		if source == nil {
			return nil
		}
		return a.imageCropView(cx, *source, collectionCoverRatio, 1600, "裁剪封面", func() { cropping.Set(nil) },
			func(image backend.UploadImage, err error) {
				if err != nil {
					diaglog.Warnf("collections: crop cover: %v", err)
					a.notice("无法裁剪图片")
					return
				}
				cropping.Set(nil)
				cover.Set(&image)
			})
	})
	return a.screen(titled(heading), filledButton(action, canSave, save),
		core.Scroll{Style: fill, Children: []core.Node{body, bottomSpace(24, true)}}, crop)
}
