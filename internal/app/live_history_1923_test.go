package app

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/hub"
	livepkg "douyin/internal/live"
)

// #1923: a streamer on air shows for how long, about as wide as 未开播, and one
// whose platform does not say, or who is off air, shows no made-up time.
func TestLiveSidebarOnAirTime1923(t *testing.T) {
	env := newMyLiveTestEnv(t)
	a := env.a
	l := a.ensureLive()
	now := env.clock
	add := func(p livepkg.Platform, id, name string, state livepkg.LiveState, start time.Time) {
		t.Helper()
		if _, _, err := l.follows.Add(livepkg.Channel{Platform: p, RoomID: id, Name: name, Group: "娱乐", RemarkLocked: true, GroupLocked: true}); err != nil {
			t.Fatal(err)
		}
		env.backend.statuses[string(p)+":"+id] = livepkg.RoomStatus{Platform: p, RoomID: id, Anchor: name, Title: "第一天开播新人主播", State: state, StartedAt: start}
	}
	add(livepkg.PlatformHuya, "1", "书香、雪雪", livepkg.StateLive, now.Add(-135*time.Minute))
	add(livepkg.PlatformDouyin, "2", "一只小耳朵今天也要早点睡", livepkg.StateLive, now.Add(-7*time.Minute))
	add(livepkg.PlatformDouyu, "3", "全天电台", livepkg.StateLive, now.Add(-270*time.Hour))
	add(livepkg.PlatformSOOP, "sleepy", "没有时间的平台", livepkg.StateLive, time.Time{})
	add(livepkg.PlatformHuya, "4", "果果宝宝", livepkg.StateOffline, now.Add(-50*time.Hour))
	a.switchMode(modeLive)
	env.settle()
	a.liveOpenRoomInSlot(0, livepkg.PlatformHuya, "1", "", "", "", "")
	env.settle()
	for _, s := range []string{"2h15m", "7m", "11d6h", "播放中", "已播", "未开播"} {
		if !env.tt.HasText(s) {
			t.Errorf("no %q in %q", s, env.tt.Texts())
		}
	}
	for _, s := range []string{"2d2h", "0m", "00:00"} {
		if env.tt.HasText(s) {
			t.Errorf("%q shows", s)
		}
	}
	since, _ := env.tt.Find("2h15m")
	off, _ := env.tt.Find("未开播")
	if since.W > off.W+8 { // less than one character
		t.Errorf("the time is %v wide, 未开播 %v: it takes the name's room", since.W, off.W)
	}
	saveLiveShot(t, env.tt, "1923-on-air")
}

