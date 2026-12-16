package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const (
	remoteGatewayCookie = "mydouyin_web"
	remoteSignInFirst   = "请先在「本机授权」绑定本机，或登录服务器"
	remotePandaFailed   = "远程授权失败，请检查服务器配置和 PandaLive 登录状态"
	remotePandaDone     = "已完成授权，可在远程模式查看官网关注"
)

func pinnedAccountHost() string {
	u, err := url.Parse(remoteJapan)
	if err != nil || remoteJapan == "" || remoteOrigin(remoteJapan) != remoteJapan {
		return ""
	}
	return u.Hostname()
}

func (r *remoteDesktop) pinned() bool {
	return pinnedAccountHost() != "" && r.options.origin() == remoteJapan && remoteOrigin(r.draft) == remoteJapan
}

// This is a one-time action, intentionally separate from the routing setting.
// Never persist a consent flag or expose any transfer method to the page.
func (a *app) remotePandaRow(s *settingsUI) {
	r, c := &a.remote, s.c
	note := firstNonEmptyStr(r.pandaStatus, "将本机已保存的 PandaLive 账号授权给服务器")
	if r.confirm == remotePanda {
		note = fmt.Sprintf("将本机的 PandaLive 登录授权给 %s，替换服务器上的账号。所有能登录该站点的人都能用此账号观看和发言。", remoteJapan)
		s.block("PandaLive 授权", note, func() {
			networkLabel(c, "PandaLive 授权")
			networkHint(c, note)
			ui.Row(c.Key("remote-panda-consent")).Gap(8).Children(func() {
				if ui.Button(c.Key("remote-panda-agree"), tl("确认授权")).Clicked() {
					a.authorizeRemotePanda()
				}
				if ui.Button(c.Key("remote-panda-cancel"), tl("取消")).Clicked() {
					r.confirm = ""
				}
			})
		})
		return
	}
	s.row("PandaLive 授权", note, func() {
		if ui.Button(c.Key("remote-panda-review"), tl("授权一次")).Disabled(r.busy || r.win != nil).Clicked() {
			r.confirm = remotePanda
		}
	})
}

func (a *app) authorizeRemotePanda() {
	r := &a.remote
	if r.confirm != remotePanda || r.busy || r.win != nil || !r.pinned() {
		r.confirm = ""
		return
	}
	r.confirm = ""
	dir := a.liveDir()
	if dir == "" || !pandaLoginStorageAvailable() {
		r.pandaStatus = "未找到本机记住的 PandaLive 账号"
		return
	}
	session := remoteSession(remoteJapan)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	gen := r.generation
	r.cancel, r.busy = cancel, true
	r.pandaStatus = "正在授权 PandaLive…"
	go func() {
		defer cancel()
		gateway, err := session.Cookies.List(mygo.CookieFilter{
			URL: remoteJapan + "/session", Name: remoteGatewayCookie, Domain: pinnedAccountHost(), Path: "/",
		})
		msg := remoteSignInFirst
		if err == nil && ctx.Err() == nil {
			msg = remotePandaTransfer(ctx, nil, gateway, func() ([]*http.Cookie, error) {
				return loadPandaLogin(filepath.Join(dir, "pandalive-login.dpapi"))
			})
		}
		a.post(func() {
			if r.generation != gen {
				return
			}
			r.cancel, r.busy = nil, false
			r.pandaStatus = msg
			if msg == remotePandaDone {
				a.configureNativeRemote()
				if a.ml != nil && a.remoteEnabled(remotePanda) {
					a.applyPandaRoute(a.ml, true)
				}
			}
		})
	}()
}

type grantRequest func(method, path string, body io.Reader, out any) bool

// Only the isolated app window can supply the server session. Authenticate
// the fixed destination before opening either platform's local login.
func withRemoteGrant(ctx context.Context, transport http.RoundTripper, gateway []mygo.Cookie, transfer func(grantRequest) string) string {
	host := pinnedAccountHost()
	if host == "" || len(gateway) != 1 {
		return remoteSignInFirst
	}
	g := gateway[0]
	token := &http.Cookie{Name: g.Name, Value: g.Value}
	if g.Name != remoteGatewayCookie || g.Domain != host || g.Path != "/" || !g.HTTPOnly || !g.Secure ||
		g.Value == "" || token.Valid() != nil || !g.Expires.After(time.Now()) {
		return remoteSignInFirst
	}
	client := remoteClient(transport)
	// Profile verification can take longer than a feed request. The
	// caller's context still limits the entire grant, including preflight.
	client.Timeout = 50 * time.Second
	defer client.CloseIdleConnections()
	// Keep all server responses private. Only return fixed, non-sensitive
	// messages, including for malformed responses, errors and redirects.
	request := func(method, path string, body io.Reader, out any) bool {
		req, err := http.NewRequestWithContext(ctx, method, remoteJapan+path, body)
		if err != nil {
			return false
		}
		req.AddCookie(token)
		req.Header.Set("Origin", remoteJapan)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := client.Do(req)
		if err != nil {
			return false
		}
		defer resp.Body.Close()
		return resp.StatusCode == http.StatusOK && json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(out) == nil
	}
	var session struct{ Protected bool }
	if !request(http.MethodGet, "/session", nil, &session) || !session.Protected || ctx.Err() != nil {
		return remoteSignInFirst
	}
	return transfer(request)
}

func remotePandaTransfer(ctx context.Context, transport http.RoundTripper, gateway []mygo.Cookie, load func() ([]*http.Cookie, error)) string {
	return withRemoteGrant(ctx, transport, gateway, func(request grantRequest) string {
		const remotePandaAPI = "/api/v1/auth/live/pandalive"
		var state struct{ Configured, SignedIn bool }
		if !request(http.MethodGet, remotePandaAPI, nil, &state) || !state.Configured || ctx.Err() != nil {
			return remotePandaFailed
		}
		cookies, err := load()
		if err != nil || len(cookies) == 0 {
			return "未找到本机记住的 PandaLive 账号"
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
			if c == nil || c.Value == "" || c.MaxAge < 0 || c.Valid() != nil {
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
			return "未找到本机记住的 PandaLive 账号"
		}
		b, err := json.Marshal(payload)
		defer clear(b)
		if err != nil || len(b) > 64<<10 {
			return remotePandaFailed
		}
		var result struct{ SignedIn bool }
		if !request(http.MethodPost, remotePandaAPI, bytes.NewReader(b), &result) || !result.SignedIn {
			return remotePandaFailed
		}
		return remotePandaDone
	})
}
