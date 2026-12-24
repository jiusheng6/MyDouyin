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
		if !tt.HasText("已保存登录") || tt.HasText("服务器已授权") || !tt.HasText("同步本机登录") {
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

func TestRemoteTikTokPendingReadback(t *testing.T) {
	const site = "https://media.example"
	for _, tc := range []struct {
		account remoteAccount
		want    string
	}{
		{remoteAccountState(false, ""), "未授权"},
		{remoteAccountState(true, "Video"), "服务器账号 V•••"},
		{remoteAccountState(true, ""), "待确认"},
		{remoteAccount{}, ttGrantPending},
	} {
		var a app
		r := &a.remote
		r.configure(remoteOptions{Origin: site})
		r.accounts = &remoteAccounts{}
		r.ttStatus = ttGrantPending
		r.finishAccountRead(site, r.accounts, remoteAccount{}, tc.account)
		card := ui.NewTester(func(c *ui.Context) { a.remotePlatformRow(&settingsUI{c: c}, remoteTikTok, true) }, 580, 160)
		card.Frame()
		if !card.HasText(tc.want) || tc.account.known && card.HasText(ttGrantPending) {
			t.Errorf("expected %q after readback, got %q", tc.want, card.Texts())
		}
	}
}

func TestRemoteServerCardReadback(t *testing.T) {
	testServerOrigin(t, "")
	for _, local := range []bool{true, false} {
		var a app
		a.remote.configure(remoteOptions{Origin: "https://media.example", LocalPanda: local, LocalTikTok: local})
		a.remote.pair = remotePairState{saved: true, checked: true, status: pairRemembered}
		a.remote.accounts = &remoteAccounts{
			panda: remoteAccountState(true, "Panda"),
			tt:    remoteAccount{known: true},
		}
		card := ui.NewTester(func(c *ui.Context) { a.remoteServerCard(&settingsUI{c: c}) }, 580, 660)
		card.Frame()
		if !card.HasText("服务器已授权") || !card.HasText("服务器账号 P•••") || !card.HasText("未授权") {
			t.Fatal("routes changed readback", card.Texts())
		}
		a.remote.accounts.tt = remoteAccountState(true, "")
		card.Frame()
		if !card.HasText("待确认") {
			t.Fatal("empty profile was not marked pending")
		}
	}
	for _, invalid := range []string{"", "A", "user@example.com", "https://example.com", "chat\nmessage", "\rAccount", "Account\t", "user\u202ename"} {
		if maskedRemoteAccount(invalid) != "" {
			t.Error("unsafe summary", invalid)
		}
	}
}
