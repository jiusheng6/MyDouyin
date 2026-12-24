package douyu

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	defaultPassportBaseURL       = "https://passport.douyu.com"
	defaultCookieRefreshInterval = 24 * time.Hour
	defaultCookieRefreshCooldown = 15 * time.Minute
	proactiveRefreshTimeout      = 3 * time.Second
	maxRefreshRedirectHops       = 3
)

// ErrSessionExpired indicates Douyu rejected the saved session during renewal
// (e.g. the user revoked the login server-side or the long-lived ticket expired).
var ErrSessionExpired = errors.New("douyu: session expired")

func (c *Client) passportBase() string {
	if strings.TrimSpace(c.PassportBaseURL) != "" {
		return strings.TrimRight(strings.TrimSpace(c.PassportBaseURL), "/")
	}
	return defaultPassportBaseURL
}

func (c *Client) refreshInterval() time.Duration {
	if c.RefreshInterval > 0 {
		return c.RefreshInterval
	}
	return defaultCookieRefreshInterval
}

func (c *Client) refreshCooldown() time.Duration {
	if c.RefreshCooldown > 0 {
		return c.RefreshCooldown
	}
	return defaultCookieRefreshCooldown
}

func hasDouyuAuthCookie(rawCookie string) bool {
	for part := range strings.SplitSeq(rawCookie, ";") {
		k, v, ok := strings.Cut(strings.TrimSpace(part), "=")
		if !ok {
			continue
		}
		name := strings.ToLower(strings.TrimSpace(k))
		val := strings.Trim(strings.TrimSpace(v), `"`)
		if val == "" || strings.EqualFold(val, "deleted") {
			continue
		}
		if name == "acf_auth" || (name == "acf_uid" && val != "0") || name == "wan_auth37wan" || name == "ltp0" {
			return true
		}
	}
	return false
}

func isDouyuSessionCookie(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "acf_auth", "acf_stk", "acf_ltkid", "acf_lt", "acf_uid",
		"acf_username", "acf_biz", "acf_ccn", "dy_did", "acf_did",
		"ltp0", "wan_auth37wan":
		return true
	default:
		return false
	}
}

func isDouyuAuthExpiredError(code int, msg string) bool {
	if code == 1 || code == 1001 {
		return true
	}
	low := strings.ToLower(strings.TrimSpace(msg))
	return strings.Contains(msg, "未登陆") ||
		strings.Contains(msg, "未登录") ||
		strings.Contains(msg, "过期") ||
		strings.Contains(low, "token") ||
		strings.Contains(low, "login")
}

