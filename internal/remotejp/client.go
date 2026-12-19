// Package remotejp connects native players to a private MyDouyin Web gateway.
// The app owns the gateway session. It is never given to decoders or image loaders.
package remotejp

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"

	"douyin/internal/live/pandalive"
)

var (
	// The gateway's challenge belongs to a different browser session. Never
	// treat it as a request to automatically challenge or sign out locally.
	ErrTikTokVerification = errors.New("TikTok 暂未向服务器返回内容，可能需要人工验证。")
	ErrLogin              = errors.New("请在「设置 → 网络与互联 → 远程服务器」中登录服务器")
	errPath               = errors.New("远程资源地址无效")
	errClosed             = errors.New("远程连接已关闭")
)

type Client struct {
	origin string
	source func() (string, error)
	up     *http.Client
	local  *http.Client
	ctx    context.Context
	cancel context.CancelFunc
	mu     sync.Mutex
	proxy  *http.Server
	addr   string
	prefix string
	authMu sync.Mutex
	// The WebView session lookup can call back onto the main thread. Never
	// hold authMu while looking up credentials, including during shutdown.
	readMu     sync.Mutex
	generation uint64
	token      string
	until      time.Time
}

func New(origin string, source func() (string, error)) *Client {
	// The gateway is always an origin, never a page or a login URL.
	u, err := url.Parse(origin)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || "https://"+u.Host != origin {
		origin = ""
	}
	ctx, cancel := context.WithCancel(context.Background())
	c := &Client{origin: origin, source: source, ctx: ctx, cancel: cancel, prefix: "/" + rand.Text()}
	c.up = &http.Client{Transport: &http.Transport{
		DialContext:       (&net.Dialer{Timeout: 8 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		ForceAttemptHTTP2: true, TLSHandshakeTimeout: 10 * time.Second, ResponseHeaderTimeout: 55 * time.Second,
		MaxIdleConnsPerHost: 24, IdleConnTimeout: 90 * time.Second,
	}, CheckRedirect: noRedirect}
	c.local = &http.Client{Transport: &loopTransport{client: c, wire: &http.Transport{MaxIdleConnsPerHost: 16, IdleConnTimeout: 45 * time.Second}}, CheckRedirect: noRedirect}
	return c
}
func noRedirect(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

func (c *Client) Close() {
	c.cancel()
	c.mu.Lock()
	srv := c.proxy
	c.mu.Unlock()
	if srv != nil {
		_ = srv.Close()
	}
	c.up.CloseIdleConnections()
	c.local.CloseIdleConnections()
	c.Forget()
}
func (c *Client) Forget() {
	c.authMu.Lock()
	c.generation++
	c.until = time.Time{}
	c.token = ""
	c.authMu.Unlock()
}
func (c *Client) auth(req *http.Request) error {
	if c.origin == "" {
		return errPath
	}
	if c.source == nil {
		return ErrLogin
	}
	c.readMu.Lock()
	defer c.readMu.Unlock()
	if c.ctx.Err() != nil {
		return errClosed
	}
	c.authMu.Lock()
	token, until, gen := c.token, c.until, c.generation
	c.authMu.Unlock()
	if token == "" || time.Now().After(until) {
		value, err := c.source()
		if err != nil || value == "" || (&http.Cookie{Name: "mydouyin_web", Value: value}).Valid() != nil {
			return ErrLogin
		}
		c.authMu.Lock()
		defer c.authMu.Unlock()
		if gen != c.generation || c.ctx.Err() != nil {
			return ErrLogin
		}
		c.token = value
		token = value
		c.until = time.Now().Add(20 * time.Second)
	}
	req.AddCookie(&http.Cookie{Name: "mydouyin_web", Value: token})
	return nil
}
func valid(raw string, media bool) bool {
	if !strings.HasPrefix(raw, "/") || strings.HasPrefix(raw, "//") || strings.ContainsAny(raw, "\r\n\\#") {
		return false
	}
	u, err := url.ParseRequestURI(raw)
	if err != nil || u.Host != "" || u.User != nil || u.IsAbs() || strings.ContainsAny(u.Path, "\\%\x00\r\n") || path.Clean(u.Path) != u.Path {
		return false
	}
	if media {
		return strings.HasPrefix(u.Path, "/media/") || u.Path == "/api/v1/image" || u.Path == "/api/v1/subtitle"
	}
	return strings.HasPrefix(u.Path, "/api/v1/") && !strings.HasPrefix(u.Path, "/api/v1/native/")
}
func (c *Client) request(ctx context.Context, method, raw string, body io.Reader, headers http.Header) (*http.Response, error) {
	req, e := http.NewRequestWithContext(ctx, method, c.origin+raw, body)
	if e != nil || req.URL.Scheme != "https" || req.URL.User != nil || "https://"+req.URL.Host != c.origin {
		return nil, errPath
	}
	if e = c.auth(req); e != nil {
		return nil, e
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Origin", c.origin)
	for _, k := range []string{"Range", "If-Range", "If-None-Match", "If-Modified-Since"} {
		if v := headers.Get(k); v != "" {
			req.Header.Set(k, v)
		}
	}
	resp, e := c.up.Do(req)
	if e != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("无法连接远程服务器，请检查网络和 HTTPS 地址")
	}
	if resp.Header.Get("X-Web-Login") == "required" {
		resp.Body.Close()
		c.Forget()
		return nil, ErrLogin
	}
	return resp, nil
}

type pandaPasswordError string

func (e pandaPasswordError) Error() string        { return "PandaLive 房间需要密码验证" }
func (e pandaPasswordError) APIErrorCode() string { return string(e) }

func (c *Client) JSON(ctx context.Context, method, raw string, body, out any) error {
	if !valid(raw, false) {
		return errPath
	}
	var b io.Reader
	if body != nil {
		p, err := json.Marshal(body)
		if err != nil {
			return err
		}
		b = bytes.NewReader(p)
	}
	ctx, cancel := context.WithTimeout(ctx, 55*time.Second)
	defer cancel()
	stop := context.AfterFunc(c.ctx, cancel)
	defer stop()
	resp, err := c.request(ctx, method, raw, b, nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		var v struct {
			Error struct {
				Code, Message string
				Admission     *pandalive.Admission
			}
		}
		if err := json.NewDecoder(io.LimitReader(resp.Body, 8192)).Decode(&v); err != nil {
			return fmt.Errorf("远程请求失败 (HTTP %d)", resp.StatusCode)
		}
		if resp.StatusCode == http.StatusForbidden && v.Error.Code == "tiktok_verification" {
			return ErrTikTokVerification
		}
		if raw == "/api/v1/play" && resp.StatusCode == http.StatusPaymentRequired && v.Error.Code == "panda_admission" && v.Error.Admission != nil {
			return v.Error.Admission
		}
		if raw == "/api/v1/play" && (v.Error.Code == "panda_password_required" || v.Error.Code == "panda_password_rejected") {
			return pandaPasswordError(v.Error.Code)
		}
		if msg := v.Error.Message; msg != "" && len(msg) < 512 && !strings.Contains(msg, "://") && !strings.ContainsAny(msg, "\r\n") {
			return errors.New(msg)
		}
		return fmt.Errorf("远程请求失败 (HTTP %d)", resp.StatusCode)
	}
	if out == nil || resp.StatusCode == 204 {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 65536))
		return nil
	}
	if err = json.NewDecoder(io.LimitReader(resp.Body, 32<<20)).Decode(out); err != nil {
		return errors.New("远程服务器返回格式异常，请确认已升级服务器")
	}
	return nil
}

type temporarySocketError struct{ error }

func (temporarySocketError) Retryable() bool { return true }

func (c *Client) WebSocket(ctx context.Context, raw string, onMessage func([]byte)) error {
	if !valid(raw, false) || strings.SplitN(raw, "?", 2)[0] != "/api/v1/danmaku/ws" {
		return errPath
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(c.ctx, cancel)
	defer stop()
	req := &http.Request{Header: make(http.Header)}
	req.Header.Set("Origin", c.origin)
	if err := c.auth(req); err != nil {
		return err
	}
	dial, done := context.WithTimeout(ctx, 12*time.Second)
	conn, resp, e := websocket.Dial(dial, "wss"+strings.TrimPrefix(c.origin, "https")+raw, &websocket.DialOptions{HTTPClient: c.up, HTTPHeader: req.Header})
	done()
	if e != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if resp != nil && resp.Header.Get("X-Web-Login") == "required" {
			c.Forget()
			return ErrLogin
		}
		err := errors.New("远程弹幕连接失败")
		if resp == nil || resp.StatusCode >= 500 || resp.StatusCode == 408 {
			return temporarySocketError{err}
		}
		return err
	}
	defer conn.CloseNow()
	onMessage(nil)
	for {
		_, data, err := conn.Read(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			disconnected := errors.New("远程弹幕连接已断开")
			switch websocket.CloseStatus(err) {
			case websocket.StatusNormalClosure:
				return nil
			case -1, websocket.StatusGoingAway, websocket.StatusAbnormalClosure, websocket.StatusServiceRestart, websocket.StatusTryAgainLater:
				return temporarySocketError{disconnected}
			default:
				return disconnected
			}
		}
		onMessage(data)
	}
}

// Only random, instance-local URLs are handed to native media controls.
// Relative HLS segment paths keep the prefix. Absolute paths are rebased below.
func (c *Client) LocalURL(raw string) (string, error) {
	if !valid(raw, true) {
		return "", errPath
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ctx.Err() != nil {
		return "", errClosed
	}
	if c.proxy == nil {
		ln, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			return "", errors.New("本机媒体转发服务启动失败")
		}
		c.addr = ln.Addr().String()
		c.proxy = &http.Server{Handler: http.HandlerFunc(c.serve), ReadHeaderTimeout: 6 * time.Second, IdleTimeout: 60 * time.Second, BaseContext: func(net.Listener) context.Context { return c.ctx }}
		go c.proxy.Serve(ln)
	}
	return "http://" + c.addr + c.prefix + raw, nil
}
func (c *Client) HTTPClient() *http.Client { return c.local }

type loopTransport struct {
	client *Client
	wire   *http.Transport
}

func (t *loopTransport) CloseIdleConnections() { t.wire.CloseIdleConnections() }
func (t *loopTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	c := t.client
	c.mu.Lock()
	addr := c.addr
	c.mu.Unlock()
	if addr == "" || r.URL.Host != addr || r.URL.Scheme != "http" || r.URL.User != nil || !strings.HasPrefix(r.URL.Path, c.prefix+"/") || c.ctx.Err() != nil {
		return nil, errPath
	}
	return t.wire.RoundTrip(r)
}

var attrURI = regexp.MustCompile("URI=\"([^\"]+)\"")

func (c *Client) playlist(raw string, b []byte) ([]byte, error) {
	base, _ := url.Parse(c.origin + raw)
	var bad bool
	ref := func(s string) string {
		u, e := base.Parse(s)
		if e != nil || u.Scheme != "https" || u.User != nil || "https://"+u.Host != c.origin || !strings.HasPrefix(u.Path, "/media/") || !valid(u.RequestURI(), true) {
			bad = true
			return ""
		}
		return "http://" + c.addr + c.prefix + u.RequestURI()
	}
	lines := strings.Split(string(b), "\n")
	for i, line := range lines {
		v := strings.TrimSpace(line)
		if v == "" {
			continue
		}
		if v[0] == '#' {
			lines[i] = attrURI.ReplaceAllStringFunc(line, func(s string) string { return "URI=\"" + ref(s[5:len(s)-1]) + "\"" })
		} else {
			lines[i] = ref(v)
		}
	}
	if bad {
		return nil, errPath
	}
	return []byte(strings.Join(lines, "\n")), nil
}
func (c *Client) serve(w http.ResponseWriter, r *http.Request) {
	raw, ok := strings.CutPrefix(r.URL.RequestURI(), c.prefix)
	if (r.Method != "GET" && r.Method != "HEAD") || !ok || r.Host != c.addr || r.Header.Get("Origin") != "" || !valid(raw, true) {
		http.NotFound(w, r)
		return
	}
	resp, e := c.request(r.Context(), r.Method, raw, nil, r.Header)
	if e != nil {
		if errors.Is(e, ErrLogin) {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		http.Error(w, "media connection failed", 502)
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 && resp.StatusCode != 304 {
		code := resp.StatusCode
		if code < 400 {
			code = 502
		}
		// Forward only this known error classification, never a response
		// body, URL, or arbitrary header from the gateway.
		if code == http.StatusForbidden && resp.Header.Get("X-Playback-Error") == "youtube_rejected" {
			w.Header().Set("X-Playback-Error", "youtube_rejected")
		}
		w.WriteHeader(code)
		return
	}
	h := w.Header()
	h.Set("Cache-Control", "private, no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	for _, k := range []string{"Content-Type", "Content-Length", "Accept-Ranges", "Content-Range", "Last-Modified", "ETag"} {
		if x := resp.Header.Get(k); x != "" {
			h.Set(k, x)
		}
	}
	typ, _, _ := mime.ParseMediaType(h.Get("Content-Type"))
	if r.Method == "GET" && resp.StatusCode == 200 && (strings.Contains(typ, "mpegurl") || strings.HasSuffix(strings.ToLower(r.URL.Path), ".m3u8")) {
		b, err := io.ReadAll(io.LimitReader(resp.Body, (16<<20)+1))
		if err != nil || len(b) > 16<<20 {
			h.Del("Content-Length")
			w.WriteHeader(502)
			return
		}
		body, err := c.playlist(raw, b)
		h.Del("Content-Length")
		h.Del("ETag")
		if err != nil {
			w.WriteHeader(502)
			return
		}
		_, _ = w.Write(body)
		return
	}
	w.WriteHeader(resp.StatusCode)
	if r.Method == "GET" {
		_, _ = io.Copy(w, resp.Body)
	}
}
