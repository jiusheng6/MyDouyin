package plugin

import (
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestAuthSpecThirdPartyBundleIconsAndAuth(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	pluginsDir := t.TempDir()

	reg, err := NewRegistry(RegistryOptions{
		PluginsDir:     pluginsDir,
		ProfileDir:     t.TempDir(),
		DisableBuiltin: true,
	})
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}
	defer reg.Close()

	homeSVG := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><path d="M3 10.5 12 3l9 7.5V21H3z"/></svg>`
	homeActiveSVG := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="currentColor"><path d="M3 10.5 12 3l9 7.5V21H3z"/></svg>`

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
			"loginUrl": "https://pixelfed.social/auth/sign-in",
			"volatileCookies": ["pf_viewport", "pf_dpr"],
			"popupHosts": ["mastodon.social", ".oauth.fediverse.org"]
		},
		"capabilities": ["home", "catalog", "cookie_auth"],
		"channels": [
			{
				"id": "home",
				"title": "Home",
				"kind": "grid",
				"icon": "icons/home.svg",
				"activeIcon": "icons/home-active.svg"
			},
			{
				"id": "bad",
				"title": "Bad",
				"kind": "grid",
				"icon": "../escape.svg",
				"activeIcon": "icons/not-svg.png"
			}
		]
	}`

	installed, err := reg.Install(Bundle{
		ID:           "pixelfed",
		ManifestJSON: []byte(manifestJSON),
		Files: map[string][]byte{
			"plugin.js":             []byte(`export async function homeFeed() { return { sections: [] }; }`),
			"icons/home.svg":        []byte(homeSVG),
			"icons/home-active.svg": []byte(homeActiveSVG),
			"icons/not-svg.png":     []byte("PNG"),
		},
	})
	if err != nil {
		t.Fatalf("Install(pixelfed): %v", err)
	}

	if installed.Auth == nil || !installed.WebSignEnabled() {
		t.Fatalf("expected pixelfed WebSignEnabled=true, auth=%+v", installed.Auth)
	}
	if got := installed.EffectiveLoginURL(); got != "https://pixelfed.social/auth/sign-in" {
		t.Fatalf("EffectiveLoginURL = %q, want auth.loginUrl override", got)
	}
	if !installed.IsVolatileAuthCookie("PF_VIEWPORT") || !installed.IsVolatileAuthCookie("pf_dpr") {
		t.Fatal("expected declared volatileCookies to match case-insensitively")
	}
	if installed.IsVolatileAuthCookie("wd") {
		t.Fatal("explicit auth.volatileCookies must override legacy default wd")
	}
	hosts := installed.ExtraPopupHosts()
	if len(hosts) != 2 || hosts[0] != "mastodon.social" || hosts[1] != "oauth.fediverse.org" {
		t.Fatalf("ExtraPopupHosts = %v, want [mastodon.social oauth.fediverse.org]", hosts)
	}

	if string(installed.Icons["icons/home.svg"]) != homeSVG {
		t.Fatalf("Icons[icons/home.svg] = %q, want %q", string(installed.Icons["icons/home.svg"]), homeSVG)
	}
	if string(installed.Icons["icons/home-active.svg"]) != homeActiveSVG {
		t.Fatalf("Icons[icons/home-active.svg] = %q, want %q", string(installed.Icons["icons/home-active.svg"]), homeActiveSVG)
	}
	if _, ok := installed.Icons["icons/not-svg.png"]; ok {
		t.Fatal("non-svg channel icon must not be loaded into Manifest.Icons")
	}
	if len(installed.Icons) != 2 {
		t.Fatalf("expected exactly 2 SVG channel icons loaded, got %d (%v)", len(installed.Icons), installed.Icons)
	}

	inst, err := reg.Open("pixelfed")
	if err != nil {
		t.Fatalf("Open(pixelfed): %v", err)
	}
	chans, err := inst.Channels(context.Background())
	if err != nil {
		t.Fatalf("Channels: %v", err)
	}
	if len(chans) == 0 || chans[0].Icon != "icons/home.svg" || chans[0].ActiveIcon != "icons/home-active.svg" {
		t.Fatalf("Channels() did not preserve Icon/ActiveIcon: %+v", chans)
	}
}

func TestAuthSpecPreferWebQRWarmupAndClearCookies(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	reg, err := NewRegistry(RegistryOptions{
		PluginsDir:     t.TempDir(),
		ProfileDir:     t.TempDir(),
		DisableBuiltin: true,
	})
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}
	defer reg.Close()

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

	m, err := reg.Install(Bundle{
		ID:           "discourse",
		ManifestJSON: []byte(manifestJSON),
		Files: map[string][]byte{
			"plugin.js": []byte(`export async function homeFeed() { return { sections: [] }; }`),
		},
	})
	if err != nil {
		t.Fatalf("Install(discourse): %v", err)
	}

	if !m.PreferWebQROnly() {
		t.Fatal("expected PreferWebQROnly=true from auth.preferWebQR")
	}
	if got := m.WebQRWarmupURL("discourse.org"); got != "https://meta.discourse.org/latest" {
		t.Fatalf("WebQRWarmupURL = %q, want https://meta.discourse.org/latest", got)
	}
	if !m.ShouldClearWebQRCookie("discourse.org", "_t", ".meta.discourse.org") {
		t.Fatal("expected _t on matching domain to be cleared")
	}
	if !m.ShouldClearWebQRCookie("discourse.org", "_FORUM_SESSION", "meta.discourse.org") {
		t.Fatal("expected _forum_session to match case-insensitively")
	}
	if m.ShouldClearWebQRCookie("discourse.org", "device_trust", ".meta.discourse.org") {
		t.Fatal("expected unlisted cookie to be preserved when clearCookies is configured")
	}
	if m.ShouldClearWebQRCookie("discourse.org", "_t", ".other.org") {
		t.Fatal("expected cookie on unrelated domain not to be cleared")
	}

	// Explicit Auth with empty ClearCookies clears all cookies on target domain.
	clearAll := Manifest{ID: "zhihu", Auth: &AuthSpec{}}
	if !clearAll.ShouldClearWebQRCookie("zhihu.com", "d_c0", ".zhihu.com") {
		t.Fatal("explicit Auth with empty ClearCookies must be authoritative and clear matching cookies")
	}
	if clearAll.PreferWebQROnly() {
		t.Fatal("explicit Auth with PreferWebQR=false must be authoritative")
	}
	if clearAll.WebQRWarmupURL("zhihu.com") != "" {
		t.Fatal("explicit Auth with empty WarmupURL must be authoritative")
	}

	// Explicit Auth with WebSign=false overrides legacy ins ID fallback.
	insOff := Manifest{ID: "ins", Auth: &AuthSpec{WebSign: false}}
	if insOff.WebSignEnabled() {
		t.Fatal("explicit Auth with WebSign=false must override legacy ins fallback")
	}
}

func TestAuthSpecLegacyNilFallbacks(t *testing.T) {
	t.Parallel()
	ins := Manifest{ID: "ins"}
	if !ins.WebSignEnabled() {
		t.Fatal("nil Auth fallback for ins must enable WebSign")
	}
	if !ins.IsVolatileAuthCookie("wd") || !ins.IsVolatileAuthCookie("dpr") || !ins.IsVolatileAuthCookie("rur") {
		t.Fatal("nil Auth fallback must retain default volatile cookies wd/dpr/rur")
	}
	if ins.IsVolatileAuthCookie("sessionid") {
		t.Fatal("sessionid must not be volatile")
	}
	if hosts := ins.ExtraPopupHosts(); len(hosts) != 4 {
		t.Fatalf("nil Auth fallback ExtraPopupHosts = %v, want 4 default OAuth hosts", hosts)
	}

	zh := Manifest{
		ID:      "zhihu",
		Layout:  LayoutFeed,
		Network: NetworkPolicy{LoginURL: "https://www.zhihu.com/signin"},
	}
	if !zh.PreferWebQROnly() {
		t.Fatal("nil Auth fallback for LayoutFeed must prefer WebQR")
	}
	if got := zh.WebQRWarmupURL("zhihu.com"); got != "https://www.zhihu.com/explore" {
		t.Fatalf("nil Auth zhihu warmup = %q, want https://www.zhihu.com/explore", got)
	}
	if zh.ShouldClearWebQRCookie("zhihu.com", "d_c0", ".zhihu.com") {
		t.Fatal("nil Auth zhihu fallback must preserve d_c0")
	}
	if !zh.ShouldClearWebQRCookie("zhihu.com", "z_c0", ".zhihu.com") {
		t.Fatal("nil Auth zhihu fallback must clear z_c0")
	}

	other := Manifest{ID: "other"}
	if other.WebSignEnabled() || other.PreferWebQROnly() || other.WebQRWarmupURL("example.com") != "" {
		t.Fatalf("unexpected non-default auth behavior for generic manifest: %+v", other)
	}
	if !other.ShouldClearWebQRCookie("example.com", "sid", ".example.com") {
		t.Fatal("generic manifest with nil Auth should clear matching-domain cookies")
	}
}

func TestBuiltinInsAndZhihuAuthAndIcons(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	reg, err := NewRegistry(RegistryOptions{
		PluginsDir:     t.TempDir(),
		ProfileDir:     t.TempDir(),
		DisableBuiltin: true,
	})
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}
	defer reg.Close()

	insBundle, ok := BuiltinBundle("ins")
	if !ok {
		t.Fatal("builtin ins bundle missing")
	}
	insM, err := reg.Install(insBundle)
	if err != nil {
		t.Fatalf("Install(ins): %v", err)
	}
	if insM.Auth == nil || !insM.WebSignEnabled() {
		t.Fatalf("builtin ins missing auth.webSign: %+v", insM.Auth)
	}
	for _, ck := range []string{"wd", "dpr", "rur"} {
		if !insM.IsVolatileAuthCookie(ck) {
			t.Fatalf("builtin ins missing volatile cookie %q", ck)
		}
	}
	if len(insM.ExtraPopupHosts()) != 4 {
		t.Fatalf("builtin ins popupHosts = %v", insM.ExtraPopupHosts())
	}
	var homeIcon, videoIcon string
	for _, ch := range insM.Channels {
		switch ch.ID {
		case "home":
			homeIcon = ch.Icon
		case "video":
			videoIcon = ch.Icon
		}
	}
	if homeIcon != "icons/home.svg" || videoIcon != "icons/reels.svg" {
		t.Fatalf("builtin ins channel icons = home:%q video:%q", homeIcon, videoIcon)
	}
	for _, rel := range []string{"icons/home.svg", "icons/reels.svg"} {
		raw := string(insM.Icons[rel])
		if !strings.Contains(raw, "<svg ") || !strings.Contains(raw, `viewBox="0 0 24 24"`) {
			t.Fatalf("builtin ins icon %s missing valid 24x24 SVG markup: %q", rel, raw)
		}
	}

	zhBundle, ok := BuiltinBundle("zhihu")
	if !ok {
		t.Fatal("builtin zhihu bundle missing")
	}
	zhM, err := reg.Install(zhBundle)
	if err != nil {
		t.Fatalf("Install(zhihu): %v", err)
	}
	if zhM.Auth == nil || !zhM.PreferWebQROnly() {
		t.Fatalf("builtin zhihu missing auth.preferWebQR: %+v", zhM.Auth)
	}
	if got := zhM.WebQRWarmupURL("zhihu.com"); got != "https://www.zhihu.com/explore" {
		t.Fatalf("builtin zhihu warmupUrl = %q, want https://www.zhihu.com/explore", got)
	}
	for _, drop := range []string{"z_c0", "q_c1", "unlock_ticket", "gt_captcha_session"} {
		if !zhM.ShouldClearWebQRCookie("zhihu.com", drop, ".zhihu.com") {
			t.Fatalf("builtin zhihu must clear %q", drop)
		}
	}
	if zhM.ShouldClearWebQRCookie("zhihu.com", "d_c0", ".zhihu.com") {
		t.Fatal("builtin zhihu must preserve d_c0")
	}
}

func TestEffectiveWebLoginSpec(t *testing.T) {
	var m Manifest
	if err := json.Unmarshal([]byte(`{
		"id": "forum", "capabilities": ["home", "cookie_auth"],
		"network": {"baseUrl": "https://api.forum.example.com", "loginUrl": "https://www.example.com/login", "userAgent": "ForumApp/2"},
		"auth": {
			"webSign": true,
			"cookieDomains": [".Example.org", "127.0.0.1", "com"],
			"popupHosts": ["accounts.google.com", "github.com", "accounts.google.com", "nas.local"],
			"sessionCookies": [" sid "], "requiredCookies": ["sid", "csrf"], "visitorSession": true, "nativeUserAgent": true,
			"clearCookies": ["sid"]
		}
	}`), &m); err != nil {
		t.Fatal(err)
	}
	want := WebLoginSpec{
		LoginURL: "https://www.example.com/login", Domain: "example.com",
		ExtraDomains: []string{"example.org"}, OAuthDomains: []string{"accounts.google.com", "github.com"},
		SessionCookies: []string{"sid"}, RequiredCookies: []string{"sid", "csrf"}, VisitorSession: true, NativeUserAgent: true,
		UserAgent: "ForumApp/2", ClearCookies: []string{"sid"},
	}
	if got, ok := m.EffectiveWebLoginSpec(); !ok || !reflect.DeepEqual(got, want) {
		t.Fatalf("spec = %+v, %v\nwant   %+v", got, ok, want)
	}

	for _, tc := range []struct{ name, base, login string }{
		{"http", "https://example.com", "http://example.com/login"},
		{"userinfo", "https://example.com", "https://u:p@example.com/login"},
		{"api endpoint", "https://example.com", "https://example.com/api/me"},
		{"another site", "https://example.com", "https://example.net/login"},
		{"port", "https://example.com", "https://example.com:8443/login"},
		{"backslash", "https://example.com", `https://example.com\@evil.test/`},
		{"loopback", "https://127.0.0.1", "https://127.0.0.1/login"},
		{"private", "https://192.168.1.2", "https://192.168.1.2/login"},
		{"localhost", "https://localhost", "https://localhost/login"},
		{"local name", "https://nas.local", "https://nas.local/login"},
		{"no base", "", "https://example.com/login"},
	} {
		bad := m
		bad.Network.BaseURL, bad.Network.LoginURL = tc.base, tc.login
		if got, ok := bad.EffectiveWebLoginSpec(); ok {
			t.Errorf("%s: login page accepted: %+v", tc.name, got)
		}
	}
	noCookies := m
	noCookies.Capabilities = []string{CapHome}
	if _, ok := noCookies.EffectiveWebLoginSpec(); ok {
		t.Error("offered to a plugin that takes no cookies")
	}
	undeclared := m
	undeclared.Auth = nil
	if _, ok := undeclared.EffectiveWebLoginSpec(); ok {
		t.Error("offered to a plugin that declares no auth")
	}
}

