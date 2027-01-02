package app

import (
	"fmt"
	"testing"
	"time"

	"douyin/internal/dy"
	"github.com/egoist/mygo/ui"
)

func liveScrollMessages(first, n int) []dy.LiveMessage {
	messages := make([]dy.LiveMessage, n)
	for i := range messages {
		num := first + i
		m := dy.LiveMessage{ID: uint64(num), User: "观众", Text: fmt.Sprintf("评论 %03d", num)}
		if num%3 == 0 { // Some messages have no server ID.
			m.ID = 0
		}
		if num%7 == 0 {
			m.Text += " 这是一条会在直播互动侧栏里自动换行的长评论"
			m.Badges = []dy.LiveBadge{{Kind: 1, Label: "荣誉 8"}}
		}
		messages[i] = m
	}
	return messages
}

func liveScrollRoom(below bool) (*app, *liveRoomView, *ui.Tester) {
	p := stub("直播", 2)
	s := p.list[0]
	s.v.Live, s.liveEntry = &dy.Live{WebRID: "123"}, livePicked
	a := withRoots(&app{pages: []*page{p}, signedIn: true, dmOff: true, commentsBelow: below})
	chat := &liveRoomView{room: s.v.Live, signedIn: true, started: time.Now()}
	a.liveChat = chat
	a.addLiveMessages(chat, s, liveScrollMessages(1, 150), time.Now())
	tt := newTester(a)
	tt.Frame()
	return a, chat, tt
}

func liveMessageBounds(t *testing.T, tt *ui.Tester, num int) ui.Rect {
	t.Helper()
	r, ok := tt.Find(fmt.Sprintf("观众：评论 %03d", num))
	if !ok || r.H <= 0 {
		t.Fatalf("comment %d not visible: %v", num, r)
	}
	return r
}

func TestLiveRoomWheelAtBottom(t *testing.T) {
	for _, below := range []bool{false, true} {
		t.Run(onOff(below, "below", "beside"), func(t *testing.T) {
			a, chat, tt := liveScrollRoom(below)
			before := liveMessageBounds(t, tt, 148)
			if !chat.list.AtEnd() || tt.HasText("回到最新") {
				t.Fatal("a new room should start at the latest message")
			}
			x, y := before.X+14, before.Y+5
			tt.Wheel(x, y, 0, -40)
			tt.Frame() // No elapsed time yet. Don't cancel the first wheel animation.
			tt.Advance(200 * time.Millisecond)
			after := liveMessageBounds(t, tt, 148)
			if after.Y < before.Y+35 || after.Y > before.Y+45 || a.cur().idx != 0 || chat.list.AtEnd() {
				t.Fatalf("first wheel from bottom: y %v -> %v, video %d", before.Y, after.Y, a.cur().idx)
			}
			tt.Wheel(x, y, 0, 40)
			tt.Advance(200 * time.Millisecond)
			if back := liveMessageBounds(t, tt, 148); back.Y != before.Y || !chat.list.AtEnd() {
				t.Fatalf("reverse wheel: y=%v, want %v", back.Y, before.Y)
			}
			tt.Scroll(x, y, 0, -2)
			tt.Frame()
			if small := liveMessageBounds(t, tt, 148); small.Y != before.Y+2 {
				t.Fatalf("small scroll at bottom: y %v -> %v", before.Y, small.Y)
			}
		})
	}
}

func TestLiveRoomHistoryDuringArrivals(t *testing.T) {
	a, chat, tt := liveScrollRoom(false)
	row := liveMessageBounds(t, tt, 148)
	x, y := row.X+12, row.Y+4
	tt.Scroll(x, y, 0, -300)
	tt.Frame()
	before := liveMessageBounds(t, tt, 135)
	a.addLiveMessages(chat, a.cur().list[0], liveScrollMessages(151, 8), time.Now())
	tt.Frame()
	if after := liveMessageBounds(t, tt, 135); after.Y != before.Y || chat.history != nil || chat.list.AtEnd() {
		t.Fatalf("new messages moved the reader: y %v -> %v", before.Y, after.Y)
	}
	shot(t, tt, "douyin-live-reading.png")
	tt.Scroll(x, y, 0, 10000)
	tt.Frame()
	a.addLiveMessages(chat, a.cur().list[0], liveScrollMessages(159, 2), time.Now())
	tt.Frame()
	latest := liveMessageBounds(t, tt, 160)
	if input, ok := tt.Find("直播评论内容"); !ok || latest.Y <= 0 || latest.Y+latest.H > input.Y || a.cur().idx != 0 || !chat.list.AtEnd() {
		t.Fatalf("did not resume following the live room at the bottom: latest=%v input=%v video=%d", latest, input, a.cur().idx)
	}
}

