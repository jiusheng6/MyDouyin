package plugin

import (
	"encoding/json"
	"net"
	"net/url"
	"path"
	"slices"
	"strings"
	"sync"

	"golang.org/x/net/idna"
	"golang.org/x/net/publicsuffix"
)

// AuthSpec declares plugin-owned authentication behavior in manifest.json so
// plugins can enable built-in web sign-in, prefer embedded WebView QR login,
// configure warmup URLs, choose which cookies to clear or ignore as volatile,
// and allowlist OAuth popup hosts without editing Go host code. CookieDomains
// are the other sites its web sign-in may end on: 小红书 sends an account of
// the international edition to rednote.com (#1563).
//
// SessionCookies, RequiredCookies, VisitorSession and NativeUserAgent are for the
// phone and tablet apps, which sign in on the login page of any cookie_auth
// plugin: any of SessionCookies means signed in, along with all RequiredCookies.
// Without SessionCookies the user has to tap 完成. VisitorSession says visitors
// get a session cookie too; NativeUserAgent asks for the system browser's user
// agent, which Google's sign-in wants.
type AuthSpec struct {
	WebSign         bool     `json:"webSign,omitempty"`
	PreferWebQR     bool     `json:"preferWebQR,omitempty"`
	LoginURL        string   `json:"loginUrl,omitempty"`
	WarmupURL       string   `json:"warmupUrl,omitempty"`
	CookieDomains   []string `json:"cookieDomains,omitempty"`
	ClearCookies    []string `json:"clearCookies,omitempty"`
	VolatileCookies []string `json:"volatileCookies,omitempty"`
	PopupHosts      []string `json:"popupHosts,omitempty"`
	SessionCookies  []string `json:"sessionCookies,omitempty"`
	RequiredCookies []string `json:"requiredCookies,omitempty"`
	VisitorSession  bool     `json:"visitorSession,omitempty"`
	NativeUserAgent bool     `json:"nativeUserAgent,omitempty"`
}

// WebLoginSpec is what an app or companion needs to show a plugin's own login
// page and to tell when it signed in.
type WebLoginSpec struct {
	LoginURL        string   `json:"loginUrl"`
	Domain          string   `json:"domain"`
	ExtraDomains    []string `json:"extraDomains,omitempty"`
	OAuthDomains    []string `json:"oauthDomains,omitempty"`
	SessionCookies  []string `json:"sessionCookies,omitempty"`
	RequiredCookies []string `json:"requiredCookies,omitempty"`
	VisitorSession  bool     `json:"visitorSession,omitempty"`
	NativeUserAgent bool     `json:"nativeUserAgent,omitempty"`
	UserAgent       string   `json:"userAgent,omitempty"`
	// ClearCookies are the cookies signing out removes from the app's web
	// views; empty means all of the site's.
	ClearCookies []string `json:"clearCookies,omitempty"`
}

// shippedManifests are the manifest.json files built into the app, by plugin ID.
var shippedManifests = sync.OnceValue(func() map[string]Manifest {
	out := map[string]Manifest{}
	entries, _ := builtinFS.ReadDir("builtin")
	for _, e := range entries {
		raw, err := builtinFS.ReadFile(path.Join("builtin", e.Name(), "manifest.json"))
		if err != nil {
			continue
		}
		var m Manifest
		if json.Unmarshal(raw, &m) == nil {
			out[m.ID] = m
		}
	}
	return out
})

// ShippedManifest is the manifest.json the app ships for an official plugin,
// installed or not. It carries no icons, and is not to be changed.
func ShippedManifest(id string) (Manifest, bool) {
	m, ok := shippedManifests()[strings.ToLower(strings.TrimSpace(id))]
	return m, ok
}

