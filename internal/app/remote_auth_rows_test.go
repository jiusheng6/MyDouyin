package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestRemoteServerCardCustomActions(t *testing.T) {
	testServerOrigin(t, "")
	a := &app{}
	a.remote.configure(remoteOptions{Origin: "https://media.example.com:8443"})
	a.remote.pair = remotePairState{saved: true, checked: true, status: pairRemembered}
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() { a.remoteServerCard(&settingsUI{c: c}) })
	}, 580, 660)
	for _, width := range []int{580, 352} {
		tt.SetSize(width, 660)
		tt.Frame()
		var right float32
		for _, label := range []string{"解除绑定", "PandaLive 管理授权", "TikTok 管理授权"} {
			action, ok := tt.AccessByRole(ui.RoleButton, label)
			r := action.Bounds
			if !ok || r.W <= 0 || r.X < 0 || r.X+r.W > float32(width) || right != 0 && r.X+r.W != right {
				t.Errorf("width %d: %q bounds %+v, right edge %v", width, label, r, right)
			}
			right = r.X + r.W
		}
		if !tt.HasText("已保存登录") || tt.HasText("服务器已授权") || tt.HasText("授权一次") {
			t.Fatalf("pairing should not imply platform access: %q", tt.Texts())
		}
	}
	a.remote.draft = "http://media.example.com"
	a.checkRemoteServer()
	tt.Frame()
	if !tt.HasText("非加密 HTTP") || tt.HasText("管理授权") || a.remote.busy {
		t.Fatal("stale actions or missing HTTP warning")
	}
}

func TestRemoteServerCardPlatformStatus(t *testing.T) {
	testServerOrigin(t, "https://media.example.com")
	a := &app{}
	a.remote.configure(remoteOptions{})
	tt := ui.NewTester(func(c *ui.Context) { a.remotePandaRow(&settingsUI{c: c}) }, 480, 220)
	for _, tc := range []struct{ message, want string }{
		{"正在授权 PandaLive…", "正在授权"}, {remotePandaFailed, "请检查"}, {remotePandaCheck, "待确认"}, {remotePandaDone, "服务器已授权"},
	} {
		a.remote.pandaStatus = tc.message
		tt.Frame()
		if _, ok := tt.Find(tc.want); !ok || !tt.HasText(tc.message) {
			t.Errorf("status %q: %q", tc.want, tt.Texts())
		}
	}
}
