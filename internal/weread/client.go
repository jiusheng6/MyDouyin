// Copyright 2026 MyDouyin Authors
// SPDX-License-Identifier: Apache-2.0

package weread

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Client talks to both the app API (i.weread.qq.com) and the web API
// (weread.qq.com/web/*). App paths use anonymous device registration; web
// paths use an imported wr_* cookie session.
type Client struct {
	http    *http.Client
	webHTTP *http.Client
	limiter Limiter
	now     func() time.Time

	apiBase string
	webBase string
	device  DeviceProfile

	mu          sync.Mutex
	session     *Session // persisted guest/web session
	guestTok    string   // live guest_token (feature-pulled, falls back to builtin)
	synckey     int64
	profilePath string
	infoCache   map[string]*BookInfo // format/title metadata per bookId
}

// Limiter is the subset of fq.HostLimiter semantics this package needs.
type Limiter interface {
	Wait(ctx context.Context, host string) error
}

type nopLimiter struct{}

func (nopLimiter) Wait(context.Context, string) error { return nil }

// Options configures a Client.
type Options struct {
	APIBase     string
	WebBase     string
	HTTPClient  *http.Client
	Limiter     Limiter
	Device      DeviceProfile
	ProfilePath string // session persistence path; empty = in-memory only
	Now         func() time.Time
}

// Session is the persisted auth state.
type Session struct {
	DeviceID     string    `json:"deviceId"`
	NewDeviceID  string    `json:"newDeviceId"`
	InstallID    string    `json:"installId"`
	VID          int       `json:"vid"`
	AccessToken  string    `json:"accessToken"`
	RefreshToken string    `json:"refreshToken"`
	GuestToken   string    `json:"guestToken"`
	WebCookies   string    `json:"webCookies"` // raw "wr_vid=..; wr_skey=.." header fragment
	SavedAt      time.Time `json:"savedAt"`
}

