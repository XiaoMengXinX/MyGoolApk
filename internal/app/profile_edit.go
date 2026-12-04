package app

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"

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
	loadError, editError := core.NewSignal(cx, ""), core.NewSignal(cx, "")
	field := core.NewSignal(cx, -1)
	uid := a.account.uid.GetUntracked()
	closed := false
	cx.Cleanup(func() { closed = true })
	active := func() bool { return !closed && a.account.uid.GetUntracked() == uid }
	load := func() {
		loadError.Set("")
		background(a, a.backend.OwnProfileDetails, func(result backend.ProfileDetails, err error) {
			if !active() {
				return
			}
			if err != nil {
				diaglog.Warnf("profile: load failed: %v", err)
				loadError.Set(err.Error())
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
			a.refreshSession()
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
			field.Set(-1)
		}
	}
	save := func(current backend.ProfileField, details backend.ProfileDetails) {
		if !active() || saving.GetUntracked() {
			return
		}
		saving.Set(true)
		editError.Set("")
		backgroundErr(a, func(ctx context.Context) error {
			return a.backend.UpdateProfileDetails(ctx, current, details)
		}, func(err error) {
			if !active() {
				return
			}
			saving.Set(false)
			if err != nil {
				diaglog.Warnf("profile: update field=%d failed: %v", current, err)
				editError.Set(err.Error())
				return
			}
			profile.Set(details)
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
			cx.DismissKeyboard()
			dismiss()
			a.notice("资料已保存")
		})
	}
	pick := func(kind backend.ProfileImage) {
		if saving.GetUntracked() {
			return
		}
		saving.Set(true)
		// The picker downsizes originals before they enter the Go heap.
		maxDimension := 2160
		if kind == backend.ProfileAvatar {
			maxDimension = 1024
		}
		cx.PickImages(core.PickOptions{Limit: 1, MaxDimension: maxDimension}, func(files []core.PickedFile) {
			if !active() {
				return
			}
			if len(files) == 0 {
				saving.Set(false)
				return
			}
			background(a, func(context.Context) (backend.UploadImage, error) {
				return prepareCropImage(uploadImage(files[0]))
			}, func(file backend.UploadImage, err error) {
				if !active() {
					return
				}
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
	cropView := core.Dynamic(func(cx *core.Scope) core.Node {
		source := crop.Get()
		if source == nil {
			return nil
		}
		title, size := "裁剪头像", 600
		if source.kind == backend.ProfileCover {
			title, size = "裁剪主页背景", 1080
		}
		diaglog.Infof("profile: opened image crop kind=%d", source.kind)
		cx.Cleanup(func() { diaglog.Infof("profile: closed image crop kind=%d", source.kind) })
		return a.imageCropView(cx, source.file, 1, size, title, func() { crop.Set(nil) },
			func(image backend.UploadImage, err error) {
				if !active() || crop.GetUntracked() != source {
					return
				}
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
					if !active() {
						return
					}
					saving.Set(false)
					if err != nil {
						diaglog.Warnf("profile: update image kind=%d: %v", source.kind, err)
						a.notice("图片更新失败")
						return
					}
					p := profile.GetUntracked()
					if source.kind == backend.ProfileAvatar {
						p.AvatarURL = imageURL
						a.applyProfileEdit(func(public *backend.UserProfile) { public.Author.AvatarURL = imageURL })
					} else {
						p.CoverURL = imageURL
						a.applyProfileEdit(func(public *backend.UserProfile) { public.CoverURL = imageURL })
					}
					profile.Set(p)
					diaglog.Infof("profile: updated image kind=%d", source.kind)
					a.notice("图片已更新")
				})
			})
	})
	titles := []string{"个人签名", "性别", "生日", "地区"}
	fields := []backend.ProfileField{backend.ProfileGender, backend.ProfileBirthday, backend.ProfileRegion, backend.ProfileBio}
	rows := core.Dynamic(func(cx *core.Scope) core.Node {
		if err := loadError.Get(); err != "" {
			return errorBanner(err, load, nil)
		}
		if !loaded.Get() {
			return topLoading()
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
				if !saving.GetUntracked() {
					changeUsername()
				}
			}),
		}
		for _, kind := range fields {
			items = append(items, listItem(nil, titles[kind], profileEditValue(values[kind]), func() {
				if !saving.GetUntracked() {
					editError.Set("")
					field.Set(int(kind))
				}
			}))
		}
		return listGroup(items...)
	})
	form := core.Dynamic(func(cx *core.Scope) core.Node {
		index := field.Get()
		if index < 0 {
			return core.Group{}
		}
		kind := backend.ProfileField(index)
		p := core.Untracked(cx, profile.Get)
		bio := core.NewSignal(cx, p.Bio)
		gender := core.NewSignal(cx, p.Gender)
		birthday := core.NewSignal(cx, base.DateValue{Start: p.Birthday})
		province, city := core.NewSignal(cx, p.Province), core.NewSignal(cx, p.City)
		input := func(name, placeholder string, value *core.Signal[string], multiline bool) core.Input {
			height := core.Points(50)
			if multiline {
				height = 96
			}
			return core.Input{Label: name, Placeholder: placeholder, Value: value.Get, OnChange: value.Set,
				Disabled: saving.Get, Multiline: multiline, Class: "bg-surface-container-high text-on-surface",
				Style: textStyle(textBody, 400).Merge(core.Style{Height: core.Pt(height), Padding: core.All(12), CornerRadius: 12})}
		}
		var edit core.Node
		switch kind {
		case backend.ProfileBio:
			bioInput := input("个人签名", "输入签名", bio, true)
			bioInput.MaxLength = profileBioLimit
			edit = column(core.Style{Gap: 4}, "", bioInput, core.Text{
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
			edit = core.Group{
				radioSetting("保密", func() bool { return gender.Get() == -1 }, func() { gender.Set(-1) }),
				radioSetting("女", func() bool { return gender.Get() == 0 }, func() { gender.Set(0) }),
				radioSetting("男", func() bool { return gender.Get() == 1 }, func() { gender.Set(1) }),
			}
		case backend.ProfileBirthday:
			today := time.Now()
			today = time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, time.UTC)
			edit = ui.DatePicker{Label: "生日", Placeholder: "保密", DateFormat: "%Y-%m-%d",
				Value: birthday.Get, OnChange: birthday.Set, Cleanable: true, Disabled: saving.Get,
				DisabledMatcher: func(day time.Time) bool { return day.After(today) },
				Style:           core.Style{Width: core.Pct(100)}}
		case backend.ProfileRegion:
			edit = core.Group{input("省份", "省份", province, false), input("城市", "城市", city, false),
				textButton("设为保密", func() { province.Set(""); city.Set("") })}
		}
		submit := func() {
			p.Bio, p.Gender = strings.TrimSpace(bio.GetUntracked()), gender.GetUntracked()
			p.Province, p.City = strings.TrimSpace(province.GetUntracked()), strings.TrimSpace(city.GetUntracked())
			p.Birthday = birthday.GetUntracked().Start
			save(kind, p)
		}
		return a.bottomSheet(func() bool { return true }, dismiss,
			label(titles[index], textTitle, 500, "text-on-surface"), edit,
			core.Show{When: func() bool { return editError.Get() != "" }, Then: func(*core.Scope) core.Node {
				return core.Text{ContentFunc: editError.Get, Class: "text-error", Style: textStyle(textSecondary, 400)}
			}},
			row(core.Style{Gap: 8}, "", spacer, textButton("取消", func() {
				cx.DismissKeyboard()
				dismiss()
			}), filledButton("保存", func() bool {
				return !saving.Get() && (kind != backend.ProfileBio || textUnits(bio.Get()) <= profileBioLimit)
			}, submit)))
	})
	return a.screen(titled("编辑资料"), nil,
		core.Scroll{Style: fill, Children: []core.Node{
			column(core.Style{Padding: core.All(16)}, "",
				core.Show{When: func() bool { return saving.Get() && field.Get() < 0 }, Then: func(*core.Scope) core.Node { return topLoading() }},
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
