package live

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"app/internal/backend"
	"app/internal/diaglog"
	"app/internal/statefile"
	coolapk "github.com/XiaoMengXinX/CoolapkApi-Go"
	"github.com/XiaoMengXinX/CoolapkApi-Go/token"
)

type coolapkIdentity struct {
	Device        token.Device      `json:"device"`
	InstallTime   int64             `json:"installTime"`
	Session       coolapk.Session   `json:"session,omitempty"`
	Accounts      []coolapk.Session `json:"accounts,omitempty"`
	SystemProfile bool              `json:"systemProfile,omitempty"`
}

// NewGuest reads only the device fields, even when dir belongs to a signed-in app.
func NewGuest(dir string) (backend.Backend, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	type guestDevice struct {
		Device      token.Device `json:"device"`
		InstallTime int64        `json:"installTime"`
	}
	data, err := statefile.LoadOrCreate(filepath.Join(dir, "identity.json"), func() ([]byte, error) {
		return json.Marshal(guestDevice{Device: token.NewMockDevice(), InstallTime: time.Now().UnixMilli()})
	})
	if err != nil {
		return nil, err
	}
	var device guestDevice
	if err := json.Unmarshal(data, &device); err != nil {
		return nil, fmt.Errorf("读取游客设备身份失败: %w", err)
	}
	identity := coolapkIdentity{Device: device.Device, InstallTime: device.InstallTime}
	if !validIdentity(identity) {
		return nil, errors.New("游客设备身份缺少必要字段")
	}
	return backendWithIdentity(dir, filepath.Join(dir, "cache"), identity), nil
}

func loadCoolapkIdentity(dir string, profile backend.DeviceProfile) (coolapkIdentity, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return coolapkIdentity{}, err
	}
	path := filepath.Join(dir, "identity.json")
	identity := coolapkIdentity{}
	data, readErr := os.ReadFile(path)
	if readErr != nil && !os.IsNotExist(readErr) {
		return coolapkIdentity{}, readErr
	}
	if readErr == nil {
		err := json.Unmarshal(data, &identity)
		if err == nil && !validIdentity(identity) {
			err = errors.New("missing device identity fields")
		}
		if err != nil {
			diaglog.Warnf("identity: invalid file: %v", err)
			if err := statefile.PreserveCorrupt(path); err != nil {
				return coolapkIdentity{}, fmt.Errorf("保留损坏的设备身份文件: %w", err)
			}
			identity = coolapkIdentity{}
		}
	}
	if identity.Device.ID == "" {
		identity = coolapkIdentity{Device: token.NewMockDevice(), InstallTime: time.Now().UnixMilli()}
	} else if profile.HardwareID == "" && !identity.SystemProfile {
		return identity, nil
	}
	if profile.HardwareID != "" {
		system := token.Device{
			ID: identity.Device.ID, Model: profile.Model,
			HardwareID: profile.HardwareID, SystemVersion: profile.SystemVersion,
		}
		if identity.SystemProfile && identity.Device == system {
			return identity, nil
		}
		identity.Device = system
	} else if identity.SystemProfile {
		id := identity.Device.ID
		identity.Device = token.NewMockDevice()
		identity.Device.ID = id
	}
	identity.SystemProfile = profile.HardwareID != ""
	if err := saveCoolapkIdentity(dir, identity); err != nil {
		return coolapkIdentity{}, err
	}
	return identity, nil
}

func saveCoolapkIdentity(dir string, identity coolapkIdentity) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	data, err := json.Marshal(identity)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "identity-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, filepath.Join(dir, "identity.json"))
}

func validIdentity(identity coolapkIdentity) bool {
	d := identity.Device
	return identity.InstallTime > 0 && d.ID != "" && d.Model != "" && d.HardwareID != "" && d.SystemVersion != ""
}

func normalizeCoolapkImage(raw string) string {
	if strings.HasPrefix(raw, "http://image.coolapk.com/") || strings.HasPrefix(raw, "http://avatar.coolapk.com/") {
		return "https://" + strings.TrimPrefix(raw, "http://")
	}
	return raw
}

// identityExport is what ExportIdentity writes: the accounts, the device, or
// both. The installation's CDID, IDFV and install ID go with the device.
type identityExport struct {
	Device        *token.Device     `json:"device,omitempty"`
	InstallTime   int64             `json:"installTime,omitempty"`
	SystemProfile bool              `json:"systemProfile,omitempty"`
	Installation  *installation     `json:"installation,omitempty"`
	Accounts      bool              `json:"accounts,omitempty"`
	Session       coolapk.Session   `json:"session,omitzero"`
	Saved         []coolapk.Session `json:"saved,omitempty"`
}

