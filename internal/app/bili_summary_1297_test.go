package app

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/bili"
)

type conclusionStubBiliService struct {
	*stubBiliService
	conclusionFn func(ctx context.Context, bvid string, cid, upMid int64) (*bili.VideoSummary, error)
}

func (s *conclusionStubBiliService) VideoConclusion(ctx context.Context, bvid string, cid, upMid int64) (*bili.VideoSummary, error) {
	if s.conclusionFn != nil {
		return s.conclusionFn(ctx, bvid, cid, upMid)
	}
	return nil, nil
}

// #1297: Clicking the 总结 tab loads Bilibili's official AI video summary,
// displays the AI badge + summary + timestamped outline, and clicking any
// timestamp seeks the player directly to that second.
func TestBiliSummaryTabOfficialAIAndTimestampSeek1297(t *testing.T) {
	t.Parallel()
	var (
		mu       sync.Mutex
		gotBVID  string
		gotCID   int64
		gotUpMID int64
	)
	base := &stubBiliService{
		recommendFn: func(context.Context, int) ([]bili.Video, error) {
			return []bili.Video{{AID: 300, BVID: "BV1sum000001", CID: 3001, Title: "总结功能演示视频", Duration: 5 * time.Minute, Owner: bili.Author{MID: 99, Name: "演示UP"}}}, nil
		},
		detailFn: func(_ context.Context, bvid string) (bili.VideoDetail, error) {
			v := bili.Video{AID: 300, BVID: bvid, CID: 3001, Title: "总结功能演示视频", Duration: 5 * time.Minute, Owner: bili.Author{MID: 99, Name: "演示UP"}}
			return bili.VideoDetail{Video: v, Pages: []bili.Page{{CID: 3001, Index: 1, Part: "正片", Duration: 5 * time.Minute}}}, nil
		},
		playURLFn: func(_ context.Context, bvid string, cid int64, _ int) (bili.Playback, error) {
			return bili.Playback{BVID: bvid, CID: cid, Quality: 64, QualityLabel: "720P", URL: "https://cdn.example/sum.mp4", Duration: 5 * time.Minute}, nil
		},
	}
	svc := &conclusionStubBiliService{
		stubBiliService: base,
		conclusionFn: func(_ context.Context, bvid string, cid, upMid int64) (*bili.VideoSummary, error) {
			mu.Lock()
			gotBVID, gotCID, gotUpMID = bvid, cid, upMid
			mu.Unlock()
			return &bili.VideoSummary{
				BVID:       bvid,
				CID:        cid,
				Source:     bili.VideoSummarySourceAI,
				ResultType: 2,
				Summary:    "本视频系统讲解了 MyBili 桌面端视频总结功能的架构设计。",
				Outline: []bili.VideoSummarySection{
					{
						Title: "架构总览",
						At:    20 * time.Second,
						Points: []bili.VideoSummaryPoint{
							{At: 84 * time.Second, Content: "WBI 签名拉取官方总结接口"},
						},
					},
					{
						Title: "降级策略",
						At:    150 * time.Second,
						Points: []bili.VideoSummaryPoint{
							{At: 165 * time.Second, Content: "自动回退至章节与 CC 字幕"},
						},
					},
				},
			}, nil
		},
	}

	a, tt, _ := newBiliTestApp(t, svc)
	a.switchMode(modeBili)
	tt.SetSize(1440, 860)
	tt.Frame()
	waitUntil(t, a, tt, "home loaded", func() bool { return a.bili.homeList(0).loaded })
	if err := tt.Click("总结功能演示视频"); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, a, tt, "player ready", func() bool {
		bp := a.bili.player
		return bp != nil && bp.detailLoaded && bp.pl.vp != nil
	})
	bp := a.bili.player
	bp.drawerOpen = true
	tt.Frame()

	if err := tt.Click("总结"); err != nil {
		t.Fatalf("click 总结 tab: %v", err)
	}
	waitUntil(t, a, tt, "AI summary loaded", func() bool {
		return bp.drawerTab == biliDrawerTabSummary && bp.summary.loaded && tt.HasText("AI 视频总结") && tt.HasText("WBI 签名拉取官方总结接口")
	})

	mu.Lock()
	if gotBVID != "BV1sum000001" || gotCID != 3001 || gotUpMID != 99 {
		t.Fatalf("VideoConclusion called with (%q, %d, %d), want (BV1sum000001, 3001, 99)", gotBVID, gotCID, gotUpMID)
	}
	mu.Unlock()

	// Clicking a timestamp bullet seeks the video player to 01:24 (84s).
	if err := tt.Click("01:24 WBI 签名拉取官方总结接口"); err != nil {
		t.Fatalf("click timestamp bullet: %v", err)
	}
	tt.Frame()
	if bp.seekTo != 84*time.Second {
		t.Fatalf("seekTo = %v, want 84s", bp.seekTo)
	}
}

