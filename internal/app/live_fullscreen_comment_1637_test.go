package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/dy"
)

func TestLiveFullscreenComment1637SendsAndCloses(t *testing.T) {
	t.Parallel()
	p := stub("直播", 1)
	s := p.list[0]
	s.v.Live = &dy.Live{WebRID: "123", RoomID: "456"}
	attempts := make(chan string, 1)
	chat := &liveRoomView{room: s.v.Live, started: time.Now(), signedIn: true}
	chat.send = func(text string) (dy.LiveMessage, error) {
		attempts <- text
		return dy.LiveMessage{ID: 9, User: "我", Text: text}, nil
	}
	a := withRoots(&app{
		pages:                 []*page{p},
		posted:                make(chan func(), 1),
		signedIn:              true,
		liveChat:              chat,
		liveFullscreenCompose: true,
	})
	tt := ui.NewTester(func(c *ui.Context) {
		a.liveFullscreenCommentInput(c, 640, 62)
	}, 640, 180)
	if !tt.HasText("全屏发送弹幕") || !tt.HasText("直播评论内容") {
		t.Fatalf("fullscreen composer did not render: %v", tt.Texts())
	}
	if err := tt.Click("直播评论内容"); err != nil {
		t.Fatal(err)
	}
	tt.Type("全屏好")
	tt.Key(0, ui.KeyEnter)
	select {
	case text := <-attempts:
		if text != "全屏好" {
			t.Fatalf("sent %q, want fullscreen draft", text)
		}
	case <-time.After(time.Second):
		t.Fatal("fullscreen comment was not sent")
	}
	select {
	case fn := <-a.posted:
		fn()
	case <-time.After(time.Second):
		t.Fatal("fullscreen send did not post its completion")
	}
	if a.liveFullscreenCompose || chat.draft != "" {
		t.Fatalf("composer state after success: open=%v draft=%q", a.liveFullscreenCompose, chat.draft)
	}
}

func TestLiveFullscreenComment1637Cancel(t *testing.T) {
	a := &app{liveFullscreenCompose: true}
	a.closeLiveFullscreenCompose()
	if a.liveFullscreenCompose {
		t.Fatal("closing the fullscreen composer left it open")
	}
}
