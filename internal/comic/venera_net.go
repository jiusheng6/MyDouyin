package comic

import (
	"bytes"
	"compress/flate"
	"compress/gzip"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/andybalholm/brotli"
	"golang.org/x/net/publicsuffix"

	"douyin/internal/netproxy"
	"douyin/internal/securestore"
)

const (
	defaultMaxTextBodyBytes  = 16 << 20 // 16 MiB
	defaultMaxImageBodyBytes = 20 << 20 // 20 MiB
	// Match VeneraNext's app_dio.dart default User-Agent so APIs such as
	// MangaDex do not redirect pretended-Chrome requests to browser challenges.
	defaultHTTPUserAgent = "Venera/v1.5.0"
)

// ErrSSRFBlocked is returned when a network request targets a blocked local/private address.
var ErrSSRFBlocked = errors.New("comic: blocked local or private network address")

// ErrInvalidNetworkConfig is returned when a source's networkMode or proxyUrl is invalid.
var ErrInvalidNetworkConfig = errors.New("comic: invalid network configuration")

func normalizeNetworkMode(mode string) (string, error) {
	m := strings.ToLower(strings.TrimSpace(mode))
	switch m {
	case "", NetworkModeGlobal, NetworkModeDirect, NetworkModeCustom:
		return m, nil
	default:
		return "", fmt.Errorf("%w: unsupported networkMode %q", ErrInvalidNetworkConfig, mode)
	}
}

func isGlobalNetworkMode(mode string) bool {
	m := strings.ToLower(strings.TrimSpace(mode))
	return m == "" || m == NetworkModeGlobal
}

func validateComicProxyURL(raw string) error {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	u, err := netproxy.Parse(raw)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidNetworkConfig, err)
	}
	if u == nil || strings.TrimSpace(u.Hostname()) == "" {
		return fmt.Errorf("%w: 代理地址 %q 缺少主机名", ErrInvalidNetworkConfig, raw)
	}
	return nil
}

var (
	cgnatPrefix = netip.MustParsePrefix("100.64.0.0/10")
	// Additional special-use / documentation / benchmark / cloud metadata ranges.
	blockedSpecialPrefixes = []netip.Prefix{
		netip.MustParsePrefix("0.0.0.0/8"),
		netip.MustParsePrefix("100.64.0.0/10"),   // CGNAT (RFC 6598)
		netip.MustParsePrefix("169.254.0.0/16"),  // IPv4 link-local & cloud metadata
		netip.MustParsePrefix("192.0.0.0/24"),    // IETF protocol assignments
		netip.MustParsePrefix("192.0.2.0/24"),    // TEST-NET-1
		netip.MustParsePrefix("198.18.0.0/15"),   // benchmarking
		netip.MustParsePrefix("198.51.100.0/24"), // TEST-NET-2
		netip.MustParsePrefix("203.0.113.0/24"),  // TEST-NET-3
		netip.MustParsePrefix("240.0.0.0/4"),     // reserved
		netip.MustParsePrefix("255.255.255.255/32"),
		netip.MustParsePrefix("fc00::/7"),     // IPv6 ULA
		netip.MustParsePrefix("fe80::/10"),    // IPv6 link-local
		netip.MustParsePrefix("ff00::/8"),     // IPv6 multicast
		netip.MustParsePrefix("fd00:ec2::/32"), // AWS IPv6 metadata
	}
)

