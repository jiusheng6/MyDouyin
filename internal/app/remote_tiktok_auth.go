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

func (grant *remoteGrant) tiktokTransfer(ctx context.Context, transport http.RoundTripper, gateway []mygo.Cookie, load func() ([]byte, error)) string {
	if grant.target != remoteTikTok {
		return remoteSignInFirst
	}
	return withRemoteGrant(ctx, transport, grant.origin, gateway, func(request grantRequest) string {
		var before ttAuthStatus
		if request(http.MethodGet, remoteStatusAPI, nil, &before) != grantOK || !before.TikTokSealed || !before.Modes[core.ModeTikTok].CanImport || ctx.Err() != nil {
			return ttGrantUnavailable
		}
		grant.verified = true
		raw, err := load()
		defer clear(raw)
		if err != nil {
			return ttLocalLoginNeeded
		}
		body := tiktokGrantBody(raw)
		clear(raw)
		defer clear(body)
		if len(body) == 0 {
			return ttLocalLoginNeeded
		}
		// No automatic retry. A timeout after submission may mean the
		// login was persisted but profile verification has not finished.
		var result core.AuthState
		if ctx.Err() != nil {
			return ttGrantUnconfirmed
		}
		status := request(http.MethodPost, "/api/v1/auth/tiktok/import", bytes.NewReader(body), &result)
		clear(body)
		if status == grantRejected {
			return ttGrantUnconfirmed
		}
		if status == grantOK && !result.SignedIn {
			return ttGrantRejected
		}
		var after ttAuthStatus
		if ctx.Err() != nil || request(http.MethodGet, remoteStatusAPI, nil, &after) != grantOK || status != grantOK || !after.TikTokSealed {
			return ttGrantUnconfirmed
		}
		saved := after.Modes[core.ModeTikTok]
		if !saved.SignedIn {
			return ttGrantUnconfirmed
		}
		if strings.TrimSpace(result.Account) == "" || strings.TrimSpace(saved.Account) == "" {
			return ttGrantPending
		}
		if saved.Account != result.Account {
			return ttGrantUnconfirmed
		}
		return ttGrantDone
	})
}
