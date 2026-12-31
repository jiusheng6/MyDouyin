package app

import (
	"testing"
	"time"

	"douyin/internal/dy"
	"douyin/internal/hub"
)

func TestDouyinDoubleClickSettings(t *testing.T) {
	t.Parallel()
	a := settingsApp(t, `{}`)
	if a.douyinDoubleClick != doubleLike {
		t.Fatal("missing preference should keep double-click to like")
	}
	a.cur().grid = true
	tt := newTesterSized(a, 1280, 920)
	a.openModeSettings(modeDouyin)
	tt.Frame()
	clickScrolled(t, tt, "全屏")
	flushTestSettings(t, a)
	b := &app{}
	b.loadSettings(a.settingsFile)
	if b.douyinDoubleClick != doubleFullscreen {
		t.Fatal("fullscreen preference lost on restart")
	}
	data, err := a.settingsBackupJSON(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	to := settingsApp(t, `{}`)
	if _, err := to.restoreSettings(data); err != nil || to.douyinDoubleClick != doubleFullscreen {
		t.Fatalf("restore double-click preference: %v, %v", to.douyinDoubleClick, err)
	}
}

func TestDouyinDoubleClickLocalBookmarkSetting(t *testing.T) {
	t.Parallel()
	a := settingsApp(t, `{}`)
	a.cur().grid = true
	tt := newTesterSized(a, 1280, 920)
	a.openModeSettings(modeDouyin)
	tt.Frame()
	clickScrolled(t, tt, "加入本地收藏夹")
	flushTestSettings(t, a)
	b := &app{}
	b.loadSettings(a.settingsFile)
	if b.douyinDoubleClick != doubleLocalBookmark {
		t.Fatalf("local bookmark preference = %v, want %v", b.douyinDoubleClick, doubleLocalBookmark)
	}
}

func TestDouyinDoubleClickAddsLocalBookmark(t *testing.T) {
	a := newHubApp(t)
	s := a.pages[0].list[0]
	s.v = dy.Video{ID: "42", Author: "作者", Desc: "视频"}
	ready(t, s)
	defer s.vp.Close()
	a.douyinDoubleClick = doubleLocalBookmark
	tt := newTester(a)
	tt.Frame()
	double := func() {
		tt.ClickAt(600, 400)
		tt.ClickAt(600, 400)
		tt.Advance(time.Second)
	}
	double()
	if !a.hub.IsBookmarked(hub.Douyin, "42") {
		t.Fatal("double click did not add the video to 本地收藏")
	}
	if !s.v.Saved || s.v.Liked || a.paused || a.theater {
		t.Fatalf("saved=%v liked=%v paused=%v theater=%v", s.v.Saved, s.v.Liked, a.paused, a.theater)
	}
	if !tt.HasText("已加入本地收藏") {
		t.Fatalf("no toast: %q", tt.Texts())
	}
	double()
	if !a.hub.IsBookmarked(hub.Douyin, "42") || s.v.Liked || a.paused {
		t.Fatal("a second double click should keep the local bookmark and leave the video playing")
	}
	if !tt.HasText("已加入本地收藏") {
		t.Fatalf("no toast: %q", tt.Texts())
	}
	tt.ClickAt(600, 400)
	tt.Advance(doubleClickWait + 20*time.Millisecond)
	if !a.paused {
		t.Fatal("a single click did not pause")
	}
}

func TestDouyinDoubleClickActions(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name                               string
		action                             dyDoubleClick
		paused, late, wantPaused, wantFull bool
	}{
		{"fullscreen", doubleFullscreen, false, false, false, true},
		{"fullscreen paused", doubleFullscreen, true, false, true, true},
		{"late fullscreen", doubleFullscreen, false, true, false, true},
		{"pause once", doublePlayPause, false, false, true, false},
		{"late resume", doublePlayPause, true, true, false, false},
		{"none", doubleNone, false, false, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := stub("推荐", 1)
			s := p.list[0]
			s.v.ID = "42"
			ready(t, s)
			defer s.vp.Close()
			a := withRoots(&app{pages: []*page{p}, paused: tc.paused, douyinDoubleClick: tc.action})
			tt := newTester(a)
			tt.Frame()
			tt.ClickAt(600, 400)
			if tc.action == doubleNone && !a.paused {
				t.Fatal("single click should pause immediately")
			}
			if tc.late {
				tt.Advance(300 * time.Millisecond)
			}
			tt.ClickAt(600, 400)
			tt.Advance(time.Second)
			if a.paused != tc.wantPaused || a.theater != tc.wantFull || s.v.Liked || a.likeHeartSeq != 0 {
				t.Fatalf("paused=%v theater=%v liked=%v hearts=%d", a.paused, a.theater, s.v.Liked, a.likeHeartSeq)
			}
		})
	}
}
