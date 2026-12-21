package plugin

import (
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptrace"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/MoeForge/moejs/webapi"
	"github.com/andybalholm/brotli"
	"golang.org/x/net/http/httpproxy"

	"douyin/internal/netproxy"
)

var ignoredCookieAttrs = map[string]bool{
	"path":     true,
	"domain":   true,
	"expires":  true,
	"max-age":  true,
	"samesite": true,
	"httponly": true,
	"secure":   true,
	"priority": true,
}

type persistedCookie struct {
	Name       string    `json:"name"`
	Value      string    `json:"value"`
	Domain     string    `json:"domain,omitempty"`
	HostOnly   bool      `json:"host_only,omitempty"`
	Path       string    `json:"path,omitempty"`
	Expires    time.Time `json:"expires,omitempty"`
	HttpOnly   bool      `json:"http_only,omitempty"`
	Secure     bool      `json:"secure,omitempty"`
	FromImport bool      `json:"from_import,omitempty"`
}

type persistedSessionFile struct {
	// Legacy dongpian-session.json fields kept backward-compatible:
	Cookie          string            `json:"cookie,omitempty"`
	AnonymousID     string            `json:"anonymous_id,omitempty"`
	IsAuthenticated bool              `json:"is_authenticated,omitempty"`
	UserID          string            `json:"user_id,omitempty"`
	Nickname        string            `json:"nickname,omitempty"`
	Cookies         []persistedCookie `json:"cookies,omitempty"`
}

// sessionStore lazily manages session cookies in <ProfileDir>/<id>-session.json
// (or in memory when profileDir == ""), performing zero disk I/O until first use.
type sessionStore struct {
	mu          sync.Mutex
	pluginID    string
	fileName    string
	profileDir  string
	loaded      bool
	data        persistedSessionFile
	onAuthState func(isAuth bool)
}

func newSessionStore(m Manifest, profileDir string, onAuthState func(bool)) *sessionStore {
	return &sessionStore{
		pluginID:    strings.TrimSpace(m.ID),
		fileName:    m.SessionFileName(),
		profileDir:  strings.TrimSpace(profileDir),
		onAuthState: onAuthState,
	}
}

func (s *sessionStore) reconfigure(profileDir string) {
	newDir := strings.TrimSpace(profileDir)
	s.mu.Lock()
	if newDir != s.profileDir {
		s.profileDir = newDir
		s.loaded = false
		s.data = persistedSessionFile{}
	}
	s.mu.Unlock()
}

func (s *sessionStore) ensureLoadedLocked(defaultHost string) {
	if s.loaded {
		return
	}
	s.loaded = true
	if s.profileDir == "" || s.fileName == "" {
		return
	}
	raw, err := os.ReadFile(filepath.Join(s.profileDir, s.fileName))
	if err != nil {
		return
	}
	var disk persistedSessionFile
	if json.Unmarshal(raw, &disk) != nil {
		return
	}
	disk.Cookie = strings.TrimSpace(disk.Cookie)
	if len(disk.Cookies) == 0 && disk.Cookie != "" {
		if strings.Contains(disk.Cookie, "=") {
			for _, ck := range parseRawCookiePairs(disk.Cookie, defaultHost, disk.IsAuthenticated) {
				disk.Cookies = append(disk.Cookies, ck)
			}
		} else if s.pluginID == "dongpian" {
			disk.Cookies = append(disk.Cookies, persistedCookie{
				Name:       "ai_movie_session",
				Value:      disk.Cookie,
				Domain:     defaultHost,
				Path:       "/",
				FromImport: disk.IsAuthenticated,
			})
		}
	}
	s.data = disk
	if s.onAuthState != nil {
		s.onAuthState(s.data.IsAuthenticated)
	}
}

