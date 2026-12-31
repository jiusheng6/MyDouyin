package core

import (
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"douyin/internal/hg"
	"douyin/internal/hub"
	"douyin/internal/securestore"
)

func TestHongguoFamilyAccounts1885(t *testing.T) {
	cfg := Config{ConfigDir: t.TempDir()}
	c := startCore(t, cfg)
	path := filepath.Join(c.env.profileDir, "hongguo-session.json")
	if err := securestore.WriteFile(path, []byte(`{"cookie":"test-a","account":{"biz_user_id":"11","name":"家人甲"},"others":[{"cookie":"test-b","account":{"biz_user_id":"22","name":"家人乙","avatar_url":"https://example.org/b"}}]}`)); err != nil {
		t.Fatal(err)
	}
	const base = "/api/v1/auth/hongguo/accounts"
	accounts := func(method, suffix string) []SavedAccount {
		t.Helper()
		var result accountsResponse
		if code := call(t, c, method, base+suffix, nil, &result); code != http.StatusOK {
			t.Fatalf("accounts HTTP %d", code)
		}
		return result.Accounts
	}
	if got := accounts("GET", ""); len(got) != 2 || !got[0].Active || got[1].Avatar == "" {
		t.Fatal(got)
	}
	current := func() *hongguoMode {
		t.Helper()
		h, err := c.hongguo()
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	a := current()
	if st := a.Auth(t.Context()); !st.SignedIn || !st.MultiAccount || !st.CanQR {
		t.Fatal(st)
	}
	series := hg.Series{ID: "same", Title: "同一部剧", EpisodeCount: 5}
	if _, err := a.hist.ToggleFavorite(series); err != nil {
		t.Fatal(err)
	}
	record := func(h *hongguoMode, n int) {
		t.Helper()
		if err := h.hist.RecordProgress(series, hg.Episode{ID: "ep", Index: n, Duration: time.Minute}, 20*time.Second); err != nil {
			t.Fatal(err)
		}
	}
	record(a, 4)
	c.env.hub.Record(hub.Item{Source: hub.Hongguo, ID: "same", Episode: 4, WatchedAt: time.Now()})
	accounts("POST", "/22/switch")
	b := current()
	b.takeSyncedHistory()
	late := ProgressReport{SessionID: a.sessionPrefix + "old", Source: ModeHongguo, ID: "same", EpisodeID: "ep", EpisodeIndex: 3, PositionSec: 33, DurationSec: 60}
	if code := call(t, c, "POST", "/api/v1/play/progress", late, nil); code != http.StatusOK {
		t.Fatal(code)
	}
	download := &dlJob{Item: DownloadItem{Source: ModeHongguo, ID: "same", EpisodeID: "ep", Status: DownloadCompleted, PositionSec: 33, DurationSec: 60}}
	if got := c.downloads.viewLocked(download); got.PositionSec != 0 {
		t.Fatal("离线剧集沿用了甲的进度")
	}
	if b.isFavorited("same") || len(b.hist.Recent()) != 0 || len(c.localHistory()) != 0 {
		t.Fatal("甲的收藏或历史进入乙")
	}
	record(b, 1)
	if got := c.downloads.viewLocked(download); got.PositionSec != 20 {
		t.Fatal("未读取乙的续播位置")
	}
	if got := c.localHistory(); len(got) != 1 || got[0].Episode != 1 {
		t.Fatal(got)
	}
	if a.acct.CurrentAccount().BizUserID != "11" {
		t.Fatal("旧请求改用了新凭证")
	}
	c.Stop()
	c = startCore(t, cfg)
	if got := accounts("GET", ""); len(got) != 2 || got[0].ID != "22" || !got[0].Active {
		t.Fatal(got)
	}
	if e, ok := current().hist.Get("same"); !ok || e.EpisodeIndex != 1 {
		t.Fatal(e)
	}
	if code := call(t, c, "DELETE", "/api/v1/hub/history?source=hongguo", nil, nil); code != http.StatusOK || len(c.localHistory()) != 0 {
		t.Fatal("乙清空历史失败")
	}
	accounts("DELETE", "/22")
	if e, ok := current().hist.Get("same"); !ok || e.EpisodeIndex != 4 || !current().isFavorited("same") {
		t.Fatal(e)
	}
	if left := accounts("DELETE", "/11"); len(left) != 0 || current().signedIn() || len(c.localHistory()) != 0 {
		t.Fatal("删除后仍有账号或历史")
	}
}
