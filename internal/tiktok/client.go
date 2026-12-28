// Package tiktok talks to TikTok's web API. Read and write API calls route
// through the lightweight same-origin TikTok WebView (dy.Web) so TikTok's own
// security SDK supplies X-Bogus / X-Gnarly / msToken and browser TLS identity,
// while media and cover downloads flow through TikTok's proxy (proxy.go)
// carrying the session's tt_chain_token cookie.
package tiktok

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"douyin/internal/dy"
	"douyin/internal/media"
	"douyin/internal/netproxy"
	ttsign "douyin/internal/sign/tiktok"
	"golang.org/x/net/html"
)

const (
	BaseURL = "https://www.tiktok.com"
	ua      = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
)

// ErrVerify signals that TikTok held back a response pending captcha verification.
var ErrVerify = errors.New("tiktok: verification required")

// VerifyError is ErrVerify with the read TikTok asks a verification for: fetched
// from a TikTok page the user can see, it brings the verification up there.
type VerifyError struct{ URL string }

func (e *VerifyError) Error() string { return ErrVerify.Error() }
func (e *VerifyError) Unwrap() error { return ErrVerify }

// ErrNeedLogin signals that TikTok refused an action because the user is logged out.
var ErrNeedLogin = errors.New("TikTok 需要先登录账号")

type login struct {
	cookie      string
	mediaCookie string
	msToken     string
	csrfToken   string
	chainToken  string
	sessionID   string
}

func loginFromCookies(cs []dy.Cookie) login {
	var l login
	seenAll := make(map[string]int, len(cs))
	parts := make([]string, 0, len(cs))
	seenMedia := make(map[string]int, len(cs))
	mediaParts := make([]string, 0, len(cs))
	now := time.Now().Unix()

	for _, ck := range cs {
		if ck.Name == "" || ck.Value == "" || (ck.Expires > 0 && ck.Expires <= now) {
			continue
		}
		// Only the browser can apply path-specific cookies to the right
		// request. Our flattened headers also serve account and media URLs.
		if ck.Path != "" && ck.Path != "/" {
			continue
		}
		pair := ck.Name + "=" + ck.Value
		dom := strings.ToLower(strings.TrimSpace(ck.Domain))
		isRootDomain := dom == "" || dom == ".tiktok.com" || dom == "tiktok.com"

		if idx, ok := seenAll[ck.Name]; ok {
			if isRootDomain {
				parts[idx] = pair
			}
		} else {
			seenAll[ck.Name] = len(parts)
			parts = append(parts, pair)
		}
		if isRootDomain {
			if idx, ok := seenMedia[ck.Name]; ok {
				mediaParts[idx] = pair
			} else {
				seenMedia[ck.Name] = len(mediaParts)
				mediaParts = append(mediaParts, pair)
			}
		}

		switch ck.Name {
		case "msToken":
			if l.msToken == "" || isRootDomain {
				l.msToken = ck.Value
			}
		case "tt_csrf_token":
			l.csrfToken = ck.Value
		case "tt_chain_token":
			if l.chainToken == "" || isRootDomain {
				l.chainToken = ck.Value
			}
		case "sessionid", "sessionid_ss", "sid_tt":
			if l.sessionID == "" && ck.Value != "" {
				l.sessionID = ck.Value
			}
		}
	}
	l.cookie = strings.Join(parts, "; ")
	if len(mediaParts) > 0 {
		l.mediaCookie = strings.Join(mediaParts, "; ")
	} else {
		l.mediaCookie = l.cookie
	}
	return l
}

// LoggedIn reports whether cs carries an active TikTok login session cookie.
func LoggedIn(cs []dy.Cookie) bool {
	return loginFromCookies(cs).sessionID != ""
}

// HasSession reports whether the client currently holds a TikTok login session cookie.
func (c *Client) HasSession() bool {
	return c.cookies().sessionID != ""
}

// Client talks to TikTok's web API and media CDN.
type Client struct {
	http              *http.Client
	media             *http.Client // the same, untimed, for the player's streams
	proxy             netproxy.Resolver
	baseURL           string // defaults to BaseURL; overridable in tests
	translateURL      string // custom single-endpoint override in tests
	translateMu       sync.Mutex
	translateCache    map[string]string
	translateCooldown map[string]time.Time
	translateChain    []translateProvider // optional test override for fallback chain
	login             atomic.Pointer[login]
	cookieSaveMu      sync.Mutex
	webStore          *WebCookieStore
	savedCookies      []byte
	savedProtected    bool
	webMu             sync.RWMutex
	web               dy.Web
	pageMu            sync.RWMutex // held to write by a trip to the LIVE page (liveFeed), to read by API calls through web
	webUA             atomic.Value // string captured from WebView navigator.userAgent
	region            atomic.Value // string, e.g. "US"
	lang              atomic.Value // string, e.g. "en"
}

// New creates a TikTok client, loading saved cookies if present.
func New() (*Client, error) {
	return NewWithWebStore(nil)
}

// NewWithWebStore keeps a server profile isolated from the platform default.
func NewWithWebStore(store *WebCookieStore) (*Client, error) {
	c := &Client{baseURL: BaseURL, webStore: store}
	tr := newTransport(c.proxyFor)
	c.http = &http.Client{Timeout: 45 * time.Second, Transport: tr}
	c.media = &http.Client{Transport: tr, CheckRedirect: keepTikTokCookie}
	c.region.Store("US")
	c.lang.Store("en")
	if err := c.ReloadCookies(); err != nil && !errors.Is(err, os.ErrNotExist) && (errors.Is(err, ErrCookieStore) || !errors.Is(err, os.ErrPermission)) {
		return c, err
	}
	return c, nil
}

// keepTikTokCookie follows up to 10 redirects, as Go does, and carries the
// first request's Cookie to the next while every hop is a TikTok host and
// the next goes over HTTPS. Go drops it on a hop to another host, and
// www.tiktok.com's play address sends the player on to a CDN host, as
// v16-webapp-prime.us.tiktok.com, that answers 403 without it (#1063).
func keepTikTokCookie(req *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		return errors.New("stopped after 10 redirects")
	}
	ck := via[0].Header.Get("Cookie")
	if ck == "" || req.URL.Scheme != "https" || !media.IsTikTokMediaHost(req.URL.Hostname()) {
		return nil
	}
	for _, r := range via {
		if !media.IsTikTokMediaHost(r.URL.Hostname()) {
			return nil
		}
	}
	req.Header.Set("Cookie", ck)
	return nil
}

// SetBaseURLForTest overrides the API base URL in tests.
func (c *Client) SetBaseURLForTest(raw string) { c.baseURL = raw }

// SetWeb attaches the TikTok WebView host used for signed same-origin requests.
func (c *Client) SetWeb(w dy.Web) {
	c.webMu.Lock()
	c.web = w
	c.webMu.Unlock()
}

func (c *Client) getWeb() dy.Web {
	c.webMu.RLock()
	defer c.webMu.RUnlock()
	return c.web
}

// SetRegion updates the TikTok region and language parameters.
func (c *Client) SetRegion(region, lang string) {
	region = strings.ToUpper(strings.TrimSpace(region))
	if region == "" {
		region = "US"
	}
	lang = strings.TrimSpace(lang)
	if lang == "" {
		lang = "en"
	}
	c.region.Store(region)
	c.lang.Store(lang)
}

func (c *Client) currentRegion() (string, string) {
	r, _ := c.region.Load().(string)
	l, _ := c.lang.Load().(string)
	if r == "" {
		r = "US"
	}
	if l == "" {
		l = "en"
	}
	return r, l
}

func (c *Client) httpClient() *http.Client { return c.http }

// MediaClient fetches the player's TikTok streams (media.StreamOptions.Client)
// through TikTok's proxy, with no time limit on a stream's body.
func (c *Client) MediaClient() *http.Client { return c.media }

