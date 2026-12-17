package plugin

import (
	"errors"
	"io/fs"
	"net/http"
	"net/url"
	"slices"
	"strings"
)

const (
	HanimeID       = "hanime"
	HanimeRemoteID = "hanime_remote"
)

func IsHanime(id string) bool { return id == HanimeID || id == HanimeRemoteID }

// A site can expose only the remote route. The two modes share code but have
// independent transports and caches. Never inherit the site's global proxy.
func (r *Registry) RegisterHanimeRoutes(local bool, proxy string) error {
	if !local && proxy == "" {
		return nil
	}
	sub, err := fs.Sub(builtinFS, "builtin/"+HanimeID)
	if err != nil {
		return err
	}
	m, err := readManifestFromFS(sub, true, "")
	if err != nil {
		return err
	}
	m.Capabilities = slices.DeleteFunc(m.Capabilities, func(v string) bool { return v == CapWebLogin })
	m.Network.LoginURL = ""
	cp, err := compilePluginFS(m, sub)
	if err != nil {
		return err
	}
	if proxy != "" {
		u, err := url.Parse(proxy)
		if err != nil || u.Hostname() == "" || u.RawQuery != "" || u.Fragment != "" || u.Path != "" && u.Path != "/" ||
			(u.Scheme != "http" && u.Scheme != "https" && u.Scheme != "socks5") {
			return errors.New("HAnime1 独立出口格式错误，需 HTTP(S) 或 SOCKS5 代理地址")
		}
	}
	add := func(id, outbound string) {
		route := m
		route.ID = id
		if id == HanimeRemoteID {
			route.Network.ProxyPolicy = "proxy"
		} else {
			route.Network.ProxyPolicy = "direct"
		}
		r.RegisterCustom(route, func(m Manifest, cfg RuntimeConfig, h *HistoryStore) (Instance, error) {
			cfg.ProxyURL, cfg.Direct = outbound, outbound == ""
			return newScriptInstance(m, cfg, h, cp)
		})
	}
	if local {
		add(HanimeID, "")
	}
	if proxy != "" {
		add(HanimeRemoteID, proxy)
	}
	return nil
}

// The web client and the desktop use the same small set of origins. Check
// redirects as well, especially for posters and playlist segment requests.
func HanimeURLAllowed(u *url.URL) bool {
	if u == nil || u.Scheme != "https" || u.User != nil || (u.Port() != "" && u.Port() != "443") {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return host == "hanime1.me" || strings.HasSuffix(host, ".hanime1.me") || host == "hembed.com" || strings.HasSuffix(host, ".hembed.com")
}

type hanimeTransport struct{ tr *http.Transport }

func (t hanimeTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if !HanimeURLAllowed(req.URL) || req.Method != http.MethodGet && req.Method != http.MethodHead {
		if req.Body != nil {
			req.Body.Close()
		}
		return nil, errors.New("HAnime1 资源地址不受支持")
	}
	return t.tr.RoundTrip(req)
}
func (t hanimeTransport) CloseIdleConnections() { t.tr.CloseIdleConnections() }
