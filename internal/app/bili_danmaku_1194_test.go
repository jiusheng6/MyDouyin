package app

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"douyin/internal/bili"
)

// #1194: Bilibili danmaku flying over the player must preserve real Bilibili
// colors and pinned modes (mode 5 top-pinned, mode 4 bottom-pinned) instead of
// stripping them through dy.Danmaku.
func TestBiliDanmakuPreservesColorAndPinnedModes1194(t *testing.T) {
	t.Parallel()
	a, tt := newBiliPlayingApp(t, &stubBiliService{})
	bp := a.bili.player
	waitUntil(t, a, tt, "stream ready", func() bool { return bp.pl.vp != nil })

	fp := bp.pl.vp.(*fakeHGVideoPlayer)
	fp.mu.Lock()
	fp.pos = 10 * time.Second
	fp.playing = true
	fp.mu.Unlock()
	bp.paused = false
	bp.dmLoaded = true
	bp.dmLoading = false
	bp.dm = dmField{}
	bp.danmaku = []bili.Danmaku{
		{ID: 101, At: 9500 * time.Millisecond, Mode: 1, Color: 0xFB7299, Text: "粉色滚动弹幕"},
		{ID: 102, At: 9500 * time.Millisecond, Mode: 5, Color: 0xFFFF00, Text: "黄色顶部弹幕"},
		{ID: 103, At: 9500 * time.Millisecond, Mode: 4, Color: 0x00FF88, Text: "绿色底部弹幕"},
	}

	flying, _ := a.biliFly(bp, 1280, 720, 0, dmPointer{})
	if len(flying) != 3 {
		t.Fatalf("expected 3 flying danmaku, got %d: %+v", len(flying), flying)
	}
	byText := map[string]dmFlying{}
	for _, f := range flying {
		byText[f.d.Text] = f
	}
	scroll := byText["粉色滚动弹幕"]
	top := byText["黄色顶部弹幕"]
	bot := byText["绿色底部弹幕"]

	if scroll.bullet.Color != 0xFB7299 || dmEffectiveMode(scroll.bullet.Mode) != 0 {
		t.Fatalf("scroll bullet lost color/mode: %+v", scroll.bullet)
	}
	if top.bullet.Color != 0xFFFF00 || top.bullet.Mode != dmModeTop {
		t.Fatalf("top bullet lost color/mode: %+v", top.bullet)
	}
	if bot.bullet.Color != 0x00FF88 || bot.bullet.Mode != dmModeBottom {
		t.Fatalf("bottom bullet lost color/mode: %+v", bot.bullet)
	}
	if !(bot.y > top.y+200) {
		t.Fatalf("expected bottom-pinned y (%.1f) well below top-pinned y (%.1f)", bot.y, top.y)
	}
}

// #1194: When a video starts with unknown duration (0 -> only segment 1 loaded),
// discovering the real duration (> 6 minutes) from VideoDetail/PlayURL must
// automatically reload all segments so danmaku past 06:00 appear.
func TestBiliDanmakuReloadsExtraSegmentsWhenDurationGrows1194(t *testing.T) {
	t.Parallel()
	var (
		mu       sync.Mutex
		reqDurs  []time.Duration
	)
	svc := &stubBiliService{
		recommendFn: func(context.Context, int) ([]bili.Video, error) {
			// Card has CID populated but Duration == 0 (like History/Dynamic cards).
			return []bili.Video{{AID: 401, BVID: "BV1dm0000401", CID: 4001, Title: "长视频弹幕分段测试", Duration: 0}}, nil
		},
		detailFn: func(_ context.Context, bvid string) (bili.VideoDetail, error) {
			v := bili.Video{AID: 401, BVID: bvid, CID: 4001, Title: "长视频弹幕分段测试", Duration: 20 * time.Minute}
			return bili.VideoDetail{Video: v, Pages: []bili.Page{{CID: 4001, Index: 1, Part: "正片", Duration: 20 * time.Minute}}}, nil
		},
		playURLFn: func(_ context.Context, bvid string, cid int64, _ int) (bili.Playback, error) {
			return bili.Playback{BVID: bvid, CID: cid, Quality: 64, QualityLabel: "720P", URL: "https://cdn.example/long.mp4", Duration: 20 * time.Minute}, nil
		},
		danmakuFn: func(_ context.Context, _ int64, dur time.Duration) ([]bili.Danmaku, error) {
			mu.Lock()
			reqDurs = append(reqDurs, dur)
			mu.Unlock()
			out := []bili.Danmaku{{ID: 1, At: 30 * time.Second, Mode: 1, Color: 0xFFFFFF, Text: "首段弹幕"}}
			if dur >= 15*time.Minute {
				out = append(out, bili.Danmaku{ID: 2, At: 15 * time.Minute, Mode: 1, Color: 0xFB7299, Text: "十五分钟后弹幕"})
			}
			return out, nil
		},
	}

	a, tt, _ := newBiliTestApp(t, svc)
	a.switchMode(modeBili)
	tt.Frame()
	waitUntil(t, a, tt, "home loaded", func() bool { return a.bili.homeList(0).loaded })
	if err := tt.Click("长视频弹幕分段测试"); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, a, tt, "all segments loaded", func() bool {
		bp := a.bili.player
		return bp != nil && bp.dmLoaded && bp.dmLoadedSegs >= 4 && len(bp.danmaku) == 2
	})
	if got := a.bili.player.danmaku[1].Text; got != "十五分钟后弹幕" {
		t.Fatalf("expected late-segment danmaku, got %q", got)
	}
}

// #1194: A transient danmaku fetch error must not lock dmLoaded=true forever;
// the Danmaku drawer must show the error banner and allow retrying cleanly.
func TestBiliDanmakuErrorAllowsRetryInDrawer1194(t *testing.T) {
	t.Parallel()
	var (
		mu    sync.Mutex
		calls int
	)
	svc := &stubBiliService{
		danmakuFn: func(context.Context, int64, time.Duration) ([]bili.Danmaku, error) {
			mu.Lock()
			calls++
			n := calls
			mu.Unlock()
			if n == 1 {
				return nil, errors.New("触发B站访问风控（-352），请稍后重试")
			}
			return []bili.Danmaku{{ID: 77, At: 5 * time.Second, Mode: 1, Color: 0xFFFFFF, Text: "重试后弹幕恢复"}}, nil
		},
	}

	a, tt := newBiliPlayingApp(t, svc)
	bp := a.bili.player
	waitUntil(t, a, tt, "first danmaku failure recorded", func() bool { return !bp.dmLoading && bp.dmErr != "" })
	if bp.dmLoaded {
		t.Fatal("dmLoaded must remain false after a failed danmaku fetch")
	}
	bp.drawerOpen = true
	bp.drawerTab = biliDrawerTabDanmaku
	tt.Frame()
	if !tt.HasText("触发B站访问风控（-352），请稍后重试") {
		t.Fatalf("expected error banner in danmaku drawer, got %q", tt.Texts())
	}
	if err := tt.Click("重试"); err != nil {
		t.Fatalf("click 重试 in danmaku drawer: %v", err)
	}
	waitUntil(t, a, tt, "retry loaded danmaku", func() bool {
		return bp.dmLoaded && len(bp.danmaku) == 1 && tt.HasText("重试后弹幕恢复")
	})
}
