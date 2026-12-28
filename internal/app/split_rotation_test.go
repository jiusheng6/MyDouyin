package app

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"douyin/internal/hg"
	livepkg "douyin/internal/live"
)

func TestSplitRotationFollowsBiliVideo(t *testing.T) {
	t.Parallel()
	a, tt := newBiliPlayingApp(t, &stubBiliService{})
	waitUntil(t, a, tt, "stream ready", func() bool { return a.bili.player.pl.vp != nil })
	vp := a.bili.player.pl.vp
	tt.Frame()
	tt.Key(0, ui.KeyR)
	tt.Frame()
	want := orientation{turns: 1}
	check := func(where string, surface *nativeSurface) {
		t.Helper()
		if got := surface.orientationOf(vp); got != want {
			t.Fatalf("%s: orientation = %+v, want %+v", where, got, want)
		}
	}
	check("before split", &a.mainVideo)
	tt.Key(0, ui.KeyT)
	tt.Frame()
	if !a.split.on || a.split.side != modeBili {
		t.Fatal("T did not move Bilibili to the side")
	}
	check("after T", &a.splitVideo)
	a.detachSplitWindow()
	ui.NewTester(a.splitWindowView, 1024, 640).Frame()
	check("detached", &a.splitVideo)
	a.dockSplitWindow()
	tt.Frame()
	check("docked", &a.splitVideo)
	a.splitCloseMain()
	tt.Frame()
	check("back in main", &a.mainVideo)
}

func TestSplitRotationFollowsEpisodeLock(t *testing.T) {
	for _, locked := range []bool{false, true} {
		t.Run(onOff(locked, "locked", "unlocked"), func(t *testing.T) {
			s := newSideHongguo(t, false)
			a, tt := s.a, s.tt
			a.switchMode(modeHongguo)
			tt.Frame()
			want := orientation{turns: 3, flipH: true}
			a.videoRotation.orientation, a.videoRotation.keep = want, locked
			tt.Move(250, 400)
			tt.Frame()
			s.click(t, "固定到分屏")
			if got := a.splitVideo.orientationOf(a.hg.player.pl.vp); got != want {
				t.Fatalf("pinning in an open split: got %+v, want %+v", got, want)
			}
			if a.videoRotation.keep || a.videoRotation.orientation != (orientation{}) {
				t.Fatal("the new main pane inherited the drama's orientation or lock")
			}
			s.click(t, "副栏清晰度：智能")
			s.click(t, "1080p")
			waitUntil(t, a, tt, "changed quality", func() bool {
				return a.hg.player.quality == "1080p" && a.hg.player.pl.vp != nil && !a.hg.player.loading
			})
			tt.Frame()
			if got := a.splitVideo.orientationOf(a.hg.player.pl.vp); got != want {
				t.Fatalf("same episode after quality change: got %+v, want %+v", got, want)
			}
			s.click(t, "副栏下一集")
			waitUntil(t, a, tt, "episode 2", func() bool {
				return a.hg.player.epIdx == 1 && a.hg.player.pl.vp != nil && !a.hg.player.loading
			})
			tt.Frame()
			if !locked {
				want = orientation{}
			}
			if got := a.splitVideo.orientationOf(a.hg.player.pl.vp); got != want {
				t.Fatalf("next episode: got %+v, want %+v", got, want)
			}
			s.click(t, "交换主副栏")
			if got := a.mainVideo.orientationOf(a.hg.player.pl.vp); got != want || a.videoRotation.keep != locked {
				t.Fatalf("swapped: got %+v locked=%v, want %+v locked=%v", got, a.videoRotation.keep, want, locked)
			}
		})
	}
}

func TestSplitRotationBothPanesKeepTheirOwnDirection(t *testing.T) {
	t.Parallel()
	a, tt := newBiliPlayingApp(t, &stubBiliService{})
	a.newHGService = func(hg.Config) (hg.Service, error) { return newCLIHongguoService(nil, nil), nil }
	a.openHGStream, a.hgDirect = a.openBiliStream, true
	a.switchMode(modeHongguo)
	a.hgOpenPlayer(hg.Series{ID: "s", Title: "短剧"}, []hg.Episode{{ID: "ep", Index: 1}}, 0)
	waitUntil(t, a, tt, "drama ready", func() bool { return a.hg.player.pl.vp != nil })
	a.switchMode(modeBili)
	waitUntil(t, a, tt, "video ready", func() bool { return a.bili.player.pl.vp != nil })
	tt.Frame()
	tt.Key(0, ui.KeyR)
	tt.Key(0, ui.KeyT)
	waitUntil(t, a, tt, "drama resumed", func() bool { return a.hg.player.pl.vp != nil })
	tt.Frame()
	tt.Key(0, ui.KeyR)
	tt.Key(0, ui.KeyR)
	tt.Key(0, ui.KeyT)
	waitUntil(t, a, tt, "video resumed", func() bool { return a.bili.player.pl.vp != nil })
	tt.Frame()
	check := func(bili, drama *nativeSurface) {
		t.Helper()
		if got := bili.orientationOf(a.bili.player.pl.vp); got != (orientation{turns: 1}) {
			t.Fatalf("Bilibili: got %+v, want 90°", got)
		}
		if got := drama.orientationOf(a.hg.player.pl.vp); got != (orientation{turns: 2}) {
			t.Fatalf("drama: got %+v, want 180°", got)
		}
	}
	check(&a.mainVideo, &a.splitVideo)
	a.splitSwap()
	tt.Frame()
	check(&a.splitVideo, &a.mainVideo)
}

func TestSplitRotationUsesFocusedLiveRoom(t *testing.T) {
	t.Parallel()
	env := newMyLiveTestEnv(t)
	a := env.a
	a.switchMode(modeLive)
	a.liveSetLayout(liveLayout1x2)
	a.liveOpenRoomInSlot(0, livepkg.PlatformHuya, "1001", "", "", "", "")
	a.liveOpenRoomInSlot(1, livepkg.PlatformDouyu, "2002", "", "", "", "")
	env.settle()
	cell := a.ml.cells[1]
	a.ml.cells[0].rotation.turn(1)
	cell.rotation.turn(2)
	a.splitOpen()
	env.settle()
	if got := a.splitVideo.orientationOf(cell.pl.vp); got != (orientation{turns: 2}) {
		t.Fatalf("focused live room in split: got %+v, want 180°", got)
	}
	a.ml.focusCell(a.ml.cells[0])
	env.settle()
	if got := a.splitVideo.orientationOf(a.ml.cells[0].pl.vp); got != (orientation{turns: 1}) {
		t.Fatalf("new focus: got %+v, want 90°", got)
	}
}
