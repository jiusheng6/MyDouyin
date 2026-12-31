package app

import (
	"context"
	"fmt"
	"testing"
	"time"

	"douyin/internal/media"
	"douyin/internal/yt"
)

type ytChatService struct {
	*stubYTService
	started, stopped chan string
	lines            int
}

func (s *ytChatService) LiveChat(ctx context.Context, id string, onMsg func(yt.LiveChatMessage), onStatus func(bool, error)) error {
	s.started <- id
	onStatus(true, nil)
	for i := range s.lines {
		onMsg(yt.LiveChatMessage{ID: fmt.Sprint(i), User: fmt.Sprintf("观众%d", i), Text: fmt.Sprintf("第 %d 条聊天 hello from the chat", i)})
	}
	<-ctx.Done()
	s.stopped <- id
	return ctx.Err()
}

// A broadcast in MyYouTube fills the side panel and the picture from one chat
// connection, which ends with the broadcast.
func TestYTLiveChatPanelAndDanmaku(t *testing.T) {
	svc := &ytChatService{stubYTService: &stubYTService{watchFn: func(_ context.Context, id string) (*yt.WatchSession, error) {
		live := id == "live0000001"
		return &yt.WatchSession{VideoID: id, IsLive: live, ServerABRURL: "https://rr1.googlevideo.com/v", UstreamerConfig: []byte("cfg"),
			Formats: []yt.Format{{Itag: 298, MimeType: "video/mp4", Codecs: "avc1", Height: 720, Width: 1280, IsVideo: true}, {Itag: 140, MimeType: "audio/mp4", Codecs: "mp4a", IsAudio: true}},
			Detail:  yt.VideoDetail{Video: yt.Video{ID: id, Title: "Title " + id, Author: "Channel", IsLive: live}, SubCountText: "12万订阅"},
		}, nil
	}}, started: make(chan string, 4), stopped: make(chan string, 4), lines: 40}
	a := withRoots(&app{
		pages: []*page{stub("推荐", 1)}, posted: make(chan func(), 256), volume: 1,
		newYTService: func(yt.Config) yt.Service { return svc },
		prepareYTSABR: func(_ context.Context, _ yt.Service, ws *yt.WatchSession) (string, []byte, error) {
			return ws.ServerABRURL, nil, nil
		},
		openYTStream: func(context.Context, string, media.StreamOptions, bool) (players, error) {
			return players{vp: &fakeHGVideoPlayer{volume: 1, speed: 1}}, nil
		},
	})
	tt := newTester(a)
	t.Cleanup(a.ytClose)
	stopped := func(want string) {
		t.Helper()
		select {
		case id := <-svc.stopped:
			if id != want {
				t.Fatalf("stopped %s, want %s", id, want)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("the chat of %s still runs", want)
		}
	}
	a.switchMode(modeYouTube)
	a.ytOpenVideo(yt.Video{ID: "live0000001", IsLive: true})
	waitYTPost(t, a, tt, func() bool { return len(a.yt.player.chat.messages) == svc.lines && a.yt.player.pl.vp != nil })
	yp := a.yt.player
	if len(yp.chat.bullets) != svc.lines || !tt.HasText("实时聊天") || tt.HasText("评论") || !tt.HasText("第 39 条聊天 hello from the chat") {
		t.Fatalf("bullets=%d texts=%q", len(yp.chat.bullets), tt.Texts())
	}
	tt.Advance(3 * time.Second)
	tt.Frame()
	shotTo(t, tt, "yt-live-chat")

	a.ytLoadWatchAndPlay(yp, 0)
	waitYTPost(t, a, tt, func() bool { return yp.pl.vp != nil && !yp.loading })
	if len(svc.started) != 1 {
		t.Fatal("a reload connected the chat again")
	}
	a.toggleDanmaku(modeYouTube) // 弹 off keeps the panel alone
	yp.chat.stopDanmaku()
	stopped("live0000001")
	a.ytStartChat(yp)
	waitYTPost(t, a, tt, func() bool { return len(yp.chat.messages) == svc.lines })
	if len(yp.chat.bullets) != 0 {
		t.Fatal("弹 off still flies the chat")
	}
	a.ytOpenVideo(yt.Video{ID: "video000001"})
	stopped("live0000001")
	waitYTPost(t, a, tt, func() bool { return a.yt.player.pl.vp != nil })
	if len(svc.started) != 2 || a.yt.player.chat.wsCancel != nil || tt.HasText("实时聊天") {
		t.Fatalf("a video started a chat: %d", len(svc.started))
	}
}
