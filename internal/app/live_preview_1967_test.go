package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"douyin/internal/hub"
)

// 推荐 shows a live room from outside (#1967): it plays as a video does, the
// wheel and keys go on past it, and no chat is read or shown. A click on the
// picture, or the button over it, goes in, on the same stream; going back
// leaves the chat for the preview, at the same place in 推荐.
func TestFeedLiveRoomIsPreviewed1967(t *testing.T) {
	t.Parallel()
	p := stub("推荐", 3)
	p.done = true
	room := p.list[1]
	room.v = testLiveVideo("456", "老马")
	room.v.Live.WebRID = "123"
	a := withRoots(&app{pages: []*page{p}, signedIn: true, posted: make(chan func(), 64)})
	a.hub, _ = hub.OpenLog("")
	t.Cleanup(a.closeLiveRoom)
	tt := newTester(a)
	a.now = tt.Now
	var vp videoPlayer
	reopen := func() { // gone past, its stream is let go
		if room.vp != nil {
			t.Fatal("the room still streams after going on")
		}
		ready(t, room)
		vp = room.vp
	}
	t.Cleanup(func() { a.release(room) })
	step := func(key ui.Key) {
		a.lastNav = time.Time{} // steps are 400 ms apart
		tt.Key(0, key)
		tt.Frame()
	}
	// The window is there only to open the chat: no client reads it.
	check := func(when string, inside bool) {
		t.Helper()
		a.win = &mygo.Window{}
		a.syncLiveRoom(p)
		a.win = nil
		tt.Move(500, 300)
		tt.Move(510, 300)
		tt.Advance(300 * time.Millisecond)
		tt.Frame()
		if a.cur() != p || p.idx != 1 || a.paused || room.vp != vp {
			t.Fatalf("%s: at %d, paused %v, stream kept %v", when, p.idx, a.paused, room.vp == vp)
		}
		if (a.liveChat != nil) != inside || tt.HasText("直播评论内容") != inside || tt.HasText("点击进入直播间") == inside {
			t.Fatalf("%s: chat %v, want inside %v: %q", when, a.liveChat != nil, inside, tt.Texts())
		}
		if _, back := tt.Access("返回"); back != inside {
			t.Fatalf("%s: a way back shows %v, want %v", when, back, inside)
		}
	}
	watched := func(when string, want int) {
		t.Helper()
		if n := len(a.douyinLiveHistoryVideos()); n != want {
			t.Fatalf("%s: %d rooms in 观看历史, want %d", when, n, want)
		}
	}

	step(ui.KeyDown)
	reopen()
	check("met", false)
	watched("met", 0)
	step(ui.KeyDown)
	if p.idx != 2 {
		t.Fatalf("↓ over a preview: at %d, want 2", p.idx)
	}
	step(ui.KeyUp)
	reopen()
	check("come back to", false)

	tt.ClickAt(500, 300)
	tt.ClickAt(500, 300) // a double click goes in, and does not pause what it opened
	check("clicked", true)
	watched("clicked", 1)
	chat := a.liveChat
	if chat.presence != liveJoining {
		t.Fatalf("entered: presence %d, want joining", chat.presence)
	}
	tt.Key(0, ui.KeyEscape)
	check("left by Escape", false)
	if chat.ctx.Err() == nil || chat.presence != liveOut {
		t.Fatalf("left: the room's chat goes on: %v, presence %d", chat.ctx.Err(), chat.presence)
	}

	if err := tt.Click("点击进入直播间"); err != nil {
		t.Fatal(err)
	}
	check("entered by the button", true)
	if err := tt.Click("返回"); err != nil {
		t.Fatal(err)
	}
	check("left by 返回", false)
	watched("entered twice", 1)

	tt.Key(0, ui.KeyX)
	check("entered by 评论's key", true)
	step(ui.KeyDown)
	step(ui.KeyUp)
	reopen()
	check("gone on and back", false)
}

// A room opened from its card is the one the viewer came for, and one in a
// list other than 推荐's feeds is as it was: neither is a preview (#1967).
func TestPickedLiveRoomIsNoPreview1967(t *testing.T) {
	t.Parallel()
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	grid := a.feed
	grid.grid = true
	grid.list[0].v = testLiveVideo("1", "甲")
	a.play(grid, 0)
	search := stub("搜索：乙", 1)
	search.list[0].v = testLiveVideo("2", "乙")
	a.open(&page{title: "直播中", liveStrip: true, done: true, list: []*slot{{v: testLiveVideo("3", "丙")}}})
	for _, p := range []*page{grid, search, a.cur()} {
		if a.livePreviews(p, p.list[0]) {
			t.Errorf("%s: shown as a preview", p.title)
		}
	}
	a.back()
	if tt := newTester(a); tt.HasText("点击进入直播间") {
		t.Error("a room picked from 推荐's grid asks to be entered")
	}
	if a.leaveLiveRoom() {
		t.Error("going back from a room picked from the grid stops at a preview")
	}
}
