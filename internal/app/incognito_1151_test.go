package app

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"douyin/internal/bili"
	"douyin/internal/dy"
	"douyin/internal/hg"
	"douyin/internal/hub"
	"douyin/internal/tvbox"
)

func TestIncognitoRestoresPendingDouyinWatchesOnce(t *testing.T) {
	file := filepath.Join(t.TempDir(), "settings.json")
	launch := func(private bool) *app {
		a := &app{settingsFile: file, incognito: private, me: dy.User{ID: "me"}, signedIn: true}
		a.sendWatched = func(string, string, int) error { return nil }
		a.resumeWatched(a.me.ID)
		t.Cleanup(func() {
			if a.watchTimer != nil {
				a.watchTimer.Stop()
			}
		})
		return a
	}
	a := launch(false)
	a.markWatched(dy.Video{ID: "A", AuthorUID: "u", AwemeType: 68})
	a.incognito = true
	a.applyIncognito()
	a.keepWatched()
	b := launch(true)
	b.markWatched(dy.Video{ID: "private"})
	if len(b.watched) != 0 || b.watchTimer != nil {
		t.Fatal("restored a queue during private browsing")
	}
	b.incognito = false
	b.applyIncognito()
	b.markWatched(dy.Video{ID: "B"})
	b.applyIncognito()
	b.keepWatched()
	c := launch(false)
	if len(c.watched) != 2 || c.watched[0].ID != "A" || c.watched[0].AwemeType != 68 || c.watched[1].ID != "B" {
		t.Fatalf("pending watches after relaunch = %+v", c.watched)
	}
}

func TestIncognitoHidesCachedHongguoHistory(t *testing.T) {
	a, tt := newHGTestApp(t, &stubHGService{})
	a.switchMode(modeHongguo)
	s := hg.Series{ID: "123", Title: "旧观看记录", EpisodeCount: 3}
	if err := a.hg.hist.RecordProgress(s, hg.Episode{ID: "e1", Index: 1}, 15*time.Second); err != nil {
		t.Fatal(err)
	}
	a.hgSelectRoot(hgRootTrack)
	a.hg.trackTab, a.hg.trackPicked = 1, true
	for _, private := range []bool{false, true, false} {
		a.incognito = private
		a.applyIncognito()
		tt.Frame()
		visible := !private
		if tt.HasText("最近观看 (1)") != visible || tt.HasText(s.Title) != visible ||
			(len(a.hg.trackCache.recentGroups[0]) > 0) != visible || (len(a.hgTrackOrbitCards(a.hg)) > 0) != visible {
			t.Fatalf("private=%v, recent groups=%d, texts=%q", private, len(a.hg.trackCache.recentGroups[0]), tt.Texts())
		}
	}
}

func TestIncognitoHidesTVContinueWatching(t *testing.T) {
	a, tt, _ := newTVTestApp(t, newFakeTVService())
	a.switchMode(modeTVBox)
	h := tvbox.HistoryEntry{SiteKey: "alist", VodID: "v1", Title: "旧影片", Position: 5 * time.Minute, Duration: time.Hour}
	if err := a.tv.store.SaveHistory(h); err != nil {
		t.Fatal(err)
	}
	a.tvSelectRoot(tvRootMine)
	for _, private := range []bool{false, true, false} {
		a.incognito = private
		a.applyIncognito()
		tt.Frame()
		if tt.HasText(h.Title) == private || tt.HasText("继续观看 "+h.Title) == private {
			t.Fatalf("private=%v, texts=%q", private, tt.Texts())
		}
	}
}

// 无痕模式 on the desktop (#1151): saved on, the timeline neither records a
// play nor lists the old one; switched off in 设置, both come back.
func TestIncognitoPausesTheDesktopTimeline(t *testing.T) {
	a := settingsApp(t, `{"incognito":true}`)
	a.openHubLog()
	old := hub.Item{Source: hub.Bili, ID: "BV1old", Title: "旧记录"}
	a.hub.SetPaused(false)
	a.hub.Record(old)
	a.hub.SetPaused(a.incognito)

	a.recordItem(hub.Item{Source: hub.Bili, ID: "BV1new", Title: "无痕时看的"})
	if got := a.hub.Recent(0); len(got) != 0 {
		t.Fatalf("timeline while incognito = %+v", got)
	}
	if !a.current().Incognito {
		t.Fatal("incognito is not saved")
	}

	a.incognito = false
	a.applyIncognito()
	if got := a.hub.Recent(0); len(got) != 1 || got[0].ID != old.ID {
		t.Fatalf("timeline after incognito = %+v, want only %s", got, old.ID)
	}
	a.recordItem(hub.Item{Source: hub.Bili, ID: "BV1after", Title: "关掉后看的"})
	if got := a.hub.Recent(0); len(got) != 2 {
		t.Fatalf("timeline records again after incognito: %+v", got)
	}
}

