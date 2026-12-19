package core

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"douyin/internal/bili"
)

// biliUser is one B站 login the fake passport hands out.
type biliUser struct {
	mid  int64
	name string
	sess string
}

// fakeBiliPassport is B站's QR login and /nav for the users, each scan of a
// new QR code logging in the next one in line.
func fakeBiliPassport(t *testing.T, scans ...biliUser) *httptest.Server {
	t.Helper()
	users := map[string]biliUser{}
	var (
		mu    sync.Mutex
		keys  = map[string]biliUser{}
		round int
	)
	for _, u := range scans {
		users[u.sess] = u
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/x/frontend/finger/spi":
			_, _ = w.Write([]byte(`{"code":0,"data":{"b_3":"B3","b_4":"B4"}}`))
		case "/x/passport-login/web/qrcode/generate":
			mu.Lock()
			key := fmt.Sprintf("KEY_%d", round)
			keys[key] = scans[round]
			round++
			mu.Unlock()
			fmt.Fprintf(w, `{"code":0,"data":{"url":"https://passport.bilibili.com/scan?k=%s","qrcode_key":"%s"}}`, key, key)
		case "/x/passport-login/web/qrcode/poll":
			mu.Lock()
			u, ok := keys[r.URL.Query().Get("qrcode_key")]
			mu.Unlock()
			if !ok {
				http.Error(w, "unknown key", http.StatusBadRequest)
				return
			}
			http.SetCookie(w, &http.Cookie{Name: "SESSDATA", Value: u.sess})
			http.SetCookie(w, &http.Cookie{Name: "bili_jct", Value: "CSRF_" + u.sess})
			http.SetCookie(w, &http.Cookie{Name: "DedeUserID", Value: fmt.Sprint(u.mid)})
			_, _ = w.Write([]byte(`{"code":0,"data":{"code":0,"url":"https://www.bilibili.com/"}}`))
		case "/x/web-interface/nav":
			for _, u := range users {
				if strings.Contains(r.Header.Get("Cookie"), "SESSDATA="+u.sess) {
					fmt.Fprintf(w, `{"code":0,"data":{"isLogin":true,"mid":%d,"uname":%q,"face":"https://i0.hdslb.com/bfs/face/%d.jpg"}}`, u.mid, u.name, u.mid)
					return
				}
			}
			_, _ = w.Write([]byte(`{"code":-101,"data":{"isLogin":false}}`))
		case "/login/exit/v2":
			_, _ = w.Write([]byte(`{"code":0}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

// startBiliAccountsCore starts a core whose B站 client talks to srv and keeps
// its profile in configDir, so a second start reads what the first saved.
func startBiliAccountsCore(t *testing.T, srv *httptest.Server, dataDir, configDir string) *Core {
	t.Helper()
	swap(t, &newBiliService, func(cfg bili.Config) tvBiliService {
		cfg.HTTPClient, cfg.BaseURL, cfg.PassportURL, cfg.WebURL = srv.Client(), srv.URL, srv.URL, srv.URL
		return bili.New(cfg)
	})
	c, err := Start(dataDir, t.TempDir(), Config{ConfigDir: configDir})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Stop)
	return c
}

func biliAuth(t *testing.T, c *Core) AuthState {
	t.Helper()
	var status struct {
		Modes map[Mode]AuthState `json:"modes"`
	}
	if code := call(t, c, "GET", "/api/v1/auth/status", nil, &status); code != http.StatusOK {
		t.Fatalf("auth status: HTTP %d", code)
	}
	return status.Modes[ModeBili]
}

func biliAccounts(t *testing.T, c *Core) []SavedAccount {
	t.Helper()
	var list accountsResponse
	if code := call(t, c, "GET", "/api/v1/auth/bili/accounts", nil, &list); code != http.StatusOK {
		t.Fatalf("list B站 accounts: HTTP %d", code)
	}
	return list.Accounts
}

func accountNames(accs []SavedAccount) []string {
	out := make([]string, len(accs))
	for i, a := range accs {
		out[i] = a.Name
	}
	return out
}

func biliQRLogin(t *testing.T, c *Core) QRPoll {
	t.Helper()
	var start QRStart
	if code := call(t, c, "POST", "/api/v1/auth/bili/qr/start", nil, &start); code != http.StatusOK || start.SessionID == "" {
		t.Fatalf("qr start: HTTP %d %+v", code, start)
	}
	var poll QRPoll
	if code := call(t, c, "GET", "/api/v1/auth/bili/qr/poll?sessionId="+start.SessionID, nil, &poll); code != http.StatusOK {
		t.Fatalf("qr poll: HTTP %d", code)
	}
	return poll
}

// A login from before #1074 stays signed in as the first saved account, a
// QR login adds the next one, and switching and removing them lasts past a
// restart.
func TestBiliAccountsMigrateAddSwitchRemoveAndPersist(t *testing.T) {
	old := biliUser{mid: 1001, name: "老账号", sess: "SESS_OLD"}
	xiaoming := biliUser{mid: 2002, name: "小明", sess: "SESS_XM"}
	xiaohong := biliUser{mid: 3003, name: "小红", sess: "SESS_XH"}
	srv := fakeBiliPassport(t, xiaoming, xiaohong, old)
	dataDir, configDir := t.TempDir(), t.TempDir()

	legacy, _ := json.Marshal(bili.Session{
		SESSDATA: old.sess, BiliJCT: "CSRF_OLD", DedeUserID: "1001",
		Account: bili.Account{MID: old.mid, Name: old.name},
	})
	profile := filepath.Join(configDir, "Douyin")
	if err := os.MkdirAll(profile, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(profile, "bilibili-session.json"), legacy, 0o600); err != nil {
		t.Fatal(err)
	}

	c := startBiliAccountsCore(t, srv, dataDir, configDir)
	if st := biliAuth(t, c); !st.SignedIn || !st.MultiAccount || st.Account != old.name {
		t.Fatalf("the login from before is not kept: %+v", st)
	}
	accs := biliAccounts(t, c)
	if len(accs) != 1 || accs[0].ID != "1001" || accs[0].Handle != "UID 1001" || !accs[0].Active {
		t.Fatalf("migrated accounts: %+v", accs)
	}

	// Two QR logins add 小明 and 小红, each taking over without dropping the rest.
	for _, u := range []biliUser{xiaoming, xiaohong} {
		if poll := biliQRLogin(t, c); poll.Status != QRConfirmed || poll.Account != u.name {
			t.Fatalf("QR login of %s: %+v", u.name, poll)
		}
		if st := biliAuth(t, c); st.Account != u.name {
			t.Fatalf("after logging in %s: %+v", u.name, st)
		}
	}
	accs = biliAccounts(t, c)
	if got := accountNames(accs); strings.Join(got, ",") != "老账号,小明,小红" || activeName(accs) != "小红" {
		t.Fatalf("after two QR logins: %+v", accs)
	}

	var list accountsResponse
	if code := call(t, c, "POST", "/api/v1/auth/bili/accounts/2002/switch", nil, &list); code != http.StatusOK || activeName(list.Accounts) != "小明" {
		t.Fatalf("switch to 小明: HTTP %d %+v", code, list)
	}
	if st := biliAuth(t, c); !st.SignedIn || st.Account != "小明" {
		t.Fatalf("auth after switch: %+v", st)
	}
	var sess bili.Session
	raw, _ := os.ReadFile(filepath.Join(profile, "bilibili-session.json"))
	if json.Unmarshal(raw, &sess); sess.SESSDATA != xiaoming.sess {
		t.Fatalf("the session in use on disk is %q, want 小明's", sess.SESSDATA)
	}
	if code := call(t, c, "POST", "/api/v1/auth/bili/accounts/9999/switch", nil, nil); code != http.StatusNotFound {
		t.Fatalf("switch to an unknown account: HTTP %d", code)
	}

	// A restart keeps every account and the one in use.
	c.Stop()
	c = startBiliAccountsCore(t, srv, dataDir, configDir)
	accs = biliAccounts(t, c)
	if got := accountNames(accs); strings.Join(got, ",") != "老账号,小明,小红" || activeName(accs) != "小明" {
		t.Fatalf("after a restart: %+v", accs)
	}

	// Removing one not in use keeps the login; removing the one in use hands
	// over to the first left; removing the last signs out.
	if code := call(t, c, "DELETE", "/api/v1/auth/bili/accounts/3003", nil, &list); code != http.StatusOK || strings.Join(accountNames(list.Accounts), ",") != "老账号,小明" || activeName(list.Accounts) != "小明" {
		t.Fatalf("remove 小红: HTTP %d %+v", code, list)
	}
	if code := call(t, c, "DELETE", "/api/v1/auth/bili/accounts/2002", nil, &list); code != http.StatusOK || len(list.Accounts) != 1 || activeName(list.Accounts) != "老账号" {
		t.Fatalf("remove 小明 in use: HTTP %d %+v", code, list)
	}
	if st := biliAuth(t, c); !st.SignedIn || st.Account != "老账号" {
		t.Fatalf("auth after removing the one in use: %+v", st)
	}
	if code := call(t, c, "DELETE", "/api/v1/auth/bili/accounts/2002", nil, nil); code != http.StatusNotFound {
		t.Fatalf("remove an account already gone: HTTP %d", code)
	}
	if code := call(t, c, "DELETE", "/api/v1/auth/bili/accounts/1001", nil, &list); code != http.StatusOK || len(list.Accounts) != 0 {
		t.Fatalf("remove the last: HTTP %d %+v", code, list)
	}
	if st := biliAuth(t, c); st.SignedIn {
		t.Fatalf("still signed in with no account left: %+v", st)
	}

	c.Stop()
	c = startBiliAccountsCore(t, srv, dataDir, configDir)
	if accs := biliAccounts(t, c); len(accs) != 0 || biliAuth(t, c).SignedIn {
		t.Fatalf("signed out does not last past a restart: %+v", accs)
	}
}

// Switching accounts drops the 首页 the one before was shown, so the next
// account's recommendations start from the first batch.
func TestBiliSwitchAccountStartsHomeAfresh(t *testing.T) {
	srv := fakeBiliPassport(t, biliUser{mid: 1, name: "甲", sess: "S1"}, biliUser{mid: 2, name: "乙", sess: "S2"})
	c := startBiliAccountsCore(t, srv, t.TempDir(), t.TempDir())
	biliQRLogin(t, c)
	biliQRLogin(t, c)
	a, err := c.mode(ModeBili)
	if err != nil {
		t.Fatal(err)
	}
	b := a.(*biliMode)
	b.mu.Lock()
	b.home.fresh = 5
	b.mu.Unlock()
	if code := call(t, c, "POST", "/api/v1/auth/bili/accounts/1/switch", nil, nil); code != http.StatusOK {
		t.Fatalf("switch: HTTP %d", code)
	}
	b.mu.Lock()
	fresh := b.home.fresh
	b.mu.Unlock()
	if fresh != 0 {
		t.Fatalf("home fresh_idx after a switch = %d, want 0", fresh)
	}
}