// isPublicIP reports whether addr is a globally routable unicast address.
func isPublicIP(addr netip.Addr) bool {
	ip := addr.Unmap()
	if !ip.IsValid() {
		return false
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() ||
		ip.IsInterfaceLocalMulticast() {
		return false
	}
	if cgnatPrefix.Contains(ip) {
		return false
	}
	for _, p := range blockedSpecialPrefixes {
		if p.Contains(ip) {
			return false
		}
	}
	return true
}

func isLocalHostname(host string) bool {
	h := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	if h == "" {
		return true
	}
	if h == "localhost" || strings.HasSuffix(h, ".localhost") ||
		h == "metadata.google.internal" || strings.HasSuffix(h, ".internal") ||
		strings.HasSuffix(h, ".local") {
		return true
	}
	if ip, err := netip.ParseAddr(h); err == nil {
		return !isPublicIP(ip)
	}
	return false
}

func isLoopbackHostname(host string) bool {
	h := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	if h == "localhost" || strings.HasSuffix(h, ".localhost") {
		return true
	}
	if ip, err := netip.ParseAddr(h); err == nil {
		return ip.Unmap().IsLoopback()
	}
	return false
}

// CookieItem mirrors Venera's Cookie object.
type CookieItem struct {
	Name     string    `json:"name"`
	Value    string    `json:"value"`
	Domain   string    `json:"domain,omitempty"`
	HostOnly bool      `json:"hostOnly,omitempty"`
	Path     string    `json:"path,omitempty"`
	Expires  time.Time `json:"expires,omitempty"`
	HttpOnly bool      `json:"httpOnly,omitempty"`
	Secure   bool      `json:"secure,omitempty"`
}

// cookieStore manages per-source cookies persisted in comic-cookies-<key>.json.
type cookieStore struct {
	mu      sync.Mutex
	path    string
	loaded  bool
	cookies []CookieItem
}

func newCookieStore(profileDir, sourceKey string) *cookieStore {
	var p string
	if strings.TrimSpace(profileDir) != "" && strings.TrimSpace(sourceKey) != "" {
		p = filepath.Join(profileDir, "comic-cookies-"+safeKeyFilePart(sourceKey)+".json")
	}
	return &cookieStore{path: p}
}

func (c *cookieStore) ensureLoadedLocked() {
	if c.loaded {
		return
	}
	c.loaded = true
	if c.path == "" {
		return
	}
	raw, err := securestore.ReadFile(c.path)
	if err != nil {
		return
	}
	var list []CookieItem
	if json.Unmarshal(raw, &list) == nil {
		c.cookies = list
	}
}

func (c *cookieStore) saveLocked() error {
	if c.path == "" {
		return nil
	}
	if len(c.cookies) == 0 {
		if err := os.Remove(c.path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	raw, err := json.MarshalIndent(c.cookies, "", "  ")
	if err != nil {
		return err
	}
	return securestore.WriteFile(c.path, raw)
}

func (c *cookieStore) HasCookies() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.ensureLoadedLocked()
	now := time.Now()
	for _, ck := range c.cookies {
		if ck.Expires.IsZero() || now.Before(ck.Expires) {
			return true
		}
	}
	return false
}

func (c *cookieStore) SetCookies(rawURL string, items []CookieItem) error {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return err
	}
	reqHost := strings.ToLower(u.Hostname())

	c.mu.Lock()
	defer c.mu.Unlock()
	c.ensureLoadedLocked()

	for _, item := range items {
		name := strings.TrimSpace(item.Name)
		if name == "" {
			continue
		}
		dom := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(item.Domain), "."))
		hostOnly := item.HostOnly
		if dom == "" {
			dom = reqHost
			hostOnly = true
		}
		p := strings.TrimSpace(item.Path)
		if p == "" {
			p = "/"
		}
		next := CookieItem{
			Name:     name,
			Value:    item.Value,
			Domain:   dom,
			HostOnly: hostOnly,
			Path:     p,
			Expires:  item.Expires,
			HttpOnly: item.HttpOnly,
			Secure:   item.Secure,
		}
		idx := slices.IndexFunc(c.cookies, func(e CookieItem) bool {
			return e.Name == name && e.Domain == dom && e.Path == p
		})
		if idx >= 0 {
			c.cookies[idx] = next
		} else {
			c.cookies = append(c.cookies, next)
		}
	}
	return c.saveLocked()
}

func (c *cookieStore) GetCookies(rawURL string) []CookieItem {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u == nil {
		return nil
	}
	now := time.Now()
	c.mu.Lock()
	defer c.mu.Unlock()
	c.ensureLoadedLocked()

	var out []CookieItem
	for _, ck := range c.cookies {
		if !ck.Expires.IsZero() && !now.Before(ck.Expires) {
			continue
		}
		if ck.Secure && !strings.EqualFold(u.Scheme, "https") && !isLoopbackHostname(u.Hostname()) {
			continue
		}
		if !cookieMatchesDomain(ck, u.Hostname()) {
			continue
		}
		if !cookieMatchesPath(ck.Path, u.Path) {
			continue
		}
		out = append(out, ck)
	}
	return out
}

func (c *cookieStore) CookieHeader(u *url.URL) string {
	if u == nil {
		return ""
	}
	items := c.GetCookies(u.String())
	if len(items) == 0 {
		return ""
	}
	seen := make(map[string]int, len(items))
	parts := make([]string, 0, len(items))
	for _, ck := range items {
		pair := ck.Name + "=" + ck.Value
		if idx, ok := seen[ck.Name]; ok {
			parts[idx] = pair
		} else {
			seen[ck.Name] = len(parts)
			parts = append(parts, pair)
		}
	}
	return strings.Join(parts, "; ")
}

func (c *cookieStore) DeleteCookies(rawURL string) error {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return c.Clear()
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return err
	}
	host := strings.ToLower(u.Hostname())
	c.mu.Lock()
	defer c.mu.Unlock()
	c.ensureLoadedLocked()
	c.cookies = slices.DeleteFunc(c.cookies, func(ck CookieItem) bool {
		return cookieMatchesDomain(ck, host)
	})
	return c.saveLocked()
}

func (c *cookieStore) Clear() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.loaded = true
	c.cookies = nil
	return c.saveLocked()
}

func (c *cookieStore) ImportRaw(rawURL, rawHeader string) error {
	items, _, extractedURL, err := parseCookieOrCurlInput(rawHeader)
	if err != nil {
		return err
	}
	targetURL := strings.TrimSpace(rawURL)
	if targetURL == "" {
		targetURL = extractedURL
	}
	return c.ImportItemsWithRootDomain(targetURL, items)
}

