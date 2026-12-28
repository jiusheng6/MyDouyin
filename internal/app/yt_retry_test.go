package app

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"douyin/internal/media"
	"douyin/internal/yt"
)

func ytPendingWatch(_ context.Context, id string) (*yt.WatchSession, error) {
	return &yt.WatchSession{VideoID: id, DetailPending: true, ServerABRURL: "https://example.test/sabr",
		UstreamerConfig: []byte("cfg"), Formats: ytFormats4K,
		Detail: yt.VideoDetail{Video: yt.Video{ID: id, Title: "Astra", DurationSec: 129}}}, nil
}

func ytWatchApp(t *testing.T) (*app, *stubYTService, *biliOpenedPlayers) {
	t.Helper()
	a, opened := ytAV1App(t, false, func(fp *fakeHGVideoPlayer) (players, error) { return players{vp: fp}, nil })
	svc := a.yt.svc.(*stubYTService)
	svc.watchFn = ytPendingWatch
	svc.commentsFn = func(context.Context, string) (yt.CommentPage, error) {
		return yt.CommentPage{TotalText: "1", Items: []yt.Comment{{ID: "c1", Author: "Bob", Text: "第一条评论"}}}, nil
	}
	return a, svc, opened
}

var ytFullDetail = yt.VideoDetail{Video: yt.Video{ID: "DqJv5m-Tr6s"}, CommentsToken: "tok",
	Related: []yt.Video{{ID: "LXb3EKWsInQ", Title: "下一个视频"}}}

// Comments and related videos that fail to load say so and load on 重试;
// one failure alone is asked again without a word.
func TestYTDetailFailureOffersRetry(t *testing.T) {
	t.Parallel()
	a, svc, _ := ytWatchApp(t)
	var asks atomic.Int32
	var works atomic.Bool
	svc.watchDetailFn = func(context.Context, string, string, bool) (yt.VideoDetail, error) {
		asks.Add(1)
		if !works.Load() {
			return yt.VideoDetail{}, errors.New("next HTTP 503")
		}
		return ytFullDetail, nil
	}
	tt := newTester(a)
	a.ytOpenVideo(yt.Video{ID: "DqJv5m-Tr6s"})
	yp := a.yt.player
	yp.drawerOpen, yp.drawerTab = true, ytDrawerTabComments
	waitYTPost(t, a, tt, func() bool { return yp.details.err != "" })
	if n := asks.Load(); n != 2 {
		t.Fatalf("asked %d times before giving up, want 2", n)
	}
	for _, tab := range []int{ytDrawerTabRelated, ytDrawerTabComments} {
		yp.drawerTab = tab
		tt.Frame()
		if !tt.HasText("载入失败：next HTTP 503") || tt.HasText("暂无评论") || tt.HasText("暂无相关推荐") {
			t.Fatalf("tab %d: %q", tab, tt.Texts())
		}
	}
	works.Store(true)
	if err := tt.Click("重试"); err != nil {
		t.Fatal(err)
	}
	waitYTPost(t, a, tt, func() bool { return tt.HasText("第一条评论") })
	yp.drawerTab = ytDrawerTabRelated
	tt.Frame()
	if !tt.HasText("下一个视频") {
		t.Fatalf("no related videos after 重试: %q", tt.Texts())
	}
}

// Opened again, as another quality or a stalled stream has it, a video keeps
// its related videos and comments even when they cannot be had anew.
func TestYTReopenKeepsDetail(t *testing.T) {
	t.Parallel()
	a, svc, opened := ytWatchApp(t)
	var asks atomic.Int32
	svc.watchDetailFn = func(context.Context, string, string, bool) (yt.VideoDetail, error) {
		if asks.Add(1) > 1 {
			return yt.VideoDetail{}, errors.New("offline")
		}
		return ytFullDetail, nil
	}
	tt := newTester(a)
	a.ytOpenVideo(yt.Video{ID: "DqJv5m-Tr6s"})
	yp := a.yt.player
	waitYTPost(t, a, tt, func() bool { return len(yp.comments.items) == 1 && yp.pl.vp != nil })
	a.ytSetQuality(720)
	waitYTPost(t, a, tt, func() bool { return opened.len() == 2 && yp.pl.vp != nil && yp.details.err != "" })
	if len(yp.detail.Related) != 1 || len(yp.comments.items) != 1 {
		t.Fatalf("reopened with %d related videos and %d comments", len(yp.detail.Related), len(yp.comments.items))
	}
}