// #1923: 历史记录 lists the rooms watched, each once, the last first, and
// opens, removes and clears them; it is there after a restart.
func TestLiveHistoryTab1923(t *testing.T) {
	env := newMyLiveTestEnv(t)
	a := env.a
	a.switchMode(modeLive)
	env.settle()
	watch := func(p livepkg.Platform, id, name string) {
		t.Helper()
		env.advance(20 * time.Minute)
		a.liveOpenRoomInSlot(0, p, id, name+"的直播间", name, fmt.Sprintf("https://cover/%s", id), "")
		env.settle()
	}
	watch(livepkg.PlatformHuya, "1001", "虎牙主播1001")
	watch(livepkg.PlatformDouyin, "2002", "抖音主播2002")
	watch(livepkg.PlatformBili, "3003", "B站主播3003")
	watch(livepkg.PlatformHuya, "1001", "虎牙主播1001")
	a.hub.Record(hub.Item{Source: hub.Bili, ID: "BV1", Title: "不是直播", WatchedAt: env.clock})
	names := func() (out []string) {
		for _, w := range a.liveHistory(a.ml.platformFilter) {
			out = append(out, w.room.Name)
		}
		return out
	}
	check := func(want ...string) {
		t.Helper()
		if got := names(); fmt.Sprint(got) != fmt.Sprint(want) {
			t.Fatalf("history %q, want %q", got, want)
		}
	}
	click := func(label string) {
		t.Helper()
		if err := env.tt.Click(label); err != nil {
			t.Fatalf("%s: %v in %q", label, err, env.tt.Texts())
		}
		env.settle()
	}
	check("虎牙主播1001", "B站主播3003", "抖音主播2002")

	a.liveCloseCell(0)
	click("历史记录")
	for i, id := range []string{"1001", "2002", "3003"} {
		img := image.NewRGBA(image.Rect(0, 0, 160, 90))
		draw.Draw(img, img.Bounds(), image.NewUniform(color.RGBA{uint8(80 * i), 90, 180, 255}), image.Point{}, draw.Src)
		a.ml.img.m["https://cover/"+id] = &picture{bmp: ui.NewBitmap(img)}
	}
	env.settle()
	saveLiveShot(t, env.tt, "1923-history")
	click("抖音主播2002")
	if c := a.ml.cells[0]; c.platform != livepkg.PlatformDouyin || c.roomID != "2002" {
		t.Fatalf("clicking 抖音主播2002 opened %s %s", c.platform, c.roomID)
	}
	check("抖音主播2002", "虎牙主播1001", "B站主播3003")

	r, ok := env.tt.Find("B站主播3003")
	if !ok {
		t.Fatal("B站主播3003 not listed")
	}
	env.tt.Move(r.X+20, r.Y+10)
	env.settle()
	saveLiveShot(t, env.tt, "1923-history-hover")
	click("从历史记录移除")
	check("抖音主播2002", "虎牙主播1001")

	// Kept on disk, as the hub's timeline.
	if err := a.hub.Flush(); err != nil {
		t.Fatal(err)
	}
	a.openHubLog()
	check("抖音主播2002", "虎牙主播1001")

	a.ml.platformFilter = livepkg.PlatformHuya
	env.settle()
	click("清空历史记录")
	check("虎牙主播1001") // asks first
	click("确认删除")
	check()
	a.ml.platformFilter = ""
	check("抖音主播2002")
	env.advance(10 * time.Second)
	click("清空历史记录")
	click("确认删除")
	check()
	if !env.tt.HasText("还没有观看记录") {
		t.Fatalf("no empty state: %q", env.tt.Texts())
	}
	if _, kept := a.hub.Get(hub.Bili, "BV1"); !kept {
		t.Fatal("clearing the live history took a Bilibili video's record")
	}
}

// Clearing asks for the rooms listed then: another platform or list on the way
// to the second click asks again, and never clears more than was asked for.
func TestLiveHistoryClearAsksPerList(t *testing.T) {
	env := newMyLiveTestEnv(t)
	a := env.a
	a.switchMode(modeLive)
	env.settle()
	a.liveOpenRoomInSlot(0, livepkg.PlatformHuya, "1001", "", "虎牙主播", "", "")
	env.settle()
	a.liveOpenRoomInSlot(0, livepkg.PlatformDouyin, "2002", "", "抖音主播", "", "")
	env.settle()
	a.liveCloseCell(0)
	click := func(label string) {
		t.Helper()
		if err := env.tt.Click(label); err != nil {
			t.Fatalf("%s: %v in %q", label, err, env.tt.Texts())
		}
		env.settle()
	}
	for _, away := range [][]string{
		{"全平台"},
		{"抖音"},
		{"全平台", "虎牙"},
		{"我的订阅", "历史记录"},
		{"热门直播", "历史记录"},
	} {
		click("历史记录")
		click("虎牙")
		click("清空历史记录")
		if !env.tt.HasText("确认") {
			t.Fatalf("%v: the first click did not ask", away)
		}
		for _, label := range away {
			click(label)
		}
		if env.tt.HasText("确认") {
			t.Fatalf("%v: still armed", away)
		}
		click("清空历史记录") // asks again
		if got := a.liveHistory(""); len(got) != 2 {
			t.Fatalf("%v: %d rooms left of 2", away, len(got))
		}
		env.advance(2 * liveConfirmFor)
	}
	click("虎牙")
	click("清空历史记录")
	click("确认删除")
	if got := a.liveHistory(""); len(got) != 1 || got[0].room.Platform != livepkg.PlatformDouyin {
		t.Fatalf("clearing 虎牙 left %+v", got)
	}
}