// NewClient builds a Client; if ProfilePath exists it restores the session.
func NewClient(opts Options) (*Client, error) {
	if opts.Limiter == nil {
		opts.Limiter = nopLimiter{}
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.APIBase == "" {
		opts.APIBase = defaultAPIBase
	}
	if opts.WebBase == "" {
		opts.WebBase = defaultWebBase
	}
	if opts.Device.Board == "" {
		opts.Device = DefaultDeviceProfile()
	}
	hc := opts.HTTPClient
	if hc == nil {
		hc = &http.Client{Timeout: 30 * time.Second}
	}
	jar, _ := cookiejar.New(nil)
	webHC := &http.Client{Timeout: 30 * time.Second, Jar: jar}
	c := &Client{
		http: hc, webHTTP: webHC, limiter: opts.Limiter, now: opts.Now,
		apiBase: strings.TrimSuffix(opts.APIBase, "/"),
		webBase: strings.TrimSuffix(opts.WebBase, "/"),
		device:  opts.Device, guestTok: builtinGuestToken,
		profilePath: opts.ProfilePath,
	}
	if opts.ProfilePath != "" {
		_ = c.loadSession()
	}
	if c.session == nil {
		c.session = &Session{DeviceID: c.device.DeviceID(), NewDeviceID: c.device.DeviceID(),
			InstallID: c.device.InstallID(), GuestToken: builtinGuestToken, SavedAt: c.now()}
	}
	return c, nil
}

func (c *Client) waitHost(ctx context.Context, u string) error {
	if c.limiter == nil {
		return nil
	}
	h := u
	if p, err := url.Parse(u); err == nil && p.Host != "" {
		h = p.Host
	}
	return c.limiter.Wait(ctx, h)
}

func (c *Client) appHeaders(req *http.Request) {
	req.Header.Set("User-Agent", defaultUserAgent)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("appver", defaultAppVer)
	req.Header.Set("basever", defaultBaseVer)
	req.Header.Set("channelId", defaultChannel)
	req.Header.Set("osver", defaultOSVer)
	req.Header.Set("baseapi", defaultOSVer)
}

// appPost performs a signed app-API POST; signature covers the listed keys.
func (c *Client) appPost(ctx context.Context, path string, body map[string]interface{}, signKeys []string, out interface{}) error {
	raw, err := json.Marshal(body)
	if err != nil {
		return err
	}
	u := c.apiBase + path
	if err := c.waitHost(ctx, u); err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	c.appHeaders(req)
	if sig := c.sign(signKeys); sig != "" {
		// already embedded in body before marshal when needed
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode == 499 {
		var e struct {
			Errcode int    `json:"errcode"`
			Errmsg  string `json:"errmsg"`
		}
		_ = json.Unmarshal(data, &e)
		if e.Errcode == -2041 {
			return errRisk
		}
		return &apiError{Code: e.Errcode, Message: e.Errmsg}
	}
	if resp.StatusCode != http.StatusOK {
		return &httpStatusError{Status: resp.StatusCode, Body: string(data[:min(len(data), 200)])}
	}
	if out != nil {
		if err := json.Unmarshal(data, out); err != nil {
			return fmt.Errorf("weread: decode %s: %w", path, err)
		}
	}
	return nil
}

// appGet performs a GET on the app API.
func (c *Client) appGet(ctx context.Context, path string, q url.Values, out interface{}) error {
	u := c.apiBase + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	if err := c.waitHost(ctx, u); err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	c.appHeaders(req)
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode != http.StatusOK {
		return &httpStatusError{Status: resp.StatusCode, Body: string(data[:min(len(data), 200)])}
	}
	if out != nil {
		if err := json.Unmarshal(data, out); err != nil {
			return fmt.Errorf("weread: decode %s: %w", path, err)
		}
	}
	return nil
}

// webGet performs a logged-in web-API GET with the imported cookie session.
func (c *Client) webGet(ctx context.Context, path string, q url.Values, out interface{}) error {
	u := c.webBase + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	if err := c.waitHost(ctx, u); err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", webUserAgent)
	if ck := c.session.WebCookies; ck != "" {
		req.Header.Set("Cookie", ck)
	}
	resp, err := c.webHTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode != http.StatusOK {
		return &httpStatusError{Status: resp.StatusCode, Body: string(data[:min(len(data), 200)])}
	}
	if out != nil {
		if err := json.Unmarshal(data, out); err != nil {
			return fmt.Errorf("weread web: decode %s: %w", path, err)
		}
	}
	return nil
}

// sign calls GenSignature with guest_token + given keys.
func (c *Client) sign(keys []string) string {
	c.mu.Lock()
	tok := c.guestTok
	c.mu.Unlock()
	full := append([]string{tok}, keys...)
	return GenSignature(full)
}

// GuestLogin attempts POST /guestLogin: anonymous device registration.
// Returns LoginInfo on success; errRisk when the server gates with -2041.
func (c *Client) GuestLogin(ctx context.Context) (*LoginInfo, error) {
	c.mu.Lock()
	s := c.session
	c.mu.Unlock()
	ts := int(c.now().Unix())
	rnd := secureRandInt(1 << 30) // fits int32 on 32-bit arm
	sig := c.sign([]string{strconv.Itoa(rnd), strconv.Itoa(ts), s.DeviceID})
	body := map[string]interface{}{
		"deviceId": s.DeviceID, "newDeviceId": s.NewDeviceID,
		"timestamp": ts, "random": rnd, "signature": sig,
		"appFirstInstall": 1, "virtualChannelId": defaultChannel, "installId": s.InstallID,
	}
	var out LoginInfo
	if err := c.appPost(ctx, "/guestLogin", body, nil, &out); err != nil {
		return nil, err
	}
	c.mu.Lock()
	c.session.VID, c.session.AccessToken, c.session.RefreshToken = out.VID, out.AccessToken, out.RefreshToken
	c.mu.Unlock()
	_ = c.saveSession()
	return &out, nil
}

// SyncFeature pulls GET /feature?synckey= to refresh guest_token etc.
func (c *Client) SyncFeature(ctx context.Context) error {
	var out FeatureConfig
	q := url.Values{"synckey": {strconv.FormatInt(c.synckey, 10)}}
	if err := c.appGet(ctx, "/feature", q, &out); err != nil {
		return err
	}
	c.synckey = out.Synckey
	if v, ok := out.Feature["guest_token"].(string); ok && v != "" {
		c.mu.Lock()
		c.guestTok = v
		c.session.GuestToken = v
		c.mu.Unlock()
		_ = c.saveSession()
	}
	return nil
}

// ImportCookie stores a web session cookie header fragment (e.g.
// "wr_vid=123; wr_skey=abc").
func (c *Client) ImportCookie(raw string) {
	c.mu.Lock()
	c.session.WebCookies = strings.TrimSpace(raw)
	c.session.SavedAt = c.now()
	c.mu.Unlock()
	_ = c.saveSession()
}

// AuthState reports whether a guest or web session exists.
func (c *Client) AuthState() (guest bool, web bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.session.AccessToken != "", c.session.WebCookies != ""
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
