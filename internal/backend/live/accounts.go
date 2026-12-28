package live

import (
	"context"
	"errors"
	"slices"

	"app/internal/backend"
	coolapk "github.com/XiaoMengXinX/CoolapkApi-Go"
)

var errUnknownAccount = errors.New("本机未保存此账号")

func (b *coolapkBackend) SavedAccounts() []backend.Author {
	b.identityMu.Lock()
	defer b.identityMu.Unlock()
	active := b.client.Session()
	profiles := make([]backend.Author, 0, len(b.accounts)+1)
	toAuthor := func(s coolapk.Session) backend.Author {
		return backend.Author{ID: s.UID, Name: s.Username, AvatarURL: normalizeCoolapkImage(s.UserAvatar)}
	}
	if active.IsLoggedIn() {
		profiles = append(profiles, toAuthor(active))
	}
	for _, account := range b.accounts {
		profiles = append(profiles, toAuthor(account))
	}
	return profiles
}

func (b *coolapkBackend) ImportSession(ctx context.Context, uid, username, token string) (backend.Backend, error) {
	b.identityMu.Lock()
	defer b.identityMu.Unlock()
	if b.retired {
		return nil, context.Canceled
	}
	client := b.clientFor(coolapk.Session{UID: uid, Username: username, Token: token})
	session, err := client.CheckLoginInfoWithCtx(ctx)
	if err != nil {
		return nil, err
	}
	if session.UID != uid || !session.IsLoggedIn() {
		return nil, errors.New("登录账号与网页返回的账号不一致")
	}
	if _, err := client.EnsureCDIDWithCtx(ctx); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return b.activate(client, b.inactiveAccounts(uid))
}

func (b *coolapkBackend) SwitchAccount(uid string) (backend.Backend, error) {
	b.identityMu.Lock()
	defer b.identityMu.Unlock()
	if b.retired {
		return nil, context.Canceled
	}
	if uid == b.SessionUID() {
		return b, nil
	}
	if uid == "" {
		return b.activate(b.clientFor(coolapk.Session{}), b.inactiveAccounts(""))
	}
	for _, account := range b.accounts {
		if account.UID == uid {
			return b.activate(b.clientFor(account), b.inactiveAccounts(uid))
		}
	}
	return nil, errUnknownAccount
}

func (b *coolapkBackend) RemoveAccount(uid string) (backend.Backend, error) {
	b.identityMu.Lock()
	defer b.identityMu.Unlock()
	if b.retired {
		return nil, context.Canceled
	}
	if uid != "" && uid == b.SessionUID() {
		return b.activate(b.clientFor(coolapk.Session{}), b.accounts)
	}
	accounts := slices.DeleteFunc(slices.Clone(b.accounts), func(s coolapk.Session) bool { return s.UID == uid })
	if len(accounts) == len(b.accounts) {
		return nil, errUnknownAccount
	}
	if err := saveCoolapkIdentity(b.dir, b.identity(b.client, accounts)); err != nil {
		return nil, err
	}
	b.accounts = accounts
	return b, nil
}

// inactiveAccounts keeps the current account available after activating another one.
func (b *coolapkBackend) inactiveAccounts(uid string) []coolapk.Session {
	accounts := slices.DeleteFunc(slices.Clone(b.accounts), func(s coolapk.Session) bool { return s.UID == uid })
	if s := b.client.Session(); s.IsLoggedIn() && s.UID != uid {
		s.CDID, s.IDFV, s.InstallID = "", "", ""
		accounts = append([]coolapk.Session{s}, accounts...)
	}
	return accounts
}

func (b *coolapkBackend) clientFor(account coolapk.Session) *coolapk.Coolapk {
	installation := b.client.Session()
	account.CDID, account.IDFV, account.InstallID = installation.CDID, installation.IDFV, installation.InstallID
	return b.client.WithSession(account)
}

// activate commits the active account and saved credentials together before
// publishing its backend. Requests already using b keep their original client.
func (b *coolapkBackend) activate(client *coolapk.Coolapk, accounts []coolapk.Session) (backend.Backend, error) {
	identity := b.identity(client, accounts)
	if err := saveCoolapkIdentity(b.dir, identity); err != nil {
		return nil, err
	}
	b.retired = true
	return newCoolapkBackend(client, b.dir, b.summaryCache, identity), nil
}

func (b *coolapkBackend) RefreshSession(ctx context.Context, coldBoot bool) error {
	if b.SessionUID() == "" {
		return nil
	}
	response, err := b.client.GetSessionInfoWithCtx(ctx, coldBoot)
	b.identityMu.Lock()
	defer b.identityMu.Unlock()
	if b.retired {
		return context.Canceled
	}
	if err != nil {
		var apiErr *coolapk.APIError
		if errors.As(err, &apiErr) && apiErr.Message == "登录信息有误" {
			return backend.ErrSignedOut
		}
		return err
	}
	previous := b.client.Session()
	if session, err := b.client.ApplyLoginResponse(response); err != nil {
		return err
	} else if session.UID != previous.UID {
		b.client.SetSession(previous)
		return errors.New("登录续期返回了不同的账号")
	}
	return saveCoolapkIdentity(b.dir, b.identity(b.client, b.accounts))
}

func (b *coolapkBackend) saveIdentity() error {
	b.identityMu.Lock()
	defer b.identityMu.Unlock()
	if b.retired {
		return context.Canceled
	}
	return saveCoolapkIdentity(b.dir, b.identity(b.client, b.accounts))
}

func (b *coolapkBackend) identity(client *coolapk.Coolapk, accounts []coolapk.Session) coolapkIdentity {
	return coolapkIdentity{
		Device:        client.DeviceInfo().Device,
		InstallTime:   b.installTime,
		Session:       client.Session(),
		Accounts:      accounts,
		SystemProfile: b.systemProfile,
	}
}