// EffectiveAuth is the auth m declares. An official plugin installed before
// its manifest named the login cookies gets what is missing from the manifest
// the app ships. Nil when neither declares any.
func (m Manifest) EffectiveAuth() *AuthSpec {
	if m.Auth != nil && m.Auth.declaresSession() && len(m.Auth.CookieDomains) > 0 {
		return m.Auth
	}
	shipped, ok := ShippedManifest(m.ID)
	if !ok || shipped.Auth == nil {
		return m.Auth
	}
	if m.Auth == nil {
		return shipped.Auth
	}
	auth := *m.Auth
	if !auth.declaresSession() {
		auth.SessionCookies = shipped.Auth.SessionCookies
		auth.RequiredCookies = shipped.Auth.RequiredCookies
		auth.VisitorSession = auth.VisitorSession || shipped.Auth.VisitorSession
	}
	if len(auth.CookieDomains) == 0 {
		auth.CookieDomains = shipped.Auth.CookieDomains
	}
	if !auth.NativeUserAgent {
		auth.NativeUserAgent = shipped.Auth.NativeUserAgent
	}
	return &auth
}

// EffectiveWebLoginSpec is the web sign-in the plugin declares, and whether an
// app may offer it: the plugin takes cookies, and its login page is a plain
// https page of the site its baseUrl is on.
func (m Manifest) EffectiveWebLoginSpec() (WebLoginSpec, bool) {
	auth := m.EffectiveAuth()
	if !m.HasCapability(CapCookieAuth) || auth == nil {
		return WebLoginSpec{}, false
	}
	loginURL := m.EffectiveLoginURL()
	domain, ok := webLoginDomain(m.Network.BaseURL, loginURL)
	if !ok {
		return WebLoginSpec{}, false
	}
	return WebLoginSpec{
		LoginURL:        loginURL,
		Domain:          domain,
		ExtraDomains:    publicHosts(auth.CookieDomains),
		OAuthDomains:    publicHosts(m.ExtraPopupHosts()),
		SessionCookies:  trimmedNames(auth.SessionCookies),
		RequiredCookies: trimmedNames(auth.RequiredCookies),
		VisitorSession:  auth.VisitorSession,
		NativeUserAgent: auth.NativeUserAgent,
		UserAgent:       strings.TrimSpace(m.Network.UserAgent),
		ClearCookies:    trimmedNames(auth.ClearCookies),
	}, true
}

func (a AuthSpec) declaresSession() bool {
	return len(trimmedNames(a.SessionCookies)) > 0 || len(trimmedNames(a.RequiredCookies)) > 0
}

// SessionPresent reports whether the cookies has knows are those of a login.
// declared is false when the manifest names no such cookies, which leaves the
// question open.
func (a *AuthSpec) SessionPresent(has func(name string) bool) (present, declared bool) {
	if a == nil || !a.declaresSession() {
		return false, false
	}
	session, required := trimmedNames(a.SessionCookies), trimmedNames(a.RequiredCookies)
	return (len(session) == 0 || slices.ContainsFunc(session, has)) &&
		!slices.ContainsFunc(required, func(name string) bool { return !has(name) }), true
}

func trimmedNames(names []string) []string {
	var out []string
	for _, n := range names {
		if n = strings.TrimSpace(n); n != "" && !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	return out
}

// publicHosts keeps the hosts that belong to a public site, normalized.
func publicHosts(hosts []string) []string {
	var out []string
	for _, h := range hosts {
		h = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(h)), ".")
		if _, ok := registrableDomain(h); ok && !slices.Contains(out, h) {
			out = append(out, h)
		}
	}
	return out
}

