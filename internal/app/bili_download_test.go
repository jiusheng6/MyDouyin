package app

import (
	"context"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"douyin/internal/bili"
	"douyin/internal/media"
)

func TestBiliSinglePartQualityPickerAndTopDownloadsEntry(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dlRoot := t.TempDir()
	origDownloadsDir := downloadsDir
	downloadsDir = func() (string, error) { return dlRoot, nil }
	t.Cleanup(func() { downloadsDir = origDownloadsDir })

	var requestedQN atomic.Int32
	svc := &stubBiliService{
		detailFn: func(_ context.Context, bvid string) (bili.VideoDetail, error) {
			return bili.VideoDetail{
				Video: bili.Video{
					AID:      701,
					BVID:     bvid,
					CID:      7001,
					Title:    "画质选择单P样片",
					Duration: 90 * time.Second,
					Owner:    bili.Author{Name: "测试UP"},
				},
				Pages: []bili.Page{{CID: 7001, Index: 1, Part: "正片", Duration: 90 * time.Second}},
			}, nil
		},
		playURLFn: func(_ context.Context, bvid string, cid int64, qn int) (bili.Playback, error) {
			requestedQN.Store(int32(qn))
			return bili.Playback{
				BVID:         bvid,
				CID:          cid,
				Quality:      qn,
				QualityLabel: "720P",
				Duration:     90 * time.Second,
			}, nil
		},
	}

	a, tt, _ := newBiliTestApp(t, svc)
	a.loadDyDownloads()
	tt.SetSize(1440, 900)
	a.switchMode(modeBili)

	// Top-right 下载列表 button is always reachable: it opens the download
	// panel, whose 打开下载列表 opens the dialog.
	tt.Frame()
	if err := tt.Click("下载列表"); err != nil {
		t.Fatalf("click top-right 下载列表: %v", err)
	}
	tt.Frame()
	if !a.dl.floatOpen {
		t.Fatalf("expected top-right 下载列表 to open the download panel: %q", tt.Texts())
	}
	if err := tt.Click("打开下载列表"); err != nil {
		t.Fatalf("open downloads dialog: %v (texts %q)", err, tt.Texts())
	}
	tt.Frame()
	if !a.dl.open || a.dl.floatOpen {
		t.Fatal("expected 打开下载列表 to open downloadsDialog")
	}
	a.dl.open = false
	tt.Frame()

	// Open single-P video and open picker (as watch-page 下载 button does).
	a.biliOpenVideo(bili.Video{AID: 701, BVID: "BV1qnPicker1", CID: 7001, Title: "画质选择单P样片"})
	waitUntil(t, a, tt, "single-P detail loaded", func() bool {
		return a.bili.player != nil && a.bili.player.detailLoaded
	})
	a.biliOpenDownloadPicker(a.bili.player, biliDLSourcePages)
	tt.Frame()

	if !a.bili.dlPickerOpen || !tt.HasText("下载视频") || !tt.HasText("立即下载") {
		t.Fatalf("single-P picker missing expected UI: open=%v texts=%q", a.bili.dlPickerOpen, tt.Texts())
	}
	// Choose 720P quality and toggle sidecars.
	if err := tt.Click("720P"); err != nil {
		t.Fatalf("click 720P pill: %v", err)
	}
	if err := tt.Click("字幕与弹幕"); err != nil {
		t.Fatalf("toggle 字幕与弹幕: %v", err)
	}
	if err := tt.Click("保存封面"); err != nil {
		t.Fatalf("toggle 保存封面: %v", err)
	}
	tt.Frame()
	if !a.dl.saveDanmakuSub || !a.dl.saveCover {
		t.Fatalf("expected sidecar toggles enabled: dmsub=%v cover=%v", a.dl.saveDanmakuSub, a.dl.saveCover)
	}
	if got := biliGetPickerQN(a.bili); got != 64 {
		t.Fatalf("picker QN = %d, want 64", got)
	}
	if err := tt.Click("立即下载"); err != nil {
		t.Fatalf("click 立即下载: %v", err)
	}
	tt.Frame()

	j := a.dl.find(platformBili, "ugc:BV1qnPicker1:7001")
	if j == nil {
		t.Fatal("expected queued Bili download job after clicking 立即下载")
	}
	if j.quality != "64" {
		t.Fatalf("job.quality = %q, want 64", j.quality)
	}
	waitUntil(t, a, tt, "PlayURL called with QN 64", func() bool {
		return requestedQN.Load() == 64
	})
}

func TestDownloadedVideoInAppPlayLoadsLocalDanmakuAndSubtitles(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir := t.TempDir()
	videoPath := filepath.Join(dir, "离线番剧.mp4")
	if err := os.WriteFile(videoPath, []byte("fake-mp4-data"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Write adjacent .xml danmaku and .zh-CN.srt subtitle sidecars.
	writeDanmakuXMLSidecar(videoPath, 12345, []danmakuXMLEntry{
		{At: 3 * time.Second, Mode: 1, Color: 0xFF6699, CTime: 1700000000, ID: "9001", Text: "本地弹幕测试"},
		{At: 8 * time.Second, Mode: 5, Color: 0xFFFFFF, CTime: 1700000001, ID: "9002", Text: "高能预警"},
	})
	writeSRTSidecar(videoPath, "zh-CN", []subtitleSRTCue{
		{From: time.Second, To: 4 * time.Second, Text: "第一句本地字幕"},
		{From: 5 * time.Second, To: 9 * time.Second, Text: "第二句本地字幕"},
	})

	a, tt, _ := newBiliTestApp(t, &stubBiliService{})
	openedURL := ""
	a.openBiliStream = func(_ context.Context, rawURL string, _ media.StreamOptions, _ bool) (players, error) {
		openedURL = rawURL
		return players{}, nil
	}
	a.dl.jobs = append(a.dl.jobs, &dyDownloadJob{
		Platform:  platformBili,
		ID:        "ugc:BV1offline1:8001",
		BVID:      "BV1offline1",
		Title:     "离线番剧",
		Author:    "离线UP",
		Dst:       videoPath,
		Completed: true,
	})
	a.dl.open = true
	tt.SetSize(1280, 820)
	tt.Frame()

	if !tt.HasText("播放") {
		t.Fatalf("completed download missing 播放 button: %q", tt.Texts())
	}
	if err := tt.Click("播放"); err != nil {
		t.Fatalf("click 播放: %v", err)
	}
	waitUntil(t, a, tt, "local bili stream opened", func() bool {
		return openedURL != "" && a.bili != nil && a.bili.player != nil
	})
	if a.dl.open {
		t.Fatal("expected downloadsDialog closed after clicking 播放")
	}
	bp := a.bili.player
	if len(bp.danmaku) != 2 || bp.danmaku[0].Text != "本地弹幕测试" || bp.danmaku[1].Text != "高能预警" {
		t.Fatalf("expected 2 local danmaku loaded, got %+v", bp.danmaku)
	}
	if len(bp.subtitles) != 1 || bp.activeSubIdx != 0 || len(bp.subCues) != 2 || bp.subCues[0].Text != "第一句本地字幕" {
		t.Fatalf("expected local subtitle loaded and active, tracks=%+v active=%d cues=%+v", bp.subtitles, bp.activeSubIdx, bp.subCues)
	}
}
