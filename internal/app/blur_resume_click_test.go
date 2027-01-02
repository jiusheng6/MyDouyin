package app

import (
	"context"
	"testing"
	"time"

	"douyin/internal/bili"
	"douyin/internal/dy"
)

// #510: with 切走窗口时 = 自动暂停, clicking an unfocused video surface or
// play/pause button must resume playback cleanly instead of resuming on focus
// and immediately pausing on the same click's pointer release.
func TestBlurPauseClickToResumeShortVideo(t *testing.T) {
	t.Parallel()
	const x, y = 600, 400

	for _, ordering := range []string{"focus_then_press", "press_then_focus", "press_hold_then_release"} {
		t.Run(ordering, func(t *testing.T) {
			t.Parallel()
			p := stub("推荐", 2)
			p.list[0].v.ID = "v1"
			p.list[0].v.Likes = 5
			ready(t, p.list[0])
			t.Cleanup(func() { p.list[0].vp.Close() })

			a := withRoots(&app{pages: []*page{p}, blurAction: blurPause, posted: make(chan func(), 16)})
			tt := newTester(a)
			a.now = tt.Now
			tt.Frame()

			a.leftApp()
			if !a.paused {
				t.Fatal("leftApp did not pause playback")
			}

			switch ordering {
			case "focus_then_press":
				a.cameBack()
				tt.Advance(5 * time.Millisecond)
				tt.Press(x, y)
				tt.Advance(20 * time.Millisecond)
				tt.Release(x, y)
			case "press_then_focus":
				tt.Press(x, y)
				tt.Advance(5 * time.Millisecond)
				a.cameBack()
				tt.Advance(20 * time.Millisecond)
				tt.Release(x, y)
			case "press_hold_then_release":
				a.cameBack()
				tt.Advance(5 * time.Millisecond)
				tt.Press(x, y)
				tt.Advance(300 * time.Millisecond) // held longer than activation window
				tt.Release(x, y)
			}

			tt.Advance(doubleClickWait + 50*time.Millisecond)
			if a.paused {
				t.Fatalf("%s: activating click paused playback after cameBack resumed it", ordering)
			}

			// An immediate second click at another spot on the video must pause normally.
			tt.ClickAt(x+40, y+40)
			tt.Advance(doubleClickWait + 50*time.Millisecond)
			if !a.paused {
				t.Fatalf("%s: second click after activating click did not pause", ordering)
			}
		})
	}
}

func TestBlurPauseDoubleClickShortVideoLikesAndStaysPlaying(t *testing.T) {
	t.Parallel()
	const x, y = 600, 400

	for _, ordering := range []string{"focus_then_press", "press_then_focus"} {
		t.Run(ordering, func(t *testing.T) {
			t.Parallel()
			p := stub("推荐", 1)
			p.list[0].v.ID = "v-like"
			p.list[0].v.Likes = 10
			ready(t, p.list[0])
			t.Cleanup(func() { p.list[0].vp.Close() })

			sent := make(chan bool, 2)
			a := withRoots(&app{
				pages:      []*page{p},
				blurAction: blurPause,
				signedIn:   true,
				posted:     make(chan func(), 16),
				setLiked: func(_ string, on bool) error {
					sent <- on
					return nil
				},
			})
			tt := newTester(a)
			a.now = tt.Now
			tt.Frame()

			a.leftApp()
			if !a.paused {
				t.Fatal("leftApp did not pause playback")
			}

			if ordering == "focus_then_press" {
				a.cameBack()
				tt.Press(x, y)
				tt.Release(x, y)
			} else {
				tt.Press(x, y)
				a.cameBack()
				tt.Release(x, y)
			}
			tt.Advance(80 * time.Millisecond)
			tt.ClickAt(x, y)
			tt.Advance(doubleClickWait + 50*time.Millisecond)
			waitFor(t, a, tt, func() bool { return !p.list[0].liking })

			if a.paused {
				t.Fatalf("%s: double-click on unfocused video left it paused", ordering)
			}
			if !p.list[0].v.Liked || p.list[0].v.Likes != 11 || len(sent) != 1 || !<-sent {
				t.Fatalf("%s: double-click did not like video: liked=%v likes=%d sent=%d",
					ordering, p.list[0].v.Liked, p.list[0].v.Likes, len(sent))
			}
		})
	}
}

