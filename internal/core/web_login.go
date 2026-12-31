package core

import (
	"net/url"
	"slices"
	"strings"

	"golang.org/x/net/publicsuffix"

	"douyin/internal/plugin"
)

// WebLogin is a site's own login page a client can show in a web view, and how
// to tell that the user has signed in there; the client then posts the site's
// cookies (or TokenJS's token) to /auth/{mode}/import. Clients keep no table of
// their own: a mode signs in on every device by being listed here, a plugin by
// its manifest.
type WebLogin struct {
	Title string `json:"title,omitempty"` // "" is 网页登录
	Hint  string `json:"hint,omitempty"`
	URL   string `json:"url"`
	// Domains are the site's own, subdomains included, the main one first: only
	// their cookies are read.
	Domains []string `json:"domains"`
	// PopupHosts are where else its page may go: Google, QQ and other sign-ins.
	PopupHosts []string `json:"popupHosts,omitempty"`
	// SessionCookies are those any of which means signed in. With neither them nor
	// TokenJS, the client imports only when the user says the login is done.
	SessionCookies []string `json:"sessionCookies,omitempty"`
	// RequiredCookies must all be there too.
	RequiredCookies []string `json:"requiredCookies,omitempty"`
	// VisitorSession says visitors get a session cookie too, which the import turns down.
	VisitorSession bool `json:"visitorSession,omitempty"`
	// SettleSec is how long after the session cookie the site goes on writing others the core needs.
	SettleSec int `json:"settleSec,omitempty"`
	// TokenJS reads the login of a site that keeps a token in its page's storage,
	// "" while signed out; it is imported as {"token": …}. Built-in modes only.
	TokenJS string `json:"tokenJs,omitempty"`
	// UserAgent is the one to show the page with, "" for the client's own choice.
	UserAgent string `json:"userAgent,omitempty"`
	// NativeUserAgent asks for the system browser's, not a desktop one: Google
	// signs no one in on a page whose browser is not the one it says.
	NativeUserAgent bool `json:"nativeUserAgent,omitempty"`
	// Proxied asks for the page to go through Settings.ProxyURL, where that is set.
	Proxied bool `json:"proxied,omitempty"`
}

const topRightLogin = "向左滑动页面，点右上角的「登录」"

var qqAndWeibo = []string{"qq.com", "weibo.com"}

// webLogins are the built-in modes' login pages. MyLive has one per platform.
var webLogins = map[Mode][]WebLogin{
	ModeDouyin: {{URL: "https://www.douyin.com/user/self", Domains: []string{"douyin.com"}, SessionCookies: []string{"sessionid"}}},
	ModeTikTok: {{URL: "https://www.tiktok.com/login", Domains: []string{"tiktok.com"}, SessionCookies: []string{"sessionid", "sessionid_ss", "sid_tt"}, Proxied: true}},
	ModeYouTube: {{
		Title: "Google 网页登录", URL: "https://accounts.google.com/ServiceLogin?service=youtube&hl=zh-CN&continue=https%3A%2F%2Fwww.youtube.com%2F",
		Domains: []string{"youtube.com"},
		// Google signs in on the country's own domain too, on its way to YouTube.
		PopupHosts:     []string{"google.com", "gstatic.com", "google.com.hk", "google.com.tw", "google.com.sg", "google.co.jp", "google.co.kr", "google.co.uk", "google.de"},
		SessionCookies: []string{"SAPISID", "__Secure-3PAPISID"}, SettleSec: 2, NativeUserAgent: true, Proxied: true,
	}},
	ModeFanqie: {{
		URL: "https://fanqienovel.com/main/writer/login", Domains: []string{"fanqienovel.com"},
		SessionCookies: []string{"sessionid", "sessionid_ss", "sid_tt", "sid_guard", "sid_ucp_v1", "ssid_ucp_v1", "tt_sessionid", "uid_tt", "uid_tt_ss"},
	}},
	ModeXimalaya: {{
		URL: "https://passport.ximalaya.com/page/web/login", Domains: []string{"ximalaya.com"},
		SessionCookies: []string{"1&_token", "1%26_token", "_token"},
	}},
	ModeBili: {{URL: "https://passport.bilibili.com/login", Domains: []string{"bilibili.com"}, SessionCookies: []string{"SESSDATA"}}},
	ModeLive: {
		{
			Title: "虎牙网页登录", Hint: topRightLogin,
			URL: "https://www.huya.com/", Domains: []string{"huya.com"}, PopupHosts: qqAndWeibo,
			SessionCookies: []string{"udb_biztoken", "udb_l", "udb_n"}, SettleSec: 3,
		},
		{
			Title:   "斗鱼网页登录",
			URL:     "https://passport.douyu.com/index/login?passport_reg_callback=PASSPORT_REG_SUCCESS_CALLBACK&passport_login_callback=PASSPORT_LOGIN_SUCCESS_CALLBACK&passport_close_callback=PASSPORT_CLOSE_CALLBACK&passport_dp_callback=PASSPORT_DP_CALLBACK&type=login&client_id=1&state=https%3A%2F%2Fwww.douyu.com%2F",
			Domains: []string{"douyu.com"}, PopupHosts: qqAndWeibo,
			SessionCookies: []string{"acf_auth", "wan_auth37wan"},
		},
	},
	ModeRenren: {{
		Hint: topRightLogin, URL: "https://mh.yichengwlkj.com/pc", Domains: []string{"yichengwlkj.com"},
		TokenJS: `(() => {
  const raw = localStorage.getItem("token") || sessionStorage.getItem("token") || "";
  let token = raw;
  try { const box = JSON.parse(raw); token = box && (box.value || box.token) || box; } catch {}
  return typeof token === "string" ? token.replace(/^bearer /i, "").trim() : "";
})()`,
	}},
}

