package app

import (
	"fmt"
	"testing"
	"time"

	livepkg "douyin/internal/live"
)

// #1952: with 历史记录 showing, a room just opened is in view at its top,
// whether the list was at its top or scrolled down.
func TestLiveHistoryShowsRoomJustOpened1952(t *testing.T) {
	env := newMyLiveTestEnv(t)
	a := env.a
	a.switchMode(modeLive)
	env.settle()
	open := func(slot, id int) {
		t.Helper()
		env.advance(time.Minute)
		a.liveOpenRoomInSlot(slot, livepkg.PlatformHuya, fmt.Sprint(id), fmt.Sprintf("直播间%d", id), fmt.Sprintf("主播%d", id), "", "")
		env.settle()
	}
	for id := 100; id < 130; id++ {
		open(0, id)
	}
	if err := env.tt.Click("历史记录"); err != nil {
		t.Fatal(err)
	}
	env.settle()
	top, ok := env.tt.Find("虎牙主播128") // the second row
	if !ok {
		t.Fatalf("no history: %q", env.tt.Texts())
	}
	first := func(want int) {
		t.Helper()
		got, ok := env.tt.Find(fmt.Sprintf("虎牙主播%d", want))
		if !ok || got.X > top.X+10 || got.Y >= top.Y {
			t.Fatalf("主播%d is not at the top of 历史记录 (%v, %+v)", want, ok, got)
		}
	}
	first(129)
	open(0, 200)
	first(200)
	saveLiveShot(t, env.tt, "1952-at-top")

	for range 5 {
		env.tt.Scroll(top.X+20, top.Y+100, 0, 120)
		env.tt.Advance(300 * time.Millisecond)
		env.settle()
	}
	if _, shown := env.tt.Find("虎牙主播200"); shown {
		t.Fatal("the list did not scroll")
	}
	open(0, 201)
	first(201)
	saveLiveShot(t, env.tt, "1952-scrolled")
}
