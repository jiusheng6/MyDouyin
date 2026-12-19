package yt

import (
	"context"
	"errors"
	"net"
	"net/url"
	"strings"
	"time"
)

// PlaybackIdentity describes what the watch response confirmed. TV OAuth,
// player delays and the site's logo do not establish a subscription.
type PlaybackIdentity string

const (
	PlaybackGuest      PlaybackIdentity = ""
	PlaybackWebUnknown PlaybackIdentity = "web-unverified"
	PlaybackWeb        PlaybackIdentity = "web"
	PlaybackPremium    PlaybackIdentity = "web-premium"
)

var ErrWebSignIn = errors.New("YouTube 网页登录已失效或账号已变更，请重新验证或关闭网页播放")
var ErrWebSessionUnavailable = errors.New("暂时读不到 YouTube 网页会话，请重试或打开官网核对")

func (c *Client) webOriginAllowed(u *url.URL) bool {
	if u.User != nil {
		return false
	}
	if u.Scheme == "https" && u.Host == "www.youtube.com" {
		return true
	}
	// Local test fixtures supply their own client. Production is restricted
	// to the exact origin even if a different API base was configured.
	if c.cfg.HTTPClient != nil && net.ParseIP(u.Hostname()).IsLoopback() {
		return u.Scheme == "https" || (!c.cfg.RequireWebConsent && u.Scheme == "http")
	}
	return false
}

type webStatus struct {
	loggedIn, loggedOut bool
	premium, nonPremium bool
	channel             string
	channelConflict     bool
}

func (s webStatus) identity() PlaybackIdentity {
	if !s.loggedIn || s.loggedOut || s.channelConflict {
		return PlaybackWebUnknown
	}
	if s.premium && !s.nonPremium {
		return PlaybackPremium
	}
	return PlaybackWeb
}

func webSessionStatus(cfg map[string]any, docs ...map[string]any) webStatus {
	var s webStatus
	recordPremium := func(value any) {
		if b, ok := value.(bool); ok {
			s.premium = s.premium || b
			s.nonPremium = s.nonPremium || !b
		}
	}
	if b, ok := cfg["LOGGED_IN"].(bool); ok {
		s.loggedIn, s.loggedOut = b, !b
	}
	recordPremium(cfg["IS_PREMIUM_SUBSCRIBER"])
	for _, doc := range docs {
		main := asMap(getPath(doc, "responseContext", "mainAppWebResponseContext"))
		if out, ok := main["loggedOut"].(bool); ok {
			s.loggedIn = s.loggedIn || !out
			s.loggedOut = s.loggedOut || out
		}
		recordPremium(main["isPremiumSubscriber"])
	}
	// Never recurse through videoDetails, recommendations or browseId:
	// those channel identifiers belong to creators on the page.
	if channel, ok := cfg["CHANNEL_ID"].(string); ok && strings.HasPrefix(channel, "UC") {
		s.channel = channel
	}
	return s
}

// verifyWebAccount runs only after the user chooses the account in the
// official website. The website can confirm login without naming a channel.
func (c *Client) verifyWebAccount(ctx context.Context, cookie string, stale func() bool) (Account, error) {
	s, err := c.readWebStatus(ctx, cookie, "", stale)
	if err != nil {
		return Account{}, err
	}
	if s.identity() == PlaybackWebUnknown {
		return Account{}, errors.New("YouTube 官网未确认登录，请在网页中完成登录后重试")
	}
	return Account{ChannelID: s.channel}, nil
}

func (c *Client) readWebStatus(ctx context.Context, cookie, channel string, stale func() bool) (webStatus, error) {
	if cookie == "" {
		return webStatus{}, ErrNeedLogin
	}
	html, err := c.fetchPageAs(ctx, "/?hl=zh-CN", cookie)
	if err != nil {
		return webStatus{}, err
	}
	s := webPageStatus(html, nil)
	if s.loggedIn || s.loggedOut || s.channelConflict || (channel != "" && s.channel != "" && channel != s.channel) {
		return s, nil
	}
	// A lightweight home page may omit both login flags. Check the
	// account page once using the same session, never a login redirect.
	if stale() {
		return webStatus{}, context.Canceled
	}
	account, err := c.fetchPageAs(ctx, "/account?hl=zh-CN", cookie)
	if errors.Is(err, ErrWebSignIn) {
		// A redirect from this optional page isn't proof of sign-out.
		return s, nil
	}
	if err != nil {
		return webStatus{}, err
	}
	confirmed := webPageStatus(account, nil)
	if s.channel != "" && confirmed.channel != "" && s.channel != confirmed.channel {
		return webStatus{channelConflict: true}, nil
	}
	return confirmed, nil
}

// A cold WebView can report an empty store even though it is opening
// the correct profile. Retry local reads only, without sending a guest
// request, changing profiles or requesting any kind of sign-in.
func (c *Client) savedWebSession(ctx context.Context, stale func() bool) (string, error) {
	for _, delay := range [...]time.Duration{0, 250 * time.Millisecond, 750 * time.Millisecond} {
		if delay != 0 {
			select {
			case <-ctx.Done():
				return "", ctx.Err()
			case <-time.After(delay):
			}
		}
		if err := ctx.Err(); err != nil {
			return "", err
		}
		if stale() {
			return "", context.Canceled
		}
		cookie := strings.TrimSpace(c.cfg.WebCookies())
		if err := ctx.Err(); err != nil {
			return "", err
		}
		if stale() {
			return "", context.Canceled
		}
		if cookie != "" || !c.cfg.RequireWebConsent {
			return cookie, nil
		}
	}
	return "", ErrWebSessionUnavailable
}

// CheckWebPlayback reads the saved website session without initiating a
// login, requesting a device code or changing the user's playback choice.
func (c *Client) CheckWebPlayback(ctx context.Context) (Account, PlaybackIdentity, error) {
	if err := ctx.Err(); err != nil {
		return Account{}, PlaybackWebUnknown, err
	}
	enabled, channel, revision := c.webPlaybackChoice()
	if !enabled {
		return Account{}, PlaybackGuest, ErrNeedLogin
	}
	stale := func() bool {
		on, id, rev := c.webPlaybackChoice()
		return !on || channel != id || revision != rev
	}
	cookie, err := c.savedWebSession(ctx, stale)
	if err != nil {
		return Account{}, PlaybackWebUnknown, err
	}
	if cookie == "" {
		return Account{}, PlaybackWebUnknown, ErrWebSessionUnavailable
	}
	s, err := c.readWebStatus(ctx, cookie, channel, stale)
	if stale() {
		return Account{}, PlaybackWebUnknown, context.Canceled
	}
	if err != nil {
		return Account{}, PlaybackWebUnknown, err
	}
	if s.loggedOut || s.channelConflict || channel != "" && s.channel != "" && channel != s.channel {
		return Account{}, PlaybackWebUnknown, ErrWebSignIn
	}
	if s.identity() == PlaybackWebUnknown {
		return Account{}, PlaybackWebUnknown, nil
	}
	return Account{ChannelID: s.channel}, s.identity(), nil
}
