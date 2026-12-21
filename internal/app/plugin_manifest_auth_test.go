package app

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"douyin/internal/plugin"
)

func TestPluginManifestAuthThirdPartyWebSign(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	env := newPluginTestEnv(t)
	a, tt := env.a, env.tt
	t.Cleanup(a.pluginsClose)

	reg := a.ensurePluginRegistry()
	homeSVG := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75"><path d="M3 10.5 12 3l9 7.5V21H3z"/></svg>`
	manifestJSON := `{
		"id": "pixelfed",
		"version": "1.0.0",
		"name": "MyPixelfed",
		"label": "Pixelfed",
		"entry": "plugin.js",
		"network": {
			"baseUrl": "https://pixelfed.social",
			"loginUrl": "https://pixelfed.social/login"
		},
		"auth": {
			"webSign": true,
			"loginUrl": "https://pixelfed.social/accounts/sign-in",
			"volatileCookies": ["pf_view"],
			"popupHosts": ["mastodon.social"]
		},
		"capabilities": ["home", "catalog", "cookie_auth"],
		"channels": [
			{ "id": "home", "title": "首页", "kind": "grid", "icon": "icons/home.svg" }
		]
	}`
	scriptJS := `
let token = "";
export async function homeFeed() { return { sections: [] }; }
export async function importCookie(raw) {
  if (!String(raw || "").includes("pf_session=")) {
    throw new Error("missing pf_session");
  }
  token = String(raw);
}
export async function authStatus() {
  if (!token) return { signed_in: false, is_guest: true };
  return { signed_in: true, user_id: "42", nickname: "pixel_tester" };
}
export async function logout() { token = ""; }
`
	m, err := reg.Install(plugin.Bundle{
		ID:           "pixelfed",
		ManifestJSON: []byte(manifestJSON),
		Files: map[string][]byte{
			"plugin.js":      []byte(scriptJS),
			"icons/home.svg": []byte(homeSVG),
		},
	})
	if err != nil {
		t.Fatalf("Install(pixelfed): %v", err)
	}
	if _, err := ui.ParseSVG(m.Icons["icons/home.svg"]); err != nil {
		t.Fatalf("bundled pixelfed channel svg invalid: %v", err)
	}

	p := a.ensurePlugin("pixelfed")
	if p == nil {
		t.Fatal("ensurePlugin(pixelfed) returned nil")
	}
	if !pluginWebSignCapable(p) {
		t.Fatal("third-party plugin with auth.webSign=true must be pluginWebSignCapable")
	}
	loginURL, domain, ok := pluginWebSignSpec(p.manifest)
	if !ok || loginURL != "https://pixelfed.social/accounts/sign-in" || domain != "pixelfed.social" {
		t.Fatalf("pluginWebSignSpec = (%q, %q, %v)", loginURL, domain, ok)
	}

	// Popup allowlist is driven purely by manifest.auth.popupHosts + plugin domain.
	if !allowPluginWebSignPopupForManifest(p.manifest, "https://pixelfed.social/oauth", domain) {
		t.Fatal("same-domain popup must be allowed")
	}
	if !allowPluginWebSignPopupForManifest(p.manifest, "https://sub.mastodon.social/oauth/authorize", domain) {
		t.Fatal("custom popupHost must be allowed")
	}
	if allowPluginWebSignPopupForManifest(p.manifest, "https://www.facebook.com/dialog/oauth", domain) {
		t.Fatal("unlisted facebook.com must be rejected when auth.popupHosts is explicitly set")
	}
	if allowPluginWebSignPopupForManifest(p.manifest, "https://evil.example.com/phish", domain) {
		t.Fatal("unlisted third-party popup must be rejected")
	}

	// Volatile cookie filtering is driven purely by manifest.auth.volatileCookies.
	now := time.Now()
	_, fp1 := pluginWebSignCookieHeaderForManifest(p.manifest, []mygo.Cookie{
		{Name: "pf_view", Value: "1", Expires: now.Add(time.Hour)},
		{Name: "pf_guest", Value: "abc", Expires: now.Add(time.Hour)},
	}, now)
	_, fp2 := pluginWebSignCookieHeaderForManifest(p.manifest, []mygo.Cookie{
		{Name: "pf_view", Value: "2", Expires: now.Add(time.Hour)},
		{Name: "pf_guest", Value: "abc", Expires: now.Add(time.Hour)},
	}, now)
	if fp1 == "" || fp1 != fp2 {
		t.Fatalf("volatile cookie pf_view must not change fingerprint: fp1=%q fp2=%q", fp1, fp2)
	}
	_, fp3 := pluginWebSignCookieHeaderForManifest(p.manifest, []mygo.Cookie{
		{Name: "wd", Value: "1200x800", Expires: now.Add(time.Hour)},
		{Name: "pf_guest", Value: "abc", Expires: now.Add(time.Hour)},
	}, now)
	if fp3 == fp1 {
		t.Fatal("legacy wd cookie must not be treated as volatile when auth.volatileCookies excludes it")
	}

	// End-to-end WebSign flow through pluginOpenAuth for third-party plugin ID.
	var (
		mu    sync.Mutex
		phase int
	)
	oldAvail := pluginWebSignAvailableFn
	oldHeadless := pluginWebSignHeadlessPoll
	oldPoll := pluginWebSignPollInterval
	oldRead := pluginWebSignReadCookiesFn
	t.Cleanup(func() {
		pluginWebSignAvailableFn = oldAvail
		pluginWebSignHeadlessPoll = oldHeadless
		pluginWebSignPollInterval = oldPoll
		pluginWebSignReadCookiesFn = oldRead
	})
	pluginWebSignAvailableFn = func() bool { return true }
	pluginWebSignHeadlessPoll = true
	pluginWebSignPollInterval = 15 * time.Millisecond
	pluginWebSignReadCookiesFn = func(_ *mygo.Session, gotDomain string) ([]mygo.Cookie, error) {
		if gotDomain != "pixelfed.social" {
			t.Errorf("unexpected cookie domain %q", gotDomain)
		}
		mu.Lock()
		ph := phase
		mu.Unlock()
		if ph == 0 {
			return []mygo.Cookie{{Name: "pf_view", Value: "1"}}, nil
		}
		return []mygo.Cookie{
			{Name: "pf_view", Value: "2"},
			{Name: "pf_session", Value: "ok_tok"},
		}, nil
	}

	a.mode = p.mode()
	a.pluginOpenAuth(p)
	env.wait(t, "third-party webSign dialog ready", func() bool {
		return p.authOpen && p.webSign.cancel != nil && p.webSign.status != "正在准备网页登录…"
	})
	for _, want := range []string{"登录Pixelfed", "网页登录", "导入 Cookie"} {
		if _, ok := tt.Find(want); !ok {
			t.Fatalf("webSign dialog missing %q; texts=%q", want, tt.Texts())
		}
	}

	mu.Lock()
	phase = 1
	mu.Unlock()
	env.wait(t, "third-party webSign auto-harvest completes", func() bool {
		return !p.authOpen && p.authInfo.SignedIn && p.authInfo.Nickname == "pixel_tester"
	})
}