// ReloadCookies reads persisted TikTok cookies into memory, migrating legacy
// plaintext cookies.json to cookies.dpapi when a CookieProtector is active.
func (c *Client) ReloadCookies() error {
	c.cookieSaveMu.Lock()
	defer c.cookieSaveMu.Unlock()
	if c.webStore != nil {
		raw, err := c.webStore.read()
		if err != nil {
			return err
		}
		var cs []dy.Cookie
		if json.Unmarshal(raw, &cs) != nil {
			return ErrCookieStore
		}
		l := loginFromCookies(cs)
		c.login.Store(&l)
		c.savedCookies, c.savedProtected = raw, true
		return nil
	}
	p := activeCookieProtector()
	cs, raw, err := loadPersistedCookies(p, true)
	if err != nil {
		return err
	}
	l := loginFromCookies(cs)
	c.login.Store(&l)
	c.savedCookies = raw
	c.savedProtected = p != nil
	return nil
}

// SaveCookies persists cs (encrypted via CookieProtector when active, e.g.
// Windows DPAPI) and updates in-memory credentials once persistence succeeds.
func (c *Client) SaveCookies(cs []dy.Cookie) error {
	c.cookieSaveMu.Lock()
	defer c.cookieSaveMu.Unlock()
	return c.saveCookiesLocked(cs)
}

func (c *Client) saveCookiesLocked(cs []dy.Cookie) error {
	l := loginFromCookies(cs)
	b, err := json.Marshal(cs)
	if err != nil {
		return err
	}
	p := activeCookieProtector()
	if c.webStore != nil {
		p = c.webStore
	}
	if bytes.Equal(b, c.savedCookies) && c.savedProtected == (p != nil) {
		c.login.Store(&l)
		return nil
	}
	if c.webStore != nil {
		err = c.webStore.save(b)
	} else {
		err = savePersistedCookies(p, b)
	}
	if err != nil {
		return err
	}
	c.login.Store(&l)
	c.savedCookies = b
	c.savedProtected = p != nil
	return nil
}

// Logout clears saved TikTok cookie files (protected and legacy, plus .tmp)
// and resets the session to anonymous.
func (c *Client) Logout() error {
	c.cookieSaveMu.Lock()
	defer c.cookieSaveMu.Unlock()
	if c.webStore != nil {
		if err := c.webStore.logout(); err != nil {
			return err
		}
	}
	c.savedCookies = nil
	c.savedProtected = false
	c.login.Store(&login{})
	if c.webStore != nil {
		return nil
	}
	return removeAllCookieFiles()
}

func (c *Client) cookies() login {
	if l := c.login.Load(); l != nil {
		return *l
	}
	return login{}
}

// SyncCookies pulls fresh cookies (including tt_chain_token) from the attached WebView.
func (c *Client) SyncCookies() {
	w := c.getWeb()
	if w == nil {
		return
	}
	before := c.login.Load()
	if cs, err := w.Cookies(); err == nil && len(cs) > 0 {
		c.cookieSaveMu.Lock()
		defer c.cookieSaveMu.Unlock()
		// A page read that started before logout/import must never restore
		// the old account over the new one.
		if c.login.Load() != before {
			return
		}
		// A failed browser request can yield guest cookies. Never replace
		// a server login with a guest response or revive it after logout.
		if c.webStore != nil && (before == nil || before.sessionID == "" || !LoggedIn(cs)) {
			return
		}
		if err := c.saveCookiesLocked(cs); err != nil {
			log.Printf("tiktok: save synced cookies: %v", err)
		}
	}
}

func regionTimezone(region string) string {
	switch strings.ToUpper(strings.TrimSpace(region)) {
	case "TW", "HK":
		return "Asia/Taipei"
	case "JP":
		return "Asia/Tokyo"
	case "KR":
		return "Asia/Seoul"
	case "SG":
		return "Asia/Singapore"
	case "GB":
		return "Europe/London"
	default:
		return "America/New_York"
	}
}

func regionBrowserLang(region, fallback string) string {
	switch strings.ToUpper(strings.TrimSpace(region)) {
	case "TW":
		return "zh-TW"
	case "HK":
		return "zh-HK"
	case "JP":
		return "ja-JP"
	case "KR":
		return "ko-KR"
	case "SG":
		return "zh-SG"
	case "GB":
		return "en-GB"
	case "US":
		return "en-US"
	default:
		if fallback != "" {
			return fallback
		}
		return "en-US"
	}
}

func (c *Client) commonQuery(extra string) string {
	region, lang := c.currentRegion()
	browserLang := regionBrowserLang(region, lang)
	tz := regionTimezone(region)
	q := "aid=1988&app_language=" + url.QueryEscape(lang) +
		"&app_name=tiktok_web&browser_language=" + url.QueryEscape(browserLang) +
		"&browser_name=Mozilla&browser_online=true&browser_platform=Win32" +
		"&cookie_enabled=true&device_platform=web_pc&os=windows" +
		"&priority_region=" + url.QueryEscape(region) +
		"&region=" + url.QueryEscape(region) +
		"&tz_name=" + url.QueryEscape(tz)
	if extra != "" {
		q += "&" + extra
	}
	return q
}

// query is commonQuery as path takes it. To an Android WebView TikTok answers
// comments and their replies with nothing when device_platform is there,
// web_pc or web_mobile, and in full without it (5 videos of 5, 2026-12-26);
// feeds and search come either way (#1616).
func (c *Client) query(path, extra string) string {
	q := c.commonQuery(extra)
	if strings.HasPrefix(path, commentListPath) {
		q = strings.Replace(q, "&device_platform=web_pc", "", 1)
	}
	return q
}

// call executes a TikTok API request. When a WebView is attached, the call runs
// inside the same-origin page so TikTok's own security scripts sign it.
func (c *Client) call(method, path, extra, body string) ([]byte, error) {
	relURL := path + "?" + c.query(path, extra)
	if w := c.getWeb(); w != nil {
		return c.callViaWeb(w, method, relURL, body)
	}
	fullURL := strings.TrimRight(c.baseURL, "/") + relURL
	return c.callDirect(method, fullURL, body)
}

// Browser responses are not proof of account or signature validity. Only
// retain coarse observations about this call, never URLs, headers or bodies.
var (
	ErrEmptyResponse     = errors.New("TikTok 返回空响应")
	ErrHTMLResponse      = errors.New("TikTok 返回了网页，未收到接口数据")
	ErrRegionUnavailable = errors.New("TikTok 当前地区不可用，请检查网络出口")
)

type BrowserReplyError struct {
	Cause         error
	Status        int
	PageReady     *bool
	SignatureSeen bool
}

func (e *BrowserReplyError) Error() string { return e.Cause.Error() }
func (e *BrowserReplyError) Unwrap() error { return e.Cause }

func classifyHTMLReply(text string, unsupportedRegion bool) error {
	// Ordinary pages also load security scripts. A script filename is
	// insufficient evidence that this request was challenged.
	z := html.NewTokenizer(strings.NewReader(text))
	for kind := z.Next(); kind != html.ErrorToken; kind = z.Next() {
		if kind != html.StartTagToken && kind != html.SelfClosingTagToken {
			continue
		}
		token := z.Token()
		switch token.Data {
		case "div", "iframe", "section", "form":
			for _, a := range token.Attr {
				if a.Key == "id" {
					switch strings.ToLower(a.Val) {
					case "captcha", "captcha-container", "captcha_container", "verifycenter", "verify-bar":
						return ErrVerify
					}
				}
			}
		}
	}
	if unsupportedRegion {
		return ErrRegionUnavailable
	}
	return ErrHTMLResponse
}

// csrfToken is the tt-csrf-token header TikTok's web app puts on every write:
// the tt_csrf_token cookie echoed back, which the server checks against the
// cookie. The cookie is HttpOnly, so page scripts cannot read it; Go holds it.
func (c *Client) csrfToken(method string) string {
	if method != http.MethodPost {
		return ""
	}
	return c.cookies().csrfToken
}

