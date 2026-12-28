package app

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"douyin/internal/hg"
	"douyin/internal/hub"
)

// #1688: in 我的追剧 a press on a card opens the drama's page, and a right
// click offers what the phone's long press does, in both layouts and in
// 最近观看 and 我的预约 too.
func TestHGTrackCardOpensDetailAndMenu1688(t *testing.T) {
	t.Parallel()
	for _, waterfall := range []bool{false, true} {
		t.Run(fmt.Sprintf("waterfall=%v", waterfall), func(t *testing.T) {
			t.Parallel()
			a, tt, _, _ := newHGPlayerTestEnv(t, &playerStubHGService{}, time.Minute)
			a.hub, _ = hub.OpenLog("")
			a.switchMode(modeHongguo)
			tt.Frame()
			h := a.hg
			s := hg.Series{ID: "m1", Title: "长夜将明", CoverURL: "https://img/m1.jpg", EpisodeCount: 30}
			a.hgSetFavorite(s, true)
			if err := h.hist.RecordProgress(s, hg.Episode{ID: "e4", Index: 4}, time.Minute); err != nil {
				t.Fatal(err)
			}
			h.trackRev++
			a.setHGTrackWaterfall(waterfall)
			track := func() {
				a.hgSelectRoot(hgRootTrack)
				tt.Frame()
			}
			menu := func(want ...string) {
				t.Helper()
				if err := tt.RightClick(s.Title); err != nil {
					t.Fatal(err)
				}
				if got := slices.DeleteFunc(slices.Clone(tt.Menu()), func(s string) bool { return s == "" || s == "-" }); !slices.Equal(got, want) {
					t.Fatalf("menu %q, want %q", got, want)
				}
			}
			choose := func(item string) {
				t.Helper()
				if err := tt.ChooseMenuItem(item); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
			}

			track()
			hgClick(t, tt, s.Title)
			if p := h.top(); p.kind != hgPageDetail || p.seriesID != s.ID || h.player != nil {
				t.Fatalf("a press on the card opened kind %v of %q, player %v", p.kind, p.seriesID, h.player != nil)
			}

			track()
			menu("继续播放", "查看详情", "取消追剧", "加入本地收藏", "下载封面")
			choose("加入本地收藏")
			if !a.isLocalBookmarked(hub.Hongguo, s.ID) {
				t.Fatal("加入本地收藏 did not bookmark the drama")
			}
			menu("继续播放", "查看详情", "取消追剧", "取消本地收藏", "下载封面")
			choose("取消追剧")
			if hgIsFavorited(h, s.ID) {
				t.Fatal("取消追剧 left the drama followed")
			}

			hgClick(t, tt, "最近观看 (1)")
			menu("继续播放", "查看详情", "加入追剧", "取消本地收藏", "下载封面", "删除记录")
			choose("继续播放")
			if h.player == nil || h.player.series.ID != s.ID {
				t.Fatal("继续播放 did not play the drama")
			}
			a.hgStopPlayer()
			track()
			hgClick(t, tt, "最近观看 (1)")
			menu("继续播放", "查看详情", "加入追剧", "取消本地收藏", "下载封面", "删除记录")
			choose("删除记录")
			if len(h.hist.Recent()) != 0 {
				t.Fatal("删除记录 kept the record")
			}

			s.ReleaseStatus, s.PublishAt = hg.ReleaseUpcoming, time.Now().Add(48*time.Hour)
			a.hgToggleReservation(s, "")
			tt.Frame()
			hgClick(t, tt, "我的预约 (1)")
			menu("查看详情", "加入追剧", "取消本地收藏", "下载封面", "取消预约")
			choose("取消预约")
			if a.hgLocalReserved(s.ID) {
				t.Fatal("取消预约 kept the reservation")
			}
		})
	}
}

func TestHGCardMenuEnglish1688(t *testing.T) {
	t.Parallel()
	for zh, want := range map[string]string{
		"立即播放": "Play now", "继续播放": "Resume", "查看详情": "View details", "加入追剧": "Add to My shows",
		"第8季 · 取消追剧": "Season 8 · Remove from My shows",
	} {
		if got := english(zh); got != want {
			t.Errorf("english(%q) = %q, want %q", zh, got, want)
		}
	}
}
