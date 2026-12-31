package yt

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"douyin/internal/securestore"
)

// Browser-cookie sign-in for PureWeb mode: persisted beside youtube-session.json
// (0600 via securestore), used on WEB InnerTube endpoints instead of TV OAuth.

// WebCookieFile keeps the browser-cookie sign-in in the profile directory.
const WebCookieFile = "youtube-web-cookie.json"

type persistedWebCookie struct {
	Cookie  string    `json:"cookie"`
	Account Account   `json:"account"`
	SavedAt time.Time `json:"savedAt"`
}

func (c *Client) webCookiePath() string {
	if strings.TrimSpace(c.cfg.ProfileDir) == "" {
		return ""
	}
	return filepath.Join(c.cfg.ProfileDir, WebCookieFile)
}

func (c *Client) loadWebCookie() {
	path := c.webCookiePath()
	if path == "" {
		return
	}
	b, err := securestore.ReadFile(path)
	if err != nil {
		return
	}
	var s persistedWebCookie
	if json.Unmarshal(b, &s) != nil || !hasAuthCookie(s.Cookie) {
		return
	}
	c.mu.Lock()
	c.webCookieSaved = strings.TrimSpace(s.Cookie)
	c.webAccount = s.Account
	c.mu.Unlock()
}

func (c *Client) saveWebCookieFile(s persistedWebCookie) error {
	path := c.webCookiePath()
	if path == "" {
		return nil
	}
	if strings.TrimSpace(s.Cookie) == "" {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return securestore.WriteFile(path, b)
}

func (c *Client) hasSavedWebCookie() bool {
	c.mu.RLock()
	saved := c.webCookieSaved
	c.mu.RUnlock()
	return hasAuthCookie(saved)
}

// hasWebCookie tells whether the account is a browser cookie's. A web sign-in
// that needs its own consent is for playback alone: it may be another account
// than the synced one, which keeps the subscriptions and likes.
func (c *Client) hasWebCookie() bool {
	return !c.cfg.RequireWebConsent && hasAuthCookie(c.webCookie())
}

func hasAuthCookie(cookie string) bool {
	if strings.TrimSpace(cookie) == "" {
		return false
	}
	return cookieValue(cookie, "SAPISID") != "" || cookieValue(cookie, "__Secure-3PAPISID") != ""
}

// SetWebCookie verifies a browser Cookie header (or Cookie-Editor JSON export)
// against WEB account endpoints, persists it locally on success, and makes it
// the active sign-in. Existing YouTube cookies are not modified until it passes.
func (c *Client) SetWebCookie(ctx context.Context, raw string) (Account, error) {
	cleaned := normalizeCookieInput(raw)
	if cleaned == "" || !hasAuthCookie(cleaned) {
		return Account{}, errors.New("Cookie 里找不到 SAPISID 或 __Secure-3PAPISID，请确认已登录 youtube.com 后再复制")
	}
	if webAuthorization(cleaned, c.now()) == "" {
		return Account{}, errors.New("Cookie 缺少可用于网页签名的 SAPISID / __Secure-3PAPISID")
	}
	acc, err := c.webAccountForCookie(ctx, cleaned)
	if err != nil {
		return Account{}, err
	}
	c.sessionSaveMu.Lock()
	c.mu.Lock()
	c.webCookieSaved = cleaned
	c.webAccount = acc
	c.mu.Unlock()
	err = c.saveWebCookieFile(persistedWebCookie{Cookie: cleaned, Account: acc, SavedAt: c.now()})
	c.sessionSaveMu.Unlock()
	if err != nil {
		return Account{}, err
	}
	return acc, nil
}

// HasWebLogin reports whether a browser-cookie sign-in is kept: it is then the
// account in use, whichever TV login is kept beside it.
func (c *Client) HasWebLogin() bool { return c.hasSavedWebCookie() }

// ClearWebCookie forgets the persisted browser cookie sign-in.
func (c *Client) ClearWebCookie() error {
	c.sessionSaveMu.Lock()
	c.mu.Lock()
	c.webCookieSaved = ""
	c.webAccount = Account{}
	c.mu.Unlock()
	err := c.saveWebCookieFile(persistedWebCookie{})
	c.sessionSaveMu.Unlock()
	return err
}

func (c *Client) webAccountForCookie(ctx context.Context, cookie string) (Account, error) {
	doc, err := c.postWebAs(ctx, "account/accounts_list", map[string]any{}, cookie)
	if err == nil {
		if acc := parseAccountFromDoc(doc); acc.Name != "" {
			return acc, nil
		}
	}
	doc, err2 := c.postWebAs(ctx, "account/account_menu", map[string]any{"deviceTheme": "DEVICE_THEME_SUPPORTED"}, cookie)
	if err2 == nil {
		if acc := parseAccountFromDoc(doc); acc.Name != "" {
			return acc, nil
		}
	}
	if err != nil {
		return Account{}, errors.New("网页 Cookie 登录校验失败：" + err.Error())
	}
	return Account{}, errors.New("Cookie 已过期或未被 YouTube 认可，请重新登录后再试")
}

var (
	reChromeVersion = regexp.MustCompile(`Chrome/([0-9.]+)`)
	reCookiePair    = regexp.MustCompile(`^[A-Za-z0-9_\-]+=.*$`)
)

func browserVersionOf(ua string) string {
	if m := reChromeVersion.FindStringSubmatch(ua); len(m) > 1 && m[1] != "" {
		return m[1]
	}
	return "131.0.0.0"
}

// normalizeCookieInput accepts a Cookie header, a "Cookie: ..." line, a cURL
// command containing -H 'cookie: ...', or a Cookie-Editor JSON cookie array.
func normalizeCookieInput(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if strings.HasPrefix(s, "[") {
		var items []struct {
			Name  string `json:"name"`
			Value string `json:"value"`
		}
		if json.Unmarshal([]byte(s), &items) == nil && len(items) > 0 {
			var parts []string
			for _, it := range items {
				n := strings.TrimSpace(it.Name)
				if n != "" {
					parts = append(parts, n+"="+it.Value)
				}
			}
			return strings.Join(parts, "; ")
		}
	}
	lower := strings.ToLower(s)
	if idx := strings.Index(lower, "cookie:"); idx >= 0 {
		s = s[idx+len("cookie:"):]
		if strings.HasPrefix(s, " ") {
			s = strings.TrimSpace(s)
		}
		if cut := strings.IndexAny(s, "'\"\r\n"); cut >= 0 && strings.Contains(s, "=") && !strings.Contains(s[:cut], ";") {
			// cURL single-header form: stop at closing quote/newline.
			s = s[:cut]
		}
	}
	// Split on semicolons and newlines so multi-line cookie dumps normalize too.
	fields := strings.FieldsFunc(s, func(r rune) bool { return r == ';' || r == '\n' || r == '\r' })
	var out []string
	for _, f := range fields {
		f = strings.TrimSpace(strings.Trim(f, "'\""))
		if reCookiePair.MatchString(f) {
			out = append(out, f)
		}
	}
	return strings.Join(out, "; ")
}
