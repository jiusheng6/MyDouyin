package app

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"douyin/internal/plugin"
)

type qrStartFails struct{ plugin.Instance }

func (qrStartFails) QRSessionStart(context.Context) (plugin.QRSessionStart, error) {
	return plugin.QRSessionStart{}, errors.New("edith.xiaohongshu.com 没有响应")
}

func (qrStartFails) QRSessionPoll(context.Context, string) (plugin.QRSessionPoll, error) {
	return plugin.QRSessionPoll{}, nil
}

// #1098: the sign-in dialog said only 获取二维码失败, so neither the user nor
// the issue said why the code never came.
func TestPluginQRDialogSaysWhyTheCodeFailed(t *testing.T) {
	a := newPluginTestEnv(t).a
	p := newPluginApp("xhs", plugin.Manifest{ID: "xhs", Label: "小红书"}, qrStartFails{}, nil, "")
	a.plugins = map[string]*pluginApp{"xhs": p}
	p.authOpen = true
	a.pluginStartQR(p)
	drainPostedUntil(t, a, 5*time.Second, func() bool { return !p.qr.loading })
	if p.qr.status != qrFailed || !strings.Contains(p.qr.msg, "edith.xiaohongshu.com 没有响应") {
		t.Fatalf("status=%q msg=%q", p.qr.status, p.qr.msg)
	}
}

// qrCookiePlugin signs in by QR code or by a pasted cookie, as MyXHS does.
type qrCookiePlugin struct {
	plugin.BaseInstance
	mu     sync.Mutex
	polls  int
	cookie string
}

func (f *qrCookiePlugin) QRSessionStart(context.Context) (plugin.QRSessionStart, error) {
	return plugin.QRSessionStart{SessionID: "s1", QRURL: "https://www.xiaohongshu.com/mobile/login?qrId=1", ExpiresInSec: 180, Hint: "可用 小红书 App 或 微信 扫码登录"}, nil
}

func (f *qrCookiePlugin) QRSessionPoll(context.Context, string) (plugin.QRSessionPoll, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.polls++
	return plugin.QRSessionPoll{Status: qrWaiting}, nil
}

func (f *qrCookiePlugin) pollCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.polls
}

func (f *qrCookiePlugin) ImportCookie(raw string) error {
	if !strings.Contains(raw, "web_session=") {
		return errors.New("Error: 这段内容里没有 web_session，请在已登录的小红书网页上复制 Cookie 或 cURL")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cookie = raw
	return nil
}

func (f *qrCookiePlugin) AuthStatus(context.Context) (plugin.AuthInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return plugin.AuthInfo{SignedIn: f.cookie != "", Nickname: onOff(f.cookie != "", "Alice", "")}, nil
}

// #1153: a plugin that signs in by QR code or by cookie offers both in its
// dialog, the code first. 导入 Cookie stops the code's polling, takes a Copy
// as cURL, says why a paste is refused, and signs in as a scan would.
func TestPluginSignInDialogOffersCookieBesideQR(t *testing.T) {
	env := newPluginTestEnv(t)
	a, tt := env.a, env.tt
	fake := &qrCookiePlugin{}
	m := plugin.Manifest{ID: "xhs", Label: "小红书", Capabilities: []string{plugin.CapHome, plugin.CapQRLogin, plugin.CapCookieAuth}}
	fake.BaseInstance = plugin.BaseInstance{M: m}
	p := newPluginApp("xhs", m, fake, nil, "")
	a.plugins = map[string]*pluginApp{"xhs": p}
	a.mode = p.mode()
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatalf("%s: %v; texts %q", label, err, tt.Texts())
		}
		tt.Frame()
	}

	a.pluginOpenAuth(p)
	env.wait(t, "the code", func() bool { return p.qr.bmp != nil && fake.pollCount() > 0 })
	if _, ok := tt.Find("可用 小红书 App 或 微信 扫码登录"); !ok {
		t.Fatalf("no hint; texts %q", tt.Texts())
	}
	shot(t, tt, "xhs-signin-qr.png")

	click("导入 Cookie")
	if p.qr.cancel != nil || !p.authByCookie {
		t.Fatal("the code still polls under 导入 Cookie")
	}
	polls := fake.pollCount()
	p.cookieDraft = "a1=x; webId=y"
	click("保存会话")
	env.wait(t, "the refusal", func() bool { return !p.importing && p.authErr != "" })
	if !strings.HasPrefix(p.authErr, "这段内容里没有 web_session") || !p.authOpen {
		t.Fatalf("authErr=%q open=%v", p.authErr, p.authOpen)
	}
	shot(t, tt, "xhs-signin-cookie.png")

	p.cookieDraft = "curl 'https://edith.xiaohongshu.com/api/sns/web/v2/user/me' \\\n  -b 'a1=x; web_session=member'"
	click("保存会话")
	env.wait(t, "the sign-in", func() bool { return !p.authOpen })
	if _, ok := tt.Find("已登录小红书：Alice"); fake.cookie != "a1=x; web_session=member" || !p.authInfo.SignedIn || !ok {
		t.Fatalf("cookie=%q auth=%+v texts=%q", fake.cookie, p.authInfo, tt.Texts())
	}
	if fake.pollCount() != polls {
		t.Fatalf("the code polled %d more times behind 导入 Cookie", fake.pollCount()-polls)
	}

	// Opened again, the dialog starts on the code.
	p.authInfo = plugin.AuthInfo{}
	a.pluginOpenAuth(p)
	if p.authByCookie || p.qr.cancel == nil {
		t.Fatal("the dialog didn't open on the code")
	}
}
