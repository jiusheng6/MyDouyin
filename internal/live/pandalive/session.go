package pandalive

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strconv"
	"strings"
)

const loginEndpoint = "member/login_info"

type account struct {
	CoinHave json.RawMessage
	IsLogin  bool
	IsAdult  bool
	AuthYN   string
	ID       string
	Idx      json.RawMessage
	Nick     string
}

// Sessions are private to this provider. Media clients receive only the signed
// HLS URL, never this jar or a copy of the web login cookies.
type session struct {
	client   *http.Client
	id       string
	idx      int64
	name     string
	verified bool
	canChat  bool
}

func (p *Provider) session() *session {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.current
}

// Called under p.mu or during construction. A socket must stop even when
// the old room is idle and never sends another message.
func (p *Provider) replaceSession(s *session) {
	p.tickets, p.pending = nil, nil
	if p.stopChat != nil {
		p.stopChat()
	}
	p.current = s
	p.writers = nil
	p.chatCtx, p.stopChat = context.WithCancel(context.Background())
}

func (p *Provider) Account() string { return p.session().name }

var ErrBalanceUnavailable = errors.New("PandaLive 未返回可用余额")

// Balance reads the viewer's coinHave, never a room's heart count. Do not
// persist it or turn a missing field into a zero balance.
func (p *Provider) Balance(ctx context.Context) (int64, error) {
	return p.balance(ctx, p.session())
}
func (p *Provider) balance(ctx context.Context, s *session) (int64, error) {
	if s.name == "" {
		return 0, errNotSignedIn
	}
	var res response
	if err := p.postCurrent(ctx, s, loginEndpoint, origin+"/", nil, &res); err != nil {
		return 0, err
	}
	user := res.LoginInfo.UserInfo
	if s.id != "" && s.id != user.ID || s.id == "" && s.idx > 0 && s.idx != chatMemberIndex(user.Idx) {
		return 0, ErrBalanceUnavailable
	}
	raw := res.LoginInfo.UserInfo.CoinHave
	var value string
	if len(raw) > 0 && raw[0] == '"' {
		if json.Unmarshal(raw, &value) != nil {
			return 0, ErrBalanceUnavailable
		}
	} else {
		value = string(raw)
	}
	n, err := strconv.ParseUint(value, 10, 63)
	if err != nil {
		return 0, ErrBalanceUnavailable
	}
	return int64(n), nil
}

// Verified is true only after the member API confirms login and adult verification.
func (p *Provider) Verified() bool { return p.session().verified }

var (
	errNotSignedIn = errors.New("未检测到 PandaLive 登录，请在官网页面完成登录和验证后重试")
	errExpired     = errors.New("PandaLive 登录已过期，请重新登录")
	errUnverified  = errors.New("PandaLive 19+ 直播需要登录并在官网完成年龄验证")
)

// IsLoginExpired distinguishes a rejected login from a temporary network error.
func IsLoginExpired(err error) bool {
	return errors.Is(err, errNotSignedIn) || errors.Is(err, errExpired)
}

func NeedsVerification(err error) bool { return errors.Is(err, errUnverified) }

// SessionContext ends on logout, account changes and loss of age verification.
// Core binds the lifetime of its media proxy routes to this same session.
func (p *Provider) SessionContext() context.Context {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.chatCtx
}

// SignIn accepts cookies from the app's isolated PandaLive web view or its
// encrypted local store. Never trust a previously cached age or login flag.
// A guest also has a sessKey, so require confirmation from the member API.
func (p *Provider) SignIn(ctx context.Context, cookies []*http.Cookie) (string, error) {
	p.mu.Lock()
	p.generation++
	gen := p.generation
	p.mu.Unlock()

	target, _ := url.Parse(apiBase + loginEndpoint)
	jar, _ := cookiejar.New(nil)
	for _, c := range cookies {
		if c == nil || c.Value == "" || c.Valid() != nil {
			continue
		}
		domain := strings.TrimPrefix(strings.ToLower(c.Domain), ".")
		if domain == "pandalive.co.kr" || domain == target.Hostname() {
			jar.SetCookies(target, []*http.Cookie{c})
		}
	}
	if len(jar.Cookies(target)) == 0 {
		return "", errNotSignedIn
	}
	client := *p.guest.client
	client.Jar = jar
	s := &session{client: &client}
	var res response
	if err := s.post(ctx, loginEndpoint, origin+"/", nil, &res); err != nil {
		return "", err
	}
	if res.LoginInfo == nil || !res.LoginInfo.UserInfo.IsLogin {
		return "", errNotSignedIn
	}
	user := res.LoginInfo.UserInfo
	s.id = strings.TrimSpace(user.ID)
	s.idx = chatMemberIndex(user.Idx)
	s.name = strings.TrimSpace(user.Nick)
	if s.name == "" {
		s.name = s.id
	}
	if s.name == "" {
		s.name = "PandaLive"
	}
	s.verified = user.IsAdult
	s.canChat = res.canChat()

	p.mu.Lock()
	defer p.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if p.generation != gen {
		return "", context.Canceled
	}
	p.replaceSession(s)
	return s.name, nil
}

func (p *Provider) SignOut() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.generation++
	p.replaceSession(&p.guest)
}

// postCurrent rejects responses from stale sessions. Most listing calls omit
// loginInfo, but the member endpoint must always confirm the account.
func (p *Provider) postCurrent(ctx context.Context, s *session, endpoint, referer string, form url.Values, res *response) error {
	if p.session() != s {
		return context.Canceled
	}
	err := s.post(ctx, endpoint, referer, form, res)
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.current != s {
		return context.Canceled
	}
	if s == &p.guest || (res.LoginInfo == nil && (endpoint != loginEndpoint || err != nil)) {
		return err
	}
	if res.LoginInfo == nil {
		p.replaceSession(&p.guest)
		return errExpired
	}
	user := res.LoginInfo.UserInfo
	if !user.IsLogin || (s.id != "" && user.ID != "" && s.id != user.ID) {
		p.replaceSession(&p.guest)
		return errExpired
	}
	if s.verified && !user.IsAdult {
		// Keep the login and invalidate any in-flight 19+ requests.
		updated := *s
		updated.verified = false
		updated.canChat = res.canChat()
		p.replaceSession(&updated)
		return errUnverified
	}
	return err
}
