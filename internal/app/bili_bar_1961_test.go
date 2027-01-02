package app

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/bili"
)

// biliCollectionApp plays episode at of a 合集 of n videos, each of parts 分 P,
// with the side panel shut.
func biliCollectionApp(t *testing.T, season *bili.Season, at, parts int) (*app, *ui.Tester) {
	t.Helper()
	svc := &stubBiliService{}
	a, tt := newBiliPlayingApp(t, svc)
	svc.detailFn = func(_ context.Context, bvid string) (bili.VideoDetail, error) {
		for _, ep := range season.Episodes {
			if ep.BVID != bvid {
				continue
			}
			d := bili.VideoDetail{Video: bili.Video{AID: ep.AID, BVID: bvid, CID: ep.CID, Title: ep.Title, Duration: time.Minute, PubDate: ep.PubDate}}
			for p := range parts {
				d.Pages = append(d.Pages, bili.Page{CID: ep.CID + int64(p), Index: p + 1, Part: fmt.Sprintf("彩蛋%d", p+1), Duration: time.Minute})
			}
			sn := *season // each answer is its own, in B 站's order
			sn.Episodes = slices.Clone(season.Episodes)
			d.Season = &sn
			return d, nil
		}
		return bili.VideoDetail{}, fmt.Errorf("no video %s", bvid)
	}
	ep := season.Episodes[at]
	a.biliOpenVideoInMain(bili.Video{BVID: ep.BVID, Title: ep.Title}, 0, nil, true)
	waitBiliEpisode(t, a, tt, ep.BVID)
	a.bili.player.drawerOpen = false
	tt.SetSize(1440, 900)
	tt.Frame()
	tt.Frame()
	return a, tt
}

func waitBiliEpisode(t *testing.T, a *app, tt *ui.Tester, bvid string) {
	t.Helper()
	waitUntil(t, a, tt, "playing "+bvid, func() bool {
		bp := a.bili.player
		return bp != nil && bp.video.BVID == bvid && bp.detailLoaded && bp.pl.vp != nil
	})
}

func biliTestSeason(n int) *bili.Season {
	sn := &bili.Season{ID: 7, Title: "跑跑合集"}
	for i := range n {
		sn.Episodes = append(sn.Episodes, bili.SeasonEpisode{
			AID: int64(1000 + i), BVID: fmt.Sprintf("BV1season%04d", i+1), CID: int64(5000 + 10*i), Title: fmt.Sprintf("合集第%d集", i+1), Duration: time.Minute,
		})
	}
	return sn
}

// #1961: with the side panel shut, the bar's 选集 lists the 合集 and the 分 P of
// the video playing and goes to the one picked. A video with neither has none.
func TestBiliBarEpisodes1961(t *testing.T) {
	t.Parallel()
	a, tt := newBiliPlayingApp(t, &stubBiliService{})
	a.bili.player.drawerOpen = false
	tt.SetSize(1440, 900)
	tt.Frame()
	if _, ok := tt.Access("选集列表"); ok {
		t.Fatal("选集 shows for a single video")
	}

	a, tt = biliCollectionApp(t, biliTestSeason(60), 35, 1)
	click(t, tt, "选集列表")
	tt.Frame()
	if !tt.HasText("合集 · 跑跑合集") || !tt.HasText("合集第36集") || tt.HasText("合集第1集") {
		t.Fatalf("选集 does not open at the video playing: %q", tt.Texts())
	}
	click(t, tt, "合集第38集")
	waitBiliEpisode(t, a, tt, "BV1season0038")
	if a.bili.player.epsOpen || a.bili.player.drawerOpen {
		t.Fatal("the menu or the side panel is open after a pick")
	}

	a, tt = biliCollectionApp(t, biliTestSeason(60), 35, 3)
	click(t, tt, "选集列表")
	tt.Frame()
	click(t, tt, "P3  彩蛋3")
	tt.Frame()
	if got := a.bili.player.partIdx; got != 2 {
		t.Fatalf("part %d plays, want P3", got+1)
	}
	tt.Move(10, 300) // off the button, for it to open again
	tt.Frame()
	click(t, tt, "选集列表")
	tt.Frame()
	click(t, tt, "选集：合集")
	tt.Advance(time.Second) // the menu grows to the longer list
	tt.Frame()
	click(t, tt, "合集第37集") // next to the one playing, where the list opens
	waitBiliEpisode(t, a, tt, "BV1season0037")
}

