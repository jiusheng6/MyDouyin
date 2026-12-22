package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestLocalTikTokLoginReturnsToNetworkWithoutGrant(t *testing.T) {
	server := &serverTT{}
	a := &app{mode: modeTikTok, tt: server, posted: make(chan func(), 2)}
	a.remote.options = remoteOptions{Origin: remoteJapan, LocalYouTube: true}
	opts := a.remote.options
	w := &a.ttWeb
	*w = ttWeb{a: a, layout: true, login: true, localAuth: true, dialogID: 2}
	// A stale completion for the same WebView cannot close the new login.
	w.finishDialog(nil, 1, func() { t.Fatal("stale login callback") })
	(<-a.posted)()
	if !w.layout || !w.localAuth {
		t.Fatal("previous login closed the active dialog")
	}
	w.finishDialog(nil, 2, func() { a.tikTokLoginSaved(true) })
	(<-a.posted)()
	if w.layout || w.localAuth || w.login || !a.settingsOpen || a.settingsPage != settingsNetwork ||
		a.remote.ttStatus != "本机已登录，请点击「同步本机登录」" {
		t.Fatal("local login did not return to network settings with an explicit authorization prompt")
	}
	if a.tt != server || a.signedIn || a.remote.options != opts || a.remote.busy || a.remote.confirm != "" {
		t.Fatal("local login must not change the server session, routing or grant")
	}
}

func TestLocalTikTokLoginDialogCancel(t *testing.T) {
	a := &app{mode: modeLive, posted: make(chan func(), 1)}
	w := &a.ttWeb
	*w = ttWeb{a: a, layout: true, login: true, localAuth: true, importOpen: true}
	tt := ui.NewTester(a.localTikTokLoginDialog, 920, 720)
	tt.Frame()
	if !tt.HasText(tl("密码登录")) || !tt.HasText(tl("二维码")) ||
		tt.HasText(tl("导入 Cookie")) || tt.HasText(tl("从剪贴板导入")) || tt.HasText(tl("浏览器通行密钥登录")) {
		t.Fatal("settings login should only offer in-app login methods")
	}
	w.finishDialog(nil, w.dialogID, func() { t.Fatal("canceled login callback") })
	if err := tt.Click(tl("取消")); err != nil {
		t.Fatal(err)
	}
	(<-a.posted)()
	if w.layout || w.login || w.localAuth || !a.settingsOpen || a.settingsPage != settingsNetwork ||
		a.mode != modeLive || a.remote.ttStatus != "" || a.remote.busy {
		t.Fatal("cancel should return to network settings without changing state")
	}
}