func (s *sessionStore) saveLocked() error {
	if s.profileDir == "" || s.fileName == "" {
		return nil
	}
	path := filepath.Join(s.profileDir, s.fileName)
	if len(s.data.Cookies) == 0 && s.data.Cookie == "" {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	// Keep legacy `cookie` field populated for dongpian profile compatibility.
	if s.pluginID == "dongpian" {
		s.data.Cookie = ""
		for _, ck := range s.data.Cookies {
			if ck.Name == "ai_movie_session" {
				s.data.Cookie = ck.Value
				break
			}
		}
	}
	raw, err := json.MarshalIndent(s.data, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic0600(path, raw)
}

func (s *sessionStore) isAuthenticated(defaultHost string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureLoadedLocked(defaultHost)
	return s.data.IsAuthenticated
}

func (s *sessionStore) cookieHeader(u *url.URL, defaultHost string) string {
	if u == nil {
		return ""
	}
	now := time.Now()
	s.mu.Lock()
	s.ensureLoadedLocked(defaultHost)
	var parts []string
	seen := make(map[string]int, len(s.data.Cookies))
	for _, ck := range s.data.Cookies {
		if !ck.Expires.IsZero() && !now.Before(ck.Expires) {
			continue
		}
		if ck.Secure && !strings.EqualFold(u.Scheme, "https") && !isLoopbackHost(u.Hostname()) {
			continue
		}
		if !cookieDomainMatches(ck, u.Hostname(), defaultHost) {
			continue
		}
		if !cookiePathMatches(ck.Path, u.Path) {
			continue
		}
		pair := ck.Name + "=" + ck.Value
		if idx, ok := seen[ck.Name]; ok {
			parts[idx] = pair
		} else {
			seen[ck.Name] = len(parts)
			parts = append(parts, pair)
		}
	}
	s.mu.Unlock()
	return strings.Join(parts, "; ")
}

func (s *sessionStore) captureResponse(resp *http.Response, defaultHost string) {
	if resp == nil {
		return
	}
	setCookies := resp.Cookies()
	if len(setCookies) == 0 {
		return
	}
	reqHost := defaultHost
	reqPath := "/"
	if resp.Request != nil && resp.Request.URL != nil {
		if h := strings.ToLower(resp.Request.URL.Hostname()); h != "" {
			reqHost = h
		}
		if p := resp.Request.URL.Path; p != "" {
			reqPath = p
		}
	}
	now := time.Now()

	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureLoadedLocked(defaultHost)
	changed := false

	for _, sc := range setCookies {
		name := strings.TrimSpace(sc.Name)
		if name == "" {
			continue
		}
		domain := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(sc.Domain), "."))
		hostOnly := domain == ""
		if domain == "" {
			domain = reqHost
		}
		cpath := strings.TrimSpace(sc.Path)
		if cpath == "" {
			cpath = defaultCookiePath(reqPath)
		}
		val := strings.TrimSpace(sc.Value)
		expired := sc.MaxAge < 0 || (!sc.Expires.IsZero() && !now.Before(sc.Expires)) || val == ""
		var exp time.Time
		if sc.MaxAge > 0 {
			exp = now.Add(time.Duration(sc.MaxAge) * time.Second)
		} else if !sc.Expires.IsZero() {
			exp = sc.Expires
		}

		if expired {
			idx := slices.IndexFunc(s.data.Cookies, func(c persistedCookie) bool {
				return c.Name == name && c.Domain == domain && c.Path == cpath
			})
			if idx >= 0 {
				s.data.Cookies = slices.Delete(s.data.Cookies, idx, idx+1)
				changed = true
			}
			continue
		}
		if !hostOnly {
			before := len(s.data.Cookies)
			s.data.Cookies = slices.DeleteFunc(s.data.Cookies, func(c persistedCookie) bool {
				return c.Name == name && c.Domain != domain && strings.HasSuffix(c.Domain, "."+domain)
			})
			if len(s.data.Cookies) != before {
				changed = true
			}
		}
		idx := slices.IndexFunc(s.data.Cookies, func(c persistedCookie) bool {
			return c.Name == name && c.Domain == domain && c.Path == cpath
		})
		next := persistedCookie{
			Name:     name,
			Value:    val,
			Domain:   domain,
			HostOnly: hostOnly,
			Path:     cpath,
			Expires:  exp,
			HttpOnly: sc.HttpOnly,
			Secure:   sc.Secure,
		}
		if idx >= 0 {
			if s.data.Cookies[idx].Value != next.Value || !s.data.Cookies[idx].Expires.Equal(next.Expires) {
				next.FromImport = s.data.Cookies[idx].FromImport
				s.data.Cookies[idx] = next
				changed = true
			}
		} else {
			s.data.Cookies = append(s.data.Cookies, next)
			changed = true
		}
	}
	if changed {
		_ = s.saveLocked()
	}
}