func parseCookiePairsOrdered(raw string) ([]string, map[string]string) {
	if strings.TrimSpace(raw) == "" {
		return nil, map[string]string{}
	}
	var order []string
	vals := make(map[string]string)
	for part := range strings.SplitSeq(raw, ";") {
		k, v, ok := strings.Cut(strings.TrimSpace(part), "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.Trim(strings.TrimSpace(v), `"`)
		if k == "" || v == "" {
			continue
		}
		if _, exists := vals[k]; !exists {
			order = append(order, k)
		}
		vals[k] = v
	}
	return order, vals
}

func formatCookiePairsOrdered(order []string, vals map[string]string) string {
	parts := make([]string, 0, len(order))
	for _, k := range order {
		if v := vals[k]; v != "" {
			parts = append(parts, k+"="+v)
		}
	}
	return strings.Join(parts, "; ")
}

func applyCookieOverlay(base string, overlay map[string]string) string {
	order, vals := parseCookiePairsOrdered(base)
	for k, v := range overlay {
		if k == "" || v == "" {
			continue
		}
		if _, exists := vals[k]; !exists {
			order = append(order, k)
		}
		vals[k] = v
	}
	return formatCookiePairsOrdered(order, vals)
}

func filterRenewableCookies(incoming []*http.Cookie, now time.Time) []*http.Cookie {
	if len(incoming) == 0 {
		return nil
	}
	byName := make(map[string]int, len(incoming))
	out := make([]*http.Cookie, 0, len(incoming))
	for _, ck := range incoming {
		if ck == nil {
			continue
		}
		name := strings.TrimSpace(ck.Name)
		val := strings.Trim(strings.TrimSpace(ck.Value), `"`)
		if name == "" || val == "" || strings.EqualFold(val, "deleted") {
			continue
		}
		if ck.MaxAge < 0 {
			continue
		}
		if !ck.Expires.IsZero() && !ck.Expires.After(now) {
			continue
		}
		cp := *ck
		cp.Name = name
		cp.Value = val
		if strings.TrimSpace(cp.Domain) == "" {
			cp.Domain = ".douyu.com"
		}
		if strings.TrimSpace(cp.Path) == "" {
			cp.Path = "/"
		}
		if cp.MaxAge > 0 && cp.Expires.IsZero() {
			cp.Expires = now.Add(time.Duration(cp.MaxAge) * time.Second)
		}
		if idx, exists := byName[name]; exists {
			out[idx] = &cp
		} else {
			byName[name] = len(out)
			out = append(out, &cp)
		}
	}
	return out
}

// MergeCookieHeader merges valid Set-Cookie updates into a Cookie header string,
// preserving existing unrelated cookies and never clobbering cookies with empty
// or expired updates.
func MergeCookieHeader(base string, incoming []*http.Cookie, now time.Time) (string, bool) {
	valid := filterRenewableCookies(incoming, now)
	if len(valid) == 0 {
		return strings.TrimSpace(base), false
	}
	order, vals := parseCookiePairsOrdered(base)
	changed := false
	for _, ck := range valid {
		if prev, exists := vals[ck.Name]; !exists {
			order = append(order, ck.Name)
			vals[ck.Name] = ck.Value
			changed = true
		} else if prev != ck.Value {
			vals[ck.Name] = ck.Value
			changed = true
		}
	}
	if !changed {
		return strings.TrimSpace(base), false
	}
	return formatCookiePairsOrdered(order, vals), true
}

func (c *Client) captureResponseCookies(resp *http.Response) {
	if resp == nil {
		return
	}
	raw := resp.Cookies()
	if len(raw) == 0 {
		return
	}
	if !hasDouyuAuthCookie(c.cookie()) {
		return
	}
	c.applySetCookies(raw, false)
}

func (c *Client) applySetCookies(incoming []*http.Cookie, forcePersistOnRenewal bool) bool {
	now := c.now()
	valid := filterRenewableCookies(incoming, now)
	if len(valid) == 0 {
		return false
	}

	base := ""
	if c.cookieFunc != nil {
		base = strings.TrimSpace(c.cookieFunc())
	}

	c.cookieMu.Lock()
	if base != c.cookieBase {
		c.cookieBase = base
		clear(c.cookieOverlay)
	}
	if !hasDouyuAuthCookie(applyCookieOverlay(c.cookieBase, c.cookieOverlay)) {
		c.cookieMu.Unlock()
		return false
	}
	_, current := parseCookiePairsOrdered(applyCookieOverlay(c.cookieBase, c.cookieOverlay))
	toPersist := make([]*http.Cookie, 0, len(valid))
	for _, ck := range valid {
		prev, exists := current[ck.Name]
		valueChanged := !exists || prev != ck.Value
		if valueChanged || (forcePersistOnRenewal && isDouyuSessionCookie(ck.Name)) {
			toPersist = append(toPersist, ck)
			if c.cookieOverlay == nil {
				c.cookieOverlay = make(map[string]string)
			}
			c.cookieOverlay[ck.Name] = ck.Value
		}
	}
	if len(toPersist) == 0 {
		c.cookieMu.Unlock()
		return false
	}
	c.lastCookieWrite = now
	cb := c.OnCookiesUpdated
	c.cookieMu.Unlock()

	if cb != nil {
		cb(toPersist)
	}
	return true
}

func (c *Client) cookieUpdatedTime() time.Time {
	c.cookieMu.Lock()
	lastWrite := c.lastCookieWrite
	c.cookieMu.Unlock()

	var ext time.Time
	if c.CookieUpdatedAt != nil {
		ext = c.CookieUpdatedAt()
	}
	if ext.After(lastWrite) {
		return ext
	}
	return lastWrite
}

func (c *Client) needsProactiveRefresh() bool {
	if !hasDouyuAuthCookie(c.cookie()) {
		return false
	}
	updatedAt := c.cookieUpdatedTime()
	if updatedAt.IsZero() {
		return false
	}
	now := c.now()
	if now.Sub(updatedAt) < c.refreshInterval() {
		return false
	}
	c.refreshMu.Lock()
	cooling := !c.lastRefreshAttempt.IsZero() && now.Sub(c.lastRefreshAttempt) < c.refreshCooldown()
	c.refreshMu.Unlock()
	return !cooling
}

func (c *Client) maybeProactiveRefresh(ctx context.Context) {
	if !c.needsProactiveRefresh() {
		return
	}
	rctx, cancel := context.WithTimeout(ctx, proactiveRefreshTimeout)
	defer cancel()
	_, _ = c.tryRefreshSession(rctx, false)
}

// RefreshSession attempts to renew Douyu login cookies using Douyu's passport
// safeAuth endpoint and web keepalive fallback, persisting any Set-Cookie
// renewals via OnCookiesUpdated.
func (c *Client) RefreshSession(ctx context.Context) (bool, error) {
	return c.tryRefreshSession(ctx, true)
}

func (c *Client) tryRefreshSession(ctx context.Context, reactive bool) (bool, error) {
	curCookie := c.cookie()
	if !hasDouyuAuthCookie(curCookie) {
		return false, nil
	}

	c.refreshMu.Lock()
	defer c.refreshMu.Unlock()

	now := c.now()
	if !c.lastRefreshAttempt.IsZero() && now.Sub(c.lastRefreshAttempt) < c.refreshCooldown() {
		return false, nil
	}
	if !reactive {
		updatedAt := c.cookieUpdatedTime()
		if updatedAt.IsZero() || now.Sub(updatedAt) < c.refreshInterval() {
			return false, nil
		}
	}
	c.lastRefreshAttempt = now

	// Re-read after acquiring lock in case cookies changed while waiting.
	curCookie = c.cookie()
	if !hasDouyuAuthCookie(curCookie) {
		return false, nil
	}

	var collected []*http.Cookie
	var lastErr error
	revoked := false

	// 1. Douyu Passport silent token exchange (uses LTP0 + dy_did to mint fresh acf_auth/acf_stk).
	safeAuthURL := c.passportBase() + "/lapi/passport/iframe/safeAuth?client_id=1&t=" + strconv.FormatInt(now.UnixMilli(), 10)
	passportCookies, _, err := c.fetchRefreshCookies(ctx, safeAuthURL, curCookie)
	if err != nil {
		lastErr = err
	} else if len(passportCookies) > 0 {
		collected = append(collected, passportCookies...)
	}

	hasSessionRenewal := false
	for _, ck := range filterRenewableCookies(collected, now) {
		if isDouyuSessionCookie(ck.Name) {
			hasSessionRenewal = true
			break
		}
	}

	// 2. Fallback to www.douyu.com/member/cp when safeAuth returned no session cookies
	// (e.g. cookies imported without LTP0, or sliding renewal on web domain).
	if !hasSessionRenewal && ctx.Err() == nil {
		workingCookie, _ := MergeCookieHeader(curCookie, collected, now)
		webCookies, redirectedToLogin, werr := c.fetchRefreshCookies(ctx, c.webBase()+"/member/cp", workingCookie)
		if werr != nil && lastErr == nil {
			lastErr = werr
		}
		if redirectedToLogin {
			revoked = true
		}
		if len(webCookies) > 0 {
			collected = append(collected, webCookies...)
		}
	}

	if len(collected) > 0 {
		if c.applySetCookies(collected, true) {
			return true, nil
		}
	}
	if revoked {
		return false, ErrSessionExpired
	}
	return false, lastErr
}

func (c *Client) fetchRefreshCookies(ctx context.Context, startURL, cookieHeader string) ([]*http.Cookie, bool, error) {
	noRedirect := *c.httpClient
	noRedirect.CheckRedirect = func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}

	currentURL := startURL
	workingCookie := cookieHeader
	var collected []*http.Cookie
	redirectedToLogin := false

	for hop := 0; hop <= maxRefreshRedirectHops; hop++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, currentURL, nil)
		if err != nil {
			return collected, redirectedToLogin, err
		}
		req.Header.Set("User-Agent", DesktopUA)
		req.Header.Set("Referer", c.webBase()+"/")
		if workingCookie != "" {
			req.Header.Set("Cookie", workingCookie)
		}

		resp, err := noRedirect.Do(req)
		if err != nil {
			return collected, redirectedToLogin, err
		}
		hopCookies := resp.Cookies()
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
		_ = resp.Body.Close()

		if len(hopCookies) > 0 {
			collected = append(collected, hopCookies...)
			workingCookie, _ = MergeCookieHeader(workingCookie, hopCookies, c.now())
		}

		loc := strings.TrimSpace(resp.Header.Get("Location"))
		if resp.StatusCode >= 300 && resp.StatusCode < 400 && loc != "" {
			nextURL, perr := req.URL.Parse(loc)
			if perr != nil {
				break
			}
			lowLoc := strings.ToLower(nextURL.String())
			if strings.Contains(lowLoc, "/index/login") || strings.Contains(lowLoc, "/member/login") {
				redirectedToLogin = true
				break
			}
			if !c.isAllowedRefreshHost(nextURL.Hostname()) {
				break
			}
			currentURL = nextURL.String()
			continue
		}
		break
	}
	return collected, redirectedToLogin, nil
}

func (c *Client) isAllowedRefreshHost(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	if h == "" {
		return false
	}
	if h == "douyu.com" || strings.HasSuffix(h, ".douyu.com") {
		return true
	}
	for _, base := range []string{c.webBase(), c.passportBase()} {
		if u, err := url.Parse(base); err == nil && strings.EqualFold(u.Hostname(), h) {
			return true
		}
	}
	return false
}

func isDegradedLoggedInStream(cookie, targetRate string, data *h5PlayData) bool {
	if data == nil || targetRate != "0" || !hasDouyuAuthCookie(cookie) {
		return false
	}
	if len(data.Multirates) <= 1 {
		return false
	}
	curIdx := indexOfRate(data.Multirates, data.Rate)
	return curIdx > 0
}
