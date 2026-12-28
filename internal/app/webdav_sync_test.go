package app

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/webdav"

	"douyin/internal/davsync"
	"douyin/internal/hub"
	livepkg "douyin/internal/live"
)

// Two computers with 自动同步 on: the second gets the first's Douyin login,
// history, follows and settings but keeps its own volume, and a setting
// changed there comes back.
func TestWebDAVSyncBetweenComputers(t *testing.T) {
	srv := httptest.NewServer(&webdav.Handler{Prefix: "/dav", FileSystem: webdav.NewMemFS(), LockSystem: webdav.NewMemLS()})
	defer srv.Close()
	computer := func(settings string) *app {
		a := settingsApp(t, settings)
		a.posted = make(chan func(), 16)
		a.openHubLog()
		a.backup.dav = webdavConfig{URL: srv.URL + "/dav/", Passphrase: "correct horse"}
		a.davSync = &webdavSync{
			syncer: davsync.Syncer{StatePath: filepath.Join(filepath.Dir(a.settingsFile), "webdav-sync.json")},
			auto:   davsync.NewAuto(func() error { return nil }),
		}
		return a
	}
	sync := func(a *app) {
		t.Helper()
		a.toast = ""
		a.webdavSyncNow()
		drain(t, a, func() bool { return a.toast != "" })
		if !strings.HasPrefix(a.toast, "同步完成") {
			t.Fatal(a.toast)
		}
	}
	home := func() string {
		dir := t.TempDir()
		t.Setenv("HOME", dir)
		t.Setenv("XDG_CONFIG_HOME", dir)
		t.Setenv("AppData", dir)
		root, err := appUserConfigDir()
		if err != nil {
			t.Fatal(err)
		}
		os.MkdirAll(filepath.Join(root, "Douyin"), 0o755)
		return filepath.Join(root, "Douyin")
	}

	first := computer(`{"volume":0.2,"danmaku":false,"danmakuBlock":["剧透"]}`)
	os.WriteFile(filepath.Join(home(), "cookies.json"), []byte(`[{"name":"sessionid","value":"first-login","domain":".douyin.com","path":"/"}]`), 0o600)
	first.hub.Record(hub.Item{Source: hub.Bili, ID: "BV1", Title: "看过", Progress: time.Minute})
	follows, err := livepkg.NewFollowStore(first.liveFollowsPath())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := follows.ImportBackup([]byte(`{"channels":[{"platform":"huya","roomId":"660000","url":"https://www.huya.com/660000","createdAt":1000}]}`)); err != nil {
		t.Fatal(err)
	}
	first.biliBlockAuthor(3546000000000001, "吵闹UP", false)
	first.biliMuteTopic("单机游戏", "BV1game")
	sync(first)

	home()
	second := computer(`{"volume":0.7,"danmaku":true}`)
	sync(second)
	if b, _ := os.ReadFile(filepath.Join(filepath.Dir(second.settingsFile), "cookies.json")); !strings.Contains(string(b), "first-login") {
		t.Errorf("the second computer's login: %s", b)
	}
	if got := second.hub.Recent(0); len(got) != 1 || got[0].Progress != time.Minute {
		t.Errorf("history %+v", got)
	}
	if b, _ := os.ReadFile(second.liveFollowsPath()); !strings.Contains(string(b), "660000") {
		t.Errorf("follows %s", b)
	}
	second.biliEnsurePrefsLoaded(second.ensureBili())
	if f := second.bili.filter; !f.blockedMIDs[3546000000000001] || !slices.Equal(f.MutedTopics, []string{"单机游戏"}) {
		t.Errorf("B 站's blacklist (#1678): %+v", f)
	}
	if s := second.current(); s.Danmaku || s.Volume != 0.7 || !slices.Equal(s.DanmakuBlock, []string{"剧透"}) {
		t.Errorf("settings: danmaku %v, volume %v, blocked %v", s.Danmaku, s.Volume, s.DanmakuBlock)
	}

	second.applySettings(func() settings { s := second.current(); s.DanmakuBlock = nil; return s }(), false, "")
	second.biliUnblockAuthor(3546000000000001, "吵闹UP")
	sync(second)
	sync(first)
	if f := first.bili.filter; len(f.BlockedAuthors) != 0 || len(f.MutedTopics) != 1 {
		t.Errorf("unblocked on the second computer, the first has %+v", f)
	}
	if got := first.current().DanmakuBlock; len(got) != 0 {
		t.Errorf("words unblocked on the second computer stay on the first: %v", got)
	}
}

// Automatic sync needs a passphrase before it is on: logins never go up in
// the clear.
func TestAutoSyncNeedsAPassphrase(t *testing.T) {
	a := settingsApp(t, "{}")
	a.backup.dav.URL = jianguoyunURL
	if a.setAutoSync(true); a.backup.dav.AutoSync || a.toast == "" {
		t.Fatal("automatic sync is on without a passphrase")
	}
	a.backup.dav.Passphrase = "correct horse"
	if a.setAutoSync(true); !loadWebDAV(webdavFile(a.settingsFile)).AutoSync {
		t.Fatal("automatic sync did not stay on")
	}
}