type stubThirdPartyQRPlugin struct {
	plugin.BaseInstance
	mu     sync.Mutex
	cookie string
}

func (s *stubThirdPartyQRPlugin) QRSessionStart(context.Context) (plugin.QRSessionStart, error) {
	return plugin.QRSessionStart{SessionID: "q1", QRURL: "https://meta.discourse.org/qr/1", ExpiresInSec: 60}, nil
}

func (s *stubThirdPartyQRPlugin) QRSessionPoll(context.Context, string) (plugin.QRSessionPoll, error) {
	return plugin.QRSessionPoll{Status: qrWaiting}, nil
}

func (s *stubThirdPartyQRPlugin) ImportCookie(raw string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cookie = raw
	return nil
}

func (s *stubThirdPartyQRPlugin) AuthStatus(context.Context) (plugin.AuthInfo, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return plugin.AuthInfo{SignedIn: strings.Contains(s.cookie, "_t="), Nickname: "disc_user"}, nil
}

func TestPluginManifestAuthThirdPartyWebQR(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	origAvail, origHasWin := pluginWebViewAvailableFn, pluginHasWindowFn
	t.Cleanup(func() {
		pluginWebViewAvailableFn = origAvail
		pluginHasWindowFn = origHasWin
	})
	pluginWebViewAvailableFn = func() bool { return true }
	pluginHasWindowFn = func(*app) bool { return true }

	env := newPluginTestEnv(t)
	a, tt := env.a, env.tt
	t.Cleanup(a.pluginsClose)

	reg := a.ensurePluginRegistry()
	manifestJSON := `{
		"id": "discourse",
		"version": "1.0.0",
		"name": "MyDiscourse",
		"label": "Discourse",
		"entry": "plugin.js",
		"network": {
			"baseUrl": "https://meta.discourse.org",
			"loginUrl": "https://meta.discourse.org/login"
		},
		"auth": {
			"preferWebQR": true,
			"warmupUrl": "https://meta.discourse.org/latest",
			"clearCookies": ["_t", "_forum_session"]
		},
		"capabilities": ["home", "cookie_auth", "qr_login"]
	}`
	m, err := reg.Install(plugin.Bundle{
		ID:           "discourse",
		ManifestJSON: []byte(manifestJSON),
		Files: map[string][]byte{
			"plugin.js": []byte(`export async function homeFeed() { return { sections: [] }; }`),
		},
	})
	if err != nil {
		t.Fatalf("Install(discourse): %v", err)
	}

	fake := &stubThirdPartyQRPlugin{BaseInstance: plugin.BaseInstance{M: m}}
	p := newPluginApp("discourse", m, fake, nil, "")
	a.plugins = map[string]*pluginApp{"discourse": p}
	a.mode = p.mode()

	if !pluginWebQRPreferredOnly(p, true) {
		t.Fatal("non-feed plugin with auth.preferWebQR=true must prefer WebQR only")
	}
	if got := p.manifest.WebQRWarmupURL("discourse.org"); got != "https://meta.discourse.org/latest" {
		t.Fatalf("WebQRWarmupURL = %q", got)
	}
	if !p.manifest.ShouldClearWebQRCookie("discourse.org", "_t", ".meta.discourse.org") {
		t.Fatal("expected _t to be cleared")
	}
	if p.manifest.ShouldClearWebQRCookie("discourse.org", "device_trust", ".meta.discourse.org") {
		t.Fatal("expected device_trust to be preserved")
	}

	a.pluginOpenAuth(p)
	tt.Frame()
	if !p.authOpen || !p.authByWeb {
		t.Fatalf("expected pluginOpenAuth to open WebQR tab directly, authOpen=%v authByWeb=%v", p.authOpen, p.authByWeb)
	}
	if tt.HasText("扫码登录") || !tt.HasText("网页扫码") || !tt.HasText("导入 Cookie") {
		t.Fatalf("expected only 网页扫码 + 导入 Cookie tabs, texts=%q", tt.Texts())
	}
}

