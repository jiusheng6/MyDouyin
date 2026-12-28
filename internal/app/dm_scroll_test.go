package app

import (
	"fmt"
	"testing"
	"time"

	"douyin/internal/dy"
	"github.com/egoist/mygo/ui"
)

func dmScrollGroup(t *testing.T) (*app, *ui.Tester, dy.Chat) {
	t.Helper()
	a, _ := dmTestApp(t)
	a.feed.list = stub("推荐", 3).list
	a.feed.idx = 1
	ch := dy.Chat{ID: "group", ShortID: 1, Group: true, Peer: dy.User{Name: "群聊"}}
	for i := range 32 {
		m := dy.Message{Sender: dy.User{ID: "u", Name: "成员"}, Text: fmt.Sprintf("群消息 %02d", i),
			Time: a.clockNow().Add(time.Duration(i/2) * time.Second)}
		if i%6 == 0 {
			m.Text += " 这是一条会换行的群聊消息，测试不同高度的气泡"
		}
		ch.Msgs = append(ch.Msgs, m)
	}
	a.dms = &dms{account: a.me.ID, chats: []dy.Chat{ch}}
	a.openChat(a.dms, 0)
	tt := newTester(a)
	tt.Frame()
	return a, tt, ch
}

func TestDMChatScrollFirstWheel(t *testing.T) {
	for _, precise := range []bool{false, true} {
		t.Run(onOff(precise, "touchpad", "wheel"), func(t *testing.T) {
			a, tt, _ := dmScrollGroup(t)
			before, ok := tt.Find("群消息 28")
			if !ok || before.H == 0 {
				t.Fatalf("missing message near end: %v", before)
			}
			x, y := before.X+4, before.Y+5
			want := float32(40)
			if precise {
				want = 2
				tt.Scroll(x, y, 0, -want)
			} else {
				tt.Wheel(x, y, 0, -want)
			}
			tt.Frame() // First build comes before the wheel animation has moved.
			tt.Advance(200 * time.Millisecond)
			after, ok := tt.Find("群消息 28")
			if !ok || after.Y < before.Y+want-0.5 || after.Y > before.Y+want+0.5 || a.cur().idx != 1 {
				t.Fatalf("scroll by %v: y %v -> %v, video %d", want, before.Y, after.Y, a.cur().idx)
			}
			tt.Wheel(x, y, 0, 80)
			tt.Advance(200 * time.Millisecond)
			if r, ok := tt.Find("群消息 28"); !ok || r.Y != before.Y || a.cur().idx != 1 {
				t.Fatalf("return to end: %v, video %d", r, a.cur().idx)
			}
		})
	}
}

func TestDMChatScrollDuringGroupRefresh(t *testing.T) {
	a, tt, ch := dmScrollGroup(t)
	start, _ := tt.Find("群消息 28")
	x, y := start.X+5, start.Y+5
	for range 3 {
		tt.Wheel(x, y, 0, -80)
		tt.Advance(32 * time.Millisecond)
		if r, ok := tt.Find("群消息 28"); !ok || r.Y <= start.Y {
			t.Fatal("wheel did not move away from the end")
		}
		tt.Wheel(x, y, 0, 120)
		tt.Advance(200 * time.Millisecond)
		if !a.dms.list.AtEnd() || a.cur().idx != 1 {
			t.Fatal("reversing the wheel didn't return to the same conversation")
		}
	}
	tt.Wheel(x, y, 0, -80)
	tt.Advance(32 * time.Millisecond)
	// A poll drops an old pair, appends a new message and reorders the inbox.
	ch.Msgs = append(ch.Msgs[2:], dy.Message{Text: "最新消息", Time: a.clockNow().Add(time.Minute)})
	pollTestDMs(t, a, dy.Chat{ID: "other"}, ch)
	tt.Frame()
	tt.Advance(200 * time.Millisecond)
	after, ok := tt.Find("群消息 28")
	if !ok || after.Y < start.Y+79 || after.Y > start.Y+81 || a.dms.open != 1 || a.dms.list.AtEnd() {
		t.Fatalf("refresh interrupted the wheel: %v -> %v, open %d", start, after, a.dms.open)
	}
	click(t, tt, "↓ 回到最新")
	tt.Frame()
	if !a.dms.list.AtEnd() || !tt.HasText("最新消息") || tt.HasText("回到最新") || a.cur().idx != 1 {
		t.Fatal("failed to resume following the group")
	}
}

