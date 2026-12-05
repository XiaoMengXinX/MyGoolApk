package live

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"app/internal/backend"
	"app/internal/diaglog"
	coolapk "github.com/XiaoMengXinX/CoolapkApi-Go"
)

func (b *coolapkBackend) OwnProfileDetails(ctx context.Context) (backend.ProfileDetails, error) {
	uid := b.SessionUID()
	if uid == "" {
		return backend.ProfileDetails{}, backend.ErrSignedOut
	}
	return profileDetails(b.client.GetUserProfileWithCtx(ctx, uid))
}

func (b *coolapkBackend) UpdateProfileDetails(ctx context.Context, field backend.ProfileField, value backend.ProfileDetails) error {
	if b.SessionUID() == "" {
		return backend.ErrSignedOut
	}
	var err error
	switch field {
	case backend.ProfileBio:
		_, err = b.client.ChangeProfileBioWithCtx(ctx, value.Bio)
	case backend.ProfileGender:
		_, err = b.client.ChangeProfileGenderWithCtx(ctx, value.Gender)
	case backend.ProfileBirthday:
		_, err = b.client.ChangeProfileBirthdayWithCtx(ctx, value.Birthday)
	case backend.ProfileRegion:
		_, err = b.client.ChangeProfileRegionWithCtx(ctx, value.Province, value.City)
	default:
		return fmt.Errorf("unknown profile field %d", field)
	}
	return err
}

func profileDetails(response *coolapk.RawResponse, err error) (backend.ProfileDetails, error) {
	if err != nil {
		return backend.ProfileDetails{}, err
	}
	values, err := decodeAPIObject(response.Data)
	if err != nil {
		return backend.ProfileDetails{}, err
	}
	p := backend.ProfileDetails{
		Name: firstAPIString(values, "username"), Bio: firstAPIString(values, "bio"), Province: firstAPIString(values, "province"),
		City: firstAPIString(values, "city"), Gender: -1,
		AvatarURL: normalizeCoolapkImage(firstAPIString(values, "userAvatar", "avatar")),
		CoverURL:  normalizeCoolapkImage(firstAPIString(values, "cover")),
	}
	if firstAPIString(values, "gender") != "" {
		p.Gender = apiInt(values, "gender")
	}
	year, month, day := apiInt(values, "birthyear"), apiInt(values, "birthmonth"), apiInt(values, "birthday")
	if year > 0 && month > 0 && day > 0 {
		p.Birthday = time.Date(year, time.Month(month), day, 0, 0, 0, 0, time.UTC)
	}
	return p, nil
}

func (b *coolapkBackend) AccountPrivacy(ctx context.Context) (backend.AccountPrivacy, error) {
	if b.SessionUID() == "" {
		return nil, backend.ErrSignedOut
	}
	cfg, err := b.systemConfig(ctx)
	if err != nil {
		return nil, err
	}
	settings := make(backend.AccountPrivacy)
	for _, key := range []backend.PrivacySetting{backend.PrivacyReplies, backend.PrivacyMentions, backend.PrivacyMessages,
		backend.PrivacyGuard, backend.PrivacyLikes, backend.PrivacyEquipment} {
		if value := firstAPIString(cfg, string(key)); value != "" {
			settings[key] = value
		}
	}
	return settings, nil
}

func (b *coolapkBackend) SetAccountPrivacy(ctx context.Context, setting backend.PrivacySetting, value string) error {
	if b.SessionUID() == "" {
		return backend.ErrSignedOut
	}
	_, err := b.client.UpdateSystemConfigWithCtx(ctx, map[string]string{string(setting): value})
	return err
}

func (b *coolapkBackend) UpdateProfileImage(ctx context.Context, kind backend.ProfileImage, image backend.UploadImage) (string, error) {
	if b.SessionUID() == "" {
		return "", backend.ErrSignedOut
	}
	switch kind {
	case backend.ProfileAvatar:
		response, err := b.client.ChangeAvatarWithCtx(ctx, image.Data)
		if err != nil {
			return "", err
		}
		var avatar string
		if err := json.Unmarshal(response.Data, &avatar); err != nil {
			return "", err
		}
		if avatar == "" {
			return "", fmt.Errorf("avatar update returned no image URL")
		}
		b.updateSavedAvatar(avatar)
		return normalizeCoolapkImage(avatar), nil
	case backend.ProfileCover:
		_, urls, err := b.uploadImages(ctx, coolapk.UploadPrepareRequest{Bucket: "avatar", Dir: "cover"}, []backend.UploadImage{image})
		if err != nil {
			return "", profileCoverError(err)
		}
		_, err = b.client.ChangeAvatarCoverWithCtx(ctx, urls[0])
		return normalizeCoolapkImage(urls[0]), profileCoverError(err)
	default:
		return "", fmt.Errorf("unknown profile image %d", kind)
	}
}

func profileCoverError(err error) error {
	var apiErr *coolapk.APIError
	if errors.As(err, &apiErr) && apiErr.Status == -101 && apiErr.Message == "1级才能上传自定义封面" {
		return fmt.Errorf("%w: %w", backend.ErrProfileCoverLevel, err)
	}
	return err
}

func (b *coolapkBackend) updateSavedAvatar(avatar string) {
	b.identityMu.Lock()
	defer b.identityMu.Unlock()
	if b.retired {
		return
	}
	session := b.client.Session()
	session.UserAvatar = avatar
	b.client.SetSession(session)
	if err := saveCoolapkIdentity(b.dir, b.identity(b.client, b.accounts)); err != nil {
		diaglog.Warnf("profile: save avatar to local account: %v", err)
	}
}