// 设置 → MyBili → 播放页底栏 hides, moves and resets the bar's items, keeps that
// over a restart, and leaves their shortcuts working.
func TestBiliBarSettings1961(t *testing.T) {
	t.Parallel()
	a, tt := biliCollectionApp(t, biliTestSeason(3), 0, 1)
	a.settingsFile = t.TempDir() + "/settings.json"
	x := func(label string) float32 {
		t.Helper()
		ai, ok := tt.Access(label)
		if !ok {
			t.Fatalf("%s is not on the bar", label)
		}
		return ai.Bounds.X
	}
	if x("选集列表") > x("连播") {
		t.Fatal("by default 选集 comes before 连播")
	}

	a.openModeSettings(modeBili)
	tt.Frame()
	clickScrolled(t, tt, "播放页底栏")
	tt.Frame()
	if clickScrolled(t, tt, "显示 左右分界"); len(a.biliBar.hidden) > 0 {
		t.Fatal("左右分界 was hidden: nothing would part the left from the right")
	}
	for _, label := range []string{"选集 下移", "显示 连播", "显示 清晰度", "显示 全屏", "显示 侧栏开关"} {
		clickScrolled(t, tt, label)
		tt.Frame()
	}
	clickScrolled(t, tt, "显示 连播")
	tt.Frame()
	a.settingsOpen = false
	tt.Frame()
	tt.Frame()
	if x("连播") > x("选集列表") {
		t.Fatal("选集 was moved after 连播")
	}
	for _, label := range []string{"清晰度：720P", "全屏"} {
		if _, ok := tt.Access(label); ok {
			t.Fatalf("%s still shows", label)
		}
	}
	tt.Key(0, ui.KeyX)
	tt.Frame()
	if !a.bili.player.drawerOpen {
		t.Fatal("X no longer opens the side panel with its button hidden")
	}

	flushTestSettings(t, a)
	next := &app{}
	next.loadSettings(a.settingsFile)
	if got := next.current(); !slices.Equal(got.HiddenBiliBar, []string{"quality", "full", "drawer"}) || slices.Index(got.BiliBarOrder, "episodes") != slices.Index(got.BiliBarOrder, "auto-next")+1 {
		t.Fatalf("after a restart: order %v hidden %v", got.BiliBarOrder, got.HiddenBiliBar)
	}

	a.openModeSettings(modeBili)
	tt.Frame()
	tt.Frame()
	clickScrolled(t, tt, "恢复默认")
	tt.Frame()
	if s := a.current(); s.BiliBarOrder != nil || s.HiddenBiliBar != nil {
		t.Fatalf("reset left %v %v", s.BiliBarOrder, s.HiddenBiliBar)
	}
}

// Whatever its width and order, the bar stays inside the picture and keeps
// 选集 from pushing 全屏 out.
func TestBiliBarFitsWithEpisodes1961(t *testing.T) {
	t.Parallel()
	a, tt := biliCollectionApp(t, biliTestSeason(5), 1, 2)
	a.bili.player.paused = true
	for _, custom := range []bool{false, true} {
		if custom {
			a.biliBar = biliBarCatalog.parse([]string{"full", "episodes", "gap", "volume"}, []string{"theater", "clock", "listen"})
		}
		for _, layout := range []string{"", "immersive"} {
			a.biliWatchLayout = layout
			for _, w := range []int{700, 820, 960, 1100, 1280, 1600, 1920} {
				tt.SetSize(w, 800)
				tt.Frame()
				tt.Frame()
				full, ok := tt.Access("全屏")
				eps, ok2 := tt.Access("选集列表")
				if !ok || !ok2 {
					t.Fatalf("custom %v, %q at %d: 全屏 %v 选集 %v", custom, layout, w, ok, ok2)
				}
				var names []string
				for _, ai := range tt.AccessAll() { // the bar's row
					if b := ai.Bounds; b.W > 0 && b.W < 300 && b.Y >= full.Bounds.Y-8 && b.Y+b.H <= full.Bounds.Y+full.Bounds.H+8 && ai.Name != "" {
						names = append(names, ai.Name)
						if b.X+b.W > float32(w)-8 {
							t.Errorf("custom %v, %q at %d: %s ends at %v", custom, layout, w, ai.Name, b.X+b.W)
						}
					}
				}
				if eps.Bounds.W < 40 || !slices.ContainsFunc(names, func(s string) bool { return strings.Contains(s, "音量") }) {
					t.Errorf("custom %v, %q at %d: 选集 is %v wide on a bar of %q", custom, layout, w, eps.Bounds.W, names)
				}
			}
		}
	}
}
