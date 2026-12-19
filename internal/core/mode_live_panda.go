package core

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"douyin/internal/live"
	"douyin/internal/live/pandalive"
)

func (m *liveMode) pandaProvider() *pandalive.Provider {
	p, _ := m.hub.Provider(live.PlatformPandaLive)
	return p.(*pandalive.Provider)
}

// Remove a rejected session without unlinking an account that was authorized
// while the failed request was in flight. Network failures keep the login.
func (m *liveMode) pandaRequestError(err error) error {
	s := &m.pandaLogin
	if s.file != "" && pandalive.IsLoginExpired(err) {
		s.mu.Lock()
		if s.loaded && m.hub.PandaLiveAccount() == "" {
			_ = os.Remove(s.file)
		}
		s.mu.Unlock()
	}
	return pandaWebError(err)
}

func pandaWebError(err error) error {
	var quote *pandalive.Admission
	switch {
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return err
	case errors.As(err, &quote):
		return &Error{Status: http.StatusPaymentRequired, Code: "panda_admission", Message: quote.Error(), Admission: quote, Action: ActionNone}
	case errors.Is(err, pandalive.ErrAdmissionChanged), errors.Is(err, pandalive.ErrAdmissionPending), errors.Is(err, pandalive.ErrAdmissionDenied):
		return &Error{Status: http.StatusConflict, Code: "panda_admission_check", Message: err.Error(), Action: ActionNone}
	case errors.Is(err, pandalive.ErrPasswordRequired):
		return &Error{Status: http.StatusForbidden, Code: "panda_password_required", Message: pandalive.ErrPasswordRequired.Error(), Action: ActionNone}
	case errors.Is(err, pandalive.ErrPasswordRejected):
		return &Error{Status: http.StatusForbidden, Code: "panda_password_rejected", Message: pandalive.ErrPasswordRejected.Error(), Action: ActionNone}
	case errors.Is(err, pandalive.ErrBookmarkUnconfirmed):
		return ErrUpstream(pandalive.ErrBookmarkUnconfirmed)
	case pandalive.IsLoginExpired(err):
		return ErrNeedLogin("请重新授权 PandaLive 账号")
	case pandalive.NeedsVerification(err):
		return ErrNeedLogin("请先在 PandaLive 官网完成年龄验证，再重新授权")
	default:
		// Neither upstream errors nor a signed media URL belong in a Web response.
		return ErrUpstream(errors.New("PandaLive 请求失败，请检查网络和直播间权限后重试"))
	}
}

func (m *liveMode) feedPandaLive(ctx context.Context, ch string, q FeedQuery) (FeedPage, error) {
	page := max(1, adaptAtoi(q.Cursor))
	keyword := strings.TrimSpace(q.Filter.Get("q"))
	if page > 1000000 || len(keyword) > 512 {
		return FeedPage{}, errBadRequest("PandaLive 页码或关键词过长")
	}
	if err := m.restorePandaLive(ctx); err != nil && ch != liveChRecPandaLive {
		return FeedPage{}, err
	}
	var (
		rooms []live.SearchRoom
		more  bool
		err   error
		group string
	)
	switch ch {
	case liveChPandaAdult:
		group = "PandaLive 19+"
		rooms, more, err = m.hub.PandaLiveAdultRooms(ctx, keyword, page)
	case liveChPandaFollowing:
		group = "PandaLive 官网关注"
		rooms, more, err = m.hub.PandaLiveFollowing(ctx, page)
	default:
		group = "PandaLive 热门"
		if m.pandaLogin.file == "" && keyword == "" {
			rooms, more, err = m.hub.PandaLiveRooms(ctx, page)
		} else {
			rooms, more, err = m.pandaProvider().Catalog(ctx, keyword, page)
		}
	}
	if err != nil {
		return FeedPage{}, m.pandaRequestError(err)
	}
	out := FeedPage{Items: make([]MediaCard, 0, len(rooms))}
	for _, room := range rooms {
		card := m.searchRoomCard(room)
		card.Extra["group"] = group
		if ch == liveChPandaFollowing {
			card.Extra["pandaBookmarked"] = true
		}
		out.Items = append(out.Items, card)
	}
	if more {
		out.NextCursor, out.HasMore = strconv.Itoa(page+1), true
	}
	return out, nil
}