// The comments and related videos on their way when the display turns down
// HDR arrive all the same.
func TestYTDetailOutlivesSDRRetry(t *testing.T) {
	t.Parallel()
	a, svc, _ := ytWatchApp(t)
	release := make(chan struct{})
	svc.watchDetailFn = func(ctx context.Context, _, _ string, _ bool) (yt.VideoDetail, error) {
		select {
		case <-release:
			return ytFullDetail, nil
		case <-ctx.Done():
			return yt.VideoDetail{}, ctx.Err()
		}
	}
	var opens atomic.Int32
	a.openYTStream = func(context.Context, string, media.StreamOptions, bool) (players, error) {
		if opens.Add(1) == 1 {
			return players{}, media.ErrNoCompatibleDisplayVideo
		}
		return players{vp: &fakeHGVideoPlayer{dur: time.Minute}}, nil
	}
	tt := newTester(a)
	a.ytOpenVideo(yt.Video{ID: "DqJv5m-Tr6s"})
	yp := a.yt.player
	waitYTPost(t, a, tt, func() bool { return opens.Load() == 2 && yp.pl.vp != nil })
	close(release)
	waitYTPost(t, a, tt, func() bool { return len(yp.detail.Related) == 1 && len(yp.comments.items) == 1 })
}

// Comments asked for anew while the first load is under way still arrive.
func TestYTCommentsResetWhileLoading(t *testing.T) {
	t.Parallel()
	a, svc, _ := ytWatchApp(t)
	first := make(chan struct{})
	t.Cleanup(func() { close(first) })
	var asks atomic.Int32
	svc.watchDetailFn = func(context.Context, string, string, bool) (yt.VideoDetail, error) { return ytFullDetail, nil }
	svc.commentsFn = func(context.Context, string) (yt.CommentPage, error) {
		if asks.Add(1) == 1 {
			<-first
		}
		return yt.CommentPage{Items: []yt.Comment{{ID: "c1", Text: "第一条评论"}}}, nil
	}
	tt := newTester(a)
	a.ytOpenVideo(yt.Video{ID: "DqJv5m-Tr6s"})
	yp := a.yt.player
	waitYTPost(t, a, tt, func() bool { return asks.Load() == 1 })
	a.ytLoadComments(yp, true)
	waitYTPost(t, a, tt, func() bool { return len(yp.comments.items) == 1 })
}

// A video that stands still shows the spinner, then 重新加载, which opens it
// again; one that plays, or is paused, shows neither.
func TestYTStandingStillOffersReload(t *testing.T) {
	t.Parallel()
	a, _, opened := ytWatchApp(t)
	tt := newTester(a)
	a.ytOpenVideo(yt.Video{ID: "DqJv5m-Tr6s"})
	yp := a.yt.player
	waitYTPost(t, a, tt, func() bool { return yp.pl.vp != nil })
	fp := opened.at(0)
	has := func(label string) bool { _, ok := tt.Find(label); return ok }
	for range 12 {
		fp.mu.Lock()
		fp.pos += time.Second
		fp.mu.Unlock()
		tt.Advance(time.Second)
	}
	if has("正在缓冲") || has("重新加载") {
		t.Fatal("a playing video shows the stall overlay")
	}
	tt.Advance(ytStallSpinner + 500*time.Millisecond)
	if !has("正在缓冲") || has("重新加载") {
		t.Fatal("want only the spinner at first")
	}
	tt.Advance(ytStallOffer)
	if !has("重新加载") {
		t.Fatal("no 重新加载 on a video that stands still")
	}
	a.ytTogglePlay()
	tt.Advance(time.Second)
	if has("重新加载") {
		t.Fatal("a paused video offers 重新加载")
	}
	a.ytTogglePlay()
	tt.Frame()
	tt.Advance(ytStallOffer + time.Second)
	at := yp.at()
	if err := tt.Click("重新加载"); err != nil {
		t.Fatal(err)
	}
	waitYTPost(t, a, tt, func() bool { return opened.len() == 2 && yp.pl.vp != nil })
	if yp.resume != at || at == 0 {
		t.Fatalf("opened again at %v, want %v", yp.resume, at)
	}
}