func (c *Client) callViaWeb(w dy.Web, method, relURL, body string) ([]byte, error) {
	c.pageMu.RLock()
	defer c.pageMu.RUnlock()
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	if method == http.MethodPost {
		// The page sends its own cookie store's token, which may be newer than ours.
		signed := c.HasSession()
		c.SyncCookies()
		if signed && !c.HasSession() {
			return nil, ErrNeedLogin
		}
	}
	loggedIn := "false"
	if c.cookies().sessionID != "" {
		loggedIn = "true"
	}
	args, _ := json.Marshal([]string{method, relURL, body, loggedIn, c.csrfToken(method)})
	js := "const [method, rawUrl, body, goLoggedIn, csrfToken] = " + string(args) + ";\n" +
		fmt.Sprintf("const serverPage = %t;\n", c.webStore != nil) + `
let rel = rawUrl.startsWith("http") ? new URL(rawUrl).pathname + new URL(rawUrl).search : rawUrl;
// commonQuery has desktop defaults. Describe the browser that is actually
// making the request, leaving the user's selected content region unchanged.
if (serverPage) {
  const u = new URL(rel, location.origin);
  const os = navigator.userAgentData?.platform?.toLowerCase();
  if (os) u.searchParams.set("os", os);
  else u.searchParams.delete("os");
  if (navigator.platform) u.searchParams.set("browser_platform", navigator.platform);
  else u.searchParams.delete("browser_platform");
  if (navigator.language) u.searchParams.set("browser_language", navigator.language);
  const tz = Intl.DateTimeFormat().resolvedOptions().timeZone;
  if (tz) u.searchParams.set("tz_name", tz);
  rel = u.pathname + u.search;
}
const getCookie = (name) => {
  const m = document.cookie.match(new RegExp("(?:^|;\\s*)" + name + "=([^;]+)"));
  return m ? decodeURIComponent(m[1]) : "";
};
const addParam = (k, v) => {
  if (!v || rel.includes(k + "=")) return;
  rel += (rel.includes("?") ? "&" : "?") + k + "=" + encodeURIComponent(v);
};
let wid = "", odinId = "", webIdTime = "", pageCsrf = "", pageLoggedIn = false;
try {
  const el = document.getElementById("__UNIVERSAL_DATA_FOR_REHYDRATION__");
  if (el && el.textContent) {
    const d = JSON.parse(el.textContent);
    const ctx = d && d.__DEFAULT_SCOPE__ && d.__DEFAULT_SCOPE__["webapp.app-context"];
    if (ctx) {
      if (ctx.wid) wid = String(ctx.wid);
      if (ctx.odinId) odinId = String(ctx.odinId);
      if (ctx.webIdCreatedTime) webIdTime = String(ctx.webIdCreatedTime);
      if (ctx.csrfToken) pageCsrf = String(ctx.csrfToken);
      if (ctx.user && (ctx.user.uid || ctx.user.secUid)) pageLoggedIn = true;
    }
  }
} catch {}
const postCsrf = csrfToken || pageCsrf;
const isLogin = (goLoggedIn === "true" || pageLoggedIn || !!getCookie("sessionid"));
addParam("WebIdLastTime", webIdTime || String(Math.floor(Date.now() / 1000)));
addParam("channel", "tiktok_web");
addParam("data_collection_enabled", "true");
addParam("device_id", wid);
addParam("odinId", odinId || wid);
addParam("verifyFp", getCookie("s_v_web_id"));
addParam("browser_version", navigator.appVersion || "5.0");
addParam("focus_state", "true");
addParam("history_len", String(Math.max(2, history.length || 2)));
addParam("is_fullscreen", "false");
addParam("is_page_visible", "true");
addParam("tz_name", Intl.DateTimeFormat().resolvedOptions().timeZone || "Asia/Tokyo");
addParam("screen_width", String(screen.width || 1920));
addParam("screen_height", String(screen.height || 1080));
addParam("user_is_login", isLogin ? "true" : "false");
const full = location.origin + rel;
const pathOnly = rel.split("?")[0];
// A previous resource timing entry for this path may belong to a different
// request. Inspect only this response URL and keep no query values.
const details = (responseURL, header) => {
  let hasBogus = false, hasGnarly = false, msN = 0, unsupportedRegion = false;
  try {
    const u = new URL(responseURL);
    if (u.origin === location.origin) {
      unsupportedRegion = u.pathname.startsWith("/hk/about");
      if (u.pathname === pathOnly) {
        for (const [name, value] of u.searchParams) {
          if (!value) continue;
          if (name.toLowerCase() === "x-bogus") hasBogus = true;
          if (name.toLowerCase() === "x-gnarly") hasGnarly = true;
          if (name.toLowerCase() === "mstoken") msN++;
        }
      }
    }
  } catch {}
  return { hasBogus, hasGnarly, msN, unsupportedRegion,
    challenge: !!(header("bdturing-verify") || header("x-tt-verify")),
    contentType: header("content-type") || "" };
};
const failed = () => ({ status: 0, text: "", msN: 0 });
const doFetch = async (targetUrl) => {
  try {
    const headers = { "accept": "application/json, text/plain, */*" };
    const opts = { method, credentials: "include", headers };
    if (method === "POST") {
      opts.redirect = "error";
      headers["content-type"] = "application/x-www-form-urlencoded; charset=UTF-8";
      if (postCsrf) headers["tt-csrf-token"] = postCsrf;
      opts.body = body;
    }
    const r = await fetch(targetUrl, opts);
    const info = details(r.url, name => r.headers.get(name));
    return { ...info, status: r.status, text: info.challenge ? "" : await r.text() };
  } catch {
    return failed();
  }
};
const doXHR = (targetUrl) => new Promise((resolve) => {
  const xhr = new XMLHttpRequest();
  xhr.open("GET", targetUrl, true);
  xhr.withCredentials = true;
  xhr.setRequestHeader("Accept", "application/json, text/plain, */*");
  xhr.onload = () => {
    const info = details(xhr.responseURL, name => xhr.getResponseHeader(name));
    resolve({ ...info, status: xhr.status, text: info.challenge ? "" : xhr.responseText || "" });
  };
  xhr.onerror = () => resolve(failed());
  xhr.send();
});
let anyBogus = false, anyGnarly = false;
const track = (r) => {
  if (r.hasBogus) anyBogus = true;
  if (r.hasGnarly) anyGnarly = true;
  return r;
};
const retryable = r => !r.challenge && (r.status === 0 || (r.status === 200 && !r.text));
let res = track(await doFetch(full));
// Never replay writes, a verification challenge or an HTTP error. Let
// the server's warmed page own its requests, without reinitializing it.
if (method === "GET" && !serverPage) {
if (retryable(res) && res.msN === 0) {
  const ms = getCookie("msToken");
  if (ms) {
    res = track(await doFetch(full + "&msToken=" + encodeURIComponent(ms)));
  }
}
if (retryable(res)) {
  res = track(await doXHR(full));
}
if (retryable(res) && !anyBogus && !anyGnarly) {
  res = track(await doFetch(rel));
  if (retryable(res) && !anyBogus && !anyGnarly) {
    res = track(await doXHR(rel));
  }
}
if (retryable(res) && !anyBogus && !anyGnarly &&
    window.byted_acrawler && typeof window.byted_acrawler.init === "function" && !window.__ttAcrawlerInited) {
  window.__ttAcrawlerInited = true;
  try {
    window.byted_acrawler.init({
      aid: 1988,
      dfp: true,
      boe: false,
      intercept: true,
      enablePathList: ["/api/"],
      paths: ["/api/"]
    });
  } catch {}
  await new Promise((r) => setTimeout(r, 150));
  res = track(await doFetch(full));
  if (retryable(res)) {
    res = track(await doXHR(full));
  }
}
}
res.hasBogus = anyBogus;
res.hasGnarly = anyGnarly;
res.ttDiagnostics = true;
res.ua = navigator.userAgent || "";
return res;`
	raw, err := w.Eval(ctx, js)
	if err != nil {
		return nil, fmt.Errorf("tiktok: web %s: %w", method, err)
	}
	var res struct {
		Status            int    `json:"status"`
		ContentType       string `json:"contentType"`
		PageReady         *bool  `json:"pageReady"`
		Challenge         bool   `json:"challenge"`
		UnsupportedRegion bool   `json:"unsupportedRegion"`
		HasBogus          bool   `json:"hasBogus"`
		HasGnarly         bool   `json:"hasGnarly"`
		UA                string `json:"ua"`
		Text              string `json:"text"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return nil, fmt.Errorf("tiktok: decode web reply: %w", err)
	}
	if s := strings.TrimSpace(res.UA); s != "" {
		c.webUA.Store(s)
	}
	// Keep tt_chain_token & msToken fresh for CDN video playback.
	c.SyncCookies()
	replyErr := func(cause error) error {
		return &BrowserReplyError{Cause: cause, Status: res.Status, PageReady: res.PageReady,
			SignatureSeen: res.HasBogus || res.HasGnarly}
	}
	if res.Challenge {
		return nil, replyErr(ErrVerify)
	}
	if res.Status == 0 {
		return nil, replyErr(errors.New("网页请求未收到 HTTP 响应"))
	}
	trimmed := strings.TrimSpace(res.Text)
	if strings.HasPrefix(trimmed, "<") {
		return nil, replyErr(classifyHTMLReply(trimmed, res.UnsupportedRegion))
	}
	if res.Status != http.StatusOK {
		// A 400 still carries TikTok's reason, e.g. "login required".
		if body := []byte(res.Text); json.Valid(body) {
			if serr := checkTikTokStatus(body); serr != nil {
				if errors.Is(serr, ErrVerify) {
					return nil, replyErr(serr)
				}
				return nil, fmt.Errorf("tiktok: HTTP %d: %w", res.Status, serr)
			}
		}
		return nil, replyErr(fmt.Errorf("TikTok 请求失败 (HTTP %d)", res.Status))
	}
	if trimmed == "" || trimmed == "null" || (strings.HasPrefix(trimmed, "{") && strings.TrimSpace(trimmed[1:]) == "}") {
		return nil, replyErr(ErrEmptyResponse)
	}
	if strings.Contains(strings.ToLower(res.ContentType), "text/html") && !json.Valid([]byte(trimmed)) {
		return nil, replyErr(classifyHTMLReply(trimmed, res.UnsupportedRegion))
	}
	// Keep diagnostics for a challenge delivered as a successful JSON reply.
	if (strings.Contains(trimmed, "10000") || strings.Contains(trimmed, `"verify_event"`)) &&
		errors.Is(checkTikTokStatus([]byte(trimmed)), ErrVerify) {
		return nil, replyErr(ErrVerify)
	}
	return []byte(trimmed), nil
}

func (c *Client) callDirect(method, fullURL, body string) ([]byte, error) {
	if idx := strings.IndexByte(fullURL, '?'); idx >= 0 && !strings.Contains(fullURL, "X-Bogus=") {
		xb := ttsign.SignXBogus(fullURL[idx+1:], ua, 0)
		fullURL += "&X-Bogus=" + url.QueryEscape(xb)
	}
	req, err := http.NewRequest(method, fullURL, strings.NewReader(body))
	if err != nil {
		return nil, err
	}
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded; charset=UTF-8")
	}
	if tok := c.csrfToken(method); tok != "" {
		req.Header.Set("tt-csrf-token", tok)
	}
	req.Header.Set("User-Agent", ua)
	req.Header.Set("Referer", BaseURL+"/")
	if ck := c.cookies().cookie; ck != "" {
		req.Header.Set("Cookie", ck)
	}
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("tiktok: HTTP %d", resp.StatusCode)
	}
	if len(bytes.TrimSpace(b)) == 0 {
		return nil, ErrEmptyResponse
	}
	return b, nil
}

// ErrNoSuchAPI is TikTok's answer to a path it has no API at: status 0 and
// "url doesn't match", which reads as success unless checked for.
var ErrNoSuchAPI = errors.New("TikTok 网页版已经没有这个接口了（url doesn't match）")

func checkTikTokStatus(b []byte) error {
	var st struct {
		StatusCode  int    `json:"statusCode"`
		StatusCode2 int    `json:"status_code"`
		StatusMsg   string `json:"statusMsg"`
		StatusMsg2  string `json:"status_msg"`
		VerifyEvent string `json:"verify_event"`
	}
	if err := json.Unmarshal(b, &st); err != nil {
		return err
	}
	code := st.StatusCode
	if code == 0 {
		code = st.StatusCode2
	}
	if code == 10000 || st.VerifyEvent != "" {
		return ErrVerify
	}
	// TikTok answers a path it has no API at with status 0 and this message:
	// not a success.
	if code == 0 && strings.EqualFold(firstNonEmpty(st.StatusMsg, st.StatusMsg2), "url doesn't match") {
		return ErrNoSuchAPI
	}
	// "request ghosted": TikTok took the write and dropped it, answering as
	// if it went through.
	if code == 0 && strings.EqualFold(firstNonEmpty(st.StatusMsg, st.StatusMsg2), "request ghosted") {
		return errors.New("TikTok 没有接受这次操作，可能把这台设备当成了机器人（request ghosted）")
	}
	if code == 8 || code == 2483 || code == 2154 || code == 10004 {
		return ErrNeedLogin
	}
	if code != 0 {
		msg := firstNonEmpty(st.StatusMsg, st.StatusMsg2)
		low := strings.ToLower(msg)
		if strings.Contains(low, "login") || strings.Contains(low, "logged out") {
			return ErrNeedLogin
		}
		if msg != "" {
			return fmt.Errorf("tiktok: status %d (%s)", code, msg)
		}
		return fmt.Errorf("tiktok: status %d", code)
	}
	return nil
}

func pager[T any](fetch func() ([]T, bool, error)) dy.Pager[T] {
	done := false
	return func() ([]T, error) {
		for !done {
			items, more, err := fetch()
			if err != nil {
				return nil, err
			}
			done = !more
			if len(items) > 0 {
				return items, nil
			}
		}
		return nil, nil
	}
}

// ForYou returns the same pager shape as the remote, cursor-based feed.
func (c *Client) ForYou() dy.Pager[dy.Video] { return c.Feed }

// Feed returns the next batch of For You recommended videos, falling back to
// TikTok's explore feed and finally the page's hydrated SSR item list.
func (c *Client) Feed() ([]dy.Video, error) {
	vs, err := c.fetchItemList("/api/recommend/item_list/", "count=15&from_page=fyp")
	if len(vs) > 0 || errors.Is(err, ErrNeedLogin) || errors.Is(err, ErrVerify) {
		return vs, err
	}
	fallback, ferr := c.fetchItemList("/api/explore/item_list/", "count=16&categoryType=120")
	if len(fallback) > 0 || errors.Is(ferr, ErrNeedLogin) || errors.Is(ferr, ErrVerify) {
		return fallback, ferr
	}
	// An empty success is normal. If nothing was found, keep the first
	// actual failure, even if the recommendation request itself succeeded.
	if err == nil {
		err = ferr
	}
	if c.getWeb() != nil {
		ssr, serr := c.feedPage(context.Background(), false)
		if len(ssr) > 0 || err == nil {
			return ssr, serr
		}
	}
	return nil, err
}

// PagePreviews is for lists that can fetch Video(id) on demand. Only call
// after a successful but empty Feed. These cards have no cached play URL.
func (c *Client) PagePreviews(ctx context.Context) ([]dy.Video, error) {
	return c.feedPage(ctx, true)
}

func (c *Client) feedPage(ctx context.Context, previews bool) ([]dy.Video, error) {
	w := c.getWeb()
	if w == nil {
		return nil, errors.New("tiktok: no web page")
	}
	c.pageMu.RLock()
	defer c.pageMu.RUnlock()
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	js := fmt.Sprintf("const previews = %t;\n", previews) + `
if (previews && location.origin !== "https://www.tiktok.com") return [];
const el = document.getElementById("__UNIVERSAL_DATA_FOR_REHYDRATION__");
const data = el && el.textContent ? JSON.parse(el.textContent) : null;
const found = [];
const seen = new Set();
const walk = (node, depth) => {
  if (!node || typeof node !== "object" || depth > 8 || found.length >= 30) return;
  if (Array.isArray(node)) {
    for (const x of node) walk(x, depth + 1);
    return;
  }
  if (typeof node.id === "string" && node.video && (previews || node.video.playAddr || node.video.downloadAddr || (Array.isArray(node.video.bitrateInfo) && node.video.bitrateInfo.length > 0))) {
    if (!seen.has(node.id)) {
      seen.add(node.id);
      found.push(node);
    }
    return;
  }
  for (const k of Object.keys(node)) walk(node[k], depth + 1);
};
walk(data, 0);
if (previews) {
  for (const a of document.querySelectorAll('a[href*="/video/"]')) {
    if (found.length >= 30) break;
    if (a.origin !== location.origin) continue;
    const match = /^\/@([\w.]+)\/video\/(\d{1,20})\/?$/.exec(a.pathname);
    if (!match || seen.has(match[2])) continue;
    const img = a.querySelector("img");
    const desc = (img?.alt || a.title || a.textContent || "").trim().slice(0, 500);
    found.push({id: match[2], desc, author: {uniqueId: match[1]}, video: {cover: img?.currentSrc || img?.src || ""}});
    seen.add(match[2]);
  }
}
return found;`
	raw, err := w.Eval(ctx, js)
	if err != nil {
		return nil, err
	}
	var items []ttItem
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil, err
	}
	c.SyncCookies()
	if previews {
		return feedPreviews(items), nil
	}
	return parseFeedItems(items)
}

func feedPreviews(items []ttItem) []dy.Video {
	var vs []dy.Video
	seen := make(map[string]bool)
	for _, it := range items {
		if it.ID == "" || len(it.ID) > 20 || strings.Trim(it.ID, "0123456789") != "" || seen[it.ID] {
			continue
		}
		cover := SafePreviewURL(firstNonEmpty(it.Video.Cover, it.Video.OriginCover, it.Video.DynamicCover))
		author := firstNonEmpty(it.Author.Nickname, it.Author.UniqueID)
		if author == "" && it.Desc == "" && cover == "" {
			continue
		}
		seen[it.ID] = true
		vs = append(vs, dy.Video{ID: it.ID, Desc: firstNonEmpty(it.Desc, author), Author: author, AuthorID: it.Author.SecUID, Cover: cover})
	}
	return vs
}

// SafePreviewURL limits cover and profile previews to TikTok's HTTPS hosts.
func SafePreviewURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" || !previewHost(u.Hostname()) {
		return ""
	}
	return raw
}

func previewHost(host string) bool {
	host = strings.ToLower(host)
	for _, domain := range []string{"tiktok.com", "tiktokcdn.com", "tiktokcdn-us.com", "tiktokcdn-eu.com", "tiktokv.com"} {
		if host == domain || strings.HasSuffix(host, "."+domain) {
			return true
		}
	}
	return false
}

func (c *Client) fetchItemList(path, extra string) ([]dy.Video, error) {
	b, err := c.call(http.MethodGet, path, extra, "")
	if err != nil {
		return nil, err
	}
	if err := checkTikTokStatus(b); err != nil {
		return nil, err
	}
	var r struct {
		StatusCode    *int     `json:"statusCode"`
		StatusCodeAlt *int     `json:"status_code"`
		ItemList      []ttItem `json:"itemList"`
		ItemListAlt   []ttItem `json:"item_list"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, err
	}
	if r.StatusCode == nil && r.StatusCodeAlt == nil && r.ItemList == nil && r.ItemListAlt == nil {
		return nil, fmt.Errorf("TikTok 推荐数据格式异常（%s）", path)
	}
	if len(r.ItemList) == 0 {
		r.ItemList = r.ItemListAlt
	}
	return parseFeedItems(r.ItemList)
}