// webLoginDomain is the site baseURL and loginURL are both on. It refuses
// what is not a plain https page of a public site, as the desktop does.
func webLoginDomain(baseURL, loginURL string) (string, bool) {
	var domains [2]string
	for i, raw := range []string{baseURL, loginURL} {
		raw = strings.TrimSpace(raw)
		u, err := url.Parse(raw)
		if err != nil || strings.Contains(raw, `\`) || u.Scheme != "https" || u.User != nil || u.Opaque != "" || u.Host != u.Hostname() {
			return "", false
		}
		if path := strings.ToLower(u.Path); i == 1 && (path == "/api" || strings.HasPrefix(path, "/api/")) {
			return "", false
		}
		d, ok := registrableDomain(u.Hostname())
		if !ok {
			return "", false
		}
		domains[i] = d
	}
	return domains[0], domains[0] == domains[1]
}

// registrableDomain is host's eTLD+1, false for an IP address, a local name or
// a public suffix.
func registrableDomain(host string) (string, bool) {
	host = strings.ToLower(strings.TrimSpace(host))
	if host == "" || net.ParseIP(host) != nil {
		return "", false
	}
	if ascii, err := idna.Lookup.ToASCII(host); err != nil || ascii != host {
		return "", false
	}
	d, err := publicsuffix.EffectiveTLDPlusOne(host)
	if err != nil || d == "" {
		return "", false
	}
	switch last := host[strings.LastIndexByte(host, '.')+1:]; {
	case last == "", last == "local", last == "localhost", last == "internal", last[0] >= '0' && last[0] <= '9':
		return "", false
	}
	return d, true
}

// EffectiveLoginURL returns Auth.LoginURL when set, falling back to Network.LoginURL.
func (m Manifest) EffectiveLoginURL() string {
	if auth := m.EffectiveAuth(); auth != nil {
		if u := strings.TrimSpace(auth.LoginURL); u != "" {
			return u
		}
	}
	return strings.TrimSpace(m.Network.LoginURL)
}

// WebSignEnabled reports whether the plugin opts into built-in WebView sign-in
// cookie harvesting.
func (m Manifest) WebSignEnabled() bool {
	auth := m.EffectiveAuth()
	return auth != nil && auth.WebSign
}

// PreferWebQROnly reports whether a QR-capable plugin should default to and
// show only embedded WebView sign-in plus cookie import when WebView is
// available. Without an auth, a LayoutFeed plugin does.
func (m Manifest) PreferWebQROnly() bool {
	if auth := m.EffectiveAuth(); auth != nil {
		return auth.PreferWebQR
	}
	return strings.EqualFold(strings.TrimSpace(m.Layout), LayoutFeed)
}

// WebQRWarmupURL returns an optional warmup URL to load before navigating to
// the login URL in embedded WebView sign-in.
func (m Manifest) WebQRWarmupURL(string) string {
	auth := m.EffectiveAuth()
	if auth == nil {
		return ""
	}
	raw := strings.TrimSpace(auth.WarmupURL)
	if u, err := url.Parse(raw); err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return ""
	}
	return raw
}

// ShouldClearWebQRCookie reports whether a browser cookie should be deleted
// when clearing auth state on logout/relogin: the cookies ClearCookies lists on
// the target domain, or all of that domain's when it lists none.
func (m Manifest) ShouldClearWebQRCookie(domain, cookieName, cookieDomain string) bool {
	domain = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(domain)), ".")
	host := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(cookieDomain)), ".")
	if domain != "" && host != "" && host != domain && !strings.HasSuffix(host, "."+domain) {
		return false
	}
	auth := m.EffectiveAuth()
	if auth == nil || len(auth.ClearCookies) == 0 {
		return true
	}
	name := strings.ToLower(strings.TrimSpace(cookieName))
	return name != "" && slices.ContainsFunc(auth.ClearCookies, func(c string) bool {
		return strings.ToLower(strings.TrimSpace(c)) == name
	})
}

// IsVolatileAuthCookie reports whether cookie name changes frequently without
// indicating a sign-in state change and should be excluded from WebSign cookie
// fingerprints. Without an auth, wd, dpr and rur are.
func (m Manifest) IsVolatileAuthCookie(name string) bool {
	want := strings.ToLower(strings.TrimSpace(name))
	if want == "" {
		return false
	}
	if auth := m.EffectiveAuth(); auth != nil {
		return slices.ContainsFunc(auth.VolatileCookies, func(c string) bool {
			return strings.ToLower(strings.TrimSpace(c)) == want
		})
	}
	switch want {
	case "wd", "dpr", "rur":
		return true
	default:
		return false
	}
}

// ExtraPopupHosts returns normalized third-party OAuth popup host suffixes
// permitted during built-in WebSign. Without an auth, the usual OAuth
// providers are.
func (m Manifest) ExtraPopupHosts() []string {
	if auth := m.EffectiveAuth(); auth != nil {
		var out []string
		for _, h := range auth.PopupHosts {
			h = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(h)), ".")
			if h != "" && !slices.Contains(out, h) {
				out = append(out, h)
			}
		}
		return out
	}
	return []string{
		"facebook.com",
		"google.com",
		"googleusercontent.com",
		"apple.com",
	}
}