func TestPluginManifestAuthBuiltinInsAndZhihu(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	env := newPluginTestEnv(t)
	a := env.a
	t.Cleanup(a.pluginsClose)
	reg := a.ensurePluginRegistry()

	insBundle, ok := plugin.BuiltinBundle("ins")
	if !ok {
		t.Fatal("builtin ins bundle missing")
	}
	insM, err := reg.Install(insBundle)
	if err != nil {
		t.Fatalf("Install(ins): %v", err)
	}
	for _, rel := range []string{"icons/home.svg", "icons/reels.svg"} {
		if _, err := ui.ParseSVG(insM.Icons[rel]); err != nil {
			t.Fatalf("builtin ins icon %s failed ui.ParseSVG: %v", rel, err)
		}
	}
	insApp := a.ensurePlugin("ins")
	if !pluginWebSignCapable(insApp) {
		t.Fatal("builtin ins must be pluginWebSignCapable via manifest auth")
	}

	zhBundle, ok := plugin.BuiltinBundle("zhihu")
	if !ok {
		t.Fatal("builtin zhihu bundle missing")
	}
	zhM, err := reg.Install(zhBundle)
	if err != nil {
		t.Fatalf("Install(zhihu): %v", err)
	}
	zhApp := newPluginApp("zhihu", zhM, &stubThirdPartyQRPlugin{BaseInstance: plugin.BaseInstance{M: zhM}}, nil, "")
	if !pluginWebQRPreferredOnly(zhApp, true) {
		t.Fatal("builtin zhihu must be pluginWebQRPreferredOnly via manifest auth")
	}
}
