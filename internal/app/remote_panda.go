package app

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/egoist/mygo"
)

const (
	remoteGatewayCookie = "mydouyin_web"
	remoteSignInFirst   = "请先在「本机授权」绑定本机，或登录服务器"
	remotePandaFailed   = "远程授权失败，请检查服务器配置和 PandaLive 登录状态"
	remotePandaDone     = "PandaLive 已授权，已核对服务器账号"
	remotePandaLocal    = "请先切换到本地线路，登录 PandaLive 并勾选「在本机记住登录」"
	remotePandaConfig   = "服务器尚未启用 PandaLive 授权，请检查访问口令和授权密钥"
	remotePandaCheck    = "未能核实授权结果，请在「管理授权」查看 PandaLive 账号"
	remotePandaClose    = "请先关闭服务器账号窗口，再授权 PandaLive"
)

func (grant *remoteGrant) pandaTransfer(ctx context.Context, transport http.RoundTripper, gateway []mygo.Cookie, load func() ([]*http.Cookie, error)) string {
	if grant.target != remotePanda {
		return remoteSignInFirst
	}
	return withRemoteGrant(ctx, transport, grant.origin, gateway, func(request grantRequest) string {
		var state pandaAuthState
		if request(http.MethodGet, remotePandaAPI, nil, &state) != grantOK || ctx.Err() != nil {
			return remotePandaFailed
		}
		if !state.Configured {
			return remotePandaConfig
		}
		grant.verified = true
		cookies, err := load()
		if err != nil || len(cookies) == 0 {
			return remotePandaLocal
		}
		type row struct {
			Name   string `json:"name"`
			Value  string `json:"value"`
			Domain string `json:"domain"`
			Path   string `json:"path"`
			Expiry int64  `json:"expirationDate,omitempty"`
		}
		var payload struct {
			Cookies []row `json:"cookies"`
		}
		for _, c := range cookies {
			if c == nil || c.Name != "sessKey" || c.Value == "" || c.MaxAge < 0 || c.Valid() != nil {
				continue
			}
			domain := strings.ToLower(c.Domain)
			if domain != ".pandalive.co.kr" && domain != "api.pandalive.co.kr" {
				continue
			}
			v := row{Name: c.Name, Value: c.Value, Domain: domain, Path: c.Path}
			if !c.Expires.IsZero() {
				if !c.Expires.After(time.Now()) {
					continue
				}
				v.Expiry = c.Expires.Unix()
			}
			payload.Cookies = append(payload.Cookies, v)
		}
		if len(payload.Cookies) == 0 {
			return remotePandaLocal
		}
		b, err := json.Marshal(payload)
		defer clear(b)
		if err != nil || len(b) > 64<<10 {
			return remotePandaFailed
		}
		var result struct {
			SignedIn *bool
			Account  string
		}
		if ctx.Err() != nil {
			return remotePandaCheck
		}
		status := request(http.MethodPost, remotePandaAPI, bytes.NewReader(b), &result)
		clear(b)
		if status == grantRejected || (status == grantOK && result.SignedIn != nil && !*result.SignedIn) {
			return remotePandaFailed
		}
		// Only read back, never resubmit. Without the receipt's account a
		// signed-in server could still be showing the previous user's login.
		var confirmed pandaAuthState
		if ctx.Err() != nil || request(http.MethodGet, remotePandaAPI, nil, &confirmed) != grantOK ||
			status != grantOK || result.SignedIn == nil || !confirmed.Configured || !confirmed.SignedIn ||
			strings.TrimSpace(confirmed.Account) == "" || result.Account != confirmed.Account {
			return remotePandaCheck
		}
		return remotePandaDone
	})
}