func TestBlurPauseDouyinLiveClickToResume(t *testing.T) {
	t.Parallel()
	const x, y = 600, 400

	for _, ordering := range []string{"focus_then_press", "press_then_focus"} {
		t.Run(ordering, func(t *testing.T) {
			t.Parallel()
			p := stub("推荐", 1)
			p.list[0].v.Live = &dy.Live{RoomID: "room-1", Viewers: "100"}
			p.list[0].liveEntry = liveEntered // a click pauses it; on its preview one goes in (#1967)
			ready(t, p.list[0])
			t.Cleanup(func() { p.list[0].vp.Close() })

			a := withRoots(&app{pages: []*page{p}, blurAction: blurPause})
			tt := newTester(a)
			a.now = tt.Now
			tt.Frame()

			a.leftApp()
			if !a.paused {
				t.Fatal("leftApp did not pause live stream")
			}

			if ordering == "focus_then_press" {
				a.cameBack()
				tt.Press(x, y)
				tt.Release(x, y)
			} else {
				tt.Press(x, y)
				a.cameBack()
				tt.Release(x, y)
			}
			tt.Frame()
			if a.paused {
				t.Fatalf("%s: activating click immediately re-paused Douyin live", ordering)
			}

			// Immediate second click pauses live stream right away.
			tt.ClickAt(x+30, y+30)
			tt.Frame()
			if !a.paused {
				t.Fatalf("%s: second click did not pause Douyin live", ordering)
			}
		})
	}
}

func TestBlurPauseAltTabAndManualPauseShortVideo(t *testing.T) {
	t.Parallel()
	const x, y = 600, 400

	p := stub("推荐", 1)
	ready(t, p.list[0])
	t.Cleanup(func() { p.list[0].vp.Close() })

	a := withRoots(&app{pages: []*page{p}, blurAction: blurPause})
	tt := newTester(a)
	a.now = tt.Now
	tt.Frame()

	// Alt+Tab returns focus without clicking; a click 250ms later must pause normally.
	a.leftApp()
	a.cameBack()
	if a.paused {
		t.Fatal("cameBack did not resume playback")
	}
	tt.Advance(250 * time.Millisecond)
	tt.ClickAt(x, y)
	tt.Advance(doubleClickWait + 50*time.Millisecond)
	if !a.paused {
		t.Fatal("click 250ms after Alt+Tab was wrongly swallowed")
	}

	// Manually paused before blur: clicking unfocused video must resume playback.
	a.leftApp()
	if a.blurResume != nil {
		t.Fatal("leftApp armed blurResume for manually paused video")
	}
	a.cameBack()
	if !a.paused {
		t.Fatal("cameBack resumed a video the user manually paused")
	}
	tt.ClickAt(x+40, y+40)
	tt.Advance(doubleClickWait + 50*time.Millisecond)
	if a.paused {
		t.Fatal("clicking manually-paused unfocused video did not resume playback")
	}
}

