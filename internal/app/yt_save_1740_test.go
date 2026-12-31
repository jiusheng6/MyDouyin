package app

import (
	"context"
	"errors"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/hub"
	"douyin/internal/media"
	"douyin/internal/yt"
)

func ytSaveEnv(t *testing.T, svc *stubYTPlaylists) (*app, *ui.Tester, func(string)) {
	t.Helper()
	a := newYT758App(t, svc)
	a.prepareYTSABR = func(_ context.Context, _ yt.Service, ws *yt.WatchSession) (string, []byte, error) {
		return ws.ServerABRURL, nil, nil
	}
	a.openYTStream = func(context.Context, string, media.StreamOptions, bool) (players, error) {
		return players{vp: &fakeHGVideoPlayer{dur: 120e9, volume: 1, speed: 1}}, nil
	}
	a.openHubLog()
	t.Cleanup(func() { _ = a.hub.Flush() })
	tt := newTester(a)
	tt.SetSize(1280, 820)
	a.switchMode(modeYouTube)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatalf("%s: %v in %q", label, err, tt.Texts())
		}
		tt.Frame()
	}
	return a, tt, click
}

// #1740: 收藏 on a watch page puts the video in the account's playlists or a
// new one, and 我的 then shows it there.
func TestYTSaveToPlaylist1740(t *testing.T) {
	t.Parallel()
	svc := &stubYTPlaylists{
		stubYTService: &stubYTService{hasSession: true},
		lists:         []yt.OwnPlaylist{{ID: yt.WatchLaterID, Title: "Watch later", Private: true}, {ID: "PLtrade", Title: "交易"}},
	}
	var holds []yt.Video
	svc.libraryFn = func(_ context.Context, bid, _ string) (yt.FeedPage, error) {
		svc.mu.Lock()
		defer svc.mu.Unlock()
		if bid == "VLPLtrade" {
			return yt.FeedPage{Items: slices.Clone(holds)}, nil
		}
		return yt.FeedPage{}, nil
	}
	a, tt, click := ytSaveEnv(t, svc)
	a.ytSelectRoot(ytRootMine)
	waitYTPost(t, a, tt, func() bool { return tt.HasText("交易") })
	click("交易") // loaded before the video is saved
	waitYTPost(t, a, tt, func() bool { return tt.HasText("这里还没有视频") })

	v := yt.Video{ID: "M7lc1UVf-VE", Title: "How CPUs work"}
	a.ytOpenVideo(v)
	waitYTPost(t, a, tt, func() bool { return tt.HasText("稍后观看") })
	click("收藏 收藏")
	waitYTPost(t, a, tt, func() bool { return tt.HasText("交易") })
	shot := func(name string) {
		if dir := os.Getenv("NOTE_SHOT"); dir != "" {
			tt.Advance(4 * time.Second)
			f, err := os.Create(filepath.Join(dir, name+".png"))
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			if err := png.Encode(f, tt.Image()); err != nil {
				t.Fatal(err)
			}
		}
	}
	s := &a.yt.player.save
	idle := func() bool { return len(s.busy) == 0 && !s.creating }

	svc.setErr = errors.New("没有网络")
	click("交易")
	waitYTPost(t, a, tt, idle)
	if s.saved() || !tt.HasText("收藏失败：没有网络") {
		t.Fatalf("a failed save: ticked %v, %q", s.saved(), tt.Texts())
	}
	svc.mu.Lock()
	svc.setErr, holds = nil, []yt.Video{v}
	svc.mu.Unlock()
	click("交易")
	waitYTPost(t, a, tt, idle)
	s.name = "学习"
	tt.Frame()
	click("新建")
	waitYTPost(t, a, tt, func() bool { return idle() && tt.HasText("学习") })
	shot("yt-save")
	svc.mu.Lock()
	want := []string{"PLtrade M7lc1UVf-VE true", "PLtrade M7lc1UVf-VE true", "new 学习 M7lc1UVf-VE true"}
	if !slices.Equal(svc.changes, want) {
		t.Fatalf("asked %q, want %q", svc.changes, want)
	}
	svc.mu.Unlock()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if s.open || a.yt.player == nil {
		t.Fatalf("Esc: dialog open %v, player %v, want only the dialog closed", s.open, a.yt.player != nil)
	}
	shot("yt-foot")

	a.ytSelectRoot(ytRootMine) // on 交易 still, with no press to load it anew
	waitYTPost(t, a, tt, func() bool { return tt.HasText("没有更多了") && tt.HasText("How CPUs work") })
	if !tt.HasText("学习") {
		t.Fatalf("我的 lacks the new playlist: %q", tt.Texts())
	}
}

// Signed out, 收藏 asks to sign in and 本地收藏 keeps the video here.
func TestYTSaveSignedOut1740(t *testing.T) {
	t.Parallel()
	a, tt, click := ytSaveEnv(t, &stubYTPlaylists{stubYTService: &stubYTService{}})
	a.ytOpenVideo(yt.Video{ID: "M7lc1UVf-VE", Title: "How CPUs work"})
	waitYTPost(t, a, tt, func() bool { return tt.HasText("稍后观看") })
	click("加入本地收藏")
	if bms := a.hub.Bookmarks(); len(bms) != 1 || bms[0].Source != hub.YouTube || bms[0].ID != "M7lc1UVf-VE" || bms[0].Title == "" {
		t.Fatalf("本地收藏 = %+v", bms)
	}
	click("收藏 收藏")
	if !a.yt.loginOpen || a.yt.player.save.open {
		t.Fatal("收藏 signed out did not ask to sign in")
	}
}