func parseFeedItems(items []ttItem) ([]dy.Video, error) {
	vs := parseItems(items)
	if len(items) > 0 && len(vs) == 0 {
		return nil, errors.New("TikTok 返回的推荐作品没有可播放的地址")
	}
	return vs, nil
}

// TikTok lists use both boolean and 0/1 pagination flags.
type ttListMore bool

func (v *ttListMore) UnmarshalJSON(b []byte) error {
	switch string(b) {
	case "true", "1":
		*v = true
	case "false", "0", "null":
		*v = false
	default:
		return errors.New("TikTok 分页标记格式异常")
	}
	return nil
}

// The first following page can end with account suggestions instead of a
// video array. Only accept the observed successful terminal response. A
// missing pagination flag or an explicit null list is still a format error.
func emptyFollowingFirstPage(body []byte) bool {
	var fields map[string]json.RawMessage
	if json.Unmarshal(body, &fields) != nil ||
		fields["itemList"] != nil || fields["item_list"] != nil ||
		string(fields["statusCode"]) != "0" || string(fields["status_code"]) != "0" ||
		string(fields["level"]) != "3" || string(fields["hasMore"]) != "false" ||
		fields["has_more"] != nil || fields["verify_event"] != nil {
		return false
	}
	for _, key := range []string{"statusMsg", "status_msg"} {
		if msg := fields[key]; msg != nil && string(msg) != `""` {
			return false
		}
	}
	var cursor json.Number
	if json.Unmarshal(fields["cursor"], &cursor) != nil {
		return false
	}
	_, err := cursor.Int64()
	return err == nil
}

