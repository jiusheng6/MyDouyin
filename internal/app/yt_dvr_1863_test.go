package app

import (
	"context"
	"runtime"
	"testing"
	"time"

	"douyin/internal/media"
	"douyin/internal/yt"
)

// fakeDVRPlayer plays a broadcast whose last hour can be played.
type fakeDVRPlayer struct{ fakeHGVideoPlayer }

func (*fakeDVRPlayer) Window() (start, end time.Duration) { return time.Minute, 61 * time.Minute }

// A broadcast with DVR goes back by key, bar and 从头播放, and 回到直播 returns
// it to the live point; a new quality keeps the moment it was at (#1863).
func TestYTBroadcastRewinds(t *testing.T) {
	var opened []*fakeDVRPlayer
	svc := &ytChatService{stubYTService: &stubYTService{watchFn: func(_ context.Context, id string) (*yt.WatchSession, error) {
		return &yt.WatchSession{VideoID: id, IsLive: true, DVRSegment: 5 * time.Second, ServerABRURL: "https://rr1.googlevideo.com/v", UstreamerConfig: []byte("cfg"),
			Formats: []yt.Format{{Itag: 298, MimeType: "video/mp4", Codecs: "avc1", Height: 720, Width: 1280, IsVideo: true}, {Itag: 140, MimeType: "audio/mp4", Codecs: "mp4a", IsAudio: true}},
			Detail:  yt.VideoDetail{Video: yt.Video{ID: id, Title: "Title " + id, Author: "Channel", IsLive: true}},
		}, nil
	}}, started: make(chan string, 4), stopped: make(chan string, 4)}
	a := withRoots(&app{
		pages: []*page{stub("推荐", 1)}, posted: make(chan func(), 256), volume: 1,
		newYTService: func(yt.Config) yt.Service { return svc },
		prepareYTSABR: func(_ context.Context, _ yt.Service, ws *yt.WatchSession) (string, []byte, error) {
			return ws.ServerABRURL, nil, nil
		},
		openYTStream: func(_ context.Context, _ string, opts media.StreamOptions, _ bool) (players, error) {
			if runtime.GOOS != "linux" && opts.SABR.DVR != 5*time.Second {
				t.Errorf("stream opened with DVR %v", opts.SABR.DVR)
			}
			p := &fakeDVRPlayer{fakeHGVideoPlayer{volume: 1, speed: 1, pos: 61 * time.Minute}}
			opened = append(opened, p)
			return players{vp: p}, nil
		},
	})
	tt := newTester(a)
	t.Cleanup(a.ytClose)
	a.switchMode(modeYouTube)
	a.ytOpenVideo(yt.Video{ID: "live0000001", IsLive: true})
	waitYTPost(t, a, tt, func() bool { return a.yt.player.pl.vp != nil })
	yp := a.yt.player
	at := func(want time.Duration, label string) {
		t.Helper()
		tt.Frame()
		if got := yp.at(); (got-want).Abs() > time.Second || !tt.HasText(label) {
			t.Fatalf("at %v, want %v with %s: %q", got, want, label, tt.Texts())
		}
	}
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	at(61*time.Minute, "LIVE")
	shotTo(t, tt, "yt-dvr-live")

	a.ytSeekRelative(-10 * time.Minute)
	at(51*time.Minute, "回到直播")
	shotTo(t, tt, "yt-dvr-behind")
	a.ytSetQuality(720)
	waitYTPost(t, a, tt, func() bool { return len(opened) == 2 && yp.pl.vp != nil })
	at(51*time.Minute, "回到直播")

	click("从头播放")
	at(time.Minute, "-1:00:00")
	click("回到直播")
	at(61*time.Minute, "LIVE")
}
