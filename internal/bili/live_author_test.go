package bili

import "testing"

func TestChatUserSnapshot(t *testing.T) {
	ev, ok := parseLiveCommand([]byte(`{"cmd":"DANMU_MSG","info":[[0,0,0,123,0,0,0,0,0,0,0,0,0,0,0,{"user":{"base":{"face":"//i0.hdslb.com/avatar.jpg"},"medal":{"name":"海雀","level":8,"medal_icon":"https://i1.hdslb.com/icon.png"}}}],"hi",[1,"reader"]]}`))
	if !ok || ev.Author == nil || ev.Author.Avatar != "https://i0.hdslb.com/avatar.jpg" || len(ev.Author.Badges) != 1 || ev.Author.Badges[0].Icon == "" || ev.Author.Badges[0].Label != "海雀 8" {
		t.Fatalf("author %+v", ev.Author)
	}
	ev, ok = parseLiveCommand([]byte(`{"cmd":"DANMU_MSG","info":[[],"hi",[1,"reader"],[9,"海雀"]]}`))
	if !ok || ev.Author == nil || ev.Author.Badges[0].Label != "海雀 9" {
		t.Fatalf("legacy %+v", ev)
	}
}
