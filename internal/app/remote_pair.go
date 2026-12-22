package app

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"time"
	"unicode"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const (
	pairHint         = "首次使用时输入服务器生成的授权码，本机会记住登录"
	pairRemembered   = "本机已保存服务器登录，失效后可重新绑定"
	pairInvalid      = "请输入 16 位授权码，仅限字母和数字 2 至 7"
	pairRejected     = "授权码错误、已使用或已过期，请重新生成"
	pairFailed       = "绑定失败，请检查服务器地址、网络和服务版本"
	pairForbidden    = "服务器未开启授权码登录，请检查 HTTPS、访问口令和数据目录"
	pairStoreFailed  = "无法保存本机登录，请检查本机存储后重新生成授权码"
	pairRemoved      = "已解除本机绑定，其他设备和平台账号不受影响"
	pairLocalOnly    = "本机登录已清除，未能确认服务器已撤销会话"
	pairRemoveFailed = "无法清除本机登录，请重试"
)

// Deliberately separate from remoteOptions, which is stored locally.
type remotePairState struct {
	code, status    string
	review, checked bool
	editing, saved  bool
}

type remotePairStore interface {
	List(mygo.CookieFilter) ([]mygo.Cookie, error)
	Set(mygo.Cookie) error
	Delete(mygo.Cookie) error
}

func remotePairCode(raw string) string {
	var code [16]byte
	n := 0
	for _, ch := range raw {
		if ch == '-' || unicode.IsSpace(ch) {
			continue
		}
		if ch >= 'a' && ch <= 'z' {
			ch -= 'a' - 'A'
		}
		if n == len(code) || !(ch >= 'A' && ch <= 'Z' || ch >= '2' && ch <= '7') {
			return ""
		}
		code[n] = byte(ch)
		n++
	}
	if n != len(code) {
		return ""
	}
	return string(code[:])
}

// URL + exact name/domain/path keeps the read within this origin's gateway
// session. A domain cookie (including one for a parent) must never be sent.
func remotePairCookie(store remotePairStore, origin string) (mygo.Cookie, bool) {
	u, err := url.Parse(origin)
	if err != nil || origin == "" || remoteOrigin(origin) != origin {
		return mygo.Cookie{}, false
	}
	list, err := store.List(mygo.CookieFilter{URL: origin + "/session", Name: remoteGatewayCookie, Domain: u.Hostname(), Path: "/"})
	if err != nil || len(list) != 1 {
		return mygo.Cookie{}, false
	}
	g := list[0]
	return g, validGatewayCookie(g, u.Hostname())
}

func validGatewayCookie(g mygo.Cookie, host string) bool {
	return host != "" && g.Name == remoteGatewayCookie && g.Domain == host && g.Path == "/" && g.Secure && g.HTTPOnly &&
		g.Expires.After(time.Now()) && g.Value != "" && (&http.Cookie{Name: g.Name, Value: g.Value}).Valid() == nil
}