func TestBlurPauseToolbarPlayButtonClickToResume(t *testing.T) {
	t.Parallel()

	for _, ordering := range []string{"focus_then_press", "press_then_focus"} {
		t.Run(ordering, func(t *testing.T) {
			t.Parallel()
			p := stub("推荐", 1)
			ready(t, p.list[0])
			t.Cleanup(func() { p.list[0].vp.Close() })

			a := withRoots(&app{pages: []*page{p}, blurAction: blurPause})
			tt := newTester(a)
			a.now = tt.Now
			tt.Frame()

			a.leftApp()
			tt.Frame() // paused pins the bottom controls bar showing 播放
			r, ok := tt.Find("播放")
			if !ok {
				t.Fatalf("play button not visible while auto-paused; texts=%q", tt.Texts())
			}
			bx, by := r.X+r.W/2, r.Y+r.H/2

			if ordering == "focus_then_press" {
				a.cameBack()
				tt.Advance(10 * time.Millisecond)
				tt.Press(bx, by)
				tt.Advance(40 * time.Millisecond)
				tt.Release(bx, by)
			} else {
				tt.Press(bx, by)
				tt.Advance(10 * time.Millisecond)
				a.cameBack()
				tt.Advance(40 * time.Millisecond)
				tt.Release(bx, by)
			}
			tt.Frame()
			if a.paused {
				t.Fatalf("%s: clicking unfocused toolbar play button re-paused playback", ordering)
			}

			// Immediate second click on the toolbar button pauses normally.
			tt.ClickAt(bx, by)
			tt.Frame()
			if !a.paused {
				t.Fatalf("%s: second click on toolbar button did not pause", ordering)
			}
		})
	}
}

func TestBlurPauseLongVideoClickAndDoubleClick(t *testing.T) {
	t.Parallel()

	for _, ordering := range []string{"focus_then_press", "press_then_focus"} {
		t.Run(ordering, func(t *testing.T) {
			t.Parallel()
			a, tt := biliPipApp(t)
			a.now = tt.Now
			a.blurAction = blurPause
			bp := a.bili.player
			tt.Frame()

			const x, y = 420, 320

			// Single activating click on unfocused long video keeps it playing.
			a.leftApp()
			if !bp.paused {
				t.Fatal("leftApp did not pause Bili player")
			}
			if ordering == "focus_then_press" {
				a.cameBack()
				tt.Advance(5 * time.Millisecond)
				tt.Press(x, y)
				tt.Advance(20 * time.Millisecond)
				tt.Release(x, y)
			} else {
				tt.Press(x, y)
				tt.Advance(5 * time.Millisecond)
				a.cameBack()
				tt.Advance(20 * time.Millisecond)
				tt.Release(x, y)
			}
			tt.Frame()
			if bp.paused {
				t.Fatalf("%s: activating click on long video re-paused playback", ordering)
			}

			// Immediate second single click at a fresh point pauses normally.
			tt.ClickAt(x+40, y+40)
			tt.Frame()
			if !bp.paused {
				t.Fatalf("%s: second click on long video did not pause", ordering)
			}

			// Manually paused before blur: clicking unfocused video resumes playback.
			a.leftApp()
			a.cameBack()
			if !bp.paused {
				t.Fatalf("%s: cameBack resumed manually-paused long video", ordering)
			}
			tt.ClickAt(x+80, y+40)
			tt.Frame()
			if bp.paused {
				t.Fatalf("%s: click on manually-paused unfocused long video did not resume", ordering)
			}

			// Alt+Tab without clicking, then clicking 250ms later pauses normally.
			a.leftApp()
			a.cameBack()
			if bp.paused {
				t.Fatalf("%s: cameBack did not resume long video", ordering)
			}
			tt.Advance(250 * time.Millisecond)
			tt.ClickAt(x, y)
			tt.Frame()
			if !bp.paused {
				t.Fatalf("%s: click 250ms after Alt+Tab on long video was swallowed", ordering)
			}

			// Resume, then test double-clicking unfocused long video -> fullscreen while staying playing.
			a.biliTogglePlay()
			if bp.paused || a.theater {
				t.Fatalf("unexpected pre-double-click state: paused=%v theater=%v", bp.paused, a.theater)
			}
			tt.Advance(time.Second)
			a.leftApp()
			if ordering == "focus_then_press" {
				a.cameBack()
				tt.Press(x, y)
				tt.Release(x, y)
			} else {
				tt.Press(x, y)
				a.cameBack()
				tt.Release(x, y)
			}
			tt.Advance(80 * time.Millisecond)
			tt.ClickAt(x, y)
			tt.Frame()
			if bp.paused || !a.theater {
				t.Fatalf("%s: double-click unfocused long video: paused=%v theater=%v, want false/true",
					ordering, bp.paused, a.theater)
			}
		})
	}
}