// FollowFeed pages through videos from followed creators. Without pullType
// and level TikTok answers 400 "missing required fields"; like its web app,
// the first page pulls with 1, later ones with 2, and level comes back with
// each page.
func (c *Client) FollowFeed() dy.Pager[dy.Video] {
	cursor, level, pullType := int64(0), int64(1), 1
	return pager(func() ([]dy.Video, bool, error) {
		q := fmt.Sprintf("count=9&cursor=%d&pullType=%d&level=%d&isResetCounterUsed=true&from_page=following", cursor, pullType, level)
		b, err := c.call(http.MethodGet, "/api/following/item_list/", q, "")
		if err != nil {
			return nil, false, err
		}
		if err := checkTikTokStatus(b); err != nil {
			return nil, false, err
		}
		var r struct {
			ItemList []ttItem   `json:"itemList"`
			ItemAlt  []ttItem   `json:"item_list"`
			Cursor   flexInt    `json:"cursor"`
			Level    flexInt    `json:"level"`
			HasMore  ttListMore `json:"hasMore"`
			MoreAlt  ttListMore `json:"has_more"`
		}
		if err := json.Unmarshal(b, &r); err != nil {
			return nil, false, err
		}
		if r.ItemList == nil {
			r.ItemList = r.ItemAlt
		}
		if r.ItemList == nil {
			if pullType == 1 && emptyFollowingFirstPage(b) {
				return nil, false, nil
			}
			return nil, false, errors.New("TikTok 未返回可识别的关注作品列表")
		}
		items := parseItems(r.ItemList)
		if len(r.ItemList) > 0 && len(items) == 0 {
			return nil, false, errors.New("TikTok 返回的关注作品没有可播放的地址")
		}
		next := int64(r.Cursor)
		more := bool(r.HasMore || r.MoreAlt) && next != cursor
		cursor, pullType = next, 2
		if r.Level > 0 {
			level = int64(r.Level)
		}
		return items, more, nil
	})
}

