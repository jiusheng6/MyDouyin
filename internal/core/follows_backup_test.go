package core

import (
	"encoding/json"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"douyin/internal/hg"
	"douyin/internal/live"
	"douyin/internal/netproxy"
)

// #1110: the phone's MyLive follows go to and from the desktop's backup file.
func TestLiveFollowsBackupRoundTripsWithTheDesktop(t *testing.T) {
	swap(t, &newLiveHTTPClient, func(*netproxy.Resolver) *http.Client {
		return &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			if u := req.URL.String(); strings.HasPrefix(u, "https://mp.huya.com/cache.php?") && strings.Contains(u, "id=660000") {
				return huyaMobileRoomJSON("ON", "TheShy", "上单教学", "英雄联盟", "https://huyaimg.msstatic.com/theshy.jpg"), nil
			}
			return &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(strings.NewReader(""))}, nil
		})}
	})
	c := startCore(t, Config{})
	var got LiveFollowResult
	if code := call(t, c, "POST", "/api/v1/live/follows", LiveFollowRequest{Input: "hy:660000"}, &got); code != http.StatusOK || !got.Added {
		t.Fatalf("follow: HTTP %d %+v", code, got)
	}

	desktop, err := live.NewFollowStore(filepath.Join(t.TempDir(), "live-follows.json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := desktop.Add(live.Channel{Platform: live.PlatformDouyu, RoomID: "9999", Name: "斗鱼主播", Group: "综合"}); err != nil {
		t.Fatal(err)
	}
	fromDesktop, _ := desktop.ExportBackup()
	var res BackupImportResult
	if code := call(t, c, "POST", "/api/v1/live/follows/backup", json.RawMessage(fromDesktop), &res); code != http.StatusOK || res.Added != 1 {
		t.Fatalf("import the desktop's file: HTTP %d %+v", code, res)
	}
	if call(t, c, "POST", "/api/v1/live/follows/backup", json.RawMessage(fromDesktop), &res); res.Added != 0 || res.Skipped != 1 {
		t.Fatalf("importing it again = %+v, want all skipped", res)
	}

	var fromPhone json.RawMessage
	if code := call(t, c, "GET", "/api/v1/live/follows/backup", nil, &fromPhone); code != http.StatusOK {
		t.Fatalf("export: HTTP %d", code)
	}
	merged, err := desktop.ImportBackup(fromPhone)
	if err != nil || merged.Added != 1 {
		t.Fatalf("the desktop importing the phone's file = %+v, %v; want the huya room added", merged, err)
	}
}

// #1110: a signed-out 红果 user's 追剧 and progress go between the desktop's
// history store and the phone's core by file, both ways.
func TestHongguoBackupMovesBetweenDesktopAndPhone(t *testing.T) {
	swap(t, &newHGService, func(hg.Config) (hg.Service, error) { return &fakeHG{}, nil })
	c := startCore(t, Config{})

	dir := t.TempDir()
	desktop, _ := hg.NewHistoryStore(filepath.Join(dir, "desktop.json"))
	s1 := hg.Series{ID: "s1", Title: "红果剧", EpisodeCount: 2}
	_, _ = desktop.ToggleFavorite(s1)
	_ = desktop.RecordProgress(s1, hg.Episode{ID: "e2", Index: 2, Duration: 95 * time.Second}, 40*time.Second)
	fromDesktop, _ := desktop.ExportBackup()

	var res BackupImportResult
	if code := call(t, c, "POST", "/api/v1/hongguo/backup", json.RawMessage(fromDesktop), &res); code != http.StatusOK || res.Added != 1 {
		t.Fatalf("import the desktop's file: HTTP %d %+v", code, res)
	}
	var detail Detail
	if code := call(t, c, "GET", "/api/v1/modes/hongguo/detail?id=s1", nil, &detail); code != http.StatusOK {
		t.Fatalf("detail: HTTP %d", code)
	}
	if !detail.Collected || detail.Card.Episode != 2 || detail.Card.ProgressSec != 40 {
		t.Fatalf("phone detail = 追剧 %v ep %d at %ds; want 追剧 at ep 2, 40s", detail.Collected, detail.Card.Episode, detail.Card.ProgressSec)
	}

	var fromPhone json.RawMessage
	if code := call(t, c, "GET", "/api/v1/hongguo/backup", nil, &fromPhone); code != http.StatusOK {
		t.Fatalf("export: HTTP %d", code)
	}
	other, _ := hg.NewHistoryStore(filepath.Join(dir, "other-desktop.json"))
	merged, err := other.ImportBackup(fromPhone)
	if err != nil || merged.Added != 1 {
		t.Fatalf("another desktop importing the phone's file = %+v, %v; want s1 added", merged, err)
	}
	if e, ok := other.Get("s1"); !ok || !e.Favorited || e.EpisodeIndex != 2 || e.Position != 40*time.Second {
		t.Fatalf("other desktop s1 = %+v; want 追剧 at ep 2, 40s", e)
	}

	var bad map[string]Error
	if code := call(t, c, "POST", "/api/v1/hongguo/backup", json.RawMessage(`{"channels":[]}`), &bad); code != http.StatusBadRequest {
		t.Fatalf("a live follows file: HTTP %d, want 400", code)
	}
}