// ImportItemsWithRootDomain writes cookies for targetURL's host and, when
// applicable, its registrable root domain (non-HostOnly) so CDN subdomains
// such as static-tw.<root> also carry Cloudflare cf_clearance cookies.
func (c *cookieStore) ImportItemsWithRootDomain(targetURL string, items []CookieItem) error {
	if len(items) == 0 {
		return errors.New("comic: cookie string contains no valid key=value pairs")
	}
	targetURL = strings.TrimSpace(targetURL)
	u, err := url.Parse(targetURL)
	if err != nil || u == nil || strings.TrimSpace(u.Hostname()) == "" {
		c.mu.Lock()
		defer c.mu.Unlock()
		c.ensureLoadedLocked()
		for _, it := range items {
			next := CookieItem{
				Name:     strings.TrimSpace(it.Name),
				Value:    it.Value,
				Domain:   "",
				HostOnly: false,
				Path:     "/",
			}
			if next.Name == "" {
				continue
			}
			idx := slices.IndexFunc(c.cookies, func(e CookieItem) bool {
				return e.Name == next.Name && e.Domain == ""
			})
			if idx >= 0 {
				c.cookies[idx] = next
			} else {
				c.cookies = append(c.cookies, next)
			}
		}
		return c.saveLocked()
	}

	host := strings.ToLower(strings.TrimSpace(u.Hostname()))
	scheme := strings.ToLower(strings.TrimSpace(u.Scheme))
	if scheme != "http" && scheme != "https" {
		scheme = "https"
	}
	seedFor := func(domain string) error {
		seeded := make([]CookieItem, 0, len(items))
		for _, it := range items {
			if strings.TrimSpace(it.Name) == "" {
				continue
			}
			seeded = append(seeded, CookieItem{
				Name:     strings.TrimSpace(it.Name),
				Value:    it.Value,
				Domain:   domain,
				HostOnly: false,
				Path:     "/",
			})
		}
		return c.SetCookies(scheme+"://"+domain+"/", seeded)
	}

	if err := seedFor(host); err != nil {
		return err
	}
	if root := rootDomainForHost(host); root != "" && root != host {
		if err := seedFor(root); err != nil {
			return err
		}
	}
	return nil
}

func rootDomainForHost(host string) string {
	host = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	if host == "" || host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return ""
	}
	if _, err := netip.ParseAddr(host); err == nil {
		return ""
	}
	if !strings.Contains(host, ".") {
		return ""
	}
	if root, err := publicsuffix.EffectiveTLDPlusOne(host); err == nil && root != "" {
		return root
	}
	labels := strings.Split(host, ".")
	if len(labels) >= 2 {
		return strings.Join(labels[len(labels)-2:], ".")
	}
	return ""
}

// parseCookieOrCurlInput parses raw "k1=v1; k2=v2", multi-line HTTP headers /
// "Cookie:" lines, or Chrome/Safari/Firefox "Copy as cURL" commands.
// When input is cURL or multi-line headers, it also extracts User-Agent and target URL.
func parseCookieOrCurlInput(raw string) (items []CookieItem, userAgent string, pageURL string, err error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, "", "", errors.New("comic: empty cookie string")
	}

	var cookieHeader string
	lowerTrim := strings.ToLower(trimmed)
	if strings.HasPrefix(lowerTrim, "curl ") || strings.HasPrefix(lowerTrim, "curl\t") ||
		strings.HasPrefix(lowerTrim, "curl.exe ") || strings.HasPrefix(lowerTrim, "curl\n") || strings.HasPrefix(lowerTrim, "curl\r") {
		cookieHeader, userAgent, pageURL = parseCurlCookieAndUA(trimmed)
	} else if strings.ContainsAny(trimmed, "\r\n") {
		var cookieLines []string
		var barePairs []string
		for _, line := range strings.Split(strings.ReplaceAll(trimmed, "\r\n", "\n"), "\n") {
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			ll := strings.ToLower(line)
			if strings.HasPrefix(ll, "cookie:") {
				if val := strings.TrimSpace(line[len("cookie:"):]); val != "" {
					cookieLines = append(cookieLines, val)
				}
				continue
			}
			if strings.HasPrefix(ll, "user-agent:") {
				if ua := strings.TrimSpace(line[len("user-agent:"):]); ua != "" && userAgent == "" {
					userAgent = ua
				}
				continue
			}
			// Ignore other HTTP header lines like "Accept: ..." when scanning header blocks,
			// but accept bare "k=v" lines if no Cookie: header was seen.
			if idx := strings.IndexByte(line, ':'); idx > 0 {
				eqIdx := strings.IndexByte(line, '=')
				if eqIdx < 0 || idx < eqIdx {
					continue
				}
			}
			barePairs = append(barePairs, line)
		}
		if len(cookieLines) > 0 {
			cookieHeader = strings.Join(cookieLines, "; ")
		} else {
			cookieHeader = strings.Join(barePairs, "; ")
		}
	} else {
		cookieHeader = trimmed
		if strings.HasPrefix(strings.ToLower(cookieHeader), "cookie:") {
			cookieHeader = strings.TrimSpace(cookieHeader[len("cookie:"):])
		}
	}

	items = parseCookieHeaderPairs(cookieHeader)
	if len(items) == 0 {
		return nil, userAgent, pageURL, errors.New("comic: cookie string contains no valid key=value pairs")
	}
	return items, strings.TrimSpace(userAgent), strings.TrimSpace(pageURL), nil
}