// userList pages through one of the signed-in user's lists of accounts on
// /api/user/list/, by its scene, sending back the cursors each page answers,
// as TikTok's web app does. It ends where the cursors stop moving.
func (c *Client) userList(scene int, secUID string) dy.Pager[dy.User] {
	var maxCursor, minCursor int64
	return pager(func() ([]dy.User, bool, error) {
		q := fmt.Sprintf("scene=%d&count=30&maxCursor=%d&minCursor=%d", scene, maxCursor, minCursor)
		if scene == 21 {
			q += "&from_page=user"
		}
		if secUID != "" {
			q += "&secUid=" + url.QueryEscape(secUID)
		}
		b, err := c.call(http.MethodGet, "/api/user/list/", q, "")
		if err != nil {
			return nil, false, err
		}
		if err := checkTikTokStatus(b); err != nil {
			return nil, false, err
		}
		var r struct {
			UserList  []ttListEntry `json:"userList"`
			MaxCursor flexInt       `json:"maxCursor"`
			MinCursor flexInt       `json:"minCursor"`
			HasMore   ttListMore    `json:"hasMore"`
			// TikTok also uses the user_list/user_info schema in SearchUsers.
			UsersAlt []ttListEntry `json:"user_list"`
			MaxAlt   flexInt       `json:"max_cursor"`
			MinAlt   flexInt       `json:"min_cursor"`
			MoreAlt  ttListMore    `json:"has_more"`
		}
		if err := json.Unmarshal(b, &r); err != nil {
			return nil, false, err
		}
		if r.UserList == nil && r.UsersAlt != nil {
			r.UserList = r.UsersAlt
			if r.MinCursor == 0 && r.MaxCursor == 0 {
				r.MaxCursor, r.MinCursor = r.MaxAlt, r.MinAlt
			}
		}
		out := make([]dy.User, 0, len(r.UserList))
		for _, row := range r.UserList {
			if u := row.user(); u.ID != "" {
				out = append(out, u)
			}
		}
		// Only an actual array can represent a successful empty list.
		if r.UserList == nil || (len(r.UserList) != 0 && len(out) == 0) {
			return nil, false, errUserListFormat
		}
		moved := int64(r.MaxCursor) != maxCursor || int64(r.MinCursor) != minCursor
		maxCursor, minCursor = int64(r.MaxCursor), int64(r.MinCursor)
		return out, bool(r.HasMore || r.MoreAlt) && moved, nil
	})
}

var errUserListFormat = errors.New("TikTok 未返回可识别的用户列表")

// Following pages through the accounts the signed-in user follows (scene
// 21, WEBSCENE_FOLLOWINGLIST_ALL in TikTok's web app).
func (c *Client) Following() dy.Pager[dy.User] { return c.userList(21, "") }

// FollowingForSelf binds every page to the same verified account. Only the
// authenticated server mode supplies the ID, never a feed or URL parameter.
func (c *Client) FollowingForSelf(secUID string) dy.Pager[dy.User] {
	return c.userList(21, secUID)
}

// Followers pages through the accounts following the signed-in user (scene
// 67, WEBAPP_USER_LIST_FOLLOWER in TikTok's web app).
func (c *Client) Followers() dy.Pager[dy.User] { return c.userList(67, "") }

// Search pages through TikTok videos matching keyword.
func (c *Client) Search(keyword string) dy.Pager[dy.Video] {
	offset := 0
	return pager(func() ([]dy.Video, bool, error) {
		q := fmt.Sprintf("keyword=%s&offset=%d&count=12", url.QueryEscape(keyword), offset)
		b, err := c.call(http.MethodGet, "/api/search/general/full/", q, "")
		if err != nil {
			return nil, false, err
		}
		if err := checkTikTokStatus(b); err != nil {
			return nil, false, err
		}
		var r struct {
			Data []struct {
				Type int     `json:"type"`
				Item *ttItem `json:"item"`
			} `json:"data"`
			Cursor  int `json:"cursor"`
			HasMore int `json:"has_more"`
		}
		if err := json.Unmarshal(b, &r); err != nil {
			return nil, false, err
		}
		items := make([]ttItem, 0, len(r.Data))
		for _, d := range r.Data {
			if d.Item != nil && d.Item.ID != "" {
				items = append(items, *d.Item)
			}
		}
		more := r.HasMore != 0 && r.Cursor > offset
		if r.Cursor > offset {
			offset = r.Cursor
		} else {
			offset += len(r.Data)
		}
		return parseItems(items), more, nil
	})
}

type ttListEntry struct {
	ttUserDetail
	UserInfo struct {
		UID       string  `json:"uid"`
		SecUID    string  `json:"sec_uid"`
		UniqueID  string  `json:"unique_id"`
		Nickname  string  `json:"nickname"`
		Avatar    string  `json:"avatar_thumb"`
		Signature string  `json:"signature"`
		Followers flexInt `json:"follower_count"`
	} `json:"user_info"`
}

func (row ttListEntry) user() dy.User {
	if u := row.toUser(); u.ID != "" {
		return u
	}
	info := row.UserInfo
	return dy.User{
		ID:        firstNonEmpty(info.SecUID, info.UniqueID),
		UID:       info.UID,
		Name:      firstNonEmpty(info.Nickname, info.UniqueID),
		Handle:    info.UniqueID,
		Avatar:    info.Avatar,
		Signature: info.Signature,
		Followers: int(info.Followers),
	}
}

// SearchUsers searches TikTok accounts matching keyword.
func (c *Client) SearchUsers(keyword string) ([]dy.User, error) {
	q := fmt.Sprintf("keyword=%s&cursor=0&count=12", url.QueryEscape(keyword))
	b, err := c.call(http.MethodGet, "/api/search/user/full/", q, "")
	if err != nil {
		return nil, err
	}
	if err := checkTikTokStatus(b); err != nil {
		return nil, err
	}
	var r struct {
		UserList []ttListEntry `json:"user_list"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, err
	}
	out := make([]dy.User, 0, len(r.UserList))
	for _, row := range r.UserList {
		out = append(out, row.user())
	}
	return out, nil
}

// Profile fetches a creator's profile by secUid or uniqueId. Given a
// uniqueId, a failed /api/user/detail/ falls back to the creator's page.
func (c *Client) Profile(secUID string) (dy.User, error) {
	return c.ProfileWithHandle(secUID, "")
}

// ProfileWithHandle fetches a creator's profile by secUid (or uniqueId).
// When /api/user/detail/ fails or returns empty, it falls back to /@handle
// using handle (or secUID itself when it is already a uniqueId).
func (c *Client) ProfileWithHandle(secUID, handle string) (dy.User, error) {
	u, err := c.userDetail(secUID)
	// Server-side public profiles may supply missing data, but must never
	// trigger a second request after login, verification or a rate limit.
	if c.webStore != nil && err != nil && !errors.Is(err, ErrEmptyResponse) {
		return dy.User{}, err
	}
	if err == nil && u.ID == "" {
		err = errors.New("tiktok: user detail is empty")
	}
	if err == nil {
		return u, nil
	}
	handle = strings.TrimSpace(handle)
	if handle == "" && !strings.HasPrefix(secUID, "MS4w") {
		handle = secUID
	}
	if handle != "" {
		if pu, perr := c.profileFromPage(handle); perr == nil {
			return pu, nil
		}
	}
	return dy.User{}, err
}

func (c *Client) userDetail(secUID string) (dy.User, error) {
	param := "secUid=" + url.QueryEscape(secUID)
	if !strings.HasPrefix(secUID, "MS4w") {
		param = "uniqueId=" + url.QueryEscape(secUID)
	}
	b, err := c.call(http.MethodGet, "/api/user/detail/", param, "")
	if err != nil {
		return dy.User{}, err
	}
	if err := checkTikTokStatus(b); err != nil {
		return dy.User{}, err
	}
	var r struct {
		UserInfo ttUserDetail `json:"userInfo"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return dy.User{}, err
	}
	return r.UserInfo.toUser(), nil
}

