package app

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"

	"douyin/internal/dy"
	"douyin/internal/hub"
	livepkg "douyin/internal/live"
	"douyin/internal/live/livehub"
)

// A room opened from its card is watched from outside until the viewer enters
// it, and one met in a feed has no chat either till then (#1967); one of a
// 直播 tab is entered as it shows, and 无痕模式 keeps the account out (#1622).
func TestLiveRoomEntersWhenAsked1622(t *testing.T) {
	t.Parallel()
	p := stub("推荐", 2)
	p.list[0].v.Live = &dy.Live{WebRID: "123", RoomID: "456"}
	p.list[1].v.Live = &dy.Live{WebRID: "789", RoomID: "987"}
	a := withRoots(&app{pages: []*page{p}, signedIn: true})
	a.hub, _ = hub.OpenLog("")
	t.Cleanup(a.closeLiveRoom)
	withWindow := func(f func()) { // no client and no frame: nothing reaches the network
		a.win = &mygo.Window{}
		f()
		a.win = nil
	}
	sync := func() *liveRoomView {
		withWindow(func() { a.syncLiveRoom(p); a.syncLiveRoom(p) })
		return a.liveChat
	}
	tt := newTester(a)
	if sync() != nil {
		t.Fatal("a room met in a feed has its chat read before it is entered")
	}
	a.pickLiveRoom(p.list[0])
	chat := sync()
	tt.Frame()
	if chat.presence != liveOut || !tt.HasText("预览中，主播看不到你") {
		t.Fatalf("a room picked: presence %d, %q", chat.presence, tt.Texts())
	}
	withWindow(func() { a.joinLiveRoom(chat, time.Hour) })
	tt.Frame()
	if chat.presence != liveJoining || !tt.HasText("正在进入直播间…") {
		t.Fatalf("entered by hand: presence %d, %q", chat.presence, tt.Texts())
	}
	p.idx = 1
	if next := sync(); next != nil || chat.presence != liveOut || chat.ctx.Err() == nil {
		t.Fatalf("scrolled on: next room %v, last room %d, %v", next, chat.presence, chat.ctx.Err())
	}
	a.enterLiveRoom(p.list[1])
	if chat = sync(); chat == nil || chat.presence != liveJoining {
		t.Fatalf("entered from its preview: %+v, want joining", chat)
	}
	if !a.leaveLiveRoom() || sync() != nil || chat.presence != liveOut || chat.ctx.Err() == nil {
		t.Fatalf("left for its preview: chat %v, presence %d, %v", a.liveChat, chat.presence, chat.ctx.Err())
	}
	p.liveOnly = true
	if chat = sync(); chat.presence != liveJoining {
		t.Fatalf("直播 tab: presence %d, want joining", chat.presence)
	}
	// A fresh 直播中 strip enters on the first syncLiveRoom without needing a second frame.
	strip := stub("直播中", 1)
	strip.liveStrip = true
	strip.list[0].v.Live = &dy.Live{WebRID: "321", RoomID: "654"}
	withWindow(func() { a.syncLiveRoom(strip) })
	if a.liveChat == nil || a.liveChat.presence != liveJoining {
		t.Fatalf("直播中 strip first sync: chat=%v", a.liveChat)
	}
	// Retrying after a failed join resets any stale idle page before re-opening.
	a.liveChat.presence = liveJoinFailed
	a.liveChat.joinError = errLiveSignedOut.Error()
	a.liveChat.webIdle = time.AfterFunc(time.Hour, func() {})
	prevGen := a.liveChat.webGen
	withWindow(func() { a.joinLiveRoom(a.liveChat, time.Hour) })
	if a.liveChat.presence != liveJoining || a.liveChat.webGen <= prevGen || a.liveChat.webIdle != nil {
		t.Fatalf("retry failed join: presence=%d gen=%d (prev %d) idle=%v", a.liveChat.presence, a.liveChat.webGen, prevGen, a.liveChat.webIdle)
	}
	a.setIncognitoFor(hub.Douyin, true)
	if chat = sync(); !chat.private || chat.presence != liveOut {
		t.Fatalf("无痕模式: private %v, presence %d", chat.private, chat.presence)
	}
}