func parseCookieHeaderPairs(header string) []CookieItem {
	var items []CookieItem
	for _, part := range strings.Split(header, ";") {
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
		if k == "" || strings.ContainsAny(k, " \t\r\n") {
			continue
		}
		items = append(items, CookieItem{
			Name:  k,
			Value: v,
			Path:  "/",
		})
	}
	return items
}

func parseCurlCookieAndUA(raw string) (cookieHeader, userAgent, targetURL string) {
	// Normalize bash (\ + newline) and Windows cmd (^ + newline) line continuations.
	s := strings.ReplaceAll(raw, "\\\r\n", " ")
	s = strings.ReplaceAll(s, "\\\n", " ")
	s = strings.ReplaceAll(s, "^\r\n", " ")
	s = strings.ReplaceAll(s, "^\n", " ")

	tokens := tokenizeCurlArgs(s)
	var cookieParts []string
	consumeHeader := func(hdr string) {
		name, val, ok := strings.Cut(hdr, ":")
		if !ok {
			return
		}
		name = strings.TrimSpace(name)
		val = strings.TrimSpace(val)
		if strings.EqualFold(name, "cookie") && val != "" {
			cookieParts = append(cookieParts, val)
		} else if strings.EqualFold(name, "user-agent") && val != "" {
			userAgent = val
		}
	}

	skipNext := false
	for i := 1; i < len(tokens); i++ {
		tok := tokens[i]
		if skipNext {
			skipNext = false
			continue
		}
		switch {
		case tok == "-H" || tok == "--header":
			if i+1 < len(tokens) {
				i++
				consumeHeader(tokens[i])
			}
		case strings.HasPrefix(tok, "--header="):
			consumeHeader(tok[len("--header="):])
		case len(tok) > 2 && strings.HasPrefix(tok, "-H"):
			consumeHeader(tok[2:])
		case tok == "-b" || tok == "--cookie":
			if i+1 < len(tokens) {
				i++
				if ck := strings.TrimSpace(tokens[i]); ck != "" {
					cookieParts = append(cookieParts, ck)
				}
			}
		case strings.HasPrefix(tok, "--cookie="):
			if ck := strings.TrimSpace(tok[len("--cookie="):]); ck != "" {
				cookieParts = append(cookieParts, ck)
			}
		case tok == "-A" || tok == "--user-agent":
			if i+1 < len(tokens) {
				i++
				if ua := strings.TrimSpace(tokens[i]); ua != "" {
					userAgent = ua
				}
			}
		case strings.HasPrefix(tok, "--user-agent="):
			if ua := strings.TrimSpace(tok[len("--user-agent="):]); ua != "" {
				userAgent = ua
			}
		case tok == "-X" || tok == "--request" || tok == "-d" || tok == "--data" ||
			tok == "--data-raw" || tok == "--data-binary" || tok == "--data-urlencode" ||
			tok == "-o" || tok == "--output" || tok == "-x" || tok == "--proxy" ||
			tok == "-e" || tok == "--referer" || tok == "-u" || tok == "--user" ||
			tok == "--connect-timeout" || tok == "-m" || tok == "--max-time":
			skipNext = true
		case strings.HasPrefix(tok, "-"):
			continue
		default:
			if targetURL == "" && (strings.HasPrefix(strings.ToLower(tok), "http://") || strings.HasPrefix(strings.ToLower(tok), "https://")) {
				targetURL = tok
			}
		}
	}
	return strings.Join(cookieParts, "; "), userAgent, targetURL
}

func tokenizeCurlArgs(s string) []string {
	var tokens []string
	var cur strings.Builder
	inToken := false
	n := len(s)

	flush := func() {
		if inToken {
			tokens = append(tokens, cur.String())
			cur.Reset()
			inToken = false
		}
	}

	for i := 0; i < n; i++ {
		ch := s[i]
		switch ch {
		case ' ', '\t', '\r', '\n':
			flush()
		case '$':
			// ANSI-C quoting $'...'
			if i+1 < n && s[i+1] == '\'' {
				inToken = true
				i += 2
				for i < n && s[i] != '\'' {
					if s[i] == '\\' && i+1 < n {
						i++
						switch s[i] {
						case 'n':
							cur.WriteByte('\n')
						case 'r':
							cur.WriteByte('\r')
						case 't':
							cur.WriteByte('\t')
						default:
							cur.WriteByte(s[i])
						}
					} else {
						cur.WriteByte(s[i])
					}
					i++
				}
				continue
			}
			inToken = true
			cur.WriteByte(ch)
		case '\'':
			inToken = true
			i++
			for i < n && s[i] != '\'' {
				cur.WriteByte(s[i])
				i++
			}
		case '"':
			inToken = true
			i++
			for i < n && s[i] != '"' {
				if (s[i] == '\\' || s[i] == '^') && i+1 < n && (s[i+1] == '"' || s[i+1] == '\\') {
					i++
					cur.WriteByte(s[i])
				} else {
					cur.WriteByte(s[i])
				}
				i++
			}
		case '\\':
			inToken = true
			if i+1 < n {
				i++
				cur.WriteByte(s[i])
			}
		default:
			inToken = true
			cur.WriteByte(ch)
		}
	}
	flush()
	return tokens
}