// profileFromPage reads the profile TikTok embeds in /@handle, which its own
// profile header renders from; /api/user/detail/ can answer an empty body
// where that page still has the data (#19).
func (c *Client) profileFromPage(handle string) (dy.User, error) {
	w := c.getWeb()
	if w == nil {
		return dy.User{}, errors.New("tiktok: no web page")
	}
	c.pageMu.RLock()
	defer c.pageMu.RUnlock()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	path, _ := json.Marshal("/@" + url.PathEscape(handle))
	js := "const r = await fetch(" + string(path) + `, { credentials: "include" });
const doc = new DOMParser().parseFromString(await r.text(), "text/html");
const el = doc.getElementById("__UNIVERSAL_DATA_FOR_REHYDRATION__");
if (!el) return null;
const d = JSON.parse(el.textContent).__DEFAULT_SCOPE__["webapp.user-detail"];
return (d && d.userInfo) || null;`
	raw, err := w.Eval(ctx, js)
	if err != nil {
		return dy.User{}, err
	}
	var info ttUserDetail
	if err := json.Unmarshal(raw, &info); err != nil {
		return dy.User{}, err
	}
	if info.User.UniqueID == "" {
		return dy.User{}, fmt.Errorf("tiktok: no profile data on /@%s", handle)
	}
	return info.toUser(), nil
}

// Posts pages through a creator's published videos.
func (c *Client) Posts(secUID string) dy.Pager[dy.Video] {
	cursor := int64(0)
	return pager(func() ([]dy.Video, bool, error) {
		q := fmt.Sprintf("secUid=%s&count=20&cursor=%d", url.QueryEscape(secUID), cursor)
		b, err := c.call(http.MethodGet, "/api/post/item_list/", q, "")
		if err != nil {
			return nil, false, err
		}
		if err := checkTikTokStatus(b); err != nil {
			return nil, false, err
		}
		var r struct {
			ItemList []ttItem `json:"itemList"`
			Cursor   flexInt  `json:"cursor"`
			HasMore  bool     `json:"hasMore"`
		}
		if err := json.Unmarshal(b, &r); err != nil {
			return nil, false, err
		}
		next := int64(r.Cursor)
		more := r.HasMore && next != cursor
		cursor = next
		return parseItems(r.ItemList), more, nil
	})
}

// Liked pages through videos liked by secUID.
func (c *Client) Liked(secUID string) dy.Pager[dy.Video] {
	cursor := int64(0)
	return pager(func() ([]dy.Video, bool, error) {
		q := fmt.Sprintf("secUid=%s&count=20&cursor=%d", url.QueryEscape(secUID), cursor)
		b, err := c.call(http.MethodGet, "/api/favorite/item_list/", q, "")
		if err != nil {
			return nil, false, err
		}
		if err := checkTikTokStatus(b); err != nil {
			return nil, false, err
		}
		var r struct {
			ItemList []ttItem `json:"itemList"`
			Cursor   flexInt  `json:"cursor"`
			HasMore  bool     `json:"hasMore"`
		}
		if err := json.Unmarshal(b, &r); err != nil {
			return nil, false, err
		}
		next := int64(r.Cursor)
		more := r.HasMore && next != cursor
		cursor = next
		return parseItems(r.ItemList), more, nil
	})
}

// Collected pages through the signed-in user's bookmarked videos.
func (c *Client) Collected() dy.Pager[dy.Video] {
	cursor := int64(0)
	return pager(func() ([]dy.Video, bool, error) {
		q := fmt.Sprintf("count=20&cursor=%d", cursor)
		b, err := c.call(http.MethodGet, "/api/user/collect/item_list/", q, "")
		if err != nil {
			return nil, false, err
		}
		if err := checkTikTokStatus(b); err != nil {
			return nil, false, err
		}
		var r struct {
			ItemList []ttItem `json:"itemList"`
			Cursor   flexInt  `json:"cursor"`
			HasMore  bool     `json:"hasMore"`
		}
		if err := json.Unmarshal(b, &r); err != nil {
			return nil, false, err
		}
		next := int64(r.Cursor)
		more := r.HasMore && next != cursor
		cursor = next
		return parseItems(r.ItemList), more, nil
	})
}

const commentListPath = "/api/comment/list/"

// readComments reads a page of comments or replies into v.
func (c *Client) readComments(path, q string, v any) error {
	b, err := c.call(http.MethodGet, path, q, "")
	if err == nil {
		err = checkTikTokStatus(b)
	}
	switch {
	case errors.Is(err, ErrVerify):
		return &VerifyError{URL: BaseURL + path + "?" + c.query(path, q)}
	case err != nil:
		return err
	}
	return json.Unmarshal(b, v)
}

// Comments pages through top-level comments on videoID.
func (c *Client) Comments(videoID string) dy.Pager[dy.Comment] {
	cursor := int64(0)
	return pager(func() ([]dy.Comment, bool, error) {
		q := fmt.Sprintf("aweme_id=%s&count=20&cursor=%d&enter_from=tiktok_web&from_page=video",
			url.QueryEscape(videoID), cursor)
		var r struct {
			Comments []ttComment `json:"comments"`
			Cursor   flexInt     `json:"cursor"`
			HasMore  int         `json:"has_more"`
		}
		if err := c.readComments(commentListPath, q, &r); err != nil {
			return nil, false, err
		}
		out := make([]dy.Comment, 0, len(r.Comments))
		for _, cm := range r.Comments {
			out = append(out, cm.toComment())
		}
		next := int64(r.Cursor)
		more := r.HasMore != 0 && next != cursor
		cursor = next
		return out, more, nil
	})
}

// Replies pages through replies under commentID on videoID.
func (c *Client) Replies(videoID, commentID string) dy.Pager[dy.Comment] {
	cursor := int64(0)
	return pager(func() ([]dy.Comment, bool, error) {
		region, _ := c.currentRegion()
		q := fmt.Sprintf("item_id=%s&comment_id=%s&count=20&cursor=%d&current_region=%s&enter_from=tiktok_web&from_page=video",
			url.QueryEscape(videoID), url.QueryEscape(commentID), cursor, url.QueryEscape(region))
		var r struct {
			Comments []ttComment `json:"comments"`
			Cursor   flexInt     `json:"cursor"`
			HasMore  int         `json:"has_more"`
		}
		if err := c.readComments(commentListPath+"reply/", q, &r); err != nil {
			return nil, false, err
		}
		out := make([]dy.Comment, 0, len(r.Comments))
		for _, cm := range r.Comments {
			out = append(out, cm.toComment())
		}
		next := int64(r.Cursor)
		more := r.HasMore != 0 && next != cursor
		cursor = next
		return out, more, nil
	})
}

