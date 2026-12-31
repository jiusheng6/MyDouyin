package app

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"douyin/internal/dy"
	livepkg "douyin/internal/live"
)

// hallTestImages gives a's MyLive a picture for each https://img/0 to 9.
func hallTestImages(l *liveApp) {
	for i := range 10 {
		img := image.NewRGBA(image.Rect(0, 0, 160, 90))
		draw.Draw(img, img.Bounds(), image.NewUniform(color.RGBA{uint8(25 * i), 90, uint8(220 - 20*i), 255}), image.Point{}, draw.Src)
		l.img.m[fmt.Sprintf("https://img/%d", i)] = &picture{bmp: ui.NewBitmap(img)}
	}
}

// 直播大厅 goes from a platform through its areas to a room that plays, and
// back to look for another by its words, the room playing on (#1680).
func TestLiveHall(t *testing.T) {
	t.Parallel()
	env := newMyLiveTestEnv(t)
	rooms := func(p livepkg.Platform, area string) dy.Pager[livepkg.SearchRoom] {
		page := 0
		return func() (out []livepkg.SearchRoom, err error) {
			if page++; page > 2 {
				return nil, nil
			}
			for i := range 12 {
				n := page*12 - 12 + i
				out = append(out, livepkg.SearchRoom{
					Platform: p, RoomID: fmt.Sprint(3000 + n), Title: fmt.Sprintf("%s房间%d", area, n), Anchor: fmt.Sprintf("%s主播%d", livePlatformLabel(p), n),
					Category: area, Cover: fmt.Sprintf("https://img/%d", n%10), Avatar: fmt.Sprintf("https://img/%d", (n+3)%10), Online: 4095000, State: livepkg.StateLive,
				})
			}
			return out, nil
		}
	}
	env.backend.hotFn = func(p livepkg.Platform) dy.Pager[livepkg.SearchRoom] { return rooms(p, "推荐") }
	env.backend.areaFn = rooms
	env.backend.areas = []livepkg.Area{
		{Name: "网游竞技", Children: []livepkg.Area{{ID: "lol", Name: "英雄联盟"}, {ID: "cf", Name: "穿越火线"}}}, // as Huya's: no rooms of its own
		{ID: "yl", Name: "娱乐天地"},
	}
	env.backend.searchResults = []livepkg.SearchRoom{{Platform: livepkg.PlatformHuya, RoomID: "9", Title: "搜到的房间", Anchor: "搜到的主播", State: livepkg.StateLive}}
	env.a.switchMode(modeLive)
	env.settle()
	l := env.a.ml
	hallTestImages(l)
	click := func(label string) {
		t.Helper()
		if err := env.tt.Click(label); err != nil {
			t.Fatalf("%s: %v in %q", label, err, env.tt.Texts())
		}
		env.settle()
	}
	shows := func(want string) {
		t.Helper()
		if !env.tt.HasText(want) {
			t.Fatalf("no %q in %q", want, env.tt.Texts())
		}
	}

	click("打开直播大厅")
	shows("推荐房间0")
	if l.platformFilter != "" {
		t.Fatalf("the hall narrowed the subscriptions to %q", l.platformFilter)
	}
	click("网游竞技")
	shows("lol房间0")
	click("穿越火线")
	shows("cf房间0")
	shotTo(t, env.tt, "hall")
	for range 8 {
		env.tt.Scroll(700, 600, 0, 2000)
		env.settle()
	}
	shows("cf房间23")
	shows("没有更多了")

	click("虎牙主播22")
	if p := env.lastPlayer(); l.hall.open || p == nil || !l.cells[0].hasRoom() || l.cells[0].roomID != "3022" {
		t.Fatalf("a card played %+v, the hall open %v", l.cells[0].roomID, l.hall.open)
	}

	click("直播大厅")
	shows("cf房间23") // where it was left
	if !env.a.liveCellIsOccluded(l, 0) || env.lastPlayer().isClosed() {
		t.Fatal("the room under the hall is in its way, or stopped")
	}
	l.hall.query = "搜到"
	env.settle()
	click("搜索")
	shows("搜到的主播")
	click("返回大厅")
	shows("cf房间0")
	click("返回播放")
	if l.hall.open || env.a.liveCellIsOccluded(l, 0) {
		t.Fatal("not back at the room")
	}
}