func (c *cookieStore) CaptureResponse(resp *http.Response) {
	if resp == nil {
		return
	}
	setCookies := resp.Cookies()
	if len(setCookies) == 0 {
		return
	}
	reqHost := ""
	reqPath := "/"
	if resp.Request != nil && resp.Request.URL != nil {
		reqHost = strings.ToLower(resp.Request.URL.Hostname())
		if resp.Request.URL.Path != "" {
			reqPath = resp.Request.URL.Path
		}
	}
	now := time.Now()
	c.mu.Lock()
	defer c.mu.Unlock()
	c.ensureLoadedLocked()
	changed := false
	for _, sc := range setCookies {
		name := strings.TrimSpace(sc.Name)
		if name == "" {
			continue
		}
		dom := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(sc.Domain), "."))
		hostOnly := dom == ""
		if dom == "" {
			dom = reqHost
		}
		p := strings.TrimSpace(sc.Path)
		if p == "" {
			p = defaultPathForCookie(reqPath)
		}
		expired := sc.MaxAge < 0 || (!sc.Expires.IsZero() && !now.Before(sc.Expires))
		var exp time.Time
		if sc.MaxAge > 0 {
			exp = now.Add(time.Duration(sc.MaxAge) * time.Second)
		} else if !sc.Expires.IsZero() {
			exp = sc.Expires
		}
		idx := slices.IndexFunc(c.cookies, func(e CookieItem) bool {
			return e.Name == name && e.Domain == dom && e.Path == p
		})
		if expired {
			if idx >= 0 {
				c.cookies = slices.Delete(c.cookies, idx, idx+1)
				changed = true
			}
			continue
		}
		next := CookieItem{
			Name:     name,
			Value:    sc.Value,
			Domain:   dom,
			HostOnly: hostOnly,
			Path:     p,
			Expires:  exp,
			HttpOnly: sc.HttpOnly,
			Secure:   sc.Secure,
		}
		if idx >= 0 {
			c.cookies[idx] = next
		} else {
			c.cookies = append(c.cookies, next)
		}
		changed = true
	}
	if changed {
		_ = c.saveLocked()
	}
}

func cookieMatchesDomain(ck CookieItem, reqHost string) bool {
	reqHost = strings.ToLower(strings.TrimSpace(reqHost))
	dom := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(ck.Domain), "."))
	if dom == "" {
		return true
	}
	if reqHost == dom {
		return true
	}
	return !ck.HostOnly && strings.HasSuffix(reqHost, "."+dom)
}

func cookieMatchesPath(cookiePath, reqPath string) bool {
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
		return strings.HasSuffix(cookiePath, "/") || reqPath[len(cookiePath)] == '/'
	}
	return false
}

func defaultPathForCookie(reqPath string) string {
	if reqPath == "" || reqPath[0] != '/' {
		return "/"
	}
	idx := strings.LastIndexByte(reqPath, '/')
	if idx <= 0 {
		return "/"
	}
	return reqPath[:idx]
}

// comicNetClient wraps an SSRF-safe http.Client, proxy resolver, and per-source cookie store.
type comicNetClient struct {
	allowLocal           atomic.Bool
	allowLoopbackForTest atomic.Bool
	forceDirect          atomic.Bool
	proxy                *netproxy.Resolver
	cookies              *cookieStore
	h1Hosts              sync.Map // host -> struct{}: force HTTP/1.1 after H2 EOF/PROTOCOL_ERROR

	clientMu sync.RWMutex
	tr       *http.Transport
	h1Tr     *http.Transport
	client   *http.Client
	h1Client *http.Client

	uaMu  sync.RWMutex
	webUA string

	proxyMu    sync.RWMutex
	proxyAddrs map[string]struct{}
}

func newComicNetClient(profileDir, sourceKey, proxyURL string, allowLocal bool) *comicNetClient {
	c := &comicNetClient{
		proxy:      &netproxy.Resolver{},
		cookies:    newCookieStore(profileDir, sourceKey),
		proxyAddrs: make(map[string]struct{}),
	}
	c.allowLocal.Store(allowLocal)
	c.tr, c.h1Tr, c.client, c.h1Client = c.buildClients()
	_ = c.SetProxy(proxyURL)
	return c
}

func (c *comicNetClient) buildClients() (*http.Transport, *http.Transport, *http.Client, *http.Client) {
	dialer := &net.Dialer{
		Timeout:   15 * time.Second,
		KeepAlive: 30 * time.Second,
	}

	tr := &http.Transport{
		Proxy:                 c.proxyFunc,
		DialContext:           c.safeDialContext(dialer),
		ForceAttemptHTTP2:     true,
		ResponseHeaderTimeout: 25 * time.Second,
		MaxIdleConns:          32,
		MaxIdleConnsPerHost:   16,
		IdleConnTimeout:       60 * time.Second,
	}
	h1Tr := &http.Transport{
		Proxy:                 c.proxyFunc,
		DialContext:           c.safeDialContext(dialer),
		ForceAttemptHTTP2:     false,
		TLSClientConfig:       &tls.Config{NextProtos: []string{"http/1.1"}},
		ResponseHeaderTimeout: 25 * time.Second,
		MaxIdleConns:          32,
		MaxIdleConnsPerHost:   16,
		IdleConnTimeout:       60 * time.Second,
	}
	h1Tr.Protocols = new(http.Protocols)
	h1Tr.Protocols.SetHTTP1(true)
	client := &http.Client{
		Transport:     tr,
		Timeout:       90 * time.Second,
		CheckRedirect: c.checkRedirect,
	}
	h1Client := &http.Client{
		Transport:     h1Tr,
		Timeout:       90 * time.Second,
		CheckRedirect: c.checkRedirect,
	}
	return tr, h1Tr, client, h1Client
}

