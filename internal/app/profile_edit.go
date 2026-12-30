package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo/core"

	"app/internal/backend"
	"app/internal/diaglog"
)

const routeProfileEdit = "profile-edit"
const profileBioLimit = 60

func (a *App) editOwnProfile() {
	if a.requireLogin() {
		a.push(routeProfileEdit, "")
	}
}

func (a *App) profileEditPage(cx *core.Scope) core.Node {
	profile := core.NewSignal(cx, backend.ProfileDetails{})
	crop := core.NewSignal(cx, (*profileCrop)(nil))
	loaded, saving := core.NewSignal(cx, false), core.NewSignal(cx, false)
	loading := core.NewSignal(cx, false)
	loadFailed, editError := core.NewSignal(cx, false), core.NewSignal(cx, "")
	field := core.NewSignal(cx, backend.ProfileBio)
	formOpen := core.NewSignal(cx, false)
	load := func() {
		if loading.GetUntracked() {
			return
		}
		loading.Set(true)
		loadFailed.Set(false)
		backgroundOn(cx, a.backend.OwnProfileDetails, func(result backend.ProfileDetails, err error) {
			loading.Set(false)
			if err != nil {
				diaglog.Warnf("profile: load failed: %v", err)
				loadFailed.Set(true)
				return
			}
			public := a.account.profile.GetUntracked()
			if result.Name == "" {
				result.Name = public.Author.Name
			}
			if result.AvatarURL == "" {
				result.AvatarURL = public.Author.AvatarURL
			}
			if result.CoverURL == "" {
				result.CoverURL = public.CoverURL
			}
			profile.Set(result)
			loaded.Set(true)
			if result.Name != "" && public.Author.Name != result.Name {
				a.applyProfileEdit(func(p *backend.UserProfile) { p.Author.Name = result.Name })
			}
		})
	}
	load()
	visible := pageVisible.Use(cx)
	openedUsername := false
	cx.Effect(func() {
		if visible() && openedUsername {
			openedUsername = false
			load()
			cx.Run(func() { a.refreshSession(false) })
		}
	})
	changeUsername := func() {
		const host = "account.coolapk.com"
		a.withWebSession(cx, host, func() {
			openedUsername = true
			a.openWebPage("修改用户名", "https://"+host+"/account/changeUsername")
		})
	}
	dismiss := func() {
		if !saving.GetUntracked() {
			formOpen.Set(false)
		}
	}
	save := func(current backend.ProfileField, details backend.ProfileDetails) {
		if saving.GetUntracked() {
			return
		}
		saving.Set(true)
		editError.Set("")
		// The change is saved even if the reader leaves the page.
		backgroundErr(a, func(ctx context.Context) error { return a.backend.UpdateProfileDetails(ctx, current, details) }, func(err error) {
			gone := cx.Disposed()
			if !gone {
				saving.Set(false)
			}
			if err != nil {
				diaglog.Warnf("profile: update field=%d failed: %v", current, err)
				if gone {
					a.notice("无法保存资料，请重试")
				} else {
					editError.Set("无法保存资料，请重试")
				}
				return
			}
			a.applyProfileEdit(func(public *backend.UserProfile) {
				switch current {
				case backend.ProfileBio:
					public.Bio = details.Bio
				case backend.ProfileGender:
					public.Gender = details.Gender
				case backend.ProfileRegion:
					public.Region = strings.TrimSpace(details.Province + " " + details.City)
				case backend.ProfileBirthday:
					public.BirthYear, public.Astro = 0, ""
					if !details.Birthday.IsZero() {
						public.BirthYear = details.Birthday.Year()
					}
				}
			})
			diaglog.Infof("profile: updated field=%d", current)
			if !gone {
				profile.Set(details)
				cx.DismissKeyboard()
				dismiss()
			}
			a.notice("资料已保存")
		})
	}
	pick := func(kind backend.ProfileImage) {
		if saving.GetUntracked() || loading.GetUntracked() {
			return
		}
		saving.Set(true)
		// The picker downsizes originals before they enter the Go heap.
		maxDimension := 2160
		if kind == backend.ProfileAvatar {
			maxDimension = 1024
		}
		focusPopupPane(cx)
		cx.PickImages(core.PickOptions{Limit: 1, MaxDimension: maxDimension}, func(files []core.PickedFile) {
			// The system picker can return after the editor has closed.
			if cx.Disposed() {
				return
			}
			if len(files) == 0 {
				saving.Set(false)
				return
			}
			backgroundOn(cx, func(ctx context.Context) (backend.UploadImage, error) {
				return prepareCropImage(ctx, uploadImage(files[0]))
			}, func(file backend.UploadImage, err error) {
				saving.Set(false)
				if err != nil {
					diaglog.Warnf("profile: prepare image kind=%d: %v", kind, err)
					a.notice("无法读取图片")
					return
				}
				crop.Set(&profileCrop{kind, file})
			})
		})
	}
	cropView := core.Dynamic(func(cropScope *core.Scope) core.Node {
		source := crop.Get()
		if source == nil {
			return nil
		}
		title, size := "裁剪头像", 600
		if source.kind == backend.ProfileCover {
			title, size = "裁剪主页背景", 1080
		}
		diaglog.Infof("profile: opened image crop kind=%d", source.kind)
		cropScope.Cleanup(func() { diaglog.Infof("profile: closed image crop kind=%d", source.kind) })
		return a.imageCropView(cropScope, source.file, 1, size, title, func() { crop.Set(nil) },
			func(image backend.UploadImage, err error) {
				if err != nil {
					diaglog.Warnf("profile: crop image kind=%d: %v", source.kind, err)
					a.notice("无法裁剪图片")
					return
				}
				crop.Set(nil)
				saving.Set(true)
				background(a, func(ctx context.Context) (string, error) {
					start := time.Now()
					url, err := a.backend.UpdateProfileImage(ctx, source.kind, image)
					diaglog.Observe("profile-image-upload", time.Since(start), err == nil)
					return url, err
				}, func(imageURL string, err error) {
					gone := cx.Disposed()
					if !gone {
						saving.Set(false)
					}
					if err != nil {
						diaglog.Warnf("profile: update image kind=%d: %v", source.kind, err)
						if errors.Is(err, backend.ErrProfileCoverLevel) {
							a.notice("1级才能上传自定义封面")
						} else {
							a.notice("图片更新失败，请重试")
						}
						return
					}
					var p backend.ProfileDetails
					if !gone {
						p = profile.GetUntracked()
					}
					if source.kind == backend.ProfileAvatar {
						p.AvatarURL = imageURL
						a.applyProfileEdit(func(public *backend.UserProfile) { public.Author.AvatarURL = imageURL })
					} else {
						p.CoverURL = imageURL
						a.applyProfileEdit(func(public *backend.UserProfile) { public.CoverURL = imageURL })
					}
					if !gone {
						profile.Set(p)
					}
					diaglog.Infof("profile: updated image kind=%d", source.kind)
					a.notice("图片已更新")
				})
			})
	})
	titles := []string{"个人签名", "性别", "生日", "地区"}
	fields := []backend.ProfileField{backend.ProfileGender, backend.ProfileBirthday, backend.ProfileRegion, backend.ProfileBio}
	rows := core.Dynamic(func(cx *core.Scope) core.Node {
		if !loaded.Get() {
			return nil
		}
		p := profile.Get()
		gender := map[int]string{-1: "保密", 0: "女", 1: "男"}
		values := []string{p.Bio, gender[p.Gender], profileBirthdayText(p), strings.TrimSpace(p.Province + " " + p.City)}
		avatar := a.avatar(cx, func() backend.Author { return backend.Author{AvatarURL: p.AvatarURL} }, 36)
		cover := a.pic(cx, func() string { return p.CoverURL }, core.Cover, "bg-surface-container-highest",
			core.Style{Width: core.Pt(52), Height: core.Pt(36), CornerRadius: 8, Overflow: core.Hidden})
		items := []core.Node{
			listItem(nil, "头像", avatar, func() { pick(backend.ProfileAvatar) }),
			listItem(nil, "主页背景", cover, func() { pick(backend.ProfileCover) }),
			listItem(nil, "用户名", profileEditValue(p.Name), func() {
				if !saving.GetUntracked() && !loading.GetUntracked() {
					changeUsername()
				}
			}),
		}
		for _, kind := range fields {
			items = append(items, listItem(nil, titles[kind], profileEditValue(values[kind]), func() {
				if !saving.GetUntracked() && !loading.GetUntracked() && !formOpen.GetUntracked() {
					editError.Set("")
					field.Set(kind)
					formOpen.Set(true)
				}
			}))
		}
		return listGroup(items...)
	})
	form := a.bottomSheet(formOpen.Get, dismiss, core.Dynamic(func(cx *core.Scope) core.Node {
		kind := field.Get()
		p := core.Untracked(cx, profile.Get)
		bio := core.NewSignal(cx, p.Bio)
		gender := core.NewSignal(cx, p.Gender)
		birthday := core.NewSignal(cx, p.Birthday)
		// The picker shows the region the profile keeps, by the short names
		// Coolapk takes.
		province, city := core.NewSignal(cx, ""), core.NewSignal(cx, "")
		if i, j, ok := matchRegion(p.Province, p.City, true); ok {
			province.Set(chinaRegions[i].short)
			city.Set(chinaRegions[i].cities[j].short)
		}
		input := func(name, placeholder string, value *core.Signal[string], multiline bool) core.Input {
			height := core.Points(50)
			if multiline {
				height = 96
			}
			return core.Input{Label: name, Placeholder: placeholder, Value: value.Get, OnChange: value.Set,
				Disabled: saving.Get, Multiline: multiline, Class: "bg-surface-container-high text-on-surface",
				Style: textStyle(textBody, 400).Merge(core.Style{Height: core.Pt(height), Padding: core.All(12), CornerRadius: 12})}
		}
		var edit, extra core.Node
		var submit func()
		switch kind {
		case backend.ProfileBio:
			bioInput := input("个人签名", "输入签名", bio, true)
			bioInput.MaxLength = profileBioLimit
			edit = column(core.Style{Gap: 4}, "", sheetTextField(cx, bioInput), core.Text{
				ContentFunc: func() string { return fmt.Sprintf("%d/%d", textUnits(bio.Get()), profileBioLimit) },
				ClassFunc: func() string {
					if textUnits(bio.Get()) > profileBioLimit {
						return "text-error"
					}
					return "text-on-surface-variant"
				},
				Style: textStyle(textCaption, 400).Merge(core.Style{AlignSelf: core.AlignEnd, Padding: core.Symmetric(0, 4)}),
			})
		case backend.ProfileGender:
			edit = sheetRows(
				radioSetting("保密", func() bool { return gender.Get() == -1 }, func() { gender.Set(-1) }),
				radioSetting("女", func() bool { return gender.Get() == 0 }, func() { gender.Set(0) }),
				radioSetting("男", func() bool { return gender.Get() == 1 }, func() { gender.Set(1) }),
			)
		case backend.ProfileBirthday:
			edit = birthdayPicker(cx, birthday, time.Now())
			// Keeping it private saves at once, as the choice needs no more.
			extra = textButton("设为保密", func() { birthday.Set(time.Time{}); submit() })
		case backend.ProfileRegion:
			edit = regionPicker(cx, province, city, true)
			extra = textButton("设为保密", func() { province.Set(""); city.Set(""); submit() })
		}
		regionChosen := func() bool { return kind != backend.ProfileRegion || city.Get() != "" }
		submit = func() {
			p.Bio, p.Gender = strings.TrimSpace(bio.GetUntracked()), gender.GetUntracked()
			p.Province, p.City = strings.TrimSpace(province.GetUntracked()), strings.TrimSpace(city.GetUntracked())
			p.Birthday = birthday.GetUntracked()
			save(kind, p)
		}
		return column(core.Style{Gap: sheetGap}, "",
			label(titles[kind], textTitle, 500, "text-on-surface"), edit,
			core.Show{When: func() bool { return editError.Get() != "" }, Then: func(*core.Scope) core.Node {
				return core.Text{ContentFunc: editError.Get, Class: "text-error", Style: textStyle(textSecondary, 400)}
			}},
			row(core.Style{Gap: 8}, "", extra, spacer, textButton("取消", func() {
				cx.DismissKeyboard()
				dismiss()
			}), filledButton("保存", func() bool {
				return !saving.Get() && regionChosen() && (kind != backend.ProfileBio || textUnits(bio.Get()) <= profileBioLimit)
			}, submit)))
	}))
	return a.screen(titled("编辑资料"), nil,
		core.Scroll{Style: fill, Children: []core.Node{
			column(core.Style{Padding: core.All(16)}, "",
				core.Show{When: func() bool { return loading.Get() || saving.Get() && !formOpen.Get() }, Then: func(*core.Scope) core.Node { return topLoading() }},
				core.Show{When: loadFailed.Get, Then: func(*core.Scope) core.Node {
					return errorBanner("无法加载个人资料", load, nil)
				}},
				rows),
		}}, form, cropView)
}

type profileCrop struct {
	kind backend.ProfileImage
	file backend.UploadImage
}

func profileEditValue(value string) core.Node {
	if value == "" {
		value = "未设置"
	}
	return core.Text{Content: value, MaxLines: 1,
		Style: textStyle(textSecondary, 400).Merge(core.Style{MaxWidth: core.Pt(185)}), Class: "text-on-surface-variant"}
}

func profileBirthdayText(p backend.ProfileDetails) string {
	if p.Birthday.IsZero() {
		return ""
	}
	return p.Birthday.Format(time.DateOnly)
}