// signInWays are the built-in modes' ways to sign in, as their Auth reports them.
var signInWays = map[Mode]AuthState{
	ModeDouyin:   {CanImport: true, MultiAccount: true}, // and by QR code while the client's web view answers
	ModeTikTok:   {CanImport: true},
	ModeHongguo:  {CanQR: true, MultiAccount: true},
	ModeBili:     {CanQR: true, CanImport: true, MultiAccount: true},
	ModeYouTube:  {CanQR: true, CanImport: true, MultiAccount: true},
	ModeRenren:   {CanQR: true, CanImport: true},
	ModeLive:     {CanImport: true},
	ModeFanqie:   {CanImport: true},
	ModeXimalaya: {CanQR: true, CanImport: true},
}

// signedOutState is what Auth would answer for a mode with no login that has not
// been built. Without it a mode never opened seemed to have no way to sign in.
func (c *Core) signedOutState(m Mode) AuthState {
	if pm, ok := c.pluginManifest(m); ok {
		return AuthState{
			CanQR:     pm.HasCapability(plugin.CapQRLogin),
			CanImport: len(pm.Capabilities) == 0 || pm.HasCapability(plugin.CapCookieAuth),
		}
	}
	st := signInWays[m]
	if m == ModeDouyin {
		st.CanQR = c.env.bridge != nil && c.env.bridge.Connected()
	}
	return st
}

// pluginWebLogins is the login page m's manifest gives. A plugin that also signs
// in by QR code gets one only when it names the cookies a login leaves: the
// loginUrl of such a plugin may be an API (微信读书).
func pluginWebLogins(m plugin.Manifest) []WebLogin {
	if !m.HasCapability(plugin.CapCookieAuth) {
		return nil
	}
	spec := plugin.AuthSpec{}
	if m.Auth != nil {
		spec = *m.Auth
	}
	if m.HasCapability(plugin.CapQRLogin) && len(spec.SessionCookies) == 0 {
		return nil
	}
	login := m.EffectiveLoginURL()
	u, err := url.Parse(login)
	if err != nil || !strings.EqualFold(u.Scheme, "https") || u.Hostname() == "" {
		return nil
	}
	var domains []string
	add := func(host string) {
		host = strings.Trim(strings.ToLower(strings.TrimSpace(host)), ".")
		if site, err := publicsuffix.EffectiveTLDPlusOne(host); err == nil && !slices.Contains(domains, site) {
			domains = append(domains, site)
		}
	}
	add(u.Hostname())
	if base, err := url.Parse(m.Network.BaseURL); err == nil {
		add(base.Hostname())
	}
	for _, d := range spec.CookieDomains {
		add(d)
	}
	if len(domains) == 0 {
		return nil
	}
	return []WebLogin{{
		URL: login, Domains: domains, PopupHosts: m.ExtraPopupHosts(),
		SessionCookies: spec.SessionCookies, RequiredCookies: spec.RequiredCookies, VisitorSession: spec.VisitorSession,
		UserAgent: m.Network.UserAgent, NativeUserAgent: spec.NativeUserAgent,
		Proxied: strings.EqualFold(strings.TrimSpace(m.Network.ProxyPolicy), "proxy"),
	}}
}