type installation struct {
	CDID      string `json:"cdid,omitempty"`
	IDFV      string `json:"idfv,omitempty"`
	InstallID string `json:"installId,omitempty"`
}

func installationOf(s coolapk.Session) installation {
	return installation{CDID: s.CDID, IDFV: s.IDFV, InstallID: s.InstallID}
}

func (i installation) on(s coolapk.Session) coolapk.Session {
	s.CDID, s.IDFV, s.InstallID = i.CDID, i.IDFV, i.InstallID
	return s
}

// mergeAccounts adds a backup's accounts to the device's. The device keeps
// its signed-in account, a guest takes the backup's, and an account on both
// takes the backup's credentials. The installation's IDs stay the device's.
func mergeAccounts(active coolapk.Session, saved []coolapk.Session, backupActive coolapk.Session, backupSaved []coolapk.Session) (coolapk.Session, []coolapk.Session) {
	backup := slices.Clone(backupSaved)
	if backupActive.IsLoggedIn() {
		backup = append([]coolapk.Session{backupActive}, backup...)
	}
	install := installationOf(active)
	if !active.IsLoggedIn() && backupActive.IsLoggedIn() {
		active = backupActive
	}
	all := slices.Clone(backup)
	for _, s := range saved {
		if !slices.ContainsFunc(all, func(o coolapk.Session) bool { return o.UID == s.UID }) {
			all = append(all, s)
		}
	}
	if i := slices.IndexFunc(all, func(o coolapk.Session) bool { return o.UID == active.UID }); i >= 0 && active.IsLoggedIn() {
		active = install.on(all[i])
		all = slices.Delete(all, i, i+1)
	}
	for i := range all {
		all[i] = installation{}.on(all[i])
	}
	return active, all
}

func (b *coolapkBackend) ExportIdentity(parts backend.IdentityParts) ([]byte, error) {
	b.identityMu.Lock()
	current := b.identity(b.client, b.accounts)
	b.identityMu.Unlock()
	var out identityExport
	if parts.Device {
		inst := installationOf(current.Session)
		out.Device, out.InstallTime, out.SystemProfile, out.Installation = &current.Device, current.InstallTime, current.SystemProfile, &inst
	}
	if parts.Accounts {
		out.Accounts = true
		if current.Session.IsLoggedIn() {
			out.Session = installation{}.on(current.Session)
		}
		out.Saved = current.Accounts
	}
	return json.Marshal(out)
}

var errBadIdentity = errors.New("备份中的账号或设备身份无效")

func (b *coolapkBackend) RestoreIdentity(data []byte, parts backend.IdentityParts) (backend.Backend, error) {
	var in identityExport
	if err := json.Unmarshal(data, &in); err != nil {
		return nil, errBadIdentity
	}
	if parts.Device && (in.Device == nil || in.Installation == nil ||
		!validIdentity(coolapkIdentity{Device: *in.Device, InstallTime: in.InstallTime})) {
		return nil, errBadIdentity
	}
	if parts.Accounts {
		if !in.Accounts || (in.Session != (coolapk.Session{}) && !in.Session.IsLoggedIn()) {
			return nil, errBadIdentity
		}
		for _, s := range in.Saved {
			if !s.IsLoggedIn() {
				return nil, errBadIdentity
			}
		}
	}
	b.identityMu.Lock()
	defer b.identityMu.Unlock()
	if b.retired {
		return nil, context.Canceled
	}
	next := b.identity(b.client, b.accounts)
	inst := installationOf(next.Session)
	if parts.Device {
		next.Device, next.InstallTime, next.SystemProfile = *in.Device, in.InstallTime, in.SystemProfile
		inst = *in.Installation
	}
	if parts.Accounts {
		next.Session, next.Accounts = mergeAccounts(next.Session, next.Accounts, in.Session, in.Saved)
	}
	next.Session = inst.on(next.Session)
	client := b.client.WithSession(next.Session)
	client.Device = next.Device
	if err := saveCoolapkIdentity(b.dir, next); err != nil {
		return nil, err
	}
	b.retired = true
	return newCoolapkBackend(client, b.dir, b.summaryCache, next), nil
}