func TestDMChatScrollOverPicture(t *testing.T) {
	a, tt, ch := dmScrollGroup(t)
	file, err := dy.DMFile("", samplePNG(t, 400, 250))
	if err != nil {
		t.Fatal(err)
	}
	pic := file.LocalPicture()
	ch.Msgs[29].Picture = pic
	waitFor(t, a, tt, func() bool { return tt.HasText("查看私信图片") })
	row, ok := tt.Find("查看私信图片")
	if !ok || row.H <= 0 || !a.dms.list.AtEnd() {
		t.Fatal("thumbnail did not load at the end of the chat")
	}
	loader := a.dms.pictures[pic.ID]
	x, y := row.X+10, row.Y+5
	tt.Wheel(x, y, 0, -40)
	tt.Frame()
	tt.Advance(200 * time.Millisecond)
	if r, ok := tt.Find("查看私信图片"); !ok || r.Y < row.Y+39 || r.Y > row.Y+41 {
		t.Fatalf("wheel over thumbnail: %v -> %v", row, r)
	}
	shot(t, tt, "douyin-dm-reading.png")
	tt.Scroll(x, y, 0, -10000)
	tt.Frame()
	tt.Frame()
	if !tt.HasText("群消息 00") || a.cur().idx != 1 {
		t.Fatal("did not reach the top of the conversation")
	}
	tt.Scroll(x, y, 0, 10000)
	tt.Frame()
	if r, ok := tt.Find("查看私信图片"); !ok || r.Y != row.Y || a.dms.pictures[pic.ID] != loader || a.cur().idx != 1 {
		t.Fatal("thumbnail reloaded or jumped after scrolling back")
	}
	ch.Msgs = ch.Msgs[30:]
	pollTestDMs(t, a, ch)
	if len(a.dms.pictures) != 0 {
		t.Fatal("poll retained the removed thumbnail")
	}
}

func TestDMChatScroll(t *testing.T) {
	t.Parallel()
	a, _ := dmTestApp(t)
	chat := dy.Chat{ID: "chat", ShortID: 1, Peer: dy.User{Name: "Alice"}}
	for i := range 30 {
		chat.Msgs = append(chat.Msgs, dy.Message{Text: fmt.Sprintf("message %d", i)})
	}
	other := dy.Chat{ID: "other", Peer: dy.User{Name: "Bob"}, Msgs: chat.Msgs[:20]}
	pollTestDMs(t, a, chat, other)
	a.openDMs()
	drain(t, a, func() bool { return !a.dmFetching })
	tt := newTester(a)
	tt.Frame()
	checkLatest := func(text string) {
		t.Helper()
		tt.Frame()
		last, ok := tt.Find(text)
		input, found := tt.Find("私信回复内容")
		if !ok || !found || last.H <= 0 || last.Y <= 0 || last.Y+last.H > input.Y || !a.dms.list.AtEnd() {
			t.Fatalf("%q outside chat: message=%v input=%v", text, last, input)
		}
	}
	click(t, tt, "Alice")
	checkLatest("message 29")
	tt.SetSize(1100, 620)
	checkLatest("message 29")
	chat.Msgs = append(chat.Msgs, dy.Message{Text: "incoming"})
	pollTestDMs(t, a, other, chat)
	checkLatest("incoming")
	a.sendDM = func(dy.Chat, string) (dy.Message, error) { return dy.Message{Text: "outgoing"}, nil }
	a.dms.draft = "outgoing"
	a.sendDirectMessage(a.dms)
	drain(t, a, func() bool { return !a.dms.sending })
	checkLatest("outgoing")

	last, _ := tt.Find("outgoing")
	old, _ := tt.Find("message 24")
	tt.Scroll(last.X, last.Y-100, 0, -320)
	tt.Frame()
	before, ok := tt.Find("message 24")
	if !ok || before.Y <= old.Y || before.H <= 0 {
		t.Fatalf("wheel did not reveal earlier messages: %v", before)
	}
	chat.Msgs = append(a.dms.chats[0].Msgs, dy.Message{Text: "later", Time: time.Now().Add(time.Second)})
	pollTestDMs(t, a, chat, other)
	tt.Frame()
	if after, ok := tt.Find("message 24"); !ok || before.Y != after.Y {
		t.Fatalf("refresh moved earlier message from %v to %v", before, after)
	}
	click(t, tt, "返回私信列表")
	click(t, tt, "Alice")
	checkLatest("later")
	if !a.openDMNotice("dy-dm:A:other") {
		t.Fatal("notification rejected")
	}
	checkLatest("message 19")
}