// The Web service is the only supported consumer of this separate encrypted
// store. No companion, WebDAV or desktop login file is read or exported.
type pandaWebLogin struct {
	mu      sync.Mutex
	file    string
	keyFile string
	loaded  bool
}

func newPandaWebLogin(profile string) pandaWebLogin {
	keyFile := strings.TrimSpace(os.Getenv("MYDOUYIN_PANDA_KEY_FILE"))
	if profile == "" || keyFile == "" || strings.TrimSpace(os.Getenv("MYDOUYIN_WEB_PASSWORD")) == "" {
		return pandaWebLogin{}
	}
	return pandaWebLogin{file: filepath.Join(profile, "pandalive-web.sealed"), keyFile: keyFile}
}

type pandaAuthState struct {
	Balance    *int64 `json:"balance,omitempty"`
	SignedIn   bool   `json:"signedIn"`
	Account    string `json:"account"`
	Verified   bool   `json:"verified"`
	Configured bool   `json:"configured"`
}

func (c *Core) registerPandaLiveAuth(register func(string, endpoint)) {
	for _, method := range []string{"GET", "POST", "DELETE"} {
		register(method+" /api/v1/auth/live/pandalive", func(r *http.Request) (any, error) {
			a, err := c.modeLocked(ModeLive)
			if err != nil {
				return nil, err
			}
			m, ok := a.(*liveMode)
			if !ok {
				return nil, ErrUnsupported("未启用 PandaLive")
			}
			return m.pandaAuth(r)
		})
	}
}