// An official plugin installed before its manifest named the login cookies gets
// them from the manifest the app ships; what it does declare wins.
func TestEffectiveWebLoginSpecOfBuiltins(t *testing.T) {
	twitter := Manifest{ID: "twitter", Capabilities: []string{CapCookieAuth}, Network: NetworkPolicy{BaseURL: "https://x.com", LoginURL: "https://x.com/i/flow/login"}}
	spec, ok := twitter.EffectiveWebLoginSpec()
	if !ok || !slices.Equal(spec.RequiredCookies, []string{"auth_token", "ct0"}) || !slices.Equal(spec.ExtraDomains, []string{"twitter.com"}) {
		t.Fatalf("twitter = %+v, %v", spec, ok)
	}
	twitter.Auth = &AuthSpec{SessionCookies: []string{"new_token"}}
	if spec, _ = twitter.EffectiveWebLoginSpec(); !slices.Equal(spec.SessionCookies, []string{"new_token"}) || spec.RequiredCookies != nil {
		t.Fatalf("declared cookies lost to the fallback: %+v", spec)
	}
	xhs := Manifest{ID: "xhs", Capabilities: []string{CapCookieAuth}, Auth: &AuthSpec{CookieDomains: []string{"rednote.com"}},
		Network: NetworkPolicy{BaseURL: "https://edith.xiaohongshu.com", LoginURL: "https://www.xiaohongshu.com/login"}}
	if spec, ok = xhs.EffectiveWebLoginSpec(); !ok || !spec.VisitorSession || !slices.Equal(spec.SessionCookies, []string{"web_session"}) {
		t.Fatalf("xhs = %+v, %v", spec, ok)
	}
}

