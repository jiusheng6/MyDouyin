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
	"sync/atomic"
)

const loginEndpoint = "member/login_info"

type account struct {
	CoinHave json.RawMessage
	IsLogin  *bool // nil when the answer does not say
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
	jar      *loginJar
	cookies  []*http.Cookie // as signed in with, for recheck
	id       string
	idx      int64
	name     string
	verified bool
	canChat  bool
}

// loginJar lets recheck put the login back under a running session, after a
// guest answer replaced its key.
type loginJar struct{ atomic.Pointer[cookiejar.Jar] }

func (j *loginJar) SetCookies(u *url.URL, cs []*http.Cookie) { j.Load().SetCookies(u, cs) }
func (j *loginJar) Cookies(u *url.URL) []*http.Cookie        { return j.Load().Cookies(u) }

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
	errUnconfirmed = errors.New("PandaLive 暂未返回登录状态，请稍后重试")
)

// IsLoginExpired distinguishes a rejected login from a temporary failure: a
// network error, or an answer that leaves the login state out. It ends the
// session in memory. A saved login is removed only when the user asks.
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

	s := &session{jar: new(loginJar)}
	for _, c := range cookies {
		if c == nil || c.Value == "" || c.Valid() != nil {
			continue
		}
		domain := strings.TrimPrefix(strings.ToLower(c.Domain), ".")
		if domain == "pandalive.co.kr" || domain == "api.pandalive.co.kr" {
			s.cookies = append(s.cookies, c)
		}
	}
	jar, res, err := p.member(ctx, s.cookies)
	if err == nil && s.rejected(&res, nil) {
		jar, res, err = p.member(ctx, s.cookies) // see recheck
	}
	if err != nil {
		return "", err
	}
	if s.rejected(&res, nil) {
		return "", errNotSignedIn
	}
	s.jar.Store(jar)
	client := *p.guest.client
	client.Jar = s.jar
	s.client = &client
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

// member asks the member API whose cookies these are, with a jar of its own.
func (p *Provider) member(ctx context.Context, cookies []*http.Cookie) (*cookiejar.Jar, response, error) {
	var res response
	target, _ := url.Parse(apiBase + loginEndpoint)
	jar, _ := cookiejar.New(nil)
	jar.SetCookies(target, cookies)
	if len(jar.Cookies(target)) == 0 {
		return nil, res, errNotSignedIn
	}
	client := *p.guest.client
	client.Jar = jar
	err := (&session{client: &client}).post(ctx, loginEndpoint, origin+"/", nil, &res)
	if err == nil && res.LoginInfo == nil {
		err = errUnconfirmed
	}
	return jar, res, err
}

// rejected reports an answer meant for a guest or for another account.
func (s *session) rejected(res *response, err error) bool {
	if errors.Is(err, errNotSignedIn) {
		return true
	}
	if res.LoginInfo == nil {
		return false
	}
	user := res.LoginInfo.UserInfo
	return !*user.IsLogin || (s.id != "" && user.ID != "" && s.id != user.ID)
}

// recheck asks the member API again, with the cookies of the sign-in, before a
// rejected answer ends the session. The site gives a key it does not know a
// guest's in return, so the running jar cannot answer that.
func (p *Provider) recheck(ctx context.Context, s *session, endpoint, referer string, form url.Values, res *response) error {
	*res = response{}
	jar, member, err := p.member(ctx, s.cookies)
	if errors.Is(err, errNotSignedIn) || (err == nil && s.rejected(&member, nil)) {
		return errExpired
	}
	if err != nil {
		return err
	}
	s.jar.Store(jar)
	switch {
	case endpoint == loginEndpoint:
		*res = member
		return nil
	case form.Get("action") != "watch":
		return errUnconfirmed // it may be a write, never to be repeated
	}
	err = s.post(ctx, endpoint, referer, form, res)
	if s.rejected(res, err) {
		*res = response{}
		if err == nil {
			err = errUnconfirmed
		}
	}
	return err
}

// postCurrent rejects responses from stale sessions. Most listing calls omit
// loginInfo, but the member endpoint must always confirm the account.
func (p *Provider) postCurrent(ctx context.Context, s *session, endpoint, referer string, form url.Values, res *response) error {
	if p.session() != s {
		return context.Canceled
	}
	err := s.post(ctx, endpoint, referer, form, res)
	if s != &p.guest {
		if s.rejected(res, err) {
			err = p.recheck(ctx, s, endpoint, referer, form, res)
		} else if err == nil && endpoint == loginEndpoint && res.LoginInfo == nil {
			err = errUnconfirmed
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.current != s {
		return context.Canceled
	}
	if errors.Is(err, errExpired) {
		p.replaceSession(&p.guest)
		return err
	}
	if s == &p.guest || res.LoginInfo == nil {
		return err
	}
	if s.verified && !res.LoginInfo.UserInfo.IsAdult {
		// Keep the login and invalidate any in-flight 19+ requests.
		updated := *s
		updated.verified = false
		updated.canChat = res.canChat()
		p.replaceSession(&updated)
		return errUnverified
	}
	return err
}
