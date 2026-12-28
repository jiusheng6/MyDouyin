package dy

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestLiveBadgeCaptions(t *testing.T) {
	for _, tc := range []struct {
		kind, level     uint64
		name, alt, want string
	}{
		{51, 5, "", "Des Lv.5", "Des 5"},
		{7, 8, "粉丝团", "小星星 8", "小星星 8"},
		{7, 8, "520", "", "520 8"},
		{7, 12, "星光", "粉丝团", "星光 12"},
		{51, 4, "", "4级", "粉丝团 4"},
		{7, 0, "灯牌", "", "灯牌"},
		{27, 0, "房管", "", "房管"},
		{27, 0, "管理员", "房管", "房管"},
		{17, 0, "opaque-key", "", ""},
		{27, 0, "", "坏\n内容", ""},
		{7, 5, "坏\u202e内容", "", "粉丝团 5"},
	} {
		content := pb(nil).str(1, tc.name).uint(3, tc.level).str(4, tc.alt)
		got := decodeLiveBadge(pb(nil).uint(6, tc.kind).bytes(8, content))
		if got.Label != tc.want {
			t.Errorf("badge %+v = %+v", tc, got)
		}
	}
	long := pb(nil).str(1, strings.Repeat("星", 30)).uint(3, 12)
	b := decodeLiveBadge(pb(nil).uint(6, 51).bytes(8, long))
	if !strings.HasSuffix(b.Label, "… 12") || utf8.RuneCountInString(b.Label) != 16 || b.Kind != 7 {
		t.Fatalf("long fan badge lost level: %+v", b)
	}
}

func TestLiveMessagesGiftImage(t *testing.T) {
	for _, raw := range []string{"https://img.douyinpic.com.evil.invalid/a", "http://p.byteimg.com/a", "https://u@p.byteimg.com/a", "https://p.byteimg.com:8080/a"} {
		if liveGiftIconURL(raw) != "" {
			t.Errorf("accepted %q", raw)
		}
	}
	const icon = "https://p1.douyinpic.com/image.webp"
	image := pb(nil).str(1, "https://example.invalid/a").str(1, icon)
	gift := pb(nil).bytes(1, image).str(16, "小心心")
	payload := pb(nil).uint(6, 3).bytes(15, gift)
	message := pb(nil).str(1, "WebcastGiftMessage").bytes(2, payload)
	batch := pb(nil).bytes(1, message)
	got, err := LiveMessages(pb(nil).bytes(8, batch))
	if err != nil || len(got) != 1 || got[0].GiftIcon != icon || got[0].Text != "小心心" || got[0].GiftCount != 3 {
		t.Fatalf("gift = %+v, err = %v", got, err)
	}
}

func TestLiveChatAvatarAndMedalImages(t *testing.T) {
	const face = "https://p3.douyinpic.com/thumb.webp"
	const icon = "https://p6-webcast.douyinpic.com/fan.png"
	content := pb(nil).str(1, "粉丝团").uint(3, 9).str(4, "粉丝团等级9级勋章")
	medal := pb(nil).str(1, "https://127.0.0.1/").str(1, icon).uint(6, 7).bytes(8, content)
	honor := pb(nil).str(1, icon).uint(6, 1).bytes(8, pb(nil).uint(3, 22))
	user := pb(nil).str(3, "观众").bytes(9, pb(nil).str(1, face)).bytes(21, honor).bytes(21, medal)
	payload := pb(nil).bytes(2, user).str(3, "你好")
	batch := pb(nil).bytes(1, pb(nil).str(1, "WebcastChatMessage").bytes(2, payload))
	got, err := LiveMessages(pb(nil).bytes(8, batch))
	if err != nil || len(got) != 1 || got[0].Avatar != face || len(got[0].Badges) != 2 || got[0].Badges[0].Icon != icon || got[0].Badges[1] != (LiveBadge{Kind: 7, Label: "粉丝团 9", Icon: icon}) {
		t.Fatalf("chat = %+v, err = %v", got, err)
	}
}
