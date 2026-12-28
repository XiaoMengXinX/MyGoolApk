package live

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"app/internal/backend"
	coolapk "github.com/XiaoMengXinX/CoolapkApi-Go"
)

func TestSavedAccountsRetainCredentialsAndKeepRequestsIsolated(t *testing.T) {
	dir := t.TempDir()
	opened, err := New(dir, t.TempDir(), backend.DeviceProfile{})
	if err != nil {
		t.Fatal(err)
	}
	first := opened.(*coolapkBackend)
	first.client.SetSession(coolapk.Session{UID: "10", Username: "First", Token: "first", CDID: "installation"})
	if err := first.saveIdentity(); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RequestURI() != "/account/checkLoginInfo?checkInit=0" {
			t.Errorf("unexpected login check on import: %s", r.URL)
		}
		switch r.Header.Get("Cookie") {
		case "uid=20;username=Second;token=second":
			fmt.Fprint(w, `{"data":{"uid":"20","username":"Second","token":"second","refreshToken":"rotated"}}`)
		default:
			http.Error(w, "unexpected account", http.StatusUnauthorized)
		}
	}))
	defer server.Close()
	first.client.APIEndpoint = server.URL
	second, err := first.ImportSession(t.Context(), "20", "Second", "second")
	if err != nil {
		t.Fatal(err)
	}
	if first.SessionUID() != "10" || second.SessionUID() != "20" || second.SessionCookie() != "uid=20;username=Second;token=rotated;DID=installation" {
		t.Fatal("import should keep the original backend and activate the validated second account")
	}
	if err := first.saveIdentity(); err == nil {
		t.Fatal("a retired backend may not overwrite the new credentials")
	}
	reloaded, err := New(dir, t.TempDir(), backend.DeviceProfile{})
	if err != nil {
		t.Fatal(err)
	}
	accounts := reloaded.SavedAccounts()
	if len(accounts) != 2 || accounts[0].ID != "20" || accounts[1].ID != "10" {
		t.Fatalf("reloaded accounts = %+v", accounts)
	}
	switched, err := reloaded.SwitchAccount("10")
	if err != nil || switched.SessionCookie() != "uid=10;username=First;token=first;DID=installation" {
		t.Fatalf("switch to the first account: %v", err)
	}
	guest, err := switched.RemoveAccount("10")
	if err != nil || guest.SessionUID() != "" {
		t.Fatalf("remove the active account: %v", err)
	}
	if accounts := guest.SavedAccounts(); len(accounts) != 1 || accounts[0].ID != "20" {
		t.Fatalf("remaining accounts = %+v", accounts)
	}
	if _, err := guest.RemoveAccount("20"); err != nil {
		t.Fatal(err)
	}
	saved, err := loadCoolapkIdentity(dir, backend.DeviceProfile{})
	if err != nil || len(saved.Accounts) != 0 || saved.Session.IsLoggedIn() || saved.Session.CDID != "installation" {
		t.Fatalf("removed accounts should leave only the device identity: %v", err)
	}
	info, err := os.Stat(filepath.Join(dir, "identity.json"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("identity file must be private: %v", err)
	}
}