func (m *liveMode) pandaAuth(r *http.Request) (pandaAuthState, error) {
	var state pandaAuthState
	s := &m.pandaLogin
	if s.file == "" {
		if r.Method == http.MethodGet || r.Method == http.MethodHead {
			return state, nil
		}
		return state, ErrUnsupported("服务器需配置 Web 访问口令及独立的 PandaLive 密钥文件")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	ctx := r.Context()
	switch r.Method {
	case http.MethodPost:
		body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		if err != nil || len(body) >= 1<<20 {
			return state, errBadRequest("PandaLive 授权数据过大或不完整")
		}
		cs, err := parsePandaCookies(body)
		if err != nil {
			return state, errBadRequest("请填写有效的 PandaLive 官网 Cookie 或该平台的 Cookie 数组")
		}
		aead, err := s.aead()
		if err != nil {
			return state, err
		}
		if _, err := m.hub.SignInPandaLive(ctx, cs); err != nil {
			return state, pandaWebError(err)
		}
		raw, err := json.Marshal(cs)
		if err != nil || writeFileAtomic(s.file, aead.Seal(nil, nil, raw, pandaAAD)) != nil {
			m.hub.SignOutPandaLive()
			return state, ErrUpstream(errors.New("PandaLive 登录保存失败，请检查数据卷权限"))
		}
		s.loaded = true
	case http.MethodDelete:
		if err := os.Remove(s.file); err != nil && !errors.Is(err, os.ErrNotExist) {
			return state, ErrUpstream(errors.New("PandaLive 登录清除失败，请检查数据卷权限"))
		}
		m.hub.SignOutPandaLive()
		s.loaded = true
	default:
		if err := m.restorePandaLiveLocked(ctx); err != nil {
			return state, err
		}
	}
	state.Configured = true
	state.Account = m.hub.PandaLiveAccount()
	state.SignedIn = state.Account != ""
	state.Verified = state.SignedIn && m.hub.PandaLiveVerified()
	if state.SignedIn && r.Method == http.MethodGet && r.URL.Query().Get("balance") == "1" {
		n, err := m.hub.PandaLiveBalance(ctx, state.Account)
		if err != nil {
			// pandaLogin.mu is already held. Do not invalidate a login on network errors.
			if pandalive.IsLoginExpired(err) && m.hub.PandaLiveAccount() == "" {
				_ = os.Remove(s.file)
			}
			return pandaAuthState{}, pandaWebError(err)
		}
		state.Balance = &n
	}
	return state, nil
}

var pandaAAD = []byte("MyDouyin.Web.PandaLive.v1")

func (s *pandaWebLogin) aead() (cipher.AEAD, error) {
	key, err := os.ReadFile(s.keyFile)
	if err == nil && len(key) != 32 {
		key, err = hex.DecodeString(string(bytes.TrimSpace(key)))
	}
	if err != nil || len(key) != 32 {
		return nil, ErrUpstream(errors.New("服务器 PandaLive 密钥文件不可用"))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}

func (m *liveMode) restorePandaLive(ctx context.Context) error {
	s := &m.pandaLogin
	if s.file == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return m.restorePandaLiveLocked(ctx)
}

// Revalidate a saved session with the platform before trusting it. A transient
// failure leaves the encrypted file in place and may be retried on the next call.
func (m *liveMode) restorePandaLiveLocked(ctx context.Context) error {
	s := &m.pandaLogin
	if s.loaded {
		return nil
	}
	b, err := os.ReadFile(s.file)
	if errors.Is(err, os.ErrNotExist) {
		s.loaded = true
		return nil
	}
	if err != nil {
		return ErrUpstream(errors.New("无法读取服务器 PandaLive 登录"))
	}
	aead, err := s.aead()
	if err != nil {
		return err
	}
	raw, err := aead.Open(nil, nil, b, pandaAAD)
	var cookies []*http.Cookie
	if err != nil || json.Unmarshal(raw, &cookies) != nil {
		return ErrUpstream(errors.New("无法解密 PandaLive 登录，请确认服务器密钥或重新授权"))
	}
	_, err = m.hub.SignInPandaLive(ctx, cookies)
	if err != nil {
		if !pandalive.IsLoginExpired(err) {
			return pandaWebError(err)
		}
		_ = os.Remove(s.file)
	}
	s.loaded = true
	return nil
}

// Accept only a deliberately submitted request Cookie header or the browser's
// scoped export. Do not infer PandaLive from cookies submitted for other sites.
func parsePandaCookies(raw []byte) ([]*http.Cookie, error) {
	var in struct {
		Cookie  string          `json:"cookie"`
		Cookies json.RawMessage `json:"cookies"`
	}
	invalid := errors.New("invalid PandaLive cookies")
	if json.Unmarshal(raw, &in) != nil {
		return nil, invalid
	}
	if len(in.Cookies) > 0 && in.Cookies[0] == '"' {
		if json.Unmarshal(in.Cookies, &in.Cookie) != nil {
			return nil, invalid
		}
	}
	text := strings.TrimSpace(in.Cookie)
	if text != "" {
		if !strings.HasPrefix(text, "[") {
			if strings.HasPrefix(strings.ToLower(text), "cookie:") {
				text = strings.TrimSpace(text[7:])
			}
			cs, err := http.ParseCookie(text)
			if err != nil || len(cs) == 0 {
				return nil, invalid
			}
			for _, ck := range cs {
				ck.Domain, ck.Path, ck.Secure = "api.pandalive.co.kr", "/", true
			}
			return cs, nil
		}
		in.Cookies = []byte(text)
	}
	var rows []struct {
		Name, Value, Domain, Path string
		ExpirationDate, Expires   float64
	}
	if json.Unmarshal(in.Cookies, &rows) != nil {
		return nil, invalid
	}
	var out []*http.Cookie
	for _, row := range rows {
		domain := strings.TrimPrefix(strings.ToLower(row.Domain), ".")
		if domain != "pandalive.co.kr" && domain != "api.pandalive.co.kr" {
			continue
		}
		ck := &http.Cookie{Name: row.Name, Value: row.Value, Domain: domain, Path: row.Path, Secure: true}
		if ck.Path == "" {
			ck.Path = "/"
		}
		if exp := max(row.ExpirationDate, row.Expires); exp > 0 {
			ck.Expires = time.Unix(int64(exp), 0).UTC()
			if !ck.Expires.After(time.Now()) {
				continue
			}
		}
		if ck.Value != "" && ck.Valid() == nil {
			out = append(out, ck)
		}
	}
	if len(out) == 0 {
		return nil, invalid
	}
	return out, nil
}
