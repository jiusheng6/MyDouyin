package live

import "testing"

func TestChatImageScope(t *testing.T) {
	for _, raw := range []string{"https://cdn.pandalive.co.kr.evil.org/a", "https://127.0.0.1/a", "https://a@cdn.pandalive.co.kr/a", "file:///x", "https://www.pandalive.co.kr:8080/x", "https://p.douyinpic.com/a"} {
		if a := NewChatAuthor(PlatformPandaLive, raw, ChatBadge{Icon: raw}); a != nil {
			t.Errorf("accepted %q", raw)
		}
	}
	if a := NewChatAuthor(PlatformBili, "//i0.hdslb.com/a", ChatBadge{Label: "房管", Icon: "data:text/plain,ignored"}); a == nil || a.Avatar != "https://i0.hdslb.com/a" || a.Badges[0].Label != "房管" || a.Badges[0].Icon != "" {
		t.Fatalf("unexpected author %+v", a)
	}
}
