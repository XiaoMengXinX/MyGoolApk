package live

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"app/internal/backend"
	coolapk "github.com/XiaoMengXinX/CoolapkApi-Go"
	"github.com/XiaoMengXinX/CoolapkApi-Go/token"
)

func TestCorruptIdentitySurvivesInitialization(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "identity.json")
	const original = `{"device":{"ID":"old"},"accounts":[`
	if err := os.WriteFile(path, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	identity, err := loadCoolapkIdentity(dir, backend.DeviceProfile{})
	if err != nil || !validIdentity(identity) {
		t.Fatalf("replacement identity invalid: %v", err)
	}
	reloaded, err := loadCoolapkIdentity(dir, backend.DeviceProfile{})
	if err != nil || reloaded.Device.ID != identity.Device.ID {
		t.Fatalf("replacement identity did not persist: %v", err)
	}
	files, err := filepath.Glob(path + ".corrupt-*")
	if err != nil || len(files) != 1 {
		t.Fatalf("preserved files = %v, err=%v", files, err)
	}
	if saved, err := os.ReadFile(files[0]); err != nil || string(saved) != original {
		t.Fatalf("original contents changed: %q, %v", saved, err)
	}
}

func TestSystemProfileKeepsTheInstallationWhenSwitchingModes(t *testing.T) {
	dir := t.TempDir()
	previous := coolapkIdentity{
		Device:      token.Device{ID: "existing-id", Model: "iPhone 15", HardwareID: "iPhone15,4", SystemVersion: "26.7", SalesModel: "old-retail-model"},
		InstallTime: 12345,
		Session:     coolapk.Session{UID: "42", CDID: "existing-id"},
	}
	if err := saveCoolapkIdentity(dir, previous); err != nil {
		t.Fatal(err)
	}
	profile := backend.DeviceProfile{Model: "iPhone 17 Pro", HardwareID: "iPhone18,1", SystemVersion: "27.0.1"}
	real, err := loadCoolapkIdentity(dir, profile)
	if err != nil {
		t.Fatal(err)
	}
	if real.Device.Model != profile.Model || real.Device.HardwareID != profile.HardwareID || real.Device.SystemVersion != profile.SystemVersion ||
		real.Device.SalesModel != "" || real.Device.ID != previous.Device.ID || real.InstallTime != previous.InstallTime || real.Session != previous.Session {
		t.Fatalf("unexpected system identity: %+v", real)
	}
	random, err := loadCoolapkIdentity(dir, backend.DeviceProfile{})
	if err != nil {
		t.Fatal(err)
	}
	if random.SystemProfile || random.Device.SalesModel == "" || random.Device.ID != previous.Device.ID || random.Session != previous.Session {
		t.Fatalf("unexpected random identity: %+v", random)
	}
}

// Accounts moved to another installation take its device and its
// installation IDs; the device moves only when chosen.
func TestRestoredAccountsUseTheInstallationTheyLandOn(t *testing.T) {
	open := func(cdid string) *coolapkBackend {
		b, err := New(t.TempDir(), t.TempDir(), backend.DeviceProfile{})
		if err != nil {
			t.Fatal(err)
		}
		b.(*coolapkBackend).client.SetSession(coolapk.Session{CDID: cdid})
		return b.(*coolapkBackend)
	}
	from := open("old-cdid")
	from.client.SetSession(coolapk.Session{UID: "10", Username: "First", Token: "first", CDID: "old-cdid"})
	from.accounts = []coolapk.Session{{UID: "20", Username: "Second", Token: "second"}}
	data, err := from.ExportIdentity(backend.IdentityParts{Accounts: true})
	if err != nil {
		t.Fatal(err)
	}
	to := open("new-cdid")
	device := to.client.DeviceInfo().Device
	restored, err := to.RestoreIdentity(data, backend.IdentityParts{Accounts: true})
	if err != nil {
		t.Fatal(err)
	}
	got := restored.(*coolapkBackend)
	if s := got.client.Session(); s.UID != "10" || s.Token != "first" || s.CDID != "new-cdid" {
		t.Errorf("restored session = %+v", s)
	}
	if got.client.DeviceInfo().Device != device || len(got.SavedAccounts()) != 2 {
		t.Errorf("device = %+v, accounts = %+v", got.client.DeviceInfo().Device, got.SavedAccounts())
	}
	reloaded, err := New(to.dir, t.TempDir(), backend.DeviceProfile{})
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.SessionUID() != "10" {
		t.Errorf("the restored account is not kept: %q", reloaded.SessionUID())
	}

	whole, err := from.ExportIdentity(backend.IdentityParts{Accounts: true, Device: true})
	if err != nil {
		t.Fatal(err)
	}
	moved, err := open("new-cdid").RestoreIdentity(whole, backend.IdentityParts{Device: true})
	if err != nil {
		t.Fatal(err)
	}
	m := moved.(*coolapkBackend)
	if m.client.DeviceInfo().Device != from.client.DeviceInfo().Device || m.client.Session().CDID != "old-cdid" || m.SessionUID() != "" {
		t.Errorf("device-only restore: device %+v, session %+v", m.client.DeviceInfo().Device, m.client.Session())
	}
	if _, err := open("x").RestoreIdentity([]byte(`{"accounts":true,"session":{"uid":"1"}}`), backend.IdentityParts{Accounts: true}); err == nil {
		t.Error("an account without a token was restored")
	}
}

func TestRestoredAccountsJoinTheDevicesAccounts(t *testing.T) {
	active := coolapk.Session{UID: "1", Token: "old", CDID: "here"}
	saved := []coolapk.Session{{UID: "2", Token: "two"}}
	got, rest := mergeAccounts(active, saved, coolapk.Session{UID: "1", Token: "new", CDID: "there"}, []coolapk.Session{{UID: "3", Token: "three"}})
	if got.UID != "1" || got.Token != "new" || got.CDID != "here" {
		t.Errorf("active = %+v", got)
	}
	if len(rest) != 2 || rest[0].UID != "3" || rest[1].UID != "2" {
		t.Errorf("saved = %+v", rest)
	}
	guest, rest := mergeAccounts(coolapk.Session{CDID: "here"}, saved, coolapk.Session{UID: "3", Token: "three"}, nil)
	if guest.UID != "3" || len(rest) != 1 || rest[0].UID != "2" {
		t.Errorf("guest took %+v, saved %+v", guest, rest)
	}
}

func TestGuestLeavesSignedInIdentityAlone(t *testing.T) {
	dir := t.TempDir()
	saved := coolapkIdentity{
		Device: token.NewMockDevice(), InstallTime: 12345, SystemProfile: true,
		Session:  coolapk.Session{UID: "42", Token: "private"},
		Accounts: []coolapk.Session{{UID: "43", Token: "other"}},
	}
	if err := saveCoolapkIdentity(dir, saved); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "identity.json")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	guest, err := NewGuest(dir)
	if err != nil {
		t.Fatal(err)
	}
	b := guest.(*coolapkBackend)
	if b.SessionUID() != "" || b.client.Session().Token != "" || len(b.accounts) != 0 {
		t.Fatal("guest restored an account")
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("account identity changed: %v", err)
	}
}
