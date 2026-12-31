package yt

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// PureWeb playback:
//   - When signed in with browser cookies, asks MWEB with the cookie and
//     adPlaybackContext.pyv=true first. Cookie-authenticated MWEB pyv returns
//     ad-free streams (no pre-roll slots/backoff) whose SABR serves media with
//     a BotGuard PoToken. Tokenless MWEB /player responses can return OK at the
//     API level yet be refused by SABR with RELOAD_PLAYER_RESPONSE loops, so
//     anonymous MWEB is only a fallback when there is no cookie (or cookie MWEB
//     fails).
//   - Falls back to WEB signed-in /player, plain MWEB, anonymous WEB and the
//     watch page, never to TVOAuth/TVHTML5.

const (
	defaultMwebClientVersion = "2.20261222.00.00"
	mwebUserAgent            = "Mozilla/5.0 (iPhone; CPU iPhone OS 18_3_2 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.3.2 Mobile/15E148 Safari/604.1"
	mwebOrigin               = "https://m.youtube.com"
)

func (c *Client) watchPureWeb(ctx context.Context, id string) (*WatchSession, error) {
	c.mu.RLock()
	sts, jsURL := c.sts, c.playerJSURL
	c.mu.RUnlock()

	if jsURL == "" || sts <= 0 {
		if signing, err := c.HomeSigning(ctx); err == nil && signing.PlayerJSURL != "" {
			jsURL = signing.PlayerJSURL
		}
		if jsURL != "" && sts <= 0 {
			sts = c.stsOf(ctx, jsURL)
		}
	}
	if jsURL != "" && sts > 0 {
		c.mu.Lock()
		c.playerJSURL = jsURL
		if c.sts == 0 {
			c.sts = sts
		}
		c.mu.Unlock()
	}

	mwebVer := defaultMwebClientVersion
	c.mu.RLock()
	if c.mwebVer != "" {
		mwebVer = c.mwebVer
	}
	c.mu.RUnlock()

	cookie := c.webCookie()
	hasCookie := hasAuthCookie(cookie)

	// 1. Signed in: MWEB + pyv WITH browser cookie (Origin www.youtube.com).
	if hasCookie && cookie != "" {
		if sess, err := c.mwebPlayer(ctx, id, mwebVer, jsURL, sts, cookie, true); err == nil && sess.playable() {
			return sess, nil
		}
	}
	// 2. MWEB + pyv anonymous.
	if sess, err := c.mwebPlayer(ctx, id, mwebVer, jsURL, sts, "", true); err == nil && sess.playable() {
		sess.AccountPending = hasCookie
		return sess, nil
	}
	// 3. Plain MWEB without pyv (some videos reject pyv itself).
	if sess, err := c.mwebPlayer(ctx, id, mwebVer, jsURL, sts, "", false); err == nil && sess.playable() {
		sess.AccountPending = hasCookie
		return sess, nil
	}
	// 4. WEB signed-in /player with browser cookies.
	if hasCookie && cookie != "" {
		if sess := c.watchSignedIn(ctx, id, cookie, sts, jsURL); sess != nil && sess.playable() {
			sess.TVClient = false
			sess.SABRClientID = 1
			sess.AccountPending = true
			return sess, nil
		}
	}
	// 5. Anonymous WEB /player when STS is known.
	if sts > 0 {
		if player, err := c.postInnerTube(ctx, "player", playerBody(id, sts)); err == nil {
			if sess := c.playerSession(id, jsURL, player); sess.playable() {
				sess.SABRClientID = 1
				sess.AccountPending = hasCookie
				return sess, nil
			}
		}
	}
	// 6. Watch page HTML last resort (keeps PlayabilityErr for UI / verify prompt).
	wp, signedIn, err := c.loadWatchPage(ctx, watchPath(id), func() string { return cookie })
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("yt: 网页取流失败：%w", err)
	}
	sess := c.pageSession(id, wp, signedIn)
	sess.TVClient = false
	sess.SABRClientID = 1
	return sess, nil
}

func (c *Client) mwebPlayer(ctx context.Context, id, ver, jsURL string, sts int, cookie string, pyv bool) (*WatchSession, error) {
	actx, cancel := context.WithTimeout(ctx, accountTimeout)
	defer cancel()
	cl := map[string]any{
		"clientName":    "MWEB",
		"clientVersion": ver,
		"hl":            "zh-CN",
		"gl":            "US",
	}
	cpc := map[string]any{"html5Preference": "HTML5_PREF_WANTS"}
	if sts > 0 {
		cpc["signatureTimestamp"] = sts
	}
	pc := map[string]any{"contentPlaybackContext": cpc}
	if pyv {
		pc["adPlaybackContext"] = map[string]any{"pyv": true}
	}
	body := map[string]any{
		"videoId":         id,
		"context":         map[string]any{"client": cl},
		"playbackContext": pc,
		"contentCheckOk":  true,
		"racyCheckOk":     true,
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	u := strings.TrimRight(c.baseURL, "/") + "/youtubei/v1/player?prettyPrint=false"
	req, err := http.NewRequestWithContext(actx, http.MethodPost, u, bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	// InnerTube is hosted on www.youtube.com; cookie-authenticated calls must
	// present Origin/Referer/SAPISIDHASH for that origin (m.youtube.com Origin
	// is rejected by the web InnerTube endpoint). SABR media fetches keep the
	// MWEB User-Agent via MediaHeadersFor.
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", mwebUserAgent)
	req.Header.Set("Origin", defaultBaseURL)
	req.Header.Set("Referer", defaultBaseURL+"/")
	req.Header.Set("X-YouTube-Client-Name", "2")
	req.Header.Set("X-YouTube-Client-Version", ver)
	if cookie != "" {
		req.Header.Set("Cookie", cookie)
		if auth := webAuthorization(cookie, c.now()); auth != "" {
			req.Header.Set("Authorization", auth)
		}
		req.Header.Set("X-Origin", defaultBaseURL)
	} else {
		req.Header.Set("Cookie", consentCookie)
	}
	resp, err := c.doSensitive(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxJSONBytes))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("yt: mweb player HTTP %d", resp.StatusCode)
	}
	var player map[string]any
	if err := json.Unmarshal(data, &player); err != nil {
		return nil, fmt.Errorf("yt: decode mweb player: %w", err)
	}
	sess := c.playerSession(id, jsURL, player)
	sess.ClientVersion = ver
	sess.SABRClientID = 2
	sess.StreamUA = mwebUserAgent
	sess.StreamOrigin = mwebOrigin
	sess.TVClient = false
	sess.SignedIn = cookie != ""
	sess.AccountPending = c.hasWebCookie()
	if vis := asString(getPath(player, "responseContext", "visitorData")); vis != "" && cookie == "" {
		sess.VisitorData = vis
	}
	return sess, nil
}