// The subscriptions are listed under their groups with how many are on air,
// and a group folded stays so over a restart (#1680).
func TestLiveSidebarGroups(t *testing.T) {
	t.Parallel()
	env := newMyLiveTestEnv(t)
	env.a.switchMode(modeLive)
	env.settle()
	l := env.a.ml
	hallTestImages(l)
	for i, st := range []livepkg.LiveState{livepkg.StateOffline, livepkg.StateLive, livepkg.StateLive} {
		id := fmt.Sprint(100 + i)
		env.backend.statuses["huya:"+id] = livepkg.RoomStatus{Platform: livepkg.PlatformHuya, RoomID: id, Title: "标题" + id, Avatar: fmt.Sprintf("https://img/%d", i*3), State: st}
		if _, _, err := l.follows.Add(livepkg.Channel{Platform: livepkg.PlatformHuya, RoomID: id, Name: "主播" + id, Group: "LOL", GroupLocked: true}); err != nil {
			t.Fatal(err)
		}
	}
	env.a.liveRefreshStatuses()
	env.settle()
	shotTo(t, env.tt, "groups")
	on, okOn := env.tt.Find("标题102")
	off, okOff := env.tt.Find("标题100")
	if !env.tt.HasText("2/3") || !okOn || !okOff || on.Y > off.Y {
		t.Fatalf("on air %v, offline %v in %q", on, off, env.tt.Texts())
	}

	if err := env.tt.Click("LOL"); err != nil {
		t.Fatal(err)
	}
	env.settle()
	if env.tt.HasText("标题102") || !env.tt.HasText("2/3") {
		t.Fatalf("not folded: %q", env.tt.Texts())
	}
	again, err := livepkg.NewFollowStore(env.a.liveFollowsPath())
	if err != nil || !slices.Equal(again.CollapsedGroups(), []string{"LOL"}) {
		t.Fatalf("kept %v: %v", again.CollapsedGroups(), err)
	}
	l.rawInput = "主播100" // words typed find in a folded group
	env.settle()
	if !env.tt.HasText("标题100") || env.tt.HasText("标题102") {
		t.Fatalf("searching a folded group: %q", env.tt.Texts())
	}
}

// A group moves by its menu or by dragging its heading onto another's, stays
// there over a restart and a rename, and 未分组 stays last (#1680).
func TestLiveSidebarGroupOrder(t *testing.T) {
	t.Parallel()
	env := newMyLiveTestEnv(t)
	env.a.switchMode(modeLive)
	env.settle()
	l := env.a.ml
	ch, _, err := l.follows.Add(livepkg.Channel{Platform: livepkg.PlatformHuya, RoomID: "7", Name: "散户"})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := l.follows.Update(ch.ID, func(ch *livepkg.Channel) { ch.Group = "" }); err != nil {
		t.Fatal(err)
	}
	if err := l.follows.AddGroup("FPS"); err != nil {
		t.Fatal(err)
	}
	env.settle()
	listed := func(want ...string) {
		t.Helper()
		again, err := livepkg.NewFollowStore(env.a.liveFollowsPath())
		if err != nil {
			t.Fatal(err)
		}
		if got := again.Groups()[1:]; !slices.Equal(got, want) {
			t.Fatalf("groups %q, want %q", got, want)
		}
		y := float32(0)
		for _, g := range want { // no 未分组: a channel without a group is in 综合
			at, ok := env.tt.Find(g)
			if !ok || at.Y <= y {
				t.Fatalf("%s at %v under %v", g, at, y)
			}
			y = at.Y
		}
	}
	listed("LOL", "王者", "户外", "娱乐", "综合", "FPS")

	if err := env.tt.RightClick("FPS"); err != nil {
		t.Fatal(err)
	}
	if err := env.tt.ChooseMenuItem("上移"); err != nil {
		t.Fatal(err)
	}
	env.settle()
	listed("LOL", "王者", "户外", "娱乐", "FPS", "综合")

	from, _ := env.tt.Find("FPS")
	to, _ := env.tt.Find("LOL")
	env.tt.Press(from.X+5, from.Y+5)
	env.tt.Move(to.X+20, to.Y+20)
	env.tt.Move(to.X+5, to.Y+5)
	env.tt.Release(to.X+5, to.Y+5)
	env.settle()
	listed("FPS", "LOL", "王者", "户外", "娱乐", "综合")

	env.a.liveRenameGroup("FPS", "射击")
	env.a.liveDeleteGroup("王者")
	env.a.liveAddCustomGroup("新的")
	env.settle()
	listed("射击", "LOL", "户外", "娱乐", "综合", "新的")
	shotTo(t, env.tt, "group-order")
}
