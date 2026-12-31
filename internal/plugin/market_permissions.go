package plugin

import (
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strings"
)

// Permissions is what a plugin's manifest lets it reach, shown before a plugin
// that is not official is installed.
type Permissions struct {
	// WildcardHosts: network.allowedHosts has "*", so the script reaches any site.
	WildcardHosts bool
	// AllowedHosts are the hosts the script may request, that of
	// network.baseUrl included, as the runtime lets it through as well.
	AllowedHosts []string
	// AllowConfiguredOrigins: the script reaches the servers the user enters,
	// on the local network too.
	AllowConfiguredOrigins bool
	// WebLogin: the plugin signs in on a web page or with an imported cookie.
	WebLogin bool
	// WebSignDomains are the sites of that sign-in: its page, those whose
	// cookies are read, and those its popups may open.
	WebSignDomains []string
	// HasHighRisk: any of WildcardHosts, AllowConfiguredOrigins and WebLogin.
	HasHighRisk bool
}

// ManifestPermissions reads the permissions m declares.
func ManifestPermissions(m Manifest) Permissions {
	p := Permissions{AllowConfiguredOrigins: m.Network.AllowConfiguredOrigins}
	for _, h := range append(slices.Clone(m.Network.AllowedHosts), permissionHost(m.Network.BaseURL)) {
		h = strings.ToLower(strings.TrimSpace(h))
		if h == "*" {
			p.WildcardHosts = true
		}
		p.AllowedHosts = appendNew(p.AllowedHosts, h)
	}
	p.WebLogin = m.WebSignEnabled() || m.HasCapability(CapCookieAuth) || m.HasCapability(CapWebLogin)
	if p.WebLogin {
		// The desktop reads the cookies of the API's site along with the login page's.
		sites := []string{m.EffectiveLoginURL(), m.Network.LoginURL, m.Network.BaseURL}
		if m.Auth != nil {
			sites = append(sites, m.Auth.CookieDomains...)
			sites = append(sites, m.Auth.PopupHosts...)
		}
		for _, s := range sites {
			p.WebSignDomains = appendNew(p.WebSignDomains, permissionHost(s))
		}
	}
	p.HasHighRisk = p.WildcardHosts || p.AllowConfiguredOrigins || p.WebLogin
	return p
}

// BundlePermissions reads the permissions of the manifest b would install.
func BundlePermissions(b Bundle) (Permissions, error) {
	var m Manifest
	if err := json.Unmarshal(b.ManifestJSON, &m); err != nil {
		return Permissions{}, fmt.Errorf("plugin: invalid manifest.json: %w", err)
	}
	return ManifestPermissions(m), nil
}

// Summary says p in short Chinese lines, one permission each.
func (p Permissions) Summary() []string {
	var out []string
	switch {
	case p.WildcardHosts:
		out = append(out, "可访问任意网站")
	case len(p.AllowedHosts) > 0:
		out = append(out, "可访问这些域名："+strings.Join(p.AllowedHosts, ", "))
	default:
		out = append(out, "没有声明要访问的域名")
	}
	if p.AllowConfiguredOrigins {
		out = append(out, "可访问你在插件里填写的任意服务器，包括局域网设备")
	}
	switch {
	case p.WebLogin && len(p.WebSignDomains) > 0:
		out = append(out, "会用到你的网页登录并读取 Cookie，涉及："+strings.Join(p.WebSignDomains, ", "))
	case p.WebLogin:
		out = append(out, "会读取你导入的登录 Cookie")
	}
	return out
}

// permissionHost is the host of a URL, or of a bare domain such as ".x.com".
func permissionHost(s string) string {
	s = strings.TrimSpace(s)
	if strings.Contains(s, "://") {
		u, err := url.Parse(s)
		if err != nil {
			return ""
		}
		s = u.Hostname()
	}
	return strings.ToLower(strings.TrimPrefix(s, "."))
}

func appendNew(list []string, s string) []string {
	if s == "" || slices.Contains(list, s) {
		return list
	}
	return append(list, s)
}
