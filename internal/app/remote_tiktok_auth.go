package app

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"douyin/internal/core"
	"douyin/internal/dy"
	"douyin/internal/tiktok"
	"github.com/egoist/mygo"
)

const (
	ttLocalLoginNeeded = "未找到有效的本机登录，请先点「本机登录」"
	ttGrantUnavailable = "无法确认服务器是否支持 TikTok 授权，请检查站点登录和服务版本"
	ttGrantUnconfirmed = "未收到授权确认，请先在「管理授权」查看服务器状态"
	ttGrantRejected    = "服务器未确认有效登录，请检查本机 TikTok 账号"
	ttGrantPending     = "服务器已保存登录，账号待验证，请在「管理授权」中重新检查"
	ttGrantDone        = "TikTok 已授权，服务器已核实账号"
)

func (a *app) authorizeRemoteTikTok() {
	r := &a.remote
	approved := r.confirm == remoteTikTok
	r.confirm = ""
	if !approved || r.busy || r.win != nil || !r.pinned() {
		return
	}
	origin, gen := remoteJapan, r.generation
	store := remoteSession(origin).Cookies
	ctx, cancel := context.WithTimeout(context.Background(), 55*time.Second)
	r.busy, r.cancel, r.ttStatus = true, cancel, "正在授权 TikTok…"
	go func() {
		defer cancel()
		msg := remoteSignInFirst
		if g, ok := remotePairCookie(store, origin); ok && ctx.Err() == nil {
			msg = remoteTikTokTransfer(ctx, nil, []mygo.Cookie{g}, tiktok.ExportPersistedCookiesJSON)
		}
		a.post(func() {
			if r.generation != gen || r.options.origin() != origin {
				return
			}
			r.busy, r.cancel, r.ttStatus = false, nil, msg
			if msg == ttGrantDone || msg == ttGrantPending {
				// Refresh only the remote TikTok adapter. Never log out locally,
				// change the selected route or disturb the other two players.
				if _, ok := a.tt.(*serverTT); ok {
					a.applyRemoteVideoSettings(false, true)
				}
			}
		})
	}()
}

// Use the app's own persisted account export. Never forward unrelated site
// preferences, analytics, browser profiles, or an expired login.
func tiktokGrantBody(raw []byte) []byte {
	var saved []dy.Cookie
	if len(raw) > 256<<10 || json.Unmarshal(raw, &saved) != nil {
		return nil
	}
	var scoped []dy.Cookie
	for _, c := range saved {
		if c.Path != "/" || c.Value == "" || (c.Expires != 0 && c.Expires <= time.Now().Unix()) {
			continue
		}
		switch strings.ToLower(c.Domain) {
		case ".tiktok.com", "tiktok.com", "www.tiktok.com", ".www.tiktok.com":
		default:
			continue
		}
		switch c.Name {
		case "sessionid", "sessionid_ss", "sid_tt", "sid_guard", "uid_tt", "uid_tt_ss",
			"tt_csrf_token", "tt_chain_token", "passport_csrf_token", "passport_csrf_token_default", "msToken", "ttwid":
		default:
			continue
		}
		if (&http.Cookie{Name: c.Name, Value: c.Value}).Valid() != nil {
			continue
		}
		c.Secure, c.LocalWeb = true, false
		scoped = append(scoped, c)
	}
	if !tiktok.LoggedIn(scoped) {
		return nil
	}
	body, err := json.Marshal(scoped)
	if err != nil || len(body) > 64<<10 {
		clear(body)
		return nil
	}
	return body
}

func remoteTikTokTransfer(ctx context.Context, transport http.RoundTripper, gateway []mygo.Cookie, load func() ([]byte, error)) string {
	return withRemoteGrant(ctx, transport, gateway, func(request grantRequest) string {
		var before struct {
			Modes        map[core.Mode]core.AuthState
			TikTokSealed bool
		}
		if request(http.MethodGet, "/api/v1/auth/status", nil, &before) != grantOK || !before.TikTokSealed || !before.Modes[core.ModeTikTok].CanImport || ctx.Err() != nil {
			return ttGrantUnavailable
		}
		raw, err := load()
		defer clear(raw)
		if err != nil {
			return ttLocalLoginNeeded
		}
		body := tiktokGrantBody(raw)
		defer clear(body)
		if len(body) == 0 {
			return ttLocalLoginNeeded
		}
		// No automatic retry. A timeout after submission may mean the
		// login was persisted but profile verification has not finished.
		var result core.AuthState
		if ctx.Err() != nil || request(http.MethodPost, "/api/v1/auth/tiktok/import", bytes.NewReader(body), &result) != grantOK {
			return ttGrantUnconfirmed
		}
		if !result.SignedIn {
			return ttGrantRejected
		}
		if strings.TrimSpace(result.Account) == "" {
			return ttGrantPending
		}
		return ttGrantDone
	})
}