// The account is in the room once Douyin's page has its login and an open push
// connection; the page's own words say what is wrong otherwise (#1622).
func TestAwaitLiveJoined1622(t *testing.T) {
	timeout, poll := livePageTimeout, livePagePoll
	livePageTimeout, livePagePoll = 100*time.Millisecond, time.Millisecond
	t.Cleanup(func() { livePageTimeout, livePagePoll = timeout, poll })
	for answers, want := range map[string]error{
		"loading,not connected,joined": nil,
		"loading,signed out":           errLiveSignedOut,
		"not connected":                errLiveNotConnected,
	} {
		left := strings.Split(answers, ",")
		err := awaitLiveJoined(t.Context(), func(_ context.Context, js string) (any, error) {
			if js != livePresenceCheck {
				t.Errorf("asked %q", js)
			}
			now := left[0]
			if len(left) > 1 {
				left = left[1:]
			}
			return now, nil
		})
		if !errors.Is(err, want) {
			t.Errorf("%s: %v, want %v", answers, err, want)
		}
	}
}

// MyLive holds the page of the focused room alone, and leaves with 无痕模式.
func TestMyLiveEntersTheFocusedDouyinRoom1622(t *testing.T) {
	t.Parallel()
	env := newMyLiveTestEnv(t)
	a := env.a
	var cfg livehub.Config
	a.newLiveService = func(c livehub.Config, _ *livehub.Hub) liveService { cfg = c; return env.backend }
	a.switchMode(modeLive)
	env.settle()
	a.signedIn = true
	a.liveOpenRoomInSlot(0, livepkg.PlatformDouyin, "123", "", "", "", "")
	a.liveOpenRoomInSlot(1, livepkg.PlatformHuya, "456", "", "", "", "")
	a.liveOpenRoomInSlot(2, livepkg.PlatformDouyin, "789", "", "", "", "")
	env.settle()
	focus := func(slot int) string {
		a.ml.focusedSlot = slot
		win := a.win
		a.win = &mygo.Window{}
		a.syncMyLiveDouyin(a.ml)
		a.win = win
		if a.ml.dyChat == nil {
			return ""
		}
		if a.ml.dyChat.presence != liveJoining {
			t.Errorf("slot %d: presence %d", slot, a.ml.dyChat.presence)
		}
		return a.ml.dyChat.webRID
	}
	t.Cleanup(func() { a.setMyLiveDouyinPage(a.ml, "") })
	if got := []string{focus(0), focus(2), focus(1)}; got[0] != "123" || got[1] != "789" || got[2] != "" {
		t.Fatalf("rooms entered as the focus moves = %q", got)
	}
	focus(0)
	douyin, huya := a.ml.cells[0].wsGen, a.ml.cells[1].wsGen
	a.setIncognitoFor(hub.Live, true)
	env.settle()
	if !cfg.DouyinGuest() || a.ml.cells[0].wsGen == douyin || a.ml.cells[1].wsGen != huya {
		t.Fatalf("无痕模式: guest %v, 抖音 reconnected %v, 虎牙 reconnected %v", cfg.DouyinGuest(), a.ml.cells[0].wsGen != douyin, a.ml.cells[1].wsGen != huya)
	}
	if in := focus(0); in != "" {
		t.Fatalf("无痕模式: still in room %s", in)
	}
	a.setIncognitoFor(hub.Live, false)
	env.settle()
	if in := focus(0); in != "123" {
		t.Fatalf("after leaving 无痕模式: room %q, want 123", in)
	}
	a.liveSuspend()
	if a.ml.dyChat != nil {
		t.Fatalf("liveSuspend: dyChat still open (%s)", a.ml.dyChat.webRID)
	}
}
