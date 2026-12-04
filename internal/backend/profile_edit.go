package backend

import "time"

type ProfileDetails struct {
	Name, Bio, Province, City string
	AvatarURL, CoverURL       string
	Gender                    int
	Birthday                  time.Time
}

type ProfileField uint8

const (
	ProfileBio ProfileField = iota
	ProfileGender
	ProfileBirthday
	ProfileRegion
)

type ProfileImage uint8

const (
	ProfileAvatar ProfileImage = iota
	ProfileCover
)

type PrivacySetting string

const (
	PrivacyReplies   PrivacySetting = "feed_disallow_reply"
	PrivacyMentions  PrivacySetting = "receive_at_message"
	PrivacyMessages  PrivacySetting = "receive_message"
	PrivacyGuard     PrivacySetting = "net_abuse_guard"
	PrivacyLikes     PrivacySetting = "user_space_show_recent_like"
	PrivacyEquipment PrivacySetting = "my_device_visibility"
)

type AccountPrivacy map[PrivacySetting]string