func TestBlurPauseBiliLiveClickAndToolbar(t *testing.T) {
	t.Parallel()
	svc := &stubBiliService{}
	svc.livePlayURLFn = func(_ context.Context, roomID int64, _ int) (bili.LivePlayback, error) {
		return bili.LivePlayback{RoomID: roomID, LiveStatus: 1, Quality: 10000, QualityLabel: "原画", URLs: []string{"https://live.example/a.flv"}}, nil
	}
	a, tt, _ := newBiliTestApp(t, svc)
	a.now = tt.Now
	a.blurAction = blurPause
	a.switchMode(modeBili)
	a.biliOpenLive(bili.LiveRoom{RoomID: 888, Title: "测试直播间", UName: "主播"})
	waitUntil(t, a, tt, "bili live playing", func() bool {
		return a.bili.live != nil && a.bili.live.pl.vp != nil && !a.bili.live.loading && !a.bili.live.paused
	})
	lp := a.bili.live
	tt.Frame()

	// Canvas click on unfocused Bili Live stays playing.
	a.leftApp()
	if !lp.paused {
		t.Fatal("leftApp did not pause Bili live")
	}
	a.cameBack()
	tt.ClickAt(420, 320)
	tt.Frame()
	if lp.paused {
		t.Fatal("activating click on Bili live canvas re-paused playback")
	}

	// Toolbar button click on unfocused Bili Live stays playing, second click pauses.
	a.leftApp()
	tt.Frame()
	r, ok := tt.Find("继续")
	if !ok {
		t.Fatalf("bili live toolbar play button not visible while paused; texts=%q", tt.Texts())
	}
	bx, by := r.X+r.W/2, r.Y+r.H/2
	a.cameBack()
	tt.Advance(20 * time.Millisecond)
	tt.ClickAt(bx, by)
	tt.Frame()
	if lp.paused {
		t.Fatal("activating click on Bili live toolbar play button re-paused playback")
	}
	tt.ClickAt(bx, by)
	tt.Frame()
	if !lp.paused {
		t.Fatal("second click on Bili live toolbar play button did not pause")
	}
}

func TestBlurPauseAlbumClickAndToolbar(t *testing.T) {
	t.Parallel()
	v := albumVideo("alb-510", 2, "https://x.test/music.mp3")
	a, tt, _ := newAlbumAppWith(t, func(a *app) { a.blurAction = blurPause }, v)
	tt.Frame()

	// Canvas click on unfocused album stays playing.
	a.leftApp()
	if !a.paused {
		t.Fatal("leftApp did not pause album")
	}
	a.cameBack()
	tt.ClickAt(600, 400)
	tt.Advance(doubleClickWait + 50*time.Millisecond)
	if a.paused {
		t.Fatal("activating click on album canvas re-paused slideshow")
	}

	// Toolbar play button on unfocused album stays playing, second click pauses.
	a.leftApp()
	tt.Frame()
	r, ok := tt.Find("播放")
	if !ok {
		t.Fatalf("album play button not visible while paused; texts=%q", tt.Texts())
	}
	bx, by := r.X+r.W/2, r.Y+r.H/2
	a.cameBack()
	tt.Advance(20 * time.Millisecond)
	tt.ClickAt(bx, by)
	tt.Frame()
	if a.paused {
		t.Fatal("activating click on album toolbar play button re-paused slideshow")
	}
	tt.ClickAt(bx, by)
	tt.Frame()
	if !a.paused {
		t.Fatal("second click on album toolbar play button did not pause")
	}
}
