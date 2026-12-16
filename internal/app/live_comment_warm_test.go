package app

import (
	"context"
	"testing"
	"time"

	"douyin/internal/dy"
)

func TestLiveCommentWarmOnFocus(t *testing.T) {
	p := stub("直播", 1)
	s := p.list[0]
	s.v.Live = &dy.Live{WebRID: "123"}
	a := withRoots(&app{pages: []*page{p}, posted: make(chan func(), 4), signedIn: true})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	chat := &liveRoomView{room: s.v.Live, signedIn: true, started: time.Now(), cancel: cancel}
	a.liveChat = chat
	started := make(chan struct{}, 4)
	sent := make(chan struct{}, 4)
	chat.warm = func() { started <- struct{}{}; <-ctx.Done() }
	chat.send = func(string, bool, liveCommentRoute) (dy.LiveMessage, error) {
		sent <- struct{}{}
		return dy.LiveMessage{}, nil
	}
	tt := newTester(a)
	if chat.warming {
		t.Fatal("opening the panel warmed the signed-in page without user input")
	}
	if err := tt.Click("直播评论内容"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("focus did not warm the room page")
	}
	tt.Type("abc")
	tt.Type("def")
	tt.Frame()
	if !chat.warming || chat.sending || len(sent) != 0 || len(started) != 0 {
		t.Fatal("typing sent a message or opened multiple pages")
	}
	a.closeLiveRoom()
	select {
	case fn := <-a.posted:
		fn()
	case <-time.After(time.Second):
		t.Fatal("leaving did not cancel preloading")
	}
	if chat.warming || chat.webIdle != nil || a.liveChat != nil || len(sent) != 0 {
		t.Fatal("left a warm room running")
	}
	a.warmLiveComment(chat)
	if chat.warming {
		t.Fatal("stale room preloaded")
	}
}

func TestLiveCommentWarmSignedInOnly(t *testing.T) {
	chat := &liveRoomView{warm: func() {}}
	a := &app{liveChat: chat}
	for _, states := range [][2]bool{{false, false}, {true, false}, {false, true}} {
		a.signedIn, chat.signedIn = states[0], states[1]
		a.warmLiveComment(chat)
		if chat.warming {
			t.Fatal("preloaded without an active room login")
		}
	}
}