func TestLiveRoomHiddenGiftsKeepReadingAnchor(t *testing.T) {
	a, chat, tt := liveScrollRoom(false)
	chat.messages[0].GiftCount = 1
	chat.messages[4].GiftCount = 1
	a.liveHideGifts = true
	tt.Frame()
	row := liveMessageBounds(t, tt, 148)
	tt.Scroll(row.X+8, row.Y+2, 0, -10000)
	tt.Frame()
	first := liveMessageBounds(t, tt, 2)

	// Evicting just the hidden gift must not freeze the visible list.
	a.addLiveMessages(chat, a.cur().list[0], liveScrollMessages(151, 1), time.Now())
	tt.Frame()
	if got := liveMessageBounds(t, tt, 2); got.Y != first.Y || chat.history != nil {
		t.Fatalf("hidden gift eviction moved or froze the reader: y %v -> %v", first.Y, got.Y)
	}
	a.addLiveMessages(chat, a.cur().list[0], liveScrollMessages(152, 149), time.Now())
	tt.Frame()
	if got := liveMessageBounds(t, tt, 2); got.Y != first.Y || chat.history == nil || tt.HasText("评论 005") {
		t.Fatal("held history lost the reading position or showed a hidden gift")
	}
	if err := tt.Click("↓ 回到最新"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Advance(50 * time.Millisecond)
	if chat.history != nil || !chat.list.AtEnd() || !tt.HasText("评论 300") {
		t.Fatal("did not return to the filtered live tail")
	}
}

func TestLiveRoomHistorySurvivesFullTurnover(t *testing.T) {
	for _, action := range []string{"click", "scroll"} {
		t.Run(action, func(t *testing.T) {
			a, chat, tt := liveScrollRoom(false)
			row := liveMessageBounds(t, tt, 148)
			x, y := row.X+8, row.Y+2
			tt.Scroll(x, y, 0, -10000)
			tt.Frame()
			first := liveMessageBounds(t, tt, 1)
			for start := 151; start <= 450; start += 30 {
				a.addLiveMessages(chat, a.cur().list[0], liveScrollMessages(start, 30), time.Now())
				tt.Frame()
				if got := liveMessageBounds(t, tt, 1); got.Y != first.Y || len(chat.messages) != 150 || len(chat.history) != 150 {
					t.Fatalf("lost the oldest visible row or exceeded the history limit: y=%v live=%d held=%d", got.Y, len(chat.messages), len(chat.history))
				}
			}
			if action == "click" {
				if err := tt.Click("↓ 回到最新"); err != nil {
					t.Fatal(err)
				}
			} else {
				tt.Scroll(x, y, 0, 10000)
			}
			tt.Frame()
			tt.Advance(50 * time.Millisecond)
			if chat.history != nil || !chat.list.AtEnd() || tt.HasText("回到最新") || !tt.HasText("评论 450") || a.cur().idx != 0 {
				t.Fatal("the live tail did not replace the held messages")
			}
		})
	}
}

func TestLiveRoomWheelWhileReceivingMessages(t *testing.T) {
	a, chat, tt := liveScrollRoom(false)
	before := liveMessageBounds(t, tt, 144)
	x, y := before.X+14, before.Y+5
	tt.Wheel(x, y, 0, -80)
	for i := range 10 {
		tt.Advance(16 * time.Millisecond)
		a.addLiveMessages(chat, a.cur().list[0], liveScrollMessages(151+i, 1), time.Now())
		tt.Frame()
	}
	after := liveMessageBounds(t, tt, 144)
	if delta := after.Y - before.Y; delta < 79 || delta > 81 || chat.list.AtEnd() || a.cur().idx != 0 {
		t.Fatalf("incoming posts changed a wheel step of 80 to %v", delta)
	}
}

func TestLiveRoomWheelRapidReversal(t *testing.T) {
	a, chat, tt := liveScrollRoom(false)
	row := liveMessageBounds(t, tt, 144)
	x, y := row.X+16, row.Y+2
	for range 4 {
		tt.Wheel(x, y, 0, -80)
		tt.Advance(32 * time.Millisecond)
		if up := liveMessageBounds(t, tt, 144); up.Y <= row.Y {
			t.Fatal("upward wheel was ignored")
		}
		tt.Wheel(x, y, 0, 120)
		tt.Advance(200 * time.Millisecond)
		if !chat.list.AtEnd() || a.cur().idx != 0 {
			t.Fatal("reversing direction did not reach the end of the same room")
		}
	}
}