func (c *comicNetClient) clientsSnapshot() (client, h1Client *http.Client) {
	c.clientMu.RLock()
	client, h1Client = c.client, c.h1Client
	c.clientMu.RUnlock()
	return client, h1Client
}

func (c *comicNetClient) SetAllowLocal(allow bool) {
	c.allowLocal.Store(allow)
}

func (c *comicNetClient) AllowLocal() bool {
	return c.allowLocal.Load()
}

// SetWebUserAgent updates the fallback User-Agent used when a script does not
// specify an explicit User-Agent header (needed for Cloudflare cf_clearance).
func (c *comicNetClient) SetWebUserAgent(ua string) {
	c.uaMu.Lock()
	c.webUA = strings.TrimSpace(ua)
	c.uaMu.Unlock()
}

// WebUserAgent returns the currently configured fallback User-Agent.
func (c *comicNetClient) WebUserAgent() string {
	c.uaMu.RLock()
	ua := c.webUA
	c.uaMu.RUnlock()
	return ua
}

// SetProxy hot-swaps the outbound proxy routing without disturbing CookieJar or
// pooled JS workers. Passing "direct" forces direct connections bypassing both
// explicit and OS/env proxies; "" reverts to OS/env proxy auto-detection.
func (c *comicNetClient) SetProxy(proxyURL string) error {
	trimmed := strings.TrimSpace(proxyURL)
	if strings.EqualFold(trimmed, NetworkModeDirect) {
		c.forceDirect.Store(true)
		_ = c.proxy.Set("")
	} else {
		if trimmed != "" {
			if err := validateComicProxyURL(trimmed); err != nil {
				return err
			}
			if u, err := netproxy.Parse(trimmed); err == nil && u != nil && u.Host != "" {
				if addr := canonicalHostPort(u); addr != "" {
					c.proxyMu.Lock()
					c.proxyAddrs[addr] = struct{}{}
					c.proxyMu.Unlock()
				}
			}
		}
		if err := c.proxy.Set(trimmed); err != nil {
			return fmt.Errorf("%w: %v", ErrInvalidNetworkConfig, err)
		}
		c.forceDirect.Store(false)
	}

	newTr, newH1Tr, newClient, newH1Client := c.buildClients()
	c.clientMu.Lock()
	oldTr, oldH1Tr := c.tr, c.h1Tr
	c.tr, c.h1Tr, c.client, c.h1Client = newTr, newH1Tr, newClient, newH1Client
	c.clientMu.Unlock()

	if oldTr != nil {
		oldTr.CloseIdleConnections()
	}
	if oldH1Tr != nil {
		oldH1Tr.CloseIdleConnections()
	}
	return nil
}

func (c *comicNetClient) Close() {
	c.clientMu.RLock()
	tr, h1Tr := c.tr, c.h1Tr
	c.clientMu.RUnlock()
	if tr != nil {
		tr.CloseIdleConnections()
	}
	if h1Tr != nil {
		h1Tr.CloseIdleConnections()
	}
}

func (c *comicNetClient) proxyFunc(req *http.Request) (*url.URL, error) {
	if c.forceDirect.Load() {
		return nil, nil
	}
	if req != nil && req.URL != nil && isLoopbackHostname(req.URL.Hostname()) {
		return nil, nil
	}
	u, err := c.proxy.Proxy(req)
	if err == nil && u != nil && u.Host != "" {
		addr := canonicalHostPort(u)
		if addr != "" {
			c.proxyMu.Lock()
			c.proxyAddrs[addr] = struct{}{}
			c.proxyMu.Unlock()
		}
	}
	return u, err
}

func (c *comicNetClient) isKnownProxyAddr(addr string) bool {
	c.proxyMu.RLock()
	_, ok := c.proxyAddrs[strings.ToLower(addr)]
	c.proxyMu.RUnlock()
	return ok
}

func canonicalHostPort(u *url.URL) string {
	if u == nil || u.Host == "" {
		return ""
	}
	host := u.Hostname()
	port := u.Port()
	if port == "" {
		switch strings.ToLower(u.Scheme) {
		case "https":
			port = "443"
		case "socks5", "socks5h":
			port = "1080"
		default:
			port = "80"
		}
	}
	return strings.ToLower(net.JoinHostPort(host, port))
}

func (c *comicNetClient) permitsLocal(host string) bool {
	if c.allowLocal.Load() {
		return true
	}
	if c.allowLoopbackForTest.Load() && isLoopbackHostname(host) {
		return true
	}
	return false
}

func (c *comicNetClient) validateURL(u *url.URL) error {
	if u == nil {
		return errors.New("comic: empty url")
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return fmt.Errorf("comic: unsupported url scheme %q", u.Scheme)
	}
	host := u.Hostname()
	if host == "" {
		return errors.New("comic: url missing host")
	}
	if !c.permitsLocal(host) && isLocalHostname(host) {
		return fmt.Errorf("%w: %s", ErrSSRFBlocked, host)
	}
	return nil
}