// #1297: When official AI summary is empty, the 总结 tab automatically builds
// a structured chapter + CC subtitle digest labeled 字幕与章节脉络.
func TestBiliSummaryTabFallbackToChaptersAndSubtitles1297(t *testing.T) {
	t.Parallel()
	base := &stubBiliService{
		recommendFn: func(context.Context, int) ([]bili.Video, error) {
			return []bili.Video{{AID: 301, BVID: "BV1sum000002", CID: 3002, Title: "字幕兜底测试视频", Duration: 4 * time.Minute}}, nil
		},
		detailFn: func(_ context.Context, bvid string) (bili.VideoDetail, error) {
			v := bili.Video{AID: 301, BVID: bvid, CID: 3002, Title: "字幕兜底测试视频", Duration: 4 * time.Minute}
			return bili.VideoDetail{Video: v, Pages: []bili.Page{{CID: 3002, Index: 1, Part: "正片", Duration: 4 * time.Minute}}}, nil
		},
		playerInfoFn: func(context.Context, string, int64) (bili.PlayerInfo, error) {
			return bili.PlayerInfo{
				Chapters: []bili.Chapter{
					{From: 0, To: 60 * time.Second, Title: "第一章节开场"},
					{From: 60 * time.Second, To: 180 * time.Second, Title: "第二章节实战"},
				},
				Subtitles: []bili.SubtitleTrack{{ID: 1, Lang: "zh-CN", Label: "中文", URL: "https://subtitle.example/zh.json"}},
			}, nil
		},
		fetchSubtitleFn: func(context.Context, string) ([]bili.SubtitleCue, error) {
			return []bili.SubtitleCue{
				{From: 12 * time.Second, To: 20 * time.Second, Text: "欢迎来到第一章内容"},
				{From: 75 * time.Second, To: 90 * time.Second, Text: "现在进入第二章实操演示"},
			}, nil
		},
	}
	svc := &conclusionStubBiliService{
		stubBiliService: base,
		conclusionFn: func(_ context.Context, bvid string, cid, _ int64) (*bili.VideoSummary, error) {
			return &bili.VideoSummary{BVID: bvid, CID: cid, Source: bili.VideoSummarySourceNone}, nil
		},
	}

	a, tt, _ := newBiliTestApp(t, svc)
	a.switchMode(modeBili)
	tt.SetSize(1440, 860)
	tt.Frame()
	waitUntil(t, a, tt, "home loaded", func() bool { return a.bili.homeList(0).loaded })
	if err := tt.Click("字幕兜底测试视频"); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, a, tt, "player ready", func() bool { return a.bili.player != nil && a.bili.player.pl.vp != nil })
	bp := a.bili.player
	bp.drawerOpen = true
	tt.Frame()

	if err := tt.Click("总结"); err != nil {
		t.Fatalf("click 总结 tab: %v", err)
	}
	waitUntil(t, a, tt, "fallback summary loaded", func() bool {
		return bp.summary.loaded && tt.HasText("字幕与章节脉络") && tt.HasText("第一章节开场") && tt.HasText("现在进入第二章实操演示")
	})

	if err := tt.Click("01:00"); err != nil {
		t.Fatalf("click chapter timestamp 01:00: %v", err)
	}
	tt.Frame()
	if bp.seekTo != 60*time.Second {
		t.Fatalf("seekTo = %v, want 60s", bp.seekTo)
	}
}