// Every official plugin that signs in by cookie names its login in its own
// manifest, which is all the apps and the companions go by.
func TestShippedManifestsDeclareTheirLogin(t *testing.T) {
	google := []string{"google.com", "googleusercontent.com", "gstatic.com", "apple.com", "icloud.com"}
	want := map[string]WebLoginSpec{
		"twitter": {
			LoginURL: "https://x.com/i/flow/login?redirect_after_login=%2F", Domain: "x.com", ExtraDomains: []string{"twitter.com"},
			OAuthDomains: google, SessionCookies: []string{"auth_token"}, RequiredCookies: []string{"auth_token", "ct0"}, NativeUserAgent: true,
		},
		"reddit": {
			LoginURL: "https://www.reddit.com/login/", Domain: "reddit.com", OAuthDomains: google,
			SessionCookies: []string{"reddit_session", "token_v2"}, VisitorSession: true, NativeUserAgent: true,
		},
		"ins": {
			LoginURL: "https://www.instagram.com/accounts/login/", Domain: "instagram.com",
			OAuthDomains: []string{"facebook.com", "google.com", "googleusercontent.com", "apple.com"}, SessionCookies: []string{"sessionid"},
		},
		"xhs": {
			LoginURL: "https://www.xiaohongshu.com/login", Domain: "xiaohongshu.com", ExtraDomains: []string{"rednote.com"},
			SessionCookies: []string{"web_session"}, VisitorSession: true,
			ClearCookies: []string{"web_session", "web_session_sec", "id_token", "customer-sso-sid", "access-token-creator.xiaohongshu.com", "galaxy_creator_session_id"},
		},
		"zhihu": {
			LoginURL: "https://www.zhihu.com/signin", Domain: "zhihu.com", OAuthDomains: []string{"qq.com", "weibo.com"},
			SessionCookies: []string{"z_c0"}, ClearCookies: []string{"z_c0", "q_c1", "unlock_ticket", "gt_captcha_session"},
		},
		"weread": {}, // signs in by QR code or cookie paste, no web login page
		"kanju": {
			LoginURL: "https://kanju.ai/", Domain: "kanju.ai", SessionCookies: []string{"ai_movie_session"}, VisitorSession: true,
			ExtraDomains: []string{"kanju43.com", "kanju93.com", "kanju1.com", "kanju42.com", "kanju45.com", "kanju50.com", "kanju90.com"},
		},
		"dongpian": {}, // has no login page to show, only a cookie to paste
	}
	for _, item := range SeedMarketItems() {
		m, ok := ShippedManifest(item.ID)
		if !ok {
			t.Errorf("%s has no shipped manifest", item.ID)
			continue
		}
		if !m.HasCapability(CapCookieAuth) {
			continue
		}
		spec, known := want[m.ID]
		if !known {
			t.Errorf("%s signs in by cookie: add the login it declares here", m.ID)
			continue
		}
		delete(want, m.ID)
		if m.Auth == nil || !m.Auth.declaresSession() {
			t.Errorf("%s does not name its login cookies in manifest.json", m.ID)
		}
		if got, _ := m.EffectiveWebLoginSpec(); !reflect.DeepEqual(got, spec) {
			t.Errorf("%s = %+v\nwant %+v", m.ID, got, spec)
		}
	}
	for id := range want {
		t.Errorf("%s is no longer an official cookie_auth plugin", id)
	}
}