// No cookie jar, proxy, redirect, or server text in UI or logs. Only the
// dedicated WebView session receives the resulting host-only gateway cookie.
func remotePair(ctx context.Context, transport http.RoundTripper, store remotePairStore, origin, raw string) string {
	if origin == "" || remoteOrigin(origin) != origin {
		return pairFailed
	}
	code := remotePairCode(raw)
	if code == "" {
		return pairInvalid
	}
	body, _ := json.Marshal(map[string]string{"code": code})
	defer clear(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, origin+"/pair", bytes.NewReader(body))
	if err != nil {
		return pairFailed
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", origin)
	client := remoteClient(transport)
	defer client.CloseIdleConnections()
	res, err := client.Do(req)
	if err != nil {
		return pairFailed
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusUnauthorized:
		return pairRejected
	case http.StatusForbidden:
		return pairForbidden
	case http.StatusNoContent:
	default:
		return pairFailed
	}
	headers := res.Header.Values("Set-Cookie")
	if len(headers) != 1 {
		return pairFailed
	}
	c, err := http.ParseSetCookie(headers[0])
	if err != nil || c.Name != remoteGatewayCookie || c.Value == "" || c.Valid() != nil ||
		c.Domain != "" || c.Path != "/" || !c.Secure || !c.HttpOnly || c.SameSite != http.SameSiteLaxMode ||
		c.MaxAge != 365*24*60*60 || c.Partitioned || len(c.Unparsed) != 0 || ctx.Err() != nil {
		return pairFailed
	}
	cookie := mygo.Cookie{Name: c.Name, Value: c.Value, Domain: req.URL.Hostname(), Path: "/", Secure: true, HTTPOnly: true,
		SameSite: mygo.CookieSameSiteLax, Expires: time.Now().Add(time.Duration(c.MaxAge) * time.Second)}
	if store.Set(cookie) != nil {
		return pairStoreFailed
	}
	if saved, ok := remotePairCookie(store, origin); !ok || saved.Value != cookie.Value {
		return pairStoreFailed
	}
	return pairRemembered
}

// Remove the local record even when the server is unreachable. Nothing
// except the exact host-only gateway cookie is deleted or sent for logout.
func remoteUnpair(ctx context.Context, transport http.RoundTripper, store remotePairStore, origin string) string {
	if origin == "" || remoteOrigin(origin) != origin {
		return pairRemoveFailed
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, origin+"/logout", nil)
	if err != nil {
		return pairRemoveFailed
	}
	g, ok := remotePairCookie(store, origin)
	if store.Delete(mygo.Cookie{Name: remoteGatewayCookie, Domain: req.URL.Hostname(), Path: "/"}) != nil {
		return pairRemoveFailed
	}
	if !ok {
		return pairLocalOnly
	}
	req.Header.Set("Origin", origin)
	req.AddCookie(&http.Cookie{Name: g.Name, Value: g.Value})
	client := remoteClient(transport)
	defer client.CloseIdleConnections()
	res, err := client.Do(req)
	if err != nil {
		return pairLocalOnly
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusNoContent && res.StatusCode != http.StatusUnauthorized {
		return pairLocalOnly
	}
	return pairRemoved
}

func (a *app) remotePairRow(s *settingsUI) {
	r, c := &a.remote, s.c
	p, origin := &r.pair, r.options.origin()
	ready := origin != "" && remoteOrigin(r.draft) == origin && r.win == nil
	if !ready || r.busy || r.confirm != "" {
		p.review = false
	}
	if ready && !r.busy && !p.checked && a.win != nil {
		p.checked = true
		gen, store := r.generation, remoteSession(origin).Cookies
		go func() {
			_, ok := remotePairCookie(store, origin)
			a.post(func() {
				if ok && r.generation == gen && p.checked && p.status == "" && !r.busy {
					p.status, p.saved, p.editing = pairRemembered, true, p.code != ""
				}
			})
		}()
	}
	if ready && !r.busy && p.saved && a.win != nil && r.accounts == nil {
		a.readRemoteAccounts(origin)
	}
	note := firstNonEmptyStr(p.status, pairHint)
	switch {
	case r.win != nil:
		note = "请先关闭服务器登录窗口"
	case !ready:
		note = "请先应用服务器地址"
	}
	s.block("本机授权", "本机授权码 · 绑定本机 · 解除绑定", func() {
		ui.Column(c.Key("remote-pair")).Gap(8).OnUnmount(func() {
			p.code, p.review, p.editing = "", false, false
			if p.saved && !r.busy {
				p.status = pairRemembered
			}
		}).Children(func() {
			blocked := !ready || r.busy
			saved := p.saved || p.status == pairRemembered
			status := "未绑定"
			if saved {
				status = "已保存登录"
				if note == pairRemembered {
					note = "此设备已绑定，可直接访问服务器"
				}
			}
			if p.review {
				status = "待确认"
				note = "仅退出本机的服务器登录，保留平台账号和其他设备的登录"
			}
			remoteAuthLine(c, "本机授权", status, note, func() {
				if origin != "" && r.options.TrustedOrigin == origin && ready && !p.review && !p.editing {
					if ui.Button(c.Key("remote-revoke"), tl("撤回同步信任")).Disabled(blocked).Clicked() {
						a.revokeRemoteTrust()
					}
				}
				if !saved || !ready || p.review {
					return
				}
				if p.editing {
					if ui.Button(c.Key("remote-pair-done"), tl("取消")).Disabled(blocked).Clicked() {
						p.editing, p.code, p.status = false, "", pairRemembered
					}
					return
				}
				if ui.Button(c.Key("remote-pair-edit"), tl("重新绑定")).Disabled(blocked).Clicked() {
					p.editing, r.confirm = true, ""
				}
				if ui.Button(c.Key("remote-pair-review"), tl("解除绑定")).Disabled(blocked).Clicked() {
					p.review, r.confirm, p.code = true, "", ""
				}
			})
			if p.review {
				ui.Row(c).Gap(8).Children(func() {
					if ui.Button(c.Key("remote-pair-remove"), tl("确认解除")).Clicked() {
						a.changeRemotePair(true)
					}
					if ui.Button(c.Key("remote-pair-cancel"), tl("取消")).Clicked() {
						p.review = false
					}
				})
				return
			}
			if ready && (!saved || p.editing) {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					in := networkField(c.Key("remote-pair-code"), &p.code, "本机授权码", "16 位一次性授权码").Password().Disabled(blocked)
					if ui.Button(c.Key("remote-pair-bind"), tl("绑定本机")).Height(34).Disabled(blocked).Clicked() || in.Submitted() {
						a.changeRemotePair(false)
					}
				})
			}
		})
	})
}

// Clear trust as soon as unpairing is confirmed, even if the gateway
// cannot be reached. No platform login is removed by this action.
func (a *app) beginRemotePair(remove bool) (string, bool) {
	r := &a.remote
	p, origin := &r.pair, r.options.origin()
	if r.busy || r.win != nil || origin == "" || remoteOrigin(r.draft) != origin || remove != p.review {
		return "", false
	}
	code := remotePairCode(p.code)
	p.code, p.review, r.confirm = "", false, ""
	if !remove && code == "" {
		p.status = pairInvalid
		return "", false
	}
	r.invalidateAccounts()
	if remove {
		a.revokeRemoteTrust()
	}
	return code, true
}

func (a *app) changeRemotePair(remove bool) {
	code, ok := a.beginRemotePair(remove)
	if !ok {
		return
	}
	r := &a.remote
	p, origin := &r.pair, r.options.origin()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	gen, store := r.generation, remoteSession(origin).Cookies
	r.cancel, r.busy = cancel, true
	p.status = onOff(remove, "正在解除绑定…", "正在绑定本机…")
	go func() {
		defer cancel()
		var msg string
		if remove {
			msg = remoteUnpair(ctx, nil, store, origin)
		} else {
			msg = remotePair(ctx, nil, store, origin, code)
		}
		a.post(func() {
			if r.generation != gen || r.options.origin() != origin {
				return
			}
			r.cancel, r.busy, p.status = nil, false, msg
			if msg == pairRemembered || msg == pairRemoved || msg == pairLocalOnly {
				p.saved, p.editing = msg == pairRemembered, false
				r.pandaStatus, r.ttStatus = "", ""
				a.refreshRemotePlatforms(r.options, true)
			}
		})
	}()
}