func (c *comicNetClient) checkRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		return errors.New("comic: stopped after 10 redirects")
	}
	if err := c.validateURL(req.URL); err != nil {
		return err
	}
	// Preserve cookies on redirect to matching host/path.
	if c.cookies != nil {
		if hdr := c.cookies.CookieHeader(req.URL); hdr != "" {
			req.Header.Set("Cookie", hdr)
		} else {
			req.Header.Del("Cookie")
		}
	}
	return nil
}

// safeDialContext resolves hostnames and checks every IP against SSRF rules
// before opening a TCP connection, preventing DNS rebinding.
func (c *comicNetClient) safeDialContext(dialer *net.Dialer) func(ctx context.Context, network, addr string) (net.Conn, error) {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, err
		}
		// Allow dialing when local targets are permitted, or when dialing a
		// configured local proxy (target URL itself was already validated by validateURL).
		if c.permitsLocal(host) || c.isKnownProxyAddr(addr) {
			return dialer.DialContext(ctx, network, addr)
		}
		if ip, err := netip.ParseAddr(host); err == nil {
			if !isPublicIP(ip) {
				return nil, fmt.Errorf("%w: %s", ErrSSRFBlocked, ip.String())
			}
			return dialer.DialContext(ctx, network, addr)
		}
		ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
		if err != nil {
			return nil, err
		}
		if len(ips) == 0 {
			return nil, fmt.Errorf("comic: no IP addresses for host %q", host)
		}
		var allowed []netip.Addr
		for _, ip := range ips {
			if !isPublicIP(ip) {
				return nil, fmt.Errorf("%w: %s resolved to %s", ErrSSRFBlocked, host, ip.String())
			}
			allowed = append(allowed, ip)
		}
		var lastErr error
		for _, ip := range allowed {
			conn, derr := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
			if derr == nil {
				return conn, nil
			}
			lastErr = derr
		}
		return nil, lastErr
	}
}

type httpResponseData struct {
	Status  int
	Headers map[string]string
	Body    []byte
}

// sanitizeRequestURL normalizes protocol-relative URLs and percent-encodes raw
// spaces, control bytes, and non-ASCII UTF-8 characters in path and query
// strings (as Dart's Uri.parse does in Venera) so Go's HTTP/2 client does not
// fail with PROTOCOL_ERROR on unencoded keywords like "One Piece".
func sanitizeRequestURL(raw string) (*url.URL, error) {
	s := strings.TrimSpace(raw)
	if strings.HasPrefix(s, "//") {
		s = "https:" + s
	}
	// Strip whitespace/control/non-ASCII bytes cleanly via percent-encoding
	// while preserving URL delimiters and existing %XX escapes.
	var sb strings.Builder
	sb.Grow(len(s) + 16)
	for i := 0; i < len(s); i++ {
		b := s[i]
		if b <= 0x20 || b >= 0x7f || b == '"' || b == '<' || b == '>' || b == '\\' || b == '^' || b == '`' || b == '{' || b == '|' || b == '}' {
			fmt.Fprintf(&sb, "%%%02X", b)
		} else {
			sb.WriteByte(b)
		}
	}
	return url.Parse(sb.String())
}

func shouldRetryHTTP1(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return true
	}
	msg := err.Error()
	return strings.Contains(msg, "PROTOCOL_ERROR") ||
		strings.Contains(msg, "malformed HTTP response") ||
		strings.Contains(msg, "unexpected EOF") ||
		strings.HasSuffix(msg, ": EOF")
}