func TestDMChatWheel(t *testing.T) {
	t.Parallel()
	a, _ := dmTestApp(t)
	chat := dy.Chat{ID: "group", ShortID: 1, Group: true, Peer: dy.User{Name: "Group"}}
	for i := range 30 {
		chat.Msgs = append(chat.Msgs, dy.Message{Text: fmt.Sprintf("msg %d", i)})
	}
	pollTestDMs(t, a, chat)
	a.openDMs()
	drain(t, a, func() bool { return !a.dmFetching })
	tt := newTester(a)
	tt.Frame()
	click(t, tt, "Group")
	d := a.dms
	d.outgoing = []*dmOutgoing{{chat: chat.ID, text: "reply"}}
	tt.Frame()
	last, ok := tt.Find("msg 29")
	if !ok || d.scroll.Y == 0 || d.scroll.Y != d.scroll.MaxY {
		t.Fatal("chat did not open at the bottom")
	}

	// A wheel notch, unlike a precise trackpad scroll, starts moving on the next frame.
	x, y := last.X, last.Y-80
	tt.Move(x, y)
	tt.Wheel(x, y, 0, -120)
	tt.Advance(200 * time.Millisecond)
	reading := d.scroll.Y
	if reading >= d.scroll.MaxY {
		t.Fatal("wheel stuck at the bottom")
	}
	a.dmTextDone(d, chat, "reply", "reply", dy.Message{Text: "reply"}, nil)
	tt.Frame()
	if d.scroll.Y != reading {
		t.Fatalf("send confirmation moved chat from %v to %v", reading, d.scroll.Y)
	}

	// A shorter list clamps the offset. This isn't the user scrolling back down.
	chat = d.chats[d.open]
	short := chat
	short.Msgs = chat.Msgs[12:]
	pollTestDMs(t, a, short)
	for range 3 {
		tt.Frame()
	}
	clamped := d.scroll.Y
	if clamped >= reading || clamped != d.scroll.MaxY {
		t.Fatal("shorter list did not clamp the scroll position")
	}
	pollTestDMs(t, a, chat)
	tt.Frame()
	if d.scroll.Y != clamped {
		t.Fatalf("refresh moved chat from %v to %v", clamped, d.scroll.Y)
	}
	tt.Scroll(x, y, 0, d.scroll.MaxY-2-clamped)
	tt.Frame()
	if d.scroll.Y != d.scroll.MaxY {
		t.Fatal("scrolling down near the end did not resume following")
	}
}

// A window made taller brings the end into view: what comes next shows too.
func TestDMChatFollowsAfterResize(t *testing.T) {
	t.Parallel()
	a, _ := dmTestApp(t)
	chat := dy.Chat{ID: "chat", ShortID: 1, Peer: dy.User{Name: "Alice"}}
	for i := range 30 {
		chat.Msgs = append(chat.Msgs, dy.Message{Text: fmt.Sprintf("message %d", i)})
	}
	pollTestDMs(t, a, chat)
	a.openDMs()
	drain(t, a, func() bool { return !a.dmFetching })
	tt := newTester(a)
	tt.SetSize(1100, 620)
	tt.Frame()
	click(t, tt, "Alice")
	tt.Frame()
	last, _ := tt.Find("message 29")
	tt.Scroll(last.X, last.Y-80, 0, -60)
	tt.Frame()
	if a.dms.scroll.Y >= a.dms.scroll.MaxY {
		t.Fatal("chat did not scroll up")
	}
	tt.SetSize(1100, 760)
	tt.Frame()
	tt.Frame()
	chat.Msgs = append(chat.Msgs, dy.Message{Text: "incoming"})
	pollTestDMs(t, a, chat)
	tt.Frame()
	if a.dms.scroll.Y != a.dms.scroll.MaxY {
		t.Fatalf("new message is below the view: %v of %v", a.dms.scroll.Y, a.dms.scroll.MaxY)
	}
}