func TestIncognitoStopsSiteHistoryAndReporting(t *testing.T) {
	a := newHubApp(t)
	t.Cleanup(func() { _ = a.hub.Flush() })
	reports := make(chan bili.WatchProgress, 2)
	a.bili = &biliApp{signedIn: true, svc: &stubBiliService{
		reportProgFn: func(_ context.Context, w bili.WatchProgress) error {
			reports <- w
			return nil
		},
	}}
	bp := &biliPlayer{video: bili.Video{AID: 1, CID: 2, BVID: "BVold", Duration: time.Minute}}
	a.signedIn = true
	a.sendWatched = func(string, string, int) error { return nil }
	a.incognito = true
	a.applyIncognito()
	a.biliReportProgress(bp, 15*time.Second, true)
	a.markWatched(dy.Video{ID: "private"})
	if len(a.watched) != 0 || a.watchTimer != nil || bp.lastReportSec != 0 || bp.lastHubSec != 0 {
		t.Fatal("incognito playback queued a watch or advanced a Bili checkpoint")
	}
	a.incognito = false
	a.applyIncognito()
	if got := a.hub.Recent(0); len(got) != 0 {
		t.Fatalf("private plays resurfaced: %+v", got)
	}
	a.biliReportProgress(bp, 25*time.Second, true)
	select {
	case w := <-reports:
		if w.Progress != 25*time.Second {
			t.Fatalf("reported private progress: %+v", w)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Bili reporting did not resume")
	}
	a.markWatched(dy.Video{ID: "after"})
	if a.watchTimer != nil {
		a.watchTimer.Stop()
	}
	if len(a.watched) != 1 || a.watched[0].ID != "after" {
		t.Fatalf("watched after incognito: %+v", a.watched)
	}
}

func TestIncognitoHongguoKeepsResumeThroughPlayback(t *testing.T) {
	dur := 90 * time.Second
	svc := &playerStubHGService{resolveFn: func(_ context.Context, id string) (hg.Playback, error) {
		return hg.Playback{EpisodeID: id, Duration: dur, ExpiresAt: time.Now().Add(time.Hour),
			Streams: []hg.Stream{{Definition: "720p", Codec: "h264", URL: "https://cdn.example/" + id + ".mp4", Height: 720}}}, nil
	}}
	a, tt, _, _ := newHGPlayerTestEnv(t, svc, dur)
	a.openHubLog()
	a.switchMode(modeHongguo)
	series := hg.Series{ID: "s1", Title: "测试剧", EpisodeCount: 2}
	eps := []hg.Episode{{ID: "e1", Index: 1, Duration: dur}, {ID: "e2", Index: 2, Duration: dur}}
	if err := a.hg.hist.RecordProgress(series, eps[1], 42*time.Second); err != nil {
		t.Fatal(err)
	}
	before, _ := a.hg.hist.Get(series.ID)
	a.incognito = true
	a.applyIncognito()
	a.hgOpenPlayer(series, eps, 0)
	tt.Frame()
	waitUntil(t, a, tt, "playing earlier episode", func() bool {
		return a.hg.player != nil && a.hg.player.pl.vp != nil && !a.hg.player.loading
	})
	hp := a.hg.player
	hp.pl.vp.(*fakeHGVideoPlayer).setPos(30 * time.Second)
	a.hgCheckpoint(true)
	a.hgFinish(hp, dur, dur)
	a.hgStopPlayer()
	a.incognito = false
	a.applyIncognito()
	after, ok := a.hg.hist.Get(series.ID)
	if !ok || after.EpisodeIndex != 2 || after.Position != 42*time.Second || !after.RewoundAt.IsZero() ||
		!after.UpdatedAt.Equal(before.UpdatedAt) || len(a.hub.Recent(0)) != 0 {
		t.Fatalf("private playback changed the old resume: %+v", after)
	}
}