// Video fetches a single TikTok video by ID.
func (c *Client) Video(id string) (dy.Video, error) {
	b, err := c.call(http.MethodGet, "/api/item/detail/", "itemId="+url.QueryEscape(id), "")
	if err != nil {
		return dy.Video{}, err
	}
	if err := checkTikTokStatus(b); err != nil {
		return dy.Video{}, err
	}
	var r struct {
		ItemInfo struct {
			ItemStruct ttItem `json:"itemStruct"`
		} `json:"itemInfo"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return dy.Video{}, err
	}
	vs := parseItems([]ttItem{r.ItemInfo.ItemStruct})
	if len(vs) == 0 {
		return dy.Video{}, errors.New("tiktok: video has no playable stream")
	}
	return vs[0], nil
}

// Self fetches the currently logged-in TikTok user info.
// When session cookies are already loaded, it tries pure-Go direct HTTP first
// (~150ms, no WebView startup race) and falls back to the attached WebView.
func (c *Client) Self() (dy.User, error) { return c.self(false) }

// RestoreSelf checks a saved session once on first use after startup.
func (c *Client) RestoreSelf() (dy.User, error) { return c.self(true) }

func (c *Client) self(restoring bool) (dy.User, error) {
	parseSelf := func(b []byte) (dy.User, error) {
		var r struct {
			Message string `json:"message"`
			Data    struct {
				UserIDStr string `json:"user_id_str"`
				SecUserID string `json:"sec_user_id"`
				Username  string `json:"username"`
				Screen    string `json:"screen_name"`
				Avatar    string `json:"avatar_url"`
			} `json:"data"`
		}
		if err := json.Unmarshal(b, &r); err != nil {
			return dy.User{}, err
		}
		if r.Message != "success" || r.Data.UserIDStr == "" {
			return dy.User{}, ErrNeedLogin
		}
		return dy.User{
			ID:     firstNonEmpty(r.Data.SecUserID, r.Data.Username),
			UID:    r.Data.UserIDStr,
			Name:   firstNonEmpty(r.Data.Screen, r.Data.Username),
			Handle: r.Data.Username,
			Avatar: r.Data.Avatar,
		}, nil
	}

	relURL := "/passport/web/account/info/?" + c.commonQuery("")
	fullURL := strings.TrimRight(c.baseURL, "/") + relURL
	w := c.getWeb()
	if c.HasSession() || w == nil {
		b, err := c.callDirect(http.MethodGet, fullURL, "")
		// A manual server check may use the web page on an empty response.
		// Never repeat a denied request, or retry an automatic restore.
		if restoring || w == nil || (c.webStore != nil && !errors.Is(err, ErrEmptyResponse)) {
			if err != nil {
				return dy.User{}, err
			}
			if serr := checkTikTokStatus(b); errors.Is(serr, ErrVerify) || errors.Is(serr, ErrNeedLogin) {
				return dy.User{}, serr
			}
			return parseSelf(b)
		}
		if err == nil {
			if u, perr := parseSelf(b); perr == nil {
				return u, nil
			}
		}
	}
	b, err := c.callViaWeb(w, http.MethodGet, relURL, "")
	if err != nil {
		return dy.User{}, err
	}
	return parseSelf(b)
}

// CheckLogin reports whether cs represents a live TikTok session.
func (c *Client) CheckLogin(cs []dy.Cookie) (bool, error) {
	if !LoggedIn(cs) {
		return false, nil
	}
	return true, nil
}

// SetLiked likes or unlikes a TikTok video via the authenticated WebView.
func (c *Client) SetLiked(id string, on bool) error {
	typ := "0"
	if on {
		typ = "1"
	}
	b, err := c.call(http.MethodPost, "/api/commit/item/digg/", fmt.Sprintf("aweme_id=%s&type=%s", url.QueryEscape(id), typ), "")
	if err != nil {
		return err
	}
	return checkTikTokStatus(b)
}

// SetCommentLiked likes or unlikes a TikTok comment or reply.
func (c *Client) SetCommentLiked(videoID, commentID string, _ bool, on bool) error {
	diggType := "2"
	if on {
		diggType = "1"
	}
	q := fmt.Sprintf("aweme_id=%s&cid=%s&digg_type=%s&channel_id=0",
		url.QueryEscape(videoID), url.QueryEscape(commentID), diggType)
	b, err := c.call(http.MethodPost, "/api/comment/digg/", q, "")
	if err != nil {
		return err
	}
	return checkTikTokStatus(b)
}

// SetSaved bookmarks or unbookmarks a TikTok video via the authenticated WebView.
// The web app sends the author's secUid along (collectVideo).
func (c *Client) SetSaved(id, authorSecUID string, on bool) error {
	action := "2" // the web app's ITEM_CANCEL_COLLECT
	if on {
		action = "1" // ITEM_COLLECT
	}
	b, err := c.call(http.MethodPost, "/api/item/collect/", fmt.Sprintf("itemId=%s&action=%s&secUid=%s", url.QueryEscape(id), action, url.QueryEscape(authorSecUID)), "")
	if err != nil {
		return err
	}
	return checkTikTokStatus(b)
}

// SetFollowed follows or unfollows a TikTok creator.
func (c *Client) SetFollowed(uid, secUID string, on bool) (int, error) {
	typ := "0"
	if on {
		typ = "1"
	}
	// As TikTok's web app sends it from a profile page (postCommitFollowUser,
	// useFollowV2 false): from 18, channel Hot (0). Its /api/follow/ is only
	// for accounts in the use_follow_v2 experiment (default v1); for the rest
	// TikTok answers "request ghosted" and drops the follow (#1102).
	q := fmt.Sprintf("user_id=%s&sec_user_id=%s&type=%s&action_type=%s&from=18&channel_id=0&from_pre=0&fromWeb=1",
		url.QueryEscape(uid), url.QueryEscape(secUID), typ, typ)
	b, err := c.call(http.MethodPost, "/api/commit/follow/user/", q, "")
	if err != nil {
		return 0, err
	}
	if err := checkTikTokStatus(b); err != nil {
		return 0, err
	}
	// The reply says where the follow stands; a status 0 alone is no proof
	// it was made.
	var r struct {
		FollowStatus *int `json:"follow_status"`
	}
	if json.Unmarshal(b, &r) == nil && r.FollowStatus != nil {
		if on && *r.FollowStatus == 0 {
			return 0, errors.New("TikTok 没有关注上（follow_status 0）")
		}
		return *r.FollowStatus, nil
	}
	if on {
		return 1, nil
	}
	return 0, nil
}

// PublishComment posts a comment or reply on a TikTok video.
func (c *Client) PublishComment(req dy.PublishCommentReq) (dy.Comment, error) {
	q := fmt.Sprintf("aweme_id=%s&text=%s", url.QueryEscape(req.VideoID), url.QueryEscape(req.Text))
	if req.ReplyID != "" {
		q += "&reply_id=" + url.QueryEscape(req.ReplyID)
	}
	b, err := c.call(http.MethodPost, "/api/comment/publish/", q, "")
	if err != nil {
		return dy.Comment{}, err
	}
	if err := checkTikTokStatus(b); err != nil {
		return dy.Comment{}, err
	}
	var r struct {
		Comment ttComment `json:"comment"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return dy.Comment{}, err
	}
	return r.Comment.toComment(), nil
}

// MediaHeaders returns the HTTP headers required by TikTok's video CDN,
// including the session Cookie (tt_chain_token) without which CDN nodes 403.
func (c *Client) MediaHeaders(_ dy.Video) map[string]string {
	userAgent := ua
	if s, _ := c.webUA.Load().(string); s != "" {
		userAgent = s
	}
	h := map[string]string{
		"Origin":     BaseURL,
		"Referer":    BaseURL + "/",
		"Accept":     "*/*",
		"User-Agent": userAgent,
	}
	if ck := c.cookies().mediaCookie; ck != "" {
		h["Cookie"] = ck
	}
	return h
}

// Image fetches a TikTok cover or avatar through the configured proxy.
func (c *Client) Image(u string) ([]byte, error) {
	req, err := http.NewRequest(http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", ua)
	req.Header.Set("Referer", BaseURL+"/")
	if ck := c.cookies().cookie; ck != "" {
		req.Header.Set("Cookie", ck)
	}
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("tiktok: image %s", resp.Status)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 8<<20))
}

// DownloadContext saves a video to dst through the configured proxy, with the
// headers the player sends: without tt_chain_token the CDN answers 403.
// progress, when not nil, is told how much of total (-1 unknown) it has.
// Once ctx is done it stops, the connection closed and its .part removed.
func (c *Client) DownloadContext(ctx context.Context, u, dst string, progress func(done, total int64)) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	for k, v := range c.MediaHeaders(dy.Video{}) {
		req.Header.Set(k, v)
	}
	resp, err := c.media.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("tiktok: download %s", resp.Status)
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	f, err := os.Create(dst + ".part")
	if err != nil {
		return err
	}
	_, err = dy.CopyProgress(f, resp.Body, resp.ContentLength, progress)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(dst + ".part")
		return err
	}
	return os.Rename(dst+".part", dst)
}

// FetchSubtitle downloads and parses a WebVTT subtitle track over pure Go HTTP
// (through the configured proxy, without touching the WebView).
func (c *Client) FetchSubtitle(rawURL string) ([]SubtitleCue, error) {
	req, err := http.NewRequest(http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	for k, v := range c.MediaHeaders(dy.Video{}) {
		req.Header.Set(k, v)
	}
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("tiktok: subtitle %s", resp.Status)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, err
	}
	return ParseWebVTT(string(b)), nil
}
