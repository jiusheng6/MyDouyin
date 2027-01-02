package app

import (
	"testing"
	"time"

	"douyin/internal/dy"
	"github.com/egoist/mygo/ui"
)

func TestLiveCommentCopy(t *testing.T) {
	p := stub("直播", 1)
	s := p.list[0]
	s.v.Live, s.liveEntry = &dy.Live{WebRID: "123"}, livePicked
	a := withRoots(&app{pages: []*page{p}, signedIn: true})
	now := time.Now()
	chat := &liveRoomView{room: s.v.Live, signedIn: true, started: now, draft: "不要覆盖"}
	a.liveChat = chat
	a.addLiveMessages(chat, s, []dy.LiveMessage{
		{ID: 10, User: "阿文", Text: "晚上好[看] 👋", Badges: []dy.LiveBadge{{Kind: 1, Label: "荣誉 18"}}},
		{ID: 11, User: "阿华", Text: "小心心", GiftCount: 3},
		{ID: 12, User: "观众", Text: "可以选中这段文字"},
	}, now)
	tt := newTester(a)
	const first = "荣誉 18 阿文：晚上好[看] 👋"
	for _, tc := range []struct{ row, action, want string }{
		{first, "复制评论", "晚上好[看] 👋"},
		{first, "带昵称复制", "阿文：晚上好[看] 👋"},
		{first, "复制昵称", "阿文"},
		{"阿华 送出 小心心 ×3", "带昵称复制", "阿华：送出 小心心 ×3"},
	} {
		if err := tt.RightClick(tc.row); err != nil {
			t.Fatalf("%v %q", err, tt.Texts())
		}
		if err := tt.ChooseMenuItem(tc.action); err != nil || tt.Clipboard() != tc.want {
			t.Fatalf("%s: %v, got %q, menu %q", tc.action, err, tt.Clipboard(), tt.Menu())
		}
	}
	const line = "观众：可以选中这段文字"
	r, ok := tt.Find(line)
	if !ok {
		t.Fatal("missing chat row")
	}
	tt.Press(r.X+1, r.Y+r.H/2)
	tt.Move(r.X+r.W-1, r.Y+r.H/2)
	tt.Release(r.X+r.W-1, r.Y+r.H/2)
	tt.Key(ui.Cmd, ui.KeyC)
	if got := tt.Clipboard(); got != line || chat.draft != "不要覆盖" {
		t.Fatalf("drag-copy got %q, draft %q", got, chat.draft)
	}
}