func (c *comicNetClient) doRequest(ctx context.Context, method, rawURL string, headers map[string]string, data any, maxBytes int64) (httpResponseData, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	method = strings.ToUpper(strings.TrimSpace(method))
	if method == "" {
		method = http.MethodGet
	}
	u, err := sanitizeRequestURL(rawURL)
	if err != nil {
		return httpResponseData{}, fmt.Errorf("comic: invalid url %q: %w", rawURL, err)
	}
	if err := c.validateURL(u); err != nil {
		return httpResponseData{}, err
	}

	bodyBytes, defaultCT, err := encodeRequestBody(data, headerLookup(headers, "content-type"))
	if err != nil {
		return httpResponseData{}, err
	}

	buildReq := func() (*http.Request, error) {
		var bodyReader io.Reader
		if len(bodyBytes) > 0 {
			bodyReader = bytes.NewReader(bodyBytes)
		}
		req, err := http.NewRequestWithContext(ctx, method, u.String(), bodyReader)
		if err != nil {
			return nil, err
		}
		hasUA := false
		hasAE := false
		hasCT := false
		hasCookie := false
		for k, v := range headers {
			lk := strings.ToLower(strings.TrimSpace(k))
			if lk == "" {
				continue
			}
			// Strip Venera's internal interceptor directive headers so strict
			// upstream servers/CDNs do not reject them.
			if lk == "cache-time" || lk == "prevent-parallel" || lk == "content-length" {
				continue
			}
			// Go net/http requires setting req.Host rather than req.Header["Host"]
			// to avoid invalid HTTP/2 host header errors.
			if lk == "host" {
				if hv := strings.TrimSpace(v); hv != "" {
					req.Host = hv
				}
				continue
			}
			switch lk {
			case "user-agent":
				hasUA = true
			case "accept-encoding":
				hasAE = true
			case "content-type":
				hasCT = true
			case "cookie":
				hasCookie = true
			}
			req.Header.Set(k, v)
		}
		if !hasUA {
			ua := c.WebUserAgent()
			if ua == "" {
				ua = defaultHTTPUserAgent
			}
			req.Header.Set("User-Agent", ua)
		}
		if !hasAE {
			req.Header.Set("Accept-Encoding", "gzip, br, deflate")
		}
		if !hasCT && defaultCT != "" {
			req.Header.Set("Content-Type", defaultCT)
		}
		if c.cookies != nil {
			if jarCookie := c.cookies.CookieHeader(u); jarCookie != "" {
				if hasCookie {
					req.Header.Set("Cookie", req.Header.Get("Cookie")+"; "+jarCookie)
				} else {
					req.Header.Set("Cookie", jarCookie)
				}
			}
		}
		return req, nil
	}

	req, err := buildReq()
	if err != nil {
		return httpResponseData{}, err
	}

	client, h1Client := c.clientsSnapshot()
	var resp *http.Response
	if _, forceH1 := c.h1Hosts.Load(strings.ToLower(u.Host)); forceH1 {
		resp, err = h1Client.Do(req)
	} else {
		resp, err = client.Do(req)
		if err != nil && (method == http.MethodGet || method == http.MethodHead) && shouldRetryHTTP1(err) && ctx.Err() == nil {
			c.h1Hosts.Store(strings.ToLower(u.Host), struct{}{})
			if retryReq, rerr := buildReq(); rerr == nil {
				resp, err = h1Client.Do(retryReq)
			}
		}
	}
	if err != nil {
		return httpResponseData{}, err
	}
	defer resp.Body.Close()

	if c.cookies != nil {
		c.cookies.CaptureResponse(resp)
	}

	if maxBytes <= 0 {
		maxBytes = defaultMaxTextBodyBytes
	}
	body, err := readDecodedBody(resp, maxBytes)
	if err != nil {
		return httpResponseData{}, err
	}

	outHeaders := make(map[string]string, len(resp.Header))
	for k, vals := range resp.Header {
		if len(vals) > 0 {
			outHeaders[strings.ToLower(k)] = strings.Join(vals, ", ")
		}
	}
	return httpResponseData{
		Status:  resp.StatusCode,
		Headers: outHeaders,
		Body:    body,
	}, nil
}

func readDecodedBody(resp *http.Response, maxBytes int64) ([]byte, error) {
	var reader io.Reader = resp.Body
	var closer io.Closer
	enc := strings.ToLower(strings.TrimSpace(resp.Header.Get("Content-Encoding")))
	switch enc {
	case "br":
		reader = brotli.NewReader(resp.Body)
	case "gzip":
		gr, err := gzip.NewReader(resp.Body)
		if err != nil {
			return nil, fmt.Errorf("comic: gzip reader: %w", err)
		}
		closer = gr
		reader = gr
	case "deflate":
		fr := flate.NewReader(resp.Body)
		closer = fr
		reader = fr
	}
	if closer != nil {
		defer closer.Close()
	}

	limited := io.LimitReader(reader, maxBytes+1)
	b, err := io.ReadAll(limited)
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > maxBytes {
		return nil, fmt.Errorf("comic: response body exceeds limit (%d bytes)", maxBytes)
	}
	return b, nil
}

func encodeRequestBody(data any, contentType string) ([]byte, string, error) {
	if data == nil {
		return nil, "", nil
	}
	switch v := data.(type) {
	case string:
		return []byte(v), "", nil
	case []byte:
		return v, "", nil
	case map[string]any:
		if strings.Contains(strings.ToLower(contentType), "application/x-www-form-urlencoded") {
			form := url.Values{}
			for k, val := range v {
				form.Set(k, stringifyAny(val))
			}
			return []byte(form.Encode()), "", nil
		}
		b, err := json.Marshal(v)
		if err != nil {
			return nil, "", err
		}
		return b, "application/json", nil
	default:
		b, err := json.Marshal(v)
		if err != nil {
			return nil, "", err
		}
		return b, "application/json", nil
	}
}

func headerLookup(headers map[string]string, key string) string {
	for k, v := range headers {
		if strings.EqualFold(k, key) {
			return v
		}
	}
	return ""
}

func stringifyAny(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case bool:
		return strconv.FormatBool(x)
	case int:
		return strconv.Itoa(x)
	case int64:
		return strconv.FormatInt(x, 10)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	default:
		b, err := json.Marshal(x)
		if err != nil {
			return fmt.Sprint(x)
		}
		return string(b)
	}
}

func safeKeyFilePart(key string) string {
	var sb strings.Builder
	for _, r := range key {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.' {
			sb.WriteRune(r)
		} else {
			sb.WriteByte('_')
		}
	}
	out := strings.Trim(sb.String(), ".")
	if out == "" {
		return "source"
	}
	return out
}
