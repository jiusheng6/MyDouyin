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
	remotePandaDone     = "PandaLive 已授权，已核对服务器账号"
	remotePandaLocal    = "请先切换到本地线路，登录 PandaLive 并勾选「在本机记住登录」"
	remotePandaConfig   = "服务器尚未启用 PandaLive 授权，请检查访问口令和授权密钥"
	remotePandaCheck    = "未能核实授权结果，请在「服务器登录与授权」查看 PandaLive 账号"
	remotePandaClose    = "请先关闭服务器账号窗口，再授权 PandaLive"
	remotePandaTrust    = "此地址没有预设信任，无法发送本机 PandaLive 登录"
	remotePandaConsent  = "将本机的 PandaLive 登录授权给 %s，替换服务器上的账号。所有能登录该站点的人都能用此账号观看和发言。"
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
	// Keep the search terms and widget identity stable while the review and
	// progress messages change, including when opened from settings search.
	s.block("PandaLive 授权", "授权一次 · 确认授权 · 将本机已保存的 PandaLive 账号授权给服务器", func() {
		ui.Column(c.Key("remote-panda")).Gap(7).OnUnmount(func() {
			if r.confirm == remotePanda {
				r.confirm = ""
			}
		}).Children(func() {
			blocked := r.busy || r.win != nil || !r.pinned()
			if r.confirm == remotePanda {
				networkLabel(c, "PandaLive 授权")
				networkHint(c, fmt.Sprintf(tl(remotePandaConsent), remoteJapan))
				ui.Row(c.Key("remote-panda-consent")).Gap(8).Children(func() {
					if ui.Button(c.Key("remote-panda-agree"), tl("确认授权")).Disabled(blocked).Clicked() {
						a.authorizeRemotePanda()
					}
					if ui.Button(c.Key("remote-panda-cancel"), tl("取消")).Clicked() {
						r.confirm = ""
					}
				})
				return
			}
			ui.Row(c).Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
				networkLabel(c, "PandaLive 授权")
				ui.Box(c).Grow(1)
				if ui.Button(c.Key("remote-panda-review"), tl("授权一次")).Disabled(blocked).Clicked() {
					r.confirm = remotePanda
				}
			})
			note := firstNonEmptyStr(r.pandaStatus, "将本机已保存的 PandaLive 账号授权给服务器")
			if r.win != nil {
				note = remotePandaClose
			}
			networkHint(c, note)
		})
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
		r.pandaStatus, a.toast = remotePandaLocal, remotePandaLocal
		return
	}
	origin := remoteJapan
	store := remoteSession(origin).Cookies
	ctx, cancel := context.WithTimeout(context.Background(), 55*time.Second)
	gen := r.generation
	r.cancel, r.busy = cancel, true
	r.pandaStatus = "正在授权 PandaLive…"
	go func() {
		defer cancel()
		msg := remoteSignInFirst
		if gateway, ok := remotePairCookie(store, origin); ok && ctx.Err() == nil {
			msg = remotePandaTransfer(ctx, nil, []mygo.Cookie{gateway}, func() ([]*http.Cookie, error) {
				return loadPandaLogin(filepath.Join(dir, "pandalive-login.dpapi"))
			})
		}
		if ctx.Err() != nil {
			msg = remotePandaCheck
		}
		a.post(func() {
			if r.generation != gen || r.options.origin() != origin {
				return
			}
			r.cancel, r.busy = nil, false
			r.pandaStatus, a.toast = msg, msg
			if msg == remotePandaDone {
				a.configureNativeRemote()
				if a.ml != nil && a.remoteEnabled(remotePanda) {
					a.applyPandaRoute(a.ml, true)
				}
			}
		})
	}()
}

type grantStatus uint8

const (
	grantUnknown grantStatus = iota // The server may have applied a POST.
	grantRejected
	grantOK
)

type grantRequest func(method, path string, body io.Reader, out any) grantStatus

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
	request := func(method, path string, body io.Reader, out any) grantStatus {
		req, err := http.NewRequestWithContext(ctx, method, remoteJapan+path, body)
		if err != nil {
			return grantRejected
		}
		req.AddCookie(token)
		req.Header.Set("Origin", remoteJapan)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := client.Do(req)
		if err != nil {
			return grantUnknown
		}
		defer resp.Body.Close()
		if resp.StatusCode >= 300 && resp.StatusCode < 500 && resp.StatusCode != http.StatusRequestTimeout {
			return grantRejected
		}
		if resp.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(out) != nil {
			return grantUnknown
		}
		return grantOK
	}
	var session struct{ Protected bool }
	if request(http.MethodGet, "/session", nil, &session) != grantOK || !session.Protected || ctx.Err() != nil {
		return remoteSignInFirst
	}
	return transfer(request)
}

func remotePandaTransfer(ctx context.Context, transport http.RoundTripper, gateway []mygo.Cookie, load func() ([]*http.Cookie, error)) string {
	return withRemoteGrant(ctx, transport, gateway, func(request grantRequest) string {
		const remotePandaAPI = "/api/v1/auth/live/pandalive"
		type accountState struct {
			Configured, SignedIn bool
			Account              string
		}
		var state accountState
		if request(http.MethodGet, remotePandaAPI, nil, &state) != grantOK || ctx.Err() != nil {
			return remotePandaFailed
		}
		if !state.Configured {
			return remotePandaConfig
		}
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
		status := request(http.MethodPost, remotePandaAPI, bytes.NewReader(b), &result)
		if status == grantRejected || (status == grantOK && result.SignedIn != nil && !*result.SignedIn) {
			return remotePandaFailed
		}
		// Only read back, never resubmit. Without the receipt's account a
		// signed-in server could still be showing the previous user's login.
		var confirmed accountState
		if ctx.Err() != nil || request(http.MethodGet, remotePandaAPI, nil, &confirmed) != grantOK ||
			status != grantOK || result.SignedIn == nil || !confirmed.Configured || !confirmed.SignedIn ||
			confirmed.Account == "" || result.Account != confirmed.Account {
			return remotePandaCheck
		}
		return remotePandaDone
	})
}