func (s *sessionStore) importCookie(rawCookie string, targetHost string, defaultHost string) error {
	raw := strings.TrimSpace(rawCookie)
	if strings.HasPrefix(strings.ToLower(raw), "cookie:") {
		raw = strings.TrimSpace(raw[len("cookie:"):])
	}
	if raw == "" || strings.ContainsAny(raw, "\r\n") {
		return errors.New("plugin: invalid cookie value")
	}
	host := strings.ToLower(strings.TrimSpace(targetHost))
	if host == "" {
		host = defaultHost
	}
	parsed := parseRawCookiePairs(raw, host, true)
	if len(parsed) == 0 {
		return errors.New("plugin: cookie contains no valid key=value pairs")
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureLoadedLocked(defaultHost)
	for _, ck := range parsed {
		// Remove existing cookies with the same name on this host regardless of narrower path (e.g. /v1 guest cookie),
		// and any parent-domain one the host would also receive: a Set-Cookie on .example.com must not ride along
		// with, or shadow, the value imported for api.example.com.
		s.data.Cookies = slices.DeleteFunc(s.data.Cookies, func(existing persistedCookie) bool {
			return existing.Name == ck.Name && (existing.Domain == "" || existing.Domain == host || existing.Domain == defaultHost ||
				!existing.HostOnly && strings.HasSuffix(host, "."+existing.Domain))
		})
		s.data.Cookies = append(s.data.Cookies, ck)
	}
	s.data.IsAuthenticated = true
	s.data.UserID = ""
	s.data.Nickname = ""
	if s.onAuthState != nil {
		s.onAuthState(true)
	}
	return s.saveLocked()
}

func (s *sessionStore) clear() error {
	s.mu.Lock()
	dir := s.profileDir
	file := s.fileName
	s.data = persistedSessionFile{}
	s.loaded = true
	onAuth := s.onAuthState
	s.mu.Unlock()

	if onAuth != nil {
		onAuth(false)
	}
	if dir != "" && file != "" {
		if err := os.Remove(filepath.Join(dir, file)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

func parseRawCookiePairs(raw string, domain string, fromImport bool) []persistedCookie {
	var out []persistedCookie
	for _, part := range strings.Split(raw, ";") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		k, v, ok := strings.Cut(part, "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.Trim(strings.TrimSpace(v), `"`)
		if k == "" || v == "" || ignoredCookieAttrs[strings.ToLower(k)] {
			continue
		}
		out = append(out, persistedCookie{
			Name:       k,
			Value:      v,
			Domain:     domain,
			Path:       "/",
			FromImport: fromImport,
		})
	}
	return out
}

func cookieDomainMatches(ck persistedCookie, reqHost, defaultHost string) bool {
	reqHost = strings.ToLower(strings.TrimSpace(reqHost))
	dom := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(ck.Domain), "."))
	if dom == "" {
		return defaultHost == "" || reqHost == defaultHost
	}
	if reqHost == dom {
		return true
	}
	if !ck.HostOnly && strings.HasSuffix(reqHost, "."+dom) {
		return true
	}
	if ck.FromImport && reqHost == defaultHost && !strings.HasSuffix(dom, ".internal") {
		return true
	}
	return false
}

func cookiePathMatches(cookiePath, reqPath string) bool {
	if cookiePath == "" || cookiePath == "/" {
		return true
	}
	if reqPath == "" {
		reqPath = "/"
	}
	if reqPath == cookiePath {
		return true
	}
	if strings.HasPrefix(reqPath, cookiePath) {
		if strings.HasSuffix(cookiePath, "/") || reqPath[len(cookiePath)] == '/' {
			return true
		}
	}
	return false
}

func defaultCookiePath(reqPath string) string {
	if reqPath == "" || reqPath[0] != '/' {
		return "/"
	}
	idx := strings.LastIndexByte(reqPath, '/')
	if idx <= 0 {
		return "/"
	}
	return reqPath[:idx]
}

func isLoopbackHost(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	if h == "localhost" || strings.HasSuffix(h, ".localhost") {
		return true
	}
	if ip, err := netip.ParseAddr(h); err == nil {
		return ip.Unmap().IsLoopback()
	}
	return false
}

type brotliReadCloser struct {
	br   *brotli.Reader
	body io.Closer
}

func (b *brotliReadCloser) Read(p []byte) (int, error) {
	return b.br.Read(p)
}

func (b *brotliReadCloser) Close() error {
	return b.body.Close()
}

type pluginNetHost struct {
	webLogin    bool
	manifest    Manifest
	sessions    *sessionStore
	tr          *http.Transport
	h1          *http.Transport // offers only http/1.1 in ALPN
	h1Hosts     sync.Map        // host -> struct{}: spoke HTTP/2 without announcing it
	client      *http.Client
	mediaClient *http.Client

	mu       sync.RWMutex
	web      *webBinding
	cfg      RuntimeConfig
	baseURL  string
	baseHost string
	proxyURL *url.URL
	allowFn  func(*http.Request) error
}

func newPluginNetHost(m Manifest, cfg RuntimeConfig, onAuthState func(bool)) (*pluginNetHost, error) {
	h := &pluginNetHost{
		webLogin: m.HasCapability(CapWebLogin),
		manifest: m,
		sessions: newSessionStore(m, cfg.ProfileDir, onAuthState),
	}
	if err := h.applyConfig(cfg); err != nil {
		return nil, err
	}
	h.tr = netproxy.NewTransport(h.proxyFor)
	h.h1 = netproxy.NewTransport(h.proxyFor)
	h.h1.Protocols = new(http.Protocols)
	h.h1.Protocols.SetHTTP1(true)
	h.h1.TLSClientConfig = &tls.Config{NextProtos: []string{"http/1.1"}}
	h.client = &http.Client{
		Transport: &pluginRoundTripper{host: h},
		Timeout:   2 * time.Minute,
	}
	h.mediaClient = &http.Client{
		Transport: h.tr,
	}
	if IsHanime(m.ID) {
		h.mediaClient.Transport = hanimeTransport{h.tr}
	}
	return h, nil
}

func (h *pluginNetHost) applyConfig(cfg RuntimeConfig) error {
	base := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	if base == "" {
		base = strings.TrimRight(strings.TrimSpace(h.manifest.Network.BaseURL), "/")
	}
	var baseHost string
	if base != "" {
		if u, err := url.Parse(base); err == nil {
			baseHost = strings.ToLower(u.Hostname())
		}
	}

	var parsedProxy *url.URL
	if !cfg.Direct && strings.TrimSpace(cfg.ProxyURL) != "" {
		u, err := netproxy.Parse(cfg.ProxyURL)
		if err != nil {
			return err
		}
		parsedProxy = u
	}

	allowed := make([]string, 0, len(h.manifest.Network.AllowedHosts)+1)
	for _, ah := range h.manifest.Network.AllowedHosts {
		if t := strings.TrimSpace(ah); t != "" {
			allowed = append(allowed, t)
		}
	}
	if baseHost != "" && !slices.ContainsFunc(allowed, func(s string) bool {
		return strings.EqualFold(s, baseHost) || s == "*"
	}) {
		allowed = append(allowed, baseHost)
	}
	allowFn := webapi.AllowHosts(allowed...)

	h.sessions.reconfigure(cfg.ProfileDir)

	h.mu.Lock()
	if h.cfg.ProfileDir != cfg.ProfileDir || h.baseURL != base {
		h.detachWebLocked()
	}
	h.cfg = cfg
	h.cfg.BaseURL = base
	h.baseURL = base
	h.baseHost = baseHost
	h.proxyURL = parsedProxy
	h.allowFn = allowFn
	h.mu.Unlock()

	if h.tr != nil {
		h.tr.CloseIdleConnections()
		h.h1.CloseIdleConnections()
	}
	return nil
}

func (h *pluginNetHost) close() {
	h.mu.Lock()
	h.detachWebLocked()
	h.mu.Unlock()
	if h.tr != nil {
		h.tr.CloseIdleConnections()
		h.h1.CloseIdleConnections()
	}
}

// roundTrip sends req over HTTP/1.1 only to a host whose TLS endpoint
// switched to HTTP/2 when offered h2 in ALPN but never said so (#1109): Go
// then reads the server's SETTINGS frame as a status line ("malformed HTTP
// response \x00\x00…"), or the server's reset wipes it first and the read
// ends in EOF. A failure on a connection with no ALPN answer is the only sign
// left in the second case; such a connection was HTTP/1.1 already, so
// dropping h2 from the offer costs nothing.
func (h *pluginNetHost) roundTrip(req *http.Request) (*http.Response, error) {
	if _, ok := h.h1Hosts.Load(req.URL.Host); ok {
		return h.h1.RoundTrip(req)
	}
	var noALPN atomic.Bool
	traced := req.WithContext(httptrace.WithClientTrace(req.Context(), &httptrace.ClientTrace{
		GotConn: func(info httptrace.GotConnInfo) {
			tc, ok := info.Conn.(*tls.Conn)
			noALPN.Store(ok && tc.ConnectionState().NegotiatedProtocol == "")
		},
	}))
	resp, err := h.tr.RoundTrip(traced)
	if err == nil || !noALPN.Load() {
		return resp, err
	}
	h.h1Hosts.Store(req.URL.Host, struct{}{})
	// HTTP/2 frames mean the server dropped the request unread (GOAWAY on
	// stream 0); after a bare EOF only a GET or HEAD is safe to send again.
	if req.Method != http.MethodGet && req.Method != http.MethodHead &&
		!strings.Contains(err.Error(), `malformed HTTP response "\x00\x00`) {
		return nil, err
	}
	if req.Body != nil && req.Body != http.NoBody {
		if req.GetBody == nil {
			return nil, err
		}
		body, berr := req.GetBody()
		if berr != nil {
			return nil, err
		}
		req = req.Clone(req.Context())
		req.Body = body
	}
	return h.h1.RoundTrip(req)
}

func (h *pluginNetHost) snapshotConfig() (baseURL, proxyURL, baseHost string, direct bool) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.baseURL, strings.TrimSpace(h.cfg.ProxyURL), h.baseHost, h.cfg.Direct
}

func (h *pluginNetHost) allowRequest(req *http.Request) error {
	h.mu.RLock()
	fn := h.allowFn
	h.mu.RUnlock()
	if fn == nil {
		return nil
	}
	return fn(req)
}

func (h *pluginNetHost) proxyFor(req *http.Request) (*url.URL, error) {
	if req == nil || req.URL == nil {
		return nil, nil
	}
	h.mu.RLock()
	direct := h.cfg.Direct
	override := h.proxyURL
	h.mu.RUnlock()

	if direct || isLoopbackHost(req.URL.Hostname()) {
		return nil, nil
	}
	if override != nil {
		return override, nil
	}
	envCfg := httpproxy.FromEnvironment()
	slot := &envCfg.HTTPProxy
	if strings.EqualFold(req.URL.Scheme, "https") {
		slot = &envCfg.HTTPSProxy
	}
	if *slot == "" {
		if sys := netproxy.System(req.URL.Scheme); sys != nil {
			*slot = sys.String()
		}
	}
	return envCfg.ProxyFunc()(req.URL)
}

type pluginRoundTripper struct {
	host *pluginNetHost
}

func (rt *pluginRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	_, _, baseHost, _ := rt.host.snapshotConfig()
	outReq := req
	if IsHanime(rt.host.manifest.ID) && !HanimeURLAllowed(req.URL) {
		if req.Body != nil {
			req.Body.Close()
		}
		return nil, errors.New("HAnime1 站点地址不受支持")
	}
	if web := rt.host.webSession(); web != nil {
		if reader, ok := web.WebSession.(hanimePageReader); ok && rt.host.manifest.ID == HanimeID {
			return web.hanimePageResponse(req, reader)
		}
		var err error
		outReq, err = web.request(req)
		if err != nil {
			if req.Body != nil {
				req.Body.Close()
			}
			return nil, err
		}
	} else if !rt.host.webLogin && req.Header.Get("Cookie") == "" && req.URL != nil {
		if cookies := rt.host.sessions.cookieHeader(req.URL, baseHost); cookies != "" {
			outReq = req.Clone(req.Context())
			outReq.Header.Set("Cookie", cookies)
		}
	}
	if outReq.Header.Get("Accept-Encoding") == "" && outReq.Method != http.MethodHead && outReq.Header.Get("Range") == "" {
		if outReq == req {
			outReq = req.Clone(req.Context())
		}
		outReq.Header.Set("Accept-Encoding", "gzip, deflate, br")
	}

	resp, err := rt.host.roundTrip(outReq)
	if err != nil {
		return nil, err
	}
	if rt.host.webLogin {
		resp.Request = req
		resp.Header.Del("Set-Cookie")
		resp.Header.Del("Set-Cookie2")
	} else {
		rt.host.sessions.captureResponse(resp, baseHost)
	}

	if req.Method != http.MethodHead && resp.Body != nil &&
		resp.StatusCode != http.StatusNoContent && resp.StatusCode != http.StatusNotModified &&
		strings.EqualFold(strings.TrimSpace(resp.Header.Get("Content-Encoding")), "br") {
		origBody := resp.Body
		resp.Body = &brotliReadCloser{
			br:   brotli.NewReader(origBody),
			body: origBody,
		}
		resp.Header.Del("Content-Encoding")
		resp.Header.Del("Content-Length")
		resp.ContentLength = -1
		resp.Uncompressed = true
	}
	return resp, nil
}