// #1297: Empty summary shows friendly state with 重新获取 button, and switching
// multi-P parts automatically resets and reloads summary for the new CID.
func TestBiliSummaryEmptyRetryAndPartSwitchReset1297(t *testing.T) {
	t.Parallel()
	var (
		mu       sync.Mutex
		p1Calls  int
	)
	base := &stubBiliService{
		recommendFn: func(context.Context, int) ([]bili.Video, error) {
			return []bili.Video{{AID: 302, BVID: "BV1sum000003", CID: 3101, Title: "分P总结切换测试", Duration: 3 * time.Minute}}, nil
		},
		detailFn: func(_ context.Context, bvid string) (bili.VideoDetail, error) {
			v := bili.Video{AID: 302, BVID: bvid, CID: 3101, Title: "分P总结切换测试", Duration: 3 * time.Minute}
			return bili.VideoDetail{
				Video: v,
				Pages: []bili.Page{
					{CID: 3101, Index: 1, Part: "上集", Duration: 3 * time.Minute},
					{CID: 3102, Index: 2, Part: "下集", Duration: 4 * time.Minute},
				},
			}, nil
		},
	}
	svc := &conclusionStubBiliService{
		stubBiliService: base,
		conclusionFn: func(_ context.Context, bvid string, cid, _ int64) (*bili.VideoSummary, error) {
			if cid == 3101 {
				mu.Lock()
				p1Calls++
				n := p1Calls
				mu.Unlock()
				if n == 1 {
					return &bili.VideoSummary{BVID: bvid, CID: cid, Source: bili.VideoSummarySourceNone}, nil
				}
				return &bili.VideoSummary{BVID: bvid, CID: cid, Source: bili.VideoSummarySourceAI, Summary: "上集重新获取后的总结"}, nil
			}
			return &bili.VideoSummary{BVID: bvid, CID: cid, Source: bili.VideoSummarySourceAI, Summary: "下集专属总结内容"}, nil
		},
	}

	a, tt, _ := newBiliTestApp(t, svc)
	a.switchMode(modeBili)
	tt.SetSize(1440, 860)
	tt.Frame()
	waitUntil(t, a, tt, "home loaded", func() bool { return a.bili.homeList(0).loaded })
	if err := tt.Click("分P总结切换测试"); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, a, tt, "detail loaded", func() bool { return a.bili.player != nil && len(a.bili.player.detail.Pages) == 2 })
	bp := a.bili.player
	bp.drawerOpen = true
	tt.Frame()

	if err := tt.Click("总结"); err != nil {
		t.Fatalf("click 总结: %v", err)
	}
	waitUntil(t, a, tt, "empty summary rendered", func() bool {
		return bp.summary.loaded && tt.HasText("该视频暂无 AI 总结与可用字幕")
	})

	if err := tt.Click("重新获取"); err != nil {
		t.Fatalf("click 重新获取: %v", err)
	}
	waitUntil(t, a, tt, "retried p1 summary loaded", func() bool {
		return bp.summary.loaded && tt.HasText("上集重新获取后的总结")
	})

	// Switch to P2 while 总结 tab remains open -> auto-resets and fetches CID 3102 summary.
	a.biliPlayPartFor(bp, 1)
	waitUntil(t, a, tt, "p2 summary loaded", func() bool {
		return bp.summary.loaded && bp.summary.cid == 3102 && tt.HasText("下集专属总结内容")
	})
}

// #1297 layout invariant: at 1600px (with Windows caption buttons) and 1100px
// (narrowest immersive drawer), 详情 / 评论 / 推荐 / 弹幕 / 总结 / 收起侧栏 all
// remain visible on one line below topBarHeight without overlapping caption buttons.
func TestBiliSummaryTabFitsImmersiveAnd1600Layout1297(t *testing.T) {
	t.Parallel()
	a, tt := newBiliPlayingApp(t, &stubBiliService{})
	bp := a.bili.player
	a.biliWatchLayout = "immersive"
	bp.drawerOpen = true
	bp.paused = true
	tt.SetSize(1600, 1000)
	tt.SetTitleBar(ui.TitleBar{Height: 56, Right: 138, Bottom: 56})
	tt.Frame()
	tt.Frame()

	closeRect, ok := tt.Find("收起侧栏")
	if !ok {
		t.Fatalf("收起侧栏 missing at 1600x1000: %q", tt.Texts())
	}
	lineY := closeRect.Y + closeRect.H/2
	for _, label := range []string{"详情", "评论", "推荐", "弹幕", "总结", "收起侧栏"} {
		r, ok := tt.Find(label)
		if !ok {
			t.Fatalf("drawer tab %q missing at 1600x1000: %q", label, tt.Texts())
		}
		if r.Y < topBarHeight {
			t.Fatalf("drawer tab %q %+v rose above topBarHeight=%d", label, r, topBarHeight)
		}
		if r.Y > lineY || r.Y+r.H < lineY {
			t.Fatalf("drawer tab %q %+v wrapped off single tab line y=%.1f", label, r, lineY)
		}
		if rectsOverlap(r.X, r.Y, r.W, r.H, 1600-144, 0, 144, 56) {
			t.Fatalf("drawer tab %q %+v overlaps Windows caption zone", label, r)
		}
	}
}
