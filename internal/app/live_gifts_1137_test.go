package app

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/dy"
)

// #1137: 屏蔽礼物 at the top of a Douyin live room's chat leaves the gifts
// that flood it out, chat and the user's own comments shown as before; off
// again, the gifts come back. The choice is the setting 屏蔽直播礼物消息, kept
// across a restart.
func TestDouyinLiveChatHidesGifts1137(t *testing.T) {
	file := filepath.Join(t.TempDir(), "settings.json")
	a := &app{}
	a.loadSettings(file)
	chat := &liveRoomView{room: &dy.Live{WebRID: "1"}, signedIn: true, started: time.Now()}
	a.addLiveMessages(chat, &slot{}, []dy.LiveMessage{
		{ID: 1, User: "鼓瑟", Text: "点亮粉丝团", GiftCount: 1},
		{ID: 2, User: "袁少", Text: "打他过来重庆做菜"},
		{ID: 3, User: "Hoshion", Text: "粉丝团灯牌", GiftCount: 1},
	}, time.Now())
	a.addLiveMessages(chat, &slot{}, []dy.LiveMessage{{ID: 4, User: "我", Text: "主播好"}}, time.Now()) // as sendLiveComment adds one
	tt := ui.NewTester(func(c *ui.Context) { a.liveMessagePanel(c, chat) }, 360, 640)
	tt.Frame()
	gift, line, mine := "鼓瑟 送出 点亮粉丝团 ×1", "袁少：打他过来重庆做菜", "我：主播好"
	if !tt.HasText(gift) || !tt.HasText(line) {
		t.Fatalf("before: texts %q", tt.Texts())
	}

	if err := tt.Click(tl("屏蔽礼物")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.liveHideGifts || tt.HasText(gift) || tt.HasText("Hoshion 送出 粉丝团灯牌 ×1") || !tt.HasText(line) || !tt.HasText(mine) {
		t.Fatalf("屏蔽礼物 on: hide %v, texts %q", a.liveHideGifts, tt.Texts())
	}
	flushTestSettings(t, a)
	next := &app{}
	next.loadSettings(file)
	if !next.liveHideGifts {
		t.Fatal("屏蔽礼物 not kept across a restart")
	}

	if err := tt.Click(tl("屏蔽礼物")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.liveHideGifts || !tt.HasText(gift) {
		t.Fatalf("屏蔽礼物 off: hide %v, texts %q", a.liveHideGifts, tt.Texts())
	}
}

// #1137: the live chat drawer, B站 live's, keeps to 屏蔽直播礼物消息 as well.
func TestLiveChatDrawerHidesGifts1137(t *testing.T) {
	a := &app{}
	var list ui.ListState
	items := []liveChatItem{
		{Key: 1, Kind: liveChatGift, User: "甲", GiftName: "小心心", GiftNum: 3},
		{Key: 2, Kind: liveChatMessage, User: "乙", Text: "晚上好"},
	}
	tt := ui.NewTester(func(c *ui.Context) {
		a.liveChatDrawer(c, liveChatDrawerSpec{Key: "d", Connected: true, List: &list, Items: items})
	}, 360, 640)
	tt.Frame()
	gift, line := "甲 投喂了 小心心 ×3", "乙：晚上好"
	if !tt.HasText(gift) || !tt.HasText(line) {
		t.Fatalf("before: texts %q", tt.Texts())
	}
	a.liveHideGifts = true
	tt.Frame()
	if tt.HasText(gift) || !tt.HasText(line) {
		t.Fatalf("hidden: texts %q", tt.Texts())
	}
}
